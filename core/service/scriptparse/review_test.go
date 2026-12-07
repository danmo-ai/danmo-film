package scriptparse

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

type repairResponseLLM struct {
	response string
}

func (m *repairResponseLLM) ID() string      { return "review-test" }
func (m *repairResponseLLM) Available() bool { return true }
func (m *repairResponseLLM) Chat(context.Context, port.LLMChatRequest) (port.LLMChatResponse, error) {
	return port.LLMChatResponse{Content: m.response, Done: true}, nil
}

func TestValidateArtifactPatchRejectsOutOfScopeAndImmutableIDs(t *testing.T) {
	patch := ArtifactPatch{
		PatchID: "patch_1", BaseVersion: "v1", ArtifactID: "SHOT_s1", GeneratedBy: "test",
		Changes: []ArtifactFieldChange{
			{Path: "visual_action", Before: "stands", After: "turns"},
			{Path: "shot_id", Before: "s1", After: "malicious"},
			{Path: "dialogue_lines", Before: []DialogueLine{{SpeakerID: "c1", Text: "original"}}, After: []DialogueLine{{SpeakerID: "c2", Text: "original"}}},
		},
	}
	findings := ValidateArtifactPatch(patch, []string{"visual_action", "dialogue_lines"})
	categories := map[string]bool{}
	for _, finding := range findings {
		categories[finding.Category] = true
		if finding.Status != "open" || finding.Severity != "blocker" || finding.ArtifactVersion != "v1" {
			t.Fatalf("incomplete review finding: %+v", finding)
		}
	}
	if !categories["field_path_not_allowed"] || !categories["immutable_id_changed"] {
		t.Fatalf("expected scope and identity failures: %+v", findings)
	}
}

func TestValidateArtifactPatchAllowsProductionExpansionWithoutUniqueEvidence(t *testing.T) {
	before := &ScriptPipeline{
		ShotList: []ShotListItem{{
			ShotID: "s1", Dialogue: "I will wait.",
			DialogueLines: []DialogueLine{{SpeakerID: "c1", Text: "I will wait.", Performance: "quiet"}},
		}},
		SceneArtifacts: map[string]*SceneArtifact{"sc1": {Analysis: &SceneAnalysis{Beats: []SceneBeat{{BeatID: "b1", SourceEvent: "A waits"}}}}},
		EntityRegistry: &EntityRegistry{Characters: []RegistryCharacter{{CharacterID: "c1", Name: "A", VisualIdentity: "red coat"}}},
	}
	after := clonePipeline(before)
	after.ShotList[0].VisualAction = "A slowly tightens a gloved hand around the cup"
	after.ShotList[0].CameraMovement = "slow dolly in"
	after.ShotList[0].DialogueLines[0].Performance = "breath catches, then a restrained whisper"
	patch := ArtifactPatch{
		PatchID: "patch_expansion", BaseVersion: "v1", ArtifactID: "SHOT_s1",
		Changes: []ArtifactFieldChange{
			{Path: "visual_action", Before: before.ShotList[0].VisualAction, After: after.ShotList[0].VisualAction},
			{Path: "camera_movement", Before: before.ShotList[0].CameraMovement, After: after.ShotList[0].CameraMovement},
			{Path: "dialogue_lines", Before: before.ShotList[0].DialogueLines, After: after.ShotList[0].DialogueLines},
		},
	}
	if findings := ValidateArtifactPatch(patch, []string{"visual_action", "camera_movement", "dialogue_lines"}); len(findings) != 0 {
		t.Fatalf("production expansion should be allowed: %+v", findings)
	}
	if findings := DetectStoryInvariantDrift(before, after); len(findings) != 0 {
		t.Fatalf("production expansion changed no story invariants: %+v", findings)
	}
}

func TestProductionEnrichmentVersusStoryDrift(t *testing.T) {
	tests := []struct {
		name         string
		enrich       func(*ScriptPipeline)
		wantDrift    bool
		driftSubpath string
	}{
		{
			name: "visual design production proposal is not cast canon",
			enrich: func(pipe *ScriptPipeline) {
				pipe.VisualDesigns = append(pipe.VisualDesigns, VisualDesign{
					DesignID: "DESIGN_c1_default", EntityID: "c1", LookID: "c1_default", Kind: "character",
					Wardrobe: "weathered dark wool coat", BaseLighting: "soft window light",
					ProposedFields: []ProposedField{{Path: "wardrobe", Value: "weathered dark wool coat", Provenance: Provenance{Basis: "proposed", GeneratedBy: "auto_review"}}},
				})
			},
		},
		{
			name: "lighting audio and shot performance are production detail",
			enrich: func(pipe *ScriptPipeline) {
				pipe.ShotList[0].Lighting = &LightingPlan{MotivatedSource: "window", Direction: "left", Change: "slowly cools"}
				pipe.ShotList[0].AudioPlan = &AudioPlan{Ambience: "rain against glass", Mode: "post_tts_lipsync_pending"}
				pipe.ShotList[0].PerformancePlans = []PerformancePlan{{
					CharacterID: "c1", StartPose: "seated", EndPose: "leaning forward",
					ActionBeats: []ActionBeat{{StartSec: 0, EndSec: 2, Action: "reaches", MicroAction: "fingers hesitate"}},
				}}
			},
		},
		{
			name: "source event drift remains forbidden",
			enrich: func(pipe *ScriptPipeline) {
				pipe.SceneArtifacts["sc1"].Analysis.Beats[0].SourceEvent = "A leaves"
			},
			wantDrift: true, driftSubpath: "source_event/sc1/b1",
		},
		{
			name: "cast identity drift remains forbidden even when visual design is allowed",
			enrich: func(pipe *ScriptPipeline) {
				pipe.EntityRegistry.Characters[0].VisualIdentity = "completely different face and identity"
			},
			wantDrift: true, driftSubpath: "cast_identity/c1",
		},
		{
			name: "episode handoff drift remains forbidden",
			enrich: func(pipe *ScriptPipeline) {
				pipe.EpisodeExit = &EpisodeExitState{EndingSummary: "A departs"}
				pipe.EpisodeExit.EndingSummary = "A stays"
			},
			wantDrift: true, driftSubpath: "episode_exit",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := reviewTestPipeline()
			before.EpisodeExit = &EpisodeExitState{EndingSummary: "A waits"}
			after := clonePipeline(before)
			test.enrich(after)
			findings := DetectStoryInvariantDrift(before, after)
			if !test.wantDrift && len(findings) != 0 {
				t.Fatalf("production enrichment must not be story drift: %+v", findings)
			}
			if test.wantDrift {
				if len(findings) == 0 {
					t.Fatal("story drift was not detected")
				}
				found := false
				for _, finding := range findings {
					if finding.FieldPath == test.driftSubpath {
						found = true
					}
				}
				if !found {
					t.Fatalf("missing drift path %q: %+v", test.driftSubpath, findings)
				}
			}
		})
	}
}

func TestDetectStoryInvariantDriftCatchesDialogueAndContinuityChanges(t *testing.T) {
	before := &ScriptPipeline{
		ShotList:   []ShotListItem{{ShotID: "s1", DialogueLines: []DialogueLine{{SpeakerID: "c1", Text: "Stay here"}}}},
		Continuity: &ContinuityReport{SceneStates: []ContinuityState{{SceneID: "sc1", CharacterStates: map[string]string{"c1": "uninjured"}}}},
	}
	after := clonePipeline(before)
	after.ShotList[0].DialogueLines[0].Text = "Leave now"
	after.Continuity.SceneStates[0].CharacterStates["c1"] = "injured"
	findings := DetectStoryInvariantDrift(before, after)
	paths := map[string]bool{}
	for _, finding := range findings {
		paths[finding.FieldPath] = true
	}
	if !paths["dialogue/s1/lines[0]"] || !paths["continuity_state/sc1"] {
		t.Fatalf("expected dialogue and continuity drift: %+v", findings)
	}
	for _, finding := range findings {
		if finding.Category != "story_invariant_drift" || finding.RepairMode != "story_review" {
			t.Fatalf("unexpected drift finding: %+v", finding)
		}
	}
}

func TestRepairPreviewPreservesOriginalAndRecordsPatchIdentity(t *testing.T) {
	pipe := reviewTestPipeline()
	originalVisual := pipe.ShotList[0].VisualAction
	pipe.RuleFindings = []RuleFinding{{
		FindingID: "f1", ArtifactID: "SHOT_s1", FieldPath: "visual_action", NeedsLLM: true, Problem: "expand production detail",
	}}
	llm := &repairResponseLLM{response: `{"visual_action":"A reaches for the cup, sleeve trembling","shot_id":"not-s1","dialogue":"changed without request"}`}
	result, err := RepairPreview(context.Background(), llm, RepairPreviewOpts{Pipeline: pipe, FindingIDs: []string{"f1"}})
	if err != nil {
		t.Fatal(err)
	}
	if pipe.ShotList[0].VisualAction != originalVisual || pipe.ShotList[0].Dialogue != "Stay here" {
		t.Fatal("preview mutated source pipeline")
	}
	if result.ScriptPipeline.ShotList[0].VisualAction != "A reaches for the cup, sleeve trembling" || result.ScriptPipeline.ShotList[0].Dialogue != "Stay here" {
		t.Fatalf("repair did not preserve unrequested fields: %+v", result.ScriptPipeline.ShotList[0])
	}
	if len(result.Patches) != 1 || result.Patches[0].PatchID == "" || result.Patches[0].BaseVersion != "v1" {
		t.Fatalf("missing patch identity: %+v", result.Patches)
	}
}

func TestRepairPreviewPersistsMultipleGroupsAndCompletePatchPacket(t *testing.T) {
	pipe := reviewTestPipeline()
	pipe.ScriptID = "script_repair"
	pipe.RuleFindings = []RuleFinding{
		{FindingID: "f-shot", ArtifactID: "SHOT_s1", FieldPath: "visual_action", NeedsLLM: true},
		{FindingID: "f-pack", ArtifactID: "GP_gp1", FieldPath: "video_prompt", NeedsLLM: true},
	}
	llm := &artifactSequenceLLM{responses: []string{
		`{"visual_action":"A reaches for the cup, sleeve trembling"}`,
		`{"video_prompt":"slow push toward the window"}`,
	}}
	store := NewFileArtifactStore(t.TempDir())
	result, err := RepairPreview(context.Background(), llm, RepairPreviewOpts{
		Pipeline: pipe, FindingIDs: []string{"f-shot", "f-pack"}, Artifacts: store,
	})
	if err != nil {
		t.Fatalf("multiple repair groups must not collide: %v", err)
	}
	if len(result.Patches) != 2 || len(llm.requests) != 2 {
		t.Fatalf("incomplete repair: calls=%d patches=%+v", len(llm.requests), result.Patches)
	}
	if len(result.ScriptPipeline.ArtifactRuns) != 1 {
		t.Fatalf("expected one aggregate repair packet: %+v", result.ScriptPipeline.ArtifactRuns)
	}
	manifest := result.ScriptPipeline.ArtifactRuns[0]
	raw, err := os.ReadFile(filepath.Join(store.Root, filepath.FromSlash(manifest.OutputPath)))
	if err != nil {
		t.Fatal(err)
	}
	var output struct {
		Patches  []RepairPatch   `json:"patches"`
		Pipeline *ScriptPipeline `json:"pipeline"`
	}
	if err := json.Unmarshal(raw, &output); err != nil {
		t.Fatal(err)
	}
	if len(output.Patches) != 2 || output.Pipeline == nil || output.Pipeline.ShotList[0].VisualAction != "A reaches for the cup, sleeve trembling" {
		t.Fatalf("successful repair packet is not reviewable: patches=%+v pipeline=%+v", output.Patches, output.Pipeline)
	}
	loaded, err := store.LoadPipelineRun(pipe.ScriptID, pipe.VersionID, StageDirectionRepair, result.ScriptPipeline.RepairRunID)
	if err != nil || loaded.RepairRunID != result.ScriptPipeline.RepairRunID {
		t.Fatalf("repair run identity was not persisted: manifest=%+v loaded=%+v err=%v", manifest, loaded, err)
	}
	for _, pass := range []string{"repair_SHOT_s1", "repair_GP_gp1"} {
		path := filepath.Join(store.Root, pipe.ScriptID, pipe.VersionID, "direction", "repair", "scope", manifest.RunID, "calls", "001_"+pass, "manifest.json")
		if raw, err := os.ReadFile(path); err != nil || len(raw) == 0 {
			t.Fatalf("missing per-group call packet %s: %v", path, err)
		}
	}
}

func TestRepairPreviewRejectsRequestedImmutableID(t *testing.T) {
	pipe := reviewTestPipeline()
	pipe.RuleFindings = []RuleFinding{{FindingID: "f-id", ArtifactID: "SHOT_s1", FieldPath: "shot_id", NeedsLLM: true}}
	_, err := RepairPreview(context.Background(), &repairResponseLLM{response: `{"shot_id":"replacement"}`}, RepairPreviewOpts{Pipeline: pipe, FindingIDs: []string{"f-id"}})
	if err == nil || !strings.Contains(err.Error(), "immutable_id_changed") {
		t.Fatalf("expected immutable identity rejection, got %v", err)
	}
	if pipe.ShotList[0].ShotID != "s1" {
		t.Fatal("rejected patch mutated identity")
	}
}

func TestMergeArtifactFieldsSupportsNewArtifactKinds(t *testing.T) {
	tests := []struct {
		name       string
		target     RepairTarget
		path       string
		patch      map[string]any
		assertPipe func(*testing.T, *ScriptPipeline)
	}{
		{
			name: "location", target: RepairTarget{FindingID: "f-location", ArtifactID: "LOCATION_loc1"}, path: "location.body",
			patch: map[string]any{"body": "rain-dark stone courtyard", "location_id": "tampered"},
			assertPipe: func(t *testing.T, pipe *ScriptPipeline) {
				if pipe.EntityRegistry.Locations[0].Body != "rain-dark stone courtyard" || pipe.EntityRegistry.Locations[0].LocationID != "loc1" {
					t.Fatalf("location merge mismatch: %+v", pipe.EntityRegistry.Locations[0])
				}
			},
		},
		{
			name: "generation package", target: RepairTarget{FindingID: "f-package", ArtifactID: "GENERATION_PACKAGE_gp1"}, path: "generation_package.video_prompt",
			patch: map[string]any{"video_prompt": "slow push toward the window", "package_id": "tampered"},
			assertPipe: func(t *testing.T, pipe *ScriptPipeline) {
				if pipe.GenPackages[0].VideoPrompt != "slow push toward the window" || pipe.GenPackages[0].PackageID != "gp1" {
					t.Fatalf("package merge mismatch: %+v", pipe.GenPackages[0])
				}
			},
		},
		{
			name: "short generation package alias", target: RepairTarget{FindingID: "f-gp", ArtifactID: "GP_gp1"}, path: "audio_prompt",
			patch: map[string]any{"audio_prompt": "soft rain and distant thunder"},
			assertPipe: func(t *testing.T, pipe *ScriptPipeline) {
				if pipe.GenPackages[0].AudioPrompt != "soft rain and distant thunder" {
					t.Fatalf("short package alias merge mismatch: %+v", pipe.GenPackages[0])
				}
			},
		},
		{
			name: "continuity", target: RepairTarget{FindingID: "f-continuity", ArtifactID: "CONTINUITY"}, path: "continuity_report.merge_suggestions",
			patch: map[string]any{"merge_suggestions": []any{"keep the wet coat in the next scene"}, "artifact_id": "tampered"},
			assertPipe: func(t *testing.T, pipe *ScriptPipeline) {
				if len(pipe.Continuity.MergeSuggestions) != 1 || pipe.Continuity.ArtifactID != "CONTINUITY" {
					t.Fatalf("continuity merge mismatch: %+v", pipe.Continuity)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pipe := reviewTestPipeline()
			artifact, _, kind := resolveArtifactJSON(pipe, test.target)
			if kind == "generic" || artifact == nil {
				t.Fatalf("artifact did not resolve: kind=%s artifact=%#v", kind, artifact)
			}
			if err := mergeArtifactFields(pipe, test.target, kind, artifact, test.patch, []string{test.path}); err != nil {
				t.Fatal(err)
			}
			test.assertPipe(t, pipe)
		})
	}
}

func TestMergeArtifactFieldsAcceptsParentArrayPatch(t *testing.T) {
	pipe := reviewTestPipeline()
	pipe.ShotList[0].CastBindings = []ShotCastBinding{{CharacterID: "c1", LookID: "old"}}
	target := RepairTarget{FindingID: "RULE_008", ArtifactID: "SHOT_s1", FieldPath: "shot_list[0].cast_bindings[0].look_id"}
	artifact, _, kind := resolveArtifactJSON(pipe, target)
	if kind != "shot" || artifact == nil {
		t.Fatalf("artifact did not resolve: kind=%s", kind)
	}
	patch := map[string]any{"cast_bindings": []any{map[string]any{"character_id": "c1", "look_id": "new"}}}
	if err := mergeArtifactFields(pipe, target, kind, artifact, patch, []string{"shot_list[0].cast_bindings[0].look_id"}); err != nil {
		t.Fatal(err)
	}
	if got := pipe.ShotList[0].CastBindings[0].LookID; got != "new" {
		t.Fatalf("look_id=%q", got)
	}
}

func TestMergeArtifactFieldsMatchesRegistryRowsByID(t *testing.T) {
	// A partial patch echoes the artifact root but only carries the changed row,
	// so the live array index no longer addresses it: resolve by character_id.
	pipe := reviewTestPipeline()
	pipe.EntityRegistry.Characters = []RegistryCharacter{
		{CharacterID: "c1", Name: "A"},
		{CharacterID: "c2", Name: "B"},
		{CharacterID: "c3", Name: "C", IdentityBaseline: "task force member"},
	}
	target := RepairTarget{FindingID: "RULE_003", ArtifactID: "CHARACTER_c3"}
	artifact, _, kind := resolveArtifactJSON(pipe, target)
	if kind != "character" || artifact == nil {
		t.Fatalf("artifact did not resolve: kind=%s", kind)
	}
	patch := map[string]any{"entity_registry": map[string]any{
		"characters": []any{map[string]any{"character_id": "c3", "identity_baseline": "network security analyst"}},
	}}
	if err := mergeArtifactFields(pipe, target, kind, artifact, patch, []string{"entity_registry.characters[2].identity_baseline"}); err != nil {
		t.Fatal(err)
	}
	if got := pipe.EntityRegistry.Characters[2].IdentityBaseline; got != "network security analyst" {
		t.Fatalf("identity_baseline=%q", got)
	}
	if pipe.EntityRegistry.Characters[0].IdentityBaseline != "" {
		t.Fatalf("unrelated row mutated: %+v", pipe.EntityRegistry.Characters[0])
	}
}

func TestProtectedByStoryInvariant(t *testing.T) {
	protected := []string{
		"entity_registry.characters[2].identity_baseline",
		"entity_registry.characters[0].visual_identity",
		"analysis.beats[1]",
		"breakdown.cast_present",
		"continuity_report.scene_states.c1",
	}
	for _, path := range protected {
		if !protectedByStoryInvariant(path) {
			t.Fatalf("%s must stay under human approval", path)
		}
	}
	production := []string{
		"entity_registry.characters[0].looks[1].wardrobe",
		"location.body",
		"visual_prompt",
		"video_prompt",
	}
	for _, path := range production {
		if protectedByStoryInvariant(path) {
			t.Fatalf("%s is production detail and may be auto-repaired", path)
		}
	}
}

func reviewTestPipeline() *ScriptPipeline {
	return &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion,
		VersionID:     "v1",
		Workflow:      WorkflowState{FactsApproved: true},
		EntityRegistry: &EntityRegistry{
			Characters: []RegistryCharacter{{CharacterID: "c1", Name: "A"}},
			Locations:  []RegistryLocation{{LocationID: "loc1", Name: "Courtyard", Body: "old courtyard"}},
		},
		SceneArtifacts: map[string]*SceneArtifact{
			"sc1": {SceneID: "sc1", Analysis: &SceneAnalysis{ArtifactID: "SCENE_ANALYSIS_sc1", SceneID: "sc1", Beats: []SceneBeat{{BeatID: "b1", SourceEvent: "A waits"}}}},
		},
		ShotList:    []ShotListItem{{ShotID: "s1", SceneID: "sc1", VisualAction: "A waits", Dialogue: "Stay here"}},
		GenPackages: []GenerationPackage{{PackageID: "gp1", ShotID: "s1", SceneID: "sc1", VideoPrompt: "static shot"}},
		Continuity:  &ContinuityReport{ArtifactID: "CONTINUITY"},
	}
}
