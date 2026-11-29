package api

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/whysignage/whysignage-core/pkg/storage"
)

type ffprobeResult struct {
	Streams []struct {
		CodecType string `json:"codec_type"`
		CodecName string `json:"codec_name"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		BitRate   string `json:"bit_rate"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

// VideoStreamInfo describes probed video stream properties.
type VideoStreamInfo struct {
	Width      int
	Height     int
	Codec      string
	BitRate    int64
	DurationMs int64
}

// ProbeVideoStreamFile inspects a video file path using ffprobe when available.
func ProbeVideoStreamFile(ctx context.Context, path string) (VideoStreamInfo, bool) {
	ffprobeBin, err := exec.LookPath("ffprobe")
	if err != nil {
		return VideoStreamInfo{}, false
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		probeCtx,
		ffprobeBin,
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "format=duration:stream=width,height,codec_name,bit_rate",
		"-of", "json",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return VideoStreamInfo{}, false
	}
	var res ffprobeResult
	if json.Unmarshal(out, &res) != nil {
		return VideoStreamInfo{}, false
	}
	var info VideoStreamInfo
	if len(res.Streams) > 0 {
		info.Width = res.Streams[0].Width
		info.Height = res.Streams[0].Height
		info.Codec = strings.ToLower(strings.TrimSpace(res.Streams[0].CodecName))
		if br, pErr := strconv.ParseInt(strings.TrimSpace(res.Streams[0].BitRate), 10, 64); pErr == nil {
			info.BitRate = br
		}
	}
	if sec, pErr := strconv.ParseFloat(strings.TrimSpace(res.Format.Duration), 64); pErr == nil && sec > 0 {
		info.DurationMs = int64(sec*1000.0 + 0.5)
	}
	return info, info.Width > 0 && info.Height > 0
}

// probeMediaCAS inspects a video or audio CAS blob using ffprobe (if installed)
// and falls back to a pure-Go MP4 moov/mvhd box duration parser when needed.
func probeMediaCAS(ctx context.Context, cas storage.CASStore, sha256Hex, mimeType string) (durationMs int64, hasAudio bool, ok bool) {
	if !strings.HasPrefix(mimeType, "video/") && !strings.HasPrefix(mimeType, "audio/") {
		return 0, false, false
	}
	if cas == nil || sha256Hex == "" {
		return 0, false, false
	}
	rc, _, err := cas.Open(ctx, sha256Hex)
	if err != nil {
		return 0, false, false
	}
	defer rc.Close()

	return probeMediaReader(ctx, rc, mimeType)
}

func probeMediaReader(ctx context.Context, r io.Reader, mimeType string) (durationMs int64, hasAudio bool, ok bool) {
	if !strings.HasPrefix(mimeType, "video/") && !strings.HasPrefix(mimeType, "audio/") {
		return 0, false, false
	}
	tmp, err := os.CreateTemp("", "ws-probe-*")
	if err != nil {
		return 0, false, false
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := io.Copy(tmp, r); err != nil {
		_ = tmp.Close()
		return 0, false, false
	}
	_ = tmp.Close()

	if ffprobeBin, lookErr := exec.LookPath("ffprobe"); lookErr == nil {
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(
			probeCtx,
			ffprobeBin,
			"-v", "error",
			"-show_entries", "format=duration",
			"-show_entries", "stream=codec_type",
			"-of", "json",
			tmpPath,
		)
		if out, err := cmd.Output(); err == nil {
			var res ffprobeResult
			if json.Unmarshal(out, &res) == nil {
				for _, st := range res.Streams {
					if st.CodecType == "audio" {
						hasAudio = true
						break
					}
				}
				if sec, pErr := strconv.ParseFloat(strings.TrimSpace(res.Format.Duration), 64); pErr == nil && sec > 0 {
					durationMs = int64(sec*1000.0 + 0.5)
					ok = true
				}
				if ok || hasAudio {
					return durationMs, hasAudio, true
				}
			}
		}
	}

	// Pure-Go MP4/QuickTime moov -> mvhd fallback so tests & minimal containers still extract durationMs.
	if f, err := os.Open(tmpPath); err == nil {
		defer f.Close()
		if fi, statErr := f.Stat(); statErr == nil {
			if dur, found := parseMP4DurationMs(f, fi.Size()); found {
				return dur, strings.HasPrefix(mimeType, "audio/"), true
			}
		}
	}

	return 0, false, false
}

// parseMP4DurationMs scans top-level ISO BMFF / MP4 boxes for `moov` and reads `mvhd` duration.
func parseMP4DurationMs(rs io.ReadSeeker, totalSize int64) (int64, bool) {
	return scanMP4Boxes(rs, 0, totalSize)
}

func scanMP4Boxes(rs io.ReadSeeker, start, end int64) (int64, bool) {
	var pos = start
	hdr := make([]byte, 8)
	for pos+8 <= end {
		if _, err := rs.Seek(pos, io.SeekStart); err != nil {
			return 0, false
		}
		if _, err := io.ReadFull(rs, hdr); err != nil {
			return 0, false
		}
		boxSize := int64(binary.BigEndian.Uint32(hdr[0:4]))
		boxType := string(hdr[4:8])
		headerLen := int64(8)
		if boxSize == 1 {
			ext := make([]byte, 8)
			if _, err := io.ReadFull(rs, ext); err != nil {
				return 0, false
			}
			boxSize = int64(binary.BigEndian.Uint64(ext))
			headerLen = 16
		} else if boxSize == 0 {
			boxSize = end - pos
		}
		if boxSize < headerLen || pos+boxSize > end {
			return 0, false
		}

		switch boxType {
		case "moov":
			if dur, ok := scanMP4Boxes(rs, pos+headerLen, pos+boxSize); ok {
				return dur, true
			}
		case "mvhd":
			payloadLen := boxSize - headerLen
			if payloadLen >= 20 {
				buf := make([]byte, minInt64(payloadLen, 36))
				if _, err := io.ReadFull(rs, buf); err == nil {
					version := buf[0]
					if version == 0 && len(buf) >= 20 {
						timescale := binary.BigEndian.Uint32(buf[12:16])
						duration := binary.BigEndian.Uint32(buf[16:20])
						if timescale > 0 && duration > 0 {
							return (int64(duration) * 1000) / int64(timescale), true
						}
					} else if version == 1 && len(buf) >= 32 {
						timescale := binary.BigEndian.Uint32(buf[20:24])
						duration := binary.BigEndian.Uint64(buf[24:32])
						if timescale > 0 && duration > 0 {
							return int64((duration * 1000) / uint64(timescale)), true
						}
					}
				}
			}
		}
		pos += boxSize
	}
	return 0, false
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
