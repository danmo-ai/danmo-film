package scriptparse

import (
	"context"
	"fmt"

	"github.com/danmo-ai/danmo-film/core/port"
)

// RunProductionBlueprint is the single production preparation endpoint. It
// publishes one revalidated candidate covering both story and direction.
func (s *ProductionService) RunProductionBlueprint(ctx context.Context, episodeID string, opts ProductionRunOptions) (*ProductionSnapshot, error) {
	agg, pipe, err := s.prepareRun(episodeID, opts)
	if err != nil {
		return nil, err
	}
	if pipe.Workflow.ShotsApproved && len(pipe.ShotList) > 0 {
		return s.snapshot(agg)
	}
	// Idempotency: a complete revalidated candidate awaiting the single human
	// confirmation is returned as-is; re-running must not overwrite it.
	if pipe.Workflow.AwaitingReview == "blueprint" && pipe.StoryReview != nil && pipe.StoryReview.Reviewed && pipe.AuditReport != nil && len(pipe.ShotList) > 0 {
		return s.snapshot(agg)
	}
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, agg.Revision, "direction_running", nil, "", ""); err != nil {
		return nil, err
	}
	roster, err := s.seriesRoster(agg.SeriesID, episodeID)
	if err != nil {
		return nil, err
	}
	bridge, err := s.previousExit(agg.SeriesID, episodeID)
	if err != nil {
		return nil, err
	}
	pipe.ContinuityBridge = bridge
	_, runErr := RunBlueprintPhase(ctx, s.LLM, ProcessOpts{
		Existing: pipe, ScriptText: pipe.SourceDocument.Text, Title: pipe.Title,
		Model: opts.Model, Locale: opts.Locale, ExistingRoster: roster, Artifacts: s.engine,
		OnlySceneIDs: opts.OnlySceneIDs, TargetDurationSec: opts.TargetDurationSec,
		SegmentDurationSec: opts.PreferredShotSec, MaxClipSec: opts.MaxShotSec, Instruction: opts.Instruction,
		ReviewOnly: opts.ReviewOnly, RerunStage: opts.RerunStage,
	}, nil)
	if err := s.persistAfterRun(agg, pipe, runErr); err != nil {
		return nil, err
	}
	if runErr != nil {
		return nil, runErr
	}
	if err := s.publishStoryLayer(agg, pipe, opts.Model); err != nil {
		return nil, err
	}
	// Direction generation needs the reviewed story as an immutable parent,
	// not an already-approved human Gate 1. Publish a pending technical baseline
	// first; ApproveProductionBlueprint later writes the single real approval.
	if _, err := s.publishStoryBaseline(agg, pipe); err != nil {
		return nil, err
	}
	if err := s.publishDirectionLayer(agg, pipe, opts.Model); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

// ApproveProductionBlueprint binds one human decision to both immutable locks.
// The separate lock files are implementation details used for invalidation;
// they do not create two sequential approvals in the UI.
func (s *ProductionService) ApproveProductionBlueprint(episodeID, version, hash, approvedBy, note string) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	packet, err := BuildReviewPacket(pipe, "production_blueprint", agg.ID+"_blueprint")
	if err != nil {
		return nil, err
	}
	if packet.Status != ArtifactReadyForReview {
		return nil, fmt.Errorf("production blueprint is %s; resolve blockers and revalidate before approval", packet.Status)
	}
	if !packet.Reviewed || packet.ReviewedHash != packet.ContentHash {
		return nil, fmt.Errorf("production blueprint requires independent story/direction review and revalidation of the exact content hash")
	}
	if version != "" && version != packet.Version {
		return nil, fmt.Errorf("blueprint version conflict: reviewed %s, current %s", version, packet.Version)
	}
	if hash != "" && hash != packet.ContentHash {
		return nil, fmt.Errorf("blueprint hash conflict: reviewed %s, current %s", hash, packet.ContentHash)
	}
	if err := approveStoryTechnical(pipe); err != nil {
		return nil, err
	}
	lockRef, err := s.publishStoryLock(agg, pipe, approvedBy, note, "approved")
	if err != nil {
		return nil, err
	}
	state := cloneState(agg.State)
	state["story_lock_ref"] = refMap(lockRef)
	state["story_lock_hash"] = pipe.StoryLockHash
	delete(state, "story_baseline_pending")
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "", state, lockRef.Version, lockRef.Hash); err != nil {
		return nil, err
	}
	if err := s.markStoryAggregates(agg, "locked"); err != nil {
		return nil, err
	}
	if err := approveDirectionTechnical(pipe); err != nil {
		return nil, err
	}
	if err := persistLocalStage(pipe, s.engine, StageBlueprint, map[string]any{"decision": "blueprint_approved", "content_hash": packet.ContentHash}); err != nil {
		return nil, err
	}
	directionRef, err := s.publishDirectionLock(agg, pipe, approvedBy, note)
	if err != nil {
		return nil, err
	}
	if err := s.persistAfterRun(agg, pipe, nil); err != nil {
		return nil, err
	}
	fresh, err = s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state = cloneState(fresh.State)
	state["direction_lock_ref"] = refMap(directionRef)
	state["episode_exit"] = pipe.EpisodeExit
	state["blueprint_approval_hash"] = packet.ContentHash
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "blueprint_approved", state, directionRef.Version, directionRef.Hash); err != nil {
		return nil, err
	}
	if err := s.markAggregates(agg, port.AggShotArtifact, "locked"); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

func (s *ProductionService) ProductionReviewPacket(episodeID string) (*ReviewPacket, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	kind := "episode_story"
	if len(pipe.ShotList) > 0 {
		kind = "production_blueprint"
	}
	return BuildReviewPacket(pipe, kind, agg.ID+"_"+kind)
}
