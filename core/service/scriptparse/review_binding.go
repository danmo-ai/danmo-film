package scriptparse

import "github.com/danmo-ai/danmo-film/core/port"

// bindReviewHashesToPersistedContent computes the review bundle hashes from the
// pipeline AS PERSISTED, then writes that binding back. Hashing the in-memory
// run state used to diverge from the stored content (a later normalization or a
// repair bump), which left candidates permanently unapprovable. Binding to the
// stored bytes makes review a fixed point: read → same content → same hash.
func (s *ProductionService) bindReviewHashesToPersistedContent(agg *port.ProductionRecord, pipe *ScriptPipeline) error {
	if hasOpenReviewBlockers(pipe) {
		return nil
	}
	if err := persistLocalStage(pipe, s.engine, StageBlueprint, map[string]any{"decision": "awaiting_blueprint_review"}); err != nil {
		return err
	}
	persisted, err := s.engine.LoadLatestPipeline(pipe.ScriptID, pipe.VersionID)
	if err != nil || persisted == nil {
		return err
	}
	finalizeBundle(persisted, "story", true)
	finalizeBundle(persisted, "direction", true)
	if err := persistLocalStage(persisted, s.engine, StageBlueprint, map[string]any{"decision": "blueprint_hashes_bound"}); err != nil {
		return err
	}
	persistedWorkflow(pipe, persisted)
	return s.persistAfterRun(agg, persisted, nil)
}

// persistedWorkflow keeps the caller's workflow pointer state in sync with the
// persisted candidate without disturbing its stage history.
func persistedWorkflow(pipe, persisted *ScriptPipeline) {
	if pipe == nil || persisted == nil {
		return
	}
	pipe.Workflow = persisted.Workflow
	pipe.BundleRecords = persisted.BundleRecords
}
