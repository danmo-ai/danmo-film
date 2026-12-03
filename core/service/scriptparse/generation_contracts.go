package scriptparse

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

// The three generation contracts intentionally stay separate from the full
// pipeline snapshot. Models return DTOs; only deterministic conversion may
// mutate canonical facts and production proposals.
type GlobalSkeletonDTO struct {
	Logline        string              `json:"logline"`
	Genre          string              `json:"genre"`
	CoreConflict   string              `json:"core_conflict"`
	Mood           string              `json:"mood"`
	StyleAnchor    string              `json:"style_anchor"`
	CharacterArc   string              `json:"character_arc"`
	Characters     []RegistryCharacter `json:"characters"`
	Locations      []RegistryLocation  `json:"locations"`
	GlobalBeats    []GlobalBeat        `json:"global_beats"`
	ContinuitySeed string              `json:"continuity_seed,omitempty"`
	Hypotheses     []string            `json:"hypotheses,omitempty"`
	OpenQuestions  []string            `json:"open_questions,omitempty"`
}

type SceneSkeletonDTO struct {
	DramaticFunction    string               `json:"dramatic_function"`
	EntryState          string               `json:"entry_state"`
	ExitState           string               `json:"exit_state"`
	Confidence          string               `json:"confidence"`
	OpenQuestions       []string             `json:"open_questions,omitempty"`
	Heading             string               `json:"heading"`
	IntExt              string               `json:"int_ext"`
	StoryTime           string               `json:"story_time"`
	StoryDay            string               `json:"story_day"`
	Weather             string               `json:"weather"`
	LocationID          string               `json:"location_id"`
	LocationLookID      string               `json:"location_look_id"`
	CastPresent         []string             `json:"cast_present"`
	MentionedNotPresent []string             `json:"mentioned_not_present,omitempty"`
	DialogueOccurrences []DialogueOccurrence `json:"dialogue_occurrences,omitempty"`
	ActionOccurrences   []ActionOccurrence   `json:"action_occurrences,omitempty"`
	Elements            []BreakdownElement   `json:"elements,omitempty"`
	StateDeltas         []SceneStateDelta    `json:"state_deltas,omitempty"`
	Beats               []SceneBeat          `json:"beats"`
}

type SceneDirectionDTO struct {
	VisualDesigns      []VisualDesign      `json:"visual_designs,omitempty"`
	ShotDesigns        []ShotListItem      `json:"shot_designs"`
	ShotExecution      []ShotExecutionDTO  `json:"shot_execution"`
	GenerationPackages []GenerationPackage `json:"generation_packages"`
}

type ShotExecutionDTO struct {
	ShotID           string            `json:"shot_id"`
	PerformancePlans []PerformancePlan `json:"performance_plans,omitempty"`
	Lighting         *LightingPlan     `json:"lighting,omitempty"`
	Audio            AudioPlan         `json:"audio"`

	// Flat model-drift aliases (older prose-style responses). Normalized into
	// lighting / performance plans / audio mode before the shot is built.
	Poses             string               `json:"poses,omitempty"`
	Gaze              string               `json:"gaze,omitempty"`
	Expression        string               `json:"expression,omitempty"`
	MicroActions      string               `json:"micro_actions,omitempty"`
	TimedActionBeats  []TimedActionBeatDTO `json:"timed_action_beats,omitempty"`
	MotivatedLighting any                  `json:"motivated_lighting,omitempty"`
	AudioMode         string               `json:"audio_mode,omitempty"`
}

// TimedActionBeatDTO tolerates the t/action beat shape models emit.
type TimedActionBeatDTO struct {
	T           float64 `json:"t,omitempty"`
	StartSec    float64 `json:"start_sec,omitempty"`
	EndSec      float64 `json:"end_sec,omitempty"`
	Action      string  `json:"action,omitempty"`
	MicroAction string  `json:"micro_action,omitempty"`
	Expression  string  `json:"expression,omitempty"`
}

// Contract shapes are injected into the system prompts so models see the exact
// key set instead of inventing wrappers or near-miss field names.
const globalSkeletonShape = `{"logline":"","genre":"","core_conflict":"","mood":"","style_anchor":"","character_arc":"","characters":[{"character_id":"char_xxx","name":"","role":"protagonist|supporting|extra","basis":"explicit|implied|unknown","age_range":"","gender_presentation":"","identity_baseline":"","visual_identity":"","voice_manner":"","looks":[{"look_id":"","name":"","basis":"","description":""}]}],"locations":[{"location_id":"loc_xxx","name":"","body":"","looks":[{"look_id":"","name":"","basis":"","description":""}]}],"global_beats":[{"beat_id":"GB01","scene_id":"S001","event":"","cause_ids":[]}],"continuity_seed":"","hypotheses":[""],"open_questions":[""]}`

const sceneSkeletonShape = `{"dramatic_function":"","entry_state":"","exit_state":"","confidence":"high|medium|low","open_questions":[""],"heading":"","int_ext":"INT|EXT","story_time":"","story_day":"","weather":"","location_id":"loc_xxx","location_look_id":"","cast_present":["character name"],"mentioned_not_present":["character name"],"dialogue_occurrences":[{"occurrence_id":"S001_D01","speaker_id":"char_xxx","text":"verbatim script line","evidence":{"source_start_line":12,"source_end_line":12,"quote":"verbatim script line"},"visibility":"on_camera|offscreen|voiceover|unknown","parenthetical":""}],"action_occurrences":[{"occurrence_id":"S001_A01","character_id":"char_xxx","text":"","evidence":{"source_start_line":12,"source_end_line":12,"quote":""}}],"elements":[{"element_id":"","category":"prop|set_dressing|wardrobe|sfx|sound","name":"","basis":"explicit|implied|unknown","evidence":{"source_start_line":1,"source_end_line":1,"quote":""}}],"state_deltas":[{"entity_id":"","field":"look|character_state|prop_holder|prop_state","from":"","to":""}],"beats":[{"beat_id":"S001_B01","occurrence_ids":["S001_D01"],"source_event":"","beat_type":"","effect":"","source_start_line":1,"source_end_line":1}]}`

const entitySemanticOwnershipContract = `# Entity semantic ownership
These are cross-language semantic rules, not keyword filters. Judge meaning.
- identity_baseline: stable identity/function/relationship only. Never current actions, objectives, emotions, episode events, current location, clothing, or environmental description. Example: "网络安全工程师，主角的搭档" is valid; "正排查网络异常" and "在指挥中心" belong to scene facts, never this field.
- visual_identity: durable physical appearance only (build, face, hair when stable, distinguishing permanent features). Never current actions, clothing, temporary styling, accessories, background, lighting, camera, props, or set dressing.
- looks: episode/series wardrobe and styling state only. Keep clothing, hair changes, accessories, and temporary appearance changes here; never scene actions, location descriptions, or unrelated objects.
- locations: unpopulated environment description only. Never people, portraits, character actions, dialogue, or person-owned props. Set dressing belongs to the location only when it belongs to the place itself.
- No duplication across fields: if a fact belongs to looks or a scene, remove it from identity fields rather than paraphrasing it.
- If evidence does not support a field, leave it empty. Do not invent visual details to make a prompt richer.`

const GlobalSkeletonSystem = `You produce a whole-episode story skeleton, not shots or generation prompts.
Return JSON matching GlobalSkeletonDTO exactly:
` + globalSkeletonShape + `
Preserve verbatim script facts and deterministic scene IDs. Use existing catalog IDs only for unique matches. Missing appearance is unknown, never canon. global_beats must reference deterministic scene IDs. Explicitly separate hypotheses and open questions. Emit only these keys; never add wrapper objects or extra fields.
` + entitySemanticOwnershipContract

const SceneSkeletonSystem = `You produce one scene's story facts and narrative beats in a single SceneSkeletonDTO response.
Return JSON matching SceneSkeletonDTO exactly:
` + sceneSkeletonShape + `
Do not write shots, visual prompts or production proposals. Facts must be explicit/implied/unknown. Dialogue occurrences preserve exact script text, speaker ID, evidence lines and quote. Every beat references source lines and occurrence IDs; do not re-segment the source. Emit only these keys; "evidence" is one object (never a string or array).
Scene actions, objectives, locations, and temporary states belong in scene facts, never in character identity fields. Keep the entity registry semantically clean when referencing it.`

const sceneDirectionShape = `{"visual_designs":[{"entity_id":"char_xxx|loc_xxx","look_id":"","label":"","body":"","basis":"explicit|implied|unknown"}],"shot_designs":[{"shot_id":"SH_S001_01","narrative_purpose":"","shot_size":"wide|medium|close|extreme_close","camera_angle":"","camera_movement":"explicit movement or static","composition":"","duration_sec":6,"location_id":"loc_xxx","location_look_id":"","source_beat_ids":["S001_B01"],"cast_bindings":[{"character_id":"char_xxx","look_id":""}],"prop_ids":["el_xxx"],"start_state":"","end_state":"","visual_action":"","dialogue_lines":[{"occurrence_id":"S001_D01","text":"verbatim script line","speaker_id":"char_xxx","delivery":"on_camera|offscreen|reaction","start_sec":0,"end_sec":0}]}],"shot_execution":[{"shot_id":"SH_S001_01","performance_plans":[{"character_id":"char_xxx","start_pose":"","end_pose":"","gaze_target":"","start_expression":"","end_expression":"","hand_prop_action":"","action_beats":[{"start_sec":0,"end_sec":1.5,"action":"","micro_action":"","expression":""}]}],"lighting":{"motivated_source":"","direction":"","quality":"","color":"","continuity_ref":"","change":""},"audio":{"mode":"native_audio|post_tts_lipsync_pending|silent","ambience":""}}],"generation_packages":[{"shot_id":"SH_S001_01","keyframe_prompt":"","start_visual":"","end_visual":"","video_prompt":"","audio_prompt":"","negative_prompt":""}]}`

const SceneDirectionSystem = `You are the scene director. Return one SceneDirectionDTO for one scene: visual_designs, shot_designs, shot_execution, generation_packages.
Return JSON matching SceneDirectionDTO exactly (one shot_designs row and one shot_execution row and one generation_packages row per shot, in the same shot order):
` + sceneDirectionShape + `
Gate1 story, exact dialogue text/speakers, entity IDs and beats are immutable. Propose only visual/production choices. Cover every beat by referencing its beat ID in source_beat_ids. Bind cast and locations to exact entity/look IDs in cast_bindings. shot_execution carries performance_plans, a lighting object and an audio object with mode native_audio/post_tts_lipsync_pending/silent. generation_packages carries the static start frame, tail frame, start-to-end motion/camera, sound and negative prompt. Locations are environment-only. Never invent new plot. Emit only these keys; never flatten shot_execution into poses/gaze/micro_actions or packages into start_frame/tail_frame.`

func RunGlobalSkeleton(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, roster *ExistingRoster, on StageProgressFn) (int, error) {
	emit(on, StageStoryGlobal, "", "global_skeleton", 10)
	user := storyMapPrompt(pipe, roster)
	data, calls, err := invokeJSON(ctx, llm, model, GlobalSkeletonSystem, appendRunInstruction(ctx, user), StageStoryGlobal, tokenBudget(6000), func(data map[string]any) error {
		if asString(data["logline"]) == "" {
			return fmt.Errorf("logline required")
		}
		if len(asMaps(data["characters"])) == 0 {
			return fmt.Errorf("characters required")
		}
		return nil
	})
	if err != nil {
		return calls, err
	}
	var draft GlobalSkeletonDTO
	if err := decodeDTO(data, &draft); err != nil {
		return calls, err
	}
	pipe.StoryMap = &StoryMap{ArtifactID: "STORY_GLOBAL", ArtifactVersion: pipe.VersionID, Genre: draft.Genre, Logline: draft.Logline, CoreConflict: draft.CoreConflict, Mood: draft.Mood, StyleAnchor: draft.StyleAnchor, CharacterArc: draft.CharacterArc, Hypotheses: draft.Hypotheses, OpenQuestions: draft.OpenQuestions, ReviewStatus: ReviewPending}
	pipe.GlobalBeats = draft.GlobalBeats
	pipe.EntityRegistry = &EntityRegistry{ArtifactVersion: pipe.VersionID, Characters: draft.Characters, Locations: draft.Locations}
	NormalizeEntityRegistry(pipe.EntityRegistry, NormalizeLocale(pipe.Locale))
	pipe.StoryMap.Characters, pipe.StoryMap.Locations = draft.Characters, draft.Locations
	RematchRegistryToExistingRoster(pipe, roster)
	NormalizeEntityRegistry(pipe.EntityRegistry, NormalizeLocale(pipe.Locale))
	pipe.StoryMap.Characters, pipe.StoryMap.Locations = pipe.EntityRegistry.Characters, pipe.EntityRegistry.Locations
	return calls, nil
}

func RunSceneSkeleton(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, scene SceneIndexEntry, on StageProgressFn) (int, error) {
	emit(on, StageStoryScenes, scene.SceneID, "scene_skeleton", 30)
	user := sceneSkeletonPrompt(pipe, scene)
	data, calls, err := invokeJSON(ctx, llm, model, SceneSkeletonSystem, appendRunInstruction(ctx, user), StageStoryScenes+"_"+scene.SceneID, tokenBudget(16000), func(data map[string]any) error {
		if len(asMaps(data["beats"])) == 0 {
			return fmt.Errorf("beats required")
		}
		return nil
	})
	if err != nil {
		return calls, err
	}
	var draft SceneSkeletonDTO
	if err := decodeDTO(data, &draft); err != nil {
		return calls, err
	}
	return applySceneSkeletonDraft(pipe, scene, &draft, data)
}

func applySceneSkeletonDraft(pipe *ScriptPipeline, scene SceneIndexEntry, draft *SceneSkeletonDTO, data map[string]any) (int, error) {
	calls := 0
	bd := &SceneBreakdown{ArtifactID: "SCENE_BREAKDOWN_" + scene.SceneID, ArtifactVersion: pipe.VersionID, SceneID: scene.SceneID, Heading: firstNonEmpty(draft.Heading, scene.Heading), IntExt: firstNonEmpty(draft.IntExt, scene.IntExt), StoryTime: firstNonEmpty(draft.StoryTime, scene.StoryTime),
		StoryDay: draft.StoryDay, Weather: draft.Weather, LocationID: draft.LocationID, LocationLookID: draft.LocationLookID,
		CastPresent: draft.CastPresent, MentionedNotPresent: draft.MentionedNotPresent, DialogueOccurrences: draft.DialogueOccurrences,
		ActionOccurrences: draft.ActionOccurrences, Elements: draft.Elements, StateDeltas: draft.StateDeltas, ReviewQuestions: draft.OpenQuestions, ReviewStatus: ReviewPending}
	for i := range bd.DialogueOccurrences {
		row := &bd.DialogueOccurrences[i]
		if row.OccurrenceID == "" {
			row.OccurrenceID = fmt.Sprintf("%s_D%02d", scene.SceneID, i+1)
		}
		if row.Text == "" {
			// Models frequently return only the evidence quote or line range;
			// the exact text is deterministically recoverable from the source.
			row.Text = resolveOccurrenceText(pipe, scene, row.Evidence, rawDialogueRow(data, i))
		}
		if row.Text == "" {
			return calls, fmt.Errorf("dialogue occurrence %s missing exact text and no source line matches its evidence", row.OccurrenceID)
		}
		// The evidence must quote the stored text verbatim, otherwise the gate
		// rule rejects a correctly segmented line for a paraphrase-only quote.
		row.Evidence = anchorOccurrenceEvidence(pipe, scene, row.Evidence, row.Text)
		row.SpeakerName = characterName(pipe, row.SpeakerID)
		row.ResolutionStatus = "resolved"
		if row.SpeakerID == "" || characterByID(pipe, row.SpeakerID) == nil {
			row.SpeakerID, row.SpeakerName, row.ResolutionStatus = "", "", "unresolved"
		}
	}
	for i := range bd.ActionOccurrences {
		if bd.ActionOccurrences[i].OccurrenceID == "" {
			bd.ActionOccurrences[i].OccurrenceID = fmt.Sprintf("%s_A%02d", scene.SceneID, i+1)
		}
	}
	for i := range bd.Elements {
		if bd.Elements[i].ElementID == "" {
			bd.Elements[i].ElementID = stableID("el_", scene.SceneID+"_"+bd.Elements[i].Name)
		}
		if bd.Elements[i].Basis == "proposed" {
			return calls, fmt.Errorf("proposed is not a story fact")
		}
	}
	analysis := &SceneAnalysis{ArtifactID: "SCENE_ANALYSIS_" + scene.SceneID, ArtifactVersion: pipe.VersionID, SceneID: scene.SceneID,
		DramaticFunction: draft.DramaticFunction, EntryState: draft.EntryState, ExitState: draft.ExitState, Confidence: draft.Confidence, OpenQuestions: draft.OpenQuestions, ReviewStatus: ReviewPending}
	for i, beat := range draft.Beats {
		beat.ArtifactVersion, beat.BeatID, beat.Interpretive = pipe.VersionID, fmt.Sprintf("%s_B%02d", scene.SceneID, i+1), true
		analysis.Beats = append(analysis.Beats, beat)
	}
	if pipe.SceneArtifacts == nil {
		pipe.SceneArtifacts = map[string]*SceneArtifact{}
	}
	pipe.SceneArtifacts[scene.SceneID] = &SceneArtifact{SceneID: scene.SceneID, Breakdown: bd, Analysis: analysis, ReviewStatus: ReviewPending}
	mergePropsFromBreakdown(pipe, bd)
	return 0, nil
}

func RunStoryAudit(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, on StageProgressFn) (int, error) {
	emit(on, StageStoryReview, "", "story_review", 48)
	user := storyAuditPrompt(pipe)
	data, calls, err := invokeJSON(ctx, llm, model, "You are an independent whole-story editor and semantic auditor. Check story facts AND entity registry field ownership: identity_baseline must be pure role/relationship, visual_identity pure durable appearance, looks pure wardrobe/styling, locations unpopulated environment. Flag any narrative action, scene, wardrobe, or environment leakage with precise field paths. Return an issues array with repairable findings. Use [] only when evidence supports approval.", appendRunInstruction(ctx, user), StageStoryReview, tokenBudget(4000), nil)
	if err != nil {
		return calls, err
	}
	pipe.StoryReview = &StoryReview{ArtifactID: "STORY_REVIEW_" + pipe.VersionID, VersionID: pipe.VersionID, Issues: auditIssues(data, "STORY"), Reviewed: true, ReviewStatus: ReviewPending}
	// Deterministic continuity state is derived, never a second generation pass.
	pipe.Continuity = &ContinuityReport{ArtifactID: "CONTINUITY_" + pipe.VersionID, ReviewStatus: ReviewPending, SceneStates: buildContinuitySceneStates(pipe)}
	ContinuitySeed(pipe)
	if err := ReviewContinuityDeterministic(pipe); err != nil {
		return calls, err
	}
	return calls, nil
}

func buildContinuitySceneStates(pipe *ScriptPipeline) []ContinuityState {
	var states []ContinuityState
	for _, scene := range pipe.SceneIndex {
		st := ContinuityState{SceneID: scene.SceneID, CharacterLookIDs: map[string]string{}, CharacterStates: map[string]string{}, PropHolderIDs: map[string]string{}, PropStates: map[string]string{}}
		if art := pipe.SceneArtifacts[scene.SceneID]; art != nil && art.Breakdown != nil {
			st.StoryDay, st.StoryTime = art.Breakdown.StoryDay, art.Breakdown.StoryTime
			st.LocationID, st.LocationLookID = art.Breakdown.LocationID, art.Breakdown.LocationLookID
			for _, name := range art.Breakdown.CastPresent {
				if c := characterByName(pipe, name); c != nil {
					st.CharacterLookIDs[c.CharacterID] = defaultLookID(c.CharacterID, c.Looks)
				}
			}
		}
		states = append(states, st)
	}
	return states
}

func RunSceneDirection(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, scene SceneIndexEntry, opts ProcessOpts, on StageProgressFn) (int, error) {
	emit(on, StageDirectionScenes, scene.SceneID, "scene_direction", 70)
	art := pipe.SceneArtifacts[scene.SceneID]
	if art == nil || art.Breakdown == nil || art.Analysis == nil {
		return 0, fmt.Errorf("scene skeleton %s missing", scene.SceneID)
	}
	user := sceneDirectionPrompt(pipe, scene, opts)
	data, calls, err := invokeJSON(ctx, llm, model, SceneDirectionSystem, appendRunInstruction(ctx, user), StageDirectionScenes+"_"+scene.SceneID, tokenBudget(14000), func(data map[string]any) error {
		if len(asMaps(data["shot_designs"])) == 0 {
			return fmt.Errorf("shot_designs required")
		}
		if len(asMaps(data["generation_packages"])) == 0 {
			return fmt.Errorf("generation_packages required")
		}
		return nil
	})
	if err != nil {
		return calls, err
	}
	var draft SceneDirectionDTO
	if err := decodeDTO(data, &draft); err != nil {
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
	return calls, nil
}

func ApplySceneDirection(pipe *ScriptPipeline, sceneID string, draft SceneDirectionDTO, opts ProcessOpts) ([]ShotListItem, []GenerationPackage, error) {
	art := pipe.SceneArtifacts[sceneID]
	if art == nil || art.Analysis == nil || art.Breakdown == nil {
		return nil, nil, fmt.Errorf("locked scene skeleton required")
	}
	validBeats := map[string]bool{}
	for _, b := range art.Analysis.Beats {
		validBeats[b.BeatID] = true
	}
	execByShot := map[string]ShotExecutionDTO{}
	for _, ex := range draft.ShotExecution {
		execByShot[ex.ShotID] = ex
	}
	packByShot := map[string]GenerationPackage{}
	for _, pack := range draft.GenerationPackages {
		packByShot[pack.ShotID] = pack
	}
	var shots []ShotListItem
	var packs []GenerationPackage
	seen := map[string]bool{}
	for i, sh := range draft.ShotDesigns {
		sh.SceneID, sh.ArtifactVersion, sh.Basis, sh.ReviewStatus = sceneID, pipe.VersionID, "proposed", ReviewPending
		sh.ShotID = fmt.Sprintf("%s_SH%02d", sceneID, i+1) // server-owned stable ID
		if seen[sh.ShotID] {
			return nil, nil, fmt.Errorf("duplicate shot ID %s", sh.ShotID)
		}
		seen[sh.ShotID] = true
		for _, id := range sh.SourceBeatIDs {
			if !validBeats[id] {
				return nil, nil, fmt.Errorf("shot %s references unknown beat %s", sh.ShotID, id)
			}
		}
		sh.DurationSec = durationOr(sh.DurationSec, durationOr(opts.SegmentDurationSec, 8))
		if sh.DurationSec <= 0 {
			return nil, nil, fmt.Errorf("shot %s invalid duration", sh.ShotID)
		}
		normalizeShotDesignAliases(art, &sh)
		for _, id := range sh.SourceBeatIDs {
			if !validBeats[id] {
				return nil, nil, fmt.Errorf("shot %s references unknown beat %s", sh.ShotID, id)
			}
		}
		sh.DialogueLines = dialogueLinesFromResponse(pipe, art.Breakdown, dialogueLineMaps(sh.DialogueLines), sh.Dialogue)
		sh.Dialogue = strings.Join(dialogueTexts(sh.DialogueLines), "\n")
		ex, ok := execByShot[sh.ShotID]
		if !ok { // the model's temporary shot ID may differ; positional association is deterministic.
			if i >= len(draft.ShotExecution) {
				return nil, nil, fmt.Errorf("shot %s missing execution", sh.ShotID)
			}
			ex = draft.ShotExecution[i]
		}
		normalizeShotExecutionAliases(&ex, &sh)
		sh.PerformancePlans = parsePerformancePlans(sh, performancePlanMaps(ex.PerformancePlans))
		sh.Lighting = ex.Lighting
		if sh.Lighting == nil {
			return nil, nil, fmt.Errorf("shot %s missing lighting", sh.ShotID)
		}
		mode := ex.Audio.Mode
		if !validAudioMode(mode) {
			if len(sh.DialogueLines) > 0 {
				mode = "native_audio"
			} else {
				mode = "silent"
			}
		}
		sh.AudioPlan = &AudioPlan{Mode: mode, Ambience: ex.Audio.Ambience, Dialogue: sh.DialogueLines}
		if len(sh.DialogueLines) == 0 && strings.TrimSpace(ex.Audio.Ambience) == "" {
			sh.AudioPlan.Mode = "silent"
		}
		applyShotContinuityBindings(pipe, &sh)
		pack, ok := packByShot[sh.ShotID]
		if !ok {
			if i >= len(draft.GenerationPackages) {
				return nil, nil, fmt.Errorf("shot %s missing generation package", sh.ShotID)
			}
			pack = draft.GenerationPackages[i]
		}
		if strings.TrimSpace(pack.StartVisual) == "" {
			pack.StartVisual = pack.KeyframePrompt
		}
		if strings.TrimSpace(pack.KeyframePrompt) == "" {
			pack.KeyframePrompt = pack.StartVisual
		}
		normalizeGenerationPackageAliases(&pack)
		if strings.TrimSpace(pack.VideoPrompt) == "" || strings.TrimSpace(pack.EndVisual) == "" {
			return nil, nil, fmt.Errorf("shot %s incomplete start/end/video prompts", sh.ShotID)
		}
		pack.PackageID, pack.ShotID, pack.SceneID, pack.ArtifactVersion, pack.ReviewStatus = "GP_"+sh.ShotID, sh.ShotID, sceneID, pipe.VersionID, ReviewPending
		pack.CharacterIDs, pack.LookIDs = nil, nil
		for _, bind := range sh.CastBindings {
			pack.CharacterIDs = append(pack.CharacterIDs, bind.CharacterID)
			pack.LookIDs = append(pack.LookIDs, bind.LookID)
		}
		pack.LocationID, pack.LocationLookID = sh.LocationID, sh.LocationLookID
		normalizeShotExecutionIR(&sh, pack)
		sh.PlanVersion = pipe.VersionID
		hash, err := ShotArtifactManifestHash(sh)
		if err != nil {
			return nil, nil, err
		}
		sh.InputManifestHash = hash
		shots, packs = append(shots, sh), append(packs, pack)
	}
	covered := map[string]bool{}
	for _, sh := range shots {
		for _, id := range sh.SourceBeatIDs {
			covered[id] = true
		}
	}
	for _, b := range art.Analysis.Beats {
		if !covered[b.BeatID] {
			return nil, nil, fmt.Errorf("scene %s beat %s not covered", sceneID, b.BeatID)
		}
	}
	return shots, packs, nil
}

func RunDirectionAudit(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, on StageProgressFn) (int, error) {
	user := directionAuditPrompt(pipe)
	data, calls, err := invokeJSON(ctx, llm, model, "You are an independent director reviewer. Return only actionable findings with artifact_id, field_path, severity and evidence. Do not propose new plot.", appendRunInstruction(ctx, user), StageDirectionReview, tokenBudget(4000), nil)
	if err != nil {
		return calls, err
	}
	pipe.AuditReport = &AuditReport{ArtifactID: "DIRECTION_REVIEW_" + pipe.VersionID, SourceVersionID: pipe.VersionID, Issues: auditIssues(data, "DIR"), ReviewStatus: ReviewPending}
	return calls, nil
}

func sceneSkeletonPrompt(pipe *ScriptPipeline, scene SceneIndexEntry) string {
	return fmt.Sprintf("Global skeleton:\n%s\nScene source and IDs:\n%s\nContinuity state:\n%s\nReturn SceneSkeletonDTO.%s", mustJSON(map[string]any{"story": pipe.StoryMap, "global_beats": pipe.GlobalBeats, "registry": pipe.EntityRegistry}), mustJSON(map[string]any{"scene": scene, "numbered_text": numberedSlice(pipe.SourceDocument.Lines, scene.SourceStartLine, scene.SourceEndLine)}), formatCurrentSceneState(pipe, scene.SceneID), localeBlock(pipe.Locale))
}

func sceneDirectionPrompt(pipe *ScriptPipeline, scene SceneIndexEntry, opts ProcessOpts) string {
	return fmt.Sprintf("Story lock: %s\nLocked global story:\n%s\nLocked scene facts and beats:\n%s\nExisting catalog and visual proposals:\n%s\nSource:\n%s\nDuration target %.1fs; preferred shot %.1fs; maximum %.1fs.%s", pipe.StoryLockHash, mustJSON(pipe.StoryMap), mustJSON(pipe.SceneArtifacts[scene.SceneID]), mustJSON(map[string]any{"registry": pipe.EntityRegistry, "visual_designs": pipe.VisualDesigns}), numberedSlice(pipe.SourceDocument.Lines, scene.SourceStartLine, scene.SourceEndLine), durationOr(opts.TargetDurationSec, 60), durationOr(opts.SegmentDurationSec, 8), durationOr(opts.MaxClipSec, 15), localeBlock(pipe.Locale))
}

func storyAuditPrompt(pipe *ScriptPipeline) string {
	return fmt.Sprintf("Independently review the complete story for occurrence grounding, dialogue/speaker consistency, whole-story coherence, cross-scene state, and entity semantic ownership. Review the FULL entity registry, including every character identity_baseline, visual_identity, looks, and every location. Flag narrative actions, current objectives, temporary states, clothing, environment, props, or scene content that leaked into the wrong field. Return findings only, each with artifact_id, field_path, severity, evidence_quote, problem, repair_instruction. Use CHARACTER_<character_id> and entity_registry.characters[N].<field> paths for identity/look issues; use LOCATION_<location_id> for location issues. Do not approve by repeating generation rationale.\n%s\nSource:\n%s\nStory:\n%s\nEntity registry:\n%s%s", entitySemanticOwnershipContract, pipe.SourceDocument.NumberedText, mustJSON(map[string]any{"global": pipe.StoryMap, "scenes": pipe.SceneArtifacts, "global_beats": pipe.GlobalBeats}), mustJSON(pipe.EntityRegistry), localeBlock(pipe.Locale))
}

func directionAuditPrompt(pipe *ScriptPipeline) string {
	return fmt.Sprintf("Independently review only production risks: beat coverage, timing capacity, space/camera/performance conflict, audio mode, static frame vs dynamic video boundary and environment-only locations. Return path-scoped issues; do not change locked story.\nStory lock: %s\nShots:\n%s\nPackages:\n%s%s", pipe.StoryLockHash, mustJSON(pipe.ShotList), mustJSON(pipe.GenPackages), localeBlock(pipe.Locale))
}

func mustJSON(v any) []byte { raw, _ := json.Marshal(v); return raw }
func durationOr(value, fallback float64) float64 {
	if value > 0 {
		return value
	}
	return fallback
}

// decodeDTO maps a model JSON object onto a contract DTO. Models routinely add
// fields the contract does not define (e.g. "catalog_refs"); those are pruned so
// a harmless extra key cannot kill a run, while real type mismatches and missing
// required fields (validated by the stage itself) still fail loud.
// rawDialogueRow returns the model's untrimmed dialogue row so alternate keys
// (quote/line/utterance) survive contract decoding and can be resolved.
func rawDialogueRow(data map[string]any, index int) map[string]any {
	rows := asMaps(data["dialogue_occurrences"])
	if index < 0 || index >= len(rows) {
		return nil
	}
	return rows[index]
}

// resolveOccurrenceText recovers the exact script text for a dialogue
// occurrence. The contract requires verbatim wording, so model-supplied quotes,
// line numbers and source lines are all resolved back against the script.
func resolveOccurrenceText(pipe *ScriptPipeline, scene SceneIndexEntry, ev *Evidence, raw map[string]any) string {
	var candidates []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			candidates = append(candidates, s)
		}
	}
	if raw != nil {
		for _, key := range []string{"quote", "exact_text", "text_exact", "utterance", "line", "dialogue", "speech", "content"} {
			add(asString(raw[key]))
		}
	}
	if ev != nil {
		add(ev.Quote)
	}
	if line := sourceLineText(pipe, scene, ev, raw); line != "" {
		add(line)
	}
	for _, cand := range candidates {
		// Prefer the model's dialogue-only quote when it appears verbatim: the
		// surrounding narration plus “” punctuation stays out of the speech text.
		if verbatimInScene(pipe, scene, cand) {
			return cand
		}
	}
	for _, cand := range candidates {
		if line := findSourceLine(pipe, scene, cand); line != "" {
			return line
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

// verbatimInScene reports whether text appears byte-for-byte inside the scene's
// source lines, which is the Gate 1 evidence requirement.
func verbatimInScene(pipe *ScriptPipeline, scene SceneIndexEntry, text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	return strings.Contains(sceneSourceText(pipe, scene), text)
}

// sceneSourceText joins the numbered script lines covered by one scene.
func sceneSourceText(pipe *ScriptPipeline, scene SceneIndexEntry) string {
	lines := pipe.SourceDocument.Lines
	start, end := scene.SourceStartLine, scene.SourceEndLine
	if start <= 0 {
		start = 1
	}
	if end <= 0 || end > len(lines) {
		end = len(lines)
	}
	return strings.Join(lines[start-1:end], "\n")
}

// sourceLineText extracts the raw script lines referenced by evidence (or model
// supplied line numbers) when they fall inside the scene.
func sourceLineText(pipe *ScriptPipeline, scene SceneIndexEntry, ev *Evidence, raw map[string]any) string {
	start, end := 0, 0
	if ev != nil {
		start, end = ev.SourceStartLine, ev.SourceEndLine
	}
	if start == 0 && raw != nil {
		start = asInt(raw["source_start_line"])
		end = asInt(raw["source_end_line"])
	}
	lines := pipe.SourceDocument.Lines
	if start <= 0 || start > len(lines) {
		return ""
	}
	if end < start {
		end = start
	}
	if end > len(lines) {
		end = len(lines)
	}
	var parts []string
	for i := start; i <= end; i++ {
		if s := strings.TrimSpace(lines[i-1]); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "")
}

// findSourceLine returns the script line that contains the candidate text, so
// the stored occurrence keeps the script's exact wording.
func findSourceLine(pipe *ScriptPipeline, scene SceneIndexEntry, candidate string) string {
	if i := findSourceLineIndex(pipe, scene, candidate); i > 0 {
		return strings.TrimSpace(pipe.SourceDocument.Lines[i-1])
	}
	return ""
}

// findSourceLineIndex returns the 1-based source line index holding the
// candidate text inside the scene bounds, or 0 when the scene does not contain it.
func findSourceLineIndex(pipe *ScriptPipeline, scene SceneIndexEntry, candidate string) int {
	want := normalizeMatchText(candidate)
	if want == "" {
		return 0
	}
	start, end := scene.SourceStartLine, scene.SourceEndLine
	lines := pipe.SourceDocument.Lines
	if start <= 0 {
		start = 1
	}
	if end <= 0 || end > len(lines) {
		end = len(lines)
	}
	for i := start; i <= end && i <= len(lines); i++ {
		line := strings.TrimSpace(lines[i-1])
		if line == "" {
			continue
		}
		got := normalizeMatchText(line)
		if got == want || strings.Contains(got, want) || strings.Contains(want, got) {
			return i
		}
	}
	return 0
}

// anchorOccurrenceEvidence rewrites occurrence evidence so its quote is the
// exact stored text and its line bounds cover the paragraph that contains it.
// Gate 1 compares text and quote byte-for-byte, so model paraphrases or quote
// punctuation wrapping the dialogue would otherwise block approval.
func anchorOccurrenceEvidence(pipe *ScriptPipeline, scene SceneIndexEntry, ev *Evidence, text string) *Evidence {
	text = strings.TrimSpace(text)
	if text == "" {
		return ev
	}
	lines := pipe.SourceDocument.Lines
	start, end := scene.SourceStartLine, scene.SourceEndLine
	if start <= 0 {
		start = 1
	}
	if end <= 0 || end > len(lines) {
		end = len(lines)
	}
	for i := start; i <= end && i <= len(lines); i++ {
		if strings.Contains(lines[i-1], text) {
			return &Evidence{SourceStartLine: i, SourceEndLine: i, Quote: text}
		}
	}
	// Speech interrupted by narration on one line: the concatenation of the
	// quoted spans equals the stored text, so anchor the quote to that line.
	for i := start; i <= end && i <= len(lines); i++ {
		if interruptedDialogueMatches(lines[i-1], text) {
			return &Evidence{SourceStartLine: i, SourceEndLine: i, Quote: text}
		}
	}
	if idx := findSourceLineIndex(pipe, scene, text); idx > 0 {
		return &Evidence{SourceStartLine: idx, SourceEndLine: idx, Quote: text}
	}
	if ev == nil {
		return nil
	}
	if strings.TrimSpace(ev.Quote) == "" {
		ev.Quote = text
	}
	return ev
}

func normalizeMatchText(s string) string {
	r := strings.NewReplacer(" ", "", "\u3000", "", "\n", "", "\r", "", "\t", "", "\"", "", "“", "", "”", "", "「", "", "」", "", "『", "", "』", "", "：", "", ":", "")
	return r.Replace(strings.TrimSpace(s))
}

func decodeDTO(data map[string]any, target any) error {
	pruned := pruneToContract(data, reflect.TypeOf(target))
	raw, err := json.Marshal(pruned)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("generation contract mismatch: %w", err)
	}
	return nil
}

// pruneToContract strips keys the DTO does not declare, recursively following
// the target type. Unknown struct fields are dropped; declared fields keep their
// raw value so type validation still happens in the decoder.
func pruneToContract(value any, target reflect.Type) any {
	for target != nil && target.Kind() == reflect.Pointer {
		target = target.Elem()
	}
	if target == nil {
		return value
	}
	switch target.Kind() {
	case reflect.Struct:
		obj, ok := value.(map[string]any)
		if !ok {
			// A scalar where an object is expected carries the evidence quote.
			if s, isStr := coerceString(value); isStr && hasJSONField(target, "quote") {
				return map[string]any{"quote": s}
			}
			// Arrays where a single object is expected: a one-item array is just a
			// wrapper, and a scalar list becomes the struct's quote/evidence text.
			if arr, isArr := value.([]any); isArr {
				if len(arr) == 1 {
					return pruneToContract(arr[0], target)
				}
				if hasJSONField(target, "quote") {
					parts := make([]string, 0, len(arr))
					for _, item := range arr {
						if s, ok := coerceString(item); ok && strings.TrimSpace(s) != "" {
							parts = append(parts, s)
						}
					}
					if len(parts) > 0 {
						return map[string]any{"quote": strings.Join(parts, "\n")}
					}
				}
			}
			return value
		}
		fields := make(map[string]reflect.Type, target.NumField())
		for i := 0; i < target.NumField(); i++ {
			field := target.Field(i)
			if !field.IsExported() {
				continue
			}
			name := strings.Split(field.Tag.Get("json"), ",")[0]
			if name == "" {
				name = field.Name
			}
			if name == "-" {
				continue
			}
			fields[name] = field.Type
		}
		out := make(map[string]any, len(obj))
		for key, val := range obj {
			fieldType, known := fields[key]
			if !known {
				continue
			}
			out[key] = pruneToContract(val, fieldType)
		}
		return out
	case reflect.Slice, reflect.Array:
		items, ok := value.([]any)
		if !ok {
			// A single object where the contract expects a list is a common model
			// variance; wrap it instead of failing the whole run.
			if obj, isObj := value.(map[string]any); isObj {
				return []any{pruneToContract(obj, target.Elem())}
			}
			return value
		}
		out := make([]any, len(items))
		for i, item := range items {
			out[i] = pruneToContract(item, target.Elem())
		}
		return out
	case reflect.Map:
		obj, ok := value.(map[string]any)
		if !ok {
			return value
		}
		out := make(map[string]any, len(obj))
		for key, val := range obj {
			out[key] = pruneToContract(val, target.Elem())
		}
		return out
	case reflect.String:
		if s, ok := coerceString(value); ok {
			return s
		}
	case reflect.Bool:
		if b, ok := coerceBool(value); ok {
			return b
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if f, ok := coerceFloat(value); ok {
			return int64(f)
		}
	case reflect.Float32, reflect.Float64:
		if f, ok := coerceFloat(value); ok {
			return f
		}
	}
	return value
}

// coerceString flattens model scalar drift (object → text, number → text) so a
// descriptive field does not fail the contract. Structural fields keep failing.
func coerceString(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(v), true
	case map[string]any:
		for _, key := range []string{"text", "statement", "hypothesis", "question", "description", "content", "value", "summary", "name", "label"} {
			if s, ok := v[key].(string); ok && strings.TrimSpace(s) != "" {
				return s, true
			}
		}
		longest := ""
		for _, raw := range v {
			if s, ok := raw.(string); ok && len(s) > len(longest) {
				longest = s
			}
		}
		if strings.TrimSpace(longest) != "" {
			return longest, true
		}
	case []any:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := coerceString(item); ok && strings.TrimSpace(s) != "" {
				parts = append(parts, s)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "；"), true
		}
	default:
		// Any other numeric kind (Go-side ints, json.Number) renders as text.
		rv := reflect.ValueOf(value)
		switch rv.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return strconv.FormatInt(rv.Int(), 10), true
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return strconv.FormatUint(rv.Uint(), 10), true
		case reflect.Float32, reflect.Float64:
			return strconv.FormatFloat(rv.Float(), 'f', -1, 64), true
		}
	}
	return "", false
}

// hasJSONField reports whether a struct declares a JSON field by name.
func hasJSONField(target reflect.Type, name string) bool {
	for i := 0; i < target.NumField(); i++ {
		field := target.Field(i)
		if strings.Split(field.Tag.Get("json"), ",")[0] == name {
			return true
		}
	}
	return false
}

func coerceBool(value any) (bool, bool) {
	switch v := value.(type) {
	case bool:
		return v, true
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "yes", "y", "1", "是":
			return true, true
		case "false", "no", "n", "0", "否":
			return false, true
		}
	case float64:
		return v != 0, true
	}
	return false, false
}

func coerceFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "s")), 64); err == nil {
			return f, true
		}
	case bool:
		if v {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}
func dialogueLineMaps(lines []DialogueLine) []map[string]any {
	raw, _ := json.Marshal(lines)
	var out []map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}
func performancePlanMaps(plans []PerformancePlan) []map[string]any {
	raw, _ := json.Marshal(plans)
	var out []map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

// normalizeShotDesignAliases folds older flat shot-design keys (beat_ids, cast,
// props, dialogue_occurrence_ids, audio_mode, audio_notes) into the canonical
// fields. Aliases are cleared so persisted artifacts only carry one spelling.
func normalizeShotDesignAliases(art *SceneArtifact, sh *ShotListItem) {
	if art != nil && art.Analysis != nil && len(sh.SourceBeatIDs) == 0 && len(sh.AliasBeatIDs) > 0 {
		valid := map[string]bool{}
		for _, b := range art.Analysis.Beats {
			valid[b.BeatID] = true
		}
		for _, id := range sh.AliasBeatIDs {
			id = strings.TrimSpace(id)
			if id != "" && valid[id] {
				sh.SourceBeatIDs = append(sh.SourceBeatIDs, id)
			}
		}
	}
	if len(sh.CastBindings) == 0 && len(sh.AliasCast) > 0 {
		for _, bind := range sh.AliasCast {
			if strings.TrimSpace(bind.CharacterID) == "" {
				continue
			}
			sh.CastBindings = append(sh.CastBindings, bind)
		}
	}
	if len(sh.PropIDs) == 0 && len(sh.AliasProps) > 0 && art != nil && art.Breakdown != nil {
		for _, raw := range sh.AliasProps {
			if id := elementIDFor(raw, art.Breakdown.Elements); id != "" {
				sh.PropIDs = append(sh.PropIDs, id)
			}
		}
	}
	if len(sh.DialogueLines) == 0 && len(sh.AliasDialogueOccurrenceIDs) > 0 && art != nil && art.Breakdown != nil {
		wanted := map[string]bool{}
		for _, id := range sh.AliasDialogueOccurrenceIDs {
			wanted[strings.TrimSpace(id)] = true
		}
		for _, occ := range art.Breakdown.DialogueOccurrences {
			if !wanted[occ.OccurrenceID] || occ.SpeakerID == "" {
				continue
			}
			sh.DialogueLines = append(sh.DialogueLines, DialogueLine{
				OccurrenceID: occ.OccurrenceID, Text: occ.Text, SpeakerID: occ.SpeakerID, SpeakerName: occ.SpeakerName,
				Delivery: firstNonEmpty(occ.Visibility, "on_camera"), EstimatedSec: port.EstimateOmniDialogueSec(occ.Text),
			})
		}
	}
	sh.AliasBeatIDs, sh.AliasCast, sh.AliasProps = nil, nil, nil
	sh.AliasDialogueOccurrenceIDs, sh.AliasActionOccurrenceIDs = nil, nil
	sh.AliasAudioMode, sh.AliasAudioNotes = "", ""
}

// elementIDFor maps a model prop reference ("S001_E09 回执单") to a breakdown
// element ID. It never invents an ID when nothing matches.
func elementIDFor(raw string, elements []BreakdownElement) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, el := range elements {
		if el.ElementID == raw {
			return el.ElementID
		}
	}
	for _, el := range elements {
		if el.ElementID != "" && el.Name != "" && strings.Contains(raw, el.Name) {
			return el.ElementID
		}
	}
	return ""
}

// normalizeShotExecutionAliases merges flat execution drift into the structured
// lighting, performance and audio fields.
func normalizeShotExecutionAliases(ex *ShotExecutionDTO, sh *ShotListItem) {
	if ex.Lighting == nil {
		ex.Lighting = lightingFromAlias(ex.MotivatedLighting)
	}
	if len(ex.PerformancePlans) == 0 && (ex.Poses != "" || ex.Gaze != "" || ex.Expression != "" || ex.MicroActions != "" || len(ex.TimedActionBeats) > 0) {
		plan := PerformancePlan{StartPose: ex.Poses, GazeTarget: ex.Gaze, StartExpression: ex.Expression, HandPropAction: ex.MicroActions}
		if len(sh.CastBindings) > 0 {
			plan.CharacterID = sh.CastBindings[0].CharacterID
		}
		plan.ActionBeats = timedBeatsToActionBeats(ex.TimedActionBeats, sh.DurationSec)
		ex.PerformancePlans = []PerformancePlan{plan}
	}
	if !validAudioMode(ex.Audio.Mode) && validAudioMode(ex.AudioMode) {
		ex.Audio.Mode = ex.AudioMode
	}
	if strings.TrimSpace(ex.Audio.Ambience) == "" {
		ex.Audio.Ambience = strings.TrimSpace(sh.AliasAudioNotes)
	}
	ex.Poses, ex.Gaze, ex.Expression, ex.MicroActions = "", "", "", ""
	ex.TimedActionBeats, ex.MotivatedLighting, ex.AudioMode = nil, nil, ""
}

func lightingFromAlias(value any) *LightingPlan {
	switch v := value.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return &LightingPlan{MotivatedSource: strings.TrimSpace(v)}
	case map[string]any:
		plan := &LightingPlan{
			MotivatedSource: firstNonEmpty(asString(v["motivated_source"]), asString(v["source"])),
			Direction:       asString(v["direction"]),
			Quality:         asString(v["quality"]),
			Color:           asString(v["color"]),
			ContinuityRef:   asString(v["continuity_ref"]),
			Change:          asString(v["change"]),
		}
		if plan.MotivatedSource == "" && plan.Direction == "" && plan.Quality == "" && plan.Color == "" {
			return nil
		}
		return plan
	}
	return nil
}

// timedBeatsToActionBeats converts t-based beats into start/end windows.
func timedBeatsToActionBeats(beats []TimedActionBeatDTO, durationSec float64) []ActionBeat {
	if len(beats) == 0 {
		return nil
	}
	out := make([]ActionBeat, 0, len(beats))
	for _, b := range beats {
		start := b.StartSec
		if start <= 0 {
			start = b.T
		}
		end := b.EndSec
		if end <= start {
			end = start + 1
		}
		out = append(out, ActionBeat{StartSec: start, EndSec: end, Action: b.Action, MicroAction: b.MicroAction, Expression: b.Expression})
	}
	if durationSec > 0 && len(out) > 0 && out[len(out)-1].EndSec > durationSec {
		out[len(out)-1].EndSec = durationSec
	}
	return out
}

// normalizeGenerationPackageAliases folds start_frame/tail_frame/motion_camera/
// sound into the canonical prompt fields and clears the aliases.
func normalizeGenerationPackageAliases(pack *GenerationPackage) {
	if strings.TrimSpace(pack.StartVisual) == "" {
		pack.StartVisual = pack.StartFrame
	}
	if strings.TrimSpace(pack.EndVisual) == "" {
		pack.EndVisual = pack.TailFrame
	}
	if strings.TrimSpace(pack.VideoPrompt) == "" {
		pack.VideoPrompt = pack.MotionCamera
	}
	if strings.TrimSpace(pack.AudioPrompt) == "" {
		pack.AudioPrompt = pack.Sound
	}
	pack.StartFrame, pack.TailFrame, pack.MotionCamera, pack.Sound = "", "", "", ""
}
