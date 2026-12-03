package noveladapt

import (
	"context"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

const candidateSystem = `你是短剧编剧。依据分集大纲、原著圣经摘要与相关原文，写出该集结构化剧本。只输出严格 JSON：
{
 "scenes": [{
   "order": 1,
   "heading": "内景 地点 时间",
   "location_text": "地点",
   "time_of_day": "夜",
   "characters": ["出场人物"],
   "synopsis": "场景梗概",
   "dialogue": [{"speaker":"人物","line":"台词","performance":"表演提示"}],
   "actions": [{"text":"可视化动作描述","characters":["人物"]}],
   "evidence": ["支撑该场景的原著逐字引用"],
   "source_event_ids": ["nev_..."]
 }]
}
规则：heading 必须以 内景/外景 开头；动作必须可视化、可拍摄；台词口语化且符合人物口吻；不得引入大纲外的关键新事实；场景数不超过 scene_budget；每场至少一段动作；结尾场景要落实大纲钩子。`

// CandidateResult reports one generated candidate version.
type CandidateResult struct {
	CandidateID  string          `json:"candidate_id"`
	CandidateRef artifacts.Ref   `json:"candidate_ref"`
	SceneRefs    []artifacts.Ref `json:"scene_refs"`
	ScriptMD     string          `json:"script_md"`
	PreprocessOK bool            `json:"preprocess_ok"`
}

// GenerateCandidate runs 0C for one outline episode. The plan must carry a
// human outline acceptance for its exact active version. Only text LLM cost is
// incurred here — never media calls.
func (s *Service) GenerateCandidate(ctx context.Context, seriesID, planID string, episodeNumber int, model, route string) (*CandidateResult, error) {
	planAgg, err := s.V4.GetAggregate(port.AggAdaptationPlan, planID)
	if err != nil || planAgg == nil {
		return nil, fmt.Errorf("plan %s not found", planID)
	}
	if planAgg.Status != "approved" {
		return nil, fmt.Errorf("outline plan must be human-approved before candidate generation (status=%s)", planAgg.Status)
	}
	approvals, err := s.V4.ListApprovals(port.AggAdaptationPlan, planID)
	if err != nil {
		return nil, err
	}
	accepted := false
	for _, a := range approvals {
		if a.Kind == port.ApprovalOutlineAcceptance && a.Decision == "approved" && a.Version == planAgg.ActiveVersion && a.Hash == planAgg.ActiveHash {
			accepted = true
		}
	}
	if !accepted {
		return nil, fmt.Errorf("no outline acceptance bound to plan version %s", planAgg.ActiveVersion)
	}
	planRefMap, _ := planAgg.State["plan_ref"].(map[string]any)
	planRef, err := refFromMap(planRefMap)
	if err != nil {
		return nil, fmt.Errorf("plan aggregate missing plan_ref")
	}
	planBody, err := s.loadBody(planRef)
	if err != nil {
		return nil, err
	}
	var outlineRef artifacts.Ref
	var outlineBody map[string]any
	for _, om := range asMaps(planBody["outline_refs"]) {
		r, err := refFromMap(om)
		if err != nil {
			return nil, err
		}
		body, err := s.loadBody(r)
		if err != nil {
			return nil, err
		}
		if asInt(body["episode_number"]) == episodeNumber {
			outlineRef, outlineBody = r, body
			break
		}
	}
	if outlineBody == nil {
		return nil, fmt.Errorf("outline episode %d not found in plan", episodeNumber)
	}
	bibleRefMap, _ := planBody["bible_ref"].(map[string]any)
	bibleRef, err := refFromMap(bibleRefMap)
	if err != nil {
		return nil, err
	}
	bibleBody, err := s.loadBody(bibleRef)
	if err != nil {
		return nil, err
	}
	// Relevant source excerpts: chapters backing the allocated events.
	var excerpts []string
	var sourceRefs []artifacts.Ref
	seenChapter := map[string]bool{}
	for _, alloc := range asMaps(outlineBody["event_allocations"]) {
		evID := asString(alloc["event_id"])
		for _, em := range asMaps(bibleBody["event_refs"]) {
			r, err := refFromMap(em)
			if err != nil || r.ArtifactID != evID {
				continue
			}
			evBody, err := s.loadBody(r)
			if err != nil {
				return nil, err
			}
			chRefMap, _ := evBody["chapter_ref"].(map[string]any)
			chRef, err := refFromMap(chRefMap)
			if err != nil || seenChapter[chRef.ArtifactID] {
				continue
			}
			seenChapter[chRef.ArtifactID] = true
			sourceID := asString(bibleBody["source_ref"].(map[string]any)["artifact_id"])
			text, err := s.Files.ReadSeriesFile(fmt.Sprintf("series/%s/adaptations/source/%s/chapters/%s/source.txt", seriesID, sourceID, chRef.ArtifactID))
			if err != nil {
				return nil, err
			}
			excerpts = append(excerpts, string(text))
			sourceRefs = append(sourceRefs, chRef)
		}
	}
	run, err := s.Runs.StartRun(seriesID, "novel.candidate", map[string]any{
		"outline_ref": refMap(outlineRef), "episode_number": episodeNumber, "model": model, "route": route,
	})
	if err != nil {
		return nil, err
	}
	outlineRaw, _ := jsonMarshal(outlineBody)
	user := fmt.Sprintf("## 分集大纲\n%s\n\n## 原著人物摘要\n%s\n\n## 相关原文\n%s",
		string(outlineRaw), mustJSON(bibleBody["characters"]), strings.Join(excerpts, "\n\n---\n\n"))
	parsed, producer, err := s.llmCall(ctx, seriesID, run.RunID, fmt.Sprintf("candidate_ep%02d", episodeNumber), model, candidateSystem, user, 16000)
	if err != nil {
		return nil, err
	}
	scenes := asMaps(parsed["scenes"])
	if len(scenes) == 0 {
		return nil, fmt.Errorf("candidate produced no scenes")
	}
	if budget := asInt(outlineBody["scene_budget"]); budget > 0 && len(scenes) > budget {
		return nil, fmt.Errorf("candidate has %d scenes, exceeding scene_budget %d", len(scenes), budget)
	}
	candID := fmt.Sprintf("%s_ep%02d_cand", planID, episodeNumber)
	if route != "" && route != "default" {
		candID = fmt.Sprintf("%s_ep%02d_%s", planID, episodeNumber, route)
	}
	candVersion, err := s.nextVersion(seriesID, "novel.candidate", candID)
	if err != nil {
		return nil, err
	}
	// Scene files first; candidate references them.
	var sceneRefs []artifacts.Ref
	var rendered []map[string]any
	for si, sc := range scenes {
		order := orInt(asInt(sc["order"]), si+1)
		scID := fmt.Sprintf("%s_%s_s%02d", candID, candVersion, order)
		scVersion, err := s.nextVersion(seriesID, "novel.scene", scID)
		if err != nil {
			return nil, err
		}
		dialogue := normalizeOccurrences(asMaps(sc["dialogue"]), "line")
		actions := normalizeOccurrences(asMaps(sc["actions"]), "text")
		if len(actions) == 0 {
			return nil, fmt.Errorf("scene %d has no visual action", order)
		}
		heading := asString(sc["heading"])
		if !strings.HasPrefix(heading, "内景") && !strings.HasPrefix(heading, "外景") {
			heading = "内景 " + orDefault(asString(sc["location_text"]), "未知地点") + " " + orDefault(asString(sc["time_of_day"]), "日")
		}
		body := map[string]any{
			"order": order, "heading": heading,
			"location_text": asString(sc["location_text"]), "time_of_day": asString(sc["time_of_day"]),
			"characters": sc["characters"], "synopsis": asString(sc["synopsis"]),
			"dialogue": dialogue, "actions": actions,
			"evidence_refs": sc["evidence"], "source_event_refs": eventRefMapsFor(bibleBody, asStrings(sc["source_event_ids"])),
		}
		e, err := artifacts.NewEnvelope("novel.scene", scID, scVersion, body, nil, []artifacts.Ref{outlineRef}, producer)
		if err != nil {
			return nil, err
		}
		ref, err := s.publishArtifact(seriesID, e)
		if err != nil {
			return nil, err
		}
		sceneRefs = append(sceneRefs, ref)
		rendered = append(rendered, map[string]any{"heading": heading, "dialogue": dialogue, "actions": actions, "synopsis": asString(sc["synopsis"])})
		// Per-scene markdown render (deterministic, immutable).
		md := renderSceneMD(body)
		if _, err := s.Files.WriteSeriesFile(seriesID,
			fmt.Sprintf("adaptations/%s/scenes/%s/%s/scene.md", planID, candID, scID), []byte(md)); err != nil {
			return nil, err
		}
	}
	scriptMD := RenderScriptMD(asString(outlineBody["title"]), rendered)
	// Candidates must pass the real production Preprocess.
	if _, err := scriptparse.Preprocess(scriptMD, asString(outlineBody["title"])); err != nil {
		return nil, fmt.Errorf("candidate failed production preprocess: %w", err)
	}
	sceneRefMaps := make([]any, 0, len(sceneRefs))
	var edges []port.V4LineageEdge
	for _, r := range sceneRefs {
		sceneRefMaps = append(sceneRefMaps, refMap(r))
		edges = append(edges, port.V4LineageEdge{
			SeriesID: seriesID, FromKind: outlineRef.Kind, FromID: outlineRef.ArtifactID, FromVer: outlineRef.Version, FromHash: outlineRef.Hash,
			ToKind: r.Kind, ToID: r.ArtifactID, ToVer: r.Version, ToHash: r.Hash, Relation: "adapted_scene",
		})
	}
	candBody := map[string]any{
		"outline_ref": refMap(outlineRef), "route": orDefault(route, "default"),
		"scene_refs": sceneRefMaps, "script_hash": hashText(scriptMD),
		"coverage":      map[string]any{"scenes": len(scenes), "allocations": len(asMaps(outlineBody["event_allocations"]))},
		"open_blockers": []any{}, "base_revision": 0,
	}
	ce, err := artifacts.NewEnvelope("novel.candidate", candID, candVersion, candBody, nil, append([]artifacts.Ref{outlineRef}, sourceRefs...), producer)
	if err != nil {
		return nil, err
	}
	candRef, err := s.publishArtifact(seriesID, ce)
	if err != nil {
		return nil, err
	}
	if _, err := s.Files.WriteSeriesFile(seriesID,
		fmt.Sprintf("adaptations/%s/candidates/%s/%s/script.md", planID, candID, candVersion), []byte(scriptMD)); err != nil {
		return nil, err
	}
	if err := s.V4.AppendLineage(edges); err != nil {
		return nil, err
	}
	if existing, _ := s.V4.GetAggregate(port.AggScriptCandidate, candID); existing != nil {
		if _, err := s.V4.UpdateAggregate(port.AggScriptCandidate, candID, existing.Revision, "draft",
			map[string]any{"candidate_ref": refMap(candRef), "plan_id": planID, "episode_number": episodeNumber}, candRef.Version, candRef.Hash); err != nil {
			return nil, err
		}
	} else if _, err := s.V4.CreateAggregate(port.V4Aggregate{
		Kind: port.AggScriptCandidate, ID: candID, SeriesID: seriesID, Status: "draft",
		ActiveVersion: candRef.Version, ActiveHash: candRef.Hash,
		State: map[string]any{"candidate_ref": refMap(candRef), "plan_id": planID, "episode_number": episodeNumber},
	}); err != nil {
		return nil, err
	}
	if err := s.Runs.FinishRun(seriesID, run.RunID, map[string]any{"candidate_ref": refMap(candRef)}, nil); err != nil {
		return nil, err
	}
	return &CandidateResult{CandidateID: candID, CandidateRef: candRef, SceneRefs: sceneRefs, ScriptMD: scriptMD, PreprocessOK: true}, nil
}

func eventRefMapsFor(bibleBody map[string]any, ids []string) []any {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []any
	for _, em := range asMaps(bibleBody["event_refs"]) {
		if want[asString(em["artifact_id"])] {
			out = append(out, em)
		}
	}
	return out
}

func normalizeOccurrences(items []map[string]any, textField string) []any {
	var out []any
	for i, m := range items {
		text := asString(m[textField])
		if text == "" {
			continue
		}
		entry := map[string]any{"occurrence_id": fmt.Sprintf("occ_%03d", i+1), "text": text}
		if sp := asString(m["speaker"]); sp != "" {
			entry["speaker"] = sp
		}
		if perf := asString(m["performance"]); perf != "" {
			entry["performance"] = perf
		}
		if chars := m["characters"]; chars != nil {
			entry["characters"] = chars
		}
		out = append(out, entry)
	}
	return out
}

func renderSceneMD(body map[string]any) string {
	var b strings.Builder
	b.WriteString(asString(body["heading"]))
	b.WriteString("\n")
	if syn := asString(body["synopsis"]); syn != "" {
		b.WriteString(syn + "\n")
	}
	for _, a := range asMaps(body["actions"]) {
		b.WriteString(asString(a["text"]) + "\n")
	}
	for _, d := range asMaps(body["dialogue"]) {
		speaker := asString(d["speaker"])
		if speaker != "" {
			b.WriteString(speaker + "：" + asString(d["text"]) + "\n")
		} else {
			b.WriteString(asString(d["text"]) + "\n")
		}
	}
	return b.String()
}

// RenderScriptMD is the single deterministic structured→Markdown renderer.
// Markdown is always derived from structured scenes, never authored directly.
func RenderScriptMD(title string, scenes []map[string]any) string {
	var b strings.Builder
	if title != "" {
		b.WriteString("# " + title + "\n\n")
	}
	for _, sc := range scenes {
		b.WriteString(renderSceneMD(sc))
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String()) + "\n"
}
