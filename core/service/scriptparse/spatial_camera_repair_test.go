package scriptparse

import "testing"

// Direction-layer spatial blockers must be fixable deterministically by the
// repair loop (camera station / lens only), never left as run-aborting errors.
func TestSpatialCameraRepairFixesWideFramingAndBadStation(t *testing.T) {
	pipe, shot := spatialTestPipeline()
	shot.ShotSize = "wide"
	shot.SpatialIntent.AspectRatio = 9.0 / 16.0
	shot.SpatialIntent.LensMM = 85 // too tight: drops a cast head in portrait wide
	pipe.ShotList = []ShotListItem{shot}
	// The compiler's wide constraint solver must widen/pull-back so every head
	// fits, instead of leaving a framing violation.
	if err := CompileShotSpatial(pipe, &pipe.ShotList[0]); err != nil {
		t.Fatalf("wide constraint solver must compile: %v", err)
	}
	if err := validateSpatialFraming(pipe.ShotList[0].Spatial, "wide"); err != nil {
		t.Fatalf("solved wide must frame all heads: %v", err)
	}
	if !pipe.ShotList[0].Spatial.Camera.AutoFramed {
		t.Fatal("solver-adjusted camera must be marked AutoFramed")
	}

	// Unknown camera station is replaced with a valid SceneSpace camera anchor.
	pipe2, shot2 := spatialTestPipeline()
	shot2.SpatialIntent.CameraStationID = "cam_does_not_exist"
	pipe2.ShotList = []ShotListItem{shot2}
	if _, _, err := applyLocalTarget(pipe2, RepairTarget{Source: "rule", Severity: "blocker", FieldPath: "shot_list[0].spatial_intent"}); err != nil {
		t.Fatalf("bad station repair: %v", err)
	}
	if anchorByID(spaceForShot(pipe2, pipe2.ShotList[0]), pipe2.ShotList[0].SpatialIntent.CameraStationID) == nil {
		t.Fatal("repaired station must be a real SceneSpace anchor")
	}
}
