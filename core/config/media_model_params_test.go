package config

import (
	"strings"
	"testing"
)

func TestSeedOmniCapabilitiesRoundTrip(t *testing.T) {
	seed := SeedOmniCapabilities()
	wan := seed["wan3.0-video"]
	if !wan.OmniMultishot || !wan.ReferenceGroup || !wan.NativeAudio || wan.MaxGroupDuration != 30 {
		t.Fatalf("wan3.0-video: %+v", wan)
	}
	h3 := seed["MiniMax-H3"]
	if h3.OmniMultishot || h3.AudioDriven || !h3.ReferenceGroup || !h3.NativeAudio {
		t.Fatalf("MiniMax-H3: %+v", h3)
	}
	ltx := seed["ltx-2-5-fast"]
	if !ltx.OmniMultishot || !ltx.AudioDriven || ltx.ReferenceGroup || ltx.MaxGroupDuration != 20 {
		t.Fatalf("ltx-2-5-fast: %+v", ltx)
	}
	if seed["ltx-2-5-pro"].MaxGroupDuration != 10 {
		t.Fatalf("ltx-2-5-pro: %+v", seed["ltx-2-5-pro"])
	}

	anyMap := OmniCapabilityToAny(seed)
	parsed := parseOmniCapabilityMap(anyMap)
	got := parsed["wan3.0-video"]
	if !got.OmniMultishot || !got.ReferenceVideo || got.MaxReferences != 20 || got.MaxGroupDuration != 30 {
		t.Fatalf("round-trip wan3.0: %+v", got)
	}
	if got := parsed["ltx-2-5-fast"]; !got.AudioDriven || len(got.FPS) != 4 || len(got.SupportedResolutions) == 0 {
		t.Fatalf("round-trip ltx: %+v", got)
	}
}

func TestHydrateSeedsMediaModelParams(t *testing.T) {
	s := Hydrate(Settings{
		"providers": map[string]any{},
	})
	vid := OmniCapabilityMap(s)
	if !vid["wan3.0-video"].OmniMultishot {
		t.Fatal("expected wan3.0-video seed")
	}
	if !vid["ltx-2-5-fast"].AudioDriven {
		t.Fatal("expected ltx-2-5-fast seed")
	}
	img := ImageModelParamsMap(s)
	if len(img["qwen-image"].Modes) == 0 {
		t.Fatal("expected qwen-image seed")
	}
}

func TestHydrateDropsLegacyVideoCatalog(t *testing.T) {
	s := Hydrate(Settings{
		"providers": map[string]any{
			"video_model_params": map[string]any{
				"wan2.7-i2v": map[string]any{"modes": []any{"t2v", "i2v"}, "protocol": "dashscope_media"},
				"seedance-1.5-pro": map[string]any{"modes": []any{"i2v"}},
			},
		},
	})
	vid := OmniCapabilityMap(s)
	if _, ok := vid["wan2.7-i2v"]; ok {
		t.Fatal("legacy wan2.x slot catalog must be hard-cut")
	}
	if _, ok := vid["seedance-1.5-pro"]; ok {
		t.Fatal("legacy seedance catalog must be hard-cut")
	}
	if !vid["wan3.0-video"].OmniMultishot {
		t.Fatal("v4 seeds must still be present")
	}
}

func TestResolveOmniCapabilityFailLoud(t *testing.T) {
	s := Hydrate(Settings{"providers": map[string]any{}})
	row, err := ResolveOmniCapability(s, "some-profile/wan3.0-video")
	if err != nil || !row.OmniMultishot {
		t.Fatalf("resolve wan3.0: %+v %v", row, err)
	}
	if _, err := ResolveOmniCapability(s, "wan2.7-i2v"); err == nil || !strings.Contains(err.Error(), "capability") {
		t.Fatalf("unknown model must fail loud: %v", err)
	}
	if HasVerifiedOmniCapability(s, "MiniMax-H3") != true {
		t.Fatal("MiniMax-H3 must be verified")
	}
	if HasVerifiedOmniCapability(s, "hailuo-02") {
		t.Fatal("legacy hailuo must not resolve")
	}
}
