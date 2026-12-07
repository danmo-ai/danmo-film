package scriptparse

import (
	"encoding/json"
	"testing"
)

func TestFinalizeBundleRebindsPreviouslyBlockedBatchAfterRepair(t *testing.T) {
	pipe := reviewTestPipeline()
	pipe.StoryMap = &StoryMap{Logline: "A waits"}
	pipe.StoryReview = &StoryReview{Reviewed: true}
	pipe.AuditReport = &AuditReport{}
	pipe.Workflow.Stage = StageBlueprint
	pipe.Workflow.Status = "awaiting_review"
	pipe.Workflow.AwaitingReview = "blueprint"
	for _, kind := range []string{"story", "direction"} {
		recordBundle(pipe, kind, pipe.SceneIndex, 0)
		finalizeBundle(pipe, kind, true)
	}

	// A repair round can leave the current-version batches needing human
	// attention. Once the findings are resolved, re-entry must revalidate the
	// new content instead of treating that historical status as permanent.
	for _, kind := range []string{"story", "direction"} {
		record := bundleForPipe(pipe, kind)
		for i := range record.Batches {
			record.Batches[i].Status = ArtifactNeedsHuman
			record.Batches[i].Reviewed = false
		}
	}
	pipe.StoryMap.Logline = "A leaves"
	finalizeBundle(pipe, "story", true)
	finalizeBundle(pipe, "direction", true)

	raw, err := json.Marshal(pipe)
	if err != nil {
		t.Fatal(err)
	}
	var restored ScriptPipeline
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	packet, err := BuildReviewPacket(&restored, "production_blueprint", "prod_episode_blueprint")
	if err != nil {
		t.Fatal(err)
	}
	if packet.Status != ArtifactReadyForReview || !packet.Reviewed || packet.ReviewedHash != packet.ContentHash {
		t.Fatalf("repaired candidate must be revalidated after persistence and re-entry: %+v", packet)
	}
	for _, kind := range []string{"story", "direction"} {
		for _, batch := range bundleForPipe(&restored, kind).Batches {
			if batch.Status != ArtifactReadyForReview || !batch.Reviewed || !batch.Revalidated || batch.ReviewedHash == "" {
				t.Fatalf("%s batch was not rebound: %+v", kind, batch)
			}
		}
	}
}

func TestFinalizeBundleDoesNotRebindOpenBlocker(t *testing.T) {
	pipe := reviewTestPipeline()
	pipe.StoryMap = &StoryMap{Logline: "A waits"}
	pipe.StoryReview = &StoryReview{Reviewed: true}
	pipe.AuditReport = &AuditReport{}
	pipe.Workflow.Stage = StageBlueprint
	pipe.Workflow.Status = "awaiting_review"
	pipe.Workflow.AwaitingReview = "blueprint"
	for _, kind := range []string{"story", "direction"} {
		recordBundle(pipe, kind, pipe.SceneIndex, 0)
		finalizeBundle(pipe, kind, true)
	}

	pipe.RuleFindings = []RuleFinding{{
		FindingID: "rule_open_blocker", Severity: "blocker", Status: "open",
		ArtifactID: "SHOT_s1", FieldPath: "visual_action",
	}}
	finalizeBundle(pipe, "direction", true)
	batch := bundleForPipe(pipe, "direction").Batches[0]
	if batch.Status != ArtifactNeedsHuman || batch.Reviewed || batch.Revalidated || batch.ReviewedHash != "" {
		t.Fatalf("an open blocker must not be rebound as reviewed: %+v", batch)
	}
	packet, err := BuildReviewPacket(pipe, "production_blueprint", "prod_episode_blueprint")
	if err != nil {
		t.Fatal(err)
	}
	if packet.Status != ArtifactNeedsHuman {
		t.Fatalf("open blocker must keep the candidate in needs_human: %+v", packet)
	}
	for _, action := range packet.AllowedActions {
		if action == "accept" {
			t.Fatalf("open blocker must not allow approval: %+v", packet.AllowedActions)
		}
	}
}
