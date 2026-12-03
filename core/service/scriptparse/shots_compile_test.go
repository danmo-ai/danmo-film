package scriptparse

import (
	"strings"
	"testing"
)

func TestCompileStartVisualAndVideo(t *testing.T) {
	sh := ShotListItem{
		ShotSize:           "中景",
		CameraAngle:        "平视",
		CameraMovement:     "dolly_in",
		VisualAction:       "芒鞋踏过水面",
		CharactersOnScreen: []string{"行者"},
		DurationSec:        8,
		ContinuityNotes:    "涟漪荡开",
	}
	start := compileStartVisual(sh)
	if !strings.Contains(start, "中景") || !strings.Contains(start, "起始态势") || !strings.Contains(start, "行者") {
		t.Fatalf("start=%q", start)
	}
	video := compileVideoPrompt(sh)
	if !strings.Contains(video, "镜头缓缓推进") || !strings.Contains(video, "8s") {
		t.Fatalf("video=%q", video)
	}
	sh.CameraMovement = "static"
	videoStatic := compileVideoPrompt(sh)
	if strings.Contains(videoStatic, "推进") || strings.Contains(videoStatic, "摇") {
		t.Fatalf("static must not invent move: %q", videoStatic)
	}
}

func TestPromptTooThin(t *testing.T) {
	if !promptTooThin("", "a") {
		t.Fatal("empty")
	}
	if !promptTooThin("芒鞋踏过水面", "芒鞋踏过水面") {
		t.Fatal("same as action")
	}
	if promptTooThin("中景，平视，行者青衫湿透立于雨竹小径", "芒鞋踏过水面") {
		t.Fatal("rich prompt should pass")
	}
}

func TestShotsFromPipelineCompilesAndBindsBeatLocation(t *testing.T) {
	pipe := &ScriptPipeline{
		SceneIndex: []SceneIndexEntry{{SceneID: "S001", Heading: "竹林"}},
		EntityRegistry: &EntityRegistry{
			Characters: []RegistryCharacter{{
				CharacterID: "char_1", Name: "行者",
				Looks: []RegistryLook{{LookID: "char_1_default", Label: "默认"}},
			}},
			Locations: []RegistryLocation{
				{LocationID: "loc_bamboo", Name: "竹林", Body: "雨落竹叶，小径湿滑"},
				{LocationID: "loc_moon", Name: "青天明月", Body: "云散之后的青天与明月"},
			},
		},
		SceneArtifacts: map[string]*SceneArtifact{
			"S001": {
				SceneID: "S001",
				Analysis: &SceneAnalysis{
					Beats: []SceneBeat{
						{BeatID: "S001_B01", SourceEvent: "雨落竹林湿青衫"},
						{BeatID: "S001_B07", SourceEvent: "与明月对饮，雨声渐远山色渐明"},
					},
				},
			},
		},
		ShotList: []ShotListItem{
			{
				ShotID: "S001_SH01", SceneID: "S001", SourceBeatIDs: []string{"S001_B01"},
				ShotSize: "全景", CameraAngle: "平视", CameraMovement: "static",
				VisualAction: "雨落竹林，行者青衫湿透", CharactersOnScreen: []string{"行者"},
				DurationSec: 8, ContinuityNotes: "雨丝持续",
			},
			{
				ShotID: "S001_SH07", SceneID: "S001", SourceBeatIDs: []string{"S001_B07"},
				ShotSize: "全景", CameraAngle: "仰视", CameraMovement: "tilt_up",
				VisualAction: "行者于青天明月下对饮", CharactersOnScreen: []string{"行者"},
				DurationSec: 8,
			},
		},
		// No GenPackages — editor must still get compiled prompts + location binds.
	}
	shots := ShotsFromPipeline(pipe)
	if len(shots) != 2 {
		t.Fatalf("shots=%d", len(shots))
	}
	s0 := shots[0]
	if s0["narrative_beat_index"] != 0 {
		t.Fatalf("beat0 index=%v", s0["narrative_beat_index"])
	}
	start0 := asString(s0["start_visual_prompt"])
	if !strings.Contains(start0, "全景") || !strings.Contains(start0, "起始态势") {
		t.Fatalf("expected compiled start, got %q", start0)
	}
	look0, _ := s0["scene_look"].(map[string]any)
	if asString(look0["scene_id"]) != "loc_bamboo" {
		t.Fatalf("shot0 scene_look=%v", look0)
	}

	s1 := shots[1]
	if s1["narrative_beat_index"] != 1 {
		t.Fatalf("beat7 index=%v", s1["narrative_beat_index"])
	}
	video1 := asString(s1["video_prompt"])
	if !strings.Contains(video1, "上仰") {
		t.Fatalf("video should include tilt: %q", video1)
	}
	look1, _ := s1["scene_look"].(map[string]any)
	if asString(look1["scene_id"]) != "loc_moon" {
		t.Fatalf("shot7 scene_look=%v (must not fall back to bamboo)", look1)
	}
}

func TestShotsFromPipelineUsesGenPackLocation(t *testing.T) {
	pipe := &ScriptPipeline{
		SceneIndex: []SceneIndexEntry{{SceneID: "S001"}},
		EntityRegistry: &EntityRegistry{
			Locations: []RegistryLocation{
				{LocationID: "loc_a", Name: "竹林"},
				{LocationID: "loc_b", Name: "烟雨彼岸"},
			},
		},
		SceneArtifacts: map[string]*SceneArtifact{
			"S001": {Analysis: &SceneAnalysis{Beats: []SceneBeat{{BeatID: "B1", SourceEvent: "提灯"}}}},
		},
		ShotList: []ShotListItem{{
			ShotID: "SH1", SceneID: "S001", SourceBeatIDs: []string{"B1"},
			VisualAction: "行者提灯", DurationSec: 5, CameraMovement: "static",
		}},
		GenPackages: []GenerationPackage{{
			ShotID: "SH1", LocationID: "loc_b",
			StartVisual:    "中景，行者提灯立于烟雨岸边，灯火映湿石",
			VideoPrompt:    "行者提灯缓步走向彼岸，镜头轻微推进，5s",
			KeyframePrompt: "中景，行者提灯立于烟雨岸边",
		}},
	}
	shots := ShotsFromPipeline(pipe)
	look, _ := shots[0]["scene_look"].(map[string]any)
	if asString(look["scene_id"]) != "loc_b" {
		t.Fatalf("genpack location ignored: %v", look)
	}
	if asString(shots[0]["start_visual_prompt"]) != "中景，行者提灯立于烟雨岸边，灯火映湿石" {
		t.Fatalf("should keep rich genpack start")
	}
}

func TestResolveShotSceneLookNoFirstFallback(t *testing.T) {
	pipe := &ScriptPipeline{
		EntityRegistry: &EntityRegistry{
			Locations: []RegistryLocation{
				{LocationID: "loc_a", Name: "竹林", Body: "雨落竹叶"},
				{LocationID: "loc_b", Name: "远山江岸", Body: "远山沉默"},
			},
		},
	}
	look := resolveShotSceneLook(pipe, GenerationPackage{}, ShotListItem{VisualAction: "路人走过"})
	if len(look) != 0 {
		t.Fatalf("expected empty scene_look, got %v", look)
	}
}
