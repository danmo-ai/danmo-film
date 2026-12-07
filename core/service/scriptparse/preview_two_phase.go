package scriptparse

import (
	"context"
	"fmt"
	"strings"
)

type PreviewBlock struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Source  string `json:"source"`
	Content string `json:"content"`
	Bytes   int    `json:"bytes"`
}
type PreviewPolicy struct {
	MinCalls     int  `json:"minCalls"`
	MaxCalls     int  `json:"maxCalls"`
	AllowRepair  bool `json:"allowRepair"`
	MaxRepairs   int  `json:"maxRepairs"`
	NoAutoCommit bool `json:"noAutoCommit"`
}
type PreviewCall struct {
	ID       string `json:"id"`
	Stage    string `json:"stage"`
	Label    string `json:"label"`
	System   string `json:"system"`
	User     string `json:"user"`
	MaxCalls int    `json:"maxCalls"`
}
type ProcessPreview struct {
	ContractVersion string         `json:"contractVersion"`
	Kind            string         `json:"kind"`
	SourceHash      string         `json:"sourceHash"`
	Blocks          []PreviewBlock `json:"blocks"`
	Calls           []PreviewCall  `json:"calls"`
	Policy          PreviewPolicy  `json:"policy"`
	LastError       string         `json:"lastError,omitempty"`
	ResumeStage     string         `json:"resumeStage,omitempty"`
}
type ProcessPreviewOpts struct {
	ScriptText         string
	Title              string
	Locale             string
	Existing           *ScriptPipeline
	ExistingRoster     *ExistingRoster
	ContinuityBridge   *ContinuityBridge
	ReviewOnly         bool
	TargetDurationSec  float64
	SegmentDurationSec float64
	MaxClipSec         float64
	OnlySceneIDs       []string
	OnlyShotIDs        []string
	RerunStage         string
	Instruction        string
}

// BuildProcessPreview mirrors RunBlueprintPhase exactly: one episode story
// bundle call, one story review, one episode direction bundle call and one
// direction review, plus at most one repair round per bundle.
func BuildProcessPreview(opts ProcessPreviewOpts) (*ProcessPreview, error) {
	pipe := opts.Existing
	var err error
	if pipe == nil {
		pipe, err = Preprocess(opts.ScriptText, opts.Title)
		if err != nil {
			return nil, err
		}
		pipe.Locale, pipe.ContinuityBridge = NormalizeLocale(opts.Locale), opts.ContinuityBridge
	} else if err := requireCurrentPipeline(pipe); err != nil {
		return nil, err
	}
	if pipe.SourceDocument == nil {
		return nil, fmt.Errorf("source_document required for preview")
	}
	ctx := WithRunInstruction(context.Background(), opts.Instruction)
	var calls []PreviewCall
	add := func(stage, label, system, user string) {
		calls = append(calls, PreviewCall{ID: stage, Stage: stage, Label: label, System: system, User: appendRunInstruction(ctx, user), MaxCalls: 2})
	}
	directionRerun := opts.RerunStage == StageDirectionScenes || opts.RerunStage == StageDirectionReview
	selected := selectPipelineScenes(pipe, opts.OnlySceneIDs)
	if !directionRerun && !opts.ReviewOnly {
		pending := make([]SceneIndexEntry, 0, len(selected))
		for _, scene := range selected {
			art := pipe.SceneArtifacts[scene.SceneID]
			if art == nil || art.Breakdown == nil || art.Analysis == nil {
				pending = append(pending, scene)
			}
		}
		if len(pending) > 0 || pipe.StoryMap == nil {
			add(StageStoryScenes, "Episode story bundle / 整集故事包", episodeStorySystem, episodeStoryPrompt(pipe, pending, opts.ExistingRoster, pipe.StoryMap == nil))
		}
		add(StageStoryReview, "Independent story review / 独立故事审校", "Independent whole-story editor", storyAuditPrompt(pipe))
	}
	if !opts.ReviewOnly && opts.RerunStage != StageDirectionReview && len(selected) > 0 {
		directionOpts := ProcessOpts{TargetDurationSec: opts.TargetDurationSec, SegmentDurationSec: opts.SegmentDurationSec, MaxClipSec: opts.MaxClipSec}
		add(StageDirectionScenes, "Episode direction: shot list / 导演镜头表", episodeDirectionShotSystem, episodeDirectionPrompt(pipe, selected, directionOpts))
		add(StageDirectionScenes, "Episode direction: execution / 导演执行包", episodeDirectionExecutionSystem, episodeDirectionPrompt(pipe, selected, directionOpts)+" Locked shot table: produced and validated by the shot-list pass before this call.")
	}
	if opts.ReviewOnly || opts.RerunStage == StageDirectionReview || directionNeedsReview(pipe, ProcessOpts{Instruction: opts.Instruction}) || pipe.AuditReport == nil {
		add(StageDirectionReview, "Director review / 导演审校", "Independent director review", directionAuditPrompt(pipe))
	}
	maxCalls := 0
	for _, call := range calls {
		maxCalls += call.MaxCalls
	}
	blocks := []PreviewBlock{{ID: "script", Label: "Numbered script", Source: "source_document", Content: pipe.SourceDocument.NumberedText, Bytes: len(pipe.SourceDocument.NumberedText)}}
	if opts.ExistingRoster != nil {
		blocks = append(blocks, PreviewBlock{ID: "roster", Label: "Series roster / 剧角色与场景目录", Source: "existing_roster", Content: string(mustJSON(opts.ExistingRoster))})
	}
	return &ProcessPreview{ContractVersion: "film-run-preview-v3", Kind: "parse_to_blueprint", SourceHash: pipe.SourceHash,
		Blocks: blocks,
		Calls:  calls, Policy: PreviewPolicy{MinCalls: len(calls), MaxCalls: maxCalls, AllowRepair: true, MaxRepairs: 1, NoAutoCommit: true}, LastError: pipe.Workflow.Error, ResumeStage: opts.RerunStage}, nil
}

func WithRunInstruction(ctx context.Context, instruction string) context.Context {
	if strings.TrimSpace(instruction) == "" {
		return ctx
	}
	return context.WithValue(ctx, runInstructionKey{}, strings.TrimSpace(instruction))
}

type runInstructionKey struct{}

func runInstruction(ctx context.Context) string {
	v, _ := ctx.Value(runInstructionKey{}).(string)
	return strings.TrimSpace(v)
}
func appendRunInstruction(ctx context.Context, prompt string) string {
	if instruction := runInstruction(ctx); instruction != "" {
		return prompt + "\n\nAdditional instruction (subordinate to locked facts):\n" + instruction
	}
	return prompt
}
