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

// AcceptRemainingFindings closes non-blocking findings at the single human
// blueprint confirmation. Automatic repair handles all actionable findings;
// whatever remains is intentionally accepted as part of that confirmation.
func AcceptRemainingFindings(pipe *ScriptPipeline) {
	if pipe == nil {
		return
	}
	for i := range pipe.RuleFindings {
		if pipe.RuleFindings[i].Status != "resolved" {
			pipe.RuleFindings[i].Status = "accepted"
		}
	}
	if pipe.StoryReview != nil {
		for i := range pipe.StoryReview.Issues {
			if pipe.StoryReview.Issues[i].Status != "resolved" {
				pipe.StoryReview.Issues[i].Status = "accepted"
			}
		}
	}
	if pipe.Continuity != nil {
		for i := range pipe.Continuity.Issues {
			if pipe.Continuity.Issues[i].Status != "resolved" {
				pipe.Continuity.Issues[i].Status = "accepted"
			}
		}
	}
	if pipe.AuditReport != nil {
		for i := range pipe.AuditReport.Issues {
			if pipe.AuditReport.Issues[i].Status != "resolved" {
				pipe.AuditReport.Issues[i].Status = "accepted"
			}
		}
	}
}

// CollectRepairTargets flattens rule findings + continuity + audit into selectable targets.
func CollectRepairTargets(pipe *ScriptPipeline) []RepairTarget {
	if pipe == nil {
		return nil
	}
	var out []RepairTarget
	for _, f := range pipe.RuleFindings {
		if f.Status == "resolved" || f.Status == "accepted" {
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
			if iss.Status == "resolved" || iss.Status == "accepted" {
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
			if iss.Status == "resolved" || iss.Status == "accepted" {
				continue
			}
			out = append(out, RepairTarget{FindingID: iss.IssueID, Source: "story_review", Severity: iss.Severity, Action: firstNonEmpty(iss.Action, ActionFixValue), ArtifactID: iss.ArtifactID, SceneID: sceneIDFromArtifact(iss.ArtifactID), FieldPath: iss.FieldPath, Problem: iss.Problem, RepairInstruction: iss.RepairInstruction, EvidenceQuote: iss.EvidenceQuote, NeedsLLM: strings.TrimSpace(iss.FieldPath) != ""})
		}
	}
	if pipe.AuditReport != nil {
		for _, iss := range pipe.AuditReport.Issues {
			if iss.Status == "resolved" || iss.Status == "accepted" {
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
	for i := range out {
		out[i] = normalizeRepairTarget(pipe, out[i])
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
	}
	pipe.Workflow.AwaitingReview = "blueprint"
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
			call.RunID = stageRunID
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
	LintPipeline(pipe)
	// 1) Local deterministic fixes first.
	var llmTargets []RepairTarget
	for _, t := range selected {
		if !t.NeedsLLM {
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
				// A failing artifact group must not discard repairs already applied
				// to other groups (notably deterministic local spatial fixes).
				for _, t := range ts {
					patches = append(patches, RepairPatch{
						FindingID: t.FindingID, ArtifactID: t.ArtifactID, FieldPath: t.FieldPath,
						Action: t.Action, AppliedLocally: false, Note: err.Error(),
					})
				}
				continue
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

	if !pipe.Workflow.FactsApproved {
		normalizeRegistryIdentityText(pipe)
	}
	syncStoryMapRegistry(pipe)
	LintPipeline(pipe)
	pipe.LLMCalls += calls
	pipe.PendingRepairImpact = repairImpact(selected)
	anyApplied := false
	for _, p := range patches {
		if p.AppliedLocally || p.After != nil {
			anyApplied = true
			break
		}
	}
	if !anyApplied {
		note := "no repairable field could be applied"
		for _, p := range patches {
			if p.Note != "" {
				note = p.Note
				break
			}
		}
		return nil, fmt.Errorf("%s", note)
	}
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
	}
	pipe.Workflow.Stage = StageBlueprint
	pipe.Workflow.Status = "awaiting_review"
	pipe.Workflow.AwaitingReview = "blueprint"
	if pipe.Workflow.FactsApproved && pipe.StoryLockHash != "" {
		lock, err := storyLockHash(pipe)
		if err != nil {
			return nil, err
		}
		if lock != pipe.StoryLockHash {
			return nil, fmt.Errorf("production edit changed locked story; the blueprint must be re-confirmed")
		}
	}
	if !pipe.Workflow.FactsApproved {
		normalizeRegistryIdentityText(pipe)
	}
	syncStoryMapRegistry(pipe)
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
	case t.Source == "rule" && strings.HasPrefix(t.FieldPath, "shot_list[") && strings.Contains(t.FieldPath, "spatial_intent"):
		return applySpatialCameraRepair(pipe, t)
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
	seenPath := map[string]bool{}
	for _, t := range targets {
		if p := strings.TrimSpace(t.FieldPath); p != "" && !seenPath[p] {
			seenPath[p] = true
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
	castBefore := CaptureStoryInvariantSnapshot(beforePipeline)
	castAfter := allowTargetedCastIdentityDrift(castBefore, CaptureStoryInvariantSnapshot(pipe), pipe, paths)
	if findings := CompareStoryInvariantSnapshots(castBefore, castAfter); len(findings) > 0 {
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

// allowTargetedCastIdentityDrift masks cast-identity changes that are exactly
// the fields a finding asked to repair (identity_baseline / visual_identity).
// The invariant guard still rejects any other cast change, so a repair cannot
// smuggle a renamed role, voice, or relationship into the story baseline.
func allowTargetedCastIdentityDrift(before, after StoryInvariantSnapshot, pipe *ScriptPipeline, paths []string) StoryInvariantSnapshot {
	if pipe == nil || pipe.EntityRegistry == nil {
		return after
	}
	allowed := map[string]map[string]bool{}
	for _, path := range paths {
		idx, leaf, ok := castIdentityPathIndex(path)
		if !ok || idx < 0 || idx >= len(pipe.EntityRegistry.Characters) {
			continue
		}
		id := pipe.EntityRegistry.Characters[idx].CharacterID
		if allowed[id] == nil {
			allowed[id] = map[string]bool{}
		}
		allowed[id][leaf] = true
	}
	for id, fields := range allowed {
		b, ok := before.CastIdentity[id]
		if !ok {
			continue
		}
		a, ok := after.CastIdentity[id]
		if !ok {
			continue
		}
		if fields["identity_baseline"] {
			a.IdentityBaseline = b.IdentityBaseline
		}
		if fields["visual_identity"] {
			a.VisualIdentity = b.VisualIdentity
		}
		after.CastIdentity[id] = a
	}
	return after
}

func castIdentityPathIndex(path string) (int, string, bool) {
	const prefix = "entity_registry.characters["
	if !strings.HasPrefix(path, prefix) {
		return 0, "", false
	}
	rest := strings.TrimPrefix(path, prefix)
	close := strings.IndexByte(rest, ']')
	if close <= 0 {
		return 0, "", false
	}
	idx := 0
	for _, ch := range rest[:close] {
		if ch < '0' || ch > '9' {
			return 0, "", false
		}
		idx = idx*10 + int(ch-'0')
	}
	if close+1 >= len(rest) || rest[close+1] != '.' {
		return 0, "", false
	}
	return idx, rest[close+2:], true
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
	default:
		// Direction findings may address a shot by its bare ID (S001_SH04)
		// instead of the artifact-prefixed form (SHOT_S001_SH04).
		for i := range pipe.ShotList {
			if pipe.ShotList[i].ShotID == aid {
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
	entityID := entityTargetID(t.ArtifactID, kind)
	resolved := make(map[string]any, len(paths))
	for _, path := range paths {
		if v, ok := lookupPatchValue(patch, path, kind, entityID); ok {
			resolved[path] = v
		}
	}
	proposed := ArtifactPatch{PatchID: repairPatchID(pipe.VersionID, t.FindingID), BaseVersion: pipe.VersionID, ArtifactID: t.ArtifactID, GeneratedBy: "merge"}
	for _, path := range paths {
		proposed.Changes = append(proposed.Changes, ArtifactFieldChange{
			Path: path, Before: summarizePath(before, path), After: resolved[path],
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
		val, ok := resolved[path]
		if !ok {
			continue
		}
		setPath(merged, artifactRelativePath(path, kind), val)
		appliedAny = true
	}
	if !appliedAny {
		keys := make([]string, 0, len(patch))
		for k := range patch {
			keys = append(keys, k)
		}
		return fmt.Errorf("repair patch applied no field_paths for %s (want %s; patch keys %s)", t.FindingID, strings.Join(paths, ", "), strings.Join(keys, ", "))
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

// lookupDescend resolves a path against a patch value, allowing a parent
// array/map to supply the requested nested field.
func lookupDescend(patch map[string]any, parts []string) (any, bool) {
	if len(parts) == 0 {
		return patch, true
	}
	key, idx := parsePathPart(parts[0])
	next, ok := patch[key]
	if !ok {
		return nil, false
	}
	if idx >= 0 {
		arr, ok := next.([]any)
		if !ok || idx >= len(arr) {
			return nil, false
		}
		next = arr[idx]
	}
	if len(parts) == 1 {
		return next, true
	}
	obj, ok := next.(map[string]any)
	if !ok {
		return nil, false
	}
	return lookupDescend(obj, parts[1:])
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

// lookupMergedForKind resolves one requested field_path against a partial patch.
func lookupMergedForKind(patch map[string]any, path, kind string) any {
	if v, ok := lookupPatchValue(patch, path, kind, ""); ok {
		return v
	}
	return nil
}

// lookupPatchValue resolves one requested field_path against a partial patch.
// A repair patch may echo the artifact nesting (`characters[0].visual_identity`),
// be rooted at artifact keys (`visual_identity`), or carry only the leaf field
// when the artifact nests it under an array — all three describe the same field.
// Registry rows are additionally matched by entity id, because a partial patch
// usually omits the untouched rows and no longer lines up with live array indexes.
func lookupPatchValue(patch map[string]any, path, kind, entityID string) (any, bool) {
	// Models often return flat dotted keys ("shot_list[6].spatial_intent") rather
	// than nested objects; accept the literal key before nested descent.
	if v, ok := patch[path]; ok {
		return v, true
	}
	if v, ok := lookupPath(patch, path); ok {
		return v, true
	}
	stripped := stripArtifactPrefix(path, kind)
	if v, ok := lookupPath(patch, stripped); ok {
		return v, true
	}
	// A model often returns the whole parent array/map (for example
	// `cast_bindings`) while the requested path is one nested field
	// (`cast_bindings[1].look_id`). Descend through the patch value.
	if relative := artifactRelativePath(stripped, kind); relative != "" {
		if v, ok := lookupDescend(patch, splitPath(relative)); ok {
			return v, true
		}
	}
	// The patch may be rooted at a top-level collection (for example the whole
	// `shot_list`) while the target is one indexed nested field
	// (`shot_list[6].spatial_intent`). Descend using the ORIGINAL path so the
	// collection root and index are preserved (stripped/relative forms drop them).
	if v, ok := lookupDescend(patch, splitPath(path)); ok {
		return v, true
	}
	if leaf := pathLeaf(stripped); leaf != "" && leaf != stripped {
		if v, ok := lookupPath(patch, leaf); ok {
			return v, true
		}
	}
	if entityID != "" {
		if v, ok := lookupEntityRowField(patch, path, kind, entityID); ok {
			return v, true
		}
	}
	return nil, false
}

// lookupEntityRowField reads one field from the registry row selected by id, so a
// patch that returns fewer array rows than the live artifact still resolves.
func lookupEntityRowField(patch map[string]any, path, kind, entityID string) (any, bool) {
	collection, idField := entityRowCollection(path, kind)
	relative := rowRelativePath(stripArtifactPrefix(path, kind))
	if collection == "" || relative == "" || entityID == "" {
		return nil, false
	}
	for _, root := range entityPatchRoots(patch) {
		// The artifact IS one entity row, so a patch rooted at the artifact may
		// carry the field directly (e.g. {"identity_baseline": "..."}).
		if v, ok := lookupPath(root, relative); ok {
			return v, true
		}
		switch rows := root[collection].(type) {
		case []any:
			var single map[string]any
			for _, row := range rows {
				m, ok := row.(map[string]any)
				if !ok {
					continue
				}
				if asString(m[idField]) == entityID {
					if v, ok := lookupPath(m, relative); ok {
						return v, true
					}
				}
				single = m
			}
			// A partial patch usually omits the id of the only returned row.
			if len(rows) == 1 && single != nil {
				if v, ok := lookupPath(single, relative); ok {
					return v, true
				}
			}
		case map[string]any:
			if row, ok := rows[entityID].(map[string]any); ok {
				if v, ok := lookupPath(row, relative); ok {
					return v, true
				}
			}
			if len(rows) == 1 {
				for _, row := range rows {
					if m, ok := row.(map[string]any); ok {
						if v, ok := lookupPath(m, relative); ok {
							return v, true
						}
					}
				}
			}
		}
	}
	return nil, false
}

// artifactRelativePath maps a requested field_path onto the applied artifact root.
// Character and location artifacts ARE the registry row, so an indexed registry
// path must drop its row selector before it can be set on that object.
func artifactRelativePath(path, kind string) string {
	stripped := stripArtifactPrefix(path, kind)
	if kind == "shot" && strings.HasPrefix(stripped, "shot_list[") {
		if end := strings.Index(stripped, "]."); end >= 0 {
			return stripped[end+2:]
		}
	}
	if kind != "character" && kind != "location" {
		return stripped
	}
	if relative := rowRelativePath(stripped); relative != "" {
		return relative
	}
	return stripped
}

// rowRelativePath drops a leading registry row selector so the path addresses
// fields of the row artifact itself (`characters[2].looks[0].body` → `looks[0].body`).
func rowRelativePath(path string) string {
	for _, collection := range []string{"characters[", "locations["} {
		if !strings.HasPrefix(path, collection) {
			continue
		}
		end := strings.Index(path, "]")
		if end < 0 {
			return ""
		}
		return strings.TrimPrefix(path[end+1:], ".")
	}
	return ""
}

// entityRowCollection maps a registry field_path onto its patch collection and id field.
func entityRowCollection(path, kind string) (collection, idField string) {
	switch {
	case kind == "character", strings.HasPrefix(path, "entity_registry.characters["):
		return "characters", "character_id"
	case kind == "location", strings.HasPrefix(path, "entity_registry.locations["):
		return "locations", "location_id"
	}
	return "", ""
}

// entityTargetID returns the registry entity id addressed by a repair artifact id.
func entityTargetID(artifactID, kind string) string {
	switch kind {
	case "character":
		return strings.TrimPrefix(artifactID, "CHARACTER_")
	case "location":
		return strings.TrimPrefix(artifactID, "LOCATION_")
	}
	return ""
}

// entityPatchRoots lists the objects a patch may nest registry rows under.
func entityPatchRoots(patch map[string]any) []map[string]any {
	roots := []map[string]any{patch}
	if reg, ok := patch["entity_registry"].(map[string]any); ok {
		roots = append(roots, reg)
	}
	return roots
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
	if pipe != nil && !pipe.Workflow.FactsApproved {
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

// normalizeRepairTarget turns an LLM review's loose reference (a bare shot id
// plus a shot-relative field path) into the canonical, repairable form. Without
// this the auto-repair loop could see the finding but never locate its field.
func normalizeRepairTarget(pipe *ScriptPipeline, t RepairTarget) RepairTarget {
	shotID := strings.TrimPrefix(strings.TrimSpace(t.ArtifactID), "SHOT_")
	for i, sh := range pipe.ShotList {
		if sh.ShotID != shotID {
			continue
		}
		t.ArtifactID = "SHOT_" + sh.ShotID
		if t.SceneID == "" {
			t.SceneID = sh.SceneID
		}
		if t.FieldPath != "" && !strings.HasPrefix(t.FieldPath, "shot_list[") {
			t.FieldPath = fmt.Sprintf("shot_list[%d].%s", i, strings.TrimPrefix(t.FieldPath, "."))
		}
		break
	}
	if strings.TrimSpace(t.Problem) == "" {
		t.Problem = firstNonEmpty(strings.TrimSpace(t.RepairInstruction), strings.TrimSpace(t.EvidenceQuote), "审校发现的字段问题")
	}
	return t
}

// applySpatialCameraRepair deterministically fixes direction-layer spatial
// compile blockers by adjusting ONLY camera station / target / lens: pick a
// valid SceneSpace camera anchor when the intent names none/unknown, and widen
// the lens (or choose a farther station) until every cast head fits the frame.
// Story, dialogue, blocking intent and cast are never touched.
func applySpatialCameraRepair(pipe *ScriptPipeline, t RepairTarget) (before, after any, err error) {
	idx := indexInPath(t.FieldPath, "shot_list[")
	if idx < 0 || idx >= len(pipe.ShotList) {
		return nil, nil, fmt.Errorf("spatial repair index out of range: %s", t.FieldPath)
	}
	sh := &pipe.ShotList[idx]
	if sh.SpatialIntent == nil {
		return nil, nil, fmt.Errorf("shot %s has no spatial_intent to repair", sh.ShotID)
	}
	space := spaceForShot(pipe, *sh)
	if space == nil {
		return nil, nil, fmt.Errorf("shot %s has no SceneSpace", sh.ShotID)
	}
	var cams, targets []string
	for _, a := range space.Anchors {
		switch {
		case strings.HasPrefix(a.AnchorID, "cam_"):
			cams = append(cams, a.AnchorID)
		case strings.HasPrefix(a.AnchorID, "target_"), strings.HasPrefix(a.AnchorID, "mark_"):
			targets = append(targets, a.AnchorID)
		}
	}
	if len(cams) == 0 {
		return nil, nil, fmt.Errorf("space %s has no camera anchor", space.SpaceID)
	}
	intent := *sh.SpatialIntent
	before = intent
	validStation := func(id string) bool { return id != "" && anchorByID(space, id) != nil }
	if !validStation(intent.CameraStationID) {
		intent.CameraStationID = cams[0]
	}
	if intent.CameraEndStationID != "" && !validStation(intent.CameraEndStationID) {
		intent.CameraEndStationID = intent.CameraStationID
	}
	if !validStation(intent.CameraTargetID) && len(targets) > 0 {
		intent.CameraTargetID = targets[0]
	}
	lenses := []float64{intent.LensMM, 35, 28, 24, 20, 16, 14}
	stations := append([]string{intent.CameraStationID}, cams...)
	for _, station := range stations {
		for _, lens := range lenses {
			if lens <= 0 {
				continue
			}
			trial := intent
			trial.CameraStationID = station
			trial.LensMM = lens
			probe := *sh
			probe.SpatialIntent = &trial
			if CompileShotSpatial(pipe, &probe) == nil {
				sh.SpatialIntent = &trial
				_ = CompileShotSpatial(pipe, sh)
				return before, trial, nil
			}
		}
	}
	return nil, nil, fmt.Errorf("shot %s: no station/lens combination frames all cast heads", sh.ShotID)
}
