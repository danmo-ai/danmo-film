package scriptparse

import (
	"fmt"

	"github.com/danmo-ai/danmo-film/core/port"
)

// verifyBlueprintApproval makes the signed content hash authoritative. Workflow
// booleans are only a display cache and can never authorize a changed blueprint.
func (s *ProductionService) verifyBlueprintApproval(agg *port.ProductionRecord) error {
	if agg == nil {
		return fmt.Errorf("production is missing")
	}
	_, pipe, err := s.loadRunForReview(agg.EpisodeID)
	if err != nil {
		return err
	}
	if !pipe.Workflow.ShotsApproved || !pipe.Workflow.FactsApproved {
		return fmt.Errorf("the current blueprint is not approved")
	}
	approvedHash := stateText(agg.State["blueprint_approval_hash"])
	if approvedHash == "" {
		return fmt.Errorf("blueprint approval hash is missing")
	}
	packet, err := BuildReviewPacket(pipe, "production_blueprint", agg.ID+"_blueprint")
	if err != nil {
		return err
	}
	if packet.ContentHash != approvedHash {
		return fmt.Errorf("blueprint content changed since approval; review and confirm the current version before media work")
	}
	return nil
}
