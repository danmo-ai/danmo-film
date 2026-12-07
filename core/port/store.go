package port

type FilmAsset struct {
	ID             string         `json:"id"`
	Kind           string         `json:"kind"`
	MimeType       string         `json:"mime_type"`
	FilePath       string         `json:"file_path"`
	ThumbnailPath  string         `json:"thumbnail_path,omitempty"`
	SourceProvider string         `json:"source_provider,omitempty"`
	ProviderRef    string         `json:"provider_ref,omitempty"`
	SourceTaskID   string         `json:"source_task_id,omitempty"`
	Metadata       map[string]any `json:"metadata"`
	CreatedAt      string         `json:"created_at"`
	ThumbnailURL   string         `json:"thumbnail_url"`
	FileURL        string         `json:"file_url"`
}

type CreateAssetOpts struct {
	Kind           string
	MimeType       string
	SourceProvider string
	ProviderRef    string
	SourceTaskID   string
	Metadata       map[string]any
}

type AssetStore interface {
	CreateFromFile(src string, opts CreateAssetOpts) (*FilmAsset, error)
	Get(id string) (*FilmAsset, error)
	ResolvePath(id string) (string, error)
	List(kind string, limit, offset int) ([]*FilmAsset, error)
	FindByProviderRef(providerID, ref string) (*FilmAsset, error)
	Delete(id string) (bool, error)
	// Archive moves an asset's files into destDir and removes its index row.
	Archive(id, destDir string) (string, error)
}

type EpisodeSummary struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	SeriesID      string `json:"series_id,omitempty"`
	SeasonNumber  int    `json:"season_number"`
	EpisodeNumber int    `json:"episode_number"`
	ShotCount     int    `json:"shot_count"`
	SegmentCount  int    `json:"segment_count"`
	// HasFinal is retained for API compatibility: it means a render exists.
	// ProductionStatus is the authoritative workflow/final-review summary.
	HasFinal         bool   `json:"has_final"`
	ProductionStatus string `json:"production_status"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

type EpisodeDetail struct {
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	SeriesID      string         `json:"series_id,omitempty"`
	SeasonNumber  int            `json:"season_number"`
	EpisodeNumber int            `json:"episode_number"`
	State         map[string]any `json:"state"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
}

type EpisodeStore interface {
	List(limit int) ([]EpisodeSummary, error)
	Get(id string) (*EpisodeDetail, error)
	Create(title string, state map[string]any) (*EpisodeDetail, error)
	Update(id string, title *string, state map[string]any) (*EpisodeDetail, error)
	Renumber(id string, episodeNumber int) (*EpisodeDetail, error)
	Delete(id string) (bool, error)
}

type SeriesSummary struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	EpisodeCount int    `json:"episode_count"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

type SeriesDetail struct {
	ID        string         `json:"id"`
	Title     string         `json:"title"`
	State     map[string]any `json:"state"`
	CreatedAt string         `json:"created_at"`
	UpdatedAt string         `json:"updated_at"`
}

type SeriesEpisodeSummary struct {
	SeriesID         string `json:"series_id"`
	EpisodeID        string `json:"episode_id"`
	SeasonNumber     int    `json:"season_number"`
	EpisodeNumber    int    `json:"episode_number"`
	Title            string `json:"title"`
	ChapterTitle     string `json:"chapter_title,omitempty"`
	ShotCount        int    `json:"shot_count"`
	SegmentCount     int    `json:"segment_count"`
	HasFinal         bool   `json:"has_final"`
	ProductionStatus string `json:"production_status"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

type SeriesStore interface {
	List(limit int) ([]SeriesSummary, error)
	Get(id string) (*SeriesDetail, error)
	Create(title string, state map[string]any) (*SeriesDetail, error)
	Update(id string, title *string, state map[string]any) (*SeriesDetail, error)
	Delete(id string) (bool, error)
	ListEpisodes(seriesID string) ([]SeriesEpisodeSummary, error)
	FindSeriesByEpisode(episodeID string) (*SeriesDetail, *SeriesEpisodeSummary, error)
	NextEpisodeNumber(seriesID string, seasonNumber int) (int, error)
	AssetReferenced(assetID string) (bool, string, error)
}

type ActivityEvent struct {
	ID         string         `json:"id"`
	EpisodeID  string         `json:"episode_id"`
	Category   string         `json:"category"`
	EventType  string         `json:"event_type"`
	Phase      string         `json:"phase"`
	Status     string         `json:"status"`
	Summary    string         `json:"summary"`
	TaskID     any            `json:"task_id"`
	ParseRunID any            `json:"parse_run_id"`
	ShotID     string         `json:"shot_id"`
	Detail     map[string]any `json:"detail"`
	CreatedAt  string         `json:"created_at"`
}

// ModelCall is one actual provider request. Media calls may finish later; their
// terminal status is reconciled from the tracked generation task when listed.
type ModelCall struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Operation    string `json:"operation"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	SeriesID     string `json:"series_id,omitempty"`
	EpisodeID    string `json:"episode_id,omitempty"`
	EpisodeTitle string `json:"episode_title,omitempty"`
	SeriesTitle  string `json:"series_title,omitempty"`
	TaskID       string `json:"task_id,omitempty"`
	JobID        string `json:"job_id,omitempty"`
	// RunID groups the internal multi-round calls of one pipeline execution
	// (one script parse, one repair preview). The log page aggregates a run and
	// expands it back into these calls, so a run must never be inferred from
	// timestamps when the pipeline did stamp it.
	RunID string `json:"run_id,omitempty"`
	// Step is the stage/pass that issued the call (story_scenes, direction_review,
	// repair_<artifact>), Attempt is its retry number inside that pass.
	Step         string `json:"step,omitempty"`
	Attempt      int    `json:"attempt,omitempty"`
	Status       string `json:"status"`
	DurationMS   int64  `json:"duration_ms"`
	InputTokens  int    `json:"input_tokens,omitempty"`
	OutputTokens int    `json:"output_tokens,omitempty"`
	// CacheReadTokens / CacheCreationTokens come from LLM provider usage only.
	CacheReadTokens     int            `json:"cache_read_tokens,omitempty"`
	CacheCreationTokens int            `json:"cache_creation_tokens,omitempty"`
	Error               string         `json:"error,omitempty"`
	Request             map[string]any `json:"request,omitempty"`
	Response            map[string]any `json:"response,omitempty"`
	CreatedAt           string         `json:"created_at"`
	UpdatedAt           string         `json:"updated_at"`
}

type ModelCallFilter struct {
	Kind   string
	Status string
	Model  string
	JobID  string
	RunID  string
	Limit  int
	Offset int
}

type ModelCallStore interface {
	Append(call ModelCall) (*ModelCall, error)
	List(f ModelCallFilter) ([]ModelCall, error)
	Get(id string) (*ModelCall, error)
	// UpdateStatus persists a terminal/native status so listings never invent
	// progress that is not in the database.
	UpdateStatus(id, status, errorMessage string, response map[string]any, durationMS int64) error
	// LinkJobByTaskID attaches the newest call for a provider task to its Job.
	LinkJobByTaskID(taskID, jobID string) error
}

type ActivityFilter struct {
	Limit      int
	Offset     int
	Category   string
	Phase      string
	EventType  string
	ParseRunID string
	TaskID     string
	ShotID     string
}

type ActivityStore interface {
	Append(ev ActivityEvent) (*ActivityEvent, error)
	List(episodeID string, f ActivityFilter) ([]ActivityEvent, error)
	Count(episodeID string, f ActivityFilter) (int, error)
	GetParseRun(episodeID, parseRunID string) (map[string]any, error)
}
