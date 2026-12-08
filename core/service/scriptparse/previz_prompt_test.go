package scriptparse

import (
	"strings"
	"testing"
)

func TestBuildPrevizPromptCarriesSpatialFacts(t *testing.T) {
	pipe, shot := spatialTestPipeline()
	if err := CompileShotSpatial(pipe, &shot); err != nil {
		t.Fatal(err)
	}
	pipe.ShotList = []ShotListItem{shot}
	prompt := BuildPrevizPrompt(pipe, ShotGroupPlan{
		GroupID: "SG_S001_01", SceneID: shot.SceneID, ShotIDs: []string{shot.ShotID}, DurationSec: shot.DurationSec,
	}, "720x1280")
	if strings.TrimSpace(prompt) == "" {
		t.Fatal("previz prompt is empty")
	}
	for _, want := range []string{
		"白模预演", "720x1280", "24 fps", "米制", "底面中心",
		"相机", "position=", "lens=", "刘明", "陆沉",
		"不要切镜", "不要越轴", "完成后回到 Film",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("previz prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestBuildPrevizPromptRequiresShots(t *testing.T) {
	if got := BuildPrevizPrompt(&ScriptPipeline{}, ShotGroupPlan{GroupID: "empty"}, "720x1280"); got != "" {
		t.Fatalf("empty group must not invent a prompt: %q", got)
	}
}
