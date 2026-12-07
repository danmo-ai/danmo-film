package artifacts_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

func writeEntity(t *testing.T, store *artifacts.Store, seriesID, kind, id string, body map[string]any) {
	t.Helper()
	env, err := artifacts.NewEnvelope(kind, id, body, nil, nil, artifacts.Producer{Model: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Write(seriesID, env); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteEntityArchivesFilesAndReferenceAssets(t *testing.T) {
	workspace := t.TempDir()
	store := artifacts.NewStore(workspace)
	seriesID := "lvs_archive1"
	lookRef := map[string]any{
		"kind": "production.character_look", "series_id": seriesID, "artifact_id": "look_1",
	}
	writeEntity(t, store, seriesID, "production.character", "char_1", map[string]any{
		"scope": "series", "name": "陆沉",
		"look_refs":        []any{lookRef},
		"default_look_ref": lookRef,
		"identity_sheet": map[string]any{
			"views": []any{map[string]any{"angle": "front", "asset_id": "fas_identity"}},
		},
	})
	writeEntity(t, store, seriesID, "production.character_look", "look_1", map[string]any{
		"character_ref": refTo(seriesID, "production.character", "char_1"),
		"label":         "默认", "scope": "series",
		"reference_asset_id": "fas_look",
	})
	// Older UI payloads can contain extra body fields that no longer pass the
	// look contract. The archive must still move the file and its assets.
	lookPath := filepath.Join(workspace, "library", "series", seriesID, "entities", "character-looks", "look_1.json")
	rawLook, err := os.ReadFile(lookPath)
	if err != nil {
		t.Fatal(err)
	}
	var lookDoc map[string]any
	if err := json.Unmarshal(rawLook, &lookDoc); err != nil {
		t.Fatal(err)
	}
	lookBody, _ := lookDoc["body"].(map[string]any)
	lookBody["body"] = ""
	legacy, err := json.Marshal(lookDoc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lookPath, legacy, 0o644); err != nil {
		t.Fatal(err)
	}

	archived := []string{}
	backup, err := artifacts.DeleteEntity(workspace, seriesID, "production.character", "char_1", "wrong name",
		func(id, dest string) error { archived = append(archived, id); return nil })
	if err == nil || !strings.Contains(err.Error(), "confirmation name") {
		t.Fatalf("wrong confirmation must fail, got backup=%q err=%v", backup, err)
	}
	if len(archived) != 0 {
		t.Fatalf("nothing may be archived before confirmation matches: %v", archived)
	}

	backup, err = artifacts.DeleteEntity(workspace, seriesID, "production.character", "char_1", "陆沉",
		func(id, dest string) error {
			if !strings.Contains(dest, filepath.Join(".history")) || !strings.HasSuffix(dest, "assets") {
				t.Fatalf("assets must be archived into the history tree: %s", dest)
			}
			archived = append(archived, id)
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(archived)
	if strings.Join(archived, ",") != "fas_identity,fas_look" {
		t.Fatalf("archived assets = %v", archived)
	}

	backupRoot := filepath.Join(workspace, filepath.FromSlash(backup))
	for _, rel := range []string{"entity.json", filepath.Join("looks", "look_1.json"), "manifest.json"} {
		if _, err := os.Stat(filepath.Join(backupRoot, rel)); err != nil {
			t.Fatalf("backup is missing %s: %v", rel, err)
		}
	}
	live := filepath.Join(workspace, "library", "series", seriesID, "entities", "characters", "char_1.json")
	if _, err := os.Stat(live); !os.IsNotExist(err) {
		t.Fatalf("entity must leave the live tree, stat err = %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(backupRoot, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	assets, _ := manifest["assets"].([]any)
	if len(assets) != 2 {
		t.Fatalf("manifest assets = %v", manifest["assets"])
	}
}

func refTo(seriesID, kind, id string) map[string]any {
	return map[string]any{"kind": kind, "series_id": seriesID, "artifact_id": id}
}

func TestDeleteEntityKeepsAssetsStillUsedByAnotherEntity(t *testing.T) {
	workspace := t.TempDir()
	store := artifacts.NewStore(workspace)
	seriesID := "lvs_archive2"
	writeEntity(t, store, seriesID, "production.character", "char_1", map[string]any{
		"scope": "series", "name": "甲", "look_refs": []any{},
		"identity_sheet": map[string]any{
			"views": []any{map[string]any{"angle": "front", "asset_id": "fas_shared"}},
		},
	})
	writeEntity(t, store, seriesID, "production.character", "char_2", map[string]any{
		"scope": "series", "name": "乙", "look_refs": []any{},
		"identity_sheet": map[string]any{
			"views": []any{map[string]any{"angle": "front", "asset_id": "fas_shared"}},
		},
	})
	archived := []string{}
	backup, err := artifacts.DeleteEntity(workspace, seriesID, "production.character", "char_1", "甲",
		func(id, dest string) error { archived = append(archived, id); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(archived) != 0 {
		t.Fatalf("shared asset must stay in the gallery, archived = %v", archived)
	}
	raw, err := os.ReadFile(filepath.Join(workspace, filepath.FromSlash(backup), "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	sharedAssets, _ := manifest["shared_assets"].([]any)
	if len(sharedAssets) != 1 || sharedAssets[0] != "fas_shared" {
		t.Fatalf("shared_assets = %v", manifest["shared_assets"])
	}
}
