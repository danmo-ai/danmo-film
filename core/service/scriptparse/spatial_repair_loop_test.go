package scriptparse

import (
	"strings"
	"testing"
)

// A direction-layer spatial violation must become a repairable blocker finding
// bound to a field path (so the draft→review→repair loop fixes it), never a
// run-aborting error; it is locally repairable (NeedsLLM=false) and once repaired
// the lint re-compiles and fills Spatial.
func TestSpatialCompileViolationIsRepairableFinding(t *testing.T) {
	pipe, shot := spatialTestPipeline()
	shot.SpatialIntent.EntryMarks[0].GazeRef = "S001_E01" // prop element id, not a SceneSpace ref
	pipe.ShotList = []ShotListItem{shot}

	n := 0
	nextID := func() string { n++; return "RULE_TEST_" + strings.Repeat("0", 0) + string(rune('0'+n)) }
	findings := lintShotSpatialCompile(pipe, nextID)
	if len(findings) != 1 {
		t.Fatalf("expected 1 repairable finding, got %d", len(findings))
	}
	f := findings[0]
	if f.Severity != "blocker" || f.FieldPath != "shot_list[0].spatial_intent" || f.NeedsLLM {
		t.Fatalf("finding must be a field-bound blocker: %+v", f)
	}
	if !strings.Contains(f.Problem, "unknown spatial anchor/entity") {
		t.Fatalf("finding must carry the compile violation: %s", f.Problem)
	}
	if pipe.ShotList[0].Spatial != nil {
		t.Fatal("invalid intent must not publish compiled spatial")
	}

	// Repair the gaze to a valid character reference; lint now compiles cleanly.
	pipe.ShotList[0].SpatialIntent.EntryMarks[0].GazeRef = "character:char_luchen"
	if again := lintShotSpatialCompile(pipe, nextID); len(again) != 0 {
		t.Fatalf("repaired intent must lint clean, got %+v", again)
	}
	if pipe.ShotList[0].Spatial == nil {
		t.Fatal("clean compile must write derived spatial back for prompts/media")
	}
}
