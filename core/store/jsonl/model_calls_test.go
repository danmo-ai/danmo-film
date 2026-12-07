package jsonl

import (
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

func TestModelCallJSONLAppendPatchAndLink(t *testing.T) {
	store := NewModelCallStore(t.TempDir())
	call, err := store.Append(port.ModelCall{
		Kind: "video", Operation: "segment", Model: "p/m", Status: "queued", TaskID: "task-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateStatus(call.ID, "completed", "", map[string]any{"asset_ids": []any{"fas_1"}}, 1200); err != nil {
		t.Fatal(err)
	}
	if err := store.LinkJobByTaskID("task-1", "job-1"); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(call.ID)
	if err != nil || got == nil {
		t.Fatalf("get: %#v %v", got, err)
	}
	if got.Status != "completed" || got.JobID != "job-1" || got.DurationMS != 1200 {
		t.Fatalf("folded call: %#v", got)
	}
	list, err := store.List(port.ModelCallFilter{Kind: "video"})
	if err != nil || len(list) != 1 || list[0].ID != call.ID {
		t.Fatalf("list: %#v %v", list, err)
	}
}
