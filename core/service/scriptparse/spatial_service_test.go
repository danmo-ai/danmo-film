package scriptparse_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/previz"
	"github.com/danmo-ai/danmo-film/core/service/productionpreviz"
	"github.com/danmo-ai/danmo-film/core/store/jsonl"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func TestSceneSpaceEditRecompilesAndReopensApproval(t *testing.T) {
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	spaces, err := svc.SceneSpaces(episodeID)
	if err != nil || len(spaces) == 0 {
		t.Fatalf("spaces: %+v, %v", spaces, err)
	}
	space := spaces[0]
	for i := range space.Anchors {
		if space.Anchors[i].AnchorID == "cam_main" {
			space.Anchors[i].Position.Y = -3
		}
	}
	if err := svc.UpsertSceneSpace(episodeID, space.LocationID, space); err != nil {
		t.Fatal(err)
	}
	snap, err := svc.GetProduction(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Status != "awaiting_blueprint" || snap.State["blueprint_approval_hash"] != nil {
		t.Fatalf("space edit must reopen the exact content approval: %+v", snap)
	}
	pipe, groups, err := svc.PrevizInput(episodeID, testMediaOptions().Capability)
	if err == nil || pipe != nil || groups != nil {
		t.Fatalf("old approval authorized previz: %+v, %v", pipe, groups)
	}
}

func TestPrevizManifestUsesApprovedAtomicSpatialShots(t *testing.T) {
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	pipe, groups, err := svc.PrevizInput(episodeID, testMediaOptions().Capability)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := previz.Build(pipe, groups, 24, 1280, 720)
	if err != nil {
		t.Fatal(err)
	}
	if err := previz.Validate(manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Shots) != len(pipe.ShotList) {
		t.Fatalf("previz shots = %d, want %d", len(manifest.Shots), len(pipe.ShotList))
	}
	for _, shot := range manifest.Shots {
		if shot.Camera.CameraID == "" || shot.SpaceID == "" {
			t.Fatalf("missing spatial handoff: %+v", shot)
		}
	}
}

type fakePrevizRunner struct{ calls int }

func (f *fakePrevizRunner) RenderPreviz(_ context.Context, manifestPath, outputDir string) error {
	f.calls++
	var manifest struct {
		Shots []struct {
			ID          string  `json:"id"`
			GroupID     string  `json:"group_id"`
			DurationSec float64 `json:"duration_sec"`
		} `json:"shots"`
		Spaces []struct {
			SpaceID string `json:"space_id"`
		} `json:"spaces"`
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return err
	}
	for _, shot := range manifest.Shots {
		dir := filepath.Join(outputDir, shot.ID)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		clip := filepath.Join(dir, shot.ID+".mp4")
		cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=320x180:rate=24:duration=%d", int(shot.DurationSec)),
			"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", clip)
		if err := cmd.Run(); err != nil {
			return err
		}
		frames := filepath.Join(dir, "frames")
		if err := os.MkdirAll(frames, 0o755); err != nil {
			return err
		}
		for _, name := range []string{"000001.png", "000024.png", "000048.png"} {
			cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=gray:s=320x180:d=1", "-frames:v", "1", filepath.Join(frames, name))
			if err := cmd.Run(); err != nil {
				return err
			}
		}
	}
	for _, space := range manifest.Spaces {
		dir := filepath.Join(outputDir, "floor_plans")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=gray:s=320x180:d=1", "-frames:v", "1", filepath.Join(dir, space.SpaceID+".png"))
		if err := cmd.Run(); err != nil {
			return err
		}
	}
	return nil
}

func TestPrevizJobRendersValidatesAndBindsGuideClips(t *testing.T) {
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	svc.Jobs = jsonl.NewJobStore(svc.Workspace)
	db, err := sqlite.Open(filepath.Join(svc.Workspace, "previz.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc.Assets = sqlite.NewAssetStore(db, filepath.Join(svc.Workspace, "assets"))
	_, groups, err := svc.PrevizInput(episodeID, testMediaOptions().Capability)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) < 2 {
		t.Fatalf("fixture needs at least two atomic groups, got %d", len(groups))
	}
	service := &productionpreviz.Service{ProductionService: svc}
	runner := &fakePrevizRunner{}
	job, err := service.StartPrevizJob(context.Background(), episodeID, productionpreviz.PrevizJobOptions{
		ModelProfile: "wan/wan3.0-omni", Capability: testMediaOptions().Capability, FPS: 24, Width: 640, Height: 360,
	}, runner)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	var stored *port.Job
	for time.Now().Before(deadline) {
		stored, err = svc.Jobs.Get(job.ID)
		if err == nil && stored != nil && port.IsTerminalJobStatus(stored.Status) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if stored == nil || stored.Status != port.JobCompleted {
		t.Fatalf("previz job = %+v", stored)
	}
	if runner.calls != 1 {
		t.Fatalf("renderer calls = %d", runner.calls)
	}
	guides := stored.Result["guide_assets"].(map[string]any)
	if len(guides) != len(groups) {
		t.Fatalf("guide assets = %+v", guides)
	}
	for _, group := range groups {
		row, err := svc.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+group.GroupID)
		if err != nil || row == nil {
			t.Fatal(err)
		}
		if row.State["guide_video_asset_ref"] == nil || row.State["guide_video_duration_sec"] == nil || row.State["spatial_floor_plan_asset_ref"] == nil {
			t.Fatalf("group not bound to guide/floor plan: %+v", row.State)
		}
		if refs, _ := row.State["spatial_reference_asset_refs"].([]any); len(refs) == 0 {
			t.Fatalf("group has no spatial reference frames: %+v", row.State)
		}
	}
	floors := stored.Result["floor_plans"].(map[string]any)
	if len(floors) == 0 {
		t.Fatal("floor-plan images were not ingested")
	}
}
