package scriptparse

import "testing"

func TestRematchDoesNotPromoteEpisodeEntities(t *testing.T) {
	roster := &ExistingRoster{Characters: []ExistingCharacter{{
		ID: "char_luchen", Name: "陆沉", Scope: ScopeEpisode,
		Looks: []ExistingLook{{ID: "char_luchen_default", Label: "默认", Scope: ScopeEpisode}},
	}}}
	pipe := &ScriptPipeline{EntityRegistry: &EntityRegistry{Characters: []RegistryCharacter{{
		CharacterID: "char_new", Name: "陆沉", Decision: DecisionCreate, Scope: ScopeSeries,
		Looks: []RegistryLook{{LookID: "look_new", Label: "默认", Decision: DecisionCreate, Scope: ScopeSeries}},
	}}}}
	RematchRegistryToExistingRoster(pipe, roster)
	c := pipe.EntityRegistry.Characters[0]
	if c.CharacterID != "char_luchen" || c.Decision != DecisionReuse {
		t.Fatalf("the existing entity must be referenced, not duplicated: %+v", c)
	}
	if c.Scope != ScopeEpisode {
		t.Fatalf("reusing an episode entity must not promote it to series, got %s", c.Scope)
	}
	if c.Looks[0].Scope != ScopeEpisode {
		t.Fatalf("look scope must follow the catalog entry, got %s", c.Looks[0].Scope)
	}
}

func TestRematchInheritsSeriesScope(t *testing.T) {
	roster := &ExistingRoster{Characters: []ExistingCharacter{{ID: "char_lu_chen", Name: "陆沉", Scope: ScopeSeries}}}
	pipe := &ScriptPipeline{EntityRegistry: &EntityRegistry{Characters: []RegistryCharacter{{CharacterID: "char_new", Name: "陆沉", Decision: DecisionCreate}}}}
	RematchRegistryToExistingRoster(pipe, roster)
	c := pipe.EntityRegistry.Characters[0]
	if c.CharacterID != "char_lu_chen" || c.Scope != ScopeSeries {
		t.Fatalf("a series library entry must be referenced as series: %+v", c)
	}
}

func TestDuplicateCatalogNamesPreferSeriesEntry(t *testing.T) {
	roster := &ExistingRoster{Characters: []ExistingCharacter{
		{ID: "char_episode_copy", Name: "陆沉", Scope: ScopeEpisode},
		{ID: "char_series_canon", Name: "陆沉", Scope: ScopeSeries},
	}}
	pipe := &ScriptPipeline{EntityRegistry: &EntityRegistry{Characters: []RegistryCharacter{{CharacterID: "char_new", Name: "陆沉", Decision: DecisionCreate}}}}
	RematchRegistryToExistingRoster(pipe, roster)
	if got := pipe.EntityRegistry.Characters[0].CharacterID; got != "char_series_canon" {
		t.Fatalf("duplicate names must resolve to the series-library entry, got %s", got)
	}
}

func TestNewEntityCannotSelfDeclareSeriesScope(t *testing.T) {
	reg := &EntityRegistry{
		Characters: []RegistryCharacter{{CharacterID: "char_new", Decision: DecisionCreate, Scope: ScopeSeries,
			Looks: []RegistryLook{{LookID: "look_new", Decision: DecisionCreate, Scope: ScopeSeries}}}},
		Locations: []RegistryLocation{{LocationID: "loc_new", Decision: DecisionCreate, Scope: ScopeSeries}},
		Props:     []RegistryProp{{ElementID: "el_new", Decision: DecisionCreate, Scope: ScopeSeries}},
	}
	forceEpisodeScopeForNewEntities(reg)
	if reg.Characters[0].Scope != ScopeEpisode || reg.Characters[0].Looks[0].Scope != ScopeEpisode ||
		reg.Locations[0].Scope != ScopeEpisode || reg.Props[0].Scope != ScopeEpisode {
		t.Fatal("a newly created entity can never be series-scoped by the parser")
	}
}

func TestPropRematchReusesCatalogEntry(t *testing.T) {
	roster := &ExistingRoster{Props: []ExistingProp{{ID: "prop_yupei", Name: "玉佩", Scope: ScopeSeries}}}
	pipe := &ScriptPipeline{EntityRegistry: &EntityRegistry{Props: []RegistryProp{{ElementID: "S001_E03", Name: "玉佩", Decision: DecisionCreate}}}}
	RematchRegistryToExistingRoster(pipe, roster)
	prop := pipe.EntityRegistry.Props[0]
	if prop.ElementID != "prop_yupei" || prop.Decision != DecisionReuse || prop.Scope != ScopeSeries {
		t.Fatalf("the same prop must be referenced, not re-created: %+v", prop)
	}
}
