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
	Logline       string `json:"logline"`
	Genre         string `json:"genre"`
	CoreConflict  string `json:"core_conflict"`
	Mood          string `json:"mood"`
	StyleAnchor   string `json:"style_anchor"`
	VisualStyleID string `json:"visual_style_id"`
	// DirectorProfileID is the chosen functional directing preset.
	DirectorProfileID string              `json:"director_profile_id,omitempty"`
	CharacterArc      string              `json:"character_arc"`
	Characters        []RegistryCharacter `json:"characters"`
	Locations         []RegistryLocation  `json:"locations"`
	GlobalBeats       []GlobalBeat        `json:"global_beats"`
	ContinuitySeed    string              `json:"continuity_seed,omitempty"`
	Hypotheses        []string            `json:"hypotheses,omitempty"`
	OpenQuestions     []string            `json:"open_questions,omitempty"`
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
	Space               *SceneSpace          `json:"scene_space,omitempty"`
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
const globalSkeletonShape = `{"logline":"","genre":"","core_conflict":"","mood":"","style_anchor":"","character_arc":"","characters":[{"character_id":"char_xxx","name":"","role":"protagonist|supporting|extra","basis":"explicit|implied|unknown","age_range":"","gender_presentation":"","identity_baseline":"","visual_identity":"","voice_manner":"","voice_preset_id":"","looks":[{"look_id":"","name":"","basis":"","description":""}]}],"locations":[{"location_id":"loc_xxx","name":"","body":"","looks":[{"look_id":"","name":"","basis":"","description":"","atmosphere":"","base_lighting":"","fixed_props":["permanent set dressing"],"spatial_anchors":["unpopulated spatial marker"]}]}],"global_beats":[{"beat_id":"GB01","scene_id":"S001","event":"","cause_ids":[]}],"continuity_seed":"","hypotheses":[""],"open_questions":[""]}`

const sceneSkeletonShape = `{"dramatic_function":"","entry_state":"","exit_state":"","confidence":"high|medium|low","open_questions":[""],"heading":"","int_ext":"INT|EXT","story_time":"","story_day":"","weather":"","location_id":"loc_xxx","location_look_id":"","scene_space":{"space_id":"sp_loc_xxx","location_id":"loc_xxx","name":"","units":"m","up_axis":"z","entities":[{"entity_id":"set_wall","name":"","kind":"wall","shape":"room_shell","position":{"x":0,"y":0,"z":0},"dimensions":{"x":1,"y":0.1,"z":2.5}}],"anchors":[{"anchor_id":"ground_origin","name":"地面原点","position":{"x":0,"y":0,"z":0}},{"anchor_id":"cam_station_a_wide","name":"A侧全景机位","position":{"x":0,"y":-2,"z":1.6}},{"anchor_id":"cam_station_a_ots","name":"A侧过肩机位","position":{"x":-0.8,"y":-1.2,"z":1.55}},{"anchor_id":"target_character_a","name":"人物甲目标","position":{"x":-0.5,"y":0,"z":1.2}},{"anchor_id":"target_character_b","name":"人物乙目标","position":{"x":0.5,"y":0,"z":1.2}},{"anchor_id":"mark_character_a","name":"人物甲站位","position":{"x":-0.5,"y":0,"z":0}},{"anchor_id":"mark_character_b","name":"人物乙站位","position":{"x":0.5,"y":0,"z":0}}]},"cast_present":["character name"],"mentioned_not_present":["character name"],"dialogue_occurrences":[{"occurrence_id":"S001_D01","speaker_id":"char_xxx","text":"verbatim script line","evidence":{"source_start_line":12,"source_end_line":12,"quote":"verbatim script line"},"visibility":"on_camera|offscreen|voiceover|unknown","parenthetical":""}],"action_occurrences":[{"occurrence_id":"S001_A01","character_id":"char_xxx","text":"","evidence":{"source_start_line":12,"source_end_line":12,"quote":""}}],"elements":[{"element_id":"","category":"prop|set_dressing|wardrobe|sfx|sound","name":"","basis":"explicit|implied|unknown","evidence":{"source_start_line":1,"source_end_line":1,"quote":""}}],"state_deltas":[{"entity_id":"","field":"look|character_state|prop_holder|prop_state","from":"","to":""}],"beats":[{"beat_id":"S001_B01","occurrence_ids":["S001_D01"],"source_event":"","beat_type":"setup|hook|turn|reveal|reaction|action|resolution","effect":"","source_start_line":1,"source_end_line":1}]}`

const entitySemanticOwnershipContract = `# Entity semantic ownership
These are cross-language semantic rules, not keyword filters. Judge meaning.
- identity_baseline: stable identity/function/relationship only. Never current actions, objectives, emotions, episode events, current location, clothing, or environmental description. Example: "网络安全工程师，主角的搭档" is valid; "正排查网络异常" and "在指挥中心" belong to scene facts, never this field.
- visual_identity: durable physical appearance only (build, face, hair when stable, distinguishing permanent features). Never current actions, clothing, temporary styling, accessories, background, lighting, camera, props, or set dressing.
- looks: episode/series wardrobe and styling state only. Keep clothing, hair changes, accessories, and temporary appearance changes here; never scene actions, location descriptions, or unrelated objects.
- locations: unpopulated environment description only. Never people, portraits, character actions, dialogue, or person-owned props. Set dressing belongs to the location only when it belongs to the place itself. Location looks may carry permanent facts: atmosphere, base_lighting, fixed_props (permanent fixtures only), spatial_anchors (unpopulated spatial markers). Temporary conditions (weather, puddles, moved props) belong to scene weather/set_dressing, never the location.
- No duplication across fields: if a fact belongs to looks or a scene, remove it from identity fields rather than paraphrasing it.
- If evidence does not support a field, leave it empty. Do not invent visual details to make a prompt richer.`

const visualDesignsShape = `"visual_designs":[{"entity_id":"char_xxx|loc_xxx","look_id":"","label":"","body":"","basis":"explicit|implied|unknown"}]`
const shotDesignsShape = `"shot_designs":[{"shot_id":"SH_S001_01","control_mode":"reference|keyframe","transition_in":{"kind":"hard_cut|cut_on_action|match_cut|insert|dissolve|fade|sound_bridge","continuity":"narrative|pixel_frame|pixel_video","motivation":"","group_merge":"forbid","handoff":""},"spatial_intent":{"space_id":"sp_xxx","camera_station_id":"existing camera station anchor","camera_target_id":"existing look target anchor","camera_end_station_id":"optional end station for a continuous move","lens_mm":35,"aspect_ratio":0.5625,"axis_from_ref":"character:char_xxx or anchor id","axis_to_ref":"character:char_yyy or anchor id","entry_marks":[{"character_id":"char_xxx","anchor_id":"existing mark","gaze_ref":"character:char_yyy or anchor id","hand_props":["el_xxx:left"]}],"exit_marks":[],"enters":["char_xxx"],"exits":[]},"proposals":[{"field_path":"lighting.color","value":"","level":"A|B","reason":""}],"narrative_purpose":"","shot_size":"wide|medium|close|extreme_close","shot_function":"establishing|narrative|dialogue|emotion|action|insert|long_take","camera_angle":"","camera_movement":"explicit movement or static","composition":"","duration_sec":6,"location_id":"loc_xxx","location_look_id":"","source_beat_ids":["S001_B01"],"cast_bindings":[{"character_id":"char_xxx","look_id":""}],"prop_ids":["el_xxx"],"start_state":"","end_state":"","visual_action":"","dialogue_lines":[{"occurrence_id":"S001_D01","text":"verbatim script line","speaker_id":"char_xxx","delivery":"on_camera|offscreen|reaction","start_sec":0,"end_sec":0}]}]`
const shotExecutionShape = `"shot_execution":[{"shot_id":"SH_S001_01","performance_plans":[{"character_id":"char_xxx","start_pose":"","end_pose":"","gaze_target":"","start_expression":"","end_expression":"","hand_prop_action":"","action_beats":[{"start_sec":0,"end_sec":1.5,"action":"","micro_action":"","expression":""}]}],"lighting":{"motivated_source":"","direction":"","quality":"","color":"","continuity_ref":"","change":""},"audio":{"mode":"native_audio|post_tts_lipsync_pending|silent","ambience":"","music_note":""}}]`
const generationPackagesShape = `"generation_packages":[{"shot_id":"SH_S001_01","keyframe_prompt":"","start_visual":"","end_visual":"","video_prompt":"","audio_prompt":"","negative_prompt":""}]`

// The direction contract is split so the shot list can be locked and validated
// BEFORE any execution prose is written. sceneDirectionShape is the union used
// when the applier assembles both halves.
const sceneShotDesignShape = "{" + shotDesignsShape + "}"
const sceneExecutionShape = "{" + shotExecutionShape + "," + generationPackagesShape + "}"
const sceneDirectionShape = "{" + visualDesignsShape + "," + shotDesignsShape + "," + shotExecutionShape + "," + generationPackagesShape + "}"

func applyGlobalSkeletonDraft(pipe *ScriptPipeline, draft *GlobalSkeletonDTO, roster *ExistingRoster) {
	styleAnchor := draft.StyleAnchor
	visualStyleID := strings.TrimSpace(draft.VisualStyleID)
	if style, ok := NormalizeVisualStyle(visualStyleID, styleAnchor); ok {
		visualStyleID = style.ID
		styleAnchor = style.Prompt
	}
	// A directing preset is a taste choice, not canon: an unrecognised id falls
	// back to the default profile instead of failing the story run.
	directorProfileID := "default"
	if profile, err := NormalizeDirectorProfile(draft.DirectorProfileID); err == nil {
		directorProfileID = profile.ID
	}
	pipe.StoryMap = &StoryMap{ArtifactID: "STORY_GLOBAL", ArtifactVersion: pipe.VersionID, Genre: draft.Genre, Logline: draft.Logline, CoreConflict: draft.CoreConflict, Mood: draft.Mood, StyleAnchor: styleAnchor, VisualStyleID: visualStyleID, DirectorProfileID: directorProfileID, CharacterArc: draft.CharacterArc, Hypotheses: draft.Hypotheses, OpenQuestions: draft.OpenQuestions, ReviewStatus: ReviewPending}
	pipe.GlobalBeats = draft.GlobalBeats
	pipe.EntityRegistry = &EntityRegistry{ArtifactVersion: pipe.VersionID, Characters: draft.Characters, Locations: draft.Locations}
	NormalizeEntityRegistry(pipe.EntityRegistry, NormalizeLocale(pipe.Locale))
	pipe.StoryMap.Characters, pipe.StoryMap.Locations = draft.Characters, draft.Locations
	RematchRegistryToExistingRoster(pipe, roster)
	NormalizeEntityRegistry(pipe.EntityRegistry, NormalizeLocale(pipe.Locale))
	pipe.StoryMap.Characters, pipe.StoryMap.Locations = pipe.EntityRegistry.Characters, pipe.EntityRegistry.Locations
}

func applySceneSkeletonDraft(pipe *ScriptPipeline, scene SceneIndexEntry, draft *SceneSkeletonDTO, data map[string]any) (int, error) {
	calls := 0
	bd := &SceneBreakdown{ArtifactID: "SCENE_BREAKDOWN_" + scene.SceneID, ArtifactVersion: pipe.VersionID, SceneID: scene.SceneID, Heading: firstNonEmpty(draft.Heading, scene.Heading), IntExt: firstNonEmpty(draft.IntExt, scene.IntExt), StoryTime: firstNonEmpty(draft.StoryTime, scene.StoryTime),
		StoryDay: draft.StoryDay, Weather: draft.Weather, LocationID: draft.LocationID, LocationLookID: draft.LocationLookID,
		CastPresent: draft.CastPresent, MentionedNotPresent: draft.MentionedNotPresent, DialogueOccurrences: draft.DialogueOccurrences,
		ActionOccurrences: draft.ActionOccurrences, Elements: draft.Elements, StateDeltas: draft.StateDeltas, ReviewQuestions: draft.OpenQuestions, ReviewStatus: ReviewPending}
	if draft.Space != nil {
		space := *draft.Space
		space.LocationID = draft.LocationID
		space.SpaceID = "sp_" + draft.LocationID
		space.Units, space.UpAxis = "m", "z"
		if err := ValidateSceneSpace(space); err != nil {
			return calls, fmt.Errorf("scene %s scene_space: %w", scene.SceneID, err)
		}
		// One location owns one shared geometry. Later scenes at the same
		// location reuse the first valid proposal instead of forking the set.
		bd.SpaceID = space.SpaceID
		found := false
		for _, existing := range pipe.SceneSpaces {
			if existing.LocationID == space.LocationID {
				bd.SpaceID, found = existing.SpaceID, true
				break
			}
		}
		if !found {
			pipe.SceneSpaces = append(pipe.SceneSpaces, space)
		}
	}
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
			bd.Elements[i].ElementID = newEntityID("prp_")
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
					if look := defaultLookID(c.CharacterID, c.Looks); look != "" {
						st.CharacterLookIDs[c.CharacterID] = look
					}
				}
			}
		}
		states = append(states, st)
	}
	return states
}

// ValidateSceneDirectionDraft checks a draft against the locked scene beats
// before anything is applied. Beat coverage is a content contract: failing it
// inside the LLM validation callback gives the model a structured retry instead
// of failing the whole blueprint after a successful call.
func ValidateSceneDirectionDraft(pipe *ScriptPipeline, sceneID string, draft SceneDirectionDTO) error {
	art := pipe.SceneArtifacts[sceneID]
	if art == nil || art.Analysis == nil {
		return fmt.Errorf("locked scene skeleton required")
	}
	validBeats := map[string]bool{}
	for _, b := range art.Analysis.Beats {
		validBeats[b.BeatID] = true
	}
	if len(draft.ShotDesigns) == 0 {
		return fmt.Errorf("scene %s has no shots", sceneID)
	}
	if len(draft.ShotDesigns) > 60 {
		return fmt.Errorf("scene %s has %d shots; split the scene before generating a shot table this fragmented", sceneID, len(draft.ShotDesigns))
	}
	covered := map[string]bool{}
	for i, sh := range draft.ShotDesigns {
		if len(sh.SourceBeatIDs) == 0 {
			return fmt.Errorf("shot %d has no source_beat_ids", i+1)
		}
		candidate := sh
		candidate.SceneID = sceneID
		candidate.ShotID = fmt.Sprintf("%s_SH%02d", sceneID, i+1)
		sceneLocation := art.Breakdown.LocationID
		if candidate.LocationID == "" {
			candidate.LocationID = sceneLocation
		}
		if sceneLocation != "" && candidate.LocationID != sceneLocation {
			return fmt.Errorf("shot %d changes location from scene %s (%s) to %s; split the source scene instead of moving characters to another place", i+1, sceneID, sceneLocation, candidate.LocationID)
		}
		if shotRequiresSpatial(candidate) && candidate.SpatialIntent == nil {
			return fmt.Errorf("shot %d is multi-character, moving or action and requires spatial_intent with SceneSpace anchors", i+1)
		}
		if candidate.SpatialIntent != nil {
			// Spatial compile violations are repairable findings, not run-aborting
			// errors: the deterministic lint records them with a field path and the
			// draft→review→repair loop fixes gaze/framing before approval.
			_ = CompileShotSpatial(pipe, &candidate)
		}
		text := candidate.VisualAction + " " + candidate.Composition + " " + candidate.CameraMovement
		for _, token := range []string{"随后切至", "随后切到", "切换至", "切到", "切至", "交替近景", "近景交替", "正反打交替", "镜头交替"} {
			if strings.Contains(text, token) {
				return fmt.Errorf("shot %d contains an internal cut (%s); split it into separate editorial shots", i+1, token)
			}
		}
		for _, id := range sh.SourceBeatIDs {
			if !validBeats[id] {
				return fmt.Errorf("shot %d references unknown beat %s", i+1, id)
			}
			covered[id] = true
		}
	}
	for _, b := range art.Analysis.Beats {
		if !covered[b.BeatID] {
			return fmt.Errorf("scene %s beat %s not covered", sceneID, b.BeatID)
		}
	}
	return nil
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
		if strings.TrimSpace(sh.LocationID) == "" && art.Breakdown != nil {
			sh.LocationID = art.Breakdown.LocationID
		}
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
		controlMode, controlErr := NormalizeShotControlMode(sh.ControlMode)
		if controlErr != nil {
			return nil, nil, fmt.Errorf("shot %s: %w", sh.ShotID, controlErr)
		}
		sh.ControlMode = controlMode
		// Spatial violations are repairable findings (lintShotSpatialCompile), not
		// run-aborting errors; leave Spatial nil until the repair loop fixes intent.
		_ = CompileShotSpatial(pipe, &sh)
		if err := normalizeShotBlocking(pipe, &sh); err != nil {
			return nil, nil, fmt.Errorf("shot %s: %w", sh.ShotID, err)
		}
		// A pixel seam needs a predecessor in narrative order: either an earlier
		// shot in this scene or an earlier scene.
		hasPrevious := i > 0 || (len(pipe.SceneIndex) > 0 && sceneID != pipe.SceneIndex[0].SceneID)
		if err := applyShotSeam(&sh, hasPrevious); err != nil {
			return nil, nil, fmt.Errorf("shot %s: %w", sh.ShotID, err)
		}
		if err := normalizeShotProposals(&sh); err != nil {
			return nil, nil, fmt.Errorf("shot %s: %w", sh.ShotID, err)
		}
		if len(draft.ShotDesigns) > 20 {
			pipe.RuleFindings = append(pipe.RuleFindings, RuleFinding{
				FindingID: "RULE_SHOT_DENSITY_" + sceneID, Source: "rule", Severity: "minor", Action: ActionFixValue,
				ArtifactID: "SCENE_BREAKDOWN_" + sceneID, SceneID: sceneID, FieldPath: "shot_list", Category: "scene_shot_count_excessive",
				Problem:           fmt.Sprintf("scene %s uses %d shots; the recommended ceiling is 20", sceneID, len(draft.ShotDesigns)),
				RepairInstruction: "split the source scene upstream or combine continuous actions", NeedsLLM: false, Status: "open",
			})
		}
		for _, id := range sh.SourceBeatIDs {
			if !validBeats[id] {
				return nil, nil, fmt.Errorf("shot %s references unknown beat %s", sh.ShotID, id)
			}
		}
		sh.DialogueLines = dialogueLinesFromResponse(pipe, art.Breakdown, dialogueLineMaps(sh.DialogueLines), sh.Dialogue)
		sh.Dialogue = strings.Join(dialogueTexts(sh.DialogueLines), "\n")
		rawFunction := strings.TrimSpace(sh.ShotFunction)
		function, functionErr := NormalizeShotFunction(rawFunction)
		if functionErr != nil {
			return nil, nil, fmt.Errorf("shot %s: %w", sh.ShotID, functionErr)
		}
		if rawFunction == "" && len(sh.DialogueLines) > 0 {
			function = ShotFunctionDialogue
		}
		sh.ShotFunction = function
		// Enforce the editorial duration budget deterministically. The prompt
		// asks for it, but a weak model can still exceed it (for example a 6s
		// action shot); the budget is a product rule, not a suggestion.
		if lo, hi := ShotDurationBudget(function); hi > 0 {
			if sh.DurationSec < lo {
				sh.DurationSec = lo
			}
			if sh.DurationSec > hi {
				sh.DurationSec = hi
			}
		}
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
		sh.AudioPlan = &AudioPlan{Mode: mode, Ambience: ex.Audio.Ambience, MusicNote: ex.Audio.MusicNote, Dialogue: sh.DialogueLines}
		if len(sh.DialogueLines) == 0 && strings.TrimSpace(ex.Audio.Ambience) == "" {
			sh.AudioPlan.Mode = "silent"
		}
		// A bound ambience asset is a production decision, not LLM output:
		// carry it across direction regeneration of the same shot.
		if prev := shotByID(pipe, sh.ShotID); prev != nil && prev.AudioPlan != nil {
			sh.AudioPlan.AmbienceAssetRef = prev.AudioPlan.AmbienceAssetRef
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
	pipe.AuditReport = &AuditReport{ArtifactID: "DIRECTION_REVIEW_" + pipe.VersionID, SourceVersionID: pipe.VersionID, ContentHash: directionReviewContentHash(pipe), Issues: auditIssues(data, "DIR"), ReviewStatus: ReviewPending}
	return calls, nil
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
