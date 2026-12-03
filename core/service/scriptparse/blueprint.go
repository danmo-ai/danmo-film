package scriptparse

import (
	"context"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

func hasOpenReviewBlockers(pipe *ScriptPipeline) bool {
	for _, target := range CollectRepairTargets(pipe) {
		if target.Severity == "blocker" || target.Severity == "major" {
			return true
		}
	}
	return false
}

func bundleReviewBlockers(pipe *ScriptPipeline, bundle string) []RepairTarget {
	var targets []RepairTarget
	for _, target := range CollectRepairTargets(pipe) {
		if bundle == "story" && (strings.HasPrefix(target.ArtifactID, "SHOT_") || strings.HasPrefix(target.ArtifactID, "GP_")) {
			continue
		}
		if bundle == "direction" && (strings.HasPrefix(target.ArtifactID, "CHARACTER_") || strings.HasPrefix(target.ArtifactID, "LOCATION_") || strings.HasPrefix(target.ArtifactID, "SCENE_")) {
			continue
		}
		if target.Source == "direction_review" && bundle != "direction" {
			continue
		}
		if (target.Source == "story_review" || target.Source == "continuity") && bundle != "story" {
			continue
		}
		if target.Severity == "blocker" || target.Severity == "major" {
			targets = append(targets, target)
		}
	}
	return targets
}

// repairAndRevalidate performs at most one semantic repair round for a bundle.
// Applying a preview is internal: the candidate is re-audited before any human
// action becomes available. Technical retries stay inside invokeJSON/invokeChat.
func repairAndRevalidate(ctx context.Context, llm port.LLMProvider, pipe *ScriptPipeline, opts *ProcessOpts, bundle string, on StageProgressFn) error {
	LintPipeline(pipe)
	record := bundleForPipe(pipe, bundle)
	targets := bundleReviewBlockers(pipe, bundle)
	if len(targets) == 0 {
		finalizeBundle(pipe, bundle, true)
		return nil
	}
	for i := range record.Batches {
		record.Batches[i].Status, record.Batches[i].RepairRound = ArtifactRepairing, 1
	}
	ids := make([]string, 0, len(targets))
	for _, target := range targets {
		ids = append(ids, target.FindingID)
	}
	result, err := RepairPreview(ctx, llm, RepairPreviewOpts{Pipeline: pipe, FindingIDs: ids, Model: opts.Model, Artifacts: opts.Artifacts, UserNote: opts.Instruction})
	if err != nil {
		return fmt.Errorf("%s automatic repair: %w", bundle, err)
	}
	if result != nil && result.ScriptPipeline != nil {
		result.ScriptPipeline.PendingRepairImpact = ""
		// RepairPreview already re-linted the patched candidate and persisted its
		// own immutable repair stage; adopt its complete run history unchanged.
		*pipe = *result.ScriptPipeline
		for i := range pipe.BundleRecords {
			if pipe.BundleRecords[i].Kind != bundle {
				continue
			}
			for j := range pipe.BundleRecords[i].Batches {
				pipe.BundleRecords[i].Batches[j].Status = ArtifactRepairing
				pipe.BundleRecords[i].Batches[j].RepairRound = 1
				pipe.BundleRecords[i].Batches[j].Patches = append(pipe.BundleRecords[i].Batches[j].Patches, result.Patches...)
			}
		}
	}
	if bundle == "story" {
		_, err = RunStoryAudit(ctx, llm, opts.Model, pipe, on)
	} else {
		_, err = RunDirectionAudit(ctx, llm, opts.Model, pipe, on)
	}
	if err != nil {
		return fmt.Errorf("%s revalidation: %w", bundle, err)
	}
	LintPipeline(pipe)
	if hasOpenReviewBlockers(pipe) || len(bundleReviewBlockers(pipe, bundle)) > 0 {
		for i := range record.Batches {
			record.Batches[i].Status = ArtifactNeedsHuman
		}
	} else {
		finalizeBundle(pipe, bundle, true)
	}
	return nil
}
