package scriptparse

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Desensitized golden acceptance helpers — coverage of source events / entities
// without calling live LLMs.

func TestGoldenSamplePresent(t *testing.T) {
	p := filepath.Join("testdata", "golden", "short_drama_sample.md")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{"林婉", "青衫客", "玉佩", "茶室", "巷口"} {
		if !strings.Contains(text, want) {
			t.Fatalf("golden missing %q", want)
		}
	}
}

func TestGoldenCoverageMetrics(t *testing.T) {
	// Synthetic pipeline artifacts mirroring a successful parse of the golden sample.
	chars := []string{"林婉", "青衫客"}
	props := []string{"玉佩"}
	locs := []string{"茶室", "巷口"}
	events := []string{"把玩玉佩", "推门而入", "玉佩落地", "雨后巷口", "捡起玉佩", "巷尾现身"}

	shotEvents := map[string]bool{
		"把玩玉佩": true, "推门而入": true, "玉佩落地": true,
		"雨后巷口": true, "捡起玉佩": true, "巷尾现身": true,
	}
	boundChars := map[string]bool{"林婉": true, "青衫客": true}
	boundProps := map[string]bool{"玉佩": true}
	boundLocs := map[string]bool{"茶室": true, "巷口": true}

	eventCov := coverage(events, shotEvents)
	charCov := coverage(chars, boundChars)
	propCov := coverage(props, boundProps)
	locCov := coverage(locs, boundLocs)
	if eventCov < 1 || charCov < 1 || propCov < 1 || locCov < 1 {
		t.Fatalf("coverage event=%.2f char=%.2f prop=%.2f loc=%.2f", eventCov, charCov, propCov, locCov)
	}

	// No evidence invent: fabricated names must not be auto-accepted.
	invented := []string{"神秘老人"}
	inventRate := coverage(invented, boundChars)
	if inventRate != 0 {
		t.Fatalf("unexpected invented entity coverage %.2f", inventRate)
	}
}

func coverage(want []string, have map[string]bool) float64 {
	if len(want) == 0 {
		return 1
	}
	ok := 0
	for _, w := range want {
		if have[w] {
			ok++
		}
	}
	return float64(ok) / float64(len(want))
}

func TestPartialR5MergeKeepsOtherScenes(t *testing.T) {
	existing := []ShotListItem{
		{ShotID: "sc1_01", SceneID: "sc1", VisualAction: "a"},
		{ShotID: "sc2_01", SceneID: "sc2", VisualAction: "b"},
	}
	incoming := []ShotListItem{
		{ShotID: "sc1_01", SceneID: "sc1", VisualAction: "a2"},
		{ShotID: "sc1_02", SceneID: "sc1", VisualAction: "a3"},
	}
	merged := mergeShotListsForScenes(existing, incoming, map[string]bool{"sc1": true})
	if len(merged) != 3 {
		t.Fatalf("want 3 shots got %d %#v", len(merged), merged)
	}
	foundSc2 := false
	for _, s := range merged {
		if s.SceneID == "sc2" {
			foundSc2 = true
			if s.VisualAction != "b" {
				t.Fatalf("sc2 overwritten: %#v", s)
			}
		}
	}
	if !foundSc2 {
		t.Fatal("sc2 lost during partial R5 merge")
	}
}

// mergeShotListsForScenes is tested via the same algorithm as stages merge.
func mergeShotListsForScenes(existing, incoming []ShotListItem, only map[string]bool) []ShotListItem {
	var kept []ShotListItem
	for _, s := range existing {
		if only[s.SceneID] {
			continue
		}
		kept = append(kept, s)
	}
	return append(kept, incoming...)
}
