package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/gin-gonic/gin"
)

type trackedTask struct {
	ID           string         `json:"id"`
	Kind         string         `json:"kind"`
	Status       string         `json:"status"`
	Progress     float64        `json:"progress,omitempty"`
	Params       map[string]any `json:"params,omitempty"`
	CreatedAt    string         `json:"created_at,omitempty"`
	CompletedAt  string         `json:"completed_at,omitempty"`
	ErrorMessage string         `json:"error_message,omitempty"`
}

func generationTaskID(out map[string]any) string {
	if out == nil {
		return ""
	}
	if id := strings.TrimSpace(fmt.Sprint(out["id"])); id != "" && id != "<nil>" {
		return id
	}
	if task, ok := out["task"].(map[string]any); ok {
		return strings.TrimSpace(fmt.Sprint(task["id"]))
	}
	return ""
}

func generationMetadata(body map[string]any) map[string]any {
	metadata, _ := body["metadata"].(map[string]any)
	return metadata
}

func generationOwnerID(body map[string]any) string {
	metadata := generationMetadata(body)
	for _, key := range []string{"long_video_project_id", "owner_id", "group_id", "long_video_series_id"} {
		if value := strings.TrimSpace(fmt.Sprint(metadata[key])); value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}

func (a *App) recordGenerationSubmit(action string, body, out map[string]any) {
	taskID := generationTaskID(out)
	ownerID := generationOwnerID(body)
	if a.Activity == nil || taskID == "" || ownerID == "" {
		return
	}
	metadata := generationMetadata(body)
	phase := strings.TrimSpace(fmt.Sprint(metadata["long_video_phase"]))
	kind := "video.generation"
	if action == "image" {
		kind = "image.generation"
	} else if action == "video_edit" {
		kind = "video.edit"
	}
	_, _ = a.Activity.Append(port.ActivityEvent{
		ProjectID: ownerID, Category: "generation", EventType: "task_submitted",
		Phase: phase, Status: "queued", Summary: fmt.Sprint(body["model"]), TaskID: taskID,
		ShotID: strings.TrimSpace(fmt.Sprint(metadata["long_video_shot_id"])),
		Detail: map[string]any{"kind": kind, "params": body},
	})
}

func generationEventStatus(eventType, fallback string) string {
	switch eventType {
	case "task_submitted":
		return "queued"
	case "task_running":
		return "running"
	case "task_completed", "task_failed", "task_cancelled":
		return strings.TrimPrefix(eventType, "task_")
	default:
		if fallback != "" {
			return fallback
		}
		return eventType
	}
}

func (a *App) trackedTasks(ctx context.Context, limit int) ([]trackedTask, error) {
	if a.Activity == nil {
		return []trackedTask{}, nil
	}
	events, err := a.Activity.ListGeneration(port.ActivityFilter{Limit: 1000})
	if err != nil {
		return nil, err
	}
	byID := map[string]*trackedTask{}
	for _, ev := range events {
		id := strings.TrimSpace(fmt.Sprint(ev.TaskID))
		if id == "" {
			continue
		}
		row := byID[id]
		if row == nil {
			params, _ := ev.Detail["params"].(map[string]any)
			row = &trackedTask{ID: id, Kind: fmt.Sprint(ev.Detail["kind"]), Params: params}
			byID[id] = row
			row.Status = generationEventStatus(ev.EventType, ev.Status)
			row.ErrorMessage = fmt.Sprint(ev.Detail["error"])
		}
		if ev.EventType == "task_submitted" {
			row.CreatedAt = ev.CreatedAt
			if row.Params == nil {
				row.Params, _ = ev.Detail["params"].(map[string]any)
			}
		}
		if ev.EventType == "task_completed" || ev.EventType == "task_failed" || ev.EventType == "task_cancelled" {
			if row.CompletedAt == "" {
				row.CompletedAt = ev.CreatedAt
			}
		}
	}
	out := make([]trackedTask, 0, len(byID))
	for _, row := range byID {
		if row.Status == "queued" || row.Status == "running" {
			remote, err := a.generation().GetTask(ctx, row.ID)
			if err == nil {
				status := generationEventStatus("task_"+fmt.Sprint(remote["status"]), fmt.Sprint(remote["status"]))
				a.recordGenerationStatus(row.ID, status, fmt.Sprint(remote["error"]), fmt.Sprint(remote["error_message"]))
				row.Status = status
				if status == "completed" || status == "failed" || status == "cancelled" {
					row.CompletedAt = fmt.Sprint(remote["completed_at"])
				}
			}
		}
		if row.Status == "completed" {
			row.Progress = 1
		}
		out = append(out, *row)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (a *App) recordGenerationStatus(taskID, status, message, errorMessage string) {
	if a.Activity == nil || taskID == "" {
		return
	}
	if message == "<nil>" {
		message = ""
	}
	if errorMessage == "<nil>" {
		errorMessage = ""
	}
	events, err := a.Activity.ListGeneration(port.ActivityFilter{TaskID: taskID, Limit: 1})
	if err != nil || len(events) == 0 {
		return
	}
	latest := events[0]
	current := generationEventStatus(latest.EventType, latest.Status)
	if current == status {
		return
	}
	eventType := "task_" + status
	if status != "completed" && status != "failed" && status != "cancelled" && status != "running" {
		return
	}
	_, _ = a.Activity.Append(port.ActivityEvent{
		ProjectID: latest.ProjectID, Category: "generation", EventType: eventType,
		Phase: latest.Phase, Status: status, Summary: latest.Summary, TaskID: taskID,
		ShotID: latest.ShotID,
		Detail: map[string]any{"kind": latest.Detail["kind"], "error": message, "error_message": errorMessage},
	})
}

func (a *App) listGenerationTasks(c *gin.Context) {
	limit := 100
	if parsed, err := strconv.Atoi(c.DefaultQuery("limit", "100")); err == nil && parsed > 0 {
		limit = parsed
	}
	tasks, err := a.trackedTasks(c.Request.Context(), limit)
	if err != nil {
		fail(c, 500, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"tasks": tasks})
}

func (a *App) getGenerationQueue(c *gin.Context) {
	tasks, err := a.trackedTasks(c.Request.Context(), 100)
	if err != nil {
		fail(c, 500, err)
		return
	}
	running := []trackedTask{}
	queued := []trackedTask{}
	for _, task := range tasks {
		if task.Status == "running" {
			running = append(running, task)
		} else if task.Status == "queued" {
			queued = append(queued, task)
		}
	}
	c.JSON(http.StatusOK, gin.H{"running": running, "queued": queued})
}

func (a *App) cancelGenerationTask(c *gin.Context) {
	taskID := c.Param("task_id")
	canceler, ok := a.generation().(port.GenerationTaskCanceler)
	if !ok {
		fail(c, http.StatusNotImplemented, fmt.Errorf("task cancellation is not supported by this provider"))
		return
	}
	if err := canceler.CancelTask(c.Request.Context(), taskID); err != nil {
		fail(c, 502, err)
		return
	}
	a.recordGenerationStatus(taskID, "cancelled", "", "")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
