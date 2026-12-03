package port

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
)

// v4 omni generation contracts. ShotGroup is the only video execution unit;
// Shot keeps narrative, cut points, lineage and EDL positioning. Controlled
// frame/extension semantics use explicit versioned references, not legacy
// inferred per-shot slots or untyped keyframe chains.

// GenerationSemantic is the production intent of one ShotGroup job.
type GenerationSemantic string

const (
	SemanticOmniMultishot  GenerationSemantic = "omni_multishot"  // Wan 3.0 / LTX 2.5 native audio+video multishot
	SemanticReferenceGroup GenerationSemantic = "reference_group" // Wan 3.0 / MiniMax H3 reference-constrained group
	SemanticAudioDriven    GenerationSemantic = "audio_driven"    // LTX 2.5 audio-to-video; audio length bounds the group
	SemanticKeyframedShot  GenerationSemantic = "keyframed_shot"  // one shot explicitly conditioned by start_frame and optional end_frame
	SemanticVideoExtend    GenerationSemantic = "video_extend"    // continue one explicit source_video
)

func ParseGenerationSemantic(raw string) (GenerationSemantic, error) {
	switch GenerationSemantic(strings.ToLower(strings.TrimSpace(raw))) {
	case SemanticOmniMultishot:
		return SemanticOmniMultishot, nil
	case SemanticReferenceGroup:
		return SemanticReferenceGroup, nil
	case SemanticAudioDriven:
		return SemanticAudioDriven, nil
	case SemanticKeyframedShot:
		return SemanticKeyframedShot, nil
	case SemanticVideoExtend:
		return SemanticVideoExtend, nil
	default:
		return "", fmt.Errorf("unknown generation semantic %q; v4 accepts omni_multishot, reference_group, audio_driven, keyframed_shot, video_extend only", raw)
	}
}

// OmniCapability is the verified per-model capability snapshot. Live model IDs
// must carry a verified configuration row; capabilities are never guessed from
// model names.
type OmniCapability struct {
	ModelID              string    `json:"model_id"`
	OmniMultishot        bool      `json:"omni_multishot"`
	ReferenceGroup       bool      `json:"reference_group"`
	AudioDriven          bool      `json:"audio_driven"`
	NativeAudio          bool      `json:"native_audio"`
	ReferenceImage       bool      `json:"reference_image"`
	ReferenceVideo       bool      `json:"reference_video"`
	ReferenceAudio       bool      `json:"reference_audio"`
	KeyframedShot        bool      `json:"keyframed_shot"`
	FirstFrame           bool      `json:"first_frame"`
	LastFrame            bool      `json:"last_frame"`
	VideoExtend          bool      `json:"video_extend"`
	// FramesExcludeReferences marks vendors (e.g. Wan 3.0) whose temporal
	// first/last frame inputs cannot be combined with reference_* media.
	FramesExcludeReferences bool      `json:"frames_exclude_references,omitempty"`
	MaxGroupDuration        float64   `json:"max_group_duration"`
	MinGroupDuration        float64   `json:"min_group_duration,omitempty"`
	MaxReferences           int       `json:"max_references"`
	SupportedResolutions    []string  `json:"supported_resolutions,omitempty"`
	FPS                     []float64 `json:"fps,omitempty"`
}

// Supports reports whether the verified capability covers one semantic.
func (c OmniCapability) Supports(semantic GenerationSemantic) bool {
	switch semantic {
	case SemanticOmniMultishot:
		return c.OmniMultishot
	case SemanticReferenceGroup:
		return c.ReferenceGroup
	case SemanticAudioDriven:
		return c.AudioDriven
	case SemanticKeyframedShot:
		return c.KeyframedShot
	case SemanticVideoExtend:
		return c.VideoExtend
	default:
		return false
	}
}

// Validate fails loud on an unusable capability row.
func (c OmniCapability) Validate() error {
	if strings.TrimSpace(c.ModelID) == "" {
		return fmt.Errorf("capability requires model_id")
	}
	if !c.OmniMultishot && !c.ReferenceGroup && !c.AudioDriven && !c.KeyframedShot && !c.VideoExtend {
		return fmt.Errorf("model %s declares no v4 generation semantic", c.ModelID)
	}
	if c.KeyframedShot != c.FirstFrame {
		return fmt.Errorf("model %s keyframed_shot and first_frame capabilities must be declared together", c.ModelID)
	}
	if c.MaxGroupDuration <= 0 || math.IsNaN(c.MaxGroupDuration) || math.IsInf(c.MaxGroupDuration, 0) {
		return fmt.Errorf("model %s requires a positive max_group_duration", c.ModelID)
	}
	if c.MaxReferences < 0 {
		return fmt.Errorf("model %s max_references must be non-negative (got %d)", c.ModelID, c.MaxReferences)
	}
	return nil
}

// SnapshotHash binds the exact capability values into the request manifest.
func (c OmniCapability) SnapshotHash() string {
	res := append([]string(nil), c.SupportedResolutions...)
	sort.Strings(res)
	fps := append([]float64(nil), c.FPS...)
	sort.Float64s(fps)
	return hashOmniText(fmt.Sprintf("%s|%t|%t|%t|%t|%t|%t|%t|%t|%t|%t|%t|%t|%g|%g|%d|%s|%v",
		c.ModelID, c.OmniMultishot, c.ReferenceGroup, c.AudioDriven, c.NativeAudio,
		c.ReferenceImage, c.ReferenceVideo, c.ReferenceAudio,
		c.KeyframedShot, c.FirstFrame, c.LastFrame, c.VideoExtend, c.FramesExcludeReferences,
		c.MaxGroupDuration, c.MinGroupDuration, c.MaxReferences, strings.Join(res, ","), fps))
}

// OmniReference is one versioned reference binding. AssetRef is a Film fas_*
// asset (or provider-staged id after staging); prompt aliases let the scene
// prompt address references deterministically.
type OmniReference struct {
	AssetRef    string `json:"asset_ref"`
	Kind        string `json:"kind"` // image | video | audio
	Role        string `json:"role"` // entity | look | location | motion | voice | style | start_frame | end_frame | source_video
	PromptAlias string `json:"prompt_alias,omitempty"`
}

var omniReferenceKinds = map[string]bool{"image": true, "video": true, "audio": true}
var omniReferenceRoles = map[string]bool{
	"entity": true, "look": true, "location": true, "motion": true, "voice": true, "style": true,
	"start_frame": true, "end_frame": true, "source_video": true,
}

func (r OmniReference) Validate() error {
	if strings.TrimSpace(r.AssetRef) == "" {
		return fmt.Errorf("reference requires asset_ref")
	}
	if !omniReferenceKinds[r.Kind] {
		return fmt.Errorf("reference kind %q must be image, video or audio", r.Kind)
	}
	if !omniReferenceRoles[r.Role] {
		return fmt.Errorf("reference role %q must be entity, look, location, motion, voice, style, start_frame, end_frame or source_video", r.Role)
	}
	if (r.Role == "start_frame" || r.Role == "end_frame") && r.Kind != "image" {
		return fmt.Errorf("reference role %s requires kind image (got %s)", r.Role, r.Kind)
	}
	if r.Role == "source_video" && r.Kind != "video" {
		return fmt.Errorf("reference role source_video requires kind video (got %s)", r.Kind)
	}
	return nil
}

// OmniDialogue is one timed dialogue line inside a shot spec. Text is locked
// script text — never regenerated by the provider compiler.
type OmniDialogue struct {
	OccurrenceID string  `json:"occurrence_id,omitempty"`
	SpeakerRef   string  `json:"speaker_ref,omitempty"`
	Text         string  `json:"text"`
	StartSec     float64 `json:"start_sec,omitempty"`
	EndSec       float64 `json:"end_sec,omitempty"`
	Delivery     string  `json:"delivery,omitempty"`
}

// OmniShotSpec is one logical shot inside a group: narrative time range plus
// framing/action/dialogue/camera. It carries no provider-specific parameters.
type OmniShotSpec struct {
	ShotRef  string         `json:"shot_ref"`
	StartSec float64        `json:"start_sec"`
	EndSec   float64        `json:"end_sec"`
	Framing  string         `json:"framing,omitempty"`
	Action   string         `json:"action,omitempty"`
	Dialogue []OmniDialogue `json:"dialogue,omitempty"`
	Camera   string         `json:"camera,omitempty"`
}

// OmniAudioTrack is the deterministic audio input for audio_driven groups.
type OmniAudioTrack struct {
	AssetRef    string  `json:"asset_ref"`
	DurationSec float64 `json:"duration_sec"`
}

// OmniVideoRequest is Film's only video job contract. GroupManifest is the
// canonical input manifest hash of the locked ShotGroup generation package.
type OmniVideoRequest struct {
	GroupManifest      string             `json:"group_manifest"`
	GenerationSemantic GenerationSemantic `json:"generation_semantic"`
	ScenePrompt        string             `json:"scene_prompt"`
	NegativePrompt     string             `json:"negative_prompt,omitempty"`
	ShotSpecs          []OmniShotSpec     `json:"shot_specs"`
	References         []OmniReference    `json:"references,omitempty"`
	AudioTrack         *OmniAudioTrack    `json:"audio_track,omitempty"`
	GenerateAudio      bool               `json:"generate_audio"`
	DurationSec        float64            `json:"duration_sec"`
	Resolution         string             `json:"resolution,omitempty"`
	FPS                float64            `json:"fps,omitempty"`
	ModelProfile       string             `json:"model_profile"` // profile_id/model_id
	CapabilitySnapshot OmniCapability     `json:"capability_snapshot"`
	EditIntent         string             `json:"edit_intent,omitempty"` // legacy refine|extend; new extension requests use SemanticVideoExtend
}

// Validate enforces the v4 execution contract before any provider call.
func (r OmniVideoRequest) Validate() error {
	if strings.TrimSpace(r.GroupManifest) == "" {
		return fmt.Errorf("omni request requires group_manifest (locked ShotGroup input manifest hash)")
	}
	if _, err := ParseGenerationSemantic(string(r.GenerationSemantic)); err != nil {
		return err
	}
	if strings.TrimSpace(r.ModelProfile) == "" {
		return fmt.Errorf("omni request requires model_profile (profile_id/model_id)")
	}
	if strings.TrimSpace(r.ScenePrompt) == "" && len(r.ShotSpecs) == 0 {
		return fmt.Errorf("omni request requires scene_prompt or shot_specs")
	}
	if err := r.CapabilitySnapshot.Validate(); err != nil {
		return err
	}
	if !r.CapabilitySnapshot.Supports(r.GenerationSemantic) {
		return fmt.Errorf("model %s does not declare capability %s; choose a verified capable model", r.CapabilitySnapshot.ModelID, r.GenerationSemantic)
	}
	if r.DurationSec <= 0 || math.IsNaN(r.DurationSec) || math.IsInf(r.DurationSec, 0) {
		return fmt.Errorf("omni request duration must be a positive finite number")
	}
	if r.DurationSec > r.CapabilitySnapshot.MaxGroupDuration {
		return fmt.Errorf("group duration %gs exceeds model %s max %gs; split the group explicitly", r.DurationSec, r.CapabilitySnapshot.ModelID, r.CapabilitySnapshot.MaxGroupDuration)
	}
	if r.CapabilitySnapshot.MinGroupDuration > 0 && r.DurationSec < r.CapabilitySnapshot.MinGroupDuration {
		return fmt.Errorf("group duration %gs is below model %s min %gs", r.DurationSec, r.CapabilitySnapshot.ModelID, r.CapabilitySnapshot.MinGroupDuration)
	}
	if (r.GenerationSemantic == SemanticKeyframedShot || r.GenerationSemantic == SemanticVideoExtend) && len(r.ShotSpecs) != 1 {
		return fmt.Errorf("semantic %s requires exactly one shot per ShotGroup (got %d)", r.GenerationSemantic, len(r.ShotSpecs))
	}
	if len(r.ShotSpecs) > 1 && r.GenerationSemantic != SemanticOmniMultishot && r.GenerationSemantic != SemanticAudioDriven {
		return fmt.Errorf("semantic %s does not promise native multishot; keep one shot per group", r.GenerationSemantic)
	}
	seen := map[string]bool{}
	var cursor float64
	for i, spec := range r.ShotSpecs {
		if strings.TrimSpace(spec.ShotRef) == "" {
			return fmt.Errorf("shot_specs[%d] requires shot_ref", i)
		}
		if seen[spec.ShotRef] {
			return fmt.Errorf("duplicate shot_ref %s in group", spec.ShotRef)
		}
		seen[spec.ShotRef] = true
		if spec.EndSec <= spec.StartSec || spec.StartSec < 0 {
			return fmt.Errorf("shot %s has invalid time range [%g,%g]", spec.ShotRef, spec.StartSec, spec.EndSec)
		}
		if spec.StartSec+1e-6 < cursor {
			return fmt.Errorf("shot %s overlaps the previous shot; group shots must be contiguous and ordered", spec.ShotRef)
		}
		cursor = spec.EndSec
		for _, line := range spec.Dialogue {
			if strings.TrimSpace(line.Text) == "" {
				return fmt.Errorf("shot %s dialogue text is empty", spec.ShotRef)
			}
		}
	}
	if cursor > r.DurationSec+1e-6 {
		return fmt.Errorf("shot specs end at %gs but group duration is %gs", cursor, r.DurationSec)
	}
	controlledRoles := map[string]int{}
	for i, ref := range r.References {
		if err := ref.Validate(); err != nil {
			return fmt.Errorf("references[%d]: %w", i, err)
		}
		switch ref.Role {
		case "start_frame", "end_frame", "source_video":
			controlledRoles[ref.Role]++
			if controlledRoles[ref.Role] > 1 {
				return fmt.Errorf("omni request allows exactly one %s binding", ref.Role)
			}
		}
		switch ref.Kind {
		case "image":
			if ref.Role != "start_frame" && ref.Role != "end_frame" && !r.CapabilitySnapshot.ReferenceImage {
				return fmt.Errorf("model %s does not accept reference images", r.CapabilitySnapshot.ModelID)
			}
		case "video":
			if ref.Role != "source_video" && !r.CapabilitySnapshot.ReferenceVideo {
				return fmt.Errorf("model %s does not accept reference videos", r.CapabilitySnapshot.ModelID)
			}
		case "audio":
			if !r.CapabilitySnapshot.ReferenceAudio {
				return fmt.Errorf("model %s does not accept reference audio", r.CapabilitySnapshot.ModelID)
			}
		}
	}
	if controlledRoles["start_frame"] > 0 && !r.CapabilitySnapshot.FirstFrame {
		return fmt.Errorf("model %s does not declare first_frame capability; use an explicit verified start-frame model", r.CapabilitySnapshot.ModelID)
	}
	if controlledRoles["end_frame"] > 0 && !r.CapabilitySnapshot.LastFrame {
		return fmt.Errorf("model %s does not declare last_frame capability; end_frame cannot be dropped", r.CapabilitySnapshot.ModelID)
	}
	if controlledRoles["source_video"] > 0 && !r.CapabilitySnapshot.VideoExtend {
		return fmt.Errorf("model %s does not declare video_extend capability; source_video cannot be treated as a normal reference", r.CapabilitySnapshot.ModelID)
	}
	if r.GenerationSemantic == SemanticKeyframedShot && controlledRoles["start_frame"] == 0 {
		return fmt.Errorf("keyframed_shot requires exactly one image reference with role=start_frame; look/location references are not first frames")
	}
	if r.GenerationSemantic == SemanticVideoExtend && controlledRoles["source_video"] == 0 {
		return fmt.Errorf("video_extend requires exactly one video reference with role=source_video")
	}
	if r.CapabilitySnapshot.FramesExcludeReferences && (controlledRoles["start_frame"] > 0 || controlledRoles["end_frame"] > 0) {
		for _, ref := range r.References {
			if ref.Role != "start_frame" && ref.Role != "end_frame" {
				return fmt.Errorf("model %s temporal frames are exclusive with reference media; split the group or remove the frames explicitly", r.CapabilitySnapshot.ModelID)
			}
		}
	}
	if len(r.References) > r.CapabilitySnapshot.MaxReferences {
		return fmt.Errorf("group carries %d references but model %s allows %d; split by entity continuity, never drop references silently", len(r.References), r.CapabilitySnapshot.ModelID, r.CapabilitySnapshot.MaxReferences)
	}
	if r.GenerationSemantic == SemanticReferenceGroup && len(r.References) == 0 && r.EditIntent == "" {
		return fmt.Errorf("reference_group requires at least one reference binding")
	}
	if r.AudioTrack != nil {
		if r.GenerationSemantic != SemanticAudioDriven {
			return fmt.Errorf("audio_track is only valid for audio_driven groups")
		}
		if strings.TrimSpace(r.AudioTrack.AssetRef) == "" || r.AudioTrack.DurationSec <= 0 {
			return fmt.Errorf("audio_driven requires a deterministic audio track with positive duration")
		}
		if math.Abs(r.AudioTrack.DurationSec-r.DurationSec) > 0.5 {
			return fmt.Errorf("audio track %gs must bound the group duration %gs", r.AudioTrack.DurationSec, r.DurationSec)
		}
	} else if r.GenerationSemantic == SemanticAudioDriven {
		return fmt.Errorf("audio_driven requires audio_track before generation")
	}
	if r.GenerateAudio && !r.CapabilitySnapshot.NativeAudio && r.GenerationSemantic != SemanticAudioDriven {
		return fmt.Errorf("model %s has no native audio; use audio_driven with a deterministic track or set silent explicitly", r.CapabilitySnapshot.ModelID)
	}
	if r.EditIntent != "" {
		if r.EditIntent != "refine" && r.EditIntent != "extend" {
			return fmt.Errorf("edit_intent must be refine or extend")
		}
		if r.GenerationSemantic != SemanticReferenceGroup {
			return fmt.Errorf("edit_intent is reference_group precision work; new extension requests use video_extend")
		}
		if controlledRoles["source_video"] == 0 {
			return fmt.Errorf("reference_group %s requires an explicit role=source_video binding", r.EditIntent)
		}
	}
	if r.Resolution != "" && len(r.CapabilitySnapshot.SupportedResolutions) > 0 {
		ok := false
		for _, res := range r.CapabilitySnapshot.SupportedResolutions {
			if strings.EqualFold(res, r.Resolution) {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("resolution %s is not supported by model %s", r.Resolution, r.CapabilitySnapshot.ModelID)
		}
	}
	if r.FPS > 0 && len(r.CapabilitySnapshot.FPS) > 0 {
		ok := false
		for _, fps := range r.CapabilitySnapshot.FPS {
			if math.Abs(fps-r.FPS) < 1e-6 {
				ok = true
				break
			}
		}
		if !ok {
			return fmt.Errorf("fps %g is not supported by model %s", r.FPS, r.CapabilitySnapshot.ModelID)
		}
	}
	return nil
}

// OmniTask is the provider task envelope for omni video/audio jobs.
type OmniTask struct {
	ID               string         `json:"id"`             // provider_id:native_id after routing
	Status           string         `json:"status"`         // queued | running | completed | failed | cancelled
	Kind             string         `json:"kind,omitempty"` // video | audio
	AssetIDs         []string       `json:"asset_ids,omitempty"`
	ProviderAssetIDs []string       `json:"provider_asset_ids,omitempty"`
	Error            string         `json:"error,omitempty"`
	CutPointsSec     []float64      `json:"cut_points_sec,omitempty"` // provider-reported internal cuts, if any
	Raw              map[string]any `json:"-"`
}

// OmniVideoProvider is the typed video task face every v4 video adapter implements.
// Image creation stays on the map-based entity-asset port (GenerationProvider).
type OmniVideoProvider interface {
	CreateOmniVideo(ctx context.Context, req OmniVideoRequest) (*OmniTask, error)
	GetOmniTask(ctx context.Context, taskID string) (*OmniTask, error)
}

// AudioRequest is Film's canonical TTS / voice-over job. Voice is a versioned
// registry entity; there is no cross-vendor voice fallback.
type AudioRequest struct {
	Model      string         `json:"model"`
	Text       string         `json:"text"`
	Voice      string         `json:"voice,omitempty"`    // vendor voice id from the versioned voice registry
	VoiceID    string         `json:"voice_id,omitempty"` // Film voice registry entity ref
	SpeakerRef string         `json:"speaker_ref,omitempty"`
	Speed      float64        `json:"speed,omitempty"`
	Emotion    string         `json:"emotion,omitempty"`
	Format     string         `json:"format,omitempty"` // wav | mp3
	Extra      map[string]any `json:"extra,omitempty"`
}

func (r AudioRequest) Validate() error {
	if strings.TrimSpace(r.Model) == "" {
		return fmt.Errorf("audio request requires model")
	}
	if strings.TrimSpace(r.Text) == "" {
		return fmt.Errorf("audio request requires text")
	}
	if strings.TrimSpace(r.Voice) == "" {
		return fmt.Errorf("audio request requires voice from the versioned voice registry; no cross-vendor default voice")
	}
	return nil
}

// AudioProvider is the typed TTS face; audio profiles route by profile_id/model_id.
type AudioProvider interface {
	CreateAudio(ctx context.Context, req AudioRequest) (*OmniTask, error)
	GetOmniTask(ctx context.Context, taskID string) (*OmniTask, error)
}
