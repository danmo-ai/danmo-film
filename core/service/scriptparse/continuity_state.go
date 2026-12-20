package scriptparse

import "fmt"

// ReviewContinuityDeterministic carries forward the previous approved state and
// applies explicit state deltas. It never invents a missing state transition.
func ReviewContinuityDeterministic(pipe *ScriptPipeline) error {
	if pipe == nil || pipe.Continuity == nil {
		return nil
	}
	// A previous episode's cast must never appear as this episode's continuity.
	SanitizeContinuityRoster(pipe)
	byScene := map[string]int{}
	for i := range pipe.Continuity.SceneStates {
		byScene[pipe.Continuity.SceneStates[i].SceneID] = i
	}
	looks := map[string]string{}
	states := map[string]string{}
	holders := map[string]string{}
	props := map[string]string{}
	if pipe.ContinuityBridge != nil {
		for k, v := range pipe.ContinuityBridge.ExitState.CharacterLookIDs {
			looks[k] = v
		}
		for k, v := range pipe.ContinuityBridge.ExitState.CharacterStates {
			states[k] = v
		}
		for k, v := range pipe.ContinuityBridge.ExitState.PropHolderIDs {
			holders[k] = v
		}
		for k, v := range pipe.ContinuityBridge.ExitState.PropStates {
			props[k] = v
		}
	}
	for _, sc := range pipe.SceneIndex {
		i, ok := byScene[sc.SceneID]
		if !ok {
			return fmt.Errorf("continuity state missing for %s", sc.SceneID)
		}
		st := &pipe.Continuity.SceneStates[i]
		if st.CharacterLookIDs == nil {
			st.CharacterLookIDs = map[string]string{}
		}
		if st.CharacterStates == nil {
			st.CharacterStates = map[string]string{}
		}
		if st.PropHolderIDs == nil {
			st.PropHolderIDs = map[string]string{}
		}
		if st.PropStates == nil {
			st.PropStates = map[string]string{}
		}
		art := pipe.SceneArtifacts[sc.SceneID]
		if art != nil && art.Breakdown != nil {
			for _, id := range art.Breakdown.CastPresentIDs {
				if look := looks[id]; look != "" {
					st.CharacterLookIDs[id] = look
				}
				if value := states[id]; value != "" {
					st.CharacterStates[id] = value
				}
			}
			for _, name := range art.Breakdown.CastPresent {
				if c := characterByName(pipe, name); c != nil {
					id := c.CharacterID
					if look := looks[id]; look != "" {
						st.CharacterLookIDs[id] = look
					}
					if value := states[id]; value != "" {
						st.CharacterStates[id] = value
					}
					if st.CharacterLookIDs[id] == "" {
						if look := defaultLookID(id, c.Looks); look != "" {
							st.CharacterLookIDs[id] = look
						}
					}
				}
			}
			for _, d := range art.Breakdown.StateDeltas {
				switch d.Field {
				case "look":
					looks[d.EntityID] = d.To
					st.CharacterLookIDs[d.EntityID] = d.To
				case "character_state":
					states[d.EntityID] = d.To
					st.CharacterStates[d.EntityID] = d.To
				case "prop_holder":
					holders[d.EntityID] = d.To
					st.PropHolderIDs[d.EntityID] = d.To
				case "prop_state":
					props[d.EntityID] = d.To
					st.PropStates[d.EntityID] = d.To
				default:
					return fmt.Errorf("unknown continuity field %q for %s", d.Field, sc.SceneID)
				}
			}
		}
	}
	return nil
}

func characterByName(pipe *ScriptPipeline, name string) *RegistryCharacter {
	if pipe == nil || pipe.EntityRegistry == nil {
		return nil
	}
	for i := range pipe.EntityRegistry.Characters {
		c := &pipe.EntityRegistry.Characters[i]
		if c.Name == name {
			return c
		}
		for _, alias := range c.Aliases {
			if alias == name {
				return c
			}
		}
	}
	return nil
}
