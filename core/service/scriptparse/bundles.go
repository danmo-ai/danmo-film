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
scene_space is a production geometry proposal, never story canon. Use metric meters and Z-up. Entity position is the base centre: position.z is the floor/elevation the entity stands on, never its geometric centre; character marks use the feet at z=0. Set kind=wall entities to shape=room_shell (floor plus corner posts) unless a single solid wall is explicitly needed; a solid room box hides everyone inside. Include ground_origin plus named, stable anchors: at least two camera stations on one relationship side for dialogue, a look target per principal, and a distinct mark per cast-present character or recurring vehicle/prop. A wide shot must keep every cast-present character inside the frame; place its station far enough back. Use realistic dimensions and non-overlapping walkable placement. A location reused by several scenes must share one geometry. Complex/multi-character scenes cannot proceed without this structure.
Preserve verbatim script facts and deterministic scene IDs. Use existing catalog IDs only for unique matches. Missing appearance is unknown, never canon. global_beats must reference deterministic scene IDs. Dialogue occurrences preserve exact script text, speaker ID, evidence lines and quote. Every beat references source lines and occurrence IDs; do not re-segment the source. "evidence" is one object (never a string or array). Every beat declares beat_type from setup|hook|turn|reveal|reaction|action|resolution: mark the opening hook as hook and every twist, reveal or escalation as turn, so episode pacing is mechanically checkable. Emit only these keys; never add wrapper objects or extra fields.
` + entitySemanticOwnershipContract

// Direction runs in two passes: the shot list is locked and validated first, and
// only then is execution prose written against that locked structure. A weak
// model can therefore never hide a broken cut plan behind polished prompts.
const episodeDirectionShotSystem = `You are the episode director. Lock the shot list for every supplied scene. Return JSON {"scenes": {"<scene_id>": SceneShotDesignDTO, ...}} with exactly one complete entry per supplied scene, keyed by scene_id, in input order. SceneShotDesignDTO contains visual_designs and shot_designs only.
SceneShotDesignDTO contract: ` + sceneShotDesignShape + `
Story facts, dialogue occurrences and entity IDs are immutable. Propose only visual/production choices. Cover every beat by referencing its beat ID in source_beat_ids. Bind cast and locations to exact entity/look IDs in cast_bindings. Locations are environment-only. Never invent new plot. Emit only these keys.
shot_function sets the editorial job and duration budget. Use establishing 2-5s, insert 1-4s, action 1-4s, narrative 3-8s, dialogue 4-10s, emotion 6-12s, long_take 8-20s. Default shots to 5-8s; do not make every shot 10-15s. Only dialogue/emotion/long_take may exceed 10s. One primary visual action per shot: never stack two independent plot events into one shot, and make the action fit the seconds. Every shot stays in the scene's location and may only show characters physically present there. A line that merely mentions another place, screen or off-screen event is not a shot; do not cut to another location inside the scene. Prefer more short shots over a few very long ones, because each generated group is a separate paid attempt. Prefer 6-12 shots per scene; 20 is the hard ceiling, and a scene that needs more must be split upstream.
` + episodeDirectionSeamRules

const episodeDirectionExecutionSystem = `You are the episode director. The shot list in the prompt is LOCKED: shot ids, order, durations, shot_function, seams, blocking, cast and dialogue cannot change. Write ONLY the execution layer for exactly those shots, in the same order. Return JSON {"scenes": {"<scene_id>": SceneExecutionDTO, ...}} with exactly one complete entry per supplied scene, keyed by scene_id, in input order. Each SceneExecutionDTO contains shot_execution and generation_packages (one row per locked shot, in shot order).
SceneExecutionDTO contract: ` + sceneExecutionShape + `
shot_execution carries performance_plans, a lighting object and an audio object with mode native_audio/post_tts_lipsync_pending/silent. generation_packages carries the static start frame, tail frame, start-to-end motion/camera, sound and negative prompt. Locations are environment-only. Never invent new plot. Preview text is not an asset binding. Emit only these keys; never flatten shot_execution into poses/gaze/micro_actions or packages into start_frame/tail_frame.
Respect the locked seams and blocking: performance and prompts must start from the locked entry state and end at the locked exit state, and must never contradict the declared axis side, screen side, facing or hand props. Dialogue stays verbatim with its resolved speakers; on-screen text is a post-production overlay, never a request to the video model. Capacity must fit the locked duration.
` + episodeDirectionExpansionRules

const episodeDirectionSeamRules = `Every shot after the episode's first declares transition_in, its seam with the PREVIOUS shot:
- kind: hard_cut (default, also shot/reverse-shot), cut_on_action, match_cut, insert, dissolve, fade, sound_bridge.
- continuity: narrative (default) | pixel_frame | pixel_video.
  narrative = the next shot only has to agree with the previous one on state, blocking, props, light and sound in text. It generates independently and in parallel.
  pixel_frame = this shot must open on the previous group's REAL tail frame, extracted by the compiler. pixel_video = it extends the previous group's real tail clip.
  Pixel continuity is the exception, never the default: use it only for a continuous action cut in half, a split oner, or a match cut that must share pixels, and always write motivation. A pixel shot is always its own generation group and waits for the previous group.
- handoff: one line naming what the previous shot leaves and this shot picks up (positions, hand props, light, sound).
- group_merge: auto (default) | allow | forbid. Set forbid where the cut itself is the storytelling (reveals, reactions, twists).
  Every editorial shot is its own generation group and one continuous camera take. Never put an internal cut, alternating close-ups or shot/reverse-shot inside one shot. group_merge is deprecated and always forbid.

control_mode is only reference (default: entity/look/location reference images carry identity) or keyframe (an authored first-frame still conditions the shot). Never choose keyframe unless the user explicitly asks for a generated still first frame. continue_tail/extend_tail are derived from transition_in, never chosen directly.

spatial_intent is REQUIRED for every multi-character, shot/reverse-shot, moving-subject, action or moving-camera shot. Use only anchor IDs from the scene's SceneSpace. Do not author numeric coordinates, A/B side, screen_side or facing: the server derives them from geometry.
- camera_station_id/camera_target_id select existing anchors; camera_end_station_id is optional and describes one continuous physical camera path. lens_mm is numeric.
- axis_from_ref/axis_to_ref are an ORDERED pair. Use character:<id> for a person or an anchor id for a fixed point. Do not swap the pair between shots. A/B side is computed from this ordered axis and the camera position.
- entry_marks/exit_marks bind every visible character to existing position anchors and gaze refs. NEVER place two visible characters on the same anchor: use distinct existing marks. If the space has only environment marks, assign them in cast order rather than collapsing everyone onto ground_origin. Omit exit_marks only when nobody moves or changes gaze. The previous shot's exit MUST equal the next shot's entry unless the jump is motivated.
- hand_props use prop_id:left|right|both, and that prop must also appear in prop_ids.
- enters/exits declare on-screen presence transitions. A character who exits MUST NOT return without a later declared entry.
- blocking in the output is a server-derived preview, not an authoring channel. Never use it to override spatial_intent.
` + episodeDirectionExpansionRules

const episodeDirectionExpansionRules = `Direction-layer expansion protocol (what you may add beyond the locked script):
- Level A, free and unlisted: camera, framing, composition, motivated lighting, performance micro-actions, gaze, timing, sound design, texture and atmosphere.
- Level B, allowed but declared: visible detail the script does not state — wardrobe specifics, set dressing, prop materials, background extras with no story function. Declare each in proposals with field_path, value, level=B and a reason; at most 8 proposals per shot.
- Level C, forbidden: new events, new or reworded dialogue, new speakers, relationships, knowledge, injuries, new key props, prop state reversal, time jumps, endings, or turning a mentioned-only character into an on-screen one. When the script lacks such a fact, record an open question instead of inventing it.
- On-screen text (subtitles, phone screens, documents, news tickers, timecodes) is NEVER asked from the video model; note it as a post-production overlay in continuity_notes.`

func episodeSceneRows(pipe *ScriptPipeline, scenes []SceneIndexEntry, kind string) []map[string]any {
	rows := make([]map[string]any, 0, len(scenes))
	for _, scene := range scenes {
		if kind == "direction" {
			art := pipe.SceneArtifacts[scene.SceneID]
			var space *SceneSpace
			if art != nil && art.Breakdown != nil {
				space = spaceByID(pipe, art.Breakdown.SpaceID)
				if space == nil {
					for i := range pipe.SceneSpaces {
						if pipe.SceneSpaces[i].LocationID == art.Breakdown.LocationID {
							space = &pipe.SceneSpaces[i]
							break
						}
					}
				}
			}
			rows = append(rows, map[string]any{"scene_id": scene.SceneID, "facts": art, "scene_space": space, "source": numberedSlice(pipe.SourceDocument.Lines, scene.SourceStartLine, scene.SourceEndLine)})
		} else {
			rows = append(rows, map[string]any{"scene": scene, "numbered_text": numberedSlice(pipe.SourceDocument.Lines, scene.SourceStartLine, scene.SourceEndLine), "continuity_state": formatCurrentSceneState(pipe, scene.SceneID)})
		}
	}
	return rows
}

func sceneRowsByID(data map[string]any, scenes []SceneIndexEntry) (map[string]any, error) {
	rows, ok := data["scenes"].(map[string]any)
	if !ok {
		// Some models omit the outer wrapper and return the scene map directly.
		rows = map[string]any{}
		for _, scene := range scenes {
			if row, exists := data[scene.SceneID]; exists {
				rows[scene.SceneID] = row
			}
		}
		if len(rows) == 0 {
			return nil, fmt.Errorf("bundle response must carry a scenes object keyed by scene_id")
		}
	}
	absorbSceneSiblings(data, rows, scenes)
	// Every requested scene must be complete. Extra keys are a model overreach
	// (for example replaying earlier scene ids from the source); they are not
	// consumed by the caller, so ignore them rather than failing the whole run.
	var missing []string
	for _, scene := range scenes {
		if _, ok := rows[scene.SceneID]; !ok {
			missing = append(missing, scene.SceneID)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("bundle missing scenes %s (got %s)", strings.Join(missing, ", "), strings.Join(sortedValueKeys(rows), ", "))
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
	return episodeDirectionPromptWithSource(pipe, scenes, opts, true)
}

// episodeDirectionPromptWithSource optionally drops the numbered scene excerpt.
// Pass B (execution) works from the locked shot table plus the scene facts,
// which already carry every dialogue occurrence verbatim; resending the full
// source would roughly double the prompt and break prefix-cache reuse with no
// gain in fidelity.
func episodeDirectionPromptWithSource(pipe *ScriptPipeline, scenes []SceneIndexEntry, opts ProcessOpts, includeSource bool) string {
	rows := episodeSceneRows(pipe, scenes, "direction")
	if !includeSource {
		for _, row := range rows {
			delete(row, "source")
		}
	}
	ids := make([]string, 0, len(scenes))
	beats := make([]string, 0)
	for _, scene := range scenes {
		ids = append(ids, scene.SceneID)
		if art := pipe.SceneArtifacts[scene.SceneID]; art != nil && art.Analysis != nil {
			for _, beat := range art.Analysis.Beats {
				beats = append(beats, beat.BeatID)
			}
		}
	}
	return fmt.Sprintf("Locked episode story and registry:\n%s\nReturn exactly one entry for each scene key %s and no other keys.\nComplete scenes:\n%s\nDuration target %.1fs; preferred shot %.1fs; max %.1fs. Allocate timing across scenes. Every beat must appear in at least one shot's source_beat_ids (required: %s). Cover every beat, preserve order and continuity.%s", mustJSON(map[string]any{"story": pipe.StoryMap, "global_beats": pipe.GlobalBeats, "registry": pipe.EntityRegistry}), strings.Join(ids, ", "), mustJSON(rows), durationOr(opts.TargetDurationSec, 60), durationOr(opts.SegmentDurationSec, 8), durationOr(opts.MaxClipSec, 15), strings.Join(beats, ", "), localeBlock(pipe.Locale))
}

// absorbSceneSiblings repairs a common model formatting error: the scene object
// is closed after the first key group, and the remaining groups (shot_designs,
// shot_execution, generation_packages) are emitted as siblings of the scene key.
// With one requested scene the owner is unambiguous, so fold them back in.
func absorbSceneSiblings(data, rows map[string]any, scenes []SceneIndexEntry) {
	if len(scenes) != 1 {
		return
	}
	row, _ := rows[scenes[0].SceneID].(map[string]any)
	if row == nil {
		return
	}
	keys := []string{
		"visual_designs", "shot_designs", "shot_execution", "generation_packages",
		"dramatic_function", "entry_state", "exit_state", "confidence", "open_questions",
		"heading", "int_ext", "story_time", "story_day", "weather",
		"location_id", "location_look_id", "cast_present", "mentioned_not_present",
		"dialogue_occurrences", "action_occurrences", "elements", "state_deltas", "beats",
	}
	for _, key := range keys {
		if _, ok := row[key]; ok {
			continue
		}
		if v, ok := rows[key]; ok {
			row[key] = v
			delete(rows, key)
			continue
		}
		if v, ok := data[key]; ok {
			row[key] = v
		}
	}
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
	data, calls, err := invokeJSON(ctx, llm, model, episodeStorySystem+"\n\n"+voicePresetPrompt()+"\n\n"+visualStylePrompt()+"\n\n"+directorProfilePrompt(), appendRunInstruction(ctx, prompt), StageStoryScenes, budget, func(data map[string]any) error {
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
	// Scene drafts contribute props and looks; run the catalog rematch once more
	// so those late arrivals also reuse existing entities instead of duplicating.
	RematchRegistryToExistingRoster(pipe, roster)
	return calls, nil
}

// RunEpisodeDirectionBundle directs every supplied scene in TWO LLM calls: pass
// A locks and validates the shot list, pass B writes execution prose against
// that locked structure. Neither call may change story facts.
func RunEpisodeDirectionBundle(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, scenes []SceneIndexEntry, opts ProcessOpts, on StageProgressFn) (int, error) {
	if len(scenes) == 0 {
		return 0, nil
	}
	budget, err := episodeOutputBudget(pipe, scenes, "direction", false)
	if err != nil {
		return 0, err
	}
	if err := applyDirectorProfileOverride(pipe, opts); err != nil {
		return 0, err
	}
	if opts.TargetDurationSec > 0 {
		pipe.TargetDurationSec = opts.TargetDurationSec
	}
	emit(on, StageDirectionScenes, "", "episode_direction_shots", 35)
	locked, calls, err := runDirectionShotPass(ctx, llm, model, pipe, scenes, opts, budget)
	if err != nil {
		return calls, err
	}
	emit(on, StageDirectionScenes, "", "episode_direction_execution", 75)
	execution, execCalls, err := runDirectionExecutionPass(ctx, llm, model, pipe, scenes, opts, budget, locked)
	calls += execCalls
	if err != nil {
		return calls, err
	}
	for _, scene := range scenes {
		design := locked[scene.SceneID]
		exec := execution[scene.SceneID]
		shots, packs, err := ApplySceneDirection(pipe, scene.SceneID, SceneDirectionDTO{
			VisualDesigns:      design.VisualDesigns,
			ShotDesigns:        design.ShotDesigns,
			ShotExecution:      exec.ShotExecution,
			GenerationPackages: exec.GenerationPackages,
		}, opts)
		if err != nil {
			return calls, err
		}
		removeSceneDirection(pipe, scene.SceneID)
		pipe.ShotList = mergeShotListsBySceneOrder(pipe.SceneIndex, pipe.ShotList, shots)
		pipe.GenPackages = mergeGenPackagesByShotOrder(pipe.ShotList, pipe.GenPackages, packs)
		for _, design := range design.VisualDesigns {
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

// SceneShotDesignDTO is pass A: structure only, no execution prose.
type SceneShotDesignDTO struct {
	VisualDesigns []VisualDesign `json:"visual_designs,omitempty"`
	ShotDesigns   []ShotListItem `json:"shot_designs"`
}

// SceneExecutionDTO is pass B: execution prose for an already locked shot list.
type SceneExecutionDTO struct {
	ShotExecution      []ShotExecutionDTO  `json:"shot_execution"`
	GenerationPackages []GenerationPackage `json:"generation_packages"`
}

// normalizeSceneShotDesigns canonicalizes pass A output and returns the shot
// table pass B must honour. Server-owned shot ids and the duration budget are
// applied here so both passes and the applier see the same numbers.
func normalizeSceneShotDesigns(pipe *ScriptPipeline, sceneID string, designs []ShotListItem, opts ProcessOpts) ([]ShotListItem, error) {
	if len(designs) == 0 {
		return nil, fmt.Errorf("scene %s has no shots", sceneID)
	}
	out := make([]ShotListItem, 0, len(designs))
	for i := range designs {
		sh := designs[i]
		sh.ShotID = fmt.Sprintf("%s_SH%02d", sceneID, i+1)
		mode, err := NormalizeShotControlMode(sh.ControlMode)
		if err != nil {
			return nil, fmt.Errorf("shot %s: %w", sh.ShotID, err)
		}
		sh.ControlMode = mode
		// Leave Spatial nil on compile failure; lintShotSpatialCompile records a
		// repairable blocker and re-compiles once the repair loop fixes the intent.
		_ = CompileShotSpatial(pipe, &sh)
		if err := normalizeShotBlocking(pipe, &sh); err != nil {
			return nil, fmt.Errorf("shot %s: %w", sh.ShotID, err)
		}
		hasPrevious := i > 0 || (len(pipe.SceneIndex) > 0 && sceneID != pipe.SceneIndex[0].SceneID)
		if err := applyShotSeam(&sh, hasPrevious); err != nil {
			return nil, fmt.Errorf("shot %s: %w", sh.ShotID, err)
		}
		if err := normalizeShotProposals(&sh); err != nil {
			return nil, fmt.Errorf("shot %s: %w", sh.ShotID, err)
		}
		rawFunction := strings.TrimSpace(sh.ShotFunction)
		function, err := NormalizeShotFunction(rawFunction)
		if err != nil {
			return nil, fmt.Errorf("shot %s: %w", sh.ShotID, err)
		}
		if rawFunction == "" && len(sh.DialogueLines) > 0 {
			function = ShotFunctionDialogue
		}
		sh.ShotFunction = function
		sh.DurationSec = durationOr(sh.DurationSec, durationOr(opts.SegmentDurationSec, 8))
		if lo, hi := ShotDurationBudget(function); hi > 0 {
			if sh.DurationSec < lo {
				sh.DurationSec = lo
			}
			if sh.DurationSec > hi {
				sh.DurationSec = hi
			}
		}
		out = append(out, sh)
	}
	return out, nil
}

func runDirectionShotPass(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, scenes []SceneIndexEntry, opts ProcessOpts, budget int) (map[string]SceneShotDesignDTO, int, error) {
	data, calls, err := invokeJSON(ctx, llm, model, episodeDirectionShotSystem+directorProfileGuidance(pipe), appendRunInstruction(ctx, episodeDirectionPrompt(pipe, scenes, opts)), "direction_shots", budget, func(data map[string]any) error {
		rows, err := sceneRowsByID(data, scenes)
		if err != nil {
			return err
		}
		for _, scene := range scenes {
			row, _ := rows[scene.SceneID].(map[string]any)
			if row == nil {
				return fmt.Errorf("scene %s row is empty", scene.SceneID)
			}
			var draft SceneShotDesignDTO
			if err := decodeDTO(row, &draft); err != nil {
				return err
			}
			if err := ValidateSceneDirectionDraft(pipe, scene.SceneID, SceneDirectionDTO{ShotDesigns: draft.ShotDesigns}); err != nil {
				return err
			}
			if _, err := normalizeSceneShotDesigns(pipe, scene.SceneID, draft.ShotDesigns, opts); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, calls, err
	}
	rows, err := sceneRowsByID(data, scenes)
	if err != nil {
		return nil, calls, err
	}
	out := map[string]SceneShotDesignDTO{}
	for _, scene := range scenes {
		row, _ := rows[scene.SceneID].(map[string]any)
		var draft SceneShotDesignDTO
		if err := decodeDTO(row, &draft); err != nil {
			return nil, calls, err
		}
		out[scene.SceneID] = draft
	}
	return out, calls, nil
}

func runDirectionExecutionPass(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, scenes []SceneIndexEntry, opts ProcessOpts, budget int, locked map[string]SceneShotDesignDTO) (map[string]SceneExecutionDTO, int, error) {
	// Pass B sees the exact locked shot table, including server-owned shot ids,
	// clamped durations and canonical seams/blocking.
	tables := map[string]any{}
	for _, scene := range scenes {
		shots, err := normalizeSceneShotDesigns(pipe, scene.SceneID, locked[scene.SceneID].ShotDesigns, opts)
		if err != nil {
			return nil, 0, err
		}
		tables[scene.SceneID] = shots
	}
	prompt := episodeDirectionPromptWithSource(pipe, scenes, opts, false) +
		"\nLocked shot table (structure is fixed; write shot_execution and generation_packages for exactly these shots, in this order):\n" +
		string(mustJSON(tables))
	data, calls, err := invokeJSON(ctx, llm, model, episodeDirectionExecutionSystem+directorProfileGuidance(pipe), appendRunInstruction(ctx, prompt), "direction_execution", budget, func(data map[string]any) error {
		rows, err := sceneRowsByID(data, scenes)
		if err != nil {
			return err
		}
		for _, scene := range scenes {
			row, _ := rows[scene.SceneID].(map[string]any)
			if row == nil {
				return fmt.Errorf("scene %s row is empty", scene.SceneID)
			}
			var draft SceneExecutionDTO
			if err := decodeDTO(row, &draft); err != nil {
				return err
			}
			want := len(tables[scene.SceneID].([]ShotListItem))
			if len(draft.ShotExecution) != want || len(draft.GenerationPackages) != want {
				return fmt.Errorf("scene %s has %d locked shots but %d execution rows and %d packages", scene.SceneID, want, len(draft.ShotExecution), len(draft.GenerationPackages))
			}
		}
		return nil
	})
	if err != nil {
		return nil, calls, err
	}
	rows, err := sceneRowsByID(data, scenes)
	if err != nil {
		return nil, calls, err
	}
	out := map[string]SceneExecutionDTO{}
	for _, scene := range scenes {
		row, _ := rows[scene.SceneID].(map[string]any)
		var draft SceneExecutionDTO
		if err := decodeDTO(row, &draft); err != nil {
			return nil, calls, err
		}
		out[scene.SceneID] = draft
	}
	return out, calls, nil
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
	blocked := false
	for _, target := range bundleReviewBlockers(pipe, kind) {
		if blocksApproval(target) {
			blocked = true
			break
		}
	}
	if blocked {
		record.Reviewed, record.Revalidated = false, false
		for i := range record.Batches {
			record.Batches[i].Status, record.Batches[i].Reviewed = ArtifactNeedsHuman, false
			record.Batches[i].Revalidated = false
			record.Batches[i].ReviewedHash = ""
		}
		return
	}
	reviewKind := "episode_story"
	if kind == "direction" {
		reviewKind = "production_blueprint"
	}
	body, _ := artifactBodyForReview(pipe, reviewKind)
	hash, _ := hashReviewContent(body)
	record.Reviewed, record.Revalidated = true, revalidated
	for i := range record.Batches {
		// needs_human is the previous review outcome, not a reason to skip the
		// successful revalidation of repaired content on a later re-entry.
		record.Batches[i].Status, record.Batches[i].Reviewed = ArtifactReadyForReview, true
		record.Batches[i].Revalidated = revalidated
		record.Batches[i].ReviewedHash = hash
	}
}
