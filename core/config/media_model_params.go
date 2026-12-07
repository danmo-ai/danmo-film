package config

import (
	"fmt"
	"strings"
)

// OmniCapabilityRow is the verified video capability catalog entry
// (providers.video_model_params). Capabilities are configuration-owned facts,
// never guessed from model names. Legacy per-shot mode catalogs are removed.
type OmniCapabilityRow struct {
	OmniMultishot           bool     `json:"omni_multishot,omitempty"`
	ReferenceGroup          bool     `json:"reference_group,omitempty"`
	AudioDriven             bool     `json:"audio_driven,omitempty"`
	NativeAudio             bool     `json:"native_audio,omitempty"`
	ReferenceImage          bool     `json:"reference_image,omitempty"`
	ReferenceVideo          bool     `json:"reference_video,omitempty"`
	ReferenceAudio          bool     `json:"reference_audio,omitempty"`
	KeyframedShot           bool     `json:"keyframed_shot,omitempty"`
	FirstFrame              bool     `json:"first_frame,omitempty"`
	LastFrame               bool     `json:"last_frame,omitempty"`
	VideoExtend             bool     `json:"video_extend,omitempty"`
	Native3D                bool     `json:"native_3d,omitempty"`
	CameraTrajectory        bool     `json:"camera_trajectory,omitempty"`
	FramesExcludeReferences bool     `json:"frames_exclude_references,omitempty"`
	MaxGroupDuration        float64  `json:"max_group_duration,omitempty"`
	MinGroupDuration        float64  `json:"min_group_duration,omitempty"`
	MaxReferences           int      `json:"max_references,omitempty"`
	SupportedResolutions    []string `json:"supported_resolutions,omitempty"`
	// ResolutionPresets expands each vendor-priced resolution tier into the
	// landscape (16:9) and portrait (9:16) pixel sizes that tier bills at.
	// SupportedResolutions stays the vendor-facing label list (480P/768P/2K);
	// presets are the Film output sizes for the same price tier.
	ResolutionPresets []OmniResolutionPreset `json:"resolution_presets,omitempty"`
	FPS               []float64              `json:"fps,omitempty"`
}

// OmniResolutionPreset is one vendor price tier with its horizontal and
// vertical output sizes. Tier labels match the vendor API's resolution enum.
type OmniResolutionPreset struct {
	Tier      string `json:"tier"`
	Landscape string `json:"landscape"`
	Portrait  string `json:"portrait"`
}

// OmniCapabilityMap returns providers.video_model_params keyed by bare model id.
func OmniCapabilityMap(s Settings) map[string]OmniCapabilityRow {
	return parseOmniCapabilityMap(s.Map("providers")["video_model_params"])
}

// ResolveOmniCapability returns the verified row for a model ref; fails loud
// when the model has no capability entry (no name-based guessing).
func ResolveOmniCapability(s Settings, modelRef string) (OmniCapabilityRow, error) {
	bare := bareModelID(modelRef)
	if bare == "" {
		return OmniCapabilityRow{}, fmt.Errorf("empty model ref")
	}
	row, ok := OmniCapabilityMap(s)[bare]
	if !ok {
		return OmniCapabilityRow{}, fmt.Errorf("model %q has no verified capability row; add providers.video_model_params (Wan 3.0 / LTX 2.5 / MiniMax H3)", bare)
	}
	if !row.OmniMultishot && !row.ReferenceGroup && !row.AudioDriven && !row.KeyframedShot && !row.VideoExtend {
		return OmniCapabilityRow{}, fmt.Errorf("model %q 不符合原生多镜头生产契约 (no omni_multishot/reference_group/audio_driven capability)", bare)
	}
	if row.MaxGroupDuration <= 0 {
		return OmniCapabilityRow{}, fmt.Errorf("model %q capability requires max_group_duration", bare)
	}
	return row, nil
}

// HasVerifiedOmniCapability reports whether the model has a usable row.
func HasVerifiedOmniCapability(s Settings, modelRef string) bool {
	_, err := ResolveOmniCapability(s, modelRef)
	return err == nil
}

func parseOmniCapabilityMap(raw any) map[string]OmniCapabilityRow {
	out := map[string]OmniCapabilityRow{}
	m, ok := raw.(map[string]any)
	if !ok || m == nil {
		return out
	}
	for id, v := range m {
		id = strings.TrimSpace(id)
		row, ok := v.(map[string]any)
		if !ok || id == "" {
			continue
		}
		c := OmniCapabilityRow{
			OmniMultishot:           boolAny(row["omni_multishot"], false),
			ReferenceGroup:          boolAny(row["reference_group"], false),
			AudioDriven:             boolAny(row["audio_driven"], false),
			NativeAudio:             boolAny(row["native_audio"], false),
			ReferenceImage:          boolAny(row["reference_image"], false),
			ReferenceVideo:          boolAny(row["reference_video"], false),
			ReferenceAudio:          boolAny(row["reference_audio"], false),
			KeyframedShot:           boolAny(row["keyframed_shot"], false),
			FirstFrame:              boolAny(row["first_frame"], false),
			LastFrame:               boolAny(row["last_frame"], false),
			VideoExtend:             boolAny(row["video_extend"], false),
			FramesExcludeReferences: boolAny(row["frames_exclude_references"], false),
			MaxReferences:           intAny(row["max_references"]),
			SupportedResolutions:    stringSliceAny(row["supported_resolutions"]),
			ResolutionPresets:       parseResolutionPresets(row["resolution_presets"]),
		}
		if f, ok := asFloat(row["max_group_duration"]); ok {
			c.MaxGroupDuration = f
		}
		if f, ok := asFloat(row["min_group_duration"]); ok {
			c.MinGroupDuration = f
		}
		c.FPS = floatSliceAny(row["fps"])
		out[id] = c
	}
	return out
}

// OmniCapabilityToAny serializes the capability catalog for settings JSON.
func OmniCapabilityToAny(m map[string]OmniCapabilityRow) map[string]any {
	out := make(map[string]any, len(m))
	for id, c := range m {
		row := map[string]any{
			"omni_multishot": c.OmniMultishot, "reference_group": c.ReferenceGroup,
			"audio_driven": c.AudioDriven, "native_audio": c.NativeAudio,
			"reference_image": c.ReferenceImage, "reference_video": c.ReferenceVideo,
			"reference_audio": c.ReferenceAudio, "keyframed_shot": c.KeyframedShot,
			"first_frame": c.FirstFrame, "last_frame": c.LastFrame, "video_extend": c.VideoExtend,
			"frames_exclude_references": c.FramesExcludeReferences,
		}
		if c.MaxGroupDuration > 0 {
			row["max_group_duration"] = c.MaxGroupDuration
		}
		if c.MinGroupDuration > 0 {
			row["min_group_duration"] = c.MinGroupDuration
		}
		if c.MaxReferences > 0 {
			row["max_references"] = c.MaxReferences
		}
		if len(c.SupportedResolutions) > 0 {
			row["supported_resolutions"] = stringsToAny(c.SupportedResolutions)
		}
		if len(c.ResolutionPresets) > 0 {
			row["resolution_presets"] = resolutionPresetsToAny(c.ResolutionPresets)
		}
		if len(c.FPS) > 0 {
			fps := make([]any, len(c.FPS))
			for i, f := range c.FPS {
				fps[i] = f
			}
			row["fps"] = fps
		}
		out[id] = row
	}
	return out
}

// ApplyOmniCapabilityToModelRow merges verified capabilities into a registry row.
func ApplyOmniCapabilityToModelRow(row map[string]any, c OmniCapabilityRow) map[string]any {
	out := map[string]any{}
	for k, v := range row {
		out[k] = v
	}
	capability := map[string]any{
		"omni_multishot": c.OmniMultishot, "reference_group": c.ReferenceGroup,
		"audio_driven": c.AudioDriven, "native_audio": c.NativeAudio,
		"reference_image": c.ReferenceImage, "reference_video": c.ReferenceVideo,
		"reference_audio": c.ReferenceAudio, "keyframed_shot": c.KeyframedShot,
		"first_frame": c.FirstFrame, "last_frame": c.LastFrame, "video_extend": c.VideoExtend,
		"frames_exclude_references": c.FramesExcludeReferences,
	}
	if c.MaxGroupDuration > 0 {
		capability["max_group_duration"] = c.MaxGroupDuration
	}
	if c.MinGroupDuration > 0 {
		capability["min_group_duration"] = c.MinGroupDuration
	}
	if c.MaxReferences > 0 {
		capability["max_references"] = c.MaxReferences
	}
	if len(c.SupportedResolutions) > 0 {
		capability["supported_resolutions"] = stringsToAny(c.SupportedResolutions)
	}
	if len(c.ResolutionPresets) > 0 {
		capability["resolution_presets"] = resolutionPresetsToAny(c.ResolutionPresets)
	}
	if len(c.FPS) > 0 {
		fps := make([]any, len(c.FPS))
		for i, f := range c.FPS {
			fps[i] = f
		}
		capability["fps"] = fps
	}
	out["capability"] = capability
	return out
}

// SeedOmniCapabilities — verified Wan 3.0 / LTX 2.5 / MiniMax H3 rows only.
// Sources: Wan3.0 video generation API reference (2–30s, ≤10 ref images / ≤5 ref
// videos / ≤5 ref audios, 480P/720P/1080P, native audio, edit/extend via
// reference_video); LTX-2.5 support matrix (fast 6–20s @720p/1080p 24/25fps,
// pro 6–10s, audio-to-video length follows audio); MiniMax H3 V2 API
// (4–15s, 480P/768P/2K, ≤9 ref images / ≤3 ref videos / ≤3 ref audios,
// generate_audio flag, no native multishot promise).
func SeedOmniCapabilities() map[string]OmniCapabilityRow {
	// Vendor-billed resolution tiers expanded to 16:9 / 9:16 output sizes.
	// Pixel sizes follow each vendor's own resolution table, not a shared guess:
	//   Wan 3.0     480P 832×480   720P 1280×720   1080P 1920×1080
	//   Seedance 1.0 480P 864×480   720P 1248×704   1080P 1920×1088
	//   MiniMax H3  480P 864×480   768P 1344×768   2K 2560×1440
	//   LTX 2.5     720P/1080P/2K/4K standard 16:9 / 9:16 pairs
	wanPresets := []OmniResolutionPreset{
		{Tier: "480P", Landscape: "832x480", Portrait: "480x832"},
		{Tier: "720P", Landscape: "1280x720", Portrait: "720x1280"},
		{Tier: "1080P", Landscape: "1920x1080", Portrait: "1080x1920"},
	}
	h3Presets := []OmniResolutionPreset{
		{Tier: "480P", Landscape: "864x480", Portrait: "480x864"},
		{Tier: "768P", Landscape: "1344x768", Portrait: "768x1344"},
		{Tier: "2K", Landscape: "2560x1440", Portrait: "1440x2560"},
	}
	seedancePresets := []OmniResolutionPreset{
		{Tier: "480P", Landscape: "864x480", Portrait: "480x864"},
		{Tier: "720P", Landscape: "1248x704", Portrait: "704x1248"},
		{Tier: "1080P", Landscape: "1920x1088", Portrait: "1088x1920"},
	}
	ltxPresets := []OmniResolutionPreset{
		{Tier: "720P", Landscape: "1280x720", Portrait: "720x1280"},
		{Tier: "1080P", Landscape: "1920x1080", Portrait: "1080x1920"},
		{Tier: "2K", Landscape: "2560x1440", Portrait: "1440x2560"},
		{Tier: "4K", Landscape: "3840x2160", Portrait: "2160x3840"},
	}
	ltxMakePresets := []OmniResolutionPreset{
		{Tier: "720P", Landscape: "1280x720", Portrait: "720x1280"},
		{Tier: "1080P", Landscape: "1920x1080", Portrait: "1080x1920"},
	}
	wan := OmniCapabilityRow{
		OmniMultishot: true, ReferenceGroup: true, VideoExtend: true, NativeAudio: true,
		ReferenceImage: true, ReferenceVideo: true, ReferenceAudio: true,
		KeyframedShot: true, FirstFrame: true, LastFrame: true, FramesExcludeReferences: true,
		MaxGroupDuration: 30, MinGroupDuration: 2, MaxReferences: 20,
		SupportedResolutions: []string{"480P", "720P", "1080P"},
		ResolutionPresets:    wanPresets,
		FPS:                  []float64{30},
	}
	h3 := OmniCapabilityRow{
		ReferenceGroup: true, NativeAudio: true,
		ReferenceImage: true, ReferenceVideo: true, ReferenceAudio: true,
		KeyframedShot: true, FirstFrame: true, LastFrame: true, FramesExcludeReferences: true,
		MaxGroupDuration: 15, MinGroupDuration: 4, MaxReferences: 15,
		SupportedResolutions: []string{"480P", "768P", "2K"},
		ResolutionPresets:    h3Presets,
	}
	h3Fast := h3
	h3Fast.SupportedResolutions = []string{"480P", "768P"}
	h3Fast.ResolutionPresets = h3Presets[:2]
	h3Max := h3Fast
	h3Max.MinGroupDuration = 5
	ltxFast := OmniCapabilityRow{
		OmniMultishot: true, AudioDriven: true, KeyframedShot: true, FirstFrame: true, NativeAudio: true,
		ReferenceImage:   true,
		MaxGroupDuration: 20, MinGroupDuration: 6, MaxReferences: 1,
		SupportedResolutions: []string{
			"1280x720", "720x1280", "720x720", "1080x720", "720x1080",
			"1920x1080", "1080x1920", "1080x1080", "1620x1080", "1080x1620",
			"2560x1440", "1440x2560", "1440x1440", "2160x1440", "1440x2160",
			"3840x2160", "2160x3840", "2160x2160", "3240x2160", "2160x3240",
		},
		ResolutionPresets: ltxPresets,
		FPS:               []float64{24, 25, 48, 50},
	}
	ltxPro := ltxFast
	ltxPro.MaxGroupDuration = 10
	// Seedance 1.0 pro: verified first/last frame + reference modes (exclusive),
	// 2–12s, 480p/720p/1080p, silent output. No true source-video extension.
	seedancePro := OmniCapabilityRow{
		ReferenceGroup: true, KeyframedShot: true, FirstFrame: true, LastFrame: true,
		FramesExcludeReferences: true,
		ReferenceImage:          true, ReferenceVideo: true,
		MaxGroupDuration: 12, MinGroupDuration: 2, MaxReferences: 5,
		SupportedResolutions: []string{"480P", "720P", "1080P"},
		ResolutionPresets:    seedancePresets,
		FPS:                  []float64{24},
	}
	// Danmo Make local LTX 2.5: Ref2VA reference groups (≤5 images, ≤2 audios,
	// audio needs a subject image), first-frame image-to-video, synchronized
	// native audio, ≤20s, single-shot only (no native multishot promise).
	ltxMake := OmniCapabilityRow{
		ReferenceGroup: true, NativeAudio: true,
		ReferenceImage: true, ReferenceAudio: true,
		KeyframedShot: true, FirstFrame: true,
		MaxGroupDuration: 20, MinGroupDuration: 1, MaxReferences: 5,
		SupportedResolutions: []string{"1280x720", "720x1280", "1920x1080", "1080x1920"},
		ResolutionPresets:    ltxMakePresets,
		FPS:                  []float64{24, 25},
	}
	return map[string]OmniCapabilityRow{
		"wan3.0-video":                   wan,
		"wan3.0-video-prime":             wan,
		"ltx-2.5-distilled":              ltxMake,
		"doubao-seedance-1-0-pro-250528": seedancePro,
		"MiniMax-H3":                     h3,
		"MiniMax-H3-Highspeed":           h3Fast,
		"MiniMax-H3-Lite":                h3Fast,
		"MiniMax-H3-NC":                  h3Fast,
		"MiniMax-H3-Max":                 h3Max,
		"MiniMax-H3-Max-Turbo":           h3Max,
		"MiniMax-H3-MG": func() OmniCapabilityRow {
			r := h3
			r.SupportedResolutions = []string{"768P", "2K"}
			r.ResolutionPresets = h3Presets[1:]
			return r
		}(),
		"ltx-2-5-fast": ltxFast,
		"ltx-2-5-pro":  ltxPro,
	}
}

// ensureOmniCapabilitySeeds fills missing keys from verified rows (never
// overwrites user rows) and drops legacy per-shot catalog entries.
func ensureOmniCapabilitySeeds(s Settings) {
	providers := s.Map("providers")
	caps := parseOmniCapabilityMap(providers["video_model_params"])
	if caps == nil {
		caps = map[string]OmniCapabilityRow{}
	}
	changed := providers["video_model_params"] == nil
	for id, seed := range SeedOmniCapabilities() {
		c, ok := caps[id]
		if !ok {
			caps[id] = seed
			changed = true
			continue
		}
		// Built-in price-tier presets are additive: fill rows saved before the
		// presets existed without overwriting any user-edited capability field.
		if len(c.ResolutionPresets) == 0 && len(seed.ResolutionPresets) > 0 {
			c.ResolutionPresets = seed.ResolutionPresets
			caps[id] = c
			changed = true
		}
	}
	for id, c := range caps {
		if !c.OmniMultishot && !c.ReferenceGroup && !c.AudioDriven && !c.KeyframedShot && !c.VideoExtend {
			delete(caps, id) // legacy modes/protocol rows are hard-cut, not migrated
			changed = true
		}
	}
	if changed {
		providers["video_model_params"] = OmniCapabilityToAny(caps)
	}
}

// ImageModelParams is per-model image capability (providers.image_model_params).
// Images only create versioned entity reference assets.
type ImageModelParams struct {
	Modes              []string `json:"modes,omitempty"` // t2i|i2i|edit|inpaint
	Protocol           string   `json:"protocol,omitempty"`
	MaxReferenceImages int      `json:"max_reference_images,omitempty"`
}

// ImageModelParamsMap returns providers.image_model_params keyed by bare model id.
func ImageModelParamsMap(s Settings) map[string]ImageModelParams {
	return parseImageModelParamsMap(s.Map("providers")["image_model_params"])
}

func parseImageModelParamsMap(raw any) map[string]ImageModelParams {
	out := map[string]ImageModelParams{}
	m, ok := raw.(map[string]any)
	if !ok || m == nil {
		return out
	}
	for id, v := range m {
		id = strings.TrimSpace(id)
		row, ok := v.(map[string]any)
		if !ok || id == "" {
			continue
		}
		out[id] = ImageModelParams{
			Modes:              stringSliceAny(row["modes"]),
			Protocol:           strings.TrimSpace(strAny(row["protocol"])),
			MaxReferenceImages: intAny(row["max_reference_images"]),
		}
	}
	return out
}

func parseResolutionPresets(raw any) []OmniResolutionPreset {
	arr, ok := raw.([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	out := make([]OmniResolutionPreset, 0, len(arr))
	for _, v := range arr {
		row, ok := v.(map[string]any)
		if !ok {
			continue
		}
		preset := OmniResolutionPreset{
			Tier:      strings.TrimSpace(strAny(row["tier"])),
			Landscape: strings.TrimSpace(strAny(row["landscape"])),
			Portrait:  strings.TrimSpace(strAny(row["portrait"])),
		}
		if preset.Tier == "" || preset.Landscape == "" || preset.Portrait == "" {
			continue
		}
		out = append(out, preset)
	}
	return out
}

func resolutionPresetsToAny(in []OmniResolutionPreset) []any {
	out := make([]any, 0, len(in))
	for _, p := range in {
		out = append(out, map[string]any{
			"tier":      p.Tier,
			"landscape": p.Landscape,
			"portrait":  p.Portrait,
		})
	}
	return out
}

func stringSliceAny(v any) []string {
	switch t := v.(type) {
	case []string:
		out := make([]string, 0, len(t))
		for _, s := range t {
			s = strings.TrimSpace(s)
			if s != "" {
				out = append(out, s)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(t))
		for _, raw := range t {
			s := strings.TrimSpace(fmt.Sprint(raw))
			if s != "" && s != "<nil>" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func floatSliceAny(v any) []float64 {
	switch t := v.(type) {
	case []float64:
		return append([]float64(nil), t...)
	case []any:
		out := make([]float64, 0, len(t))
		for _, raw := range t {
			if f, ok := asFloat(raw); ok && f > 0 {
				out = append(out, f)
			}
		}
		return out
	default:
		return nil
	}
}

func stringsToAny(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}

// ImageModelParamsToAny serializes image capability catalog.
func ImageModelParamsToAny(m map[string]ImageModelParams) map[string]any {
	out := make(map[string]any, len(m))
	for id, p := range m {
		row := map[string]any{}
		if len(p.Modes) > 0 {
			row["modes"] = stringsToAny(p.Modes)
		}
		if p.Protocol != "" {
			row["protocol"] = p.Protocol
		}
		if p.MaxReferenceImages > 0 {
			row["max_reference_images"] = p.MaxReferenceImages
		}
		if len(row) == 0 {
			continue
		}
		out[id] = row
	}
	return out
}

// ResolveImageModelParams looks up bare model id.
func ResolveImageModelParams(s Settings, modelRef string) ImageModelParams {
	bare := bareModelID(modelRef)
	if bare == "" {
		return ImageModelParams{}
	}
	return ImageModelParamsMap(s)[bare]
}

func bareModelID(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if i := strings.LastIndex(ref, "/"); i >= 0 && i+1 < len(ref) {
		return strings.TrimSpace(ref[i+1:])
	}
	return ref
}

// AssertSupportsImageMode fails when modes are configured and mode is absent.
func (p ImageModelParams) AssertSupportsImageMode(mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if len(p.Modes) == 0 {
		return nil
	}
	for _, m := range p.Modes {
		mm := strings.ToLower(strings.TrimSpace(m))
		if mm == mode || (mode == "i2i" && (mm == "img2img" || mm == "i2i")) {
			return nil
		}
	}
	return fmt.Errorf("model does not support image mode %q (supports: %s)", mode, strings.Join(p.Modes, ", "))
}

// ApplyImageParamsToModelRow merges image catalog into a registry row.
func ApplyImageParamsToModelRow(row map[string]any, p ImageModelParams) map[string]any {
	if len(p.Modes) == 0 && p.Protocol == "" && p.MaxReferenceImages == 0 {
		return row
	}
	out := map[string]any{}
	for k, v := range row {
		out[k] = v
	}
	if len(p.Modes) > 0 {
		out["modes"] = append([]string{}, p.Modes...)
	}
	if p.Protocol != "" {
		out["protocol"] = p.Protocol
	}
	params, _ := out["parameters"].(map[string]any)
	if params == nil {
		params = map[string]any{}
	} else {
		cp := map[string]any{}
		for k, v := range params {
			cp[k] = v
		}
		params = cp
	}
	if len(p.Modes) > 0 {
		params["modes"] = append([]string{}, p.Modes...)
		params["supports_img2img"] = modeListContains(p.Modes, "i2i") || modeListContains(p.Modes, "img2img")
		params["supports_i2i"] = params["supports_img2img"]
		params["supports_edit"] = modeListContains(p.Modes, "edit")
		params["supports_inpaint"] = modeListContains(p.Modes, "inpaint")
	}
	if p.MaxReferenceImages > 0 {
		params["max_reference_images"] = p.MaxReferenceImages
	}
	if p.Protocol != "" {
		params["protocol"] = p.Protocol
	}
	out["parameters"] = params
	return out
}

func modeListContains(modes []string, want string) bool {
	want = strings.ToLower(want)
	for _, m := range modes {
		if strings.EqualFold(strings.TrimSpace(m), want) {
			return true
		}
	}
	return false
}

// SeedImageModelParamsFromPresets — known image model capabilities.
func SeedImageModelParamsFromPresets() map[string]ImageModelParams {
	t2i := []string{"t2i"}
	t2iI2i := []string{"t2i", "i2i"}
	t2iI2iEdit := []string{"t2i", "i2i", "edit"}
	return map[string]ImageModelParams{
		"qwen-image-3.0-pro": {Modes: t2iI2iEdit, MaxReferenceImages: 4},
		"qwen-image":         {Modes: t2iI2i, MaxReferenceImages: 4},
		"wan2.7-image":       {Modes: t2iI2i, MaxReferenceImages: 4},
		"wan2.6-image":       {Modes: t2iI2i, MaxReferenceImages: 4},
		"z-image-turbo":      {Modes: t2iI2iEdit, MaxReferenceImages: 4},
		"image-01":           {Modes: t2i},
		"gpt-image-1":        {Modes: t2i},
	}
}

// ensureMediaModelParamsSeeds fills missing image keys from seed catalogs and
// replaces the video catalog with verified capability rows.
func ensureMediaModelParamsSeeds(s Settings) {
	providers := s.Map("providers")
	ensureOmniCapabilitySeeds(s)
	img := parseImageModelParamsMap(providers["image_model_params"])
	if img == nil {
		img = map[string]ImageModelParams{}
	}
	changed := providers["image_model_params"] == nil
	for id, p := range SeedImageModelParamsFromPresets() {
		if _, ok := img[id]; !ok {
			img[id] = p
			changed = true
		}
	}
	if changed {
		providers["image_model_params"] = ImageModelParamsToAny(img)
	}
}
