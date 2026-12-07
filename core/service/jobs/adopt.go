package jobs

import (
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

// AdoptInflight reproduces jobs for shot groups that were submitted before Film
// owned job state (upgrade path). Existing active jobs short-circuit through
// the idempotent Create, so repeated starts are safe.
func AdoptInflight(records port.ProductionStore, store port.JobStore) (int, error) {
	if records == nil || store == nil {
		return 0, nil
	}
	groups, err := records.ListAggregates(port.AggShotGroup, "", "", 2000)
	if err != nil {
		return 0, err
	}
	adopted := 0
	for _, group := range groups {
		if group.Status != "generating" {
			continue
		}
		episodeID := strings.TrimSpace(group.EpisodeID)
		groupID := strings.TrimSpace(textOf(group.State["group_id"]))
		if groupID == "" {
			prefix := "prod_" + episodeID + "_group_"
			groupID = strings.TrimPrefix(group.ID, prefix)
		}
		taskID := strings.TrimSpace(textOf(group.State["task_id"]))
		if episodeID == "" || groupID == "" || taskID == "" {
			continue
		}
		job, err := store.Create(port.Job{
			Kind: port.JobKindVideoGroup, Status: port.JobRunning,
			SeriesID: group.SeriesID, EpisodeID: episodeID, GroupID: groupID,
			RequestHash:    strings.TrimSpace(textOf(group.State["request_hash"])),
			ProviderTaskID: taskID,
		})
		if err != nil {
			return adopted, fmt.Errorf("adopt group %s: %w", groupID, err)
		}
		if job == nil {
			continue
		}
		adopted++
	}
	return adopted, nil
}
