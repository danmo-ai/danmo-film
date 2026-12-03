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
}

type ProjectSummary struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	SchemaVersion int    `json:"schema_version"`
	Incompatible  bool   `json:"incompatible"`
	ShotCount     int    `json:"shot_count"`
	SegmentCount  int    `json:"segment_count"`
	HasFinal      bool   `json:"has_final"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

type ProjectDetail struct {
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	SchemaVersion int            `json:"schema_version"`
	Incompatible  bool           `json:"incompatible"`
	State         map[string]any `json:"state"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
}

type ProjectStore interface {
	List(limit int) ([]ProjectSummary, error)
	Get(id string) (*ProjectDetail, error)
	Create(title string, state map[string]any) (*ProjectDetail, error)
	Update(id string, title *string, state map[string]any) (*ProjectDetail, error)
	Delete(id string) (bool, error)
}

type SeriesSummary struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	SchemaVersion int    `json:"schema_version"`
	Incompatible  bool   `json:"incompatible"`
	EpisodeCount  int    `json:"episode_count"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

type SeriesDetail struct {
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	SchemaVersion int            `json:"schema_version"`
	Incompatible  bool           `json:"incompatible"`
	State         map[string]any `json:"state"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
}

type SeriesEpisodeSummary struct {
	SeriesID         string `json:"series_id"`
	EpisodeProjectID string `json:"episode_project_id"`
	SeasonNumber     int    `json:"season_number"`
	EpisodeNumber    int    `json:"episode_number"`
	Title            string `json:"title"`
	Incompatible     bool   `json:"incompatible"`
	ShotCount        int    `json:"shot_count"`
	SegmentCount     int    `json:"segment_count"`
	HasFinal         bool   `json:"has_final"`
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
	AddEpisode(seriesID, projectID, title string, seasonNumber, episodeNumber int) (*SeriesEpisodeSummary, error)
	UpdateEpisodeTitle(seriesID, projectID, title string) (*SeriesEpisodeSummary, error)
	RemoveEpisode(seriesID, projectID string) (bool, error)
	FindSeriesByEpisode(projectID string) (*SeriesDetail, *SeriesEpisodeSummary, error)
	NextEpisodeNumber(seriesID string, seasonNumber int) (int, error)
	AssetReferenced(assetID string) (bool, string, error)
}

type ActivityEvent struct {
	ID         string         `json:"id"`
	ProjectID  string         `json:"project_id"`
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
	ID           string         `json:"id"`
	Kind         string         `json:"kind"`
	Operation    string         `json:"operation"`
	Provider     string         `json:"provider"`
	Model        string         `json:"model"`
	ProjectID    string         `json:"project_id,omitempty"`
	ProjectTitle string         `json:"project_title,omitempty"`
	TaskID       string         `json:"task_id,omitempty"`
	Status       string         `json:"status"`
	DurationMS   int64          `json:"duration_ms"`
	InputTokens  int            `json:"input_tokens,omitempty"`
	OutputTokens int            `json:"output_tokens,omitempty"`
	Error        string         `json:"error,omitempty"`
	Request      map[string]any `json:"request,omitempty"`
	Response     map[string]any `json:"response,omitempty"`
	CreatedAt    string         `json:"created_at"`
	UpdatedAt    string         `json:"updated_at"`
}

type ModelCallFilter struct {
	Kind   string
	Status string
	Model  string
	Limit  int
	Offset int
}

type ModelCallStore interface {
	Append(call ModelCall) (*ModelCall, error)
	List(f ModelCallFilter) ([]ModelCall, error)
	Get(id string) (*ModelCall, error)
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
	List(projectID string, f ActivityFilter) ([]ActivityEvent, error)
	ListGeneration(f ActivityFilter) ([]ActivityEvent, error)
	ListAll(f ActivityFilter) ([]ActivityEvent, error)
	Count(projectID string, f ActivityFilter) (int, error)
	GetParseRun(projectID, parseRunID string) (map[string]any, error)
}
