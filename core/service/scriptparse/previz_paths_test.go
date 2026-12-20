package scriptparse

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

func TestPrevizWorldCompatibilityRejectsMissingEntity(t *testing.T) {
	workspace := t.TempDir()
	worldDir, err := PrevizWorldDir(workspace, "city")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(worldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worldDir, "world.blend"), []byte("BLENDER fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(map[string]any{"version": "1.0.0", "entities": []map[string]string{{"entity_id": "known", "name": "Known"}}})
	if err := os.WriteFile(filepath.Join(worldDir, "world.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = PrevizWorldFromSeries(workspace, &port.SeriesDetail{State: map[string]any{"world_id": "city"}}, []SceneSpace{{SpaceID: "s1", Entities: []SpaceEntity{{EntityID: "missing", Name: "Missing"}}}})
	if err == nil {
		t.Fatal("world/SceneSpace entity mismatch must fail")
	}
}
