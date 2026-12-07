package jsonl

import (
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

// Steps persist by name: a stage update replaces its own entry, keeps the order,
// and survives a reload from the append-only log.
func TestJobRecordsSteps(t *testing.T) {
	store := NewJobStore(t.TempDir())
	job, err := store.Create(port.Job{Kind: port.JobKindParse})
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []port.JobStep{
		{Name: "story_scenes", Status: "running"},
		{Name: "direction_shots", Status: "running", LLMCalls: 1},
		{Name: "story_scenes", Status: "completed"},
	} {
		if err := store.RecordStep(job.ID, step); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.Get(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Steps) != 2 {
		t.Fatalf("want 2 steps (upsert by name), got %+v", got.Steps)
	}
	if got.Steps[0].Name != "story_scenes" || got.Steps[0].Status != "completed" {
		t.Fatalf("the first step must be updated in place: %+v", got.Steps[0])
	}
	if got.Steps[1].LLMCalls != 1 {
		t.Fatalf("the step data must survive: %+v", got.Steps[1])
	}
}
