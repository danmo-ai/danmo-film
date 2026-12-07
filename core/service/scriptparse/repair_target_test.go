package scriptparse

import "testing"

// LLM review findings reference shots loosely (a bare shot id + a relative
// path). They must become canonical repair targets, or the auto-repair loop can
// see a defect but never locate it.
func TestCollectRepairTargetsNormalizesShotReferences(t *testing.T) {
	pipe := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion,
		ShotList:      []ShotListItem{{ShotID: "S001_SH01", SceneID: "S001"}, {ShotID: "S001_SH02", SceneID: "S001"}},
		AuditReport: &AuditReport{Issues: []AuditIssue{{
			IssueID: "DIR_001", Severity: "major", ArtifactID: "S001_SH02", FieldPath: "audio_plan.dialogue[0]", Status: "open",
		}}},
	}
	targets := CollectRepairTargets(pipe)
	if len(targets) != 1 {
		t.Fatalf("targets = %+v", targets)
	}
	got := targets[0]
	if got.ArtifactID != "SHOT_S001_SH02" || got.FieldPath != "shot_list[1].audio_plan.dialogue[0]" {
		t.Fatalf("the audit reference must become canonical: %+v", got)
	}
	if got.Problem == "" {
		t.Fatal("an empty problem must get a usable fallback")
	}
}
