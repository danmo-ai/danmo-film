package library_test

import (
	"fmt"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/store/library"
)

func TestSeriesEpisodeAndRecordsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	series := library.NewSeriesStore(dir)
	episodes := library.NewEpisodeStore(dir)
	records := library.NewProductionStore(dir)

	show, err := series.Create("测试剧", nil)
	if err != nil {
		t.Fatal(err)
	}
	ep, err := episodes.Create("第 1 集", map[string]any{"series_id": show.ID, "season_number": 1, "episode_number": 1, "title": "第 1 集"})
	if err != nil {
		t.Fatal(err)
	}
	list, err := series.ListEpisodes(show.ID)
	if err != nil || len(list) != 1 || list[0].EpisodeID != ep.ID {
		t.Fatalf("list episodes: %#v %v", list, err)
	}

	agg, err := records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggProductionPipeline, ID: "prod_" + ep.ID, SeriesID: show.ID, EpisodeID: ep.ID,
		Status: "created", State: map[string]any{"llm_calls": 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "awaiting_blueprint", map[string]any{"llm_calls": 2}); err != nil {
		t.Fatal(err)
	}
	got, err := records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || got == nil || got.Status != "awaiting_blueprint" || got.State["llm_calls"] != float64(2) {
		t.Fatalf("record overwrite: %#v %v", got, err)
	}
	listAfter, err := series.ListEpisodes(show.ID)
	if err != nil || len(listAfter) != 1 || listAfter[0].ProductionStatus != "awaiting_blueprint" {
		t.Fatalf("production status: %#v %v", listAfter, err)
	}
}

func TestSeriesDeleteRequiresRemovingEpisodes(t *testing.T) {
	dir := t.TempDir()
	series := library.NewSeriesStore(dir)
	episodes := library.NewEpisodeStore(dir)
	show, _ := series.Create("测试剧", nil)
	_, _ = episodes.Create("第 1 集", map[string]any{"series_id": show.ID, "season_number": 1, "episode_number": 1})
	if _, err := series.Delete(show.ID); err == nil {
		t.Fatal("deleting a series with episodes must fail")
	}
}

func TestSeriesCharacterVoiceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	series := library.NewSeriesStore(dir)
	show, err := series.Create("Voice Series", nil)
	if err != nil {
		t.Fatal(err)
	}
	state := map[string]any{
		"characters": []any{map[string]any{
			"id": "char_voice", "name": "Voice", "scope": "series", "looks": []any{},
			"voice_id": "voice_1", "voice_model_ref": "profile/model", "voice_vendor_id": "vendor_1",
			"voice_timbre": "low", "voice_label": "Voice A",
			"voice_description": "Low controlled male voice", "voice_sample_asset_id": "fas_sample",
			"voice_sample_text": "Hello", "voice_sample_duration_sec": 3.5,
		}},
	}
	if _, err := series.Update(show.ID, nil, state); err != nil {
		t.Fatal(err)
	}
	got, err := series.Get(show.ID)
	if err != nil || got == nil {
		t.Fatalf("series: %#v %v", got, err)
	}
	rows, _ := got.State["characters"].([]any)
	if len(rows) != 1 {
		t.Fatalf("characters: %#v", got.State["characters"])
	}
	row, _ := rows[0].(map[string]any)
	if row["voice_id"] != "voice_1" || row["voice_model_ref"] != "profile/model" ||
		row["voice_vendor_id"] != "vendor_1" || row["voice_timbre"] != "low" || row["voice_label"] != "Voice A" ||
		row["voice_description"] != "Low controlled male voice" || row["voice_sample_asset_id"] != "fas_sample" ||
		row["voice_sample_text"] != "Hello" || row["voice_sample_duration_sec"] != float64(3.5) {
		t.Fatalf("voice fields lost: %#v", row)
	}
}

func TestEpisodeRenumberShiftsOccupiedNumbers(t *testing.T) {
	dir := t.TempDir()
	series := library.NewSeriesStore(dir)
	episodes := library.NewEpisodeStore(dir)
	show, err := series.Create("重排序号测试", nil)
	if err != nil {
		t.Fatal(err)
	}
	create := func(n int) *port.EpisodeDetail {
		ep, err := episodes.Create(
			fmt.Sprintf("第 %d 集", n),
			map[string]any{"series_id": show.ID, "season_number": 1, "episode_number": n},
		)
		if err != nil {
			t.Fatalf("create episode %d: %v", n, err)
		}
		return ep
	}
	e1 := create(1)
	create(2)
	e3 := create(3)
	create(4)

	moved, err := episodes.Renumber(e3.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if moved.EpisodeNumber != 1 || moved.State["episode_number"] != 1 {
		t.Fatalf("moved episode: %#v", moved)
	}
	assertNumbers := func(want []int) {
		list, err := series.ListEpisodes(show.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != len(want) {
			t.Fatalf("episode count=%d want %d", len(list), len(want))
		}
		for i, n := range want {
			if list[i].EpisodeNumber != n {
				t.Fatalf("episode order=%v want %v", numbers(list), want)
			}
		}
		return
	}
	assertNumbers([]int{1, 2, 3, 4})

	moved, err = episodes.Renumber(e1.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if moved.EpisodeNumber != 10 || moved.State["episode_number"] != 10 {
		t.Fatalf("moved episode state: %#v", moved)
	}
	// e3=1, e2=2, e4=3, e1=10.
	assertNumbers([]int{1, 2, 3, 10})
}

func numbers(list []port.SeriesEpisodeSummary) []int {
	out := make([]int, 0, len(list))
	for _, row := range list {
		out = append(out, row.EpisodeNumber)
	}
	return out
}
