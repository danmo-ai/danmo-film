package config

import (
	"fmt"
	"strings"
)

// KnownAudioVendors are TTS adapter presets. Audio jobs are typed port.AudioRequest;
// voice ids come from the versioned voice registry — never a cross-vendor default.
var KnownAudioVendors = []string{"danmo-make", "minimax", "dashscope", "dashscope-token-plan", "volcengine"}

// AudioProfile is one audio provider instance (same shape as GenProfile / LLM).
type AudioProfile = GenProfile

func AudioVendorLabel(id string) string {
	switch NormalizeAudioVendorID(id) {
	case "danmo-make":
		return "Danmo Make"
	case "minimax":
		return "MiniMax"
	case "dashscope":
		return "阿里云百炼"
	case "dashscope-token-plan":
		return "千问 Token Plan"
	case "volcengine":
		return "火山引擎"
	default:
		return id
	}
}

func AudioVendorDefaultBaseURL(vendor string) string {
	switch NormalizeAudioVendorID(vendor) {
	case "danmo-make":
		return "http://127.0.0.1:7800"
	case "minimax":
		return "https://api.minimax.chat"
	case "dashscope":
		return "https://dashscope.aliyuncs.com"
	case "dashscope-token-plan":
		return "https://token-plan.cn-beijing.maas.aliyuncs.com"
	case "volcengine":
		return "https://ark.cn-beijing.volces.com"
	default:
		return ""
	}
}

func IsKnownAudioVendor(id string) bool {
	id = NormalizeAudioVendorID(id)
	for _, k := range KnownAudioVendors {
		if k == id {
			return true
		}
	}
	return false
}

func NormalizeAudioVendorID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "danmo-make":
		return "danmo-make"
	case "minimax":
		return "minimax"
	case "dashscope":
		return "dashscope"
	case "dashscope-token-plan":
		return "dashscope-token-plan"
	case "volcengine":
		return "volcengine"
	default:
		return ""
	}
}

// AudioProfiles returns configured audio provider instances.
func AudioProfiles(s Settings) []AudioProfile {
	arr, ok := s.Map("providers")["audio_profiles"].([]any)
	if !ok {
		return nil
	}
	out := make([]AudioProfile, 0, len(arr))
	seen := map[string]bool{}
	for _, v := range arr {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		id := strings.TrimSpace(strAny(m["id"]))
		vendor := NormalizeAudioVendorID(strAny(m["vendor"]))
		if id == "" || seen[id] || !IsKnownAudioVendor(vendor) {
			continue
		}
		seen[id] = true
		label := strings.TrimSpace(strAny(m["label"]))
		if label == "" {
			label = AudioVendorLabel(vendor)
		}
		baseURL := strings.TrimSpace(strAny(m["base_url"]))
		if baseURL == "" {
			baseURL = AudioVendorDefaultBaseURL(vendor)
		}
		out = append(out, AudioProfile{
			ID: id, Label: label, Vendor: vendor, BaseURL: baseURL,
			APIKey:  SanitizeAPIKey(strAny(m["api_key"])),
			Enabled: boolAny(m["enabled"], true),
			Models:  parseGenModels(m),
		})
	}
	return out
}

// FindAudioProfile returns an audio profile by instance id.
func FindAudioProfile(s Settings, profileID string) (AudioProfile, bool) {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return AudioProfile{}, false
	}
	for _, p := range AudioProfiles(s) {
		if p.ID == profileID {
			return p, true
		}
	}
	return AudioProfile{}, false
}

// ListEnabledAudioModels returns picker refs for enabled audio profiles × models.
func ListEnabledAudioModels(s Settings) []EnabledGenModel {
	var out []EnabledGenModel
	for _, p := range AudioProfiles(s) {
		if !p.Enabled {
			continue
		}
		plabel := p.Label
		if plabel == "" {
			plabel = AudioVendorLabel(p.Vendor)
		}
		for _, m := range p.Models {
			if !m.Enabled || strings.TrimSpace(m.ID) == "" {
				continue
			}
			label := m.Label
			if label == "" || label == m.ID {
				label = m.ID
			}
			out = append(out, EnabledGenModel{
				Ref:           FormatLLMModelRef(p.ID, m.ID),
				ID:            m.ID,
				Label:         label,
				ProviderID:    p.ID,
				ProviderLabel: plabel,
				Vendor:        NormalizeAudioVendorID(p.Vendor),
			})
		}
	}
	return out
}

// DefaultAudioModelID returns providers.audio_default_model as profile_id/model_id.
func DefaultAudioModelID(s Settings) string {
	def := strings.TrimSpace(s.String("providers", "audio_default_model"))
	enabled := ListEnabledAudioModels(s)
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

// FindAudioVendorForModel returns the runtime binding for an audio profile_id/model_id.
func FindAudioVendorForModel(s Settings, ref string) (GenVendor, string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		ref = DefaultAudioModelID(s)
	}
	if ref == "" {
		return GenVendor{}, "", fmt.Errorf("no audio model configured; add providers.audio_profiles for dialogue/voice-over (silent preview allowed, fake audio is not)")
	}
	providerID, modelID, err := ParseLLMModelRef(ref)
	if err != nil {
		return GenVendor{}, "", err
	}
	p, ok := FindAudioProfile(s, providerID)
	if !ok {
		return GenVendor{}, "", fmt.Errorf("audio provider %q not found", providerID)
	}
	if !p.Enabled {
		return GenVendor{}, "", fmt.Errorf("audio provider %q is disabled", providerID)
	}
	for _, m := range p.Models {
		if m.Enabled && m.ID == modelID {
			return GenVendor{
				ID: p.ID, Vendor: NormalizeAudioVendorID(p.Vendor), Enabled: p.Enabled,
				BaseURL: p.BaseURL, APIKey: p.APIKey, Models: p.Models,
			}, modelID, nil
		}
	}
	return GenVendor{}, "", fmt.Errorf("model %q is not enabled on audio provider %q", modelID, providerID)
}

// AudioProfilesToAny serializes audio profiles for settings JSON.
func AudioProfilesToAny(profiles []AudioProfile) []any {
	return genProfilesToAny(profiles, NormalizeAudioVendorID)
}
