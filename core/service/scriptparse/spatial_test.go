package scriptparse

import (
	"strings"
	"testing"
)

func spatialTestPipeline() (*ScriptPipeline, ShotListItem) {
	pipe := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion,
		EntityRegistry: &EntityRegistry{Characters: []RegistryCharacter{
			{CharacterID: "char_liuming", Name: "刘明"},
			{CharacterID: "char_luchen", Name: "陆沉"},
		}},
		SceneSpaces: []SceneSpace{{
			SpaceID: "sp_van", LocationID: "loc_van", Name: "监测车内", Units: "m", UpAxis: "z",
			Entities: []SpaceEntity{{EntityID: "van", Name: "车厢", Kind: "vehicle", Position: Vec3{}, Dimensions: Vec3{X: 2, Y: 5, Z: 2}}},
			Anchors: []SpaceAnchor{
				{AnchorID: "ground_origin", Name: "车厢地面原点"},
				{AnchorID: "cam_south", Name: "车厢后侧机位", Position: Vec3{X: 0, Y: -2, Z: 1.6}},
				{AnchorID: "cam_south_close", Name: "车厢后侧推近机位", Position: Vec3{X: 0, Y: -1.8, Z: 1.6}},
				{AnchorID: "cam_north", Name: "车厢前侧机位", Position: Vec3{X: 0, Y: 2, Z: 1.6}},
				{AnchorID: "target_pair", Name: "双人视线中心", Position: Vec3{X: 0, Y: 0, Z: 1.2}},
				{AnchorID: "mark_liuming", Name: "刘明座位", Position: Vec3{X: -0.5, Y: 0}},
				{AnchorID: "mark_luchen", Name: "陆沉座位", Position: Vec3{X: 0.5, Y: 0}},
			},
		}},
	}
	shot := ShotListItem{
		ShotID: "S001_SH01", SceneID: "S001", LocationID: "loc_van", DurationSec: 6,
		CastBindings: []ShotCastBinding{{CharacterID: "char_liuming"}, {CharacterID: "char_luchen"}},
		SpatialIntent: &ShotSpatialIntent{
			SpaceID: "sp_van", CameraStationID: "cam_south", CameraEndStationID: "cam_south_close", CameraTargetID: "target_pair", LensMM: 35, AspectRatio: 16.0 / 9.0,
			AxisFromRef: "character:char_liuming", AxisToRef: "character:char_luchen",
			EntryMarks: []CharacterMarkIntent{
				{CharacterID: "char_liuming", AnchorID: "mark_liuming", GazeRef: "character:char_luchen"},
				{CharacterID: "char_luchen", AnchorID: "mark_luchen", GazeRef: "character:char_liuming"},
			},
		},
	}
	return pipe, shot
}

func TestSpatialCompilerDerivesAxisScreenAndCameraPath(t *testing.T) {
	pipe, shot := spatialTestPipeline()
	if err := CompileShotSpatial(pipe, &shot); err != nil {
		t.Fatal(err)
	}
	if shot.Spatial == nil || shot.Spatial.Axis == nil || shot.Spatial.Axis.Side != "B" {
		t.Fatalf("ordered axis must derive B for the south camera: %+v", shot.Spatial)
	}
	if shot.Spatial.Camera.Movement != "dolly_in" {
		t.Fatalf("camera movement = %q, want dolly_in", shot.Spatial.Camera.Movement)
	}
	if len(shot.Blocking.Subjects) != 2 {
		t.Fatalf("derived subjects: %+v", shot.Blocking)
	}
	if got := shot.Blocking.Subjects[0].ScreenSide; got != "left" {
		t.Fatalf("刘明 screen side = %q, want left", got)
	}
	if got := shot.Blocking.Subjects[0].Facing; got != "camera_right" {
		t.Fatalf("刘明 facing = %q, want camera_right", got)
	}
	for _, text := range []string{"刘明 → 陆沉", "左手侧", "车厢后侧机位", "B侧"} {
		if !strings.Contains(shot.Blocking.AxisDescription, text) {
			t.Fatalf("axis description missing %q: %s", text, shot.Blocking.AxisDescription)
		}
	}
}

func TestSpatialCompilerComputesOppositeSideWithoutProse(t *testing.T) {
	pipe, shot := spatialTestPipeline()
	shot.SpatialIntent.CameraStationID = "cam_north"
	shot.SpatialIntent.CameraEndStationID = ""
	if err := CompileShotSpatial(pipe, &shot); err != nil {
		t.Fatal(err)
	}
	if shot.Spatial.Axis.Side != "A" {
		t.Fatalf("north camera must be A: %+v", shot.Spatial.Axis)
	}
	if got := shot.Blocking.Subjects[0].ScreenSide; got != "right" {
		t.Fatalf("opposite camera must reverse screen side, got %q", got)
	}
}

func TestSceneSpaceRejectsMissingGroundAndUnknownParent(t *testing.T) {
	_, shot := spatialTestPipeline()
	pipe, _ := spatialTestPipeline()
	pipe.SceneSpaces[0].Anchors = pipe.SceneSpaces[0].Anchors[1:]
	if err := CompileShotSpatial(pipe, &shot); err == nil || !strings.Contains(err.Error(), "ground_origin") {
		t.Fatalf("missing ground origin must fail: %v", err)
	}
	pipe, shot = spatialTestPipeline()
	pipe.SceneSpaces[0].Anchors[0].EntityID = "missing"
	if err := ValidateSceneSpace(pipe.SceneSpaces[0]); err == nil {
		t.Fatal("unknown anchor entity must fail")
	}
}

func TestSpatialCompilerAutoFramesVisibleCastWhenTargetIsWrong(t *testing.T) {
	pipe, shot := spatialTestPipeline()
	for i := range pipe.SceneSpaces[0].Anchors {
		if pipe.SceneSpaces[0].Anchors[i].AnchorID == "target_pair" {
			pipe.SceneSpaces[0].Anchors[i].Position = Vec3{X: 8, Y: 8, Z: 8}
		}
	}
	if err := CompileShotSpatial(pipe, &shot); err != nil {
		t.Fatalf("auto framing should recover a visible cast: %v", err)
	}
	if !shot.Spatial.Camera.AutoFramed || !strings.Contains(shot.Spatial.Camera.TargetName, "自动对准") {
		t.Fatalf("auto framing must be explicit: %+v", shot.Spatial.Camera)
	}
}

func TestSpatialCompilerAcceptsAnchorPrefixDialect(t *testing.T) {
	pipe, shot := spatialTestPipeline()
	shot.SpatialIntent.CameraStationID = "anchor:cam_south"
	shot.SpatialIntent.CameraTargetID = "anchor:target_pair"
	shot.SpatialIntent.EntryMarks[0].AnchorID = "anchor:mark_liuming"
	shot.SpatialIntent.EntryMarks[0].GazeRef = "anchor:mark_luchen"
	if err := CompileShotSpatial(pipe, &shot); err != nil {
		t.Fatalf("anchor: dialect must normalize before compile: %v", err)
	}
	if shot.Spatial.Camera.StationAnchorID != "cam_south" {
		t.Fatalf("station = %q", shot.Spatial.Camera.StationAnchorID)
	}
}

func TestSpatialPromptUsesReadableNames(t *testing.T) {
	pipe, shot := spatialTestPipeline()
	pipe.SceneSpaces[0].Anchors[1].Name = "A侧全景机位"
	pipe.SceneSpaces[0].Entities = append(pipe.SceneSpaces[0].Entities, SpaceEntity{EntityID: "set_screen", Name: "折叠屏与机架", Kind: "set", Dimensions: Vec3{X: 1, Y: 1, Z: 1}})
	shot.SpatialIntent.EntryMarks[0].GazeRef = "anchor:set_screen"
	shot.PerformancePlans = []PerformancePlan{{CharacterID: "char_liuming", GazeTarget: "anchor:set_screen", StartPose: "坐着"}}
	if err := CompileShotSpatial(pipe, &shot); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(shot.CameraAngle, "A侧") {
		t.Fatalf("camera label leaked a precomputed axis side: %q", shot.CameraAngle)
	}
	for _, subject := range shot.Blocking.Subjects {
		if strings.Contains(subject.GazeRef, "anchor:") || strings.Contains(subject.GazeRef, "set_screen") {
			t.Fatalf("gaze leaked an internal ref: %+v", subject)
		}
	}
	for _, anchor := range shot.Blocking.Anchors {
		if strings.HasPrefix(anchor, "mark_") {
			t.Fatalf("blocking leaked an internal anchor id: %v", shot.Blocking.Anchors)
		}
	}
	if got := shot.PerformancePlans[0].GazeTarget; got != "折叠屏与机架" {
		t.Fatalf("performance gaze = %q, want readable entity name", got)
	}
}

func TestSingleSubjectShotKeepsDerivedBlocking(t *testing.T) {
	pipe, shot := spatialTestPipeline()
	shot.CastBindings = shot.CastBindings[:1]
	shot.SpatialIntent.AxisFromRef = ""
	shot.SpatialIntent.AxisToRef = ""
	shot.SpatialIntent.EntryMarks = shot.SpatialIntent.EntryMarks[:1]
	shot.PerformancePlans = []PerformancePlan{{CharacterID: "char_liuming", GazeTarget: "mark_luchen"}}
	if err := CompileShotSpatial(pipe, &shot); err != nil {
		t.Fatal(err)
	}
	if shot.Blocking == nil || len(shot.Blocking.Subjects) != 1 || shot.Blocking.Subjects[0].ScreenSide == "" {
		t.Fatalf("single-subject shot lost its blocking: %+v", shot.Blocking)
	}
	if shot.Blocking.AxisID != "" {
		t.Fatalf("single-subject shot must not invent a relationship axis: %+v", shot.Blocking)
	}
	if strings.Contains(shot.PerformancePlans[0].GazeTarget, "mark_") {
		t.Fatalf("performance gaze leaked an anchor id: %+v", shot.PerformancePlans[0])
	}
}

func TestAxisDroppedWithoutTwoOnScreenCharacters(t *testing.T) {
	pipe, shot := spatialTestPipeline()
	shot.CastBindings = nil
	shot.SpatialIntent.EntryMarks = nil
	shot.SpatialIntent.AxisFromRef = "ground_origin"
	shot.SpatialIntent.AxisToRef = "target_pair"
	if err := CompileShotSpatial(pipe, &shot); err != nil {
		t.Fatal(err)
	}
	if shot.Spatial == nil || shot.Spatial.Axis != nil {
		t.Fatalf("empty establishing shot must not invent a relationship axis: %+v", shot.Spatial)
	}
	if shot.Blocking == nil || len(shot.Blocking.Subjects) != 0 {
		t.Fatalf("empty shot blocking = %+v", shot.Blocking)
	}
}

func TestWallEntityDefaultsToRoomShell(t *testing.T) {
	wall := SpaceEntity{EntityID: "set_room", Kind: "wall", Dimensions: Vec3{X: 4, Y: 3, Z: 2.5}}
	if got := wall.NormalizedShape(); got != "room_shell" {
		t.Fatalf("wall shape = %q, want room_shell", got)
	}
	flat := SpaceEntity{EntityID: "floor", Kind: "floor", Dimensions: Vec3{X: 4, Y: 3, Z: 0}}
	if got := flat.NormalizedShape(); got != "plane" {
		t.Fatalf("flat floor shape = %q, want plane", got)
	}
	explicit := SpaceEntity{EntityID: "box", Kind: "wall", Shape: "box"}
	if got := explicit.NormalizedShape(); got != "box" {
		t.Fatalf("explicit shape must win: %q", got)
	}
}

func TestWideShotRequiresEveryCastHeadInFrame(t *testing.T) {
	plan := &ShotSpatialPlan{
		Camera: CameraSetup{
			Start:       CameraPose{Position: Vec3{X: 0, Y: -2, Z: 1.5}, Target: Vec3{X: 0, Y: 0, Z: 1.2}, LensMM: 28, SensorWidthMM: 36},
			End:         CameraPose{Position: Vec3{X: 0, Y: -2, Z: 1.5}, Target: Vec3{X: 0, Y: 0, Z: 1.2}, LensMM: 28, SensorWidthMM: 36},
			FrameAspect: 16.0 / 9.0,
		},
		Entry: []CharacterSpatialState{
			{CharacterID: "char_a", Position: Vec3{X: 0, Y: 0}},
			{CharacterID: "char_b", Position: Vec3{X: 20, Y: 0}},
		},
	}
	plan.Exit = plan.Entry
	if err := validateSpatialFraming(plan, "medium"); err != nil {
		t.Fatalf("medium may frame only one subject: %v", err)
	}
	err := validateSpatialFraming(plan, "wide")
	if err == nil || !strings.Contains(err.Error(), "excludes") {
		t.Fatalf("wide shot must reject an off-frame cast member, got %v", err)
	}
}
