package scriptparse

import (
	"fmt"
	"testing"
)

func TestLintPipelineDialogueRequiresResolvedSpeakerAndVerbatimOccurrence(t *testing.T) {
	pipe := qualityLintPipeline()
	breakdown := pipe.SceneArtifacts["S01"].Breakdown
	breakdown.DialogueOccurrences = []DialogueOccurrence{
		{OccurrenceID: "S01_D01", SpeakerID: "", ResolutionStatus: "unresolved", Text: "别走。", Evidence: &Evidence{SourceStartLine: 2, SourceEndLine: 2, Quote: "别走。"}},
		{OccurrenceID: "S01_D02", SpeakerID: "char_b", ResolutionStatus: "resolved", Text: "我马上回来", Evidence: &Evidence{SourceStartLine: 3, SourceEndLine: 3, Quote: "我马上回来。"}},
	}
	pipe.ShotList[0].DialogueLines = []DialogueLine{
		{OccurrenceID: "S01_D01", SpeakerID: "", Text: "别走。"},
		{OccurrenceID: "S01_D02", SpeakerID: "char_a", Text: "我马上回来"},
	}
	assertQualityCategories(t, LintPipeline(pipe), "dialogue_speaker_unresolved", "dialogue_not_verbatim")
}

func TestLintPipelineR2DialogueVerbatimBoundsAndText(t *testing.T) {
	tests := []struct {
		name       string
		occurrence DialogueOccurrence
		want       string
	}{
		{
			name: "punctuation drift", want: "dialogue_not_verbatim",
			occurrence: DialogueOccurrence{OccurrenceID: "S01_D01", SpeakerID: "char_a", ResolutionStatus: "resolved", Text: "别走", Evidence: &Evidence{SourceStartLine: 2, SourceEndLine: 2, Quote: "别走。"}},
		},
		{
			name: "quote outside evidence lines", want: "dialogue_not_verbatim",
			occurrence: DialogueOccurrence{OccurrenceID: "S01_D01", SpeakerID: "char_a", ResolutionStatus: "resolved", Text: "我马上回来。", Evidence: &Evidence{SourceStartLine: 2, SourceEndLine: 2, Quote: "我马上回来。"}},
		},
		{
			name: "out of document bounds", want: "dialogue_not_verbatim",
			occurrence: DialogueOccurrence{OccurrenceID: "S01_D01", SpeakerID: "char_a", ResolutionStatus: "resolved", Text: "别走。", Evidence: &Evidence{SourceStartLine: 2, SourceEndLine: 99, Quote: "别走。"}},
		},
		{
			name: "missing quote", want: "dialogue_not_verbatim",
			occurrence: DialogueOccurrence{OccurrenceID: "S01_D01", SpeakerID: "char_a", ResolutionStatus: "resolved", Text: "别走。", Evidence: &Evidence{SourceStartLine: 2, SourceEndLine: 2}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pipe := qualityLintPipeline()
			pipe.SceneArtifacts["S01"].Breakdown.DialogueOccurrences = []DialogueOccurrence{test.occurrence}
			pipe.ShotList = nil
			assertQualityCategories(t, LintPipeline(pipe), test.want)
		})
	}
}

func TestLintPipelineAcceptsExactVerbatimDialogueAndProductionEnrichment(t *testing.T) {
	pipe := qualityLintPipeline()
	pipe.SceneArtifacts["S01"].Breakdown.DialogueOccurrences = []DialogueOccurrence{{
		OccurrenceID: "S01_D01", SpeakerID: "char_a", ResolutionStatus: "resolved", Text: "别走。",
		Evidence: &Evidence{SourceStartLine: 2, SourceEndLine: 2, Quote: "别走。"},
	}}
	pipe.ShotList[0].Dialogue = "别走。"
	pipe.ShotList[0].DialogueLines = []DialogueLine{{OccurrenceID: "S01_D01", SpeakerID: "char_a", Text: "别走。", Performance: "压低声音，停顿后说出口"}}
	pipe.ShotList[0].PerformancePlans[0].ActionBeats = []ActionBeat{{StartSec: 0, EndSec: 2.5, Action: "伸手", MicroAction: "手指收紧", Expression: "克制"}}
	pipe.ShotList[0].CameraMove = &CameraMove{Type: "dolly_in", StartFraming: "全景", EndFraming: "近景", Subject: "甲"}
	findings := LintPipeline(pipe)
	for _, finding := range findings {
		if finding.Severity == "blocker" || finding.Severity == "major" {
			t.Fatalf("valid exact dialogue and production enrichment flagged: %+v", finding)
		}
	}
}

func TestLintPipelineActionBeatDurationAndBounds(t *testing.T) {
	tests := []struct {
		name  string
		beats []ActionBeat
	}{
		{name: "negative start", beats: []ActionBeat{{StartSec: -1, EndSec: 2, Action: "伸手"}}},
		{name: "zero duration", beats: []ActionBeat{{StartSec: 1, EndSec: 1, Action: "伸手"}}},
		{name: "beyond shot", beats: []ActionBeat{{StartSec: 4, EndSec: 6, Action: "伸手"}}},
		{name: "overlap", beats: []ActionBeat{{StartSec: 0, EndSec: 2, Action: "伸手"}, {StartSec: 1, EndSec: 3, Action: "回头"}}},
		{name: "empty performance", beats: []ActionBeat{{StartSec: 0, EndSec: 2}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pipe := qualityLintPipeline()
			pipe.ShotList[0].PerformancePlans[0].ActionBeats = test.beats
			findings := LintPipeline(pipe)
			if test.name == "empty performance" {
				assertQualityCategories(t, findings, "action_beat_empty")
			} else {
				assertQualityCategories(t, findings, "action_beat_bounds_invalid")
			}
			for _, finding := range findings {
				if finding.Category == "action_beat_bounds_invalid" && (finding.Stage != "r5b" || finding.FieldPath == "") {
					t.Fatalf("action finding is not repair-addressable: %+v", finding)
				}
			}
		})
	}
}

func TestLintPipelineCameraFields(t *testing.T) {
	pipe := qualityLintPipeline()
	pipe.ShotList[0].CameraAngle = ""
	pipe.ShotList[0].CameraMovement = ""
	assertQualityCategories(t, LintPipeline(pipe), "camera_field_required")

	pipe = qualityLintPipeline()
	pipe.ShotList[0].CameraMove = &CameraMove{Type: "dolly_in", StartFraming: "全景"}
	findings := assertQualityCategories(t, LintPipeline(pipe), "camera_move_incomplete")
	for _, finding := range findings {
		if finding.Category == "camera_move_incomplete" && finding.FieldPath != "shot_list[0].camera_move" {
			t.Fatalf("unexpected camera path: %+v", finding)
		}
	}
}

func TestLintPipelineRejectsUnboundCastLocationAndPerformance(t *testing.T) {
	pipe := qualityLintPipeline()
	pipe.ShotList[0].CastBindings = []ShotCastBinding{{CharacterID: "char_missing", LookID: "char_missing_default"}}
	pipe.ShotList[0].LocationID = "loc_missing"
	pipe.ShotList[0].LocationLookID = "loc_missing_default"
	pipe.ShotList[0].PerformancePlans = []PerformancePlan{{CharacterID: "char_b"}}
	assertQualityCategories(t, LintPipeline(pipe), "unbound_character_id", "unbound_location_id", "unbound_look_id", "unbound_performance_character")

	pipe = qualityLintPipeline()
	pipe.Continuity = &ContinuityReport{SceneStates: []ContinuityState{{
		SceneID: "S01", LocationID: "loc_missing", CharacterLookIDs: map[string]string{"char_a": "look_other"}, CharacterStates: map[string]string{"char_missing": "受伤"},
	}}}
	assertQualityCategories(t, LintPipeline(pipe), "unbound_location_id", "unbound_character_id", "unbound_look_id")
}

func TestLintPipelineRejectsLegacyUnresolvedIDsDeterministically(t *testing.T) {
	pipe := qualityLintPipeline()
	pipe.SceneArtifacts["S01"].Breakdown.DialogueOccurrences = []DialogueOccurrence{{
		OccurrenceID: "tmp_dialogue", SpeakerID: "char_a", ResolutionStatus: "resolved", Text: "别走。",
		Evidence: &Evidence{SourceStartLine: 2, SourceEndLine: 2, Quote: "别走。"},
	}}
	pipe.ShotList[0].CastBindings = []ShotCastBinding{{CharacterID: "char_a", LookID: "pending_look"}}
	pipe.ShotList[0].LocationID = "unresolved_location"
	first := LintPipeline(pipe)
	second := LintPipeline(pipe)
	assertQualityCategories(t, first, "legacy_unresolved_id")
	if len(first) != len(second) {
		t.Fatalf("lint IDs are not deterministic: first=%d second=%d", len(first), len(second))
	}
	for i := range first {
		if first[i].FindingID != fmt.Sprintf("RULE_%03d", i+1) || first[i].FindingID != second[i].FindingID || first[i].Category != second[i].Category {
			t.Fatalf("non-deterministic findings: first=%+v second=%+v", first[i], second[i])
		}
	}
}

func TestLintPipelineContinuityFindingsAreDeterministic(t *testing.T) {
	pipe := qualityLintPipeline()
	pipe.Continuity = &ContinuityReport{SceneStates: []ContinuityState{{
		SceneID:          "S01",
		CharacterLookIDs: map[string]string{"char_z": "look_z", "char_x": "look_x", "char_a": "wrong_look"},
		CharacterStates:  map[string]string{"char_z": "wet", "char_x": "injured", "char_a": "wet"},
	}}}
	first := LintPipeline(pipe)
	for run := 0; run < 30; run++ {
		next := LintPipeline(pipe)
		if len(next) != len(first) {
			t.Fatalf("finding count changed on run %d: first=%d next=%d", run, len(first), len(next))
		}
		for i := range first {
			if first[i].FindingID != next[i].FindingID || first[i].FieldPath != next[i].FieldPath || first[i].Category != next[i].Category {
				t.Fatalf("finding order changed on run %d at %d: first=%+v next=%+v", run, i, first[i], next[i])
			}
		}
	}
}

func qualityLintPipeline() *ScriptPipeline {
	return &ScriptPipeline{
		VersionID: "ver_quality",
		SourceDocument: &SourceDocument{Lines: []string{
			"内景 房间 夜",
			"甲：别走。",
			"乙：我马上回来。",
		}},
		EntityRegistry: &EntityRegistry{
			Characters: []RegistryCharacter{
				{CharacterID: "char_a", Name: "甲", Role: "protagonist", VisualIdentity: "青衫", Looks: []RegistryLook{{LookID: "char_a_default"}}},
				{CharacterID: "char_b", Name: "乙", Role: "supporting", VisualIdentity: "长袍", Looks: []RegistryLook{{LookID: "char_b_default"}}},
			},
			Locations: []RegistryLocation{{LocationID: "loc_room", Name: "房间", Looks: []RegistryLook{{LookID: "loc_room_default"}}}},
		},
		SceneIndex: []SceneIndexEntry{{SceneID: "S01", StoryTime: "NIGHT", SourceStartLine: 1, SourceEndLine: 3}},
		SceneArtifacts: map[string]*SceneArtifact{"S01": {
			SceneID:   "S01",
			Breakdown: &SceneBreakdown{ArtifactID: "SCENE_BREAKDOWN_S01", ArtifactVersion: "ver_quality", SceneID: "S01", StoryTime: "NIGHT", CastPresent: []string{"甲", "乙"}, CastPresentIDs: []string{"char_a", "char_b"}, LocationID: "loc_room", LocationLookID: "loc_room_default"},
			Analysis:  &SceneAnalysis{ArtifactID: "SCENE_ANALYSIS_S01", ArtifactVersion: "ver_quality", SceneID: "S01", Beats: []SceneBeat{{BeatID: "S01_B01", SourceEvent: "甲挽留乙", SourceStartLine: 2, SourceEndLine: 2}}},
		}},
		ShotList: []ShotListItem{{
			ShotID: "S01_SH01", ArtifactVersion: "ver_quality", SceneID: "S01", SourceBeatIDs: []string{"S01_B01"},
			ShotSize: "近景", CameraAngle: "平视", CameraMovement: "static", DurationSec: 5,
			CastBindings: []ShotCastBinding{{CharacterID: "char_a", LookID: "char_a_default"}}, LocationID: "loc_room", LocationLookID: "loc_room_default",
			PerformancePlans: []PerformancePlan{{CharacterID: "char_a"}},
		}},
	}
}

func assertQualityCategories(t *testing.T, findings []RuleFinding, categories ...string) []RuleFinding {
	t.Helper()
	for _, category := range categories {
		found := false
		for _, finding := range findings {
			if finding.Category == category {
				found = true
				if finding.Status != "open" || finding.FieldPath == "" || finding.ArtifactID == "" {
					t.Fatalf("incomplete %s finding: %+v", category, finding)
				}
			}
		}
		if !found {
			t.Fatalf("missing category %q in %+v", category, findings)
		}
	}
	return findings
}
