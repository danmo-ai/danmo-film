package noveladapt

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/store/sqlite"
)

const testNovel = `第一章 雨夜归人
林晚推开客栈的木门，雨水顺着她的油纸伞滴落在门槛上。
掌柜抬头看了她一眼，又低下头去拨算盘。
林晚把一封火漆信放在柜台上，说要住店。
掌柜看到火漆上的徽记，脸色骤变，悄悄把信藏进了袖中。

第二章 密信风波
夜里，三名黑衣人翻墙进入客栈，直奔林晚的房间。
林晚早已把信缝进衣襟，装作熟睡。
黑衣人搜房无果，悻悻离去。
林晚睁开眼，握紧了藏在枕下的短刀，决定天亮就去府衙。`

// pipelineLLM answers each noveladapt stage with valid structured JSON.
type pipelineLLM struct {
	calls []port.LLMChatRequest
	// overrides keyed by call substring; empty means default happy path.
	failStage string
}

func (m *pipelineLLM) ID() string      { return "novel-test" }
func (m *pipelineLLM) Available() bool { return true }

func (m *pipelineLLM) Chat(_ context.Context, req port.LLMChatRequest) (port.LLMChatResponse, error) {
	m.calls = append(m.calls, req)
	user := req.Messages[len(req.Messages)-1].Content
	if m.failStage != "" && strings.Contains(user, m.failStage) {
		return port.LLMChatResponse{}, fmt.Errorf("provider unavailable")
	}
	var content string
	switch {
	case strings.Contains(user, "## 第") && strings.Contains(req.Messages[0].Content, "事实提取器"):
		// Bible extraction: evidence must be verbatim from the chapter.
		evidence := "林晚把一封火漆信放在柜台上，说要住店。"
		event := "林晚投店递信"
		if strings.Contains(user, "第二章") {
			evidence = "夜里，三名黑衣人翻墙进入客栈，直奔林晚的房间。"
			event = "黑衣人夜搜客栈"
		}
		content = fmt.Sprintf(`{"events":[{"event":%q,"conflict":"身份暴露风险","information_gain":"火漆徽记","turn":"掌柜藏信","hook_value":"徽记之谜","characters":["林晚","掌柜"],"location_text":"客栈","timeline_position":"雨夜","evidence":%q,"adaptation_recommendation":"retain","visual_potential":"high","estimated_drama_cost":"low"}],"facts":[{"fact":"林晚携带火漆信","evidence":%q}],"characters":[{"name":"林晚","aliases":[],"role":"protagonist","identity_baseline":"信使","visual_identity":"青衣油纸伞","relationships":["与掌柜初识"]}],"hooks":[{"hook":"火漆徽记","evidence":%q,"payoff_hint":"府衙"}],"ambiguities":[]}`, event, evidence, evidence, evidence)
	case strings.Contains(req.Messages[0].Content, "改编策划"):
		// Extract event ids from the prompt list.
		var ids []string
		for _, line := range strings.Split(user, "\n") {
			if strings.HasPrefix(line, "- nev_") {
				ids = append(ids, strings.TrimSpace(strings.Split(line, "|")[0][2:]))
			}
		}
		var allocs []string
		for _, id := range ids {
			allocs = append(allocs, fmt.Sprintf(`{"event_id":%q,"op":"retain","reason":"主线关键事件"}`, id))
		}
		content = fmt.Sprintf(`{"episodes":[{"episode_number":1,"title":"雨夜密信","logline":"林晚雨夜投店，密信引来杀机","conflict":"藏信与搜信","hook":"天亮去府衙","entry_state":"林晚携信入店","exit_state":"林晚决意报官","duration_target_sec":90,"scene_budget":4,"event_allocations":[%s]}],"excluded":[],"budget":{"new_assets_estimate":2,"notes":"客栈内外两个场景"}}`, strings.Join(allocs, ","))
	case strings.Contains(req.Messages[0].Content, "短剧编剧"):
		content = `{"scenes":[
		 {"order":1,"heading":"内景 客栈大堂 夜","location_text":"客栈大堂","time_of_day":"夜","characters":["林晚","掌柜"],"synopsis":"林晚递信投店",
		  "dialogue":[{"speaker":"林晚","line":"掌柜的，住店。","performance":"压低声音"}],
		  "actions":[{"text":"林晚推门而入，把火漆信放在柜台上。","characters":["林晚"]},{"text":"掌柜看到徽记脸色骤变，把信藏进袖中。","characters":["掌柜"]}],
		  "evidence":["林晚把一封火漆信放在柜台上，说要住店。"],"source_event_ids":[]},
		 {"order":2,"heading":"内景 客栈客房 夜","location_text":"客栈客房","time_of_day":"夜","characters":["林晚"],
		  "synopsis":"黑衣人搜房，林晚决意报官",
		  "dialogue":[{"speaker":"林晚","line":"天亮就去府衙。","performance":"握紧短刀"}],
		  "actions":[{"text":"黑衣人翻墙搜房，林晚装睡握刀。","characters":["林晚"]}],
		  "evidence":["夜里，三名黑衣人翻墙进入客栈，直奔林晚的房间。"],"source_event_ids":[]}
		]}`
	case strings.Contains(req.Messages[0].Content, "短剧审校"):
		content = `{"findings":[{"finding_id":"F001","severity":"warning","category":"tone","scene_order":1,"detail":"林晚台词可更冷峻","repair_instruction":"把『掌柜的，住店。』改为『住店。要一间朝北的房。』"}]}`
	case strings.Contains(req.Messages[0].Content, "跨集连续性"):
		content = `{"findings":[]}`
	case strings.Contains(req.Messages[0].Content, "剧本修复器"):
		content = `{"scenes":[
		 {"order":1,"heading":"内景 客栈大堂 夜","location_text":"客栈大堂","time_of_day":"夜","characters":["林晚","掌柜"],"synopsis":"林晚递信投店",
		  "dialogue":[{"speaker":"林晚","line":"住店。要一间朝北的房。","performance":"冷峻"}],
		  "actions":[{"text":"林晚推门而入，把火漆信放在柜台上。","characters":["林晚"]},{"text":"掌柜看到徽记脸色骤变，把信藏进袖中。","characters":["掌柜"]}],
		  "evidence":["林晚把一封火漆信放在柜台上，说要住店。"],"source_event_ids":[]},
		 {"order":2,"heading":"内景 客栈客房 夜","location_text":"客栈客房","time_of_day":"夜","characters":["林晚"],"synopsis":"黑衣人搜房",
		  "dialogue":[{"speaker":"林晚","line":"天亮就去府衙。","performance":"握紧短刀"}],
		  "actions":[{"text":"黑衣人翻墙搜房，林晚装睡握刀。","characters":["林晚"]}],
		  "evidence":["夜里，三名黑衣人翻墙进入客栈，直奔林晚的房间。"],"source_event_ids":[]}
		]}`
	default:
		content = `{}`
	}
	return port.LLMChatResponse{Content: content, Done: true, Usage: &port.LLMUsage{PromptTokens: 100, CompletionTokens: 200, TotalTokens: 300}}, nil
}

func newTestService(t *testing.T) (*Service, *pipelineLLM, string) {
	t.Helper()
	workspace := t.TempDir()
	db, err := sqlite.Open(filepath.Join(workspace, "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	seriesStore := sqlite.NewSeriesStore(db)
	series, err := seriesStore.Create("测试短剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	llm := &pipelineLLM{}
	svc := New(workspace, sqlite.NewV4Store(db), sqlite.NewProjectStore(db), seriesStore, llm, sqlite.NewModelCallStore(db))
	return svc, llm, series.ID
}

func TestSplitChaptersDeterministic(t *testing.T) {
	chapters, err := SplitChapters(testNovel)
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 {
		t.Fatalf("expected 2 chapters, got %d", len(chapters))
	}
	if chapters[0].Title != "第一章 雨夜归人" || chapters[1].Order != 2 {
		t.Fatalf("bad chapters: %+v", chapters)
	}
	if !strings.Contains(chapters[1].Text, "黑衣人") {
		t.Fatal("chapter text lost")
	}
	// No headings → single chapter.
	single, err := SplitChapters(strings.Repeat("无章节小说正文。", 20))
	if err != nil || len(single) != 1 {
		t.Fatalf("single chapter: %v %d", err, len(single))
	}
	if _, err := SplitChapters("太短"); err == nil {
		t.Fatal("short text must fail")
	}
	if _, err := SplitChapters(string([]byte{0xff, 0xfe})); err == nil {
		t.Fatal("invalid UTF-8 must fail")
	}
}

func TestFullNovelPipeline(t *testing.T) {
	svc, llm, seriesID := newTestService(t)
	ctx := context.Background()

	// Import (idempotent).
	imp, err := svc.ImportSource(seriesID, "雨夜密信", testNovel, "paste", "zh", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.ChapterRefs) != 2 {
		t.Fatalf("chapters: %d", len(imp.ChapterRefs))
	}
	imp2, err := svc.ImportSource(seriesID, "雨夜密信", testNovel, "paste", "zh", nil)
	if err != nil || imp2.SourceRef != imp.SourceRef {
		t.Fatalf("idempotent import: %v", err)
	}

	// 0A bible.
	bible, err := svc.ExtractBible(ctx, seriesID, imp.SourceID, "test/model")
	if err != nil {
		t.Fatal(err)
	}
	if bible.Blockers != 0 || len(bible.EventRefs) != 2 {
		t.Fatalf("bible: %+v", bible)
	}

	// 0B plan requires approval before candidates.
	cfg := PlanConfig{EpisodeCount: 1, DurationTargetSec: 90, Fidelity: "balanced", SceneBudget: 4, MustKeep: []string{"火漆"}}
	plan, err := svc.BuildPlan(ctx, seriesID, bible.BibleID, "test/model", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Blockers != 0 {
		t.Fatalf("plan findings: %+v", plan.Findings)
	}
	callsBefore := len(llm.calls)
	if _, err := svc.GenerateCandidate(ctx, seriesID, plan.PlanID, 1, "test/model", ""); err == nil {
		t.Fatal("candidate before outline approval must fail")
	}
	if len(llm.calls) != callsBefore {
		t.Fatal("rejected candidate must not incur LLM cost")
	}
	if _, err := svc.ApprovePlan(seriesID, plan.PlanID, "", "", "tester", "大纲通过"); err != nil {
		t.Fatal(err)
	}

	// 0C candidate.
	cand, err := svc.GenerateCandidate(ctx, seriesID, plan.PlanID, 1, "test/model", "")
	if err != nil {
		t.Fatal(err)
	}
	if !cand.PreprocessOK || !strings.Contains(cand.ScriptMD, "内景 客栈大堂 夜") {
		t.Fatalf("candidate: %+v", cand)
	}
	md, err := svc.CandidateScriptMD(cand.CandidateID)
	if err != nil || md != cand.ScriptMD {
		t.Fatalf("script md mismatch: %v", err)
	}

	// Audit → repair with exact base revision.
	audit, err := svc.AuditCandidate(ctx, seriesID, cand.CandidateID, "test/model")
	if err != nil {
		t.Fatal(err)
	}
	agg, _ := svc.V4.GetAggregate(port.AggScriptCandidate, cand.CandidateID)
	if _, err := svc.RepairCandidate(ctx, seriesID, cand.CandidateID, "test/model", agg.Revision+5, audit.RunID, nil, ""); err == nil {
		t.Fatal("stale base revision must fail")
	}
	if _, err := svc.RepairCandidate(ctx, seriesID, cand.CandidateID, "test/model", agg.Revision, "run_wrong", nil, ""); err == nil {
		t.Fatal("wrong audit run must fail")
	}
	repaired, err := svc.RepairCandidate(ctx, seriesID, cand.CandidateID, "test/model", agg.Revision, audit.RunID, []string{"F001"}, "更冷峻")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(repaired.ScriptMD, "朝北的房") {
		t.Fatal("repair not applied")
	}
	if repaired.CandidateRef.Version != "v002" {
		t.Fatalf("repair must create v002, got %s", repaired.CandidateRef.Version)
	}
	// Re-audit the repaired version so it can be locked.
	if _, err := svc.AuditCandidate(ctx, seriesID, cand.CandidateID, "test/model"); err != nil {
		t.Fatal(err)
	}

	// Lock.
	locks, err := svc.SelectAndLock(seriesID, plan.PlanID, []SelectionEntry{{EpisodeNumber: 1, CandidateID: cand.CandidateID}}, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if len(locks) != 1 {
		t.Fatalf("locks: %+v", locks)
	}
	// Duplicate lock of same version fails.
	if _, err := svc.SelectAndLock(seriesID, plan.PlanID, []SelectionEntry{{EpisodeNumber: 1, CandidateID: cand.CandidateID}}, "tester"); err == nil {
		t.Fatal("duplicate lock must fail")
	}

	// Season write: default append.
	eps, err := svc.WriteToSeason(seriesID, 1, []WriteEpisode{{LockedScriptID: locks[0].LockedScriptID, Title: "第 1 集 雨夜密信"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 1 || eps[0].EpisodeNumber != 1 {
		t.Fatalf("episodes: %+v", eps)
	}
	// Episode shell carries the locked_script_ref pointer.
	project, err := svc.Projects.Get(eps[0].EpisodeProjectID)
	if err != nil || project == nil {
		t.Fatal(err)
	}
	if project.State["locked_script_ref"] == nil {
		t.Fatal("episode missing locked_script_ref")
	}
	// Script copy exists under episodes/.
	lockAgg, _ := svc.V4.GetAggregate(port.AggLockedScript, locks[0].LockedScriptID)
	lockRefMap, _ := lockAgg.State["lock_ref"].(map[string]any)
	lockRef, _ := refFromMap(lockRefMap)
	scriptBytes, err := svc.Files.ReadSeriesFile(fmt.Sprintf("series/%s/episodes/%s/scripts/%s_%s/script.md",
		seriesID, eps[0].EpisodeProjectID, lockRef.ArtifactID, lockRef.Version))
	if err != nil || !strings.Contains(string(scriptBytes), "朝北的房") {
		t.Fatalf("episode script copy: %v", err)
	}
	// Replacement without confirmation fails.
	if _, err := svc.WriteToSeason(seriesID, 1, []WriteEpisode{{LockedScriptID: locks[0].LockedScriptID, ReplaceProjectID: eps[0].EpisodeProjectID}}, false); err == nil {
		t.Fatal("replace without confirmation must fail")
	}
	// No media tasks were created anywhere in the pipeline.
	takes, err := svc.V4.ListAggregates(port.AggMediaTake, seriesID, "", 10)
	if err != nil || len(takes) != 0 {
		t.Fatalf("novel pipeline must not create media takes: %v %d", err, len(takes))
	}
	// Every LLM call was logged for cost audit.
	if len(llm.calls) == 0 {
		t.Fatal("expected recorded LLM calls")
	}
}

func TestBibleEvidenceTamperRejected(t *testing.T) {
	svc, _, seriesID := newTestService(t)
	imp, err := svc.ImportSource(seriesID, "t", testNovel, "paste", "zh", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Tamper with the immutable chapter text file: extraction must fail loud.
	chRef := imp.ChapterRefs[0]
	path := filepath.Join(svc.Files.Root, "series", seriesID, "adaptations", "source", imp.SourceID, "chapters", chRef.ArtifactID, "source.txt")
	if err := writeFile(path, "被篡改的正文"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ExtractBible(context.Background(), seriesID, imp.SourceID, "test/model"); err == nil {
		t.Fatal("tampered chapter text must fail evidence verification")
	}
}

func TestLegacySeriesRejected(t *testing.T) {
	svc, _, _ := newTestService(t)
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "film.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	raw, _ := json.Marshal(map[string]any{"version": 1})
	if _, err := db.SQL.Exec(`INSERT INTO film_series (id, title, state_json, created_at, updated_at) VALUES ('lvs_old', 'old', ?, '2026-01-01', '2026-01-01')`, string(raw)); err != nil {
		t.Fatal(err)
	}
	svc.Series = sqlite.NewSeriesStore(db)
	if _, err := svc.ImportSource("lvs_old", "t", testNovel, "paste", "zh", nil); err == nil {
		t.Fatal("legacy series import must fail")
	}
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}
