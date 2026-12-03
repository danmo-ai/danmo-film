package noveladapt

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

var jsonMarshalIndent = func(v any) ([]byte, error) { return json.MarshalIndent(v, "", "  ") }

func preprocessCheck(scriptMD, title string) (*scriptparse.ScriptPipeline, error) {
	return scriptparse.Preprocess(scriptMD, title)
}

const auditSystem = `你是短剧审校。检查候选剧本是否忠实落实大纲且可拍摄。只输出严格 JSON：
{"findings":[{"finding_id":"F001","severity":"blocker|warning","category":"分类","scene_order":1,"detail":"问题","repair_instruction":"字段级修复指令"}]}
检查项：字段完整、时长与场景预算、大纲准入、动作可视化、人物口吻、核心冲突、结尾钩子、制作成本。没有问题输出空数组。`

const crossAuditSystem = `你是跨集连续性审校。检查多集候选之间的人物状态、时间线、伏笔回收、重复解释与场景复用。只输出严格 JSON：
{"findings":[{"finding_id":"X001","severity":"blocker|warning","category":"分类","episodes":[1,2],"detail":"问题","repair_instruction":"修复指令"}]}`

const repairSystem = `你是剧本修复器。基于审校 findings 修复候选剧本，只修改被指出的问题，保留其余内容。输出与输入相同的严格 JSON 结构：
{"scenes":[{"order":1,"heading":"内景 地点 时间","location_text":"地点","time_of_day":"夜","characters":["人物"],"synopsis":"梗概","dialogue":[{"speaker":"人物","line":"台词","performance":"提示"}],"actions":[{"text":"动作","characters":["人物"]}],"evidence":["原文引用"],"source_event_ids":["nev_..."]}]}`

// AuditResult reports findings for one audit run.
type AuditResult struct {
	RunID    string           `json:"run_id"`
	Findings []map[string]any `json:"findings"`
	Blockers int              `json:"blockers"`
}

// AuditCandidate runs the single-episode audit (LLM + deterministic checks).
func (s *Service) AuditCandidate(ctx context.Context, seriesID, candidateID, model string) (*AuditResult, error) {
	agg, body, ref, err := s.candidateBody(candidateID)
	if err != nil {
		return nil, err
	}
	_ = agg
	outlineRefMap, _ := body["outline_ref"].(map[string]any)
	outlineRef, err := refFromMap(outlineRefMap)
	if err != nil {
		return nil, err
	}
	outlineBody, err := s.loadBody(outlineRef)
	if err != nil {
		return nil, err
	}
	scenes, err := s.candidateScenes(body)
	if err != nil {
		return nil, err
	}
	run, err := s.Runs.StartRun(seriesID, "novel.audit", map[string]any{"candidate_ref": refMap(ref), "model": model})
	if err != nil {
		return nil, err
	}
	var findings []map[string]any
	// Deterministic checks first.
	if len(scenes) == 0 {
		findings = append(findings, blocker("AUDIT_EMPTY", "no_scenes", "候选没有场景"))
	}
	last := scenes[len(scenes)-1]
	hook := asString(outlineBody["hook"])
	if hook != "" {
		lastText := mustJSON(last["dialogue"]) + mustJSON(last["actions"])
		// Weak heuristic: hook keywords should appear in the final scene.
		matched := false
		for _, kw := range strings.FieldsFunc(hook, func(r rune) bool { return r == '，' || r == '。' || r == ' ' || r == '、' }) {
			if len([]rune(kw)) >= 2 && strings.Contains(lastText, kw) {
				matched = true
				break
			}
		}
		if !matched {
			findings = append(findings, map[string]any{
				"finding_id": "AUDIT_HOOK", "severity": "warning", "category": "hook_not_landed",
				"detail": "结尾场景未明显落实大纲钩子：" + hook, "repair_instruction": "在最后一场落实钩子",
			})
		}
	}
	for _, sc := range scenes {
		if len(asMaps(sc["actions"])) == 0 {
			findings = append(findings, blocker(fmt.Sprintf("AUDIT_ACTION_%v", sc["order"]), "no_visual_action", "场景缺少可视化动作"))
		}
	}
	user := fmt.Sprintf("## 大纲\n%s\n\n## 候选场景\n%s", mustJSON(outlineBody), mustJSON(scenes))
	parsed, _, err := s.llmCall(ctx, seriesID, run.RunID, "audit", model, auditSystem, user, 8000)
	if err != nil {
		return nil, err
	}
	findings = append(findings, asMaps(parsed["findings"])...)
	blockers := countBlockers(findings)
	if err := s.Runs.FinishRun(seriesID, run.RunID, map[string]any{"candidate_ref": refMap(ref)}, findings); err != nil {
		return nil, err
	}
	// Persist findings as an immutable review document.
	reviewRaw, _ := jsonMarshalIndent(map[string]any{"candidate_ref": refMap(ref), "findings": findings, "blockers": blockers})
	if _, err := s.Files.WriteSeriesFile(seriesID,
		fmt.Sprintf("adaptations/reviews/%s/%s/findings.json", candidateID, run.RunID), reviewRaw); err != nil {
		return nil, err
	}
	status := "reviewed"
	if blockers > 0 {
		status = "needs_revision"
	}
	if _, err := s.V4.UpdateAggregate(port.AggScriptCandidate, candidateID, agg.Revision, status,
		map[string]any{"candidate_ref": agg.State["candidate_ref"], "plan_id": agg.State["plan_id"], "episode_number": agg.State["episode_number"],
			"audit_run_id": run.RunID, "blockers": blockers}, "", ""); err != nil {
		return nil, err
	}
	return &AuditResult{RunID: run.RunID, Findings: findings, Blockers: blockers}, nil
}

// AuditCrossEpisode checks continuity across the plan's current candidates.
func (s *Service) AuditCrossEpisode(ctx context.Context, seriesID, planID, model string) (*AuditResult, error) {
	candidates, err := s.V4.ListAggregates(port.AggScriptCandidate, seriesID, "", 500)
	if err != nil {
		return nil, err
	}
	var summaries []map[string]any
	for _, c := range candidates {
		if asString(c.State["plan_id"]) != planID {
			continue
		}
		refMapV, _ := c.State["candidate_ref"].(map[string]any)
		ref, err := refFromMap(refMapV)
		if err != nil {
			continue
		}
		body, err := s.loadBody(ref)
		if err != nil {
			return nil, err
		}
		scenes, err := s.candidateScenes(body)
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, map[string]any{
			"episode_number": c.State["episode_number"], "candidate_id": c.ID,
			"scenes": scenes,
		})
	}
	if len(summaries) < 2 {
		return nil, fmt.Errorf("cross-episode audit needs at least 2 candidates")
	}
	run, err := s.Runs.StartRun(seriesID, "novel.cross_audit", map[string]any{"plan_id": planID, "model": model})
	if err != nil {
		return nil, err
	}
	parsed, _, err := s.llmCall(ctx, seriesID, run.RunID, "cross_audit", model, crossAuditSystem, mustJSON(summaries), 10000)
	if err != nil {
		return nil, err
	}
	findings := asMaps(parsed["findings"])
	blockers := countBlockers(findings)
	reviewRaw, _ := jsonMarshalIndent(map[string]any{"plan_id": planID, "findings": findings})
	if _, err := s.Files.WriteSeriesFile(seriesID,
		fmt.Sprintf("adaptations/%s/cross-reviews/%s/review.json", planID, run.RunID), reviewRaw); err != nil {
		return nil, err
	}
	if err := s.Runs.FinishRun(seriesID, run.RunID, map[string]any{"plan_id": planID}, findings); err != nil {
		return nil, err
	}
	return &AuditResult{RunID: run.RunID, Findings: findings, Blockers: blockers}, nil
}

// RepairCandidate creates a new candidate version from audit findings.
// baseRevision + auditRunID bind the repair to an exact reviewed state; stale
// or tampered bases fail loud.
func (s *Service) RepairCandidate(ctx context.Context, seriesID, candidateID, model string, baseRevision int, auditRunID string, findingIDs []string, userNote string) (*CandidateResult, error) {
	agg, body, ref, err := s.candidateBody(candidateID)
	if err != nil {
		return nil, err
	}
	if agg.Revision != baseRevision {
		return nil, fmt.Errorf("candidate %s revision conflict: server has %d, client sent %d", candidateID, agg.Revision, baseRevision)
	}
	if asString(agg.State["audit_run_id"]) != auditRunID {
		return nil, fmt.Errorf("repair must reference the current audit run %q", asString(agg.State["audit_run_id"]))
	}
	rawFindings, err := s.Files.ReadSeriesFile(fmt.Sprintf("series/%s/adaptations/reviews/%s/%s/findings.json", seriesID, candidateID, auditRunID))
	if err != nil {
		return nil, fmt.Errorf("audit findings not found: %w", err)
	}
	var reviewDoc map[string]any
	if err := jsonUnmarshal(rawFindings, &reviewDoc); err != nil {
		return nil, err
	}
	var selected []map[string]any
	want := map[string]bool{}
	for _, id := range findingIDs {
		want[id] = true
	}
	for _, f := range asMaps(reviewDoc["findings"]) {
		if len(want) == 0 || want[asString(f["finding_id"])] {
			selected = append(selected, f)
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("no matching findings to repair")
	}
	scenes, err := s.candidateScenes(body)
	if err != nil {
		return nil, err
	}
	outlineRefMap, _ := body["outline_ref"].(map[string]any)
	outlineRef, err := refFromMap(outlineRefMap)
	if err != nil {
		return nil, err
	}
	outlineBody, err := s.loadBody(outlineRef)
	if err != nil {
		return nil, err
	}
	run, err := s.Runs.StartRun(seriesID, "novel.repair", map[string]any{
		"candidate_ref": refMap(ref), "base_revision": baseRevision, "audit_run_id": auditRunID, "model": model,
	})
	if err != nil {
		return nil, err
	}
	user := fmt.Sprintf("## 大纲\n%s\n\n## 当前候选场景\n%s\n\n## 待修复 findings\n%s\n\n## 用户补充\n%s",
		mustJSON(outlineBody), mustJSON(scenes), mustJSON(selected), userNote)
	parsed, producer, err := s.llmCall(ctx, seriesID, run.RunID, "repair", model, repairSystem, user, 16000)
	if err != nil {
		return nil, err
	}
	newScenes := asMaps(parsed["scenes"])
	if len(newScenes) == 0 {
		return nil, fmt.Errorf("repair produced no scenes")
	}
	candVersion, err := s.nextVersion(seriesID, "novel.candidate", candidateID)
	if err != nil {
		return nil, err
	}
	var sceneRefs []artifacts.Ref
	var rendered []map[string]any
	for si, sc := range newScenes {
		order := orInt(asInt(sc["order"]), si+1)
		scID := fmt.Sprintf("%s_%s_s%02d", candidateID, candVersion, order)
		scVersion, err := s.nextVersion(seriesID, "novel.scene", scID)
		if err != nil {
			return nil, err
		}
		dialogue := normalizeOccurrences(asMaps(sc["dialogue"]), "line")
		actions := normalizeOccurrences(asMaps(sc["actions"]), "text")
		heading := asString(sc["heading"])
		if !strings.HasPrefix(heading, "内景") && !strings.HasPrefix(heading, "外景") {
			heading = "内景 " + orDefault(asString(sc["location_text"]), "未知地点") + " " + orDefault(asString(sc["time_of_day"]), "日")
		}
		scBody := map[string]any{
			"order": order, "heading": heading,
			"location_text": asString(sc["location_text"]), "time_of_day": asString(sc["time_of_day"]),
			"characters": sc["characters"], "synopsis": asString(sc["synopsis"]),
			"dialogue": dialogue, "actions": actions, "evidence_refs": sc["evidence"],
		}
		e, err := artifacts.NewEnvelope("novel.scene", scID, scVersion, scBody, nil, []artifacts.Ref{ref}, producer)
		if err != nil {
			return nil, err
		}
		sRef, err := s.publishArtifact(seriesID, e)
		if err != nil {
			return nil, err
		}
		sceneRefs = append(sceneRefs, sRef)
		rendered = append(rendered, map[string]any{"heading": heading, "dialogue": dialogue, "actions": actions, "synopsis": asString(sc["synopsis"])})
	}
	scriptMD := RenderScriptMD(asString(outlineBody["title"]), rendered)
	if _, err := preprocessCheck(scriptMD, asString(outlineBody["title"])); err != nil {
		return nil, fmt.Errorf("repaired candidate failed preprocess: %w", err)
	}
	sceneRefMaps := make([]any, 0, len(sceneRefs))
	for _, r := range sceneRefs {
		sceneRefMaps = append(sceneRefMaps, refMap(r))
	}
	newBody := map[string]any{
		"outline_ref": refMap(outlineRef), "route": asString(body["route"]),
		"scene_refs": sceneRefMaps, "script_hash": hashText(scriptMD),
		"coverage": body["coverage"], "open_blockers": []any{},
		"base_revision": baseRevision, "audit_run_ref": auditRunID,
	}
	ce, err := artifacts.NewEnvelope("novel.candidate", candidateID, candVersion, newBody, []artifacts.Ref{ref}, nil, producer)
	if err != nil {
		return nil, err
	}
	candRef, err := s.publishArtifact(seriesID, ce)
	if err != nil {
		return nil, err
	}
	if _, err := s.Files.WriteSeriesFile(seriesID,
		fmt.Sprintf("adaptations/%s/candidates/%s/%s/script.md", asString(agg.State["plan_id"]), candidateID, candVersion), []byte(scriptMD)); err != nil {
		return nil, err
	}
	if _, err := s.V4.UpdateAggregate(port.AggScriptCandidate, candidateID, agg.Revision, "draft",
		map[string]any{"candidate_ref": refMap(candRef), "plan_id": agg.State["plan_id"], "episode_number": agg.State["episode_number"], "blockers": 0},
		candRef.Version, candRef.Hash); err != nil {
		return nil, err
	}
	if err := s.Runs.FinishRun(seriesID, run.RunID, map[string]any{"candidate_ref": refMap(candRef)}, nil); err != nil {
		return nil, err
	}
	return &CandidateResult{CandidateID: candidateID, CandidateRef: candRef, SceneRefs: sceneRefs, ScriptMD: scriptMD, PreprocessOK: true}, nil
}

func (s *Service) candidateBody(candidateID string) (*port.V4Aggregate, map[string]any, artifacts.Ref, error) {
	agg, err := s.V4.GetAggregate(port.AggScriptCandidate, candidateID)
	if err != nil || agg == nil {
		return nil, nil, artifacts.Ref{}, fmt.Errorf("candidate %s not found", candidateID)
	}
	refMapV, _ := agg.State["candidate_ref"].(map[string]any)
	ref, err := refFromMap(refMapV)
	if err != nil {
		return nil, nil, artifacts.Ref{}, fmt.Errorf("candidate missing candidate_ref")
	}
	body, err := s.loadBody(ref)
	if err != nil {
		return nil, nil, artifacts.Ref{}, err
	}
	return agg, body, ref, nil
}

func (s *Service) candidateScenes(body map[string]any) ([]map[string]any, error) {
	var out []map[string]any
	for _, sm := range asMaps(body["scene_refs"]) {
		ref, err := refFromMap(sm)
		if err != nil {
			return nil, err
		}
		sc, err := s.loadBody(ref)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, nil
}

func blocker(id, category, detail string) map[string]any {
	return map[string]any{"finding_id": id, "severity": "blocker", "category": category, "detail": detail}
}

func countBlockers(findings []map[string]any) int {
	n := 0
	for _, f := range findings {
		if f["severity"] == "blocker" {
			n++
		}
	}
	return n
}
