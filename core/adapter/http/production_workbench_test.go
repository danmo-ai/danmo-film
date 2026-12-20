package httpapi

// Workbench → media bridge regression: the manual-script workbench runs the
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
	"github.com/danmo-ai/danmo-film/core/store/jsonl"
	"github.com/danmo-ai/danmo-film/core/store/library"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func TestWorkbenchGatesFeedMedia(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("DANMO_FILM_WORKSPACE", workspace)
	db, err := sqlite.Open(filepath.Join(workspace, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seriesStore := library.NewSeriesStore(workspace)
	episodeStore := library.NewEpisodeStore(workspace)
	records := library.NewProductionStore(workspace)
	llm := &vnextLLM{}
	app := &App{
		Episodes: episodeStore, Series: seriesStore, Records: records,
		Activity:   jsonl.NewActivityStore(workspace),
		ModelCalls: jsonl.NewModelCallStore(workspace), LLM: llm,
		Settings: config.Settings{"providers": map[string]any{
			"video_model_params": config.OmniCapabilityToAny(config.SeedOmniCapabilities()),
		}},
	}
	router := NewRouter(app)

	series, err := seriesStore.Create("工作台桥接剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	episode, err := episodeStore.Create("第 1 集 玉佩", map[string]any{
		"series_id": series.ID, "season_number": 1, "episode_number": 1,
		"title": "第 1 集 玉佩",
	})
	if err != nil {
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

	// 1. Workbench parse runs the single blueprint path. The save must adopt the
	// manual script into the same locked_script + production aggregates the
	// novel path uses.
	parse := mustOK(call(http.MethodPost, "/api/script-parse/process", map[string]any{
		"script_text": script, "title": "玉佩", "locale": "zh",
		"long_video_episode_id": episode.ID, "model": "test/model",
	}), "workbench parse")
	if parse["script_pipeline"] == nil {
		t.Fatalf("parse returned no pipeline: %+v", parse)
	}
	parsePipe, _ := parse["script_pipeline"].(map[string]any)
	parseWorkflow, _ := parsePipe["workflow"].(map[string]any)
	if parseWorkflow == nil || parseWorkflow["awaiting_review"] != "blueprint" {
		t.Fatalf("workbench parse must converge on the blueprint checkpoint: %+v", parseWorkflow)
	}
	prod, err := records.GetAggregate(port.AggProductionPipeline, "prod_"+episode.ID)
	if err != nil || prod == nil {
		t.Fatalf("workbench parse did not create production aggregate: %v", err)
	}
	if prod.State["locked_script_ref"] == nil || prod.State["script_id"] == nil {
		t.Fatalf("production missing lock/engine pointers: %+v", prod.State)
	}

	// 2. The single blueprint approval publishes both the story lock and the
	// direction lock the media compiler requires.
	review := mustOK(call(http.MethodGet, "/api/productions/episode/"+episode.ID+"/blueprint/review", nil), "blueprint review")
	if review["status"] != "ready_for_review" {
		t.Fatalf("blueprint candidate must be independently reviewed and ready: %+v", review)
	}
	mustOK(call(http.MethodPost, "/api/productions/episode/"+episode.ID+"/blueprint/approve", map[string]any{
		"hash": review["content_hash"], "version": review["version"], "approved_by": "tester",
	}), "blueprint approve")
	snap := mustOK(call(http.MethodGet, "/api/productions/episode/"+episode.ID, nil), "production after blueprint approval")
	if snap["status"] != "blueprint_approved" || snap["story_lock_ref"] == nil || snap["direction_lock_ref"] == nil {
		t.Fatalf("blueprint approval did not publish both locks: %+v", snap)
	}

	// 3. The media phase compiles ShotGroups from exactly that lock.
	compiled := mustOK(call(http.MethodPost, "/api/productions/episode/"+episode.ID+"/media/compile", map[string]any{
		"model_profile": "test/wan3.0-video",
	}), "media compile from workbench lock")
	groups, _ := compiled["groups"].([]any)
	if len(groups) == 0 {
		t.Fatalf("media compile produced no groups: %+v", compiled)
	}

	// 4. A production edit re-opens the blueprint; media compile must then fail
	// loud until the reviewer approves the new shot version again.
	savedEpisode, err := episodeStore.Get(episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	current, _ := json.Marshal(savedEpisode.State["script_pipeline"])
	var pipeView struct {
		ShotList []struct {
			ShotID string `json:"shot_id"`
		} `json:"shot_list"`
	}
	if err := json.Unmarshal(current, &pipeView); err != nil || len(pipeView.ShotList) == 0 {
		t.Fatalf("saved pipeline missing shot_list: %v %s", err, current)
	}
	edited := mustOK(call(http.MethodPost, "/api/script-parse/shots/"+pipeView.ShotList[0].ShotID+"/edit", map[string]any{
		"episode_id": episode.ID,
		"edit":       map[string]any{"visual_action": "林婉猛然抬头，玉佩在掌心收紧。"},
	}), "blueprint shot edit")
	editedPipe, _ := edited["script_pipeline"].(map[string]any)
	workflow, _ := editedPipe["workflow"].(map[string]any)
	if workflow == nil || workflow["awaiting_review"] != "blueprint" || workflow["shots_approved"] == true {
		t.Fatalf("shot edit must re-open the blueprint review: %+v", workflow)
	}
	snap = mustOK(call(http.MethodGet, "/api/productions/episode/"+episode.ID, nil), "production after edit")
	if snap["status"] == "blueprint_approved" || snap["direction_lock_ref"] != nil {
		t.Fatalf("shot edit must invalidate the direction lock: %+v", snap)
	}
	blocked := call(http.MethodPost, "/api/productions/episode/"+episode.ID+"/media/compile", map[string]any{
		"model_profile": "test/wan3.0-video",
	})
	if blocked.Code == http.StatusOK {
		t.Fatalf("media compile must be blocked after a shot edit until re-approval: %s", blocked.Body.String())
	}

	// 5. The cut carries risk (two dialogue lines on one shot), so a fresh
	// direction review rerun runs before the blueprint can be re-approved —
	// same rule as the novel path. Then media compiles from the new shot version.
	mustOK(call(http.MethodPost, "/api/script-parse/rerun/direction_review", map[string]any{
		"long_video_episode_id": episode.ID, "model": "test/model", "locale": "zh",
	}), "direction review rerun")
	mustOK(call(http.MethodPost, "/api/productions/episode/"+episode.ID+"/blueprint/approve", map[string]any{"approved_by": "tester"}), "blueprint re-approval")
	recompiled := mustOK(call(http.MethodPost, "/api/productions/episode/"+episode.ID+"/media/compile", map[string]any{
		"model_profile": "test/wan3.0-video",
	}), "media recompile")
	if len(recompiled["groups"].([]any)) == 0 {
		t.Fatalf("recompile produced no groups: %+v", recompiled)
	}

	// 6. The external previz hand-off is read-only and carries the same locked
	// spatial package, without introducing a Blender runner or a second prompt
	// path. No scene_prompt is exposed to the white-model agent.
	handoff := mustOK(call(http.MethodGet, "/api/productions/episode/"+episode.ID+"/previz/handoff?output_size=1280x720", nil), "previz handoff")
	if handoff["contract_version"] != "previz_handoff.v1" || handoff["fps"] != float64(24) {
		t.Fatalf("handoff contract mismatch: %+v", handoff)
	}
	spaces, _ := handoff["scene_spaces"].([]any)
	if len(spaces) == 0 {
		t.Fatalf("handoff must include SceneSpace: %+v", handoff)
	}
	handoffGroups, _ := handoff["groups"].([]any)
	if len(handoffGroups) == 0 {
		t.Fatalf("handoff has no groups: %+v", handoff)
	}
	for _, raw := range handoffGroups {
		group, _ := raw.(map[string]any)
		if group["previz_prompt"] == "" || group["duration_frames"].(float64) <= 0 {
			t.Fatalf("handoff group missing prompt or exact frames: %+v", group)
		}
		if _, exists := group["scene_prompt"]; exists {
			t.Fatalf("white-model handoff must not mix in the production prompt: %+v", group)
		}
	}
}
