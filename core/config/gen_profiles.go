package config

import (
	"fmt"
	"strings"
)

// KnownGenVendors are adapter presets (not unique instance ids).
// video: Wan 3.0 (dashscope), MiniMax H3 (minimax), LTX 2.5 (ltx),
// Seedance (volcengine). danmo-make stays an image/audio peer.
var KnownGenVendors = []string{"danmo-make", "dashscope", "minimax", "ltx", "volcengine"}

// GenModel is one enabled/disabled model row on a video profile.
type GenModel struct {
	ID      string `json:"id"`
	Label   string `json:"label,omitempty"`
	Enabled bool   `json:"enabled"`
}

// GenProfile is one video provider instance (LLM-style): same Vendor may appear
// multiple times with different id/label/base_url/api_key.
type GenProfile struct {
	ID      string     `json:"id"`
	Label   string     `json:"label,omitempty"`
	Vendor  string     `json:"vendor"` // adapter kind: danmo-make|dashscope|minimax|ltx
	BaseURL string     `json:"base_url"`
	APIKey  string     `json:"api_key,omitempty"`
	Enabled bool       `json:"enabled"`
	Models  []GenModel `json:"models"`
}

// GenVendor is the runtime adapter binding for a profile (ID = profile id).
type GenVendor struct {
	ID      string // profile instance id (routing / task prefix)
	Vendor  string // adapter kind
	Enabled bool
	BaseURL string
	APIKey  string
	Models  []GenModel
}

// EnabledGenModel is a create-page picker row: profile_id/model_id.
type EnabledGenModel struct {
	Ref           string `json:"ref"`
	ID            string `json:"id"`
	Label         string `json:"label"`
	ProviderID    string `json:"provider_id"`
	ProviderLabel string `json:"provider_label"`
	Vendor        string `json:"vendor,omitempty"`
}

// GenVendorLabel returns a short default display name for a vendor preset.
func GenVendorLabel(id string) string {
	switch NormalizeGenVendorID(id) {
	case "dashscope":
		return "阿里云"
	case "minimax":
		return "MiniMax"
	case "ltx":
		return "LTX"
	case "volcengine":
		return "火山引擎"
	case "danmo-make":
		return "Danmo Make"
	default:
		return id
	}
}

// GenVendorDefaultBaseURL returns the Settings default Base URL for a preset.
func GenVendorDefaultBaseURL(vendor string) string {
	switch NormalizeGenVendorID(vendor) {
	case "danmo-make":
		return "http://127.0.0.1:7800"
	case "dashscope":
		return "https://dashscope.aliyuncs.com"
	case "minimax":
		return "https://api.minimax.chat"
	case "ltx":
		return "https://api.ltx.io"
	case "volcengine":
		return "https://ark.cn-beijing.volces.com"
	default:
		return ""
	}
}

// IsKnownGenVendor reports whether id is a known adapter preset.
func IsKnownGenVendor(id string) bool {
	id = NormalizeGenVendorID(id)
	for _, k := range KnownGenVendors {
		if k == id {
			return true
		}
	}
	return false
}

// GenerationProfiles returns configured video provider instances.
func GenerationProfiles(s Settings) []GenProfile {
	return parseGenProfileObjects(s.Map("providers")["generation_profiles"])
}

func parseGenProfileObjects(raw any) []GenProfile {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]GenProfile, 0, len(arr))
	seen := map[string]bool{}
	for _, v := range arr {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		p := parseGenProfileMap(m)
		if p.ID == "" || seen[p.ID] || !IsKnownGenVendor(p.Vendor) {
			continue
		}
		seen[p.ID] = true
		out = append(out, p)
	}
	return out
}

func parseGenProfileMap(m map[string]any) GenProfile {
	id := strings.TrimSpace(strAny(m["id"]))
	vendor := NormalizeGenVendorID(strAny(m["vendor"]))
	label := strings.TrimSpace(strAny(m["label"]))
	if label == "" {
		label = GenVendorLabel(vendor)
	}
	baseURL := strings.TrimSpace(strAny(m["base_url"]))
	if baseURL == "" {
		baseURL = GenVendorDefaultBaseURL(vendor)
	}
	return GenProfile{
		ID:      id,
		Label:   label,
		Vendor:  vendor,
		BaseURL: baseURL,
		APIKey:  SanitizeAPIKey(strAny(m["api_key"])),
		Enabled: boolAny(m["enabled"], true),
		Models:  parseGenModels(m),
	}
}

func NormalizeGenVendorID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "dashscope":
		return "dashscope"
	case "minimax":
		return "minimax"
	case "ltx":
		return "ltx"
	case "volcengine":
		return "volcengine"
	case "danmo-make":
		return "danmo-make"
	default:
		return ""
	}
}

// FindGenProfile returns a profile by instance id.
func FindGenProfile(s Settings, profileID string) (GenProfile, bool) {
	profileID = strings.TrimSpace(profileID)
	for _, p := range GenerationProfiles(s) {
		if profileID != "" && p.ID == profileID {
			return p, true
		}
	}
	return GenProfile{}, false
}

// GenVendorConfig loads runtime vendor binding for a configured profile id.
func GenVendorConfig(s Settings, profileID string) (GenVendor, bool) {
	if p, ok := FindGenProfile(s, profileID); ok {
		return profileToVendor(p), true
	}
	return GenVendor{}, false
}

func profileToVendor(p GenProfile) GenVendor {
	return GenVendor{
		ID:      p.ID,
		Vendor:  NormalizeGenVendorID(p.Vendor),
		Enabled: p.Enabled,
		BaseURL: p.BaseURL,
		APIKey:  p.APIKey,
		Models:  p.Models,
	}
}

func parseGenModels(m map[string]any) []GenModel {
	raw, ok := m["models"]
	if !ok || raw == nil {
		return nil
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	var out []GenModel
	for _, item := range arr {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id := strings.TrimSpace(strAny(row["id"]))
		if id == "" {
			continue
		}
		label := strings.TrimSpace(strAny(row["label"]))
		if label == "" {
			label = id
		}
		en := boolAny(row["enabled"], true)
		out = append(out, GenModel{ID: id, Label: label, Enabled: en})
	}
	return out
}

// ListEnabledGenModels returns picker refs for enabled profiles × enabled models.
func ListEnabledGenModels(s Settings) []EnabledGenModel {
	var out []EnabledGenModel
	for _, p := range GenerationProfiles(s) {
		if !p.Enabled {
			continue
		}
		plabel := p.Label
		if plabel == "" {
			plabel = GenVendorLabel(p.Vendor)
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
				Vendor:        NormalizeGenVendorID(p.Vendor),
			})
		}
	}
	return out
}

// DefaultGenerationModelID returns providers.generation_default_model as
// profile_id/model_id, or the first enabled gen model ref.
func DefaultGenerationModelID(s Settings) string {
	def := strings.TrimSpace(s.String("providers", "generation_default_model"))
	enabled := ListEnabledGenModels(s)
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

// FindGenVendorForModel returns the runtime vendor binding for profile_id/model_id.
func FindGenVendorForModel(s Settings, ref string) (GenVendor, string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		ref = DefaultGenerationModelID(s)
	}
	if ref == "" {
		return GenVendor{}, "", fmt.Errorf("no generation model configured")
	}
	providerID, modelID, err := ParseLLMModelRef(ref)
	if err != nil {
		return GenVendor{}, "", err
	}
	p, ok := FindGenProfile(s, providerID)
	if !ok {
		return GenVendor{}, "", fmt.Errorf("generation provider %q not found", providerID)
	}
	if !p.Enabled {
		return GenVendor{}, "", fmt.Errorf("generation provider %q is disabled", providerID)
	}
	for _, m := range p.Models {
		if m.Enabled && m.ID == modelID {
			return profileToVendor(p), modelID, nil
		}
	}
	return GenVendor{}, "", fmt.Errorf("model %q is not enabled on provider %q", modelID, providerID)
}

// GenProfilesToAny serializes video profiles for settings JSON.
func GenProfilesToAny(profiles []GenProfile) []any {
	return genProfilesToAny(profiles, NormalizeGenVendorID)
}

// genProfilesToAny keeps each profile kind's vendor id intact; using one
// normalizer for every media would drop vendors owned by another kind
// (e.g. openai images or dashscope-token-plan audio).
func genProfilesToAny(profiles []GenProfile, normalizeVendor func(string) string) []any {
	out := make([]any, 0, len(profiles))
	for _, p := range profiles {
		models := make([]any, 0, len(p.Models))
		for _, m := range p.Models {
			models = append(models, map[string]any{
				"id": m.ID, "label": m.Label, "enabled": m.Enabled,
			})
		}
		out = append(out, map[string]any{
			"id":       p.ID,
			"label":    p.Label,
			"vendor":   normalizeVendor(p.Vendor),
			"base_url": p.BaseURL,
			"api_key":  p.APIKey,
			"enabled":  p.Enabled,
			"models":   models,
		})
	}
	return out
}
