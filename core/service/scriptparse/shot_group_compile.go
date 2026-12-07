package scriptparse

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

// ShotGroup is the only video generation unit. Shots keep narrative, cut
// points, lineage and EDL positioning; groups carry the provider job. Legacy
// per-shot slot execution (t2v/i2v/flf/r2v/v2v, first/last-frame chains,
// animatics, draft double-run models) is removed.

// ShotGroupPlan is one deterministic group of contiguous locked shots.
type ShotGroupPlan struct {
	GroupID string   `json:"group_id"`
	SceneID string   `json:"scene_id"`
	ShotIDs []string `json:"shot_ids"`
	// ShotReuseHashes are ordered, scene-ordinal-free per-shot content hashes.
	// They make the group manifest sensitive to blocking and every other
	// picture-changing shot field while preserving reuse across pure renumbering.
	ShotReuseHashes []string `json:"shot_reuse_hashes,omitempty"`
	DurationSec     float64  `json:"duration_sec"`
	ContinuityKey   string   `json:"continuity_key"`
	ReferenceAssets []string `json:"reference_assets,omitempty"`
	NeedsAudioTrack bool     `json:"needs_audio_track,omitempty"`
	ControlMode     string   `json:"control_mode,omitempty"`
	ControlSemantic string   `json:"control_semantic,omitempty"`
	// DependsOnGroupID is set only for pixel-continuity groups: this group
	// cannot submit until that group's accepted take exists. Every other group
	// is independent and can generate in parallel.
	DependsOnGroupID string `json:"depends_on_group_id,omitempty"`
	// ContinuationSourceTakeID records which upstream take the extracted tail
	// frame/clip came from. When that group accepts a different take, this group
	// is stale until its continuation input is re-extracted.
	ContinuationSourceTakeID string `json:"continuation_source_take_id,omitempty"`
	// GuideVideoAssetRef is an operator-bound reference video (e.g. a Blender
	// blockout) that guides motion, blocking and pacing for this group. It is a
	// motion reference, never an extension source.
	GuideVideoAssetRef string `json:"guide_video_asset_ref,omitempty"`
	// SpatialFloorPlanAssetRef is the rendered top view for this group's space.
	SpatialFloorPlanAssetRef string `json:"spatial_floor_plan_asset_ref,omitempty"`
	// SpatialReferenceAssetRefs are Blender start/mid/end frames for visual QA.
	SpatialReferenceAssetRefs []string `json:"spatial_reference_asset_refs,omitempty"`
	// ContinuationFrameAssetRef is resolved by the production service from the
	// previous group's accepted take for continue_tail groups. It is not a
	// human-edited shot binding, but it is part of the locked request manifest.
	ContinuationFrameAssetRef string `json:"continuation_frame_asset_ref,omitempty"`
	// ContinuationVideoAssetRef is the tail clip used by extend_tail groups. It
	// is a short real video segment cut from the previous group's take, not a
	// still frame and not a hand-bound source video.
	ContinuationVideoAssetRef string `json:"continuation_video_asset_ref,omitempty"`
	InputManifestHash         string `json:"input_manifest_hash"`
	// PendingReason marks a group whose control input (first-frame still or the
	// previous group's tail frame) does not exist yet. Pending groups preview
	// but never submit.
	PendingReason string `json:"-"`
	AllowAudio    bool   `json:"-"`
}

// Control modes are the three production conditions the direction layer picks
// per shot group. They are not provider semantics; the compiler maps them to a
// verified generation semantic.
const (
	ControlModeReference    = "reference"     // entity/look/location images carry consistency
	ControlModeKeyframe     = "keyframe"      // an authored first-frame still conditions the group
	ControlModeContinueTail = "continue_tail" // previous group's last video frame is the first frame
	ControlModeExtendTail   = "extend_tail"   // previous group's final video segment is extended
)

// NormalizeShotControlMode validates the three supported group conditions.
// Empty means reference: a parsed shot with no explicit control condition is
// reference-driven, never an implicit first-frame chain.
func NormalizeShotControlMode(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ControlModeReference:
		return ControlModeReference, nil
	case ControlModeKeyframe:
		return ControlModeKeyframe, nil
	case ControlModeContinueTail:
		return ControlModeContinueTail, nil
	case ControlModeExtendTail:
		return ControlModeExtendTail, nil
	default:
		return "", fmt.Errorf("unsupported control_mode %q; expected reference, keyframe, continue_tail or extend_tail", raw)
	}
}

// ShotGroupCompileResult is the deterministic media-phase compile output.
type ShotGroupCompileResult struct {
	Groups   []ShotGroupPlan          `json:"groups"`
	Compiled []port.CompiledOmniGroup `json:"compiled"`
	// CompiledGroupIDs is parallel to Compiled; pending groups are absent.
	CompiledGroupIDs []string `json:"compiled_group_ids,omitempty"`
	Warnings         []string `json:"warnings,omitempty"`
}

// continuityKey binds what a multishot group must keep consistent: the scene
// and its location look. Cast is intentionally NOT part of the key — a group
// carries the union of the cast looks it needs (bounded by max_references), so
// shot/reverse-shot dialogue scenes stay inside one multishot group instead of
// collapsing into one group per shot. Groups never cross scenes.
func continuityKey(sh ShotListItem) string {
	return sh.SceneID + "|" + sh.LocationID + ":" + sh.LocationLookID
}

// groupReferenceAssets collects optional look/location/prop image references.
// Missing images are normal: the corresponding entity text is compiled into the
// prompt instead. Never invent an asset or block a shot on an absent image.
//
// maxRefs is the model's reference budget. When a shot binds more entities than
// the model accepts, the budget is spent in a fixed priority — cast looks first
// (identity), then the location look (environment), then props — and everything
// beyond it is rendered from text by groupEntityPromptContext. That is an
// explicit degradation, not a silent drop: the prompt states which entities
// have no image.
func groupReferenceAssets(pipe *ScriptPipeline, sh ShotListItem, maxRefs int, allowAudio bool) []port.OmniReference {
	var refs []port.OmniReference
	seen := map[string]bool{}
	add := func(assetID, role, kind, entityID, entityName, lookID, lookLabel string) {
		if assetID == "" || seen[assetID] {
			return
		}
		if maxRefs > 0 && len(refs) >= maxRefs {
			return
		}
		seen[assetID] = true
		refs = append(refs, port.OmniReference{
			AssetRef: assetID, Kind: kind, Role: role,
			EntityID: entityID, EntityName: entityName, LookID: lookID, LookLabel: lookLabel,
		})
	}
	for _, b := range sh.CastBindings {
		ch := characterByID(pipe, b.CharacterID)
		name, lookLabel := "", ""
		if ch != nil {
			name = ch.Name
			for _, l := range ch.Looks {
				if l.LookID == b.LookID || l.ExistingLookID == b.LookID {
					lookLabel = l.Label
					break
				}
			}
		}
		add(lookReferenceAsset(pipe, b.CharacterID, b.LookID), "look", "image", b.CharacterID, name, b.LookID, lookLabel)
	}
	locName, locLookLabel := "", ""
	if loc := locationByID(pipe, sh.LocationID); loc != nil {
		locName = loc.Name
		for _, l := range loc.Looks {
			if l.LookID == sh.LocationLookID || l.ExistingLookID == sh.LocationLookID {
				locLookLabel = l.Label
				break
			}
		}
	}
	add(locationReferenceAssetForShot(pipe, sh), "location", "image", sh.LocationID, locName, sh.LocationLookID, locLookLabel)
	// Voice-reference clips are bound to the speakers in this shot. Keep the
	// first three unique speakers; providers cap audio references per group.
	speakers := map[string]bool{}
	audioCount := 0
	for _, line := range sh.DialogueLines {
		if !allowAudio || audioCount >= 3 || speakers[line.SpeakerID] {
			continue
		}
		// Voice reference clips are native-audio conditioning only. The TTS
		// track already owns the voice for post_tts shots.
		if sh.AudioPlan != nil && sh.AudioPlan.Mode == "post_tts_lipsync_pending" {
			continue
		}
		speakers[line.SpeakerID] = true
		character := characterByID(pipe, line.SpeakerID)
		if character == nil || character.VoiceSampleAssetID == "" {
			continue
		}
		add(character.VoiceSampleAssetID, "voice", "audio", character.CharacterID, character.Name, "", "")
		audioCount++
	}
	if pipe.EntityRegistry != nil {
		for _, id := range sh.PropIDs {
			for _, prop := range pipe.EntityRegistry.Props {
				if prop.ElementID == id {
					add(prop.ReferenceAssetID, "entity", "image", prop.ElementID, prop.Name, "", "")
				}
			}
		}
	}
	return refs
}

type entityPromptFact struct {
	Name         string
	Description  string
	AssetID      string
	Voice        string
	VoiceAssetID string
}

// groupEntityPromptContext returns stable entity text plus optional image IDs.
// Keeping image IDs separate lets the legend follow the actual submitted order.
func groupEntityPromptContext(pipe *ScriptPipeline, sh ShotListItem) (scene, props []entityPromptFact) {
	if pipe.EntityRegistry == nil {
		return nil, nil
	}
	for _, loc := range pipe.EntityRegistry.Locations {
		if loc.LocationID != sh.LocationID {
			continue
		}
		fact := entityPromptFact{Name: loc.Name, Description: strings.TrimSpace(loc.Body)}
		for _, look := range loc.Looks {
			if look.LookID != sh.LocationLookID && look.ExistingLookID != sh.LocationLookID {
				continue
			}
			fact.AssetID = locationReferenceAssetForShot(pipe, sh)
			// Permanent structured facts are the location prompt. Free-text body
			// and atmosphere can carry transient story state (crowds, actions) and
			// are only a fallback for older looks without structured facts.
			parts := []string{}
			if len(look.SpatialAnchors) > 0 {
				parts = append(parts, "空间锚点："+strings.Join(look.SpatialAnchors, "、"))
			}
			if len(look.FixedProps) > 0 {
				parts = append(parts, "固定陈设："+strings.Join(look.FixedProps, "、"))
			}
			if strings.TrimSpace(look.BaseLighting) != "" {
				parts = append(parts, "基础光："+strings.TrimSpace(look.BaseLighting))
			}
			if len(parts) == 0 {
				parts = append(parts, strings.TrimSpace(look.Body), strings.TrimSpace(look.Atmosphere))
			}
			fact.Description = strings.Join(dedupeStrings(parts), "；")
			break
		}
		if fact.Description == "" {
			fact.Description = strings.TrimSpace(loc.Body)
		}
		scene = []entityPromptFact{fact}
		break
	}
	for _, id := range sh.PropIDs {
		for _, prop := range pipe.EntityRegistry.Props {
			if prop.ElementID != id {
				continue
			}
			// A prop may be carried by a character rather than set in one place
			// (a sword, a token). Name the holder so the text travels with it.
			description := strings.TrimSpace(prop.Description)
			if prop.HolderCharacterID != "" {
				for _, c := range pipe.EntityRegistry.Characters {
					if c.CharacterID == prop.HolderCharacterID && strings.TrimSpace(c.Name) != "" {
						description = strings.TrimSpace(description + "；随身角色：" + c.Name)
						break
					}
				}
			}
			props = append(props, entityPromptFact{
				Name: prop.Name, Description: description, AssetID: prop.ReferenceAssetID,
			})
			break
		}
	}
	return scene, props
}

// groupVoicePromptContext names the speaking characters and carries their
// textual voice description when no reference clip is bound.
func groupCharacterPromptContext(pipe *ScriptPipeline, sh ShotListItem) []entityPromptFact {
	if pipe.EntityRegistry == nil || len(sh.CastBindings) == 0 {
		return nil
	}
	// TTS groups carry a deterministic track; the video model must not also
	// receive voice text or reference audio and try to invent a second voice.
	tts := sh.AudioPlan != nil && sh.AudioPlan.Mode == "post_tts_lipsync_pending"
	facts := []entityPromptFact{}
	for _, binding := range sh.CastBindings {
		character := characterByID(pipe, binding.CharacterID)
		if character == nil {
			continue
		}
		description := strings.TrimSpace(character.VisualIdentity)
		for _, look := range character.Looks {
			if look.LookID == binding.LookID || look.ExistingLookID == binding.LookID {
				if body := strings.TrimSpace(look.Body); body != "" {
					description = body
				} else if label := strings.TrimSpace(look.Label); label != "" {
					description = label
				}
				break
			}
		}
		voice := strings.TrimSpace(character.VoiceDescription)
		if voice == "" {
			voice = strings.TrimSpace(character.VoiceManner)
		}
		voiceAsset := ""
		if tts {
			// The deterministic TTS track owns the voice; do not ask the video
			// model to invent a second one from text or reference audio.
			voice = ""
		} else {
			voiceAsset = character.VoiceSampleAssetID
		}
		facts = append(facts, entityPromptFact{
			Name:         character.Name,
			Description:  description,
			AssetID:      lookReferenceAsset(pipe, binding.CharacterID, binding.LookID),
			Voice:        voice,
			VoiceAssetID: voiceAsset,
		})
	}
	return facts
}

// appendEntityPromptContext appends text regardless of whether an image exists.
// The 图N / 音频N legends are derived from the submitted reference order.
func appendEntityPromptContext(prompt string, scene, props []entityPromptFact, refs []port.OmniReference, characterGroups ...[]entityPromptFact) string {
	imageN := map[string]int{}
	audioN := map[string]int{}
	for _, ref := range refs {
		switch ref.Kind {
		case "image":
			imageN[ref.AssetRef] = len(imageN) + 1
		case "audio":
			audioN[ref.AssetRef] = len(audioN) + 1
		}
	}
	var b strings.Builder
	b.WriteString(strings.TrimSpace(prompt))
	writeFactList := func(kind string, facts []entityPromptFact) {
		if len(facts) == 0 {
			return
		}
		b.WriteString("\n" + kind + "：")
		for _, fact := range facts {
			name := strings.TrimSpace(fact.Name)
			description := strings.TrimSpace(fact.Description)
			if name == "" && description == "" {
				continue
			}
			b.WriteString("\n- ")
			if name != "" {
				b.WriteString(name)
			}
			if n := imageN[fact.AssetID]; n > 0 {
				fmt.Fprintf(&b, "（参考图：图%d）", n)
			} else if n := audioN[fact.AssetID]; n > 0 {
				fmt.Fprintf(&b, "（音色参考：音频%d）", n)
			} else if description != "" {
				if name == "" {
					b.WriteString(description)
				} else {
					b.WriteString("（" + description + "）")
				}
			}
		}
	}
	if len(characterGroups) > 0 && len(characterGroups[0]) > 0 {
		b.WriteString("\n角色：")
		for _, fact := range characterGroups[0] {
			name := strings.TrimSpace(fact.Name)
			if name == "" {
				continue
			}
			b.WriteString("\n- ")
			b.WriteString(name)
			if n := imageN[fact.AssetID]; n > 0 {
				fmt.Fprintf(&b, "（参考图：图%d）", n)
			} else if desc := strings.TrimSpace(fact.Description); desc != "" {
				b.WriteString("（" + desc + "）")
			}
			if voice := strings.TrimSpace(fact.Voice); voice != "" {
				b.WriteString("｜音色：" + voice)
			}
			if n := audioN[fact.VoiceAssetID]; n > 0 {
				fmt.Fprintf(&b, "（音色参考：音频%d）", n)
			}
		}
	}
	writeFactList("场景", scene)
	writeFactList("道具", props)
	return b.String()
}

func requestedShotSemantic(sh ShotListItem, mode string) string {
	sourceVideo := sh.SourceVideoAssetRef
	startFrame, endFrame := sh.StartFrameAssetRef, sh.EndFrameAssetRef
	if sh.ExecutionIR != nil {
		sourceVideo = firstNonEmpty(sh.ExecutionIR.SourceVideoAssetRef, sourceVideo)
		startFrame = firstNonEmpty(sh.ExecutionIR.StartFrameAssetRef, startFrame)
		endFrame = firstNonEmpty(sh.ExecutionIR.EndFrameAssetRef, endFrame)
	}
	if sourceVideo != "" {
		return string(port.SemanticVideoExtend)
	}
	if startFrame != "" || endFrame != "" {
		return string(port.SemanticKeyframedShot)
	}
	if mode == ControlModeKeyframe || mode == ControlModeContinueTail {
		return string(port.SemanticKeyframedShot)
	}
	if mode == ControlModeExtendTail {
		return string(port.SemanticVideoExtend)
	}
	return ""
}

// dedupeOmniReferences keeps the first reference per role+asset. Controlled
// roles are unique; entity references may share an asset with a role only if
// their role differs, which the compiler rejects later if it is a real conflict.
func dedupeOmniReferences(refs []port.OmniReference) []port.OmniReference {
	seen := map[string]bool{}
	out := make([]port.OmniReference, 0, len(refs))
	for _, r := range refs {
		key := r.Role + "|" + r.Kind + "|" + r.AssetRef
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, r)
	}
	return out
}

func omniImageOrdinal(refs []port.OmniReference, assetID string) int {
	n := 0
	for _, ref := range refs {
		if ref.Kind != "image" {
			continue
		}
		n++
		if ref.AssetRef == assetID {
			return n
		}
	}
	return 0
}

func mergeGroupRefs(a, b []port.OmniReference) []port.OmniReference {
	out := append([]port.OmniReference(nil), a...)
	seen := map[string]bool{}
	for _, r := range out {
		seen[r.AssetRef] = true
	}
	for _, r := range b {
		if !seen[r.AssetRef] {
			seen[r.AssetRef] = true
			out = append(out, r)
		}
	}
	return out
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func shotGroupManifestHash(g ShotGroupPlan) (string, error) {
	// The manifest binds production inputs (ordered per-shot content, durations,
	// reference assets, audio strategy) — never the scene ordinal label. A pure
	// scene reorder keeps the same hash, while a blocking/composition/performance
	// change prevents stale takes from being reused.
	controlMode := g.ControlMode
	if controlMode == ControlModeReference {
		// Reference is the baseline condition. Omitting it keeps every group
		// compiled before control modes existed byte-identical.
		controlMode = ""
	}
	value := struct {
		ShotIDs                   []string `json:"shot_ids"`
		ShotReuseHashes           []string `json:"shot_reuse_hashes,omitempty"`
		DurationSec               float64  `json:"duration_sec"`
		ContinuityKey             string   `json:"continuity_key"`
		ReferenceAssets           []string `json:"reference_assets,omitempty"`
		NeedsAudioTrack           bool     `json:"needs_audio_track,omitempty"`
		ControlMode               string   `json:"control_mode,omitempty"`
		ControlSemantic           string   `json:"control_semantic,omitempty"`
		ContinuationFrameAssetRef string   `json:"continuation_frame_asset_ref,omitempty"`
		ContinuationVideoAssetRef string   `json:"continuation_video_asset_ref,omitempty"`
		GuideVideoAssetRef        string   `json:"guide_video_asset_ref,omitempty"`
	}{
		ShotIDs:                   sceneOrdinalFreeIDs(g.ShotIDs),
		ShotReuseHashes:           g.ShotReuseHashes,
		DurationSec:               g.DurationSec,
		ContinuityKey:             sceneOrdinalFreeKey(g.ContinuityKey),
		ReferenceAssets:           g.ReferenceAssets,
		NeedsAudioTrack:           g.NeedsAudioTrack,
		ControlMode:               controlMode,
		ControlSemantic:           g.ControlSemantic,
		ContinuationFrameAssetRef: g.ContinuationFrameAssetRef,
		ContinuationVideoAssetRef: g.ContinuationVideoAssetRef,
		GuideVideoAssetRef:        g.GuideVideoAssetRef,
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return sha256Text(string(raw)), nil
}

var sceneOrdinalLabel = regexp.MustCompile(`S\d{3}`)

// sceneOrdinalFreeIDs strips the scene-ordinal prefix from shot ids, keeping
// the within-scene cut ordinal (S001_SH01 → _SH01).
func sceneOrdinalFreeIDs(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = sceneOrdinalLabel.ReplaceAllString(id, "")
	}
	return out
}

// sceneOrdinalFreeKey strips the scene ordinal from the continuity key
// (S001|LOC:look|CHAR:look,… → |LOC:look|CHAR:look,…). Entity/look/location
// IDs are registry-scoped and never carry scene ordinals.
func sceneOrdinalFreeKey(key string) string {
	return sceneOrdinalLabel.ReplaceAllString(key, "")
}

// selectGroupSemantic picks the production intent from the verified capability
// and the group content. Fail loud when the model cannot carry the group.
func selectGroupSemantic(g ShotGroupPlan, capability port.OmniCapability, requested string, hasRefs bool) (port.GenerationSemantic, error) {
	if requested != "" {
		sem, err := port.ParseGenerationSemantic(requested)
		if err != nil {
			return "", err
		}
		if g.ControlSemantic != "" && sem != port.GenerationSemantic(g.ControlSemantic) {
			return "", fmt.Errorf("group %s requires %s from its execution IR; cannot override with %s", g.GroupID, g.ControlSemantic, sem)
		}
		if !capability.Supports(sem) {
			return "", fmt.Errorf("model %s does not declare capability %s", capability.ModelID, sem)
		}
		if len(g.ShotIDs) > 1 && sem == port.SemanticReferenceGroup {
			return "", fmt.Errorf("group %s has %d shots; reference_group does not promise native multishot", g.GroupID, len(g.ShotIDs))
		}
		return sem, nil
	}
	if g.ControlSemantic != "" {
		sem := port.GenerationSemantic(g.ControlSemantic)
		if !capability.Supports(sem) {
			return "", fmt.Errorf("group %s requires %s but model %s does not support it; no silent fallback", g.GroupID, sem, capability.ModelID)
		}
		if len(g.ShotIDs) > 1 && (sem == port.SemanticKeyframedShot || sem == port.SemanticVideoExtend) && !capability.OmniMultishot {
			return "", fmt.Errorf("group %s has %d shots with %s but model %s does not declare omni_multishot; keep one shot per group or choose a multishot model", g.GroupID, len(g.ShotIDs), sem, capability.ModelID)
		}
		return sem, nil
	}
	if g.NeedsAudioTrack {
		if !capability.AudioDriven {
			return "", fmt.Errorf("group %s needs a deterministic audio track (post_tts) but model %s has no audio_driven capability", g.GroupID, capability.ModelID)
		}
		return port.SemanticAudioDriven, nil
	}
	if len(g.ShotIDs) > 1 {
		if !capability.OmniMultishot {
			return "", fmt.Errorf("group %s has %d shots but model %s has no omni_multishot capability", g.GroupID, len(g.ShotIDs), capability.ModelID)
		}
		return port.SemanticOmniMultishot, nil
	}
	if capability.ReferenceGroup && hasRefs {
		return port.SemanticReferenceGroup, nil
	}
	if capability.OmniMultishot {
		return port.SemanticOmniMultishot, nil
	}
	return "", fmt.Errorf("model %s cannot execute group %s", capability.ModelID, g.GroupID)
}

// groupInput converts one locked group + its shots into the canonical compiler
// input. Dialogue text is locked script text; timing is shot-relative.
func groupInput(pipe *ScriptPipeline, g ShotGroupPlan, styleAnchor, resolution, aspectRatio string) (port.OmniGroupInput, error) {
	input := port.OmniGroupInput{
		GroupID:       g.GroupID,
		GroupVersion:  pipe.VersionID,
		SceneRef:      g.SceneID,
		InputManifest: g.InputManifestHash,
		Resolution:    strings.TrimSpace(resolution),
		AspectRatio:   strings.TrimSpace(aspectRatio),
	}
	packs := map[string]GenerationPackage{}
	for _, pack := range pipe.GenPackages {
		packs[pack.ShotID] = pack
	}
	var negative []string
	for _, shotID := range g.ShotIDs {
		sh := shotByID(pipe, shotID)
		if sh == nil {
			return input, fmt.Errorf("group %s references unknown shot %s", g.GroupID, shotID)
		}
		in := port.OmniShotInput{
			ShotRef:       sh.ShotID,
			SceneRef:      sh.SceneID,
			DurationSec:   sh.DurationSec,
			Framing:       strings.TrimSpace(sh.ShotSize + " " + sh.CameraAngle),
			Action:        sh.VisualAction,
			Camera:        sh.CameraMovement,
			ContinuityKey: g.ContinuityKey,
		}
		if sh.ExecutionIR != nil {
			in.StartFrameAssetRef = firstNonEmpty(sh.ExecutionIR.StartFrameAssetRef, sh.StartFrameAssetRef)
			in.EndFrameAssetRef = firstNonEmpty(sh.ExecutionIR.EndFrameAssetRef, sh.EndFrameAssetRef)
			in.SourceVideoAssetRef = firstNonEmpty(sh.ExecutionIR.SourceVideoAssetRef, sh.SourceVideoAssetRef)
		} else {
			in.StartFrameAssetRef = sh.StartFrameAssetRef
			in.EndFrameAssetRef = sh.EndFrameAssetRef
			in.SourceVideoAssetRef = sh.SourceVideoAssetRef
		}
		// Every authored execution field that changes the picture must reach the
		// final prompt. Narrative purpose stays planning metadata; keyframe/video
		// prose is derived and must not silently override the structured fields.
		pack := packs[sh.ShotID]
		in.Action = strings.TrimSpace(sh.VisualAction)
		in.Composition = strings.TrimSpace(sh.Composition)
		in.Blocking = shotBlockingPrompt(pipe, sh.Blocking)
		in.Lighting = shotLightingPrompt(sh.Lighting)
		in.Performance = shotPerformancePrompt(pipe, sh.PerformancePlans)
		in.EntryState = strings.TrimSpace(firstNonEmpty(sh.StartState, pack.StartVisual))
		in.ExitState = strings.TrimSpace(firstNonEmpty(sh.EndState, pack.EndVisual))
		in.Continuity = strings.TrimSpace(sh.ContinuityNotes)
		if sh.AudioPlan != nil {
			in.AudioIntent = sh.AudioPlan.Mode
			in.Ambience = sh.AudioPlan.Ambience
			if in.AudioIntent == "post_tts_lipsync_pending" {
				in.AudioIntent = "native_audio" // deterministic track drives the group
			}
		}
		for _, line := range sh.DialogueLines {
			speakerName := ""
			if ch := characterByID(pipe, line.SpeakerID); ch != nil {
				speakerName = ch.Name
			}
			in.Dialogue = append(in.Dialogue, port.OmniDialogueInput{
				OccurrenceID: line.OccurrenceID, Text: line.Text, SpeakerRef: line.SpeakerID, SpeakerName: speakerName,
				StartSec: line.StartSec, EndSec: line.EndSec, Delivery: line.Delivery,
				EstimatedSec: line.EstimatedSec,
			})
		}
		for _, b := range sh.CastBindings {
			in.CastRefs = append(in.CastRefs, b.CharacterID+":"+b.LookID)
		}
		in.LocationRef = sh.LocationID + ":" + sh.LocationLookID
		input.Shots = append(input.Shots, in)
		for _, gp := range pipe.GenPackages {
			if gp.ShotID == sh.ShotID && strings.TrimSpace(gp.NegativePrompt) != "" {
				negative = append(negative, gp.NegativePrompt)
			}
		}
	}
	input.References = groupReferenceAssetsForPlan(pipe, g)
	// continue_tail groups get their first frame from the previous group's
	// accepted take. It is a real start_frame reference, so it must participate
	// in the same deterministic 图N numbering as every other image.
	if g.ControlMode == ControlModeContinueTail && g.ContinuationFrameAssetRef != "" {
		first := strings.TrimSpace(g.ContinuationFrameAssetRef)
		if len(input.Shots) == 0 {
			return input, fmt.Errorf("group %s has no shots", g.GroupID)
		}
		if existing := strings.TrimSpace(input.Shots[0].StartFrameAssetRef); existing != "" && existing != first {
			return input, fmt.Errorf("group %s first shot already binds start frame %s; cannot continue from %s", g.GroupID, existing, first)
		}
		input.Shots[0].StartFrameAssetRef = first
		input.References = append(input.References, port.OmniReference{AssetRef: first, Kind: "image", Role: "start_frame"})
	}
	if g.ControlMode == ControlModeExtendTail && g.ContinuationVideoAssetRef != "" {
		clip := strings.TrimSpace(g.ContinuationVideoAssetRef)
		if len(input.Shots) == 0 {
			return input, fmt.Errorf("group %s has no shots", g.GroupID)
		}
		if existing := strings.TrimSpace(input.Shots[0].SourceVideoAssetRef); existing != "" && existing != clip {
			return input, fmt.Errorf("group %s first shot already binds source video %s; cannot extend from %s", g.GroupID, existing, clip)
		}
		input.Shots[0].SourceVideoAssetRef = clip
		input.References = append(input.References, port.OmniReference{AssetRef: clip, Kind: "video", Role: "source_video"})
	}
	// Explicit keyframe/end-frame conditions are also submitted references.
	// Add them here (not only inside CompileOmniGroup) so the 图N aliases in the
	// text prompt match the final sorted reference order.
	for _, shot := range input.Shots {
		if id := strings.TrimSpace(shot.StartFrameAssetRef); id != "" {
			input.References = append(input.References, port.OmniReference{AssetRef: id, Kind: "image", Role: "start_frame"})
		}
		if id := strings.TrimSpace(shot.EndFrameAssetRef); id != "" {
			input.References = append(input.References, port.OmniReference{AssetRef: id, Kind: "image", Role: "end_frame"})
		}
	}
	if g.GuideVideoAssetRef != "" {
		input.References = append(input.References, port.OmniReference{AssetRef: g.GuideVideoAssetRef, Kind: "video", Role: "motion"})
	}
	input.References = dedupeOmniReferences(input.References)
	// Deterministic order is shared with the compiler so prompt 图N numbers
	// always match the submitted reference order.
	port.SortOmniReferences(input.References)
	var sceneFacts, propFacts, charFacts []entityPromptFact
	seenScene, seenProp, seenChar := map[string]bool{}, map[string]bool{}, map[string]bool{}
	addFacts := func(dst *[]entityPromptFact, seen map[string]bool, facts []entityPromptFact) {
		for _, fact := range facts {
			key := fact.Name + "|" + fact.AssetID
			if key == "|" || seen[key] {
				continue
			}
			seen[key] = true
			*dst = append(*dst, fact)
		}
	}
	for _, shotID := range g.ShotIDs {
		sh := shotByID(pipe, shotID)
		if sh == nil {
			continue
		}
		scene, props := groupEntityPromptContext(pipe, *sh)
		addFacts(&sceneFacts, seenScene, scene)
		addFacts(&propFacts, seenProp, props)
		addFacts(&charFacts, seenChar, groupCharacterPromptContext(pipe, *sh))
	}
	prompt := strings.TrimSpace(appendEntityPromptContext("", sceneFacts, propFacts, input.References, charFacts))
	if spatial := groupSpatialPrompt(pipe, g); spatial != "" {
		prompt = appendPromptLine(prompt, spatial)
	}
	if g.GuideVideoAssetRef != "" {
		prompt = appendPromptLine(prompt, "【参考视频】本组人物运动、站位、镜头运动与节奏以所附参考视频为引导，但人物外观、服装、道具以文字设定为准。")
	}
	if len(input.Shots) > 0 && g.ControlMode == ControlModeKeyframe {
		if id := strings.TrimSpace(input.Shots[0].StartFrameAssetRef); id != "" {
			prompt = appendPromptLine(prompt, fmt.Sprintf("【首帧条件】本组首帧为图%d，画面、人物站位、道具位置和光线必须从该静帧开始。", omniImageOrdinal(input.References, id)))
		}
	}
	if g.ControlMode == ControlModeContinueTail {
		if id := strings.TrimSpace(g.ContinuationFrameAssetRef); id != "" {
			prompt = appendPromptLine(prompt, fmt.Sprintf("【尾帧延续】本组首帧为图%d，取自上一镜头组最后一帧；动作、站位、道具位置和光线必须从该帧连续接续。", omniImageOrdinal(input.References, id)))
		}
	}
	if g.ControlMode == ControlModeExtendTail {
		prompt = appendPromptLine(prompt, "【尾段延展】本组源视频取自上一镜头组结尾的一段连续视频；人物站位、道具位置、光线和镜头运动必须从该视频结尾继续，不要重新起幅或切回静态首帧。")
	}
	// Reference-driven groups inherit the visual treatment from their images
	// (identity/wardrobe/scene/prop/keyframes). Repeating a style paragraph in
	// the motion prompt duplicates — and can fight — the styled frames, so the
	// text hint is only the fallback when a group has no reference at all.
	if len(input.References) == 0 {
		style := strings.TrimSpace(styleAnchor)
		if style == "" {
			style = groupStyleHint(pipe)
		}
		if style != "" {
			if hasHanText(prompt) {
				prompt = appendPromptLine(prompt, "【视觉风格】"+style)
			} else {
				prompt = appendPromptLine(prompt, "[Visual style] "+style)
			}
		}
	}
	input.ScenePrompt = prompt
	input.NegativePrompt = strings.Join(dedupeStrings(negative), "\n")
	return input, nil
}

// groupStyleHint returns the compact visual treatment used as the text-only
// fallback. The stored style anchor is already the normalized preset prompt.
func shotLightingPrompt(plan *LightingPlan) string {
	if plan == nil {
		return ""
	}
	var parts []string
	add := func(value string) {
		if value = strings.TrimSpace(value); value != "" {
			parts = append(parts, value)
		}
	}
	add(plan.MotivatedSource)
	add(plan.Direction)
	add(plan.Quality)
	add(plan.Color)
	add(plan.Change)
	return strings.Join(parts, "；")
}

// groupSpatialPrompt defines the shared physical space before the timestamped
// shots. Axis A/B is only a continuity token: the vendor also needs a concrete
// camera-side definition. An authored axis_description is authoritative; the
// locked composition of the first shot on that side is the deterministic
// baseline for already-locked blueprints.
// validateGroupSpatialDefinitions rejects abstract A/B labels at both compile
// and submit. A composition describes what is visible, not where the camera is,
// so it cannot stand in for a physical camera-side definition.
func validateGroupSpatialDefinitions(pipe *ScriptPipeline, g ShotGroupPlan) error {
	for _, shotID := range g.ShotIDs {
		sh := shotByID(pipe, shotID)
		if sh == nil || sh.Blocking == nil {
			continue
		}
		side := strings.TrimSpace(sh.Blocking.AxisSide)
		if (side == "A" || side == "B") && strings.TrimSpace(sh.Blocking.AxisDescription) == "" {
			return fmt.Errorf("shot %s uses axis side %s without blocking.axis_description; define the relationship line, the camera's physical side and its viewing direction before generation", shotID, side)
		}
	}
	return nil
}

// groupSpatialPrompt defines the shared physical space before the timestamped
// shots. Missing definitions remain visible in read-only previews, while the
// deterministic guard above prevents them from reaching a paid generation.
func groupSpatialPrompt(pipe *ScriptPipeline, g ShotGroupPlan) string {
	type axisRow struct{ id, side, definition string }
	var rows []axisRow
	seen := map[string]bool{}
	for _, shotID := range g.ShotIDs {
		sh := shotByID(pipe, shotID)
		if sh == nil || sh.Blocking == nil {
			continue
		}
		blocking := sh.Blocking
		id, side := strings.TrimSpace(blocking.AxisID), strings.TrimSpace(blocking.AxisSide)
		if id == "" && side == "" {
			continue
		}
		key := id + "|" + side
		if seen[key] {
			continue
		}
		seen[key] = true
		definition := strings.TrimSpace(blocking.AxisDescription)
		if definition == "" && (side == "A" || side == "B") {
			definition = "空间定义缺失：需要在镜头编辑中补充关系轴、摄像机实际所在侧和拍摄方向；本组不可编译生成"
		}
		if definition == "" {
			continue
		}
		rows = append(rows, axisRow{id: id, side: side, definition: definition})
	}
	var b strings.Builder
	b.WriteString("空间调度：")
	for _, shotID := range g.ShotIDs {
		sh := shotByID(pipe, shotID)
		if sh == nil || sh.Spatial == nil {
			continue
		}
		fmt.Fprintf(&b, "\n- 本镜机位 %s：从%s朝%s拍摄，%s，%dmm。", sh.Spatial.Camera.CameraID, sh.Spatial.Camera.StationName, sh.Spatial.Camera.TargetName, sh.Spatial.Camera.Movement, int(sh.Spatial.Camera.Start.LensMM))
		if space := spaceByID(pipe, sh.Spatial.SpaceID); space != nil {
			for _, mark := range sh.Spatial.Entry {
				if anchor := anchorByID(space, mark.AnchorID); anchor != nil {
					fmt.Fprintf(&b, "\n- %s 入场站位：%s。", characterName(pipe, mark.CharacterID), anchor.Name)
				}
			}
		}
	}
	for _, row := range rows {
		b.WriteString("\n- ")
		if row.id != "" {
			b.WriteString("关系轴 " + row.id)
		} else {
			b.WriteString("人物关系轴")
		}
		switch row.side {
		case "A", "B":
			fmt.Fprintf(&b, "（%s 侧）：%s", row.side, row.definition)
		case "on_axis":
			b.WriteString("（轴上机位）：" + row.definition)
		default:
			b.WriteString("：" + row.definition)
		}
	}
	if len(rows) > 0 {
		b.WriteString("\n- 同一关系轴的后续机位保持上述空间方向；不得镜像翻转人物画面左右、朝向或持物手，不得无动机跳到轴线另一侧。")
	}
	if b.Len() == len("空间调度：") {
		return ""
	}
	return b.String()
}

// shotBlockingPrompt turns the locked editorial blocking into explicit spatial
// constraints for the video model. The structured enum values remain useful to
// seam checks and grouping, but raw left/right or axis A/B tokens are not a
// sufficient generation instruction. Names are resolved here so the model sees
// the same character and prop vocabulary as the entity prompt context.
func shotBlockingPrompt(pipe *ScriptPipeline, blocking *ShotBlocking) string {
	if blocking == nil {
		return ""
	}
	var lines []string
	if len(blocking.Subjects) > 0 {
		entry := make([]string, 0, len(blocking.Subjects))
		hasExit := false
		for _, subject := range blocking.Subjects {
			entry = append(entry, blockingSubjectPrompt(pipe, subject, false))
			if (subject.ExitScreenSide != "" && subject.ExitScreenSide != subject.ScreenSide) ||
				(subject.ExitFacing != "" && subject.ExitFacing != subject.Facing) ||
				(len(subject.ExitHandProps) > 0 && !sameStringSet(subject.ExitHandProps, subject.HandProps)) {
				hasExit = true
			}
		}
		lines = append(lines, "开始："+strings.Join(entry, "；"))
		if hasExit {
			// Once any subject actually changes, render the complete final
			// arrangement. Undeclared or identical exit fields inherit entry state.
			exit := make([]string, 0, len(blocking.Subjects))
			for _, subject := range blocking.Subjects {
				exit = append(exit, blockingSubjectPrompt(pipe, subject, true))
			}
			lines = append(lines, "结束："+strings.Join(exit, "；"))
		}
	}
	if len(blocking.Anchors) > 0 {
		lines = append(lines, "空间锚点："+strings.Join(dedupeStrings(blocking.Anchors), "、"))
	}
	axisID := strings.TrimSpace(blocking.AxisID)
	axisSide := strings.TrimSpace(blocking.AxisSide)
	if axisID != "" || axisSide != "" {
		var rule string
		switch axisSide {
		case "A", "B":
			rule = "遵循本组【空间调度】定义的机位侧；本组不要越轴"
		case "on_axis":
			rule = "遵循本组【空间调度】定义的轴上机位；本组不要无过渡跳到另一侧"
		default:
			rule = "保持人物关系轴一致；本组不要越轴"
		}
		if axisID != "" {
			rule = "关系轴 " + axisID + "，" + rule
		}
		lines = append(lines, "轴线："+rule)
	}
	return strings.Join(lines, "\n")
}

func blockingSubjectPrompt(pipe *ScriptPipeline, subject SubjectBlocking, exit bool) string {
	name := characterName(pipe, subject.CharacterID)
	if name == "" {
		name = strings.TrimSpace(subject.CharacterID)
	}
	side, facing := subject.ScreenSide, subject.Facing
	props := subject.HandProps
	if exit {
		side, facing, props = subject.ExitSide(), subject.ExitFace(), subject.ExitProps()
	}
	parts := []string{name}
	if text := blockingScreenSidePrompt(side); text != "" {
		parts = append(parts, text)
	}
	if text := blockingDepthPrompt(subject.Depth); text != "" {
		parts = append(parts, text)
	}
	if text := blockingFacingPrompt(facing); text != "" {
		parts = append(parts, text)
	}
	if gaze := blockingGazePrompt(pipe, subject.GazeRef); gaze != "" {
		parts = append(parts, "视线看向"+gaze)
	}
	for _, hand := range props {
		if text := blockingHandPropPrompt(pipe, hand); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "，")
}

func blockingScreenSidePrompt(side string) string {
	switch side {
	case "left":
		return "画面左"
	case "center":
		return "画面中"
	case "right":
		return "画面右"
	default:
		return ""
	}
}

func blockingDepthPrompt(depth string) string {
	switch depth {
	case "fg":
		return "前景"
	case "mg":
		return "中景层"
	case "bg":
		return "后景"
	default:
		return ""
	}
}

func blockingFacingPrompt(facing string) string {
	switch facing {
	case "toward":
		return "面向镜头"
	case "away":
		return "背对镜头"
	case "profile":
		return "侧身"
	case "camera_left":
		return "朝画面左"
	case "camera_right":
		return "朝画面右"
	default:
		return ""
	}
}

func blockingGazePrompt(pipe *ScriptPipeline, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if normalizeToken(ref) == "offscreen" {
		return "画外"
	}
	if name := characterName(pipe, ref); name != "" {
		return name
	}
	if name := blockingPropName(pipe, ref); name != ref {
		return name
	}
	return ref
}

func blockingHandPropPrompt(pipe *ScriptPipeline, raw string) string {
	parts := strings.SplitN(strings.TrimSpace(raw), ":", 2)
	propID := strings.TrimSpace(parts[0])
	if propID == "" {
		return ""
	}
	name := blockingPropName(pipe, propID)
	hand := ""
	if len(parts) == 2 {
		hand = normalizeToken(parts[1])
	}
	switch hand {
	case "left", "left_hand", "左手":
		return "左手持" + name
	case "right", "right_hand", "右手":
		return "右手持" + name
	case "both", "both_hands", "双手":
		return "双手持" + name
	default:
		return "手持" + name
	}
}

func blockingPropName(pipe *ScriptPipeline, id string) string {
	if pipe != nil && pipe.EntityRegistry != nil {
		for _, prop := range pipe.EntityRegistry.Props {
			if prop.ElementID == id && strings.TrimSpace(prop.Name) != "" {
				return strings.TrimSpace(prop.Name)
			}
		}
	}
	return id
}

func shotPerformancePrompt(pipe *ScriptPipeline, plans []PerformancePlan) string {
	var rows []string
	for _, plan := range plans {
		name := characterName(pipe, plan.CharacterID)
		if name == "" {
			name = strings.TrimSpace(plan.CharacterID)
		}
		var parts []string
		add := func(value string) {
			if value = strings.TrimSpace(value); value != "" {
				parts = append(parts, value)
			}
		}
		switch {
		case plan.StartPose != "" && plan.EndPose != "":
			add(plan.StartPose + "→" + plan.EndPose)
		case plan.StartPose != "":
			add(plan.StartPose)
		case plan.EndPose != "":
			add(plan.EndPose)
		}
		if plan.GazeTarget != "" {
			add("视线 " + plan.GazeTarget)
		}
		switch {
		case plan.StartExpression != "" && plan.EndExpression != "":
			add(plan.StartExpression + "→" + plan.EndExpression)
		case plan.StartExpression != "":
			add(plan.StartExpression)
		case plan.EndExpression != "":
			add(plan.EndExpression)
		}
		add(plan.HandPropAction)
		if len(parts) == 0 {
			continue
		}
		if name != "" {
			rows = append(rows, name+"："+strings.Join(parts, "，"))
		} else {
			rows = append(rows, strings.Join(parts, "，"))
		}
	}
	return strings.Join(rows, "；")
}

func groupStyleHint(pipe *ScriptPipeline) string {
	if pipe == nil || pipe.StoryMap == nil {
		return ""
	}
	style := strings.TrimSpace(pipe.StoryMap.StyleAnchor)
	if style == "" {
		return ""
	}
	runes := []rune(style)
	if len(runes) > 120 {
		style = strings.TrimSpace(string(runes[:120]))
	}
	return style
}

func appendPromptLine(prompt, line string) string {
	if strings.TrimSpace(prompt) == "" {
		return line
	}
	return prompt + "\n\n" + line
}

func hasHanText(text string) bool {
	for _, r := range text {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

func groupReferenceAssetsForPlan(pipe *ScriptPipeline, g ShotGroupPlan) []port.OmniReference {
	var refs []port.OmniReference
	for _, shotID := range g.ShotIDs {
		if sh := shotByID(pipe, shotID); sh != nil {
			refs = mergeGroupRefs(refs, groupReferenceAssets(pipe, *sh, 0, g.AllowAudio))
		}
	}
	// The plan is the compile-time authority on what fit the model's reference
	// budget. Re-resolving bindings may surface newer assets, but submitting more
	// than the plan promised would break the locked manifest.
	if len(g.ReferenceAssets) == 0 {
		return refs
	}
	byAsset := make(map[string]port.OmniReference, len(refs))
	for _, r := range refs {
		byAsset[r.AssetRef] = r
	}
	out := make([]port.OmniReference, 0, len(g.ReferenceAssets))
	for _, id := range g.ReferenceAssets {
		if r, ok := byAsset[id]; ok {
			out = append(out, r)
		}
	}
	return out
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// CompileShotGroups deterministically compiles every locked group into a typed
// OmniVideoRequest. audioTracks supplies the deterministic TTS tracks required
// by audio_driven groups (keyed by group id); missing tracks fail loud.
// repairNotes injects one semantic repair round's findings per group.
func CompileShotGroups(pipe *ScriptPipeline, modelProfile string, capability port.OmniCapability, semantic string, audioTracks map[string]*port.OmniAudioTrack, repairNotes map[string]string, styleAnchor, resolution, aspectRatio string) (*ShotGroupCompileResult, error) {
	groups, err := BuildShotGroups(pipe, capability)
	if err != nil {
		return nil, err
	}
	return CompileShotGroupPlans(pipe, groups, modelProfile, capability, semantic, audioTracks, repairNotes, styleAnchor, resolution, aspectRatio)
}

// CompileShotGroupPlans compiles already-built plans. The production service
// uses it after resolving continue_tail frames so the published group and the
// submit path share one deterministic grouping.
func CompileShotGroupPlans(pipe *ScriptPipeline, groups []ShotGroupPlan, modelProfile string, capability port.OmniCapability, semantic string, audioTracks map[string]*port.OmniAudioTrack, repairNotes map[string]string, styleAnchor, resolution, aspectRatio string) (*ShotGroupCompileResult, error) {
	result := &ShotGroupCompileResult{Groups: groups}
	for _, g := range groups {
		if strings.TrimSpace(g.PendingReason) != "" {
			continue
		}
		if err := validateGroupSpatialDefinitions(pipe, g); err != nil {
			return nil, fmt.Errorf("group %s: %w", g.GroupID, err)
		}
		input, err := groupInput(pipe, g, styleAnchor, resolution, aspectRatio)
		if err != nil {
			return nil, err
		}
		input.RepairNote = repairNotes[g.GroupID]
		sem, err := selectGroupSemantic(g, capability, semantic, len(input.References) > 0)
		if err != nil {
			return nil, err
		}
		if capability.FramesExcludeReferences && sem == port.SemanticKeyframedShot {
			for _, ref := range input.References {
				if ref.Role != "start_frame" && ref.Role != "end_frame" {
					return nil, fmt.Errorf("group %s: model %s temporal frames are exclusive with reference media; split the group, unbind the frames, or choose a model that combines them", g.GroupID, capability.ModelID)
				}
			}
		}
		if sem == port.SemanticAudioDriven {
			track := audioTracks[g.GroupID]
			if track == nil {
				return nil, fmt.Errorf("group %s is audio_driven but no deterministic audio track was provided; generate the TTS track first (fake audio is not allowed)", g.GroupID)
			}
			input.AudioTrack = track
		}
		compiled, err := port.CompileOmniGroup(input, sem, modelProfile, capability)
		if err != nil {
			return nil, fmt.Errorf("group %s: %w", g.GroupID, err)
		}
		result.Compiled = append(result.Compiled, *compiled)
		result.CompiledGroupIDs = append(result.CompiledGroupIDs, g.GroupID)
		result.Warnings = append(result.Warnings, compiled.Warnings...)
	}
	return result, nil
}

// locationReferenceAssetForShot rejects an environment image whose recorded
// viewpoint contradicts the shot camera or visible anchors. Text-only scene
// facts remain; a wrong viewpoint is never presented as matching evidence.
func locationReferenceAssetForShot(pipe *ScriptPipeline, sh ShotListItem) string {
	location := locationByID(pipe, sh.LocationID)
	if location == nil {
		return ""
	}
	for _, look := range location.Looks {
		if look.LookID != sh.LocationLookID && look.ExistingLookID != sh.LocationLookID {
			continue
		}
		if sh.Spatial == nil {
			return look.ReferenceAssetID
		}
		if look.CameraAnchorID != "" && look.CameraAnchorID != sh.Spatial.Camera.StationAnchorID {
			return ""
		}
		if len(look.VisibleAnchorIDs) > 0 {
			visible := map[string]bool{}
			for _, id := range look.VisibleAnchorIDs {
				visible[id] = true
			}
			required := []string{sh.Spatial.Camera.TargetAnchorID}
			for _, mark := range sh.Spatial.Entry {
				required = append(required, mark.AnchorID)
			}
			for _, id := range required {
				if id != "" && !visible[id] {
					return ""
				}
			}
		}
		return look.ReferenceAssetID
	}
	return ""
}
