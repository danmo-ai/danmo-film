package assemble

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// ExtractTailClip cuts the final seconds of a video into a standalone clip.
// It re-encodes so the clip starts on an exact frame boundary instead of the
// previous keyframe, which keeps a continuation segment visually continuous.
func ExtractTailClip(videoPath, outPath string, seconds float64) error {
	if videoPath == "" {
		return fmt.Errorf("assemble: empty video path")
	}
	if _, err := os.Stat(videoPath); err != nil {
		return fmt.Errorf("assemble: video missing: %w", err)
	}
	if seconds <= 0 {
		return fmt.Errorf("assemble: tail clip duration must be positive")
	}
	ffmpeg, err := RequireFFmpeg()
	if err != nil {
		return err
	}
	dur := fmt.Sprintf("%.3f", seconds)
	cmd := exec.Command(ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
		"-sseof", "-"+dur, "-i", videoPath,
		"-t", dur, "-avoid_negative_ts", "make_zero",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "18",
		"-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", outPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg extract tail clip failed: %s", truncate(strings.TrimSpace(string(out)), 800))
	}
	if _, err := os.Stat(outPath); err != nil {
		return fmt.Errorf("assemble: tail clip output missing: %s", outPath)
	}
	return nil
}
