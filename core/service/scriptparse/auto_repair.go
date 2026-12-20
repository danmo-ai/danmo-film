package scriptparse

// The internal draft → review → repair loop for the assembled blueprint.
//
// Every LLM stage already repairs its own output once. This loop does the same
// for the assembled plan: field-scoped repair previews for open blocker/major
// findings, re-lint, repeat while the finding count shrinks. The operator is
// asked only when the loop stops making progress — never merely because a
// finding exists. Story canon is protected inside the repair contract itself
// (ValidateArtifactPatch + story-invariant comparison), so an automatic repair
// cannot rewrite plot, dialogue, speakers or relationships.

import (
	"context"
	"log"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

const maxAutoRepairRounds = 2

// findingNeedsHuman marks a finding the automatic loop could not repair. It is
// still an open finding for the human gate, but it is never picked again by the
// automatic loop, so one un-patchable defect cannot burn an LLM round per entry.
const findingNeedsHuman = "needs_human"

// autoRepairMergeKinds are the artifact kinds mergeArtifactFields can write
// back. Anything else (story_map, generic…) would fail after the LLM call.
var autoRepairMergeKinds = map[string]bool{
	"scene_breakdown": true, "scene_analysis": true, "character": true,
	"entity_registry": true, "location": true, "generation_package": true,
	"continuity": true, "shot": true,
}

func humanOnlyRepairPath(path string) bool {
	trimmed := strings.TrimSpace(path)
	return strings.HasPrefix(trimmed, "continuity") || strings.HasPrefix(trimmed, "episode_exit")
}

func needsHumanFindingIDs(pipe *ScriptPipeline) map[string]bool {
	out := map[string]bool{}
	if pipe == nil {
		return out
	}
	mark := func(id, status string) {
		if status == findingNeedsHuman {
			out[id] = true
		}
	}
	for _, f := range pipe.RuleFindings {
		mark(f.FindingID, f.Status)
	}
	if pipe.AuditReport != nil {
		for _, iss := range pipe.AuditReport.Issues {
			mark(iss.IssueID, iss.Status)
		}
	}
	if pipe.StoryReview != nil {
		for _, iss := range pipe.StoryReview.Issues {
			mark(iss.IssueID, iss.Status)
		}
	}
	if pipe.Continuity != nil {
		for _, iss := range pipe.Continuity.Issues {
			mark(iss.IssueID, iss.Status)
		}
	}
	return out
}

// openActionableRepairTargets selects findings the repair loop can actually fix:
// open, blocking or major, bound to a concrete field path, not already handed to
// the operator, and living on an artifact kind the patch merge supports.
func openActionableRepairTargets(pipe *ScriptPipeline) []RepairTarget {
	var out []RepairTarget
	skipped := needsHumanFindingIDs(pipe)
	for _, t := range CollectRepairTargets(pipe) {
		if t.Severity != "blocker" && t.Severity != "major" {
			continue
		}
		if strings.TrimSpace(t.FieldPath) == "" {
			continue
		}
		if skipped[t.FindingID] {
			continue
		}
		if t.NeedsLLM {
			if _, _, kind := resolveArtifactJSON(pipe, t); !autoRepairMergeKinds[kind] {
				continue
			}
			// Continuity state and the episode exit are canonical hand-off facts:
			// the invariant guard rejects an LLM patch after spending the call, and
			// one such target used to poison the whole batch. Leave them to an
			// explicit human repair. Shot dialogue timing stays auto-repairable.
			if humanOnlyRepairPath(t.FieldPath) {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

// AutoRepairBlueprintFindings repairs the current candidate in place-safe steps
// and returns the repaired pipeline plus the number of LLM calls spent. A failed
// repair never fails the run: the remaining findings simply stay with the human.
func AutoRepairBlueprintFindings(ctx context.Context, llm port.LLMProvider, pipe *ScriptPipeline, model string, store ArtifactStore, on StageProgressFn) (*ScriptPipeline, int, error) {
	if pipe == nil || llm == nil || !llm.Available() {
		return pipe, 0, nil
	}
	// Refresh deterministic findings first so spatial compile blockers are owned
	// by the local camera repair (NeedsLLM=false) instead of stale LLM targets.
	LintPipeline(pipe)
	totalCalls := 0
	for round := 1; round <= maxAutoRepairRounds; round++ {
		targets := openActionableRepairTargets(pipe)
		if len(targets) == 0 {
			break
		}
		ids := make([]string, 0, len(targets))
		for _, t := range targets {
			ids = append(ids, t.FindingID)
		}
		emit(on, StageDirectionReview, "", "auto_repair_blueprint", 92)
		result, err := RepairPreview(ctx, llm, RepairPreviewOpts{
			Pipeline: pipe, FindingIDs: ids, Model: model, Artifacts: store,
			UserNote: "自动审修：只修复审校列出的字段。禁止改动剧情、台词、说话人、人物关系、因果与结局。",
		})
		if err != nil || result == nil || len(result.Patches) == 0 {
			log.Printf("auto-repair: stopped before applying (err=%v, patches=%v); handing these findings to the operator", err, result != nil && len(result.Patches) > 0)
			markFindingsNeedsHuman(pipe, ids)
			break
		}
		totalCalls += result.LLMCalls
		candidate, err := ApplyRepairPreview(result.ScriptPipeline)
		if err != nil {
			log.Printf("auto-repair: apply failed: %v; handing these findings to the operator", err)
			markFindingsNeedsHuman(pipe, ids)
			break
		}
		before := len(targets)
		// Rule findings are recomputed by the re-lint, but audit/story/continuity
		// findings are stored LLM verdicts: without closing them explicitly, a
		// successful field repair would still leave the blueprint unapprovable.
		markFindingsResolved(candidate, ids)
		pipe = candidate
		if len(openActionableRepairTargets(pipe)) >= before {
			break // no progress: stop instead of looping on the same defect
		}
	}
	return pipe, totalCalls, nil
}

// autoRepairIfNeeded runs the loop and republishes the review hashes of the
// repaired candidate so the human confirmation binds the content they will see.
func (s *ProductionService) autoRepairIfNeeded(ctx context.Context, agg *port.ProductionRecord, pipe *ScriptPipeline, opts ProductionRunOptions) (*ScriptPipeline, error) {
	if pipe == nil || len(openActionableRepairTargets(pipe)) == 0 {
		return pipe, nil
	}
	log.Printf("auto-repair: evaluating %d actionable findings", len(openActionableRepairTargets(pipe)))
	repaired, _, err := AutoRepairBlueprintFindings(ctx, s.LLM, pipe, opts.Model, s.engine, nil)
	if err != nil {
		return nil, err
	}
	if repaired == pipe {
		// A failed attempt may only have marked findings needs_human. Persist that
		// too, otherwise the next entry repeats the same doomed LLM round.
		return pipe, s.persistAfterRun(agg, pipe, nil)
	}
	// A production-only repair must not throw away the independent story review
	// and the director audit. Version bumps during repair can reset them; when the
	// story lock is unchanged, those verdicts are still valid for the candidate.
	if repaired.StoryLockHash == pipe.StoryLockHash {
		if repaired.StoryReview == nil || !repaired.StoryReview.Reviewed {
			repaired.StoryReview = pipe.StoryReview
		}
		if repaired.AuditReport == nil {
			repaired.AuditReport = pipe.AuditReport
		}
	}
	// The review hashes are bound to the persisted content at the end of the run,
	// not here: finalizing mid-flight used to diverge from the stored bytes.
	if err := s.persistAfterRun(agg, repaired, nil); err != nil {
		return nil, err
	}
	return repaired, nil
}

// markFindingsNeedsHuman hands the findings the loop could not repair to the
// operator without pretending they were fixed. They stay open for approval, but
// openActionableRepairTargets never selects them again.
func markFindingsNeedsHuman(pipe *ScriptPipeline, findingIDs []string) {
	if pipe == nil {
		return
	}
	wanted := map[string]bool{}
	for _, id := range findingIDs {
		wanted[id] = true
	}
	mark := func(id string, status *string) {
		if wanted[id] && *status != "accepted" && *status != "resolved" {
			*status = findingNeedsHuman
		}
	}
	for i := range pipe.RuleFindings {
		mark(pipe.RuleFindings[i].FindingID, &pipe.RuleFindings[i].Status)
	}
	if pipe.AuditReport != nil {
		for i := range pipe.AuditReport.Issues {
			mark(pipe.AuditReport.Issues[i].IssueID, &pipe.AuditReport.Issues[i].Status)
		}
	}
	if pipe.StoryReview != nil {
		for i := range pipe.StoryReview.Issues {
			mark(pipe.StoryReview.Issues[i].IssueID, &pipe.StoryReview.Issues[i].Status)
		}
	}
	if pipe.Continuity != nil {
		for i := range pipe.Continuity.Issues {
			mark(pipe.Continuity.Issues[i].IssueID, &pipe.Continuity.Issues[i].Status)
		}
	}
}

// markFindingsResolved closes the findings a repair preview just addressed.
func markFindingsResolved(pipe *ScriptPipeline, findingIDs []string) {
	if pipe == nil {
		return
	}
	resolved := map[string]bool{}
	for _, id := range findingIDs {
		resolved[id] = true
	}
	closeIf := func(id string, status *string) {
		if resolved[id] && *status != "accepted" {
			*status = "resolved"
		}
	}
	for i := range pipe.RuleFindings {
		closeIf(pipe.RuleFindings[i].FindingID, &pipe.RuleFindings[i].Status)
	}
	if pipe.AuditReport != nil {
		for i := range pipe.AuditReport.Issues {
			closeIf(pipe.AuditReport.Issues[i].IssueID, &pipe.AuditReport.Issues[i].Status)
		}
	}
	if pipe.StoryReview != nil {
		for i := range pipe.StoryReview.Issues {
			closeIf(pipe.StoryReview.Issues[i].IssueID, &pipe.StoryReview.Issues[i].Status)
		}
	}
	if pipe.Continuity != nil {
		for i := range pipe.Continuity.Issues {
			closeIf(pipe.Continuity.Issues[i].IssueID, &pipe.Continuity.Issues[i].Status)
		}
	}
}
