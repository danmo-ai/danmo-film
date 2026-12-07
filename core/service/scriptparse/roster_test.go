package scriptparse

import (
	"strings"
	"testing"
)

func TestComposeCharacterLookBody(t *testing.T) {
	b := composeCharacterLookBody(RegistryLook{Hair: "湿发", Wardrobe: "青衫", Accessories: "竹杖"})
	if b != "发型：湿发 | 服装：青衫 | 随身物：竹杖" {
		t.Fatalf("got %q", b)
	}
	if composeCharacterLookBody(RegistryLook{Body: "plain"}) != "plain" {
		t.Fatal("body preferred")
	}
}

func TestParseRegistryLooksEmpty(t *testing.T) {
	if looks := parseRegistryLooks(nil, "", "默认", "c1_look_"); len(looks) != 0 {
		t.Fatalf("%#v", looks)
	}
}

func TestRosterFromPipelineReuseCreate(t *testing.T) {
	pipe := &ScriptPipeline{
		Locale: "zh",
		EntityRegistry: &EntityRegistry{
			Characters: []RegistryCharacter{
				{
					CharacterID: "char_existing", Decision: DecisionReuse, Scope: ScopeSeries,
					Name: "行者", Role: "protagonist", VisualIdentity: "蓄须",
					Looks: []RegistryLook{{
						LookID: "look_old", Decision: DecisionReuse, Scope: ScopeSeries,
						Label: "青衫", Hair: "", Wardrobe: "青衫芒鞋", Accessories: "竹杖",
					}},
				},
				{
					CharacterID: "char_new", Decision: DecisionCreate, Scope: ScopeEpisode,
					Name: "路人", Role: "extra",
					Looks: []RegistryLook{{
						LookID: "char_new_default", Decision: DecisionCreate, Scope: ScopeEpisode,
						Label: "默认", Wardrobe: "褐衣",
					}},
				},
			},
			Locations: []RegistryLocation{
				{
					LocationID: "loc_rain", Decision: DecisionReuse, Scope: ScopeSeries, Name: "雨巷",
					Looks: []RegistryLook{{LookID: "sl1", Decision: DecisionReuse, Label: "夜", Body: "青石反光"}},
				},
			},
		},
	}
	chars, scenes := RosterFromPipeline(pipe)
	if len(chars) != 2 || len(scenes) != 1 {
		t.Fatalf("lens %d %d", len(chars), len(scenes))
	}
	if chars[0]["id"] != "char_existing" || chars[0]["episode_only"] != false {
		t.Fatalf("reuse char %#v", chars[0])
	}
	if chars[1]["episode_only"] != true {
		t.Fatalf("episode scope must be explicit in the UI projection %#v", chars[1])
	}
	looks0 := chars[0]["looks"].([]any)
	body := looks0[0].(map[string]any)["body"].(string)
	if body != "服装：青衫芒鞋 | 随身物：竹杖" {
		t.Fatalf("body %q", body)
	}
	if scenes[0]["id"] != "loc_rain" {
		t.Fatalf("scene %#v", scenes[0])
	}
}

func TestAttachRosterToEpisodeScopeAndPreserveMedia(t *testing.T) {
	pipe := &ScriptPipeline{EntityRegistry: &EntityRegistry{
		Characters: []RegistryCharacter{
			{CharacterID: "char_luchen", Name: "陆沉", Scope: ScopeEpisode, Looks: []RegistryLook{{LookID: "look_luchen", Label: "默认", Scope: ScopeEpisode}}},
			{CharacterID: "char_xingzhe", Name: "行者", Scope: ScopeSeries, Decision: DecisionReuse, Looks: []RegistryLook{{LookID: "look_new", Label: "本集", Scope: ScopeEpisode}}},
		},
		Locations: []RegistryLocation{{LocationID: "loc_command", Name: "指挥中心", Scope: ScopeEpisode, Looks: []RegistryLook{{LookID: "look_command", Scope: ScopeEpisode}}}},
	}}
	state := map[string]any{
		"characters": []any{map[string]any{"id": "char_luchen", "looks": []any{map[string]any{"id": "look_luchen", "wardrobe_ref_asset_id": "fas_character"}}}},
		"scenes":     []any{map[string]any{"id": "loc_command", "looks": []any{map[string]any{"id": "look_command", "reference_asset_id": "fas_scene"}}}},
	}
	series := map[string]any{"characters": []any{map[string]any{"id": "char_xingzhe", "name": "行者", "looks": []any{map[string]any{"id": "look_master"}}}}}
	got := AttachRosterToEpisode(pipe, state, series)
	if len(got.Characters) != 1 || got.Characters[0]["id"] != "char_luchen" || len(got.Cast) != 2 {
		t.Fatalf("episode-owned cast lost: %#v", got)
	}
	looks := got.Characters[0]["looks"].([]any)
	if looks[0].(map[string]any)["wardrobe_ref_asset_id"] != "fas_character" {
		t.Fatalf("character media lost: %#v", looks)
	}
	if len(got.Scenes) != 1 || got.Scenes[0]["looks"].([]any)[0].(map[string]any)["reference_asset_id"] != "fas_scene" {
		t.Fatalf("scene media lost: %#v", got.Scenes)
	}
	if got.Cast[1]["character_id"] != "char_xingzhe" || got.Cast[1]["source"] != "series" {
		t.Fatalf("series link lost: %#v", got.Cast)
	}
}

func TestFormatExistingRosterBlock(t *testing.T) {
	s := formatExistingRosterBlock(&ExistingRoster{
		Characters: []ExistingCharacter{{
			ID: "c1", Name: "行者", VisualIdentity: "蓄须",
			Looks: []ExistingLook{{ID: "l1", Label: "默认", Body: "青衫"}},
		}},
		Scenes: []ExistingScene{{
			ID: "s1", Name: "雨巷",
			Looks: []ExistingLook{{ID: "sl1", Label: "夜", Body: "反光"}},
		}},
	})
	if !containsAll(s, "character_id=c1", "行者", "look_id=l1", "location_id=s1", "雨巷", "scope=series") {
		t.Fatalf("block %q", s)
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

func TestRematchRegistryToExistingRoster(t *testing.T) {
	pipe := &ScriptPipeline{
		EntityRegistry: &EntityRegistry{
			Characters: []RegistryCharacter{{
				CharacterID: "tmp_xingzhe", Decision: DecisionCreate, Scope: ScopeEpisode,
				Name: "行者", Aliases: []string{"他"},
				Looks: []RegistryLook{{LookID: "tmp_look", Decision: DecisionCreate, Label: "默认", Wardrobe: "青衫"}},
			}},
			Locations: []RegistryLocation{{
				LocationID: "tmp_rain", Decision: DecisionCreate, Scope: ScopeEpisode, Name: "雨巷",
				Looks: []RegistryLook{{LookID: "tmp_sl", Decision: DecisionCreate, Label: "夜", Body: "湿"}},
			}},
		},
		StoryMap: &StoryMap{},
	}
	roster := &ExistingRoster{
		Characters: []ExistingCharacter{{
			ID: "char_xingzhe", Name: "行者",
			Looks: []ExistingLook{{ID: "look_default", Label: "默认", Body: "青衫芒鞋"}},
		}},
		Scenes: []ExistingScene{{
			ID: "loc_rain", Name: "雨巷",
			Looks: []ExistingLook{{ID: "sl_night", Label: "夜", Body: "青石反光"}},
		}},
	}
	RematchRegistryToExistingRoster(pipe, roster)
	c := pipe.EntityRegistry.Characters[0]
	if c.Decision != DecisionReuse || c.ExistingCharacterID != "char_xingzhe" || c.CharacterID != "char_xingzhe" {
		t.Fatalf("char rematch failed: %#v", c)
	}
	if c.Looks[0].Decision != DecisionReuse || c.Looks[0].ExistingLookID != "look_default" {
		t.Fatalf("look rematch failed: %#v", c.Looks[0])
	}
	loc := pipe.EntityRegistry.Locations[0]
	if loc.Decision != DecisionReuse || loc.ExistingLocationID != "loc_rain" || loc.LocationID != "loc_rain" {
		t.Fatalf("loc rematch failed: %#v", loc)
	}
	if pipe.StoryMap.Characters[0].CharacterID != "char_xingzhe" {
		t.Fatal("story map not synced")
	}
}

func TestLintReuseMissingID(t *testing.T) {
	pipe := &ScriptPipeline{
		EntityRegistry: &EntityRegistry{
			Characters: []RegistryCharacter{
				{CharacterID: "c1", Name: "甲", Role: "protagonist", Decision: DecisionReuse, VisualIdentity: "短发"},
			},
		},
	}
	findings := LintPipeline(pipe)
	saw := false
	for _, f := range findings {
		if f.FieldPath == "entity_registry.characters[0].existing_character_id" {
			saw = true
		}
	}
	if !saw {
		t.Fatalf("expected reuse id finding: %#v", findings)
	}
}

func TestNormalizeEntityRegistrySanitizesRoleAndKeepsOneLead(t *testing.T) {
	reg := &EntityRegistry{Characters: []RegistryCharacter{
		{Name: "陆沉", Role: "技术中队新来的硕士，公大电子信息工程毕业"},
		{Name: "刘明", Role: "网安支队长"},
		{Name: "老王", Role: ""},
	}}
	NormalizeEntityRegistry(reg, "zh")
	if reg.Characters[0].Role != "protagonist" {
		t.Fatalf("expected first character promoted to protagonist, got %q", reg.Characters[0].Role)
	}
	for i := 1; i < len(reg.Characters); i++ {
		if reg.Characters[i].Role != "supporting" {
			t.Fatalf("expected supporting, got %q", reg.Characters[i].Role)
		}
	}
}

func TestEnsureSingleProtagonistDemotesExtras(t *testing.T) {
	reg := &EntityRegistry{Characters: []RegistryCharacter{
		{Name: "A", Role: "protagonist"},
		{Name: "B", Role: "protagonist"},
		{Name: "C", Role: "extra"},
	}}
	ensureSingleProtagonist(reg)
	if reg.Characters[0].Role != "protagonist" || reg.Characters[1].Role != "supporting" || reg.Characters[2].Role != "extra" {
		t.Fatalf("roles %#v", reg.Characters)
	}
}

func TestNormalizeCharacterVoicePresets(t *testing.T) {
	reg := &EntityRegistry{Characters: []RegistryCharacter{
		{Name: "陆沉", Role: "protagonist", GenderPresentation: "男", VoicePresetID: "deep_calm_male"},
		{Name: "林娜", Role: "supporting", GenderPresentation: "女", VoicePresetID: "not_a_preset"},
		{Name: "老王", Role: "supporting", GenderPresentation: "男", VoicePresetID: "cold_sharp_male", VoiceDescription: "手工音色"},
	}}
	NormalizeCharacterVoicePresets(reg)
	if reg.Characters[0].VoiceDescription == "" {
		t.Fatalf("valid preset not normalized: %#v", reg.Characters[0])
	}
	if reg.Characters[1].VoicePresetID == "not_a_preset" || reg.Characters[1].VoiceDescription == "" {
		t.Fatalf("invalid preset not recovered: %#v", reg.Characters[1])
	}
	if reg.Characters[2].VoiceDescription != "冷峻、锋利、吐字利落的青年男声" {
		t.Fatalf("existing preset not preserved: %#v", reg.Characters[2])
	}
	prompt := voicePresetPrompt()
	for _, preset := range VoicePresets() {
		if !strings.Contains(prompt, preset.ID) || !strings.Contains(prompt, preset.Description) {
			t.Fatalf("preset prompt missing %s", preset.ID)
		}
	}
}

func TestNormalizeVisualStyle(t *testing.T) {
	if style, ok := NormalizeVisualStyle("ink_wash", ""); !ok || style.ID != "ink_wash" {
		t.Fatalf("valid style not found: %#v %v", style, ok)
	}
	if style, ok := NormalizeVisualStyle("not_a_style", "蜡笔手绘，粗糙纸纹"); !ok || style.ID != "crayon" {
		t.Fatalf("style inference failed: %#v %v", style, ok)
	}
	prompt := visualStylePrompt()
	for _, style := range VisualStyles() {
		if !strings.Contains(prompt, style.ID) || !strings.Contains(prompt, style.Label) {
			t.Fatalf("visual style prompt missing %s", style.ID)
		}
	}
}
