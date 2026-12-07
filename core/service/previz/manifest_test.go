package previz

import (
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

func previzFixture() (*scriptparse.ScriptPipeline, []scriptparse.ShotGroupPlan) {
	pose := scriptparse.CameraPose{
		Position: scriptparse.Vec3{Y: -2, Z: 1.6}, Target: scriptparse.Vec3{Z: 1.2}, LensMM: 35, SensorWidthMM: 36,
	}
	shot := scriptparse.ShotListItem{
		ShotID: "S001_SH01", SceneID: "S001", LocationID: "loc_van", DurationSec: 2, ShotSize: "medium",
		Spatial: &scriptparse.ShotSpatialPlan{
			SpaceID: "sp_van",
			Camera:  scriptparse.CameraSetup{CameraID: "CAM_S001_SH01", SpaceID: "sp_van", Start: pose, End: pose},
		},
	}
	pipe := &scriptparse.ScriptPipeline{Workflow: scriptparse.WorkflowState{ShotsApproved: true}, ShotList: []scriptparse.ShotListItem{shot}}
	groups := []scriptparse.ShotGroupPlan{{GroupID: "SG_S001_01", ShotIDs: []string{"S001_SH01"}}}
	return pipe, groups
}
func TestBuildProducesAtomicFrameAccurateManifest(t *testing.T) {
	pipe, groups := previzFixture()
	m, err := Build(pipe, groups, 24, 1280, 720)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Shots) != 1 || m.Shots[0].FrameStart != 1 || m.Shots[0].FrameEnd != 48 {
		t.Fatalf("manifest: %+v", m)
	}
	if err := Validate(m); err != nil {
		t.Fatal(err)
	}
}

func TestBuildRejectsMultiShotGuideAndMissingSpace(t *testing.T) {
	pipe, groups := previzFixture()
	groups[0].ShotIDs = []string{"S001_SH01", "S001_SH02"}
	if _, err := Build(pipe, groups, 24, 1280, 720); err == nil {
		t.Fatal("a multi-shot guide clip must be rejected")
	}
	pipe, groups = previzFixture()
	pipe.ShotList[0].Spatial = nil
	if _, err := Build(pipe, groups, 24, 1280, 720); err == nil {
		t.Fatal("previz requires real spatial geometry")
	}
	pipe, groups = previzFixture()
	pipe.ShotList[0].DurationSec = 0.03
	if _, err := Build(pipe, groups, 24, 1280, 720); err == nil {
		t.Fatal("non-integer frame duration must fail")
	}
}

func TestAttachAssetLibraryScopesSeriesAndEpisode(t *testing.T) {
	m := &Manifest{}
	m.AttachAssetLibrary("/workspace", "lvs_1", "lep_1")
	if m.SeriesID != "lvs_1" || m.EpisodeID != "lep_1" || m.AssetLibrary != filepath.Join("/workspace", "spatial", "series_lvs_1", "library.blend") {
		t.Fatalf("library scope = %+v", m)
	}
	m2 := &Manifest{}
	m2.AttachAssetLibrary("", "lvs_1", "lep_1")
	if m2.AssetLibrary != "" {
		t.Fatalf("missing workspace must not invent a library path: %+v", m2)
	}
}
