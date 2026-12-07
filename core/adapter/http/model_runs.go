package httpapi

import (
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/gin-gonic/gin"
)

// inferredRunGap is the silence a pipeline may show before LLM calls that carry
// no run id are treated as a different execution. Stamp the run id for exact
// grouping; this window only keeps legacy rows readable.
const inferredRunGap = 2 * time.Minute

// ModelCallRun is one pipeline execution seen through its provider calls: the
// parse (or other multi-round operation) as a single row, with the internal
// rounds kept intact for the expanded view.
type ModelCallRun struct {
	ID            string             `json:"id"`
	Inferred      bool               `json:"inferred"`
	Operation     string             `json:"operation"`
	EpisodeID     string             `json:"episode_id,omitempty"`
	EpisodeTitle  string             `json:"episode_title,omitempty"`
	SeriesID      string             `json:"series_id,omitempty"`
	SeriesTitle   string             `json:"series_title,omitempty"`
	Models        []string           `json:"models"`
	Status        string             `json:"status"`
	StartedAt     string             `json:"started_at"`
	FinishedAt    string             `json:"finished_at"`
	DurationMS    int64              `json:"duration_ms"`
	CallCount     int                `json:"call_count"`
	InputTokens   int                `json:"input_tokens"`
	OutputTokens  int                `json:"output_tokens"`
	CacheRead     int                `json:"cache_read_tokens"`
	CacheCreation int                `json:"cache_creation_tokens"`
	Error         string             `json:"error,omitempty"`
	Steps         []ModelCallRunStep `json:"steps"`
	Calls         []port.ModelCall   `json:"calls"`
}

// ModelCallRunStep aggregates the calls of one pass inside the run.
type ModelCallRunStep struct {
	Name         string `json:"name"`
	Calls        int    `json:"calls"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
	CacheRead    int    `json:"cache_read_tokens,omitempty"`
	DurationMS   int64  `json:"duration_ms"`
	Status       string `json:"status"`
	Error        string `json:"error,omitempty"`
}

func (a *App) listModelCallRuns(c *gin.Context) {
	if a.ModelCalls == nil {
		c.JSON(http.StatusOK, gin.H{"runs": []ModelCallRun{}})
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "300"))
	items, err := a.ModelCalls.List(port.ModelCallFilter{Kind: "llm", JobID: c.Query("job_id"), Limit: limit})
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	a.decorateModelCalls(items)
	c.JSON(http.StatusOK, gin.H{"runs": groupModelCallRuns(items, inferredRunGap)})
}

// groupModelCallRuns folds provider calls into executions. A call stamped with
// a run id always belongs to that run; an unstamped call joins the most recent
// same-scope run only while the gap stays inside the window, so two parses an
// hour apart never merge into one row.
func groupModelCallRuns(items []port.ModelCall, gap time.Duration) []ModelCallRun {
	ordered := make([]port.ModelCall, 0, len(items))
	for _, item := range items {
		if item.Kind == "llm" {
			ordered = append(ordered, item)
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].CreatedAt != ordered[j].CreatedAt {
			return ordered[i].CreatedAt < ordered[j].CreatedAt
		}
		return ordered[i].ID < ordered[j].ID
	})

	runs := make([]*ModelCallRun, 0, len(ordered))
	stamped := map[string]*ModelCallRun{}
	open := map[string]*ModelCallRun{}
	for _, call := range ordered {
		var run *ModelCallRun
		if call.RunID != "" {
			run = stamped[call.RunID]
			if run == nil {
				run = newModelCallRun(call.RunID, false)
				stamped[call.RunID] = run
				runs = append(runs, run)
			}
		} else {
			key := inferredRunKey(call)
			candidate := open[key]
			if candidate != nil && !gapExceeded(candidate, call, gap) {
				run = candidate
			} else {
				run = newModelCallRun("inferred:"+call.ID, true)
				open[key] = run
				runs = append(runs, run)
			}
		}
		appendRunCall(run, call)
	}

	out := make([]ModelCallRun, 0, len(runs))
	for _, run := range runs {
		out = append(out, *run)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].StartedAt != out[j].StartedAt {
			return out[i].StartedAt > out[j].StartedAt
		}
		return out[i].ID > out[j].ID
	})
	return out
}

// newModelCallRun starts an empty run with non-nil collections: a nil slice
// would serialize as null and break the list rendering.
func newModelCallRun(id string, inferred bool) *ModelCallRun {
	return &ModelCallRun{
		ID: id, Inferred: inferred,
		Models: []string{}, Steps: []ModelCallRunStep{}, Calls: []port.ModelCall{},
	}
}

func inferredRunKey(call port.ModelCall) string {
	scope := call.EpisodeID
	if scope == "" {
		scope = call.SeriesID
	}
	return scope + "|" + call.Operation
}

func gapExceeded(run *ModelCallRun, call port.ModelCall, gap time.Duration) bool {
	if gap <= 0 || run.FinishedAt == "" {
		return false
	}
	last, lastErr := time.Parse(time.RFC3339Nano, run.FinishedAt)
	next, nextErr := time.Parse(time.RFC3339Nano, call.CreatedAt)
	if lastErr != nil || nextErr != nil {
		return true
	}
	return next.Sub(last) > gap
}

func appendRunCall(run *ModelCallRun, call port.ModelCall) {
	if run.CallCount == 0 {
		run.Operation = call.Operation
		run.EpisodeID, run.EpisodeTitle = call.EpisodeID, call.EpisodeTitle
		run.SeriesID, run.SeriesTitle = call.SeriesID, call.SeriesTitle
		run.StartedAt = call.CreatedAt
		run.FinishedAt = call.CreatedAt
		run.Status = "completed"
	} else {
		if run.EpisodeID == "" && call.EpisodeID != "" {
			run.EpisodeID, run.EpisodeTitle = call.EpisodeID, call.EpisodeTitle
		}
		if run.SeriesID == "" && call.SeriesID != "" {
			run.SeriesID, run.SeriesTitle = call.SeriesID, call.SeriesTitle
		}
	}
	run.CallCount++
	run.InputTokens += call.InputTokens
	run.OutputTokens += call.OutputTokens
	run.CacheRead += call.CacheReadTokens
	run.CacheCreation += call.CacheCreationTokens
	run.DurationMS += call.DurationMS
	run.FinishedAt = call.CreatedAt
	if !containsString(run.Models, call.Model) && call.Model != "" {
		run.Models = append(run.Models, call.Model)
	}
	switch {
	case call.Status == "failed":
		run.Status = "failed"
		if run.Error == "" {
			run.Error = call.Error
		}
	case call.Status == "running" || call.Status == "queued":
		if run.Status != "failed" {
			run.Status = "running"
		}
	}

	step := findOrAddStep(run, call.Step)
	step.Calls++
	step.InputTokens += call.InputTokens
	step.OutputTokens += call.OutputTokens
	step.CacheRead += call.CacheReadTokens
	step.DurationMS += call.DurationMS
	switch {
	case call.Status == "failed":
		step.Status = "failed"
		if step.Error == "" {
			step.Error = call.Error
		}
	case call.Status == "running" || call.Status == "queued":
		if step.Status != "failed" {
			step.Status = "running"
		}
	}
	run.Calls = append(run.Calls, call)
}

func findOrAddStep(run *ModelCallRun, name string) *ModelCallRunStep {
	for i := range run.Steps {
		if run.Steps[i].Name == name {
			return &run.Steps[i]
		}
	}
	run.Steps = append(run.Steps, ModelCallRunStep{Name: name, Status: "completed"})
	return &run.Steps[len(run.Steps)-1]
}

func containsString(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}
