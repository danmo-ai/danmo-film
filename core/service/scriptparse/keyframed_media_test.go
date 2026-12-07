package scriptparse_test

import (
	"context"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

// reapproveAfterEdit runs the review-only blueprint path and the single human
// confirmation again after a production edit re-opened the blueprint.
func reapproveAfterEdit(t *testing.T, svc *scriptparse.ProductionService, episodeID string) {
	t.Helper()
	if _, err := svc.RunProductionBlueprint(context.Background(), episodeID, scriptparse.ProductionRunOptions{Model: "test/model", Locale: "zh", ReviewOnly: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveProductionBlueprint(episodeID, "", "", "tester", ""); err != nil {
		t.Fatal(err)
	}
}

func controlledMediaOptions() scriptparse.MediaCompileOptions {
	opts := testMediaOptions()
	opts.Capability.KeyframedShot = true
	opts.Capability.FirstFrame = true
	opts.Capability.LastFrame = true
	opts.Capability.VideoExtend = true
	opts.Capability.ReferenceImage = true
	opts.Capability.MaxReferences = 8
	return opts
}

func groupForShot(groups []scriptparse.MediaGroupView, shotID string) *scriptparse.MediaGroupView {
	for i := range groups {
		for _, id := range groups[i].ShotIDs {
			if id == shotID {
				return &groups[i]
			}
		}
	}
	return nil
}

func TestKeyframedShotRoutesPerGroupAndFailsLoudOnExclusivity(t *testing.T) {
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	svc.Assets = edlFixtureAssets{}
	// A bound look master gives the group an ordinary reference image, which
	// Wan3-style exclusivity must reject alongside a temporal frame.
	if _, err := svc.BindReferenceAsset(episodeID, "character", "char_linwan", "fas_test_look", "image", "look", "char_linwan_default"); err != nil {
		t.Fatal(err)
	}
	start := "fas_test_start_frame"
	if _, err := svc.EditShot(episodeID, "S002_SH01", scriptparse.ShotProductionEdit{StartFrameAssetRef: &start}); err != nil {
		t.Fatal(err)
	}
	reapproveAfterEdit(t, svc, episodeID)

	opts := controlledMediaOptions()
	groups, err := svc.CompileEpisodeGroups(episodeID, opts)
	if err != nil {
		t.Fatal(err)
	}
	g := groupForShot(groups, "S002_SH01")
	if g == nil || g.Semantic != string(port.SemanticKeyframedShot) {
		t.Fatalf("keyframed group = %+v", g)
	}
	// The uncontrolled scene keeps its native multishot route.
	if other := groupForShot(groups, "S001_SH01"); other == nil || other.Semantic == string(port.SemanticKeyframedShot) {
		t.Fatalf("uncontrolled group must not inherit keyframed: %+v", other)
	}

	// Wan3-style exclusivity: frames + look references must fail at compile.
	exclusive := controlledMediaOptions()
	exclusive.Capability.FramesExcludeReferences = true
	if _, err := svc.CompileEpisodeGroups(episodeID, exclusive); err == nil || !strings.Contains(err.Error(), "exclusive") {
		t.Fatalf("exclusivity must fail loud, got %v", err)
	}

	mock := &mockOmniProvider{}
	if _, err := svc.SubmitGroupJob(context.Background(), episodeID, g.GroupID, mock, opts); err != nil {
		t.Fatal(err)
	}
	if len(mock.requests) != 1 {
		t.Fatalf("submit requests = %d", len(mock.requests))
	}
	req := mock.requests[0]
	if req.GenerationSemantic != port.SemanticKeyframedShot {
		t.Fatalf("submitted semantic = %s", req.GenerationSemantic)
	}
	found := false
	for _, ref := range req.References {
		if ref.Role == "start_frame" && ref.AssetRef == start {
			found = true
		}
	}
	if !found {
		t.Fatalf("start_frame binding missing from typed request: %+v", req.References)
	}
}

func TestVideoExtendRoutesSourceVideoBinding(t *testing.T) {
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	svc.Assets = edlFixtureAssets{}
	source := "fas_test_source_video"
	if _, err := svc.EditShot(episodeID, "S002_SH01", scriptparse.ShotProductionEdit{SourceVideoAssetRef: &source}); err != nil {
		t.Fatal(err)
	}
	reapproveAfterEdit(t, svc, episodeID)

	opts := controlledMediaOptions()
	groups, err := svc.CompileEpisodeGroups(episodeID, opts)
	if err != nil {
		t.Fatal(err)
	}
	g := groupForShot(groups, "S002_SH01")
	if g == nil || g.Semantic != string(port.SemanticVideoExtend) {
		t.Fatalf("extend group = %+v", g)
	}
	mock := &mockOmniProvider{}
	if _, err := svc.SubmitGroupJob(context.Background(), episodeID, g.GroupID, mock, opts); err != nil {
		t.Fatal(err)
	}
	req := mock.requests[0]
	if req.GenerationSemantic != port.SemanticVideoExtend {
		t.Fatalf("submitted semantic = %s", req.GenerationSemantic)
	}
	found := false
	for _, ref := range req.References {
		if ref.Role == "source_video" && ref.AssetRef == source {
			found = true
		}
	}
	if !found {
		t.Fatalf("source_video binding missing: %+v", req.References)
	}
}
