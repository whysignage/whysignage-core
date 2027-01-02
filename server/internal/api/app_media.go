package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/appfeeds"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

const (
	maxAppFolderAssets   = 50
	maxAppFileBytes      = 64 << 20
	maxAppTotalBytes     = 256 << 20
	defaultAppMediaDurMs = int64(10000)
	appFolderHTTPTimeout = 60 * time.Second
	appFolderSyncTimeout = 5 * time.Minute
)

var (
	errAppSyncInvalidInput      = errors.New("invalid app folder sync request")
	errAppSyncPlaylistForbidden = errors.New("managed playlist not available")
	errAppSyncListFailed        = errors.New("failed to list remote folder")
	errAppSyncReadFailed        = errors.New("failed to download remote file")
	errAppSyncQuotaExceeded     = errors.New("workspace quota exceeded")
	errAppSyncStorageFailed     = errors.New("failed to store media asset")
	errAppSyncItemNotAllowed    = errors.New("playlist item not allowed")
	errAppSyncSaveFailed        = errors.New("failed to save playlist")
	errAppSyncCanceled          = errors.New("app folder sync canceled")
)

var blockedAppMediaExtensions = map[string]struct{}{
	".html":  {},
	".htm":   {},
	".xhtml": {},
	".shtml": {},
	".mhtml": {},
	".svg":   {},
	".svgz":  {},
	".xml":   {},
	".js":    {},
	".mjs":   {},
	".cjs":   {},
	".css":   {},
	".php":   {},
	".asp":   {},
	".aspx":  {},
	".jsp":   {},
	".txt":   {},
	".md":    {},
	".csv":   {},
	".json":  {},
	".yaml":  {},
	".yml":   {},
	".gif":   {},
	".bmp":   {},
	".ico":   {},
	".tif":   {},
	".tiff":  {},
	".avif":  {},
	".heic":  {},
	".heif":  {},
	".webm":  {},
	".mov":   {},
	".avi":   {},
	".mkv":   {},
	".wmv":   {},
	".flv":   {},
	".mp3":   {},
	".wav":   {},
	".ogg":   {},
	".flac":  {},
	".aac":   {},
	".m4a":   {},
	".doc":   {},
	".docx":  {},
	".xls":   {},
	".xlsx":  {},
	".ppt":   {},
	".pptx":  {},
	".zip":   {},
	".tar":   {},
	".gz":    {},
	".7z":    {},
	".rar":   {},
	".exe":   {},
	".dll":   {},
	".sh":    {},
	".bat":   {},
}

type appFolderSyncLimits struct {
	maxAssets     int
	maxFileBytes  int64
	maxTotalBytes int64
}

func defaultAppFolderSyncLimits() appFolderSyncLimits {
	return appFolderSyncLimits{
		maxAssets:     maxAppFolderAssets,
		maxFileBytes:  maxAppFileBytes,
		maxTotalBytes: maxAppTotalBytes,
	}
}

type syncedMediaAsset struct {
	id         string
	mimeType   string
	durationMs int64
	sha256Hash string
}

type appMediaBlobMeta struct {
	sha256    string
	sizeBytes int64
}

type appFolderSyncDeps interface {
	getPlaylist(ctx context.Context, id string) (*db.Playlist, error)
	savePlaylist(ctx context.Context, pl *db.Playlist) error
	listMediaAssets(ctx context.Context, ws string) ([]syncedMediaAsset, error)
	getWorkspaceStorageBytes(ctx context.Context, ws string) (int64, error)
	checkWorkspaceQuota(ctx context.Context, ws, metric string, value int64) error
	putCAS(ctx context.Context, r io.Reader) (appMediaBlobMeta, error)
	probeMedia(ctx context.Context, sha256Hash, mimeType string) (int64, bool, bool)
	createMediaAsset(ctx context.Context, asset *db.MediaAsset) error
	clearPurgedMediaHash(ctx context.Context, ws, sha256Hash string)
	workspaceItemAllowed(ctx context.Context, ws string, item protocol.PlaylistItemSpec) bool
	validateMedia(filename string, data []byte) (string, error)
	listFolder(ctx context.Context, kind, token, folder string) ([]appfeeds.File, error)
	readFile(ctx context.Context, kind, token, folder string, f appfeeds.File, limit int64) ([]byte, error)
}

type serverAppFolderSyncDeps struct {
	s      *Server
	client *http.Client
}

func (d serverAppFolderSyncDeps) getPlaylist(ctx context.Context, id string) (*db.Playlist, error) {
	return d.s.repo.GetPlaylist(ctx, id)
}

func (d serverAppFolderSyncDeps) savePlaylist(ctx context.Context, pl *db.Playlist) error {
	return d.s.repo.SavePlaylist(ctx, pl)
}

func (d serverAppFolderSyncDeps) listMediaAssets(ctx context.Context, ws string) ([]syncedMediaAsset, error) {
	existing, err := d.s.repo.ListMediaAssets(ctx, ws)
	if err != nil {
		return nil, err
	}
	out := make([]syncedMediaAsset, 0, len(existing))
	for _, a := range existing {
		out = append(out, syncedMediaAsset{
			id:         a.ID,
			mimeType:   a.MimeType,
			durationMs: a.DurationMs,
			sha256Hash: a.SHA256Hash,
		})
	}
	return out, nil
}

func (d serverAppFolderSyncDeps) getWorkspaceStorageBytes(ctx context.Context, ws string) (int64, error) {
	return d.s.repo.GetWorkspaceStorageBytes(ctx, ws)
}

func (d serverAppFolderSyncDeps) checkWorkspaceQuota(ctx context.Context, ws, metric string, value int64) error {
	return d.s.checkWorkspaceQuota(ctx, ws, metric, value)
}

func (d serverAppFolderSyncDeps) putCAS(ctx context.Context, r io.Reader) (appMediaBlobMeta, error) {
	meta, err := d.s.cas.Put(ctx, r)
	if err != nil {
		return appMediaBlobMeta{}, err
	}
	return appMediaBlobMeta{
		sha256:    meta.SHA256,
		sizeBytes: meta.SizeBytes,
	}, nil
}

func (d serverAppFolderSyncDeps) probeMedia(ctx context.Context, sha256Hash, mimeType string) (int64, bool, bool) {
	return probeMediaCAS(ctx, d.s.cas, sha256Hash, mimeType)
}

func (d serverAppFolderSyncDeps) createMediaAsset(ctx context.Context, asset *db.MediaAsset) error {
	return d.s.repo.CreateMediaAsset(ctx, asset)
}

func (d serverAppFolderSyncDeps) clearPurgedMediaHash(ctx context.Context, ws, sha256Hash string) {
	_ = d.s.repo.ClearPurgedMediaHash(ctx, ws, sha256Hash)
}

func (d serverAppFolderSyncDeps) workspaceItemAllowed(ctx context.Context, ws string, item protocol.PlaylistItemSpec) bool {
	return d.s.workspaceItemAllowed(ctx, ws, item)
}

func (d serverAppFolderSyncDeps) validateMedia(filename string, data []byte) (string, error) {
	return ValidateMediaBytes(filename, data)
}

func (d serverAppFolderSyncDeps) listFolder(ctx context.Context, kind, token, folder string) ([]appfeeds.File, error) {
	return appfeeds.ListFolder(ctx, d.client, kind, token, folder)
}

func (d serverAppFolderSyncDeps) readFile(ctx context.Context, kind, token, folder string, f appfeeds.File, limit int64) ([]byte, error) {
	return appfeeds.ReadFile(ctx, d.client, kind, token, folder, f, limit)
}

func newAppFolderHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          10,
		MaxIdleConnsPerHost:   4,
	}
	return &http.Client{
		Timeout:   appFolderHTTPTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
}

func (s *Server) syncAppFolder(ctx context.Context, ws, kind, token, folder, name, playlistID string) (int, error) {
	if s == nil || ctx == nil {
		return 0, errAppSyncInvalidInput
	}
	client := newAppFolderHTTPClient()
	defer client.CloseIdleConnections()

	deps := serverAppFolderSyncDeps{
		s:      s,
		client: client,
	}
	return syncAppFolderWithDeps(ctx, deps, defaultAppFolderSyncLimits(), ws, kind, token, folder, name, playlistID)
}

func syncAppFolderWithDeps(ctx context.Context, deps appFolderSyncDeps, limits appFolderSyncLimits, ws, kind, token, folder, name, playlistID string) (int, error) {
	if ctx == nil || deps == nil {
		return 0, errAppSyncInvalidInput
	}
	ws = strings.TrimSpace(ws)
	kind = strings.TrimSpace(kind)
	playlistID = strings.TrimSpace(playlistID)
	if ws == "" || kind == "" || playlistID == "" || strings.TrimSpace(name) == "" {
		return 0, errAppSyncInvalidInput
	}

	if limits.maxAssets <= 0 {
		limits.maxAssets = maxAppFolderAssets
	}
	if limits.maxFileBytes <= 0 {
		limits.maxFileBytes = maxAppFileBytes
	}
	if limits.maxTotalBytes <= 0 {
		limits.maxTotalBytes = maxAppTotalBytes
	}

	syncCtx, cancel := context.WithTimeout(ctx, appFolderSyncTimeout)
	defer cancel()

	if syncCtx.Err() != nil {
		return 0, errAppSyncCanceled
	}

	pl, err := deps.getPlaylist(syncCtx, playlistID)
	if err != nil {
		if syncCtx.Err() != nil {
			return 0, errAppSyncCanceled
		}
		return 0, errAppSyncPlaylistForbidden
	}
	if err := validateManagedPlaylist(pl, ws, name, playlistID); err != nil {
		return 0, err
	}

	files, err := deps.listFolder(syncCtx, kind, token, folder)
	if err != nil {
		if syncCtx.Err() != nil {
			return 0, errAppSyncCanceled
		}
		return 0, errAppSyncListFailed
	}

	existingAssets, err := deps.listMediaAssets(syncCtx, ws)
	if err != nil {
		if syncCtx.Err() != nil {
			return 0, errAppSyncCanceled
		}
		return 0, errAppSyncStorageFailed
	}
	existingByHash := make(map[string]syncedMediaAsset, len(existingAssets))
	for _, a := range existingAssets {
		if a.sha256Hash != "" && a.id != "" {
			if _, exists := existingByHash[a.sha256Hash]; !exists {
				existingByHash[a.sha256Hash] = a
			}
		}
	}

	usedBytes, err := deps.getWorkspaceStorageBytes(syncCtx, ws)
	if err != nil {
		if syncCtx.Err() != nil {
			return 0, errAppSyncCanceled
		}
		return 0, errAppSyncStorageFailed
	}

	items := make([]protocol.PlaylistItemSpec, 0, min(len(files), limits.maxAssets))
	seenRemoteKeys := make(map[string]int, min(len(files), limits.maxAssets))
	var totalReadBytes int64

	for _, f := range files {
		if syncCtx.Err() != nil {
			return 0, errAppSyncCanceled
		}
		if len(items) >= limits.maxAssets {
			break
		}
		if totalReadBytes >= limits.maxTotalBytes {
			break
		}
		if shouldSkipRemoteFile(f, limits.maxFileBytes) {
			continue
		}
		if f.Size > 0 && totalReadBytes+f.Size > limits.maxTotalBytes {
			continue
		}

		readLimit := min(limits.maxFileBytes, limits.maxTotalBytes-totalReadBytes)
		if readLimit <= 0 {
			break
		}

		data, err := deps.readFile(syncCtx, kind, token, folder, f, readLimit)
		if err != nil {
			if syncCtx.Err() != nil {
				return 0, errAppSyncCanceled
			}
			return 0, errAppSyncReadFailed
		}
		if len(data) == 0 {
			continue
		}

		fileLen := int64(len(data))
		if fileLen > limits.maxFileBytes {
			continue
		}
		if totalReadBytes+fileLen > limits.maxTotalBytes {
			break
		}
		totalReadBytes += fileLen

		if looksLikeHTML(data) {
			continue
		}

		dlName := sanitizeAppMediaFilename(f.Name, f.ID, f.MIME)
		canonicalMime, magicErr := deps.validateMedia(dlName, data)
		if magicErr != nil {
			continue
		}
		dlMime := normalizeAppMediaMIME(canonicalMime)
		if !isAllowedAppMediaMIME(dlMime) {
			continue
		}
		if !matchesAllowedMagic(dlMime, data) {
			continue
		}
		itemType, ok := appMediaItemType(dlMime)
		if !ok {
			continue
		}

		sum := sha256.Sum256(data)
		sumHex := hex.EncodeToString(sum[:])

		var mediaID string
		var durationMs int64

		if existing, exists := existingByHash[sumHex]; exists && existing.id != "" {
			mediaID = existing.id
			durationMs = resolveAppMediaDuration(dlMime, existing.durationMs)
		} else {
			if err := deps.checkWorkspaceQuota(syncCtx, ws, "max_file_bytes", fileLen); err != nil {
				return 0, errAppSyncQuotaExceeded
			}
			if err := deps.checkWorkspaceQuota(syncCtx, ws, "storage_bytes", usedBytes+fileLen); err != nil {
				return 0, errAppSyncQuotaExceeded
			}

			blobMeta, putErr := deps.putCAS(syncCtx, bytes.NewReader(data))
			if putErr != nil {
				if syncCtx.Err() != nil {
					return 0, errAppSyncCanceled
				}
				return 0, errAppSyncStorageFailed
			}
			if blobMeta.sha256 == "" {
				blobMeta.sha256 = sumHex
			}
			if blobMeta.sizeBytes <= 0 {
				blobMeta.sizeBytes = fileLen
			}

			var hasAudio bool
			if strings.HasPrefix(dlMime, "image/") || dlMime == "application/pdf" {
				durationMs = defaultAppMediaDurMs
			} else if strings.HasPrefix(dlMime, "video/") {
				if probedDur, probedAudio, probedOK := deps.probeMedia(syncCtx, blobMeta.sha256, dlMime); probedOK {
					if probedDur > 0 {
						durationMs = probedDur
					}
					hasAudio = probedAudio
				}
			}

			asset := &db.MediaAsset{
				WorkspaceID: ws,
				Filename:    dlName,
				MimeType:    dlMime,
				SizeBytes:   blobMeta.sizeBytes,
				DurationMs:  durationMs,
				SHA256Hash:  blobMeta.sha256,
				Tags:        []string{kind, name},
				HasAudio:    hasAudio,
			}
			if err := deps.createMediaAsset(syncCtx, asset); err != nil {
				if syncCtx.Err() != nil {
					return 0, errAppSyncCanceled
				}
				return 0, errAppSyncStorageFailed
			}
			if asset.ID == "" {
				return 0, errAppSyncStorageFailed
			}

			deps.clearPurgedMediaHash(syncCtx, ws, blobMeta.sha256)
			stored := syncedMediaAsset{
				id:         asset.ID,
				mimeType:   dlMime,
				durationMs: durationMs,
				sha256Hash: blobMeta.sha256,
			}
			existingByHash[blobMeta.sha256] = stored
			existingByHash[sumHex] = stored
			usedBytes += blobMeta.sizeBytes
			mediaID = asset.ID
		}

		remoteKey := appMediaRemoteKey(f, sumHex)
		occ := seenRemoteKeys[remoteKey]
		seenRemoteKeys[remoteKey] = occ + 1

		item := protocol.PlaylistItemSpec{
			ID:         stableAppMediaItemID(kind, playlistID, remoteKey, occ),
			MediaID:    mediaID,
			Type:       itemType,
			DurationMs: durationMs,
			Order:      len(items),
		}
		if !deps.workspaceItemAllowed(syncCtx, ws, item) {
			return 0, errAppSyncItemNotAllowed
		}
		items = append(items, item)
	}

	currentPl, err := deps.getPlaylist(syncCtx, playlistID)
	if err != nil {
		if syncCtx.Err() != nil {
			return 0, errAppSyncCanceled
		}
		return 0, errAppSyncPlaylistForbidden
	}
	if err := validateManagedPlaylist(currentPl, ws, name, playlistID); err != nil {
		return 0, err
	}

	// An explicit empty listing clears the playlist. A nonempty listing
	// with no usable media is a failed import, never an instruction to clear.
	if len(files) > 0 && len(items) == 0 && len(currentPl.Items) > 0 {
		return 0, errAppSyncReadFailed
	}
	updated := *currentPl
	updated.Items = items
	if err := deps.savePlaylist(syncCtx, &updated); err != nil {
		if syncCtx.Err() != nil {
			return 0, errAppSyncCanceled
		}
		return 0, errAppSyncSaveFailed
	}

	return len(items), nil
}

func validateManagedPlaylist(pl *db.Playlist, ws, name, playlistID string) error {
	if pl == nil {
		return errAppSyncPlaylistForbidden
	}
	if pl.ID == "" || pl.ID != playlistID {
		return errAppSyncPlaylistForbidden
	}
	if pl.WorkspaceID != ws {
		return errAppSyncPlaylistForbidden
	}
	if pl.Name != name {
		return errAppSyncPlaylistForbidden
	}
	return nil
}

func shouldSkipRemoteFile(f appfeeds.File, maxFileBytes int64) bool {
	if f.Size < 0 || f.Size > maxFileBytes {
		return true
	}

	if declaredMIME := normalizeAppMediaMIME(f.MIME); declaredMIME != "" {
		if declaredMIME == "text/html" || declaredMIME == "application/xhtml+xml" {
			return true
		}
		if declaredMIME != "application/octet-stream" && declaredMIME != "binary/octet-stream" {
			if !isAllowedAppMediaMIME(declaredMIME) {
				return true
			}
		}
	}

	if ext := strings.ToLower(path.Ext(strings.ReplaceAll(strings.TrimSpace(f.Name), "\\", "/"))); ext != "" {
		if _, blocked := blockedAppMediaExtensions[ext]; blocked {
			return true
		}
	}

	return false
}

func normalizeAppMediaMIME(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	mediaType, _, err := mime.ParseMediaType(raw)
	if err != nil {
		if idx := strings.IndexByte(raw, ';'); idx >= 0 {
			raw = raw[:idx]
		}
		mediaType = strings.ToLower(strings.TrimSpace(raw))
	} else {
		mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	}
	if mediaType == "image/jpg" {
		return "image/jpeg"
	}
	return mediaType
}

func isAllowedAppMediaMIME(mimeType string) bool {
	switch mimeType {
	case "image/png", "image/jpeg", "image/webp", "video/mp4", "application/pdf":
		return true
	default:
		return false
	}
}

func appMediaItemType(mimeType string) (string, bool) {
	switch mimeType {
	case "image/png", "image/jpeg", "image/webp":
		return "image", true
	case "video/mp4":
		return "video", true
	case "application/pdf":
		return "pdf", true
	default:
		return "", false
	}
}

func resolveAppMediaDuration(mimeType string, existingDurationMs int64) int64 {
	if strings.HasPrefix(mimeType, "image/") || mimeType == "application/pdf" {
		if existingDurationMs > 0 {
			return existingDurationMs
		}
		return defaultAppMediaDurMs
	}
	if existingDurationMs > 0 {
		return existingDurationMs
	}
	return 0
}

func looksLikeHTML(data []byte) bool {
	detected := normalizeAppMediaMIME(http.DetectContentType(data))
	switch detected {
	case "text/html", "application/xhtml+xml", "text/xml", "application/xml":
		return true
	}

	trimmed := bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	trimmed = bytes.TrimLeft(trimmed, " \t\r\n\f\v")
	if len(trimmed) == 0 {
		return false
	}
	prefixLen := min(len(trimmed), 512)
	lower := strings.ToLower(string(trimmed[:prefixLen]))

	htmlPrefixes := []string{
		"<!doctype html",
		"<html",
		"<head",
		"<body",
		"<script",
		"<svg",
		"<?xml",
		"<iframe",
		"<meta",
		"<title",
		"<style",
		"<form",
		"<div",
		"<span",
		"<p>",
		"<p ",
		"<h1",
		"<h2",
		"<h3",
		"<a ",
		"<!--",
	}
	for _, p := range htmlPrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

func matchesAllowedMagic(mimeType string, data []byte) bool {
	switch mimeType {
	case "image/png":
		return len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	case "image/jpeg":
		return len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff
	case "image/webp":
		return len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP"
	case "video/mp4":
		return len(data) >= 12 && string(data[4:8]) == "ftyp"
	case "application/pdf":
		return len(data) >= 5 && string(data[0:5]) == "%PDF-"
	default:
		return false
	}
}

func sanitizeAppMediaFilename(rawName, remoteID, declaredMIME string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(rawName), "\\", "/")
	base := path.Base(cleaned)
	var b strings.Builder
	b.Grow(len(base))
	for i := 0; i < len(base); i++ {
		ch := base[i]
		if ch < 0x20 || ch == 0x7f || ch == '/' || ch == '\\' {
			continue
		}
		b.WriteByte(ch)
	}
	name := strings.TrimSpace(b.String())
	if name == "" || name == "." || name == ".." {
		fallbackID := strings.TrimSpace(remoteID)
		if fallbackID == "" {
			fallbackID = "asset"
		}
		sum := sha256.Sum256([]byte(fallbackID))
		name = "app_" + hex.EncodeToString(sum[:6]) + extForAppMediaMIME(normalizeAppMediaMIME(declaredMIME))
	}
	if len(name) > 255 {
		ext := path.Ext(name)
		if len(ext) > 16 {
			ext = ""
		}
		keep := 255 - len(ext)
		if keep < 1 {
			keep = 255
			ext = ""
		}
		name = name[:keep] + ext
	}
	return name
}

func extForAppMediaMIME(mimeType string) string {
	switch mimeType {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "video/mp4":
		return ".mp4"
	case "application/pdf":
		return ".pdf"
	default:
		return ""
	}
}

func appMediaRemoteKey(f appfeeds.File, fallbackSHA256 string) string {
	if id := strings.TrimSpace(f.ID); id != "" {
		return "id:" + id
	}
	if name := strings.TrimSpace(f.Name); name != "" {
		return "name:" + name
	}
	return "sha256:" + fallbackSHA256
}

func stableAppMediaItemID(kind, playlistID, remoteKey string, occurrence int) string {
	h := sha256.New()
	h.Write([]byte(kind))
	h.Write([]byte{0})
	h.Write([]byte(playlistID))
	h.Write([]byte{0})
	h.Write([]byte(remoteKey))
	if occurrence > 0 {
		h.Write([]byte{0})
		h.Write([]byte(strconv.Itoa(occurrence)))
	}
	return "app_" + hex.EncodeToString(h.Sum(nil))[:24]
}
