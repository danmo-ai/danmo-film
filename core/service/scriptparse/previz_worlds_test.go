package scriptparse_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

func TestPrevizWorldRegistryCreateAndList(t *testing.T) {
	workspace := t.TempDir()
	worlds, err := scriptparse.ListPrevizWorlds(workspace)
	if err != nil || len(worlds) != 0 {
		t.Fatalf("empty registry: %+v %v", worlds, err)
	}
	created, err := scriptparse.CreatePrevizWorld(workspace, "city_01")
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != "ready" || created.ContentHash == "" {
		t.Fatalf("blank-template world must be ready: %+v", created)
	}
	if _, err := os.Stat(created.Blend); err != nil {
		t.Fatalf("blank template blend missing: %v", err)
	}
	if _, err := os.Stat(created.Manifest); err != nil {
		t.Fatalf("world manifest missing: %v", err)
	}
	if _, err := scriptparse.CreatePrevizWorld(workspace, "../bad"); err == nil {
		t.Fatal("invalid world id accepted")
	}
	if _, err := scriptparse.CreatePrevizWorld(workspace, "city_01"); err == nil {
		t.Fatal("recreating a built world must fail")
	}
	worlds, err = scriptparse.ListPrevizWorlds(workspace)
	if err != nil || len(worlds) != 1 || worlds[0].Status != "ready" || worlds[0].ContentHash == "" {
		t.Fatalf("ready world not listed: %+v %v", worlds, err)
	}
}

func TestPrevizHandoffAllowsPendingWorldBinding(t *testing.T) {
	svc, seriesID, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	root, err := scriptparse.PrevizWorldDir(svc.Workspace, "pending_world")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	detail, err := svc.Series.Get(seriesID)
	if err != nil {
		t.Fatal(err)
	}
	state := map[string]any{}
	for key, value := range detail.State {
		state[key] = value
	}
	state["world_id"] = "pending_world"
	if _, err := svc.Series.Update(seriesID, nil, state); err != nil {
		t.Fatal(err)
	}
	handoff, err := svc.PrevizHandoff(episodeID, testMediaOptions(), true)
	if err != nil {
		t.Fatalf("empty world directory must not block handoff prepare: %v", err)
	}
	if handoff.World == nil || handoff.World.Compatibility != "pending" || handoff.World.Root != root {
		t.Fatalf("handoff must carry the empty world directory for the Agent: %+v", handoff.World)
	}
	if !handoff.Prepared {
		t.Fatal("pending world handoff should still prepare shot configs")
	}
	if _, err := os.Stat(filepath.Join(handoff.PrevizDir, "handoff.json")); err != nil {
		t.Fatalf("pending handoff not written: %v", err)
	}
}
