package scriptparse

import (
	"fmt"
	"strings"
)

func NormalizeEntityRegistry(reg *EntityRegistry, locale string) {
	if reg == nil {
		return
	}
	assign := !reg.IDsAssigned
	for i := range reg.Characters {
		c := &reg.Characters[i]
		if assign {
			c.CharacterID = resolveCharacterID(*c, c.Name)
		}
		c.Role = sanitizeCastRole(c.Role)
		normalizeCharacterLooks(c, locale, assign)
	}
	for i := range reg.Locations {
		loc := &reg.Locations[i]
		if assign {
			loc.LocationID = resolveLocationID(*loc, loc.Name)
		}
		normalizeLocationLooks(loc, locale, assign)
	}
	reg.IDsAssigned = true
	ensureSingleProtagonist(reg)
	NormalizeCharacterVoicePresets(reg)
}

// ensureSingleProtagonist keeps the registry at exactly one protagonist. Models
// routinely put a description in `role` (never "protagonist"), or mark several
// leads; downstream gates require one lead and the rest supporting.
func ensureSingleProtagonist(reg *EntityRegistry) {
	if reg == nil || len(reg.Characters) == 0 {
		return
	}
	lead := -1
	for i := range reg.Characters {
		if reg.Characters[i].Role != "protagonist" {
			continue
		}
		if lead < 0 {
			lead = i
		} else {
			reg.Characters[i].Role = "supporting"
		}
	}
	if lead < 0 {
		lead = 0
		reg.Characters[0].Role = "protagonist"
	}
	for i := range reg.Characters {
		if i != lead && reg.Characters[i].Role == "protagonist" {
			reg.Characters[i].Role = "supporting"
		}
	}
}

func sanitizeDecision(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case DecisionReuse:
		return DecisionReuse
	case DecisionCreate:
		return DecisionCreate
	default:
		return ""
	}
}

func sanitizeScope(s string, decision string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case ScopeSeries:
		return ScopeSeries
	case ScopeEpisode:
		return ScopeEpisode
	}
	if decision == DecisionReuse {
		return ScopeSeries
	}
	if decision == DecisionCreate {
		return ScopeEpisode
	}
	return ""
}

func defaultLookLabel(locale string) string {
	if NormalizeLocale(locale) == "zh" {
		return "默认"
	}
	return "default"
}

func composeCharacterLookBody(lk RegistryLook) string {
	if b := strings.TrimSpace(lk.Body); b != "" {
		return b
	}
	var parts []string
	if h := strings.TrimSpace(lk.Hair); h != "" {
		parts = append(parts, "发型："+h)
	}
	if w := strings.TrimSpace(lk.Wardrobe); w != "" {
		parts = append(parts, "服装："+w)
	}
	if a := strings.TrimSpace(lk.Accessories); a != "" {
		parts = append(parts, "随身物："+a)
	}
	return strings.Join(parts, " | ")
}

func characterHasLookDesc(c RegistryCharacter) bool {
	for _, lk := range c.Looks {
		if composeCharacterLookBody(lk) != "" {
			return true
		}
	}
	return false
}

func locationHasLookDesc(loc RegistryLocation) bool {
	if strings.TrimSpace(loc.Body) != "" {
		return true
	}
	for _, lk := range loc.Looks {
		if strings.TrimSpace(lk.Body) != "" {
			return true
		}
	}
	return false
}

func primaryLookBody(c RegistryCharacter) string {
	if len(c.Looks) > 0 {
		return composeCharacterLookBody(c.Looks[0])
	}
	return ""
}

func primaryLocationBody(loc RegistryLocation) string {
	if len(loc.Looks) > 0 {
		if b := strings.TrimSpace(loc.Looks[0].Body); b != "" {
			return b
		}
	}
	return strings.TrimSpace(loc.Body)
}

// defaultLookID returns the entity's first real look. An entity without looks
// has no valid look reference; inventing "<id>_default" created continuity
// bindings that no character actually owned and made the blueprint unapprovable.
func defaultLookID(entityID string, looks []RegistryLook) string {
	for _, look := range looks {
		if id := strings.TrimSpace(look.LookID); id != "" {
			return id
		}
	}
	return ""
}

// normalizeRegistryIdentityText trims sentence-final punctuation from identity
// fields. A repair often returns the right short label with a full stop, which
// the narrative-sentence lint rule then reports again and keeps the draft stuck
// in needs_human. Punctuation is not part of an identity fact.
func normalizeRegistryIdentityText(pipe *ScriptPipeline) {
	if pipe == nil || pipe.EntityRegistry == nil {
		return
	}
	for i := range pipe.EntityRegistry.Characters {
		c := &pipe.EntityRegistry.Characters[i]
		c.IdentityBaseline = trimIdentityPunctuation(c.IdentityBaseline)
		c.VisualIdentity = trimIdentityPunctuation(c.VisualIdentity)
	}
}

func trimIdentityPunctuation(value string) string {
	return strings.TrimRight(strings.TrimSpace(value), "。．.！!？?；;，,")
}

// syncStoryMapRegistry keeps StoryMap.Characters/Locations a projection of the
// authoritative entity registry. A repair rewrites EntityRegistry directly; the
// story map must not keep the pre-repair copy, or prompts and the UI show stale
// identity text after a successful fix.
func syncStoryMapRegistry(pipe *ScriptPipeline) {
	if pipe == nil || pipe.StoryMap == nil || pipe.EntityRegistry == nil {
		return
	}
	pipe.StoryMap.Characters = append([]RegistryCharacter{}, pipe.EntityRegistry.Characters...)
	pipe.StoryMap.Locations = append([]RegistryLocation{}, pipe.EntityRegistry.Locations...)
}

func parseRegistryLooks(raw []map[string]any, lookBodyFallback, defaultLabel, idPrefix string) []RegistryLook {
	var out []RegistryLook
	for i, m := range raw {
		label := strings.TrimSpace(asString(m["label"]))
		if label == "" {
			label = defaultLabel
		}
		dec := sanitizeDecision(asString(m["decision"]))
		scope := sanitizeScope(asString(m["scope"]), dec)
		existID := strings.TrimSpace(asString(m["existing_look_id"]))
		lookID := strings.TrimSpace(asString(m["look_id"]))
		if lookID == "" && dec == DecisionReuse && existID != "" {
			lookID = existID
		}
		if lookID == "" {
			lookID = fmt.Sprintf("%s%d", idPrefix, i)
		}
		lk := RegistryLook{
			LookID:         lookID,
			Decision:       dec,
			ExistingLookID: existID,
			Scope:          scope,
			Label:          label,
			Hair:           strings.TrimSpace(asString(m["hair"])),
			Wardrobe:       strings.TrimSpace(asString(m["wardrobe"])),
			Accessories:    strings.TrimSpace(asString(m["accessories"])),
			Body:           strings.TrimSpace(asString(m["body"])),
		}
		out = append(out, lk)
	}
	if len(out) == 0 && strings.TrimSpace(lookBodyFallback) != "" {
		out = append(out, RegistryLook{
			LookID:   idPrefix + "0",
			Decision: DecisionCreate,
			Scope:    ScopeEpisode,
			Label:    defaultLabel,
			Wardrobe: strings.TrimSpace(lookBodyFallback),
			Body:     strings.TrimSpace(lookBodyFallback),
		})
	}
	return out
}

// reusableRegistryText returns the part of a stored identity field that is safe
// to present as reusable canon. A value that leaked episode action or scene
// context is not canon: omit it so the new draft regenerates the field from the
// script instead of copying the defect forward on every reparse.
func reusableRegistryText(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	probe := strings.TrimRight(value, "。.")
	if probe == "" || looksLikeNarrativeOrScene(probe) {
		return ""
	}
	return value
}

func formatExistingRosterBlock(roster *ExistingRoster) string {
	if roster == nil {
		return ""
	}
	var blocks []string
	if len(roster.Characters) > 0 {
		var lines []string
		lines = append(lines, "Series / 剧级共享角色与装扮（脚本提到同一人/同一套装扮时必须 reuse 下列 id）：")
		for _, ch := range roster.Characters {
			id := strings.TrimSpace(ch.ID)
			name := strings.TrimSpace(ch.Name)
			if id == "" && name == "" {
				continue
			}
			desc := reusableRegistryText(ch.VisualIdentity)
			if base := reusableRegistryText(ch.IdentityBaseline); base != "" {
				if desc != "" {
					desc = base + "；" + desc
				} else {
					desc = base
				}
			}
			head := fmt.Sprintf("- character_id=%s name=%s scope=series", id, name)
			if len(ch.Aliases) > 0 {
				head += fmt.Sprintf(" aliases=%v", ch.Aliases)
			}
			if desc != "" {
				head += " identity=" + desc
			}
			lines = append(lines, head)
			for _, lk := range ch.Looks {
				lid := strings.TrimSpace(lk.ID)
				llabel := strings.TrimSpace(lk.Label)
				lbody := strings.TrimSpace(lk.Body)
				if lid == "" && llabel == "" && lbody == "" {
					continue
				}
				lines = append(lines, fmt.Sprintf("  look_id=%s label=%s body=%s", lid, llabel, lbody))
			}
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}
	if len(roster.Scenes) > 0 {
		var lines []string
		lines = append(lines, "Series / 剧级共享场景与变体（脚本提到同一场景时必须 reuse 下列 id）：")
		for _, sc := range roster.Scenes {
			id := strings.TrimSpace(sc.ID)
			name := strings.TrimSpace(sc.Name)
			if id == "" && name == "" {
				continue
			}
			lines = append(lines, fmt.Sprintf("- location_id=%s name=%s scope=series", id, name))
			for _, lk := range sc.Looks {
				lid := strings.TrimSpace(lk.ID)
				llabel := strings.TrimSpace(lk.Label)
				lbody := strings.TrimSpace(lk.Body)
				if lid == "" && llabel == "" && lbody == "" {
					continue
				}
				lines = append(lines, fmt.Sprintf("  look_id=%s label=%s body=%s", lid, llabel, lbody))
			}
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}
	if len(roster.Props) > 0 {
		var lines []string
		lines = append(lines, "Series / 剧级共享道具（脚本提到同一道具时必须 reuse 下列 id）：")
		for _, p := range roster.Props {
			if strings.TrimSpace(p.ID) == "" && strings.TrimSpace(p.Name) == "" {
				continue
			}
			line := fmt.Sprintf("- prop_id=%s name=%s", p.ID, p.Name)
			if p.Category != "" {
				line += " category=" + p.Category
			}
			if p.Description != "" {
				line += " description=" + p.Description
			}
			lines = append(lines, line)
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}
	return strings.Join(blocks, "\n\n")
}

func resolveCharacterID(c RegistryCharacter, name string) string {
	if c.Decision == DecisionReuse && strings.TrimSpace(c.ExistingCharacterID) != "" {
		return strings.TrimSpace(c.ExistingCharacterID)
	}
	if id := strings.TrimSpace(c.CharacterID); id != "" && id != "char_xxx" {
		return id
	}
	return newEntityID("chr_")
}

func resolveLocationID(loc RegistryLocation, name string) string {
	if loc.Decision == DecisionReuse && strings.TrimSpace(loc.ExistingLocationID) != "" {
		return strings.TrimSpace(loc.ExistingLocationID)
	}
	if id := strings.TrimSpace(loc.LocationID); id != "" && id != "loc_xxx" {
		return id
	}
	return newEntityID("loc_")
}

func normalizeCharacterLooks(c *RegistryCharacter, locale string, assign bool) {
	label := defaultLookLabel(locale)
	for i := range c.Looks {
		lk := &c.Looks[i]
		if lk.Decision == "" {
			if lk.ExistingLookID != "" {
				lk.Decision = DecisionReuse
			} else {
				lk.Decision = DecisionCreate
			}
		}
		if strings.TrimSpace(lk.Scope) == "" {
			lk.Scope = firstNonEmpty(c.Scope, ScopeEpisode)
		} else {
			lk.Scope = sanitizeScope(lk.Scope, lk.Decision)
		}
		if lk.Label == "" {
			lk.Label = label
		}
		if lk.Decision == DecisionReuse && lk.ExistingLookID != "" {
			lk.LookID = lk.ExistingLookID
		} else if lk.LookID == "" {
			lk.LookID = fmt.Sprintf("%s_look_%d", c.CharacterID, i)
			if i == 0 {
				lk.LookID = c.CharacterID + "_default"
			}
		}
		if composed := composeCharacterLookBody(*lk); composed != "" {
			lk.Body = composed
		}
	}
}

func normalizeLocationLooks(loc *RegistryLocation, locale string, assign bool) {
	label := defaultLookLabel(locale)
	if len(loc.Looks) == 0 && strings.TrimSpace(loc.Body) != "" {
		loc.Looks = []RegistryLook{{
			LookID:   loc.LocationID + "_default",
			Decision: DecisionCreate,
			Scope:    ScopeEpisode,
			Label:    label,
			Body:     strings.TrimSpace(loc.Body),
		}}
	}
	for i := range loc.Looks {
		lk := &loc.Looks[i]
		if lk.Decision == "" {
			if lk.ExistingLookID != "" {
				lk.Decision = DecisionReuse
			} else {
				lk.Decision = DecisionCreate
			}
		}
		if strings.TrimSpace(lk.Scope) == "" {
			lk.Scope = firstNonEmpty(loc.Scope, ScopeEpisode)
		} else {
			lk.Scope = sanitizeScope(lk.Scope, lk.Decision)
		}
		if lk.Label == "" {
			lk.Label = label
		}
		if lk.Decision == DecisionReuse && lk.ExistingLookID != "" {
			lk.LookID = lk.ExistingLookID
		} else if lk.LookID == "" {
			lk.LookID = fmt.Sprintf("%s_look_%d", loc.LocationID, i)
			if i == 0 {
				lk.LookID = loc.LocationID + "_default"
			}
		}
	}
	if loc.Body == "" {
		loc.Body = primaryLocationBody(*loc)
	}
}

func episodeOnlyFromScope(scope, decision string) bool {
	// Never auto-stamp episode_only from decision=create. Models often emit create
	// even when the series catalog has the same name; attach soft-matches by name
	// unless the client explicitly sets episode_only.
	_ = scope
	_ = decision
	return false
}

func rosterNameKey(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func characterRosterKeys(c ExistingCharacter) []string {
	var keys []string
	if k := rosterNameKey(c.Name); k != "" {
		keys = append(keys, k)
	}
	for _, a := range c.Aliases {
		if k := rosterNameKey(a); k != "" {
			keys = append(keys, k)
		}
	}
	return keys
}

func uniqueRosterCharacter(roster *ExistingRoster, name string, aliases []string) *ExistingCharacter {
	if roster == nil {
		return nil
	}
	want := map[string]bool{}
	if k := rosterNameKey(name); k != "" {
		want[k] = true
	}
	for _, a := range aliases {
		if k := rosterNameKey(a); k != "" {
			want[k] = true
		}
	}
	if len(want) == 0 {
		return nil
	}
	var hits []ExistingCharacter
	for _, ch := range roster.Characters {
		keys := characterRosterKeys(ch)
		for _, k := range keys {
			if want[k] {
				hits = append(hits, ch)
				break
			}
		}
	}
	// Duplicate catalog entries from earlier naming drift must not disable reuse:
	// prefer the canonical series-library entry over an episode-scoped copy.
	if len(hits) > 1 {
		var series []ExistingCharacter
		for _, hit := range hits {
			if hit.Scope == ScopeSeries {
				series = append(series, hit)
			}
		}
		if len(series) == 1 {
			hits = series
		}
	}
	if len(hits) != 1 {
		return nil
	}
	return &hits[0]
}

func uniqueRosterScene(roster *ExistingRoster, name string) *ExistingScene {
	if roster == nil {
		return nil
	}
	want := rosterNameKey(name)
	if want == "" {
		return nil
	}
	var hits []ExistingScene
	for _, sc := range roster.Scenes {
		if rosterNameKey(sc.Name) == want {
			hits = append(hits, sc)
		}
	}
	if len(hits) > 1 {
		var series []ExistingScene
		for _, hit := range hits {
			if hit.Scope == ScopeSeries {
				series = append(series, hit)
			}
		}
		if len(series) == 1 {
			hits = series
		}
	}
	if len(hits) != 1 {
		return nil
	}
	return &hits[0]
}

func rematchLookToCatalog(lk *RegistryLook, catalog []ExistingLook) {
	if lk == nil || len(catalog) == 0 {
		return
	}
	if lk.Decision == DecisionReuse && strings.TrimSpace(lk.ExistingLookID) != "" {
		return
	}
	label := rosterNameKey(lk.Label)
	var hits []ExistingLook
	for _, cand := range catalog {
		if label != "" && rosterNameKey(cand.Label) == label {
			hits = append(hits, cand)
		}
	}
	if len(hits) != 1 && len(catalog) == 1 {
		hits = catalog
	}
	if len(hits) == 1 && strings.TrimSpace(hits[0].ID) != "" {
		lk.Decision = DecisionReuse
		lk.ExistingLookID = strings.TrimSpace(hits[0].ID)
		lk.LookID = lk.ExistingLookID
		lk.Scope = firstNonEmpty(hits[0].Scope, ScopeEpisode)
	}
}

// RematchRegistryToExistingRoster upgrades create→reuse when a registry entity
// uniquely matches the episode-level catalog by name/alias (and looks by label).
func RematchRegistryToExistingRoster(pipe *ScriptPipeline, roster *ExistingRoster) {
	if pipe == nil || pipe.EntityRegistry == nil || roster == nil {
		return
	}
	if len(roster.Characters) == 0 && len(roster.Scenes) == 0 && len(roster.Props) == 0 {
		return
	}
	for i := range pipe.EntityRegistry.Characters {
		c := &pipe.EntityRegistry.Characters[i]
		if c.Decision == DecisionReuse && strings.TrimSpace(c.ExistingCharacterID) != "" {
			if hit := findRosterCharacterByID(roster, c.ExistingCharacterID); hit != nil {
				for j := range c.Looks {
					rematchLookToCatalog(&c.Looks[j], hit.Looks)
				}
			}
			continue
		}
		hit := uniqueRosterCharacter(roster, c.Name, c.Aliases)
		if hit == nil {
			continue
		}
		c.Decision = DecisionReuse
		c.ExistingCharacterID = strings.TrimSpace(hit.ID)
		c.CharacterID = c.ExistingCharacterID
		// Reuse inherits the catalog entry's scope: reusing an episode-scoped
		// entity is a reference, never an automatic promotion to the series.
		c.Scope = firstNonEmpty(hit.Scope, ScopeEpisode)
		for j := range c.Looks {
			rematchLookToCatalog(&c.Looks[j], hit.Looks)
		}
	}
	for i := range pipe.EntityRegistry.Locations {
		loc := &pipe.EntityRegistry.Locations[i]
		if loc.Decision == DecisionReuse && strings.TrimSpace(loc.ExistingLocationID) != "" {
			if hit := findRosterSceneByID(roster, loc.ExistingLocationID); hit != nil {
				for j := range loc.Looks {
					rematchLookToCatalog(&loc.Looks[j], hit.Looks)
				}
			}
			continue
		}
		hit := uniqueRosterScene(roster, loc.Name)
		if hit == nil {
			continue
		}
		loc.Decision = DecisionReuse
		loc.ExistingLocationID = strings.TrimSpace(hit.ID)
		loc.LocationID = loc.ExistingLocationID
		loc.Scope = firstNonEmpty(hit.Scope, ScopeEpisode)
		for j := range loc.Looks {
			rematchLookToCatalog(&loc.Looks[j], hit.Looks)
		}
	}
	// Props are matched too: without this, every scene breakdown re-created the
	// same prop under a new scene-scoped id on every parse.
	for i := range pipe.EntityRegistry.Props {
		prop := &pipe.EntityRegistry.Props[i]
		if prop.Decision == DecisionReuse && strings.TrimSpace(prop.ExistingElementID) != "" {
			continue
		}
		hit := uniqueRosterProp(roster, prop.Name)
		if hit == nil {
			continue
		}
		prop.Decision = DecisionReuse
		prop.ExistingElementID = strings.TrimSpace(hit.ID)
		prop.ElementID = prop.ExistingElementID
		prop.Scope = firstNonEmpty(hit.Scope, ScopeEpisode)
	}
	// Series scope is a human decision made in the library, never an LLM choice.
	forceEpisodeScopeForNewEntities(pipe.EntityRegistry)
	if pipe.StoryMap != nil {
		pipe.StoryMap.Characters = append([]RegistryCharacter{}, pipe.EntityRegistry.Characters...)
		pipe.StoryMap.Locations = append([]RegistryLocation{}, pipe.EntityRegistry.Locations...)
	}
}

func findRosterCharacterByID(roster *ExistingRoster, id string) *ExistingCharacter {
	id = strings.TrimSpace(id)
	if roster == nil || id == "" {
		return nil
	}
	for i := range roster.Characters {
		if strings.TrimSpace(roster.Characters[i].ID) == id {
			return &roster.Characters[i]
		}
	}
	return nil
}

func findRosterSceneByID(roster *ExistingRoster, id string) *ExistingScene {
	id = strings.TrimSpace(id)
	if roster == nil || id == "" {
		return nil
	}
	for i := range roster.Scenes {
		if strings.TrimSpace(roster.Scenes[i].ID) == id {
			return &roster.Scenes[i]
		}
	}
	return nil
}

// uniqueRosterProp matches a prop by name, preferring the series-library entry
// when an episode-scoped duplicate exists.
func uniqueRosterProp(roster *ExistingRoster, name string) *ExistingProp {
	if roster == nil {
		return nil
	}
	want := rosterNameKey(name)
	if want == "" {
		return nil
	}
	var hits []ExistingProp
	for _, prop := range roster.Props {
		if rosterNameKey(prop.Name) == want {
			hits = append(hits, prop)
		}
	}
	if len(hits) > 1 {
		var series []ExistingProp
		for _, hit := range hits {
			if hit.Scope == ScopeSeries {
				series = append(series, hit)
			}
		}
		if len(series) == 1 {
			hits = series
		}
	}
	if len(hits) != 1 {
		return nil
	}
	return &hits[0]
}

// forceEpisodeScopeForNewEntities enforces the product rule that series scope is
// a human decision made in the library, never an LLM suggestion. Only a reuse of
// an already series-scoped catalog entry may carry series scope.
func forceEpisodeScopeForNewEntities(reg *EntityRegistry) {
	if reg == nil {
		return
	}
	isNew := func(decision, existingID string) bool {
		return decision != DecisionReuse || strings.TrimSpace(existingID) == ""
	}
	for i := range reg.Characters {
		c := &reg.Characters[i]
		if isNew(c.Decision, c.ExistingCharacterID) {
			c.Scope = ScopeEpisode
		}
		for j := range c.Looks {
			if isNew(c.Looks[j].Decision, c.Looks[j].ExistingLookID) {
				c.Looks[j].Scope = ScopeEpisode
			}
		}
	}
	for i := range reg.Locations {
		l := &reg.Locations[i]
		if isNew(l.Decision, l.ExistingLocationID) {
			l.Scope = ScopeEpisode
		}
		for j := range l.Looks {
			if isNew(l.Looks[j].Decision, l.Looks[j].ExistingLookID) {
				l.Looks[j].Scope = ScopeEpisode
			}
		}
	}
	for i := range reg.Props {
		if isNew(reg.Props[i].Decision, reg.Props[i].ExistingElementID) {
			reg.Props[i].Scope = ScopeEpisode
		}
	}
}
