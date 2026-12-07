package scriptparse

import (
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

func seamTestShot(id, sceneID string, duration float64) ShotListItem {
	return ShotListItem{ShotID: id, SceneID: sceneID, LocationID: "loc", LocationLookID: "look", DurationSec: duration}
}

func TestNormalizeShotTransitionPixelRules(t *testing.T) {
	if _, err := NormalizeShotTransition(&ShotTransition{Kind: "cut_on_action", Continuity: "pixel_frame"}); err == nil {
		t.Fatal("pixel continuity without a motivation must fail")
	}
	if _, err := NormalizeShotTransition(&ShotTransition{Kind: "dissolve", Continuity: "pixel_video", Motivation: "x"}); err == nil {
		t.Fatal("a dissolve cannot be a pixel-continuation seam")
	}
	tr, err := NormalizeShotTransition(&ShotTransition{Kind: "cut_on_action", Continuity: "pixel_video", Motivation: "推门动作中途硬切"})
	if err != nil {
		t.Fatal(err)
	}
	if tr.MayMerge() || tr.Kind != TransitionCutOnAction || tr.Continuity != SeamPixelVideo {
		t.Fatalf("normalized seam = %+v", tr)
	}
}

func TestApplyShotSeamDerivesControlMode(t *testing.T) {
	sh := seamTestShot("S001_SH02", "S001", 5)
	sh.TransitionIn = &ShotTransition{Kind: TransitionCutOnAction, Continuity: SeamPixelFrame, Motivation: "连续动作"}
	if err := applyShotSeam(&sh, true); err != nil {
		t.Fatal(err)
	}
	if sh.ControlMode != ControlModeContinueTail {
		t.Fatalf("control mode = %s", sh.ControlMode)
	}
	first := seamTestShot("S001_SH01", "S001", 5)
	first.TransitionIn = &ShotTransition{Kind: TransitionCutOnAction, Continuity: SeamPixelFrame, Motivation: "连续动作"}
	if err := applyShotSeam(&first, false); err == nil {
		t.Fatal("the first shot cannot continue a tail")
	}
}

func TestBuildShotGroupsAreAtomic(t *testing.T) {
	shots := []ShotListItem{
		seamTestShot("S001_SH01", "S001", 4), seamTestShot("S001_SH02", "S001", 4),
		seamTestShot("S001_SH03", "S001", 4), seamTestShot("S001_SH04", "S001", 4),
	}
	shots[1].DialogueLines = []DialogueLine{{OccurrenceID: "D01", Text: "同说话人", SpeakerID: "char_a"}}
	shots[2].DialogueLines = []DialogueLine{{OccurrenceID: "D02", Text: "仍是同说话人", SpeakerID: "char_a"}}
	shots[3].TransitionIn = &ShotTransition{Kind: TransitionMatchCut, Motivation: "匹配剪辑"}
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, Workflow: WorkflowState{ShotsApproved: true}, ShotList: shots}
	for _, capability := range []port.OmniCapability{
		{ModelID: "m", OmniMultishot: true, MaxGroupDuration: 60, MaxReferences: 10},
		{ModelID: "m", OmniMultishot: false, ReferenceGroup: true, MaxGroupDuration: 60, MaxReferences: 10},
	} {
		groups, err := BuildShotGroups(pipe, capability)
		if err != nil {
			t.Fatal(err)
		}
		if len(groups) != len(shots) {
			t.Fatalf("editorial shots must stay atomic: %d", len(groups))
		}
		for i, group := range groups {
			if len(group.ShotIDs) != 1 || group.ShotIDs[0] != shots[i].ShotID {
				t.Fatalf("non-atomic group: %+v", group)
			}
		}
	}
}

func TestShotReuseManifestHashIgnoresSceneOrdinals(t *testing.T) {
	a := seamTestShot("S001_SH02", "S001", 6)
	a.SourceBeatIDs = []string{"S001_B01"}
	a.VisualAction = "林婉站起"
	a.DialogueLines = []DialogueLine{{OccurrenceID: "S001_D01", Text: "你来了", SpeakerID: "char_a"}}
	b := a
	b.ShotID, b.SceneID = "S002_SH02", "S002"
	b.SourceBeatIDs = []string{"S002_B01"}
	b.DialogueLines = []DialogueLine{{OccurrenceID: "S002_D01", Text: "你来了", SpeakerID: "char_a"}}
	ha, err := ShotReuseManifestHash(a)
	if err != nil {
		t.Fatal(err)
	}
	hb, err := ShotReuseManifestHash(b)
	if err != nil {
		t.Fatal(err)
	}
	if ha != hb {
		t.Fatalf("a pure scene renumber changed reuse hash: %s != %s", ha, hb)
	}
	b.VisualAction = "林婉坐下"
	hb, err = ShotReuseManifestHash(b)
	if err != nil {
		t.Fatal(err)
	}
	if ha == hb {
		t.Fatal("a content change must invalidate reuse")
	}
}

func TestLintShotSeamsFindsAxisAndHandoffJumps(t *testing.T) {
	shots := []ShotListItem{seamTestShot("S001_SH01", "S001", 5), seamTestShot("S001_SH02", "S001", 5)}
	shots[0].Blocking = &ShotBlocking{AxisID: "axis_1", AxisSide: "A", AxisDescription: "摄像机位于窗侧", Subjects: []SubjectBlocking{{CharacterID: "char_a", ScreenSide: "left", Facing: "camera_right", ExitScreenSide: "right", ExitFacing: "camera_left", ExitHandProps: []string{"prop_jade:left"}}}}
	shots[1].Blocking = &ShotBlocking{AxisID: "axis_1", AxisSide: "B", AxisDescription: "摄像机位于门侧", Subjects: []SubjectBlocking{{CharacterID: "char_a", ScreenSide: "left", Facing: "camera_right", HandProps: []string{"prop_jade:right"}}}}
	shots[0].PropIDs = []string{"prop_jade"}
	shots[1].PropIDs = []string{"prop_jade"}
	shots[0].CastBindings = []ShotCastBinding{{CharacterID: "char_a"}}
	shots[1].CastBindings = []ShotCastBinding{{CharacterID: "char_a"}}
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, VersionID: "v1", ShotList: shots}
	findings := lintShotSeams(pipe, func() string { return "f" })
	categories := map[string]bool{}
	for _, f := range findings {
		categories[f.Category] = true
	}
	for _, want := range []string{"axis_crossing_without_motivation", "seam_screen_side_jump", "seam_facing_jump", "seam_hand_prop_mismatch"} {
		if !categories[want] {
			t.Fatalf("missing %s: %+v", want, categories)
		}
	}
}

func TestLintEpisodePacing(t *testing.T) {
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, VersionID: "v1", TargetDurationSec: 60}
	pipe.SceneArtifacts = map[string]*SceneArtifact{"S001": {SceneID: "S001", Analysis: &SceneAnalysis{Beats: []SceneBeat{{BeatID: "S001_B01", BeatType: "hook"}, {BeatID: "S001_B02", BeatType: "turn"}}}}}
	pipe.ShotList = []ShotListItem{{ShotID: "S001_SH01", DurationSec: 4, SourceBeatIDs: []string{"S001_B01"}}, {ShotID: "S001_SH02", DurationSec: 4, SourceBeatIDs: []string{"S001_B02"}}}
	for _, f := range lintEpisodePacing(pipe, func() string { return "f" }) {
		if f.Severity == "blocker" {
			t.Fatalf("valid pacing blocked: %+v", f)
		}
	}
	pipe.ShotList[0].SourceBeatIDs = nil
	found := false
	for _, f := range lintEpisodePacing(pipe, func() string { return "f" }) {
		if f.Category == "opening_hook_missing" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing opening hook must be reported")
	}
}

func TestNormalizeShotProposals(t *testing.T) {
	sh := ShotListItem{Proposals: []ShotProposal{{FieldPath: " lighting.color ", Level: "b", Reason: "剧情未说明的可见细节"}}}
	if err := normalizeShotProposals(&sh); err != nil {
		t.Fatal(err)
	}
	if sh.Proposals[0].Level != "B" || sh.Proposals[0].FieldPath != "lighting.color" {
		t.Fatalf("normalized proposals: %+v", sh.Proposals)
	}
	sh.Proposals = []ShotProposal{{FieldPath: "story.event", Level: "C"}}
	if err := normalizeShotProposals(&sh); err == nil {
		t.Fatal("story-canon expansion must fail")
	}
	sh.Proposals = []ShotProposal{{FieldPath: "lighting.color", Level: "B"}}
	if err := normalizeShotProposals(&sh); err == nil {
		t.Fatal("B-level detail needs a reason")
	}
}

func TestNormalizeShotTransitionAcceptsDocumentedDefaults(t *testing.T) {
	tr, err := NormalizeShotTransition(&ShotTransition{GroupMerge: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	if tr.Kind != TransitionHardCut || tr.Continuity != SeamNarrative || tr.GroupMerge != GroupMergeAuto {
		t.Fatalf("defaults: %+v", tr)
	}
	if _, err := NormalizeShotTransition(&ShotTransition{GroupMerge: "sometimes"}); err == nil {
		t.Fatal("unknown merge policy must fail")
	}
}

func TestLintEpisodePacingTotalDuration(t *testing.T) {
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, VersionID: "v1", TargetDurationSec: 90, ShotList: []ShotListItem{{ShotID: "S001_SH01", DurationSec: 60}, {ShotID: "S001_SH02", DurationSec: 60}}}
	found := false
	for _, f := range lintEpisodePacing(pipe, func() string { return "f" }) {
		if f.Category == "pacing_total_duration" {
			found = true
		}
	}
	if !found {
		t.Fatal("120s against 90s must be reported")
	}
	pipe.ShotList[1].DurationSec = 30
	for _, f := range lintEpisodePacing(pipe, func() string { return "f" }) {
		if f.Category == "pacing_total_duration" {
			t.Fatal("on-target episode flagged")
		}
	}
}

func TestLintPresenceHandoff(t *testing.T) {
	prev := ShotListItem{ShotID: "S001_SH01", SceneID: "S001", Blocking: &ShotBlocking{Exits: []string{"char_a"}}}
	cur := ShotListItem{ShotID: "S001_SH02", SceneID: "S001", CastBindings: []ShotCastBinding{{CharacterID: "char_a"}}}
	var findings []RuleFinding
	add := func(field, category, severity, problem, actual, expected string) {
		findings = append(findings, RuleFinding{FieldPath: field, Category: category, Severity: severity})
	}
	lintPresenceHandoff(prev, cur, add)
	if len(findings) != 1 || findings[0].Category != "presence_exit_reentry" {
		t.Fatalf("undeclared return: %+v", findings)
	}
	cur.Blocking = &ShotBlocking{Enters: []string{"char_a"}}
	findings = nil
	lintPresenceHandoff(prev, cur, add)
	if len(findings) != 0 {
		t.Fatalf("declared return flagged: %+v", findings)
	}
}

func TestGroupInputCarriesGuideVideo(t *testing.T) {
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, VersionID: "v1", Workflow: WorkflowState{ShotsApproved: true}, ShotList: []ShotListItem{{ShotID: "S001_SH01", SceneID: "S001", LocationID: "loc", LocationLookID: "look", DurationSec: 5, VisualAction: "陆沉走向门口"}}}
	g := ShotGroupPlan{GroupID: "SG_S001_01", SceneID: "S001", ShotIDs: []string{"S001_SH01"}, GuideVideoAssetRef: "fas_blockout"}
	input, err := groupInput(pipe, g, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ref := range input.References {
		if ref.AssetRef == "fas_blockout" && ref.Kind == "video" && ref.Role == "motion" {
			found = true
		}
	}
	if !found {
		t.Fatalf("guide video missing: %+v", input.References)
	}
	if !strings.Contains(input.ScenePrompt, "参考视频") {
		t.Fatalf("prompt missing guide video: %s", input.ScenePrompt)
	}
}

func TestSceneRowsAcceptUnwrappedSceneMap(t *testing.T) {
	scenes := []SceneIndexEntry{{SceneID: "S001"}, {SceneID: "S002"}}
	rows, err := sceneRowsByID(map[string]any{"S001": map[string]any{"a": 1}, "S002": map[string]any{"a": 2}}, scenes)
	if err != nil || len(rows) != 2 {
		t.Fatalf("unwrapped scene map: %+v %v", rows, err)
	}
}
