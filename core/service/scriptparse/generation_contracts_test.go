package scriptparse

import "testing"

func TestDecodeDTOToleratesExtraModelFields(t *testing.T) {
	data := map[string]any{
		"logline":      "a printer repairman cracks a fake-base-station case",
		"genre":        "crime",
		"catalog_refs": []any{"x"}, // invented by the model; not in the contract
		"characters": []any{
			map[string]any{
				"character_id": "c1",
				"name":         "陆沉",
				"hallucinated": map[string]any{"a": 1},
			},
		},
		"global_beats": []any{
			map[string]any{"beat_id": "b1", "scene_id": "s1", "event": "打印机卡纸"},
		},
	}
	var dto GlobalSkeletonDTO
	if err := decodeDTO(data, &dto); err != nil {
		t.Fatalf("extra model fields must not break the contract: %v", err)
	}
	if dto.Logline == "" || len(dto.Characters) != 1 || dto.Characters[0].Name != "陆沉" {
		t.Fatalf("declared fields lost: %+v", dto)
	}
	if len(dto.GlobalBeats) != 1 || dto.GlobalBeats[0].Event == "" {
		t.Fatalf("nested declared fields lost: %+v", dto.GlobalBeats)
	}
}

func TestDecodeDTOCoercesScalarDrift(t *testing.T) {
	data := map[string]any{
		"logline": "x",
		"hypotheses": []any{
			map[string]any{"hypothesis": "假基站在移动"},
			map[string]any{"text": "内部有人通风报信"},
			"第三条",
		},
		"open_questions": map[string]any{"question": "第四遍能不能成"},
		"characters": []any{
			map[string]any{"character_id": "c1", "name": "陆沉", "age": "28"},
		},
	}
	var dto GlobalSkeletonDTO
	if err := decodeDTO(data, &dto); err != nil {
		t.Fatalf("scalar drift must not break the contract: %v", err)
	}
	if len(dto.Hypotheses) != 3 || dto.Hypotheses[0] != "假基站在移动" {
		t.Fatalf("hypotheses coerced wrong: %+v", dto.Hypotheses)
	}
	if len(dto.OpenQuestions) != 1 || dto.OpenQuestions[0] != "第四遍能不能成" {
		t.Fatalf("single object should wrap into a list: %+v", dto.OpenQuestions)
	}
	if len(dto.Characters) != 1 || dto.Characters[0].Name != "陆沉" {
		t.Fatalf("characters lost: %+v", dto.Characters)
	}
}

func TestDecodeDTOCoercesEvidenceShapes(t *testing.T) {
	row := func(evidence any) map[string]any {
		return map[string]any{"dialogue_occurrences": []any{
			map[string]any{"occurrence_id": "D1", "text": "给我一辆车", "evidence": evidence},
		}}
	}
	var asString SceneSkeletonDTO
	if err := decodeDTO(row("给我一辆车"), &asString); err != nil {
		t.Fatalf("string evidence must coerce: %v", err)
	}
	if asString.DialogueOccurrences[0].Evidence == nil || asString.DialogueOccurrences[0].Evidence.Quote != "给我一辆车" {
		t.Fatalf("string evidence lost: %+v", asString.DialogueOccurrences[0].Evidence)
	}
	var asArray SceneSkeletonDTO
	if err := decodeDTO(row([]any{"给我一辆车", "两小时"}), &asArray); err != nil {
		t.Fatalf("array evidence must coerce: %v", err)
	}
}

func TestDecodeDTOStillFailsOnTypeMismatch(t *testing.T) {
	data := map[string]any{
		"logline":    "x",
		"characters": "not-a-list", // structural mismatch, must fail loud
	}
	var dto GlobalSkeletonDTO
	if err := decodeDTO(data, &dto); err == nil {
		t.Fatal("structural type mismatch must fail loud")
	}
}

func TestResolveAndAnchorDialogueKeepsVerbatimSpeech(t *testing.T) {
	pipe := &ScriptPipeline{
		SourceDocument: &SourceDocument{Lines: []string{
			"第1章 修打印机的",
			"刘明把烟头摁灭：“假基站！又是假基站！全城扫了三遍。”",
		}},
		SceneIndex: []SceneIndexEntry{{SceneID: "S001", SourceStartLine: 1, SourceEndLine: 2}},
	}
	scene := pipe.SceneIndex[0]
	ev := &Evidence{SourceStartLine: 2, SourceEndLine: 2, Quote: "“假基站！又是假基站！全城扫了三遍。”"}
	text := resolveOccurrenceText(pipe, scene, ev, nil)
	if text != "“假基站！又是假基站！全城扫了三遍。”" {
		t.Fatalf("dialogue-only quote expected, got %q", text)
	}
	anchored := anchorOccurrenceEvidence(pipe, scene, ev, text)
	if anchored == nil || anchored.Quote != text || anchored.SourceStartLine != 2 || anchored.SourceEndLine != 2 {
		t.Fatalf("evidence must quote the exact text on its line: %+v", anchored)
	}
	if problem := verbatimDialogueProblem(pipe.SourceDocument, DialogueOccurrence{Text: text, Evidence: anchored}); problem != "" {
		t.Fatalf("gate rule rejected anchored dialogue: %s", problem)
	}
}

func TestInterruptedDialogueAnchorsAcrossNarration(t *testing.T) {
	line := "刘明：“给你一天。抓到了，我给你记功。抓不到，”手指点向陆沉的工具箱，“回去修打印机。”"
	pipe := &ScriptPipeline{
		SourceDocument: &SourceDocument{Lines: []string{"第1章", line}},
		SceneIndex:     []SceneIndexEntry{{SceneID: "S001", SourceStartLine: 1, SourceEndLine: 2}},
	}
	scene := pipe.SceneIndex[0]
	text := "给你一天。抓到了，我给你记功。抓不到，回去修打印机。"
	ev := anchorOccurrenceEvidence(pipe, scene, &Evidence{SourceStartLine: 2, SourceEndLine: 2, Quote: "“给你一天。”"}, text)
	if ev == nil || ev.Quote != text || ev.SourceStartLine != 2 {
		t.Fatalf("interrupted speech must anchor to its line: %+v", ev)
	}
	if problem := verbatimDialogueProblem(pipe.SourceDocument, DialogueOccurrence{Text: text, Evidence: ev}); problem != "" {
		t.Fatalf("gate rule rejected interrupted dialogue: %s", problem)
	}
}

func TestApplySceneDirectionAcceptsFlatModelDrift(t *testing.T) {
	bd := &SceneBreakdown{
		SceneID: "S001",
		DialogueOccurrences: []DialogueOccurrence{
			{OccurrenceID: "S001_D01", SpeakerID: "char_a", SpeakerName: "陆沉", Text: "串成线。", Evidence: &Evidence{SourceStartLine: 1, SourceEndLine: 1, Quote: "串成线。"}},
		},
		Elements: []BreakdownElement{{ElementID: "el_receipt", Name: "回执单"}},
	}
	pipe := &ScriptPipeline{
		SchemaVersion:  PipelineSchemaVersion,
		VersionID:      "v1",
		SourceDocument: &SourceDocument{Lines: []string{"“串成线。”"}},
		SceneIndex:     []SceneIndexEntry{{SceneID: "S001", SourceStartLine: 1, SourceEndLine: 1}},
		EntityRegistry: &EntityRegistry{Characters: []RegistryCharacter{{CharacterID: "char_a", Name: "陆沉", Role: "protagonist"}}},
		SceneArtifacts: map[string]*SceneArtifact{"S001": {
			SceneID: "S001", Breakdown: bd,
			Analysis: &SceneAnalysis{SceneID: "S001", Beats: []SceneBeat{{BeatID: "S001_B01"}}},
		}},
	}
	draft := SceneDirectionDTO{
		ShotDesigns: []ShotListItem{{
			ShotSize: "close", CameraMovement: "static", DurationSec: 4,
			AliasBeatIDs: []string{"S001_B01"}, AliasDialogueOccurrenceIDs: []string{"S001_D01"},
			AliasCast: []ShotCastBinding{{CharacterID: "char_a"}}, AliasProps: []string{"S001_E09 回执单"},
			AliasAudioMode: "native_audio", AliasAudioNotes: "纸张摩擦声",
		}},
		ShotExecution: []ShotExecutionDTO{{
			ShotID: "SH_S001_01", Poses: "伏案", Gaze: "屏幕", Expression: "专注", MicroActions: "握笔",
			TimedActionBeats:  []TimedActionBeatDTO{{T: 0, Action: "抬头"}, {T: 2, Action: "低头"}},
			MotivatedLighting: "屏幕冷光", AudioMode: "native_audio",
		}},
		GenerationPackages: []GenerationPackage{{
			ShotID: "SH_S001_01", StartFrame: "屏幕冷光下的侧脸", TailFrame: "手停在键盘上", MotionCamera: "轻微推近", Sound: "键盘声", NegativePrompt: "字幕",
		}},
	}
	shots, packs, err := ApplySceneDirection(pipe, "S001", draft, ProcessOpts{})
	if err != nil {
		t.Fatalf("flat drift must normalize: %v", err)
	}
	if len(shots) != 1 || len(packs) != 1 {
		t.Fatalf("lens %d %d", len(shots), len(packs))
	}
	sh := shots[0]
	if len(sh.SourceBeatIDs) != 1 || sh.SourceBeatIDs[0] != "S001_B01" {
		t.Fatalf("beat alias lost: %+v", sh.SourceBeatIDs)
	}
	if sh.Lighting == nil || sh.Lighting.MotivatedSource != "屏幕冷光" {
		t.Fatalf("flat lighting lost: %+v", sh.Lighting)
	}
	if len(sh.PerformancePlans) != 1 || len(sh.PerformancePlans[0].ActionBeats) != 2 {
		t.Fatalf("flat performance lost: %+v", sh.PerformancePlans)
	}
	if len(sh.DialogueLines) != 1 || sh.AudioPlan == nil || sh.AudioPlan.Mode != "native_audio" {
		t.Fatalf("dialogue/audio lost: %+v %+v", sh.DialogueLines, sh.AudioPlan)
	}
	if len(sh.PropIDs) != 1 || sh.PropIDs[0] != "el_receipt" {
		t.Fatalf("prop alias not mapped: %+v", sh.PropIDs)
	}
	if packs[0].StartVisual == "" || packs[0].EndVisual == "" || packs[0].VideoPrompt == "" || packs[0].AudioPrompt == "" || packs[0].StartFrame != "" {
		t.Fatalf("package aliases not normalized: %+v", packs[0])
	}
}
