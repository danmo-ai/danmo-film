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
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func TestGateApprovalUsesHashVerifiedFileNotClientPipeline(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("DANMO_FILM_WORKSPACE", workspace)
	db, err := sqlite.Open(filepath.Join(workspace, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := &App{Projects: sqlite.NewProjectStore(db)}
	pipe := &scriptparse.ScriptPipeline{
		ScriptID: "script_authority", VersionID: "v1", SchemaVersion: scriptparse.PipelineSchemaVersion,
		StoryMap:    &scriptparse.StoryMap{Logline: "authoritative story"},
		StoryReview: &scriptparse.StoryReview{ArtifactID: "review", Reviewed: true},
		Workflow:    scriptparse.WorkflowState{AwaitingReview: "facts", Status: "awaiting_review", Stage: scriptparse.StageGate1},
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
	pipe.StageRuns = []scriptparse.StageRun{{ID: "gate1_test", Stage: scriptparse.StageGate1, Status: "awaiting_review", StartedAt: "2026-11-30T04:00:00Z"}}
	manifest, err := store.PersistRun(pipe, scriptparse.StageGate1, map[string]any{"decision": "awaiting_review"}, pipe)
	if err != nil {
		t.Fatal(err)
	}
	pipe.ArtifactRuns = append(pipe.ArtifactRuns, *manifest)
	project, err := app.Projects.Create("Authority", map[string]any{"version": 3, "script_pipeline": pipe})
	if err != nil {
		t.Fatal(err)
	}
	// This body used to replace the entire authoritative pipeline. It must now be ignored.
	body := []byte(`{"project_id":"` + project.ID + `","pipeline":{"script_id":"script_authority","version_id":"v1"}}`)
	req := httptest.NewRequest(http.MethodPost, "/api/script-parse/approve/facts", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	NewRouter(app).ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("approval failed: %d %s", response.Code, response.Body.String())
	}
	var result struct {
		Pipeline scriptparse.ScriptPipeline `json:"script_pipeline"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Pipeline.StoryMap == nil || result.Pipeline.StoryMap.Logline != "authoritative story" || !result.Pipeline.Workflow.FactsApproved {
		t.Fatalf("client forgery replaced file authority: %+v", result.Pipeline)
	}
	persisted, err := app.Projects.Get(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(persisted.State["script_pipeline"])
	var saved scriptparse.ScriptPipeline
	if err := json.Unmarshal(raw, &saved); err != nil || !saved.Workflow.FactsApproved {
		t.Fatalf("approval was not saved to project: pipeline=%+v err=%v", saved, err)
	}

	rawCharacters, _ := json.Marshal(persisted.State["characters"])
	var characters []map[string]any
	if err := json.Unmarshal(rawCharacters, &characters); err != nil || len(characters) != 1 || characters[0]["name"] != "A" {
		t.Fatalf("approved roster was not persisted to the episode: %#v", persisted.State["characters"])
	}

	req = httptest.NewRequest(http.MethodGet, "/api/script-parse/pipeline?project_id="+project.ID, nil)
	response = httptest.NewRecorder()
	NewRouter(app).ServeHTTP(response, req)
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"visual_identity":"red coat"`)) {
		t.Fatalf("hash-verified pipeline projection unavailable: %d %s", response.Code, response.Body.String())
	}

	// Restore the awaiting snapshot, then prove a modified file cannot be approved.
	if _, err := app.Projects.Update(project.ID, &project.Title, map[string]any{"version": 3, "script_pipeline": pipe}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.Root, filepath.FromSlash(manifest.PipelinePath))
	if err := os.WriteFile(path, []byte(`{"script_id":"script_authority","version_id":"v1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/script-parse/approve/facts", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	NewRouter(app).ServeHTTP(response, req)
	if response.Code == http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte("hash mismatch")) {
		t.Fatalf("tampered file was accepted: %d %s", response.Code, response.Body.String())
	}
	if runtimepaths.WorkspaceDir() != workspace {
		t.Fatalf("test workspace escaped: %s", runtimepaths.WorkspaceDir())
	}
}
