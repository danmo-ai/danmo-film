package scriptparse_test

import (
	"encoding/json"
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
	svc, seriesID, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	groups, err := svc.CompileEpisodeGroups(episodeID, testMediaOptions())
	if err != nil {
		t.Fatal(err)
	}
	svc.Assets = measuredFixtureAssets(groups)
	for _, group := range groups {
		simulateGroupTake(t, svc, seriesID, episodeID, group.GroupID)
		takeID := firstGroupTakeID(t, svc, episodeID, group.GroupID)
		if err := svc.AcceptGroupMedia(episodeID, group.GroupID, takeID, "tester", ""); err != nil {
			t.Fatal(err)
		}
	}
	return svc, episodeID
}

func asFloatExt(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return 0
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
	rows, err := svc.Records.ListAggregates(port.AggShotGroup, "", episodeID, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		group := strings.TrimPrefix(row.ID, "prod_"+episodeID+"_group_")
		if group == row.ID {
			continue
		}
		duration := int(asFloatExt(row.State["duration_sec"]))
		if duration <= 0 {
			duration = 5
		}
		path := makeTestClip(t, svc.Workspace, group+".mp4", duration)
		asset, err := assets.CreateFromFile(path, port.CreateAssetOpts{Kind: "video", MimeType: "video/mp4", SourceProvider: "test", Metadata: map[string]any{"duration_sec": 15.0}})
		if err != nil {
			t.Fatal(err)
		}
		takeID := "prod_" + episodeID + "_take_" + group + "_01"
		take, err := svc.Records.GetAggregate(port.AggMediaTake, takeID)
		if err != nil {
			t.Fatal(err)
		}
		if take == nil {
			continue // a group without media yet has nothing to rebind
		}
		takeRef, err := refFromMap(asMapExt(take.State["take_ref"]))
		if err != nil {
			t.Fatal(err)
		}
		env, err := svc.Files.Load(takeRef)
		if err != nil {
			t.Fatal(err)
		}
		body := loadBody(t, svc, takeRef)
		body["asset_ref"] = asset.ID
		ref := publishArtifact(t, svc, take.SeriesID, "media.take", takeID, body, env.Parents)
		takeState := map[string]any{}
		for k, v := range take.State {
			takeState[k] = v
		}
		takeState["take_ref"] = refMap(ref)
		takeState["asset_id"] = asset.ID
		if _, err := svc.Records.UpdateAggregate(port.AggMediaTake, takeID, "accepted", takeState); err != nil {
			t.Fatal(err)
		}
		groupRow, err := svc.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+group)
		if err != nil || groupRow == nil {
			t.Fatal(err)
		}
		groupState := map[string]any{}
		for k, v := range groupRow.State {
			groupState[k] = v
		}
		groupState["take_refs"] = []any{refMap(ref)}
		if _, err := svc.Records.UpdateAggregate(port.AggShotGroup, groupRow.ID, "accepted", groupState); err != nil {
			t.Fatal(err)
		}
	}
}

// Existing shared fixtures simulate takes without physical bytes. This local
// metadata-only store supplies MEASURED durations without generation or ingest:
// each simulated take measures exactly its group's planned duration.
type edlFixtureAssets struct{ durations map[string]float64 }

func measuredFixtureAssets(groups []scriptparse.MediaGroupView) edlFixtureAssets {
	durations := map[string]float64{}
	for _, g := range groups {
		durations["fas_test_"+g.GroupID] = g.DurationSec
	}
	return edlFixtureAssets{durations: durations}
}

func (s edlFixtureAssets) Get(id string) (*port.FilmAsset, error) {
	if !strings.HasPrefix(id, "fas_test_") {
		return nil, nil
	}
	duration := s.durations[id]
	if duration <= 0 {
		duration = 6
	}
	return &port.FilmAsset{ID: id, Metadata: map[string]any{"duration_sec": duration}}, nil
}
func (edlFixtureAssets) ResolvePath(id string) (string, error) { return "", fmt.Errorf("not used") }
func (edlFixtureAssets) CreateFromFile(string, port.CreateAssetOpts) (*port.FilmAsset, error) {
	return nil, nil
}
func (edlFixtureAssets) List(string, int, int) ([]*port.FilmAsset, error) { return nil, nil }
func (edlFixtureAssets) FindByProviderRef(string, string) (*port.FilmAsset, error) {
	return nil, nil
}
func (edlFixtureAssets) Delete(string) (bool, error)            { return false, nil }
func (edlFixtureAssets) Archive(string, string) (string, error) { return "", nil }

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
	dirty, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{Timeline: *edited, BaseHash: status.TimelineHash}, assets)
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

func cloneStateExt(state map[string]any) map[string]any {
	out := make(map[string]any, len(state))
	for key, value := range state {
		out[key] = value
	}
	return out
}

func TestCompileEpisodeEDLIncludesBoundAmbienceAndPreservesExplicitAudio(t *testing.T) {
	svc, episodeID := edlAcceptedEpisodeFixture(t)
	ambienceAssetRef := "fas_test_shot_ambience"
	if _, err := svc.EditShot(episodeID, "S001_SH01", scriptparse.ShotProductionEdit{AmbienceAssetRef: &ambienceAssetRef}); err != nil {
		t.Fatal(err)
	}
	reapproveAfterEdit(t, svc, episodeID)
	production, err := svc.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil {
		t.Fatal(err)
	}
	state := cloneStateExt(production.State)
	state["music_bed"] = map[string]any{"asset_id": "fas_test_episode_music", "gain": 0.8}
	if _, err := svc.Records.UpdateAggregate(port.AggProductionPipeline, production.ID, "", state); err != nil {
		t.Fatal(err)
	}
	timeline, err := svc.CompileEpisodeEDL(episodeID, scriptparse.EDLCompileOptions{
		AudioBeds: []edl.AudioAsset{
			{AssetRef: "fas_test_explicit_ambience", Kind: edl.TrackAmbience, StartSec: 14, EndSec: 21, Gain: 0.4},
			{AssetRef: "fas_test_explicit_music", Kind: edl.TrackMusic, StartSec: 0, EndSec: 21, Gain: 0.3},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ambience := timeline.Track(edl.TrackAmbience)
	if ambience == nil || len(ambience.Clips) != 2 {
		t.Fatalf("ambience must contain the explicit bed and the bound shot: %+v", ambience)
	}
	bound := ambience.Clips[0]
	if bound.AssetRef != ambienceAssetRef || bound.TimelineStartSec != 0 || bound.SourceOutSec != 6 || bound.DurationSec != 6 {
		t.Fatalf("bound ambience must cover S001_SH01 exactly: %+v", bound)
	}
	explicit := ambience.Clips[1]
	if explicit.AssetRef != "fas_test_explicit_ambience" || explicit.TimelineStartSec != 14 || explicit.SourceOutSec != 7 || explicit.DurationSec != 7 || explicit.Gain != 0.4 {
		t.Fatalf("explicit ambience must remain unchanged: %+v", explicit)
	}
	music := timeline.Track(edl.TrackMusic)
	if music == nil || len(music.Clips) != 1 || music.Clips[0].AssetRef != "fas_test_explicit_music" || music.Clips[0].Gain != 0.3 {
		t.Fatalf("explicit music must remain unchanged: %+v", music)
	}
}

func TestEditEpisodeTimelineVersionsAndInvalidatesApproval(t *testing.T) {
	svc, episodeID := edlAcceptedEpisodeFixture(t)
	assets := svc.Assets
	if _, err := svc.CompileEpisodeEDL(episodeID, scriptparse.EDLCompileOptions{}); err != nil {
		t.Fatal(err)
	}
	base, err := svc.GetEpisodeTimelineStatus(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	baseRef, err := refFromMap(base.TimelineRef)
	if err != nil {
		t.Fatal(err)
	}
	// A retained old render is deliberately bound to the base version.
	oldTimelineHash := base.TimelineHash
	oldManifest := publishArtifact(t, svc, baseRef.SeriesID, "production.render_manifest", "prod_"+episodeID+"_render", map[string]any{
		"manifest_id": "rm_old", "timeline_id": base.Timeline.TimelineID, "timeline_hash": oldTimelineHash,
		"output_path": "/tmp/old.mp4",
	}, []artifacts.Ref{baseRef})
	production, err := svc.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil {
		t.Fatal(err)
	}
	state := map[string]any{}
	for k, v := range production.State {
		state[k] = v
	}
	state["render_manifest_ref"] = refMap(oldManifest)
	state["render_asset_id"] = "fas_old_render"
	if _, err := svc.Records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggRenderManifest, ID: "prod_" + episodeID + "_render", SeriesID: production.SeriesID, EpisodeID: episodeID,
		Status: "rendered",
		State:  map[string]any{"timeline_hash": oldTimelineHash, "timeline_ref_hash": oldTimelineHash, "render_manifest_ref": refMap(oldManifest), "asset_id": "fas_old_render", "output_path": "/tmp/old.mp4"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Records.UpdateAggregate(port.AggProductionPipeline, production.ID, "rendered", state); err != nil {
		t.Fatal(err)
	}

	edited := base.Timeline.Clone()
	// Reorder only the EDL; accepted groups and upstream direction refs remain.
	if err := edited.ReorderClip("video", edited.Track("video").Clips[1].ClipID, 0, false); err != nil {
		t.Fatal(err)
	}
	published, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{
		Timeline: *edited, BaseHash: base.TimelineRefHash, BaseRef: refMap(baseRef), Note: "editorial reorder",
	}, assets)
	if err != nil {
		t.Fatal(err)
	}
	if !published.RenderDirty || published.RenderStatus != "pending" {
		t.Fatalf("new edit must be pending/dirty: %+v", published)
	}
	if published.TimelineHash == oldTimelineHash {
		t.Fatalf("edit did not change the timeline: %+v", published.TimelineRef)
	}
	if published.RenderAssetID != "fas_old_render" {
		t.Fatalf("old render must remain available for history: %+v", published)
	}
	currentProduction, err := svc.GetProduction(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if currentProduction.DirectionRef["artifact_id"] != production.State["direction_lock_ref"].(map[string]any)["artifact_id"] {
		t.Fatal("EDL reorder changed upstream direction lock")
	}
	if _, err := svc.FinalReviewEpisode(episodeID, "tester", "stale"); err == nil {
		t.Fatal("stale render must not be finally approved")
	}
	if _, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{Timeline: *edited, BaseHash: base.TimelineRefHash}, nil); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("stale base must conflict, got %v", err)
	}
	if _, err := svc.GetEpisodeTimeline(episodeID); err != nil {
		t.Fatal(err)
	}
}

func TestEditEpisodeTimelineRejectsForeignTakeAndRanges(t *testing.T) {
	svc, episodeID := edlAcceptedEpisodeFixture(t)
	assets := svc.Assets
	if _, err := svc.CompileEpisodeEDL(episodeID, scriptparse.EDLCompileOptions{}); err != nil {
		t.Fatal(err)
	}
	base, err := svc.GetEpisodeTimelineStatus(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	foreign := base.Timeline.Clone()
	foreign.Track("video").Clips[0].TakeRef = "take_from_other_episode"
	if _, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{Timeline: *foreign, BaseHash: base.TimelineHash}, assets); err == nil || !strings.Contains(err.Error(), "not accepted") {
		t.Fatalf("foreign take must fail, got %v", err)
	}
	overlap := base.Timeline.Clone()
	overlap.Track("video").Clips[1].TimelineStartSec = 0
	if _, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{Timeline: *overlap, BaseHash: base.TimelineHash}, assets); err == nil {
		t.Fatal("overlap must fail")
	}
	outOfRange := base.Timeline.Clone()
	outOfRange.Track("video").Clips[0].SourceOutSec = 100000
	if _, err := svc.EditEpisodeTimeline(episodeID, scriptparse.EpisodeTimelineEdit{Timeline: *outOfRange, BaseHash: base.TimelineHash}, assets); err == nil || !strings.Contains(err.Error(), "source") {
		t.Fatalf("out-of-range source must fail, got %v", err)
	}
}
