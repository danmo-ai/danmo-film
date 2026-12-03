package scriptparse

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

func validShotApprovalPipeline() *ScriptPipeline {
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, ScriptID: "script_test", VersionID: "v1", StoryLockHash: "source", SourceHash: "source", StoryMap: &StoryMap{Logline: "A waits"}, EntityRegistry: &EntityRegistry{Characters: []RegistryCharacter{{CharacterID: "c1", Name: "A", Role: "protagonist"}}},
		SceneIndex: []SceneIndexEntry{{SceneID: "S01"}}, Continuity: &ContinuityReport{SceneStates: []ContinuityState{{SceneID: "S01", ExitNotes: "结束"}}},
		SceneArtifacts: map[string]*SceneArtifact{"S01": {SceneID: "S01", Analysis: &SceneAnalysis{SceneID: "S01", Beats: []SceneBeat{{BeatID: "S01_B01", SourceEvent: "wait"}}}}},
		ShotList:       []ShotListItem{{ShotID: "S01_SH01", SceneID: "S01", SourceBeatIDs: []string{"S01_B01"}, DurationSec: 5, ArtifactVersion: "v1", AudioPlan: &AudioPlan{Mode: "silent"}}},
		GenPackages:    []GenerationPackage{{ShotID: "S01_SH01", KeyframePrompt: "A waits", ArtifactVersion: "v1"}}, Workflow: WorkflowState{FactsApproved: true, AwaitingReview: "blueprint"}}
	pipe.ShotList[0].PlanVersion = "v1"
	hash, err := ShotArtifactManifestHash(pipe.ShotList[0])
	if err != nil {
		panic(err)
	}
	pipe.ShotList[0].InputManifestHash = hash
	return pipe
}

func TestApproveShotsRequiresFreshAudit(t *testing.T) {
	pipe := validShotApprovalPipeline()
	if err := approveDirectionTechnical(pipe); err != nil {
		t.Fatalf("no-risk direction does not need fixed per-shot review: %v", err)
	}
	if !pipe.Workflow.ShotsApproved {
		t.Fatal("shots not approved")
	}
}

func TestApproveShotsPersistsReviewedExitContract(t *testing.T) {
	pipe := validShotApprovalPipeline()
	if err := approveDirectionTechnical(pipe); err != nil {
		t.Fatal(err)
	}
	if pipe.EpisodeExit == nil || pipe.ShotList[0].ReviewStatus != ReviewApproved {
		t.Fatalf("reviewed exit not persisted: %+v", pipe)
	}
}

func TestApproveShotsRequiresFreshAuditOnRisk(t *testing.T) {
	pipe := validShotApprovalPipeline()
	pipe.ShotList[0].DialogueLines = []DialogueLine{{Text: "a"}, {Text: "b"}}
	pipe.ShotList[0].AudioPlan.Mode = "post_tts_lipsync_pending"
	hash, _ := ShotArtifactManifestHash(pipe.ShotList[0])
	pipe.ShotList[0].InputManifestHash = hash
	if err := approveDirectionTechnical(pipe); err == nil || !strings.Contains(err.Error(), "risk-triggered direction review") {
		t.Fatalf("expected risk review blocker, got %v", err)
	}
}

func TestApproveFactsRequiresIndependentReview(t *testing.T) {
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, StoryMap: &StoryMap{Logline: "x"}, Workflow: WorkflowState{AwaitingReview: "blueprint"}, SceneIndex: []SceneIndexEntry{{SceneID: "S001"}}, SceneArtifacts: map[string]*SceneArtifact{"S001": {SceneID: "S001"}}}
	if err := approveStoryTechnical(pipe); err == nil || !strings.Contains(err.Error(), "independent story review") {
		t.Fatalf("expected review blocker, got %v", err)
	}
}

func TestApplyRepairPreviewReturnsToCorrectGate(t *testing.T) {
	facts := validShotApprovalPipeline()
	facts.Workflow.ShotsApproved = true
	facts.PendingRepairImpact = "facts"
	if _, err := ApplyRepairPreview(facts); err != nil {
		t.Fatal(err)
	}
	if facts.Workflow.FactsApproved || facts.StoryLockHash != "" || facts.StoryReview != nil || facts.ShotList != nil {
		t.Fatal("story repair did not invalidate story lock and direction")
	}
	shots := validShotApprovalPipeline()
	shots.Workflow.ShotsApproved = true
	shots.PendingRepairImpact = "shots"
	shots.Workflow.AwaitingReview = "blueprint"
	lock, err := storyLockHash(shots)
	if err != nil {
		t.Fatal(err)
	}
	shots.StoryLockHash = lock
	if _, err := ApplyRepairPreview(shots); err != nil {
		t.Fatal(err)
	}
	if !shots.Workflow.FactsApproved || shots.Workflow.ShotsApproved || shots.StoryLockHash == "" || len(shots.ShotList) != 1 {
		t.Fatal("production repair incorrectly invalidated story")
	}
}

func TestTrackStageRunRecordsRetryAndFailure(t *testing.T) {
	pipe := &ScriptPipeline{}
	calls, err := trackStageRun(pipe, StageStoryScenes, ProcessOpts{}, func() (int, error) { return 2, nil })
	if err != nil || calls != 2 || pipe.StageRuns[0].AutoRetries != 1 {
		t.Fatalf("retry not recorded: %+v", pipe.StageRuns)
	}
	_, err = trackStageRun(pipe, StageStoryReview, ProcessOpts{}, func() (int, error) { return 1, errors.New("provider unavailable") })
	if err == nil || pipe.Workflow.Status != "failed" {
		t.Fatal("failure not preserved")
	}
}

func TestGate2ReviewMetadataDoesNotInvalidateManifest(t *testing.T) {
	pipe := validShotApprovalPipeline()
	before := pipe.ShotList[0].InputManifestHash
	if err := approveDirectionTechnical(pipe); err != nil {
		t.Fatal(err)
	}
	after, err := ShotArtifactManifestHash(pipe.ShotList[0])
	if err != nil || after != before {
		t.Fatalf("approval changed production hash: %v", err)
	}
}

func TestOldSchemaAndStagesRejected(t *testing.T) {
	if _, err := RunProcess(context.Background(), nil, ProcessOpts{Existing: &ScriptPipeline{SchemaVersion: "2.0"}}, nil); err == nil || !strings.Contains(err.Error(), "not compatible") {
		t.Fatalf("old schema accepted: %v", err)
	}
	if _, err := rerunCurrentStage(context.Background(), nil, ProcessOpts{Existing: &ScriptPipeline{SchemaVersion: PipelineSchemaVersion}, RerunStage: "r5"}, nil); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("old stage accepted: %v", err)
	}
}

type failureSceneLLM struct{}

func (m *failureSceneLLM) ID() string      { return "failure-test" }
func (m *failureSceneLLM) Available() bool { return true }
func (m *failureSceneLLM) Chat(_ context.Context, req port.LLMChatRequest) (port.LLMChatResponse, error) {
	return port.LLMChatResponse{}, errors.New("stop")
}

var _ = strings.TrimSpace
