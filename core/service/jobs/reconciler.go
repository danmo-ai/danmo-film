package jobs

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/danmo-ai/danmo-film/core/port"
	"github.com/danmo-ai/danmo-film/core/service/ingest"
)

// GroupIngestFunc ingests one compiled shot group; it is ProductionService's
// IngestGroupTake bound at wiring time so this package owns no production rules.
type GroupIngestFunc func(ctx context.Context, episodeID, groupID string, gen port.GenerationProvider, assets port.AssetStore) (*port.OmniTask, error)

// Reconciler owns terminal transitions for every Job. It is the only writer of
// async task status, so closing a browser tab or restarting the API never stops
// backfill.
type Reconciler struct {
	Jobs    port.JobStore
	Calls   port.ModelCallStore
	Records port.ProductionStore
	Assets  port.AssetStore
	Gen     func() port.GenerationProvider
	Project *Projector
	// IngestGroup is optional; without it video_group jobs cannot finalize.
	IngestGroup GroupIngestFunc
	// OwnerID/ResumeParse recover local multi-step jobs left by another process.
	OwnerID     string
	ResumeParse func(ctx context.Context, job port.Job) error
	Interval    time.Duration
	Logf        func(format string, args ...any)

	// QueuedTimeout fails jobs that were recorded but never reached a provider
	// (process died between the job row and the submit response).
	QueuedTimeout time.Duration
	// ParseTimeout fails a parse job whose recorder never finished.
	ParseTimeout time.Duration

	resumeMu sync.Mutex
	resuming map[string]bool
}

func (r *Reconciler) interval() time.Duration {
	if r.Interval > 0 {
		return r.Interval
	}
	return 3 * time.Second
}

func (r *Reconciler) logf(format string, args ...any) {
	if r.Logf != nil {
		r.Logf(format, args...)
	}
}

// Run reconciles on a fixed tick until ctx is cancelled. Startup does one pass
// immediately, which also resumes jobs left running by a previous process.
func (r *Reconciler) Run(ctx context.Context) {
	r.ReconcileOnce(ctx)
	ticker := time.NewTicker(r.interval())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.ReconcileOnce(ctx)
		}
	}
}

// ReconcileOnce advances every non-terminal job at most one step.
func (r *Reconciler) ReconcileOnce(ctx context.Context) {
	if r == nil || r.Jobs == nil {
		return
	}
	active, err := r.Jobs.ListActive(200)
	if err != nil {
		r.logf("jobs: list active: %v", err)
		return
	}
	for _, job := range active {
		r.ReconcileJob(ctx, job)
	}
}

// ReconcileJob advances a single job. Safe to call from an SSE completion hook.
func (r *Reconciler) ReconcileJob(ctx context.Context, job port.Job) {
	switch job.Kind {
	case port.JobKindParse:
		r.reconcileParse(ctx, job)
		return
	case "previz":
		// The local Blender runner was removed. Old queued rows must not fall
		// through to media reconciliation; close them with an actionable reason.
		if r.Jobs != nil {
			_ = r.Jobs.Finish(job.ID, port.JobFailed, "local Blender previz was removed; copy the white-model prompt and upload the rendered clip", nil)
		}
		return
	case port.JobKindVideoGroup:
		r.reconcileGroup(ctx, job)
		return
	}
	r.reconcileMedia(ctx, job)
}

func (r *Reconciler) reconcileParse(ctx context.Context, job port.Job) {
	if r.ResumeParse != nil && r.OwnerID != "" && job.OwnerID != r.OwnerID {
		r.resumeMu.Lock()
		if r.resuming[job.ID] {
			r.resumeMu.Unlock()
			return
		}
		if r.resuming == nil {
			r.resuming = map[string]bool{}
		}
		r.resuming[job.ID] = true
		r.resumeMu.Unlock()
		go func() {
			defer func() {
				r.resumeMu.Lock()
				delete(r.resuming, job.ID)
				r.resumeMu.Unlock()
			}()
			if err := r.ResumeParse(ctx, job); err != nil {
				r.finish(job, port.JobFailed, "script parse recovery failed: "+err.Error(), nil)
			}
		}()
		return
	}
	if job.ProviderTaskID != "" {
		return
	}
	timeout := r.ParseTimeout
	if timeout <= 0 {
		timeout = 45 * time.Minute
	}
	if staleAfter(job.UpdatedAt, timeout) {
		r.finish(job, port.JobFailed, "script parse was interrupted before it finished", nil)
	}
}

func (r *Reconciler) reconcileMedia(ctx context.Context, job port.Job) {
	gen := r.gen()
	if gen == nil {
		return
	}
	if job.ProviderTaskID == "" {
		timeout := r.QueuedTimeout
		if timeout <= 0 {
			timeout = 10 * time.Minute
		}
		if staleAfter(job.UpdatedAt, timeout) {
			r.finish(job, port.JobFailed, "job never reached the provider", nil)
		}
		return
	}
	remote, err := gen.GetTask(ctx, job.ProviderTaskID)
	if err != nil {
		r.logf("jobs: %s get task %s: %v", job.ID, job.ProviderTaskID, err)
		return
	}
	status := strings.ToLower(strings.TrimSpace(fmt.Sprint(remote["status"])))
	switch status {
	case "completed", "succeeded", "success":
		kind := "image"
		if job.Kind == port.JobKindAudio {
			kind = "audio"
		} else if job.Kind == jobKindVideo || job.Kind == port.JobKindVideoGroup {
			kind = "video"
		}
		result := ingest.IngestTaskAssetIDs(ctx, gen, r.Assets, remote, kind)
		assetIDs := assetIDList(result["asset_ids"])
		if len(assetIDs) == 0 {
			r.finish(job, port.JobFailed, "provider completed without result assets", nil)
			return
		}
		r.project(job, assetIDs)
		r.finish(job, port.JobCompleted, "", map[string]any{
			"asset_ids": assetIDs, "provider_response": result,
		})
	case "failed", "error":
		message := firstText(remote["error"], remote["error_message"], remote["message"])
		if message == "" {
			message = "provider reported failure"
		}
		r.finish(job, port.JobFailed, message, nil)
	case "cancelled", "canceled":
		r.finish(job, port.JobCancelled, "", nil)
	default:
		progress := progressOf(remote)
		_ = r.Jobs.UpdateProgress(job.ID, progress, port.JobRunning)
	}
}

func (r *Reconciler) reconcileGroup(ctx context.Context, job port.Job) {
	// A group already published is adopted as completed instead of re-ingested
	// (re-ingest would publish duplicate takes after a crash).
	if r.Records != nil && job.EpisodeID != "" && job.GroupID != "" {
		if row, err := r.Records.GetAggregate(port.AggShotGroup, "prod_"+job.EpisodeID+"_group_"+job.GroupID); err == nil && row != nil {
			if row.Status == "media_ready" || row.Status == "accepted" {
				r.finish(job, port.JobCompleted, "", map[string]any{"group_id": job.GroupID, "adopted": true})
				return
			}
		}
	}
	if r.IngestGroup == nil {
		return
	}
	if job.ProviderTaskID == "" {
		timeout := r.QueuedTimeout
		if timeout <= 0 {
			timeout = 10 * time.Minute
		}
		if staleAfter(job.UpdatedAt, timeout) {
			r.finish(job, port.JobFailed, "job never reached the provider", nil)
		}
		return
	}
	gen := r.gen()
	if gen == nil {
		return
	}
	task, err := r.IngestGroup(ctx, job.EpisodeID, job.GroupID, gen, r.Assets)
	if err != nil {
		r.logf("jobs: %s ingest group %s: %v", job.ID, job.GroupID, err)
		return
	}
	if task == nil {
		return
	}
	switch task.Status {
	case "completed":
		assetIDs := task.AssetIDs
		if len(assetIDs) == 0 {
			assetIDs = task.ProviderAssetIDs
		}
		r.finish(job, port.JobCompleted, "", map[string]any{"group_id": job.GroupID, "asset_ids": assetIDs})
	case "failed":
		message := task.Error
		if message == "" {
			message = "group generation failed"
		}
		r.finish(job, port.JobFailed, message, nil)
	case "cancelled":
		r.finish(job, port.JobCancelled, "", nil)
	default:
		_ = r.Jobs.UpdateProgress(job.ID, 0, port.JobRunning)
	}
}

func (r *Reconciler) project(job port.Job, assetIDs []string) {
	if r.Project == nil {
		return
	}
	if err := r.Project.Apply(&job, assetIDs); err != nil {
		r.logf("jobs: %s projection: %v", job.ID, err)
	}
}

func (r *Reconciler) finish(job port.Job, status, message string, result map[string]any) {
	if err := r.Jobs.Finish(job.ID, status, message, result); err != nil {
		r.logf("jobs: finish %s: %v", job.ID, err)
		return
	}
	if r.Calls != nil && job.ModelCallID != "" {
		callStatus := status
		if callStatus == port.JobCancelled {
			callStatus = "cancelled"
		}
		_ = r.Calls.UpdateStatus(job.ModelCallID, callStatus, message, callResultPayload(status, result), 0)
	}
}

// callResultPayload keeps the model log's response small: only the terminal
// status and Film asset ids (used for image previews) are worth persisting.
func callResultPayload(status string, result map[string]any) map[string]any {
	payload := map[string]any{"status": status}
	if assetIDs, ok := result["asset_ids"]; ok {
		payload["asset_ids"] = assetIDs
	}
	if groupID, ok := result["group_id"]; ok {
		payload["group_id"] = groupID
	}
	return payload
}

func (r *Reconciler) gen() port.GenerationProvider {
	if r.Gen == nil {
		return nil
	}
	return r.Gen()
}

func staleAfter(updatedAt string, timeout time.Duration) bool {
	if timeout <= 0 {
		return false
	}
	stamp, err := time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil {
		stamp, err = time.Parse("2006-01-02 15:04:05.999999999-07:00", updatedAt)
		if err != nil {
			return false
		}
	}
	return time.Since(stamp) > timeout
}

func assetIDList(raw any) []string {
	out := []string{}
	switch rows := raw.(type) {
	case []string:
		for _, row := range rows {
			if text := strings.TrimSpace(row); text != "" {
				out = append(out, text)
			}
		}
	case []any:
		for _, row := range rows {
			if text := strings.TrimSpace(fmt.Sprint(row)); text != "" && text != "<nil>" {
				out = append(out, text)
			}
		}
	}
	return out
}

func progressOf(remote map[string]any) float64 {
	for _, key := range []string{"progress", "percent", "ratio"} {
		if value, ok := remote[key]; ok {
			switch n := value.(type) {
			case float64:
				if n > 1 {
					return n / 100
				}
				return n
			case int:
				if n > 1 {
					return float64(n) / 100
				}
				return float64(n)
			}
		}
	}
	return 0
}

func firstText(values ...any) string {
	for _, value := range values {
		text := textOf(value)
		if text != "" {
			return text
		}
	}
	return ""
}

// jobKindVideo mirrors the http-layer constant for the single-clip omni route.
const jobKindVideo = "video"
