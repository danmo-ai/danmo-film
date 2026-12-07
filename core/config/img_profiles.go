package config

import (
	"fmt"
	"strings"
)

// KnownImageVendors are Image Provider presets (adapter kinds).
// Images only create versioned entity reference assets.
var KnownImageVendors = []string{"danmo-make", "dashscope", "minimax", "openai", "volcengine"}

// ImageProfile is one image provider instance (same shape as GenProfile / LLM).
type ImageProfile = GenProfile

// ImageVendorLabel returns a short default display name for an image preset.
func ImageVendorLabel(id string) string {
	switch NormalizeImageVendorID(id) {
	case "dashscope":
		return "阿里云"
	case "minimax":
		return "MiniMax"
	case "danmo-make":
		return "Danmo Make"
	case "openai":
		return "OpenAI"
	case "volcengine":
		return "火山引擎"
	default:
		return id
	}
}

// ImageVendorDefaultBaseURL returns the Settings default Base URL for an image preset.
func ImageVendorDefaultBaseURL(vendor string) string {
	switch NormalizeImageVendorID(vendor) {
	case "danmo-make":
		return "http://127.0.0.1:7800"
	case "dashscope":
		return "https://dashscope.aliyuncs.com"
	case "minimax":
		return "https://api.minimax.chat"
	case "openai":
		return "https://api.openai.com/v1"
	case "volcengine":
		return "https://ark.cn-beijing.volces.com"
	default:
		return ""
	}
}

// IsKnownImageVendor reports whether id is a known image adapter preset.
func IsKnownImageVendor(id string) bool {
	id = NormalizeImageVendorID(id)
	for _, k := range KnownImageVendors {
		if k == id {
			return true
		}
	}
	return false
}

func NormalizeImageVendorID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "dashscope":
		return "dashscope"
	case "minimax":
		return "minimax"
	case "danmo-make":
		return "danmo-make"
	case "openai":
		return "openai"
	case "volcengine":
		return "volcengine"
	default:
		return ""
	}
}

// ImageProfiles returns configured image provider instances.
func ImageProfiles(s Settings) []ImageProfile {
	return parseImageProfileObjects(s.Map("providers")["image_profiles"])
}

func parseImageProfileObjects(raw any) []ImageProfile {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]ImageProfile, 0, len(arr))
	seen := map[string]bool{}
	for _, v := range arr {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		p := parseImageProfileMap(m)
		if p.ID == "" || seen[p.ID] || !IsKnownImageVendor(p.Vendor) {
			continue
		}
		seen[p.ID] = true
		out = append(out, p)
	}
	return out
}

func parseImageProfileMap(m map[string]any) ImageProfile {
	id := strings.TrimSpace(strAny(m["id"]))
	vendor := NormalizeImageVendorID(strAny(m["vendor"]))
	label := strings.TrimSpace(strAny(m["label"]))
	if label == "" {
		label = ImageVendorLabel(vendor)
	}
	baseURL := strings.TrimSpace(strAny(m["base_url"]))
	if baseURL == "" {
		baseURL = ImageVendorDefaultBaseURL(vendor)
	}
	return ImageProfile{
		ID:      id,
		Label:   label,
		Vendor:  vendor,
		BaseURL: baseURL,
		APIKey:  SanitizeAPIKey(strAny(m["api_key"])),
		Enabled: boolAny(m["enabled"], true),
		Models:  parseGenModels(m),
	}
}

// FindImageProfile returns an image profile by instance id.
func FindImageProfile(s Settings, profileID string) (ImageProfile, bool) {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return ImageProfile{}, false
	}
	for _, p := range ImageProfiles(s) {
		if p.ID == profileID {
			return p, true
		}
	}
	return ImageProfile{}, false
}

// ListEnabledImageModels returns picker refs for enabled image profiles × models.
func ListEnabledImageModels(s Settings) []EnabledGenModel {
	var out []EnabledGenModel
	for _, p := range ImageProfiles(s) {
		if !p.Enabled {
			continue
		}
		plabel := p.Label
		if plabel == "" {
			plabel = ImageVendorLabel(p.Vendor)
		}
		for _, m := range p.Models {
			if !m.Enabled || strings.TrimSpace(m.ID) == "" {
				continue
			}
			ref := FormatLLMModelRef(p.ID, m.ID)
			label := m.Label
			if label == "" || label == m.ID {
				label = m.ID
			}
			out = append(out, EnabledGenModel{
				Ref:           ref,
				ID:            m.ID,
				Label:         label,
				ProviderID:    p.ID,
				ProviderLabel: plabel,
				Vendor:        NormalizeImageVendorID(p.Vendor),
			})
		}
	}
	return out
}

// DefaultImageModelID returns providers.image_default_model as profile_id/model_id.
func DefaultImageModelID(s Settings) string {
	def := strings.TrimSpace(s.String("providers", "image_default_model"))
	enabled := ListEnabledImageModels(s)
	if def != "" {
		for _, m := range enabled {
			if m.Ref == def {
				return m.Ref
			}
		}
	}
	if len(enabled) > 0 {
		return enabled[0].Ref
	}
	return ""
}

// FindImageVendorForModel returns the runtime binding for an image profile_id/model_id.
func FindImageVendorForModel(s Settings, ref string) (GenVendor, string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		ref = DefaultImageModelID(s)
	}
	if ref == "" {
		return GenVendor{}, "", fmt.Errorf("no image model configured")
	}
	providerID, modelID, err := ParseLLMModelRef(ref)
	if err != nil {
		return GenVendor{}, "", err
	}
	p, ok := FindImageProfile(s, providerID)
	if !ok {
		return GenVendor{}, "", fmt.Errorf("image provider %q not found", providerID)
	}
	if !p.Enabled {
		return GenVendor{}, "", fmt.Errorf("image provider %q is disabled", providerID)
	}
	for _, m := range p.Models {
		if m.Enabled && m.ID == modelID {
			return GenVendor{
				ID:      p.ID,
				Vendor:  NormalizeImageVendorID(p.Vendor),
				Enabled: p.Enabled,
				BaseURL: p.BaseURL,
				APIKey:  p.APIKey,
				Models:  p.Models,
			}, modelID, nil
		}
	}
	return GenVendor{}, "", fmt.Errorf("model %q is not enabled on image provider %q", modelID, providerID)
}

// ImageProfilesToAny serializes image profiles for settings JSON.
func ImageProfilesToAny(profiles []ImageProfile) []any {
	return genProfilesToAny(profiles, NormalizeImageVendorID)
}
