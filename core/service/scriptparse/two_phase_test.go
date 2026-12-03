package scriptparse

import "testing"

func TestPrepareNewPipelineResumesWithSavedSource(t *testing.T) {
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, SourceDocument: &SourceDocument{Text: "第一场\n陆沉修打印机"}}
	got, err := prepareNewPipeline(ProcessOpts{Existing: pipe})
	if err != nil {
		t.Fatalf("resume with no script text must use the saved source: %v", err)
	}
	if got != pipe {
		t.Fatal("resume must return the saved pipeline")
	}
}

func TestPrepareNewPipelineRejectsRealSourceEdit(t *testing.T) {
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion, SourceDocument: &SourceDocument{Text: "旧正文"}}
	if _, err := prepareNewPipeline(ProcessOpts{Existing: pipe, ScriptText: "新正文"}); err == nil {
		t.Fatal("an edited script text must not resume the old version")
	}
}

func TestRequireCurrentPipelineRestoresSceneMap(t *testing.T) {
	pipe := &ScriptPipeline{SchemaVersion: PipelineSchemaVersion}
	if err := requireCurrentPipeline(pipe); err != nil {
		t.Fatalf("current schema must pass: %v", err)
	}
	if pipe.SceneArtifacts == nil {
		t.Fatal("scene artifacts map must be restored to avoid nil-map writes")
	}
}
