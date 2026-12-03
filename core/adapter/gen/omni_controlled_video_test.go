package gen

import (
	"context"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

func adapterControlledRequest(semantic port.GenerationSemantic) port.OmniVideoRequest {
	return port.OmniVideoRequest{
		GroupManifest: "sha256:adapter-test", GenerationSemantic: semantic,
		ScenePrompt: "controlled shot", ModelProfile: "test/model",
		ShotSpecs:   []port.OmniShotSpec{{ShotRef: "shot-1", EndSec: 6}},
		DurationSec: 6,
		CapabilitySnapshot: port.OmniCapability{
			ModelID: "model", OmniMultishot: true, ReferenceGroup: true,
			ReferenceImage: true, ReferenceVideo: true, NativeAudio: true,
			KeyframedShot: true, FirstFrame: true, VideoExtend: true,
			MaxGroupDuration: 20, MaxReferences: 10,
		},
	}
}

func requireAdapterError(t *testing.T, err error, contains string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), contains) {
		t.Fatalf("error = %v, want substring %q", err, contains)
	}
}

func TestLTXOnlyExplicitStartFrameUsesImageToVideo(t *testing.T) {
	provider := NewLTX("https://example.invalid", "key", "ltx-2-5-fast")
	req := adapterControlledRequest(port.SemanticOmniMultishot)
	req.References = []port.OmniReference{{AssetRef: "data:image/png;base64,bG9vaw==", Kind: "image", Role: "look"}}
	_, _, err := provider.buildLTXOmniPayload("ltx-2-5-fast", req)
	requireAdapterError(t, err, "ordinary look reference")

	req.GenerationSemantic = port.SemanticKeyframedShot
	req.References[0].Role = "start_frame"
	endpoint, payload, err := provider.buildLTXOmniPayload("ltx-2-5-fast", req)
	if err != nil {
		t.Fatal(err)
	}
	if endpoint != "image-to-video" || payload["image_uri"] != req.References[0].AssetRef {
		t.Fatalf("explicit start frame mapped to %s, %+v", endpoint, payload)
	}

	req.References = append(req.References, port.OmniReference{AssetRef: "data:image/png;base64,ZW5k", Kind: "image", Role: "end_frame"})
	req.CapabilitySnapshot.LastFrame = true
	_, _, err = provider.buildLTXOmniPayload("ltx-2-5-fast", req)
	requireAdapterError(t, err, "end-frame")

	req.References = []port.OmniReference{{AssetRef: "data:video/mp4;base64,c291cmNl", Kind: "video", Role: "source_video"}}
	req.GenerationSemantic = port.SemanticVideoExtend
	_, _, err = provider.buildLTXOmniPayload("ltx-2-5-fast", req)
	requireAdapterError(t, err, "source-video extension")
}

func TestLTXCreateRejectsMissingTailCapabilityBeforeSubmit(t *testing.T) {
	provider := NewLTX("https://example.invalid", "key", "ltx-2-5-fast")
	req := adapterControlledRequest(port.SemanticKeyframedShot)
	req.ModelProfile = "ltx/ltx-2-5-fast"
	req.CapabilitySnapshot.ModelID = "ltx-2-5-fast"
	req.References = []port.OmniReference{
		{AssetRef: "data:image/png;base64,c3RhcnQ=", Kind: "image", Role: "start_frame"},
		{AssetRef: "data:image/png;base64,ZW5k", Kind: "image", Role: "end_frame"},
	}
	_, err := provider.CreateOmniVideo(context.Background(), req)
	requireAdapterError(t, err, "last_frame")
}

func TestDashScopeVideoExtendUsesOnlyReferenceVideo(t *testing.T) {
	provider := NewDashScope("https://example.invalid", "key", "wan3.0-video")
	req := adapterControlledRequest(port.SemanticVideoExtend)
	req.References = []port.OmniReference{{AssetRef: "https://cdn.example/source.mp4", Kind: "video", Role: "source_video"}}
	payload, err := provider.buildWan3OmniPayload("wan3.0-video", req)
	if err != nil {
		t.Fatal(err)
	}
	input := payload["input"].(map[string]any)
	media := input["media"].([]map[string]any)
	if len(media) != 1 || media[0]["type"] != "reference_video" || media[0]["url"] != req.References[0].AssetRef {
		t.Fatalf("video_extend media = %+v", media)
	}
	if !strings.Contains(input["prompt"].(string), "Extend the reference video") {
		t.Fatalf("video_extend prompt = %v", input["prompt"])
	}

	req.References = []port.OmniReference{{AssetRef: "https://cdn.example/source.mp4", Kind: "video", Role: "motion"}}
	_, err = provider.buildWan3OmniPayload("wan3.0-video", req)
	requireAdapterError(t, err, "role=source_video")
}

func TestDashScopeKeyframedMapsTemporalFrames(t *testing.T) {
	provider := NewDashScope("https://example.invalid", "key", "wan3.0-video")
	req := adapterControlledRequest(port.SemanticKeyframedShot)
	req.CapabilitySnapshot.LastFrame = true
	req.CapabilitySnapshot.FramesExcludeReferences = true
	req.References = []port.OmniReference{{AssetRef: "https://cdn.example/start.png", Kind: "image", Role: "start_frame"}}
	payload, err := provider.buildWan3OmniPayload("wan3.0-video", req)
	if err != nil {
		t.Fatal(err)
	}
	media := payload["input"].(map[string]any)["media"].([]map[string]any)
	if len(media) != 1 || media[0]["type"] != "first_frame" {
		t.Fatalf("start_frame media = %+v", media)
	}

	req.References = append(req.References, port.OmniReference{AssetRef: "https://cdn.example/end.png", Kind: "image", Role: "end_frame"})
	payload, err = provider.buildWan3OmniPayload("wan3.0-video", req)
	if err != nil {
		t.Fatal(err)
	}
	media = payload["input"].(map[string]any)["media"].([]map[string]any)
	if len(media) != 2 || media[0]["type"] != "first_frame" || media[1]["type"] != "last_frame" {
		t.Fatalf("keyframed media = %+v", media)
	}

	req.References = []port.OmniReference{{AssetRef: "https://cdn.example/end.png", Kind: "image", Role: "end_frame"}}
	_, err = provider.buildWan3OmniPayload("wan3.0-video", req)
	requireAdapterError(t, err, "requires a first_frame")

	req.References = []port.OmniReference{
		{AssetRef: "https://cdn.example/start.png", Kind: "image", Role: "start_frame"},
		{AssetRef: "https://cdn.example/look.png", Kind: "image", Role: "look"},
	}
	_, err = provider.buildWan3OmniPayload("wan3.0-video", req)
	requireAdapterError(t, err, "exclusive")
}

func TestMiniMaxControlledVideoMappings(t *testing.T) {
	req := adapterControlledRequest(port.SemanticKeyframedShot)
	req.References = []port.OmniReference{{AssetRef: "data:image/png;base64,c3RhcnQ=", Kind: "image", Role: "start_frame"}}
	payload, err := buildMiniMaxH3OmniPayload("MiniMax-H3", req, func(id string) string { return id })
	if err != nil {
		t.Fatal(err)
	}
	content := payload["content"].([]map[string]any)
	if content[1]["role"] != "first_frame" {
		t.Fatalf("start_frame content = %+v", content)
	}

	req.References = append(req.References, port.OmniReference{AssetRef: "data:image/png;base64,ZW5k", Kind: "image", Role: "end_frame"})
	payload, err = buildMiniMaxH3OmniPayload("MiniMax-H3", req, func(id string) string { return id })
	if err != nil {
		t.Fatal(err)
	}
	content = payload["content"].([]map[string]any)
	if content[1]["role"] != "first_frame" || content[2]["role"] != "last_frame" {
		t.Fatalf("keyframed content = %+v", content)
	}

	req.References = []port.OmniReference{{AssetRef: "data:image/png;base64,ZW5k", Kind: "image", Role: "end_frame"}}
	_, err = buildMiniMaxH3OmniPayload("MiniMax-H3", req, func(id string) string { return id })
	requireAdapterError(t, err, "requires a first_frame")

	req.References = []port.OmniReference{
		{AssetRef: "data:image/png;base64,c3RhcnQ=", Kind: "image", Role: "start_frame"},
		{AssetRef: "data:image/png;base64,bG9vaw==", Kind: "image", Role: "look"},
	}
	_, err = buildMiniMaxH3OmniPayload("MiniMax-H3", req, func(id string) string { return id })
	requireAdapterError(t, err, "exclusive")

	req.References = []port.OmniReference{{AssetRef: "data:video/mp4;base64,c291cmNl", Kind: "video", Role: "source_video"}}
	_, err = buildMiniMaxH3OmniPayload("MiniMax-H3", req, func(id string) string { return id })
	requireAdapterError(t, err, "not verified")

	req = adapterControlledRequest(port.SemanticReferenceGroup)
	req.References = []port.OmniReference{{AssetRef: "data:image/png;base64,bG9vaw==", Kind: "image", Role: "look"}}
	payload, err = buildMiniMaxH3OmniPayload("MiniMax-H3", req, func(id string) string { return id })
	if err != nil {
		t.Fatal(err)
	}
	content = payload["content"].([]map[string]any)
	if content[1]["role"] != "reference_image" {
		t.Fatalf("ordinary look reference changed role: %+v", content)
	}
}

func TestSeedanceControlledVideoMappings(t *testing.T) {
	provider := NewVolcengine("https://example.invalid", "key", "doubao-seedance-1-0-pro-250528")
	req := adapterControlledRequest(port.SemanticKeyframedShot)
	req.References = []port.OmniReference{
		{AssetRef: "data:image/png;base64,c3RhcnQ=", Kind: "image", Role: "start_frame"},
		{AssetRef: "data:image/png;base64,ZW5k", Kind: "image", Role: "end_frame"},
	}
	payload, err := provider.buildSeedancePayload("doubao-seedance-1-0-pro-250528", req)
	if err != nil {
		t.Fatal(err)
	}
	content := payload["content"].([]map[string]any)
	if content[1]["role"] != "first_frame" || content[2]["role"] != "last_frame" {
		t.Fatalf("seedance keyframed content = %+v", content)
	}
	if payload["duration"] != 6 || payload["ratio"] != "adaptive" {
		t.Fatalf("seedance params = %+v", payload)
	}

	req.References = append(req.References, port.OmniReference{AssetRef: "data:image/png;base64,bG9vaw==", Kind: "image", Role: "look"})
	_, err = provider.buildSeedancePayload("doubao-seedance-1-0-pro-250528", req)
	requireAdapterError(t, err, "exclusive")

	req.References = []port.OmniReference{{AssetRef: "data:video/mp4;base64,c291cmNl", Kind: "video", Role: "source_video"}}
	_, err = provider.buildSeedancePayload("doubao-seedance-1-0-pro-250528", req)
	requireAdapterError(t, err, "no verified source_video extension")

	req.References = []port.OmniReference{{AssetRef: "data:audio/mp3;base64,AA==", Kind: "audio", Role: "voice"}}
	_, err = provider.buildSeedancePayload("doubao-seedance-1-0-pro-250528", req)
	requireAdapterError(t, err, "no reference audio")
}
