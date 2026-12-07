package scriptparse_test

import (
	"os/exec"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

// Pixel continuity is a real dependency: the shot waits for its upstream group,
// extracts a measured tail frame from that group's accepted take, and goes
// stale when the upstream group accepts a different take.
func TestPixelContinuationLifecycle(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	svc, seriesID, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	voiceMusicAssetStore(t, svc) // real asset store: the tail frame is really extracted

	transition := scriptparse.ShotTransition{
		Kind: "cut_on_action", Continuity: "pixel_frame", Motivation: "捡玉佩动作中途硬切，需要像素级咬合",
	}
	transitionPtr := &transition
	if _, err := svc.EditShot(episodeID, "S002_SH01", scriptparse.ShotProductionEdit{TransitionIn: &transitionPtr}); err != nil {
		t.Fatal(err)
	}
	reapproveAfterEdit(t, svc, episodeID)

	opts := controlledMediaOptions()
	groups, err := svc.CompileEpisodeGroups(episodeID, opts)
	if err != nil {
		t.Fatal(err)
	}
	pixel := groupForShot(groups, "S002_SH01")
	if pixel == nil || pixel.ControlMode != scriptparse.ControlModeContinueTail {
		t.Fatalf("the pixel seam must derive continue_tail: %+v", pixel)
	}
	if pixel.Status != "pending_control_input" {
		t.Fatalf("without upstream media the pixel group must wait, got %s", pixel.Status)
	}
	upstreamID := pixel.DependsOnGroupID
	if upstreamID == "" {
		t.Fatal("the pixel group must name its upstream dependency")
	}

	// Produce every other group, then recompile: the tail frame now exists.
	for _, g := range groups {
		if g.GroupID == pixel.GroupID {
			continue
		}
		simulateGroupTake(t, svc, seriesID, episodeID, g.GroupID)
		takeID := firstGroupTakeID(t, svc, episodeID, g.GroupID)
		if err := svc.AcceptGroupMedia(episodeID, g.GroupID, takeID, "tester", ""); err != nil {
			t.Fatal(err)
		}
	}
	patchEDLFixtureAssets(t, svc, svc.Assets, episodeID)
	groups, err = svc.CompileEpisodeGroups(episodeID, opts)
	if err != nil {
		t.Fatal(err)
	}
	pixel = groupForShot(groups, "S002_SH01")
	if pixel == nil || pixel.Status == "pending_control_input" || pixel.ContinuationFrameAssetRef == "" {
		t.Fatalf("the pixel group must resolve its tail frame once upstream has media: %+v", pixel)
	}

	simulateGroupTake(t, svc, seriesID, episodeID, pixel.GroupID)
	pixelTakeID := firstGroupTakeID(t, svc, episodeID, pixel.GroupID)
	if err := svc.AcceptGroupMedia(episodeID, pixel.GroupID, pixelTakeID, "tester", ""); err != nil {
		t.Fatal(err)
	}

	// The upstream group accepts a NEW take: the downstream tail frame no longer
	// represents the accepted picture, so the dependent group must go stale.
	upstreamRow, err := svc.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+upstreamID)
	if err != nil || upstreamRow == nil {
		t.Fatal(err)
	}
	groupRef, err := refFromMap(asMapExt(upstreamRow.State["group_ref"]))
	if err != nil {
		t.Fatal(err)
	}
	secondTakeID := "prod_" + episodeID + "_take_" + upstreamID + "_02"
	// The replacement take has real, measurable bytes so the dependent group can
	// re-extract its tail frame after going stale.
	secondClip := makeTestClip(t, svc.Workspace, upstreamID+"_02.mp4", 6)
	secondAsset, err := svc.Assets.CreateFromFile(secondClip, port.CreateAssetOpts{Kind: "video", MimeType: "video/mp4", SourceProvider: "test"})
	if err != nil {
		t.Fatal(err)
	}
	secondRef := publishArtifact(t, svc, seriesID, "media.take", secondTakeID, map[string]any{
		"kind": "video", "shot_group_ref": refMap(groupRef), "asset_ref": secondAsset.ID,
		"provider_task_ref": "task_test_" + upstreamID + "_02", "input_manifest_hash": upstreamRow.State["input_manifest_hash"],
	}, []artifacts.Ref{groupRef})
	if _, err := svc.Records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggMediaTake, ID: secondTakeID, SeriesID: seriesID, EpisodeID: episodeID, Status: "candidate",
		State: map[string]any{"take_ref": refMap(secondRef), "group_id": upstreamID, "asset_id": secondAsset.ID, "production_id": "prod_" + episodeID},
	}); err != nil {
		t.Fatal(err)
	}
	upstreamState := map[string]any{}
	for k, v := range upstreamRow.State {
		upstreamState[k] = v
	}
	upstreamState["take_refs"] = append(asMapsExt(upstreamRow.State["take_refs"]), refMap(secondRef))
	if _, err := svc.Records.UpdateAggregate(port.AggShotGroup, upstreamRow.ID, "accepted", upstreamState); err != nil {
		t.Fatal(err)
	}
	if err := svc.AcceptGroupMedia(episodeID, upstreamID, secondTakeID, "tester", "better take"); err != nil {
		t.Fatal(err)
	}
	pixelRow, err := svc.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+pixel.GroupID)
	if err != nil || pixelRow == nil {
		t.Fatal(err)
	}
	if pixelRow.Status != "stale" {
		t.Fatalf("the dependent pixel group must go stale on a new upstream take, got %s", pixelRow.Status)
	}

	// Recompiling re-extracts from the newly accepted take and re-locks the group.
	groups, err = svc.CompileEpisodeGroups(episodeID, opts)
	if err != nil {
		t.Fatal(err)
	}
	pixel = groupForShot(groups, "S002_SH01")
	if pixel == nil || pixel.Status == "stale" || pixel.Status == "pending_control_input" {
		t.Fatalf("recompile must re-lock the dependent group, got %+v", pixel)
	}
}
