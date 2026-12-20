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

// autoSplitForBlueprint centralizes source-line scene splitting for every entry
// point, including the synchronous workbench process route that does not go
// through a Production Job.
func autoSplitForBlueprint(ctx context.Context, llm port.LLMProvider, pipe *ScriptPipeline, opts *ProcessOpts) error {
	if opts.ReviewOnly || opts.RerunStage != "" || len(opts.SceneHints) > 0 || pipe == nil || pipe.SourceDocument == nil || len(pipe.SceneIndex) != 1 || len(splitScenes(pipe.SourceDocument.Lines)) > 0 {
		return nil
	}
	normalized, err := NormalizeScript(ctx, llm, opts.Model, pipe.SourceDocument.Text, pipe.Title, "", pipe.Locale)
	if err != nil {
		return err
	}
	if normalized.Pipeline == nil {
		return fmt.Errorf("automatic scene split returned no pipeline")
	}
	next := normalized.Pipeline
	next.Locale = firstNonEmpty(next.Locale, pipe.Locale)
	next.TargetDurationSec = pipe.TargetDurationSec
	next.ContinuityBridge = pipe.ContinuityBridge
	next.LLMCalls = pipe.LLMCalls + 1
	next.ParseRunID = pipe.ParseRunID
	*pipe = *next
	opts.ScriptText = pipe.SourceDocument.Text
	return nil
}

func runStoryGeneration(ctx context.Context, llm port.LLMProvider, opts ProcessOpts, on StageProgressFn) (*ScriptPipeline, error) {
	pipe, err := prepareNewPipeline(opts)
	if err != nil {
		return nil, err
	}
	if err := autoSplitForBlueprint(ctx, llm, pipe, &opts); err != nil {
		return pipe, err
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
	selected := selectPipelineScenes(pipe, opts.OnlySceneIDs)
	pending := make([]SceneIndexEntry, 0, len(selected))
	for _, scene := range selected {
		art := pipe.SceneArtifacts[scene.SceneID]
		if art == nil || art.Breakdown == nil || art.Analysis == nil {
			pending = append(pending, scene)
		}
	}
	if len(pending) > 0 || pipe.StoryMap == nil {
		recordBundle(pipe, "story", pending, maxEpisodeOutputTokens)
		if err := run(StageStoryScenes, "", func(runCtx context.Context) (int, error) {
			return RunEpisodeStoryBundle(runCtx, llm, opts.Model, pipe, pending, opts.ExistingRoster, on)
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
	directionRerun := opts.RerunStage == StageDirectionScenes || opts.RerunStage == StageDirectionReview
	var pipe *ScriptPipeline
	if opts.ReviewOnly || directionRerun {
		pipe = opts.Existing
		if err := requireCurrentPipeline(pipe); err != nil {
			return nil, err
		}
		if pipe.StoryMap == nil || pipe.StoryReview == nil || !pipe.StoryReview.Reviewed {
			return nil, fmt.Errorf("independently reviewed story required before direction")
		}
		if opts.ReviewOnly && len(pipe.ShotList) == 0 {
			return nil, fmt.Errorf("review-only direction requires carried shots; run the full blueprint instead")
		}
		if pipe.StoryLockHash == "" {
			hash, err := storyLockHash(pipe)
			if err != nil {
				return pipe, fmt.Errorf("establish reviewed story baseline: %w", err)
			}
			pipe.StoryLockHash = hash
		}
		if opts.ReviewOnly {
			opts.RerunStage = StageDirectionReview
		}
		// The carried story was independently reviewed and its lock hash is
		// unchanged: revalidate its bundle against the current content so the
		// single blueprint approval can bind both layers.
		recordBundle(pipe, "story", pipe.SceneIndex, 0)
		finalizeBundle(pipe, "story", true)
	} else {
		var err error
		pipe, err = runStoryGeneration(ctx, llm, opts, on)
		if err != nil {
			return pipe, err
		}
		if err := repairAndRevalidate(ctx, llm, pipe, &opts, "story", on); err != nil {
			return pipe, err
		}
		// The independent story review is an internal baseline for direction, not
		// a separate human gate. One later blueprint decision locks both layers.
		if pipe.StoryMap == nil || pipe.StoryReview == nil || !pipe.StoryReview.Reviewed {
			return pipe, fmt.Errorf("independently reviewed story required before direction")
		}
		storyHash, err := storyLockHash(pipe)
		if err != nil {
			return pipe, fmt.Errorf("establish reviewed story baseline: %w", err)
		}
		pipe.StoryLockHash = storyHash
	}
	if err := validateEpisodeDurationFeasible(pipe); err != nil {
		pipe.Workflow.Stage, pipe.Workflow.Status, pipe.Workflow.Error = StageStoryReview, "failed", err.Error()
		return pipe, err
	}
	if err := validateSpatialReadiness(pipe); err != nil {
		pipe.Workflow.Stage, pipe.Workflow.Status, pipe.Workflow.Error = StageStoryReview, "failed", err.Error()
		return pipe, err
	}
	if err := runDirectionGeneration(ctx, llm, pipe, opts, on); err != nil {
		return pipe, err
	}
	if err := repairAndRevalidate(ctx, llm, pipe, &opts, "direction", on); err != nil {
		return pipe, err
	}
	pipe.Workflow.Stage, pipe.Workflow.Status, pipe.Workflow.AwaitingReview = StageBlueprint, "awaiting_review", "blueprint"
	pipe.Workflow.FactsApproved, pipe.Workflow.ShotsApproved = false, false
	pipe.Workflow.Error = ""
	LintPipeline(pipe)
	// Bind the direction review to the FINAL normalized content (LintPipeline may
	// recompile spatial), so a later persist/version bump does not invalidate it.
	if pipe.AuditReport != nil {
		pipe.AuditReport.ContentHash = directionReviewContentHash(pipe)
	}
	recordLocalStage(pipe, StageBlueprint, "awaiting_review")
	if err := persistLocalStage(pipe, opts.Artifacts, StageBlueprint, map[string]any{"decision": "awaiting_blueprint_review"}); err != nil {
		return pipe, err
	}
	emitCheckpoint(on, pipe, StageBlueprint, 100)
	return pipe, nil
}

func runDirectionGeneration(ctx context.Context, llm port.LLMProvider, pipe *ScriptPipeline, opts ProcessOpts, on StageProgressFn) error {
	calls := pipe.LLMCalls
	run := newStoryRunner(ctx, pipe, &opts, &calls, on)
	if opts.RerunStage != StageDirectionReview {
		scenes := selectPipelineScenes(pipe, opts.OnlySceneIDs)
		if len(scenes) > 0 {
			batches := [][]SceneIndexEntry{scenes}
			if len(scenes) > 1 {
				if estimate, estimateErr := episodeOutputBudget(pipe, scenes, "direction", false); estimateErr != nil || estimate > 16000 {
					batches = make([][]SceneIndexEntry, 0, len(scenes))
					for _, scene := range scenes {
						batches = append(batches, []SceneIndexEntry{scene})
					}
				}
			}
			var failures []string
			for _, batch := range batches {
				recordBundle(pipe, "direction", batch, maxEpisodeOutputTokens)
				batch := batch
				sceneID := ""
				if len(batch) == 1 {
					sceneID = batch[0].SceneID
				}
				if err := run(StageDirectionScenes, sceneID, func(runCtx context.Context) (int, error) {
					return RunEpisodeDirectionBundle(runCtx, llm, opts.Model, pipe, batch, opts, on)
				}); err != nil {
					failures = append(failures, sceneID+": "+err.Error())
				}
			}
			if len(failures) > 0 {
				err := fmt.Errorf("direction scenes failed: %s", strings.Join(failures, "; "))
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

// RunProcess is the sole workbench entry point: every run converges on one
// revalidated blueprint awaiting a single human confirmation.
func RunProcess(ctx context.Context, llm port.LLMProvider, opts ProcessOpts, on StageProgressFn) (*ScriptPipeline, error) {
	ctx = WithRunInstruction(ctx, opts.Instruction)
	if runID := strings.TrimSpace(opts.RunID); runID != "" {
		ctx = port.WithLLMRunScope(ctx, runID, "")
	}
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
	return RunBlueprintPhase(ctx, llm, opts, on)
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
	pipe.TargetDurationSec = opts.TargetDurationSec
	pipe.ContinuityBridge = opts.ContinuityBridge
	if len(opts.SceneHints) > 0 {
		hints, err := validateSceneHints(pipe, opts.SceneHints)
		if err != nil {
			return nil, fmt.Errorf("scene hints rejected: %w", err)
		}
		if err := applySceneHints(pipe, hints); err != nil {
			return nil, err
		}
	}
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
		// Every call of this stage carries the run and the stage label; nested
		// passes append their own name on top of it.
		runCtx := port.WithLLMRunScope(ctx, scoped.RunID, stage)
		var persistCallErr error
		if opts.Artifacts != nil {
			store, err := RequireStageArtifactCallStore(opts.Artifacts)
			if err != nil {
				return err
			}
			runCtx = WithStageArtifactRecorder(runCtx, func(call StageArtifactCall) {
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
	case StageStoryScenes:
		return map[string]any{"story_map": pipe.StoryMap, "global_beats": pipe.GlobalBeats, "entity_registry": pipe.EntityRegistry, "scenes": pipe.SceneArtifacts}
	case StageStoryReview:
		return pipe.StoryReview
	case StageDirectionScenes:
		return map[string]any{"shots": pipe.ShotList, "generation_packages": pipe.GenPackages, "visual_designs": pipe.VisualDesigns}
	case StageDirectionReview:
		return pipe.AuditReport
	default:
		return pipe.Workflow
	}
}
func storyProgress(pipe *ScriptPipeline, stage string) int {
	if stage == StageStoryScenes {
		return 15 + 25*storySceneCompletion(pipe)/max(len(pipe.SceneIndex), 1)
	}
	if stage == StageStoryReview {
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
	// nil means "every scene" (the default). An explicitly empty selection means
	// "nothing changed, generate nothing" — used by the reparse diff reuse.
	if only == nil {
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
	stripReviewStatus(generic)
	stripStoryCanonMeta(generic)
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

// stripStoryCanonMeta removes positional/version metadata from story canon:
// scene ordinals, source line evidence positions and version labels describe
// where a fact sits in one document cut, not the fact itself.
func stripStoryCanonMeta(v any) {
	switch t := v.(type) {
	case map[string]any:
		for _, key := range []string{
			"scene_id", "artifact_id", "artifact_version", "version_id",
			"source_start_line", "source_end_line", "occurrence_id",
			"beat_id", "heading", "scene_ids",
			// Human-bound master assets and voices are production decisions
			// (asset_binding / voice aggregates), not story canon: binding them
			// must never re-open the blueprint or invalidate carried story facts.
			"reference_asset_id", "voice_id",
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
			stripStoryCanonMeta(child)
		}
	case []any:
		for _, child := range t {
			stripStoryCanonMeta(child)
		}
	}
}

func stripReviewStatus(v any) {
	switch t := v.(type) {
	case map[string]any:
		delete(t, "review_status")
		for _, child := range t {
			stripReviewStatus(child)
		}
	case []any:
		for _, child := range t {
			stripReviewStatus(child)
		}
	}
}

func rerunCurrentStage(ctx context.Context, llm port.LLMProvider, opts ProcessOpts, on StageProgressFn) (*ScriptPipeline, error) {
	if opts.Existing == nil {
		return nil, fmt.Errorf("saved pipeline required for rerun")
	}
	switch opts.RerunStage {
	case StageStoryScenes, StageStoryReview:
		pipe := opts.Existing
		pipe.Workflow.FactsApproved, pipe.Workflow.ShotsApproved, pipe.StoryLockHash = false, false, ""
		pipe.ShotList, pipe.GenPackages, pipe.AuditReport = nil, nil, nil
		if opts.RerunStage != StageStoryReview {
			for _, sc := range selectPipelineScenes(pipe, opts.OnlySceneIDs) {
				delete(pipe.SceneArtifacts, sc.SceneID)
			}
		}
		return RunBlueprintPhase(ctx, llm, opts, on)
	case StageDirectionScenes, StageDirectionReview:
		pipe := opts.Existing
		if opts.RerunStage == StageDirectionScenes {
			for _, sc := range selectPipelineScenes(pipe, opts.OnlySceneIDs) {
				removeSceneDirection(pipe, sc.SceneID)
			}
		}
		pipe.Workflow.ShotsApproved, pipe.AuditReport = false, nil
		return RunBlueprintPhase(ctx, llm, opts, on)
	default:
		return nil, fmt.Errorf("unknown stage %q; old R0-R7 stages are not supported", opts.RerunStage)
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

func normalizeAuditSeverity(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "blocker", "critical", "fatal":
		return "blocker"
	case "major", "high", "error":
		return "major"
	case "medium", "moderate", "warning", "minor", "low", "info":
		return "minor"
	case "":
		return "major"
	default:
		return "major"
	}
}

func auditIssues(data map[string]any, prefix string) []AuditIssue {
	var out []AuditIssue
	for i, row := range asMaps(data["issues"]) {
		out = append(out, AuditIssue{IssueID: fmt.Sprintf("%s_%03d", prefix, i+1), Severity: normalizeAuditSeverity(asString(row["severity"])),
			Action: firstNonEmpty(asString(row["action"]), ActionFixValue), ArtifactID: asString(row["artifact_id"]), FieldPath: asString(row["field_path"]),
			// Models answer with problem/issue/detail/description interchangeably;
			// an empty problem makes the finding unactionable downstream.
			Problem:       firstNonEmpty(asString(row["problem"]), asString(row["issue"]), asString(row["detail"]), asString(row["description"]), asString(row["message"]), asString(row["repair_instruction"])),
			EvidenceQuote: asString(row["evidence_quote"]), RepairInstruction: asString(row["repair_instruction"]), Status: "open"})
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
