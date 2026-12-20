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
	"encoding/json"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

// SceneHint is one model-proposed scene boundary over the numbered source.
type SceneHint struct {
	Heading          string `json:"heading"`
	IntExt           string `json:"int_ext,omitempty"`
	LocationText     string `json:"location_text,omitempty"`
	StoryTime        string `json:"story_time,omitempty"`
	Synopsis         string `json:"synopsis,omitempty"`
	SourceStartLine  int    `json:"source_start_line"`
	SourceEndLine    int    `json:"source_end_line"`
	BoundaryEvidence string `json:"boundary_evidence,omitempty"`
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
{"scenes":[{"heading":"内景 茶室 夜","int_ext":"INT|EXT|I/E","location_text":"茶室","story_time":"夜","synopsis":"本场一句话内容","source_start_line":1,"source_end_line":6,"boundary_evidence":""}],"open_questions":["需要创作者确认的歧义"]}
规则：
- 只在真实转场时切分：地点改变、时间跳跃、人物进出导致的场面改变、明确的闪回或插叙。同一地点、同一时间的连续叙事永远保持一场。
- 不从“七天/这七天/几天来”这类概述句推断时间跳跃；不划分台词停顿；拿不准就合并，宁可少分。
- 第 1 场的 boundary_evidence 留空；之后每场必须给出 boundary_evidence：紧邻切点、能证明转场的原文原句（逐字引用），没有证据就不要切。
- 行号区间必须连续、不重叠、按顺序覆盖第 1 行到最后一行，不能遗漏任何一行。
- 绝不改写、增删或概括原文；你只输出行号、场头与证据。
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
	if err != nil {
		return nil, nil, err
	}
	// Heading-less prose is exactly where models over-split. Require an
	// independent editor to re-check every boundary against the source and merge
	// unjustified cuts, before any scene index is adopted.
	if len(hints) > 1 && len(splitScenes(pipe.SourceDocument.Lines)) == 0 {
		hints, err = reviewSceneSplit(ctx, llm, model, pipe, hints, locale)
		if err != nil {
			return nil, nil, err
		}
	}
	return hints, asStringList(data["open_questions"]), err
}

func sceneHintMaps(data map[string]any) []SceneHint {
	var hints []SceneHint
	for _, raw := range asMaps(data["scenes"]) {
		hints = append(hints, SceneHint{
			Heading:          asString(raw["heading"]),
			IntExt:           asString(raw["int_ext"]),
			LocationText:     asString(raw["location_text"]),
			StoryTime:        asString(raw["story_time"]),
			Synopsis:         asString(raw["synopsis"]),
			BoundaryEvidence: asString(raw["boundary_evidence"]),
			SourceStartLine:  asInt(raw["source_start_line"]),
			SourceEndLine:    asInt(raw["source_end_line"]),
		})
	}
	return hints
}

// validateSceneHints enforces complete, ordered, non-overlapping coverage of the
// source. A model that drops a line fails loudly instead of losing story.
func validateSceneHints(pipe *ScriptPipeline, hints []SceneHint) ([]SceneHint, error) {
	if err := validateBoundaryEvidence(pipe, hints); err != nil {
		return nil, err
	}
	return validateSceneCoverage(pipe, hints)
}

func validateSceneCoverage(pipe *ScriptPipeline, hints []SceneHint) ([]SceneHint, error) {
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

// validateBoundaryEvidence is deliberately content-agnostic: no word lists.
// Each new scene must quote an exact source fragment adjacent to its cut; a
// boundary without evidence is not accepted. Semantic adequacy is reviewed by
// the independent editor below, not by heuristics.
func validateBoundaryEvidence(pipe *ScriptPipeline, hints []SceneHint) error {
	if len(hints) < 2 || pipe == nil || pipe.SourceDocument == nil {
		return nil
	}
	for i := 1; i < len(hints); i++ {
		h := hints[i]
		evidence := strings.TrimSpace(h.BoundaryEvidence)
		if evidence == "" {
			return fmt.Errorf("scene %d starts at line %d without boundary_evidence; merge with the previous scene or quote the exact transition sentence", i+1, h.SourceStartLine)
		}
		var contextLines []string
		for ln := max(1, h.SourceStartLine-1); ln <= min(len(pipe.SourceDocument.Lines), h.SourceStartLine+1); ln++ {
			contextLines = append(contextLines, pipe.SourceDocument.Lines[ln-1])
		}
		found := false
		for _, line := range contextLines {
			if strings.Contains(line, evidence) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("scene %d boundary_evidence %q is not verbatim text near line %d; merge the scenes or provide an exact quote", i+1, evidence, h.SourceStartLine)
		}
	}
	return nil
}

const scriptSplitReviewSystem = `你是独立的剧本剪辑审校。输入是带行号原文和一份场次切分提案。
只输出严格 JSON，结构与提案相同（scenes/open_questions；每场含 boundary_evidence）。
规则：
- 审查每个切点是否有真实转场（地点/时间/人物进出/明确闪回）。同一地点、同一时间的连续叙事必须合并。
- 不接受仅凭概述句（如“七天”“这七天”）制造时间跳跃。
- 没有 boundary_evidence 或证据不支持转场的切点：与上一场合并。
- 可以合并，不能新增无依据的切点；不得改写、增删、概括原文。
- 合并后行号必须连续、按顺序覆盖全部原文。
- 无法判断的歧义写进 open_questions。`

func reviewSceneSplit(ctx context.Context, llm port.LLMProvider, model string, pipe *ScriptPipeline, hints []SceneHint, locale string) ([]SceneHint, error) {
	proposal, err := json.Marshal(map[string]any{"scenes": hints})
	if err != nil {
		return nil, err
	}
	prompt := fmt.Sprintf("## 带行号原文（共 %d 行）\n%s\n\n## 待审场次提案\n%s%s", len(pipe.SourceDocument.Lines), pipe.SourceDocument.NumberedText, proposal, localeBlock(locale))
	data, _, err := invokeJSON(ctx, llm, model, scriptSplitReviewSystem, appendRunInstruction(ctx, prompt), "script_split_review", tokenBudget(12000), func(data map[string]any) error {
		_, err := validateSceneHints(pipe, sceneHintMaps(data))
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("scene split independent review: %w", err)
	}
	return validateSceneHints(pipe, sceneHintMaps(data))
}
