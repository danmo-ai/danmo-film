package scriptparse

import "testing"

// Only the changed scenes are regenerated; the unchanged ones keep their shots.
func TestReuseUnchangedScenesNarrowsGeneration(t *testing.T) {
	previous := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion, VersionID: "v1", SourceHash: "hash-a",
		SceneIndex: []SceneIndexEntry{
			{SceneID: "S001", SourceHash: "hash-scene-1"},
			{SceneID: "S002", SourceHash: "hash-scene-2"},
		},
		SceneArtifacts: map[string]*SceneArtifact{
			"S001": {SceneID: "S001"},
			"S002": {SceneID: "S002"},
		},
		ShotList: []ShotListItem{
			{ShotID: "S001_SH01", SceneID: "S001", DurationSec: 5},
			{ShotID: "S002_SH01", SceneID: "S002", DurationSec: 5},
		},
	}
	current := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion, VersionID: "v2",
		SceneIndex: []SceneIndexEntry{
			{SceneID: "S001", SourceHash: "hash-scene-1"},
			{SceneID: "S002", SourceHash: "hash-scene-2"},
		},
		SceneArtifacts: map[string]*SceneArtifact{},
	}
	opts := ProductionRunOptions{}
	reuseUnchangedScenes(previous, current, &opts)
	if opts.OnlySceneIDs == nil || len(opts.OnlySceneIDs) != 0 {
		t.Fatalf("nothing changed: the generation set must be explicitly empty, got %v", opts.OnlySceneIDs)
	}
	if len(current.ShotList) != 2 || current.SceneArtifacts["S002"] == nil {
		t.Fatalf("the unchanged content must be carried: %+v", current.ShotList)
	}
	for _, sh := range current.ShotList {
		if sh.PlanVersion != "v2" || sh.InputManifestHash == "" {
			t.Fatalf("the carried shots must be re-stamped onto the current version: %+v", sh)
		}
	}

	// Change one scene: only that scene is sent to the model.
	current.SceneIndex[1].SourceHash = "hash-scene-2-edited"
	current.ShotList = nil
	opts = ProductionRunOptions{}
	reuseUnchangedScenes(previous, current, &opts)
	if len(opts.OnlySceneIDs) != 1 || opts.OnlySceneIDs[0] != "S002" {
		t.Fatalf("only the edited scene may be regenerated, got %v", opts.OnlySceneIDs)
	}
	if len(current.ShotList) != 1 || current.ShotList[0].ShotID != "S001_SH01" {
		t.Fatalf("the unchanged scene's shots must be carried: %+v", current.ShotList)
	}
}
