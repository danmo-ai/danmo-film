package scriptparse_test

// Full media delivery chain: locked direction → deterministic ShotGroup
// compile → typed omni submit (mock provider) → take ingest into Film assets →
// human acceptance → six-track EDL → real ffmpeg render → idempotent re-render
// → episode final review. The provider is a mock; ffmpeg is real.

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

// mockOmniProvider stands in for Wan/LTX/H3: it validates the typed request,
// records the exact payload, and serves a real local clip as the result bytes.
type mockOmniProvider struct {
	clipPath   string
	requests   []port.OmniVideoRequest
	tasks      map[string][]string // task id → provider asset ids
	failNext   bool
	failTaskID string
}

func (m *mockOmniProvider) ID() string      { return "mock-omni" }
func (m *mockOmniProvider) Available() bool { return true }
func (m *mockOmniProvider) Health(context.Context) (map[string]any, error) {
	return map[string]any{"ok": true}, nil
}
func (m *mockOmniProvider) ListModels(context.Context, string) ([]map[string]any, error) {
	return nil, nil
}
func (m *mockOmniProvider) GetRegistry(context.Context) (map[string]any, error) {
	return map[string]any{}, nil
}
func (m *mockOmniProvider) ListAdapters(context.Context, string) (any, error) { return nil, nil }
func (m *mockOmniProvider) CreateImage(context.Context, map[string]any) (map[string]any, error) {
	return nil, fmt.Errorf("mock has no image face")
}
func (m *mockOmniProvider) CreateAudio(context.Context, port.AudioRequest) (*port.OmniTask, error) {
	return nil, fmt.Errorf("mock has no audio face")
}

func (m *mockOmniProvider) CreateOmniVideo(_ context.Context, req port.OmniVideoRequest) (*port.OmniTask, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if m.failNext {
		m.failNext = false
		return nil, fmt.Errorf("mock provider rejected the job (vendor failure)")
	}
	m.requests = append(m.requests, req)
	id := fmt.Sprintf("mock-omni:task_%02d", len(m.requests))
	if m.tasks == nil {
		m.tasks = map[string][]string{}
	}
	m.tasks[id] = []string{"prov_asset_" + id[len("mock-omni:"):]}
	return &port.OmniTask{ID: id, Status: "queued", Kind: "video"}, nil
}

func (m *mockOmniProvider) GetTask(_ context.Context, taskID string) (map[string]any, error) {
	if m.failTaskID == taskID {
		return map[string]any{"id": taskID, "status": "failed", "kind": "video", "error": "provider output rejected"}, nil
	}
	assets, ok := m.tasks[taskID]
	if !ok {
		return nil, fmt.Errorf("unknown task %s", taskID)
	}
	return map[string]any{"id": taskID, "status": "completed", "kind": "video", "asset_ids": assets}, nil
}

func (m *mockOmniProvider) DownloadResult(_ context.Context, providerRef, dest string) error {
	raw, err := os.ReadFile(m.clipPath)
	if err != nil {
		return err
	}
	return os.WriteFile(dest, raw, 0o644)
}

func (m *mockOmniProvider) StageInput(_ context.Context, path, mime string) (map[string]any, error) {
	return map[string]any{"id": "staged_" + filepath.Base(path), "mime": mime}, nil
}

func (m *mockOmniProvider) IterTaskSSE(_ context.Context, taskID string) (<-chan port.SSEEvent, error) {
	ch := make(chan port.SSEEvent, 1)
	ch <- port.SSEEvent{Event: "completed", Data: taskID}
	close(ch)
	return ch, nil
}

// makeTestClip renders a real short audiovisual clip with ffmpeg so ingest and
// the final render operate on genuine bytes. WAV keeps the audio bed lossless.
func makeTestClip(t *testing.T, dir, name string, seconds int) string {
	t.Helper()
	return makeTestClipSize(t, dir, name, seconds, 320, 240)
}

func makeTestClipSize(t *testing.T, dir, name string, seconds, width, height int) string {
	t.Helper()
	out := filepath.Join(dir, name)
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", fmt.Sprintf("testsrc2=size=%dx%d:rate=24:duration=%d", width, height, seconds),
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=440:duration=%d", seconds),
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "pcm_s16le", "-shortest", out)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("test clip ffmpeg: %v: %s", err, raw)
	}
	return out
}

func TestAcceptGroupMediaSwitchesSelectionAndRejectsStaleTake(t *testing.T) {
	svc, episodeID := edlAcceptedEpisodeFixture(t)
	groupID := "SG_S001_01"
	firstTakeID := firstGroupTakeID(t, svc, episodeID, groupID)
	secondTakeID := "prod_" + episodeID + "_take_" + groupID + "_02"
	row, err := svc.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+groupID)
	if err != nil || row == nil {
		t.Fatal(err)
	}
	groupRef, err := refFromMap(asMapExt(row.State["group_ref"]))
	if err != nil {
		t.Fatal(err)
	}
	secondRef := publishArtifact(t, svc, row.SeriesID, "media.take", secondTakeID, map[string]any{
		"kind": "video", "shot_group_ref": refMap(groupRef), "asset_ref": "fas_test_" + groupID + "_02",
		"provider_task_ref": "task_test_" + groupID + "_02", "input_manifest_hash": row.State["input_manifest_hash"],
	}, []artifacts.Ref{groupRef})
	if _, err := svc.Records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggMediaTake, ID: secondTakeID, SeriesID: row.SeriesID, EpisodeID: episodeID, Status: "candidate",
		State: map[string]any{"take_ref": refMap(secondRef), "group_id": groupID, "asset_id": "fas_test_" + groupID + "_02", "production_id": "prod_" + episodeID},
	}); err != nil {
		t.Fatal(err)
	}
	groupState := map[string]any{}
	for key, value := range row.State {
		groupState[key] = value
	}
	groupState["take_refs"] = append(asMapsExt(row.State["take_refs"]), refMap(secondRef))
	if _, err := svc.Records.UpdateAggregate(port.AggShotGroup, row.ID, "accepted", groupState); err != nil {
		t.Fatal(err)
	}
	if err := svc.AcceptGroupMedia(episodeID, groupID, secondTakeID, "tester", "select second"); err != nil {
		t.Fatal(err)
	}
	boards, err := svc.GetGroupMediaBoard(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	accepted := 0
	for _, board := range boards {
		if board.GroupID != groupID {
			continue
		}
		if board.AcceptedTakeID != secondTakeID {
			t.Fatalf("accepted take = %s, want %s", board.AcceptedTakeID, secondTakeID)
		}
		for _, take := range board.Takes {
			if take.Accepted {
				accepted++
			}
			want := take.TakeID == secondTakeID
			if take.Accepted != want || take.Selected != want {
				t.Fatalf("take %s selection is inconsistent: %+v", take.TakeID, take)
			}
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted takes = %d, want exactly one", accepted)
	}
	firstTake, err := svc.Records.GetAggregate(port.AggMediaTake, firstTakeID)
	if err != nil || firstTake.Status != "candidate" {
		t.Fatalf("previous take must return to candidate: %+v, %v", firstTake, err)
	}

	staleTakeID := "prod_" + episodeID + "_take_" + groupID + "_stale"
	staleRef := publishArtifact(t, svc, row.SeriesID, "media.take", staleTakeID, map[string]any{
		"kind": "video", "shot_group_ref": refMap(groupRef), "asset_ref": "fas_test_stale",
		"provider_task_ref": "task_test_stale", "input_manifest_hash": "superseded-input-hash",
	}, []artifacts.Ref{groupRef})
	if _, err := svc.Records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggMediaTake, ID: staleTakeID, SeriesID: row.SeriesID, EpisodeID: episodeID, Status: "candidate",
		State: map[string]any{"take_ref": refMap(staleRef), "group_id": groupID, "asset_id": "fas_test_stale", "production_id": "prod_" + episodeID},
	}); err != nil {
		t.Fatal(err)
	}
	row, err = svc.Records.GetAggregate(port.AggShotGroup, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	groupState = map[string]any{}
	for key, value := range row.State {
		groupState[key] = value
	}
	groupState["take_refs"] = append(asMapsExt(row.State["take_refs"]), refMap(staleRef))
	if _, err := svc.Records.UpdateAggregate(port.AggShotGroup, row.ID, "accepted", groupState); err != nil {
		t.Fatal(err)
	}
	if err := svc.AcceptGroupMedia(episodeID, groupID, staleTakeID, "tester", "stale"); err == nil || !strings.Contains(err.Error(), "superseded") {
		t.Fatalf("stale take must be rejected, got %v", err)
	}
	selected, err := svc.Records.GetAggregate(port.AggMediaTake, secondTakeID)
	if err != nil || selected.Status != "accepted" {
		t.Fatalf("stale rejection must preserve current selection: %+v, %v", selected, err)
	}
}

func TestSubmitGroupJobRecordsVideoModelCall(t *testing.T) {
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	opts := testMediaOptions()
	groups, err := svc.CompileEpisodeGroups(episodeID, opts)
	if err != nil || len(groups) == 0 {
		t.Fatalf("compile groups: %v (%d)", err, len(groups))
	}
	provider := &mockOmniProvider{}
	task, err := svc.SubmitGroupJob(context.Background(), episodeID, groups[0].GroupID, provider, opts)
	if err != nil || task == nil {
		t.Fatalf("submit: %v", err)
	}
	calls, err := svc.Calls.List(port.ModelCallFilter{Kind: "video"})
	if err != nil || len(calls) != 1 {
		t.Fatalf("video calls %#v, err %v", calls, err)
	}
	call := calls[0]
	if call.Operation != "segment" || call.TaskID != task.ID || call.EpisodeID != episodeID {
		t.Fatalf("call identity %#v", call)
	}
	shots, _ := call.Request["shot_ids"].([]any)
	if len(shots) == 0 {
		t.Fatalf("shot scope missing %#v", call.Request)
	}
	if call.Request["prompt"] == nil || call.Request["group_id"] != groups[0].GroupID {
		t.Fatalf("prompt/group missing %#v", call.Request)
	}
}

func TestMediaRenderAndFinalReview(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH; render chain requires it")
	}
	svc, seriesID, episodeID, _ := episodeFixture(t)
	ctx := context.Background()

	// Approved blueprint (single generation run + single human confirmation)
	// through the production service.
	runApprovedBlueprint(t, svc, episodeID)

	// Media compile: deterministic groups from the locked direction.
	opts := testMediaOptions()
	groups, err := svc.CompileEpisodeGroups(episodeID, opts)
	if err != nil || len(groups) == 0 {
		t.Fatalf("compile groups: %v (%d)", err, len(groups))
	}

	// EDL before acceptance must fail loud (no accepted takes yet).
	if _, err := svc.CompileEpisodeEDL(episodeID, scriptparse.EDLCompileOptions{}); err == nil {
		t.Fatal("EDL compile must require accepted group media")
	}

	// Real provider-shaped mock + Film asset store.
	db, err := sqlite.Open(filepath.Join(svc.Workspace, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assets := sqlite.NewAssetStore(db, filepath.Join(svc.Workspace, "assets"))
	svc.Assets = assets
	clipSeconds := 0
	for _, g := range groups {
		clipSeconds += int(g.DurationSec) + 1
	}
	provider := &mockOmniProvider{clipPath: makeTestClip(t, svc.Workspace, "provider_clip.mp4", clipSeconds)}

	// Vendor failure on submit leaves the group locked; retry succeeds.
	provider.failNext = true
	if _, err := svc.SubmitGroupJob(ctx, episodeID, groups[0].GroupID, provider, opts); err == nil {
		t.Fatal("vendor failure must surface")
	}
	row, err := svc.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+groups[0].GroupID)
	if err != nil || row.Status != "locked" {
		t.Fatalf("failed submit must keep group locked, got %v %v", row.Status, err)
	}

	for _, g := range groups {
		task, err := svc.SubmitGroupJob(ctx, episodeID, g.GroupID, provider, opts)
		if err != nil || task.ID == "" {
			t.Fatalf("submit %s: %v", g.GroupID, err)
		}
		// Duplicate submit while in flight fails loud (idempotency guard).
		if _, err := svc.SubmitGroupJob(ctx, episodeID, g.GroupID, provider, opts); err == nil {
			t.Fatalf("duplicate submit of %s must fail while in flight", g.GroupID)
		}
		if g.GroupID == groups[0].GroupID {
			provider.failTaskID = task.ID
			failed, ingestErr := svc.IngestGroupTake(ctx, episodeID, g.GroupID, provider, assets)
			if ingestErr != nil || failed.Error != "provider output rejected" {
				t.Fatalf("provider error must reach the workbench: %+v %v", failed, ingestErr)
			}
			failedRow, rowErr := svc.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+g.GroupID)
			if rowErr != nil || failedRow.Status != "needs_revision" || failedRow.State["last_error"] != failed.Error {
				t.Fatalf("failed poll must unlock retry with error: %+v %v", failedRow, rowErr)
			}
			provider.failTaskID = ""
			retried, retryErr := svc.SubmitGroupJob(ctx, episodeID, g.GroupID, provider, opts)
			if retryErr != nil || retried.ID == task.ID {
				t.Fatalf("failed group must submit a new task: %+v %v", retried, retryErr)
			}
		}
		ingested, err := svc.IngestGroupTake(ctx, episodeID, g.GroupID, provider, assets)
		if err != nil {
			t.Fatalf("ingest %s: %v", g.GroupID, err)
		}
		if len(ingested.AssetIDs) == 0 || !strings.HasPrefix(ingested.AssetIDs[0], "fas_") {
			t.Fatalf("ingest must own Film bytes: %+v", ingested)
		}
		takeID := firstGroupTakeID(t, svc, episodeID, g.GroupID)
		if err := svc.AcceptGroupMedia(episodeID, g.GroupID, takeID, "tester", ""); err != nil {
			t.Fatalf("accept %s: %v", g.GroupID, err)
		}
	}
	// Every submitted request is the typed omni contract bound to the group
	// manifest — never a legacy per-shot payload.
	if len(provider.requests) != len(groups)+1 {
		t.Fatalf("provider saw %d requests for %d groups plus one retry", len(provider.requests), len(groups))
	}
	for _, req := range provider.requests {
		if req.GroupManifest == "" || len(req.ShotSpecs) == 0 {
			t.Fatalf("omni request missing manifest/specs: %+v", req)
		}
		if req.GenerationSemantic != port.SemanticOmniMultishot {
			t.Fatalf("wan capability must compile omni_multishot, got %s", req.GenerationSemantic)
		}
	}

	// Six-track EDL from accepted takes + a looping music bed.
	bed := makeTestClip(t, svc.Workspace, "bed.wav", clipSeconds)
	bedAsset, err := assets.CreateFromFile(bed, port.CreateAssetOpts{Kind: "audio", MimeType: "audio/wav", SourceProvider: "test"})
	if err != nil {
		t.Fatal(err)
	}
	timeline, err := svc.CompileEpisodeEDL(episodeID, scriptparse.EDLCompileOptions{
		FPS: 24, Width: 320, Height: 240,
		AudioBeds: []edl.AudioAsset{{AssetRef: bedAsset.ID, Kind: edl.TrackMusic, LoopToEnd: true, Gain: 0.25}},
	})
	if err != nil {
		t.Fatalf("EDL compile: %v", err)
	}
	if len(timeline.Tracks) != 6 {
		t.Fatalf("want six tracks, got %d", len(timeline.Tracks))
	}
	video := timeline.Track(edl.TrackVideo)
	if len(video.Clips) != len(groups) {
		t.Fatalf("video clips = %d, want %d", len(video.Clips), len(groups))
	}
	for _, cl := range video.Clips {
		if !cl.NativeAudio {
			t.Fatalf("omni_multishot take must carry native audio: %+v", cl)
		}
	}
	if sub := timeline.Track(edl.TrackSubtitle); len(sub.Cues) == 0 {
		t.Fatal("locked dialogue must produce subtitle cues")
	}

	// Real ffmpeg render → Film-owned delivery asset.
	rendered, err := svc.RenderEpisode(episodeID, assets)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	assetID, _ := rendered["asset_id"].(string)
	if !strings.HasPrefix(assetID, "fas_") {
		t.Fatalf("render must ingest a Film asset: %+v", rendered)
	}
	outPath, err := assets.ResolvePath(assetID)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(outPath); err != nil || st.Size() == 0 {
		t.Fatalf("delivery file missing/empty: %v", err)
	}

	// Idempotent re-render: identical timeline reuses the manifest, no ffmpeg.
	again, err := svc.RenderEpisode(episodeID, assets)
	if err != nil {
		t.Fatal(err)
	}
	if again["reused"] != true || again["asset_id"] != assetID {
		t.Fatalf("re-render must reuse the manifest: %+v", again)
	}

	// Human final review binds the exact render manifest version.
	final, err := svc.FinalReviewEpisode(episodeID, "tester", "成片验收")
	if err != nil {
		t.Fatalf("final review: %v", err)
	}
	if final.Status != "final_approved" || final.State["final_review_ref"] == nil {
		t.Fatalf("final review state: %+v", final)
	}
	if final.State["render_asset_id"] != assetID {
		t.Fatalf("final review must stay bound to the rendered asset: %+v", final.State)
	}
	_ = seriesID
}

// Binding a blockout must survive the following compile. Otherwise submit
// rebuilds a different request without the video and rejects the hash.
func TestGuideVideoSurvivesCompileAndSubmit(t *testing.T) {
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	opts := testMediaOptions()
	opts.Capability.ReferenceVideo = true
	groups, err := svc.CompileEpisodeGroups(episodeID, opts)
	if err != nil || len(groups) == 0 {
		t.Fatalf("initial compile: %v", err)
	}
	groupID := groups[0].GroupID
	db, err := sqlite.Open(filepath.Join(svc.Workspace, "guide.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assets := sqlite.NewAssetStore(db, filepath.Join(svc.Workspace, "assets"))
	svc.Assets = assets
	clip := makeTestClip(t, svc.Workspace, "guide.mp4", int(groups[0].DurationSec))
	asset, err := assets.CreateFromFile(clip, port.CreateAssetOpts{Kind: "video", MimeType: "video/mp4", SourceProvider: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.BindGroupGuideVideo(episodeID, groupID, asset.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CompileEpisodeGroups(episodeID, opts); err != nil {
		t.Fatalf("compile with guide video: %v", err)
	}
	row, err := svc.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+groupID)
	if err != nil || row == nil {
		t.Fatal(err)
	}
	if got := row.State["guide_video_asset_ref"]; got != asset.ID {
		t.Fatalf("compile dropped guide video binding: %#v", row.State)
	}
	provider := &mockOmniProvider{}
	if _, err := svc.SubmitGroupJob(context.Background(), episodeID, groupID, provider, opts); err != nil {
		t.Fatalf("submit must use the same guide-video request that was compiled: %v", err)
	}
	if len(provider.requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(provider.requests))
	}
	found := false
	for _, ref := range provider.requests[0].References {
		if ref.AssetRef == asset.ID && ref.Kind == "video" && ref.Role == "motion" {
			found = true
		}
	}
	if !found {
		t.Fatalf("guide video missing from provider request: %+v", provider.requests[0].References)
	}
}
