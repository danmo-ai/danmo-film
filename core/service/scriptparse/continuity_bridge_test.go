package scriptparse

import (
	"strings"
	"testing"
)

func TestContinuitySeedOpeningAndShotBindings(t *testing.T) {
	source := "第1集 内景 日\n林夏走进屋内，回身关上房门。\n她拿出钥匙，把它放进自己的口袋。"
	pipe, err := Preprocess(source, "第二集")
	if err != nil {
		t.Fatal(err)
	}
	pipe.ContinuityBridge = &ContinuityBridge{
		PreviousEpisodeID:     "ep1",
		PreviousEndingSummary: "林夏握着钥匙站在门外。",
		ExitState: EpisodeExitState{
			CharacterLookIDs: map[string]string{"char_1": "look_rain"},
			PropHolderIDs:    map[string]string{"prop_key": "char_1"},
		},
	}
	pipe.Continuity = &ContinuityReport{SceneStates: []ContinuityState{
		{SceneID: pipe.SceneIndex[0].SceneID},
	}}
	ContinuitySeed(pipe)
	got := pipe.Continuity.SceneStates[0]
	if got.CharacterLookIDs["char_1"] != "look_rain" || got.PropHolderIDs["prop_key"] != "char_1" {
		t.Fatalf("inherited structured state missing: %+v", got)
	}
	if pipe.SourceDocument.Text != source || strings.Contains(pipe.SourceDocument.Text, "站在门外") {
		t.Fatal("continuity context polluted the current episode source")
	}
	pipe.ShotList = []ShotListItem{{
		ShotID: "sh1", SceneID: got.SceneID,
		CastBindings: []ShotCastBinding{{CharacterID: "char_1"}},
	}}
	ApplyStructuredBindingsToShots(pipe)
	if pipe.ShotList[0].CastBindings[0].LookID != "look_rain" {
		t.Fatalf("shot look binding missing: %+v", pipe.ShotList[0])
	}
	pipe.GenPackages = []GenerationPackage{{
		ShotID: "sh1", KeyframePrompt: "林夏", VideoPrompt: "进屋",
	}}
	ApplyStructuredBindingsToShots(pipe)
	if pipe.GenPackages[0].KeyframePrompt != "林夏" || pipe.GenPackages[0].VideoPrompt != "进屋" {
		t.Fatal("shot binding mutated generation prompt text")
	}
}

func TestContinuitySeedCurrentEpisodeOverridesInheritedLook(t *testing.T) {
	pipe := &ScriptPipeline{
		SceneIndex: []SceneIndexEntry{{SceneID: "S01"}, {SceneID: "S02"}},
		ContinuityBridge: &ContinuityBridge{
			PreviousEndingSummary: "上一集结尾",
			ExitState:             EpisodeExitState{CharacterLookIDs: map[string]string{"char_1": "look_old"}},
		},
		Continuity: &ContinuityReport{SceneStates: []ContinuityState{
			{SceneID: "S01", CharacterLookIDs: map[string]string{"char_1": "look_new"}},
			{SceneID: "S02"},
		}},
	}
	ContinuitySeed(pipe)
	if pipe.Continuity.SceneStates[0].CharacterLookIDs["char_1"] != "look_new" {
		t.Fatal("inherited state overwrote the current episode's explicit state")
	}
	if pipe.Continuity.SceneStates[1].CharacterLookIDs["char_1"] != "look_new" {
		t.Fatal("current episode state did not carry to later scene")
	}
}

func TestFinalizeEpisodeExitNilContinuityBridge(t *testing.T) {
	pipe := &ScriptPipeline{
		VersionID:  "v1",
		SceneIndex: []SceneIndexEntry{{SceneID: "S01"}},
		Continuity: &ContinuityReport{SceneStates: []ContinuityState{{
			SceneID: "S01", ExitNotes: "雨停，行者收杖。",
		}}},
		Workflow: WorkflowState{FactsApproved: true, AwaitingReview: "blueprint"},
		ShotList: []ShotListItem{{ShotID: "sh1", SceneID: "S01", DurationSec: 5}},
	}
	exit, err := FinalizeEpisodeExit(pipe)
	if err != nil {
		t.Fatal(err)
	}
	if exit.EndingSummary != "雨停，行者收杖。" || exit.SourceEpisodeID != "" {
		t.Fatalf("unexpected exit: %+v", exit)
	}
}

func TestApproveShotsPersistsReviewedExit(t *testing.T) {
	pipe := &ScriptPipeline{
		SchemaVersion:    PipelineSchemaVersion,
		VersionID:        "v2",
		SceneIndex:       []SceneIndexEntry{{SceneID: "S01"}},
		StoryLockHash:    "source",
		SourceHash:       "source",
		EntityRegistry:   &EntityRegistry{Characters: []RegistryCharacter{{CharacterID: "char_1", Name: "林夏", Role: "protagonist", Looks: []RegistryLook{{LookID: "look_rain"}}}}},
		ContinuityBridge: &ContinuityBridge{CurrentEpisodeID: "ep2"},
		Continuity: &ContinuityReport{SceneStates: []ContinuityState{{
			SceneID: "S01", ExitNotes: "林夏进门，钥匙仍在手中。",
			CharacterLookIDs: map[string]string{"char_1": "look_rain"},
			PropHolderIDs:    map[string]string{"prop_key": "char_1"},
		}}},
		SceneArtifacts: map[string]*SceneArtifact{
			"S01": {Analysis: &SceneAnalysis{Beats: []SceneBeat{{BeatID: "S01_B01"}}}},
		},
		Workflow: WorkflowState{FactsApproved: true, AwaitingReview: "blueprint"},
		ShotList: []ShotListItem{{
			ShotID: "sh1", SceneID: "S01", SourceBeatIDs: []string{"S01_B01"}, DurationSec: 5, NarrativePurpose: "承接",
			ArtifactVersion: "v2", AudioPlan: &AudioPlan{Mode: "silent"},
		}},
		GenPackages: []GenerationPackage{{
			ShotID: "sh1", KeyframePrompt: "林夏", ArtifactVersion: "v2",
		}},
		AuditReport: &AuditReport{SourceVersionID: "v2"},
	}
	pipe.ShotList[0].PlanVersion = "v2"
	hash, err := ShotArtifactManifestHash(pipe.ShotList[0])
	if err != nil {
		t.Fatal(err)
	}
	pipe.ShotList[0].InputManifestHash = hash
	if err := approveDirectionTechnical(pipe); err != nil {
		t.Fatal(err)
	}
	if pipe.EpisodeExit == nil || pipe.EpisodeExit.SourceEpisodeID != "ep2" ||
		pipe.EpisodeExit.EndingSummary != "林夏进门，钥匙仍在手中。" {
		t.Fatalf("reviewed exit not persisted: %+v", pipe.EpisodeExit)
	}
	if pipe.EpisodeExit.PropHolderIDs["prop_key"] != "char_1" {
		t.Fatalf("prop ownership lost: %+v", pipe.EpisodeExit)
	}
}
