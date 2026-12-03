package httpapi

// Workbench → v4 media bridge regression: the manual-script workbench runs the
// same engine and gates, and its approvals must publish the same production
// locks the media phase consumes. There is no second media path.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/config"
	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func TestWorkbenchGatesFeedV4Media(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("DANMO_FILM_WORKSPACE", workspace)
	db, err := sqlite.Open(filepath.Join(workspace, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seriesStore := sqlite.NewSeriesStore(db)
	projectStore := sqlite.NewProjectStore(db)
	v4 := sqlite.NewV4Store(db)
	llm := &vnextLLM{}
	app := &App{
		Projects: projectStore, Series: seriesStore, V4: v4,
		Activity:   sqlite.NewActivityStore(db),
		ModelCalls: sqlite.NewModelCallStore(db), LLM: llm,
		Settings: config.Settings{"providers": map[string]any{
			"video_model_params": config.OmniCapabilityToAny(config.SeedOmniCapabilities()),
		}},
	}
	router := NewRouter(app)

	series, err := seriesStore.Create("工作台桥接剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	project, err := projectStore.Create("第 1 集 玉佩", map[string]any{
		"version": port.V4SchemaVersion, "series_id": series.ID, "season_number": 1, "episode_number": 1,
		"title": "第 1 集 玉佩",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seriesStore.AddEpisode(series.ID, project.ID, project.Title, 1, 1); err != nil {
		t.Fatal(err)
	}

	call := func(method, path string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var reader *bytes.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			reader = bytes.NewReader(raw)
		} else {
			reader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, reader)
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	mustOK := func(response *httptest.ResponseRecorder, what string) map[string]any {
		t.Helper()
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", what, response.Code, response.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(response.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s decode: %v", what, err)
		}
		return out
	}

	script := "第一场 夜·内·茶室\n林婉坐在窗边，手中把玩玉佩。\n青衫客推门而入。\n林婉：你怎么找到这里的？\n青衫客：玉佩会说话。\n林婉站起，玉佩落地。\n\n第二场 日·外·巷口\n雨后巷口积水反光。\n林婉捡起玉佩，塞进袖中。\n青衫客从巷尾现身，并未靠近。"

	// 1. Workbench parse to Gate 1. The save must adopt the manual script into
	// the same locked_script + production aggregates the novel path uses.
	parse := mustOK(call(http.MethodPost, "/api/script-parse/process", map[string]any{
		"script_text": script, "title": "玉佩", "locale": "zh",
		"long_video_project_id": project.ID, "model": "test/model", "stop_at": "gate1",
	}), "workbench parse")
	if parse["script_pipeline"] == nil {
		t.Fatalf("parse returned no pipeline: %+v", parse)
	}
	prod, err := v4.GetAggregate(port.AggProductionPipeline, "prod_"+project.ID)
	if err != nil || prod == nil {
		t.Fatalf("workbench parse did not create production aggregate: %v", err)
	}
	if prod.State["locked_script_ref"] == nil || prod.State["script_id"] == nil {
		t.Fatalf("production missing lock/engine pointers: %+v", prod.State)
	}

	// 2. Gate 1 approval over the workbench route publishes the story lock.
	mustOK(call(http.MethodPost, "/api/script-parse/approve/facts", map[string]any{"project_id": project.ID}), "workbench gate1")
	snap := mustOK(call(http.MethodGet, "/api/productions/episode/"+project.ID, nil), "production after gate1")
	if snap["status"] != "story_locked" || snap["story_lock_ref"] == nil {
		t.Fatalf("gate1 did not publish story lock: %+v", snap)
	}

	// 3. Workbench direction run to Gate 2, then approval publishes the
	// direction lock the media compiler requires.
	mustOK(call(http.MethodPost, "/api/script-parse/process", map[string]any{
		"script_text": script, "title": "玉佩", "locale": "zh",
		"long_video_project_id": project.ID, "model": "test/model",
		"existing_pipeline": parse["script_pipeline"], "until_shots": true, "stop_at": "gate2",
	}), "workbench direction")
	mustOK(call(http.MethodPost, "/api/script-parse/approve/shots", map[string]any{"project_id": project.ID}), "workbench gate2")
	snap = mustOK(call(http.MethodGet, "/api/productions/episode/"+project.ID, nil), "production after gate2")
	if snap["status"] != "direction_locked" || snap["direction_lock_ref"] == nil {
		t.Fatalf("gate2 did not publish direction lock: %+v", snap)
	}

	// 4. The v4 media phase compiles ShotGroups from exactly that lock.
	compiled := mustOK(call(http.MethodPost, "/api/productions/episode/"+project.ID+"/media/compile", map[string]any{
		"model_profile": "test/wan3.0-video",
	}), "media compile from workbench lock")
	groups, _ := compiled["groups"].([]any)
	if len(groups) == 0 {
		t.Fatalf("media compile produced no groups: %+v", compiled)
	}

	// 5. A Gate 2 production edit re-opens the gate; media compile must then
	// fail loud until the reviewer approves the new shot version again.
	var pipeView struct {
		ShotList []struct {
			ShotID string `json:"shot_id"`
		} `json:"shot_list"`
	}
	current, _ := json.Marshal(snap["script_pipeline"])
	if snap["script_pipeline"] == nil {
		savedProject, err := projectStore.Get(project.ID)
		if err != nil {
			t.Fatal(err)
		}
		current, _ = json.Marshal(savedProject.State["script_pipeline"])
	}
	if err := json.Unmarshal(current, &pipeView); err != nil || len(pipeView.ShotList) == 0 {
		t.Fatalf("saved pipeline missing shot_list: %v %s", err, current)
	}
	edited := mustOK(call(http.MethodPost, "/api/script-parse/shots/"+pipeView.ShotList[0].ShotID+"/edit", map[string]any{
		"project_id": project.ID,
		"edit":       map[string]any{"visual_action": "林婉猛然抬头，玉佩在掌心收紧。"},
	}), "gate2 shot edit")
	editedPipe, _ := edited["script_pipeline"].(map[string]any)
	workflow, _ := editedPipe["workflow"].(map[string]any)
	if workflow == nil || workflow["awaiting_review"] != "shots" || workflow["shots_approved"] == true {
		t.Fatalf("shot edit must re-open Gate 2 review: %+v", workflow)
	}
	snap = mustOK(call(http.MethodGet, "/api/productions/episode/"+project.ID, nil), "production after edit")
	if snap["status"] == "direction_locked" {
		t.Fatalf("shot edit must invalidate the direction lock: %+v", snap)
	}
	blocked := call(http.MethodPost, "/api/productions/episode/"+project.ID+"/media/compile", map[string]any{
		"model_profile": "test/wan3.0-video",
	})
	if blocked.Code == http.StatusOK {
		t.Fatalf("media compile must be blocked after a shot edit until re-approval: %s", blocked.Body.String())
	}

	// 6. The edited shot carries risk (two dialogue lines), so a fresh
	// direction review rerun runs before Gate 2 can re-approve — same rule
	// as the novel path. Then media compiles from the new shot version.
	mustOK(call(http.MethodPost, "/api/script-parse/rerun/direction_review", map[string]any{
		"long_video_project_id": project.ID, "model": "test/model", "locale": "zh",
	}), "direction review rerun")
	mustOK(call(http.MethodPost, "/api/script-parse/approve/shots", map[string]any{"project_id": project.ID}), "gate2 re-approval")
	recompiled := mustOK(call(http.MethodPost, "/api/productions/episode/"+project.ID+"/media/compile", map[string]any{
		"model_profile": "test/wan3.0-video",
	}), "media recompile")
	if len(recompiled["groups"].([]any)) == 0 {
		t.Fatalf("recompile produced no groups: %+v", recompiled)
	}
}
