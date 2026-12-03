package sqlite

import (
	"database/sql"
	"fmt"
	"sync"

	_ "modernc.org/sqlite"
)

type DB struct {
	SQL  *sql.DB
	mu   sync.Mutex
	path string
}

func Open(path string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	d := &DB{SQL: sqlDB, path: path}
	if err := d.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return d, nil
}

func (d *DB) Close() error { return d.SQL.Close() }

func (d *DB) migrate() error {
	_, err := d.SQL.Exec(`
CREATE TABLE IF NOT EXISTS film_assets (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    file_path TEXT NOT NULL,
    thumbnail_path TEXT,
    source_provider TEXT,
    provider_ref TEXT,
    source_task_id TEXT,
    metadata TEXT,
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_film_assets_kind ON film_assets(kind);
CREATE INDEX IF NOT EXISTS idx_film_assets_created ON film_assets(created_at);
CREATE INDEX IF NOT EXISTS idx_film_assets_provider_ref ON film_assets(source_provider, provider_ref);

CREATE TABLE IF NOT EXISTS long_video_projects (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    state_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_long_video_projects_updated ON long_video_projects(updated_at);

CREATE TABLE IF NOT EXISTS long_video_project_activity (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL,
    category TEXT NOT NULL,
    event_type TEXT NOT NULL,
    phase TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL DEFAULT '',
    task_id TEXT,
    parse_run_id TEXT,
    shot_id TEXT NOT NULL DEFAULT '',
    detail_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_lvp_activity_project_created ON long_video_project_activity(project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_lvp_activity_task ON long_video_project_activity(task_id);
CREATE INDEX IF NOT EXISTS idx_lvp_activity_parse_run ON long_video_project_activity(parse_run_id, created_at ASC);
CREATE INDEX IF NOT EXISTS idx_lvp_activity_category ON long_video_project_activity(project_id, category, created_at DESC);

CREATE TABLE IF NOT EXISTS film_model_calls (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    operation TEXT NOT NULL DEFAULT '',
    provider TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    project_id TEXT NOT NULL DEFAULT '',
    task_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT '',
    duration_ms INTEGER NOT NULL DEFAULT 0,
    input_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    request_json TEXT NOT NULL DEFAULT '{}',
    response_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_film_model_calls_created ON film_model_calls(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_film_model_calls_task ON film_model_calls(task_id);
CREATE INDEX IF NOT EXISTS idx_film_model_calls_project ON film_model_calls(project_id, created_at DESC);

CREATE TABLE IF NOT EXISTS film_series (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    state_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_film_series_updated ON film_series(updated_at);

CREATE TABLE IF NOT EXISTS film_series_episodes (
    series_id TEXT NOT NULL,
    episode_project_id TEXT NOT NULL,
    season_number INTEGER NOT NULL DEFAULT 1,
    episode_number INTEGER NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (series_id, episode_project_id),
    UNIQUE (series_id, season_number, episode_number)
);
CREATE INDEX IF NOT EXISTS idx_film_series_episodes_series ON film_series_episodes(series_id, season_number, episode_number);
CREATE INDEX IF NOT EXISTS idx_film_series_episodes_project ON film_series_episodes(episode_project_id);

-- v4: SQLite stores indexes, workflow state, pointers and revisions only.
-- Content bodies live exclusively in artifacts/v4 files.
CREATE TABLE IF NOT EXISTS film_v4_aggregates (
    kind TEXT NOT NULL,
    id TEXT NOT NULL,
    series_id TEXT NOT NULL DEFAULT '',
    episode_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    revision INTEGER NOT NULL DEFAULT 1,
    active_version TEXT NOT NULL DEFAULT '',
    active_hash TEXT NOT NULL DEFAULT '',
    state_json TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (kind, id)
);
CREATE INDEX IF NOT EXISTS idx_v4_aggregates_series ON film_v4_aggregates(kind, series_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_v4_aggregates_episode ON film_v4_aggregates(kind, episode_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS film_v4_approvals (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    series_id TEXT NOT NULL DEFAULT '',
    episode_id TEXT NOT NULL DEFAULT '',
    aggregate_kind TEXT NOT NULL,
    aggregate_id TEXT NOT NULL,
    version TEXT NOT NULL,
    hash TEXT NOT NULL,
    decision TEXT NOT NULL,
    approved_by TEXT NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_v4_approvals_target ON film_v4_approvals(aggregate_kind, aggregate_id, created_at DESC);

CREATE TABLE IF NOT EXISTS film_v4_lineage (
    id TEXT PRIMARY KEY,
    series_id TEXT NOT NULL,
    from_kind TEXT NOT NULL,
    from_id TEXT NOT NULL,
    from_version TEXT NOT NULL,
    from_hash TEXT NOT NULL,
    to_kind TEXT NOT NULL,
    to_id TEXT NOT NULL,
    to_version TEXT NOT NULL,
    to_hash TEXT NOT NULL,
    relation TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_v4_lineage_from ON film_v4_lineage(series_id, from_kind, from_id, from_version);
CREATE INDEX IF NOT EXISTS idx_v4_lineage_to ON film_v4_lineage(series_id, to_kind, to_id, to_version);

CREATE TABLE IF NOT EXISTS film_v4_artifact_index (
    series_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    artifact_id TEXT NOT NULL,
    version TEXT NOT NULL,
    hash TEXT NOT NULL,
    relative_path TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (series_id, kind, artifact_id, version)
);
CREATE INDEX IF NOT EXISTS idx_v4_artifact_hash ON film_v4_artifact_index(hash);

CREATE TABLE IF NOT EXISTS film_v4_artifact_current (
    series_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    artifact_id TEXT NOT NULL,
    version TEXT NOT NULL,
    hash TEXT NOT NULL,
    published_at TEXT NOT NULL,
    PRIMARY KEY (series_id, kind, artifact_id)
);

`)
	if err != nil {
		return err
	}
	return nil
}
