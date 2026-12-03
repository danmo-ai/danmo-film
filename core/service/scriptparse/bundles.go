package scriptparse

// Bundle records are product-facing generation artifacts. One episode bundle
// is one LLM call covering complete scenes only; flagship context/output
// budgets make per-scene batching unnecessary. An episode whose estimated
// output exceeds the budget fails loud instead of being split or truncated.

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

// maxEpisodeOutputTokens is the flagship output budget one episode bundle may
// request. Estimation above it fails loud: split the episode, never truncate.
const maxEpisodeOutputTokens = 128000

func episodeSceneWeight(pipe *ScriptPipeline, scene SceneIndexEntry, kind string) int {
	if pipe.SourceDocument == nil {
		return 4000
	}
	n := 0
	for i := scene.SourceStartLine; i <= scene.SourceEndLine && i <= len(pipe.SourceDocument.Lines); i++ {
		if i > 0 {
			n += len([]rune(pipe.SourceDocument.Lines[i-1]))
		}
	}
	if kind == "direction" {
		// Shot designs + execution IR + generation packages expand scene facts.
		return n*6 + 2500
	}
	// Chinese prose needs a comparable number of output tokens; leave room for
	// occurrence IDs, evidence and structured wrappers.
	return n*4 + 1800
}

func episodeOutputBudget(pipe *ScriptPipeline, scenes []SceneIndexEntry, kind string, includeGlobal bool) (int, error) {
	total := 0
	for _, scene := range scenes {
		total += episodeSceneWeight(pipe, scene, kind)
	}
	if includeGlobal {
		total += 6000
	}
	if total > maxEpisodeOutputTokens {
		return 0, fmt.Errorf("episode %s output estimate %d tokens exceeds the %d model output budget; split the episode into smaller parts (no truncation, no automatic batching)", kind, total, maxEpisodeOutputTokens)
	}
	requested := total + total/4
	if requested > maxEpisodeOutputTokens {
		requested = maxEpisodeOutputTokens
	}
	return tokenBudget(requested), nil
}

const episodeStorySystem = `You are the episode story editor. Return JSON {"global": GlobalSkeletonDTO, "scenes": {"<scene_id>": SceneSkeletonDTO, ...}} with exactly one scenes entry per supplied scene, keyed by its deterministic scene_id. Include "global" only when the prompt requests it. Never combine scenes or invent an occurrence.
GlobalSkeletonDTO contract: ` + globalSkeletonShape + `
SceneSkeletonDTO contract: ` + sceneSkeletonShape + `
Preserve verbatim script facts and deterministic scene IDs. Use existing catalog IDs only for unique matches. Missing appearance is unknown, never canon. global_beats must reference deterministic scene IDs. Dialogue occurrences preserve exact script text, speaker ID, evidence lines and quote. Every beat references source lines and occurrence IDs; do not re-segment the source. "evidence" is one object (never a string or array). Emit only these keys; never add wrapper objects or extra fields.
` + entitySemanticOwnershipContract

const episodeDirectionSystem = `You are the episode director. Return JSON {"scenes": {"<scene_id>": SceneDirectionDTO, ...}} with exactly one complete entry per supplied scene, keyed by scene_id, in input order. Each SceneDirectionDTO contains visual_designs, shot_designs, shot_execution and generation_packages (one shot_designs row, one shot_execution row and one generation_packages row per shot, in the same shot order). Provide model-neutral execution, never provider parameters.
SceneDirectionDTO contract: ` + sceneDirectionShape + `
Story facts, dialogue occurrences and entity IDs are immutable. Propose only visual/production choices. Cover every beat by referencing its beat ID in source_beat_ids. Bind cast and locations to exact entity/look IDs in cast_bindings. shot_execution carries performance_plans, a lighting object and an audio object with mode native_audio/post_tts_lipsync_pending/silent. generation_packages carries the static start frame, tail frame, start-to-end motion/camera, sound and negative prompt. Locations are environment-only. Never invent new plot. Preview text is not an asset binding. Emit only these keys; never flatten shot_execution into poses/gaze/micro_actions or packages into start_frame/tail_frame.`

func episodeSceneRows(pipe *ScriptPipeline, scenes []SceneIndexEntry, kind string) []map[string]any {
	rows := make([]map[string]any, 0, len(scenes))
	for _, scene := range scenes {
		if kind == "direction" {
			rows = append(rows, map[string]any{"scene_id": scene.SceneID, "facts": pipe.SceneArtifacts[scene.SceneID], "source": numberedSlice(pipe.SourceDocument.Lines, scene.SourceStartLine, scene.SourceEndLine)})
		} else {
			rows = append(rows, map[string]any{"scene": scene, "numbered_text": numberedSlice(pipe.SourceDocument.Lines, scene.SourceStartLine, scene.SourceEndLine), "continuity_state": formatCurrentSceneState(pipe, scene.SceneID)})
		}
	}
	return rows
}

func sceneRowsByID(data map[string]any, scenes []SceneIndexEntry) (map[string]any, error) {
	rows, ok := data["scenes"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("bundle response must carry a scenes object keyed by scene_id")
	}
	if len(rows) != len(scenes) {
		return nil, fmt.Errorf("bundle must contain exactly %d complete scenes, got %d", len(scenes), len(rows))
	}
	for _, scene := range scenes {
		if _, ok := rows[scene.SceneID]; !ok {
			return nil, fmt.Errorf("bundle missing scene %s", scene.SceneID)
		}
	}
	return rows, nil
}

func episodeStoryPrompt(pipe *ScriptPipeline, scenes []SceneIndexEntry, roster *ExistingRoster, needGlobal bool) string {
	rows := episodeSceneRows(pipe, scenes, "story")
	prompt := fmt.Sprintf("%s\nScenes to draft (complete scenes, in order):\n%s\nReturn one complete scene skeleton per scene.%s", storyMapPrompt(pipe, roster), mustJSON(rows), localeBlock(pipe.Locale))
	if !needGlobal {
		prompt = "The global skeleton already exists and is locked; omit \"global\" and draft only the scenes.\n" + prompt
	}
	return prompt
}

func episodeDirectionPrompt(pipe *ScriptPipeline, scenes []SceneIndexEntry, opts ProcessOpts) string {
	rows := episodeSceneRows(pipe, scenes, "direction")
	return fmt.Sprintf("Locked episode story and registry:\n%s\nComplete scenes:\n%s\nDuration target %.1fs; preferred shot %.1fs; max %.1fs. Allocate timing across scenes. Cover every beat, preserve order and continuity.%s", mustJSON(map[string]any{"story": pipe.StoryMap, "global_beats": pipe.GlobalBeats, "registry": pipe.EntityRegistry}), mustJSON(rows), durationOr(opts.TargetDurationSec, 60), durationOr(opts.SegmentDurationSec, 8), durationOr(opts.MaxClipSec, 15), localeBlock(pipe.Locale))
}

// RunEpisodeStoryBundle drafts the global skeleton (when absent) and every
// supplied scene's story facts in ONE LLM call.
func RunEpisodeStoryBundle(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, scenes []SceneIndexEntry, roster *ExistingRoster, on StageProgressFn) (int, error) {
	if len(scenes) == 0 {
		return 0, nil
	}
	needGlobal := pipe.StoryMap == nil
	budget, err := episodeOutputBudget(pipe, scenes, "story", needGlobal)
	if err != nil {
		return 0, err
	}
	emit(on, StageStoryScenes, "", "episode_story_bundle", 15)
	prompt := episodeStoryPrompt(pipe, scenes, roster, needGlobal)
	data, calls, err := invokeJSON(ctx, llm, model, episodeStorySystem, appendRunInstruction(ctx, prompt), StageStoryScenes, budget, func(data map[string]any) error {
		if _, err := sceneRowsByID(data, scenes); err != nil {
			return err
		}
		if needGlobal {
			global, _ := data["global"].(map[string]any)
			if global == nil || asString(global["logline"]) == "" || len(asMaps(global["characters"])) == 0 {
				return fmt.Errorf("global skeleton with logline and characters required")
			}
		}
		return nil
	})
	if err != nil {
		return calls, err
	}
	if needGlobal {
		global, _ := data["global"].(map[string]any)
		var draft GlobalSkeletonDTO
		if err := decodeDTO(global, &draft); err != nil {
			return calls, err
		}
		applyGlobalSkeletonDraft(pipe, &draft, roster)
	}
	rows, err := sceneRowsByID(data, scenes)
	if err != nil {
		return calls, err
	}
	for _, scene := range scenes {
		row, _ := rows[scene.SceneID].(map[string]any)
		if row == nil {
			return calls, fmt.Errorf("scene bundle row %s is empty", scene.SceneID)
		}
		var draft SceneSkeletonDTO
		if err := decodeDTO(row, &draft); err != nil {
			return calls, err
		}
		n, err := applySceneSkeletonDraft(pipe, scene, &draft, row)
		calls += n
		if err != nil {
			return calls, err
		}
	}
	return calls, nil
}

// RunEpisodeDirectionBundle directs every supplied scene in ONE LLM call.
func RunEpisodeDirectionBundle(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, scenes []SceneIndexEntry, opts ProcessOpts, on StageProgressFn) (int, error) {
	if len(scenes) == 0 {
		return 0, nil
	}
	budget, err := episodeOutputBudget(pipe, scenes, "direction", false)
	if err != nil {
		return 0, err
	}
	emit(on, StageDirectionScenes, "", "episode_direction_bundle", 60)
	prompt := episodeDirectionPrompt(pipe, scenes, opts)
	data, calls, err := invokeJSON(ctx, llm, model, episodeDirectionSystem, appendRunInstruction(ctx, prompt), StageDirectionScenes, budget, func(data map[string]any) error {
		_, err := sceneRowsByID(data, scenes)
		return err
	})
	if err != nil {
		return calls, err
	}
	rows, err := sceneRowsByID(data, scenes)
	if err != nil {
		return calls, err
	}
	for _, scene := range scenes {
		row, _ := rows[scene.SceneID].(map[string]any)
		var draft SceneDirectionDTO
		if err := decodeDTO(row, &draft); err != nil {
			return calls, err
		}
		shots, packs, err := ApplySceneDirection(pipe, scene.SceneID, draft, opts)
		if err != nil {
			return calls, err
		}
		removeSceneDirection(pipe, scene.SceneID)
		pipe.ShotList = mergeShotListsBySceneOrder(pipe.SceneIndex, pipe.ShotList, shots)
		pipe.GenPackages = mergeGenPackagesByShotOrder(pipe.ShotList, pipe.GenPackages, packs)
		for _, design := range draft.VisualDesigns {
			if design.EntityID == "" || design.LookID == "" {
				continue
			}
			design.ArtifactVersion = pipe.VersionID
			replaced := false
			for i := range pipe.VisualDesigns {
				if pipe.VisualDesigns[i].EntityID == design.EntityID && pipe.VisualDesigns[i].LookID == design.LookID {
					pipe.VisualDesigns[i] = design
					replaced = true
				}
			}
			if !replaced {
				pipe.VisualDesigns = append(pipe.VisualDesigns, design)
			}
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
	record.Batches = []BundleBatch{{BatchID: kind + "_episode", SceneIDs: ids, TokenBudget: budget, Status: ArtifactReviewing}}
}

func finalizeBundle(pipe *ScriptPipeline, kind string, revalidated bool) {
	record := bundleForPipe(pipe, kind)
	// Review-only re-entry revalidates carried content without a new generation
	// batch; bind the revalidation to the full carried scene set.
	if len(record.Batches) == 0 {
		record.Batches = []BundleBatch{{BatchID: kind + "_episode", SceneIDs: sceneIDs(pipe.SceneIndex)}}
	}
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
