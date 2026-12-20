package scriptparse

import (
	"context"
	"errors"
	"fmt"

	"github.com/danmo-ai/danmo-film/core/port"
)

// RunProductionBlueprint is the single production preparation endpoint. It
// publishes one revalidated candidate covering both story and direction.
func mergeExistingRosters(base, extra ExistingRoster) ExistingRoster {
	seenC, seenS, seenP := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, row := range base.Characters {
		seenC[row.ID] = true
	}
	for _, row := range base.Scenes {
		seenS[row.ID] = true
	}
	for _, row := range base.Props {
		seenP[row.ID] = true
	}
	for _, row := range extra.Characters {
		if !seenC[row.ID] {
			base.Characters = append(base.Characters, row)
			seenC[row.ID] = true
		}
	}
	for _, row := range extra.Scenes {
		if !seenS[row.ID] {
			base.Scenes = append(base.Scenes, row)
			seenS[row.ID] = true
		}
	}
	for _, row := range extra.Props {
		if !seenP[row.ID] {
			base.Props = append(base.Props, row)
			seenP[row.ID] = true
		}
	}
	return base
}

func (s *ProductionService) RunProductionBlueprint(ctx context.Context, episodeID string, opts ProductionRunOptions) (*ProductionSnapshot, error) {
	return s.runProductionBlueprint(ctx, episodeID, opts, nil)
}

// runProductionBlueprint is the shared body; the optional progress callback is
// what turns the run into a persisted, per-step Job.
// ErrProductionRunInProgress is a benign duplicate: another worker owns this
// episode's run. Callers must not fail the shared job on it.
var ErrProductionRunInProgress = errors.New("a blueprint run is already in progress")

func (s *ProductionService) runProductionBlueprint(ctx context.Context, episodeID string, opts ProductionRunOptions, on StageProgressFn) (*ProductionSnapshot, error) {
	// One blueprint run per episode at a time: two entries would otherwise bump
	// version ids and rewrite group records on top of each other.
	if _, loaded := productionRunLocks.LoadOrStore(episodeID, struct{}{}); loaded {
		return nil, fmt.Errorf("%w for episode %s", ErrProductionRunInProgress, episodeID)
	}
	defer productionRunLocks.Delete(episodeID)
	agg, pipe, err := s.prepareRun(episodeID, opts)
	if err != nil {
		return nil, err
	}
	if !opts.ReviewOnly {
		splitOpts := ProcessOpts{Model: opts.Model, Locale: opts.Locale, RerunStage: opts.RerunStage, SceneHints: opts.SceneHints, Artifacts: s.engine}
		if err := autoSplitForBlueprint(ctx, s.LLM, pipe, &splitOpts); err != nil {
			return nil, fmt.Errorf("automatic scene split: %w", err)
		}
	}
	if opts.Reparse && opts.PreviousPipeline != nil {
		reuseUnchangedScenes(opts.PreviousPipeline, pipe, &opts)
	}
	// A carried candidate with open findings goes through the internal repair
	// loop first, instead of being labelled needs_human on sight.
	pipe, err = s.autoRepairIfNeeded(ctx, agg, pipe, opts)
	if err != nil {
		return nil, err
	}
	// Always persist the (possibly repaired) candidate before any early return;
	// otherwise the aggregate can point at a revision with no loadable snapshot.
	if err := s.persistAfterRun(agg, pipe, nil); err != nil {
		return nil, err
	}
	// Rebind the review hashes on EVERY entry, before any early return: a stale
	// hash from an earlier revision otherwise survives forever and the candidate
	// can never be approved.
	if err := s.bindReviewHashesToPersistedContent(agg, pipe); err != nil {
		return nil, err
	}
	if pipe.Workflow.ShotsApproved && len(pipe.ShotList) > 0 {
		return s.snapshot(agg)
	}
	// Idempotency: a complete revalidated candidate awaiting the single human
	// confirmation is returned as-is; re-running must not overwrite it.
	if pipe.Workflow.AwaitingReview == "blueprint" && pipe.StoryReview != nil && pipe.StoryReview.Reviewed && pipe.AuditReport != nil && len(pipe.ShotList) > 0 {
		// A pending candidate can still contain deterministic reference defects
		// (for example a shot binding a look id its character does not own).
		// Fix those without another LLM round and publish the normalized snapshot.
		changed := normalizeInvalidShotLooks(pipe)
		if repairShotManifestHashes(pipe) {
			changed = true
		}
		if changed {
			LintPipeline(pipe)
		}
		// Never re-bind hashes over open blocking findings: that would turn a
		// corrupt draft into an "approved-ready" candidate on a plain re-entry.
		if hasOpenReviewBlockers(pipe) {
			for _, kind := range []string{"story", "direction"} {
				blocked := bundleForPipe(pipe, kind)
				for i := range blocked.Batches {
					blocked.Batches[i].Status, blocked.Batches[i].Reviewed = ArtifactNeedsHuman, false
				}
			}
			if err := s.persistAfterRun(agg, pipe, nil); err != nil {
				return nil, err
			}
			return s.GetProduction(episodeID)
		}
		// Persist the (possibly auto-repaired) candidate as the authoritative
		// blueprint snapshot before binding approval hashes; otherwise a repaired
		// pipe would never become loadable authority.
		if err := s.persistAfterRun(agg, pipe, nil); err != nil {
			return nil, err
		}
		// The pending candidate has already passed independent review. Bind the
		// hashes of the PERSISTED content so the single human confirmation approves
		// exactly what it is shown.
		if err := s.bindReviewHashesToPersistedContent(agg, pipe); err != nil {
			return nil, err
		}
		return s.GetProduction(episodeID)
	}
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "direction_running", nil); err != nil {
		return nil, err
	}
	roster, err := s.seriesRoster(agg.SeriesID, episodeID)
	if err != nil {
		return nil, err
	}
	if opts.Reparse {
		// The series library is ALWAYS offered as a reference catalog: it is the
		// whole point of having one. The checkboxes only control whether this
		// episode's own previous entities are also offered as candidates.
		if opts.PreservedRoster != nil {
			preserved := *opts.PreservedRoster
			if !opts.PreserveCharacters {
				preserved.Characters = nil
			}
			if !opts.PreserveScenes {
				preserved.Scenes = nil
			}
			if !opts.PreserveProps {
				preserved.Props = nil
			}
			merged := mergeExistingRosters(*roster, preserved)
			roster = &merged
		}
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
		DirectorProfileID: opts.DirectorProfileID, SceneHints: opts.SceneHints,
	}, on)
	if err := s.persistAfterRun(agg, pipe, runErr); err != nil {
		return nil, err
	}
	if runErr != nil {
		return nil, runErr
	}
	// Freshly generated content also gets the draft → review → repair loop before
	// it is published for the single human confirmation.
	pipe, err = s.autoRepairIfNeeded(ctx, agg, pipe, opts)
	if err != nil {
		return nil, err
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
	if err := s.bindReviewHashesToPersistedContent(agg, pipe); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

// ApproveProductionBlueprint binds one human decision to both immutable locks.
// The separate lock files are implementation details used for invalidation;
// they do not create two sequential approvals in the UI.
func (s *ProductionService) ApproveProductionBlueprint(episodeID, version, hash, approvedBy, note string) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRunForReview(episodeID)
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
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "", state); err != nil {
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
	fresh, err = s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state = cloneState(fresh.State)
	state["direction_lock_ref"] = refMap(directionRef)
	state["episode_exit"] = pipe.EpisodeExit
	state["blueprint_approval_hash"] = packet.ContentHash
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "blueprint_approved", state); err != nil {
		return nil, err
	}
	if err := s.markAggregates(agg, port.AggShotArtifact, "locked"); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

func (s *ProductionService) ProductionReviewPacket(episodeID string) (*ReviewPacket, error) {
	agg, pipe, err := s.loadRunForReview(episodeID)
	if err != nil {
		return nil, err
	}
	kind := "episode_story"
	if len(pipe.ShotList) > 0 {
		kind = "production_blueprint"
	}
	return BuildReviewPacket(pipe, kind, agg.ID+"_"+kind)
}
