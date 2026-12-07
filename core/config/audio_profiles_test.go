package config

import "testing"

func TestAudioProfilesVolcengineAndQwenTokenPlan(t *testing.T) {
	s := Hydrate(Settings{
		"providers": map[string]any{
			"audio_profiles": []any{
				map[string]any{
					"id": "volc-audio", "label": "火山音频", "vendor": "volcengine",
					"enabled": true, "api_key": "ark-key",
					"models": []any{map[string]any{"id": "doubao-seed-audio-1-5-261128", "enabled": true}},
				},
				map[string]any{
					"id": "qwen-plan", "label": "千问 Token Plan", "vendor": "dashscope-token-plan",
					"enabled": true, "api_key": "sk-sp-x",
					"models": []any{map[string]any{"id": "qwen-audio-3.0-tts-plus", "enabled": true}},
				},
			},
			"audio_default_model": "qwen-plan/qwen-audio-3.0-tts-plus",
		},
	})
	if got := len(AudioProfiles(s)); got != 2 {
		t.Fatalf("audio profiles=%d", got)
	}
	if got := DefaultAudioModelID(s); got != "qwen-plan/qwen-audio-3.0-tts-plus" {
		t.Fatalf("default=%q", got)
	}
	v, bare, err := FindAudioVendorForModel(s, "volc-audio/doubao-seed-audio-1-5-261128")
	if err != nil {
		t.Fatal(err)
	}
	if v.ID != "volc-audio" || v.Vendor != "volcengine" || bare != "doubao-seed-audio-1-5-261128" {
		t.Fatalf("got %+v bare=%q", v, bare)
	}
	plan, _, err := FindAudioVendorForModel(s, "qwen-plan/qwen-audio-3.0-tts-plus")
	if err != nil {
		t.Fatal(err)
	}
	if plan.BaseURL != "https://token-plan.cn-beijing.maas.aliyuncs.com" {
		t.Fatalf("token-plan base=%q", plan.BaseURL)
	}

	rows := AudioProfilesToAny(AudioProfiles(s))
	gotVendors := map[string]string{}
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		gotVendors[strAny(row["id"])] = strAny(row["vendor"])
	}
	if gotVendors["volc-audio"] != "volcengine" {
		t.Fatalf("volcengine audio vendor must round-trip: %v", gotVendors)
	}
	if gotVendors["qwen-plan"] != "dashscope-token-plan" {
		t.Fatalf("token-plan audio vendor must round-trip: %v", gotVendors)
	}
}
