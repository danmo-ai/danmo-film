package scriptparse_test

import (
	"testing"

	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

// Human-bound look images are production decisions stored as separate
// aggregates. They must not change the story/direction review content hash,
// otherwise an episode with bound assets can never be approved.
func TestBlueprintApprovalSurvivesHumanAssetBindings(t *testing.T) {
	svc, _, episodeID, _ := episodeFixture(t)
	if _, err := svc.RunProductionBlueprint(t.Context(), episodeID, scriptparse.ProductionRunOptions{Model: "test/model", Locale: "zh"}); err != nil {
		t.Fatal(err)
	}
	// Bind a look image BEFORE approving, as happens when an operator prepares
	// the cast library first.
	if _, err := svc.BindReferenceAsset(episodeID, "character", "char_linwan", "fas_test_look", "image", "look", "char_linwan_default"); err != nil {
		t.Fatal(err)
	}
	packet, err := svc.ProductionReviewPacket(episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if packet.Status != scriptparse.ArtifactReadyForReview || !packet.Reviewed || packet.ReviewedHash != packet.ContentHash {
		t.Fatalf("a bound look image must not block approval: status=%s reviewed=%v", packet.Status, packet.Reviewed)
	}
	if _, err := svc.ApproveProductionBlueprint(episodeID, "", "", "tester", ""); err != nil {
		t.Fatalf("approval must succeed with bound assets: %v", err)
	}
}
