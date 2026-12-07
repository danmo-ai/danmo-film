package scriptparse_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/noveladapt"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
	"github.com/danmo-ai/danmo-film/core/store/jsonl"
	"github.com/danmo-ai/danmo-film/core/store/library"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

const testScript = `第一场 夜·内·茶室
林婉坐在窗边，手中把玩玉佩。
青衫客推门而入。
林婉：你怎么找到这里的？
青衫客：玉佩会说话。
林婉站起，玉佩落地。

第二场 日·外·巷口
雨后巷口积水反光。
林婉捡起玉佩，塞进袖中。
青衫客从巷尾现身，并未靠近。`

// productionLLM answers the single-blueprint contracts deterministically: one
// episode story bundle (global + scenes map), one episode direction bundle
// (scenes map) and the two independent reviews. sceneCalls records
// (stage, sceneID) for every scene actually covered by a bundle call so tests
// can prove incremental repair never pays LLM cost for unchanged scenes.
type productionLLM struct {
	calls      int
	sceneCalls []string
}

func (m *productionLLM) ID() string      { return "production-test" }
func (m *productionLLM) Available() bool { return true }

// bundleSceneIDs extracts the exact scene rows from the marked prompt section,
// never from the surrounding story/registry context (which mentions all IDs).
func bundleSceneIDs(user, startMarker, endMarker string) []string {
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

const productionGlobalJSON = `{
 "logline":"林婉与青衫客围绕玉佩的试探","genre":"悬疑短剧","core_conflict":"玉佩归属","mood":"冷峻","style_anchor":"雨夜青灰",
 "character_arc":"林婉从戒备到决意","characters":[
  {"character_id":"char_linwan","name":"林婉","role":"protagonist","decision":"create","scope":"series","visual_identity":"素衣长发","looks":[{"label":"素衣","wardrobe":"青色布裙"}]},
  {"character_id":"char_qingshan","name":"青衫客","role":"supporting","decision":"create","scope":"series","visual_identity":"青衫束发","looks":[{"label":"青衫","wardrobe":"青色长衫"}]}],
 "locations":[
  {"location_id":"loc_teahouse","name":"茶室","decision":"create","scope":"series","looks":[{"label":"夜茶室","body":"木窗暖灯，雨声"}]},
  {"location_id":"loc_alley","name":"巷口","decision":"create","scope":"series","looks":[{"label":"雨后巷口","body":"积水反光的青石巷"}]}],
 "global_beats":[{"beat_id":"GB01","scene_id":"S001","event":"玉佩试探"},{"beat_id":"GB02","scene_id":"S002","event":"巷口对峙"}]}`

// storySceneJSON keeps the original per-scene story facts verbatim; the bundle
// response only re-wraps them into the scenes map keyed by scene_id.
func (m *productionLLM) storySceneJSON(sceneID, user string) string {
	if sceneID == "S001" {
		if strings.Contains(user, "你到底是谁") {
			// Edited S001 (locked_revision scene-edit repair): new dialogue with
			// evidence bounds matching the revised document cut.
			return `{
			 "dramatic_function":"试探与暴露","entry_state":"林婉独坐","exit_state":"玉佩落地，身份暴露","confidence":"high",
			 "heading":"第一场 夜·内·茶室","int_ext":"INT","story_time":"夜","story_day":"D1","weather":"雨",
			 "location_id":"loc_teahouse","location_look_id":"loc_teahouse_default",
			 "cast_present":["林婉","青衫客"],
			 "dialogue_occurrences":[
			  {"occurrence_id":"S001_D01","speaker_id":"char_linwan","text":"你到底是谁？","evidence":{"source_start_line":4,"source_end_line":4,"quote":"你到底是谁？"}},
			  {"occurrence_id":"S001_D02","speaker_id":"char_qingshan","text":"一个来还债的人。","evidence":{"source_start_line":5,"source_end_line":5,"quote":"一个来还债的人。"}}],
			 "action_occurrences":[
			  {"occurrence_id":"S001_A01","character_id":"char_linwan","text":"林婉坐在窗边，手中把玩玉佩。"},
			  {"occurrence_id":"S001_A02","character_id":"char_qingshan","text":"青衫客推门而入，目光落在玉佩上，久久不语。"},
			  {"occurrence_id":"S001_A03","character_id":"char_linwan","text":"林婉站起，玉佩落地。"}],
			 "elements":[{"element_id":"prop_yupei","category":"prop","name":"玉佩","basis":"explicit"}],
			 "beats":[
			  {"source_event":"林婉把玩玉佩，青衫客入门凝视","occurrence_ids":["S001_A01","S001_A02"],"source_start_line":2,"source_end_line":3},
			  {"source_event":"身份问答后玉佩落地","occurrence_ids":["S001_D01","S001_D02","S001_A03"],"source_start_line":4,"source_end_line":6}]}`
		}
		return `{
		 "dramatic_function":"试探与暴露","entry_state":"林婉独坐","exit_state":"玉佩落地，身份暴露","confidence":"high",
		 "heading":"第一场 夜·内·茶室","int_ext":"INT","story_time":"夜","story_day":"D1","weather":"雨",
		 "location_id":"loc_teahouse","location_look_id":"loc_teahouse_default",
		 "cast_present":["林婉","青衫客"],
		 "dialogue_occurrences":[
		  {"occurrence_id":"S001_D01","speaker_id":"char_linwan","text":"你怎么找到这里的？","evidence":{"source_start_line":4,"source_end_line":4,"quote":"你怎么找到这里的？"}},
		  {"occurrence_id":"S001_D02","speaker_id":"char_qingshan","text":"玉佩会说话。","evidence":{"source_start_line":5,"source_end_line":5,"quote":"玉佩会说话。"}}],
		 "action_occurrences":[
		  {"occurrence_id":"S001_A01","character_id":"char_linwan","text":"林婉坐在窗边，手中把玩玉佩。"},
		  {"occurrence_id":"S001_A02","character_id":"char_qingshan","text":"青衫客推门而入。"},
		  {"occurrence_id":"S001_A03","character_id":"char_linwan","text":"林婉站起，玉佩落地。"}],
		 "elements":[{"element_id":"prop_yupei","category":"prop","name":"玉佩","basis":"explicit"}],
		 "beats":[
		  {"source_event":"林婉把玩玉佩，青衫客入门","occurrence_ids":["S001_A01","S001_A02"],"source_start_line":2,"source_end_line":3},
		  {"source_event":"问答试探后玉佩落地","occurrence_ids":["S001_D01","S001_D02","S001_A03"],"source_start_line":4,"source_end_line":6}]}`
	}
	return `{
	 "dramatic_function":"余波与对峙","entry_state":"雨后巷口","exit_state":"青衫客现身未近","confidence":"high",
	 "heading":"第二场 日·外·巷口","int_ext":"EXT","story_time":"日","story_day":"D2","weather":"雨后",
	 "location_id":"loc_alley","location_look_id":"loc_alley_default",
	 "cast_present":["林婉","青衫客"],
	 "action_occurrences":[
	  {"occurrence_id":"S002_A01","character_id":"char_linwan","text":"林婉捡起玉佩，塞进袖中。"},
	  {"occurrence_id":"S002_A02","character_id":"char_qingshan","text":"青衫客从巷尾现身，并未靠近。"}],
	 "beats":[
	  {"source_event":"林婉收起玉佩，青衫客现身","occurrence_ids":["S002_A01","S002_A02"],"source_start_line":9,"source_end_line":11}]}`
}

// directionSceneJSON keeps the original per-scene direction designs verbatim.
func (m *productionLLM) directionSceneJSON(sceneID string) string {
	if sceneID == "S001" {
		return `{
		 "shot_designs":[
		  {"shot_size":"中景","camera_angle":"平视","camera_movement":"static","composition":"窗边侧坐","visual_action":"林婉把玩玉佩，青衫客推门","duration_sec":6,"source_beat_ids":["S001_B01"],
		   "cast_bindings":[{"character_id":"char_linwan","look_id":"char_linwan_default"},{"character_id":"char_qingshan","look_id":"char_qingshan_default"}],
		   "location_id":"loc_teahouse","location_look_id":"loc_teahouse_default","start_state":"独坐","end_state":"来客"},
		  {"shot_size":"近景","camera_angle":"平视","camera_movement":"static","composition":"对切","visual_action":"问答后玉佩落地","duration_sec":8,"source_beat_ids":["S001_B02"],
		   "dialogue_lines":[{"occurrence_id":"S001_D01"},{"occurrence_id":"S001_D02"}],
		   "cast_bindings":[{"character_id":"char_linwan","look_id":"char_linwan_default"},{"character_id":"char_qingshan","look_id":"char_qingshan_default"}],
		   "location_id":"loc_teahouse","location_look_id":"loc_teahouse_default","start_state":"试探","end_state":"玉佩落地"}],
		 "shot_execution":[
		  {"shot_id":"S001_SH01","lighting":{"motivated_source":"窗灯","direction":"侧光"},
		   "performance_plans":[{"character_id":"char_linwan","start_pose":"坐姿","action_beats":[{"start_sec":0,"end_sec":3,"action":"把玩玉佩"}]}],
		   "audio":{"mode":"native_audio","ambience":"雨声与室内低噪","music_note":"冷色弦乐渐入"}},
		  {"shot_id":"S001_SH02","lighting":{"motivated_source":"窗灯","direction":"侧光"},
		   "performance_plans":[{"character_id":"char_linwan","start_pose":"站起","action_beats":[{"start_sec":4,"end_sec":6,"action":"玉佩脱手"}]}],
		   "audio":{"mode":"native_audio","ambience":"雨声"}}],
		 "generation_packages":[
		  {"shot_id":"S001_SH01","start_visual":"窗边素衣女子把玩玉佩","end_visual":"青衫客推门而入","video_prompt":"雨夜茶室，女子把玩玉佩，青衫客推门","negative_prompt":"多余人物"},
		  {"shot_id":"S001_SH02","start_visual":"两人对视问答","end_visual":"玉佩坠地特写","video_prompt":"问答试探，玉佩落地","negative_prompt":"多余人物"}]}`
	}
	return `{
	 "shot_designs":[
	  {"shot_size":"全景","camera_angle":"平视","camera_movement":"static","composition":"巷口纵深","visual_action":"林婉捡玉佩，青衫客巷尾现身","duration_sec":7,"source_beat_ids":["S002_B01"],
	   "cast_bindings":[{"character_id":"char_linwan","look_id":"char_linwan_default"},{"character_id":"char_qingshan","look_id":"char_qingshan_default"}],
	   "location_id":"loc_alley","location_look_id":"loc_alley_default","start_state":"雨后空巷","end_state":"对峙未近"}],
	 "shot_execution":[
	  {"shot_id":"S002_SH01","lighting":{"motivated_source":"天光","direction":"顶光"},
	   "performance_plans":[{"character_id":"char_linwan","start_pose":"俯身","action_beats":[{"start_sec":0,"end_sec":3,"action":"捡起玉佩塞袖"}]}],
	   "audio":{"mode":"native_audio","ambience":"滴水与远处人声"}}],
	 "generation_packages":[
	  {"shot_id":"S002_SH01","start_visual":"雨后巷口积水反光","end_visual":"青衫客立于巷尾","video_prompt":"林婉拾玉佩入袖，青衫客巷尾现身","negative_prompt":"现代物件"}]}`
}

// Test scene spaces exercise the same metric contract as production: shared
// anchors, ordered character axis and a real camera station/target.
func productionTestSpace(locationID string) map[string]any {
	return map[string]any{
		"space_id": "sp_" + locationID, "location_id": locationID, "name": locationID, "units": "m", "up_axis": "z",
		"anchors": []map[string]any{
			{"anchor_id": "ground_origin", "name": "地面原点", "position": map[string]any{"x": 0, "y": 0, "z": 0}},
			{"anchor_id": "cam_main", "name": "主摄影机位", "position": map[string]any{"x": 0, "y": -2, "z": 1.6}},
			{"anchor_id": "target_pair", "name": "双人目标点", "position": map[string]any{"x": 0, "y": 0, "z": 1.2}},
			{"anchor_id": "mark_linwan", "name": "林婉站位", "position": map[string]any{"x": -0.5, "y": 0, "z": 0}},
			{"anchor_id": "mark_qingshan", "name": "青衫客站位", "position": map[string]any{"x": 0.5, "y": 0, "z": 0}},
		},
	}
}

func productionTestSpatialIntent(locationID string) map[string]any {
	return map[string]any{
		"space_id": "sp_" + locationID, "camera_station_id": "cam_main", "camera_target_id": "target_pair", "lens_mm": 35, "aspect_ratio": 0.5625,
		"axis_from_ref": "character:char_linwan", "axis_to_ref": "character:char_qingshan",
		"entry_marks": []map[string]any{
			{"character_id": "char_linwan", "anchor_id": "mark_linwan", "gaze_ref": "character:char_qingshan"},
			{"character_id": "char_qingshan", "anchor_id": "mark_qingshan", "gaze_ref": "character:char_linwan"},
		},
	}
}
func (m *productionLLM) Chat(_ context.Context, req port.LLMChatRequest) (port.LLMChatResponse, error) {
	m.calls++
	system := req.Messages[0].Content
	user := req.Messages[len(req.Messages)-1].Content
	var content string
	switch {
	case strings.Contains(system, "episode story editor"):
		ids := bundleSceneIDs(user, "Scenes to draft (complete scenes, in order):\n", "\nReturn one complete scene skeleton per scene.")
		if len(ids) == 0 {
			return port.LLMChatResponse{}, fmt.Errorf("story bundle prompt has no scene rows")
		}
		scenes := map[string]any{}
		for _, sceneID := range ids {
			m.sceneCalls = append(m.sceneCalls, "story:"+sceneID)
			var scene map[string]any
			if err := json.Unmarshal([]byte(m.storySceneJSON(sceneID, user)), &scene); err != nil {
				return port.LLMChatResponse{}, err
			}
			locationID, _ := scene["location_id"].(string)
			scene["scene_space"] = productionTestSpace(locationID)
			scenes[sceneID] = scene
		}
		out := map[string]any{"scenes": scenes}
		// The global skeleton is only requested when it does not exist yet.
		if !strings.Contains(user, `omit "global"`) {
			var global map[string]any
			if err := json.Unmarshal([]byte(productionGlobalJSON), &global); err != nil {
				return port.LLMChatResponse{}, err
			}
			out["global"] = global
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return port.LLMChatResponse{}, err
		}
		content = string(raw)
	case strings.Contains(system, "episode director"):
		ids := bundleSceneIDs(user, "Complete scenes:\n", "\nDuration target")
		if len(ids) == 0 {
			return port.LLMChatResponse{}, fmt.Errorf("direction bundle prompt has no scene rows")
		}
		scenes := map[string]any{}
		for _, sceneID := range ids {
			m.sceneCalls = append(m.sceneCalls, "direction:"+sceneID)
			var scene map[string]any
			if err := json.Unmarshal([]byte(m.directionSceneJSON(sceneID)), &scene); err != nil {
				return port.LLMChatResponse{}, err
			}
			locationID := "loc_teahouse"
			if sceneID == "S002" {
				locationID = "loc_alley"
			}
			for _, raw := range scene["shot_designs"].([]any) {
				shot := raw.(map[string]any)
				shot["spatial_intent"] = productionTestSpatialIntent(locationID)
				if shot["composition"] == "对切" {
					shot["composition"] = "双人中景"
				}
			}
			scenes[sceneID] = scene
		}
		raw, err := json.Marshal(map[string]any{"scenes": scenes})
		if err != nil {
			return port.LLMChatResponse{}, err
		}
		content = string(raw)
	case strings.Contains(system, "independent whole-story editor"), strings.Contains(system, "independent director reviewer"):
		content = `{"issues":[]}`
	default:
		return port.LLMChatResponse{}, fmt.Errorf("unexpected production prompt: %s", system[:60])
	}
	return port.LLMChatResponse{Content: content, Done: true, Usage: &port.LLMUsage{PromptTokens: 100, CompletionTokens: 200, TotalTokens: 300}}, nil
}

// ---- external-test helpers (public surfaces only) ----

func testHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func refMap(ref artifacts.Ref) map[string]any {
	return map[string]any{"kind": ref.Kind, "series_id": ref.SeriesID, "artifact_id": ref.ArtifactID}
}

func refFromMap(m map[string]any) (artifacts.Ref, error) {
	if m == nil {
		return artifacts.Ref{}, fmt.Errorf("artifact reference required")
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return artifacts.Ref{}, err
	}
	var ref artifacts.Ref
	if err := json.Unmarshal(raw, &ref); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

func asMapsExt(v any) []map[string]any {
	arr, _ := v.([]any)
	var out []map[string]any
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func asStringExt(v any) string { s, _ := v.(string); return strings.TrimSpace(s) }

func loadBody(t *testing.T, svc *scriptparse.ProductionService, ref artifacts.Ref) map[string]any {
	t.Helper()
	env, err := svc.LoadArtifact(ref)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(env.Body, &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func publishArtifact(t *testing.T, svc *scriptparse.ProductionService, seriesID, kind, artifactID string, body map[string]any, parents []artifacts.Ref) artifacts.Ref {
	t.Helper()
	e, err := artifacts.NewEnvelope(kind, artifactID, body, parents, nil, artifacts.Producer{})
	if err != nil {
		t.Fatal(err)
	}
	ref, err := svc.Files.Write(seriesID, e)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

// episodeFixture creates a series + episode carrying a hash-verified
// novel.locked_script, exactly as the adaptation phase would write it.
func episodeFixture(t *testing.T) (*scriptparse.ProductionService, string, string, artifacts.Ref) {
	t.Helper()
	workspace := t.TempDir()
	db, err := sqlite.Open(filepath.Join(workspace, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	seriesStore := library.NewSeriesStore(workspace)
	episodeStore := library.NewEpisodeStore(workspace)
	records := library.NewProductionStore(workspace)
	series, err := seriesStore.Create("测试剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	svc := scriptparse.NewProductionService(workspace, records, episodeStore, seriesStore, &productionLLM{}, jsonl.NewModelCallStore(workspace))
	// Minimal adaptation-side chain: outline → candidate → lock (same contracts).
	outlineRef := publishArtifact(t, svc, series.ID, "novel.outline_episode", "outline_test_ep01", map[string]any{
		"episode_number": 1, "title": "玉佩", "logline": "玉佩试探", "event_allocations": []any{},
	}, nil)
	candRef := publishArtifact(t, svc, series.ID, "novel.candidate", "cand_test_ep01", map[string]any{
		"outline_ref": refMap(outlineRef), "scene_refs": []any{}, "script_hash": testHash(testScript),
	}, nil)
	lockID := "nlock_test_ep01"
	lockRef := publishArtifact(t, svc, series.ID, "novel.locked_script", lockID, map[string]any{
		"candidate_ref": refMap(candRef), "script_hash": testHash(testScript),
		"dependency_manifest_hash": testHash("deps"), "locked_by": "tester", "locked_at": "2026-12-02T00:00:00Z",
		"episode_title": "玉佩", "scene_refs": []any{},
	}, nil)
	if _, err := records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggLockedScript, ID: lockID, SeriesID: series.ID, Status: "locked",
		State: map[string]any{"lock_ref": refMap(lockRef), "script_hash": testHash(testScript), "title": "玉佩",
			"candidate_ref": refMap(candRef), "candidate_id": "cand_test_ep01", "plan_id": "plan_test", "episode_number": 1},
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
		fmt.Sprintf("episodes/%s/scripts/%s/script.md", episode.ID, lockRef.ArtifactID), []byte(testScript)); err != nil {
		t.Fatal(err)
	}
	return svc, series.ID, episode.ID, lockRef
}

func TestProductionBlueprintSingleApproval(t *testing.T) {
	svc, seriesID, episodeID, lockRef := episodeFixture(t)
	ctx := context.Background()

	// Start binds the exact lock; script tamper is rejected before any LLM cost.
	snap, err := svc.StartProduction(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != "created" || snap.LockedScript["artifact_id"] != lockRef.ArtifactID {
		t.Fatalf("start snapshot: %+v", snap)
	}

	// One blueprint run generates and independently reviews both layers, then
	// waits for the single human confirmation.
	snap, err = svc.RunProductionBlueprint(ctx, episodeID, scriptparse.ProductionRunOptions{Model: "test/model", Locale: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != "awaiting_blueprint" {
		t.Fatalf("blueprint status: %+v", snap)
	}
	// Per-entity files: registry, characters, looks, locations, breakdowns, beats.
	regRef, err := refFromMap(snap.State["registry_ref"].(map[string]any))
	if err != nil {
		t.Fatal(err)
	}
	regBody := loadBody(t, svc, regRef)
	charRefs := asMapsExt(regBody["character_refs"])
	if len(charRefs) != 2 {
		t.Fatalf("expected 2 character files, got %d", len(charRefs))
	}
	charRef, _ := refFromMap(charRefs[0])
	charBody := loadBody(t, svc, charRef)
	if _, embedded := charBody["looks"]; embedded {
		t.Fatal("character file must not embed looks; only look_refs")
	}
	lookRefs := asMapsExt(charBody["look_refs"])
	if len(lookRefs) == 0 {
		t.Fatal("character has no look_refs")
	}
	lookRef, _ := refFromMap(lookRefs[0])
	lookBody := loadBody(t, svc, lookRef)
	backRef, err := refFromMap(lookBody["character_ref"].(map[string]any))
	if err != nil || backRef.ArtifactID != charRef.ArtifactID {
		t.Fatalf("look must reference its character file: %v", err)
	}

	// Direction artifacts are published by the same run: per-shot files with
	// their own audio plans and beat lineage.
	shotRefs := asMapsExt(snap.State["shot_refs"])
	if len(shotRefs) != 3 {
		t.Fatalf("expected 3 shot files, got %d", len(shotRefs))
	}
	shotRef, _ := refFromMap(shotRefs[0])
	shotBody := loadBody(t, svc, shotRef)
	if _, ok := shotBody["gen_strategy"]; ok {
		t.Fatal("shot must not carry legacy gen_strategy")
	}
	audioRef, err := refFromMap(shotBody["audio_plan_ref"].(map[string]any))
	if err != nil {
		t.Fatal("shot must reference its own audio plan file")
	}
	audioBody := loadBody(t, svc, audioRef)
	if audioBody["music_note"] != "冷色弦乐渐入" {
		t.Fatalf("audio plan must publish music_note: %+v", audioBody)
	}
	// Beat → shot lineage exists.
	edges, err := svc.Records.ListLineageTo(seriesID, shotRef.Kind, shotRef.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	foundBeat := false
	for _, e := range edges {
		if e.Relation == "shot_covers_beat" && e.FromKind == "production.scene_beat" {
			foundBeat = true
		}
	}
	if !foundBeat {
		t.Fatal("story beat → shot lineage missing")
	}

	// The review packet must be independently reviewed and revalidated against
	// the exact content hash before the single approval is allowed.
	packet, err := svc.ProductionReviewPacket(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if packet.Status != scriptparse.ArtifactReadyForReview || !packet.Reviewed || packet.ReviewedHash != packet.ContentHash {
		t.Fatalf("blueprint candidate not ready for review: %+v", packet)
	}
	snap, err = svc.ApproveProductionBlueprint(episodeID, packet.Version, packet.ContentHash, "tester", "故事与镜头通过")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != "blueprint_approved" || snap.StoryLockRef == nil || snap.DirectionRef == nil {
		t.Fatalf("blueprint approval snapshot: %+v", snap)
	}
	storyLockRef, _ := refFromMap(snap.StoryLockRef)
	storyLockBody := loadBody(t, svc, storyLockRef)
	if storyLockBody["story_lock_hash"] != snap.StoryHash {
		t.Fatal("story lock body hash mismatch")
	}
	approvals, err := svc.Records.ListApprovals(port.AggProductionPipeline, snap.ProductionID)
	if err != nil || len(approvals) == 0 {
		t.Fatalf("blueprint approval missing: %v", err)
	}
	dirRef, _ := refFromMap(snap.DirectionRef)
	dirBody := loadBody(t, svc, dirRef)
	if dirBody["episode_exit"] == nil {
		t.Fatal("direction lock must carry the episode exit handoff")
	}

	// No media aggregates exist: production is text/approval only at this phase.
	takes, err := svc.Records.ListAggregates(port.AggMediaTake, seriesID, episodeID, 10)
	if err != nil || len(takes) != 0 {
		t.Fatalf("blueprint phase must not create media takes: %v", err)
	}
	// SQLite state never embeds content bodies.
	agg, _ := svc.Records.GetAggregate(port.AggProductionPipeline, snap.ProductionID)
	raw, _ := json.Marshal(agg.State)
	for _, forbidden := range []string{`"shot_list"`, `"scene_artifacts"`, `"story_map"`, `"script_text"`} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("aggregate state embeds content %s", forbidden)
		}
	}
}

func TestProductionEditReopensBlueprintOnly(t *testing.T) {
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	newPurpose := "更强的压迫感"
	snap, err := svc.EditShot(episodeID, "S001_SH01", scriptparse.ShotProductionEdit{NarrativePurpose: &newPurpose})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != "awaiting_blueprint" || snap.DirectionRef != nil {
		t.Fatalf("edit must re-open the blueprint: %+v", snap)
	}
	if snap.StoryLockRef == nil || snap.StoryHash == "" {
		t.Fatal("production edit must not invalidate the story lock")
	}
	// A new immutable shot version was created (v002 after the edit).
	shotAgg, err := svc.Records.GetAggregate(port.AggShotArtifact, snap.ProductionID+"_shot_S001_SH01")
	if err != nil || shotAgg == nil {
		t.Fatalf("edited shot aggregate: %v", err)
	}
	if shotAgg.Status != "needs_revision" {
		t.Fatalf("edit must mark the shot needs_revision, got %s", shotAgg.Status)
	}
}

func TestProductionPublishesBoundAmbienceAndMusicNote(t *testing.T) {
	svc, seriesID, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	ambienceAssetRef := "fas_test_ambience"
	if _, err := svc.EditShot(episodeID, "S001_SH01", scriptparse.ShotProductionEdit{AmbienceAssetRef: &ambienceAssetRef}); err != nil {
		t.Fatal(err)
	}
	shotRef, err := svc.Files.Current(seriesID, "production.shot", "prod_"+episodeID+"_shot_S001_SH01")
	if err != nil {
		t.Fatal(err)
	}
	shotBody := loadBody(t, svc, shotRef)
	audioRef, err := refFromMap(asMapExt(shotBody["audio_plan_ref"]))
	if err != nil {
		t.Fatal(err)
	}
	audioBody := loadBody(t, svc, audioRef)
	if audioBody["ambience_asset_ref"] != ambienceAssetRef {
		t.Fatalf("audio plan must publish ambience_asset_ref: %+v", audioBody)
	}
	if audioBody["music_note"] != "冷色弦乐渐入" {
		t.Fatalf("production edit must retain and publish music_note: %+v", audioBody)
	}
}

// runApprovedBlueprint drives the single generation path (one blueprint run)
// and the single human confirmation every test starts from.
func runApprovedBlueprint(t *testing.T, svc *scriptparse.ProductionService, episodeID string) {
	t.Helper()
	if _, err := svc.RunProductionBlueprint(context.Background(), episodeID, scriptparse.ProductionRunOptions{Model: "test/model", Locale: "zh"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveProductionBlueprint(episodeID, "", "", "tester", ""); err != nil {
		t.Fatal(err)
	}
}

// fullProduction drives an episode through the approved blueprint,
// deterministic group compile, simulated media ingest and human acceptance so
// locked-revision tests start from a fully produced episode with accepted takes.
func fullProduction(t *testing.T) (*scriptparse.ProductionService, *productionLLM, string, string, *scriptparse.ProductionSnapshot) {
	t.Helper()
	svc, seriesID, episodeID, _ := episodeFixture(t)
	llm := svc.LLM.(*productionLLM)
	runApprovedBlueprint(t, svc, episodeID)
	groups, err := svc.CompileEpisodeGroups(episodeID, testMediaOptions())
	// Three groups: the silent opening shot, the dialogue shot (always its own
	// generation unit) and the second scene.
	if err != nil || len(groups) != 3 {
		t.Fatalf("compile groups: %v (%d groups)", err, len(groups))
	}
	svc.Assets = measuredFixtureAssets(groups)
	for _, g := range groups {
		simulateGroupTake(t, svc, seriesID, episodeID, g.GroupID)
		takeID := firstGroupTakeID(t, svc, episodeID, g.GroupID)
		if err := svc.AcceptGroupMedia(episodeID, g.GroupID, takeID, "tester", ""); err != nil {
			t.Fatal(err)
		}
	}
	snap, err := svc.GetProduction(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	return svc, llm, seriesID, episodeID, snap
}

func testMediaOptions() scriptparse.MediaCompileOptions {
	return scriptparse.MediaCompileOptions{
		ModelProfile: "wan/wan3.0-omni",
		Capability: port.OmniCapability{
			ModelID: "wan3.0-omni", OmniMultishot: true, ReferenceGroup: true, NativeAudio: true,
			MaxGroupDuration: 15, MaxReferences: 5,
		},
	}
}

// simulateGroupTake publishes one immutable media.take bound to the compiled
// group's exact input manifest hash, standing in for provider ingest bytes.
func simulateGroupTake(t *testing.T, svc *scriptparse.ProductionService, seriesID, episodeID, groupID string) {
	t.Helper()
	prodID := "prod_" + episodeID
	row, err := svc.Records.GetAggregate(port.AggShotGroup, prodID+"_group_"+groupID)
	if err != nil || row == nil {
		t.Fatalf("shot group %s: %v", groupID, err)
	}
	groupRef, err := refFromMap(asMapExt(row.State["group_ref"]))
	if err != nil {
		t.Fatal(err)
	}
	hash := asStringExt(row.State["input_manifest_hash"])
	if hash == "" {
		t.Fatalf("group %s has no input manifest hash", groupID)
	}
	takeID := fmt.Sprintf("%s_take_%s_01", prodID, groupID)
	takeRef := publishArtifact(t, svc, seriesID, "media.take", takeID, map[string]any{
		"kind": "video", "shot_group_ref": refMap(groupRef), "asset_ref": "fas_test_" + groupID,
		"provider_task_ref": "task_test_" + groupID, "input_manifest_hash": hash,
	}, []artifacts.Ref{groupRef})
	if _, err := svc.Records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggMediaTake, ID: takeID, SeriesID: seriesID, EpisodeID: episodeID, Status: "candidate",
		State: map[string]any{"take_ref": refMap(takeRef), "group_id": groupID, "asset_id": "fas_test_" + groupID, "production_id": prodID},
	}); err != nil {
		t.Fatal(err)
	}
	state := map[string]any{}
	for k, v := range row.State {
		state[k] = v
	}
	state["take_refs"] = []any{refMap(takeRef)}
	if _, err := svc.Records.UpdateAggregate(port.AggShotGroup, row.ID, "media_ready", state); err != nil {
		t.Fatal(err)
	}
}

func asMapExt(v any) map[string]any { m, _ := v.(map[string]any); return m }

func TestLockedRevisionPureReorderAndTakeReuse(t *testing.T) {
	svc, llm, seriesID, episodeID, _ := fullProduction(t)
	ctx := context.Background()
	llm.calls = 0
	llm.sceneCalls = nil

	// Reorder the locked script: swap the two scenes without touching content.
	scenes := strings.SplitN(testScript, "\n\n", 2)
	if len(scenes) != 2 {
		t.Fatalf("fixture must have two scenes, got %d", len(scenes))
	}
	reordered := scenes[1] + "\n\n" + scenes[0]
	novel := noveladapt.New(svc.Workspace, svc.Records, svc.Episodes, svc.Series, llm, svc.Calls)
	nextRef, err := novel.ReviseLockedScript(seriesID, episodeID, reordered, "tester", "pure reorder")
	if err != nil {
		t.Fatal(err)
	}

	vnext, err := svc.CreateLockedRevision(episodeID, nextRef, "tester", "pure reorder")
	if err != nil {
		t.Fatal(err)
	}
	report, _, err := svc.GetImpactReport(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if report.StoryImpact != "none" {
		t.Fatalf("pure reorder must have story impact none, got %s (%+v)", report.StoryImpact, report.SceneChanges)
	}
	if len(report.RerunSceneIDs) != 0 || len(report.ReusedSceneIDs) != 2 {
		t.Fatalf("pure reorder must reuse both scenes: %+v", report)
	}
	if len(report.ReusableGroupIDs) != 3 || len(report.InvalidatedGroupIDs) != 0 {
		t.Fatalf("pure reorder must keep both groups reusable by manifest hash: %+v", report)
	}
	if len(report.ReusableTakeIDs) != 3 || len(report.InvalidatedTakeIDs) != 0 {
		t.Fatalf("pure reorder must keep both takes reusable: %+v", report)
	}
	if vnext.Production.StoryLockRef == nil {
		t.Fatal("story lock must carry forward on pure reorder")
	}
	if llm.calls != 0 {
		t.Fatalf("locked_revision planning must not call LLM, got %d", llm.calls)
	}
	// Idempotent: the same lock pair returns the same immutable impact report.
	again, err := svc.CreateLockedRevision(episodeID, nextRef, "tester", "pure reorder")
	if err != nil {
		t.Fatal(err)
	}
	if again.ImpactRef["hash"] != vnext.ImpactRef["hash"] {
		t.Fatal("locked_revision must be idempotent for the same lock pair")
	}

	// Fresh risk review of the carried shots in the new cut order — no scene
	// direction LLM calls — then blueprint re-approval and group recompile.
	if _, err := svc.RunIncrementalRepair(ctx, episodeID, scriptparse.ProductionRunOptions{Model: "test/model", Locale: "zh", ReviewOnly: true}); err != nil {
		t.Fatal(err)
	}
	if len(llm.sceneCalls) != 0 {
		t.Fatalf("pure reorder must not regenerate any scene: %v", llm.sceneCalls)
	}
	if _, err := svc.ApproveProductionBlueprint(episodeID, "", "", "tester", "reordered cut"); err != nil {
		t.Fatal(err)
	}
	groups, err := svc.CompileEpisodeGroups(episodeID, testMediaOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range groups {
		if g.Status != "media_ready" {
			t.Fatalf("pure reorder must reuse takes by manifest hash, got %+v", g)
		}
		row, err := svc.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+g.GroupID)
		if err != nil || row == nil {
			t.Fatalf("group %s: %v", g.GroupID, err)
		}
		if reused, _ := row.State["media_reused"].(bool); !reused || len(asMapsExt(row.State["take_refs"])) == 0 {
			t.Fatalf("group %s must carry reused take refs: %+v", g.GroupID, row.State)
		}
	}
	// No new media takes: reuse is traceable, not duplicated.
	takes, err := svc.Records.ListAggregates(port.AggMediaTake, seriesID, episodeID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(takes) != 3 {
		t.Fatalf("expected exactly the 3 original takes, got %d", len(takes))
	}
	// Re-accept the reused media under the new group versions.
	for _, g := range groups {
		takeID := firstGroupTakeID(t, svc, episodeID, g.GroupID)
		if err := svc.AcceptGroupMedia(episodeID, g.GroupID, takeID, "tester", "reused"); err != nil {
			t.Fatal(err)
		}
	}
	takes, err = svc.Records.ListAggregates(port.AggMediaTake, seriesID, episodeID, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, take := range takes {
		if take.Status != "accepted" {
			t.Fatalf("reused take %s must return to accepted, got %s", take.ID, take.Status)
		}
	}
}

func TestLockedRevisionSceneEditAndIncrementalRepair(t *testing.T) {
	svc, llm, seriesID, episodeID, _ := fullProduction(t)
	ctx := context.Background()

	scenes := strings.SplitN(testScript, "\n\n", 2)
	edited := "第一场 夜·内·茶室\n林婉坐在窗边，手中把玩玉佩。\n青衫客推门而入，目光落在玉佩上，久久不语。\n林婉：你到底是谁？\n青衫客：一个来还债的人。\n林婉站起，玉佩落地。"
	revised := edited + "\n\n" + scenes[1]
	novel := noveladapt.New(svc.Workspace, svc.Records, svc.Episodes, svc.Series, llm, svc.Calls)
	nextRef, err := novel.ReviseLockedScript(seriesID, episodeID, revised, "tester", "edit S001")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateLockedRevision(episodeID, nextRef, "tester", "scene edit"); err != nil {
		t.Fatal(err)
	}
	report, _, err := svc.GetImpactReport(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if report.StoryImpact != "scenes" {
		t.Fatalf("scene edit impact must be scenes, got %s", report.StoryImpact)
	}
	if len(report.RerunSceneIDs) != 1 || report.RerunSceneIDs[0] != "S001" {
		t.Fatalf("only S001 must rerun, got %v", report.RerunSceneIDs)
	}
	if len(report.ReusedSceneIDs) != 1 || report.ReusedSceneIDs[0] != "S002" {
		t.Fatalf("S002 must be reused, got %v", report.ReusedSceneIDs)
	}
	// Gate 1 re-opens on a scene edit, so no media is reusable yet; every old
	// group/take is invalidated (stale/superseded, never deleted). Take reuse
	// by manifest hash is proven by the pure-reorder test above.
	if len(report.InvalidatedGroupIDs) != 3 || len(report.ReusableGroupIDs) != 0 {
		t.Fatalf("scene edit must invalidate both old groups until gates re-approve: %+v", report)
	}
	if len(report.InvalidatedTakeIDs) != 3 || len(report.ReusableTakeIDs) != 0 {
		t.Fatalf("scene edit must invalidate both old takes until gates re-approve: %+v", report)
	}

	llm.calls, llm.sceneCalls = 0, nil
	if _, err := svc.RunIncrementalRepair(ctx, episodeID, scriptparse.ProductionRunOptions{Model: "test/model", Locale: "zh"}); err != nil {
		t.Fatal(err)
	}
	for _, call := range llm.sceneCalls {
		if strings.HasSuffix(call, ":S002") {
			t.Fatalf("incremental repair must not pay LLM for unchanged S002: %v", llm.sceneCalls)
		}
	}
	storyCalls, dirCalls := 0, 0
	for _, call := range llm.sceneCalls {
		if call == "story:S001" {
			storyCalls++
		}
		if call == "direction:S001" {
			dirCalls++
		}
	}
	if storyCalls != 1 || dirCalls != 2 {
		t.Fatalf("repair must regenerate one S001 story pass and the two direction passes, got %v", llm.sceneCalls)
	}
	snap, err := svc.GetProduction(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != "awaiting_blueprint" {
		t.Fatalf("repair must stop at the blueprint checkpoint, got %+v", snap)
	}
	if _, err := svc.ApproveProductionBlueprint(episodeID, "", "", "tester", ""); err != nil {
		t.Fatal(err)
	}

	// Unchanged scene keeps its carried shots; edited scene has fresh shots.
	// The carried S002 shot file must still resolve under the new lock.
	snap, err = svc.GetProduction(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	carried := false
	for _, rm := range asMapsExt(snap.State["shot_refs"]) {
		ref, err := refFromMap(rm)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(ref.ArtifactID, "S002_SH01") {
			body := loadBody(t, svc, ref)
			if body["visual_action"] != "林婉捡玉佩，青衫客巷尾现身" {
				t.Fatalf("carried S002 shot content changed: %+v", body)
			}
			carried = true
		}
	}
	if !carried {
		t.Fatal("S002 shot must carry forward as a published file")
	}
	// Rejected: repairing an unchanged scene must fail loud.
	if _, err := svc.RunIncrementalRepair(ctx, episodeID, scriptparse.ProductionRunOptions{Model: "test/model", Locale: "zh", OnlySceneIDs: []string{"S002"}}); err == nil {
		t.Fatal("repair of unchanged scene must be rejected")
	}
}

func TestProductionRejectsTamperedScriptAndLegacy(t *testing.T) {
	svc, seriesID, episodeID, lockRef := episodeFixture(t)
	// Tamper the episode script copy: hash verification must fail before LLM.
	path := filepath.Join(svc.Files.Root, "series", seriesID, "seasons", "01", "episodes", episodeID, "scripts",
		lockRef.ArtifactID, "script.md")
	if err := os.WriteFile(path, []byte("被篡改的剧本内容，足够长足够长足够长。"), 0o644); err != nil {
		t.Fatal(err)
	}
	llm := svc.LLM.(*productionLLM)
	if _, err := svc.RunProductionBlueprint(context.Background(), episodeID, scriptparse.ProductionRunOptions{Model: "m"}); err == nil || !strings.Contains(err.Error(), "tampered") {
		t.Fatalf("tampered script must fail loud: %v", err)
	}
	if llm.calls != 0 {
		t.Fatal("tampered script must not incur LLM cost")
	}
}

// Scene/prop reference images are optional production inputs: text-only entities
// still compile, an imported image is submitted and numbered, and clearing the
// image falls back to text instead of resurrecting the old binding.
func TestEntityInputsAcceptTextOnlyAndClearImages(t *testing.T) {
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	// Reference-capable snapshot: the optional image must be accepted when present.
	opts := controlledMediaOptions()

	sceneGroup := func() *scriptparse.MediaGroupPreview {
		t.Helper()
		groups, err := svc.PreviewEpisodeGroups(episodeID, opts)
		if err != nil {
			t.Fatalf("preview groups: %v", err)
		}
		for i := range groups {
			if groups[i].SceneID == "S001" {
				return &groups[i]
			}
		}
		t.Fatal("S001 group missing from preview")
		return nil
	}

	// 1) Text-only is a valid input: no reference submitted, description injected.
	textOnly := sceneGroup()
	if len(textOnly.References) != 0 {
		t.Fatalf("text-only scene must submit no references: %+v", textOnly.References)
	}
	if !strings.Contains(textOnly.ScenePrompt, "木窗暖灯") {
		t.Fatalf("scene description must reach the prompt:\n%s", textOnly.ScenePrompt)
	}
	// Text-only groups have no styled reference image, so the compile carries
	// the visual style as a prompt fallback.
	if !strings.Contains(textOnly.ScenePrompt, "雨夜青灰") {
		t.Fatalf("text-only group must carry the visual style fallback:\n%s", textOnly.ScenePrompt)
	}
	// An explicit style (the series-selected visual style sent by the editor)
	// overrides the parse-time fallback.
	opts.StyleAnchor = "视觉风格覆盖测试"
	styled := sceneGroup()
	if !strings.Contains(styled.ScenePrompt, "视觉风格覆盖测试") || strings.Contains(styled.ScenePrompt, "雨夜青灰") {
		t.Fatalf("explicit style must override the parse fallback:\n%s", styled.ScenePrompt)
	}
	opts.StyleAnchor = ""

	// 2) An imported image is attached and cited with its exact legend index.
	if _, err := svc.BindEntityInput(episodeID, "location", "loc_teahouse", "茶室", "木窗暖灯，雨声，青瓷茶具", "loc_teahouse_default", "fas_scene_tea", "image", "location"); err != nil {
		t.Fatal(err)
	}
	withImage := sceneGroup()
	if len(withImage.References) != 1 || withImage.References[0].AssetRef != "fas_scene_tea" {
		t.Fatalf("bound scene image must be submitted: %+v", withImage.References)
	}
	if !strings.Contains(withImage.ScenePrompt, "参考图：图1") {
		t.Fatalf("scene image must be cited as 图1:\n%s", withImage.ScenePrompt)
	}
	// Once a styled reference image exists, the motion prompt must not repeat
	// the style paragraph and risk fighting the frame.
	if strings.Contains(withImage.ScenePrompt, "雨夜青灰") {
		t.Fatalf("reference group must not duplicate the visual style text:\n%s", withImage.ScenePrompt)
	}

	// 3) Clearing the image keeps the edited text and drops the reference.
	if _, err := svc.BindEntityInput(episodeID, "location", "loc_teahouse", "茶室", "木窗暖灯，雨声，落雪", "loc_teahouse_default", "", "", ""); err != nil {
		t.Fatal(err)
	}
	cleared := sceneGroup()
	if len(cleared.References) != 0 {
		t.Fatalf("clearing the image must drop the reference: %+v", cleared.References)
	}
	if !strings.Contains(cleared.ScenePrompt, "落雪") {
		t.Fatalf("edited description must reach the prompt:\n%s", cleared.ScenePrompt)
	}

	// 4) Character identity keeps its required-image contract.
	if _, err := svc.BindEntityInput(episodeID, "character", "char_linwan", "", "", "", "", "", ""); err == nil {
		t.Fatal("optional-image inputs must reject character identity")
	}
}
