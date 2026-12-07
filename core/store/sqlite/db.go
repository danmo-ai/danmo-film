package sqlite

import (
	"database/sql"
	"fmt"
	"sync"

	_ "modernc.org/sqlite"
)

// DB now owns only the asset index. Series, episodes, production records,
// activity and jobs live in local files under <workspace>/library and
// <workspace>/logs.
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
`)
	return err
}
