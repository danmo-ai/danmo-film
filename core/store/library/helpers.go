package library

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Root is <workspace>/library. Every authoritative document is a plain JSON
// file; there are no versions, manifests, current pointers or journals.
const shared = "_shared"

func newID(prefix string, n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return prefix + time.Now().UTC().Format("20060102150405.000000000")
	}
	return prefix + hex.EncodeToString(buf)
}

func nowLocal() string { return time.Now().Format(time.RFC3339Nano) }

func atomicWrite(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, append(raw, '\n'))
}

func readJSON(path string, value any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, value)
}

func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func safeID(value string) error {
	if strings.TrimSpace(value) == "" || strings.Contains(value, "/") || strings.Contains(value, "..") {
		return fmt.Errorf("invalid identifier %q", value)
	}
	return nil
}

func seriesRoot(root, seriesID string) string {
	if strings.TrimSpace(seriesID) == "" {
		return filepath.Join(root, shared)
	}
	return filepath.Join(root, "series", seriesID)
}

func intValue(v any, fallback int) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	case string:
		var i int
		_, _ = fmt.Sscanf(strings.TrimSpace(n), "%d", &i)
		if i == 0 {
			return fallback
		}
		return i
	default:
		return fallback
	}
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

func summaryStats(state map[string]any) (shots, segments int, hasFinal bool) {
	shots = intValue(state["shot_count"], 0)
	segments = intValue(state["segment_count"], 0)
	hasFinal = text(state["final_asset_id"]) != ""
	return
}
