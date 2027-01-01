package workers

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestUHDTranscodeGeometry(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	for _, c := range []struct {
		source, profile, codec string
		w, h                   int
	}{
		{"3840x2160", "4k_h265", "hevc", 3840, 2160},
		{"2160x3840", "4k_h265", "hevc", 2160, 3840},
		{"2160x3840", "1080p_h264", "h264", 1080, 1920},
		{"1280x720", "4k_h265", "hevc", 1280, 720},
		{"5000x2500", "4k_h265", "hevc", 3840, 1920},
	} {
		t.Run(c.source+c.profile, func(t *testing.T) {
			dir := t.TempDir()
			src, dst := filepath.Join(dir, "src.mkv"), filepath.Join(dir, "out.mp4")
			ctx := context.Background()
			if b, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size="+c.source+":rate=25", "-frames:v", "2", "-c:v", "ffv1", src).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, b)
			}
			if _, err := defaultTranscodeExec(ctx, src, c.profile, dst); err != nil {
				t.Fatal(err)
			}
			meta, ok := probeVideoFFprobe(ctx, dst)
			if !ok || meta.Width != c.w || meta.Height != c.h || meta.Codec != c.codec {
				t.Fatalf("unexpected output %+v", meta)
			}
			if b, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-xerror", "-i", dst, "-f", "null", "-").CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, b)
			}
		})
	}
}
