package config

import (
	"strings"
	"testing"
)

func TestDefaultGenerationModelID(t *testing.T) {
	s := Hydrate(Settings{
		"providers": map[string]any{
			"generation_profiles": []any{
				map[string]any{
					"id": "dashscope", "vendor": "dashscope", "enabled": true,
					"models": []any{
						map[string]any{"id": "wan3.0-video", "enabled": true},
					},
				},
				map[string]any{
					"id": "minimax", "vendor": "minimax", "enabled": true,
					"models": []any{
						map[string]any{"id": "MiniMax-H3", "enabled": true},
					},
				},
			},
			"generation_default_model": "minimax/MiniMax-H3",
		},
	})
	got := DefaultGenerationModelID(s)
	if got != "minimax/MiniMax-H3" {
		t.Fatalf("default=%q", got)
	}
	v, bare, err := FindGenVendorForModel(s, "dashscope/wan3.0-video")
	if err != nil {
		t.Fatal(err)
	}
	if v.ID != "dashscope" || v.Vendor != "dashscope" || bare != "wan3.0-video" {
		t.Fatalf("vendor=%+v bare=%q", v, bare)
	}
}

func TestVolcengineProfileSupported(t *testing.T) {
	s := Hydrate(Settings{
		"providers": map[string]any{
			"generation_profiles": []any{
				map[string]any{
					"id": "volcengine", "vendor": "volcengine", "enabled": true,
					"models": []any{map[string]any{"id": "doubao-seedance-1-0-pro-250528", "enabled": true}},
				},
				map[string]any{
					"id": "minimax", "vendor": "minimax", "enabled": true,
					"models": []any{map[string]any{"id": "MiniMax-Hailuo-02", "enabled": true}},
				},
			},
		},
	})
	if len(GenerationProfiles(s)) != 2 {
		t.Fatalf("volcengine profile must be kept: %+v", GenerationProfiles(s))
	}
	if _, _, err := FindGenVendorForModel(s, "volcengine/doubao-seedance-1-0-pro-250528"); err != nil {
		t.Fatalf("seedance pro must resolve: %v", err)
	}
	if !HasVerifiedOmniCapability(s, "volcengine/doubao-seedance-1-0-pro-250528") {
		t.Fatal("seedance pro must carry a verified v4 capability row")
	}
	// Model ids stay vendor-owned (live refresh), but capabilities gate v4 jobs.
	if HasVerifiedOmniCapability(s, "minimax/MiniMax-Hailuo-02") {
		t.Fatal("legacy Hailuo has no verified v4 capability")
	}
}

func TestFindGenVendorBareAmbiguous(t *testing.T) {
	s := Hydrate(Settings{
		"providers": map[string]any{
			"generation_profiles": []any{
				map[string]any{
					"id": "minimax", "vendor": "minimax", "enabled": true,
					"models": []any{map[string]any{"id": "same-id", "enabled": true}},
				},
				map[string]any{
					"id": "dashscope", "vendor": "dashscope", "enabled": true,
					"models": []any{map[string]any{"id": "same-id", "enabled": true}},
				},
			},
		},
	})
	_, _, err := FindGenVendorForModel(s, "same-id")
	if err == nil {
		t.Fatal("expected ambiguous bare model error")
	}
}

func TestMultiProfileSameVendor(t *testing.T) {
	s := Hydrate(Settings{
		"providers": map[string]any{
			"generation_profiles": []any{
				map[string]any{
					"id": "dash-api", "label": "阿里 API", "vendor": "dashscope",
					"enabled": true, "api_key": "k1",
					"models": []any{map[string]any{"id": "wan3.0-video", "enabled": true}},
				},
				map[string]any{
					"id": "dash-plan", "label": "阿里 Plan", "vendor": "dashscope",
					"enabled": true, "api_key": "k2",
					"models": []any{map[string]any{"id": "wan3.0-video", "enabled": true}},
				},
			},
		},
	})
	enabled := ListEnabledGenModels(s)
	if len(enabled) != 2 {
		t.Fatalf("enabled=%d", len(enabled))
	}
	v, bare, err := FindGenVendorForModel(s, "dash-plan/wan3.0-video")
	if err != nil {
		t.Fatal(err)
	}
	if v.ID != "dash-plan" || v.Vendor != "dashscope" || bare != "wan3.0-video" || v.APIKey != "k2" {
		t.Fatalf("got %+v bare=%q", v, bare)
	}
	// Must not collapse custom profile id to vendor kind.
	if _, _, err := FindGenVendorForModel(s, "dashscope/wan3.0-video"); err == nil {
		t.Fatal("expected missing profile dashscope")
	}
}

func TestLTXVendorRegistered(t *testing.T) {
	if !IsKnownGenVendor("ltx") || !strings.Contains(GenVendorDefaultBaseURL("ltx"), "ltx") {
		t.Fatal("ltx vendor preset missing")
	}
	if !IsKnownGenVendor("volcengine") || !strings.Contains(GenVendorDefaultBaseURL("volcengine"), "volces") {
		t.Fatal("volcengine vendor preset missing")
	}
}
