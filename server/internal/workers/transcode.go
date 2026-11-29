package workers

import (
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
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/storage"
	"github.com/whysignage/whysignage-core/server/internal/db"
	"github.com/whysignage/whysignage-core/server/internal/ws"
)

// TranscodeExecFunc converts an input file path according to targetProfile and writes the normalized asset to outputPath.
type TranscodeExecFunc func(ctx context.Context, inputPath, targetProfile, outputPath string) (outputMime string, err error)

var errTranscoderUnavailable = errors.New("transcoder binary not installed")

type probedVideoMeta struct {
	Width      int
	Height     int
	Codec      string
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
		"-show_entries", "format=duration:stream=width,height,codec_name",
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
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if json.Unmarshal(out, &parsed) != nil {
		return probedVideoMeta{}, false
	}
	var meta probedVideoMeta
	if len(parsed.Streams) > 0 {
		meta.Width = parsed.Streams[0].Width
		meta.Height = parsed.Streams[0].Height
		meta.Codec = strings.ToLower(strings.TrimSpace(parsed.Streams[0].CodecName))
	}
	if sec, pErr := strconv.ParseFloat(strings.TrimSpace(parsed.Format.Duration), 64); pErr == nil && sec > 0 {
		meta.DurationMs = int64(sec*1000.0 + 0.5)
	}
	return meta, meta.Width > 0 && meta.Height > 0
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
	if fn == nil {
		fn = defaultTranscodeExec
	}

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
		inMeta.Codec == "h264" && inMeta.Width <= 1920 && inMeta.Height <= 1080 &&
		strings.EqualFold(asset.MimeType, "video/mp4") {
		variant := db.MediaVariant{
			Profile:    "1080p_h264",
			Codec:      inMeta.Codec,
			Resolution: fmt.Sprintf("%dx%d", inMeta.Width, inMeta.Height),
			MimeType:   asset.MimeType,
			SHA256Hash: asset.SHA256Hash,
			SizeBytes:  asset.SizeBytes,
		}
		attachMediaVariant(ctx, repo, asset, variant)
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
		return nil
	}

	outExt := ".mp4"
	if job.TargetProfile == "office_pdf" {
		outExt = ".pdf"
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
		if job.TargetProfile == "office_pdf" {
			outMime = "application/pdf"
		} else {
			outMime = "video/mp4"
		}
	}

	codec, res := profileCodecAndRes(job.TargetProfile)
	if job.TargetProfile != "office_pdf" {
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
	return nil
}

func attachMediaVariant(ctx context.Context, repo *db.Repository, asset *db.MediaAsset, variant db.MediaVariant) error {
	updated := make([]db.MediaVariant, 0, len(asset.Variants)+1)
	replaced := false
	for _, v := range asset.Variants {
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
				"-vf", "scale='min(3840,iw)':'min(2160,ih)':force_original_aspect_ratio=decrease",
				"-c:v", "libx265", "-tag:v", "hvc1", "-pix_fmt", "yuv420p",
			)
		} else {
			args = append(args,
				"-vf", "scale='min(1920,iw)':'min(1080,ih)':force_original_aspect_ratio=decrease",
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
		if gotURL := strings.TrimRight(strings.TrimSpace(os.Getenv("GOTENBERG_URL")), "/"); gotURL != "" {
			pdfBytes, gErr := convertViaGotenberg(runCtx, gotURL, inputPath)
			if gErr != nil {
				return "", gErr
			}
			if wErr := os.WriteFile(outputPath, pdfBytes, 0o600); wErr != nil {
				return "", wErr
			}
			return "application/pdf", nil
		}
		sofficeBin, err := exec.LookPath("soffice")
		if err != nil {
			sofficeBin, err = exec.LookPath("libreoffice")
		}
		if err != nil {
			return "", fmt.Errorf("%w: soffice/libreoffice or GOTENBERG_URL required for office_pdf", errTranscoderUnavailable)
		}
		outDir := filepath.Dir(outputPath)
		cmd := exec.CommandContext(runCtx, sofficeBin, "--headless", "--convert-to", "pdf", "--outdir", outDir, inputPath)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("libreoffice failed: %w: %s", err, strings.TrimSpace(string(out)))
		}
		base := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
		generated := filepath.Join(outDir, base+".pdf")
		if generated != outputPath {
			if err := os.Rename(generated, outputPath); err != nil {
				return "", err
			}
		}
		return "application/pdf", nil

	default:
		return "", fmt.Errorf("unsupported transcode target_profile %q", profile)
	}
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
