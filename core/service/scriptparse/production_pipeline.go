package scriptparse

// Production authority: locked_script → episode story bundle → scene
// direction bundle → one blueprint confirmation, persisted as per-entity
// artifacts/production files with SQLite holding only indexes, workflow state and
// pointers. This file never talks to generation providers; media execution is
// a later phase.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/artifacts"
)

// processInstanceID identifies this process for parse-job ownership. It must be
// shared by every ProductionService in the process: a per-service nanosecond id
// made the job reconciler treat its own live job as orphaned and resume it.
var processInstanceID = fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())

// ProductionService wires the single scriptparse engine to the authorities.
type ProductionService struct {
	Workspace string
	Files     *artifacts.Store
	Runs      *artifacts.RunRecorder
	// Jobs persists the multi-step execution of a blueprint/reparse run.
	Jobs     port.JobStore
	Records  port.ProductionStore
	Episodes port.EpisodeStore
	Series   port.SeriesStore
	LLM      port.LLMProvider
	Calls    port.ModelCallStore
	Assets   port.AssetStore
	// InstanceID identifies the process running local multi-step parse jobs.
	InstanceID string

	engine *FileArtifactStore
}

func NewProductionService(workspace string, records port.ProductionStore, episodes port.EpisodeStore, series port.SeriesStore, llm port.LLMProvider, calls port.ModelCallStore) *ProductionService {
	return &ProductionService{
		Workspace: workspace,
		Files:     artifacts.NewStore(workspace),
		Runs:      artifacts.NewRunRecorder(workspace),
		Records:   records, Episodes: episodes, Series: series, LLM: llm, Calls: calls,
		InstanceID: processInstanceID,
		engine:     NewFileArtifactStore(workspace),
	}
}

// ProductionRunOptions carries only IDs, versions and workflow instructions.
type ProductionRunOptions struct {
	Model             string
	Locale            string
	OnlySceneIDs      []string
	TargetDurationSec float64
	PreferredShotSec  float64
	MaxShotSec        float64
	Instruction       string
	ReviewOnly        bool // fresh risk review of carried shots, no scene LLM calls
	RerunStage        string
	// DirectorProfileID / SceneHints mirror ProcessOpts: a directing preset
	// override and a line-referenced scene split from script normalization.
	DirectorProfileID string
	SceneHints        []SceneHint

	// Reparse rebuilds the production plan from the script. It always clears
	// shots/groups/takes; these flags only control which existing entity
	// libraries are kept as parser candidates.
	Reparse            bool
	PreserveScript     bool
	PreserveCharacters bool
	PreserveScenes     bool
	PreserveProps      bool
	PreservedRoster    *ExistingRoster
	// ScriptText carries the reparse source when the operator edited the script.
	ScriptText string
	// PreviousPipeline enables scene-level diff reuse on a reparse: unchanged
	// scenes keep their content and are not regenerated.
	PreviousPipeline *ScriptPipeline
}

// ArtifactInventoryItem is one immutable artifact pointer row for the
// workbench. The body is never embedded: clients load it by Ref and hash.
type ArtifactInventoryItem struct {
	AggregateKind string          `json:"aggregate_kind"`
	ID            string          `json:"id"`
	Status        string          `json:"status"`
	Title         string          `json:"title,omitempty"`
	SceneID       string          `json:"scene_id,omitempty"`
	ShotID        string          `json:"shot_id,omitempty"`
	Ref           map[string]any  `json:"ref,omitempty"`
	Approvals     []port.Approval `json:"approvals,omitempty"`
	UpdatedAt     string          `json:"updated_at,omitempty"`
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
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil {
		return nil, err
	}
	if agg == nil {
		return nil, fmt.Errorf("episode %s has no production; artifacts appear after the locked script starts production", episodeID)
	}
	out := &ArtifactInventory{
		ProductionID: agg.ID, EpisodeID: episodeID, SeriesID: agg.SeriesID, Status: agg.Status,
		LockedScript: stateMap(agg.State["locked_script_ref"]),
		StoryLockRef: stateMap(agg.State["story_lock_ref"]),
		DirectionRef: stateMap(agg.State["direction_lock_ref"]),
		RegistryRef:  stateMap(agg.State["registry_ref"]),
		ShotRefs:     stateMapSlice(agg.State["shot_refs"]),
		GroupRefs:    stateMapSlice(agg.State["group_refs"]),
	}
	byGroup := map[string]*ArtifactInventoryGroup{}
	order := []string{}
	for _, entry := range artifactInventoryKinds {
		rows, err := s.Records.ListAggregates(entry.Kind, agg.SeriesID, episodeID, 500)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			item := ArtifactInventoryItem{
				AggregateKind: row.Kind, ID: row.ID, Status: row.Status,
				UpdatedAt: row.UpdatedAt,
			}
			item.Ref = findTypedRef(row.State)
			item.Title = inventoryTitle(item.Ref)
			item.SceneID = stateText(row.State["scene_id"])
			item.ShotID = firstNonEmpty(stateText(row.State["engine_shot_id"]), stateText(row.State["shot_id"]))
			if approvals, err := s.Records.ListApprovals(row.Kind, row.ID); err == nil {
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
	if stateText(m["kind"]) == "" || stateText(m["artifact_id"]) == "" {
		return nil
	}
	return m
}

func inventoryTitle(ref map[string]any) string {
	kind := stateText(ref["kind"])
	id := stateText(ref["artifact_id"])
	if kind == "" {
		return id
	}
	return kind + " · " + id
}

func stateMapSlice(value any) []map[string]any {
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
	seriesID, episode, err := s.episodeContext(episodeID)
	if err != nil {
		return nil, err
	}
	lockRef, lockAgg, err := s.verifiedLock(episode)
	if err != nil {
		return nil, err
	}
	productionID := "prod_" + episodeID
	if existing, err := s.Records.GetAggregate(port.AggProductionPipeline, productionID); err != nil {
		return nil, err
	} else if existing != nil {
		existingLock, _ := existing.State["locked_script_ref"].(map[string]any)
		if refKey(existingLock) != refKey(refMap(lockRef)) {
			return nil, fmt.Errorf("episode %s already has production %s bound to a different lock; produced episodes must go through locked_revision", episodeID, productionID)
		}
		return s.snapshot(existing)
	}
	agg, err := s.Records.CreateAggregate(port.ProductionRecord{
		Kind: port.AggProductionPipeline, ID: productionID, SeriesID: seriesID, EpisodeID: episodeID,
		Status: "created",
		State: map[string]any{
			"locked_script_ref": refMap(lockRef), "locked_script_id": lockAgg.ID,
			"script_hash": lockAgg.State["script_hash"], "title": episode.Title,
			"llm_calls": 0,
		},
	})
	if err != nil {
		return nil, err
	}
	if err := s.Records.AppendLineage([]port.LineageEdge{{
		SeriesID: seriesID, FromKind: lockRef.Kind, FromID: lockRef.ArtifactID,
		ToKind: port.AggProductionPipeline, ToID: productionID, Relation: "produces",
	}}); err != nil {
		return nil, err
	}
	if lockAgg.Status == "locked" {
		if _, err := s.Records.UpdateAggregate(port.AggLockedScript, lockAgg.ID, "in_production", nil); err != nil {
			return nil, err
		}
	}
	return s.snapshot(agg)
}

// EditShot applies one validated production edit (never story canon), creates
// a new immutable shot version and re-opens the blueprint for re-confirmation.
func (s *ProductionService) EditShot(episodeID, shotID string, edit ShotProductionEdit) (*ProductionSnapshot, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	if err := EditShotProduction(pipe, shotID, edit); err != nil {
		return nil, err
	}
	if err := persistLocalStage(pipe, s.engine, StageBlueprint, map[string]any{"decision": "production_edit", "shot_id": shotID}); err != nil {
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
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return nil, fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	delete(state, "direction_lock_ref")
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "awaiting_blueprint", state); err != nil {
		return nil, err
	}
	if err := s.markAggregates(agg, port.AggShotArtifact, "needs_revision"); err != nil {
		return nil, err
	}
	return s.GetProduction(episodeID)
}

// LoadEnginePipeline returns the hash-verified engine pipeline for the
// workbench projection sync. It never accepts client content.
func (s *ProductionService) LoadEnginePipeline(episodeID string) (*ScriptPipeline, error) {
	_, pipe, err := s.loadRun(episodeID)
	return pipe, err
}

// GetProduction returns the workflow snapshot for one episode.
func (s *ProductionService) GetProduction(episodeID string) (*ProductionSnapshot, error) {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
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

func (s *ProductionService) episodeContext(episodeID string) (string, *port.EpisodeDetail, error) {
	episode, err := s.Episodes.Get(episodeID)
	if err != nil {
		return "", nil, err
	}
	if episode == nil {
		return "", nil, fmt.Errorf("episode %s not found", episodeID)
	}
	series, _, err := s.Series.FindSeriesByEpisode(episodeID)
	if err != nil {
		return "", nil, err
	}
	if series == nil {
		return "", nil, fmt.Errorf("episode %s is not attached to a series; production requires a season episode", episodeID)
	}
	return series.ID, episode, nil
}

func (s *ProductionService) verifiedLock(episode *port.EpisodeDetail) (artifacts.Ref, *port.ProductionRecord, error) {
	lockMap, _ := episode.State["locked_script_ref"].(map[string]any)
	lockRef, err := refFromMap(lockMap)
	if err != nil {
		return artifacts.Ref{}, nil, fmt.Errorf("episode %s has no locked script; lock a candidate or manual script first", episode.ID)
	}
	// Server-side re-read: the immutable lock file must still match its hash.
	if _, err := s.Files.Load(lockRef); err != nil {
		return artifacts.Ref{}, nil, fmt.Errorf("locked script verification failed: %w", err)
	}
	lockID := lockRef.ArtifactID
	agg, err := s.Records.GetAggregate(port.AggLockedScript, lockID)
	if err != nil || agg == nil {
		return artifacts.Ref{}, nil, fmt.Errorf("locked script aggregate %s not found", lockID)
	}
	return lockRef, agg, nil
}

func (s *ProductionService) loadRun(episodeID string) (*port.ProductionRecord, *ScriptPipeline, error) {
	return s.loadRunWithBindings(episodeID, true)
}

// loadRunForReview loads the authoritative pipeline WITHOUT the human media
// bindings overlay. Review and approval judge story + direction content; the
// overlaid look/prop images, names and voice samples are production decisions
// recorded as separate aggregates, and applying them changed the story review
// hash, which used to leave every bound episode permanently unapprovable.
func (s *ProductionService) loadRunForReview(episodeID string) (*port.ProductionRecord, *ScriptPipeline, error) {
	return s.loadRunWithBindings(episodeID, false)
}

func (s *ProductionService) loadRunWithBindings(episodeID string, withBindings bool) (*port.ProductionRecord, *ScriptPipeline, error) {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil {
		return nil, nil, err
	}
	if agg == nil {
		return nil, nil, fmt.Errorf("episode %s has no production", episodeID)
	}
	scriptID, versionID := stateText(agg.State["script_id"]), stateText(agg.State["version_id"])
	if scriptID == "" || versionID == "" {
		return nil, nil, fmt.Errorf("production %s has no engine pipeline yet; run the story layer first", agg.ID)
	}
	pipe, err := s.engine.LoadLatestPipeline(scriptID, versionID)
	if err != nil {
		// A repair bumps version_id before the candidate snapshot is written. If a
		// run stopped in between, the record points at a version that has no
		// pipeline.json at all. Falling back to the base version restores the last
		// persisted authority instead of leaving the whole episode unreadable; the
		// pointer is repaired so the next load does not repeat the failure.
		base := basePipelineVersionID(versionID)
		if base == versionID {
			return nil, nil, fmt.Errorf("restore authoritative pipeline: %w", err)
		}
		fallback, fbErr := s.engine.LoadLatestPipeline(scriptID, base)
		if fbErr != nil || fallback == nil {
			return nil, nil, fmt.Errorf("restore authoritative pipeline: %w", err)
		}
		log.Printf("production %s: version %s has no loadable snapshot (%v); falling back to base %s and repairing the pointer",
			agg.ID, versionID, err, base)
		state := cloneState(agg.State)
		state["version_id"] = base
		if _, updErr := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "", state); updErr != nil {
			return nil, nil, fmt.Errorf("restore authoritative pipeline: %w (base fallback pointer repair failed: %v)", err, updErr)
		}
		agg.State = state
		pipe, err = fallback, nil
	}
	if withBindings {
		if err := s.applyAssetBindings(agg, pipe); err != nil {
			return nil, nil, err
		}
	}
	return agg, pipe, nil
}

// reconcileAssetBindings retires prop bindings whose entity is gone from the
// current registry and re-syncs display text for the ones still present. It runs
// on the compile write path only; preview stays read-only.
func (s *ProductionService) reconcileAssetBindings(agg *port.ProductionRecord, pipe *ScriptPipeline) {
	if pipe == nil || pipe.EntityRegistry == nil {
		return
	}
	rows, err := s.Records.ListAggregates(port.AggAssetBinding, agg.SeriesID, agg.EpisodeID, 500)
	if err != nil {
		return
	}
	live := map[string]RegistryProp{}
	for _, prop := range pipe.EntityRegistry.Props {
		live[prop.ElementID] = prop
	}
	for _, row := range rows {
		if row.Status != "bound" || stateText(row.State["production_id"]) != agg.ID {
			continue
		}
		if stateText(row.State["entity_kind"]) != "prop" {
			continue
		}
		entityID := stateText(row.State["entity_id"])
		state := cloneState(row.State)
		prop, ok := live[entityID]
		if !ok {
			// Annotate only. A scene that is absent from today's cut may come back
			// on the next reparse, and applyAssetBindings already ignores entities
			// the registry does not contain, so this changes no generation input.
			if stateText(state["stale_reason"]) == "" {
				state["stale_reason"] = "prop is not present in the current entity registry"
				if _, err := s.Records.UpdateAggregate(port.AggAssetBinding, row.ID, "", state); err != nil {
					log.Printf("mark stale prop binding %s: %v", row.ID, err)
				}
			}
			continue
		}
		delete(state, "stale_reason")
		if stateText(state["name"]) == prop.Name && stateText(state["description"]) == prop.Description {
			continue
		}
		state["name"], state["description"] = prop.Name, prop.Description
		if _, err := s.Records.UpdateAggregate(port.AggAssetBinding, row.ID, "", state); err != nil {
			log.Printf("re-sync prop binding %s: %v", row.ID, err)
		}
	}
}

// applyAssetBindings overlays the human-bound look/location master assets onto
// the loaded registry projection. Bindings are production decisions stored as
// versioned aggregates — never story canon — so they are applied in memory and
// do not change the story lock hash. The media compiler and shot projections
// then resolve typed group references from the same authoritative bindings.
func (s *ProductionService) applyAssetBindings(agg *port.ProductionRecord, pipe *ScriptPipeline) error {
	if pipe.EntityRegistry == nil {
		return nil
	}
	rows, err := s.Records.ListAggregates(port.AggAssetBinding, agg.SeriesID, agg.EpisodeID, 500)
	if err != nil {
		return err
	}
	// Binding order decides overrides: legacy image-only bindings (no look_id)
	// apply first so an explicit per-look input — including a text-only one that
	// clears the image — always wins.
	sort.SliceStable(rows, func(i, j int) bool {
		return stateText(rows[i].State["look_id"]) != "" && stateText(rows[j].State["look_id"]) == ""
	})
	for _, row := range rows {
		if row.Status != "bound" || stateText(row.State["production_id"]) != agg.ID {
			continue
		}
		entityKind := stateText(row.State["entity_kind"])
		entityID := stateText(row.State["entity_id"])
		assetID := stateText(row.State["asset_id"])
		name, description := stateText(row.State["name"]), stateText(row.State["description"])
		lookID := stateText(row.State["look_id"])
		if entityID == "" {
			continue
		}
		// Legacy character/location bindings without a look scope cannot be
		// applied safely to a specific look; ignore them instead of binding the
		// same image to every look of the entity.
		if (entityKind == "character" || entityKind == "location") && lookID == "" {
			continue
		}
		switch {
		case entityKind == "prop":
			for i := range pipe.EntityRegistry.Props {
				prop := &pipe.EntityRegistry.Props[i]
				if prop.ElementID != entityID {
					continue
				}
				// Empty means explicitly text-only, not a missing required asset.
				prop.ReferenceAssetID = assetID
				// The registry owns identity text. A binding contributes the
				// reference image, not a rename/description from an older cut.
				if prop.Name == "" {
					prop.Name = name
				}
				if prop.Description == "" {
					prop.Description = description
				}
			}
		case entityKind == "location" && lookID != "":
			// Look-scoped input: the description and the optional image describe
			// exactly this environment variant, so other looks stay untouched.
			for i := range pipe.EntityRegistry.Locations {
				loc := &pipe.EntityRegistry.Locations[i]
				if loc.LocationID != entityID {
					continue
				}
				for j := range loc.Looks {
					look := &loc.Looks[j]
					if look.LookID != lookID && look.ExistingLookID != lookID {
						continue
					}
					look.ReferenceAssetID = assetID
					if description != "" {
						look.Body = description
					}
					if name != "" {
						loc.Name = name
					}
				}
			}
		case assetID == "":
			// Explicit text-only look: clear the selected look's reference.
			if lookID == "" {
				continue
			}
			for i := range pipe.EntityRegistry.Characters {
				c := &pipe.EntityRegistry.Characters[i]
				if c.CharacterID != entityID {
					continue
				}
				for j := range c.Looks {
					if c.Looks[j].LookID == lookID || c.Looks[j].ExistingLookID == lookID {
						c.Looks[j].ReferenceAssetID = ""
					}
				}
			}
			for i := range pipe.EntityRegistry.Locations {
				loc := &pipe.EntityRegistry.Locations[i]
				if loc.LocationID != entityID {
					continue
				}
				for j := range loc.Looks {
					if loc.Looks[j].LookID == lookID || loc.Looks[j].ExistingLookID == lookID {
						loc.Looks[j].ReferenceAssetID = ""
					}
				}
			}
		default:
			for i := range pipe.EntityRegistry.Locations {
				loc := &pipe.EntityRegistry.Locations[i]
				for j := range loc.Looks {
					if bindingTargetsLook(entityKind, entityID, loc.LocationID, loc.Looks[j].LookID) {
						loc.Looks[j].ReferenceAssetID = assetID
					}
				}
			}
			for i := range pipe.EntityRegistry.Characters {
				c := &pipe.EntityRegistry.Characters[i]
				for j := range c.Looks {
					if bindingTargetsLook(entityKind, entityID, c.CharacterID, c.Looks[j].LookID) {
						c.Looks[j].ReferenceAssetID = assetID
					}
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

func (s *ProductionService) prepareRun(episodeID string, opts ProductionRunOptions) (*port.ProductionRecord, *ScriptPipeline, error) {
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		if _, err := s.StartProduction(episodeID); err != nil {
			return nil, nil, err
		}
		agg, err = s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
		if err != nil || agg == nil {
			return nil, nil, fmt.Errorf("production creation failed")
		}
	}
	if stateText(agg.State["script_id"]) != "" {
		loadedAgg, pipe, loadErr := s.loadRun(episodeID)
		if loadErr == nil {
			return loadedAgg, pipe, nil
		}
		// A pointer without a snapshot means the engine pipeline was never
		// initialized (adopt-before-first-run); fall through to the locked
		// script path instead of failing on a stale pointer.
		// A legacy-schema snapshot is as unusable as a missing one: regenerate it
		// from the locked script instead of blocking the parse that would fix it.
		if !errors.Is(loadErr, os.ErrNotExist) && !errors.Is(loadErr, ErrPipelineSchemaUnsupported) {
			return nil, nil, loadErr
		}
	}
	// Fresh pipeline: re-read the exact locked script markdown by hash.
	_, episode, err := s.episodeContext(episodeID)
	if err != nil {
		return nil, nil, err
	}
	lockRef, lockAgg, err := s.verifiedLock(episode)
	if err != nil {
		return nil, nil, err
	}
	scriptMD, err := s.Files.ReadSeriesFile(fmt.Sprintf("series/%s/episodes/%s/scripts/%s/script.md",
		agg.SeriesID, episodeID, lockRef.ArtifactID))
	if err != nil {
		return nil, nil, fmt.Errorf("episode script copy missing: %w", err)
	}
	if got := sha256Text(string(scriptMD)); got != stateText(lockAgg.State["script_hash"]) {
		return nil, nil, fmt.Errorf("episode script hash mismatch: the locked script was tampered")
	}
	pipe, err := Preprocess(string(scriptMD), episode.Title)
	if err != nil {
		return nil, nil, err
	}
	pipe.Locale = NormalizeLocale(opts.Locale)
	pipe.TargetDurationSec = opts.TargetDurationSec
	if len(opts.SceneHints) > 0 {
		hints, err := validateSceneHints(pipe, opts.SceneHints)
		if err != nil {
			return nil, nil, fmt.Errorf("scene hints rejected: %w", err)
		}
		if err := applySceneHints(pipe, hints); err != nil {
			return nil, nil, err
		}
	}
	if err := persistNewSource(pipe, s.engine); err != nil {
		return nil, nil, err
	}
	state := cloneState(agg.State)
	state["script_id"], state["version_id"] = pipe.ScriptID, pipe.VersionID
	fresh, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "", state)
	if err != nil {
		return nil, nil, err
	}
	return fresh, pipe, nil
}

var repairVersionSuffix = regexp.MustCompile(`_r[0-9]+$`)

// basePipelineVersionID strips the repair bump suffix (ver__x_r<nanos>) so a
// missing bumped snapshot can fall back to the version it was derived from.
func basePipelineVersionID(versionID string) string {
	return repairVersionSuffix.ReplaceAllString(strings.TrimSpace(versionID), "")
}

// productionRunLocks makes a second blueprint run for the same episode fail
// fast instead of racing version ids, group records and approval hashes.
var productionRunLocks sync.Map

// ensurePipelineSnapshot guarantees the version a production record is about to
// point at actually has a loadable pipeline.json. Auto-repair bumps version_id
// and the open-blocker path returns before any stage packet is written, which
// used to leave every production endpoint failing on a missing directory.
func (s *ProductionService) ensurePipelineSnapshot(pipe *ScriptPipeline) error {
	if s == nil || s.engine == nil || pipe == nil || pipe.ScriptID == "" || pipe.VersionID == "" {
		return nil
	}
	if persisted, err := s.engine.LoadLatestPipeline(pipe.ScriptID, pipe.VersionID); err == nil && persisted != nil {
		return nil
	}
	return persistLocalStage(pipe, s.engine, StageBlueprint, map[string]any{
		"decision": "snapshot_pointer_sync",
	})
}

// persistAfterRun stores the authoritative engine snapshot pointer + workflow
// summary. Content bodies stay in artifacts; state carries only pointers.
func (s *ProductionService) persistAfterRun(agg *port.ProductionRecord, pipe *ScriptPipeline, runErr error) error {
	if err := s.ensurePipelineSnapshot(pipe); err != nil {
		return fmt.Errorf("persist pipeline snapshot before pointer update: %w", err)
	}
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return fmt.Errorf("production aggregate lost")
	}
	status := fresh.Status
	switch {
	case runErr != nil:
		status = "failed"
	case pipe.Workflow.ShotsApproved:
		status = "blueprint_approved"
	case pipe.Workflow.AwaitingReview == "blueprint":
		status = "awaiting_blueprint"
	}
	state := cloneState(fresh.State)
	state["script_id"], state["version_id"] = pipe.ScriptID, pipe.VersionID
	state["workflow"] = pipe.Workflow
	state["story_lock_hash"] = pipe.StoryLockHash
	state["llm_calls"] = stateInt(state["llm_calls"]) + pipe.LLMCalls
	if runErr != nil {
		state["error"] = runErr.Error()
	} else {
		delete(state, "error")
	}
	_, err = s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, status, state)
	return err
}

func (s *ProductionService) snapshot(agg *port.ProductionRecord) (*ProductionSnapshot, error) {
	state := cloneState(agg.State)
	workflow, _ := state["workflow"].(map[string]any)
	delete(state, "workflow")
	status := agg.Status
	// Status and workflow are written by different paths. An approved workflow
	// can never mean "awaiting blueprint confirmation"; never show that pair.
	if status == "awaiting_blueprint" && workflow["shots_approved"] == true {
		status = "blueprint_approved"
	}
	return &ProductionSnapshot{
		ProductionID: agg.ID, EpisodeID: agg.EpisodeID, SeriesID: agg.SeriesID,
		Status:       status,
		LockedScript: stateMap(agg.State["locked_script_ref"]),
		StoryLockRef: stateMap(agg.State["story_lock_ref"]),
		DirectionRef: stateMap(agg.State["direction_lock_ref"]),
		StoryHash:    stateText(agg.State["story_lock_hash"]),
		Workflow:     workflow, State: state,
		LLMCalls: stateInt(agg.State["llm_calls"]),
	}, nil
}

// publishArtifact overwrites the current artifact file.
func (s *ProductionService) publishArtifact(seriesID string, e *artifacts.Envelope) (artifacts.Ref, error) {
	return s.Files.Write(seriesID, e)
}

func (s *ProductionService) publishTyped(seriesID, kind, artifactID string, body any, parents []artifacts.Ref, producer artifacts.Producer) (artifacts.Ref, error) {
	e, err := artifacts.NewEnvelope(kind, artifactID, body, parents, nil, producer)
	if err != nil {
		return artifacts.Ref{}, err
	}
	// Identical bodies are already the current file; skip the rewrite.
	if cur, err := s.Files.Current(seriesID, kind, artifactID); err == nil {
		if prev, err := s.Files.Load(cur); err == nil {
			newHash, bodyErr := artifacts.BodyHash(body)
			prevHash, prevErr := artifacts.BodyHash(prev.Body)
			if bodyErr == nil && prevErr == nil && newHash == prevHash {
				return cur, nil
			}
		}
	}
	return s.publishArtifact(seriesID, e)
}

// upsertAggregate creates or updates one pointer-only aggregate row.
func (s *ProductionService) upsertAggregate(kind, id, seriesID, episodeID, status string, state map[string]any, ref artifacts.Ref) error {
	existing, err := s.Records.GetAggregate(kind, id)
	if err != nil {
		return err
	}
	if existing == nil {
		_, err := s.Records.CreateAggregate(port.ProductionRecord{
			Kind: kind, ID: id, SeriesID: seriesID, EpisodeID: episodeID, Status: status, State: state,
		})
		return err
	}
	if existing.Status == status && reflect.DeepEqual(existing.State, state) {
		return nil
	}
	next := status
	if next == "" {
		next = existing.Status
	}
	if !port.ValidRecordStatus(kind, next) {
		return fmt.Errorf("%s %s has invalid status %q", kind, id, next)
	}
	_, err = s.Records.UpdateAggregate(kind, id, next, state)
	return err
}

func (s *ProductionService) lineage(seriesID string, from artifacts.Ref, to artifacts.Ref, relation string) error {
	return s.Records.AppendLineage([]port.LineageEdge{{
		SeriesID: seriesID, FromKind: from.Kind, FromID: from.ArtifactID,
		ToKind: to.Kind, ToID: to.ArtifactID, Relation: relation,
	}})
}

// publishStoryLayer writes the story layer as independent per-entity files:
// registry entities (character/look/location/location-look/prop), story global,
// per-scene breakdowns/beats/continuity, and the review packet.
func (s *ProductionService) publishStoryLayer(agg *port.ProductionRecord, pipe *ScriptPipeline, model string) error {
	seriesID, episodeID := agg.SeriesID, agg.EpisodeID
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return fmt.Errorf("production aggregate lost")
	}
	lockRef, err := refFromMap(stateMap(fresh.State["locked_script_ref"]))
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
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "", state); err != nil {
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
func (s *ProductionService) publishRegistry(agg *port.ProductionRecord, pipe *ScriptPipeline, lockRef artifacts.Ref, producer artifacts.Producer) (artifacts.Ref, []artifacts.Ref, []artifacts.Ref, []artifacts.Ref, error) {
	seriesID := agg.SeriesID
	charRefs, locRefs, propRefs := []artifacts.Ref{}, []artifacts.Ref{}, []artifacts.Ref{}
	reuse := []map[string]any{}
	if pipe.EntityRegistry != nil {
		for _, c := range pipe.EntityRegistry.Characters {
			charRef, _, err := s.publishCharacter(agg, c, lockRef, producer)
			if err != nil {
				return artifacts.Ref{}, nil, nil, nil, err
			}
			charRefs = append(charRefs, charRef)
			if c.Decision == DecisionReuse && c.ExistingCharacterID != "" {
				reuse = append(reuse, map[string]any{"entity": "character", "id": c.CharacterID, "existing_id": c.ExistingCharacterID})
			}
		}
		for _, loc := range pipe.EntityRegistry.Locations {
			locRef, _, err := s.publishLocation(agg, loc, lockRef, producer)
			if err != nil {
				return artifacts.Ref{}, nil, nil, nil, err
			}
			locRefs = append(locRefs, locRef)
			if loc.Decision == DecisionReuse && loc.ExistingLocationID != "" {
				reuse = append(reuse, map[string]any{"entity": "location", "id": loc.LocationID, "existing_id": loc.ExistingLocationID})
			}
		}
		for _, p := range pipe.EntityRegistry.Props {
			scope := firstNonEmpty(p.Scope, ScopeEpisode)
			if existing := s.existingEntityScope(seriesID, "production.prop", p.ElementID); existing == ScopeSeries && scope != ScopeSeries {
				scope = ScopeSeries
			}
			propRef := artifacts.Ref{Kind: "production.prop", SeriesID: seriesID, ArtifactID: p.ElementID}
			if p.Decision == DecisionReuse && p.ExistingElementID != "" {
				propRef.ArtifactID = p.ExistingElementID
				if _, err := s.Files.Load(propRef); err != nil {
					return artifacts.Ref{}, nil, nil, nil, fmt.Errorf("reused prop %s missing: %w", propRef.ArtifactID, err)
				}
			} else {
				owner := ""
				if scope == ScopeEpisode {
					owner = agg.EpisodeID
				}
				ref, err := s.publishTyped(seriesID, "production.prop", p.ElementID, map[string]any{
					"name": p.Name, "description": p.Description, "category": firstNonEmpty(p.Category, "prop"),
					"source_basis": firstNonEmpty(p.Basis, "explicit"), "scene_ids": jsonStrings(p.SceneIDs),
					"reference_asset_id": p.ReferenceAssetID, "holder_character_id": p.HolderCharacterID,
					"scope": scope, "owner_episode_id": owner,
				}, []artifacts.Ref{lockRef}, producer)
				if err != nil {
					return artifacts.Ref{}, nil, nil, nil, err
				}
				propRef = ref
			}
			propRefs = append(propRefs, propRef)
			if p.Decision == DecisionReuse && p.ExistingElementID != "" {
				reuse = append(reuse, map[string]any{"entity": "prop", "id": p.ElementID, "existing_id": p.ExistingElementID})
			}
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

func (s *ProductionService) publishCharacter(agg *port.ProductionRecord, c RegistryCharacter, lockRef artifacts.Ref, producer artifacts.Producer) (artifacts.Ref, []artifacts.Ref, error) {
	seriesID := agg.SeriesID
	if c.Decision == DecisionReuse && c.ExistingCharacterID != "" {
		ref := artifacts.Ref{Kind: "production.character", SeriesID: seriesID, ArtifactID: c.ExistingCharacterID}
		env, err := s.Files.Load(ref)
		if err != nil {
			return artifacts.Ref{}, nil, fmt.Errorf("reused character %s missing: %w", ref.ArtifactID, err)
		}
		var body map[string]any
		_ = json.Unmarshal(env.Body, &body)
		lookRefs := []artifacts.Ref{}
		for _, lm := range stateMaps(body["look_refs"]) {
			if lr, err := refFromMap(lm); err == nil {
				lookRefs = append(lookRefs, lr)
			}
		}
		for _, lk := range c.Looks {
			if lk.Decision == DecisionReuse && lk.ExistingLookID != "" {
				continue
			}
			// A reused series character is read-only inside an episode. Any new
			// look from this episode is episode-scoped; promoting it is explicit.
			lookRef, err := s.publishCharacterLook(agg, c, lk, ref, lockRef, producer, ScopeEpisode)
			if err != nil {
				return artifacts.Ref{}, nil, err
			}
			lookRefs = append(lookRefs, lookRef)
		}
		return ref, lookRefs, nil
	}
	scope := firstNonEmpty(c.Scope, ScopeEpisode)
	// A parser write must never demote an existing series-library entity. Scope
	// changes are a human decision; a name-derived id collision with a shared
	// character used to overwrite the library file and quietly make it
	// episode-local, which is how the main cast vanished from the series view.
	if existing := s.existingEntityScope(agg.SeriesID, "production.character", c.CharacterID); existing == ScopeSeries && scope != ScopeSeries {
		scope = ScopeSeries
	}
	owner := ""
	if scope == ScopeEpisode {
		owner = agg.EpisodeID
	}
	charBody := map[string]any{
		"scope": scope, "owner_episode_id": owner,
		"name": c.Name, "aliases": c.Aliases, "role": c.Role,
		"age_range": c.AgeRange, "gender_presentation": c.GenderPresentation,
		"identity_baseline": c.IdentityBaseline, "visual_identity": c.VisualIdentity,
		"voice_preset_id":   c.VoicePresetID,
		"voice_description": c.VoiceDescription,
		"performance_notes": c.PerformanceNotes, "look_refs": []any{},
		"source_basis": firstNonEmpty(c.Basis, "explicit"), "decision": firstNonEmpty(c.Decision, DecisionCreate),
	}
	// A reparse must not erase the user-generated identity sheet pack.
	if existing, err := s.Files.Load(artifacts.Ref{Kind: "production.character", SeriesID: seriesID, ArtifactID: c.CharacterID}); err == nil {
		var old map[string]any
		if json.Unmarshal(existing.Body, &old) == nil {
			if sheet, ok := old["identity_sheet"]; ok {
				charBody["identity_sheet"] = sheet
			}
			for _, key := range []string{"voice_preset_id", "voice_description", "voice_id", "voice_model_ref", "voice_vendor_id", "voice_timbre", "voice_label", "voice_sample_asset_id", "voice_sample_text", "voice_sample_duration_sec", "voice_ref"} {
				if value, ok := old[key]; ok {
					charBody[key] = value
				}
			}
		}
	}
	charRef, err := s.publishTyped(seriesID, "production.character", c.CharacterID, charBody, []artifacts.Ref{lockRef}, producer)
	if err != nil {
		return artifacts.Ref{}, nil, err
	}
	lookRefs := []artifacts.Ref{}
	charLookRefs := []artifacts.Ref{}
	for _, lk := range c.Looks {
		lookScope := firstNonEmpty(lk.Scope, scope)
		lookRef, err := s.publishCharacterLook(agg, c, lk, charRef, lockRef, producer, lookScope)
		if err != nil {
			return artifacts.Ref{}, nil, err
		}
		lookRefs = append(lookRefs, lookRef)
		if scope == ScopeEpisode || lookScope == scope {
			charLookRefs = append(charLookRefs, lookRef)
		}
	}
	if len(charLookRefs) > 0 {
		charBody["look_refs"] = refMaps(charLookRefs)
		charBody["default_look_ref"] = refMap(charLookRefs[0])
		charRef, err = s.publishTyped(seriesID, "production.character", c.CharacterID, charBody, []artifacts.Ref{lockRef}, producer)
		if err != nil {
			return artifacts.Ref{}, nil, err
		}
	}
	return charRef, lookRefs, nil
}

func (s *ProductionService) publishCharacterLook(agg *port.ProductionRecord, c RegistryCharacter, lk RegistryLook, charRef artifacts.Ref, lockRef artifacts.Ref, producer artifacts.Producer, scope string) (artifacts.Ref, error) {
	owner := ""
	if scope == ScopeEpisode {
		owner = agg.EpisodeID
	}
	return s.publishTyped(agg.SeriesID, "production.character_look", lk.LookID, map[string]any{
		"character_ref": refMap(charRef), "label": firstNonEmpty(lk.Label, c.Name),
		"hair": lk.Hair, "wardrobe": lk.Wardrobe, "accessories": lk.Accessories,
		"visual_prompt": composeCharacterLookBody(lk), "source_basis": firstNonEmpty(c.Basis, "explicit"),
		"scope": scope, "owner_episode_id": owner,
	}, []artifacts.Ref{lockRef}, producer)
}

func (s *ProductionService) publishLocation(agg *port.ProductionRecord, loc RegistryLocation, lockRef artifacts.Ref, producer artifacts.Producer) (artifacts.Ref, []artifacts.Ref, error) {
	seriesID := agg.SeriesID
	if loc.Decision == DecisionReuse && loc.ExistingLocationID != "" {
		ref := artifacts.Ref{Kind: "production.location", SeriesID: seriesID, ArtifactID: loc.ExistingLocationID}
		env, err := s.Files.Load(ref)
		if err != nil {
			return artifacts.Ref{}, nil, fmt.Errorf("reused location %s missing: %w", ref.ArtifactID, err)
		}
		var body map[string]any
		_ = json.Unmarshal(env.Body, &body)
		lookRefs := []artifacts.Ref{}
		for _, lm := range stateMaps(body["look_refs"]) {
			if lr, err := refFromMap(lm); err == nil {
				lookRefs = append(lookRefs, lr)
			}
		}
		for _, lk := range loc.Looks {
			if lk.Decision == DecisionReuse && lk.ExistingLookID != "" {
				continue
			}
			lookRef, err := s.publishLocationLook(agg, loc, lk, ref, lockRef, producer, ScopeEpisode)
			if err != nil {
				return artifacts.Ref{}, nil, err
			}
			lookRefs = append(lookRefs, lookRef)
		}
		return ref, lookRefs, nil
	}
	scope := firstNonEmpty(loc.Scope, ScopeEpisode)
	if existing := s.existingEntityScope(agg.SeriesID, "production.location", loc.LocationID); existing == ScopeSeries && scope != ScopeSeries {
		scope = ScopeSeries
	}
	owner := ""
	if scope == ScopeEpisode {
		owner = agg.EpisodeID
	}
	locBody := map[string]any{
		"name": loc.Name, "scope": scope, "owner_episode_id": owner,
		"look_refs": []any{}, "source_basis": "explicit",
	}
	locRef, err := s.publishTyped(seriesID, "production.location", loc.LocationID, locBody, []artifacts.Ref{lockRef}, producer)
	if err != nil {
		return artifacts.Ref{}, nil, err
	}
	lookRefs := []artifacts.Ref{}
	locLookRefs := []artifacts.Ref{}
	for _, lk := range loc.Looks {
		lookScope := firstNonEmpty(lk.Scope, scope)
		lookRef, err := s.publishLocationLook(agg, loc, lk, locRef, lockRef, producer, lookScope)
		if err != nil {
			return artifacts.Ref{}, nil, err
		}
		lookRefs = append(lookRefs, lookRef)
		if scope == ScopeEpisode || lookScope == scope {
			locLookRefs = append(locLookRefs, lookRef)
		}
	}
	if len(locLookRefs) > 0 {
		locBody["look_refs"] = refMaps(locLookRefs)
		locBody["default_look_ref"] = refMap(locLookRefs[0])
		locRef, err = s.publishTyped(seriesID, "production.location", loc.LocationID, locBody, []artifacts.Ref{lockRef}, producer)
		if err != nil {
			return artifacts.Ref{}, nil, err
		}
	}
	return locRef, lookRefs, nil
}

func (s *ProductionService) publishLocationLook(agg *port.ProductionRecord, loc RegistryLocation, lk RegistryLook, locRef artifacts.Ref, lockRef artifacts.Ref, producer artifacts.Producer, scope string) (artifacts.Ref, error) {
	owner := ""
	if scope == ScopeEpisode {
		owner = agg.EpisodeID
	}
	body := map[string]any{
		"location_ref": refMap(locRef), "label": firstNonEmpty(lk.Label, loc.Name),
		"body":  firstNonEmpty(lk.Body, loc.Body),
		"scope": scope, "owner_episode_id": owner,
	}
	if lk.Atmosphere != "" {
		body["atmosphere"] = lk.Atmosphere
	}
	if lk.BaseLighting != "" {
		body["base_lighting"] = lk.BaseLighting
	}
	if len(lk.FixedProps) > 0 {
		body["fixed_prop_refs"] = jsonStrings(lk.FixedProps)
	}
	if len(lk.SpatialAnchors) > 0 {
		body["spatial_anchors"] = jsonStrings(lk.SpatialAnchors)
	}
	return s.publishTyped(agg.SeriesID, "production.location_look", lk.LookID, body, []artifacts.Ref{lockRef}, producer)
}

// publishStoryBaseline records an independently reviewed story snapshot for
// direction generation. It deliberately creates no approval row: only the
// later ProductionBlueprint decision can approve the story and direction.
func (s *ProductionService) publishStoryBaseline(agg *port.ProductionRecord, pipe *ScriptPipeline) (artifacts.Ref, error) {
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return artifacts.Ref{}, fmt.Errorf("production aggregate lost")
	}
	scriptRef, err := refFromMap(stateMap(fresh.State["locked_script_ref"]))
	if err != nil {
		return artifacts.Ref{}, err
	}
	globalRef, err := refFromMap(stateMap(fresh.State["story_global_ref"]))
	if err != nil {
		return artifacts.Ref{}, fmt.Errorf("reviewed story artifacts missing")
	}
	registryRef, err := refFromMap(stateMap(fresh.State["registry_ref"]))
	if err != nil {
		return artifacts.Ref{}, err
	}
	if pipe.StoryLockHash == "" || pipe.StoryReview == nil || !pipe.StoryReview.Reviewed {
		return artifacts.Ref{}, fmt.Errorf("independently reviewed story required")
	}
	ref, err := s.publishTyped(fresh.SeriesID, "production.story_baseline", fresh.ID+"_story_lock", map[string]any{
		"locked_script_ref": refMap(scriptRef), "story_lock_hash": pipe.StoryLockHash,
		"story_global_ref": refMap(globalRef), "registry_ref": refMap(registryRef),
		"review_path": stateText(fresh.State["story_review_path"]),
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
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, fresh.ID, "", state); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

func (s *ProductionService) publishStoryLock(agg *port.ProductionRecord, pipe *ScriptPipeline, approvedBy, note, decision string) (artifacts.Ref, error) {
	seriesID := agg.SeriesID
	lockRef, err := refFromMap(stateMap(agg.State["locked_script_ref"]))
	if err != nil {
		return artifacts.Ref{}, err
	}
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return artifacts.Ref{}, fmt.Errorf("production aggregate lost")
	}
	globalRef, err := refFromMap(stateMap(fresh.State["story_global_ref"]))
	if err != nil {
		return artifacts.Ref{}, fmt.Errorf("story layer artifacts missing; run the story layer first")
	}
	registryRef, err := refFromMap(stateMap(fresh.State["registry_ref"]))
	if err != nil {
		return artifacts.Ref{}, err
	}
	approval, err := s.Records.AppendApproval(port.Approval{
		Kind: port.ApprovalStoryLock, SeriesID: seriesID, EpisodeID: agg.EpisodeID,
		AggregateKind: port.AggProductionPipeline, AggregateID: agg.ID,
		Decision: decision, ApprovedBy: firstNonEmpty(approvedBy, "user"), Note: note,
	})
	if err != nil {
		return artifacts.Ref{}, err
	}
	storyHash := pipe.StoryLockHash
	if storyHash == "" {
		storyHash = sha256Text(pipe.SourceHash)
	}
	lockID := agg.ID + "_story_lock"
	ref, err := s.publishTyped(seriesID, "production.story_lock", lockID, map[string]any{
		"locked_script_ref": refMap(lockRef), "story_lock_hash": storyHash,
		"story_global_ref": refMap(globalRef), "registry_ref": refMap(registryRef),
		"review_path": stateText(fresh.State["story_review_path"]), "approval_ref": approval.ID,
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
func (s *ProductionService) publishDirectionLayer(agg *port.ProductionRecord, pipe *ScriptPipeline, model string) error {
	lockRef, err := s.publishStoryBaseline(agg, pipe)
	if err != nil {
		return err
	}
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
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
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "", state); err != nil {
		return err
	}
	return s.Runs.FinishRun(seriesID, run.RunID, map[string]any{"shot_refs": refMaps(shotRefs)}, nil)
}

func (s *ProductionService) publishShot(agg *port.ProductionRecord, pipe *ScriptPipeline, sh ShotListItem, lockRef artifacts.Ref, producer artifacts.Producer) (artifacts.Ref, error) {
	seriesID := agg.SeriesID
	// Audio plan is its own file; the shot references it.
	audioID := agg.ID + "_audio_" + sh.ShotID
	audio := sh.AudioPlan
	if audio == nil {
		audio = &AudioPlan{Mode: "silent"}
	}
	audioRef, err := s.publishTyped(seriesID, "production.audio_plan", audioID, map[string]any{
		"shot_ref": sh.ShotID, "mode": audio.Mode, "dialogue": audio.Dialogue, "ambience": audio.Ambience,
		"ambience_asset_ref": audio.AmbienceAssetRef, "music_note": audio.MusicNote,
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

func (s *ProductionService) publishDirectionLock(agg *port.ProductionRecord, pipe *ScriptPipeline, approvedBy, note string) (artifacts.Ref, error) {
	seriesID := agg.SeriesID
	lockRef, err := s.storyLockRef(agg)
	if err != nil {
		return artifacts.Ref{}, err
	}
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return artifacts.Ref{}, fmt.Errorf("production aggregate lost")
	}
	shotRefs := []artifacts.Ref{}
	for _, rm := range stateMaps(fresh.State["shot_refs"]) {
		r, err := refFromMap(rm)
		if err != nil {
			return artifacts.Ref{}, err
		}
		shotRefs = append(shotRefs, r)
	}
	if len(shotRefs) == 0 {
		return artifacts.Ref{}, fmt.Errorf("direction layer shots missing; run the direction layer first")
	}
	approval, err := s.Records.AppendApproval(port.Approval{
		Kind: port.ApprovalDirectionLock, SeriesID: seriesID, EpisodeID: agg.EpisodeID,
		AggregateKind: port.AggProductionPipeline, AggregateID: agg.ID,
		Decision: "approved", ApprovedBy: firstNonEmpty(approvedBy, "user"), Note: note,
	})
	if err != nil {
		return artifacts.Ref{}, err
	}
	lockID := agg.ID + "_direction_lock"
	ref, err := s.publishTyped(seriesID, "production.direction_lock", lockID, map[string]any{
		"story_lock_ref": refMap(lockRef), "shot_refs": refMaps(shotRefs),
		"review_path": stateText(fresh.State["direction_review_path"]), "episode_exit": pipe.EpisodeExit,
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

func (s *ProductionService) storyLockRef(agg *port.ProductionRecord) (artifacts.Ref, error) {
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return artifacts.Ref{}, fmt.Errorf("production aggregate lost")
	}
	ref, err := refFromMap(stateMap(fresh.State["story_lock_ref"]))
	if err != nil {
		return artifacts.Ref{}, fmt.Errorf("reviewed story lock required")
	}
	if _, err := s.Files.Load(ref); err != nil {
		return artifacts.Ref{}, fmt.Errorf("story lock verification failed: %w", err)
	}
	return ref, nil
}

func (s *ProductionService) markStoryAggregates(agg *port.ProductionRecord, status string) error {
	for _, kind := range []string{port.AggStoryArtifact, port.AggSceneArtifact} {
		if err := s.markAggregates(agg, kind, status); err != nil {
			return err
		}
	}
	return nil
}

func (s *ProductionService) markAggregates(agg *port.ProductionRecord, kind, status string) error {
	rows, err := s.Records.ListAggregates(kind, agg.SeriesID, agg.EpisodeID, 500)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if stateText(row.State["production_id"]) != agg.ID || row.Status == status {
			continue
		}
		if _, err := s.Records.UpdateAggregate(kind, row.ID, status, nil); err != nil {
			return err
		}
	}
	return nil
}

// seriesRoster episodes existing series entities (files) into the text-only
// catalog the story stage uses for reuse decisions.
func (s *ProductionService) seriesRoster(seriesID, excludeEpisodeID string) (*ExistingRoster, error) {
	_ = excludeEpisodeID
	roster := &ExistingRoster{}
	base := filepath.Join(s.Files.Root, "series", seriesID, "entities")
	loadEntity := func(path string) (map[string]any, string, bool) {
		env, err := os.ReadFile(path)
		if err != nil {
			return nil, "", false
		}
		var envelope struct {
			ArtifactID string          `json:"artifact_id"`
			Body       json.RawMessage `json:"body"`
		}
		if json.Unmarshal(env, &envelope) != nil || envelope.ArtifactID == "" {
			return nil, "", false
		}
		var body map[string]any
		if json.Unmarshal(envelope.Body, &body) != nil {
			return nil, "", false
		}
		return body, envelope.ArtifactID, true
	}
	charPaths, _ := filepath.Glob(filepath.Join(base, "characters", "*.json"))
	for _, path := range charPaths {
		body, id, ok := loadEntity(path)
		if !ok || firstNonEmpty(stateText(body["scope"]), ScopeEpisode) != ScopeSeries {
			continue
		}
		ec := ExistingCharacter{ID: id, Scope: ScopeSeries, Name: stateText(body["name"]), Aliases: stateStrings(body["aliases"]),
			VisualIdentity: stateText(body["visual_identity"]), IdentityBaseline: stateText(body["identity_baseline"])}
		for _, lm := range stateMaps(body["look_refs"]) {
			lr, err := refFromMap(lm)
			if err != nil {
				continue
			}
			lookBody, err := s.loadBody(lr)
			if err != nil || firstNonEmpty(stateText(lookBody["scope"]), ScopeSeries) != ScopeSeries {
				continue
			}
			look := ExistingLook{ID: lr.ArtifactID, Scope: ScopeSeries, Label: stateText(lookBody["label"])}
			if raw, err := json.Marshal(lookBody); err == nil {
				look.Body = string(raw)
			}
			ec.Looks = append(ec.Looks, look)
		}
		roster.Characters = append(roster.Characters, ec)
	}
	locPaths, _ := filepath.Glob(filepath.Join(base, "locations", "*.json"))
	for _, path := range locPaths {
		body, id, ok := loadEntity(path)
		if !ok || firstNonEmpty(stateText(body["scope"]), ScopeEpisode) != ScopeSeries {
			continue
		}
		scene := ExistingScene{ID: id, Name: stateText(body["name"])}
		for _, lm := range stateMaps(body["look_refs"]) {
			lr, err := refFromMap(lm)
			if err != nil {
				continue
			}
			lookBody, err := s.loadBody(lr)
			if err != nil || firstNonEmpty(stateText(lookBody["scope"]), ScopeSeries) != ScopeSeries {
				continue
			}
			look := ExistingLook{ID: lr.ArtifactID, Label: stateText(lookBody["label"])}
			if raw, err := json.Marshal(lookBody); err == nil {
				look.Body = string(raw)
			}
			scene.Looks = append(scene.Looks, look)
		}
		roster.Scenes = append(roster.Scenes, scene)
	}
	propPaths, _ := filepath.Glob(filepath.Join(base, "props", "*.json"))
	for _, path := range propPaths {
		body, id, ok := loadEntity(path)
		if !ok || firstNonEmpty(stateText(body["scope"]), ScopeEpisode) != ScopeSeries {
			continue
		}
		roster.Props = append(roster.Props, ExistingProp{
			ID: id, Scope: ScopeSeries, Name: stateText(body["name"]), Description: stateText(body["description"]),
			Category: stateText(body["category"]),
		})
	}
	return roster, nil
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

// previousExit reads the previous episode's approved direction lock handoff.
func (s *ProductionService) previousExit(seriesID, episodeID string) (*ContinuityBridge, error) {
	rows, err := s.Series.ListEpisodes(seriesID)
	if err != nil {
		return nil, err
	}
	index := -1
	for i, row := range rows {
		if row.EpisodeID == episodeID {
			index = i
			break
		}
	}
	if index <= 0 {
		return nil, nil
	}
	prev := rows[index-1]
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+prev.EpisodeID)
	if err != nil || agg == nil {
		return nil, nil
	}
	var exitMap map[string]any
	if ref, err := refFromMap(stateMap(agg.State["direction_lock_ref"])); err == nil {
		if body, err := s.loadBody(ref); err == nil {
			exitMap = stateMap(body["episode_exit"])
		}
	}
	if exitMap == nil {
		exitMap = stateMap(agg.State["episode_exit"])
	}
	if exitMap == nil {
		return nil, nil
	}
	raw, err := json.Marshal(exitMap)
	if err != nil {
		return nil, nil
	}
	var state EpisodeExitState
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, nil
	}
	return &ContinuityBridge{
		PreviousEpisodeID:      prev.EpisodeID,
		PreviousEpisodeVersion: fmt.Sprintf("E%02d", prev.EpisodeNumber),
		CurrentEpisodeID:       episodeID,
		PreviousEndingSummary:  state.EndingSummary,
		ExitState:              state,
	}, nil
}

func continuityIssues(pipe *ScriptPipeline) []ContinuityIssue {
	if pipe == nil || pipe.Continuity == nil {
		return []ContinuityIssue{}
	}
	return pipe.Continuity.Issues
}

func jsonStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func cloneState(state map[string]any) map[string]any {
	if state == nil {
		return map[string]any{}
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func refFromMap(m map[string]any) (artifacts.Ref, error) {
	ref := artifacts.Ref{
		Kind: stateText(m["kind"]), SeriesID: stateText(m["series_id"]), ArtifactID: stateText(m["artifact_id"]),
	}
	if ref.Kind == "" || ref.SeriesID == "" || ref.ArtifactID == "" {
		return artifacts.Ref{}, fmt.Errorf("artifact ref requires kind, series_id and artifact_id")
	}
	return ref, nil
}

func refMap(ref artifacts.Ref) map[string]any {
	return map[string]any{"kind": ref.Kind, "series_id": ref.SeriesID, "artifact_id": ref.ArtifactID}
}

func refMaps(refs []artifacts.Ref) []any {
	out := make([]any, 0, len(refs))
	for _, ref := range refs {
		out = append(out, refMap(ref))
	}
	return out
}

func refKey(m map[string]any) string {
	if m == nil {
		return ""
	}
	return stateText(m["kind"]) + "/" + stateText(m["artifact_id"])
}

func stateText(value any) string {
	s, _ := value.(string)
	return s
}

func stateInt(value any) int {
	switch n := value.(type) {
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

func stateMap(value any) map[string]any {
	m, _ := value.(map[string]any)
	if m == nil {
		return nil
	}
	return m
}

func stateMaps(value any) []map[string]any {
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

func stateStrings(value any) []string {
	rows, ok := value.([]any)
	if !ok {
		if values, ok := value.([]string); ok {
			return values
		}
		return nil
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		if s, ok := row.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func sha256Text(text string) string {
	sum := sha256.Sum256([]byte(text))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// BindEntityInput records a scene/prop text+optional-image input. Character
// identity is rejected: it must flow through the reviewed look/identity path.
func (s *ProductionService) BindEntityInput(episodeID, entityKind, entityID, name, description, lookID, assetID, assetKind, role string) (artifacts.Ref, error) {
	if entityKind == "character" {
		return artifacts.Ref{}, fmt.Errorf("character identity requires the reviewed look binding path")
	}
	if entityID == "" {
		return artifacts.Ref{}, fmt.Errorf("entity_id required")
	}
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return artifacts.Ref{}, fmt.Errorf("episode %s has no production", episodeID)
	}
	state := map[string]any{
		"production_id": agg.ID, "entity_kind": entityKind, "entity_id": entityID,
		"name": name, "description": description, "look_id": lookID, "asset_id": assetID,
	}
	bindingID := entityKind + "_" + entityID
	if lookID != "" {
		bindingID += "_" + lookID
	}
	body := map[string]any{
		"decision": "bound", "name": name, "description": description,
		"asset_id": assetID, "asset_kind": firstNonEmpty(assetKind, "image"), "role": firstNonEmpty(role, "entity"),
	}
	ref, err := s.publishTyped(agg.SeriesID, "production.binding", bindingID, body, nil, artifacts.Producer{Model: "workbench"})
	if err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.upsertAggregate(port.AggAssetBinding, agg.ID+"_bind_"+bindingID, agg.SeriesID, agg.EpisodeID, "bound", state, ref); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

// BindReferenceAsset records one reviewed reference image for a character look,
// location/scene, prop or style master.
func (s *ProductionService) BindReferenceAsset(episodeID, entityKind, entityID, assetID, assetKind, role, note string) (artifacts.Ref, error) {
	if entityID == "" {
		return artifacts.Ref{}, fmt.Errorf("entity_id required")
	}
	agg, err := s.Records.GetAggregate(port.AggProductionPipeline, "prod_"+episodeID)
	if err != nil || agg == nil {
		return artifacts.Ref{}, fmt.Errorf("episode %s has no production", episodeID)
	}
	// Character and location references are per look. Keeping the look id in
	// the key prevents one look's wardrobe image from overwriting every other
	// look of the same entity. An empty asset id is an explicit text-only
	// decision: it clears that look instead of leaving a stale image bound.
	bindingID := entityKind + "_" + entityID
	if note != "" {
		bindingID += "_" + note
	}
	state := map[string]any{
		"production_id": agg.ID, "entity_kind": entityKind, "entity_id": entityID,
		"asset_id": assetID, "asset_kind": firstNonEmpty(assetKind, "image"),
		"role": firstNonEmpty(role, "look"), "note": note, "look_id": note,
	}
	body := map[string]any{
		"entity_ref": entityID, "decision": "bound", "role": firstNonEmpty(role, "look"),
		"asset_id": assetID, "asset_kind": firstNonEmpty(assetKind, "image"), "note": note,
		"look_id": note,
	}
	ref, err := s.publishTyped(agg.SeriesID, "production.reference", bindingID, body, nil, artifacts.Producer{Model: "workbench"})
	if err != nil {
		return artifacts.Ref{}, err
	}
	if err := s.upsertAggregate(port.AggAssetBinding, agg.ID+"_ref_"+bindingID, agg.SeriesID, agg.EpisodeID, "bound", state, ref); err != nil {
		return artifacts.Ref{}, err
	}
	return ref, nil
}

// existingEntityScope reads the currently stored scope of a library entity, if
// any. An absent entity returns an empty string and changes nothing.
func (s *ProductionService) existingEntityScope(seriesID, kind, id string) string {
	if s.Files == nil || id == "" {
		return ""
	}
	env, err := s.Files.Load(artifacts.Ref{Kind: kind, SeriesID: seriesID, ArtifactID: id})
	if err != nil {
		return ""
	}
	var body map[string]any
	if json.Unmarshal(env.Body, &body) != nil {
		return ""
	}
	return stateText(body["scope"])
}
