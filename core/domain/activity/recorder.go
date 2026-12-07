package activity

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
)

type Recorder struct {
	Store      port.ActivityStore
	EpisodeID  string
	ParseRunID string
	// Jobs turns the parse run into the same Job row every other async
	// execution uses, so the task center never has to guess from timestamps.
	Jobs     port.JobStore
	SeriesID string
	Job      *port.Job
}

func NewRecorder(store port.ActivityStore, episodeID string) *Recorder {
	pid := strings.TrimSpace(episodeID)
	r := &Recorder{Store: store, EpisodeID: pid}
	if pid != "" {
		b := make([]byte, 12)
		_, _ = rand.Read(b)
		r.ParseRunID = "prun_" + hex.EncodeToString(b)
	}
	return r
}

// AttachJobs enables Job mirroring for this parse run.
func (r *Recorder) AttachJobs(jobs port.JobStore, seriesID string) {
	if r == nil {
		return
	}
	r.Jobs = jobs
	r.SeriesID = strings.TrimSpace(seriesID)
}

func (r *Recorder) Active() bool {
	return r != nil && r.Store != nil && r.EpisodeID != "" && r.ParseRunID != ""
}

func (r *Recorder) startedJob(title string, duration float64) {
	if r == nil || r.Jobs == nil || r.EpisodeID == "" || r.ParseRunID == "" {
		return
	}
	job, err := r.Jobs.Create(port.Job{
		Kind: port.JobKindParse, Phase: "script_parse", Status: port.JobRunning,
		SeriesID: r.SeriesID, EpisodeID: r.EpisodeID,
		Target:  map[string]any{"parse_run_id": r.ParseRunID},
		Result:  map[string]any{"parse_run_id": r.ParseRunID},
		Request: map[string]any{"title": title, "target_duration_sec": duration},
	})
	if err == nil {
		r.Job = job
	}
}

func (r *Recorder) Started(title string, duration float64) {
	if r == nil {
		return
	}
	r.startedJob(title, duration)
	if !r.Active() {
		return
	}
	sum := "Script parse started"
	if title != "" {
		sum += ": " + title
	}
	_, _ = r.Store.Append(port.ActivityEvent{
		EpisodeID: r.EpisodeID, Category: "script_parse", EventType: "parse_started",
		Phase: "script_parse", ParseRunID: r.ParseRunID, Summary: sum,
		Detail: map[string]any{"chapter_title": title, "target_duration_sec": duration},
	})
}

func (r *Recorder) Phase(phase, message string) {
	if !r.Active() {
		return
	}
	_, _ = r.Store.Append(port.ActivityEvent{
		EpisodeID: r.EpisodeID, Category: "script_parse", EventType: "parse_phase",
		Phase: phase, ParseRunID: r.ParseRunID, Summary: "Parse phase: " + phase,
		Detail: map[string]any{"message": message},
	})
}

func (r *Recorder) Completed(resp map[string]any) {
	if r == nil {
		return
	}
	shotCount := countShotRows(resp["shots"])
	if r.Job != nil && r.Jobs != nil {
		_ = r.Jobs.Finish(r.Job.ID, port.JobCompleted, "", map[string]any{
			"parse_run_id": r.ParseRunID, "shot_count": shotCount, "scene_count": resp["scene_count"],
		})
	}
	if !r.Active() {
		return
	}
	_, _ = r.Store.Append(port.ActivityEvent{
		EpisodeID: r.EpisodeID, Category: "script_parse", EventType: "parse_completed",
		Phase: "script_parse", Status: "completed", ParseRunID: r.ParseRunID,
		Summary: fmt.Sprintf("Script parse completed · %d shot(s)", shotCount),
		Detail:  map[string]any{"chapter_title": resp["chapter_title"], "scene_count": resp["scene_count"], "shot_count": shotCount, "llm_calls": resp["llm_calls"]},
	})
}

func countShotRows(raw any) int {
	switch v := raw.(type) {
	case []any:
		return len(v)
	case []map[string]any:
		return len(v)
	default:
		return 0
	}
}

func (r *Recorder) Failed(err string) {
	if r == nil {
		return
	}
	if len(err) > 2000 {
		err = err[:2000]
	}
	if r.Job != nil && r.Jobs != nil {
		_ = r.Jobs.Finish(r.Job.ID, port.JobFailed, err, nil)
	}
	if !r.Active() {
		return
	}
	_, _ = r.Store.Append(port.ActivityEvent{
		EpisodeID: r.EpisodeID, Category: "script_parse", EventType: "parse_failed",
		Phase: "script_parse", Status: "failed", ParseRunID: r.ParseRunID,
		Summary: "Script parse failed", Detail: map[string]any{"error": err},
	})
}
