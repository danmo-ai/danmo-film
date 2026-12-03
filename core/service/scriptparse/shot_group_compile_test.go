package scriptparse

import (
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

// A dialogue scene must compile into real multishot groups: cast identity is a
// reference union, not a grouping boundary. Only the scene/location look and
// the verified model limits may split a group.
func TestBuildShotGroupsKeepsDialogueSceneTogether(t *testing.T) {
	pipe := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion,
		Workflow:      WorkflowState{ShotsApproved: true},
		ShotList: []ShotListItem{
			{
				ShotID: "S001_SH01", SceneID: "S001", LocationID: "loc_office", LocationLookID: "look_day",
				DurationSec: 8, CastBindings: []ShotCastBinding{{CharacterID: "char_liu", LookID: "look_police"}},
				VisualAction: "拍案", DialogueLines: []DialogueLine{{OccurrenceID: "D01", Text: "假基站！", SpeakerID: "char_liu"}},
			},
			{
				ShotID: "S001_SH02", SceneID: "S001", LocationID: "loc_office", LocationLookID: "look_day",
				DurationSec: 9, CastBindings: []ShotCastBinding{{CharacterID: "char_lu", LookID: "look_rookie"}},
				VisualAction: "点地图", DialogueLines: []DialogueLine{{OccurrenceID: "D02", Text: "这三处。", SpeakerID: "char_lu"}},
			},
			{
				ShotID: "S001_SH03", SceneID: "S001", LocationID: "loc_office", LocationLookID: "look_night",
				DurationSec: 6, CastBindings: []ShotCastBinding{{CharacterID: "char_liu", LookID: "look_police"}},
				VisualAction: "关灯",
			},
		},
	}
	capability := port.OmniCapability{
		ModelID:          "wan3.0-video",
		OmniMultishot:    true,
		ReferenceGroup:   true,
		NativeAudio:      true,
		MaxGroupDuration: 30,
		MaxReferences:    20,
	}
	groups, err := BuildShotGroups(pipe, capability)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 {
		t.Fatalf("want 2 groups (cast change stays inside the scene), got %d: %+v", len(groups), groups)
	}
	if got := strings.Join(groups[0].ShotIDs, ","); got != "S001_SH01,S001_SH02" {
		t.Fatalf("group 0 = %s, want the two-cast dialogue beats together", got)
	}
	if groups[0].DurationSec != 17 {
		t.Fatalf("group 0 duration = %v, want 17", groups[0].DurationSec)
	}
	if got := strings.Join(groups[1].ShotIDs, ","); got != "S001_SH03" {
		t.Fatalf("group 1 = %s, want a new group on the location look change", got)
	}
}

// Models without a native multishot promise still get one shot per group —
// never a silent multi-shot submit.
func TestBuildShotGroupsSingleShotWithoutMultishot(t *testing.T) {
	pipe := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion,
		Workflow:      WorkflowState{ShotsApproved: true},
		ShotList: []ShotListItem{
			{ShotID: "S001_SH01", SceneID: "S001", LocationID: "loc", LocationLookID: "look", DurationSec: 5},
			{ShotID: "S001_SH02", SceneID: "S001", LocationID: "loc", LocationLookID: "look", DurationSec: 5},
		},
	}
	capability := port.OmniCapability{
		ModelID: "some-single-shot", ReferenceGroup: true, NativeAudio: true,
		MaxGroupDuration: 30, MaxReferences: 5,
	}
	groups, err := BuildShotGroups(pipe, capability)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 {
		t.Fatalf("want one group per shot without multishot, got %d", len(groups))
	}
}
