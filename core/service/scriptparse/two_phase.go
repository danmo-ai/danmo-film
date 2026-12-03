package scriptparse

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/domain/jsonout"
	"github.com/danmo-ai/danmo-film/core/port"
)

// The v3 pipeline deliberately has no legacy R0-R7 aliases or migration path.
const (
	StageSource          = "source"
	StageStoryGlobal     = "story_global"
	StageStoryScenes     = "story_scenes"
	StageStoryReview     = "story_review"
	StageStoryRepair     = "story_repair"
	StageDirectionScenes = "direction_scenes"
	StageDirectionReview = "direction_review"
	StageDirectionRepair = "direction_repair"
)

type GlobalBeat struct {
	BeatID   string   `json:"beat_id"`
	SceneID  string   `json:"scene_id"`
	Event    string   `json:"event"`
	CauseIDs []string `json:"cause_ids,omitempty"`
}

type StoryReview struct {
	ArtifactID   string       `json:"artifact_id"`
	VersionID    string       `json:"version_id"`
	Issues       []AuditIssue `json:"issues,omitempty"`
	Reviewed     bool         `json:"reviewed"`
	ReviewStatus string       `json:"review_status,omitempty"`
}

type storyRunFunc func(string, string, func(context.Context) (int, error)) error

func requireCurrentPipeline(pipe *ScriptPipeline) error {
	if pipe == nil || pipe.SchemaVersion != PipelineSchemaVersion {
		return fmt.Errorf("unsupported script pipeline schema; old data is not compatible, parse the script again")
	}
	ensurePipelineMaps(pipe)
	return nil
}

// ensurePipelineMaps restores map containers after restoring a persisted
// pipeline; an omitted JSON field decodes to nil and would panic on write.
func ensurePipelineMaps(pipe *ScriptPipeline) {
	if pipe == nil {
		return
	}
	if pipe.SceneArtifacts == nil {
		pipe.SceneArtifacts = map[string]*SceneArtifact{}
	}
}

func RunStoryPhase(ctx context.Context, llm port.LLMProvider, opts ProcessOpts, on StageProgressFn) (*ScriptPipeline, error) {
	pipe, err := runStoryGeneration(ctx, llm, opts, on)
	if err != nil {
		return pipe, err
	}
	pipe.Workflow = WorkflowState{Stage: StageGate1, Status: "awaiting_review", AwaitingReview: "facts"}
	LintPipeline(pipe)
	if err := persistStoryGate(pipe, opts.Artifacts); err != nil {
		return pipe, err
	}
	emitCheckpoint(on, pipe, StageGate1, 50)
	return pipe, nil
}

func runStoryGeneration(ctx context.Context, llm port.LLMProvider, opts ProcessOpts, on StageProgressFn) (*ScriptPipeline, error) {
	pipe, err := prepareNewPipeline(opts)
	if err != nil {
		return nil, err
	}
	if err := persistNewSource(pipe, opts.Artifacts); err != nil {
		return nil, err
	}
	calls := 0
	run := newStoryRunner(ctx, pipe, &opts, &calls, on)
	fail := func(stage string, err error) (*ScriptPipeline, error) {
		pipe.Workflow.Stage, pipe.Workflow.Status, pipe.Workflow.Error = stage, "failed", err.Error()
		pipe.LLMCalls = calls
		return pipe, err
	}
	if pipe.StoryMap == nil {
		if err := run(StageStoryGlobal, "", func(runCtx context.Context) (int, error) {
			return RunGlobalSkeleton(runCtx, llm, opts.Model, pipe, opts.ExistingRoster, on)
		}); err != nil {
			return fail(StageStoryGlobal, err)
		}
		if opts.StopAt == StageStoryGlobal && opts.RerunStage == "" {
			pipe.LLMCalls = calls
			return pipe, nil
		}
	}
	bundleForPipe(pipe, "story")
	for _, batch := range bundleBatches(pipe, selectPipelineScenes(pipe, opts.OnlySceneIDs), "story") {
		pending := make([]SceneIndexEntry, 0, len(batch))
		for _, scene := range batch {
			art := pipe.SceneArtifacts[scene.SceneID]
			if art == nil || art.Breakdown == nil || art.Analysis == nil {
				pending = append(pending, scene)
			}
		}
		if len(pending) == 0 {
			continue
		}
		recordBundle(pipe, "story", pending, storyBundleTokenBudget)
		if err := run(StageStoryScenes, strings.Join(sceneIDs(pending), ","), func(runCtx context.Context) (int, error) {
			return RunSceneSkeletonBundle(runCtx, llm, opts.Model, pipe, pending, on)
		}); err != nil {
			return fail(StageStoryScenes, err)
		}
	}
	if err := run(StageStoryReview, "", func(runCtx context.Context) (int, error) {
		return RunStoryAudit(runCtx, llm, opts.Model, pipe, on)
	}); err != nil {
		return fail(StageStoryReview, err)
	}
	pipe.LLMCalls = calls
	return pipe, nil
}

// RunBlueprintPhase generates and independently reviews both the story and
// direction bundles before exposing one approval checkpoint. It never confirms
// an unreviewed global story, and a repair round always ends with revalidation.
func RunBlueprintPhase(ctx context.Context, llm port.LLMProvider, opts ProcessOpts, on StageProgressFn) (*ScriptPipeline, error) {
	pipe, err := runStoryGeneration(ctx, llm, opts, on)
	if err != nil {
		return pipe, err
	}
	if err := repairAndRevalidate(ctx, llm, pipe, &opts, "story", on); err != nil {
		return pipe, err
	}
	// The independent story review is an internal baseline for direction, not
	// a separate human Gate 1. One later blueprint decision locks both layers.
	if pipe.StoryMap == nil || pipe.StoryReview == nil || !pipe.StoryReview.Reviewed {
		return pipe, fmt.Errorf("independently reviewed story required before direction")
	}
	storyHash, err := storyLockHash(pipe)
	if err != nil {
		return pipe, fmt.Errorf("establish reviewed story baseline: %w", err)
	}
	pipe.StoryLockHash = storyHash
	if err := runDirectionGeneration(ctx, llm, pipe, opts, on); err != nil {
		return pipe, err
	}
	if err := repairAndRevalidate(ctx, llm, pipe, &opts, "direction", on); err != nil {
		return pipe, err
	}
	pipe.Workflow.Stage, pipe.Workflow.Status, pipe.Workflow.AwaitingReview = StageGate2, "awaiting_review", "blueprint"
	pipe.Workflow.FactsApproved, pipe.Workflow.ShotsApproved = false, false
	pipe.Workflow.Error = ""
	LintPipeline(pipe)
	recordLocalStage(pipe, StageGate2, "awaiting_review")
	if err := persistLocalStage(pipe, opts.Artifacts, StageGate2, map[string]any{"decision": "awaiting_blueprint_review"}); err != nil {
		return pipe, err
	}
	emitCheckpoint(on, pipe, StageGate2, 100)
	return pipe, nil
}

func RunDirectionPhase(ctx context.Context, llm port.LLMProvider, opts ProcessOpts, on StageProgressFn) (*ScriptPipeline, error) {
	pipe := opts.Existing
	if err := requireCurrentPipeline(pipe); err != nil {
		return nil, err
	}
	if !pipe.Workflow.FactsApproved || pipe.StoryLockHash == "" {
		return nil, fmt.Errorf("story gate must be approved before direction")
	}
	if err := runDirectionGeneration(ctx, llm, pipe, opts, on); err != nil {
		return pipe, err
	}
	pipe.Workflow.Stage, pipe.Workflow.Status, pipe.Workflow.AwaitingReview = StageGate2, "awaiting_review", "shots"
	pipe.Workflow.ShotsApproved = false
	pipe.Workflow.Error = ""
	LintPipeline(pipe)
	recordLocalStage(pipe, StageGate2, "awaiting_review")
	if err := persistLocalStage(pipe, opts.Artifacts, StageGate2, map[string]any{"decision": "awaiting_review"}); err != nil {
		return pipe, err
	}
	emitCheckpoint(on, pipe, StageGate2, 100)
	return pipe, nil
}

func runDirectionGeneration(ctx context.Context, llm port.LLMProvider, pipe *ScriptPipeline, opts ProcessOpts, on StageProgressFn) error {
	calls := pipe.LLMCalls
	run := newStoryRunner(ctx, pipe, &opts, &calls, on)
	if opts.RerunStage != StageDirectionReview {
		bundleForPipe(pipe, "direction")
		for _, batch := range bundleBatches(pipe, selectPipelineScenes(pipe, opts.OnlySceneIDs), "direction") {
			if opts.RerunStage != StageDirectionReview {
				recordBundle(pipe, "direction", batch, directionBundleTokenBudget)
			}
			if err := run(StageDirectionScenes, strings.Join(sceneIDs(batch), ","), func(runCtx context.Context) (int, error) {
				return RunSceneDirectionBundle(runCtx, llm, opts.Model, pipe, batch, opts, on)
			}); err != nil {
				pipe.Workflow.Stage, pipe.Workflow.Status, pipe.Workflow.Error = StageDirectionScenes, "failed", err.Error()
				pipe.LLMCalls = calls
				return err
			}
		}
	}
	if directionNeedsReview(pipe, opts) || opts.RerunStage == StageDirectionReview || pipe.AuditReport == nil {
		if err := run(StageDirectionReview, "", func(runCtx context.Context) (int, error) {
			return RunDirectionAudit(runCtx, llm, opts.Model, pipe, on)
		}); err != nil {
			pipe.Workflow.Stage, pipe.Workflow.Status, pipe.Workflow.Error = StageDirectionReview, "failed", err.Error()
			pipe.LLMCalls = calls
			return err
		}
	}
	pipe.LLMCalls = calls
	return nil
}

// RunProcess is the sole v3 entry point. Existing snapshots are accepted only
// for continuing the same schema/version, never for legacy schema migration.
func RunProcess(ctx context.Context, llm port.LLMProvider, opts ProcessOpts, on StageProgressFn) (*ScriptPipeline, error) {
	ctx = WithRunInstruction(ctx, opts.Instruction)
	if opts.Existing != nil {
		if err := requireCurrentPipeline(opts.Existing); err != nil {
			return nil, err
		}
		if opts.Artifacts != nil {
			loader, ok := opts.Artifacts.(interface {
				LoadLatestPipeline(string, string) (*ScriptPipeline, error)
			})
			if !ok {
				return nil, fmt.Errorf("authoritative artifact loader required")
			}
			persisted, err := loader.LoadLatestPipeline(opts.Existing.ScriptID, opts.Existing.VersionID)
			if err != nil {
				return nil, fmt.Errorf("restore authoritative pipeline: %w", err)
			}
			if err := requireCurrentPipeline(persisted); err != nil {
				return nil, err
			}
			opts.Existing = persisted
		}
	}
	if opts.RerunStage != "" {
		return rerunCurrentStage(ctx, llm, opts, on)
	}
	if opts.UntilShots || opts.StopAt == StageGate2 {
		pipe, err := RunDirectionPhase(ctx, llm, opts, on)
		if err != nil {
			return pipe, err
		}
		// A direction-only revision still ends as one revalidated blueprint;
		// it cannot recreate a separate mandatory Gate 1 approval.
		if err := repairAndRevalidate(ctx, llm, pipe, &opts, "direction", on); err != nil {
			return pipe, err
		}
		pipe.Workflow.AwaitingReview = "blueprint"
		if err := persistLocalStage(pipe, opts.Artifacts, StageGate2, map[string]any{"decision": "awaiting_blueprint_review"}); err != nil {
			return pipe, err
		}
		return pipe, nil
	}
	pipe, err := RunStoryPhase(ctx, llm, opts, on)
	if err != nil {
		return pipe, err
	}
	if err := repairAndRevalidate(ctx, llm, pipe, &opts, "story", on); err != nil {
		return pipe, err
	}
	return pipe, nil
}

func prepareNewPipeline(opts ProcessOpts) (*ScriptPipeline, error) {
	if opts.Existing != nil {
		if err := requireCurrentPipeline(opts.Existing); err != nil {
			return nil, err
		}
		// Resume/rerun: the saved pipeline owns the source. Only compare when the
		// caller actually supplied text, so an empty body cannot fake a change.
		if text := strings.TrimSpace(opts.ScriptText); text != "" && opts.Existing.SourceDocument != nil && opts.Existing.SourceDocument.Text != text {
			return nil, fmt.Errorf("source changed; create a new script parse instead of resuming this version")
		}
		return opts.Existing, nil
	}
	pipe, err := Preprocess(opts.ScriptText, opts.Title)
	if err != nil {
		return nil, err
	}
	pipe.Locale = NormalizeLocale(opts.Locale)
	pipe.ContinuityBridge = opts.ContinuityBridge
	return pipe, nil
}

func persistNewSource(pipe *ScriptPipeline, store ArtifactStore) error {
	if store == nil || pipe.SourcePath != "" {
		return nil
	}
	path, err := store.PersistSource(pipe)
	if err != nil {
		return err
	}
	pipe.SourcePath, pipe.ArtifactRoot = path, pipe.ScriptID+"/"+pipe.VersionID
	recordLocalStage(pipe, StageSource, "completed")
	manifest, err := store.PersistRun(pipe, StageSource, map[string]any{"source": pipe.SourceDocument}, map[string]any{"scene_index": pipe.SceneIndex})
	if err != nil {
		return err
	}
	pipe.ArtifactRuns = append(pipe.ArtifactRuns, *manifest)
	return nil
}

func newStoryRunner(ctx context.Context, pipe *ScriptPipeline, opts *ProcessOpts, calls *int, on StageProgressFn) storyRunFunc {
	return func(stage, sceneID string, fn func(context.Context) (int, error)) error {
		scoped := *opts
		if sceneID != "" {
			scoped.OnlySceneIDs = []string{sceneID}
		}
		scoped.RerunStage = stage
		scoped.StageRunID = fmt.Sprintf("%s_%d", stage, time.Now().UnixNano())
		if sceneID != "" {
			scoped.StageRunID = fmt.Sprintf("%s_%s_%d", stage, sceneID, time.Now().UnixNano())
		}
		runCtx := ctx
		var persistCallErr error
		if opts.Artifacts != nil {
			store, err := RequireStageArtifactCallStore(opts.Artifacts)
			if err != nil {
				return err
			}
			runCtx = WithStageArtifactRecorder(ctx, func(call StageArtifactCall) {
				if persistCallErr == nil {
					_, persistCallErr = store.PersistStageCall(pipe, stage, scoped.StageRunID, call)
				}
			})
		}
		n, runErr := trackStageRun(pipe, stage, scoped, func() (int, error) { return fn(runCtx) })
		*calls += n
		if persistCallErr != nil {
			return persistCallErr
		}
		if opts.Artifacts != nil {
			manifest, err := opts.Artifacts.PersistRun(pipe, stage, storyStageInput(pipe, scoped, sceneID), storyStageOutput(pipe, stage, sceneID))
			if err != nil {
				return err
			}
			pipe.ArtifactRuns = append(pipe.ArtifactRuns, *manifest)
		}
		if runErr != nil {
			return runErr
		}
		emitCheckpoint(on, pipe, stage, storyProgress(pipe, stage))
		return nil
	}
}

func storyStageInput(pipe *ScriptPipeline, opts ProcessOpts, sceneID string) map[string]any {
	return map[string]any{"stage": opts.RerunStage, "scene_id": sceneID, "model": opts.Model,
		"story_map": pipe.StoryMap, "entity_registry": pipe.EntityRegistry, "story_lock_hash": pipe.StoryLockHash,
		"instruction": opts.Instruction, "target_duration_sec": opts.TargetDurationSec,
		"segment_duration_sec": opts.SegmentDurationSec, "max_clip_sec": opts.MaxClipSec}
}
func storyStageOutput(pipe *ScriptPipeline, stage, sceneID string) any {
	switch stage {
	case StageStoryGlobal:
		return map[string]any{"story_map": pipe.StoryMap, "global_beats": pipe.GlobalBeats, "entity_registry": pipe.EntityRegistry}
	case StageStoryScenes:
		return pipe.SceneArtifacts[sceneID]
	case StageStoryReview:
		return pipe.StoryReview
	case StageDirectionScenes:
		return map[string]any{"shots": shotsForScene(pipe.ShotList, sceneID), "generation_packages": packagesForScene(pipe.GenPackages, sceneID), "visual_designs": pipe.VisualDesigns}
	case StageDirectionReview:
		return pipe.AuditReport
	default:
		return pipe.Workflow
	}
}
func storyProgress(pipe *ScriptPipeline, stage string) int {
	if stage == StageStoryGlobal {
		return 10
	}
	if stage == StageStoryScenes {
		return 15 + 25*storySceneCompletion(pipe)/max(len(pipe.SceneIndex), 1)
	}
	if stage == StageStoryReview || stage == StageGate1 {
		return 50
	}
	return 90
}
func storySceneCompletion(pipe *ScriptPipeline) int {
	n := 0
	for _, sc := range pipe.SceneIndex {
		if a := pipe.SceneArtifacts[sc.SceneID]; a != nil && a.Analysis != nil {
			n++
		}
	}
	return n
}

func sceneIDs(scenes []SceneIndexEntry) []string {
	ids := make([]string, 0, len(scenes))
	for _, scene := range scenes {
		ids = append(ids, scene.SceneID)
	}
	return ids
}

func selectPipelineScenes(pipe *ScriptPipeline, only []string) []SceneIndexEntry {
	if len(only) == 0 {
		return pipe.SceneIndex
	}
	wanted := map[string]bool{}
	for _, id := range only {
		wanted[id] = true
	}
	var out []SceneIndexEntry
	for _, sc := range pipe.SceneIndex {
		if wanted[sc.SceneID] {
			out = append(out, sc)
		}
	}
	return out
}
func shotsForScene(shots []ShotListItem, sceneID string) []ShotListItem {
	var out []ShotListItem
	for _, sh := range shots {
		if sh.SceneID == sceneID {
			out = append(out, sh)
		}
	}
	return out
}
func packagesForScene(packs []GenerationPackage, sceneID string) []GenerationPackage {
	var out []GenerationPackage
	for _, p := range packs {
		if p.SceneID == sceneID {
			out = append(out, p)
		}
	}
	return out
}

func persistStoryGate(pipe *ScriptPipeline, store ArtifactStore) error {
	recordLocalStage(pipe, StageGate1, "awaiting_review")
	if store == nil {
		return nil
	}
	manifest, err := store.PersistRun(pipe, StageGate1, map[string]any{"action": "review"}, PipelineReviewSnapshot(pipe))
	if err != nil {
		return err
	}
	pipe.ArtifactRuns = append(pipe.ArtifactRuns, *manifest)
	return nil
}

// storyLockHash binds the reviewed story snapshot without claiming human approval.
// The single ProductionBlueprint confirmation is the only authoritative story lock.
func storyLockHash(pipe *ScriptPipeline) (string, error) {
	value := struct {
		Story    *StoryMap        `json:"story"`
		Registry *EntityRegistry  `json:"entity_registry"`
		Global   []GlobalBeat     `json:"global_beats"`
		Scenes   []*SceneArtifact `json:"scenes"`
	}{
		pipe.StoryMap, pipe.EntityRegistry, pipe.GlobalBeats, storyCanonScenes(pipe),
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	// Review statuses are workflow state, not story canon: approving Gate 1
	// must not change the hash that Gate 1 approval itself binds.
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return "", err
	}
	stripReviewStatusV4(generic)
	stripStoryCanonMetaV4(generic)
	canon, err := json.Marshal(generic)
	if err != nil {
		return "", err
	}
	return hashText(string(canon)), nil
}

// storyCanonScenes orders carried scene artifacts by their source content hash
// so the story lock hash is independent of scene ordinals (S001 → S002 moves).
func storyCanonScenes(pipe *ScriptPipeline) []*SceneArtifact {
	type keyed struct {
		hash string
		art  *SceneArtifact
	}
	rows := make([]keyed, 0, len(pipe.SceneArtifacts))
	for id, art := range pipe.SceneArtifacts {
		if art == nil {
			continue
		}
		hash := id
		for _, sc := range pipe.SceneIndex {
			if sc.SceneID == id {
				hash = sc.SourceHash
				break
			}
		}
		rows = append(rows, keyed{hash: hash, art: art})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].hash != rows[j].hash {
			return rows[i].hash < rows[j].hash
		}
		return rows[i].art.SceneID < rows[j].art.SceneID
	})
	out := make([]*SceneArtifact, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.art)
	}
	return out
}

// stripStoryCanonMetaV4 removes positional/version metadata from story canon:
// scene ordinals, source line evidence positions and version labels describe
// where a fact sits in one document cut, not the fact itself.
func stripStoryCanonMetaV4(v any) {
	switch t := v.(type) {
	case map[string]any:
		for _, key := range []string{
			"scene_id", "artifact_id", "artifact_version", "version_id",
			"source_start_line", "source_end_line", "occurrence_id",
			"beat_id", "heading", "scene_ids",
			// Human-bound master assets are production decisions (asset_binding
			// aggregates), not story canon: binding a reference must never
			// re-open Gate 1 or invalidate carried story facts.
			"reference_asset_id",
		} {
			delete(t, key)
		}
		// Occurrence ID lists are scene-scoped ordinal labels (S001_A01): a pure
		// reorder renumbers them, but the referenced facts are unchanged.
		if ids, ok := t["occurrence_ids"].([]any); ok {
			for i, id := range ids {
				if s, ok := id.(string); ok {
					ids[i] = sceneOrdinalLabel.ReplaceAllString(s, "")
				}
			}
		}
		for _, child := range t {
			stripStoryCanonMetaV4(child)
		}
	case []any:
		for _, child := range t {
			stripStoryCanonMetaV4(child)
		}
	}
}

func stripReviewStatusV4(v any) {
	switch t := v.(type) {
	case map[string]any:
		delete(t, "review_status")
		for _, child := range t {
			stripReviewStatusV4(child)
		}
	case []any:
		for _, child := range t {
			stripReviewStatusV4(child)
		}
	}
}

func rerunCurrentStage(ctx context.Context, llm port.LLMProvider, opts ProcessOpts, on StageProgressFn) (*ScriptPipeline, error) {
	if opts.Existing == nil {
		return nil, fmt.Errorf("saved pipeline required for rerun")
	}
	switch opts.RerunStage {
	case StageStoryGlobal, StageStoryScenes, StageStoryReview:
		pipe := opts.Existing
		pipe.Workflow.FactsApproved, pipe.Workflow.ShotsApproved, pipe.StoryLockHash = false, false, ""
		pipe.ShotList, pipe.GenPackages, pipe.AuditReport = nil, nil, nil
		if opts.RerunStage == StageStoryGlobal {
			pipe.StoryMap, pipe.EntityRegistry, pipe.SceneArtifacts = nil, nil, map[string]*SceneArtifact{}
		}
		if opts.RerunStage != StageStoryReview {
			for _, sc := range selectPipelineScenes(pipe, opts.OnlySceneIDs) {
				delete(pipe.SceneArtifacts, sc.SceneID)
			}
		}
		return RunStoryPhase(ctx, llm, opts, on)
	case StageDirectionScenes, StageDirectionReview:
		pipe := opts.Existing
		if opts.RerunStage == StageDirectionScenes {
			for _, sc := range selectPipelineScenes(pipe, opts.OnlySceneIDs) {
				removeSceneDirection(pipe, sc.SceneID)
			}
		}
		pipe.Workflow.ShotsApproved, pipe.AuditReport = false, nil
		return RunDirectionPhase(ctx, llm, opts, on)
	default:
		return nil, fmt.Errorf("unknown v3 stage %q; old R0-R7 stages are not supported", opts.RerunStage)
	}
}

func removeSceneDirection(pipe *ScriptPipeline, sceneID string) {
	shots := pipe.ShotList[:0]
	removed := map[string]bool{}
	for _, sh := range pipe.ShotList {
		if sh.SceneID == sceneID {
			removed[sh.ShotID] = true
		} else {
			shots = append(shots, sh)
		}
	}
	pipe.ShotList = shots
	packs := pipe.GenPackages[:0]
	for _, pack := range pipe.GenPackages {
		if !removed[pack.ShotID] {
			packs = append(packs, pack)
		}
	}
	pipe.GenPackages = packs
}

func directionNeedsReview(pipe *ScriptPipeline, opts ProcessOpts) bool {
	if strings.Contains(strings.ToLower(opts.Instruction), "审校") || strings.Contains(strings.ToLower(opts.Instruction), "review") {
		return true
	}
	for _, art := range pipe.SceneArtifacts {
		if art.Analysis != nil && art.Analysis.Confidence != "" && art.Analysis.Confidence != "high" {
			return true
		}
	}
	for _, sh := range pipe.ShotList {
		if len(sh.DialogueLines) > 1 || sh.DurationSec <= 0 {
			return true
		}
		for _, p := range sh.PerformancePlans {
			for _, beat := range p.ActionBeats {
				if beat.EndSec > sh.DurationSec {
					return true
				}
			}
		}
	}
	return false
}

func auditIssues(data map[string]any, prefix string) []AuditIssue {
	var out []AuditIssue
	for i, row := range asMaps(data["issues"]) {
		out = append(out, AuditIssue{IssueID: fmt.Sprintf("%s_%03d", prefix, i+1), Severity: firstNonEmpty(asString(row["severity"]), "major"),
			Action: firstNonEmpty(asString(row["action"]), ActionFixValue), ArtifactID: asString(row["artifact_id"]), FieldPath: asString(row["field_path"]),
			Problem: asString(row["problem"]), EvidenceQuote: asString(row["evidence_quote"]), RepairInstruction: asString(row["repair_instruction"]), Status: "open"})
	}
	return out
}

func invokeJSON(ctx context.Context, llm port.LLMProvider, model, system, user, pass string, maxTokens int, validate func(map[string]any) error) (map[string]any, int, error) {
	var result map[string]any
	response, calls, err := invokeWithReview(ctx, llm, model, system, user, maxTokens, func(text string) (bool, string) {
		value, err := jsonout.ExtractObject(text)
		if err != nil {
			return false, err.Error()
		}
		value = jsonout.UnwrapObject(value)
		if validate != nil {
			if err := validate(value); err != nil {
				return false, err.Error()
			}
		}
		result = value
		return true, ""
	}, nil, pass)
	if err != nil {
		return nil, calls, err
	}
	if result == nil {
		result, err = jsonout.ExtractObject(response)
		if err == nil {
			result = jsonout.UnwrapObject(result)
		}
	}
	return result, calls, err
}
