package assemble

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func RequireFFmpeg() (string, error) {
	exe, err := exec.LookPath("ffmpeg")
	if err != nil {
		return "", fmt.Errorf("ffmpeg not found on PATH (required to assemble long-video segments)")
	}
	return exe, nil
}

// StitchOptions controls delivery encode. Empty = stream-copy concat (fast draft / animatic).
type StitchOptions struct {
	Reencode     bool
	Width        int
	Height       int
	FPS          float64
	VideoBitrate string
	AudioBitrate string
	Loudnorm     bool
}

func StitchSegmentPaths(segmentPaths []string, output string, overlapFrames int, fps float64) error {
	return StitchSegmentPathsWithOptions(segmentPaths, output, overlapFrames, fps, StitchOptions{})
}

func StitchSegmentPathsWithOptions(segmentPaths []string, output string, overlapFrames int, fps float64, opt StitchOptions) error {
	_, _ = overlapFrames, fps
	if len(segmentPaths) == 0 {
		return fmt.Errorf("assemble: no segment videos")
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	if len(segmentPaths) == 1 && !opt.Reencode {
		return copyFile(segmentPaths[0], output)
	}
	ffmpeg, err := RequireFFmpeg()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "film_stitch_*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	listPath := filepath.Join(tmp, "concat.txt")
	var lines []string
	for _, p := range segmentPaths {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("assemble: missing segment file %s", p)
		}
		abs, _ := filepath.Abs(p)
		esc := strings.ReplaceAll(abs, "'", `'\''`)
		lines = append(lines, "file '"+esc+"'")
	}
	if err := os.WriteFile(listPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	args := []string{"-y", "-hide_banner", "-loglevel", "error",
		"-f", "concat", "-safe", "0", "-i", listPath}
	if opt.Reencode {
		vBitrate := opt.VideoBitrate
		if vBitrate == "" {
			vBitrate = "5M"
		}
		aBitrate := opt.AudioBitrate
		if aBitrate == "" {
			aBitrate = "192k"
		}
		scale := "scale=trunc(iw/2)*2:trunc(ih/2)*2"
		if opt.Width > 0 && opt.Height > 0 {
			scale = fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2",
				opt.Width, opt.Height, opt.Width, opt.Height)
		}
		vf := scale
		if opt.FPS > 0 {
			vf = fmt.Sprintf("%s,fps=%.3f", vf, opt.FPS)
		}
		args = append(args, "-vf", vf, "-c:v", "libx264", "-preset", "medium", "-b:v", vBitrate)
		if opt.Loudnorm {
			args = append(args, "-af", "loudnorm=I=-14:TP=-1.5:LRA=11")
		}
		args = append(args, "-c:a", "aac", "-b:a", aBitrate, output)
	} else {
		args = append(args, "-c", "copy", output)
	}
	cmd := exec.Command(ffmpeg, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg stitch failed: %s", truncate(string(out), 800))
	}
	if _, err := os.Stat(output); err != nil {
		return fmt.Errorf("assemble: output missing after ffmpeg: %s", output)
	}
	return nil
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
