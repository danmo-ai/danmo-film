package scriptparse_test

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

// visionReviewLLM stands in for a multimodal reviewer: it records whether the
// request actually carried image parts and replays scripted verdicts.
type visionReviewLLM struct {
	replies []string
	calls   int
	images  []bool
}

func (m *visionReviewLLM) ID() string      { return "vision-mock" }
func (m *visionReviewLLM) Available() bool { return true }
func (m *visionReviewLLM) Chat(_ context.Context, req port.LLMChatRequest) (port.LLMChatResponse, error) {
	hasImage := false
	for _, msg := range req.Messages {
		for _, p := range msg.Parts {
			if p.Type == "image" && p.Data != "" {
				hasImage = true
			}
		}
	}
	m.images = append(m.images, hasImage)
	reply := m.replies[len(m.replies)-1]
	if m.calls < len(m.replies) {
		reply = m.replies[m.calls]
	}
	m.calls++
	return port.LLMChatResponse{Content: reply, Done: true}, nil
}

func mediaVerdict(takeID, status, problem string) string {
	findings := ""
	if problem != "" {
		findings = fmt.Sprintf(`{"severity":"blocker","problem":%q,"clause":"玉佩必须落地"}`, problem)
	}
	return fmt.Sprintf(`{"takes":[{"take_id":%q,"content_status":%q,"findings":[%s]}]}`, takeID, status, findings)
}

// mediaReviewFixture drives one group through compile → submit → ingest with
// real clip bytes, leaving the take unaccepted for the semantic review.
func mediaReviewFixture(t *testing.T) (*scriptparse.ProductionService, string, string, *mockOmniProvider) {
	t.Helper()
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	assets := voiceMusicAssetStore(t, svc)
	_ = assets
	opts := testMediaOptions()
	groups, err := svc.CompileEpisodeGroups(episodeID, opts)
	if err != nil {
		t.Fatal(err)
	}
	// The clip must measure what the group planned, otherwise the ingest QA
	// duration check correctly fails the take.
	clipSeconds := 6
	for _, g := range groups {
		if g.GroupID == "SG_S001_01" {
			clipSeconds = int(g.DurationSec)
		}
	}
	mock := &mockOmniProvider{clipPath: makeTestClip(t, svc.Workspace, "group_clip.mp4", clipSeconds)}
	if _, err := svc.SubmitGroupJob(context.Background(), episodeID, "SG_S001_01", mock, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.IngestGroupTake(context.Background(), episodeID, "SG_S001_01", mock, svc.Assets); err != nil {
		t.Fatal(err)
	}
	return svc, episodeID, "SG_S001_01", mock
}

func firstTakeID(t *testing.T, svc *scriptparse.ProductionService, episodeID, groupID string) string {
	t.Helper()
	row, err := svc.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+groupID)
	if err != nil || row == nil {
		t.Fatal(err)
	}
	cards, _ := row.State["qa_cards"].([]any)
	if len(cards) == 0 {
		t.Fatal("no qa cards after ingest")
	}
	card, _ := cards[0].(map[string]any)
	id, _ := card["take_id"].(string)
	if id == "" {
		t.Fatal("qa card missing take_id")
	}
	return id
}

func TestMediaSemanticReviewAutoAdoptsEligibleTake(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	svc, episodeID, groupID, _ := mediaReviewFixture(t)
	takeID := firstTakeID(t, svc, episodeID, groupID)
	llm := &visionReviewLLM{replies: []string{mediaVerdict(takeID, "passed", "")}}
	result, err := svc.ReviewAndSelectGroupMedia(context.Background(), episodeID, groupID, llm, nil, testMediaOptions(), "test/vision")
	if err != nil {
		t.Fatal(err)
	}
	if len(llm.images) != 1 || !llm.images[0] {
		t.Fatalf("review must send exactly one contact sheet image: %+v", llm.images)
	}
	if result["auto_accepted_take_id"] != takeID {
		t.Fatalf("eligible B take must auto-adopt: %v", result)
	}
	row, _ := svc.Records.GetAggregate(port.AggShotGroup, "prod_"+episodeID+"_group_"+groupID)
	if row.Status != "accepted" {
		t.Fatalf("group status = %s", row.Status)
	}
}

func TestMediaRepairRoundRegeneratesOnceThenRevalidates(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	svc, episodeID, groupID, mock := mediaReviewFixture(t)
	takeID := firstTakeID(t, svc, episodeID, groupID)
	llm := &visionReviewLLM{replies: []string{
		mediaVerdict(takeID, "failed", "玉佩没有落地"),
		mediaVerdict(takeID, "passed", ""),
	}}
	result, err := svc.ReviewAndSelectGroupMedia(context.Background(), episodeID, groupID, llm, mock, testMediaOptions(), "test/vision")
	if err != nil {
		t.Fatal(err)
	}
	if result["repair_round"] != 1 {
		t.Fatalf("repair round = %v", result["repair_round"])
	}
	if len(mock.requests) != 2 {
		t.Fatalf("repair must resubmit exactly once: %d requests", len(mock.requests))
	}
	if !strings.Contains(mock.requests[1].ScenePrompt, "Repair direction") || !strings.Contains(mock.requests[1].ScenePrompt, "玉佩没有落地") {
		t.Fatalf("repair prompt must carry the findings: %s", mock.requests[1].ScenePrompt)
	}
	if result["auto_accepted_take_id"] != takeID {
		t.Fatalf("revalidated take must auto-adopt: %v", result)
	}
}

func TestMediaStillFailingAfterOneRepairStaysHuman(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	svc, episodeID, groupID, mock := mediaReviewFixture(t)
	takeID := firstTakeID(t, svc, episodeID, groupID)
	llm := &visionReviewLLM{replies: []string{mediaVerdict(takeID, "failed", "玉佩没有落地")}}
	result, err := svc.ReviewAndSelectGroupMedia(context.Background(), episodeID, groupID, llm, mock, testMediaOptions(), "test/vision")
	if err != nil {
		t.Fatal(err)
	}
	if result["auto_accepted_take_id"] != "" {
		t.Fatalf("failing take must never auto-adopt: %v", result)
	}
	if result["status"] != "needs_human" {
		t.Fatalf("packet status = %v", result["status"])
	}
	// A second call must not pay for another semantic repair round.
	if _, err := svc.ReviewAndSelectGroupMedia(context.Background(), episodeID, groupID, llm, mock, testMediaOptions(), "test/vision"); err != nil {
		t.Fatal(err)
	}
	if len(mock.requests) != 2 {
		t.Fatalf("semantic repair is capped at one round: %d requests", len(mock.requests))
	}
}

func TestMediaATierNeverAutoAdopts(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	svc, _, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)
	voiceMusicAssetStore(t, svc)
	tier := "A"
	if _, err := svc.EditShot(episodeID, "S001_SH01", scriptparse.ShotProductionEdit{QualityTier: &tier}); err != nil {
		t.Fatal(err)
	}
	reapproveAfterEdit(t, svc, episodeID)
	opts := testMediaOptions()
	if _, err := svc.CompileEpisodeGroups(episodeID, opts); err != nil {
		t.Fatal(err)
	}
	mock := &mockOmniProvider{clipPath: makeTestClip(t, svc.Workspace, "a_clip.mp4", 14)}
	if _, err := svc.SubmitGroupJob(context.Background(), episodeID, "SG_S001_01", mock, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.IngestGroupTake(context.Background(), episodeID, "SG_S001_01", mock, svc.Assets); err != nil {
		t.Fatal(err)
	}
	takeID := firstTakeID(t, svc, episodeID, "SG_S001_01")
	llm := &visionReviewLLM{replies: []string{mediaVerdict(takeID, "passed", "")}}
	result, err := svc.ReviewAndSelectGroupMedia(context.Background(), episodeID, "SG_S001_01", llm, nil, opts, "test/vision")
	if err != nil {
		t.Fatal(err)
	}
	if result["auto_accepted_take_id"] != "" {
		t.Fatalf("A-tier take must stay human even when passed: %v", result)
	}
}
