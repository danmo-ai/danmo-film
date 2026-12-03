package scriptparse

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/domain/jsonout"
	"github.com/danmo-ai/danmo-film/core/port"
)

type artifactSequenceLLM struct {
	responses []string
	err       error
	requests  []port.LLMChatRequest
}

func (m *artifactSequenceLLM) ID() string      { return "artifact-test" }
func (m *artifactSequenceLLM) Available() bool { return true }
func (m *artifactSequenceLLM) Chat(_ context.Context, request port.LLMChatRequest) (port.LLMChatResponse, error) {
	m.requests = append(m.requests, request)
	if m.err != nil {
		return port.LLMChatResponse{}, m.err
	}
	index := len(m.requests) - 1
	if index >= len(m.responses) {
		index = len(m.responses) - 1
	}
	return port.LLMChatResponse{Content: m.responses[index], Done: true}, nil
}

func TestInvokeWithReviewRecordsExactCallsAndRetries(t *testing.T) {
	rawRejected := "<think>draft</think>\nnot json\n"
	rawAccepted := "<think>fixed</think>\n{\"ok\":true}\n"
	llm := &artifactSequenceLLM{responses: []string{rawRejected, rawAccepted}}
	var calls []StageArtifactCall
	ctx := WithStageArtifactRecorder(context.Background(), func(call StageArtifactCall) { calls = append(calls, call) })
	output, count, err := invokeWithReview(ctx, llm, "model-a", " system prompt \n", " user prompt \n", 777, func(value string) (bool, string) {
		_, err := jsonout.ExtractObject(value)
		if err != nil {
			return false, "return a JSON object"
		}
		return true, ""
	}, nil, "story_scenes/S001")
	if err != nil || count != 2 || output != `{"ok":true}` {
		t.Fatalf("unexpected invocation result: output=%q calls=%d err=%v", output, count, err)
	}
	if len(calls) != 2 || len(llm.requests) != 2 {
		t.Fatalf("expected two recorded calls, got artifacts=%d requests=%d", len(calls), len(llm.requests))
	}
	for i, call := range calls {
		request := llm.requests[i]
		if call.SystemPrompt != request.Messages[0].Content || call.UserPrompt != request.Messages[1].Content || call.Model != request.Model || call.MaxTokens != request.GenParams.MaxTokens {
			t.Fatalf("artifact input differs from provider request: call=%+v request=%+v", call, request)
		}
		if call.Attempt != i+1 || call.CallID == "" || call.StartedAt == "" || call.FinishedAt == "" {
			t.Fatalf("incomplete call identity: %+v", call)
		}
	}
	if calls[0].RawResponse != rawRejected || calls[0].Output != "not json" || calls[0].AutoReview.Accepted || len(calls[0].AutoReview.Findings) != 1 {
		t.Fatalf("rejected attempt was not preserved: %+v", calls[0])
	}
	if calls[0].AutoReview.Findings[0].Evidence != "return a JSON object" {
		t.Fatalf("validation feedback missing: %+v", calls[0].AutoReview.Findings)
	}
	if calls[1].RawResponse != rawAccepted || calls[1].Output != `{"ok":true}` || !calls[1].AutoReview.Accepted {
		t.Fatalf("accepted attempt was not preserved: %+v", calls[1])
	}
	if calls[1].Repair == nil || calls[1].Repair.PreviousCallID != calls[0].CallID || calls[1].Repair.Feedback != "return a JSON object" {
		t.Fatalf("retry provenance missing: %+v", calls[1].Repair)
	}
	if !strings.Contains(calls[1].UserPrompt, "Previous output failed validation") || !strings.Contains(calls[1].UserPrompt, "return a JSON object") {
		t.Fatalf("exact repair prompt missing: %q", calls[1].UserPrompt)
	}
}

func TestInvokeChatRecordsRepairPromptAndRawResponse(t *testing.T) {
	raw := "<think>minimal patch</think>\n{\"visual_action\":\"reaches\"}"
	llm := &artifactSequenceLLM{responses: []string{raw}}
	var calls []StageArtifactCall
	ctx := WithStageArtifactRecorder(context.Background(), func(call StageArtifactCall) { calls = append(calls, call) })
	output, err := invokeChat(ctx, llm, "repair-model", "repair system", "exact repair user", 321)
	if err != nil || output != `{"visual_action":"reaches"}` || len(calls) != 1 {
		t.Fatalf("repair invocation mismatch: output=%q calls=%+v err=%v", output, calls, err)
	}
	if calls[0].PassName != "repair" || calls[0].RawResponse != raw || calls[0].UserPrompt != "exact repair user" || calls[0].MaxTokens != 321 {
		t.Fatalf("repair call not preserved exactly: %+v", calls[0])
	}
}

func TestInvokeWithReviewRecordsProviderFailure(t *testing.T) {
	var calls []StageArtifactCall
	ctx := WithStageArtifactRecorder(context.Background(), func(call StageArtifactCall) { calls = append(calls, call) })
	_, count, err := invokeWithReview(ctx, &artifactSequenceLLM{err: errors.New("provider unavailable")}, "m", "s", "u", 256, nil, nil, "story_global")
	if err == nil || count != 1 || len(calls) != 1 || calls[0].Error != "provider unavailable" {
		t.Fatalf("provider failure not recorded: count=%d calls=%+v err=%v", count, calls, err)
	}
	if calls[0].RawResponse != "" || calls[0].FinishedAt == "" {
		t.Fatalf("unexpected failed call payload: %+v", calls[0])
	}
}

func TestFileArtifactStorePersistsImmutablePerCallPacket(t *testing.T) {
	store := NewFileArtifactStore(t.TempDir())
	pipe := &ScriptPipeline{ScriptID: "script_1", VersionID: "ver_1", StageRuns: []StageRun{{ID: "r2_run_1", Stage: StageStoryScenes}}}
	call := StageArtifactCall{
		CallID: "breakdown_S001#2", PassName: "breakdown_S001", Attempt: 2,
		Model: "model-a", SystemPrompt: "system", UserPrompt: "exact user prompt", MaxTokens: 900,
		RawResponse: "<think>raw</think>\n{\"scene_id\":\"S001\"}\n", Output: `{"scene_id":"S001"}`,
		AutoReview: StageArtifactReview{Accepted: true},
		Repair:     &StageArtifactRepair{PreviousCallID: "breakdown_S001#1", Feedback: "bad JSON"},
		StartedAt:  "2026-01-02T03:04:05Z", FinishedAt: "2026-01-02T03:04:06Z",
	}
	manifest, err := store.PersistStageCall(pipe, StageStoryScenes, "r2_run_1", call)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.SchemaVersion != "film-stage-artifact-call-v1" || manifest.Stage != StageStoryScenes || manifest.RunID != "r2_run_1" || manifest.ArtifactVersion != "ver_1" {
		t.Fatalf("manifest identity incomplete: %+v", manifest)
	}
	assertArtifactBytes := func(relative, want, hash string) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(store.Root, filepath.FromSlash(relative)))
		if err != nil {
			t.Fatal(err)
		}
		if string(raw) != want {
			t.Fatalf("artifact %s mismatch:\n got %q\nwant %q", relative, raw, want)
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != hash {
			t.Fatalf("artifact %s hash mismatch", relative)
		}
	}
	assertArtifactBytes(manifest.RawResponsePath, call.RawResponse, manifest.RawResponseHash)
	assertArtifactBytes(manifest.OutputPath, call.Output, manifest.OutputHash)
	inputRaw, err := os.ReadFile(filepath.Join(store.Root, filepath.FromSlash(manifest.InputPath)))
	if err != nil {
		t.Fatal(err)
	}
	var input map[string]any
	if err := json.Unmarshal(inputRaw, &input); err != nil {
		t.Fatal(err)
	}
	if input["system_prompt"] != call.SystemPrompt || input["user_prompt"] != call.UserPrompt || input["model"] != call.Model {
		t.Fatalf("input packet mismatch: %+v", input)
	}
	if manifest.RepairPath == "" || manifest.RepairHash == "" || manifest.ReviewHash == "" || manifest.InputHash == "" || manifest.CallPath == "" || manifest.CallHash == "" {
		t.Fatalf("packet hashes/repair missing: %+v", manifest)
	}
	callRaw, err := os.ReadFile(filepath.Join(store.Root, filepath.FromSlash(manifest.CallPath)))
	if err != nil {
		t.Fatal(err)
	}
	var storedCall StageArtifactCall
	if err := json.Unmarshal(callRaw, &storedCall); err != nil {
		t.Fatal(err)
	}
	if storedCall.Stage != StageStoryScenes || storedCall.RunID != "r2_run_1" || storedCall.ArtifactVersion != "ver_1" || storedCall.StartedAt != call.StartedAt {
		t.Fatalf("complete call metadata missing: %+v", storedCall)
	}
	if _, err := store.PersistStageCall(pipe, StageStoryScenes, "r2_run_1", call); err == nil || !strings.Contains(err.Error(), "immutable artifact exists") {
		t.Fatalf("expected immutable collision, got %v", err)
	}
	call.Stage = StageStoryReview
	if _, err := store.PersistStageCall(pipe, StageStoryScenes, "r2_run_1", call); err == nil || !strings.Contains(err.Error(), "stage mismatch") {
		t.Fatalf("expected stage mismatch, got %v", err)
	}
}

func TestPersistRunUsesStageRunIDAndRemainsImmutable(t *testing.T) {
	store := NewFileArtifactStore(t.TempDir())
	pipe := &ScriptPipeline{ScriptID: "script_1", VersionID: "ver_1", StageRuns: []StageRun{{ID: "r1_123", Stage: StageStoryScenes}}}
	manifest, err := store.PersistRun(pipe, StageStoryScenes, map[string]any{"prompt": "aggregate"}, map[string]any{"ok": true})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.RunID != "r1_123" || !strings.Contains(manifest.Root, "r1_123") {
		t.Fatalf("aggregate packet does not share run identity: %+v", manifest)
	}
	if _, err := store.PersistRun(pipe, StageStoryScenes, map[string]any{"prompt": "changed"}, map[string]any{"ok": false}); err == nil {
		t.Fatal("aggregate packet overwrote an existing run")
	}
}

func TestLoadLatestPipelineVerifiesSnapshotHashAndIgnoresClientOrder(t *testing.T) {
	store := NewFileArtifactStore(t.TempDir())
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, ScriptID: "script_1", VersionID: "v1", Title: "authoritative"}
	recordLocalStage(pipe, StageBlueprint, "awaiting_review")
	if err := persistLocalStage(pipe, store, StageBlueprint, map[string]any{"decision": "awaiting_review"}); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LoadLatestPipeline(pipe.ScriptID, pipe.VersionID)
	if err != nil || loaded.Title != "authoritative" || loaded.StoryMap != nil {
		t.Fatalf("failed to restore complete snapshot: loaded=%+v err=%v", loaded, err)
	}
	manifest := pipe.ArtifactRuns[0]
	path := filepath.Join(store.Root, filepath.FromSlash(manifest.PipelinePath))
	preview := clonePipeline(loaded)
	preview.Title = "read-only preview"
	preview.StageRuns = append(preview.StageRuns, StageRun{ID: "repair_preview", Stage: "repair", Status: "completed", StartedAt: "2026-11-30T05:00:00Z"})
	if _, err := store.PersistRun(preview, "repair", map[string]any{}, map[string]any{"patches": []RepairPatch{}, "pipeline": preview}); err != nil {
		t.Fatal(err)
	}
	latest, err := store.LoadLatestPipeline(pipe.ScriptID, pipe.VersionID)
	if err != nil || latest.Title != "authoritative" {
		t.Fatalf("repair preview became authoritative: latest=%+v err=%v", latest, err)
	}
	if err := os.WriteFile(path, []byte(`{"script_id":"script_1","version_id":"v1","title":"tampered"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadLatestPipeline(pipe.ScriptID, pipe.VersionID); err == nil || !strings.Contains(err.Error(), "hash mismatch") {
		t.Fatalf("tampered pipeline was accepted: %v", err)
	}
}

func TestRequireStageArtifactCallStoreFailsLoud(t *testing.T) {
	if _, err := RequireStageArtifactCallStore(nil); err == nil {
		t.Fatal("nil store must fail")
	}
	if _, err := RequireStageArtifactCallStore(aggregateOnlyArtifactStore{}); err == nil || !strings.Contains(err.Error(), "per-call persistence") {
		t.Fatalf("aggregate-only store must fail loud, got %v", err)
	}
	if store, err := RequireStageArtifactCallStore(NewFileArtifactStore(t.TempDir())); err != nil || store == nil {
		t.Fatalf("file store must support per-call persistence: store=%v err=%v", store, err)
	}
}

type aggregateOnlyArtifactStore struct{}

func (aggregateOnlyArtifactStore) PersistRun(*ScriptPipeline, string, any, any) (*ArtifactRunManifest, error) {
	return &ArtifactRunManifest{}, nil
}
func (aggregateOnlyArtifactStore) PersistSource(*ScriptPipeline) (string, error) { return "", nil }

func TestStageArtifactRecorderWithoutCallbackIsNoOp(t *testing.T) {
	if got := WithStageArtifactRecorder(context.Background(), nil); got != context.Background() {
		t.Fatal("nil recorder should preserve context")
	}
	recordStageArtifactCall(context.Background(), StageArtifactCall{})
}

// Repeated gate decisions and production edits must each own a fresh immutable
// root. The saved pipeline.json has to know its own run ID, otherwise the next
// load reuses it and collides with the packet already on disk.
func TestRepeatedGateDecisionsAfterReloadUseFreshRoots(t *testing.T) {
	store := NewFileArtifactStore(t.TempDir())
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, ScriptID: "script_1", VersionID: "v1"}
	recordLocalStage(pipe, StageBlueprint, "awaiting_review")
	if err := PersistReviewDecision(pipe, store, StageBlueprint, map[string]any{"action": "approve"}); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LoadLatestPipeline(pipe.ScriptID, pipe.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.ArtifactRuns) == 0 || loaded.ArtifactRuns[len(loaded.ArtifactRuns)-1].RunID != pipe.ArtifactRuns[0].RunID {
		t.Fatalf("saved snapshot does not register its own run: %+v", loaded.ArtifactRuns)
	}
	if err := PersistReviewDecision(loaded, store, StageBlueprint, map[string]any{"action": "edit"}); err != nil {
		t.Fatalf("second gate decision collided with the first packet: %v", err)
	}
	if len(loaded.ArtifactRuns) < 2 || loaded.ArtifactRuns[0].RunID == loaded.ArtifactRuns[1].RunID {
		t.Fatalf("expected a fresh root per decision: %+v", loaded.ArtifactRuns)
	}
}
