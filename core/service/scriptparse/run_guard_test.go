package scriptparse

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/store/library"
)

// A repair bumps version_id before any stage packet exists. The pointer must
// never be written without a loadable snapshot behind it.
func TestEnsurePipelineSnapshotCoversBumpedVersion(t *testing.T) {
	svc := &ProductionService{engine: NewFileArtifactStore(t.TempDir())}
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, ScriptID: "script_x", VersionID: "ver__abc_r123"}
	if err := svc.ensurePipelineSnapshot(pipe); err != nil {
		t.Fatal(err)
	}
	got, err := svc.engine.LoadLatestPipeline(pipe.ScriptID, pipe.VersionID)
	if err != nil || got == nil {
		t.Fatalf("bumped version has no loadable snapshot: %v", err)
	}
	if got.VersionID != pipe.VersionID {
		t.Fatalf("snapshot version %q, want %q", got.VersionID, pipe.VersionID)
	}
}

// A record pointing at a bumped version with no snapshot recovers from the base
// version instead of failing every production endpoint, and repairs the pointer.
func TestLoadRunRepairsDanglingRepairVersion(t *testing.T) {
	workspace := t.TempDir()
	records := library.NewProductionStore(workspace)
	svc := &ProductionService{Records: records, engine: NewFileArtifactStore(workspace)}
	seriesStore := library.NewSeriesStore(workspace)
	episodeStore := library.NewEpisodeStore(workspace)
	series, err := seriesStore.Create("测试剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	episode, err := episodeStore.Create("第 1 集", map[string]any{
		"series_id": series.ID, "season_number": 1, "episode_number": 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	base := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, ScriptID: "script_x", VersionID: "ver__abc"}
	if err := persistLocalStage(base, svc.engine, StageBlueprint, map[string]any{"decision": "test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggProductionPipeline, ID: "prod_" + episode.ID, SeriesID: series.ID, EpisodeID: episode.ID,
		Status: "awaiting_blueprint",
		State:  map[string]any{"script_id": "script_x", "version_id": "ver__abc_r999"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.engine.LoadLatestPipeline("script_x", "ver__abc"); err != nil {
		t.Fatalf("base snapshot itself is not loadable: %v", err)
	}
	_, pipe, err := svc.loadRunWithBindings(episode.ID, false)
	if err != nil {
		t.Fatalf("dangling version should fall back to base: %v", err)
	}
	if pipe.VersionID != "ver__abc" {
		t.Fatalf("loaded version %q, want base ver__abc", pipe.VersionID)
	}
	fresh, err := records.GetAggregate(port.AggProductionPipeline, "prod_"+episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := stateText(fresh.State["version_id"]); got != "ver__abc" {
		t.Fatalf("pointer not repaired: %q", got)
	}
}

// The automatic loop must not select findings it cannot merge, nor findings it
// already failed on: both used to cost an LLM round on every entry.
func TestOpenActionableRepairTargetsSkipsUnmergeableAndNeedsHuman(t *testing.T) {
	pipe := &ScriptPipeline{
		ShotList: []ShotListItem{{ShotID: "S1"}},
		RuleFindings: []RuleFinding{
			{FindingID: "f_story_map", Severity: "blocker", FieldPath: "story_map.x", ArtifactID: "STORY_GLOBAL", NeedsLLM: true, Status: "open"},
			{FindingID: "f_needs_human", Severity: "major", FieldPath: "visual_action", ArtifactID: "SHOT_S1", NeedsLLM: true, Status: findingNeedsHuman},
			{FindingID: "f_ok", Severity: "major", FieldPath: "visual_action", ArtifactID: "SHOT_S1", NeedsLLM: true, Status: "open"},
		},
	}
	targets := openActionableRepairTargets(pipe)
	if len(targets) != 1 || targets[0].FindingID != "f_ok" {
		ids := []string{}
		for _, target := range targets {
			ids = append(ids, target.FindingID)
		}
		t.Fatalf("unexpected auto-repair targets: %v", ids)
	}
}

func TestMarkFindingsNeedsHumanKeepsThemOpenButSkipsAutoRepair(t *testing.T) {
	pipe := &ScriptPipeline{
		ShotList: []ShotListItem{{ShotID: "S1"}},
		RuleFindings: []RuleFinding{
			{FindingID: "f_ok", Severity: "major", FieldPath: "visual_action", ArtifactID: "SHOT_S1", NeedsLLM: true, Status: "open"},
		},
	}
	markFindingsNeedsHuman(pipe, []string{"f_ok"})
	if pipe.RuleFindings[0].Status != findingNeedsHuman {
		t.Fatalf("finding status %q", pipe.RuleFindings[0].Status)
	}
	if len(openActionableRepairTargets(pipe)) != 0 {
		t.Fatal("needs_human finding must not be auto-repaired again")
	}
	if !hasOpenReviewBlockers(pipe) {
		t.Fatal("needs_human is still an open finding for the human gate")
	}
}
// Removing a guide must clear every guide field on the group record; the Film
// asset itself is not deleted.
func TestUnbindGroupGuideVideoClearsBinding(t *testing.T) {
	workspace := t.TempDir()
	records := library.NewProductionStore(workspace)
	svc := &ProductionService{Records: records}
	seriesStore := library.NewSeriesStore(workspace)
	episodeStore := library.NewEpisodeStore(workspace)
	series, err := seriesStore.Create("测试剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	episode, err := episodeStore.Create("第 1 集", map[string]any{
		"series_id": series.ID, "season_number": 1, "episode_number": 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	prodID := "prod_" + episode.ID
	if _, err := records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggProductionPipeline, ID: prodID, SeriesID: series.ID, EpisodeID: episode.ID,
		Status: "blueprint_approved", State: map[string]any{},
	}); err != nil {
		t.Fatal(err)
	}
	groupID := prodID + "_group_SG_S001_01"
	if _, err := records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggShotGroup, ID: groupID, SeriesID: series.ID, EpisodeID: episode.ID,
		Status: "locked",
		State: map[string]any{
			"production_id": prodID, "guide_video_asset_ref": "fas_x",
			"guide_video_duration_sec": 4.0, "guide_video_source_hash": "sha256:abc",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.UnbindGroupGuideVideo(episode.ID, "SG_S001_01"); err != nil {
		t.Fatal(err)
	}
	row, err := records.GetAggregate(port.AggShotGroup, groupID)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"guide_video_asset_ref", "guide_video_duration_sec", "guide_video_source_hash"} {
		if _, ok := row.State[key]; ok {
			t.Fatalf("%s still present after unbind", key)
		}
	}
}
// A record can carry awaiting_blueprint next to an approved workflow; the
// snapshot must never present that contradictory pair to the workbench.
func TestSnapshotNormalizesApprovedWorkflowStatus(t *testing.T) {
	svc := &ProductionService{}
	snap, err := svc.snapshot(&port.ProductionRecord{
		Kind: port.AggProductionPipeline, ID: "prod_ep1", SeriesID: "s1", EpisodeID: "ep1",
		Status: "awaiting_blueprint",
		State: map[string]any{
			"workflow": map[string]any{"stage": "completed", "status": "completed", "shots_approved": true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != "blueprint_approved" {
		t.Fatalf("snapshot status %q, want blueprint_approved", snap.Status)
	}
}
func TestPrevizSpaceBoundsInfersRoomVolume(t *testing.T) {
	space := SceneSpace{
		SpaceID: "sp_x",
		Entities: []SpaceEntity{
			{EntityID: "set_wall", Kind: "wall", Shape: "room_shell", Position: Vec3{}, Dimensions: Vec3{X: 14, Y: 0.1, Z: 3}},
			{EntityID: "set_big_screen", Kind: "prop", Position: Vec3{Y: 5.8, Z: 1.6}, Dimensions: Vec3{X: 6, Y: 0.2, Z: 2.2}},
		},
		Anchors: []SpaceAnchor{{AnchorID: "cam_station_a_wide", Position: Vec3{Y: -5, Z: 1.7}}},
	}
	hint := previzSpaceBounds(space)
	// z_max is the tallest entity top (screen base 1.6 + height 2.2), not the wall.
	if !hint.Inferred || hint.XMax != 7 || hint.YMax != 6 || hint.ZMax < 3.79 || hint.ZMax > 3.81 {
		t.Fatalf("unexpected bounds: %+v", hint)
	}
	if hint.YMin >= 0 {
		t.Fatalf("front of room must include the camera side: %+v", hint)
	}
}

func TestPrevizFramingWarningsFlagsTinyCast(t *testing.T) {
	shot := &ShotListItem{
		ShotID: "S001_SH01", ShotSize: "wide",
		Spatial: &ShotSpatialPlan{
			Camera: CameraSetup{
				Start: CameraPose{Position: Vec3{Y: -5, Z: 1.7}, Target: Vec3{X: -1.5, Y: 3.6, Z: 1.2}, LensMM: 24, SensorWidthMM: 36},
				FrameAspect: 0.5625,
			},
			Entry: []CharacterSpatialState{{CharacterID: "char_liuming", Position: Vec3{X: -1.5, Y: 3.6}}},
		},
	}
	if len(previzFramingWarnings(shot)) == 0 {
		t.Fatal("tiny wide cast should raise a composition warning")
	}
	shot.ShotSize = "close"
	if len(previzFramingWarnings(shot)) != 0 {
		t.Fatal("close-up must not warn about wide framing")
	}
}

func TestArchiveStalePrevizOutputsMovesOldClip(t *testing.T) {
	workdir := t.TempDir()
	config := filepath.Join(workdir, "shot_config.json")
	if err := os.WriteFile(config, []byte(`{"group":{"source_hash":"sha256:old"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	clip := filepath.Join(workdir, "SG_x.mp4")
	if err := os.WriteFile(clip, []byte("mp4"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workdir, "frames"), 0o755); err != nil {
		t.Fatal(err)
	}
	group := PrevizHandoffGroup{
		GroupID: "SG_x", Workdir: workdir, ShotConfig: config,
		OutputVideo: clip, SourceHash: "sha256:new",
	}
	archiveStalePrevizOutputs(group)
	if _, err := os.Stat(clip); !os.IsNotExist(err) {
		t.Fatal("stale clip should be moved out of the workdir root")
	}
	if _, err := os.Stat(filepath.Join(workdir, ".stale-old", "SG_x.mp4")); err != nil {
		t.Fatalf("archived clip missing: %v", err)
	}
	// Same source hash must leave everything in place.
	if err := os.WriteFile(config, []byte(`{"group":{"source_hash":"sha256:new"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	archiveStalePrevizOutputs(group)
	if _, err := os.Stat(filepath.Join(workdir, ".stale-new")); !os.IsNotExist(err) {
		t.Fatal("no archive should be created for the current source hash")
	}
}
func TestProcessInstanceIDIsStableAcrossServices(t *testing.T) {
	a := NewProductionService(t.TempDir(), nil, nil, nil, nil, nil)
	b := NewProductionService(t.TempDir(), nil, nil, nil, nil, nil)
	if a.InstanceID != b.InstanceID || a.InstanceID == "" {
		t.Fatalf("parse-job owner id must be process-wide: %q vs %q", a.InstanceID, b.InstanceID)
	}
}

func TestDuplicateRunReturnsSentinel(t *testing.T) {
	const ep = "ep_lock_test"
	productionRunLocks.Store(ep, struct{}{})
	defer productionRunLocks.Delete(ep)
	svc := &ProductionService{}
	_, err := svc.runProductionBlueprint(context.Background(), ep, ProductionRunOptions{}, nil)
	if !errors.Is(err, ErrProductionRunInProgress) {
		t.Fatalf("duplicate run must be a benign sentinel, got %v", err)
	}
}
func TestRepairShotManifestHashesNormalizesStaleHash(t *testing.T) {
	pipe := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion, VersionID: "v1",
		ShotList: []ShotListItem{{
			ShotID: "S1", DurationSec: 4, CameraMovement: "static",
			InputManifestHash: "stale", PlanVersion: "v1", ArtifactVersion: "v1",
		}},
	}
	if !repairShotManifestHashes(pipe) {
		t.Fatal("stale manifest hash must be normalized")
	}
	if pipe.ShotList[0].InputManifestHash == "stale" || pipe.ShotList[0].InputManifestHash == "" {
		t.Fatal("hash not recomputed")
	}
	if len(pipe.RuleFindings) != 1 || pipe.RuleFindings[0].Status != "resolved" {
		t.Fatalf("normalization must leave a resolved audit finding: %+v", pipe.RuleFindings)
	}
	if repairShotManifestHashes(pipe) {
		t.Fatal("an already-normalized pipeline must be a no-op")
	}
}
// A legacy-schema snapshot must be recognizable so the parse path can rebuild
// it instead of failing with an opaque error.
func TestLoadLatestPipelineMarksLegacySchema(t *testing.T) {
	svc := &ProductionService{engine: NewFileArtifactStore(t.TempDir())}
	legacy := &ScriptPipeline{SchemaVersion: "3.0", ScriptID: "script_old", VersionID: "ver_old"}
	if err := persistLocalStage(legacy, svc.engine, StageBlueprint, map[string]any{"decision": "legacy"}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.engine.LoadLatestPipeline("script_old", "ver_old")
	if !errors.Is(err, ErrPipelineSchemaUnsupported) {
		t.Fatalf("legacy snapshot must be a sentinel error, got %v", err)
	}
}