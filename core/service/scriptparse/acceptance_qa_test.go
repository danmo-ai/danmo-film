package scriptparse_test

import (
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

func TestAttachAcceptanceBindsIRClausesToQACard(t *testing.T) {
	asset := &port.FilmAsset{ID: "fas_test", Kind: "video", Metadata: map[string]any{"duration_sec": 6.0}}
	card := scriptparse.EvaluateMediaQA(asset, 6, "B")
	if card.TechnicalStatus != "passed" {
		t.Fatalf("technical status = %s", card.TechnicalStatus)
	}
	if card.ContentStatus != "pending" {
		t.Fatalf("content must stay pending until the semantic review runs: %s", card.ContentStatus)
	}
	if card.AutoAcceptEligible {
		t.Fatal("auto-accept must be impossible before content review")
	}
	scriptparse.AttachAcceptance(&card, []string{"玉佩必须落地", "  ", "青衫客不得靠近林婉"})
	if len(card.AcceptanceCriteria) != 2 {
		t.Fatalf("acceptance criteria = %+v", card.AcceptanceCriteria)
	}
	clauses := 0
	for _, check := range card.Checks {
		if check.Kind == "semantic_acceptance_clause" {
			clauses++
			if check.Status != "pending" || strings.TrimSpace(check.Detail) == "" {
				t.Fatalf("clause check = %+v", check)
			}
		}
	}
	if clauses != 2 {
		t.Fatalf("clause checks = %d, want 2", clauses)
	}
}
