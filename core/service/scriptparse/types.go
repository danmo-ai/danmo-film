package scriptparse

import "strings"

// ScriptPipeline is the single source of truth for multi-stage script breakdown.
type ScriptPipeline struct {
	SchemaVersion   string `json:"schema_version"`
	ContractVersion string `json:"contract_version"`
	ScriptID        string `json:"script_id"`
	VersionID       string `json:"version_id"`
	SourceHash      string `json:"source_hash"`
	Locale          string `json:"locale,omitempty"`
	// TargetDurationSec is the run-level episode runtime target. It lives on the
	// pipeline, not on StoryMap, because StoryMap is review-hashed story content:
	// writing a run option into it after the story bundle was finalized used to
	// invalidate the story revalidation and block blueprint approval.
	TargetDurationSec float64                   `json:"target_duration_sec,omitempty"`
	Title             string                    `json:"title,omitempty"`
	SourceDocument    *SourceDocument           `json:"source_document,omitempty"`
	SceneIndex        []SceneIndexEntry         `json:"scene_index,omitempty"`
	StoryMap          *StoryMap                 `json:"story_map,omitempty"`
	GlobalBeats       []GlobalBeat              `json:"global_beats,omitempty"`
	StoryReview       *StoryReview              `json:"story_review,omitempty"`
	StoryLockHash     string                    `json:"story_lock_hash,omitempty"`
	EntityRegistry    *EntityRegistry           `json:"entity_registry,omitempty"`
	VisualDesigns     []VisualDesign            `json:"visual_designs,omitempty"`
	SceneArtifacts    map[string]*SceneArtifact `json:"scene_artifacts,omitempty"`
	// SceneSpaces are the shared metric geometry for all shots on a location.
	SceneSpaces         []SceneSpace          `json:"scene_spaces,omitempty"`
	Continuity          *ContinuityReport     `json:"continuity_report,omitempty"`
	ContinuityBridge    *ContinuityBridge     `json:"continuity_bridge,omitempty"`
	EpisodeExit         *EpisodeExitState     `json:"episode_exit,omitempty"`
	ShotList            []ShotListItem        `json:"shot_list,omitempty"`
	GenPackages         []GenerationPackage   `json:"generation_packages,omitempty"`
	AuditReport         *AuditReport          `json:"audit_report,omitempty"`
	RuleFindings        []RuleFinding         `json:"rule_findings,omitempty"`
	Workflow            WorkflowState         `json:"workflow"`
	SceneChangeSet      []SceneChange         `json:"scene_change_set,omitempty"`
	ParseRunID          string                `json:"parse_run_id,omitempty"`
	LLMCalls            int                   `json:"llm_calls,omitempty"`
	Phases              []map[string]any      `json:"parse_phases,omitempty"`
	StageRuns           []StageRun            `json:"stage_runs,omitempty"`
	PendingRepairImpact string                `json:"pending_repair_impact,omitempty"`
	ArtifactRuns        []ArtifactRunManifest `json:"artifact_runs,omitempty"`
	SourcePath          string                `json:"source_path,omitempty"`
	ArtifactRoot        string                `json:"artifact_root,omitempty"`
	RepairRunID         string                `json:"repair_run_id,omitempty"`
	BundleRecords       []*BundleRecord       `json:"bundle_records,omitempty"`
	ReviewPatches       []RepairPatch         `json:"review_patches,omitempty"`
}

type StageRun struct {
	ID             string            `json:"id"`
	Stage          string            `json:"stage"`
	Status         string            `json:"status"`
	SceneIDs       []string          `json:"scene_ids,omitempty"`
	ShotIDs        []string          `json:"shot_ids,omitempty"`
	StartedAt      string            `json:"started_at"`
	FinishedAt     string            `json:"finished_at,omitempty"`
	LLMCalls       int               `json:"llm_calls,omitempty"`
	AutoRetries    int               `json:"auto_retries,omitempty"`
	InputVersions  map[string]string `json:"input_versions,omitempty"`
	OutputVersions map[string]string `json:"output_versions,omitempty"`
	PromptVersion  string            `json:"prompt_version,omitempty"`
	RawResponse    string            `json:"raw_response,omitempty"`
	RepairPatchIDs []string          `json:"repair_patch_ids,omitempty"`
	Error          string            `json:"error,omitempty"`
}

// RuleFinding is a deterministic lint result (separate from LLM continuity/audit issues).
type RuleFinding struct {
	FindingID         string `json:"finding_id"`
	Source            string `json:"source"`   // rule
	Severity          string `json:"severity"` // blocker|major|minor|info
	Action            string `json:"action"`   // fill_field|fix_value|add_element|remove|clamp_ref
	ArtifactID        string `json:"artifact_id,omitempty"`
	SceneID           string `json:"scene_id,omitempty"`
	FieldPath         string `json:"field_path,omitempty"`
	Problem           string `json:"problem"`
	RepairInstruction string `json:"repair_instruction,omitempty"`
	EvidenceQuote     string `json:"evidence_quote,omitempty"`
	SourceStartLine   int    `json:"source_start_line,omitempty"`
	SourceEndLine     int    `json:"source_end_line,omitempty"`
	SuggestedValue    any    `json:"suggested_value,omitempty"`
	NeedsLLM          bool   `json:"needs_llm"`
	Stage             string `json:"stage,omitempty"`
	ArtifactVersion   string `json:"artifact_version,omitempty"`
	Category          string `json:"category,omitempty"`
	Expected          string `json:"expected,omitempty"`
	Actual            string `json:"actual,omitempty"`
	RepairMode        string `json:"repair_mode,omitempty"` // local|llm_patch|manual|rerun
	Status            string `json:"status,omitempty"`      // open|resolved
}

// Repair action constants
const (
	ActionFillField  = "fill_field"
	ActionFixValue   = "fix_value"
	ActionAddElement = "add_element"
	ActionRemove     = "remove"
	ActionClampRef   = "clamp_ref"
)

type ArtifactStore interface {
	// PersistRun writes an immutable stage packet and returns the workspace index.
	PersistRun(pipe *ScriptPipeline, stage string, input, output any) (*ArtifactRunManifest, error)
	// PersistSource stores the authoritative source text for the pipeline version.
	PersistSource(pipe *ScriptPipeline) (string, error)
}

type ArtifactRunManifest struct {
	Stage          string            `json:"stage"`
	RunID          string            `json:"run_id"`
	Root           string            `json:"root"`
	InputPath      string            `json:"input_path"`
	OutputPath     string            `json:"output_path"`
	ReviewPath     string            `json:"review_path"`
	ManifestPath   string            `json:"manifest_path"`
	InputHash      string            `json:"input_hash"`
	OutputHash     string            `json:"output_hash"`
	PipelinePath   string            `json:"pipeline_path"`
	PipelineHash   string            `json:"pipeline_hash"`
	StartedAt      string            `json:"started_at,omitempty"`
	InputVersions  map[string]string `json:"input_versions,omitempty"`
	OutputVersions map[string]string `json:"output_versions,omitempty"`
}

type SourceDocument struct {
	Text         string   `json:"text"`
	NumberedText string   `json:"numbered_text"`
	Lines        []string `json:"lines"`
	UploadedAt   string   `json:"uploaded_at,omitempty"`
}

type SceneIndexEntry struct {
	SceneID           string `json:"scene_id"`
	SourceSceneNumber string `json:"source_scene_number,omitempty"`
	Heading           string `json:"heading"`
	IntExt            string `json:"int_ext,omitempty"`
	LocationText      string `json:"location_text,omitempty"`
	StoryTime         string `json:"story_time,omitempty"`
	SourceStartLine   int    `json:"source_start_line"`
	SourceEndLine     int    `json:"source_end_line"`
	SourceHash        string `json:"source_hash"`
	Synopsis          string `json:"synopsis,omitempty"`
	Text              string `json:"text,omitempty"`
}

type StoryMap struct {
	ArtifactID      string `json:"artifact_id,omitempty"`
	ArtifactVersion string `json:"artifact_version,omitempty"`
	Genre           string `json:"genre,omitempty"`
	Logline         string `json:"logline"`
	Mood            string `json:"mood,omitempty"`
	StyleAnchor     string `json:"style_anchor,omitempty"`
	VisualStyleID   string `json:"visual_style_id,omitempty"`
	// DirectorProfileID selects the functional directing preset (camera grammar,
	// pacing, cut discipline) injected into both direction passes.
	DirectorProfileID string `json:"director_profile_id,omitempty"`

	CoreConflict  string              `json:"core_conflict,omitempty"`
	CharacterArc  string              `json:"character_arc,omitempty"`
	Characters    []RegistryCharacter `json:"characters,omitempty"`
	Locations     []RegistryLocation  `json:"locations,omitempty"`
	Hypotheses    []string            `json:"hypotheses,omitempty"`
	OpenQuestions []string            `json:"open_questions,omitempty"`
	ReviewStatus  string              `json:"review_status,omitempty"`
}

type EntityRegistry struct {
	ArtifactVersion string              `json:"artifact_version,omitempty"`
	IDsAssigned     bool                `json:"ids_assigned,omitempty"`
	Characters      []RegistryCharacter `json:"characters,omitempty"`
	Locations       []RegistryLocation  `json:"locations,omitempty"`
	Props           []RegistryProp      `json:"props,omitempty"`
}

// DecisionReuse / DecisionCreate are Story Map bind decisions against existing_roster.
const (
	DecisionReuse  = "reuse"
	DecisionCreate = "create"
	ScopeSeries    = "series"
	ScopeEpisode   = "episode"
)

// ExistingRoster is the text-only cast/scene catalog passed into Story Map.
type ExistingRoster struct {
	Characters []ExistingCharacter `json:"characters,omitempty"`
	Scenes     []ExistingScene     `json:"scenes,omitempty"`
	Props      []ExistingProp      `json:"props,omitempty"`
}

type ExistingCharacter struct {
	ID string `json:"id"`
	// Scope records where this catalog entry lives (series library vs episode).
	// Reusing an episode-scoped entry must never promote it to series.
	Scope            string         `json:"scope,omitempty"`
	Name             string         `json:"name"`
	Aliases          []string       `json:"aliases,omitempty"`
	VisualIdentity   string         `json:"visual_identity,omitempty"`
	IdentityBaseline string         `json:"identity_baseline,omitempty"`
	Looks            []ExistingLook `json:"looks,omitempty"`
}

type ExistingScene struct {
	ID    string         `json:"id"`
	Scope string         `json:"scope,omitempty"`
	Name  string         `json:"name"`
	Looks []ExistingLook `json:"looks,omitempty"`
}
type ExistingLook struct {
	ID    string `json:"id"`
	Scope string `json:"scope,omitempty"`
	Label string `json:"label,omitempty"`
	Body  string `json:"body,omitempty"`
}

type ExistingProp struct {
	ID          string `json:"id"`
	Scope       string `json:"scope,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Category    string `json:"category,omitempty"`
}

// RegistryLook is one wardrobe (character) or environment (location) look from Story Map.
type RegistryLook struct {
	LookID         string `json:"look_id,omitempty"`
	Decision       string `json:"decision,omitempty"` // reuse|create
	ExistingLookID string `json:"existing_look_id,omitempty"`
	Scope          string `json:"scope,omitempty"` // series|episode
	Label          string `json:"label,omitempty"`
	Hair           string `json:"hair,omitempty"`
	Wardrobe       string `json:"wardrobe,omitempty"`
	Accessories    string `json:"accessories,omitempty"`
	Body           string `json:"body,omitempty"` // location env; also composed character body
	// Location environment facts (unpopulated, permanent only).
	Atmosphere       string   `json:"atmosphere,omitempty"`
	BaseLighting     string   `json:"base_lighting,omitempty"`
	FixedProps       []string `json:"fixed_props,omitempty"`
	SpatialAnchors   []string `json:"spatial_anchors,omitempty"`
	ReferenceAssetID string   `json:"reference_asset_id,omitempty"` // selected look/environment master only
	// CameraAnchorID and VisibleAnchorIDs describe the reference image's actual
	// viewpoint. A mismatched environment image is never used for this shot.
	CameraAnchorID   string   `json:"camera_anchor_id,omitempty"`
	VisibleAnchorIDs []string `json:"visible_anchor_ids,omitempty"`
}

type RegistryCharacter struct {
	CharacterID         string         `json:"character_id"`
	Decision            string         `json:"decision,omitempty"` // reuse|create
	ExistingCharacterID string         `json:"existing_character_id,omitempty"`
	Scope               string         `json:"scope,omitempty"` // series|episode
	Name                string         `json:"name"`
	Aliases             []string       `json:"aliases,omitempty"`
	Role                string         `json:"role,omitempty"` // protagonist|supporting|extra
	Basis               string         `json:"basis,omitempty"`
	AgeRange            string         `json:"age_range,omitempty"`
	GenderPresentation  string         `json:"gender_presentation,omitempty"`
	IdentityBaseline    string         `json:"identity_baseline,omitempty"`
	VisualIdentity      string         `json:"visual_identity,omitempty"`
	VoiceManner         string         `json:"voice_manner,omitempty"`
	VoiceID             string         `json:"voice_id,omitempty"` // stable voice identity / TTS profile
	VoicePresetID       string         `json:"voice_preset_id,omitempty"`
	VoiceDescription    string         `json:"voice_description,omitempty"`
	VoiceSampleAssetID  string         `json:"voice_sample_asset_id,omitempty"`
	PerformanceNotes    string         `json:"performance_notes,omitempty"`
	Looks               []RegistryLook `json:"looks,omitempty"`
	ReviewStatus        string         `json:"review_status,omitempty"`
}

type RegistryLocation struct {
	LocationID         string         `json:"location_id"`
	Decision           string         `json:"decision,omitempty"`
	ExistingLocationID string         `json:"existing_location_id,omitempty"`
	Scope              string         `json:"scope,omitempty"`
	Name               string         `json:"name"`
	Looks              []RegistryLook `json:"looks,omitempty"`
	Body               string         `json:"body,omitempty"` // environment description; normalized into Looks
	ReviewStatus       string         `json:"review_status,omitempty"`
}

type RegistryProp struct {
	ElementID         string   `json:"element_id"`
	Decision          string   `json:"decision,omitempty"`
	ExistingElementID string   `json:"existing_element_id,omitempty"`
	Scope             string   `json:"scope,omitempty"`
	OwnerEpisodeID    string   `json:"owner_episode_id,omitempty"`
	Name              string   `json:"name"`
	Description       string   `json:"description,omitempty"`
	Category          string   `json:"category,omitempty"` // prop|set_dressing|wardrobe|sfx|sound
	Basis             string   `json:"basis,omitempty"`
	SceneIDs          []string `json:"scene_ids,omitempty"`
	ReferenceAssetID  string   `json:"reference_asset_id,omitempty"` // optional visual reference; never required
	HolderCharacterID string   `json:"holder_character_id,omitempty"`
	ReviewStatus      string   `json:"review_status,omitempty"`
}

type Evidence struct {
	ScriptVersion   string `json:"script_version,omitempty"`
	SceneID         string `json:"scene_id,omitempty"`
	SourceStartLine int    `json:"source_start_line,omitempty"`
	SourceEndLine   int    `json:"source_end_line,omitempty"`
	Quote           string `json:"quote,omitempty"`
}

type BreakdownElement struct {
	ElementID        string    `json:"element_id"`
	Category         string    `json:"category"`
	Name             string    `json:"name"`
	Description      string    `json:"description,omitempty"`
	Basis            string    `json:"basis"` // explicit|implied|proposed|unknown
	Evidence         *Evidence `json:"evidence,omitempty"`
	ContinuityStates []string  `json:"continuity_states,omitempty"`
	ReviewStatus     string    `json:"review_status,omitempty"`
}

type SceneBreakdown struct {
	ArtifactID          string               `json:"artifact_id"`
	ArtifactVersion     string               `json:"artifact_version,omitempty"`
	SceneID             string               `json:"scene_id"`
	Heading             string               `json:"heading,omitempty"`
	IntExt              string               `json:"int_ext,omitempty"`
	StoryTime           string               `json:"story_time,omitempty"`
	LocationID          string               `json:"location_id,omitempty"` // physical place from EntityRegistry
	LocationLookID      string               `json:"location_look_id,omitempty"`
	SpaceID             string               `json:"space_id,omitempty"`
	StoryDay            string               `json:"story_day,omitempty"`
	Weather             string               `json:"weather,omitempty"`
	CastPresent         []string             `json:"cast_present,omitempty"`
	CastPresentIDs      []string             `json:"cast_present_ids,omitempty"`
	MentionedNotPresent []string             `json:"mentioned_not_present,omitempty"`
	Elements            []BreakdownElement   `json:"elements,omitempty"`
	DialogueOccurrences []DialogueOccurrence `json:"dialogue_occurrences,omitempty"`
	ActionOccurrences   []ActionOccurrence   `json:"action_occurrences,omitempty"`
	StateDeltas         []SceneStateDelta    `json:"state_deltas,omitempty"`
	ReviewQuestions     []string             `json:"review_questions,omitempty"`
	ReviewStatus        string               `json:"review_status,omitempty"`
}

type SceneBeat struct {
	ArtifactVersion string             `json:"artifact_version,omitempty"`
	BeatID          string             `json:"beat_id"`
	OccurrenceIDs   []string           `json:"occurrence_ids,omitempty"`
	Performance     *PerformanceIntent `json:"performance,omitempty"`
	SourceEvent     string             `json:"source_event"`
	BeatType        string             `json:"beat_type,omitempty"`
	Effect          string             `json:"effect,omitempty"`
	SourceStartLine int                `json:"source_start_line,omitempty"`
	SourceEndLine   int                `json:"source_end_line,omitempty"`
	Interpretive    bool               `json:"interpretive,omitempty"`
}

type SceneAnalysis struct {
	ArtifactID       string      `json:"artifact_id"`
	ArtifactVersion  string      `json:"artifact_version,omitempty"`
	SceneID          string      `json:"scene_id"`
	DramaticFunction string      `json:"dramatic_function,omitempty"`
	Beats            []SceneBeat `json:"beats,omitempty"`
	EntryState       string      `json:"entry_state,omitempty"`
	ExitState        string      `json:"exit_state,omitempty"`
	Deletability     string      `json:"deletability,omitempty"`
	Confidence       string      `json:"confidence,omitempty"`
	OpenQuestions    []string    `json:"open_questions,omitempty"`
	ReviewStatus     string      `json:"review_status,omitempty"`
}

type SceneArtifact struct {
	SceneID      string          `json:"scene_id"`
	Breakdown    *SceneBreakdown `json:"breakdown,omitempty"`
	Analysis     *SceneAnalysis  `json:"analysis,omitempty"`
	ReviewStatus string          `json:"review_status,omitempty"`
}

type ContinuityIssue struct {
	IssueID    string `json:"issue_id"`
	Severity   string `json:"severity"` // blocker|major|minor|info
	Action     string `json:"action,omitempty"`
	SceneID    string `json:"scene_id,omitempty"`
	FieldPath  string `json:"field_path,omitempty"`
	Problem    string `json:"problem"`
	Evidence   string `json:"evidence_quote,omitempty"`
	RepairHint string `json:"repair_instruction,omitempty"`
	Status     string `json:"status,omitempty"`
}

// ContinuityState is a deterministic per-scene snapshot of cast/prop/place state.
type ContinuityState struct {
	SceneID          string            `json:"scene_id"`
	StoryDay         string            `json:"story_day,omitempty"`
	StoryTime        string            `json:"story_time,omitempty"`
	LocationID       string            `json:"location_id,omitempty"`
	LocationLookID   string            `json:"location_look_id,omitempty"`
	CharacterLookIDs map[string]string `json:"character_look_ids,omitempty"` // character_id -> look_id
	CharacterStates  map[string]string `json:"character_states,omitempty"`   // injury / wet / etc.
	PropHolderIDs    map[string]string `json:"prop_holder_ids,omitempty"`    // prop_id -> character_id
	PropStates       map[string]string `json:"prop_states,omitempty"`
	EntryNotes       string            `json:"entry_notes,omitempty"`
	ExitNotes        string            `json:"exit_notes,omitempty"`
}

// EpisodeExitState is the approved structured handoff from one episode.
// Character/look/prop IDs remain stable across episodes.
type EpisodeExitState struct {
	SourceEpisodeID  string            `json:"source_episode_id,omitempty"`
	SourceVersionID  string            `json:"source_version_id,omitempty"`
	EndingSummary    string            `json:"ending_summary"`
	LocationID       string            `json:"location_id,omitempty"`
	LocationLookID   string            `json:"location_look_id,omitempty"`
	CharacterLookIDs map[string]string `json:"character_look_ids,omitempty"`
	CharacterStates  map[string]string `json:"character_states,omitempty"`
	PropHolderIDs    map[string]string `json:"prop_holder_ids,omitempty"`
	PropStates       map[string]string `json:"prop_states,omitempty"`
}

// ContinuityBridge is read-only context from the previous approved episode.
type ContinuityBridge struct {
	PreviousEpisodeID      string           `json:"previous_episode_id,omitempty"`
	PreviousEpisodeVersion string           `json:"previous_episode_version,omitempty"`
	CurrentEpisodeID       string           `json:"current_episode_id,omitempty"`
	PreviousEndingSummary  string           `json:"previous_ending_summary,omitempty"`
	ExitState              EpisodeExitState `json:"exit_state"`
}

func (b *ContinuityBridge) HasState() bool {
	return b != nil && (strings.TrimSpace(b.PreviousEndingSummary) != "" ||
		len(b.ExitState.CharacterLookIDs) > 0 || len(b.ExitState.CharacterStates) > 0 ||
		len(b.ExitState.PropHolderIDs) > 0 || len(b.ExitState.PropStates) > 0)
}

type ContinuityReport struct {
	ArtifactID       string              `json:"artifact_id"`
	MergeSuggestions []string            `json:"merge_suggestions,omitempty"`
	Issues           []ContinuityIssue   `json:"issues,omitempty"`
	CastMatrix       map[string][]string `json:"cast_matrix,omitempty"` // character_id -> scene_ids
	PropMatrix       map[string][]string `json:"prop_matrix,omitempty"`
	SceneStates      []ContinuityState   `json:"scene_states,omitempty"`
	ReviewStatus     string              `json:"review_status,omitempty"`
}

// ShotCastBinding binds an on-screen character to a specific look.
type ShotCastBinding struct {
	CharacterID string `json:"character_id"`
	LookID      string `json:"look_id,omitempty"`
	Name        string `json:"name,omitempty"` // display name
}

// DialogueLine is structured dialogue coverage for one shot.
type DialogueLine struct {
	OccurrenceID string  `json:"occurrence_id,omitempty"`
	Text         string  `json:"text"`
	SpeakerID    string  `json:"speaker_id,omitempty"`
	SpeakerName  string  `json:"speaker_name,omitempty"`
	StartSec     float64 `json:"start_sec,omitempty"`
	EndSec       float64 `json:"end_sec,omitempty"`
	Delivery     string  `json:"delivery,omitempty"` // on_camera|offscreen|reaction
	Performance  string  `json:"performance,omitempty"`
	VoiceID      string  `json:"voice_id,omitempty"`
	EstimatedSec float64 `json:"estimated_sec,omitempty"`
	AudioAssetID string  `json:"audio_asset_id,omitempty"`
}

type ShotListItem struct {
	ShotID           string   `json:"shot_id"`
	ArtifactVersion  string   `json:"artifact_version,omitempty"`
	SceneID          string   `json:"scene_id"`
	SourceBeatIDs    []string `json:"source_beat_ids,omitempty"`
	NarrativePurpose string   `json:"narrative_purpose,omitempty"`
	ShotSize         string   `json:"shot_size,omitempty"`
	// ShotFunction is the editorial job of the shot, which also bounds a sane
	// duration: establishing/insert/action are short, long_take is the exception.
	ShotFunction       string            `json:"shot_function,omitempty"`
	CameraAngle        string            `json:"camera_angle,omitempty"`
	CameraMovement     string            `json:"camera_movement,omitempty"`
	Composition        string            `json:"composition,omitempty"`
	CameraMove         *CameraMove       `json:"camera_move,omitempty"`
	Lighting           *LightingPlan     `json:"lighting,omitempty"`
	PerformancePlans   []PerformancePlan `json:"performance_plans,omitempty"`
	AudioPlan          *AudioPlan        `json:"audio_plan,omitempty"`
	VisualAction       string            `json:"visual_action,omitempty"`
	StartState         string            `json:"start_state,omitempty"`
	EndState           string            `json:"end_state,omitempty"`
	Dialogue           string            `json:"dialogue,omitempty"` // source dialogue text; DialogueLines carries delivery metadata
	DialogueLines      []DialogueLine    `json:"dialogue_lines,omitempty"`
	DurationSec        float64           `json:"duration_sec,omitempty"`
	ContinuityNotes    string            `json:"continuity_notes,omitempty"`
	Basis              string            `json:"basis,omitempty"`                // proposed
	CharactersOnScreen []string          `json:"characters_on_screen,omitempty"` // display names for the on-screen cast
	CastBindings       []ShotCastBinding `json:"cast_bindings,omitempty"`
	LocationID         string            `json:"location_id,omitempty"`
	LocationLookID     string            `json:"location_look_id,omitempty"`
	PropIDs            []string          `json:"prop_ids,omitempty"`
	PlanVersion        string            `json:"plan_version,omitempty"`
	InputManifestHash  string            `json:"input_manifest_hash,omitempty"`
	ReviewStatus       string            `json:"review_status,omitempty"`
	QualityTier        string            `json:"quality_tier,omitempty"` // A|B|C
	// ControlMode is the shot's generation conditioning. reference and keyframe
	// are director choices; continue_tail/extend_tail are DERIVED from
	// TransitionIn pixel continuity, never chosen independently.
	ControlMode string `json:"control_mode,omitempty"`
	// Blocking is the structured transient arrangement: screen side, facing,
	// gaze, hand props and camera axis. It makes adjacent-shot continuity
	// checkable instead of prose-only.
	Blocking      *ShotBlocking      `json:"blocking,omitempty"` // derived view; Spatial is authoritative
	SpatialIntent *ShotSpatialIntent `json:"spatial_intent,omitempty"`
	Spatial       *ShotSpatialPlan   `json:"spatial,omitempty"`
	// TransitionIn is the seam joining this shot to the previous one in
	// narrative order: editorial kind, continuity level, motivation and the
	// group-merge policy. Nil on the episode's first shot.
	TransitionIn *ShotTransition `json:"transition_in,omitempty"`
	// Proposals declares every direction-layer expansion beyond the locked
	// script: level A is production craft, level B is visible detail the script
	// does not state and must stay reviewable.
	Proposals []ShotProposal `json:"proposals,omitempty"`
	// Approved media bindings. These are Film asset IDs, not provider URLs.
	PreviewFrameAssetID string           `json:"preview_frame_asset_id,omitempty"`
	StartFrameAssetRef  string           `json:"start_frame_asset_ref,omitempty"`
	EndFrameAssetRef    string           `json:"end_frame_asset_ref,omitempty"`
	SourceVideoAssetRef string           `json:"source_video_asset_ref,omitempty"`
	ExecutionIR         *ShotExecutionIR `json:"execution_ir,omitempty"`

	// Model-drift aliases: accepted on input, normalized into the canonical
	// fields above and cleared before the shot is persisted.
	AliasBeatIDs               []string          `json:"beat_ids,omitempty"`
	AliasCast                  []ShotCastBinding `json:"cast,omitempty"`
	AliasProps                 []string          `json:"props,omitempty"`
	AliasDialogueOccurrenceIDs []string          `json:"dialogue_occurrence_ids,omitempty"`
	AliasActionOccurrenceIDs   []string          `json:"action_occurrence_ids,omitempty"`
	AliasAudioMode             string            `json:"audio_mode,omitempty"`
	AliasAudioNotes            string            `json:"audio_notes,omitempty"`
}

type GenerationPackage struct {
	PackageID       string   `json:"package_id"`
	ArtifactVersion string   `json:"artifact_version,omitempty"`
	ShotID          string   `json:"shot_id"`
	SceneID         string   `json:"scene_id,omitempty"`
	KeyframePrompt  string   `json:"keyframe_prompt,omitempty"`
	VideoPrompt     string   `json:"video_prompt,omitempty"`
	AudioPrompt     string   `json:"audio_prompt,omitempty"`
	NegativePrompt  string   `json:"negative_prompt,omitempty"`
	StartVisual     string   `json:"start_visual,omitempty"`
	EndVisual       string   `json:"end_visual,omitempty"`
	CharacterIDs    []string `json:"character_ids,omitempty"`
	LookIDs         []string `json:"look_ids,omitempty"` // parallel to character_ids when known
	LocationID      string   `json:"location_id,omitempty"`
	LocationLookID  string   `json:"location_look_id,omitempty"`
	PropIDs         []string `json:"prop_ids,omitempty"`
	ReviewItems     []string `json:"review_items,omitempty"`
	ReviewStatus    string   `json:"review_status,omitempty"`

	// Model-drift aliases: accepted on input, normalized into the canonical
	// prompt fields and cleared before the package is persisted.
	StartFrame   string `json:"start_frame,omitempty"`
	TailFrame    string `json:"tail_frame,omitempty"`
	MotionCamera string `json:"motion_camera,omitempty"`
	Sound        string `json:"sound,omitempty"`
}

type AuditIssue struct {
	IssueID           string `json:"issue_id"`
	Severity          string `json:"severity"`
	Action            string `json:"action,omitempty"`
	ArtifactID        string `json:"artifact_id,omitempty"`
	FieldPath         string `json:"field_path,omitempty"`
	Problem           string `json:"problem"`
	EvidenceQuote     string `json:"evidence_quote,omitempty"`
	RepairInstruction string `json:"repair_instruction,omitempty"`
	Status            string `json:"status,omitempty"`
}

type AuditReport struct {
	ArtifactID      string       `json:"artifact_id"`
	SourceVersionID string       `json:"source_version_id,omitempty"`
	ContentHash     string       `json:"content_hash,omitempty"`
	Issues          []AuditIssue `json:"issues,omitempty"`
	ReviewStatus    string       `json:"review_status,omitempty"`
}

type WorkflowState struct {
	Stage          string `json:"stage"`                     // source|story_scenes|story_review|direction_scenes|direction_review|blueprint|completed
	Status         string `json:"status"`                    // queued|running|awaiting_review|repairing|failed|completed
	AwaitingReview string `json:"awaiting_review,omitempty"` // blueprint only: one human confirmation binds both layers
	// Internal technical locks set together by the single blueprint approval;
	// they drive dependency invalidation, never separate human gates.
	FactsApproved bool   `json:"facts_approved"`
	ShotsApproved bool   `json:"shots_approved"`
	Error         string `json:"error,omitempty"`
}

type SceneChange struct {
	SceneID         string `json:"scene_id"`
	PreviousSceneID string `json:"previous_scene_id,omitempty"` // set when status=moved
	Status          string `json:"status"`                      // unchanged|modified|added|removed|moved
}

// Review statuses
const (
	ReviewPending       = "pending"
	ReviewApproved      = "approved"
	ReviewRejected      = "rejected"
	ReviewNeedsRevision = "needs_revision"
	ReviewObsolete      = "obsolete"
)

// Workflow stages: the single human checkpoint and the terminal state.
// Generation stages are declared in two_phase.go.
const (
	StageBlueprint = "blueprint"
	StageDone      = "completed"
)

const PipelineSchemaVersion = "4.0"
const SpatialSchemaVersion = "1.0"
const PromptContractVersion = "spatial-v1"

func CurrentPipelineContract() string {
	return PipelineSchemaVersion + ":" + SpatialSchemaVersion + ":" + PromptContractVersion
}
