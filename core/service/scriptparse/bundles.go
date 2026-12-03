package scriptparse

// Bundle records are product-facing generation artifacts. A batch contains
// complete scenes only; no JSON or scene is split to satisfy a token budget.

import (
	"context"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

type BundleBatch struct {
	BatchID      string            `json:"batch_id"`
	SceneIDs     []string          `json:"scene_ids"`
	TokenBudget  int               `json:"token_budget"`
	Status       ArtifactLifecycle `json:"status"`
	Reviewed     bool              `json:"reviewed"`
	RepairRound  int               `json:"repair_round"`
	Revalidated  bool              `json:"revalidated"`
	ReviewedHash string            `json:"reviewed_hash,omitempty"`
	Patches      []RepairPatch     `json:"patches,omitempty"`
}

type BundleRecord struct {
	ArtifactID  string        `json:"artifact_id"`
	VersionID   string        `json:"version_id"`
	Kind        string        `json:"kind"` // episode_story | scene_direction
	Batches     []BundleBatch `json:"batches"`
	Reviewed    bool          `json:"reviewed"`
	Revalidated bool          `json:"revalidated"`
}

const (
	storyBundleTokenBudget     = 24000
	directionBundleTokenBudget = 28000
	storyBundleSoftLimit       = 14000
	directionBundleSoftLimit   = 18000
)

// bundleBatches uses a conservative source-weight estimate to decide whether
// complete scenes can share an LLM call. The selected output cap is reported
// in the batch artifact and never changes a scene boundary.
func bundleBatches(pipe *ScriptPipeline, scenes []SceneIndexEntry, kind string) [][]SceneIndexEntry {
	soft, hard := storyBundleSoftLimit, storyBundleTokenBudget
	if kind == "direction" {
		soft, hard = directionBundleSoftLimit, directionBundleTokenBudget
	}
	weight := func(scene SceneIndexEntry) int {
		if pipe.SourceDocument == nil {
			return soft / 2
		}
		n := 0
		for i := scene.SourceStartLine; i <= scene.SourceEndLine && i <= len(pipe.SourceDocument.Lines); i++ {
			if i > 0 {
				n += len([]rune(pipe.SourceDocument.Lines[i-1]))
			}
		}
		// Chinese prose often needs a comparable number of output tokens; leave
		// room for occurrence IDs, evidence, direction and structured wrappers.
		return n*4 + 1800
	}
	var batches [][]SceneIndexEntry
	var current []SceneIndexEntry
	used := 0
	for _, scene := range scenes {
		w := weight(scene)
		if len(current) > 0 && (used+w > soft || len(current)*w > hard/2) {
			batches = append(batches, current)
			current, used = nil, 0
		}
		current = append(current, scene)
		used += w
	}
	if len(current) > 0 {
		batches = append(batches, current)
	}
	return batches
}

func RunSceneSkeletonBundle(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, scenes []SceneIndexEntry, on StageProgressFn) (int, error) {
	if len(scenes) == 0 {
		return 0, nil
	}
	if len(scenes) == 1 {
		return RunSceneSkeleton(ctx, llm, model, pipe, scenes[0], on)
	}
	rows := make([]map[string]any, 0, len(scenes))
	for _, scene := range scenes {
		rows = append(rows, map[string]any{"scene": scene, "numbered_text": numberedSlice(pipe.SourceDocument.Lines, scene.SourceStartLine, scene.SourceEndLine), "continuity_state": formatCurrentSceneState(pipe, scene.SceneID)})
	}
	prompt := fmt.Sprintf("Global skeleton:\n%s\nReturn one complete scene skeleton per scene, in scene order. Never combine scenes or invent an occurrence.\n%s%s", mustJSON(map[string]any{"story": pipe.StoryMap, "global_beats": pipe.GlobalBeats, "registry": pipe.EntityRegistry}), mustJSON(rows), localeBlock(pipe.Locale))
	data, calls, err := invokeJSON(ctx, llm, model, "You are the episode story editor. Return JSON {\"scenes\":[SceneSkeletonDTO,...]} with exactly one row per supplied scene, in input order. Preserve each scene_id's source and entity IDs. Each row follows this contract: "+sceneSkeletonShape+"\n"+entitySemanticOwnershipContract, appendRunInstruction(ctx, prompt), StageStoryScenes, storyBundleTokenBudget, func(data map[string]any) error {
		if len(asMaps(data["scenes"])) != len(scenes) {
			return fmt.Errorf("scene bundle must contain exactly %d complete scenes", len(scenes))
		}
		return nil
	})
	if err != nil {
		return calls, err
	}
	for i, row := range asMaps(data["scenes"]) {
		if row == nil {
			return calls, fmt.Errorf("scene bundle row %d is empty", i)
		}
		var draft SceneSkeletonDTO
		if err := decodeDTO(row, &draft); err != nil {
			return calls, err
		}
		n, err := applySceneSkeletonDraft(pipe, scenes[i], &draft, row)
		calls += n
		if err != nil {
			return calls, err
		}
	}
	return calls, nil
}

func RunSceneDirectionBundle(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, scenes []SceneIndexEntry, opts ProcessOpts, on StageProgressFn) (int, error) {
	if len(scenes) == 1 {
		return RunSceneDirection(ctx, llm, model, pipe, scenes[0], opts, on)
	}
	rows := make([]map[string]any, 0, len(scenes))
	for _, scene := range scenes {
		rows = append(rows, map[string]any{"scene_id": scene.SceneID, "facts": pipe.SceneArtifacts[scene.SceneID], "source": numberedSlice(pipe.SourceDocument.Lines, scene.SourceStartLine, scene.SourceEndLine)})
	}
	prompt := fmt.Sprintf("Locked episode story and registry:\n%s\nComplete scenes:\n%s\nDuration target %.1fs; preferred shot %.1fs; max %.1fs. Allocate timing across scenes. Cover every beat, preserve order and continuity.%s", mustJSON(map[string]any{"story": pipe.StoryMap, "global_beats": pipe.GlobalBeats, "registry": pipe.EntityRegistry}), mustJSON(rows), durationOr(opts.TargetDurationSec, 60), durationOr(opts.SegmentDurationSec, 8), durationOr(opts.MaxClipSec, 15), localeBlock(pipe.Locale))
	data, calls, err := invokeJSON(ctx, llm, model, "You are the episode director. Return JSON {\"scenes\":[SceneDirectionDTO,...]} with exactly one complete row per scene in input order. Each row contains shot_designs, shot_execution and generation_packages; provide model-neutral execution, never provider parameters. Scene row contract: "+sceneDirectionShape+"\nStory facts, dialogue occurrences and IDs are immutable. Preview text is not an asset binding.", appendRunInstruction(ctx, prompt), StageDirectionScenes, directionBundleTokenBudget, func(data map[string]any) error {
		if len(asMaps(data["scenes"])) != len(scenes) {
			return fmt.Errorf("direction bundle must contain exactly %d complete scenes", len(scenes))
		}
		return nil
	})
	if err != nil {
		return calls, err
	}
	for i, row := range asMaps(data["scenes"]) {
		var draft SceneDirectionDTO
		if err := decodeDTO(row, &draft); err != nil {
			return calls, err
		}
		shots, packs, err := ApplySceneDirection(pipe, scenes[i].SceneID, draft, opts)
		if err != nil {
			return calls, err
		}
		removeSceneDirection(pipe, scenes[i].SceneID)
		pipe.ShotList = mergeShotListsBySceneOrder(pipe.SceneIndex, pipe.ShotList, shots)
		pipe.GenPackages = mergeGenPackagesByShotOrder(pipe.ShotList, pipe.GenPackages, packs)
		for _, design := range draft.VisualDesigns {
			design.ArtifactVersion = pipe.VersionID
			pipe.VisualDesigns = append(pipe.VisualDesigns, design)
		}
	}
	return calls, nil
}

func bundleForPipe(pipe *ScriptPipeline, kind string) *BundleRecord {
	for _, record := range pipe.BundleRecords {
		if record.Kind == kind && record.VersionID == pipe.VersionID {
			return record
		}
	}
	record := &BundleRecord{ArtifactID: strings.ToUpper(kind) + "_" + pipe.VersionID, VersionID: pipe.VersionID, Kind: kind}
	pipe.BundleRecords = append(pipe.BundleRecords, record)
	return record
}

func recordBundle(pipe *ScriptPipeline, kind string, scenes []SceneIndexEntry, budget int) {
	record := bundleForPipe(pipe, kind)
	ids := make([]string, 0, len(scenes))
	for _, scene := range scenes {
		ids = append(ids, scene.SceneID)
	}
	record.Batches = append(record.Batches, BundleBatch{BatchID: fmt.Sprintf("%s_batch_%02d", kind, len(record.Batches)+1), SceneIDs: ids, TokenBudget: budget, Status: ArtifactReviewing})
}

func finalizeBundle(pipe *ScriptPipeline, kind string, revalidated bool) {
	record := bundleForPipe(pipe, kind)
	reviewKind := "episode_story"
	if kind == "direction" {
		reviewKind = "production_blueprint"
	}
	body, _ := artifactBodyForReview(pipe, reviewKind)
	hash, _ := hashReviewContent(body)
	record.Reviewed, record.Revalidated = true, revalidated
	for i := range record.Batches {
		if record.Batches[i].Status == ArtifactNeedsHuman {
			continue
		}
		record.Batches[i].Status, record.Batches[i].Reviewed = ArtifactReadyForReview, true
		record.Batches[i].Revalidated = revalidated
		record.Batches[i].ReviewedHash = hash
	}
}
