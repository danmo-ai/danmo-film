use std::path::PathBuf;

use rusqlite::{params, Connection};
use serde_json::{json, Value};

use crate::paths::film_db;

pub struct FilmAsset {
    pub id: String,
    pub kind: String,
    pub mime_type: String,
    pub file_path: String,
    pub thumbnail_path: String,
    pub source_provider: String,
    pub provider_ref: String,
    pub source_task_id: String,
    pub metadata: Value,
    pub created_at: String,
}

impl FilmAsset {
    pub fn to_json(&self) -> Value {
        json!({
            "id": self.id,
            "kind": self.kind,
            "mime_type": self.mime_type,
            "file_path": self.file_path,
            "file_url": format!("/api/assets/{}/file", self.id),
            "thumbnail_url": format!("/api/assets/{}/thumbnail", self.id),
            "source_provider": self.source_provider,
            "provider_ref": self.provider_ref,
            "source_task_id": self.source_task_id,
            "metadata": self.metadata,
            "created_at": self.created_at,
        })
    }
}

pub fn list(kind: &str, limit: i64, offset: i64) -> Result<(Vec<FilmAsset>, i64), String> {
    let conn = open()?;
    let total: i64 = if kind.is_empty() {
        conn.query_row("SELECT COUNT(*) FROM film_assets", [], |row| row.get(0))
    } else {
        conn.query_row(
            "SELECT COUNT(*) FROM film_assets WHERE kind = ?1",
            params![kind],
            |row| row.get(0),
        )
    }
    .map_err(|error| error.to_string())?;
    let mut stmt = if kind.is_empty() {
        conn.prepare(
            "SELECT id, kind, mime_type, file_path, COALESCE(thumbnail_path, ''), COALESCE(source_provider, ''), COALESCE(provider_ref, ''), COALESCE(source_task_id, ''), COALESCE(metadata, '{}'), created_at FROM film_assets ORDER BY created_at DESC LIMIT ?1 OFFSET ?2",
        )
    } else {
        conn.prepare(
            "SELECT id, kind, mime_type, file_path, COALESCE(thumbnail_path, ''), COALESCE(source_provider, ''), COALESCE(provider_ref, ''), COALESCE(source_task_id, ''), COALESCE(metadata, '{}'), created_at FROM film_assets WHERE kind = ?3 ORDER BY created_at DESC LIMIT ?1 OFFSET ?2",
        )
    }
    .map_err(|error| error.to_string())?;
    let mut rows = if kind.is_empty() {
        stmt.query(params![limit, offset])
            .map_err(|error| error.to_string())?
    } else {
        stmt.query(params![limit, offset, kind])
            .map_err(|error| error.to_string())?
    };
    let mut out = Vec::new();
    while let Some(row) = rows.next().map_err(|error| error.to_string())? {
        out.push(read_row(row)?);
    }
    Ok((out, total))
}

pub fn get(id: &str) -> Result<Option<FilmAsset>, String> {
    let conn = open()?;
    let mut stmt = conn
        .prepare(
            "SELECT id, kind, mime_type, file_path, COALESCE(thumbnail_path, ''), COALESCE(source_provider, ''), COALESCE(provider_ref, ''), COALESCE(source_task_id, ''), COALESCE(metadata, '{}'), created_at FROM film_assets WHERE id = ?1",
        )
        .map_err(|error| error.to_string())?;
    let mut rows = stmt.query(params![id]).map_err(|error| error.to_string())?;
    if let Some(row) = rows.next().map_err(|error| error.to_string())? {
        return Ok(Some(read_row(row)?));
    }
    Ok(None)
}

pub fn resolved_path(asset: &FilmAsset) -> PathBuf {
    PathBuf::from(&asset.file_path)
}

pub fn create_from_bytes(
    kind: &str,
    mime: &str,
    provider: &str,
    bytes: &[u8],
) -> Result<String, String> {
    create_from_bytes_with_metadata(kind, mime, provider, bytes, json!({}))
}

pub fn create_from_bytes_with_metadata(
    kind: &str,
    mime: &str,
    provider: &str,
    bytes: &[u8],
    metadata: Value,
) -> Result<String, String> {
    let id = format!("fas_{}", &crate::library::sha256_hex(bytes)[..24]);
    if get(&id)?.is_some() {
        if metadata.as_object().is_some_and(|row| !row.is_empty()) {
            set_metadata(&id, &metadata)?;
        }
        return Ok(id);
    }
    let ext = match mime {
        "video/mp4" => "mp4",
        "audio/wav" | "audio/x-wav" => "wav",
        "audio/mpeg" => "mp3",
        "image/jpeg" => "jpg",
        "image/webp" => "webp",
        _ => "png",
    };
    let root = crate::paths::assets_root();
    std::fs::create_dir_all(&root).map_err(|error| error.to_string())?;
    let path = root.join(format!("{id}.{ext}"));
    std::fs::write(&path, bytes).map_err(|error| error.to_string())?;
    let conn = open()?;
    conn.execute(
        "INSERT INTO film_assets (id, kind, mime_type, file_path, thumbnail_path, source_provider, provider_ref, source_task_id, metadata, created_at) VALUES (?1, ?2, ?3, ?4, '', ?5, '', '', ?6, ?7)",
        params![
            id,
            kind,
            mime,
            path.to_string_lossy(),
            provider,
            metadata.to_string(),
            crate::library::now_stamp()
        ],
    )
    .map_err(|error| error.to_string())?;
    Ok(id)
}

pub fn set_metadata(id: &str, metadata: &Value) -> Result<(), String> {
    let conn = open()?;
    conn.execute(
        "UPDATE film_assets SET metadata = ?1 WHERE id = ?2",
        params![metadata.to_string(), id],
    )
    .map_err(|error| error.to_string())?;
    Ok(())
}

pub fn delete(id: &str) -> Result<(), String> {
    let Some(asset) = get(id)? else {
        return Err(format!("asset not found: {id}"));
    };
    let conn = open()?;
    conn.execute("DELETE FROM film_assets WHERE id = ?1", params![id])
        .map_err(|error| error.to_string())?;
    let path = PathBuf::from(&asset.file_path);
    if path.starts_with(crate::paths::assets_root()) {
        let _ = std::fs::remove_file(path);
    }
    Ok(())
}

const SCHEMA: &str = "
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
";

fn open() -> Result<Connection, String> {
    let path = film_db();
    if let Some(dir) = path.parent() {
        std::fs::create_dir_all(dir).map_err(|error| error.to_string())?;
    }
    let conn = Connection::open(path).map_err(|error| error.to_string())?;
    conn.execute_batch(SCHEMA)
        .map_err(|error| error.to_string())?;
    Ok(conn)
}

fn read_row(row: &rusqlite::Row<'_>) -> Result<FilmAsset, String> {
    let metadata_raw: String = row.get(8).map_err(|error| error.to_string())?;
    let metadata = serde_json::from_str(&metadata_raw).unwrap_or(json!({}));
    Ok(FilmAsset {
        id: row.get(0).map_err(|error| error.to_string())?,
        kind: row.get(1).map_err(|error| error.to_string())?,
        mime_type: row.get(2).map_err(|error| error.to_string())?,
        file_path: row.get(3).map_err(|error| error.to_string())?,
        thumbnail_path: row.get(4).map_err(|error| error.to_string())?,
        source_provider: row.get(5).map_err(|error| error.to_string())?,
        provider_ref: row.get(6).map_err(|error| error.to_string())?,
        source_task_id: row.get(7).map_err(|error| error.to_string())?,
        metadata,
        created_at: row.get(9).map_err(|error| error.to_string())?,
    })
}
