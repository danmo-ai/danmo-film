package port

import (
	"strings"
	"testing"
)

func controlledVideoTestCapability() OmniCapability {
	return OmniCapability{
		ModelID: "controlled-video-test", OmniMultishot: true, ReferenceGroup: true,
		ReferenceImage: true, ReferenceVideo: true, NativeAudio: true,
		KeyframedShot: true, FirstFrame: true, VideoExtend: true,
		MaxGroupDuration: 20, MaxReferences: 8,
	}
}

func controlledVideoTestRequest(semantic GenerationSemantic) OmniVideoRequest {
	return OmniVideoRequest{
		GroupManifest: "sha256:test", GenerationSemantic: semantic,
		ScenePrompt: "continue the locked shot", ModelProfile: "test/controlled-video-test",
		ShotSpecs:   []OmniShotSpec{{ShotRef: "shot-1", StartSec: 0, EndSec: 6}},
		DurationSec: 6, CapabilitySnapshot: controlledVideoTestCapability(),
	}
}

func requireValidationError(t *testing.T, req OmniVideoRequest, contains string) {
	t.Helper()
	err := req.Validate()
	if err == nil || !strings.Contains(err.Error(), contains) {
		t.Fatalf("Validate() error = %v, want substring %q", err, contains)
	}
}

func TestControlledVideoSemanticsAndValidation(t *testing.T) {
	for _, semantic := range []GenerationSemantic{
		SemanticOmniMultishot, SemanticReferenceGroup, SemanticAudioDriven,
		SemanticKeyframedShot, SemanticVideoExtend,
	} {
		if got, err := ParseGenerationSemantic(string(semantic)); err != nil || got != semantic {
			t.Fatalf("ParseGenerationSemantic(%q) = %q, %v", semantic, got, err)
		}
	}

	req := controlledVideoTestRequest(SemanticKeyframedShot)
	req.References = []OmniReference{{AssetRef: "fas_look_v2", Kind: "image", Role: "look"}}
	requireValidationError(t, req, "role=start_frame")

	req.References = []OmniReference{{AssetRef: "fas_start_v3", Kind: "image", Role: "start_frame"}}
	if err := req.Validate(); err != nil {
		t.Fatalf("explicit start_frame should validate: %v", err)
	}
	req.References = append(req.References, OmniReference{AssetRef: "fas_end_v1", Kind: "image", Role: "end_frame"})
	requireValidationError(t, req, "last_frame")
	req.CapabilitySnapshot.LastFrame = true
	if err := req.Validate(); err != nil {
		t.Fatalf("declared last_frame capability should validate: %v", err)
	}
	req.CapabilitySnapshot.FirstFrame = false
	requireValidationError(t, req, "keyframed_shot and first_frame")

	req = controlledVideoTestRequest(SemanticVideoExtend)
	requireValidationError(t, req, "role=source_video")
	req.References = []OmniReference{{AssetRef: "fas_source_v4", Kind: "video", Role: "source_video"}}
	if err := req.Validate(); err != nil {
		t.Fatalf("explicit source_video should validate: %v", err)
	}
	req.CapabilitySnapshot.VideoExtend = false
	requireValidationError(t, req, "does not declare capability video_extend")
	req.GenerationSemantic = SemanticReferenceGroup
	requireValidationError(t, req, "video_extend capability")
}

func TestFramesExcludeReferencesValidation(t *testing.T) {
	req := controlledVideoTestRequest(SemanticKeyframedShot)
	req.CapabilitySnapshot.LastFrame = true
	req.CapabilitySnapshot.FramesExcludeReferences = true
	req.References = []OmniReference{
		{AssetRef: "fas_start_v3", Kind: "image", Role: "start_frame"},
		{AssetRef: "fas_end_v1", Kind: "image", Role: "end_frame"},
	}
	if err := req.Validate(); err != nil {
		t.Fatalf("frames-only keyframed request should validate: %v", err)
	}
	req.References = append(req.References, OmniReference{AssetRef: "fas_look_v2", Kind: "image", Role: "look"})
	requireValidationError(t, req, "exclusive with reference media")

	// Without the exclusivity flag the same combination stays legal.
	req.CapabilitySnapshot.FramesExcludeReferences = false
	if err := req.Validate(); err != nil {
		t.Fatalf("non-exclusive model should accept frames plus references: %v", err)
	}
}

func TestControlledVideoReferenceShapeAndGroupLimits(t *testing.T) {
	for _, ref := range []OmniReference{
		{AssetRef: "fas_bad", Kind: "video", Role: "start_frame"},
		{AssetRef: "fas_bad", Kind: "video", Role: "end_frame"},
		{AssetRef: "fas_bad", Kind: "image", Role: "source_video"},
	} {
		if err := ref.Validate(); err == nil || !strings.Contains(err.Error(), "requires kind") {
			t.Errorf("reference %+v error = %v, want kind mismatch", ref, err)
		}
	}

	for _, semantic := range []GenerationSemantic{SemanticKeyframedShot, SemanticVideoExtend} {
		req := controlledVideoTestRequest(semantic)
		req.ShotSpecs = append(req.ShotSpecs, OmniShotSpec{ShotRef: "shot-2", StartSec: 6, EndSec: 10})
		req.DurationSec = 10
		requireValidationError(t, req, "exactly one shot")
	}

	req := controlledVideoTestRequest(SemanticKeyframedShot)
	req.References = []OmniReference{
		{AssetRef: "fas_start_a", Kind: "image", Role: "start_frame"},
		{AssetRef: "fas_start_b", Kind: "image", Role: "start_frame"},
	}
	requireValidationError(t, req, "exactly one start_frame")

	req = controlledVideoTestRequest(SemanticKeyframedShot)
	req.References = []OmniReference{{AssetRef: "fas_look_v2", Kind: "image", Role: "look"}}
	requireValidationError(t, req, "role=start_frame")
	req.CapabilitySnapshot.ReferenceImage = false
	requireValidationError(t, req, "does not accept reference images")
}

func TestControlledVideoCapabilitySnapshotHash(t *testing.T) {
	base := controlledVideoTestCapability()
	original := base.SnapshotHash()
	for name, mutate := range map[string]func(*OmniCapability){
		"keyframed_shot": func(c *OmniCapability) { c.KeyframedShot = false },
		"first_frame":    func(c *OmniCapability) { c.FirstFrame = false },
		"last_frame":     func(c *OmniCapability) { c.LastFrame = true },
		"video_extend":   func(c *OmniCapability) { c.VideoExtend = false },
	} {
		t.Run(name, func(t *testing.T) {
			changed := base
			mutate(&changed)
			if changed.SnapshotHash() == original {
				t.Fatalf("%s did not change capability snapshot hash", name)
			}
		})
	}
}
