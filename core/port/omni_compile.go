package port

// This file is the canonical Go counterpart of frontend/src/utils/omniRequestCompile.ts.
// Both sides must change together; contract tests use the same effective inputs.
// The v4 compiler turns a locked ShotGroup into a typed OmniVideoRequest; legacy
// per-shot slot compilation (t2v/i2v/flf/r2v/v2v render plans) is removed.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

// OmniDialogueInput mirrors scriptparse.DialogueLine's locked production fields.
type OmniDialogueInput struct {
	OccurrenceID string  `json:"occurrence_id,omitempty"`
	Text         string  `json:"text"`
	SpeakerRef   string  `json:"speaker_ref,omitempty"`
	StartSec     float64 `json:"start_sec,omitempty"`
	EndSec       float64 `json:"end_sec,omitempty"`
	Delivery     string  `json:"delivery,omitempty"` // on_camera|offscreen|voiceover|reaction
	EstimatedSec float64 `json:"estimated_sec,omitempty"`
}

// OmniShotInput is one Gate 2 logical shot (narrative unit, not a provider job).
type OmniShotInput struct {
	ShotRef         string              `json:"shot_ref"`
	SceneRef        string              `json:"scene_ref"`
	DurationSec     float64             `json:"duration_sec"`
	Framing         string              `json:"framing,omitempty"`
	Action          string              `json:"action,omitempty"`
	Camera          string              `json:"camera,omitempty"`
	Dialogue        []OmniDialogueInput `json:"dialogue,omitempty"`
	AudioIntent     string              `json:"audio_intent,omitempty"` // native_audio|silent
	Ambience        string              `json:"ambience,omitempty"`
	CastRefs        []string            `json:"cast_refs,omitempty"`    // character_id[:look_id]
	LocationRef     string              `json:"location_ref,omitempty"` // location_id[:look_id]
	LocationLookRef string              `json:"location_look_ref,omitempty"`
	ContinuityKey   string              `json:"continuity_key,omitempty"`
	// Controlled-video bindings are versioned Film asset refs, never entity
	// registry IDs. They are promoted to explicit OmniReference roles.
	StartFrameAssetRef  string `json:"start_frame_asset_ref,omitempty"`
	EndFrameAssetRef    string `json:"end_frame_asset_ref,omitempty"`
	SourceVideoAssetRef string `json:"source_video_asset_ref,omitempty"`
}

// OmniGroupInput is the locked ShotGroup generation package before compilation.
type OmniGroupInput struct {
	GroupID        string          `json:"group_id"`
	GroupVersion   string          `json:"group_version"`
	SceneRef       string          `json:"scene_ref"`
	Shots          []OmniShotInput `json:"shots"`
	References     []OmniReference `json:"references,omitempty"`
	AudioTrack     *OmniAudioTrack `json:"audio_track,omitempty"`
	ScenePrompt    string          `json:"scene_prompt,omitempty"`
	NegativePrompt string          `json:"negative_prompt,omitempty"`
	Resolution     string          `json:"resolution,omitempty"`
	FPS            float64         `json:"fps,omitempty"`
	EditIntent     string          `json:"edit_intent,omitempty"`
	// Optional group-level bindings for a single-shot controlled-video group.
	// Shot-level bindings are canonical when both are supplied; conflicts fail.
	StartFrameAssetRef  string `json:"start_frame_asset_ref,omitempty"`
	EndFrameAssetRef    string `json:"end_frame_asset_ref,omitempty"`
	SourceVideoAssetRef string `json:"source_video_asset_ref,omitempty"`
	InputManifest       string `json:"input_manifest_hash"`
	// RepairNote carries one semantic repair round's findings into the scene
	// prompt; it is bound into the request hash like every other input.
	RepairNote string `json:"repair_note,omitempty"`
}

// CompiledOmniGroup is the deterministic submit plan for one ShotGroup.
type CompiledOmniGroup struct {
	CompiledGroupID string           `json:"compiled_group_id"`
	RequestHash     string           `json:"request_hash"`
	Request         OmniVideoRequest `json:"request"`
	Warnings        []string         `json:"warnings,omitempty"`
}

// hashOmniText is the shared canonical hash helper for omni manifests.
func hashOmniText(text string) string {
	sum := sha256.Sum256([]byte(text))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func canonicalOmniJSON(value any) (string, error) {
	var out bytes.Buffer
	if err := writeCanonicalOmniJSON(&out, value); err != nil {
		return "", err
	}
	return out.String(), nil
}

func writeCanonicalOmniJSON(out *bytes.Buffer, value any) error {
	if value == nil {
		out.WriteString("null")
		return nil
	}
	switch value := value.(type) {
	case string:
		raw, _ := json.Marshal(value)
		out.Write(raw)
		return nil
	case bool:
		if value {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
		return nil
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("cannot hash a non-finite number")
		}
		raw, _ := json.Marshal(value)
		out.Write(raw)
		return nil
	case float32:
		return writeCanonicalOmniJSON(out, float64(value))
	case int:
		return writeCanonicalOmniJSON(out, float64(value))
	case int64:
		return writeCanonicalOmniJSON(out, float64(value))
	}
	// JSON round-tripping gives map keys and numeric formatting the same semantics
	// as browser JSON data. Only this representation is sorted for hashing.
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var normalized any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&normalized); err != nil {
		return err
	}
	return writeCanonicalNormalizedOmniJSON(out, normalized)
}

func writeCanonicalNormalizedOmniJSON(out *bytes.Buffer, value any) error {
	switch value := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(value))
		for key, item := range value {
			if item != nil {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		out.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				out.WriteByte(',')
			}
			raw, _ := json.Marshal(key)
			out.Write(raw)
			out.WriteByte(':')
			if err := writeCanonicalNormalizedOmniJSON(out, value[key]); err != nil {
				return err
			}
		}
		out.WriteByte('}')
		return nil
	case []any:
		out.WriteByte('[')
		for i, item := range value {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := writeCanonicalNormalizedOmniJSON(out, item); err != nil {
				return err
			}
		}
		out.WriteByte(']')
		return nil
	case json.Number:
		var number float64
		if _, err := fmt.Sscan(value.String(), &number); err != nil {
			return err
		}
		return writeCanonicalOmniJSON(out, number)
	default:
		return writeCanonicalOmniJSON(out, value)
	}
}

// omniManifestHash canonicalizes then SHA-256s (Go and TS produce identical bytes).
func omniManifestHash(value any) (string, error) {
	canonical, err := canonicalOmniJSON(value)
	if err != nil {
		return "", err
	}
	return hashOmniText(canonical), nil
}

// EstimateOmniDialogueSec approximates spoken duration deterministically:
// ~4 Chinese chars/sec or ~2.5 English words/sec. Not an LLM call.
func EstimateOmniDialogueSec(text string) float64 {
	t := strings.TrimSpace(text)
	if t == "" {
		return 0
	}
	han := 0
	for _, r := range t {
		if r >= 0x4e00 && r <= 0x9fff {
			han++
		}
	}
	if han*2 >= utf8.RuneCountInString(t) {
		return float64(han) / 4.0
	}
	words := len(strings.Fields(t))
	if words == 0 {
		words = 1
	}
	return float64(words) / 2.5
}

func omniDialogueDuration(lines []OmniDialogueInput) float64 {
	var total float64
	for _, line := range lines {
		if line.EstimatedSec > 0 && !math.IsNaN(line.EstimatedSec) && !math.IsInf(line.EstimatedSec, 0) {
			total += line.EstimatedSec
		} else if line.EndSec > line.StartSec {
			total += line.EndSec - line.StartSec
		} else {
			total += EstimateOmniDialogueSec(line.Text)
		}
	}
	return total
}

// CompileOmniGroup deterministically compiles one locked ShotGroup package into
// a typed OmniVideoRequest. Capabilities come only from the verified snapshot.
func CompileOmniGroup(input OmniGroupInput, semantic GenerationSemantic, modelProfile string, capability OmniCapability) (*CompiledOmniGroup, error) {
	if strings.TrimSpace(input.GroupID) == "" || strings.TrimSpace(input.GroupVersion) == "" {
		return nil, fmt.Errorf("shot group requires group_id and group_version")
	}
	if strings.TrimSpace(input.InputManifest) == "" {
		return nil, fmt.Errorf("shot group requires input_manifest_hash from Gate 2")
	}
	if len(input.Shots) == 0 {
		return nil, fmt.Errorf("shot group %s has no shots", input.GroupID)
	}
	if _, err := ParseGenerationSemantic(string(semantic)); err != nil {
		return nil, err
	}
	if err := capability.Validate(); err != nil {
		return nil, err
	}
	profile := strings.TrimSpace(modelProfile)
	if profile == "" || !strings.Contains(profile, "/") {
		return nil, fmt.Errorf("model_profile must be profile_id/model_id")
	}
	bare := profile[strings.LastIndex(profile, "/")+1:]
	if !strings.EqualFold(bare, capability.ModelID) {
		return nil, fmt.Errorf("capability snapshot model %s does not match model_profile %s", capability.ModelID, profile)
	}

	var warnings []string
	specs := make([]OmniShotSpec, 0, len(input.Shots))
	var cursor float64
	var duration float64
	generateAudio := false
	for _, shot := range input.Shots {
		if strings.TrimSpace(shot.ShotRef) == "" {
			return nil, fmt.Errorf("group %s shot missing shot_ref", input.GroupID)
		}
		if shot.SceneRef != input.SceneRef {
			return nil, fmt.Errorf("shot %s belongs to scene %s; groups never cross scenes", shot.ShotRef, shot.SceneRef)
		}
		dur := shot.DurationSec
		if dur <= 0 || math.IsNaN(dur) || math.IsInf(dur, 0) {
			return nil, fmt.Errorf("shot %s requires a positive duration", shot.ShotRef)
		}
		var dialogue []OmniDialogue
		for _, line := range shot.Dialogue {
			if strings.TrimSpace(line.Text) == "" {
				return nil, fmt.Errorf("shot %s dialogue text is empty", shot.ShotRef)
			}
			row := OmniDialogue{
				OccurrenceID: line.OccurrenceID, SpeakerRef: line.SpeakerRef, Text: line.Text,
				StartSec: cursor + line.StartSec, EndSec: cursor + line.EndSec, Delivery: line.Delivery,
			}
			if line.EndSec <= line.StartSec {
				row.StartSec, row.EndSec = 0, 0
			}
			dialogue = append(dialogue, row)
		}
		dialSec := omniDialogueDuration(shot.Dialogue)
		if dialSec > dur+0.25 {
			warnings = append(warnings, fmt.Sprintf("shot %s dialogue %.1fs exceeds %.1fs — extend duration or split the shot", shot.ShotRef, dialSec, dur))
		}
		if shot.AudioIntent == "native_audio" || len(dialogue) > 0 {
			generateAudio = true
		}
		specs = append(specs, OmniShotSpec{
			ShotRef: shot.ShotRef, StartSec: roundOmniSec(cursor), EndSec: roundOmniSec(cursor + dur),
			Framing: shot.Framing, Action: shot.Action, Dialogue: dialogue, Camera: shot.Camera,
		})
		cursor += dur
	}
	duration = roundOmniSec(cursor)

	refs := append([]OmniReference(nil), input.References...)
	bindings := map[string]string{
		"start_frame":  strings.TrimSpace(input.StartFrameAssetRef),
		"end_frame":    strings.TrimSpace(input.EndFrameAssetRef),
		"source_video": strings.TrimSpace(input.SourceVideoAssetRef),
	}
	for _, shot := range input.Shots {
		for role, assetRef := range map[string]string{
			"start_frame":  shot.StartFrameAssetRef,
			"end_frame":    shot.EndFrameAssetRef,
			"source_video": shot.SourceVideoAssetRef,
		} {
			assetRef = strings.TrimSpace(assetRef)
			if assetRef == "" {
				continue
			}
			if bindings[role] != "" && bindings[role] != assetRef {
				return nil, fmt.Errorf("group %s has conflicting %s bindings %q and %q", input.GroupID, role, bindings[role], assetRef)
			}
			bindings[role] = assetRef
		}
	}
	for _, ref := range refs {
		switch ref.Role {
		case "start_frame", "end_frame", "source_video":
			if bindings[ref.Role] != "" && bindings[ref.Role] != strings.TrimSpace(ref.AssetRef) {
				return nil, fmt.Errorf("group %s has conflicting %s bindings %q and %q", input.GroupID, ref.Role, bindings[ref.Role], ref.AssetRef)
			}
			bindings[ref.Role] = strings.TrimSpace(ref.AssetRef)
		}
	}
	for _, binding := range []struct {
		role string
		kind string
	}{{"start_frame", "image"}, {"end_frame", "image"}, {"source_video", "video"}} {
		if bindings[binding.role] == "" {
			continue
		}
		found := false
		for _, ref := range refs {
			if ref.Role == binding.role {
				if ref.Kind != binding.kind {
					return nil, fmt.Errorf("group %s %s requires kind %s", input.GroupID, binding.role, binding.kind)
				}
				found = true
			}
		}
		if !found {
			refs = append(refs, OmniReference{AssetRef: bindings[binding.role], Kind: binding.kind, Role: binding.role})
		}
	}
	sort.SliceStable(refs, func(i, j int) bool {
		a, _ := canonicalOmniJSON(refs[i])
		b, _ := canonicalOmniJSON(refs[j])
		return a < b
	})
	for i := range refs {
		if refs[i].PromptAlias == "" {
			refs[i].PromptAlias = omniDefaultAlias(refs, i)
		}
	}

	scenePrompt := strings.TrimSpace(input.ScenePrompt)
	if scenePrompt == "" {
		scenePrompt = compileOmniScenePrompt(input, specs, refs)
	}
	if note := strings.TrimSpace(input.RepairNote); note != "" {
		scenePrompt += "\nRepair direction (fix only these findings; keep everything else unchanged): " + note
	}

	req := OmniVideoRequest{
		GenerationSemantic: semantic,
		ScenePrompt:        scenePrompt,
		NegativePrompt:     input.NegativePrompt,
		ShotSpecs:          specs,
		References:         refs,
		AudioTrack:         input.AudioTrack,
		GenerateAudio:      generateAudio,
		DurationSec:        duration,
		Resolution:         input.Resolution,
		FPS:                input.FPS,
		ModelProfile:       profile,
		CapabilitySnapshot: capability,
		EditIntent:         input.EditIntent,
	}
	if semantic == SemanticAudioDriven && input.AudioTrack != nil {
		req.DurationSec = input.AudioTrack.DurationSec
		req.GenerateAudio = true
	}
	manifest := map[string]any{
		"group_id": input.GroupID, "group_version": input.GroupVersion, "scene_ref": input.SceneRef,
		"input_manifest_hash": input.InputManifest, "generation_semantic": string(semantic),
		"model_profile": profile, "capability_hash": capability.SnapshotHash(),
		"shot_specs": specs, "references": refs, "scene_prompt": req.ScenePrompt,
		"negative_prompt": req.NegativePrompt, "duration_sec": req.DurationSec,
		"generate_audio": req.GenerateAudio, "resolution": req.Resolution, "fps": req.FPS,
	}
	if req.AudioTrack != nil {
		manifest["audio_track"] = req.AudioTrack
	}
	if req.EditIntent != "" {
		manifest["edit_intent"] = req.EditIntent
	}
	hash, err := omniManifestHash(manifest)
	if err != nil {
		return nil, err
	}
	req.GroupManifest = hash
	if err := req.Validate(); err != nil {
		return nil, err
	}
	return &CompiledOmniGroup{
		CompiledGroupID: "omni_" + strings.TrimPrefix(hash, "sha256:")[:16],
		RequestHash:     hash,
		Request:         req,
		Warnings:        warnings,
	}, nil
}

func roundOmniSec(v float64) float64 { return math.Round(v*1000) / 1000 }

// omniDefaultAlias assigns vendor-neutral per-kind ordinals: image 1, video 1, audio 1…
func omniDefaultAlias(refs []OmniReference, index int) string {
	count := 0
	for i := 0; i <= index; i++ {
		if refs[i].Kind == refs[index].Kind {
			count++
		}
	}
	return fmt.Sprintf("%s %d", refs[index].Kind, count)
}

// compileOmniScenePrompt renders structured shot specs into a timestamped
// multi-shot scene prompt. Structure is preserved in ShotSpecs; this text is
// only the vendor-facing rendering of the same facts.
func compileOmniScenePrompt(input OmniGroupInput, specs []OmniShotSpec, refs []OmniReference) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%gs multi-shot scene", specs[len(specs)-1].EndSec)
	if len(refs) > 0 {
		b.WriteString("; references:")
		for _, ref := range refs {
			fmt.Fprintf(&b, " %s=%s(%s)", ref.PromptAlias, ref.Role, ref.AssetRef)
		}
	}
	for i, spec := range specs {
		shot := input.Shots[i]
		fmt.Fprintf(&b, "\n[%gs-%gs] %s", spec.StartSec, spec.EndSec, spec.ShotRef)
		if spec.Framing != "" {
			fmt.Fprintf(&b, " | framing: %s", spec.Framing)
		}
		if spec.Camera != "" {
			fmt.Fprintf(&b, " | camera: %s", spec.Camera)
		}
		if spec.Action != "" {
			fmt.Fprintf(&b, " | action: %s", spec.Action)
		}
		if shot.Ambience != "" {
			fmt.Fprintf(&b, " | sound: %s", shot.Ambience)
		}
		for _, line := range spec.Dialogue {
			speaker := line.SpeakerRef
			if speaker == "" {
				speaker = "voice"
			}
			fmt.Fprintf(&b, "\n  dialogue (%s): %s", speaker, line.Text)
		}
	}
	return b.String()
}
