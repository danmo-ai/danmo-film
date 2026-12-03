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

	for _, role := range []string{"start_frame", "end_frame"} {
		req.GenerationSemantic = port.SemanticKeyframedShot
		req.References = []port.OmniReference{{AssetRef: "https://cdn.example/frame.png", Kind: "image", Role: role}}
		_, err = provider.buildWan3OmniPayload("wan3.0-video", req)
		requireAdapterError(t, err, "not verified")
	}
}

func TestMiniMaxRejectsUnverifiedControlledVideoMappings(t *testing.T) {
	for _, tc := range []struct {
		role string
		kind string
	}{
		{role: "start_frame", kind: "image"},
		{role: "end_frame", kind: "image"},
		{role: "source_video", kind: "video"},
	} {
		req := adapterControlledRequest(port.SemanticKeyframedShot)
		req.References = []port.OmniReference{{AssetRef: "data:application/octet-stream;base64,AA==", Kind: tc.kind, Role: tc.role}}
		_, err := buildMiniMaxH3OmniPayload("MiniMax-H3", req, func(id string) string { return id })
		requireAdapterError(t, err, "not verified")
	}

	req := adapterControlledRequest(port.SemanticReferenceGroup)
	req.References = []port.OmniReference{{AssetRef: "data:image/png;base64,bG9vaw==", Kind: "image", Role: "look"}}
	payload, err := buildMiniMaxH3OmniPayload("MiniMax-H3", req, func(id string) string { return id })
	if err != nil {
		t.Fatal(err)
	}
	content := payload["content"].([]map[string]any)
	if content[1]["role"] != "reference_image" {
		t.Fatalf("ordinary look reference changed role: %+v", content)
	}
}
