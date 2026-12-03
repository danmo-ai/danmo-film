package scriptparse

// Provenance distinguishes source facts from production proposals. A proposal may
// enrich an artifact without ever being promoted to an explicit script fact.
type Provenance struct {
	Basis       string    `json:"basis"`
	Evidence    *Evidence `json:"evidence,omitempty"`
	GeneratedBy string    `json:"generated_by,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	AnchorRefs  []string  `json:"anchor_refs,omitempty"`
	PatchID     string    `json:"patch_id,omitempty"`
}

type ProposedField struct {
	Path       string     `json:"path"`
	Value      string     `json:"value"`
	Provenance Provenance `json:"provenance"`
}

type DialogueOccurrence struct {
	OccurrenceID     string    `json:"occurrence_id"`
	SpeakerID        string    `json:"speaker_id,omitempty"`
	SpeakerName      string    `json:"speaker_name,omitempty"`
	Text             string    `json:"text"`
	Evidence         *Evidence `json:"evidence,omitempty"`
	Visibility       string    `json:"visibility,omitempty"` // on_camera|offscreen|voiceover|unknown
	Parenthetical    string    `json:"parenthetical,omitempty"`
	ResolutionStatus string    `json:"resolution_status,omitempty"` // resolved|unresolved
}

type ActionOccurrence struct {
	OccurrenceID string    `json:"occurrence_id"`
	CharacterID  string    `json:"character_id,omitempty"`
	Text         string    `json:"text"`
	Evidence     *Evidence `json:"evidence,omitempty"`
}

type SceneStateDelta struct {
	EntityID string    `json:"entity_id"`
	Field    string    `json:"field"` // look|character_state|prop_holder|prop_state
	From     string    `json:"from,omitempty"`
	To       string    `json:"to"`
	Evidence *Evidence `json:"evidence,omitempty"`
}

// VisualDesign contains production choices, not newly invented canon. Character
// and location fields are deliberately separate so rendering does not need text
// blacklists to keep people and wardrobe out of environment-only references.
type VisualDesign struct {
	DesignID        string          `json:"design_id"`
	EntityID        string          `json:"entity_id"`
	LookID          string          `json:"look_id,omitempty"`
	Kind            string          `json:"kind"` // character|location
	VisualIdentity  string          `json:"visual_identity,omitempty"`
	Hair            string          `json:"hair,omitempty"`
	Wardrobe        string          `json:"wardrobe,omitempty"`
	Accessories     string          `json:"accessories,omitempty"`
	Layout          string          `json:"layout,omitempty"`
	Atmosphere      string          `json:"atmosphere,omitempty"`
	BaseLighting    string          `json:"base_lighting,omitempty"`
	FixedProps      []string        `json:"fixed_props,omitempty"`
	SpatialAnchors  []string        `json:"spatial_anchors,omitempty"`
	ProposedFields  []ProposedField `json:"proposed_fields,omitempty"`
	ReviewStatus    string          `json:"review_status,omitempty"`
	ArtifactVersion string          `json:"artifact_version,omitempty"`
}

type PerformanceIntent struct {
	Emotion          string     `json:"emotion,omitempty"`
	ObservableAction string     `json:"observable_action,omitempty"`
	MicroAction      string     `json:"micro_action,omitempty"`
	GazeTarget       string     `json:"gaze_target,omitempty"`
	Provenance       Provenance `json:"provenance"`
}

type CameraMove struct {
	Type         string `json:"type"` // static|dolly_in|pan_left|pan_right|tilt_up|tilt_down|...
	StartFraming string `json:"start_framing,omitempty"`
	EndFraming   string `json:"end_framing,omitempty"`
	Subject      string `json:"subject,omitempty"`
}

type ActionBeat struct {
	StartSec    float64 `json:"start_sec"`
	EndSec      float64 `json:"end_sec"`
	Action      string  `json:"action,omitempty"`
	MicroAction string  `json:"micro_action,omitempty"`
	Expression  string  `json:"expression,omitempty"`
}

type PerformancePlan struct {
	CharacterID     string       `json:"character_id"`
	StartPose       string       `json:"start_pose,omitempty"`
	EndPose         string       `json:"end_pose,omitempty"`
	GazeTarget      string       `json:"gaze_target,omitempty"`
	StartExpression string       `json:"start_expression,omitempty"`
	EndExpression   string       `json:"end_expression,omitempty"`
	HandPropAction  string       `json:"hand_prop_action,omitempty"`
	ActionBeats     []ActionBeat `json:"action_beats,omitempty"`
	Provenance      Provenance   `json:"provenance"`
}

type LightingPlan struct {
	MotivatedSource string `json:"motivated_source,omitempty"`
	Direction       string `json:"direction,omitempty"`
	Quality         string `json:"quality,omitempty"`
	Color           string `json:"color,omitempty"`
	ContinuityRef   string `json:"continuity_ref,omitempty"`
	Change          string `json:"change,omitempty"`
}

type AudioPlan struct {
	Dialogue []DialogueLine `json:"dialogue,omitempty"`
	Ambience string         `json:"ambience,omitempty"`
	// AmbienceAssetRef binds a real Film audio asset for the ambience bed;
	// the prose description alone never synthesizes sound.
	AmbienceAssetRef string `json:"ambience_asset_ref,omitempty"`
	// MusicNote is the direction-layer BGM suggestion (mood/segment); the
	// actual music comes from a bound episode audio asset, never prose.
	MusicNote string `json:"music_note,omitempty"`
	Mode      string `json:"mode"` // native_audio|post_tts_lipsync_pending|silent
}
