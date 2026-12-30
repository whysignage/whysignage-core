package workers

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/whysignage/whysignage-core/pkg/netguard"
	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

// TranscodeExecFunc converts an input file path according to targetProfile and writes the normalized asset to outputPath.
type TranscodeExecFunc func(ctx context.Context, inputPath, targetProfile, outputPath string) (outputMime string, err error)

var errTranscoderUnavailable = errors.New("transcoder binary not installed")

var (
	transcodeSem = make(chan struct{}, 2)

	mediaVariantMu    sync.Mutex
	mediaVariantLocks = make(map[string]*sync.Mutex)

	transcodeHooksMu sync.RWMutex
	transcodeHooks   = make(map[*db.Repository]func(ctx context.Context, workspaceID, mediaID string))
)

// RegisterTranscodeCompleteHook registers a callback triggered after a transcode job finishes attaching a variant.
func RegisterTranscodeCompleteHook(repo *db.Repository, fn func(ctx context.Context, workspaceID, mediaID string)) {
	if repo == nil || fn == nil {
		return
	}
	transcodeHooksMu.Lock()
	transcodeHooks[repo] = fn
	transcodeHooksMu.Unlock()
}

func notifyTranscodeComplete(repo *db.Repository, ctx context.Context, workspaceID, mediaID string) {
	transcodeHooksMu.RLock()
	fn := transcodeHooks[repo]
	transcodeHooksMu.RUnlock()
	if fn != nil {
		fn(ctx, workspaceID, mediaID)
	}
}

func lockMediaVariants(mediaID string) func() {
	mediaVariantMu.Lock()
	mu, ok := mediaVariantLocks[mediaID]
	if !ok {
		mu = &sync.Mutex{}
		mediaVariantLocks[mediaID] = mu
	}
	mediaVariantMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

// PurgeDeletedMediaBlobs deletes unreferenced primary and transcoded variant CAS blobs and notifies devices.
func PurgeDeletedMediaBlobs(ctx context.Context, repo *db.Repository, cas storage.CASStore, hub *ws.Hub, workspaceID string, asset *db.MediaAsset) []string {
	if asset == nil {
		return nil
	}
	candidates := make([]string, 0, 1+len(asset.Variants))
	candidates = append(candidates, asset.SHA256Hash)
	for _, v := range asset.Variants {
		candidates = append(candidates, v.SHA256Hash)
	}
	if htmlAssets, hErr := repo.ListHTML5BundleAssets(ctx, workspaceID, asset.ID); hErr == nil {
		for _, ha := range htmlAssets {
			candidates = append(candidates, ha.SHA256)
		}
		_ = repo.DeleteHTML5BundleAssets(ctx, workspaceID, asset.ID)
	}
	seen := make(map[string]bool, len(candidates))
	var purged []string
	for _, raw := range candidates {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		cnt, err := repo.CountMediaReferencesBySHA256(ctx, norm)
		if err != nil || cnt != 0 {
			continue
		}
		if cas != nil {
			_ = cas.Delete(ctx, norm)
		}
		_ = repo.RecordPurgedMediaHash(ctx, workspaceID, norm, asset.ID)
		purged = append(purged, norm)
	}
	if len(purged) > 0 {
		purgePayload := map[string]any{
			"sha256":        purged[0],
			"sha256_hashes": purged,
			"media_id":      asset.ID,
		}
		if hub != nil {
			hub.BroadcastWorkspace(workspaceID, "cache_purge", purgePayload)
			if devs, dErr := repo.ListDevices(ctx, workspaceID); dErr == nil {
				for _, d := range devs {
					if d.PairingStatus == "approved" {
						hub.SendToDevice(d.ID, "cache_purge", purgePayload)
					}
				}
			}
		}
		notifyEdgeCachesPurge(ctx, repo, workspaceID, purgePayload)
	}
	return purged
}

func notifyEdgeCachesPurge(ctx context.Context, repo *db.Repository, workspaceID string, payload map[string]any) {
	type edgeTarget struct {
		url   string
		token string
	}
	targets := make(map[string]edgeTarget)
	if envURL := strings.TrimRight(strings.TrimSpace(os.Getenv("EDGECACHE_URL")), "/"); envURL != "" {
		targets[envURL] = edgeTarget{url: envURL, token: strings.TrimSpace(os.Getenv("EDGECACHE_AUTH_TOKEN"))}
	}
	if repo != nil && workspaceID != "" {
		if devs, err := repo.ListDevices(ctx, workspaceID); err == nil {
			for _, d := range devs {
				if cfg, cErr := repo.GetDeviceConfig(ctx, d.ID); cErr == nil && strings.TrimSpace(cfg.EdgeCacheURL) != "" {
					u := strings.TrimRight(strings.TrimSpace(cfg.EdgeCacheURL), "/")
					if _, exists := targets[u]; !exists {
						targets[u] = edgeTarget{url: u, token: strings.TrimSpace(cfg.EdgeCacheToken)}
					}
				}
			}
		}
	}
	if len(targets) == 0 {
		return
	}
	bodyBytes, _ := json.Marshal(payload)
	for _, tgt := range targets {
		if netguard.ValidateURL(tgt.url, netguard.AllowPrivateURLs()) != nil {
			continue
		}
		go func(t edgeTarget) {
			pCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(pCtx, http.MethodPost, t.url+"/api/cache/purge", bytes.NewReader(bodyBytes))
			if err != nil {
				return
			}
			req.Header.Set("Content-Type", "application/json")
			if t.token != "" {
				req.Header.Set("X-EdgeCache-Token", t.token)
				req.Header.Set("Authorization", "Bearer "+t.token)
			}
			client := netguard.NewHTTPClient(3*time.Second, netguard.AllowPrivateURLs())
			if resp, dErr := client.Do(req); dErr == nil {
				_ = resp.Body.Close()
			}
		}(tgt)
	}
}

type probedVideoMeta struct {
	Width      int
	Height     int
	Codec      string
	PixFmt     string
	Profile    string
	BitRate    int64
	DurationMs int64
}

func probeVideoFFprobe(ctx context.Context, path string) (probedVideoMeta, bool) {
	ffprobeBin, err := exec.LookPath("ffprobe")
	if err != nil {
		return probedVideoMeta{}, false
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		probeCtx,
		ffprobeBin,
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "format=duration,bit_rate:stream=width,height,codec_name,pix_fmt,profile,bit_rate",
		"-of", "json",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return probedVideoMeta{}, false
	}
	var parsed struct {
		Streams []struct {
			Width     int    `json:"width"`
			Height    int    `json:"height"`
			CodecName string `json:"codec_name"`
			PixFmt    string `json:"pix_fmt"`
			Profile   string `json:"profile"`
			BitRate   string `json:"bit_rate"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
			BitRate  string `json:"bit_rate"`
		} `json:"format"`
	}
	if json.Unmarshal(out, &parsed) != nil {
		return probedVideoMeta{}, false
	}
	var meta probedVideoMeta
	if len(parsed.Streams) > 0 {
		s0 := parsed.Streams[0]
		meta.Width = s0.Width
		meta.Height = s0.Height
		meta.Codec = strings.ToLower(strings.TrimSpace(s0.CodecName))
		meta.PixFmt = strings.ToLower(strings.TrimSpace(s0.PixFmt))
		meta.Profile = strings.ToLower(strings.TrimSpace(s0.Profile))
		if br, bErr := strconv.ParseInt(strings.TrimSpace(s0.BitRate), 10, 64); bErr == nil && br > 0 {
			meta.BitRate = br
		}
	}
	if meta.BitRate == 0 {
		if br, bErr := strconv.ParseInt(strings.TrimSpace(parsed.Format.BitRate), 10, 64); bErr == nil && br > 0 {
			meta.BitRate = br
		}
	}
	if sec, pErr := strconv.ParseFloat(strings.TrimSpace(parsed.Format.Duration), 64); pErr == nil && sec > 0 {
		meta.DurationMs = int64(sec*1000.0 + 0.5)
	}
	return meta, meta.Width > 0 && meta.Height > 0
}

func isAllowedH264Profile(profile string) bool {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "", "high", "main", "baseline", "constrained baseline":
		return true
	default:
		return false
	}
}

// SetTranscoder overrides the external FFmpeg/LibreOffice conversion command (useful for tests).
func (s *Scheduler) SetTranscoder(fn TranscodeExecFunc) {
	s.mu.Lock()
	s.transcoder = fn
	s.mu.Unlock()
}

// ProcessTranscodeJobs processes queued FFmpeg/Office normalization jobs and updates CAS variants.
func (s *Scheduler) ProcessTranscodeJobs(ctx context.Context) int {
	if s.cas == nil {
		return 0
	}
	jobs, err := s.repo.ListPendingTranscodeJobs(ctx, 10)
	if err != nil {
		return 0
	}
	s.mu.Lock()
	fn := s.transcoder
	s.mu.Unlock()

	processed := 0
	for _, job := range jobs {
		if err := RunTranscodeJob(ctx, s.repo, s.cas, s.hub, fn, job.ID); err == nil {
			processed++
		}
	}
	return processed
}

// RunTranscodeJob atomically claims and executes a single queued transcode job, updating CAS variants and progress.
func RunTranscodeJob(
	ctx context.Context,
	repo *db.Repository,
	cas storage.CASStore,
	hub *ws.Hub,
	execFn TranscodeExecFunc,
	jobID string,
) error {
	if cas == nil {
		return errors.New("CAS store not configured")
	}
	claimed, cErr := repo.ClaimTranscodeJob(ctx, jobID)
	if cErr != nil {
		return cErr
	}
	if !claimed {
		return nil
	}

	select {
	case transcodeSem <- struct{}{}:
		defer func() { <-transcodeSem }()
	case <-ctx.Done():
		return ctx.Err()
	}

	job, err := repo.GetTranscodeJob(ctx, jobID)
	if err != nil {
		return err
	}
	asset, err := repo.GetMediaAsset(ctx, job.MediaID)
	if err != nil {
		job.Status = "failed"
		job.ErrorLog = "source media asset not found"
		_ = repo.UpdateTranscodeJob(ctx, job)
		return err
	}

	if hub != nil {
		hub.BroadcastWorkspace(job.WorkspaceID, "transcode_updated", job)
	}

	rc, _, err := cas.Open(ctx, asset.SHA256Hash)
	if err != nil {
		job.Status = "failed"
		job.ErrorLog = "failed to open source CAS blob: " + err.Error()
		_ = repo.UpdateTranscodeJob(ctx, job)
		return err
	}

	tmpDir, err := os.MkdirTemp("", "ws-transcode-*")
	if err != nil {
		_ = rc.Close()
		return err
	}
	defer os.RemoveAll(tmpDir)

	ext := filepath.Ext(asset.Filename)
	if ext == "" {
		ext = ".bin"
	}
	inPath := filepath.Join(tmpDir, "input"+ext)
	inFile, err := os.Create(inPath)
	if err != nil {
		_ = rc.Close()
		return err
	}
	_, copyErr := io.Copy(inFile, rc)
	_ = inFile.Close()
	_ = rc.Close()
	if copyErr != nil {
		job.Status = "failed"
		job.ErrorLog = copyErr.Error()
		_ = repo.UpdateTranscodeJob(ctx, job)
		return copyErr
	}

	inMeta, hasProbe := probeVideoFFprobe(ctx, inPath)
	if execFn == nil && job.TargetProfile == "1080p_h264" && hasProbe &&
		inMeta.Codec == "h264" &&
		(inMeta.PixFmt == "" || inMeta.PixFmt == "yuv420p") &&
		isAllowedH264Profile(inMeta.Profile) &&
		inMeta.BitRate <= 18_000_000 &&
		inMeta.Width <= 1920 && inMeta.Height <= 1080 &&
		strings.EqualFold(asset.MimeType, "video/mp4") {
		variant := db.MediaVariant{
			Profile:    "1080p_h264",
			Codec:      inMeta.Codec,
			Resolution: fmt.Sprintf("%dx%d", inMeta.Width, inMeta.Height),
			MimeType:   asset.MimeType,
			SHA256Hash: asset.SHA256Hash,
			SizeBytes:  asset.SizeBytes,
		}
		_ = attachMediaVariant(ctx, repo, asset, variant)
		job.Status = "completed"
		job.ProgressPct = 100
		job.OutputSHA256 = asset.SHA256Hash
		job.OutputMime = asset.MimeType
		job.OutputSizeBytes = asset.SizeBytes
		job.ErrorLog = ""
		_ = repo.UpdateTranscodeJob(ctx, job)
		if hub != nil {
			hub.BroadcastWorkspace(job.WorkspaceID, "transcode_updated", job)
		}
		notifyTranscodeComplete(repo, ctx, job.WorkspaceID, job.MediaID)
		return nil
	}

	outExt := ".mp4"
	switch job.TargetProfile {
	case "office_pdf":
		outExt = ".pdf"
	case "office_images":
		outExt = ".zip"
	}
	outPath := filepath.Join(tmpDir, "output"+outExt)

	reportProgress := func(pct int) {
		if pct <= job.ProgressPct || pct >= 100 {
			return
		}
		job.ProgressPct = pct
		_ = repo.UpdateTranscodeJob(ctx, job)
		if hub != nil {
			hub.BroadcastWorkspace(job.WorkspaceID, "transcode_updated", job)
		}
	}

	var outMime string
	var runErr error
	if execFn != nil {
		reportProgress(35)
		outMime, runErr = execFn(ctx, inPath, job.TargetProfile, outPath)
	} else {
		totalMs := inMeta.DurationMs
		if totalMs <= 0 {
			totalMs = asset.DurationMs
		}
		outMime, runErr = defaultTranscodeExecWithProgress(ctx, inPath, job.TargetProfile, outPath, totalMs, reportProgress)
	}

	if runErr != nil {
		if errors.Is(runErr, errTranscoderUnavailable) {
			job.Status = "skipped"
			job.ProgressPct = 0
		} else {
			job.Status = "failed"
		}
		job.ErrorLog = runErr.Error()
		_ = repo.UpdateTranscodeJob(ctx, job)
		if hub != nil {
			hub.BroadcastWorkspace(job.WorkspaceID, "transcode_updated", job)
		}
		return runErr
	}

	outFile, err := os.Open(outPath)
	if err != nil {
		job.Status = "failed"
		job.ErrorLog = err.Error()
		_ = repo.UpdateTranscodeJob(ctx, job)
		return err
	}
	blobMeta, putErr := cas.Put(ctx, outFile)
	_ = outFile.Close()
	if putErr != nil {
		job.Status = "failed"
		job.ErrorLog = putErr.Error()
		_ = repo.UpdateTranscodeJob(ctx, job)
		return putErr
	}

	if outMime == "" {
		switch job.TargetProfile {
		case "office_pdf":
			outMime = "application/pdf"
		case "office_images":
			outMime = "application/zip"
		default:
			outMime = "video/mp4"
		}
	}

	codec, res := profileCodecAndRes(job.TargetProfile)
	if job.TargetProfile != "office_pdf" && job.TargetProfile != "office_images" {
		if outMeta, ok := probeVideoFFprobe(ctx, outPath); ok {
			if outMeta.Codec != "" {
				codec = outMeta.Codec
			}
			res = fmt.Sprintf("%dx%d", outMeta.Width, outMeta.Height)
		}
	}

	variant := db.MediaVariant{
		Profile:    job.TargetProfile,
		Codec:      codec,
		Resolution: res,
		MimeType:   outMime,
		SHA256Hash: blobMeta.SHA256,
		SizeBytes:  blobMeta.SizeBytes,
	}
	if err := attachMediaVariant(ctx, repo, asset, variant); err != nil {
		job.Status = "failed"
		job.ErrorLog = err.Error()
		_ = repo.UpdateTranscodeJob(ctx, job)
		return err
	}

	job.Status = "completed"
	job.ProgressPct = 100
	job.OutputSHA256 = blobMeta.SHA256
	job.OutputMime = outMime
	job.OutputSizeBytes = blobMeta.SizeBytes
	job.ErrorLog = ""
	_ = repo.UpdateTranscodeJob(ctx, job)
	if hub != nil {
		hub.BroadcastWorkspace(job.WorkspaceID, "transcode_updated", job)
	}
	notifyTranscodeComplete(repo, ctx, job.WorkspaceID, job.MediaID)
	return nil
}

func attachMediaVariant(ctx context.Context, repo *db.Repository, asset *db.MediaAsset, variant db.MediaVariant) error {
	unlock := lockMediaVariants(asset.ID)
	defer unlock()

	currentVariants := asset.Variants
	if fresh, err := repo.GetMediaAsset(ctx, asset.ID); err == nil && fresh != nil {
		currentVariants = fresh.Variants
	}
	updated := make([]db.MediaVariant, 0, len(currentVariants)+1)
	replaced := false
	for _, v := range currentVariants {
		if v.Profile == variant.Profile {
			updated = append(updated, variant)
			replaced = true
		} else {
			updated = append(updated, v)
		}
	}
	if !replaced {
		updated = append(updated, variant)
	}
	return repo.UpdateMediaVariants(ctx, asset.ID, updated)
}

func profileCodecAndRes(profile string) (string, string) {
	switch profile {
	case "4k_h265":
		return "hevc", "3840x2160"
	case "1080p_h264":
		return "h264", "1920x1080"
	case "office_pdf":
		return "pdf", ""
	case "office_images":
		return "png_zip", "1920x1080"
	default:
		return profile, ""
	}
}

func defaultTranscodeExec(ctx context.Context, inputPath, profile, outputPath string) (string, error) {
	return defaultTranscodeExecWithProgress(ctx, inputPath, profile, outputPath, 0, nil)
}

func defaultTranscodeExecWithProgress(
	ctx context.Context,
	inputPath, profile, outputPath string,
	durationMs int64,
	onProgress func(int),
) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	switch profile {
	case "1080p_h264", "4k_h265":
		ffmpegBin, err := exec.LookPath("ffmpeg")
		if err != nil {
			return "", fmt.Errorf("%w: ffmpeg binary not found in PATH", errTranscoderUnavailable)
		}
		args := []string{"-y", "-i", inputPath, "-progress", "pipe:1", "-nostats"}
		if profile == "4k_h265" {
			args = append(args,
				"-vf", "scale='min(iw,if(gte(iw,ih),3840,2160))':'min(ih,if(gte(iw,ih),2160,3840))':force_original_aspect_ratio=decrease:force_divisible_by=2",
				"-c:v", "libx265", "-tag:v", "hvc1", "-pix_fmt", "yuv420p",
			)
		} else {
			args = append(args,
				"-vf", "scale='min(iw,if(gte(iw,ih),1920,1080))':'min(ih,if(gte(iw,ih),1080,1920))':force_original_aspect_ratio=decrease:force_divisible_by=2",
				"-c:v", "libx264", "-profile:v", "high", "-level", "4.1", "-pix_fmt", "yuv420p",
			)
		}
		args = append(args, "-c:a", "aac", "-movflags", "+faststart", outputPath)
		cmd := exec.CommandContext(runCtx, ffmpegBin, args...)
		var stderrBuf bytes.Buffer
		cmd.Stderr = &stderrBuf
		stdout, pErr := cmd.StdoutPipe()
		if pErr != nil {
			return "", pErr
		}
		if err := cmd.Start(); err != nil {
			return "", err
		}
		lastPct := 10
		if onProgress != nil {
			onProgress(lastPct)
		}
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if strings.HasPrefix(line, "out_time_ms=") && durationMs > 0 && onProgress != nil {
				if us, err := strconv.ParseInt(strings.TrimPrefix(line, "out_time_ms="), 10, 64); err == nil {
					ms := us / 1000
					pct := int(10 + (ms*85)/durationMs)
					if pct > 95 {
						pct = 95
					}
					if pct >= lastPct+5 {
						lastPct = pct
						onProgress(pct)
					}
				}
			}
		}
		if err := cmd.Wait(); err != nil {
			return "", fmt.Errorf("ffmpeg failed: %w: %s", err, strings.TrimSpace(stderrBuf.String()))
		}
		return "video/mp4", nil

	case "office_pdf":
		if onProgress != nil {
			onProgress(35)
		}
		if err := convertOfficeToPDF(runCtx, inputPath, outputPath); err != nil {
			return "", err
		}
		return "application/pdf", nil

	case "office_images":
		if onProgress != nil {
			onProgress(20)
		}
		pdftoppmBin, err := exec.LookPath("pdftoppm")
		if err != nil {
			return "", fmt.Errorf("%w: pdftoppm binary required for office_images", errTranscoderUnavailable)
		}
		workDir := filepath.Dir(outputPath)
		pdfPath := inputPath
		if !strings.EqualFold(filepath.Ext(inputPath), ".pdf") {
			pdfPath = filepath.Join(workDir, "office_intermediate.pdf")
			if err := convertOfficeToPDF(runCtx, inputPath, pdfPath); err != nil {
				return "", err
			}
		}
		if onProgress != nil {
			onProgress(55)
		}
		slidesPrefix := filepath.Join(workDir, "slide")
		cmd := exec.CommandContext(runCtx, pdftoppmBin, "-png", "-r", "150", pdfPath, slidesPrefix)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("pdftoppm failed: %w: %s", err, strings.TrimSpace(string(out)))
		}
		pngPaths, err := filepath.Glob(filepath.Join(workDir, "slide*.png"))
		if err != nil || len(pngPaths) == 0 {
			return "", errors.New("pdftoppm produced zero slide images")
		}
		sort.Strings(pngPaths)
		if onProgress != nil {
			onProgress(85)
		}
		zf, err := os.Create(outputPath)
		if err != nil {
			return "", err
		}
		zw := zip.NewWriter(zf)
		for idx, p := range pngPaths {
			data, rErr := os.ReadFile(p)
			if rErr != nil {
				_ = zw.Close()
				_ = zf.Close()
				return "", rErr
			}
			wEntry, wErr := zw.Create(fmt.Sprintf("slide-%03d.png", idx+1))
			if wErr != nil {
				_ = zw.Close()
				_ = zf.Close()
				return "", wErr
			}
			if _, wErr := wEntry.Write(data); wErr != nil {
				_ = zw.Close()
				_ = zf.Close()
				return "", wErr
			}
		}
		if err := zw.Close(); err != nil {
			_ = zf.Close()
			return "", err
		}
		if err := zf.Close(); err != nil {
			return "", err
		}
		return "application/zip", nil

	default:
		return "", fmt.Errorf("unsupported transcode target_profile %q", profile)
	}
}

func convertOfficeToPDF(ctx context.Context, inputPath, outputPath string) error {
	if gotURL := strings.TrimRight(strings.TrimSpace(os.Getenv("GOTENBERG_URL")), "/"); gotURL != "" {
		pdfBytes, gErr := convertViaGotenberg(ctx, gotURL, inputPath)
		if gErr != nil {
			return gErr
		}
		return os.WriteFile(outputPath, pdfBytes, 0o600)
	}
	sofficeBin, err := exec.LookPath("soffice")
	if err != nil {
		sofficeBin, err = exec.LookPath("libreoffice")
	}
	if err != nil {
		return fmt.Errorf("%w: soffice/libreoffice or GOTENBERG_URL required for office_pdf", errTranscoderUnavailable)
	}
	outDir := filepath.Dir(outputPath)
	cmd := exec.CommandContext(ctx, sofficeBin, "--headless", "--convert-to", "pdf", "--outdir", outDir, inputPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("libreoffice failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	base := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
	generated := filepath.Join(outDir, base+".pdf")
	if generated != outputPath {
		if err := os.Rename(generated, outputPath); err != nil {
			return err
		}
	}
	return nil
}

func convertViaGotenberg(ctx context.Context, baseURL, inputPath string) ([]byte, error) {
	f, err := os.Open(inputPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("files", filepath.Base(inputPath))
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(fw, f); err != nil {
		return nil, err
	}
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/forms/libreoffice/convert", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("gotenberg HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return io.ReadAll(io.LimitReader(resp.Body, 50<<20))
}
