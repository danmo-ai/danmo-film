package scriptparse

import "testing"

func TestReferenceRebindingIsNotIdentityChange(t *testing.T) {
	if isImmutableIDField("shot_list[2].location_id", "location_id") {
		t.Fatal("a shot's location reference must be rebindable")
	}
	if isImmutableIDField("shot_list[2].blocking.subjects[0].character_id", "character_id") {
		t.Fatal("a blocking subject reference must be rebindable")
	}
	if !isImmutableIDField("entity_registry.locations[0].location_id", "location_id") {
		t.Fatal("a registry location id is identity and must stay immutable")
	}
	if !isImmutableIDField("shot_list[2].shot_id", "shot_id") {
		t.Fatal("the shot id must stay immutable")
	}
	if !isImmutableIDField("shot_list[2].dialogue_lines[0].occurrence_id", "occurrence_id") {
		t.Fatal("a dialogue occurrence binding is story canon and must stay immutable")
	}
}
