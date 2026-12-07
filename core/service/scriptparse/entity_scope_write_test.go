package scriptparse_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

// A parser write must never demote a series-library entity. Otherwise a
// name-derived id collision turns a shared character into an episode-local one
// and the main cast silently disappears from the series roster.
func TestParserWriteDoesNotDemoteSeriesEntity(t *testing.T) {
	svc, seriesID, episodeID, _ := episodeFixture(t)
	runApprovedBlueprint(t, svc, episodeID)

	entityPath := filepath.Join(svc.Workspace, "library", "series", seriesID, "entities", "characters", "char_linwan.json")
	raw, err := os.ReadFile(entityPath)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Body json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(envelope.Body, &body); err != nil {
		t.Fatal(err)
	}
	// The operator promotes the character in the library (a human action).
	body["scope"] = "series"
	body["owner_episode_id"] = ""
	envelope.Body, _ = json.Marshal(body)
	updated, _ := json.Marshal(envelope)
	if err := os.WriteFile(entityPath, updated, 0o644); err != nil {
		t.Fatal(err)
	}

	// A fresh blueprint run still creates the same id from the script.
	if _, err := svc.RunProductionBlueprint(t.Context(), episodeID, scriptparse.ProductionRunOptions{Model: "test/model", Locale: "zh"}); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(entityPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(envelope.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body["scope"] != "series" {
		t.Fatalf("a parser write must not demote a series character, got scope=%v", body["scope"])
	}
}
