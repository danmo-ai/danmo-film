package jsonl

import (
	"os"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

// A scope backfill is an append-only patch: the original call event stays
// untouched so the audit trail shows when attribution was added.
func TestModelCallJSONLFoldsScopePatch(t *testing.T) {
	store := NewModelCallStore(t.TempDir())
	call, err := store.Append(port.ModelCall{Kind: "llm", Operation: "production", Model: "p/m", Status: "completed"})
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(store.Path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	event := "{\"event\":\"patch\",\"id\":\"" + call.ID + "\",\"patch\":{\"episode_id\":\"lep_1\",\"series_id\":\"lvs_1\",\"run_id\":\"fjob_1\",\"step\":\"production\"}}\n"
	if _, err := file.WriteString(event); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(call.ID)
	if err != nil || got == nil {
		t.Fatalf("get: %#v %v", got, err)
	}
	if got.EpisodeID != "lep_1" || got.SeriesID != "lvs_1" || got.RunID != "fjob_1" || got.Step != "production" {
		t.Fatalf("scope patch not folded: %#v", got)
	}
	if got.Status != "completed" || got.Model != "p/m" {
		t.Fatalf("patch clobbered the call: %#v", got)
	}
}
