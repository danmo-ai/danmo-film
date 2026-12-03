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
	StopAt             string
	UntilShots         bool
	TargetDurationSec  float64
	SegmentDurationSec float64
	MaxClipSec         float64
	OnlySceneIDs       []string
	OnlyShotIDs        []string
	RerunStage         string
	Instruction        string
}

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
		id := stage
		if len(opts.OnlySceneIDs) == 1 && (stage == StageStoryScenes || stage == StageDirectionScenes) {
			id += "_" + opts.OnlySceneIDs[0]
		}
		calls = append(calls, PreviewCall{ID: id, Stage: stage, Label: label, System: system, User: appendRunInstruction(ctx, user), MaxCalls: 2})
	}
	direction := opts.UntilShots || opts.StopAt == StageGate2 || opts.RerunStage == StageDirectionScenes || opts.RerunStage == StageDirectionReview
	kind := "parse_to_facts"
	if direction {
		kind = "parse_to_shots"
	}
	if !direction && ((pipe.StoryMap == nil && opts.RerunStage != StageStoryScenes && opts.RerunStage != StageStoryReview) || opts.RerunStage == StageStoryGlobal || opts.StopAt == StageGate1) {
		add(StageStoryGlobal, "Global skeleton / 全局骨架", GlobalSkeletonSystem, storyMapPrompt(pipe, opts.ExistingRoster))
	}
	if direction {
		if opts.RerunStage != StageDirectionReview {
			for _, sc := range selectPipelineScenes(pipe, opts.OnlySceneIDs) {
				if opts.RerunStage != "" || len(pipe.ShotList) == 0 {
					add(StageDirectionScenes, "Scene direction / 场景导演 · "+sc.SceneID, SceneDirectionSystem, sceneDirectionPrompt(pipe, sc, ProcessOpts{TargetDurationSec: opts.TargetDurationSec, SegmentDurationSec: opts.SegmentDurationSec, MaxClipSec: opts.MaxClipSec}))
				}
			}
		}
		if directionNeedsReview(pipe, ProcessOpts{Instruction: opts.Instruction}) {
			add(StageDirectionReview, "Risk-triggered director review / 按需导演审校", "Independent director review", directionAuditPrompt(pipe))
		}
	} else {
		if opts.RerunStage != StageStoryGlobal && opts.RerunStage != StageStoryReview {
			for _, sc := range selectPipelineScenes(pipe, opts.OnlySceneIDs) {
				art := pipe.SceneArtifacts[sc.SceneID]
				if art == nil || art.Breakdown == nil || art.Analysis == nil || opts.RerunStage == StageStoryScenes || opts.StopAt == StageGate1 {
					add(StageStoryScenes, "Scene skeleton / 场景骨架 · "+sc.SceneID, SceneSkeletonSystem, sceneSkeletonPrompt(pipe, sc))
				}
			}
		}
		if opts.RerunStage != StageStoryGlobal && opts.RerunStage != StageStoryScenes {
			add(StageStoryReview, "Independent story review / 独立故事审校", "Independent whole-story editor", storyAuditPrompt(pipe))
		}
	}
	maxCalls := 0
	for _, call := range calls {
		maxCalls += call.MaxCalls
	}
	blocks := []PreviewBlock{{ID: "script", Label: "Numbered script", Source: "source_document", Content: pipe.SourceDocument.NumberedText, Bytes: len(pipe.SourceDocument.NumberedText)}}
	if opts.ExistingRoster != nil {
		blocks = append(blocks, PreviewBlock{ID: "roster", Label: "Project roster / 项目目录", Source: "existing_roster", Content: string(mustJSON(opts.ExistingRoster))})
	}
	return &ProcessPreview{ContractVersion: "film-run-preview-v3", Kind: kind, SourceHash: pipe.SourceHash,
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
