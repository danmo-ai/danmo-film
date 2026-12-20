package scriptparse

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

// PrevizWorld identifies a shared, read-only Blender world bound by series.
type PrevizWorld struct {
	WorldID         string   `json:"world_id"`
	Root            string   `json:"root"`
	Blend           string   `json:"blend"`
	Manifest        string   `json:"manifest,omitempty"`
	ReadOnly        bool     `json:"read_only"`
	Version         string   `json:"version"`
	ContentHash     string   `json:"content_hash"`
	Compatibility   string   `json:"compatibility"` // verified | unverified
	MissingEntities []string `json:"missing_entities,omitempty"`
}

var previzIDRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func ValidatePrevizID(id string) error {
	if !previzIDRE.MatchString(id) || strings.Contains(id, "..") {
		return fmt.Errorf("invalid previz id %q; use 1-64 letters, digits, dot, underscore or dash", id)
	}
	return nil
}

func PrevizWorldDir(workspace, worldID string) (string, error) {
	if err := ValidatePrevizID(worldID); err != nil {
		return "", err
	}
	return filepath.Join(workspace, "worlds", worldID), nil
}

func previzEpisodeDir(workspace, seriesID string, seasonNumber int, episodeID string) (string, error) {
	if err := ValidatePrevizID(seriesID); err != nil {
		return "", err
	}
	if err := ValidatePrevizID(episodeID); err != nil {
		return "", err
	}
	if seasonNumber < 1 {
		seasonNumber = 1
	}
	return filepath.Join(workspace, "library", "series", seriesID, "seasons", fmt.Sprintf("%02d", seasonNumber), "episodes", episodeID, "previz"), nil
}

func previzShotDir(episodePrevizDir, groupID string) (string, error) {
	if err := ValidatePrevizID(groupID); err != nil {
		return "", err
	}
	return filepath.Join(episodePrevizDir, "shots", groupID), nil
}

func hashPrevizFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func readPrevizWorldHeader(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	header := make([]byte, 7)
	if _, err := io.ReadFull(file, header); err != nil {
		return fmt.Errorf("%s is not a Blender file", path)
	}
	isZstd := header[0] == 0x28 && header[1] == 0xb5 && header[2] == 0x2f && header[3] == 0xfd
	if string(header) != "BLENDER" && !(header[0] == 0x1f && header[1] == 0x8b) && !isZstd {
		return fmt.Errorf("%s is not a Blender file", path)
	}
	return nil
}

type previzWorldManifest struct {
	Version     string `json:"version"`
	ContentHash string `json:"content_hash"`
	Entities    []struct {
		EntityID string `json:"entity_id"`
		Name     string `json:"name"`
	} `json:"entities"`
	Components []struct {
		ComponentID string `json:"component_id"`
		Name        string `json:"name"`
	} `json:"components"`
	Anchors []struct {
		AnchorID string `json:"anchor_id"`
		Name     string `json:"name"`
	} `json:"anchors"`
}

func PrevizWorldFromSeries(workspace string, detail *port.SeriesDetail, spaces []SceneSpace) (*PrevizWorld, error) {
	if detail == nil {
		return nil, nil
	}
	worldID := stateText(detail.State["world_id"])
	if worldID == "" {
		return nil, nil
	}
	root, err := PrevizWorldDir(workspace, worldID)
	if err != nil {
		return nil, err
	}
	blend := filepath.Join(root, "world.blend")
	if _, err := os.Stat(root); err != nil {
		return nil, fmt.Errorf("bound world %s directory is missing: %w", worldID, err)
	}
	if _, err := os.Stat(blend); os.IsNotExist(err) {
		return &PrevizWorld{
			WorldID: worldID, Root: root, Blend: blend, ReadOnly: false,
			Compatibility: "pending",
		}, nil
	} else if err != nil {
		return nil, err
	}
	if err := readPrevizWorldHeader(blend); err != nil {
		return nil, fmt.Errorf("bound world %s is invalid: %w", worldID, err)
	}
	hash, err := hashPrevizFile(blend)
	if err != nil {
		return nil, err
	}
	world := &PrevizWorld{
		WorldID: worldID, Root: root, Blend: blend, ReadOnly: true,
		Version: hash, ContentHash: hash, Compatibility: "unverified",
	}
	manifestPath := filepath.Join(root, "world.json")
	if _, err := os.Stat(manifestPath); err != nil {
		if os.IsNotExist(err) {
			return world, nil
		}
		return nil, fmt.Errorf("stat world manifest %s: %w", manifestPath, err)
	}
	world.Manifest = manifestPath
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	var manifest previzWorldManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("world manifest %s is invalid: %w", manifestPath, err)
	}
	if manifest.ContentHash != "" && manifest.ContentHash != hash {
		return nil, fmt.Errorf("world %s content hash changed; rebind or rebuild the world before previz", worldID)
	}
	if manifest.Version != "" {
		world.Version = manifest.Version
	}
	allowed := map[string]bool{}
	allow := func(id, name string) {
		if id != "" {
			allowed[id] = true
		}
		if name != "" {
			allowed[name] = true
		}
	}
	for _, entity := range manifest.Entities {
		allow(entity.EntityID, entity.Name)
	}
	for _, component := range manifest.Components {
		allow(component.ComponentID, component.Name)
	}
	for _, anchor := range manifest.Anchors {
		allow(anchor.AnchorID, anchor.Name)
	}
	var missing []string
	missingSeen := map[string]bool{}
	for _, space := range spaces {
		for _, entity := range space.Entities {
			if entity.EntityID != "" && !allowed[entity.EntityID] && !allowed[entity.Name] && !missingSeen[entity.EntityID] {
				missing = append(missing, entity.EntityID)
				missingSeen[entity.EntityID] = true
			}
		}
	}
	if len(missing) > 0 {
		world.MissingEntities = missing
		return world, fmt.Errorf("world %s does not contain SceneSpace entities: %s", worldID, strings.Join(missing, ","))
	}
	world.Compatibility = "verified"
	return world, nil
}

func writePrevizJSON(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".previz_*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
