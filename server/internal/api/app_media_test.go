package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/whysignage/whysignage-core/pkg/protocol"
	"github.com/whysignage/whysignage-core/server/internal/appfeeds"
	"github.com/whysignage/whysignage-core/server/internal/db"
)

var _ func(*Server, context.Context, string, string, string, string, string, string) (int, error) = (*Server).syncAppFolder

type fakeAppFolderSyncDeps struct {
	playlists      map[string]*db.Playlist
	assets         map[string][]*db.MediaAsset
	blobs          map[string][]byte
	clearedHashes  []string
	nextAssetNum   int
	usedBytes      map[string]int64
	remoteFiles    []appfeeds.File
	remotePayloads map[string][]byte

	listFolderCalls int
	readFileCalls   int
	readFileIDs     []string
	saveCalls       int
	putCASCalls     int
	createCalls     int
	lastReadLimits  []int64

	getPlaylistErr   error
	savePlaylistErr  error
	listFolderErr    error
	readFileErrOnID  string
	readFileErr      error
	quotaErrMetric   string
	quotaErr         error
	putCASErr        error
	createAssetErr   error
	disallowMediaID  string
	disallowAllItems bool
	probeDurationMs  int64
	probeHasAudio    bool
	probeOK          bool
	validateMediaFn  func(filename string, data []byte) (string, error)
	onBeforeSave     func()
}

func newFakeAppFolderSyncDeps() *fakeAppFolderSyncDeps {
	return &fakeAppFolderSyncDeps{
		playlists:       make(map[string]*db.Playlist),
		assets:          make(map[string][]*db.MediaAsset),
		blobs:           make(map[string][]byte),
		usedBytes:       make(map[string]int64),
		remotePayloads:  make(map[string][]byte),
		probeDurationMs: 42500,
		probeHasAudio:   true,
		probeOK:         true,
	}
}

func (f *fakeAppFolderSyncDeps) getPlaylist(ctx context.Context, id string) (*db.Playlist, error) {
	if f.getPlaylistErr != nil {
		return nil, f.getPlaylistErr
	}
	pl, ok := f.playlists[id]
	if !ok || pl == nil {
		return nil, errors.New("playlist not found")
	}
	cp := *pl
	if pl.Items != nil {
		cp.Items = append([]protocol.PlaylistItemSpec(nil), pl.Items...)
	}
	return &cp, nil
}

func (f *fakeAppFolderSyncDeps) savePlaylist(ctx context.Context, pl *db.Playlist) error {
	if f.onBeforeSave != nil {
		f.onBeforeSave()
	}
	f.saveCalls++
	if f.savePlaylistErr != nil {
		return f.savePlaylistErr
	}
	cp := *pl
	cp.Items = append([]protocol.PlaylistItemSpec(nil), pl.Items...)
	f.playlists[pl.ID] = &cp
	return nil
}

func (f *fakeAppFolderSyncDeps) listMediaAssets(ctx context.Context, ws string) ([]syncedMediaAsset, error) {
	list := f.assets[ws]
	out := make([]syncedMediaAsset, 0, len(list))
	for _, a := range list {
		out = append(out, syncedMediaAsset{
			id:         a.ID,
			mimeType:   a.MimeType,
			durationMs: a.DurationMs,
			sha256Hash: a.SHA256Hash,
		})
	}
	return out, nil
}

func (f *fakeAppFolderSyncDeps) getWorkspaceStorageBytes(ctx context.Context, ws string) (int64, error) {
	return f.usedBytes[ws], nil
}

func (f *fakeAppFolderSyncDeps) checkWorkspaceQuota(ctx context.Context, ws, metric string, value int64) error {
	if f.quotaErr != nil && (f.quotaErrMetric == "" || f.quotaErrMetric == metric) {
		return f.quotaErr
	}
	return nil
}

func (f *fakeAppFolderSyncDeps) putCAS(ctx context.Context, r io.Reader) (appMediaBlobMeta, error) {
	f.putCASCalls++
	if f.putCASErr != nil {
		return appMediaBlobMeta{}, f.putCASErr
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return appMediaBlobMeta{}, err
	}
	sum := sha256.Sum256(b)
	sumHex := hex.EncodeToString(sum[:])
	f.blobs[sumHex] = b
	return appMediaBlobMeta{
		sha256:    sumHex,
		sizeBytes: int64(len(b)),
	}, nil
}

func (f *fakeAppFolderSyncDeps) probeMedia(ctx context.Context, sha256Hash, mimeType string) (int64, bool, bool) {
	return f.probeDurationMs, f.probeHasAudio, f.probeOK
}

func (f *fakeAppFolderSyncDeps) createMediaAsset(ctx context.Context, asset *db.MediaAsset) error {
	f.createCalls++
	if f.createAssetErr != nil {
		return f.createAssetErr
	}
	f.nextAssetNum++
	asset.ID = fmt.Sprintf("asset_%d", f.nextAssetNum)
	cp := *asset
	cp.Tags = append([]string(nil), asset.Tags...)
	f.assets[asset.WorkspaceID] = append(f.assets[asset.WorkspaceID], &cp)
	f.usedBytes[asset.WorkspaceID] += asset.SizeBytes
	return nil
}

func (f *fakeAppFolderSyncDeps) clearPurgedMediaHash(ctx context.Context, ws, sha256Hash string) {
	f.clearedHashes = append(f.clearedHashes, ws+":"+sha256Hash)
}

func (f *fakeAppFolderSyncDeps) workspaceItemAllowed(ctx context.Context, ws string, item protocol.PlaylistItemSpec) bool {
	if f.disallowAllItems {
		return false
	}
	if f.disallowMediaID != "" && item.MediaID == f.disallowMediaID {
		return false
	}
	for _, a := range f.assets[ws] {
		if a.ID == item.MediaID {
			return true
		}
	}
	return false
}

func (f *fakeAppFolderSyncDeps) validateMedia(filename string, data []byte) (string, error) {
	if f.validateMediaFn != nil {
		return f.validateMediaFn(filename, data)
	}
	return testMagicValidateMedia(filename, data)
}

func (f *fakeAppFolderSyncDeps) listFolder(ctx context.Context, kind, token, folder string) ([]appfeeds.File, error) {
	f.listFolderCalls++
	if f.listFolderErr != nil {
		return nil, f.listFolderErr
	}
	out := make([]appfeeds.File, len(f.remoteFiles))
	copy(out, f.remoteFiles)
	return out, nil
}

func (f *fakeAppFolderSyncDeps) readFile(ctx context.Context, kind, token, folder string, rf appfeeds.File, limit int64) ([]byte, error) {
	f.readFileCalls++
	f.readFileIDs = append(f.readFileIDs, rf.ID)
	f.lastReadLimits = append(f.lastReadLimits, limit)
	if f.readFileErr != nil && (f.readFileErrOnID == "" || f.readFileErrOnID == rf.ID) {
		return nil, f.readFileErr
	}
	payload, ok := f.remotePayloads[rf.ID]
	if !ok {
		return nil, errors.New("missing test payload")
	}
	return append([]byte(nil), payload...), nil
}

func testMagicValidateMedia(filename string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("empty file")
	}
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return "image/png", nil
	}
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return "image/jpeg", nil
	}
	if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp", nil
	}
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		return "video/mp4", nil
	}
	if len(data) >= 5 && string(data[0:5]) == "%PDF-" {
		return "application/pdf", nil
	}
	if len(data) >= 6 && (string(data[:6]) == "GIF89a" || string(data[:6]) == "GIF87a") {
		return "image/gif", nil
	}
	if len(data) >= 4 && bytes.Equal(data[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}) {
		return "video/webm", nil
	}
	return "", errors.New("unsupported media bytes")
}

func makeTestPNG(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: r, G: g, B: b, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func makeTestJPEG(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: r, G: g, B: b, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func makeTestWebP() []byte {
	return []byte{
		0x52, 0x49, 0x46, 0x46,
		0x1a, 0x00, 0x00, 0x00,
		0x57, 0x45, 0x42, 0x50,
		0x56, 0x50, 0x38, 0x20,
		0x0e, 0x00, 0x00, 0x00,
		0x30, 0x01, 0x00, 0x9d, 0x01, 0x2a, 0x01, 0x00, 0x01, 0x00, 0x02, 0x00, 0x34, 0x25,
	}
}

func makeTestMP4(tag string) []byte {
	buf := []byte{
		0x00, 0x00, 0x00, 0x18,
		'f', 't', 'y', 'p',
		'i', 's', 'o', 'm',
		0x00, 0x00, 0x02, 0x00,
		'i', 's', 'o', 'm',
		'm', 'p', '4', '1',
	}
	freePayload := []byte(tag)
	freeSize := uint32(8 + len(freePayload))
	buf = append(buf, byte(freeSize>>24), byte(freeSize>>16), byte(freeSize>>8), byte(freeSize))
	buf = append(buf, 'f', 'r', 'e', 'e')
	buf = append(buf, freePayload...)
	return buf
}

func makeTestPDF(title string) []byte {
	return []byte(fmt.Sprintf("%%PDF-1.4\n%% %s\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n2 0 obj\n<< /Type /Pages /Kids [] /Count 0 >>\nendobj\ntrailer\n<< /Root 1 0 R >>\n%%%%EOF\n", title))
}

func TestNewAppFolderHTTPClientBoundedTimeouts(t *testing.T) {
	c := newAppFolderHTTPClient()
	defer c.CloseIdleConnections()

	if c.Timeout <= 0 || c.Timeout > 2*time.Minute {
		t.Fatalf("unexpected client timeout: %v", c.Timeout)
	}
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("expected *http.Transport, got %T", c.Transport)
	}
	if tr.TLSHandshakeTimeout <= 0 || tr.ResponseHeaderTimeout <= 0 || tr.IdleConnTimeout <= 0 {
		t.Fatalf("expected bounded transport timeouts, got tls=%v hdr=%v idle=%v",
			tr.TLSHandshakeTimeout, tr.ResponseHeaderTimeout, tr.IdleConnTimeout)
	}
	if c.CheckRedirect == nil {
		t.Fatal("expected CheckRedirect guard")
	}
	req, _ := http.NewRequest(http.MethodGet, "https://example.invalid", nil)
	via := make([]*http.Request, 5)
	if err := c.CheckRedirect(req, via); err == nil {
		t.Fatal("expected redirect limit error")
	}
}

func TestSyncAppFolderSuccessAllAllowedTypesAndProviderOrder(t *testing.T) {
	deps := newFakeAppFolderSyncDeps()
	deps.playlists["pl_1"] = &db.Playlist{
		ID:          "pl_1",
		Name:        "Lobby Feed",
		WorkspaceID: "ws_1",
		Items: []protocol.PlaylistItemSpec{
			{ID: "old_item", MediaID: "old_asset", Type: "image", DurationMs: 5000, Order: 0},
		},
	}
	deps.assets["ws_1"] = []*db.MediaAsset{
		{ID: "old_asset", WorkspaceID: "ws_1", Filename: "legacy.png", MimeType: "image/png", SHA256Hash: "legacyhash"},
	}

	pngBytes := makeTestPNG(t, 10, 20, 30)
	jpgBytes := makeTestJPEG(t, 40, 50, 60)
	webpBytes := makeTestWebP()
	mp4Bytes := makeTestMP4("clip1")
	pdfBytes := makeTestPDF("menu")

	deps.remoteFiles = []appfeeds.File{
		{ID: "r_pdf", Name: "docs/menu.pdf", MIME: "application/pdf", Size: int64(len(pdfBytes))},
		{ID: "r_mp4", Name: "video/promo.mp4", MIME: "video/mp4", Size: int64(len(mp4Bytes))},
		{ID: "r_webp", Name: "hero.webp", MIME: "image/webp", Size: int64(len(webpBytes))},
		{ID: "r_jpg", Name: "photo.jpg", MIME: "application/octet-stream", Size: int64(len(jpgBytes))},
		{ID: "r_png", Name: "banner.png", MIME: "", Size: int64(len(pngBytes))},
	}
	deps.remotePayloads["r_pdf"] = pdfBytes
	deps.remotePayloads["r_mp4"] = mp4Bytes
	deps.remotePayloads["r_webp"] = webpBytes
	deps.remotePayloads["r_jpg"] = jpgBytes
	deps.remotePayloads["r_png"] = pngBytes

	count, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "google_drive", "tok_secret", "folder_123", "Lobby Feed", "pl_1")
	if err != nil {
		t.Fatalf("syncAppFolderWithDeps failed: %v", err)
	}
	if count != 5 {
		t.Fatalf("expected 5 items, got %d", count)
	}
	if deps.saveCalls != 1 {
		t.Fatalf("expected 1 save call, got %d", deps.saveCalls)
	}

	pl := deps.playlists["pl_1"]
	if len(pl.Items) != 5 {
		t.Fatalf("expected 5 saved playlist items, got %d", len(pl.Items))
	}

	wantTypes := []string{"pdf", "video", "image", "image", "image"}
	wantDurs := []int64{10000, 42500, 10000, 10000, 10000}
	for i, item := range pl.Items {
		if item.Order != i {
			t.Errorf("item[%d].Order = %d, want %d", i, item.Order, i)
		}
		if item.Type != wantTypes[i] {
			t.Errorf("item[%d].Type = %q, want %q", i, item.Type, wantTypes[i])
		}
		if item.DurationMs != wantDurs[i] {
			t.Errorf("item[%d].DurationMs = %d, want %d", i, item.DurationMs, wantDurs[i])
		}
		if item.ID == "" || !strings.HasPrefix(item.ID, "app_") {
			t.Errorf("item[%d].ID = %q, want stable app_ prefix", i, item.ID)
		}
		if item.MediaID == "" {
			t.Errorf("item[%d].MediaID is empty", i)
		}
	}

	// Verify old asset was NEVER deleted and 5 new assets were added.
	if len(deps.assets["ws_1"]) != 6 {
		t.Fatalf("expected 6 total assets (1 old + 5 new), got %d", len(deps.assets["ws_1"]))
	}
	if deps.assets["ws_1"][0].ID != "old_asset" {
		t.Fatalf("legacy asset should never be deleted")
	}

	// Verify sanitized filenames and tags (no secrets).
	if deps.assets["ws_1"][1].Filename != "menu.pdf" {
		t.Errorf("expected sanitized filename menu.pdf, got %q", deps.assets["ws_1"][1].Filename)
	}
	if deps.assets["ws_1"][2].HasAudio != true {
		t.Errorf("expected video asset HasAudio=true")
	}
	if len(deps.assets["ws_1"][1].Tags) != 2 || deps.assets["ws_1"][1].Tags[0] != "google_drive" || deps.assets["ws_1"][1].Tags[1] != "Lobby Feed" {
		t.Errorf("unexpected asset tags: %#v", deps.assets["ws_1"][1].Tags)
	}
	if len(deps.clearedHashes) != 5 {
		t.Errorf("expected 5 ClearPurgedMediaHash calls, got %d", len(deps.clearedHashes))
	}
}

func TestSyncAppFolderHashDedupStableIDsAndNeverDelete(t *testing.T) {
	deps := newFakeAppFolderSyncDeps()
	deps.playlists["pl_sync"] = &db.Playlist{
		ID:          "pl_sync",
		Name:        "Managed Folder",
		WorkspaceID: "ws_1",
	}

	pngA := makeTestPNG(t, 1, 2, 3)
	pngB := makeTestPNG(t, 9, 8, 7)

	deps.remoteFiles = []appfeeds.File{
		{ID: "remote_a", Name: "a.png", MIME: "image/png", Size: int64(len(pngA))},
		{ID: "remote_b", Name: "b.png", MIME: "image/png", Size: int64(len(pngB))},
		{ID: "remote_a_copy", Name: "a_copy.png", MIME: "image/png", Size: int64(len(pngA))},
	}
	deps.remotePayloads["remote_a"] = pngA
	deps.remotePayloads["remote_b"] = pngB
	deps.remotePayloads["remote_a_copy"] = pngA

	count, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "dropbox", "tok", "/signage", "Managed Folder", "pl_sync")
	if err != nil {
		t.Fatalf("sync 1 failed: %v", err)
	}
	if count != 3 {
		t.Fatalf("sync 1 count = %d, want 3", count)
	}
	if deps.createCalls != 2 || deps.putCASCalls != 2 {
		t.Fatalf("expected hash dedup within same sync: creates=%d puts=%d", deps.createCalls, deps.putCASCalls)
	}

	firstItems := append([]protocol.PlaylistItemSpec(nil), deps.playlists["pl_sync"].Items...)
	if firstItems[0].MediaID != firstItems[2].MediaID {
		t.Fatalf("expected duplicate content to share MediaID: %q vs %q", firstItems[0].MediaID, firstItems[2].MediaID)
	}
	if firstItems[0].ID == firstItems[2].ID {
		t.Fatalf("expected distinct stable item IDs for distinct remote items")
	}

	// Sync 2: reverse order of B and A, drop remote_a_copy.
	deps.remoteFiles = []appfeeds.File{
		{ID: "remote_b", Name: "b.png", MIME: "image/png", Size: int64(len(pngB))},
		{ID: "remote_a", Name: "a.png", MIME: "image/png", Size: int64(len(pngA))},
	}

	count, err = syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "dropbox", "tok", "/signage", "Managed Folder", "pl_sync")
	if err != nil {
		t.Fatalf("sync 2 failed: %v", err)
	}
	if count != 2 {
		t.Fatalf("sync 2 count = %d, want 2", count)
	}
	if deps.createCalls != 2 || deps.putCASCalls != 2 {
		t.Fatalf("expected zero new imports on dedup re-sync: creates=%d puts=%d", deps.createCalls, deps.putCASCalls)
	}

	secondItems := deps.playlists["pl_sync"].Items
	if secondItems[0].ID != firstItems[1].ID || secondItems[0].MediaID != firstItems[1].MediaID || secondItems[0].Order != 0 {
		t.Fatalf("expected remote_b to keep stable ID and MediaID at order 0: got %+v, want ID=%s MediaID=%s", secondItems[0], firstItems[1].ID, firstItems[1].MediaID)
	}
	if secondItems[1].ID != firstItems[0].ID || secondItems[1].MediaID != firstItems[0].MediaID || secondItems[1].Order != 1 {
		t.Fatalf("expected remote_a to keep stable ID and MediaID at order 1: got %+v, want ID=%s MediaID=%s", secondItems[1], firstItems[0].ID, firstItems[0].MediaID)
	}

	deps.remoteFiles = deps.remoteFiles[:1]
	deps.remoteFiles[0].Name = "broken.png"
	deps.remotePayloads[deps.remoteFiles[0].ID] = []byte("<html>error</html>")
	_, err = syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "dropbox", "tok", "/signage", "Managed Folder", "pl_sync")
	if err == nil || len(deps.playlists["pl_sync"].Items) != 2 {
		t.Fatal("invalid import must preserve the previous playlist")
	}

	// Sync 3: remote folder emptied; playlist is cleared, assets are NEVER deleted.
	deps.remoteFiles = nil
	count, err = syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "dropbox", "tok", "/signage", "Managed Folder", "pl_sync")
	if err != nil {
		t.Fatalf("sync 3 failed: %v", err)
	}
	if count != 0 || len(deps.playlists["pl_sync"].Items) != 0 {
		t.Fatalf("expected empty playlist after empty remote sync, count=%d items=%d", count, len(deps.playlists["pl_sync"].Items))
	}
	if len(deps.assets["ws_1"]) != 2 || len(deps.blobs) != 2 {
		t.Fatalf("expected assets and CAS blobs never deleted: assets=%d blobs=%d", len(deps.assets["ws_1"]), len(deps.blobs))
	}
}

func TestSyncAppFolderRejectsHTMLAndUnsupported(t *testing.T) {
	deps := newFakeAppFolderSyncDeps()
	deps.playlists["pl_1"] = &db.Playlist{
		ID:          "pl_1",
		Name:        "Safe Folder",
		WorkspaceID: "ws_1",
	}

	validPNG := makeTestPNG(t, 12, 34, 56)
	validPDF := makeTestPDF("safe")

	deps.remoteFiles = []appfeeds.File{
		{ID: "f_html_ext", Name: "index.html", MIME: "text/html", Size: 64},
		{ID: "f_html_spoof", Name: "fake.png", MIME: "image/png", Size: 64},
		{ID: "f_html_bom", Name: "bom.jpg", MIME: "image/jpeg", Size: 64},
		{ID: "f_svg", Name: "logo.svg", MIME: "image/svg+xml", Size: 64},
		{ID: "f_svg_spoof", Name: "vector.png", MIME: "image/png", Size: 64},
		{ID: "f_gif", Name: "anim.gif", MIME: "image/gif", Size: 64},
		{ID: "f_gif_spoof", Name: "anim.bin", MIME: "application/octet-stream", Size: 64},
		{ID: "f_webm_spoof", Name: "clip.bin", MIME: "application/octet-stream", Size: 64},
		{ID: "f_empty", Name: "empty.png", MIME: "image/png", Size: 0},
		{ID: "f_gdoc", Name: "notes", MIME: "application/vnd.google-apps.document", Size: 0},
		{ID: "f_valid_png", Name: "ok.png", MIME: "image/png", Size: int64(len(validPNG))},
		{ID: "f_valid_pdf", Name: "ok.pdf", MIME: "application/pdf", Size: int64(len(validPDF))},
	}

	deps.remotePayloads["f_html_ext"] = []byte("<html><body>nope</body></html>")
	deps.remotePayloads["f_html_spoof"] = []byte("<!DOCTYPE html><html><body>Login required</body></html>")
	deps.remotePayloads["f_html_bom"] = append([]byte{0xef, 0xbb, 0xbf}, []byte("  <html><body>bom</body></html>")...)
	deps.remotePayloads["f_svg"] = []byte("<svg xmlns='http://www.w3.org/2000/svg'></svg>")
	deps.remotePayloads["f_svg_spoof"] = []byte("<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>")
	deps.remotePayloads["f_gif"] = []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")
	deps.remotePayloads["f_gif_spoof"] = []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")
	deps.remotePayloads["f_webm_spoof"] = []byte{0x1a, 0x45, 0xdf, 0xa3, 0x9f, 0x42, 0x86, 0x81, 0x01}
	deps.remotePayloads["f_empty"] = []byte{}
	deps.remotePayloads["f_valid_png"] = validPNG
	deps.remotePayloads["f_valid_pdf"] = validPDF

	count, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "onedrive", "tok", "root", "Safe Folder", "pl_1")
	if err != nil {
		t.Fatalf("syncAppFolderWithDeps failed: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected only 2 valid items, got %d", count)
	}
	if deps.createCalls != 2 || deps.putCASCalls != 2 {
		t.Fatalf("expected only 2 stored assets, creates=%d puts=%d", deps.createCalls, deps.putCASCalls)
	}
	for _, id := range deps.readFileIDs {
		if id == "f_html_ext" || id == "f_svg" || id == "f_gif" || id == "f_gdoc" {
			t.Errorf("file %s should have been skipped before ReadFile", id)
		}
	}
}

func TestSyncAppFolderValidatesOwnershipAndExactManagedName(t *testing.T) {
	t.Run("wrong workspace", func(t *testing.T) {
		deps := newFakeAppFolderSyncDeps()
		deps.playlists["pl_1"] = &db.Playlist{ID: "pl_1", Name: "Managed", WorkspaceID: "ws_other"}

		_, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "gdrive", "tok", "fld", "Managed", "pl_1")
		if !errors.Is(err, errAppSyncPlaylistForbidden) {
			t.Fatalf("expected errAppSyncPlaylistForbidden, got %v", err)
		}
		if deps.listFolderCalls != 0 || deps.saveCalls != 0 {
			t.Fatalf("should fail before remote list or save: list=%d save=%d", deps.listFolderCalls, deps.saveCalls)
		}
	})

	t.Run("name mismatch including case and whitespace", func(t *testing.T) {
		for _, actualName := range []string{"Other", "managed", "Managed ", " Managed"} {
			deps := newFakeAppFolderSyncDeps()
			deps.playlists["pl_1"] = &db.Playlist{ID: "pl_1", Name: actualName, WorkspaceID: "ws_1"}

			_, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "gdrive", "tok", "fld", "Managed", "pl_1")
			if !errors.Is(err, errAppSyncPlaylistForbidden) {
				t.Fatalf("name %q: expected errAppSyncPlaylistForbidden, got %v", actualName, err)
			}
			if deps.listFolderCalls != 0 || deps.saveCalls != 0 {
				t.Fatalf("name %q: should not list or save", actualName)
			}
		}
	})

	t.Run("renamed concurrently before save", func(t *testing.T) {
		deps := newFakeAppFolderSyncDeps()
		deps.playlists["pl_1"] = &db.Playlist{ID: "pl_1", Name: "Managed", WorkspaceID: "ws_1"}
		pngA := makeTestPNG(t, 1, 1, 1)
		deps.remoteFiles = []appfeeds.File{{ID: "f1", Name: "a.png", MIME: "image/png", Size: int64(len(pngA))}}
		deps.remotePayloads["f1"] = pngA

		// Simulate rename occurring during media download.
		origValidate := deps.validateMediaFn
		deps.validateMediaFn = func(filename string, data []byte) (string, error) {
			deps.playlists["pl_1"].Name = "Renamed By User"
			if origValidate != nil {
				return origValidate(filename, data)
			}
			return testMagicValidateMedia(filename, data)
		}

		_, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "gdrive", "tok", "fld", "Managed", "pl_1")
		if !errors.Is(err, errAppSyncPlaylistForbidden) {
			t.Fatalf("expected errAppSyncPlaylistForbidden on concurrent rename, got %v", err)
		}
		if deps.saveCalls != 0 {
			t.Fatalf("must not save renamed playlist, saveCalls=%d", deps.saveCalls)
		}
	})

	t.Run("invalid arguments", func(t *testing.T) {
		deps := newFakeAppFolderSyncDeps()
		if _, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "", "gdrive", "tok", "fld", "Managed", "pl_1"); !errors.Is(err, errAppSyncInvalidInput) {
			t.Fatalf("expected errAppSyncInvalidInput for empty ws, got %v", err)
		}
		if _, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "", "tok", "fld", "Managed", "pl_1"); !errors.Is(err, errAppSyncInvalidInput) {
			t.Fatalf("expected errAppSyncInvalidInput for empty kind, got %v", err)
		}
		if _, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "gdrive", "tok", "fld", "   ", "pl_1"); !errors.Is(err, errAppSyncInvalidInput) {
			t.Fatalf("expected errAppSyncInvalidInput for blank name, got %v", err)
		}
		if _, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "gdrive", "tok", "fld", "Managed", ""); !errors.Is(err, errAppSyncInvalidInput) {
			t.Fatalf("expected errAppSyncInvalidInput for empty playlistID, got %v", err)
		}
	})
}

func TestSyncAppFolderFailedSyncDoesNotPublishAndRedactsSecrets(t *testing.T) {
	const secretToken = "oauth2_super_secret_token_xyz987"
	const secretFolder = "https://private.internal/secret-folder-42"

	origItems := []protocol.PlaylistItemSpec{
		{ID: "existing_item", MediaID: "existing_media", Type: "image", DurationMs: 10000, Order: 0},
	}
	png1 := makeTestPNG(t, 1, 2, 3)
	png2 := makeTestPNG(t, 4, 5, 6)

	cases := []struct {
		name  string
		setup func(*fakeAppFolderSyncDeps)
	}{
		{
			name: "list folder failure",
			setup: func(d *fakeAppFolderSyncDeps) {
				d.listFolderErr = fmt.Errorf("401 unauthorized bearer %s folder %s", secretToken, secretFolder)
			},
		},
		{
			name: "mid-sync read failure",
			setup: func(d *fakeAppFolderSyncDeps) {
				d.readFileErrOnID = "f2"
				d.readFileErr = fmt.Errorf("download failed token=%s folder=%s", secretToken, secretFolder)
			},
		},
		{
			name: "max_file_bytes quota failure",
			setup: func(d *fakeAppFolderSyncDeps) {
				d.quotaErrMetric = "max_file_bytes"
				d.quotaErr = fmt.Errorf("quota exceeded %s", secretToken)
			},
		},
		{
			name: "storage_bytes quota failure",
			setup: func(d *fakeAppFolderSyncDeps) {
				d.quotaErrMetric = "storage_bytes"
				d.quotaErr = fmt.Errorf("storage limit exceeded %s", secretToken)
			},
		},
		{
			name: "cas put failure",
			setup: func(d *fakeAppFolderSyncDeps) {
				d.putCASErr = fmt.Errorf("disk io error %s", secretToken)
			},
		},
		{
			name: "create media asset failure",
			setup: func(d *fakeAppFolderSyncDeps) {
				d.createAssetErr = fmt.Errorf("sql error %s", secretToken)
			},
		},
		{
			name: "workspaceItemAllowed denied",
			setup: func(d *fakeAppFolderSyncDeps) {
				d.disallowAllItems = true
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps := newFakeAppFolderSyncDeps()
			deps.playlists["pl_1"] = &db.Playlist{
				ID:          "pl_1",
				Name:        "Managed",
				WorkspaceID: "ws_1",
				Items:       append([]protocol.PlaylistItemSpec(nil), origItems...),
			}
			deps.remoteFiles = []appfeeds.File{
				{ID: "f1", Name: "one.png", MIME: "image/png", Size: int64(len(png1))},
				{ID: "f2", Name: "two.png", MIME: "image/png", Size: int64(len(png2))},
			}
			deps.remotePayloads["f1"] = png1
			deps.remotePayloads["f2"] = png2
			tc.setup(deps)

			_, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "gdrive", secretToken, secretFolder, "Managed", "pl_1")
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if strings.Contains(err.Error(), secretToken) || strings.Contains(err.Error(), secretFolder) {
				t.Fatalf("error leaked secret details: %q", err.Error())
			}
			if deps.saveCalls != 0 {
				t.Fatalf("must not publish playlist on failed sync, saveCalls=%d", deps.saveCalls)
			}
			gotItems := deps.playlists["pl_1"].Items
			if len(gotItems) != 1 || gotItems[0].ID != "existing_item" {
				t.Fatalf("playlist items modified on failed sync: %+v", gotItems)
			}
		})
	}
}

func TestSyncAppFolderCaps50Assets64MiBFile256MiBTotal(t *testing.T) {
	defaults := defaultAppFolderSyncLimits()
	if defaults.maxAssets != 50 || defaults.maxFileBytes != 64<<20 || defaults.maxTotalBytes != 256<<20 {
		t.Fatalf("unexpected default caps: %+v", defaults)
	}

	t.Run("cap 50 assets", func(t *testing.T) {
		deps := newFakeAppFolderSyncDeps()
		deps.playlists["pl_cap"] = &db.Playlist{ID: "pl_cap", Name: "Capped", WorkspaceID: "ws_1"}

		// Interleave 5 unsupported HTML files with 60 valid PNG files.
		for i := 0; i < 65; i++ {
			if i < 5 {
				deps.remoteFiles = append(deps.remoteFiles, appfeeds.File{
					ID:   fmt.Sprintf("html_%d", i),
					Name: fmt.Sprintf("page_%d.html", i),
					MIME: "text/html",
					Size: 32,
				})
				continue
			}
			id := fmt.Sprintf("img_%d", i)
			b := makeTestPNG(t, uint8(i), uint8(i*2), uint8(i*3))
			deps.remoteFiles = append(deps.remoteFiles, appfeeds.File{
				ID:   id,
				Name: fmt.Sprintf("img_%d.png", i),
				MIME: "image/png",
				Size: int64(len(b)),
			})
			deps.remotePayloads[id] = b
		}

		count, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "gdrive", "tok", "fld", "Capped", "pl_cap")
		if err != nil {
			t.Fatalf("sync failed: %v", err)
		}
		if count != 50 {
			t.Fatalf("expected 50 assets cap, got %d", count)
		}
		if deps.readFileCalls != 50 {
			t.Fatalf("expected to stop downloading at 50 valid assets, readFileCalls=%d", deps.readFileCalls)
		}
	})

	t.Run("cap 64 MiB per file and 256 MiB total metadata", func(t *testing.T) {
		deps := newFakeAppFolderSyncDeps()
		deps.playlists["pl_size"] = &db.Playlist{ID: "pl_size", Name: "Sized", WorkspaceID: "ws_1"}

		okPNG := makeTestPNG(t, 7, 7, 7)
		deps.remoteFiles = []appfeeds.File{
			{ID: "too_big", Name: "huge.mp4", MIME: "video/mp4", Size: (64 << 20) + 1},
			{ID: "ok_1", Name: "ok1.png", MIME: "image/png", Size: int64(len(okPNG))},
		}
		deps.remotePayloads["ok_1"] = okPNG

		count, err := syncAppFolderWithDeps(context.Background(), deps, defaultAppFolderSyncLimits(), "ws_1", "gdrive", "tok", "fld", "Sized", "pl_size")
		if err != nil {
			t.Fatalf("sync failed: %v", err)
		}
		if count != 1 {
			t.Fatalf("expected 1 item after skipping >64MiB file, got %d", count)
		}
		if deps.readFileCalls != 1 || deps.readFileIDs[0] != "ok_1" {
			t.Fatalf("expected >64MiB file skipped before ReadFile, readFileIDs=%v", deps.readFileIDs)
		}
		if deps.lastReadLimits[0] != maxAppFileBytes {
			t.Fatalf("expected ReadFile limit=%d, got %d", maxAppFileBytes, deps.lastReadLimits[0])
		}
	})

	t.Run("enforces per-file and total byte limits on downloaded payloads", func(t *testing.T) {
		deps := newFakeAppFolderSyncDeps()
		deps.playlists["pl_tot"] = &db.Playlist{ID: "pl_tot", Name: "TotalCap", WorkspaceID: "ws_1"}

		p1 := makeTestPNG(t, 1, 1, 1)
		p2 := makeTestPNG(t, 2, 2, 2)
		p3 := makeTestPNG(t, 3, 3, 3)

		// Each 1x1 PNG is ~70 bytes; set total cap to fit 2 PNGs but not 3.
		limits := appFolderSyncLimits{
			maxAssets:     50,
			maxFileBytes:  int64(len(p1)) + 16,
			maxTotalBytes: int64(len(p1)+len(p2)) + 2,
		}

		// Oversized unknown-size file (exceeds maxFileBytes when returned).
		oversized := makeTestPDF(strings.Repeat("x", 200))
		deps.remoteFiles = []appfeeds.File{
			{ID: "over", Name: "over.pdf", MIME: "application/pdf", Size: 0},
			{ID: "p1", Name: "p1.png", MIME: "image/png", Size: 0},
			{ID: "p2", Name: "p2.png", MIME: "image/png", Size: 0},
			{ID: "p3", Name: "p3.png", MIME: "image/png", Size: 0},
		}
		deps.remotePayloads["over"] = oversized
		deps.remotePayloads["p1"] = p1
		deps.remotePayloads["p2"] = p2
		deps.remotePayloads["p3"] = p3

		count, err := syncAppFolderWithDeps(context.Background(), deps, limits, "ws_1", "gdrive", "tok", "fld", "TotalCap", "pl_tot")
		if err != nil {
			t.Fatalf("sync failed: %v", err)
		}
		if count != 2 {
			t.Fatalf("expected 2 items within total cap, got %d", count)
		}
	})
}

func TestSyncAppFolderCanceledContext(t *testing.T) {
	deps := newFakeAppFolderSyncDeps()
	deps.playlists["pl_1"] = &db.Playlist{ID: "pl_1", Name: "Managed", WorkspaceID: "ws_1"}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := syncAppFolderWithDeps(ctx, deps, defaultAppFolderSyncLimits(), "ws_1", "gdrive", "tok", "fld", "Managed", "pl_1")
	if !errors.Is(err, errAppSyncCanceled) {
		t.Fatalf("expected errAppSyncCanceled, got %v", err)
	}
	if deps.listFolderCalls != 0 || deps.saveCalls != 0 {
		t.Fatalf("expected no calls on canceled context: list=%d save=%d", deps.listFolderCalls, deps.saveCalls)
	}
}
