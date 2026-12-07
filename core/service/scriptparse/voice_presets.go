package scriptparse

import (
	"fmt"
	"strings"
)

// VoicePreset is a production-layer text timbre choice. The id is stable;
// descriptions are display and video-prompt text, never story canon.
type VoicePreset struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	Gender      string   `json:"gender,omitempty"`
	Age         string   `json:"age,omitempty"`
	Tags        []string `json:"tags,omitempty"`
}

var voicePresets = []VoicePreset{
	{ID: "deep_calm_male", Description: "低沉、克制、语速偏慢的成年男声", Gender: "male", Age: "adult", Tags: []string{"calm", "lead"}},
	{ID: "bright_young_male", Description: "明亮、干净、略带少年感的青年男声", Gender: "male", Age: "young", Tags: []string{"bright"}},
	{ID: "hoarse_mid_male", Description: "沙哑、粗粝、带疲惫感的中年男声", Gender: "male", Age: "mid", Tags: []string{"rough"}},
	{ID: "warm_uncle_male", Description: "温厚、沉稳、略带笑意的中年男声", Gender: "male", Age: "mid", Tags: []string{"warm"}},
	{ID: "cold_sharp_male", Description: "冷峻、锋利、吐字利落的青年男声", Gender: "male", Age: "young", Tags: []string{"cold"}},
	{ID: "nervous_young_male", Description: "紧张、急促、气息不稳的青年男声", Gender: "male", Age: "young", Tags: []string{"nervous"}},
	{ID: "sinister_low_male", Description: "阴冷、低沉、尾音拖长的男声", Gender: "male", Age: "adult", Tags: []string{"sinister"}},
	{ID: "elderly_raspy_male", Description: "苍老、沙哑、气声明显的老年男声", Gender: "male", Age: "old", Tags: []string{"elderly"}},
	{ID: "rough_shouty_male", Description: "粗犷、音量偏大、带江湖气的男声", Gender: "male", Age: "adult", Tags: []string{"rough"}},
	{ID: "soft_gentle_female", Description: "柔和、温和、语速平缓的成年女声", Gender: "female", Age: "adult", Tags: []string{"soft"}},
	{ID: "clear_direct_female", Description: "清脆、直接、节奏偏快的青年女声", Gender: "female", Age: "young", Tags: []string{"clear"}},
	{ID: "mature_elegant_female", Description: "成熟、优雅、偏低沉的成年女声", Gender: "female", Age: "adult", Tags: []string{"elegant"}},
	{ID: "sweet_young_female", Description: "甜美、轻快、带少女感的年轻女声", Gender: "female", Age: "young", Tags: []string{"sweet"}},
	{ID: "sharp_assertive_female", Description: "干练、果断、略带压迫感的职业女声", Gender: "female", Age: "adult", Tags: []string{"assertive"}},
	{ID: "elderly_warm_female", Description: "苍老、温和、语速缓慢的老年女声", Gender: "female", Age: "old", Tags: []string{"elderly"}},
	{ID: "whisper_tense_female", Description: "压低音量、紧张、气息感强的女声", Gender: "female", Age: "adult", Tags: []string{"whisper"}},
	{ID: "child_bright", Description: "清脆、天真、音调偏高的儿童声", Gender: "child", Age: "child", Tags: []string{"child"}},
	{ID: "narrator_documentary", Description: "纪录片旁白，沉稳中性、清晰克制", Gender: "neutral", Age: "adult", Tags: []string{"narrator"}},
}

func VoicePresets() []VoicePreset {
	out := make([]VoicePreset, len(voicePresets))
	copy(out, voicePresets)
	return out
}

func VoicePresetByID(id string) (VoicePreset, bool) {
	key := strings.TrimSpace(id)
	for _, preset := range voicePresets {
		if preset.ID == key {
			return preset, true
		}
	}
	return VoicePreset{}, false
}

func voicePresetPrompt() string {
	rows := make([]string, 0, len(voicePresets))
	for _, preset := range voicePresets {
		rows = append(rows, fmt.Sprintf("- %s: %s", preset.ID, preset.Description))
	}
	return "## Voice presets\nChoose exactly one voice_preset_id for every character from this fixed list. " +
		"Use age, gender presentation, role and voice_manner as the signal. Never invent an id.\n" +
		strings.Join(rows, "\n")
}

func pickVoicePreset(gender, age, role string) VoicePreset {
	g := strings.ToLower(strings.TrimSpace(gender))
	a := strings.ToLower(strings.TrimSpace(age))
	r := strings.ToLower(strings.TrimSpace(role))
	isChild := strings.Contains(a, "child") || strings.Contains(a, "儿童") || strings.Contains(a, "小孩") || strings.Contains(a, "5岁") || strings.Contains(a, "6岁") || strings.Contains(a, "7岁")
	isOld := strings.Contains(a, "old") || strings.Contains(a, "老年") || strings.Contains(a, "60") || strings.Contains(a, "70") || strings.Contains(a, "80")
	isFemale := strings.Contains(g, "女") || strings.Contains(g, "female") || strings.Contains(g, "woman")
	isMale := strings.Contains(g, "男") || strings.Contains(g, "male") || strings.Contains(g, "man")
	if strings.Contains(r, "narrator") || strings.Contains(r, "旁白") {
		return voicePresets[17]
	}
	if isChild {
		return voicePresets[16]
	}
	if isOld && isFemale {
		return voicePresets[14]
	}
	if isOld {
		return voicePresets[7]
	}
	if isFemale {
		if strings.Contains(r, "protagonist") {
			return voicePresets[9]
		}
		return voicePresets[10]
	}
	if isMale {
		if strings.Contains(r, "protagonist") {
			return voicePresets[0]
		}
		return voicePresets[4]
	}
	return voicePresets[17]
}

// NormalizeCharacterVoicePresets validates LLM choices and fills a deterministic
// fallback. Manual choices are preserved verbatim.
func NormalizeCharacterVoicePresets(reg *EntityRegistry) {
	if reg == nil {
		return
	}
	for i := range reg.Characters {
		character := &reg.Characters[i]
		if preset, ok := VoicePresetByID(character.VoicePresetID); ok {
			character.VoiceDescription = preset.Description
			continue
		}
		preset := pickVoicePreset(character.GenderPresentation, character.AgeRange, character.Role)
		character.VoicePresetID = preset.ID
		character.VoiceDescription = preset.Description
	}
}
