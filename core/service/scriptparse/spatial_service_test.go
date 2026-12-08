package scriptparse_test

import "testing"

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
	previews, err := svc.PreviewEpisodeGroups(episodeID, testMediaOptions())
	if err == nil || previews != nil {
		t.Fatalf("old approval authorized the media preview: %+v, %v", previews, err)
	}
}
