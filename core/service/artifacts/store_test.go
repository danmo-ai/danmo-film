package artifacts_test

import (
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

func testEnvelope(t *testing.T, body map[string]any) *artifacts.Envelope {
	t.Helper()
	env, err := artifacts.NewEnvelope("production.character", "char_1", body, nil, nil, artifacts.Producer{Model: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func TestWriteOverwritesCurrentArtifact(t *testing.T) {
	store := artifacts.NewStore(t.TempDir())
	first := testEnvelope(t, map[string]any{"scope": "series", "name": "林晚", "look_refs": []any{}})
	ref, err := store.Write("lvs_1", first)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ArtifactID != "char_1" || loaded.Kind != "production.character" {
		t.Fatalf("loaded envelope: %#v", loaded)
	}
	second := testEnvelope(t, map[string]any{"scope": "series", "name": "林晚改", "look_refs": []any{}})
	if _, err := store.Write("lvs_1", second); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.Load(ref)
	if err != nil {
		t.Fatal(err)
	}
	if string(loaded.Body) == string(first.Body) {
		t.Fatal("second write must replace the current file")
	}
	path := filepath.Join(store.Root, "series", "lvs_1", "artifacts", "characters", "char_1.json")
	if _, err := store.Current("lvs_1", "production.character", "char_1"); err != nil {
		t.Fatalf("current: %v (%s)", err, path)
	}
}

func TestRejectsUnknownBodyField(t *testing.T) {
	store := artifacts.NewStore(t.TempDir())
	env := &artifacts.Envelope{
		Kind: "production.character", ArtifactID: "char_1",
		Body: []byte(`{"scope":"series","name":"林晚","look_refs":[],"forbidden":true}`),
	}
	if _, err := store.Write("lvs_1", env); err == nil {
		t.Fatal("unknown body fields must fail validation")
	}
}
