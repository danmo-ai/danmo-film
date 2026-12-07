package scriptparse

import (
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/port"
)

// Cast identity is a reference union, not a grouping boundary. But dialogue
// shots never share one generated take: the cut point, the reverse shot and the
// subtitle window are the narrative itself, and no video model honours
// prompt-level timestamps precisely enough to own them.
func TestBuildShotGroupsKeepDialogueShotsSeparate(t *testing.T) {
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
	if len(groups) != 3 {
		t.Fatalf("want one group per dialogue shot plus the location-look change, got %d: %+v", len(groups), groups)
	}
	for i, want := range []string{"S001_SH01", "S001_SH02", "S001_SH03"} {
		if got := strings.Join(groups[i].ShotIDs, ","); got != want {
			t.Fatalf("group %d = %s, want %s", i, got, want)
		}
	}
	if groups[2].ContinuityKey == groups[1].ContinuityKey {
		t.Fatal("the location look change must still start a new group")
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

// Scene and prop images are optional inputs: text-only entities compile without
// any invented asset, and an attached image is cited with its exact legend index.
func TestGroupEntityReferencesAreOptional(t *testing.T) {
	pipe := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion,
		Workflow:      WorkflowState{ShotsApproved: true},
		EntityRegistry: &EntityRegistry{
			Locations: []RegistryLocation{{
				LocationID: "loc_ridge", Name: "山脊",
				Looks: []RegistryLook{{LookID: "look_rain", Label: "雨夜", Body: "湿滑石阶，铁索扶手"}},
			}},
			Props: []RegistryProp{{ElementID: "prop_rope", Name: "铁索", Description: "锈迹斑斑的粗铁链"}},
		},
		ShotList: []ShotListItem{{
			ShotID: "S001_SH01", SceneID: "S001", LocationID: "loc_ridge", LocationLookID: "look_rain",
			DurationSec: 5, PropIDs: []string{"prop_rope"},
		}},
	}
	sh := pipe.ShotList[0]
	if refs := groupReferenceAssets(pipe, sh, 0, false); len(refs) != 0 {
		t.Fatalf("missing images must never be invented: %+v", refs)
	}
	scene, props := groupEntityPromptContext(pipe, sh)
	textOnly := appendEntityPromptContext("雨夜攀爬", scene, props, nil)
	for _, want := range []string{"湿滑石阶", "铁索扶手", "锈迹斑斑的粗铁链"} {
		if !strings.Contains(textOnly, want) {
			t.Fatalf("text-only prompt missing %q:\n%s", want, textOnly)
		}
	}
	if strings.Contains(textOnly, "图1") {
		t.Fatalf("text-only prompt must not cite a nonexistent image:\n%s", textOnly)
	}

	// Only the prop has an image: it becomes 图1 while the scene stays textual.
	pipe.EntityRegistry.Props[0].ReferenceAssetID = "fas_rope"
	refs := groupReferenceAssets(pipe, sh, 0, false)
	if len(refs) != 1 || refs[0].AssetRef != "fas_rope" || refs[0].Role != "entity" {
		t.Fatalf("prop image refs = %+v", refs)
	}
	scene, props = groupEntityPromptContext(pipe, sh)
	mixed := appendEntityPromptContext("雨夜攀爬", scene, props, refs)
	if !strings.Contains(mixed, "铁索（参考图：图1）") {
		t.Fatalf("prop image must be cited as 图1:\n%s", mixed)
	}
	if !strings.Contains(mixed, "场景：\n- 山脊（湿滑石阶，铁索扶手）") {
		t.Fatalf("scene without image must carry its text as a list item:\n%s", mixed)
	}
	if !strings.Contains(mixed, "道具：\n- 铁索（参考图：图1）") {
		t.Fatalf("props must share the character list style:\n%s", mixed)
	}
}

// A carried prop is not owned by a set: it travels across locations and keeps
// its holder in the compiled prompt without any scene association.
func TestPropHolderTravelsAcrossScenes(t *testing.T) {
	pipe := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion,
		Workflow:      WorkflowState{ShotsApproved: true},
		EntityRegistry: &EntityRegistry{
			Characters: []RegistryCharacter{{CharacterID: "char_linwan", Name: "林婉"}},
			Props: []RegistryProp{{
				ElementID: "prop_sword", Name: "佩剑", Description: "三尺青锋，剑格刻云纹",
				HolderCharacterID: "char_linwan",
			}},
		},
		ShotList: []ShotListItem{
			{ShotID: "S001_SH01", SceneID: "S001", LocationID: "loc_chashi", LocationLookID: "look_a", DurationSec: 5, PropIDs: []string{"prop_sword"}},
			{ShotID: "S002_SH01", SceneID: "S002", LocationID: "loc_xiangkou", LocationLookID: "look_b", DurationSec: 5, PropIDs: []string{"prop_sword"}},
		},
	}
	for _, shot := range pipe.ShotList {
		_, props := groupEntityPromptContext(pipe, shot)
		if len(props) != 1 || !strings.Contains(props[0].Description, "随身角色：林婉") {
			t.Fatalf("shot %s lost the prop holder: %+v", shot.ShotID, props)
		}
	}
	if refs := groupReferenceAssets(pipe, pipe.ShotList[0], 0, false); len(refs) != 0 {
		t.Fatalf("an image-free carried prop submits no reference: %+v", refs)
	}
}

// The direction parse chooses the group control mode. Reference groups can keep
// multiple shots; a continue_tail/extend_tail shot is its own group and carries
// the previous group's tail as a real typed input.
func TestShotGroupControlModes(t *testing.T) {
	pipe := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion,
		VersionID:     "v1",
		Workflow:      WorkflowState{ShotsApproved: true},
		ShotList: []ShotListItem{
			{ShotID: "S001_SH01", SceneID: "S001", LocationID: "loc", LocationLookID: "look", DurationSec: 5, ControlMode: ControlModeReference},
			{ShotID: "S001_SH02", SceneID: "S001", LocationID: "loc", LocationLookID: "look", DurationSec: 5, ControlMode: ControlModeReference},
			{ShotID: "S001_SH03", SceneID: "S001", LocationID: "loc", LocationLookID: "look", DurationSec: 5, ControlMode: ControlModeContinueTail},
			{ShotID: "S001_SH04", SceneID: "S001", LocationID: "loc", LocationLookID: "look", DurationSec: 5, ControlMode: ControlModeContinueTail},
			{ShotID: "S001_SH05", SceneID: "S001", LocationID: "loc", LocationLookID: "look", DurationSec: 5, ControlMode: ControlModeExtendTail},
		},
	}
	capability := port.OmniCapability{
		ModelID: "wan3.0-video", OmniMultishot: true, ReferenceGroup: true,
		KeyframedShot: true, FirstFrame: true, VideoExtend: true,
		MaxGroupDuration: 30, MaxReferences: 20,
	}
	groups, err := BuildShotGroups(pipe, capability)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 5 {
		t.Fatalf("every editorial shot must be its own group, got %d: %+v", len(groups), groups)
	}
	if groups[0].ControlMode != ControlModeReference || len(groups[0].ShotIDs) != 1 {
		t.Fatalf("reference group = %+v", groups[0])
	}
	for i, shotID := range []string{"S001_SH03", "S001_SH04"} {
		g := groups[i+2]
		if g.ControlMode != ControlModeContinueTail || g.ControlSemantic != string(port.SemanticKeyframedShot) {
			t.Fatalf("continue_tail group = %+v", g)
		}
		// Pixel continuity is single-shot even on a multishot model: the tail
		// frame conditions exactly one shot.
		if len(g.ShotIDs) != 1 || g.ShotIDs[0] != shotID {
			t.Fatalf("continue_tail must be single-shot, got %+v", g.ShotIDs)
		}
		if g.DependsOnGroupID != groups[i+1].GroupID {
			t.Fatalf("pixel group must depend on the previous group, got %q", g.DependsOnGroupID)
		}
	}
	if groups[4].ControlMode != ControlModeExtendTail || groups[4].ControlSemantic != string(port.SemanticVideoExtend) {
		t.Fatalf("extend_tail group = %+v", groups[4])
	}

	continueGroup := groups[2]
	continueGroup.ContinuationFrameAssetRef = "fas_tail_frame"
	input, err := groupInput(pipe, continueGroup, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if input.Shots[0].StartFrameAssetRef != "fas_tail_frame" {
		t.Fatalf("continue_tail did not bind the tail frame: %+v", input.Shots[0])
	}
	if !strings.Contains(input.ScenePrompt, "尾帧延续") || !strings.Contains(input.ScenePrompt, "图1") {
		t.Fatalf("continue_tail prompt missing explicit tail-frame direction:\n%s", input.ScenePrompt)
	}
	foundStart := false
	for _, ref := range input.References {
		if ref.Role == "start_frame" && ref.AssetRef == "fas_tail_frame" {
			foundStart = true
		}
	}
	if !foundStart {
		t.Fatalf("continue_tail frame is not a typed start_frame reference: %+v", input.References)
	}

	extendGroup := groups[4]
	extendGroup.ContinuationVideoAssetRef = "fas_tail_clip"
	input, err = groupInput(pipe, extendGroup, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if input.Shots[0].SourceVideoAssetRef != "fas_tail_clip" {
		t.Fatalf("extend_tail did not bind the tail clip: %+v", input.Shots[0])
	}
	if !strings.Contains(input.ScenePrompt, "尾段延展") {
		t.Fatalf("extend_tail prompt missing continuation direction:\n%s", input.ScenePrompt)
	}
}

func TestNormalizeShotControlMode(t *testing.T) {
	for raw, want := range map[string]string{
		"":              ControlModeReference,
		"reference":     ControlModeReference,
		"continue_tail": ControlModeContinueTail,
		"extend_tail":   ControlModeExtendTail,
		"keyframe":      ControlModeKeyframe,
	} {
		got, err := NormalizeShotControlMode(raw)
		if err != nil || got != want {
			t.Fatalf("NormalizeShotControlMode(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if _, err := NormalizeShotControlMode("omni"); err == nil {
		t.Fatal("unknown control mode must fail loud")
	}
}

// Structured shot execution must reach the final prompt. Narrative purpose
// stays planning metadata; composition, performance, lighting, entry/exit and
// continuity are picture-changing facts.
func TestGroupInputCarriesStructuredExecutionToPrompt(t *testing.T) {
	pipe := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion,
		VersionID:     "v1",
		Workflow:      WorkflowState{ShotsApproved: true},
		ShotList: []ShotListItem{{
			ShotID: "S001_SH01", SceneID: "S001", LocationID: "loc", LocationLookID: "look", DurationSec: 6,
			ControlMode:     ControlModeReference,
			Composition:     "刘明居中，屏幕红点铺满上方",
			VisualAction:    "刘明拍下案卷并指向屏幕",
			StartState:      "刘明站着，案卷在手",
			EndState:        "刘明手指戳在屏幕上",
			ContinuityNotes: "保持冷光和红点地图",
			Lighting:        &LightingPlan{MotivatedSource: "大屏冷光", Direction: "正面偏上", Quality: "硬光", Color: "青蓝"},
			PerformancePlans: []PerformancePlan{{
				CharacterID: "char_liu", StartPose: "站立", EndPose: "前倾",
				GazeTarget: "屏幕", StartExpression: "压抑", EndExpression: "怒斥",
				HandPropAction: "拍案卷再指向屏幕",
			}},
		}},
	}
	capability := port.OmniCapability{
		ModelID: "wan3.0-video", OmniMultishot: true, ReferenceGroup: true, NativeAudio: true,
		MaxGroupDuration: 30, MaxReferences: 8,
	}
	groups, err := BuildShotGroups(pipe, capability)
	if err != nil {
		t.Fatal(err)
	}
	input, err := groupInput(pipe, groups[0], "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	shot := input.Shots[0]
	for field, value := range map[string]string{
		"composition": shot.Composition, "lighting": shot.Lighting, "performance": shot.Performance,
		"entry": shot.EntryState, "exit": shot.ExitState, "continuity": shot.Continuity,
	} {
		if strings.TrimSpace(value) == "" {
			t.Fatalf("%s did not reach the compiler input", field)
		}
	}
	compiled, err := port.CompileOmniGroup(input, port.SemanticOmniMultishot, "test/wan3.0-video", capability)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"构图：", "表演：", "光线：", "起止：", "连续性："} {
		if !strings.Contains(compiled.Request.ScenePrompt, want) {
			t.Fatalf("final prompt missing %q:\n%s", want, compiled.Request.ScenePrompt)
		}
	}
	if strings.Contains(compiled.Request.ScenePrompt, "站位约束") {
		t.Fatalf("a shot without blocking must not grow a spatial section:\n%s", compiled.Request.ScenePrompt)
	}
}

// Blocking used to stop at seam lint and grouping. It is a picture-changing
// locked input, so the final vendor prompt must carry the actual arrangement,
// including resolved entity names, viewer-relative sides and the exit state.
func TestGroupInputCompilesLockedBlocking(t *testing.T) {
	pipe := &ScriptPipeline{
		SchemaVersion: PipelineSchemaVersion,
		VersionID:     "v1",
		Workflow:      WorkflowState{ShotsApproved: true},
		EntityRegistry: &EntityRegistry{
			Characters: []RegistryCharacter{
				{CharacterID: "char_lin", Name: "林夏"},
				{CharacterID: "char_qing", Name: "青山"},
			},
			Props: []RegistryProp{{ElementID: "prop_jade", Name: "玉佩"}},
		},
		ShotList: []ShotListItem{{
			ShotID: "S001_SH01", SceneID: "S001", LocationID: "loc_teahouse", LocationLookID: "look_night", DurationSec: 6,
			VisualAction: "两人隔桌对视",
			Composition:  "摄像机在茶室窗侧，林夏画面左、青山画面右",
			Blocking: &ShotBlocking{
				AxisID: "axis_茶室_两人", AxisSide: "A", AxisDescription: "以林夏与青山的视线连线为轴；A侧是茶室窗侧，摄像机位于窗边，沿两人视线侧向拍摄", Anchors: []string{"窗", "木桌"},
				Subjects: []SubjectBlocking{
					{
						CharacterID: "char_lin", ScreenSide: "left", Depth: "fg", Facing: "camera_right",
						GazeRef: "char_qing", HandProps: []string{"prop_jade:left"},
						ExitScreenSide: "center", ExitFacing: "toward", ExitHandProps: []string{"prop_jade:both"},
					},
					{CharacterID: "char_qing", ScreenSide: "right", Depth: "mg", Facing: "camera_left"},
				},
			},
		}},
	}
	plan := ShotGroupPlan{GroupID: "SG_S001_01", SceneID: "S001", ShotIDs: []string{"S001_SH01"}, DurationSec: 6, InputManifestHash: "sha256:locked-blocking"}
	input, err := groupInput(pipe, plan, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	blocking := input.Shots[0].Blocking
	for _, want := range []string{
		"开始：林夏，画面左，前景，朝画面右，视线看向青山，左手持玉佩；青山，画面右，中景层，朝画面左",
		"结束：林夏，画面中，前景，面向镜头，视线看向青山，双手持玉佩；青山，画面右，中景层，朝画面左",
		"空间锚点：窗、木桌",
		"轴线：关系轴 axis_茶室_两人，遵循本组【空间调度】定义的机位侧；本组不要越轴",
	} {
		if !strings.Contains(blocking, want) {
			t.Fatalf("compiled blocking missing %q:\n%s", want, blocking)
		}
	}
	capability := port.OmniCapability{
		ModelID: "wan3.0-video", OmniMultishot: true, ReferenceGroup: true,
		MaxGroupDuration: 30, MaxReferences: 8,
	}
	compiled, err := port.CompileOmniGroup(input, port.SemanticOmniMultishot, "test/wan3.0-video", capability)
	if err != nil {
		t.Fatal(err)
	}
	if compiled.Request.ShotSpecs[0].Blocking != blocking {
		t.Fatalf("shot spec lost blocking:\n%+v", compiled.Request.ShotSpecs[0])
	}
	for _, want := range []string{"站位约束（画面左右以观众视角为准）", blocking, "空间调度：", "关系轴 axis_茶室_两人（A 侧）：以林夏与青山的视线连线为轴；A侧是茶室窗侧，摄像机位于窗边，沿两人视线侧向拍摄"} {
		if !strings.Contains(compiled.Request.ScenePrompt, want) {
			t.Fatalf("final vendor prompt missing %q:\n%s", want, compiled.Request.ScenePrompt)
		}
	}

	authoredAxisDescription := pipe.ShotList[0].Blocking.AxisDescription
	pipe.ShotList[0].Blocking.AxisDescription = ""
	if _, err := CompileShotGroupPlans(pipe, []ShotGroupPlan{plan}, "test/wan3.0-video", capability, "", nil, nil, "", "", ""); err == nil || !strings.Contains(err.Error(), "axis_description") {
		t.Fatalf("an undefined A/B camera side must block compilation, got %v", err)
	}
	previewWithoutDefinition, err := groupInput(pipe, plan, "", "", "")
	if err != nil || !strings.Contains(previewWithoutDefinition.ScenePrompt, "空间定义缺失") {
		t.Fatalf("a read-only preview must expose the missing definition: %v\n%s", err, previewWithoutDefinition.ScenePrompt)
	}
	pipe.ShotList[0].Blocking.AxisDescription = authoredAxisDescription

	beforeGroups, err := BuildShotGroups(pipe, capability)
	if err != nil {
		t.Fatal(err)
	}
	pipe.ShotList[0].Blocking.Subjects[0].ScreenSide = "right"
	afterGroups, err := BuildShotGroups(pipe, capability)
	if err != nil {
		t.Fatal(err)
	}
	if beforeGroups[0].InputManifestHash == afterGroups[0].InputManifestHash {
		t.Fatal("a blocking-only change must invalidate the group input manifest and prevent old take reuse")
	}
	unchangedExit := shotBlockingPrompt(pipe, &ShotBlocking{Subjects: []SubjectBlocking{{
		CharacterID: "char_lin", ScreenSide: "left", Facing: "camera_right",
		ExitScreenSide: "left", ExitFacing: "camera_right", HandProps: []string{"prop_jade:left"}, ExitHandProps: []string{"prop_jade:left"},
	}}})
	if strings.Contains(unchangedExit, "结束：") {
		t.Fatalf("an identical exit state must not repeat the arrangement:\n%s", unchangedExit)
	}

	pipe.ShotList[0].Blocking = nil
	without, err := groupInput(pipe, plan, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if without.Shots[0].Blocking != "" {
		t.Fatalf("nil blocking must stay empty, got %q", without.Shots[0].Blocking)
	}
}
