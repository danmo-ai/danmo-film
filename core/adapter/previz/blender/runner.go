package blender

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
)

type Runner struct {
	Executable string
	ScriptPath string
}

func (r Runner) RenderPreviz(ctx context.Context, manifestPath, outputDir string) error {
	exe := r.Executable
	if exe == "" {
		if fromEnv := os.Getenv("FILM_BLENDER_BIN"); fromEnv != "" {
			exe = fromEnv
		} else if runtime.GOOS == "darwin" {
			exe = "/Applications/Blender.app/Contents/MacOS/Blender"
		} else {
			exe = "blender"
		}
	}
	script := r.ScriptPath
	if script == "" {
		return fmt.Errorf("Blender previz script path is required")
	}
	absScript, err := filepath.Abs(script)
	if err != nil {
		return err
	}
	if _, err := os.Stat(absScript); err != nil {
		return err
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return err
	}
	// Blender 5.3's argument parser is safest with an explicit argv assigned in
	// python-expr; it also makes the invocation independent of wrapper scripts.
	expr := "import sys; sys.argv=['spatial_previz.py'," + strconv.Quote(manifestPath) + ",'-o'," + strconv.Quote(outputDir) + "]; exec(compile(open(" + strconv.Quote(absScript) + ").read(),'spatial_previz.py','exec'))"
	logFile, err := os.Create(filepath.Join(outputDir, "render.log"))
	if err != nil {
		return err
	}
	defer logFile.Close()
	cmd := exec.CommandContext(ctx, exe, "-b", "--python-expr", expr)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Blender previz render: %w", err)
	}
	return nil
}
