package assemble

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// ProbeMediaDuration measures a media container's real duration with ffprobe.
// Every consumer that positions media on a timeline must use this measured
// value rather than a planned duration.
func ProbeMediaDuration(path string) (float64, error) {
	exe, err := exec.LookPath("ffprobe")
	if err != nil {
		return 0, fmt.Errorf("ffprobe not found: %w", err)
	}
	out, err := exec.Command(exe, "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path).Output()
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
}
