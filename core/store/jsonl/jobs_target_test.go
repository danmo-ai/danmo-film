package jsonl

import (
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

// Historical entity images come from completed jobs: the target is the only
// durable record of which slot a generated asset used to fill.
func TestJobListFiltersByTarget(t *testing.T) {
	store := NewJobStore(t.TempDir())
	for _, job := range []port.Job{
		{Kind: port.JobKindImage, Phase: "cast_identity", Target: map[string]any{"cast_character_id": "chr_hero"}},
		{Kind: port.JobKindImage, Phase: "cast_identity", Target: map[string]any{"cast_character_id": "chr_extra"}},
		{Kind: port.JobKindImage, Phase: "cast_wardrobe", Target: map[string]any{"cast_character_id": "chr_hero", "cast_look_id": "look_a"}},
	} {
		if _, err := store.Create(job); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.List(port.JobFilter{Target: map[string]string{"cast_character_id": "chr_hero"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 hero jobs, got %d: %+v", len(got), got)
	}
	got, err = store.List(port.JobFilter{Target: map[string]string{"cast_character_id": "chr_hero", "cast_look_id": "look_a"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Phase != "cast_wardrobe" {
		t.Fatalf("target filters must AND together: %+v", got)
	}
}
