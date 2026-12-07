package assemble

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// The continuation frame must be a real, usable picture: measured position,
// and a black tail frame is rejected instead of becoming the next first frame.
func TestContinuationFrameExtractionAndQualityGate(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	dir := t.TempDir()
	clip := filepath.Join(dir, "clip.mp4")
	if out, err := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=24:duration=2",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", clip).CombinedOutput(); err != nil {
		t.Fatalf("clip: %v: %s", err, out)
	}
	duration, err := ProbeMediaDuration(clip)
	if err != nil || duration < 1.9 {
		t.Fatalf("probe = %v, %v", duration, err)
	}
	frame := filepath.Join(dir, "frame.png")
	if err := ExtractFrameAt(clip, frame, duration-1.0/12.0); err != nil {
		t.Fatal(err)
	}
	if err := CheckFrameUsable(frame); err != nil {
		t.Fatalf("a normal frame must pass the quality gate: %v", err)
	}

	black := filepath.Join(dir, "black.mp4")
	if out, err := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=black:size=320x240:rate=24:duration=1",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", black).CombinedOutput(); err != nil {
		t.Fatalf("black clip: %v: %s", err, out)
	}
	blackFrame := filepath.Join(dir, "black.png")
	if err := ExtractLastFrame(black, blackFrame); err != nil {
		t.Fatal(err)
	}
	if err := CheckFrameUsable(blackFrame); err == nil {
		t.Fatal("a black tail frame must be rejected")
	}
}
