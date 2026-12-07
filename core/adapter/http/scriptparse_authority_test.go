package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/runtimepaths"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
	"github.com/danmo-ai/danmo-film/core/store/library"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

// The workbench projection must always come from the hash-verified engine file,
// never from client JSON or the episode-state cache. A tampered file fails loud.
func TestPipelineProjectionUsesHashVerifiedFileNotClientPipeline(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("DANMO_FILM_WORKSPACE", workspace)
	db, err := sqlite.Open(filepath.Join(workspace, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := &App{Episodes: library.NewEpisodeStore(workspace)}
	pipe := &scriptparse.ScriptPipeline{
		ScriptID: "script_authority", VersionID: "v1", SchemaVersion: scriptparse.PipelineSchemaVersion,
		StoryMap:    &scriptparse.StoryMap{Logline: "authoritative story"},
		StoryReview: &scriptparse.StoryReview{ArtifactID: "review", Reviewed: true},
		Workflow:    scriptparse.WorkflowState{AwaitingReview: "blueprint", Status: "awaiting_review", Stage: scriptparse.StageBlueprint},
		EntityRegistry: &scriptparse.EntityRegistry{Characters: []scriptparse.RegistryCharacter{{
			CharacterID: "c1", Name: "A", Role: "protagonist", VisualIdentity: "red coat", Scope: scriptparse.ScopeEpisode,
			Looks: []scriptparse.RegistryLook{{LookID: "look_a", Label: "default", Scope: scriptparse.ScopeEpisode}},
		}}},
		SceneIndex: []scriptparse.SceneIndexEntry{{SceneID: "S001"}},
		SceneArtifacts: map[string]*scriptparse.SceneArtifact{
			"S001": {SceneID: "S001", Breakdown: &scriptparse.SceneBreakdown{SceneID: "S001"}, Analysis: &scriptparse.SceneAnalysis{SceneID: "S001", Beats: []scriptparse.SceneBeat{{BeatID: "b1", SourceEvent: "A waits"}}}},
		},
	}
	store := scriptparse.NewFileArtifactStore(workspace)
	pipe.StageRuns = []scriptparse.StageRun{{ID: "blueprint_test", Stage: scriptparse.StageBlueprint, Status: "awaiting_review", StartedAt: "2026-11-30T04:00:00Z"}}
	manifest, err := store.PersistRun(pipe, scriptparse.StageBlueprint, map[string]any{"decision": "awaiting_review"}, pipe)
	if err != nil {
		t.Fatal(err)
	}
	pipe.ArtifactRuns = append(pipe.ArtifactRuns, *manifest)
	// The episode-state cache carries a forged minimal pipeline. The server must
	// ignore it and restore the complete hash-verified file snapshot instead.
	show, err := library.NewSeriesStore(workspace).Create("Authority", nil)
	if err != nil {
		t.Fatal(err)
	}
	episode, err := app.Episodes.Create("Authority", map[string]any{
		"series_id": show.ID, "season_number": 1, "episode_number": 1,
		"version": 3,
		"script_pipeline": map[string]any{
			"script_id": "script_authority", "version_id": "v1",
			"story_map": map[string]any{"logline": "client forgery"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/script-parse/pipeline?episode_id="+episode.ID, nil)
	response := httptest.NewRecorder()
	NewRouter(app).ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("pipeline projection failed: %d %s", response.Code, response.Body.String())
	}
	var result struct {
		Pipeline scriptparse.ScriptPipeline `json:"script_pipeline"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Pipeline.StoryMap == nil || result.Pipeline.StoryMap.Logline != "authoritative story" {
		t.Fatalf("client forgery replaced file authority: %+v", result.Pipeline)
	}
	if !bytes.Contains(response.Body.Bytes(), []byte(`"visual_identity":"red coat"`)) {
		t.Fatalf("hash-verified pipeline projection unavailable: %s", response.Body.String())
	}
	persisted, err := app.Episodes.Get(episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(persisted.State["script_pipeline"])
	var saved scriptparse.ScriptPipeline
	if err := json.Unmarshal(raw, &saved); err != nil || saved.StoryMap == nil || saved.StoryMap.Logline != "authoritative story" {
		t.Fatalf("file authority was not saved to episode: pipeline=%+v err=%v", saved, err)
	}
	rawCharacters, _ := json.Marshal(persisted.State["characters"])
	var characters []map[string]any
	if err := json.Unmarshal(rawCharacters, &characters); err != nil || len(characters) != 1 || characters[0]["name"] != "A" {
		t.Fatalf("authoritative roster was not persisted to the episode: %#v", persisted.State["characters"])
	}

	// A modified engine file cannot be served: the hash check fails loud.
	path := filepath.Join(store.Root, filepath.FromSlash(manifest.PipelinePath))
	if err := os.WriteFile(path, []byte(`{"script_id":"script_authority","version_id":"v1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/script-parse/pipeline?episode_id="+episode.ID, nil)
	response = httptest.NewRecorder()
	NewRouter(app).ServeHTTP(response, req)
	if response.Code == http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("hash mismatch")) {
		t.Fatalf("tampered file was accepted: %d %s", response.Code, response.Body.String())
	}
	if runtimepaths.WorkspaceDir() != workspace {
		t.Fatalf("test workspace escaped: %s", runtimepaths.WorkspaceDir())
	}
}
