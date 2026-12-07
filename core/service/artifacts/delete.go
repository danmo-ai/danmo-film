package artifacts

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DeleteEntity archives one series-scope entity (and its owned looks) under
// library/.history/<timestamp>/<seriesID>/. The current file is removed from
// the live tree; nothing is hard-deleted.
func DeleteEntity(workspace, seriesID, kind, artifactID, confirmName string, archiveAsset func(id, destDir string) error) (string, error) {
	store := NewStore(workspace)
	ref := Ref{Kind: kind, SeriesID: seriesID, ArtifactID: artifactID}
	envelope, err := store.Load(ref)
	if err != nil {
		return "", err
	}
	var body map[string]any
	if err := json.Unmarshal(envelope.Body, &body); err != nil {
		return "", fmt.Errorf("decode entity body: %w", err)
	}
	name, _ := body["name"].(string)
	name = strings.TrimSpace(name)
	expected := name
	if expected == "" {
		expected = artifactID
	}
	if strings.TrimSpace(confirmName) != expected {
		return "", fmt.Errorf("confirmation name does not match %q", expected)
	}
	collection, err := entityCollection(kind)
	if err != nil {
		return "", err
	}
	stamp := time.Now().Format("20060102-150405.000000000")
	backupRoot := filepath.Join(workspace, "library", ".history", stamp, seriesID, collection, artifactID)
	if err := os.MkdirAll(filepath.Join(backupRoot, "looks"), 0o755); err != nil {
		return "", err
	}
	assetIDs := dedupeStrings(collectAssetIDs(body))
	looks := []Ref{}
	for _, raw := range lookRefsFromBody(envelope.Body) {
		// Read the look file directly. Older UI writes may not satisfy the
		// current body contract, but the file and its reference images still
		// belong to the deleted entity and must be archived.
		root, err := store.entityRoot(seriesID, raw.Kind, raw.ArtifactID)
		if err != nil {
			continue
		}
		file, err := os.ReadFile(filepath.Join(root, raw.ArtifactID+".json"))
		if err != nil {
			continue
		}
		var document any
		if json.Unmarshal(file, &document) == nil {
			assetIDs = append(assetIDs, collectAssetIDs(document)...)
		}
		looks = append(looks, raw)
	}
	assetIDs = dedupeStrings(assetIDs)
	entityFile := filepath.Join(workspace, "library", "series", seriesID, "entities", collection, artifactID+".json")
	exclude := map[string]bool{entityFile: true}
	for _, look := range looks {
		root, err := store.entityRoot(seriesID, look.Kind, look.ArtifactID)
		if err != nil {
			continue
		}
		exclude[filepath.Join(root, look.ArtifactID+".json")] = true
	}
	shared := sharedAssetIDs(workspace, seriesID, assetIDs, exclude)
	archivedAssets := []string{}
	if archiveAsset != nil {
		for _, id := range assetIDs {
			if shared[id] {
				continue
			}
			if err := archiveAsset(id, filepath.Join(backupRoot, "assets")); err != nil {
				return "", err
			}
			archivedAssets = append(archivedAssets, id)
		}
	}
	sharedAssets := []string{}
	for _, id := range assetIDs {
		if shared[id] {
			sharedAssets = append(sharedAssets, id)
		}
	}
	moved := []string{}
	moveEntity := func(sourceKind, sourceID, destName string) error {
		root, err := store.entityRoot(seriesID, sourceKind, sourceID)
		if err != nil {
			return err
		}
		src := filepath.Join(root, sourceID+".json")
		dst := filepath.Join(backupRoot, destName)
		if err := moveFile(src, dst); err != nil {
			return err
		}
		rel, _ := filepath.Rel(workspace, dst)
		moved = append(moved, filepath.ToSlash(rel))
		return nil
	}
	if err := moveEntity(kind, artifactID, "entity.json"); err != nil {
		return "", err
	}
	for _, look := range looks {
		if err := moveEntity(look.Kind, look.ArtifactID, filepath.Join("looks", look.ArtifactID+".json")); err != nil {
			return "", err
		}
	}
	manifest := map[string]any{
		"kind": kind, "artifact_id": artifactID, "name": expected, "collection": collection,
		"deleted_at": time.Now().Format(time.RFC3339Nano), "files": moved,
		"assets": archivedAssets, "shared_assets": sharedAssets,
	}
	raw, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(backupRoot, "manifest.json"), append(raw, '\n'), 0o644); err != nil {
		return "", err
	}
	rel, _ := filepath.Rel(workspace, backupRoot)
	return filepath.ToSlash(rel), nil
}

func entityCollection(kind string) (string, error) {
	k, ok := KindFor(kind)
	if !ok {
		return "", fmt.Errorf("unsupported entity kind %q", kind)
	}
	switch kind {
	case "production.character", "production.character_look", "production.location",
		"production.location_look", "production.prop":
		return k.Collection, nil
	}
	return "", fmt.Errorf("%s is not a deletable entity kind", kind)
}

func moveFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, raw, 0o644); err != nil {
		return err
	}
	return os.Remove(src)
}

// lookRefsFromBody reads look references from their stored shape. Entity
// look refs carry only kind/series_id/artifact_id, so the generic ref walker
// (which expects version and hash) does not see them.
func lookRefsFromBody(raw json.RawMessage) []Ref {
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil {
		return nil
	}
	out := []Ref{}
	seen := map[string]bool{}
	appendRef := func(value any) {
		m, _ := value.(map[string]any)
		if m == nil {
			return
		}
		kind, _ := m["kind"].(string)
		if kind != "production.character_look" && kind != "production.location_look" {
			return
		}
		seriesID, _ := m["series_id"].(string)
		artifactID, _ := m["artifact_id"].(string)
		if seriesID == "" || artifactID == "" {
			return
		}
		key := kind + "/" + artifactID
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, Ref{Kind: kind, SeriesID: seriesID, ArtifactID: artifactID})
	}
	if rows, ok := body["look_refs"].([]any); ok {
		for _, row := range rows {
			appendRef(row)
		}
	}
	appendRef(body["default_look_ref"])
	return out
}

// sharedAssetIDs marks assets still referenced by another live file in the
// series. Imported gallery images can belong to more than one entity, so only
// unshared reference images leave the gallery with the deleted entity.
func sharedAssetIDs(workspace, seriesID string, assetIDs []string, exclude map[string]bool) map[string]bool {
	shared := map[string]bool{}
	if len(assetIDs) == 0 {
		return shared
	}
	seriesRoot := filepath.Join(workspace, "library", "series", seriesID)
	for _, dir := range []string{"entities", "artifacts", "seasons"} {
		root := filepath.Join(seriesRoot, dir)
		_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry == nil || entry.IsDir() || !strings.HasSuffix(path, ".json") || exclude[path] {
				return nil
			}
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil
			}
			for _, id := range assetIDs {
				if !shared[id] && strings.Contains(string(raw), id) {
					shared[id] = true
				}
			}
			return nil
		})
	}
	return shared
}

func collectAssetIDs(value any) []string {
	out := []string{}
	switch v := value.(type) {
	case string:
		if strings.HasPrefix(v, "fas_") {
			out = append(out, v)
		}
	case map[string]any:
		for _, child := range v {
			out = append(out, collectAssetIDs(child)...)
		}
	case []any:
		for _, child := range v {
			out = append(out, collectAssetIDs(child)...)
		}
	}
	return out
}

func dedupeStrings(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}
