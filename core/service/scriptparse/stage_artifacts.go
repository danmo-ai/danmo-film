package scriptparse

import (
	"context"
	"fmt"
	"time"
)

// StageArtifactCall is the complete audit record for one provider attempt. The
// prompts are the exact strings sent by invokeWithReview; RawResponse is the
// provider content before final-answer extraction or JSON parsing.
type StageArtifactCall struct {
	SchemaVersion   string               `json:"schema_version"`
	Stage           string               `json:"stage"`
	RunID           string               `json:"run_id"`
	CallID          string               `json:"call_id"`
	PassName        string               `json:"pass_name"`
	Attempt         int                  `json:"attempt"`
	ArtifactVersion string               `json:"artifact_version"`
	Model           string               `json:"model"`
	InputTokens     int                  `json:"input_tokens,omitempty"`
	OutputTokens    int                  `json:"output_tokens,omitempty"`
	TotalTokens     int                  `json:"total_tokens,omitempty"`
	SystemPrompt    string               `json:"system_prompt"`
	UserPrompt      string               `json:"user_prompt"`
	MaxTokens       int                  `json:"max_tokens"`
	RawResponse     string               `json:"raw_response"`
	Output          string               `json:"output"`
	AutoReview      StageArtifactReview  `json:"auto_review"`
	Repair          *StageArtifactRepair `json:"repair,omitempty"`
	StartedAt       string               `json:"started_at"`
	FinishedAt      string               `json:"finished_at"`
	Error           string               `json:"error,omitempty"`
}

// StageArtifactReview records the deterministic response gate, including a
// rejected attempt. These are review findings, not silently repaired output.
type StageArtifactReview struct {
	Checked  bool            `json:"checked"`
	Accepted bool            `json:"accepted"`
	Findings []ReviewFinding `json:"findings,omitempty"`
}

// StageArtifactRepair links a retry to the rejected call and its exact feedback.
type StageArtifactRepair struct {
	PreviousCallID string `json:"previous_call_id"`
	Feedback       string `json:"feedback"`
}

// StageArtifactCallStore is additive to ArtifactStore. Implementations persist
// every attempt independently of the aggregate stage input/output packet.
type StageArtifactCallStore interface {
	PersistStageCall(pipe *ScriptPipeline, stage, runID string, call StageArtifactCall) (*ArtifactCallManifest, error)
}

// ArtifactCallManifest indexes immutable files and hashes for one LLM attempt.
type ArtifactCallManifest struct {
	SchemaVersion   string `json:"schema_version"`
	Stage           string `json:"stage"`
	RunID           string `json:"run_id"`
	CallID          string `json:"call_id"`
	Attempt         int    `json:"attempt"`
	ArtifactVersion string `json:"artifact_version"`
	Root            string `json:"root"`
	InputPath       string `json:"input_path"`
	RawResponsePath string `json:"raw_response_path"`
	OutputPath      string `json:"output_path"`
	ReviewPath      string `json:"review_path"`
	RepairPath      string `json:"repair_path,omitempty"`
	CallPath        string `json:"call_path"`
	ManifestPath    string `json:"manifest_path"`
	InputHash       string `json:"input_hash"`
	RawResponseHash string `json:"raw_response_hash"`
	OutputHash      string `json:"output_hash"`
	ReviewHash      string `json:"review_hash"`
	RepairHash      string `json:"repair_hash,omitempty"`
	CallHash        string `json:"call_hash"`
}

type stageArtifactRecorderKey struct{}

// RequireStageArtifactCallStore rejects incomplete audit configuration instead
// of silently producing an aggregate packet without its exact LLM calls.
func RequireStageArtifactCallStore(store ArtifactStore) (StageArtifactCallStore, error) {
	if store == nil {
		return nil, fmt.Errorf("artifact store required")
	}
	callStore, ok := store.(StageArtifactCallStore)
	if !ok {
		return nil, fmt.Errorf("artifact store %T does not implement per-call persistence", store)
	}
	return callStore, nil
}

// WithStageArtifactRecorder scopes per-attempt audit recording to one run.
// The parent run wrapper owns stage/run/version metadata and persistence errors.
func WithStageArtifactRecorder(ctx context.Context, recorder func(StageArtifactCall)) context.Context {
	if recorder == nil {
		return ctx
	}
	return context.WithValue(ctx, stageArtifactRecorderKey{}, recorder)
}

func recordStageArtifactCall(ctx context.Context, call StageArtifactCall) {
	if ctx == nil {
		return
	}
	if recorder, ok := ctx.Value(stageArtifactRecorderKey{}).(func(StageArtifactCall)); ok && recorder != nil {
		recorder(call)
	}
}

func stageArtifactNow() string { return time.Now().UTC().Format(time.RFC3339Nano) }
