package noveladapt

import (
	"context"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

// PlanConfig is the human adaptation configuration for 0B.
type PlanConfig struct {
	EpisodeCount      int      `json:"episode_count"`
	DurationTargetSec int      `json:"duration_target_sec"`
	Genre             string   `json:"genre"`
	Audience          string   `json:"audience"`
	Fidelity          string   `json:"fidelity"` // faithful | balanced | strong
	SceneBudget       int      `json:"scene_budget"`
	MustKeep          []string `json:"must_keep"`
	AllowedOps        []string `json:"allowed_ops"`
	ForbiddenOps      []string `json:"forbidden_ops"`
	NewAssetBudget    int      `json:"new_asset_budget"`
	Locale            string   `json:"locale"`
}

var validAdaptationOps = map[string]bool{
	"retain": true, "merge": true, "compress": true, "reorder": true,
	"bridge": true, "plant": true, "payoff": true,
}

func (c PlanConfig) validate() error {
	if c.EpisodeCount < 1 || c.EpisodeCount > 200 {
		return fmt.Errorf("episode_count must be 1..200")
	}
	if c.DurationTargetSec <= 0 {
		c.DurationTargetSec = 90
	}
	switch c.Fidelity {
	case "faithful", "balanced", "strong":
	case "":
		return fmt.Errorf("fidelity must be faithful|balanced|strong")
	default:
		return fmt.Errorf("invalid fidelity %q", c.Fidelity)
	}
	for _, op := range c.AllowedOps {
		if !validAdaptationOps[op] {
			return fmt.Errorf("invalid allowed op %q", op)
		}
	}
	for _, op := range c.ForbiddenOps {
		if !validAdaptationOps[op] {
			return fmt.Errorf("invalid forbidden op %q", op)
		}
	}
	if c.SceneBudget < 0 {
		return fmt.Errorf("scene_budget must be >= 0")
	}
	return nil
}

const planSystem = `你是短剧改编策划。依据原著圣经与事件清单产出分集大纲，只输出严格 JSON：
{
 "episodes": [{"episode_number":1,"title":"集名","logline":"一句话故事","conflict":"核心冲突","hook":"结尾钩子","entry_state":"入集状态","exit_state":"出集状态","duration_target_sec":90,"scene_budget":6,
   "event_allocations":[{"event_id":"事件ID","op":"retain|merge|compress|reorder|bridge|plant|payoff","reason":"选择原因"}]}],
 "excluded": [{"event_id":"事件ID","reason":"排除原因"}],
 "budget": {"new_assets_estimate":0,"notes":"预算说明"}
}
规则：每个事件要么分配进某集要么显式排除并给原因；不得虚构原著没有的关键事实；遵守 must_keep 与禁止操作；跨集人物状态衔接一致；每集结尾必须有钩子。`

// PlanResult reports the created plan and deterministic audit findings.
type PlanResult struct {
	PlanID      string           `json:"plan_id"`
	PlanRef     artifacts.Ref    `json:"plan_ref"`
	OutlineRefs []artifacts.Ref  `json:"outline_refs"`
	Findings    []map[string]any `json:"findings"`
	Blockers    int              `json:"blockers"`
}

// BuildPlan runs 0B: LLM outline proposal + deterministic coverage/budget/
// ordering checks. The plan stays draft until a human approves it.
func (s *Service) BuildPlan(ctx context.Context, seriesID, bibleID, model string, cfg PlanConfig) (*PlanResult, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	bibleAgg, err := s.V4.GetAggregate(port.AggSourceBible, bibleID)
	if err != nil || bibleAgg == nil {
		return nil, fmt.Errorf("bible %s not found", bibleID)
	}
	if bibleAgg.Status == "needs_revision" {
		return nil, fmt.Errorf("bible has unresolved blockers; resolve them before planning")
	}
	bibleRefMap, _ := bibleAgg.State["bible_ref"].(map[string]any)
	bibleRef, err := refFromMap(bibleRefMap)
	if err != nil {
		return nil, fmt.Errorf("bible aggregate missing bible_ref")
	}
	bibleBody, err := s.loadBody(bibleRef)
	if err != nil {
		return nil, err
	}
	eventRefs := asMaps(bibleBody["event_refs"])
	if len(eventRefs) == 0 {
		return nil, fmt.Errorf("bible has no events")
	}
	// Compact event list for the prompt (ids + summaries, not full bodies).
	var eventLines []string
	eventByID := map[string]map[string]any{}
	for _, em := range eventRefs {
		ref, err := refFromMap(em)
		if err != nil {
			return nil, err
		}
		body, err := s.loadBody(ref)
		if err != nil {
			return nil, err
		}
		eventByID[ref.ArtifactID] = body
		eventLines = append(eventLines, fmt.Sprintf("- %s | %s | 冲突:%s | 钩子:%s | 建议:%s",
			ref.ArtifactID, asString(body["event"]), asString(body["conflict"]), asString(body["hook_value"]), asString(body["adaptation_recommendation"])))
	}
	run, err := s.Runs.StartRun(seriesID, "novel.plan", map[string]any{"bible_ref": refMap(bibleRef), "config": cfg, "model": model})
	if err != nil {
		return nil, err
	}
	cfgRaw, _ := jsonMarshal(cfg)
	user := fmt.Sprintf("## 改编配置\n%s\n\n## 原著人物\n%s\n\n## 事件清单\n%s",
		string(cfgRaw), mustJSON(bibleBody["characters"]), strings.Join(eventLines, "\n"))
	parsed, producer, err := s.llmCall(ctx, seriesID, run.RunID, "plan", model, planSystem, user, 12000)
	if err != nil {
		return nil, err
	}
	episodes := asMaps(parsed["episodes"])
	var findings []map[string]any
	addFinding := func(id, severity, category, detail string) {
		findings = append(findings, map[string]any{"finding_id": id, "severity": severity, "category": category, "detail": detail})
	}
	if len(episodes) != cfg.EpisodeCount {
		addFinding("PLAN_COUNT", "blocker", "episode_count_mismatch",
			fmt.Sprintf("要求 %d 集，产出 %d 集", cfg.EpisodeCount, len(episodes)))
	}
	// Deterministic coverage: every event allocated exactly once or excluded.
	allocated := map[string]int{}
	allocatedOrder := map[string][]int{}
	for _, ep := range episodes {
		num := asInt(ep["episode_number"])
		if asString(ep["hook"]) == "" {
			addFinding(fmt.Sprintf("PLAN_HOOK_%d", num), "blocker", "missing_hook", fmt.Sprintf("第 %d 集缺少结尾钩子", num))
		}
		for _, alloc := range asMaps(ep["event_allocations"]) {
			evID := asString(alloc["event_id"])
			op := asString(alloc["op"])
			if _, known := eventByID[evID]; !known {
				addFinding(fmt.Sprintf("PLAN_UNKNOWN_%s", evID), "blocker", "unknown_event", evID)
				continue
			}
			if !validAdaptationOps[op] {
				addFinding(fmt.Sprintf("PLAN_OP_%s_%d", evID, num), "blocker", "invalid_op", op)
			}
			for _, forbidden := range cfg.ForbiddenOps {
				if op == forbidden {
					addFinding(fmt.Sprintf("PLAN_FORBIDDEN_%s_%d", evID, num), "blocker", "forbidden_op", op)
				}
			}
			if asString(alloc["reason"]) == "" {
				addFinding(fmt.Sprintf("PLAN_REASON_%s_%d", evID, num), "warning", "missing_reason", evID)
			}
			allocated[evID]++
			allocatedOrder[evID] = append(allocatedOrder[evID], num)
		}
	}
	excluded := map[string]bool{}
	for _, ex := range asMaps(parsed["excluded"]) {
		evID := asString(ex["event_id"])
		excluded[evID] = true
		if asString(ex["reason"]) == "" {
			addFinding(fmt.Sprintf("PLAN_EXCL_REASON_%s", evID), "blocker", "exclusion_without_reason", evID)
		}
	}
	for evID := range eventByID {
		if allocated[evID] == 0 && !excluded[evID] {
			addFinding(fmt.Sprintf("PLAN_UNCOVERED_%s", evID), "blocker", "unintentional_omission", evID)
		}
		if allocated[evID] > 1 {
			addFinding(fmt.Sprintf("PLAN_DUP_%s", evID), "warning", "duplicate_allocation",
				fmt.Sprintf("%v", allocatedOrder[evID]))
		}
	}
	// must_keep coverage: check allocated event text, evidence and hook value.
	for _, mk := range cfg.MustKeep {
		found := false
		for evID, body := range eventByID {
			if allocated[evID] == 0 {
				continue
			}
			haystack := asString(body["event"]) + asString(body["evidence"]) + asString(body["hook_value"])
			if strings.Contains(haystack, mk) {
				found = true
				break
			}
		}
		if !found {
			addFinding(fmt.Sprintf("PLAN_MUSTKEEP_%s", mk), "blocker", "must_keep_missing", mk)
		}
	}
	blockers := 0
	for _, f := range findings {
		if f["severity"] == "blocker" {
			blockers++
		}
	}
	// Persist outline episodes as independent files, then the plan.
	planID := stableID("nplan_", bibleRef.Hash+mustJSONString(cfg))
	planVersion, err := s.nextVersion(seriesID, "novel.plan", planID)
	if err != nil {
		return nil, err
	}
	var outlineRefs []artifacts.Ref
	for _, ep := range episodes {
		num := asInt(ep["episode_number"])
		olID := fmt.Sprintf("%s_ep%02d", planID, num)
		olVersion, err := s.nextVersion(seriesID, "novel.outline_episode", olID)
		if err != nil {
			return nil, err
		}
		body := map[string]any{
			"episode_number": num, "title": orDefault(asString(ep["title"]), fmt.Sprintf("第 %d 集", num)),
			"logline": asString(ep["logline"]), "conflict": asString(ep["conflict"]), "hook": asString(ep["hook"]),
			"entry_state": asString(ep["entry_state"]), "exit_state": asString(ep["exit_state"]),
			"event_allocations": ep["event_allocations"], "duration_target_sec": orInt(asInt(ep["duration_target_sec"]), cfg.DurationTargetSec),
			"scene_budget": orInt(asInt(ep["scene_budget"]), cfg.SceneBudget),
		}
		if body["logline"] == "" {
			return nil, fmt.Errorf("outline episode %d missing logline", num)
		}
		e, err := artifacts.NewEnvelope("novel.outline_episode", olID, olVersion, body, nil, []artifacts.Ref{bibleRef}, producer)
		if err != nil {
			return nil, err
		}
		ref, err := s.publishArtifact(seriesID, e)
		if err != nil {
			return nil, err
		}
		outlineRefs = append(outlineRefs, ref)
		if existingOl, _ := s.V4.GetAggregate(port.AggEpisodeOutline, olID); existingOl != nil {
			if _, err := s.V4.UpdateAggregate(port.AggEpisodeOutline, olID, existingOl.Revision, "draft",
				map[string]any{"outline_ref": refMap(ref), "plan_id": planID, "episode_number": num}, ref.Version, ref.Hash); err != nil {
				return nil, err
			}
		} else if _, err := s.V4.CreateAggregate(port.V4Aggregate{
			Kind: port.AggEpisodeOutline, ID: olID, SeriesID: seriesID, Status: "draft",
			ActiveVersion: ref.Version, ActiveHash: ref.Hash,
			State: map[string]any{"outline_ref": refMap(ref), "plan_id": planID, "episode_number": num},
		}); err != nil {
			return nil, err
		}
	}
	outlineRefMaps := make([]any, 0, len(outlineRefs))
	var edges []port.V4LineageEdge
	for _, r := range outlineRefs {
		outlineRefMaps = append(outlineRefMaps, refMap(r))
	}
	// Event → outline allocation lineage (exact event version+hash).
	for _, em := range eventRefs {
		evRef, err := refFromMap(em)
		if err != nil {
			continue
		}
		for _, ep := range episodes {
			num := asInt(ep["episode_number"])
			olID := fmt.Sprintf("%s_ep%02d", planID, num)
			olHash := outlineHash(outlineRefs, olID)
			if olHash == "" {
				continue
			}
			for _, alloc := range asMaps(ep["event_allocations"]) {
				if asString(alloc["event_id"]) != evRef.ArtifactID {
					continue
				}
				edges = append(edges, port.V4LineageEdge{
					SeriesID: seriesID, FromKind: evRef.Kind, FromID: evRef.ArtifactID, FromVer: evRef.Version, FromHash: evRef.Hash,
					ToKind: "novel.outline_episode", ToID: olID, ToVer: "v001", ToHash: olHash,
					Relation: "allocated:" + asString(alloc["op"]),
				})
			}
		}
	}
	allocations := parsed["excluded"]
	if allocations == nil {
		allocations = []any{}
	}
	planBody := map[string]any{
		"bible_ref": refMap(bibleRef), "config": cfg, "episode_count": len(episodes),
		"allocations": map[string]any{"excluded": allocations}, "outline_refs": outlineRefMaps,
		"budget": parsed["budget"], "review_notes": findings,
	}
	pe, err := artifacts.NewEnvelope("novel.plan", planID, planVersion, planBody, nil, []artifacts.Ref{bibleRef}, producer)
	if err != nil {
		return nil, err
	}
	planRef, err := s.publishArtifact(seriesID, pe)
	if err != nil {
		return nil, err
	}
	if err := s.V4.AppendLineage(edges); err != nil {
		return nil, err
	}
	if existing, _ := s.V4.GetAggregate(port.AggAdaptationPlan, planID); existing != nil {
		if _, err := s.V4.UpdateAggregate(port.AggAdaptationPlan, planID, existing.Revision, "draft",
			map[string]any{"plan_ref": refMap(planRef), "bible_id": bibleID, "blockers": blockers, "episode_count": len(episodes)},
			planRef.Version, planRef.Hash); err != nil {
			return nil, err
		}
	} else if _, err := s.V4.CreateAggregate(port.V4Aggregate{
		Kind: port.AggAdaptationPlan, ID: planID, SeriesID: seriesID, Status: "draft",
		ActiveVersion: planRef.Version, ActiveHash: planRef.Hash,
		State: map[string]any{"plan_ref": refMap(planRef), "bible_id": bibleID, "blockers": blockers, "episode_count": len(episodes)},
	}); err != nil {
		return nil, err
	}
	if err := s.Runs.FinishRun(seriesID, run.RunID, map[string]any{"plan_ref": refMap(planRef)}, findings); err != nil {
		return nil, err
	}
	return &PlanResult{PlanID: planID, PlanRef: planRef, OutlineRefs: outlineRefs, Findings: findings, Blockers: blockers}, nil
}

func outlineHash(refs []artifacts.Ref, id string) string {
	for _, r := range refs {
		if r.ArtifactID == id {
			return r.Hash
		}
	}
	return ""
}

// ApprovePlan is the mandatory human 0B acceptance. Candidates cannot be
// generated before this approval exists for the exact plan version+hash.
func (s *Service) ApprovePlan(seriesID, planID, version, hash, approvedBy, note string) (*port.V4Approval, error) {
	agg, err := s.V4.GetAggregate(port.AggAdaptationPlan, planID)
	if err != nil || agg == nil {
		return nil, fmt.Errorf("plan %s not found", planID)
	}
	if version == "" {
		version, hash = agg.ActiveVersion, agg.ActiveHash
	}
	if version != agg.ActiveVersion || hash != agg.ActiveHash {
		return nil, fmt.Errorf("plan approval must target the active version %s", agg.ActiveVersion)
	}
	if blockers := asInt(agg.State["blockers"]); blockers > 0 {
		return nil, fmt.Errorf("plan has %d unresolved blocker(s); repair before approval", blockers)
	}
	approval, err := s.V4.AppendApproval(port.V4Approval{
		Kind: port.ApprovalOutlineAcceptance, SeriesID: seriesID,
		AggregateKind: port.AggAdaptationPlan, AggregateID: planID,
		Version: version, Hash: hash, Decision: "approved", ApprovedBy: orDefault(approvedBy, "user"), Note: note,
	})
	if err != nil {
		return nil, err
	}
	if _, err := s.V4.UpdateAggregate(port.AggAdaptationPlan, planID, agg.Revision, "approved",
		map[string]any{"plan_ref": agg.State["plan_ref"], "bible_id": agg.State["bible_id"], "blockers": 0, "episode_count": agg.State["episode_count"], "approval_ref": approval.ID}, "", ""); err != nil {
		return nil, err
	}
	return approval, nil
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func orInt(v, def int) int {
	if v == 0 {
		return def
	}
	return v
}

func mustJSON(v any) string {
	raw, _ := jsonMarshal(v)
	return string(raw)
}

func mustJSONString(v any) string { return mustJSON(v) }
