package scriptparse

// Script normalization entry point for EXISTING scripts.
//
// Two deliberately different modes:
//   - split: prose without scene headings gets a scene index BY REFERENCE. The
//     model returns line ranges and the server slices the original lines, so
//     not one character of canon can drift. This is also how a novel excerpt or
//     a plain-prose short-drama script becomes shootable scenes.
//   - rewrite: an explicit user instruction (polish, reformat, compress) lets
//     the model return new text. Dialogue preservation is measured and reported
//     instead of assumed, and the result is re-preprocessed like any source.

import (
	"context"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

// SceneHint is one model-proposed scene boundary over the numbered source.
type SceneHint struct {
	Heading         string `json:"heading"`
	IntExt          string `json:"int_ext,omitempty"`
	LocationText    string `json:"location_text,omitempty"`
	StoryTime       string `json:"story_time,omitempty"`
	Synopsis        string `json:"synopsis,omitempty"`
	SourceStartLine int    `json:"source_start_line"`
	SourceEndLine   int    `json:"source_end_line"`
}

// ScriptNormalizeResult carries the normalized source and everything a reviewer
// needs to trust it.
type ScriptNormalizeResult struct {
	Mode          string   `json:"mode"` // split|rewrite|none
	ScriptText    string   `json:"script_text"`
	Title         string   `json:"title,omitempty"`
	UsedLLM       bool     `json:"used_llm"`
	Changes       []string `json:"changes,omitempty"`
	OpenQuestions []string `json:"open_questions,omitempty"`
	// DialogueWarnings lists source dialogue that no longer appears verbatim
	// after a rewrite. A rewrite is user-intended, so this is reported, not
	// silently accepted and never silently blocked either.
	DialogueWarnings []string        `json:"dialogue_warnings,omitempty"`
	SceneHints       []SceneHint     `json:"scene_hints,omitempty"`
	Pipeline         *ScriptPipeline `json:"pipeline,omitempty"`
}

const scriptSplitSystem = `你是剧本场次划分助手。输入是带行号的剧本或小说原文。只输出严格 JSON：
{"scenes":[{"heading":"内景 茶室 夜","int_ext":"INT|EXT|I/E","location_text":"茶室","story_time":"夜","synopsis":"本场一句话内容","source_start_line":1,"source_end_line":6}],"open_questions":["需要创作者确认的歧义"]}
规则：
- 按真实转场划分：地点改变、时间跳跃、人物进出导致的场面改变、明显的闪回或插叙。
- 不划分台词内部的停顿，不把一句对白单独切场；拿不准就合并，宁可少分。
- 行号区间必须连续、不重叠、按顺序覆盖第 1 行到最后一行，不能遗漏任何一行。
- 绝不改写、增删或概括原文；你只输出行号与场头信息。
- heading 使用标准场头（内景/外景 + 地点 + 时间）；地点与时间从原文判断，无法判断就留空。`

const scriptRewriteSystem = `你是剧本整理与改写编辑。按用户指令整理或改写这份剧本。只输出严格 JSON：
{"script":"整理后的完整剧本","changes":["本次改动清单，逐条说明"],"open_questions":["需要创作者确认的问题"]}
规则：
- 保留全部剧情事实、人物关系、因果关系、信息揭示顺序与结局，除非用户指令明确要求改动。
- 台词默认逐字保留；只有用户明确要求时才改动台词，并在 changes 里逐条说明。
- 每个场景使用标准场头：内景/外景 + 地点 + 时间（例如「内景 茶室 夜」），场头单独成行。
- 不新增人物、关键道具、事件或设定；缺少的信息写进 open_questions，不要编造。
- script 必须是完整剧本，不是摘要、不是节选。`

// NormalizeScript normalizes an existing script. With an instruction it is a
// rewrite; without one it only guarantees a usable scene index.
func NormalizeScript(ctx context.Context, llm port.LLMProvider, model, scriptText, title, instruction, locale string) (*ScriptNormalizeResult, error) {
	pipe, err := Preprocess(scriptText, title)
	if err != nil {
		return nil, err
	}
	result := &ScriptNormalizeResult{Mode: "none", ScriptText: scriptText, Title: title, Pipeline: pipe}
	needsSplit := len(splitScenes(pipe.SourceDocument.Lines)) == 0
	if strings.TrimSpace(instruction) == "" && !needsSplit {
		return result, nil // already structured; no model call, no spend
	}
	if strings.TrimSpace(instruction) != "" {
		result.Mode = "rewrite"
		data, _, err := invokeJSON(ctx, llm, model, scriptRewriteSystem, appendRunInstruction(ctx, rewritePrompt(pipe, instruction, locale)), "script_rewrite", tokenBudget(32000), func(data map[string]any) error {
			if strings.TrimSpace(asString(data["script"])) == "" {
				return fmt.Errorf("rewrite returned an empty script")
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		result.UsedLLM = true
		result.ScriptText = strings.TrimSpace(asString(data["script"]))
		result.Changes = asStringList(data["changes"])
		result.OpenQuestions = asStringList(data["open_questions"])
		result.DialogueWarnings = dialogueDriftWarnings(scriptText, result.ScriptText)
		rewritten, err := Preprocess(result.ScriptText, title)
		if err != nil {
			return nil, fmt.Errorf("the rewritten script is not parseable: %w", err)
		}
		result.Pipeline = rewritten
		pipe = rewritten
		needsSplit = len(splitScenes(rewritten.SourceDocument.Lines)) == 0
		if !needsSplit {
			return result, nil
		}
	}
	// Prose without scene headings: split by reference, never by rewriting.
	result.Mode = "split"
	if result.Mode == "split" && !result.UsedLLM {
		result.ScriptText = scriptText
	}
	hints, openQuestions, err := splitScriptByReference(ctx, llm, model, pipe, locale)
	if err != nil {
		return nil, err
	}
	result.UsedLLM = true
	result.SceneHints = hints
	result.OpenQuestions = append(result.OpenQuestions, openQuestions...)
	if err := applySceneHints(pipe, hints); err != nil {
		return nil, err
	}
	result.Pipeline = pipe
	return result, nil
}

func rewritePrompt(pipe *ScriptPipeline, instruction, locale string) string {
	return fmt.Sprintf("## 用户指令\n%s\n\n## 带行号的剧本原文\n%s%s", strings.TrimSpace(instruction), pipe.SourceDocument.NumberedText, localeBlock(locale))
}

func splitScriptByReference(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, locale string) ([]SceneHint, []string, error) {
	prompt := fmt.Sprintf("## 带行号的原文（共 %d 行）\n%s%s", len(pipe.SourceDocument.Lines), pipe.SourceDocument.NumberedText, localeBlock(locale))
	data, _, err := invokeJSON(ctx, llm, model, scriptSplitSystem, appendRunInstruction(ctx, prompt), "script_split", tokenBudget(12000), func(data map[string]any) error {
		_, err := validateSceneHints(pipe, sceneHintMaps(data))
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	hints, err := validateSceneHints(pipe, sceneHintMaps(data))
	return hints, asStringList(data["open_questions"]), err
}

func sceneHintMaps(data map[string]any) []SceneHint {
	var hints []SceneHint
	for _, raw := range asMaps(data["scenes"]) {
		hints = append(hints, SceneHint{
			Heading:         asString(raw["heading"]),
			IntExt:          asString(raw["int_ext"]),
			LocationText:    asString(raw["location_text"]),
			StoryTime:       asString(raw["story_time"]),
			Synopsis:        asString(raw["synopsis"]),
			SourceStartLine: asInt(raw["source_start_line"]),
			SourceEndLine:   asInt(raw["source_end_line"]),
		})
	}
	return hints
}

// validateSceneHints enforces complete, ordered, non-overlapping coverage of the
// source. A model that drops a line fails loudly instead of losing story.
func validateSceneHints(pipe *ScriptPipeline, hints []SceneHint) ([]SceneHint, error) {
	if len(hints) == 0 {
		return nil, fmt.Errorf("scene split returned no scenes")
	}
	total := len(pipe.SourceDocument.Lines)
	cursor := 1
	for i := range hints {
		h := &hints[i]
		if h.SourceStartLine != cursor {
			return nil, fmt.Errorf("scene %d must start at line %d (got %d); coverage must be contiguous and complete", i+1, cursor, h.SourceStartLine)
		}
		if h.SourceEndLine < h.SourceStartLine || h.SourceEndLine > total {
			return nil, fmt.Errorf("scene %d has an invalid line range %d-%d (document has %d lines)", i+1, h.SourceStartLine, h.SourceEndLine, total)
		}
		if strings.TrimSpace(h.Heading) == "" {
			h.Heading = fmt.Sprintf("第%d场", i+1)
		}
		h.IntExt = normalizeIntExt(h.IntExt)
		cursor = h.SourceEndLine + 1
	}
	if cursor != total+1 {
		return nil, fmt.Errorf("scene split stops at line %d but the document has %d lines; every line must be covered", cursor-1, total)
	}
	return hints, nil
}

// applySceneHints rebuilds the scene index from validated line ranges while the
// source document stays byte-identical.
func applySceneHints(pipe *ScriptPipeline, hints []SceneHint) error {
	if pipe == nil || pipe.SourceDocument == nil {
		return fmt.Errorf("pipeline source document required")
	}
	lines := pipe.SourceDocument.Lines
	index := make([]SceneIndexEntry, 0, len(hints))
	artifacts := map[string]*SceneArtifact{}
	for i, hint := range hints {
		sceneID := fmt.Sprintf("S%03d", i+1)
		body := strings.TrimSpace(strings.Join(lines[hint.SourceStartLine-1:hint.SourceEndLine], "\n"))
		index = append(index, SceneIndexEntry{
			SceneID: sceneID, Heading: hint.Heading, IntExt: hint.IntExt,
			LocationText: hint.LocationText, StoryTime: hint.StoryTime, Synopsis: hint.Synopsis,
			SourceStartLine: hint.SourceStartLine, SourceEndLine: hint.SourceEndLine,
			SourceHash: hashText(body), Text: body,
		})
		artifacts[sceneID] = &SceneArtifact{SceneID: sceneID, ReviewStatus: ReviewPending}
	}
	pipe.SceneIndex = index
	pipe.SceneArtifacts = artifacts
	return nil
}

// dialogueDriftWarnings reports source quoted speech that a rewrite dropped or
// reworded. It measures; it never invents a verdict.
func dialogueDriftWarnings(before, after string) []string {
	var warnings []string
	for _, line := range strings.Split(before, "\n") {
		for _, quote := range quotedSegments(line) {
			quote = strings.TrimSpace(quote)
			if len([]rune(quote)) < 2 {
				continue
			}
			if !strings.Contains(after, quote) {
				warnings = append(warnings, "原文台词未逐字保留："+quote)
			}
		}
	}
	return warnings
} // asStringList reads a JSON string array tolerantly.
func asStringList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s := strings.TrimSpace(asString(item)); s != "" {
			out = append(out, s)
		}
	}
	return out
}
