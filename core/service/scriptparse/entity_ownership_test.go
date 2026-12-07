package scriptparse

import "testing"

func TestBlocksApprovalTreatsEntitySemanticFieldsAsBlocking(t *testing.T) {
	cases := []struct {
		name   string
		target RepairTarget
		want   bool
	}{
		{"identity baseline", RepairTarget{Severity: "major", FieldPath: "entity_registry.characters[0].identity_baseline"}, true},
		{"visual identity", RepairTarget{Severity: "major", FieldPath: "entity_registry.characters[1].visual_identity"}, true},
		{"minor identity", RepairTarget{Severity: "minor", FieldPath: "entity_registry.characters[0].identity_baseline"}, true},
		{"location body", RepairTarget{Severity: "major", FieldPath: "entity_registry.locations[0].body"}, true},
		{"cast name is story canon", RepairTarget{Severity: "major", FieldPath: "entity_registry.characters[0].name"}, false},
		{"shot purpose", RepairTarget{Severity: "major", FieldPath: "shot_list[0].narrative_purpose"}, true},
	}
	for _, tc := range cases {
		if got := blocksApproval(tc.target); got != tc.want {
			t.Errorf("%s: blocksApproval = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestTargetedCastIdentityRepairDoesNotTripInvariant(t *testing.T) {
	before := &ScriptPipeline{EntityRegistry: &EntityRegistry{Characters: []RegistryCharacter{{
		CharacterID: "char_x", Name: "X", IdentityBaseline: "旧身份", VisualIdentity: "旧外貌",
	}}}}
	after := &ScriptPipeline{EntityRegistry: &EntityRegistry{Characters: []RegistryCharacter{{
		CharacterID: "char_x", Name: "X", IdentityBaseline: "新身份", VisualIdentity: "旧外貌",
	}}}}
	beforeSnap := CaptureStoryInvariantSnapshot(before)
	afterSnap := allowTargetedCastIdentityDrift(beforeSnap, CaptureStoryInvariantSnapshot(after), after,
		[]string{"entity_registry.characters[0].identity_baseline"})
	if got := CompareStoryInvariantSnapshots(beforeSnap, afterSnap); len(got) != 0 {
		t.Fatalf("targeted identity repair must not register as drift: %v", got)
	}

	unrelated := allowTargetedCastIdentityDrift(beforeSnap, CaptureStoryInvariantSnapshot(after), after,
		[]string{"entity_registry.characters[0].visual_identity"})
	if got := CompareStoryInvariantSnapshots(beforeSnap, unrelated); len(got) == 0 {
		t.Fatal("an untargeted identity change must still register as drift")
	}
}

func TestReusableRegistryTextDropsNarrativeLeakage(t *testing.T) {
	cases := []struct{ in, want string }{
		{"网安支队长", "网安支队长"},
		{"寸头，神情冷静。", "寸头，神情冷静。"},
		{"江州网安技术中队新警，报到第三天", ""},
		{"正排查网络异常", ""},
		{"在指挥中心", ""},
	}
	for _, tc := range cases {
		if got := reusableRegistryText(tc.in); got != tc.want {
			t.Errorf("reusableRegistryText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
