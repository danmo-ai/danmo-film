package assemble

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
)

// ExtractLastFrame writes the last video frame to outImagePath (PNG).
func ExtractLastFrame(videoPath, outImagePath string) error {
	if videoPath == "" {
		return fmt.Errorf("assemble: empty video path")
	}
	if _, err := os.Stat(videoPath); err != nil {
		return fmt.Errorf("assemble: video missing: %w", err)
	}
	ffmpeg, err := RequireFFmpeg()
	if err != nil {
		return err
	}
	cmd := exec.Command(ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
		"-sseof", "-0.05", "-i", videoPath, "-frames:v", "1", outImagePath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg extract last frame failed: %s", truncate(string(out), 800))
	}
	if _, err := os.Stat(outImagePath); err != nil {
		return fmt.Errorf("assemble: last frame output missing: %s", outImagePath)
	}
	return nil
}

// ExtractFrameAt writes the frame at (or just before) the given second to a PNG.
func ExtractFrameAt(videoPath, outImagePath string, at float64) error {
	if videoPath == "" {
		return fmt.Errorf("assemble: empty video path")
	}
	if _, err := os.Stat(videoPath); err != nil {
		return fmt.Errorf("assemble: video missing: %w", err)
	}
	ffmpeg, err := RequireFFmpeg()
	if err != nil {
		return err
	}
	if at < 0 {
		at = 0
	}
	cmd := exec.Command(ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
		"-ss", fmt.Sprintf("%.3f", at), "-i", videoPath, "-frames:v", "1", outImagePath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg extract frame at %.3fs failed: %s", at, truncate(string(out), 800))
	}
	if _, err := os.Stat(outImagePath); err != nil {
		return fmt.Errorf("assemble: frame output missing: %s", outImagePath)
	}
	return nil
}

// CheckFrameUsable rejects a continuation frame that cannot condition a shot.
// A black, blown-out or empty tail frame carries no blocking, lighting or
// composition, and silently using it as a first frame breaks the whole seam.
func CheckFrameUsable(imagePath string) error {
	ffmpeg, err := RequireFFmpeg()
	if err != nil {
		return err
	}
	cmd := exec.Command(ffmpeg, "-hide_banner", "-i", imagePath,
		"-vf", "signalstats,metadata=print:key=lavfi.signalstats.YAVG", "-f", "null", "-")
	out, _ := cmd.CombinedOutput()
	match := frameLuminanceRe.FindStringSubmatch(string(out))
	if len(match) != 2 {
		return fmt.Errorf("assemble: cannot measure continuation frame luminance: %s", truncate(string(out), 300))
	}
	luminance, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return fmt.Errorf("assemble: invalid frame luminance %q", match[1])
	}
	// Video is usually limited range: black sits at Y=16 and white at Y=235.
	if luminance < 24 || luminance > 235 {
		return fmt.Errorf("assemble: continuation frame is black or blown out (mean luminance %.1f); re-take the upstream group or bind an explicit first frame", luminance)
	}
	return nil
}

var frameLuminanceRe = regexp.MustCompile(`lavfi\.signalstats\.YAVG=([0-9.]+)`)
