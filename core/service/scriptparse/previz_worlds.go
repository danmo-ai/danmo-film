package scriptparse

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

//go:embed templates/blank_world.blend
var blankWorldTemplate []byte

// PrevizWorldSummary is the registry view of a shared world directory. Film
// only manages the directory and manifest; the external Agent builds world.blend.
type PrevizWorldSummary struct {
	WorldID       string `json:"world_id"`
	Root          string `json:"root"`
	Blend         string `json:"blend"`
	Manifest      string `json:"manifest,omitempty"`
	Status        string `json:"status"` // pending | ready | invalid | stale
	ContentHash   string `json:"content_hash,omitempty"`
	Version       string `json:"version,omitempty"`
	Compatibility string `json:"compatibility,omitempty"`
	UpdatedAt     string `json:"updated_at,omitempty"`
}

func ListPrevizWorlds(workspace string) ([]PrevizWorldSummary, error) {
	root := filepath.Join(workspace, "worlds")
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return []PrevizWorldSummary{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]PrevizWorldSummary, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || ValidatePrevizID(entry.Name()) != nil {
			continue
		}
		out = append(out, previzWorldSummary(workspace, entry.Name()))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].WorldID < out[j].WorldID })
	return out, nil
}

func CreatePrevizWorld(workspace, worldID string) (*PrevizWorldSummary, error) {
	root, err := PrevizWorldDir(workspace, worldID)
	if err != nil {
		return nil, err
	}
	blend := filepath.Join(root, "world.blend")
	if _, err := os.Stat(blend); err == nil {
		return nil, fmt.Errorf("world %s already has world.blend; manage the existing world instead of recreating it", worldID)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(blend, blankWorldTemplate, 0o644); err != nil {
		return nil, err
	}
	manifest := filepath.Join(root, "world.json")
	if _, err := os.Stat(manifest); os.IsNotExist(err) {
		skeleton := map[string]any{
			"world_id":   worldID,
			"status":     "pending_build",
			"version":    "0",
			"entities":   []any{},
			"components": []any{},
			"anchors":    []any{},
			"created_at": time.Now().UTC().Format(time.RFC3339),
			"build_note": "A blank Blender project is copied on creation. The external white-model Agent builds the world inside it and rewrites this manifest with entities/anchors/content_hash.",
		}
		if err := writePrevizJSON(manifest, skeleton); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	summary := previzWorldSummary(workspace, worldID)
	return &summary, nil
}

func previzWorldSummary(workspace, worldID string) PrevizWorldSummary {
	root, _ := PrevizWorldDir(workspace, worldID)
	blend := filepath.Join(root, "world.blend")
	manifest := filepath.Join(root, "world.json")
	summary := PrevizWorldSummary{
		WorldID: worldID, Root: root, Blend: blend, Status: "pending",
	}
	if info, err := os.Stat(manifest); err == nil {
		summary.Manifest = manifest
		summary.UpdatedAt = info.ModTime().UTC().Format(time.RFC3339)
	}
	if _, err := os.Stat(blend); err != nil {
		return summary
	}
	if err := readPrevizWorldHeader(blend); err != nil {
		summary.Status = "invalid"
		return summary
	}
	hash, err := hashPrevizFile(blend)
	if err != nil {
		summary.Status = "invalid"
		return summary
	}
	summary.Status = "ready"
	summary.ContentHash = hash
	summary.Version = hash
	if data, err := os.ReadFile(manifest); err == nil {
		var row previzWorldManifest
		if json.Unmarshal(data, &row) == nil {
			if row.Version != "" {
				summary.Version = row.Version
			}
			if row.ContentHash != "" && row.ContentHash != hash {
				summary.Status = "stale"
			}
			if len(row.Entities)+len(row.Components)+len(row.Anchors) > 0 {
				summary.Compatibility = "declared"
			} else {
				summary.Compatibility = "unverified"
			}
		}
	}
	return summary
}
