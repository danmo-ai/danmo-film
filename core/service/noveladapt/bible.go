package noveladapt

import (
	"context"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

const bibleExtractSystem = `你是小说改编的事实提取器。只依据给定原文提取，不得虚构。
输出严格 JSON：
{
 "events": [{"event":"事件一句话","conflict":"冲突","information_gain":"信息增量","turn":"转折","hook_value":"钩子价值","characters":["人物名"],"location_text":"地点","timeline_position":"时间位置","evidence":"逐字原文引用","adaptation_recommendation":"retain|merge|compress|reorder|bridge|plant|payoff","visual_potential":"high|medium|low","estimated_drama_cost":"high|medium|low"}],
 "facts": [{"fact":"原著事实","evidence":"逐字原文引用"}],
 "characters": [{"name":"名","aliases":["别名"],"role":"角色定位","identity_baseline":"身份基线","visual_identity":"外貌描述","relationships":["关系描述"]}],
 "hooks": [{"hook":"悬念/伏笔","evidence":"引用","payoff_hint":"回收提示"}],
 "ambiguities": [{"question":"歧义问题","options":["可能解释"],"blocking":true}]
}
规则：evidence 必须是原文中逐字出现的句子；原著事实(facts)与改编建议(adaptation_recommendation)分开；不确定的内容进 ambiguities，不要编造。`

// BibleResult reports the extracted bible and its open blockers.
type BibleResult struct {
	BibleID   string           `json:"bible_id"`
	BibleRef  artifacts.Ref    `json:"bible_ref"`
	EventRefs []artifacts.Ref  `json:"event_refs"`
	Findings  []map[string]any `json:"findings"`
	Blockers  int              `json:"blockers"`
}

// ExtractBible runs 0A: batched fact/event extraction over immutable chapters,
// merged into one bible version, then deterministic rule checks. Blockers must
// be resolved by a human before 0B.
func (s *Service) ExtractBible(ctx context.Context, seriesID, sourceID, model string) (*BibleResult, error) {
	agg, err := s.V4.GetAggregate(port.AggNovelSource, sourceID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("novel source %s not found", sourceID)
	}
	sourceRefMap, _ := agg.State["source_ref"].(map[string]any)
	if sourceRefMap == nil {
		return nil, fmt.Errorf("source aggregate missing source_ref")
	}
	sourceRef, err := refFromMap(sourceRefMap)
	if err != nil {
		return nil, fmt.Errorf("invalid source_ref: %w", err)
	}
	sourceBody, err := s.loadBody(sourceRef)
	if err != nil {
		return nil, err
	}
	chapterRefs := asMaps(sourceBody["chapter_refs"])
	if len(chapterRefs) == 0 {
		return nil, fmt.Errorf("source has no chapters")
	}
	run, err := s.Runs.StartRun(seriesID, "novel.bible", map[string]any{"source_ref": refMap(sourceRef), "model": model})
	if err != nil {
		return nil, err
	}
	var eventRefs []artifacts.Ref
	var allFacts, allCharacters, allHooks, allAmbiguities []any
	var findings []map[string]any
	for ci, chMap := range chapterRefs {
		chRef, err := refFromMap(chMap)
		if err != nil {
			return nil, err
		}
		chBody, err := s.loadBody(chRef)
		if err != nil {
			return nil, err
		}
		chText, err := s.Files.ReadSeriesFile(fmt.Sprintf("series/%s/adaptations/source/%s/chapters/%s/source.txt", seriesID, sourceID, chRef.ArtifactID))
		if err != nil {
			return nil, fmt.Errorf("chapter source text missing: %w", err)
		}
		// The chapter text file must still match the immutable chapter hash.
		if hashText(string(chText)) != asString(chBody["text_hash"]) {
			return nil, fmt.Errorf("chapter %s source text hash mismatch: file was tampered", chRef.ArtifactID)
		}
		user := fmt.Sprintf("## 第 %d 章 %s\n\n%s", ci+1, asString(chBody["title"]), string(chText))
		parsed, producer, err := s.llmCall(ctx, seriesID, run.RunID, fmt.Sprintf("bible_ch%02d", ci+1), model, bibleExtractSystem, user, 8000)
		if err != nil {
			return nil, err
		}
		// Deterministic evidence verification: quotes must exist verbatim.
		for ei, ev := range asMaps(parsed["events"]) {
			evidence := asString(ev["evidence"])
			if evidence == "" || !strings.Contains(string(chText), evidence) {
				findings = append(findings, map[string]any{
					"finding_id": fmt.Sprintf("BIBLE_EVIDENCE_%02d_%02d", ci+1, ei+1),
					"severity":   "blocker", "category": "evidence_not_verbatim",
					"chapter": chRef.ArtifactID, "evidence": evidence,
					"repair": "人工核对该事件引用或重跑该章提取",
				})
				continue
			}
			evID := stableID(fmt.Sprintf("nev_%02d_%02d_", ci+1, ei+1), hashText(evidence+asString(ev["event"])))
			version, err := s.nextVersion(seriesID, "novel.event", evID)
			if err != nil {
				return nil, err
			}
			body := map[string]any{
				"chapter_ref": refMap(chRef), "evidence": evidence,
				"event": asString(ev["event"]), "conflict": asString(ev["conflict"]),
				"information_gain": asString(ev["information_gain"]), "turn": asString(ev["turn"]),
				"hook_value": asString(ev["hook_value"]), "character_refs": ev["characters"],
				"location_text": asString(ev["location_text"]), "timeline_position": asString(ev["timeline_position"]),
				"adaptation_recommendation": asString(ev["adaptation_recommendation"]),
				"visual_potential":          asString(ev["visual_potential"]),
				"estimated_drama_cost":      asString(ev["estimated_drama_cost"]),
			}
			if body["event"] == "" {
				findings = append(findings, map[string]any{
					"finding_id": fmt.Sprintf("BIBLE_EVENT_EMPTY_%02d_%02d", ci+1, ei+1),
					"severity":   "blocker", "category": "empty_event",
				})
				continue
			}
			e, err := artifacts.NewEnvelope("novel.event", evID, version, body, nil, []artifacts.Ref{chRef}, producer)
			if err != nil {
				return nil, err
			}
			ref, err := s.publishArtifact(seriesID, e)
			if err != nil {
				return nil, err
			}
			eventRefs = append(eventRefs, ref)
		}
		for _, f := range asMaps(parsed["facts"]) {
			if ev := asString(f["evidence"]); ev != "" && !strings.Contains(string(chText), ev) {
				findings = append(findings, map[string]any{
					"finding_id": fmt.Sprintf("BIBLE_FACT_%02d_%02d", ci+1, len(allFacts)+1),
					"severity":   "warning", "category": "fact_evidence_not_verbatim", "fact": f["fact"],
				})
			}
			allFacts = append(allFacts, f)
		}
		allCharacters = append(allCharacters, parsed["characters"])
		allHooks = append(allHooks, parsed["hooks"])
		for _, amb := range asMaps(parsed["ambiguities"]) {
			allAmbiguities = append(allAmbiguities, amb)
			if blocking, _ := amb["blocking"].(bool); blocking {
				findings = append(findings, map[string]any{
					"finding_id": fmt.Sprintf("BIBLE_AMBIG_%02d", len(allAmbiguities)),
					"severity":   "blocker", "category": "blocking_ambiguity", "question": amb["question"],
					"repair": "人工裁定后更新圣经版本",
				})
			}
		}
	}
	if len(eventRefs) == 0 {
		return nil, fmt.Errorf("bible extraction produced no verifiable events")
	}
	// Merge characters by name (deterministic dedupe).
	mergedCharacters := mergeNamed(allCharacters)
	eventRefMaps := make([]any, 0, len(eventRefs))
	var edges []port.V4LineageEdge
	for _, r := range eventRefs {
		eventRefMaps = append(eventRefMaps, refMap(r))
		edges = append(edges, port.V4LineageEdge{
			SeriesID: seriesID, FromKind: "novel.chapter", FromID: sourceID, FromVer: sourceRef.Version, FromHash: sourceRef.Hash,
			ToKind: r.Kind, ToID: r.ArtifactID, ToVer: r.Version, ToHash: r.Hash, Relation: "extracted_event",
		})
	}
	bibleID := stableID("nbible_", sourceRef.Hash)
	version, err := s.nextVersion(seriesID, "novel.bible", bibleID)
	if err != nil {
		return nil, err
	}
	blockers := 0
	for _, f := range findings {
		if f["severity"] == "blocker" {
			blockers++
		}
	}
	body := map[string]any{
		"source_ref": refMap(sourceRef), "facts": allFacts, "characters": mergedCharacters,
		"hooks": allHooks, "ambiguities": allAmbiguities, "event_refs": eventRefMaps,
		"coverage": map[string]any{"chapters": len(chapterRefs), "events": len(eventRefs), "blockers": blockers},
	}
	e, err := artifacts.NewEnvelope("novel.bible", bibleID, version, body, nil, []artifacts.Ref{sourceRef}, artifacts.Producer{RunID: run.RunID})
	if err != nil {
		return nil, err
	}
	bibleRef, err := s.publishArtifact(seriesID, e)
	if err != nil {
		return nil, err
	}
	if err := s.V4.AppendLineage(edges); err != nil {
		return nil, err
	}
	status := "reviewed"
	if blockers > 0 {
		status = "needs_revision"
	}
	if existing, _ := s.V4.GetAggregate(port.AggSourceBible, bibleID); existing != nil {
		if _, err := s.V4.UpdateAggregate(port.AggSourceBible, bibleID, existing.Revision, status,
			map[string]any{"bible_ref": refMap(bibleRef), "blockers": blockers}, bibleRef.Version, bibleRef.Hash); err != nil {
			return nil, err
		}
	} else if _, err := s.V4.CreateAggregate(port.V4Aggregate{
		Kind: port.AggSourceBible, ID: bibleID, SeriesID: seriesID, Status: status,
		ActiveVersion: bibleRef.Version, ActiveHash: bibleRef.Hash,
		State: map[string]any{"bible_ref": refMap(bibleRef), "blockers": blockers, "source_id": sourceID},
	}); err != nil {
		return nil, err
	}
	if err := s.Runs.FinishRun(seriesID, run.RunID, map[string]any{"bible_ref": refMap(bibleRef)}, findings); err != nil {
		return nil, err
	}
	return &BibleResult{BibleID: bibleID, BibleRef: bibleRef, EventRefs: eventRefs, Findings: findings, Blockers: blockers}, nil
}

func mergeNamed(items []any) []any {
	byName := map[string]map[string]any{}
	var order []string
	for _, group := range items {
		for _, m := range asMaps(group) {
			name := asString(m["name"])
			if name == "" {
				continue
			}
			if existing, ok := byName[name]; ok {
				// Merge aliases and relationships deterministically.
				aliases := map[string]bool{}
				for _, a := range asStrings(existing["aliases"]) {
					aliases[a] = true
				}
				for _, a := range asStrings(m["aliases"]) {
					aliases[a] = true
				}
				var merged []any
				for a := range aliases {
					merged = append(merged, a)
				}
				existing["aliases"] = merged
				rels := asStrings(existing["relationships"])
				rels = append(rels, asStrings(m["relationships"])...)
				var relAny []any
				for _, r := range rels {
					relAny = append(relAny, r)
				}
				existing["relationships"] = relAny
			} else {
				byName[name] = m
				order = append(order, name)
			}
		}
	}
	var out []any
	for _, name := range order {
		out = append(out, byName[name])
	}
	return out
}
