package port

// Job is Film's single asynchronous execution state machine. Every provider
// request that can outlive the HTTP call (image, audio, typed shot-group video,
// script parse) becomes exactly one Job. ModelCall rows stay append-only audit
// facts and point back here through ModelCallID; the browser is never the owner
// of a task's progress.
type Job struct {
	ID             string         `json:"id"`
	Kind           string         `json:"kind"`
	Phase          string         `json:"phase,omitempty"`
	SeriesID       string         `json:"series_id,omitempty"`
	EpisodeID      string         `json:"episode_id,omitempty"`
	GroupID        string         `json:"group_id,omitempty"`
	ShotID         string         `json:"shot_id,omitempty"`
	Status         string         `json:"status"`
	Progress       float64        `json:"progress,omitempty"`
	Attempt        int            `json:"attempt"`
	ProviderTaskID string         `json:"provider_task_id,omitempty"`
	OwnerID        string         `json:"owner_id,omitempty"` // process executing a local parse job
	ModelCallID    string         `json:"model_call_id,omitempty"`
	ModelProfile   string         `json:"model_profile,omitempty"`
	RequestHash    string         `json:"request_hash,omitempty"`
	Target         map[string]any `json:"target,omitempty"`
	Result         map[string]any `json:"result,omitempty"`
	// Steps is the persisted per-stage breakdown of this job.
	Steps      []JobStep      `json:"steps,omitempty"`
	Request    map[string]any `json:"request,omitempty"`
	Error      string         `json:"error,omitempty"`
	CreatedAt  string         `json:"created_at"`
	StartedAt  string         `json:"started_at,omitempty"`
	FinishedAt string         `json:"finished_at,omitempty"`
	UpdatedAt  string         `json:"updated_at"`
}

const (
	JobKindImage      = "image"
	JobKindAudio      = "audio"
	JobKindVideoGroup = "video_group"
	JobKindParse      = "parse"
	JobKindPreviz     = "previz"
)

const (
	JobQueued    = "queued"
	JobRunning   = "running"
	JobCompleted = "completed"
	JobFailed    = "failed"
	JobCancelled = "cancelled"
)

// IsTerminalJobStatus reports whether a job can no longer change.
func IsTerminalJobStatus(status string) bool {
	switch status {
	case JobCompleted, JobFailed, JobCancelled:
		return true
	}
	return false
}

// JobStep is one persisted pipeline step under a Job. Steps make a long parse or
// blueprint run inspectable and resumable by task id instead of a single opaque
// HTTP call: each stage records its status, its LLM spend and its artifact refs.
type JobStep struct {
	Name       string         `json:"name"`
	Status     string         `json:"status"` // running|completed|failed
	StartedAt  string         `json:"started_at,omitempty"`
	FinishedAt string         `json:"finished_at,omitempty"`
	LLMCalls   int            `json:"llm_calls,omitempty"`
	InputRef   map[string]any `json:"input_ref,omitempty"`
	OutputRef  map[string]any `json:"output_ref,omitempty"`
	Data       map[string]any `json:"data,omitempty"`
	Error      string         `json:"error,omitempty"`
}
type JobFilter struct {
	SeriesID  string
	EpisodeID string
	Kind      string
	Status    string
	Phase     string
	ShotID    string
	// Target matches job target fields exactly (e.g. cast_character_id).
	// Historical entity images are found through completed jobs, not asset
	// metadata, so this is how a slot lists what it used to point at.
	Target map[string]string
	Limit  int
	Offset int
}

type JobStore interface {
	Create(job Job) (*Job, error)
	Get(id string) (*Job, error)
	List(f JobFilter) ([]Job, error)
	ListActive(limit int) ([]Job, error)
	UpdateProgress(id string, progress float64, status string) error
	// RecordStep upserts one named step in the job's persisted step list.
	RecordStep(id string, step JobStep) error
	SetProviderTask(id, providerTaskID string) error
	LinkModelCall(jobID, callID string) error
	Finish(id, status, errorMessage string, result map[string]any) error
}
