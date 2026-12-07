package scriptparse

import "github.com/danmo-ai/danmo-film/core/port"

// PrevizInput returns the approved spatial pipeline and its atomic shot groups.
// It performs no AI image/video generation and no artifact writes.
func (s *ProductionService) PrevizInput(episodeID string, capability port.OmniCapability) (*ScriptPipeline, []ShotGroupPlan, error) {
	agg, pipe, err := s.loadRun(episodeID)
	if err != nil {
		return nil, nil, err
	}
	if err := s.verifyBlueprintApproval(agg); err != nil {
		return nil, nil, err
	}
	groups, err := BuildShotGroups(pipe, capability)
	if err != nil {
		return nil, nil, err
	}
	return pipe, groups, nil
}
