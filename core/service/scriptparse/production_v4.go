package scriptparse

// v4 production authority: locked_script → three layers (global facts, scene
// skeleton, direction) → Gate 1 / Gate 2, persisted as per-entity artifacts/v4
// files with SQLite holding only indexes, workflow state and pointers. This
// file never talks to generation providers; media execution is a later phase.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

// ProductionService wires the single scriptparse engine to the v4 authorities.
type ProductionService struct {
	Workspace string
	Files     *artifacts.Store
	Runs      *artifacts.RunRecorder
	V4        port.V4Store
	Projects  port.ProjectStore
	Series    port.SeriesStore
	LLM       port.LLMProvider
	Calls     port.ModelCallStore
	Assets    port.AssetStore

	engine *FileArtifactStore
}

func NewProductionService(workspace string, v4 port.V4Store, projects port.ProjectStore, series port.SeriesStore, llm port.LLMProvider, calls port.ModelCallStore) *ProductionService {
	return &ProductionService{
		Workspace: workspace,
		Files:     artifacts.NewStore(workspace),
		Runs:      artifacts.NewRunRecorder(workspace),
		V4:        v4, Projects: projects, Series: series, LLM: llm, Calls: calls,
		engine: NewFileArtifactStore(workspace),
	}
}

// ProductionRunOptions carries only IDs, versions and workflow instructions.
type ProductionRunOptions struct {
	Model             string
	Locale            string
	StopAt            string // story gate (default) or direction
	OnlySceneIDs      []string
	TargetDurationSec float64
	PreferredShotSec  float64
	MaxShotSec        float64
	Instruction       string
	ReviewOnly        bool // direction: fresh risk review of carried shots, no scene LLM calls
}

// ArtifactInventoryItem is one immutable artifact pointer row for the
// workbench. The body is never embedded: clients load it by Ref and hash.
type ArtifactInventoryItem struct {
	AggregateKind string            `json:"aggregate_kind"`
	ID            string            `json:"id"`
	Status        string            `json:"status"`
	Revision      int               `json:"revision"`
	Title         string            `json:"title,omitempty"`
	SceneID       string            `json:"scene_id,omitempty"`
	ShotID        string            `json:"shot_id,omitempty"`
	Ref           map[string]any    `json:"ref,omitempty"`
	Approvals     []port.V4Approval `json:"approvals,omitempty"`
	UpdatedAt     string            `json:"updated_at,omitempty"`
}

// ArtifactInventoryGroup is one readable layer of the production archive.
type ArtifactInventoryGroup struct {
	ID    string                  `json:"id"`
	Items []ArtifactInventoryItem `json:"items"`
}

// ArtifactInventory is the complete stage-artifact index of one episode.
type ArtifactInventory struct {
	ProductionID string                   `json:"production_id"`
	EpisodeID    string                   `json:"episode_id"`
	SeriesID     string                   `json:"series_id"`
	Status       string                   `json:"status"`
	LockedScript map[string]any           `json:"locked_script_ref,omitempty"`
	StoryLockRef map[string]any           `json:"story_lock_ref,omitempty"`
	DirectionRef map[string]any           `json:"direction_lock_ref,omitempty"`
	GroupRefs    []map[string]any         `json:"group_refs,omitempty"`
	ShotRefs     []map[string]any         `json:"shot_refs,omitempty"`
	RegistryRef  map[string]any           `json:"registry_ref,omitempty"`
	Groups       []ArtifactInventoryGroup `json:"groups"`
}

var artifactInventoryKinds = []struct {
	Group string
	Kind  string
}{
	{"script", port.AggLockedScript},
	{"story", port.AggStoryArtifact},
	{"scenes", port.AggSceneArtifact},
	{"entities", port.AggEntityRegistry},
	{"shots", port.AggShotArtifact},
	{"groups", port.AggShotGroup},
	{"media", port.AggMediaTake},
	{"media", port.AggAssetBinding},
	{"delivery", port.AggEpisodeTimeline},
	{"delivery", port.AggRenderManifest},
	{"delivery", port.AggFinalReview},
}

// ArtifactInventory lists every aggregate artifact of the episode with its
// active version/hash, typed ref and human approvals. It is read-only.
func (s *ProductionService) ArtifactInventory(episodeID string) (*ArtifactInventory, error) {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil {
		return nil, err
	}
	if agg == nil {
		return nil, fmt.Errorf("episode %s has no production; artifacts appear after the locked script starts production", episodeID)
	}
	out := &ArtifactInventory{
		ProductionID: agg.ID, EpisodeID: episodeID, SeriesID: agg.SeriesID, Status: agg.Status,
		LockedScript: asMapV4(agg.State["locked_script_ref"]),
		StoryLockRef: asMapV4(agg.State["story_lock_ref"]),
		DirectionRef: asMapV4(agg.State["direction_lock_ref"]),
		RegistryRef:  asMapV4(agg.State["registry_ref"]),
		ShotRefs:     asMapSliceV4(agg.State["shot_refs"]),
		GroupRefs:    asMapSliceV4(agg.State["group_refs"]),
	}
	byGroup := map[string]*ArtifactInventoryGroup{}
	order := []string{}
	for _, entry := range artifactInventoryKinds {
		rows, err := s.V4.ListAggregates(entry.Kind, agg.SeriesID, episodeID, 500)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			item := ArtifactInventoryItem{
				AggregateKind: row.Kind, ID: row.ID, Status: row.Status, Revision: row.Revision,
				UpdatedAt: row.UpdatedAt,
			}
			item.Ref = findTypedRef(row.State)
			item.Title = inventoryTitle(item.Ref)
			item.SceneID = asStringV4(row.State["scene_id"])
			item.ShotID = firstNonEmpty(asStringV4(row.State["engine_shot_id"]), asStringV4(row.State["shot_id"]))
			if approvals, err := s.V4.ListApprovals(row.Kind, row.ID); err == nil {
				item.Approvals = approvals
			}
			g, ok := byGroup[entry.Group]
			if !ok {
				g = &ArtifactInventoryGroup{ID: entry.Group}
				byGroup[entry.Group] = g
				order = append(order, entry.Group)
			}
			g.Items = append(g.Items, item)
		}
	}
	for _, id := range order {
		out.Groups = append(out.Groups, *byGroup[id])
	}
	return out, nil
}

// findTypedRef walks a pointer-only aggregate state and returns the first
// artifact ref (kind+artifact_id+version+hash) so the client can load it.
func findTypedRef(state map[string]any) map[string]any {
	if state == nil {
		return nil
	}
	if ref := typedRefFromMap(state); ref != nil {
		return ref
	}
	for _, value := range state {
		switch v := value.(type) {
		case map[string]any:
			if ref := findTypedRef(v); ref != nil {
				return ref
			}
		case []any:
			for _, row := range v {
				if m, ok := row.(map[string]any); ok {
					if ref := findTypedRef(m); ref != nil {
						return ref
					}
				}
			}
		}
	}
	return nil
}

func typedRefFromMap(m map[string]any) map[string]any {
	if m == nil || len(m) == 0 {
		return nil
	}
	if asStringV4(m["kind"]) == "" || asStringV4(m["artifact_id"]) == "" {
		return nil
	}
	return m
}

func inventoryTitle(ref map[string]any) string {
	kind := asStringV4(ref["kind"])
	id := asStringV4(ref["artifact_id"])
	if kind == "" {
		return id
	}
	return kind + " · " + id
}

func asMapSliceV4(value any) []map[string]any {
	rows, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if m, ok := row.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// ProductionSnapshot is the query projection: SQLite workflow state + file
// refs. Content bodies are fetched per-ref, never embedded here or in SQLite.
type ProductionSnapshot struct {
	ProductionID string         `json:"production_id"`
	EpisodeID    string         `json:"episode_id"`
	SeriesID     string         `json:"series_id"`
	Status       string         `json:"status"`
	Revision     int            `json:"revision"`
	LockedScript map[string]any `json:"locked_script_ref"`
	StoryLockRef map[string]any `json:"story_lock_ref,omitempty"`
	DirectionRef map[string]any `json:"direction_lock_ref,omitempty"`
	StoryHash    string         `json:"story_lock_hash,omitempty"`
	Workflow     map[string]any `json:"workflow"`
	State        map[string]any `json:"state"`
	LLMCalls     int            `json:"llm_calls"`
}

// StartProduction verifies the episode's locked script by hash and creates the
// production pipeline aggregate bound to that exact lock version. Manual
// scripts must first produce the same locked_script; there is no second path.
func (s *ProductionService) StartProduction(episodeID string) (*ProductionSnapshot, error) {
	seriesID, project, err := s.episodeContext(episodeID)
	if err != nil {
		return nil, err
	}
	lockRef, lockAgg, err := s.verifiedLock(project)
	if err != nil {
		return nil, err
	}
	productionID := "prod_" + episodeID
	if existing, err := s.V4.GetAggregate(port.AggProductionPipeline, productionID); err != nil {
		return nil, err
	} else if existing != nil {
		existingLock, _ := existing.State["locked_script_ref"].(map[string]any)
		if refKey(existingLock) != refKey(refMap(lockRef)) {
			return nil, fmt.Errorf("episode %s already has production %s bound to a different lock; produced episodes must go through locked_vnext", episodeID, productionID)
		}
		return s.snapshot(existing)
	}
	agg, err := s.V4.CreateAggregate(port.V4Aggregate{
		Kind: port.AggProductionPipeline, ID: productionID, SeriesID: seriesID, EpisodeID: episodeID,
		Status: "created",
		State: map[string]any{
			"locked_script_ref": refMap(lockRef), "locked_script_id": lockAgg.ID,
			"script_hash": lockAgg.State["script_hash"], "title": project.Title,
			"llm_calls": 0,
		},
	})
	if err != nil {
		return nil, err
	}
	if err := s.V4.AppendLineage([]port.V4LineageEdge{{
		SeriesID: seriesID, FromKind: lockRef.Kind, FromID: lockRef.ArtifactID, FromVer: lockRef.Version, FromHash: lockRef.Hash,
		ToKind: port.AggProductionPipeline, ToID: productionID, ToVer: "v001", ToHash: lockRef.Hash, Relation: "produces",
	}}); err != nil {
		return nil, err
	}
	if lockAgg.Status == "locked" {
		if _, err := s.V4.UpdateAggregate(port.AggLockedScript, lockAgg.ID, lockAgg.Revision, "in_production", nil, "", ""); err != nil {
			return nil, err
		}
	}
	return s.snapshot(agg)
}

// RunStoryLayer re-reads the lock by ID/hash, re-runs the deterministic
// Preprocess and executes the existing global/scene/review stages. It stops at
// Gate 1 awaiting human story lock.
func (s *ProductionService) RunStoryLayer(ctx context.Context, episodeID string, opts ProductionRunOptions) (*ProductionSnapshot, error) {
	agg, pipe, err := s.prepareRun(episodeID, opts)
	if err != nil {
		return nil, err
	}
	if pipe.Workflow.FactsApproved {
		return s.snapshot(agg)
	}
	status := "story_running"
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, agg.Revision, status, nil, "", ""); err != nil {
		return nil, err
	}
	roster, err := s.seriesRoster(agg.SeriesID, episodeID)
	if err != nil {
		return nil, err
	}
	bridge, err := s.previousExit(agg.SeriesID, episodeID)
	if err != nil {
		return nil, err
	}
	pipe.ContinuityBridge = bridge
	_, runErr := RunStoryPhase(ctx, s.LLM, ProcessOpts{
		Existing: pipe, ScriptText: pipe.SourceDocument.Text, Title: pipe.Title,
		Model: opts.Model, Locale: opts.Locale,
		ExistingRoster: roster, Artifacts: s.engine,
		OnlySceneIDs: opts.OnlySceneIDs, StopAt: opts.StopAt,
		TargetDurationSec: opts.TargetDurationSec, SegmentDurationSec: opts.PreferredShotSec, MaxClipSec: opts.MaxShotSec,
		Instruction: opts.Instruction,
	}, nil)
	if err := s.persistAfterRun(agg, pipe, runErr); err != nil {
		return nil, err
	}
	if runErr != nil {
		return nil, runErr
	}
	if pipe.Workflow.AwaitingReview == "facts" {
		if err := s.publishStoryLayer(agg, pipe, opts.Model); err != nil {
			return nil, err
		}
	}
	return s.GetProduction(episodeID)
}

// ApproveStoryLock is Gate 1: independent review must exist, lint blockers must
// be resolved, and the human decision binds the exact story lock hash.
func (s *ProductionService) ApproveStoryLock(episodeID, version, hash, approvedBy, note string) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if err := ApproveFacts(pipe); err != nil {
		return nil, err
	}
	// Persist the approved snapshot first: it becomes the latest authoritative
	// pipeline the direction phase resumes from.
	if err := persistLocalStage(pipe, s.engine, StageGate1, map[string]any{"decision": "approved"}); err != nil {
		return nil, err
	}
	lockRef, err := s.publishStoryLock(agg, pipe, approvedBy, note, "approved")
	if err != nil {
		return nil, err
	}
	if version != "" && version != lockRef.Version {
		return nil, fmt.Errorf("story lock version conflict: approved %s, client expected %s", lockRef.Version, version)
	}
	if hash != "" && hash != pipe.StoryLockHash {
		return nil, fmt.Errorf("story lock hash conflict: client reviewed %s but current is %s", hash, pipe.StoryLockHash)
	}
	if err := s.persistAfterRun(agg, pipe, nil); err != nil {
		return nil, err
	}
	state := cloneState(agg.State)
	state["story_lock_ref"] = refMap(lockRef)
	state["story_lock_hash"] = pipe.StoryLockHash
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "story_locked", state, lockRef.Version, lockRef.Hash); err != nil {
		return nil, err
	}
	if err := s.markStoryAggregates(agg, "locked"); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

// RejectStoryLock returns the story layer for revision without a lock.
func (s *ProductionService) RejectStoryLock(episodeID, approvedBy, note string) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if err := RejectFacts(pipe); err != nil {
		return nil, err
	}
	if err := persistLocalStage(pipe, s.engine, StageGate1, map[string]any{"decision": "rejected"}); err != nil {
		return nil, err
	}
	if _, err := s.publishStoryLock(agg, pipe, approvedBy, note, "rejected"); err != nil {
		return nil, err
	}
	if err := s.persistAfterRun(agg, pipe, nil); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

// RunDirectionLayer requires the Gate 1 story lock and runs the existing
// per-scene direction stage, stopping at Gate 2.
func (s *ProductionService) RunDirectionLayer(ctx context.Context, episodeID string, opts ProductionRunOptions) (*ProductionSnapshot, error) {
	agg, pipe, err := s.prepareRun(episodeID, opts)
	if err != nil {
		return nil, err
	}
	if !pipe.Workflow.FactsApproved || pipe.StoryLockHash == "" {
		return nil, fmt.Errorf("Gate 1 story lock required before direction")
	}
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "direction_running", nil, "", ""); err != nil {
		return nil, err
	}
	processOpts := ProcessOpts{
		Existing: pipe, Model: opts.Model, Locale: opts.Locale, Artifacts: s.engine,
		OnlySceneIDs: opts.OnlySceneIDs, UntilShots: true,
		TargetDurationSec: opts.TargetDurationSec, SegmentDurationSec: opts.PreferredShotSec, MaxClipSec: opts.MaxShotSec,
		Instruction: opts.Instruction,
	}
	if opts.ReviewOnly {
		// locked_vnext pure reorder: cut order changed but every shot's content
		// is carried forward. Only a fresh risk review runs — scene direction
		// LLM calls would re-pay for identical production facts.
		if len(pipe.ShotList) == 0 {
			return nil, fmt.Errorf("review-only direction requires carried shots; run the full direction layer instead")
		}
		processOpts.RerunStage = StageDirectionReview
	}
	_, runErr := RunDirectionPhase(ctx, s.LLM, processOpts, nil)
	if err := s.persistAfterRun(agg, pipe, runErr); err != nil {
		return nil, err
	}
	if runErr != nil {
		return nil, runErr
	}
	if pipe.Workflow.AwaitingReview == "shots" {
		if err := s.publishDirectionLayer(agg, pipe, opts.Model); err != nil {
			return nil, err
		}
	}
	return s.GetProduction(episodeID)
}

// ApproveDirectionLock is Gate 2: it locks the shot list, audio plans and the
// structured episode exit. ShotGroup compilation belongs to the media phase
// and consumes exactly this lock.
func (s *ProductionService) ApproveDirectionLock(episodeID, approvedBy, note string) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if err := ApproveShots(pipe); err != nil {
		return nil, err
	}
	if err := persistLocalStage(pipe, s.engine, StageGate2, map[string]any{"decision": "approved"}); err != nil {
		return nil, err
	}
	lockRef, err := s.publishDirectionLock(agg, pipe, approvedBy, note)
	if err != nil {
		return nil, err
	}
	if err := s.persistAfterRun(agg, pipe, nil); err != nil {
		return nil, err
	}
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	state["direction_lock_ref"] = refMap(lockRef)
	state["episode_exit"] = pipe.EpisodeExit
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "direction_locked", state, lockRef.Version, lockRef.Hash); err != nil {
		return nil, err
	}
	if err := s.markAggregates(agg, port.AggShotArtifact, "locked"); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

// RejectDirectionLock returns the direction layer for revision.
func (s *ProductionService) RejectDirectionLock(episodeID, approvedBy, note string) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if err := RejectShots(pipe); err != nil {
		return nil, err
	}
	if err := persistLocalStage(pipe, s.engine, StageGate2, map[string]any{"decision": "rejected"}); err != nil {
		return nil, err
	}
	if err := s.persistAfterRun(agg, pipe, nil); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

// EditShot applies one validated production edit (never story canon), creates
// a new immutable shot version and invalidates Gate 2 for re-review.
func (s *ProductionService) EditShot(episodeID, shotID string, edit ShotProductionEdit) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if err := EditShotProduction(pipe, shotID, edit); err != nil {
		return nil, err
	}
	if err := persistLocalStage(pipe, s.engine, StageGate2, map[string]any{"decision": "production_edit", "shot_id": shotID}); err != nil {
		return nil, err
	}
	sh := shotByID(pipe, shotID)
	lockRef, err := s.storyLockRef(agg)
	if err != nil {
		return nil, err
	}
	if _, err := s.publishShot(agg, pipe, *sh, lockRef, artifacts.Producer{Model: "human_edit"}); err != nil {
		return nil, err
	}
	if err := s.persistAfterRun(agg, pipe, nil); err != nil {
		return nil, err
	}
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	delete(state, "direction_lock_ref")
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "awaiting_direction_lock", state, "", ""); err != nil {
		return nil, err
	}
	if err := s.markAggregates(agg, port.AggShotArtifact, "needs_revision"); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

// GetProduction returns the workflow snapshot for one episode.
func (s *ProductionService) GetProduction(episodeID string) (*ProductionSnapshot, error) {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil {
		return nil, err
	}
	if agg == nil {
		return nil, fmt.Errorf("episode %s has no production; start it from its locked script", episodeID)
	}
	return s.snapshot(agg)
}

// LoadArtifact reads one hash-verified artifact body by exact ref.
func (s *ProductionService) LoadArtifact(ref artifacts.Ref) (*artifacts.Envelope, error) {
	return s.Files.Load(ref)
}

// ---- internal helpers ----

func (s *ProductionService) episodeContext(episodeID string) (string, *port.ProjectDetail, error) {
	project, err := s.Projects.Get(episodeID)
	if err != nil {
		return "", nil, err
	}
	if project == nil {
		return "", nil, fmt.Errorf("episode project %s not found", episodeID)
	}
	if project.Incompatible || !port.IsV4State(project.State) {
		return "", nil, port.NewIncompatibleError("episode_project", episodeID)
	}
	series, _, err := s.Series.FindSeriesByEpisode(episodeID)
	if err != nil {
		return "", nil, err
	}
	if series == nil {
		return "", nil, fmt.Errorf("episode %s is not attached to a series; v4 production requires a season episode", episodeID)
	}
	if series.Incompatible {
		return "", nil, port.NewIncompatibleError("series", series.ID)
	}
	return series.ID, project, nil
}

func (s *ProductionService) verifiedLock(project *port.ProjectDetail) (artifacts.Ref, *port.V4Aggregate, error) {
	lockMap, _ := project.State["locked_script_ref"].(map[string]any)
	lockRef, err := refFromMap(lockMap)
	if err != nil {
		return artifacts.Ref{}, nil, fmt.Errorf("episode %s has no locked script; lock a candidate or manual script first", project.ID)
	}
	// Server-side re-read: the immutable lock file must still match its hash.
	if _, err := s.Files.Load(lockRef); err != nil {
		return artifacts.Ref{}, nil, fmt.Errorf("locked script verification failed: %w", err)
	}
	lockID := lockRef.ArtifactID
	agg, err := s.V4.GetAggregate(port.AggLockedScript, lockID)
	if err != nil || agg == nil {
		return artifacts.Ref{}, nil, fmt.Errorf("locked script aggregate %s not found", lockID)
	}
	if agg.ActiveVersion != lockRef.Version || agg.ActiveHash != lockRef.Hash {
		return artifacts.Ref{}, nil, fmt.Errorf("episode lock ref is stale; the active lock is %s", agg.ActiveVersion)
	}
	return lockRef, agg, nil
}

func (s *ProductionService) loadRun(episodeID string) (*port.V4Aggregate, *ScriptPipeline, error) {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil {
		return nil, nil, err
	}
	if agg == nil {
		return nil, nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	scriptID, versionID := asStringV4(agg.State["script_id"]), asStringV4(agg.State["version_id"])
	if scriptID == "" || versionID == "" {
		return nil, nil, fmt.Errorf("production %s has no engine pipeline yet; run the story layer first", agg.ID)
	}
	pipe, err := s.engine.LoadLatestPipeline(scriptID, versionID)
	if err != nil {
		return nil, nil, fmt.Errorf("restore authoritative pipeline: %w", err)
	}
	if err := s.applyAssetBindings(agg, pipe); err != nil {
		return nil, nil, err
	}
	return agg, pipe, nil
}

// applyAssetBindings overlays the human-bound look/location master assets onto
// the loaded registry projection. Bindings are production decisions stored as
// versioned aggregates — never story canon — so they are applied in memory and
// do not change the story lock hash. The media compiler and shot projections
// then resolve typed group references from the same authoritative bindings.
func (s *ProductionService) applyAssetBindings(agg *port.V4Aggregate, pipe *ScriptPipeline) error {
	if pipe.EntityRegistry == nil {
		return nil
	}
	rows, err := s.V4.ListAggregates(port.AggAssetBinding, agg.SeriesID, agg.EpisodeID, 500)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.Status != "bound" || asStringV4(row.State["production_id"]) != agg.ID {
			continue
		}
		entityKind := asStringV4(row.State["entity_kind"])
		entityID := asStringV4(row.State["entity_id"])
		assetID := asStringV4(row.State["asset_id"])
		if entityID == "" || assetID == "" {
			continue
		}
		for i := range pipe.EntityRegistry.Characters {
			c := &pipe.EntityRegistry.Characters[i]
			for j := range c.Looks {
				if bindingTargetsLook(entityKind, entityID, c.CharacterID, c.Looks[j].LookID) {
					c.Looks[j].ReferenceAssetID = assetID
				}
			}
		}
		for i := range pipe.EntityRegistry.Locations {
			loc := &pipe.EntityRegistry.Locations[i]
			for j := range loc.Looks {
				if bindingTargetsLook(entityKind, entityID, loc.LocationID, loc.Looks[j].LookID) {
					loc.Looks[j].ReferenceAssetID = assetID
				}
			}
		}
	}
	return nil
}

// bindingTargetsLook reports whether one asset binding covers one look.
// look-scoped bindings bind exactly one look; character/location/style bindings
// cover every look of that entity (the shared identity/environment master).
func bindingTargetsLook(entityKind, entityID, ownerID, lookID string) bool {
	switch entityKind {
	case "look":
		return lookID == entityID
	case "character", "location", "entity", "style":
		return ownerID == entityID
	default:
		return false
	}
}

func (s *ProductionService) prepareRun(episodeID string, opts ProductionRunOptions) (*port.V4Aggregate, *ScriptPipeline, error) {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		if _, err := s.StartProduction(episodeID); err != nil {
			return nil, nil, err
		}
		agg, err = s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
		if err != nil || agg == nil {
			return nil, nil, fmt.Errorf("production creation failed")
		}
	}
	if asStringV4(agg.State["script_id"]) != "" {
		return s.loadRun(episodeID)
	}
	// Fresh pipeline: re-read the exact locked script markdown by hash.
	_, project, err := s.episodeContext(episodeID)
	if err != nil {
		return nil, nil, err
	}
	lockRef, lockAgg, err := s.verifiedLock(project)
	if err != nil {
		return nil, nil, err
	}
	scriptMD, err := s.Files.ReadSeriesFile(fmt.Sprintf("series/%s/episodes/%s/scripts/%s_%s/script.md",
		agg.SeriesID, episodeID, lockRef.ArtifactID, lockRef.Version))
	if err != nil {
		return nil, nil, fmt.Errorf("episode script copy missing: %w", err)
	}
	if got := hashTextV4(string(scriptMD)); got != asStringV4(lockAgg.State["script_hash"]) {
		return nil, nil, fmt.Errorf("episode script hash mismatch: the locked script was tampered")
	}
	pipe, err := Preprocess(string(scriptMD), project.Title)
	if err != nil {
		return nil, nil, err
	}
	pipe.Locale = NormalizeLocale(opts.Locale)
	if err := persistNewSource(pipe, s.engine); err != nil {
		return nil, nil, err
	}
	state := cloneState(agg.State)
	state["script_id"], state["version_id"] = pipe.ScriptID, pipe.VersionID
	fresh, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, agg.Revision, "", state, "", "")
	if err != nil {
		return nil, nil, err
	}
	return fresh, pipe, nil
}

// persistAfterRun stores the authoritative engine snapshot pointer + workflow
// summary. Content bodies stay in artifacts; state carries only pointers.
func (s *ProductionService) persistAfterRun(agg *port.V4Aggregate, pipe *ScriptPipeline, runErr error) error {
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return fmt.Errorf("production aggregate lost")
	}
	status := fresh.Status
	switch {
	case runErr != nil:
		status = "failed"
	case pipe.Workflow.ShotsApproved:
		status = "awaiting_direction_lock"
	case pipe.Workflow.AwaitingReview == "shots":
		status = "awaiting_direction_lock"
	case pipe.Workflow.FactsApproved:
		status = "awaiting_story_lock"
	case pipe.Workflow.AwaitingReview == "facts":
		status = "awaiting_story_lock"
	}
	state := cloneState(fresh.State)
	state["script_id"], state["version_id"] = pipe.ScriptID, pipe.VersionID
	state["workflow"] = pipe.Workflow
	state["story_lock_hash"] = pipe.StoryLockHash
	state["llm_calls"] = asIntV4(state["llm_calls"]) + pipe.LLMCalls
	if runErr != nil {
		state["error"] = runErr.Error()
	} else {
		delete(state, "error")
	}
	_, err = s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, status, state, "", "")
	return err
}

func (s *ProductionService) snapshot(agg *port.V4Aggregate) (*ProductionSnapshot, error) {
	state := cloneState(agg.State)
	workflow, _ := state["workflow"].(map[string]any)
	delete(state, "workflow")
	return &ProductionSnapshot{
		ProductionID: agg.ID, EpisodeID: agg.EpisodeID, SeriesID: agg.SeriesID,
		Status: agg.Status, Revision: agg.Revision,
		LockedScript: asMapV4(agg.State["locked_script_ref"]),
		StoryLockRef: asMapV4(agg.State["story_lock_ref"]),
		DirectionRef: asMapV4(agg.State["direction_lock_ref"]),
		StoryHash:    asStringV4(agg.State["story_lock_hash"]),
		Workflow:     workflow, State: state,
		LLMCalls: asIntV4(agg.State["llm_calls"]),
	}, nil
}

// publishArtifact: immutable file → committed SQLite manifest → atomic current.
func (s *ProductionService) publishArtifact(seriesID string, e *artifacts.Envelope) (artifacts.Ref, error) {
	manifest, err := s.Files.Write(seriesID, e)
	if err != nil {
		return artifacts.Ref{}, err
	}
	ref := e.Ref(seriesID)
	if err := s.V4.IndexArtifact(port.V4ArtifactIndex{
		SeriesID: seriesID, Kind: ref.Kind, ArtifactID: ref.ArtifactID, Version: ref.Version,
		Hash: ref.Hash, RelativePath: manifest.RelativePath, CreatedAt: manifest.CreatedAt,
	}); err != nil {
		return artifacts.Ref{}, err
	}
	previous := ""
	if cur, err := s.V4.ArtifactCurrent(seriesID, ref.Kind, ref.ArtifactID); err != nil {
		return artifacts.Ref{}, err
	} else if cur != nil {
		previous = cur.Hash
	}
	if err := s.V4.SetArtifactCurrent(seriesID, ref.Kind, ref.ArtifactID, ref.Version, ref.Hash, previous); err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.Files.PublishVerified(ref, previous); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

func (s *ProductionService) nextVersion(seriesID, kind, artifactID string) (string, error) {
	versions, err := s.V4.ListArtifactVersions(seriesID, kind, artifactID)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("v%03d", len(versions)+1), nil
}

func (s *ProductionService) publishTyped(seriesID, kind, artifactID string, body any, parents []artifacts.Ref, producer artifacts.Producer) (artifacts.Ref, error) {
	version, err := s.nextVersion(seriesID, kind, artifactID)
	if err != nil {
		return artifacts.Ref{}, err
	}
	e, err := artifacts.NewEnvelope(kind, artifactID, version, body, parents, nil, producer)
	if err != nil {
		return artifacts.Ref{}, err
	}
	// Content-addressed idempotency: publishing identical bytes for the same
	// entity returns the existing immutable version instead of a duplicate.
	if cur, err := s.Files.Current(seriesID, kind, artifactID); err == nil && cur.Hash == e.ContentHash {
		return cur, nil
	}
	return s.publishArtifact(seriesID, e)
}

// upsertAggregate creates or updates one pointer-only aggregate row.
func (s *ProductionService) upsertAggregate(kind, id, seriesID, episodeID, status string, state map[string]any, ref artifacts.Ref) error {
	existing, err := s.V4.GetAggregate(kind, id)
	if err != nil {
		return err
	}
	if existing == nil {
		_, err := s.V4.CreateAggregate(port.V4Aggregate{
			Kind: kind, ID: id, SeriesID: seriesID, EpisodeID: episodeID, Status: status,
			ActiveVersion: ref.Version, ActiveHash: ref.Hash, State: state,
		})
		return err
	}
	if existing.ActiveHash == ref.Hash && existing.Status == status {
		return nil
	}
	next := status
	if next == "" {
		next = existing.Status
	}
	if !port.ValidV4Status(kind, next) {
		return fmt.Errorf("%s %s has invalid status %q", kind, id, next)
	}
	_, err = s.V4.UpdateAggregate(kind, id, existing.Revision, next, state, ref.Version, ref.Hash)
	return err
}

func (s *ProductionService) lineage(seriesID string, from artifacts.Ref, to artifacts.Ref, relation string) error {
	return s.V4.AppendLineage([]port.V4LineageEdge{{
		SeriesID: seriesID, FromKind: from.Kind, FromID: from.ArtifactID, FromVer: from.Version, FromHash: from.Hash,
		ToKind: to.Kind, ToID: to.ArtifactID, ToVer: to.Version, ToHash: to.Hash, Relation: relation,
	}})
}

// publishStoryLayer writes the story layer as independent per-entity files:
// registry entities (character/look/location/location-look/prop), story global,
// per-scene breakdowns/beats/continuity, and the review packet.
func (s *ProductionService) publishStoryLayer(agg *port.V4Aggregate, pipe *ScriptPipeline, model string) error {
	seriesID, episodeID := agg.SeriesID, agg.EpisodeID
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return fmt.Errorf("production aggregate lost")
	}
	lockRef, err := refFromMap(asMapV4(fresh.State["locked_script_ref"]))
	if err != nil {
		return err
	}
	run, err := s.Runs.StartRun(seriesID, "production.story", map[string]any{"production_id": agg.ID, "locked_script_ref": refMap(lockRef), "model": model})
	if err != nil {
		return err
	}
	producer := artifacts.Producer{RunID: run.RunID, Model: model}
	registryRef, _, _, _, err := s.publishRegistry(agg, pipe, lockRef, producer)
	if err != nil {
		return err
	}
	globalID := agg.ID + "_story_global"
	globalRef, err := s.publishTyped(seriesID, "production.story_global", globalID, map[string]any{
		"locked_script_ref": refMap(lockRef), "story": pipe.StoryMap, "global_beats": pipe.GlobalBeats,
		"registry_ref": refMap(registryRef), "source_hash": pipe.SourceHash, "continuity_bridge": pipe.ContinuityBridge,
	}, []artifacts.Ref{lockRef}, producer)
	if err != nil {
		return err
	}
	if err := s.upsertAggregate(port.AggStoryArtifact, globalID, seriesID, episodeID, "reviewed",
		map[string]any{"story_global_ref": refMap(globalRef), "production_id": agg.ID}, globalRef); err != nil {
		return err
	}
	if err := s.lineage(seriesID, lockRef, globalRef, "story_global"); err != nil {
		return err
	}
	breakdownRefs, beatRefs, continuityRefs := []artifacts.Ref{}, []artifacts.Ref{}, []artifacts.Ref{}
	for _, scene := range pipe.SceneIndex {
		art := pipe.SceneArtifacts[scene.SceneID]
		if art == nil || art.Breakdown == nil || art.Analysis == nil {
			continue
		}
		bdID := agg.ID + "_bd_" + scene.SceneID
		bdRef, err := s.publishTyped(seriesID, "production.scene_breakdown", bdID, map[string]any{
			"locked_script_ref": refMap(lockRef), "scene_id": scene.SceneID, "heading": scene.Heading,
			"breakdown": art.Breakdown, "source_start_line": scene.SourceStartLine, "source_end_line": scene.SourceEndLine,
		}, []artifacts.Ref{lockRef}, producer)
		if err != nil {
			return err
		}
		breakdownRefs = append(breakdownRefs, bdRef)
		if err := s.upsertAggregate(port.AggSceneArtifact, bdID, seriesID, episodeID, "reviewed",
			map[string]any{"breakdown_ref": refMap(bdRef), "scene_id": scene.SceneID, "production_id": agg.ID}, bdRef); err != nil {
			return err
		}
		if err := s.lineage(seriesID, lockRef, bdRef, "scene_breakdown"); err != nil {
			return err
		}
		for i, beat := range art.Analysis.Beats {
			beatID := agg.ID + "_beat_" + beat.BeatID
			beatRef, err := s.publishTyped(seriesID, "production.scene_beat", beatID, map[string]any{
				"scene_id": scene.SceneID, "order": i + 1, "beat": beat,
			}, []artifacts.Ref{bdRef}, producer)
			if err != nil {
				return err
			}
			beatRefs = append(beatRefs, beatRef)
			if err := s.lineage(seriesID, bdRef, beatRef, "scene_beat"); err != nil {
				return err
			}
		}
	}
	if pipe.Continuity != nil {
		for _, st := range pipe.Continuity.SceneStates {
			contID := agg.ID + "_cont_" + st.SceneID
			contRef, err := s.publishTyped(seriesID, "production.scene_continuity", contID, map[string]any{
				"scene_id": st.SceneID, "state": st,
			}, nil, producer)
			if err != nil {
				return err
			}
			continuityRefs = append(continuityRefs, contRef)
		}
	}
	// Review packet under the production directory (immutable).
	reviewRaw, _ := json.MarshalIndent(map[string]any{
		"story_review": pipe.StoryReview, "rule_findings": pipe.RuleFindings, "continuity_issues": continuityIssues(pipe),
	}, "", "  ")
	reviewPath, err := s.Files.WriteSeriesFile(seriesID,
		fmt.Sprintf("episodes/%s/productions/%s/%s/story/reviews/%s/review.json", episodeID, agg.ID, pipe.VersionID, run.RunID), append(reviewRaw, '\n'))
	if err != nil {
		return err
	}
	state := cloneState(fresh.State)
	state["story_global_ref"] = refMap(globalRef)
	state["registry_ref"] = refMap(registryRef)
	state["story_review_path"] = reviewPath
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "", state, "", ""); err != nil {
		return err
	}
	return s.Runs.FinishRun(seriesID, run.RunID, map[string]any{
		"story_global_ref": refMap(globalRef), "registry_ref": refMap(registryRef),
		"breakdown_refs": refMaps(breakdownRefs), "beat_refs": refMaps(beatRefs), "continuity_refs": refMaps(continuityRefs),
	}, nil)
}

// publishRegistry materializes each entity as its own file. Looks are separate
// files; characters carry only look_refs. Reuse decisions bind to existing
// series entities instead of creating duplicates.
func (s *ProductionService) publishRegistry(agg *port.V4Aggregate, pipe *ScriptPipeline, lockRef artifacts.Ref, producer artifacts.Producer) (artifacts.Ref, []artifacts.Ref, []artifacts.Ref, []artifacts.Ref, error) {
	seriesID := agg.SeriesID
	charRefs, locRefs, propRefs := []artifacts.Ref{}, []artifacts.Ref{}, []artifacts.Ref{}
	reuse := []map[string]any{}
	if pipe.EntityRegistry != nil {
		for _, c := range pipe.EntityRegistry.Characters {
			// Character first (real body, no stub): looks reference its exact version.
			charBody := map[string]any{
				"scope": firstNonEmpty(c.Scope, ScopeEpisode), "name": c.Name, "aliases": c.Aliases, "role": c.Role,
				"age_range": c.AgeRange, "gender_presentation": c.GenderPresentation,
				"identity_baseline": c.IdentityBaseline, "visual_identity": c.VisualIdentity,
				"performance_notes": c.PerformanceNotes, "look_refs": []any{},
				"source_basis": firstNonEmpty(c.Basis, "explicit"), "decision": firstNonEmpty(c.Decision, DecisionCreate),
			}
			charRef, err := s.publishTyped(seriesID, "production.character", c.CharacterID, charBody, []artifacts.Ref{lockRef}, producer)
			if err != nil {
				return artifacts.Ref{}, nil, nil, nil, err
			}
			lookRefs := []artifacts.Ref{}
			for _, lk := range c.Looks {
				lookBody := map[string]any{
					"character_ref": refMap(charRef), "label": firstNonEmpty(lk.Label, c.Name),
					"hair": lk.Hair, "wardrobe": lk.Wardrobe, "accessories": lk.Accessories,
					"visual_prompt": composeCharacterLookBody(lk), "source_basis": firstNonEmpty(c.Basis, "explicit"),
				}
				lookRef, err := s.publishTyped(seriesID, "production.character_look", lk.LookID, lookBody, []artifacts.Ref{lockRef}, producer)
				if err != nil {
					return artifacts.Ref{}, nil, nil, nil, err
				}
				lookRefs = append(lookRefs, lookRef)
			}
			if len(lookRefs) > 0 {
				charBody["look_refs"] = refMaps(lookRefs)
				charBody["default_look_ref"] = refMap(lookRefs[0])
				charRef, err = s.publishTyped(seriesID, "production.character", c.CharacterID, charBody, []artifacts.Ref{lockRef}, producer)
				if err != nil {
					return artifacts.Ref{}, nil, nil, nil, err
				}
			}
			charRefs = append(charRefs, charRef)
			if c.Decision == DecisionReuse && c.ExistingCharacterID != "" {
				reuse = append(reuse, map[string]any{"entity": "character", "id": c.CharacterID, "existing_id": c.ExistingCharacterID})
			}
		}
		for _, loc := range pipe.EntityRegistry.Locations {
			locBody := map[string]any{
				"name": loc.Name, "scope": firstNonEmpty(loc.Scope, ScopeEpisode),
				"look_refs": []any{}, "source_basis": "explicit",
			}
			locRef, err := s.publishTyped(seriesID, "production.location", loc.LocationID, locBody, []artifacts.Ref{lockRef}, producer)
			if err != nil {
				return artifacts.Ref{}, nil, nil, nil, err
			}
			lookRefs := []artifacts.Ref{}
			for _, lk := range loc.Looks {
				lookBody := map[string]any{
					"location_ref": refMap(locRef), "label": firstNonEmpty(lk.Label, loc.Name),
					"environment_prompt": firstNonEmpty(lk.Body, loc.Body),
				}
				lookRef, err := s.publishTyped(seriesID, "production.location_look", lk.LookID, lookBody, []artifacts.Ref{lockRef}, producer)
				if err != nil {
					return artifacts.Ref{}, nil, nil, nil, err
				}
				lookRefs = append(lookRefs, lookRef)
			}
			if len(lookRefs) > 0 {
				locBody["look_refs"] = refMaps(lookRefs)
				locBody["default_look_ref"] = refMap(lookRefs[0])
				locRef, err = s.publishTyped(seriesID, "production.location", loc.LocationID, locBody, []artifacts.Ref{lockRef}, producer)
				if err != nil {
					return artifacts.Ref{}, nil, nil, nil, err
				}
			}
			locRefs = append(locRefs, locRef)
			if loc.Decision == DecisionReuse && loc.ExistingLocationID != "" {
				reuse = append(reuse, map[string]any{"entity": "location", "id": loc.LocationID, "existing_id": loc.ExistingLocationID})
			}
		}
		for _, p := range pipe.EntityRegistry.Props {
			propRef, err := s.publishTyped(seriesID, "production.prop", p.ElementID, map[string]any{
				"name": p.Name, "category": firstNonEmpty(p.Category, "prop"), "source_basis": firstNonEmpty(p.Basis, "explicit"),
			}, []artifacts.Ref{lockRef}, producer)
			if err != nil {
				return artifacts.Ref{}, nil, nil, nil, err
			}
			propRefs = append(propRefs, propRef)
		}
	}
	registryID := agg.ID + "_registry"
	registryRef, err := s.publishTyped(seriesID, "production.entity_registry", registryID, map[string]any{
		"locked_script_ref": refMap(lockRef), "character_refs": refMaps(charRefs), "location_refs": refMaps(locRefs),
		"prop_refs": refMaps(propRefs), "reuse_decisions": reuse,
	}, []artifacts.Ref{lockRef}, producer)
	if err != nil {
		return artifacts.Ref{}, nil, nil, nil, err
	}
	if err := s.upsertAggregate(port.AggEntityRegistry, registryID, seriesID, agg.EpisodeID, "active",
		map[string]any{"registry_ref": refMap(registryRef), "production_id": agg.ID}, registryRef); err != nil {
		return artifacts.Ref{}, nil, nil, nil, err
	}
	return registryRef, charRefs, locRefs, propRefs, nil
}

// publishStoryBaseline records an independently reviewed story snapshot for
// direction generation. It deliberately creates no approval row: only the
// later ProductionBlueprint decision can approve the story and direction.
func (s *ProductionService) publishStoryBaseline(agg *port.V4Aggregate, pipe *ScriptPipeline) (artifacts.Ref, error) {
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return artifacts.Ref{}, fmt.Errorf("production aggregate lost")
	}
	scriptRef, err := refFromMap(asMapV4(fresh.State["locked_script_ref"]))
	if err != nil {
		return artifacts.Ref{}, err
	}
	globalRef, err := refFromMap(asMapV4(fresh.State["story_global_ref"]))
	if err != nil {
		return artifacts.Ref{}, fmt.Errorf("reviewed story artifacts missing")
	}
	registryRef, err := refFromMap(asMapV4(fresh.State["registry_ref"]))
	if err != nil {
		return artifacts.Ref{}, err
	}
	if pipe.StoryLockHash == "" || pipe.StoryReview == nil || !pipe.StoryReview.Reviewed {
		return artifacts.Ref{}, fmt.Errorf("independently reviewed story required")
	}
	ref, err := s.publishTyped(fresh.SeriesID, "production.story_baseline", fresh.ID+"_story_lock", map[string]any{
		"locked_script_ref": refMap(scriptRef), "story_lock_hash": pipe.StoryLockHash,
		"story_global_ref": refMap(globalRef), "registry_ref": refMap(registryRef),
		"review_path": asStringV4(fresh.State["story_review_path"]),
	}, []artifacts.Ref{scriptRef, globalRef}, artifacts.Producer{})
	if err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.lineage(fresh.SeriesID, globalRef, ref, "reviewed_story_baseline"); err != nil {
		return artifacts.Ref{}, err
	}
	state := cloneState(fresh.State)
	state["story_lock_ref"] = refMap(ref)
	state["story_lock_hash"] = pipe.StoryLockHash
	state["story_baseline_pending"] = true
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, fresh.ID, fresh.Revision, "awaiting_direction_lock", state, ref.Version, ref.Hash); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

func (s *ProductionService) publishStoryLock(agg *port.V4Aggregate, pipe *ScriptPipeline, approvedBy, note, decision string) (artifacts.Ref, error) {
	seriesID := agg.SeriesID
	lockRef, err := refFromMap(asMapV4(agg.State["locked_script_ref"]))
	if err != nil {
		return artifacts.Ref{}, err
	}
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return artifacts.Ref{}, fmt.Errorf("production aggregate lost")
	}
	globalRef, err := refFromMap(asMapV4(fresh.State["story_global_ref"]))
	if err != nil {
		return artifacts.Ref{}, fmt.Errorf("story layer artifacts missing; run the story layer first")
	}
	registryRef, err := refFromMap(asMapV4(fresh.State["registry_ref"]))
	if err != nil {
		return artifacts.Ref{}, err
	}
	approval, err := s.V4.AppendApproval(port.V4Approval{
		Kind: port.ApprovalStoryLock, SeriesID: seriesID, EpisodeID: agg.EpisodeID,
		AggregateKind: port.AggProductionPipeline, AggregateID: agg.ID,
		Version: pipe.VersionID, Hash: firstNonEmpty(pipe.StoryLockHash, hashTextV4(pipe.SourceHash)),
		Decision: decision, ApprovedBy: firstNonEmpty(approvedBy, "user"), Note: note,
	})
	if err != nil {
		return artifacts.Ref{}, err
	}
	storyHash := pipe.StoryLockHash
	if storyHash == "" {
		storyHash = hashTextV4(pipe.SourceHash)
	}
	lockID := agg.ID + "_story_lock"
	ref, err := s.publishTyped(seriesID, "production.story_lock", lockID, map[string]any{
		"locked_script_ref": refMap(lockRef), "story_lock_hash": storyHash,
		"story_global_ref": refMap(globalRef), "registry_ref": refMap(registryRef),
		"review_path": asStringV4(fresh.State["story_review_path"]), "approval_ref": approval.ID,
		"approved_by": firstNonEmpty(approvedBy, "user"), "approved_at": time.Now().UTC().Format(time.RFC3339Nano),
	}, []artifacts.Ref{lockRef, globalRef}, artifacts.Producer{})
	if err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.lineage(seriesID, globalRef, ref, "story_lock"); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

// publishDirectionLayer writes per-shot narrative files, per-shot audio plans
// and the direction review packet. Generation packages/ShotGroups are compiled
// deterministically by the media phase from this locked shot list.
func (s *ProductionService) publishDirectionLayer(agg *port.V4Aggregate, pipe *ScriptPipeline, model string) error {
	lockRef, err := s.publishStoryBaseline(agg, pipe)
	if err != nil {
		return err
	}
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return fmt.Errorf("production aggregate lost")
	}
	seriesID, episodeID := agg.SeriesID, agg.EpisodeID
	run, err := s.Runs.StartRun(seriesID, "production.direction", map[string]any{"production_id": agg.ID, "story_lock_ref": refMap(lockRef), "model": model})
	if err != nil {
		return err
	}
	producer := artifacts.Producer{RunID: run.RunID, Model: model}
	shotRefs := []artifacts.Ref{}
	for _, sh := range pipe.ShotList {
		ref, err := s.publishShot(agg, pipe, sh, lockRef, producer)
		if err != nil {
			return err
		}
		shotRefs = append(shotRefs, ref)
	}
	reviewRaw, _ := json.MarshalIndent(map[string]any{
		"audit_report": pipe.AuditReport, "rule_findings": pipe.RuleFindings,
	}, "", "  ")
	reviewPath, err := s.Files.WriteSeriesFile(seriesID,
		fmt.Sprintf("episodes/%s/productions/%s/%s/direction/reviews/%s/review.json", episodeID, agg.ID, pipe.VersionID, run.RunID), append(reviewRaw, '\n'))
	if err != nil {
		return err
	}
	state := cloneState(fresh.State)
	state["direction_review_path"] = reviewPath
	state["shot_refs"] = refMaps(shotRefs)
	if _, err := s.V4.UpdateAggregate(port.AggProductionPipeline, agg.ID, fresh.Revision, "", state, "", ""); err != nil {
		return err
	}
	return s.Runs.FinishRun(seriesID, run.RunID, map[string]any{"shot_refs": refMaps(shotRefs)}, nil)
}

func (s *ProductionService) publishShot(agg *port.V4Aggregate, pipe *ScriptPipeline, sh ShotListItem, lockRef artifacts.Ref, producer artifacts.Producer) (artifacts.Ref, error) {
	seriesID := agg.SeriesID
	// Audio plan is its own file; the shot references it.
	audioID := agg.ID + "_audio_" + sh.ShotID
	audio := sh.AudioPlan
	if audio == nil {
		audio = &AudioPlan{Mode: "silent"}
	}
	audioRef, err := s.publishTyped(seriesID, "production.audio_plan", audioID, map[string]any{
		"shot_ref": sh.ShotID, "mode": audio.Mode, "dialogue": audio.Dialogue, "ambience": audio.Ambience,
	}, []artifacts.Ref{lockRef}, producer)
	if err != nil {
		return artifacts.Ref{}, err
	}
	order := 0
	for i, other := range pipe.ShotList {
		if other.ShotID == sh.ShotID {
			order = i + 1
		}
	}
	// Entity bindings become exact versioned refs into this episode's registry.
	castBindings := make([]map[string]any, 0, len(sh.CastBindings))
	for _, b := range sh.CastBindings {
		binding := map[string]any{"character_id": b.CharacterID, "look_id": b.LookID, "name": b.Name}
		if cr, err := s.Files.Current(seriesID, "production.character", b.CharacterID); err == nil {
			binding["character_ref"] = refMap(cr)
		}
		if b.LookID != "" {
			if lr, err := s.Files.Current(seriesID, "production.character_look", b.LookID); err == nil {
				binding["look_ref"] = refMap(lr)
			}
		}
		castBindings = append(castBindings, binding)
	}
	sceneRef := map[string]any{"scene_id": sh.SceneID}
	if br, err := s.Files.Current(seriesID, "production.scene_breakdown", agg.ID+"_bd_"+sh.SceneID); err == nil {
		sceneRef["breakdown_ref"] = refMap(br)
	}
	body := map[string]any{
		"scene_ref": sceneRef, "order": order, "source_beat_refs": sh.SourceBeatIDs,
		"narrative_purpose": sh.NarrativePurpose, "duration_sec": sh.DurationSec,
		"shot_size": sh.ShotSize, "camera_angle": sh.CameraAngle,
		"camera_move": map[string]any{"movement": sh.CameraMovement, "structured": sh.CameraMove},
		"composition": sh.Composition, "visual_action": sh.VisualAction,
		"start_state": sh.StartState, "end_state": sh.EndState,
		"cast_bindings":     castBindings,
		"performance_plans": sh.PerformancePlans, "lighting": sh.Lighting,
		"audio_plan_ref": refMap(audioRef),
	}
	if sh.LocationID != "" {
		if lr, err := s.Files.Current(seriesID, "production.location", sh.LocationID); err == nil {
			body["location_ref"] = refMap(lr)
		}
	}
	if sh.LocationLookID != "" {
		if lr, err := s.Files.Current(seriesID, "production.location_look", sh.LocationLookID); err == nil {
			body["location_look_ref"] = refMap(lr)
		}
	}
	if len(sh.PropIDs) > 0 {
		propRefs := []any{}
		for _, pid := range sh.PropIDs {
			if pr, err := s.Files.Current(seriesID, "production.prop", pid); err == nil {
				propRefs = append(propRefs, refMap(pr))
			}
		}
		body["prop_refs"] = propRefs
	}
	shotID := agg.ID + "_shot_" + sh.ShotID
	ref, err := s.publishTyped(seriesID, "production.shot", shotID, body, []artifacts.Ref{lockRef}, producer)
	if err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.upsertAggregate(port.AggShotArtifact, shotID, seriesID, agg.EpisodeID, "reviewed",
		map[string]any{"shot_ref": refMap(ref), "scene_id": sh.SceneID, "engine_shot_id": sh.ShotID, "production_id": agg.ID}, ref); err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.lineage(seriesID, lockRef, ref, "shot"); err != nil {
		return artifacts.Ref{}, err
	}
	// StoryBeat → Shot lineage keeps provenance exact per beat version.
	for _, beatID := range sh.SourceBeatIDs {
		if beatID == "" {
			continue
		}
		if br, err := s.Files.Current(seriesID, "production.scene_beat", agg.ID+"_beat_"+beatID); err == nil {
			if err := s.lineage(seriesID, br, ref, "shot_covers_beat"); err != nil {
				return artifacts.Ref{}, err
			}
		}
	}
	return ref, nil
}

func (s *ProductionService) publishDirectionLock(agg *port.V4Aggregate, pipe *ScriptPipeline, approvedBy, note string) (artifacts.Ref, error) {
	seriesID := agg.SeriesID
	lockRef, err := s.storyLockRef(agg)
	if err != nil {
		return artifacts.Ref{}, err
	}
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return artifacts.Ref{}, fmt.Errorf("production aggregate lost")
	}
	shotRefs := []artifacts.Ref{}
	for _, rm := range asMapsV4(fresh.State["shot_refs"]) {
		r, err := refFromMap(rm)
		if err != nil {
			return artifacts.Ref{}, err
		}
		shotRefs = append(shotRefs, r)
	}
	if len(shotRefs) == 0 {
		return artifacts.Ref{}, fmt.Errorf("direction layer shots missing; run the direction layer first")
	}
	approval, err := s.V4.AppendApproval(port.V4Approval{
		Kind: port.ApprovalDirectionLock, SeriesID: seriesID, EpisodeID: agg.EpisodeID,
		AggregateKind: port.AggProductionPipeline, AggregateID: agg.ID,
		Version: pipe.VersionID, Hash: pipe.StoryLockHash,
		Decision: "approved", ApprovedBy: firstNonEmpty(approvedBy, "user"), Note: note,
	})
	if err != nil {
		return artifacts.Ref{}, err
	}
	lockID := agg.ID + "_direction_lock"
	ref, err := s.publishTyped(seriesID, "production.direction_lock", lockID, map[string]any{
		"story_lock_ref": refMap(lockRef), "shot_refs": refMaps(shotRefs),
		"review_path": asStringV4(fresh.State["direction_review_path"]), "episode_exit": pipe.EpisodeExit,
		"approval_ref": approval.ID, "approved_by": firstNonEmpty(approvedBy, "user"),
		"approved_at": time.Now().UTC().Format(time.RFC3339Nano),
	}, []artifacts.Ref{lockRef}, artifacts.Producer{})
	if err != nil {
		return artifacts.Ref{}, err
	}
	for _, sr := range shotRefs {
		if err := s.lineage(seriesID, sr, ref, "direction_lock"); err != nil {
			return artifacts.Ref{}, err
		}
	}
	return ref, nil
}

func (s *ProductionService) storyLockRef(agg *port.V4Aggregate) (artifacts.Ref, error) {
	fresh, err := s.V4.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return artifacts.Ref{}, fmt.Errorf("production aggregate lost")
	}
	ref, err := refFromMap(asMapV4(fresh.State["story_lock_ref"]))
	if err != nil {
		return artifacts.Ref{}, fmt.Errorf("Gate 1 story lock required")
	}
	if _, err := s.Files.Load(ref); err != nil {
		return artifacts.Ref{}, fmt.Errorf("story lock verification failed: %w", err)
	}
	return ref, nil
}

func (s *ProductionService) markStoryAggregates(agg *port.V4Aggregate, status string) error {
	for _, kind := range []string{port.AggStoryArtifact, port.AggSceneArtifact} {
		if err := s.markAggregates(agg, kind, status); err != nil {
			return err
		}
	}
	return nil
}

func (s *ProductionService) markAggregates(agg *port.V4Aggregate, kind, status string) error {
	rows, err := s.V4.ListAggregates(kind, agg.SeriesID, agg.EpisodeID, 500)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if asStringV4(row.State["production_id"]) != agg.ID || row.Status == status {
			continue
		}
		if _, err := s.V4.UpdateAggregate(kind, row.ID, row.Revision, status, nil, "", ""); err != nil {
			return err
		}
	}
	return nil
}

// seriesRoster projects existing series entities (files) into the text-only
// catalog the story stage uses for reuse decisions.
func (s *ProductionService) seriesRoster(seriesID, excludeEpisodeID string) (*ExistingRoster, error) {
	roster := &ExistingRoster{}
	chars, err := s.V4.ListAggregates(port.AggEntityRegistry, seriesID, "", 200)
	if err != nil {
		return nil, err
	}
	seenChar, seenLoc := map[string]bool{}, map[string]bool{}
	for _, regAgg := range chars {
		if regAgg.EpisodeID == excludeEpisodeID {
			continue
		}
		regRef, err := refFromMap(asMapV4(regAgg.State["registry_ref"]))
		if err != nil {
			continue
		}
		body, err := s.loadBody(regRef)
		if err != nil {
			return nil, err
		}
		for _, cm := range asMapsV4(body["character_refs"]) {
			cr, err := refFromMap(cm)
			if err != nil || seenChar[cr.ArtifactID] {
				continue
			}
			seenChar[cr.ArtifactID] = true
			cb, err := s.loadBody(cr)
			if err != nil {
				return nil, err
			}
			ec := ExistingCharacter{ID: cr.ArtifactID, Name: asStringV4(cb["name"]), Aliases: asStringsV4(cb["aliases"]),
				VisualIdentity: asStringV4(cb["visual_identity"]), IdentityBaseline: asStringV4(cb["identity_baseline"])}
			for _, lm := range asMapsV4(cb["look_refs"]) {
				lr, err := refFromMap(lm)
				if err != nil {
					continue
				}
				lb, err := s.loadBody(lr)
				if err != nil {
					return nil, err
				}
				ec.Looks = append(ec.Looks, ExistingLook{ID: lr.ArtifactID, Label: asStringV4(lb["label"]), Body: asStringV4(lb["visual_prompt"])})
			}
			roster.Characters = append(roster.Characters, ec)
		}
		for _, lm := range asMapsV4(body["location_refs"]) {
			lr, err := refFromMap(lm)
			if err != nil || seenLoc[lr.ArtifactID] {
				continue
			}
			seenLoc[lr.ArtifactID] = true
			lb, err := s.loadBody(lr)
			if err != nil {
				return nil, err
			}
			es := ExistingScene{ID: lr.ArtifactID, Name: asStringV4(lb["name"])}
			for _, vm := range asMapsV4(lb["look_refs"]) {
				vr, err := refFromMap(vm)
				if err != nil {
					continue
				}
				vb, err := s.loadBody(vr)
				if err != nil {
					return nil, err
				}
				es.Looks = append(es.Looks, ExistingLook{ID: vr.ArtifactID, Label: asStringV4(vb["label"]), Body: asStringV4(vb["environment_prompt"])})
			}
			roster.Scenes = append(roster.Scenes, es)
		}
	}
	if len(roster.Characters) == 0 && len(roster.Scenes) == 0 {
		return nil, nil
	}
	return roster, nil
}

// previousExit reads the most recent earlier episode's approved direction lock
// exit state as read-only opening context.
func (s *ProductionService) previousExit(seriesID, episodeID string) (*ContinuityBridge, error) {
	episodes, err := s.Series.ListEpisodes(seriesID)
	if err != nil {
		return nil, err
	}
	var current *port.SeriesEpisodeSummary
	for i := range episodes {
		if episodes[i].EpisodeProjectID == episodeID {
			current = &episodes[i]
			break
		}
	}
	if current == nil {
		return nil, nil
	}
	candidates := []port.SeriesEpisodeSummary{}
	for _, ep := range episodes {
		if ep.SeasonNumber == current.SeasonNumber && ep.EpisodeNumber < current.EpisodeNumber && ep.EpisodeProjectID != episodeID {
			candidates = append(candidates, ep)
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].EpisodeNumber > candidates[j].EpisodeNumber })
	for _, ep := range candidates {
		agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+ep.EpisodeProjectID)
		if err != nil || agg == nil {
			continue
		}
		dirMap := asMapV4(agg.State["direction_lock_ref"])
		if dirMap == nil {
			continue
		}
		dirRef, err := refFromMap(dirMap)
		if err != nil {
			continue
		}
		body, err := s.loadBody(dirRef)
		if err != nil {
			return nil, err
		}
		exitMap := asMapV4(body["episode_exit"])
		if exitMap == nil {
			continue
		}
		raw, _ := json.Marshal(exitMap)
		var exit EpisodeExitState
		if err := json.Unmarshal(raw, &exit); err != nil {
			return nil, err
		}
		return &ContinuityBridge{
			PreviousEpisodeID: ep.EpisodeProjectID, PreviousEpisodeVersion: asStringV4(agg.State["version_id"]),
			CurrentEpisodeID: episodeID, PreviousEndingSummary: exit.EndingSummary, ExitState: exit,
		}, nil
	}
	return nil, nil
}

func (s *ProductionService) loadBody(ref artifacts.Ref) (map[string]any, error) {
	e, err := s.Files.Load(ref)
	if err != nil {
		return nil, err
	}
	var body map[string]any
	if err := json.Unmarshal(e.Body, &body); err != nil {
		return nil, err
	}
	return body, nil
}

// BindReferenceAsset registers an existing fas_* asset as a versioned entity
// reference. Assets are reused, never re-generated wholesale; no media call.
func (s *ProductionService) BindReferenceAsset(episodeID, entityKind, entityID, assetID, assetKind, role, note string) (artifacts.Ref, error) {
	agg, err := s.V4.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return artifacts.Ref{}, fmt.Errorf("episode %s has no production", episodeID)
	}
	if assetID == "" || !strings.HasPrefix(assetID, "fas_") {
		return artifacts.Ref{}, fmt.Errorf("reference asset must be an existing Film fas_* asset")
	}
	switch role {
	case "entity", "look", "location", "style":
	default:
		return artifacts.Ref{}, fmt.Errorf("invalid reference role %q", role)
	}
	refID := agg.ID + "_ref_" + stableID("", entityKind+"/"+entityID+"/"+assetID)
	body := map[string]any{
		"role": role, "asset_id": assetID, "asset_kind": assetKind, "decision": "reuse", "note": note,
		"source_basis": "existing_asset",
	}
	ref, err := s.publishTyped(agg.SeriesID, "production.reference", refID, body, nil, artifacts.Producer{Model: "human_bind"})
	if err != nil {
		return artifacts.Ref{}, err
	}
	bindingID := agg.ID + "_bind_" + stableID("", entityKind+"/"+entityID)
	if _, err := s.publishTyped(agg.SeriesID, "production.binding", bindingID, map[string]any{
		"reference_ref": refMap(ref), "decision": "bound", "note": entityKind + "/" + entityID,
	}, nil, artifacts.Producer{Model: "human_bind"}); err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.upsertAggregate(port.AggAssetBinding, bindingID, agg.SeriesID, episodeID, "bound",
		map[string]any{"binding_ref": refMap(ref), "entity_kind": entityKind, "entity_id": entityID, "asset_id": assetID, "production_id": agg.ID}, ref); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

// ---- small shared helpers (v4-suffixed to avoid engine collisions) ----

func hashTextV4(text string) string {
	sum := sha256.Sum256([]byte(text))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func refMap(ref artifacts.Ref) map[string]any {
	return map[string]any{"kind": ref.Kind, "series_id": ref.SeriesID, "artifact_id": ref.ArtifactID, "version": ref.Version, "hash": ref.Hash}
}

func refMaps(refs []artifacts.Ref) []any {
	out := make([]any, 0, len(refs))
	for _, r := range refs {
		out = append(out, refMap(r))
	}
	return out
}

func refFromMap(m map[string]any) (artifacts.Ref, error) {
	if m == nil {
		return artifacts.Ref{}, fmt.Errorf("artifact reference required")
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return artifacts.Ref{}, err
	}
	var ref artifacts.Ref
	if err := json.Unmarshal(raw, &ref); err != nil {
		return artifacts.Ref{}, err
	}
	if err := ref.Validate(); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

func refKey(m map[string]any) string {
	if m == nil {
		return ""
	}
	raw, _ := json.Marshal(m)
	return string(raw)
}

func cloneState(state map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range state {
		out[k] = v
	}
	return out
}

func asStringV4(v any) string { s, _ := v.(string); return strings.TrimSpace(s) }
func asMapV4(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}
func asMapsV4(v any) []map[string]any {
	arr, _ := v.([]any)
	var out []map[string]any
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
func asStringsV4(v any) []string {
	arr, _ := v.([]any)
	var out []string
	for _, it := range arr {
		if s := asStringV4(it); s != "" {
			out = append(out, s)
		}
	}
	return out
}
func asIntV4(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return 0
	}
}

func continuityIssues(pipe *ScriptPipeline) []ContinuityIssue {
	if pipe.Continuity == nil {
		return nil
	}
	return pipe.Continuity.Issues
}

// engineRoot exposes the immutable engine packet root for tests/audit tooling.
func (s *ProductionService) engineRoot() string { return s.engine.Root }
