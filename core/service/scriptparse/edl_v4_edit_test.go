package scriptparse_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/edl"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

func edlAcceptedEpisodeFixture(t *testing.T) (*scriptparse.ProductionService, string) {
	t.Helper()
	svc, seriesID, episodeID, _ := v4EpisodeFixture(t)
	ctx := context.Background()
	if _, err := svc.RunStoryLayer(ctx, episodeID, scriptparse.ProductionRunOptions{Model: "test/model", Locale: "zh"}); err != nil {
		t.Fatal(err)
	}
	snap, err := svc.GetProduction(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveStoryLock(episodeID, "", snap.StoryHash, "tester", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunDirectionLayer(ctx, episodeID, scriptparse.ProductionRunOptions{Model: "test/model", Locale: "zh"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveDirectionLock(episodeID, "tester", ""); err != nil {
		t.Fatal(err)
	}
	groups, err := svc.CompileEpisodeGroups(episodeID, testMediaOptions())
	if err != nil {
		t.Fatal(err)
	}
	svc.Assets = edlFixtureAssets{}
	for _, group := range groups {
		simulateGroupTake(t, svc, seriesID, episodeID, group.GroupID)
		takeID := firstGroupTakeID(t, svc, episodeID, group.GroupID)
		if err := svc.AcceptGroupMedia(episodeID, group.GroupID, takeID, "tester", ""); err != nil {
			t.Fatal(err)
		}
	}
	return svc, episodeID
}

func firstGroupTakeID(t *testing.T, svc *scriptparse.ProductionService, episodeID, groupID string) string {
	t.Helper()
	boards, err := svc.GetGroupMediaBoard(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	for _, board := range boards {
		if board.GroupID == groupID && len(board.Takes) > 0 {
			return board.Takes[0].TakeID
		}
	}
	t.Fatalf("group %s has no media take", groupID)
	return ""
}

func patchEDLFixtureAssets(t *testing.T, svc *scriptparse.ProductionService, assets port.AssetStore, episodeID string) {
	t.Helper()
	for _, group := range []string{"SG_S001_01", "SG_S002_01"} {
		path := makeTestClip(t, svc.Workspace, group+".mp4", 15)
		asset, err := assets.CreateFromFile(path, port.CreateAssetOpts{Kind: "video", MimeType: "video/mp4", SourceProvider: "test", Metadata: map[string]any{"duration_sec": 15.0}})
		if err != nil {
			t.Fatal(err)
		}
		takeID := "prod_" + episodeID + "_take_" + group + "_01"
		take, err := svc.V4.GetAggregate(port.AggMediaTake, takeID)
		if err != nil || take == nil {
			t.Fatal(err)
		}
		takeRef, err := refFromMapV4(asMapExt(take.State["take_ref"]))
		if err != nil {
			t.Fatal(err)
		}
		env, err := svc.Files.Load(takeRef)
		if err != nil {
			t.Fatal(err)
		}
		body := loadBodyV4(t, svc, takeRef)
		body["asset_ref"] = asset.ID
		ref := publishV4(t, svc, take.SeriesID, "media.take", takeID, "v002", body, env.Parents)
		takeState := map[string]any{}
		for k, v := range take.State {
			takeState[k] = v
		}
		takeState["take_ref"] = refMapV4(ref)
		takeState["asset_id"] = asset.ID
		if _, err := svc.V4.UpdateAggregate(port.AggMediaTake, takeID, take.Revision, "accepted", takeState, ref.Version, ref.Hash); err != nil {
			t.Fatal(err)
		}
		groupRow, err := svc.V4.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+group)
		if err != nil || groupRow == nil {
			t.Fatal(err)
		}
		groupState := map[string]any{}
		for k, v := range groupRow.State {
			groupState[k] = v
		}
		groupState["take_refs"] = []any{refMapV4(ref)}
		if _, err := svc.V4.UpdateAggregate(port.AggShotGroup, groupRow.ID, groupRow.Revision, "accepted", groupState, "", ""); err != nil {
			t.Fatal(err)
		}
	}
}

// Existing shared fixtures simulate takes without physical bytes. This local
// metadata-only store supplies duration checks without generation or ingest.
type edlFixtureAssets struct{}

func (edlFixtureAssets) Get(id string) (*port.FilmAsset, error) {
	if !strings.HasPrefix(id, "fas_test_") {
		return nil, nil
	}
	return &port.FilmAsset{ID: id, Metadata: map[string]any{"duration_sec": 60.0}}, nil
}
func (edlFixtureAssets) ResolvePath(id string) (string, error) { return "", fmt.Errorf("not used") }
func (edlFixtureAssets) CreateFromFile(string, port.CreateAssetOpts) (*port.FilmAsset, error) {
	return nil, nil
}
func (edlFixtureAssets) List(string, int, int) ([]*port.FilmAsset, error) { return nil, nil }
func (edlFixtureAssets) FindByProviderRef(string, string) (*port.FilmAsset, error) {
	return nil, nil
}
func (edlFixtureAssets) Delete(string) (bool, error) { return false, nil }

func TestEditRenderProducesNewPathAndRestoresApprovalEligibility(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	svc, episodeID := edlAcceptedEpisodeFixture(t)
	db, err := sqlite.Open(filepath.Join(svc.Workspace, "edl-assets.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assets := sqlite.NewAssetStore(db, filepath.Join(svc.Workspace, "assets"))
	svc.Assets = assets
	patchEDLFixtureAssets(t, svc, assets, episodeID)
	if _, err := svc.CompileEpisodeEDL(episodeID, scriptparse.EDLCompileOptions{Width: 320, Height: 240}); err != nil {
		t.Fatal(err)
	}
	base, err := svc.GetEpisodeTimelineStatus(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	audioPath := filepath.Join(svc.Workspace, "editor-music.wav")
	if out, err := exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "sine=frequency=440:duration=2", audioPath).CombinedOutput(); err != nil {
		t.Fatalf("create local audio: %v: %s", err, out)
	}
	audio, err := assets.CreateFromFile(audioPath, port.CreateAssetOpts{Kind: "audio", MimeType: "audio/wav", Metadata: map[string]any{"duration_sec": 2.0}})
	if err != nil {
		t.Fatal(err)
	}
	withAudio := base.Timeline.Clone()
	withAudio.Track("music").Clips = append(withAudio.Track("music").Clips, edl.Clip{
		ClipID: "editor_music", AssetRef: audio.ID, SourceOutSec: 2, DurationSec: 2,
	})
	if err := withAudio.UpsertSubtitle(edl.Cue{CueID: "editor_caption", StartSec: 1, EndSec: 2, Text: "独立字幕"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{Timeline: *withAudio, BaseHash: base.TimelineRefHash}, assets); err != nil {
		t.Fatalf("new local audio and standalone subtitle must save: %v", err)
	}
	first, err := svc.RenderEpisode(episodeID, assets)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FinalReviewEpisode(episodeID, "tester", "first"); err != nil {
		t.Fatal(err)
	}
	status, err := svc.GetEpisodeTimelineStatus(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	edited := status.Timeline.Clone()
	gain := 0.5
	if err := edited.SetClipAudio("video", edited.Track("video").Clips[0].ClipID, &gain, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	dirty, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{Timeline: *edited, BaseHash: asStringExt(status.TimelineRef["hash"])}, assets)
	if err != nil {
		t.Fatal(err)
	}
	if !dirty.RenderDirty || dirty.RenderAssetID != first["asset_id"] {
		t.Fatalf("old asset must be retained but dirty: %+v", dirty)
	}
	if _, err := svc.FinalReviewEpisode(episodeID, "tester", "stale"); err == nil {
		t.Fatal("stale asset approved")
	}
	second, err := svc.RenderEpisode(episodeID, assets)
	if err != nil {
		t.Fatal(err)
	}
	if first["output_path"] == second["output_path"] || first["asset_id"] == second["asset_id"] {
		t.Fatalf("new timeline must render new output: first=%+v second=%+v", first, second)
	}
	if _, err := os.Stat(first["output_path"].(string)); err != nil {
		t.Fatalf("old output must be retained: %v", err)
	}
	if _, err := svc.FinalReviewEpisode(episodeID, "tester", "current"); err != nil {
		t.Fatal(err)
	}
}

func TestEditEpisodeTimelineVersionsAndInvalidatesApproval(t *testing.T) {
	svc, episodeID := edlAcceptedEpisodeFixture(t)
	assets := edlFixtureAssets{}
	if _, err := svc.CompileEpisodeEDL(episodeID, scriptparse.EDLCompileOptions{}); err != nil {
		t.Fatal(err)
	}
	base, err := svc.GetEpisodeTimelineStatus(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	baseRef, err := refFromMapV4(base.TimelineRef)
	if err != nil {
		t.Fatal(err)
	}
	// A retained old render is deliberately bound to the base version.
	oldTimelineHash := base.TimelineHash
	oldManifest := publishV4(t, svc, baseRef.SeriesID, "production.render_manifest", "prod_"+episodeID+"_render", "v001", map[string]any{
		"manifest_id": "rm_old", "timeline_id": base.Timeline.TimelineID, "timeline_hash": oldTimelineHash,
		"output_path": "/tmp/old.mp4",
	}, []artifacts.Ref{baseRef})
	production, err := svc.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil {
		t.Fatal(err)
	}
	state := map[string]any{}
	for k, v := range production.State {
		state[k] = v
	}
	state["render_manifest_ref"] = refMapV4(oldManifest)
	state["render_asset_id"] = "fas_old_render"
	if _, err := svc.V4.CreateAggregate(port.V4Aggregate{
		Kind: port.AggRenderManifest, ID: "prod_" + episodeID + "_render", SeriesID: production.SeriesID, EpisodeID: episodeID,
		Status: "rendered", ActiveVersion: oldManifest.Version, ActiveHash: oldManifest.Hash,
		State: map[string]any{"timeline_hash": oldTimelineHash, "timeline_ref_hash": baseRef.Hash, "render_manifest_ref": refMapV4(oldManifest), "asset_id": "fas_old_render", "output_path": "/tmp/old.mp4"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.V4.UpdateAggregate(port.AggProductionPipeline, production.ID, production.Revision, "rendered", state, "", ""); err != nil {
		t.Fatal(err)
	}

	edited := base.Timeline.Clone()
	// Reorder only the EDL; accepted groups and upstream direction refs remain.
	if err := edited.ReorderClip("video", edited.Track("video").Clips[1].ClipID, 0, false); err != nil {
		t.Fatal(err)
	}
	published, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{
		Timeline: *edited, BaseHash: baseRef.Hash, BaseRef: refMapV4(baseRef), Note: "editorial reorder",
	}, assets)
	if err != nil {
		t.Fatal(err)
	}
	if !published.RenderDirty || published.RenderStatus != "pending" {
		t.Fatalf("new edit must be pending/dirty: %+v", published)
	}
	if published.TimelineRef["version"] == base.TimelineRef["version"] || published.TimelineRef["hash"] == baseRef.Hash {
		t.Fatalf("edit did not publish an independent version: %+v", published.TimelineRef)
	}
	if published.RenderAssetID != "fas_old_render" || published.RenderManifestRef["hash"] != oldManifest.Hash {
		t.Fatalf("old render must remain available for history: %+v", published)
	}
	currentProduction, err := svc.GetProduction(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if currentProduction.DirectionRef["hash"] != production.State["direction_lock_ref"].(map[string]any)["hash"] {
		t.Fatal("EDL reorder changed upstream direction lock")
	}
	if _, err := svc.FinalReviewEpisode(episodeID, "tester", "stale"); err == nil {
		t.Fatal("stale render must not be finally approved")
	}
	if _, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{Timeline: *edited, BaseHash: baseRef.Hash}, nil); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("stale base must conflict, got %v", err)
	}
	if _, err := svc.GetEpisodeTimeline(episodeID); err != nil {
		t.Fatal(err)
	}
}

func TestEditEpisodeTimelineRejectsForeignTakeAndRanges(t *testing.T) {
	svc, episodeID := edlAcceptedEpisodeFixture(t)
	assets := edlFixtureAssets{}
	if _, err := svc.CompileEpisodeEDL(episodeID, scriptparse.EDLCompileOptions{}); err != nil {
		t.Fatal(err)
	}
	base, err := svc.GetEpisodeTimelineStatus(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	foreign := base.Timeline.Clone()
	foreign.Track("video").Clips[0].TakeRef = "take_from_other_episode"
	if _, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{Timeline: *foreign, BaseHash: asStringExt(base.TimelineRef["hash"])}, assets); err == nil || !strings.Contains(err.Error(), "not accepted") {
		t.Fatalf("foreign take must fail, got %v", err)
	}
	overlap := base.Timeline.Clone()
	overlap.Track("video").Clips[1].TimelineStartSec = 0
	if _, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{Timeline: *overlap, BaseHash: asStringExt(base.TimelineRef["hash"])}, assets); err == nil {
		t.Fatal("overlap must fail")
	}
	outOfRange := base.Timeline.Clone()
	outOfRange.Track("video").Clips[0].SourceOutSec = 100000
	if _, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{Timeline: *outOfRange, BaseHash: asStringExt(base.TimelineRef["hash"])}, assets); err == nil || !strings.Contains(err.Error(), "source") {
		t.Fatalf("out-of-range source must fail, got %v", err)
	}
}
