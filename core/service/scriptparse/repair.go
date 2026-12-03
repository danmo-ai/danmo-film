package scriptparse

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/domain/jsonout"
	"github.com/danmo-ai/danmo-film/core/port"
)

// RepairTarget is a unified selectable fix item (rule or LLM review).
type RepairTarget struct {
	FindingID         string `json:"finding_id"`
	Source            string `json:"source"` // rule|continuity|audit
	Severity          string `json:"severity,omitempty"`
	Action            string `json:"action,omitempty"`
	ArtifactID        string `json:"artifact_id,omitempty"`
	SceneID           string `json:"scene_id,omitempty"`
	FieldPath         string `json:"field_path,omitempty"`
	Problem           string `json:"problem"`
	RepairInstruction string `json:"repair_instruction,omitempty"`
	EvidenceQuote     string `json:"evidence_quote,omitempty"`
	SuggestedValue    any    `json:"suggested_value,omitempty"`
	NeedsLLM          bool   `json:"needs_llm"`
}

// RepairPatch summarizes one field-level change for the UI diff.
type RepairPatch struct {
	FindingID      string `json:"finding_id"`
	PatchID        string `json:"patch_id,omitempty"`
	BaseVersion    string `json:"base_version,omitempty"`
	ArtifactID     string `json:"artifact_id,omitempty"`
	FieldPath      string `json:"field_path,omitempty"`
	Action         string `json:"action,omitempty"`
	Before         any    `json:"before,omitempty"`
	After          any    `json:"after,omitempty"`
	AppliedLocally bool   `json:"applied_locally"`
	Note           string `json:"note,omitempty"`
}

// RepairPreviewOpts selects findings and optional user guidance.
type RepairPreviewOpts struct {
	Pipeline   *ScriptPipeline
	FindingIDs []string
	UserNote   string
	Model      string
	Artifacts  ArtifactStore
}

// RepairPreviewResult is returned to the client for confirm/apply.
type RepairPreviewResult struct {
	Patches        []RepairPatch   `json:"patches"`
	ScriptPipeline *ScriptPipeline `json:"script_pipeline"`
	LLMCalls       int             `json:"llm_calls"`
}

// CollectRepairTargets flattens rule findings + continuity + audit into selectable targets.
func CollectRepairTargets(pipe *ScriptPipeline) []RepairTarget {
	if pipe == nil {
		return nil
	}
	var out []RepairTarget
	for _, f := range pipe.RuleFindings {
		if f.Status == "resolved" {
			continue
		}
		out = append(out, RepairTarget{
			FindingID: f.FindingID, Source: "rule", Severity: f.Severity, Action: f.Action,
			ArtifactID: f.ArtifactID, SceneID: f.SceneID, FieldPath: f.FieldPath,
			Problem: f.Problem, RepairInstruction: f.RepairInstruction,
			EvidenceQuote: f.EvidenceQuote, SuggestedValue: f.SuggestedValue, NeedsLLM: f.NeedsLLM,
		})
	}
	if pipe.Continuity != nil {
		for _, iss := range pipe.Continuity.Issues {
			if iss.Status == "resolved" {
				continue
			}
			out = append(out, RepairTarget{
				FindingID: iss.IssueID, Source: "continuity", Severity: iss.Severity,
				Action: firstNonEmpty(iss.Action, ActionFillField), ArtifactID: continuityArtifactID(iss), SceneID: iss.SceneID,
				FieldPath: iss.FieldPath, Problem: iss.Problem,
				RepairInstruction: iss.RepairHint, EvidenceQuote: iss.Evidence,
				NeedsLLM: strings.TrimSpace(iss.FieldPath) != "",
			})
		}
	}
	if pipe.StoryReview != nil {
		for _, iss := range pipe.StoryReview.Issues {
			if iss.Status == "resolved" {
				continue
			}
			out = append(out, RepairTarget{FindingID: iss.IssueID, Source: "story_review", Severity: iss.Severity, Action: firstNonEmpty(iss.Action, ActionFixValue), ArtifactID: iss.ArtifactID, SceneID: sceneIDFromArtifact(iss.ArtifactID), FieldPath: iss.FieldPath, Problem: iss.Problem, RepairInstruction: iss.RepairInstruction, EvidenceQuote: iss.EvidenceQuote, NeedsLLM: strings.TrimSpace(iss.FieldPath) != ""})
		}
	}
	if pipe.AuditReport != nil {
		for _, iss := range pipe.AuditReport.Issues {
			if iss.Status == "resolved" {
				continue
			}
			out = append(out, RepairTarget{
				FindingID: iss.IssueID, Source: "audit", Severity: iss.Severity,
				Action: firstNonEmpty(iss.Action, ActionFillField), ArtifactID: firstNonEmpty(iss.ArtifactID, "AUDIT"),
				FieldPath: iss.FieldPath, Problem: iss.Problem,
				RepairInstruction: iss.RepairInstruction, EvidenceQuote: iss.EvidenceQuote,
				NeedsLLM: strings.TrimSpace(iss.FieldPath) != "",
			})
		}
	}
	return out
}

func sceneIDFromArtifact(id string) string {
	for _, prefix := range []string{"SCENE_BREAKDOWN_", "SCENE_ANALYSIS_"} {
		if strings.HasPrefix(id, prefix) {
			return strings.TrimPrefix(id, prefix)
		}
	}
	return ""
}
func continuityArtifactID(iss ContinuityIssue) string {
	if iss.SceneID != "" {
		return "SCENE_BREAKDOWN_" + iss.SceneID
	}
	if iss.FieldPath != "" {
		return "CONTINUITY"
	}
	return "CONTINUITY"
}

// BuildRepairRequestPreview returns exact repair prompts without changing artifacts.
func BuildRepairRequestPreview(pipe *ScriptPipeline, findingIDs []string, userNote string) (*ProcessPreview, error) {
	if pipe == nil {
		return nil, fmt.Errorf("pipeline required")
	}
	if len(findingIDs) == 0 {
		return nil, fmt.Errorf("finding_ids required")
	}
	wanted := map[string]bool{}
	for _, id := range findingIDs {
		wanted[id] = true
	}
	groups := map[string][]RepairTarget{}
	order := []string{}
	for _, t := range CollectRepairTargets(pipe) {
		if !wanted[t.FindingID] || !t.NeedsLLM || strings.TrimSpace(t.FieldPath) == "" {
			continue
		}
		key := firstNonEmpty(t.ArtifactID, firstNonEmpty(t.SceneID, "PIPELINE"))
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], t)
	}
	repairStage := repairStageForFindings(pipe, findingIDs)
	calls := []PreviewCall{}
	blocks := []PreviewBlock{}
	for _, key := range order {
		prompt, err := buildRepairArtifactPrompt(pipe, groups[key], userNote)
		if err != nil {
			return nil, err
		}
		calls = append(calls, PreviewCall{
			ID: "repair_" + key, Stage: repairStage, Label: "Field repair / 字段修复 · " + key,
			System: RepairSystem + localeBlock(pipe.Locale), User: prompt, MaxCalls: 1,
		})
		blocks = append(blocks, PreviewBlock{
			ID: "repair_target_" + key, Label: "Repair context / 修复上下文 · " + key,
			Source: "repair_targets", Content: prompt, Bytes: len(prompt),
		})
	}
	return &ProcessPreview{
		ContractVersion: "film-run-preview-v2", Kind: repairStage, SourceHash: pipe.SourceHash,
		Blocks: blocks, Calls: calls,
		Policy:    PreviewPolicy{MinCalls: len(calls), MaxCalls: len(calls), MaxRepairs: 0, NoAutoCommit: true},
		LastError: pipe.Workflow.Error,
	}, nil
}

// RepairPreview applies local fixes and LLM repairs for selected finding IDs.
func RepairPreview(ctx context.Context, llm port.LLMProvider, opts RepairPreviewOpts) (_ *RepairPreviewResult, resultErr error) {
	if opts.Pipeline == nil {
		return nil, fmt.Errorf("pipeline required")
	}
	if len(opts.FindingIDs) == 0 {
		return nil, fmt.Errorf("finding_ids required")
	}
	pipe := clonePipeline(opts.Pipeline)
	var callStore StageArtifactCallStore
	var persistCallErr error
	var patches []RepairPatch
	calls := 0
	repaired := false
	stageRunID := fmt.Sprintf("repair_%d", time.Now().UnixNano())
	wanted := map[string]bool{}
	for _, id := range opts.FindingIDs {
		wanted[id] = true
	}
	var selected []RepairTarget
	for _, t := range CollectRepairTargets(pipe) {
		if wanted[t.FindingID] {
			selected = append(selected, t)
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("no matching findings for finding_ids")
	}
	repairStage := repairStageForTargets(pipe, selected)
	impact := repairImpact(selected)
	stageRunID = repairStage + "_" + fmt.Sprint(time.Now().UnixNano())
	if impact == "facts" {
		pipe.Workflow.FactsApproved = false
		pipe.Workflow.AwaitingReview = "facts"
	} else {
		pipe.Workflow.AwaitingReview = "shots"
	}
	pipe.StageRuns = append(pipe.StageRuns, StageRun{ID: stageRunID, Stage: repairStage, Status: "running", StartedAt: time.Now().UTC().Format(time.RFC3339)})
	if opts.Artifacts != nil {
		var err error
		callStore, err = RequireStageArtifactCallStore(opts.Artifacts)
		if err != nil {
			return nil, err
		}
		ctx = WithStageArtifactRecorder(ctx, func(call StageArtifactCall) {
			if len(pipe.StageRuns) > 0 && pipe.StageRuns[len(pipe.StageRuns)-1].ID == stageRunID {
				pipe.StageRuns[len(pipe.StageRuns)-1].RawResponse = call.RawResponse
			}
			if persistCallErr != nil {
				return
			}
			_, persistCallErr = callStore.PersistStageCall(pipe, repairStage, stageRunID, call)
		})
	}
	pipe.RepairRunID = stageRunID
	defer func() {
		if len(pipe.StageRuns) == 0 || pipe.StageRuns[len(pipe.StageRuns)-1].ID != stageRunID {
			return
		}
		run := &pipe.StageRuns[len(pipe.StageRuns)-1]
		run.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		run.Status = "completed"
		if resultErr != nil {
			run.Status = "failed"
			run.Error = resultErr.Error()
		}
		if opts.Artifacts != nil && (run.Status == "failed" || run.RawResponse != "" || repaired) {
			manifest, err := opts.Artifacts.PersistRun(pipe, repairStage, map[string]any{
				"finding_ids": opts.FindingIDs, "user_note": opts.UserNote, "model": opts.Model,
				"before": opts.Pipeline,
			}, map[string]any{"patches": patches, "pipeline": pipe, "workflow": pipe.Workflow, "error": resultErr})
			if err != nil && resultErr == nil {
				resultErr = err
				return
			}
			if manifest != nil {
				pipe.ArtifactRuns = append(pipe.ArtifactRuns, *manifest)
				pipe.RepairRunID = manifest.RunID
			}
		}
	}()
	if pipe.RuleFindings == nil {
		LintPipeline(pipe)
	}
	// 1) Local deterministic fixes first.
	var llmTargets []RepairTarget
	for _, t := range selected {
		if !t.NeedsLLM && t.SuggestedValue != nil {
			before, after, err := applyLocalTarget(pipe, t)
			if err != nil {
				patches = append(patches, RepairPatch{
					FindingID: t.FindingID, ArtifactID: t.ArtifactID, FieldPath: t.FieldPath,
					Action: t.Action, AppliedLocally: false, Note: err.Error(),
				})
				continue
			}
			patches = append(patches, RepairPatch{
				PatchID: repairPatchID(pipe.VersionID, t.FindingID), BaseVersion: pipe.VersionID,
				FindingID: t.FindingID, ArtifactID: t.ArtifactID, FieldPath: t.FieldPath,
				Action: t.Action, Before: before, After: after, AppliedLocally: true,
			})
			markFindingResolved(pipe, t.FindingID)
			continue
		}
		if strings.TrimSpace(t.FieldPath) == "" {
			patches = append(patches, RepairPatch{
				FindingID: t.FindingID, ArtifactID: t.ArtifactID, FieldPath: t.FieldPath,
				Action: t.Action, AppliedLocally: false, Note: "missing field_path; not auto-repairable",
			})
			continue
		}
		llmTargets = append(llmTargets, t)
	}

	// 2) Group LLM targets by artifact and repair once each.
	if len(llmTargets) > 0 {
		if llm == nil {
			return nil, fmt.Errorf("llm not configured")
		}
		groups := map[string][]RepairTarget{}
		order := []string{}
		for _, t := range llmTargets {
			key := firstNonEmpty(t.ArtifactID, firstNonEmpty(t.SceneID, "PIPELINE"))
			if _, ok := groups[key]; !ok {
				order = append(order, key)
			}
			groups[key] = append(groups[key], t)
		}
		for _, key := range order {
			ts := groups[key]
			n, p, err := repairArtifactGroup(ctx, llm, opts.Model, pipe, ts, opts.UserNote)
			calls += n
			if persistCallErr != nil {
				return nil, fmt.Errorf("persist repair call: %w", persistCallErr)
			}
			if err != nil {
				return nil, fmt.Errorf("repair %s: %w", key, err)
			}
			applied := map[string]bool{}
			for i := range p {
				patch := &p[i]
				patch.BaseVersion = pipe.VersionID
				patch.PatchID = repairPatchID(pipe.VersionID, patch.FindingID)
				if patch.After != nil || patch.AppliedLocally {
					applied[patch.FindingID] = true
				}
			}
			patches = append(patches, p...)
			for _, t := range ts {
				if applied[t.FindingID] {
					markFindingResolved(pipe, t.FindingID)
				}
			}
		}
	}

	LintPipeline(pipe)
	pipe.LLMCalls += calls
	pipe.PendingRepairImpact = repairImpact(selected)
	repaired = true
	return &RepairPreviewResult{Patches: patches, ScriptPipeline: pipe, LLMCalls: calls}, nil
}

func repairImpact(targets []RepairTarget) string {
	for _, target := range targets {
		artifact := strings.ToUpper(target.ArtifactID)
		field := strings.ToLower(target.FieldPath)
		if target.Source == "continuity" ||
			strings.HasPrefix(artifact, "SCENE_") || strings.HasPrefix(artifact, "CHARACTER_") ||
			artifact == "ENTITY_REGISTRY" || artifact == "CONTINUITY" || artifact == "STORY_MAP" ||
			strings.HasPrefix(field, "breakdown.") || strings.HasPrefix(field, "analysis.") ||
			strings.HasPrefix(field, "entity_registry.") || strings.HasPrefix(field, "continuity.") {
			return "facts"
		}
	}
	return "shots"
}

// ApplyRepairPreview bumps version_id, invalidates downstream approvals when facts change, and re-lints.
func ApplyRepairPreview(pipe *ScriptPipeline) (*ScriptPipeline, error) {
	if pipe == nil {
		return nil, fmt.Errorf("pipeline required")
	}
	impact := pipe.PendingRepairImpact
	pipe.PendingRepairImpact = ""
	pipe.VersionID = bumpVersionID(pipe.VersionID)
	for i := range pipe.ShotList {
		pipe.ShotList[i].ArtifactVersion = pipe.VersionID
		pipe.ShotList[i].InputManifestHash = ""
		pipe.ShotList[i].PlanVersion = pipe.VersionID
		hash, err := ShotArtifactManifestHash(pipe.ShotList[i])
		if err != nil {
			return nil, err
		}
		pipe.ShotList[i].InputManifestHash = hash
	}
	for i := range pipe.GenPackages {
		pipe.GenPackages[i].ArtifactVersion = pipe.VersionID
	}
	pipe.Workflow.ShotsApproved = false
	pipe.AuditReport = nil
	if impact == "facts" {
		pipe.Workflow.FactsApproved = false
		pipe.StoryLockHash = ""
		pipe.StoryReview = nil
		pipe.ShotList = nil
		pipe.GenPackages = nil
		pipe.EpisodeExit = nil
		if pipe.Continuity != nil {
			pipe.Continuity.ReviewStatus = ReviewNeedsRevision
		}
		pipe.Workflow.Stage = StageGate1
		pipe.Workflow.Status = "awaiting_review"
		pipe.Workflow.AwaitingReview = "facts"
	} else {
		pipe.Workflow.Stage = StageGate2
		pipe.Workflow.Status = "awaiting_review"
		pipe.Workflow.AwaitingReview = "shots"
	}
	if pipe.Workflow.FactsApproved && pipe.StoryLockHash != "" {
		lock, err := storyLockHash(pipe)
		if err != nil {
			return nil, err
		}
		if lock != pipe.StoryLockHash {
			return nil, fmt.Errorf("production edit changed locked story; return to Gate 1")
		}
	}
	LintPipeline(pipe)
	return pipe, nil
}

func repairPatchID(baseVersion, findingID string) string {
	return "PATCH_" + strings.TrimSpace(firstNonEmpty(baseVersion, "ver")) + "_" + strings.TrimSpace(findingID)
}

func reviewFindingSummary(findings []ReviewFinding) string {
	if len(findings) == 0 {
		return ""
	}
	return findings[0].Category + " at " + findings[0].FieldPath
}

func bumpVersionID(cur string) string {
	base := strings.TrimSpace(cur)
	if base == "" {
		base = "ver"
	}
	return fmt.Sprintf("%s_r%d", base, time.Now().UnixNano())
}

func applyLocalTarget(pipe *ScriptPipeline, t RepairTarget) (before, after any, err error) {
	switch {
	case strings.HasPrefix(t.ArtifactID, "SCENE_BREAKDOWN_") && strings.Contains(t.FieldPath, "story_time"):
		sid := strings.TrimPrefix(t.ArtifactID, "SCENE_BREAKDOWN_")
		art := pipe.SceneArtifacts[sid]
		if art == nil || art.Breakdown == nil {
			return nil, nil, fmt.Errorf("breakdown %s missing", sid)
		}
		before = art.Breakdown.StoryTime
		if s, ok := t.SuggestedValue.(string); ok {
			art.Breakdown.StoryTime = s
			after = s
			return before, after, nil
		}
		return nil, nil, fmt.Errorf("story_time suggested_value not string")
	case strings.HasPrefix(t.ArtifactID, "SCENE_BREAKDOWN_") && strings.Contains(t.FieldPath, "evidence"):
		return applyEvidenceClamp(pipe, t)
	case strings.HasPrefix(t.ArtifactID, "SCENE_ANALYSIS_") && strings.Contains(t.FieldPath, "beats["):
		return applyBeatClamp(pipe, t)
	case strings.HasPrefix(t.ArtifactID, "SHOT_") && strings.Contains(t.FieldPath, "source_beat_ids"):
		shotID := strings.TrimPrefix(t.ArtifactID, "SHOT_")
		for i := range pipe.ShotList {
			if pipe.ShotList[i].ShotID != shotID {
				continue
			}
			before = append([]string{}, pipe.ShotList[i].SourceBeatIDs...)
			ids := anyToStrings(t.SuggestedValue)
			pipe.ShotList[i].SourceBeatIDs = ids
			after = ids
			return before, after, nil
		}
		return nil, nil, fmt.Errorf("shot %s missing", shotID)
	default:
		return nil, nil, fmt.Errorf("no local applicator for %s %s", t.ArtifactID, t.FieldPath)
	}
}

func applyEvidenceClamp(pipe *ScriptPipeline, t RepairTarget) (before, after any, err error) {
	sid := firstNonEmpty(t.SceneID, strings.TrimPrefix(t.ArtifactID, "SCENE_BREAKDOWN_"))
	art := pipe.SceneArtifacts[sid]
	if art == nil || art.Breakdown == nil {
		return nil, nil, fmt.Errorf("breakdown missing")
	}
	// field_path like breakdown.elements[N].evidence
	idx := indexInPath(t.FieldPath, "elements[")
	if idx < 0 || idx >= len(art.Breakdown.Elements) {
		return nil, nil, fmt.Errorf("element index invalid")
	}
	el := &art.Breakdown.Elements[idx]
	if el.Evidence == nil {
		return nil, nil, fmt.Errorf("evidence missing")
	}
	before = map[string]any{"source_start_line": el.Evidence.SourceStartLine, "source_end_line": el.Evidence.SourceEndLine}
	m, _ := t.SuggestedValue.(map[string]any)
	if m == nil {
		return nil, nil, fmt.Errorf("suggested_value map required")
	}
	el.Evidence.SourceStartLine = asInt(m["source_start_line"])
	el.Evidence.SourceEndLine = asInt(m["source_end_line"])
	after = map[string]any{"source_start_line": el.Evidence.SourceStartLine, "source_end_line": el.Evidence.SourceEndLine}
	return before, after, nil
}

func applyBeatClamp(pipe *ScriptPipeline, t RepairTarget) (before, after any, err error) {
	sid := firstNonEmpty(t.SceneID, strings.TrimPrefix(t.ArtifactID, "SCENE_ANALYSIS_"))
	art := pipe.SceneArtifacts[sid]
	if art == nil || art.Analysis == nil {
		return nil, nil, fmt.Errorf("analysis missing")
	}
	idx := indexInPath(t.FieldPath, "beats[")
	if idx < 0 || idx >= len(art.Analysis.Beats) {
		return nil, nil, fmt.Errorf("beat index invalid")
	}
	b := &art.Analysis.Beats[idx]
	before = map[string]any{"source_start_line": b.SourceStartLine, "source_end_line": b.SourceEndLine}
	m, _ := t.SuggestedValue.(map[string]any)
	if m == nil {
		return nil, nil, fmt.Errorf("suggested_value map required")
	}
	b.SourceStartLine = asInt(m["source_start_line"])
	b.SourceEndLine = asInt(m["source_end_line"])
	after = map[string]any{"source_start_line": b.SourceStartLine, "source_end_line": b.SourceEndLine}
	return before, after, nil
}

func indexInPath(path, marker string) int {
	i := strings.Index(path, marker)
	if i < 0 {
		return -1
	}
	rest := path[i+len(marker):]
	end := strings.Index(rest, "]")
	if end < 0 {
		return -1
	}
	var n int
	fmt.Sscanf(rest[:end], "%d", &n)
	return n
}

func buildRepairArtifactPrompt(pipe *ScriptPipeline, targets []RepairTarget, userNote string) (string, error) {
	if len(targets) == 0 {
		return "", nil
	}
	t0 := targets[0]
	artifact, sceneID, kind := resolveArtifactJSON(pipe, t0)
	if artifact == nil {
		artifact = map[string]any{"artifact_id": t0.ArtifactID, "note": "partial context"}
		kind = "generic"
	}
	excerpt := sourceExcerpt(pipe, sceneID)
	var targetLines []string
	for _, t := range targets {
		b, _ := json.Marshal(map[string]any{
			"finding_id": t.FindingID, "action": t.Action, "field_path": t.FieldPath,
			"problem": t.Problem, "repair_instruction": t.RepairInstruction,
			"evidence_quote": t.EvidenceQuote, "suggested_value": t.SuggestedValue,
		})
		targetLines = append(targetLines, string(b))
	}
	artJSON, _ := json.MarshalIndent(artifact, "", "  ")
	return fmt.Sprintf(`Artifact type: %s
Artifact id: %s

## Current artifact JSON
%s

## Source excerpt (numbered; do not invent facts absent here)
%s

## Repair targets (modify ONLY these field_paths)
%s

## User note
%s`,
		kind, t0.ArtifactID, string(artJSON), excerpt, strings.Join(targetLines, "\n"), strings.TrimSpace(userNote)), nil
}

func repairArtifactGroup(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, targets []RepairTarget, userNote string) (int, []RepairPatch, error) {
	if len(targets) == 0 {
		return 0, nil, nil
	}
	beforePipeline := clonePipeline(pipe)
	t0 := targets[0]
	artifact, _, kind := resolveArtifactJSON(pipe, t0)
	if artifact == nil {
		// Still allow character / registry text repair via stub object.
		artifact = map[string]any{"artifact_id": t0.ArtifactID, "note": "partial context"}
		kind = "generic"
	}
	user, err := buildRepairArtifactPrompt(pipe, targets, userNote)
	if err != nil {
		return 0, nil, err
	}

	resp, err := invokeChat(ctx, llm, model, RepairSystem+localeBlock(pipe.Locale), user, tokenBudget(3500), "repair_"+t0.ArtifactID)
	if err != nil {
		return 1, nil, err
	}
	data, err := jsonout.ExtractObject(resp)
	if err != nil {
		return 1, nil, err
	}
	beforeSnap := artifact
	paths := make([]string, 0, len(targets))
	for _, t := range targets {
		if p := strings.TrimSpace(t.FieldPath); p != "" {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return 1, nil, fmt.Errorf("no field_path on repair targets")
	}
	proposed := ArtifactPatch{
		PatchID: repairPatchID(pipe.VersionID, t0.FindingID), BaseVersion: pipe.VersionID,
		ArtifactID: t0.ArtifactID, GeneratedBy: "llm_repair",
	}
	for _, path := range paths {
		proposed.Changes = append(proposed.Changes, ArtifactFieldChange{
			Path: path, Before: summarizePath(beforeSnap, path), After: lookupMergedForKind(data, path, kind), Reason: t0.Problem,
		})
	}
	if findings := ValidateArtifactPatch(proposed, paths); len(findings) > 0 {
		return 1, nil, fmt.Errorf("repair patch rejected: %s", reviewFindingSummary(findings))
	}
	if err := mergeArtifactFields(pipe, t0, kind, beforeSnap, data, paths); err != nil {
		return 1, nil, err
	}
	if findings := DetectStoryInvariantDrift(beforePipeline, pipe); len(findings) > 0 {
		return 1, nil, fmt.Errorf("repair story invariant drift: %s", reviewFindingSummary(findings))
	}
	var patches []RepairPatch
	for _, t := range targets {
		patches = append(patches, RepairPatch{
			FindingID: t.FindingID, ArtifactID: t.ArtifactID, FieldPath: t.FieldPath,
			Action: t.Action, Before: summarizePath(beforeSnap, t.FieldPath),
			After: lookupMergedForKind(data, t.FieldPath, kind), AppliedLocally: false,
		})
	}
	return 1, patches, nil
}

func resolveArtifactJSON(pipe *ScriptPipeline, t RepairTarget) (any, string, string) {
	aid := t.ArtifactID
	switch {
	case strings.HasPrefix(aid, "SCENE_BREAKDOWN_"):
		sid := strings.TrimPrefix(aid, "SCENE_BREAKDOWN_")
		if art := pipe.SceneArtifacts[sid]; art != nil {
			return art.Breakdown, sid, "scene_breakdown"
		}
	case strings.HasPrefix(aid, "SCENE_ANALYSIS_"):
		sid := strings.TrimPrefix(aid, "SCENE_ANALYSIS_")
		if art := pipe.SceneArtifacts[sid]; art != nil {
			return art.Analysis, sid, "scene_analysis"
		}
	case strings.HasPrefix(aid, "CHARACTER_"):
		cid := strings.TrimPrefix(aid, "CHARACTER_")
		if pipe.EntityRegistry != nil {
			for i := range pipe.EntityRegistry.Characters {
				if pipe.EntityRegistry.Characters[i].CharacterID == cid {
					return pipe.EntityRegistry.Characters[i], t.SceneID, "character"
				}
			}
		}
	case aid == "ENTITY_REGISTRY":
		return pipe.EntityRegistry, "", "entity_registry"
	case strings.HasPrefix(aid, "SHOT_"):
		sid := strings.TrimPrefix(aid, "SHOT_")
		for i := range pipe.ShotList {
			if pipe.ShotList[i].ShotID == sid {
				return pipe.ShotList[i], pipe.ShotList[i].SceneID, "shot"
			}
		}
	case strings.HasPrefix(aid, "LOCATION_"):
		locationID := strings.TrimPrefix(aid, "LOCATION_")
		if pipe.EntityRegistry != nil {
			for i := range pipe.EntityRegistry.Locations {
				if pipe.EntityRegistry.Locations[i].LocationID == locationID {
					return pipe.EntityRegistry.Locations[i], t.SceneID, "location"
				}
			}
		}
	case strings.HasPrefix(aid, "GENERATION_PACKAGE_"), strings.HasPrefix(aid, "GP_"):
		packageID := aid
		if strings.HasPrefix(aid, "GENERATION_PACKAGE_") {
			packageID = strings.TrimPrefix(aid, "GENERATION_PACKAGE_")
		}
		for i := range pipe.GenPackages {
			pack := pipe.GenPackages[i]
			if pack.PackageID == packageID || "GP_"+pack.PackageID == aid || "GENERATION_PACKAGE_"+pack.PackageID == aid {
				return pack, pack.SceneID, "generation_package"
			}
		}
	case aid == "STORY_GLOBAL":
		return pipe.StoryMap, "", "story_map"
	case aid == "CONTINUITY":
		return pipe.Continuity, "", "continuity"
	}
	if t.SceneID != "" {
		if art := pipe.SceneArtifacts[t.SceneID]; art != nil && art.Breakdown != nil {
			return art.Breakdown, t.SceneID, "scene_breakdown"
		}
	}
	return nil, t.SceneID, "generic"
}

// mergeArtifactFields applies only whitelist field_paths from patch onto the live artifact.
func mergeArtifactFields(pipe *ScriptPipeline, t RepairTarget, kind string, before any, patch map[string]any, paths []string) error {
	proposed := ArtifactPatch{PatchID: repairPatchID(pipe.VersionID, t.FindingID), BaseVersion: pipe.VersionID, ArtifactID: t.ArtifactID, GeneratedBy: "merge"}
	for _, path := range paths {
		proposed.Changes = append(proposed.Changes, ArtifactFieldChange{
			Path: path, Before: summarizePath(before, path), After: lookupMergedForKind(patch, path, kind),
		})
	}
	if findings := ValidateArtifactPatch(proposed, paths); len(findings) > 0 {
		return fmt.Errorf("repair patch rejected: %s", reviewFindingSummary(findings))
	}
	base, _ := toMap(before)
	if base == nil {
		base = map[string]any{}
	}
	merged := shallowCopyMap(base)
	appliedAny := false
	for _, path := range paths {
		val, ok := lookupPath(patch, path)
		if !ok {
			// Allow patch to be a full/partial object rooted at artifact keys.
			val, ok = lookupPath(patch, stripArtifactPrefix(path, kind))
		}
		if !ok {
			continue
		}
		setPath(merged, stripArtifactPrefix(path, kind), val)
		appliedAny = true
	}
	if !appliedAny {
		return fmt.Errorf("repair patch applied no field_paths for %s", t.FindingID)
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		return err
	}
	switch kind {
	case "scene_breakdown":
		sid := firstNonEmpty(t.SceneID, strings.TrimPrefix(t.ArtifactID, "SCENE_BREAKDOWN_"))
		var bd SceneBreakdown
		if err := json.Unmarshal(raw, &bd); err != nil {
			return err
		}
		if pipe.SceneArtifacts[sid] == nil {
			pipe.SceneArtifacts[sid] = &SceneArtifact{SceneID: sid}
		}
		if bd.ArtifactID == "" {
			bd.ArtifactID = "SCENE_BREAKDOWN_" + sid
		}
		bd.SceneID = sid
		pipe.SceneArtifacts[sid].Breakdown = &bd
	case "scene_analysis":
		sid := firstNonEmpty(t.SceneID, strings.TrimPrefix(t.ArtifactID, "SCENE_ANALYSIS_"))
		var an SceneAnalysis
		if err := json.Unmarshal(raw, &an); err != nil {
			return err
		}
		if pipe.SceneArtifacts[sid] == nil {
			pipe.SceneArtifacts[sid] = &SceneArtifact{SceneID: sid}
		}
		if an.ArtifactID == "" {
			an.ArtifactID = "SCENE_ANALYSIS_" + sid
		}
		an.SceneID = sid
		pipe.SceneArtifacts[sid].Analysis = &an
	case "character":
		var ch RegistryCharacter
		if err := json.Unmarshal(raw, &ch); err != nil {
			return err
		}
		if pipe.EntityRegistry == nil {
			return fmt.Errorf("entity registry missing")
		}
		cid := strings.TrimPrefix(t.ArtifactID, "CHARACTER_")
		for i := range pipe.EntityRegistry.Characters {
			if pipe.EntityRegistry.Characters[i].CharacterID == ch.CharacterID ||
				pipe.EntityRegistry.Characters[i].CharacterID == cid {
				if ch.CharacterID == "" {
					ch.CharacterID = pipe.EntityRegistry.Characters[i].CharacterID
				}
				pipe.EntityRegistry.Characters[i] = ch
				return nil
			}
		}
		return fmt.Errorf("character not found")
	case "entity_registry":
		var reg EntityRegistry
		if err := json.Unmarshal(raw, &reg); err != nil {
			return err
		}
		pipe.EntityRegistry = &reg
	case "location":
		var location RegistryLocation
		if err := json.Unmarshal(raw, &location); err != nil {
			return err
		}
		if pipe.EntityRegistry == nil {
			return fmt.Errorf("entity registry missing")
		}
		locationID := strings.TrimPrefix(t.ArtifactID, "LOCATION_")
		for i := range pipe.EntityRegistry.Locations {
			if pipe.EntityRegistry.Locations[i].LocationID == locationID {
				if location.LocationID == "" {
					location.LocationID = locationID
				}
				pipe.EntityRegistry.Locations[i] = location
				return nil
			}
		}
		return fmt.Errorf("location not found")
	case "generation_package":
		var pack GenerationPackage
		if err := json.Unmarshal(raw, &pack); err != nil {
			return err
		}
		for i := range pipe.GenPackages {
			if pipe.GenPackages[i].PackageID == pack.PackageID || "GENERATION_PACKAGE_"+pipe.GenPackages[i].PackageID == t.ArtifactID || "GP_"+pipe.GenPackages[i].PackageID == t.ArtifactID {
				if pack.PackageID == "" {
					pack.PackageID = pipe.GenPackages[i].PackageID
				}
				pipe.GenPackages[i] = pack
				return nil
			}
		}
		return fmt.Errorf("generation package not found")
	case "continuity":
		var report ContinuityReport
		if err := json.Unmarshal(raw, &report); err != nil {
			return err
		}
		if report.ArtifactID == "" && pipe.Continuity != nil {
			report.ArtifactID = pipe.Continuity.ArtifactID
		}
		pipe.Continuity = &report
	case "shot":
		var sh ShotListItem
		if err := json.Unmarshal(raw, &sh); err != nil {
			return err
		}
		sid := strings.TrimPrefix(t.ArtifactID, "SHOT_")
		for i := range pipe.ShotList {
			if pipe.ShotList[i].ShotID == sh.ShotID || pipe.ShotList[i].ShotID == sid {
				if sh.ShotID == "" {
					sh.ShotID = pipe.ShotList[i].ShotID
				}
				pipe.ShotList[i] = sh
				return nil
			}
		}
		return fmt.Errorf("shot not found")
	default:
		return fmt.Errorf("unsupported artifact kind %s", kind)
	}
	return nil
}

func toMap(v any) (map[string]any, error) {
	if v == nil {
		return nil, nil
	}
	if m, ok := v.(map[string]any); ok {
		return m, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func shallowCopyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func stripArtifactPrefix(path, kind string) string {
	p := strings.TrimSpace(path)
	prefixes := []string{"breakdown.", "analysis.", "entity_registry.", "location.", "generation_package.", "continuity.", "continuity_report.", "shot_list[].", "shot."}
	for _, pre := range prefixes {
		if strings.HasPrefix(p, pre) {
			return strings.TrimPrefix(p, pre)
		}
	}
	return p
}

func lookupPath(m map[string]any, path string) (any, bool) {
	if m == nil || path == "" {
		return nil, false
	}
	parts := splitPath(path)
	var cur any = m
	for _, part := range parts {
		key, idx := parsePathPart(part)
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		next, ok := obj[key]
		if !ok {
			return nil, false
		}
		if idx >= 0 {
			arr, ok := next.([]any)
			if !ok || idx >= len(arr) {
				return nil, false
			}
			cur = arr[idx]
		} else {
			cur = next
		}
	}
	return cur, true
}

func setPath(m map[string]any, path string, val any) {
	parts := splitPath(path)
	if len(parts) == 0 {
		return
	}
	cur := m
	for i, part := range parts {
		key, idx := parsePathPart(part)
		last := i == len(parts)-1
		if last {
			if idx >= 0 {
				arr, _ := cur[key].([]any)
				for len(arr) <= idx {
					arr = append(arr, nil)
				}
				arr[idx] = val
				cur[key] = arr
				return
			}
			cur[key] = val
			return
		}
		if idx >= 0 {
			arr, _ := cur[key].([]any)
			for len(arr) <= idx {
				arr = append(arr, map[string]any{})
			}
			child, _ := arr[idx].(map[string]any)
			if child == nil {
				child = map[string]any{}
				arr[idx] = child
			}
			cur[key] = arr
			cur = child
			continue
		}
		child, _ := cur[key].(map[string]any)
		if child == nil {
			child = map[string]any{}
			cur[key] = child
		}
		cur = child
	}
}

func splitPath(path string) []string {
	raw := strings.Split(path, ".")
	var out []string
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parsePathPart(part string) (key string, idx int) {
	idx = -1
	if i := strings.Index(part, "["); i >= 0 && strings.HasSuffix(part, "]") {
		key = part[:i]
		fmt.Sscanf(part[i+1:len(part)-1], "%d", &idx)
		return key, idx
	}
	return part, -1
}

func lookupMerged(patch map[string]any, path string) any {
	return lookupMergedForKind(patch, path, "")
}

func lookupMergedForKind(patch map[string]any, path, kind string) any {
	if v, ok := lookupPath(patch, path); ok {
		return v
	}
	if v, ok := lookupPath(patch, stripArtifactPrefix(path, kind)); ok {
		return v
	}
	return nil
}

func sourceExcerpt(pipe *ScriptPipeline, sceneID string) string {
	if pipe.SourceDocument == nil {
		return "(no source)"
	}
	if sceneID == "" {
		// Cap whole-doc excerpt
		lines := pipe.SourceDocument.Lines
		if len(lines) > 80 {
			lines = lines[:80]
		}
		var b strings.Builder
		for i, ln := range lines {
			fmt.Fprintf(&b, "%d|%s\n", i+1, ln)
		}
		return b.String()
	}
	for _, sc := range pipe.SceneIndex {
		if sc.SceneID == sceneID {
			return numberedSlice(pipe.SourceDocument.Lines, sc.SourceStartLine, sc.SourceEndLine)
		}
	}
	return pipe.SourceDocument.NumberedText
}

func summarizePath(artifact any, fieldPath string) any {
	if artifact == nil {
		return nil
	}
	b, _ := json.Marshal(artifact)
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	if fieldPath == "" {
		return nil
	}
	if v, ok := lookupPath(m, fieldPath); ok {
		return v
	}
	if v, ok := lookupPath(m, stripArtifactPrefix(fieldPath, "")); ok {
		return v
	}
	return nil
}

func repairStageForTargets(pipe *ScriptPipeline, targets []RepairTarget) string {
	if pipe != nil && (pipe.Workflow.AwaitingReview == "facts" || !pipe.Workflow.FactsApproved) {
		return StageStoryRepair
	}
	for _, t := range targets {
		if t.Source == "story_review" || isStoryArtifact(t.ArtifactID, t.FieldPath) {
			return StageStoryRepair
		}
	}
	return StageDirectionRepair
}
func repairStageForFindings(pipe *ScriptPipeline, findingIDs []string) string {
	wanted := map[string]bool{}
	for _, id := range findingIDs {
		wanted[id] = true
	}
	var selected []RepairTarget
	for _, t := range CollectRepairTargets(pipe) {
		if wanted[t.FindingID] {
			selected = append(selected, t)
		}
	}
	return repairStageForTargets(pipe, selected)
}

func markFindingResolved(pipe *ScriptPipeline, id string) {
	if pipe.StoryReview != nil {
		for i := range pipe.StoryReview.Issues {
			if pipe.StoryReview.Issues[i].IssueID == id {
				pipe.StoryReview.Issues[i].Status = "resolved"
			}
		}
	}
	for i := range pipe.RuleFindings {
		if pipe.RuleFindings[i].FindingID == id {
			pipe.RuleFindings[i].Status = "resolved"
		}
	}
	if pipe.Continuity != nil {
		for i := range pipe.Continuity.Issues {
			if pipe.Continuity.Issues[i].IssueID == id {
				pipe.Continuity.Issues[i].Status = "resolved"
			}
		}
	}
	if pipe.AuditReport != nil {
		for i := range pipe.AuditReport.Issues {
			if pipe.AuditReport.Issues[i].IssueID == id {
				pipe.AuditReport.Issues[i].Status = "resolved"
			}
		}
	}
}

func anyToStrings(v any) []string {
	if v == nil {
		return nil
	}
	if arr, ok := v.([]string); ok {
		return arr
	}
	if arr, ok := v.([]any); ok {
		out := make([]string, 0, len(arr))
		for _, x := range arr {
			out = append(out, fmt.Sprint(x))
		}
		return out
	}
	return nil
}

func clonePipeline(pipe *ScriptPipeline) *ScriptPipeline {
	b, err := json.Marshal(pipe)
	if err != nil {
		cp := *pipe
		return &cp
	}
	var out ScriptPipeline
	if err := json.Unmarshal(b, &out); err != nil {
		cp := *pipe
		return &cp
	}
	return &out
}
