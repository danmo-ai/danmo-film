package scriptparse_test

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/danmo-ai/danmo-film/core/service/scriptparse"

	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func TestPrevizHandoffPackagesPromptFramesAndSceneSpace(t *testing.T) {
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	handoff, err := svc.PrevizHandoff(episodeID, testMediaOptions(), false)
	if err != nil {
		t.Fatal(err)
	}
	if handoff.ContractVersion != "previz_handoff.v1" || handoff.EpisodeID != episodeID {
		t.Fatalf("unexpected handoff identity: %+v", handoff)
	}
	if handoff.FPS != 24 || len(handoff.SceneSpaces) == 0 {
		t.Fatalf("handoff must carry fps and SceneSpace: %+v", handoff)
	}
	if handoff.OutputSize != "720x1280" {
		t.Fatalf("portrait storyboard must get a deterministic output size: %+v", handoff)
	}
	if len(handoff.Groups) == 0 {
		t.Fatal("handoff has no groups")
	}
	for _, group := range handoff.Groups {
		if group.DurationFrames != int(group.DurationSec*24+0.5) {
			t.Fatalf("duration frames must derive from 24fps: %+v", group)
		}
		if !strings.Contains(group.PrevizPrompt, "白模预演") || !strings.Contains(group.PrevizPrompt, "不要切镜") {
			t.Fatalf("handoff prompt must be Film-generated previz prompt: %s", group.PrevizPrompt)
		}
		if group.GuideVideoAssetRef != "" || group.GuideVideoDurationSec != 0 {
			t.Fatalf("unbound group must not invent guide metadata: %+v", group)
		}
	}
}
func TestPrevizHandoffPrepareWritesWorldAndShotFiles(t *testing.T) {
	svc, seriesID, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	worldID := "test_command_center"
	baseline, err := svc.PrevizHandoff(episodeID, testMediaOptions(), false)
	if err != nil {
		t.Fatal(err)
	}
	bindPrevizWorldFixture(t, svc, seriesID, worldID, baseline.SceneSpaces)

	handoff, err := svc.PrevizHandoff(episodeID, testMediaOptions(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !handoff.Prepared || handoff.World == nil || handoff.World.ContentHash == "" {
		t.Fatalf("bound world was not packaged: %+v", handoff.World)
	}
	if _, err := os.Stat(filepath.Join(handoff.PrevizDir, "handoff.json")); err != nil {
		t.Fatalf("handoff.json was not written: %v", err)
	}
	for _, group := range handoff.Groups {
		if group.Workdir == "" || group.OutputVideo == "" || group.Validation == "" {
			t.Fatalf("group paths are incomplete: %+v", group)
		}
		if group.SourceHash == "" || group.SpaceID == "" || group.Spatial == nil || group.SpatialIntent == nil {
			t.Fatalf("group must carry compiled spatial facts and source hash: %+v", group)
		}
		if _, err := os.Stat(group.ShotConfig); err != nil {
			t.Fatalf("shot_config missing for %s: %v", group.GroupID, err)
		}
	}
}

func TestPrevizIDRejectsTraversal(t *testing.T) {
	for _, id := range []string{"../world", "a/b", "with space", "with..dots"} {
		if err := scriptparse.ValidatePrevizID(id); err == nil {
			t.Fatalf("unsafe id %q accepted", id)
		}
	}
	if err := scriptparse.ValidatePrevizID("WORLD_CITY_01"); err != nil {
		t.Fatalf("valid id rejected: %v", err)
	}
}

func TestPrevizHandoffRejectsUnapprovedEpisode(t *testing.T) {
	svc, _, episodeID, _ := episodeFixture(t)
	if _, err := svc.PrevizHandoff(episodeID, testMediaOptions(), false); err == nil {
		t.Fatal("handoff must not bypass the blueprint gate")
	}
}

func bindPrevizWorldFixture(t *testing.T, svc *scriptparse.ProductionService, seriesID, worldID string, spaces []scriptparse.SceneSpace) {
	t.Helper()
	worldRoot, err := scriptparse.PrevizWorldDir(svc.Workspace, worldID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(worldRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worldRoot, "world.blend"), []byte("BLENDER fixture world"), 0o644); err != nil {
		t.Fatal(err)
	}
	entities := []map[string]string{}
	seen := map[string]bool{}
	for _, space := range spaces {
		for _, entity := range space.Entities {
			if !seen[entity.EntityID] {
				entities = append(entities, map[string]string{"entity_id": entity.EntityID, "name": entity.Name})
				seen[entity.EntityID] = true
			}
		}
	}
	manifest, err := json.Marshal(map[string]any{"version": "1.0.0", "entities": entities})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worldRoot, "world.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	detail, err := svc.Series.Get(seriesID)
	if err != nil {
		t.Fatal(err)
	}
	state := map[string]any{}
	for key, value := range detail.State {
		state[key] = value
	}
	state["world_id"] = worldID
	if _, err := svc.Series.Update(seriesID, nil, state); err != nil {
		t.Fatal(err)
	}
}

func TestPrevizHandoffGuideUploadAndMockGenerationClosedLoop(t *testing.T) {
	svc, seriesID, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	opts := testMediaOptions()
	opts.Capability.ReferenceVideo = true
	initial, err := svc.CompileEpisodeGroups(episodeID, opts)
	if err != nil || len(initial) == 0 {
		t.Fatalf("initial media compile: %v", err)
	}
	baseline, err := svc.PrevizHandoff(episodeID, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	bindPrevizWorldFixture(t, svc, seriesID, "closed_loop_world", baseline.SceneSpaces)
	handoff, err := svc.PrevizHandoff(episodeID, opts, true)
	if err != nil {
		t.Fatalf("prepare handoff: %v", err)
	}
	group := handoff.Groups[0]
	if group.EditorialCutCount != 1 || group.SourceHash == "" || group.Spatial == nil {
		t.Fatalf("incomplete external agent packet: %+v", group)
	}

	// The external Agent is deliberately not invoked. Its validated output is
	// represented by a real MP4 uploaded through Film's canonical asset store.
	var width, height int
	if _, err := fmt.Sscanf(handoff.OutputSize, "%dx%d", &width, &height); err != nil {
		t.Fatal(err)
	}
	clip := makeTestClipSize(t, group.Workdir, group.GroupID+".mp4", int(group.DurationSec), width, height)
	db, err := sqlite.Open(filepath.Join(svc.Workspace, "guide.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assets := sqlite.NewAssetStore(db, filepath.Join(svc.Workspace, "assets"))
	svc.Assets = assets
	guide, err := assets.CreateFromFile(clip, port.CreateAssetOpts{
		Kind: "video", MimeType: "video/mp4", SourceProvider: "external-agent",
		Metadata: map[string]any{
			"previz_source_hash": group.SourceHash,
			"previz_world_id":    handoff.World.WorldID,
			"previz_world_hash":  handoff.World.ContentHash,
			"previz_cut_count":   1,
			"shot_group_id":      group.GroupID,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.BindGroupGuideVideo(episodeID, group.GroupID, guide.ID); err != nil {
		t.Fatalf("bind uploaded guide: %v", err)
	}
	unsupported := opts
	unsupported.Capability.ReferenceVideo = false
	if _, err := svc.CompileEpisodeGroups(episodeID, unsupported); err == nil {
		t.Fatal("motion guide must fail loudly when the selected model has no reference_video capability")
	}
	if _, err := svc.CompileEpisodeGroups(episodeID, opts); err != nil {
		t.Fatalf("recompile with guide: %v", err)
	}

	provider := &mockOmniProvider{clipPath: clip}
	task, err := svc.SubmitGroupJob(context.Background(), episodeID, group.GroupID, provider, opts)
	if err != nil {
		t.Fatalf("mock video submit: %v", err)
	}
	if task.ID == "" || len(provider.requests) != 1 {
		t.Fatalf("mock task was not submitted: %+v", task)
	}
	foundMotion := false
	for _, ref := range provider.requests[0].References {
		if ref.AssetRef == guide.ID && ref.Kind == "video" && ref.Role == "motion" {
			foundMotion = true
		}
	}
	if !foundMotion {
		t.Fatalf("guide missing from typed generation request: %+v", provider.requests[0].References)
	}
	completed, err := svc.IngestGroupTake(context.Background(), episodeID, group.GroupID, provider, assets)
	if err != nil {
		t.Fatalf("ingest mock result: %v", err)
	}
	if completed.Status != "completed" {
		t.Fatalf("unexpected mock task status: %+v", completed)
	}
	row, err := svc.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+group.GroupID)
	if err != nil || row == nil {
		t.Fatal(err)
	}
	if len(stateMapsForPrevizTest(row.State["take_refs"])) != 1 {
		t.Fatalf("generated take was not published: %+v", row.State)
	}
	finalHandoff, err := svc.PrevizHandoff(episodeID, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := finalHandoff.Groups[0].GuideVideoAssetRef; got != guide.ID {
		t.Fatalf("handoff lost uploaded guide: %q", got)
	}
	if finalHandoff.Groups[0].GuideVideoDurationSec <= 0 {
		t.Fatalf("guide duration was not measured: %+v", finalHandoff.Groups[0])
	}
	if finalHandoff.Groups[0].SourceHash != group.SourceHash {
		t.Fatalf("guide binding recursively changed previz provenance: before=%s after=%s", group.SourceHash, finalHandoff.Groups[0].SourceHash)
	}
}

func TestPrevizGuideRejectsStaleProvenanceAndMultipleCuts(t *testing.T) {
	svc, seriesID, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	opts := testMediaOptions()
	opts.Capability.ReferenceVideo = true
	groups, err := svc.CompileEpisodeGroups(episodeID, opts)
	if err != nil || len(groups) == 0 {
		t.Fatal(err)
	}
	baseline, err := svc.PrevizHandoff(episodeID, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	bindPrevizWorldFixture(t, svc, seriesID, "validation_world", baseline.SceneSpaces)
	handoff, err := svc.PrevizHandoff(episodeID, opts, false)
	if err != nil {
		t.Fatal(err)
	}
	group := handoff.Groups[0]
	clip := makeTestClip(t, svc.Workspace, "invalid-guide.mp4", int(group.DurationSec))
	db, err := sqlite.Open(filepath.Join(svc.Workspace, "guide.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assets := sqlite.NewAssetStore(db, filepath.Join(svc.Workspace, "assets"))
	svc.Assets = assets
	cases := []struct {
		name     string
		metadata map[string]any
		want     string
	}{
		{name: "stale source", metadata: map[string]any{"previz_source_hash": "outdated"}, want: "outdated previz source hash"},
		{name: "stale world", metadata: map[string]any{"previz_world_id": "validation_world", "previz_world_hash": "sha256:outdated"}, want: "world hash is stale"},
		{name: "multiple cuts", metadata: map[string]any{"previz_cut_count": 2}, want: "one continuous camera take"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asset, err := assets.CreateFromFile(clip, port.CreateAssetOpts{Kind: "video", MimeType: "video/mp4", SourceProvider: "external-agent", Metadata: tc.metadata})
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.BindGroupGuideVideo(episodeID, group.GroupID, asset.ID); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q rejection, got %v", tc.want, err)
			}
		})
	}
}

func stateMapsForPrevizTest(value any) []map[string]any {
	raw, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if row, ok := item.(map[string]any); ok {
			out = append(out, row)
		}
	}
	return out
}

func TestPrevizPrepareFailureRestoresPreviousPackage(t *testing.T) {
	svc, seriesID, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	baseline, err := svc.PrevizHandoff(episodeID, testMediaOptions(), false)
	if err != nil {
		t.Fatal(err)
	}
	bindPrevizWorldFixture(t, svc, seriesID, "rollback_world", baseline.SceneSpaces)
	first, err := svc.PrevizHandoff(episodeID, testMediaOptions(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Groups) < 2 {
		t.Fatal("rollback test needs at least two groups")
	}
	handoffPath := filepath.Join(first.PrevizDir, "handoff.json")
	if err := os.WriteFile(first.Groups[0].ShotConfig, []byte("original-shot"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(handoffPath, []byte("original-handoff"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(first.Groups[1].ShotConfig); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(first.Groups[1].ShotConfig, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PrevizHandoff(episodeID, testMediaOptions(), true); err == nil {
		t.Fatal("prepare must fail when a shot config cannot be replaced")
	}
	shot, err := os.ReadFile(first.Groups[0].ShotConfig)
	if err != nil || string(shot) != "original-shot" {
		t.Fatalf("first shot was not rolled back: %q %v", shot, err)
	}
	committed, err := os.ReadFile(handoffPath)
	if err != nil || string(committed) != "original-handoff" {
		t.Fatalf("handoff commit marker changed on failure: %q %v", committed, err)
	}
	matches, err := filepath.Glob(filepath.Join(first.PrevizDir, ".prepare-*"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("prepare staging was not cleaned: %v %v", matches, err)
	}
}
