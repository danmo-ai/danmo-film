package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
	"github.com/danmo-ai/danmo-film/core/store/jsonl"
	"github.com/danmo-ai/danmo-film/core/store/library"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

// vnextLLM answers the single-blueprint contracts deterministically so the
// locked_revision HTTP routes can be exercised end to end without a real model:
// one episode story bundle (global + scenes map keyed by scene_id), one
// episode direction bundle and the two independent reviews.
type vnextLLM struct {
	calls      int
	sceneCalls []string
}

func (m *vnextLLM) ID() string      { return "vnext-http-test" }
func (m *vnextLLM) Available() bool { return true }

// vnextBundleSceneIDs extracts the exact scene rows from the marked prompt
// section, never from the surrounding story context (which mentions all IDs).
func vnextBundleSceneIDs(user, startMarker, endMarker string) []string {
	at := strings.Index(user, startMarker)
	if at < 0 {
		return nil
	}
	tail := user[at+len(startMarker):]
	if end := strings.Index(tail, endMarker); end >= 0 {
		tail = tail[:end]
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(tail), &rows); err != nil {
		return nil
	}
	var ids []string
	for _, row := range rows {
		if id, _ := row["scene_id"].(string); id != "" {
			ids = append(ids, id)
			continue
		}
		if scene, _ := row["scene"].(map[string]any); scene != nil {
			if id, _ := scene["scene_id"].(string); id != "" {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

const vnextGlobalJSON = `{"logline":"玉佩试探","genre":"悬疑短剧","core_conflict":"玉佩归属","mood":"冷峻","style_anchor":"雨夜青灰","character_arc":"戒备到决意","characters":[{"character_id":"char_linwan","name":"林婉","role":"protagonist","decision":"create","scope":"series","visual_identity":"素衣长发","looks":[{"label":"素衣","wardrobe":"青色布裙"}]},{"character_id":"char_qingshan","name":"青衫客","role":"supporting","decision":"create","scope":"series","visual_identity":"青衫束发","looks":[{"label":"青衫","wardrobe":"青色长衫"}]}],"locations":[{"location_id":"loc_teahouse","name":"茶室","decision":"create","scope":"series","looks":[{"label":"夜茶室","body":"木窗暖灯，雨声"}]},{"location_id":"loc_alley","name":"巷口","decision":"create","scope":"series","looks":[{"label":"雨后巷口","body":"积水反光的青石巷"}]}],"global_beats":[{"beat_id":"GB01","scene_id":"S001","event":"玉佩试探"},{"beat_id":"GB02","scene_id":"S002","event":"巷口对峙"}]}`

func vnextStorySceneJSON(sceneID string) string {
	if sceneID == "S001" {
		return `{"dramatic_function":"试探与暴露","entry_state":"林婉独坐","exit_state":"玉佩落地","confidence":"high","heading":"第一场 夜·内·茶室","int_ext":"INT","story_time":"夜","story_day":"D1","weather":"雨","location_id":"loc_teahouse","location_look_id":"loc_teahouse_default","cast_present":["林婉","青衫客"],"dialogue_occurrences":[{"occurrence_id":"S001_D01","speaker_id":"char_linwan","text":"你怎么找到这里的？","evidence":{"source_start_line":4,"source_end_line":4,"quote":"你怎么找到这里的？"}},{"occurrence_id":"S001_D02","speaker_id":"char_qingshan","text":"玉佩会说话。","evidence":{"source_start_line":5,"source_end_line":5,"quote":"玉佩会说话。"}}],"action_occurrences":[{"occurrence_id":"S001_A01","character_id":"char_linwan","text":"林婉坐在窗边，手中把玩玉佩。"},{"occurrence_id":"S001_A02","character_id":"char_qingshan","text":"青衫客推门而入。"},{"occurrence_id":"S001_A03","character_id":"char_linwan","text":"林婉站起，玉佩落地。"}],"elements":[{"element_id":"prop_yupei","category":"prop","name":"玉佩","basis":"explicit"}],"beats":[{"source_event":"把玩入门","occurrence_ids":["S001_A01","S001_A02"],"source_start_line":2,"source_end_line":3},{"source_event":"问答落地","occurrence_ids":["S001_D01","S001_D02","S001_A03"],"source_start_line":4,"source_end_line":6}]}`
	}
	return `{"dramatic_function":"余波与对峙","entry_state":"雨后巷口","exit_state":"现身未近","confidence":"high","heading":"第二场 日·外·巷口","int_ext":"EXT","story_time":"日","story_day":"D2","weather":"雨后","location_id":"loc_alley","location_look_id":"loc_alley_default","cast_present":["林婉","青衫客"],"action_occurrences":[{"occurrence_id":"S002_A01","character_id":"char_linwan","text":"林婉捡起玉佩，塞进袖中。"},{"occurrence_id":"S002_A02","character_id":"char_qingshan","text":"青衫客从巷尾现身，并未靠近。"}],"beats":[{"source_event":"收玉佩现身","occurrence_ids":["S002_A01","S002_A02"],"source_start_line":9,"source_end_line":11}]}`
}

func vnextDirectionSceneJSON(sceneID string) string {
	if sceneID == "S001" {
		return `{"shot_designs":[{"shot_size":"中景","camera_angle":"平视","camera_movement":"static","composition":"窗边侧坐","visual_action":"把玩推门","duration_sec":6,"source_beat_ids":["S001_B01"],"cast_bindings":[{"character_id":"char_linwan","look_id":"char_linwan_default"},{"character_id":"char_qingshan","look_id":"char_qingshan_default"}],"location_id":"loc_teahouse","location_look_id":"loc_teahouse_default","start_state":"独坐","end_state":"来客"},{"shot_size":"近景","camera_angle":"平视","camera_movement":"static","composition":"对切","visual_action":"问答落地","duration_sec":8,"source_beat_ids":["S001_B02"],"dialogue_lines":[{"occurrence_id":"S001_D01"},{"occurrence_id":"S001_D02"}],"cast_bindings":[{"character_id":"char_linwan","look_id":"char_linwan_default"},{"character_id":"char_qingshan","look_id":"char_qingshan_default"}],"location_id":"loc_teahouse","location_look_id":"loc_teahouse_default","start_state":"试探","end_state":"落地"}],"shot_execution":[{"shot_id":"S001_SH01","lighting":{"motivated_source":"窗灯","direction":"侧光"},"performance_plans":[{"character_id":"char_linwan","start_pose":"坐姿","action_beats":[{"start_sec":0,"end_sec":3,"action":"把玩玉佩"}]}],"audio":{"mode":"native_audio","ambience":"雨声"}},{"shot_id":"S001_SH02","lighting":{"motivated_source":"窗灯","direction":"侧光"},"performance_plans":[{"character_id":"char_linwan","start_pose":"站起","action_beats":[{"start_sec":4,"end_sec":6,"action":"玉佩脱手"}]}],"audio":{"mode":"native_audio","ambience":"雨声"}}],"generation_packages":[{"shot_id":"S001_SH01","start_visual":"窗边把玩","end_visual":"推门而入","video_prompt":"雨夜茶室把玩推门","negative_prompt":"多余人物"},{"shot_id":"S001_SH02","start_visual":"对视问答","end_visual":"玉佩坠地","video_prompt":"问答落地","negative_prompt":"多余人物"}]}`
	}
	return `{"shot_designs":[{"shot_size":"全景","camera_angle":"平视","camera_movement":"static","composition":"巷口纵深","visual_action":"捡玉佩现身","duration_sec":7,"source_beat_ids":["S002_B01"],"cast_bindings":[{"character_id":"char_linwan","look_id":"char_linwan_default"},{"character_id":"char_qingshan","look_id":"char_qingshan_default"}],"location_id":"loc_alley","location_look_id":"loc_alley_default","start_state":"雨后空巷","end_state":"对峙未近"}],"shot_execution":[{"shot_id":"S002_SH01","lighting":{"motivated_source":"天光","direction":"顶光"},"performance_plans":[{"character_id":"char_linwan","start_pose":"俯身","action_beats":[{"start_sec":0,"end_sec":3,"action":"捡玉佩塞袖"}]}],"audio":{"mode":"native_audio","ambience":"滴水"}}],"generation_packages":[{"shot_id":"S002_SH01","start_visual":"积水反光","end_visual":"巷尾而立","video_prompt":"拾玉佩入袖现身","negative_prompt":"现代物件"}]}`
}

func vnextTestSpace(locationID string) map[string]any {
	return map[string]any{"space_id": "sp_" + locationID, "location_id": locationID, "name": locationID, "units": "m", "up_axis": "z", "anchors": []map[string]any{
		{"anchor_id": "ground_origin", "name": "地面原点", "position": map[string]any{"x": 0, "y": 0, "z": 0}},
		{"anchor_id": "cam_main", "name": "主摄影机位", "position": map[string]any{"x": 0, "y": -2, "z": 1.6}},
		{"anchor_id": "target_pair", "name": "双人目标点", "position": map[string]any{"x": 0, "y": 0, "z": 1.2}},
		{"anchor_id": "mark_linwan", "name": "林婉站位", "position": map[string]any{"x": -0.5, "y": 0, "z": 0}},
		{"anchor_id": "mark_qingshan", "name": "青衫客站位", "position": map[string]any{"x": 0.5, "y": 0, "z": 0}},
	}}
}
func vnextSpatialIntent(locationID string) map[string]any {
	return map[string]any{"space_id": "sp_" + locationID, "camera_station_id": "cam_main", "camera_target_id": "target_pair", "lens_mm": 35, "aspect_ratio": 0.5625, "axis_from_ref": "character:char_linwan", "axis_to_ref": "character:char_qingshan", "entry_marks": []map[string]any{
		{"character_id": "char_linwan", "anchor_id": "mark_linwan", "gaze_ref": "character:char_qingshan"},
		{"character_id": "char_qingshan", "anchor_id": "mark_qingshan", "gaze_ref": "character:char_linwan"},
	}}
}
func (m *vnextLLM) Chat(_ context.Context, req port.LLMChatRequest) (port.LLMChatResponse, error) {
	m.calls++
	system := req.Messages[0].Content
	user := req.Messages[len(req.Messages)-1].Content
	var content string
	switch {
	case strings.Contains(system, "episode story editor"):
		ids := vnextBundleSceneIDs(user, "Scenes to draft (complete scenes, in order):\n", "\nReturn one complete scene skeleton per scene.")
		if len(ids) == 0 {
			return port.LLMChatResponse{}, fmt.Errorf("story bundle prompt has no scene rows")
		}
		scenes := map[string]any{}
		for _, sceneID := range ids {
			m.sceneCalls = append(m.sceneCalls, "story:"+sceneID)
			var scene map[string]any
			if err := json.Unmarshal([]byte(vnextStorySceneJSON(sceneID)), &scene); err != nil {
				return port.LLMChatResponse{}, err
			}
			locationID, _ := scene["location_id"].(string)
			scene["scene_space"] = vnextTestSpace(locationID)
			scenes[sceneID] = scene
		}
		out := map[string]any{"scenes": scenes}
		if !strings.Contains(user, `omit "global"`) {
			var global map[string]any
			if err := json.Unmarshal([]byte(vnextGlobalJSON), &global); err != nil {
				return port.LLMChatResponse{}, err
			}
			out["global"] = global
		}
		blob, _ := json.Marshal(out)
		content = string(blob)
	case strings.Contains(system, "episode director"):
		ids := vnextBundleSceneIDs(user, "Complete scenes:\n", "\nDuration target")
		if len(ids) == 0 {
			return port.LLMChatResponse{}, fmt.Errorf("direction bundle prompt has no scene rows")
		}
		scenes := map[string]any{}
		for _, sceneID := range ids {
			m.sceneCalls = append(m.sceneCalls, "direction:"+sceneID)
			var scene map[string]any
			if err := json.Unmarshal([]byte(vnextDirectionSceneJSON(sceneID)), &scene); err != nil {
				return port.LLMChatResponse{}, err
			}
			locationID := "loc_teahouse"
			if sceneID == "S002" {
				locationID = "loc_alley"
			}
			for _, raw := range scene["shot_designs"].([]any) {
				shot := raw.(map[string]any)
				shot["spatial_intent"] = vnextSpatialIntent(locationID)
				if shot["composition"] == "对切" {
					shot["composition"] = "双人中景"
				}
			}
			scenes[sceneID] = scene
		}
		blob, _ := json.Marshal(map[string]any{"scenes": scenes})
		content = string(blob)
	case strings.Contains(system, "independent whole-story editor"), strings.Contains(system, "independent director reviewer"):
		content = `{"issues":[]}`
	default:
		return port.LLMChatResponse{}, fmt.Errorf("unexpected prompt: %s", system[:60])
	}
	return port.LLMChatResponse{Content: content, Done: true}, nil
}

// TestProductionLockedVNextHTTP exercises the full incremental re-entry chain
// over HTTP: produce → revise lock (pure reorder) → locked_revision impact →
// review-only repair → Gate 2 re-approval. No scene LLM cost on pure reorder.
func TestProductionLockedVNextHTTP(t *testing.T) {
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
	app := &App{Episodes: episodeStore, Series: seriesStore, Records: records, ModelCalls: jsonl.NewModelCallStore(workspace), Jobs: jsonl.NewJobStore(workspace), LLM: llm}
	router := NewRouter(app)

	script := "第一场 夜·内·茶室\n林婉坐在窗边，手中把玩玉佩。\n青衫客推门而入。\n林婉：你怎么找到这里的？\n青衫客：玉佩会说话。\n林婉站起，玉佩落地。\n\n第二场 日·外·巷口\n雨后巷口积水反光。\n林婉捡起玉佩，塞进袖中。\n青衫客从巷尾现身，并未靠近。"
	svc := scriptparse.NewProductionService(workspace, records, episodeStore, seriesStore, llm, app.ModelCalls)
	series, err := seriesStore.Create("HTTP vnext 剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	publish := func(kind, id string, body map[string]any) artifacts.Ref {
		t.Helper()
		env, err := artifacts.NewEnvelope(kind, id, body, nil, nil, artifacts.Producer{})
		if err != nil {
			t.Fatal(err)
		}
		ref, err := svc.Files.Write(series.ID, env)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	refMap := func(r artifacts.Ref) map[string]any {
		return map[string]any{"kind": r.Kind, "series_id": r.SeriesID, "artifact_id": r.ArtifactID}
	}
	outlineRef := publish("novel.outline_episode", "outline_vnext_ep01", map[string]any{"episode_number": 1, "title": "玉佩", "logline": "玉佩试探", "event_allocations": []any{}})
	candRef := publish("novel.candidate", "cand_vnext_ep01", map[string]any{"outline_ref": refMap(outlineRef), "scene_refs": []any{}, "script_hash": sha256Hex(script)})
	lockID := "nlock_vnext_ep01"
	lockRef := publish("novel.locked_script", lockID, map[string]any{
		"candidate_ref": refMap(candRef), "script_hash": sha256Hex(script), "dependency_manifest_hash": sha256Hex("deps"),
		"locked_by": "tester", "locked_at": "2026-12-02T00:00:00Z", "episode_title": "玉佩", "scene_refs": []any{},
	})
	if _, err := records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggLockedScript, ID: lockID, SeriesID: series.ID, Status: "locked",
		State: map[string]any{"lock_ref": refMap(lockRef), "script_hash": sha256Hex(script), "title": "玉佩", "candidate_ref": refMap(candRef), "dependency_manifest_hash": sha256Hex("deps")},
	}); err != nil {
		t.Fatal(err)
	}
	episode, err := episodeStore.Create("第 1 集 玉佩", map[string]any{
		"series_id": series.ID, "season_number": 1, "episode_number": 1,
		"title": "第 1 集 玉佩", "locked_script_ref": refMap(lockRef),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Files.WriteSeriesFile(series.ID,
		fmt.Sprintf("episodes/%s/scripts/%s/script.md", episode.ID, lockRef.ArtifactID), []byte(script)); err != nil {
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

	// Produce through the single blueprint checkpoint over HTTP. The run is a
	// persisted multi-step job now: follow its task id to completion first.
	startResp := call(http.MethodPost, "/api/productions/episode/"+episode.ID+"/blueprint/run", map[string]any{"model": "test/model", "locale": "zh"})
	if startResp.Code != http.StatusAccepted {
		t.Fatalf("blueprint run: %d %s", startResp.Code, startResp.Body.String())
	}
	var started struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(startResp.Body.Bytes(), &started); err != nil || started.JobID == "" {
		t.Fatalf("blueprint run must return a job id: %v %s", err, startResp.Body.String())
	}
	waitForHTTPJob(t, app, started.JobID)
	review := mustOK(call(http.MethodGet, "/api/productions/episode/"+episode.ID+"/blueprint/review", nil), "blueprint review")
	t.Logf("blueprint review: %+v", review)
	if review["status"] != string(scriptparse.ArtifactReadyForReview) {
		t.Fatalf("blueprint candidate must be independently reviewed and ready: %+v", review)
	}
	mustOK(call(http.MethodPost, "/api/productions/episode/"+episode.ID+"/blueprint/approve", map[string]any{"hash": review["content_hash"], "version": review["version"], "approved_by": "tester"}), "blueprint approve")

	// Pure reorder revision over HTTP.
	scenes := strings.SplitN(script, "\n\n", 2)
	reordered := scenes[1] + "\n\n" + scenes[0]
	revise := mustOK(call(http.MethodPost, "/api/novel-adaptations/lock/revise", map[string]any{
		"series_id": series.ID, "episode_id": episode.ID, "script_md": reordered, "revised_by": "tester", "note": "pure reorder",
	}), "lock revise")
	nextRef := revise["lock_ref"].(map[string]any)

	callsBefore := llm.calls
	vnext := mustOK(call(http.MethodPost, "/api/productions/episode/"+episode.ID+"/locked-revision", map[string]any{
		"lock_ref": nextRef, "approved_by": "tester", "note": "pure reorder",
	}), "locked-revision")
	impact := vnext["impact"].(map[string]any)
	if impact["story_impact"] != "none" {
		t.Fatalf("pure reorder impact must be none: %+v", impact)
	}
	if llm.calls != callsBefore {
		t.Fatalf("locked-revision must not call LLM: %d -> %d", callsBefore, llm.calls)
	}
	report := mustOK(call(http.MethodGet, "/api/productions/episode/"+episode.ID+"/impact-report", nil), "impact report")
	if report["impact"].(map[string]any)["story_impact"] != "none" {
		t.Fatalf("impact report route mismatch: %+v", report)
	}

	// Review-only repair: fresh risk review, no scene regeneration.
	mustOK(call(http.MethodPost, "/api/productions/episode/"+episode.ID+"/repair/run", map[string]any{
		"model": "test/model", "locale": "zh", "review_only": true,
	}), "review-only repair")
	mustOK(call(http.MethodPost, "/api/productions/episode/"+episode.ID+"/blueprint/approve", map[string]any{"approved_by": "tester"}), "blueprint re-approval")

	// Repairing without an impact on a fresh episode fails loud (404/409).
	response := call(http.MethodPost, "/api/productions/episode/proj_missing/repair/run", map[string]any{"model": "m"})
	if response.Code == http.StatusOK {
		t.Fatalf("repair of missing episode must fail: %s", response.Body.String())
	}
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// waitForHTTPJob follows a persisted production job to its terminal state.
func waitForHTTPJob(t *testing.T, app *App, jobID string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		job, err := app.Jobs.Get(jobID)
		if err != nil {
			t.Fatal(err)
		}
		if job == nil {
			t.Fatalf("job %s not found", jobID)
		}
		if job.Status == "completed" {
			return
		}
		if job.Status == "failed" || job.Status == "cancelled" {
			t.Fatalf("job %s ended %s: %s", jobID, job.Status, job.Error)
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %s did not finish in time", jobID)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
