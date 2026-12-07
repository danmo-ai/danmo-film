package assemble

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// TranscodeBrowserPreview writes a VP8/WebM proxy for Chromium builds that do
// not ship the proprietary H.264 decoder. The source asset is never modified.
func TranscodeBrowserPreview(input, output string) error {
	if input == "" || output == "" {
		return fmt.Errorf("assemble: preview input and output required")
	}
	if _, err := os.Stat(input); err != nil {
		return fmt.Errorf("assemble: preview source missing: %w", err)
	}
	ffmpeg, err := RequireFFmpeg()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	cmd := exec.Command(ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
		"-i", input,
		"-vf", "scale='min(960,iw)':'min(960,ih)':force_original_aspect_ratio=decrease",
		"-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "5", "-b:v", "2M",
		"-c:a", "libopus", "-b:a", "96k", output)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg browser preview failed: %s", truncate(strings.TrimSpace(string(out)), 800))
	}
	if _, err := os.Stat(output); err != nil {
		return fmt.Errorf("assemble: preview output missing: %s", output)
	}
	return nil
}
