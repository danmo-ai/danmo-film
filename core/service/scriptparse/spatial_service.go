package scriptparse

import (
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

func (s *ProductionService) SceneSpaces(episodeID string) ([]SceneSpace, error) {
	_, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, err
	}
	return append([]SceneSpace(nil), pipe.SceneSpaces...), nil
}

// UpsertSceneSpace is the human/Blender authoring surface. One location owns
// one geometry. Editing it recompiles every affected spatial shot and reopens
// the exact content review instead of preserving an old approval.
func (s *ProductionService) UpsertSceneSpace(episodeID, locationID string, space SceneSpace) error {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return err
	}
	locationID = strings.TrimSpace(locationID)
	if locationByID(pipe, locationID) == nil {
		return fmt.Errorf("location %s is not in the episode registry", locationID)
	}
	space.LocationID, space.SpaceID, space.Units, space.UpAxis = locationID, "sp_"+locationID, "m", "z"
	if err := ValidateSceneSpace(space); err != nil {
		return err
	}
	found := false
	for i := range pipe.SceneSpaces {
		if pipe.SceneSpaces[i].LocationID == locationID {
			pipe.SceneSpaces[i], found = space, true
			break
		}
	}
	if !found {
		pipe.SceneSpaces = append(pipe.SceneSpaces, space)
	}
	for _, sceneID := range pipe.SceneIndex {
		if art := pipe.SceneArtifacts[sceneID.SceneID]; art != nil && art.Breakdown != nil && art.Breakdown.LocationID == locationID {
			art.Breakdown.SpaceID = space.SpaceID
		}
	}
	for i := range pipe.ShotList {
		sh := &pipe.ShotList[i]
		if sh.LocationID != locationID || sh.SpatialIntent == nil {
			continue
		}
		sh.SpatialIntent.SpaceID = space.SpaceID
		sh.Spatial = nil
		if err := CompileShotSpatial(pipe, sh); err != nil {
			return fmt.Errorf("shot %s: %w", sh.ShotID, err)
		}
		hash, err := ShotArtifactManifestHash(*sh)
		if err != nil {
			return err
		}
		sh.InputManifestHash, sh.ReviewStatus = hash, ReviewNeedsRevision
	}
	pipe.Workflow.FactsApproved, pipe.Workflow.ShotsApproved = false, false
	pipe.Workflow.Stage, pipe.Workflow.Status, pipe.Workflow.AwaitingReview = StageBlueprint, "awaiting_review", "blueprint"
	pipe.AuditReport = nil
	LintPipeline(pipe)
	if err := persistLocalStage(pipe, s.engine, StageBlueprint, map[string]any{"decision": "scene_space_edit", "location_id": locationID}); err != nil {
		return err
	}
	if err := s.persistAfterRun(agg, pipe, nil); err != nil {
		return err
	}
	fresh, err := s.Records.GetAggregate(port.AggProductionPipeline, agg.ID)
	if err != nil || fresh == nil {
		return fmt.Errorf("production aggregate lost")
	}
	state := cloneState(fresh.State)
	delete(state, "direction_lock_ref")
	delete(state, "blueprint_approval_hash")
	if _, err := s.Records.UpdateAggregate(port.AggProductionPipeline, agg.ID, "awaiting_blueprint", state); err != nil {
		return err
	}
	return s.invalidateLocationMedia(agg, locationID)
}

func (s *ProductionService) invalidateLocationMedia(agg *port.ProductionRecord, locationID string) error {
	_, pipe, err := s.loadRun(agg.EpisodeID)
	if err != nil {
		return err
	}
	affectedShots := map[string]bool{}
	for _, sh := range pipe.ShotList {
		if sh.LocationID == locationID {
			affectedShots[sh.ShotID] = true
		}
	}
	groups, err := s.Records.ListAggregates(port.AggShotGroup, agg.SeriesID, agg.EpisodeID, 10000)
	if err != nil {
		return err
	}
	for _, group := range groups {
		affected := false
		for _, id := range stateStrings(group.State["shot_ids"]) {
			if affectedShots[id] {
				affected = true
			}
		}
		if !affected {
			continue
		}
		state := cloneState(group.State)
		delete(state, "task_id")
		delete(state, "submitted_request_hash")
		delete(state, "take_refs")
		if _, err := s.Records.UpdateAggregate(port.AggShotGroup, group.ID, "needs_revision", state); err != nil {
			return err
		}
		takes, err := s.Records.ListAggregates(port.AggMediaTake, agg.SeriesID, agg.EpisodeID, 10000)
		if err != nil {
			return err
		}
		groupID := strings.TrimPrefix(group.ID, agg.ID+"_group_")
		for _, take := range takes {
			if stateText(take.State["group_id"]) != groupID {
				continue
			}
			if _, err := s.Records.UpdateAggregate(port.AggMediaTake, take.ID, "superseded", nil); err != nil {
				return err
			}
		}
	}
	return nil
}
