package scriptparse

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ErrPipelineSchemaUnsupported marks a snapshot written by an older pipeline
// schema. Callers must treat it like "no usable pipeline" and regenerate from
// the locked script instead of failing the parse that would fix it.
var ErrPipelineSchemaUnsupported = errors.New("unsupported script pipeline schema")

// FileArtifactStore persists auditable JSON/Markdown stage packets. Binary media
// stays in the Film asset store; these manifests reference it by asset ID.
type FileArtifactStore struct{ Root string }

func NewFileArtifactStore(workspace string) *FileArtifactStore {
	return &FileArtifactStore{Root: filepath.Join(workspace, "pipelines")}
}

var artifactName = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

func safeArtifactName(value string) string {
	value = artifactName.ReplaceAllString(strings.TrimSpace(value), "_")
	return strings.Trim(value, "._")
}

func (s *FileArtifactStore) PersistSource(pipe *ScriptPipeline) (string, error) {
	if pipe == nil || pipe.SourceDocument == nil || s == nil {
		return "", fmt.Errorf("artifact store and source document required")
	}
	root := filepath.Join(s.Root, safeArtifactName(pipe.ScriptID), safeArtifactName(pipe.VersionID))
	path := filepath.Join(root, "source", "source.md")
	if err := writeArtifact(path, []byte(pipe.SourceDocument.Text), true); err != nil {
		return "", err
	}
	return filepath.ToSlash(mustRel(s.Root, path)), nil
}

func artifactRelativeParts(stage string, pipe *ScriptPipeline, runID string) []string {
	switch stage {
	case StageSource:
		return []string{"source", runID}
	case StageStoryScenes:
		return []string{"story", "scenes", firstNonEmpty(lastSceneID(pipe), "episode"), runID}
	case StageStoryReview:
		return []string{"story", "review", runID}
	case StageStoryRepair:
		return []string{"story", "repair", runID}
	case StageDirectionScenes:
		return []string{"direction", "scenes", firstNonEmpty(lastSceneID(pipe), "episode"), runID}
	case StageDirectionReview:
		return []string{"direction", "review", runID}
	case StageDirectionRepair:
		return []string{"direction", "repair", "scope", runID}
	case StageBlueprint:
		return []string{"blueprint", runID}
	case "compile-preview":
		return []string{"compile", firstNonEmpty(lastShotID(pipe), "unknown"), "render", runID}
	case "apply-patches":
		return []string{repairPhase(pipe), "repair", "applied", runID}
	default:
		return []string{safeArtifactName(stage), runID}
	}
}
func lastSceneID(pipe *ScriptPipeline) string {
	for i := len(pipe.StageRuns) - 1; i >= 0; i-- {
		if len(pipe.StageRuns[i].SceneIDs) > 0 {
			return pipe.StageRuns[i].SceneIDs[len(pipe.StageRuns[i].SceneIDs)-1]
		}
	}
	return ""
}
func lastShotID(pipe *ScriptPipeline) string {
	for i := len(pipe.StageRuns) - 1; i >= 0; i-- {
		if len(pipe.StageRuns[i].ShotIDs) > 0 {
			return pipe.StageRuns[i].ShotIDs[len(pipe.StageRuns[i].ShotIDs)-1]
		}
	}
	return ""
}
func repairPhase(pipe *ScriptPipeline) string {
	if pipe.PendingRepairImpact == "facts" || !pipe.Workflow.FactsApproved {
		return "story"
	}
	return "direction"
}
func artifactRunRoot(root string, pipe *ScriptPipeline, stage, runID string) string {
	parts := append([]string{root, safeArtifactName(pipe.ScriptID), safeArtifactName(pipe.VersionID)}, artifactRelativeParts(stage, pipe, runID)...)
	return filepath.Join(parts...)
}

func (s *FileArtifactStore) PersistRun(pipe *ScriptPipeline, stage string, input, output any) (*ArtifactRunManifest, error) {
	if pipe == nil || s == nil {
		return nil, fmt.Errorf("artifact store and pipeline required")
	}
	runID := fmt.Sprintf("%s_%d", safeArtifactName(stage), time.Now().UnixNano())
	// PersistRun runs immediately after trackStageRun. Sharing its ID places the
	// aggregate packet and all per-call packets under one immutable run root.
	if n := len(pipe.StageRuns); n > 0 && pipe.StageRuns[n-1].Stage == stage && strings.TrimSpace(pipe.StageRuns[n-1].ID) != "" {
		runID = safeArtifactName(pipe.StageRuns[n-1].ID)
	}
	root := artifactRunRoot(s.Root, pipe, stage, runID)
	inRaw, err := json.MarshalIndent(input, "", "  ")
	if err != nil {
		return nil, err
	}
	outRaw, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return nil, err
	}
	inRaw = append(inRaw, '\n')
	outRaw = append(outRaw, '\n')
	inPath := filepath.Join(root, "input.json")
	outPath := filepath.Join(root, "output.json")
	reviewPath := filepath.Join(root, "review.json")
	manifestPath := filepath.Join(root, "manifest.json")
	pipelinePath := filepath.Join(root, "pipeline.json")
	pipelineRaw, err := json.MarshalIndent(pipe, "", "  ")
	if err != nil {
		return nil, err
	}
	pipelineRaw = append(pipelineRaw, '\n')
	if err := writeArtifact(pipelinePath, pipelineRaw, true); err != nil {
		return nil, err
	}
	if err := writeArtifact(inPath, inRaw, true); err != nil {
		return nil, err
	}
	if err := writeArtifact(outPath, outRaw, true); err != nil {
		return nil, err
	}
	review, _ := json.MarshalIndent(struct {
		Findings []RuleFinding `json:"findings"`
		Status   string        `json:"status"`
	}{pipe.RuleFindings, pipe.Workflow.Status}, "", "  ")
	if err := writeArtifact(reviewPath, review, true); err != nil {
		return nil, err
	}
	m := &ArtifactRunManifest{
		Stage: stage, RunID: runID, Root: filepath.ToSlash(mustRel(s.Root, root)),
		InputPath: filepath.ToSlash(mustRel(s.Root, inPath)), OutputPath: filepath.ToSlash(mustRel(s.Root, outPath)),
		ReviewPath: filepath.ToSlash(mustRel(s.Root, reviewPath)), ManifestPath: filepath.ToSlash(mustRel(s.Root, manifestPath)),
		InputHash: hashArtifact(inRaw), OutputHash: hashArtifact(outRaw),
		PipelinePath: filepath.ToSlash(mustRel(s.Root, pipelinePath)), PipelineHash: hashArtifact(pipelineRaw),
		StartedAt: latestStageStartedAt(pipe, runID),
	}
	mRaw, _ := json.MarshalIndent(m, "", "  ")
	if err := writeArtifact(manifestPath, append(mRaw, '\n'), true); err != nil {
		return nil, err
	}
	return m, nil
}

// PersistStageCall stores exact input, raw provider output, extracted output,
// automatic review findings, and retry provenance in one immutable call packet.
// LoadRepairPreview reconstructs the exact successful preview from its immutable
// aggregate packet. The client selects a run; it cannot replace its patch result.
func (s *FileArtifactStore) LoadRepairPreview(pipe *ScriptPipeline, runID string) (*ScriptPipeline, error) {
	if s == nil || pipe == nil || strings.TrimSpace(runID) == "" {
		return nil, fmt.Errorf("artifact store, pipeline, and repair run required")
	}
	root, err := safeArtifactRoot(s.Root, pipe.ScriptID, pipe.VersionID, "repair", runID)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(root, "output.json"))
	if err != nil {
		return nil, fmt.Errorf("read repair preview: %w", err)
	}
	var output struct {
		Pipeline *ScriptPipeline `json:"pipeline"`
	}
	if err := json.Unmarshal(raw, &output); err != nil || output.Pipeline == nil {
		return nil, fmt.Errorf("invalid repair preview packet: %w", err)
	}
	if output.Pipeline.ScriptID != pipe.ScriptID || output.Pipeline.VersionID != pipe.VersionID {
		return nil, fmt.Errorf("repair preview identity mismatch")
	}
	return output.Pipeline, nil
}

func safeArtifactRoot(root string, parts ...string) (string, error) {
	clean := filepath.Clean(root)
	path := clean
	for _, part := range parts {
		safe := safeArtifactName(part)
		if safe == "" || safe != part {
			return "", fmt.Errorf("invalid artifact path component %q", part)
		}
		path = filepath.Join(path, safe)
	}
	rel, err := filepath.Rel(clean, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("artifact path escapes workspace")
	}
	return path, nil
}

func (s *FileArtifactStore) PersistStageCall(pipe *ScriptPipeline, stage, runID string, call StageArtifactCall) (*ArtifactCallManifest, error) {
	if s == nil || pipe == nil {
		return nil, fmt.Errorf("artifact store and pipeline required")
	}
	if strings.TrimSpace(pipe.ScriptID) == "" || strings.TrimSpace(pipe.VersionID) == "" || strings.TrimSpace(stage) == "" || strings.TrimSpace(runID) == "" {
		return nil, fmt.Errorf("script_id, version_id, stage, and run_id required for stage call artifact")
	}
	if strings.TrimSpace(call.PassName) == "" || call.Attempt < 1 {
		return nil, fmt.Errorf("pass_name and positive attempt required for stage call artifact")
	}
	if call.Stage != "" && call.Stage != stage {
		return nil, fmt.Errorf("stage call artifact stage mismatch: %q != %q", call.Stage, stage)
	}
	if call.RunID != "" && call.RunID != runID {
		return nil, fmt.Errorf("stage call artifact run mismatch: %q != %q", call.RunID, runID)
	}
	if call.ArtifactVersion != "" && call.ArtifactVersion != pipe.VersionID {
		return nil, fmt.Errorf("stage call artifact version mismatch: %q != %q", call.ArtifactVersion, pipe.VersionID)
	}
	call.SchemaVersion = "film-stage-artifact-call-v1"
	call.Stage, call.RunID, call.ArtifactVersion = stage, runID, pipe.VersionID
	input, err := json.MarshalIndent(struct {
		Model        string `json:"model"`
		SystemPrompt string `json:"system_prompt"`
		UserPrompt   string `json:"user_prompt"`
		MaxTokens    int    `json:"max_tokens"`
	}{call.Model, call.SystemPrompt, call.UserPrompt, call.MaxTokens}, "", "  ")
	if err != nil {
		return nil, err
	}
	review, err := json.MarshalIndent(call.AutoReview, "", "  ")
	if err != nil {
		return nil, err
	}
	callRaw, err := json.MarshalIndent(call, "", "  ")
	if err != nil {
		return nil, err
	}
	input, review, callRaw = append(input, '\n'), append(review, '\n'), append(callRaw, '\n')
	rawResponse, output := []byte(call.RawResponse), []byte(call.Output)
	root := filepath.Join(artifactRunRoot(s.Root, pipe, stage, runID), "calls", fmt.Sprintf("%03d_%s", call.Attempt, safeArtifactName(call.PassName)))
	paths := map[string]string{
		"input": filepath.Join(root, "input.json"), "raw": filepath.Join(root, "raw_response.txt"),
		"output": filepath.Join(root, "output.txt"), "review": filepath.Join(root, "review.json"),
		"call": filepath.Join(root, "call.json"), "manifest": filepath.Join(root, "manifest.json"),
	}
	files := []struct {
		path string
		data []byte
	}{{paths["input"], input}, {paths["raw"], rawResponse}, {paths["output"], output}, {paths["review"], review}, {paths["call"], callRaw}}
	var repair []byte
	if call.Repair != nil {
		repair, err = json.MarshalIndent(call.Repair, "", "  ")
		if err != nil {
			return nil, err
		}
		repair = append(repair, '\n')
		paths["repair"] = filepath.Join(root, "repair.json")
		files = append(files, struct {
			path string
			data []byte
		}{paths["repair"], repair})
	}
	for _, file := range files {
		if err := writeArtifact(file.path, file.data, true); err != nil {
			return nil, err
		}
	}
	rel := func(path string) string { return filepath.ToSlash(mustRel(s.Root, path)) }
	manifest := &ArtifactCallManifest{
		SchemaVersion: call.SchemaVersion, Stage: stage, RunID: runID, CallID: call.CallID, Attempt: call.Attempt,
		ArtifactVersion: pipe.VersionID, Root: rel(root), InputPath: rel(paths["input"]), RawResponsePath: rel(paths["raw"]),
		OutputPath: rel(paths["output"]), ReviewPath: rel(paths["review"]), CallPath: rel(paths["call"]), ManifestPath: rel(paths["manifest"]),
		InputHash: hashArtifact(input), RawResponseHash: hashArtifact(rawResponse), OutputHash: hashArtifact(output), ReviewHash: hashArtifact(review), CallHash: hashArtifact(callRaw),
	}
	if call.Repair != nil {
		manifest.RepairPath, manifest.RepairHash = rel(paths["repair"]), hashArtifact(repair)
	}
	manifestRaw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeArtifact(paths["manifest"], append(manifestRaw, '\n'), true); err != nil {
		return nil, err
	}
	return manifest, nil
}

func artifactRunPath(root, scriptID, versionID, stage, runID, filename string) string {
	scope := ""
	if stage == StageStoryScenes || stage == StageDirectionScenes || stage == "compile-preview" {
		parts := strings.Split(runID, "_")
		if len(parts) > 2 {
			scope = parts[len(parts)-2]
		}
	}
	pipe := &ScriptPipeline{StageRuns: []StageRun{{Stage: stage, SceneIDs: []string{scope}, ShotIDs: []string{scope}}}}
	base := filepath.Join(root, safeArtifactName(scriptID), safeArtifactName(versionID))
	return filepath.Join(artifactRunRoot(base, pipe, stage, runID), filename)
}

func latestStageStartedAt(pipe *ScriptPipeline, runID string) string {
	for i := len(pipe.StageRuns) - 1; i >= 0; i-- {
		if pipe.StageRuns[i].ID == runID {
			return pipe.StageRuns[i].StartedAt
		}
	}
	return ""
}

// LoadLatestPipeline restores the most recently persisted complete snapshot.
// Read-only repair previews never become an authoritative workflow state.
func (s *FileArtifactStore) LoadPipelineRun(scriptID, versionID, stage, runID string) (*ScriptPipeline, error) {
	if s == nil || scriptID == "" || versionID == "" || stage == "" || runID == "" ||
		safeArtifactName(scriptID) != scriptID || safeArtifactName(versionID) != versionID || safeArtifactName(runID) != runID {
		return nil, fmt.Errorf("valid pipeline run identity required")
	}
	path := artifactRunPath(s.Root, scriptID, versionID, stage, runID, "pipeline.json")
	manifestRaw, err := os.ReadFile(filepath.Join(filepath.Dir(path), "manifest.json"))
	if err != nil {
		return nil, err
	}
	var manifest ArtifactRunManifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if manifest.PipelinePath != filepath.ToSlash(mustRel(s.Root, path)) || manifest.PipelineHash == "" || hashArtifact(raw) != manifest.PipelineHash {
		return nil, fmt.Errorf("pipeline artifact hash mismatch: %s", path)
	}
	if manifest.StartedAt == "" || manifest.Stage != stage || manifest.RunID != runID {
		return nil, fmt.Errorf("pipeline run manifest identity mismatch: %s", path)
	}
	var pipe ScriptPipeline
	if err := json.Unmarshal(raw, &pipe); err != nil {
		return nil, err
	}
	if pipe.SchemaVersion != PipelineSchemaVersion {
		return nil, fmt.Errorf("%w; old data is not compatible, parse the script again", ErrPipelineSchemaUnsupported)
	}
	if pipe.ScriptID != scriptID || pipe.VersionID != versionID {
		return nil, fmt.Errorf("pipeline artifact identity mismatch: %s", path)
	}
	return &pipe, nil
}

func (s *FileArtifactStore) LoadLatestPipeline(scriptID, versionID string) (*ScriptPipeline, error) {
	if s == nil || safeArtifactName(scriptID) != scriptID || safeArtifactName(versionID) != versionID || scriptID == "" || versionID == "" {
		return nil, fmt.Errorf("valid script_id and version_id required to load pipeline")
	}
	root := filepath.Join(s.Root, scriptID, versionID)
	var latest *ScriptPipeline
	var latestStarted string
	var latestRun string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || entry.Name() != "pipeline.json" {
			return nil
		}
		manifestPath := filepath.Join(filepath.Dir(path), "manifest.json")
		manifestRaw, err := os.ReadFile(manifestPath)
		if err != nil {
			return err
		}
		var manifest ArtifactRunManifest
		if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
			return fmt.Errorf("decode pipeline manifest: %w", err)
		}
		if manifest.Stage == StageStoryRepair || manifest.Stage == StageDirectionRepair {
			return nil
		}
		if manifest.PipelinePath != filepath.ToSlash(mustRel(s.Root, path)) {
			return fmt.Errorf("pipeline path mismatch: %s", path)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if manifest.PipelineHash == "" || hashArtifact(raw) != manifest.PipelineHash {
			return fmt.Errorf("pipeline artifact hash mismatch: %s", path)
		}
		var pipe ScriptPipeline
		if err := json.Unmarshal(raw, &pipe); err != nil {
			return err
		}
		if pipe.SchemaVersion != PipelineSchemaVersion {
			return fmt.Errorf("%w; old data is not compatible, parse the script again", ErrPipelineSchemaUnsupported)
		}
		if pipe.ScriptID != scriptID || pipe.VersionID != versionID {
			return fmt.Errorf("pipeline artifact identity mismatch: %s", path)
		}
		started := manifest.StartedAt
		if started == "" || (latestStageStartedAt(&pipe, manifest.RunID) != "" && started != latestStageStartedAt(&pipe, manifest.RunID)) {
			return fmt.Errorf("pipeline run timestamp mismatch: %s", path)
		}

		if started > latestStarted || (started == latestStarted && manifest.RunID > latestRun) {
			latest, latestStarted, latestRun = &pipe, started, manifest.RunID
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if latest == nil {
		return nil, fmt.Errorf("no persisted pipeline snapshot for %s/%s", scriptID, versionID)
	}
	return latest, nil
}

func writeArtifact(path string, data []byte, immutable bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if immutable {
		flags = os.O_WRONLY | os.O_CREATE | os.O_EXCL
	}
	file, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		if immutable && os.IsExist(err) {
			return fmt.Errorf("immutable artifact exists: %s", path)
		}
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func mustRel(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return rel
}
func hashArtifact(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
