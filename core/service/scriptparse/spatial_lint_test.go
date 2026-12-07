package scriptparse

import (
	"strings"
	"testing"
)

func TestEpisodeDurationFeasibilityFailsBeforeDirection(t *testing.T) {
	pipe := &ScriptPipeline{TargetDurationSec: 5, SceneArtifacts: map[string]*SceneArtifact{
		"S001": {Breakdown: &SceneBreakdown{DialogueOccurrences: []DialogueOccurrence{{Text: "这是一段明显超过五秒朗读预算的台词，导演不能偷偷加速来凑时长。"}}}},
	}}
	if err := validateEpisodeDurationFeasible(pipe); err == nil || !strings.Contains(err.Error(), "feasibility floor") {
		t.Fatalf("an impossible target must fail before direction: %v", err)
	}
	pipe.TargetDurationSec = 60
	if err := validateEpisodeDurationFeasible(pipe); err != nil {
		t.Fatal(err)
	}
}

func TestSpatialReadinessRequiresSharedGeometry(t *testing.T) {
	pipe := &ScriptPipeline{SceneIndex: []SceneIndexEntry{{SceneID: "S001"}}, SceneArtifacts: map[string]*SceneArtifact{
		"S001": {Breakdown: &SceneBreakdown{LocationID: "loc_van", CastPresent: []string{"刘明", "陆沉"}}},
	}}
	if err := validateSpatialReadiness(pipe); err == nil || !strings.Contains(err.Error(), "SceneSpace") {
		t.Fatalf("multi-character scene must require SceneSpace: %v", err)
	}
	pipe.SceneSpaces = []SceneSpace{{SpaceID: "sp_loc_van", LocationID: "loc_van", Units: "m", UpAxis: "z", Anchors: []SpaceAnchor{{AnchorID: "ground_origin", Name: "origin"}}}}
	if err := validateSpatialReadiness(pipe); err != nil {
		t.Fatal(err)
	}
}

func TestShotAtomicityRejectsInternalCutAndLocationJump(t *testing.T) {
	pipe := &ScriptPipeline{SceneArtifacts: map[string]*SceneArtifact{
		"S001": {Breakdown: &SceneBreakdown{LocationID: "loc_van"}},
	}}
	shot := ShotListItem{ShotID: "S001_SH01", SceneID: "S001", LocationID: "loc_mall", Composition: "车顶入画，随后切至车厢内"}
	var findings []RuleFinding
	add := func(field, category, severity, problem, actual, expected string) {
		findings = append(findings, RuleFinding{Category: category, Severity: severity})
	}
	lintShotAtomicity(pipe, 0, shot, add)
	categories := map[string]bool{}
	for _, finding := range findings {
		categories[finding.Category] = true
	}
	if !categories["shot_contains_internal_cut"] || !categories["shot_location_outside_scene"] {
		t.Fatalf("atomicity findings: %+v", categories)
	}
}

func TestSpatialHandoffRejectsTeleport(t *testing.T) {
	prev := ShotListItem{Spatial: &ShotSpatialPlan{SpaceID: "sp", Exit: []CharacterSpatialState{{CharacterID: "char_a", Position: Vec3{X: 0}}}}}
	cur := ShotListItem{Spatial: &ShotSpatialPlan{SpaceID: "sp", Entry: []CharacterSpatialState{{CharacterID: "char_a", Position: Vec3{X: 2}}}}}
	var findings []RuleFinding
	add := func(field, category, severity, problem, actual, expected string) {
		findings = append(findings, RuleFinding{Category: category, Severity: severity})
	}
	lintSpatialHandoff(prev, cur, add)
	if len(findings) != 1 || findings[0].Category != "spatial_position_jump" {
		t.Fatalf("teleport findings: %+v", findings)
	}
}

func TestAcceptedSpatialSequenceRunsAtEditBoundary(t *testing.T) {
	prev := ShotListItem{ShotID: "S001_SH01", Spatial: &ShotSpatialPlan{SpaceID: "sp", Exit: []CharacterSpatialState{{CharacterID: "char_a", Position: Vec3{X: 0}}}}}
	cur := ShotListItem{ShotID: "S001_SH02", Spatial: &ShotSpatialPlan{SpaceID: "sp", Entry: []CharacterSpatialState{{CharacterID: "char_a", Position: Vec3{X: 2}}}}}
	pipe := &ScriptPipeline{ShotList: []ShotListItem{prev, cur}}
	if err := validateAcceptedSpatialSequence(pipe); err == nil || !strings.Contains(err.Error(), "accepted spatial sequence") {
		t.Fatalf("an accepted teleport must fail at the edit boundary: %v", err)
	}
	cur.TransitionIn = &ShotTransition{Motivation: "明确跨时空剪辑"}
	pipe.ShotList[1] = cur
	if err := validateAcceptedSpatialSequence(pipe); err != nil {
		t.Fatal(err)
	}
}
