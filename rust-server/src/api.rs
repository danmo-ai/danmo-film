use std::sync::Arc;

use axum::{
    body::Body,
    extract::{Multipart, Path, Query, State},
    http::{header, HeaderMap, HeaderValue, StatusCode},
    response::{
        sse::{Event, KeepAlive, Sse},
        IntoResponse, Response,
    },
    Json,
};
use futures_core::stream::Stream;
use serde::Deserialize;
use serde_json::{json, Value};
use std::convert::Infallible;

use crate::{
    assets, authoring,
    catalog::{
        cached_provider_document, film_vendor_map, local_make_provider, CatalogError, ModelCatalog,
    },
    catalogs, edits, edl, film_settings,
    gate::{run_story_gate, StoryGateRequest},
    gate_stages::{compile_spatial, run_direction_gate, run_media_gate},
    generation,
    jobs::JobStore,
    library, logs, media_runtime, normalize, novel,
    paths::{assets_root, film_db, settings_file, user_data_dir, workspace_dir},
    production, repair,
    templates::{instantiate, list_templates, load_template_by_id, template_source},
    voices, workbench,
};

#[derive(Clone)]
pub struct AppState {
    pub catalog: ModelCatalog,
    pub jobs: JobStore,
}

pub fn fail(status: StatusCode, error: impl ToString) -> (StatusCode, Json<Value>) {
    (status, Json(json!({ "detail": error.to_string() })))
}

pub async fn health() -> Json<Value> {
    Json(json!({
        "ok": true,
        "product": "danmo-film",
        "runtime": "rust",
        "user_data_dir": user_data_dir(),
        "workspace_dir": workspace_dir(),
    }))
}

pub async fn get_settings() -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    film_settings::public_view()
        .map(Json)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))
}

pub async fn put_settings(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    film_settings::save_incoming(body)
        .map(|_| json!({"success": true}))
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn llm_models() -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let items = film_settings::enabled_llm_models()
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?;
    Ok(Json(json!({
        "items": items,
        "default_model": film_settings::llm_default_model(),
    })))
}

#[derive(Debug, Deserialize)]
pub struct RefreshModelsBody {
    #[serde(default)]
    provider_id: String,
    #[serde(default)]
    media: String,
    #[serde(default)]
    base_url: String,
    #[serde(default)]
    media_base_url: String,
    #[serde(default)]
    api_key: String,
    #[serde(default)]
    film_vendor: String,
}

pub async fn refresh_models(
    Json(body): Json<RefreshModelsBody>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let media = if body.media.trim().is_empty() {
        "chat"
    } else {
        body.media.trim()
    };
    let mut vendor = body.film_vendor;
    let mut base = if media == "chat" {
        body.base_url.clone()
    } else {
        first_url(&body.media_base_url, &body.base_url)
    };
    let mut key = body.api_key;
    if !body.provider_id.trim().is_empty() {
        if let Ok((saved_vendor, saved_base, saved_media, saved_key)) =
            film_settings::connection_for_refresh(&body.provider_id)
        {
            if vendor.trim().is_empty() {
                vendor = saved_vendor;
            }
            if base.trim().is_empty() {
                base = if media == "chat" {
                    saved_base
                } else {
                    first_url(&saved_media, &saved_base)
                };
            }
            if key.trim().is_empty() || key == "********" {
                key = saved_key;
            }
        }
    }
    if base.trim().is_empty() {
        return Err(fail(StatusCode::BAD_REQUEST, "base_url is required"));
    }
    let rows = live_model_list(&vendor, &base, &key, media)
        .await
        .map_err(|error| fail(StatusCode::BAD_GATEWAY, error))?;
    let items = rows
        .into_iter()
        .map(|row| {
            json!({
                "id": row.get("id").cloned().unwrap_or(Value::Null),
                "label": row.get("label").cloned().unwrap_or(Value::Null),
            })
        })
        .collect::<Vec<_>>();
    Ok(Json(json!({ "items": items })))
}

fn first_url(primary: &str, fallback: &str) -> String {
    if primary.trim().is_empty() {
        fallback.to_string()
    } else {
        primary.to_string()
    }
}

async fn live_model_list(
    vendor: &str,
    base_url: &str,
    api_key: &str,
    media: &str,
) -> Result<Vec<Value>, String> {
    let base = base_url.trim_end_matches('/');
    let url = if vendor == "danmo-make" {
        let make_media = if media == "speech" { "audio" } else { media };
        format!("{base}/api/models?installed=true&media={make_media}")
    } else if base.contains("token-plan.") {
        format!(
            "{}/compatible-mode/v1/models",
            base.trim_end_matches("/compatible-mode/v1")
        )
    } else if vendor == "dashscope" {
        format!("{base}/compatible-mode/v1/models")
    } else {
        format!("{base}/models")
    };
    let client = reqwest::Client::new();
    let mut request = client.get(&url);
    if !api_key.trim().is_empty() {
        request = request.bearer_auth(api_key);
    }
    let response = request.send().await.map_err(|error| error.to_string())?;
    if !response.status().is_success() {
        return Err(format!("model list failed: {}", response.status()));
    }
    let payload: Value = response.json().await.map_err(|error| error.to_string())?;
    Ok(parse_live_models(&payload, media))
}

fn parse_live_models(payload: &Value, media: &str) -> Vec<Value> {
    let rows = if let Some(items) = payload.get("data").and_then(Value::as_array) {
        items.clone()
    } else if let Some(items) = payload.get("items").and_then(Value::as_array) {
        items.clone()
    } else if let Some(items) = payload.get("models").and_then(Value::as_array) {
        items.clone()
    } else if let Some(models) = payload.get("models").and_then(Value::as_object) {
        models
            .iter()
            .map(|(id, row)| {
                let mut item = row.clone();
                if item
                    .get("id")
                    .and_then(Value::as_str)
                    .unwrap_or("")
                    .is_empty()
                {
                    item["id"] = json!(id);
                }
                item
            })
            .collect()
    } else if let Some(items) = payload.as_array() {
        items.clone()
    } else {
        Vec::new()
    };
    rows.into_iter()
        .filter_map(|row| {
            let id = row
                .get("id")
                .or_else(|| row.get("model"))
                .and_then(Value::as_str)?
                .to_string();
            let label = live_model_label(&row, &id);
            let mut item = row;
            item["id"] = json!(id);
            item["label"] = json!(label);
            if item
                .get("media")
                .and_then(Value::as_str)
                .unwrap_or("")
                .is_empty()
                && !media.is_empty()
            {
                item["media"] = json!(media);
            }
            Some(item)
        })
        .collect()
}

fn live_model_label(row: &Value, fallback: &str) -> String {
    if let Some(label) = row
        .get("label")
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|value| !value.is_empty())
    {
        return label.to_string();
    }
    match row.get("name") {
        Some(Value::String(name)) if !name.trim().is_empty() => name.trim().to_string(),
        Some(Value::Object(name)) => name
            .get("zh")
            .or_else(|| name.get("en"))
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|value| !value.is_empty())
            .unwrap_or(fallback)
            .to_string(),
        _ => fallback.to_string(),
    }
}

pub async fn providers_status() -> Json<Value> {
    let llm_ok = film_settings::default_llm().is_ok();
    Json(json!({
        "generation": {"provider_id": "rust-model-client", "health": {"ok": true}},
        "llm": {"provider_id": "rust-model-client", "available": llm_ok},
    }))
}

#[derive(Debug, Deserialize)]
pub struct ModelQuery {
    #[serde(default)]
    media: String,
    #[serde(default)]
    provider: String,
}

pub async fn list_models(
    Query(query): Query<ModelQuery>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let media = if query.media.is_empty() {
        "video"
    } else {
        query.media.as_str()
    };
    let mut items = if query.media.is_empty() {
        let mut all = film_settings::enabled_media_models("video").unwrap_or_default();
        all.extend(film_settings::enabled_media_models("image").unwrap_or_default());
        all.extend(film_settings::enabled_media_models("audio").unwrap_or_default());
        all
    } else {
        film_settings::enabled_media_models(media)
            .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?
    };
    if !query.provider.is_empty() {
        items.retain(|row| {
            row.get("provider_id").and_then(Value::as_str) == Some(query.provider.as_str())
        });
    }
    Ok(Json(json!({ "items": items })))
}

pub async fn registry() -> Json<Value> {
    Json(json!({ "models": {} }))
}

#[derive(Debug, Deserialize)]
pub struct LimitQuery {
    #[serde(default = "default_limit")]
    limit: usize,
    #[serde(default)]
    kind: String,
    #[serde(default)]
    offset: i64,
    #[serde(default)]
    episode_id: String,
    #[serde(default)]
    job_id: String,
    #[serde(default)]
    model: String,
    #[serde(default)]
    status: String,
    #[serde(default)]
    phase: String,
}

fn default_limit() -> usize {
    100
}

pub async fn list_series(
    Query(query): Query<LimitQuery>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let items = library::list_series(query.limit)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?;
    Ok(Json(json!({ "items": items })))
}

pub async fn get_series(
    Path(series_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    match library::get_series(&series_id)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?
    {
        Some(row) => Ok(Json(row)),
        None => Err(fail(StatusCode::NOT_FOUND, "series not found")),
    }
}

pub async fn create_series(
    Json(body): Json<Value>,
) -> Result<(StatusCode, Json<Value>), (StatusCode, Json<Value>)> {
    let title = body.get("title").and_then(Value::as_str).unwrap_or("");
    let state = body.get("state").cloned().unwrap_or(json!({}));
    let row = library::create_series(title, state)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))?;
    Ok((StatusCode::CREATED, Json(row)))
}

pub async fn update_series(
    Path(series_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let title = body
        .get("title")
        .and_then(Value::as_str)
        .map(str::to_string);
    let state = body.get("state").cloned();
    library::update_series(&series_id, title, state)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn promote_episode_entity(
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let result = library::promote_episode_entity(&episode_id, &body)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))?;
    let has_production = library::find_record("production_pipeline", &format!("prod_{episode_id}"))
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?
        .is_some();
    if has_production {
        crate::edits::reopen_blueprint(&episode_id)
            .map_err(|error| fail(StatusCode::CONFLICT, error))?;
    }
    Ok(Json(result))
}

pub async fn delete_series(
    Path(series_id): Path<String>,
) -> Result<StatusCode, (StatusCode, Json<Value>)> {
    library::delete_series(&series_id).map_err(|error| fail(StatusCode::BAD_REQUEST, error))?;
    Ok(StatusCode::NO_CONTENT)
}

pub async fn list_series_episodes(
    Path(series_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let items = library::list_series_episodes(&series_id)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?;
    Ok(Json(json!({ "items": items })))
}

pub async fn create_series_episode(
    Path(series_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<(StatusCode, Json<Value>), (StatusCode, Json<Value>)> {
    let title = body.get("title").and_then(Value::as_str).unwrap_or("");
    let season = body
        .get("season_number")
        .and_then(Value::as_i64)
        .unwrap_or(1);
    let row = library::create_series_episode(&series_id, title, season)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))?;
    Ok((StatusCode::CREATED, Json(row)))
}

pub async fn get_episode(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let file = library::find_episode(&episode_id)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?
        .ok_or_else(|| fail(StatusCode::NOT_FOUND, "long video episode not found"))?;
    Ok(Json(library::episode_detail(&file)))
}

pub async fn update_episode(
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let title = body
        .get("title")
        .and_then(Value::as_str)
        .map(str::to_string);
    let state = body.get("state").cloned();
    library::update_episode(&episode_id, title, state)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn list_assets(
    Query(query): Query<LimitQuery>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let (items, total) = assets::list(&query.kind, query.limit as i64, query.offset)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?;
    Ok(Json(json!({
        "items": items.iter().map(assets::FilmAsset::to_json).collect::<Vec<_>>(),
        "total": total,
    })))
}

pub async fn get_asset(
    Path(asset_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let asset = assets::get(&asset_id)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?
        .ok_or_else(|| {
            fail(
                StatusCode::NOT_FOUND,
                format!("asset not found: {asset_id}"),
            )
        })?;
    Ok(Json(asset.to_json()))
}

pub async fn asset_file(
    Path(asset_id): Path<String>,
    headers: HeaderMap,
) -> Result<Response, (StatusCode, Json<Value>)> {
    serve_asset(&asset_id, false, headers.get(header::RANGE)).await
}

pub async fn asset_thumb(
    Path(asset_id): Path<String>,
) -> Result<Response, (StatusCode, Json<Value>)> {
    serve_asset(&asset_id, true, None).await
}

async fn serve_asset(
    asset_id: &str,
    thumb: bool,
    range: Option<&HeaderValue>,
) -> Result<Response, (StatusCode, Json<Value>)> {
    let asset = assets::get(asset_id)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?
        .ok_or_else(|| {
            fail(
                StatusCode::NOT_FOUND,
                format!("asset not found: {asset_id}"),
            )
        })?;
    let path = if thumb
        && !asset.thumbnail_path.is_empty()
        && std::path::Path::new(&asset.thumbnail_path).exists()
    {
        asset.thumbnail_path.clone()
    } else {
        asset.file_path.clone()
    };
    let bytes = tokio::fs::read(&path)
        .await
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))?;
    let mime = if thumb && path.ends_with(".jpg") {
        "image/jpeg"
    } else if asset.mime_type.is_empty() {
        "application/octet-stream"
    } else {
        asset.mime_type.as_str()
    };
    Ok(ranged_response(bytes, mime, range))
}

/// Browsers can only seek audio and video that is served in byte ranges.
fn ranged_response(bytes: Vec<u8>, mime: &str, range: Option<&HeaderValue>) -> Response {
    let total = bytes.len();
    let builder = Response::builder()
        .header(header::CONTENT_TYPE, mime)
        .header(header::ACCEPT_RANGES, "bytes");
    let built = match range.and_then(|value| parse_range(value.to_str().ok()?, total)) {
        None => builder.status(StatusCode::OK).body(Body::from(bytes)),
        Some(Ok((start, end))) => builder
            .status(StatusCode::PARTIAL_CONTENT)
            .header(header::CONTENT_RANGE, format!("bytes {start}-{end}/{total}"))
            .body(Body::from(bytes[start..=end].to_vec())),
        Some(Err(())) => builder
            .status(StatusCode::RANGE_NOT_SATISFIABLE)
            .header(header::CONTENT_RANGE, format!("bytes */{total}"))
            .body(Body::empty()),
    };
    built.unwrap_or_else(|_| StatusCode::INTERNAL_SERVER_ERROR.into_response())
}

/// One `bytes=` range as inclusive offsets. `None` serves the whole file.
fn parse_range(value: &str, total: usize) -> Option<Result<(usize, usize), ()>> {
    let spec = value.strip_prefix("bytes=")?;
    if spec.contains(',') {
        return None;
    }
    let (start, end) = spec.split_once('-')?;
    let (start, end) = match (start.parse::<usize>(), end.parse::<usize>()) {
        (Ok(start), Ok(end)) => (start, end),
        (Ok(start), Err(_)) if end.is_empty() => (start, total.saturating_sub(1)),
        (Err(_), Ok(suffix)) if start.is_empty() => {
            (total.saturating_sub(suffix), total.saturating_sub(1))
        }
        _ => return None,
    };
    if start >= total || start > end {
        return Some(Err(()));
    }
    Some(Ok((start, end.min(total - 1))))
}

pub async fn production_get(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    production::production_snapshot(&episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))
}

pub async fn pipeline_get(
    Query(query): Query<LimitQuery>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    if query.episode_id.is_empty() {
        return Err(fail(StatusCode::BAD_REQUEST, "episode_id required"));
    }
    production::pipeline_response(&query.episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn artifact_inventory(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    production::artifact_inventory(&episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))
}

pub async fn media_candidates(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    production::media_candidates(&episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))
}

pub async fn spaces(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    production::scene_spaces(&episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))
}

pub async fn blueprint_review(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    production::blueprint_review(&episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn blueprint_approve(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    if let Ok(snap) = production::production_snapshot(&episode_id) {
        if snap.get("status").and_then(Value::as_str) == Some("blueprint_approved") {
            return Ok(Json(snap));
        }
    }
    production::approve_blueprint(&episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn accept_take(
    Path((episode_id, group_id)): Path<(String, String)>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let take_id = body.get("take_id").and_then(Value::as_str).unwrap_or("");
    production::accept_take(&episode_id, &group_id, take_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

#[derive(Deserialize, Default)]
pub struct PrevizHandoffQuery {
    pub output_size: Option<String>,
    #[allow(dead_code)]
    pub model_profile: Option<String>,
}

pub async fn previz_handoff(
    Path(episode_id): Path<String>,
    Query(query): Query<PrevizHandoffQuery>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    crate::previz_handoff::live(&episode_id, query.output_size.as_deref().unwrap_or(""))
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn previz_handoff_prepare(
    Path(episode_id): Path<String>,
    Query(query): Query<PrevizHandoffQuery>,
    body: Option<Json<Value>>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let body_size = body
        .as_ref()
        .and_then(|Json(value)| value.get("output_size").and_then(Value::as_str))
        .unwrap_or("");
    let output_size = if body_size.is_empty() {
        query.output_size.as_deref().unwrap_or("")
    } else {
        body_size
    };
    crate::previz_handoff::prepare(&episode_id, output_size)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn previz_run(
    State(state): State<Arc<AppState>>,
    Path((episode_id, group_id)): Path<(String, String)>,
    Json(body): Json<Value>,
) -> Result<(StatusCode, Json<Value>), (StatusCode, Json<Value>)> {
    let output_size = body
        .get("output_size")
        .and_then(Value::as_str)
        .unwrap_or("");
    let started = start_previz_job(&state, &episode_id, &group_id, output_size)?;
    Ok((StatusCode::ACCEPTED, Json(started)))
}

fn start_previz_job(
    state: &AppState,
    episode_id: &str,
    group_id: &str,
    output_size: &str,
) -> Result<Value, (StatusCode, Json<Value>)> {
    static STARTING: std::sync::Mutex<()> = std::sync::Mutex::new(());
    let series_id = crate::previz_job::episode_series_id(episode_id)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))?;
    let _starting = STARTING
        .lock()
        .unwrap_or_else(|poisoned| poisoned.into_inner());
    // A second click joins the render already under way.
    if let Some(job) = state.jobs.running("previz", episode_id, group_id) {
        return Ok(json!({"job_id": job["id"], "status": job["status"]}));
    }
    let job = state
        .jobs
        .create_scoped("previz", episode_id, &series_id, group_id, "");
    let job_id = job
        .get("id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    // Retry reruns the same group at the same size.
    state
        .jobs
        .set_request(&job_id, json!({ "output_size": output_size }), "");
    let jobs = state.jobs.clone();
    let (episode_id, group_id, output_size) = (
        episode_id.to_string(),
        group_id.to_string(),
        output_size.to_string(),
    );
    tokio::spawn(async move {
        crate::previz_job::run_previz_job(jobs, job_id, episode_id, group_id, output_size).await;
    });
    Ok(json!({
        "job_id": job.get("id").cloned().unwrap_or(json!("")),
        "status": "running",
    }))
}

pub async fn media_compile(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    media_runtime::compile_groups(&episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn blueprint_run(
    State(state): State<Arc<AppState>>,
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<(StatusCode, Json<Value>), (StatusCode, Json<Value>)> {
    start_authoring_job(&state, &episode_id, &body, false).await
}

pub async fn reparse_run(
    State(state): State<Arc<AppState>>,
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<(StatusCode, Json<Value>), (StatusCode, Json<Value>)> {
    start_authoring_job(&state, &episode_id, &body, true).await
}

async fn start_authoring_job(
    state: &AppState,
    episode_id: &str,
    body: &Value,
    force: bool,
) -> Result<(StatusCode, Json<Value>), (StatusCode, Json<Value>)> {
    let episode = library::find_episode(episode_id)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?
        .ok_or_else(|| fail(StatusCode::NOT_FOUND, "long video episode not found"))?;
    if let Some(script) = body.get("script_text").and_then(Value::as_str) {
        if !script.trim().is_empty() {
            authoring::store_script(episode_id, script)
                .map_err(|error| fail(StatusCode::BAD_REQUEST, error))?;
        }
    }
    library::ensure_production(episode_id).map_err(|error| fail(StatusCode::BAD_REQUEST, error))?;
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    let job = state.jobs.create("parse", episode_id, &series_id);
    let job_id = job
        .get("id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    let mut request = body.clone();
    if let Some(object) = request.as_object_mut() {
        // The episode remains the script SoR; job logs retain options, not a
        // second creative copy or a large previous-pipeline/roster payload.
        object.remove("script_text");
        object.remove("existing_pipeline");
        object.remove("existing_roster");
    }
    let model_profile = body
        .get("model")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    state.jobs.set_request(&job_id, request, &model_profile);
    let jobs = state.jobs.clone();
    let episode = episode_id.to_string();
    let author = force || !authoring::has_shots(episode_id);
    let options = authoring::AuthoringOptions::from_body(body);
    tokio::spawn(async move {
        authoring::run_blueprint_job(jobs, job_id.clone(), episode, author, options).await;
    });
    Ok((
        StatusCode::ACCEPTED,
        Json(json!({
            "job_id": job.get("id").cloned().unwrap_or(json!("")),
            "status": "running",
            "episode_id": episode_id,
        })),
    ))
}

pub async fn list_jobs(
    State(state): State<Arc<AppState>>,
    Query(query): Query<LimitQuery>,
) -> Json<Value> {
    let mut jobs = state
        .jobs
        .list(&query.episode_id, query.limit.max(1).max(500));
    if !query.kind.is_empty() {
        jobs.retain(|job| job.get("kind").and_then(Value::as_str) == Some(query.kind.as_str()));
    }
    if !query.phase.is_empty() {
        jobs.retain(|job| job.get("phase").and_then(Value::as_str) == Some(query.phase.as_str()));
    }
    if !query.status.is_empty() {
        jobs.retain(|job| job.get("status").and_then(Value::as_str) == Some(query.status.as_str()));
    }
    jobs.truncate(query.limit.max(1));
    logs::decorate_titles(&mut jobs);
    Json(json!({ "jobs": jobs }))
}

pub async fn get_job(
    State(state): State<Arc<AppState>>,
    Path(job_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    state
        .jobs
        .get(&job_id)
        .map(Json)
        .ok_or_else(|| fail(StatusCode::NOT_FOUND, "job not found"))
}

pub async fn list_worlds() -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let items =
        library::list_worlds().map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?;
    Ok(Json(json!({ "items": items })))
}

pub async fn world_sets(
    Path(world_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    crate::world_sets::sets(&world_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))
}

pub async fn world_proposal(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    crate::world_sets::proposal(&episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn confirm_world_proposal(
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let items = body
        .get("items")
        .and_then(Value::as_array)
        .ok_or_else(|| fail(StatusCode::BAD_REQUEST, "items required"))?;
    crate::world_sets::confirm(&episode_id, items)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn model_logs(Query(query): Query<LimitQuery>) -> Json<Value> {
    Json(
        json!({ "items": logs::model_calls(query.limit.max(1), &query.kind, &query.model, &query.status, &query.job_id) }),
    )
}

pub async fn activity(Path(episode_id): Path<String>) -> Json<Value> {
    let items = library::fold_jsonl(&workspace_dir().join("logs").join("activity.jsonl"));
    let filtered: Vec<Value> = items
        .into_iter()
        .filter(|row| row.get("episode_id").and_then(Value::as_str) == Some(episode_id.as_str()))
        .collect();
    Json(json!({ "items": filtered, "total": filtered.len() }))
}

pub async fn director_profiles() -> Json<Value> {
    Json(json!({
        "profiles": catalogs::director_profiles(),
        "visual_styles": catalogs::visual_styles(),
        "items": catalogs::director_profiles(),
    }))
}

#[derive(Debug, Deserialize)]
pub struct CatalogQuery {
    #[serde(default)]
    r#type: String,
    #[serde(default)]
    refresh: bool,
}

pub async fn list_providers(
    State(state): State<Arc<AppState>>,
    Query(query): Query<CatalogQuery>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let model_type = if query.r#type.trim().is_empty() {
        None
    } else {
        Some(query.r#type.as_str())
    };
    let mut providers = state
        .catalog
        .list_providers(query.refresh, model_type)
        .await
        .map_err(catalog_error)?;
    if matches!(model_type, None | Some("image" | "video" | "speech"))
        && !providers.iter().any(|provider| provider.id == "danmo-make")
    {
        providers.insert(0, local_make_provider());
    }
    Ok(Json(json!({
        "source": "models.dev/experimental/v2.0",
        "providers": providers
    })))
}

pub async fn provider_models(
    State(state): State<Arc<AppState>>,
    Path(id): Path<String>,
    Query(query): Query<CatalogQuery>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    if id == "danmo-make" {
        let model_type = if query.r#type.trim().is_empty() {
            None
        } else {
            Some(query.r#type.as_str())
        };
        let models = match cached_provider_document("danmo-make") {
            Ok(document) => crate::catalog::models_from_document(&document, model_type)
                .map_err(catalog_error)?,
            Err(_) => Vec::new(),
        };
        return Ok(Json(json!({
            "provider_id": id,
            "models": models,
            "live_refresh_required": true,
            "note": "danmo-make is not in models.dev; refresh writes the local catalog cache"
        })));
    }
    let model_type = if query.r#type.trim().is_empty() {
        None
    } else {
        Some(query.r#type.as_str())
    };
    let models = state
        .catalog
        .provider_models(&id, query.refresh, model_type)
        .await
        .map_err(catalog_error)?;
    Ok(Json(json!({
        "provider_id": id,
        "models": models,
        "defaults_enabled": false,
        "live_refresh_required": true
    })))
}

#[derive(Debug, Deserialize)]
pub struct FilmMapQuery {
    #[serde(default)]
    media: String,
}

pub async fn film_map(Path(id): Path<String>, Query(query): Query<FilmMapQuery>) -> Json<Value> {
    let media = if query.media.is_empty() {
        "chat"
    } else {
        query.media.as_str()
    };
    Json(json!(film_vendor_map(&id, media)))
}

pub async fn get_templates() -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let templates = list_templates(&template_source())
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?;
    Ok(Json(json!({ "templates": templates })))
}

pub async fn get_template(
    Path(id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let template = load_template_by_id(&template_source(), &id)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))?;
    Ok(Json(json!(template)))
}

pub async fn instantiate_template(
    Path(id): Path<String>,
    Json(replacements): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let template = load_template_by_id(&template_source(), &id)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))?;
    Ok(Json(json!({
        "template_id": template.template_id,
        "path": template.path,
        "artifact": instantiate(&template, &replacements)
    })))
}

pub async fn story_gate(Json(request): Json<StoryGateRequest>) -> Json<Value> {
    Json(json!(run_story_gate(&request)))
}

pub async fn direction_gate(Json(body): Json<Value>) -> Json<Value> {
    let pipeline = body.get("pipeline").cloned().unwrap_or(body.clone());
    let source = body
        .get("source_text")
        .and_then(Value::as_str)
        .unwrap_or("");
    let mut pipeline = pipeline;
    crate::gate_stages::fill_compiled_spatial(&mut pipeline);
    Json(json!(run_direction_gate(&pipeline, source)))
}

pub async fn settings_system() -> Json<Value> {
    Json(json!({
        "env_ready": true,
        "platform": std::env::consts::OS,
        "architecture": std::env::consts::ARCH,
        "runtime": "rust",
        "user_data_dir": user_data_dir(),
        "workspace_dir": workspace_dir(),
    }))
}

pub async fn workspace_paths() -> Json<Value> {
    Json(json!({
        "settings_file": settings_file(),
        "user_data_dir": user_data_dir(),
        "workspace_dir": workspace_dir(),
        "assets_root": assets_root(),
        "film_db": film_db(),
    }))
}

pub async fn adapters() -> Json<Value> {
    Json(json!({ "items": [] }))
}

pub async fn empty_items() -> Json<Value> {
    Json(json!({ "items": [] }))
}

pub async fn visual_styles() -> Json<Value> {
    Json(json!({ "items": catalogs::visual_styles() }))
}

pub async fn voice_presets() -> Json<Value> {
    Json(json!({ "items": catalogs::voice_presets() }))
}

#[derive(Debug, Deserialize)]
pub struct VoiceQuery {
    #[serde(default)]
    profile_id: String,
}

pub async fn list_voices(
    Query(query): Query<VoiceQuery>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    if query.profile_id.trim().is_empty() {
        return Err(fail(StatusCode::BAD_REQUEST, "profile_id required"));
    }
    let items = voices::list_voices(&query.profile_id)
        .await
        .map_err(|error| fail(StatusCode::BAD_GATEWAY, error))?;
    Ok(Json(json!({ "items": items })))
}

pub async fn list_episodes(
    Query(query): Query<LimitQuery>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let items = library::list_all_episodes(query.limit.max(1))
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?;
    Ok(Json(json!({ "items": items })))
}

pub async fn delete_episode(
    Path(episode_id): Path<String>,
) -> Result<StatusCode, (StatusCode, Json<Value>)> {
    library::delete_episode(&episode_id).map_err(|error| fail(StatusCode::BAD_REQUEST, error))?;
    Ok(StatusCode::NO_CONTENT)
}

pub async fn update_series_episode(
    Path((_series_id, episode_id)): Path<(String, String)>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let title = body
        .get("title")
        .and_then(Value::as_str)
        .map(str::to_string);
    library::update_series_episode(&episode_id, title)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn get_previz_world(
    Path(series_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    library::series_world(&series_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))
}

pub async fn put_previz_world(
    Path(series_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let world_id = body.get("world_id").and_then(Value::as_str).unwrap_or("");
    library::bind_series_world(&series_id, world_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn create_world(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let world_id = body.get("world_id").and_then(Value::as_str).unwrap_or("");
    library::create_world(world_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn upload_asset(
    mut multipart: Multipart,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let mut kind = String::new();
    let mut mime = String::from("application/octet-stream");
    let mut bytes = Vec::new();
    let mut metadata = json!({});
    while let Some(field) = multipart
        .next_field()
        .await
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))?
    {
        let name = field.name().unwrap_or("").to_string();
        if name == "kind" {
            kind = field.text().await.unwrap_or_default();
        } else if name == "metadata" {
            let text = field.text().await.unwrap_or_default();
            metadata = serde_json::from_str(&text).unwrap_or(json!({}));
        } else if name == "file" {
            if let Some(content_type) = field.content_type() {
                mime = content_type.to_string();
            }
            bytes = field
                .bytes()
                .await
                .map_err(|error| fail(StatusCode::BAD_REQUEST, error))?
                .to_vec();
        }
    }
    if bytes.is_empty() {
        return Err(fail(StatusCode::BAD_REQUEST, "file is required"));
    }
    if kind.is_empty() {
        kind = if mime.starts_with("video/") {
            "video".into()
        } else if mime.starts_with("audio/") {
            "audio".into()
        } else {
            "image".into()
        };
    }
    let id = assets::create_from_bytes_with_metadata(&kind, &mime, "film-upload", &bytes, metadata)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?;
    let asset = assets::get(&id)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))?
        .ok_or_else(|| fail(StatusCode::INTERNAL_SERVER_ERROR, "uploaded asset missing"))?;
    Ok(Json(asset.to_json()))
}

pub async fn delete_asset(
    Path(asset_id): Path<String>,
) -> Result<StatusCode, (StatusCode, Json<Value>)> {
    assets::delete(&asset_id).map_err(|error| fail(StatusCode::NOT_FOUND, error))?;
    Ok(StatusCode::NO_CONTENT)
}

pub async fn production_start(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let episode_id = body.get("episode_id").and_then(Value::as_str).unwrap_or("");
    if episode_id.is_empty() {
        return Err(fail(StatusCode::BAD_REQUEST, "episode_id required"));
    }
    library::ensure_production(episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn impact_report(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let snap = production::production_snapshot(&episode_id)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))?;
    Ok(Json(json!({
        "impact": {
            "production_id": snap.get("production_id").cloned().unwrap_or(json!("")),
            "episode_id": episode_id,
            "from_lock_ref": snap.get("story_lock_ref").cloned().unwrap_or(json!({})),
            "to_lock_ref": snap.get("story_lock_ref").cloned().unwrap_or(json!({})),
            "story_impact": "none",
            "scene_changes": [],
            "rerun_scene_ids": [],
            "reused_scene_ids": [],
            "affected_shot_ids": [],
            "invalidated_group_ids": [],
            "reusable_group_ids": [],
            "invalidated_take_ids": [],
            "reusable_take_ids": [],
            "stale_downstream": [],
            "created_at": library::now_stamp(),
        }
    })))
}

pub async fn bind_reference(
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<(StatusCode, Json<Value>), (StatusCode, Json<Value>)> {
    let bound = library::bind_reference(&episode_id, &body)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))?;
    Ok((StatusCode::CREATED, Json(bound)))
}

pub async fn media_preview(
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let output_size = body
        .get("output_size")
        .and_then(Value::as_str)
        .unwrap_or("");
    let model_profile = body
        .get("model_profile")
        .and_then(Value::as_str)
        .unwrap_or("");
    let style_anchor = body
        .get("style_anchor")
        .and_then(Value::as_str)
        .unwrap_or("");
    media_runtime::preview_groups(&episode_id, model_profile, output_size, style_anchor)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn media_submit(
    State(state): State<Arc<AppState>>,
    Path((episode_id, group_id)): Path<(String, String)>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let profile = body
        .get("model_profile")
        .and_then(Value::as_str)
        .unwrap_or("");
    let output_size = body
        .get("output_size")
        .and_then(Value::as_str)
        .unwrap_or("");
    let style_anchor = body
        .get("style_anchor")
        .and_then(Value::as_str)
        .unwrap_or("");
    generation::submit_group(
        &state.jobs,
        &episode_id,
        &group_id,
        profile,
        output_size,
        style_anchor,
    )
    .await
    .map(Json)
    .map_err(|error| fail(StatusCode::BAD_GATEWAY, error))
}

pub async fn media_ingest(
    Path((episode_id, group_id)): Path<(String, String)>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let board = production::media_candidates(&episode_id)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))?;
    let group = board
        .get("groups")
        .and_then(Value::as_array)
        .and_then(|rows| {
            rows.iter()
                .find(|row| row.get("group_id").and_then(Value::as_str) == Some(group_id.as_str()))
        })
        .cloned()
        .unwrap_or(json!({}));
    Ok(Json(json!({
        "status": group.get("status").cloned().unwrap_or(json!("")),
        "group_id": group_id,
        "takes": group.get("takes").cloned().unwrap_or(json!([])),
    })))
}

pub async fn bind_guide(
    Path((episode_id, group_id)): Path<(String, String)>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let asset_id = body.get("asset_id").and_then(Value::as_str).unwrap_or("");
    media_runtime::bind_guide(&episode_id, &group_id, asset_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn unbind_guide(
    Path((episode_id, group_id)): Path<(String, String)>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    media_runtime::unbind_guide(&episode_id, &group_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn edl_get(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    edl::timeline_status(&episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))
}

pub async fn edl_compile(
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    edl::compile_timeline(&episode_id, &body)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn edl_save(
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let timeline = body.get("timeline").cloned().unwrap_or(body);
    edl::save_timeline(&episode_id, &timeline)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn image_generation(
    State(state): State<Arc<AppState>>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    generation::submit_image(&state.jobs, &body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_GATEWAY, error))
}

pub async fn video_generation(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    Err(fail(
        StatusCode::BAD_REQUEST,
        format!("video generation is submitted per shot group, not as a raw clip: {body}"),
    ))
}

pub async fn audio_generation(
    State(state): State<Arc<AppState>>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    generation::submit_audio(&state.jobs, &body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_GATEWAY, error))
}

pub async fn cancel_job(
    State(state): State<Arc<AppState>>,
    Path(job_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    state
        .jobs
        .cancel(&job_id)
        .map(Json)
        .ok_or_else(|| fail(StatusCode::NOT_FOUND, "job not found"))
}

pub async fn stream_job(
    State(state): State<Arc<AppState>>,
    Path(job_id): Path<String>,
) -> Result<Sse<impl Stream<Item = Result<Event, Infallible>>>, (StatusCode, Json<Value>)> {
    let jobs = state.jobs.clone();
    if jobs.get(&job_id).is_none() {
        return Err(fail(StatusCode::NOT_FOUND, "job not found"));
    }
    let stream = async_stream(jobs, job_id);
    Ok(Sse::new(stream).keep_alive(KeepAlive::default()))
}

fn async_stream(jobs: JobStore, job_id: String) -> impl Stream<Item = Result<Event, Infallible>> {
    async_stream::stream! {
        loop {
            let Some(job) = jobs.get(&job_id) else { break };
            let status = job.get("status").and_then(Value::as_str).unwrap_or("").to_string();
            yield Ok(Event::default().event("status").data(job.to_string()));
            if matches!(status.as_str(), "completed" | "failed" | "cancelled") {
                let done = json!({
                    "status": status,
                    "error": job.get("error").cloned().unwrap_or(json!("")),
                    "asset_ids": job.pointer("/result/asset_ids").cloned().unwrap_or(json!([])),
                });
                yield Ok(Event::default().event("done").data(done.to_string()));
                break;
            }
            tokio::time::sleep(std::time::Duration::from_millis(500)).await;
        }
    }
}

pub async fn model_log_runs(Query(query): Query<LimitQuery>) -> Json<Value> {
    Json(json!({ "runs": logs::model_runs(query.limit.max(1), &query.job_id) }))
}

pub async fn model_log(
    Path(call_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    logs::model_call(&call_id)
        .map(Json)
        .ok_or_else(|| fail(StatusCode::NOT_FOUND, "model call not found"))
}

#[derive(Debug, Deserialize)]
pub struct ArtifactQuery {
    #[serde(default)]
    kind: String,
    #[serde(default)]
    series_id: String,
    #[serde(default)]
    artifact_id: String,
}

pub async fn load_artifact(
    Query(query): Query<ArtifactQuery>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let collection = match query.kind.as_str() {
        "timeline" => "timelines",
        "production.generation_package" => "generation-packages",
        other => other,
    };
    let path = workspace_dir()
        .join("library")
        .join("series")
        .join(&query.series_id)
        .join("artifacts")
        .join(collection)
        .join(format!("{}.json", query.artifact_id));
    if let Ok(row) = library::read_json(&path) {
        return Ok(Json(row));
    }
    novel::load_adaptation_artifact(&query.series_id, &query.kind, &query.artifact_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))
}

pub async fn media_gate(Json(body): Json<Value>) -> Json<Value> {
    let pipeline = body.get("pipeline").cloned().unwrap_or(body.clone());
    let groups = body
        .get("groups")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    Json(json!(run_media_gate(&pipeline, &groups)))
}

pub async fn compile_spatial_route(
    Json(mut body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let mut pipeline = body
        .get("pipeline")
        .cloned()
        .unwrap_or_else(|| body.clone());
    let result =
        compile_spatial(&mut pipeline).map_err(|error| fail(StatusCode::CONFLICT, error))?;
    body = json!({ "compile": result, "pipeline": pipeline });
    Ok(Json(body))
}

pub async fn edit_production_shot(
    Path((episode_id, shot_id)): Path<(String, String)>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    edits::edit_shot(&episode_id, &shot_id, &body)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn put_scene_staging(
    Path((episode_id, scene_id)): Path<(String, String)>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    edits::set_staging(&episode_id, &scene_id, &body)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn edit_parse_shot(
    Path(shot_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let episode_id = body.get("episode_id").and_then(Value::as_str).unwrap_or("");
    let edit = body.get("edit").cloned().unwrap_or(json!({}));
    if episode_id.is_empty() {
        return Err(fail(
            StatusCode::BAD_REQUEST,
            "episode_id and edit required",
        ));
    }
    edits::edit_shot_pipeline(episode_id, &shot_id, &edit)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn save_scene_space(
    Path((episode_id, location_id)): Path<(String, String)>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    edits::upsert_scene_space(&episode_id, &location_id, &body)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn bind_voice(
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    edits::bind_voice(&episode_id, &body)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn bind_music_bed(
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    edits::bind_music_bed(&episode_id, &body)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn media_review(
    Path((episode_id, group_id)): Path<(String, String)>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    edits::review_group(&episode_id, &group_id, "")
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn edl_render(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    tokio::task::spawn_blocking(move || edl::render_timeline(&episode_id))
        .await
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error.to_string()))?
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn edl_review(
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    edl::final_review(&episode_id, &body)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn script_normalize(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    normalize::normalize_script(&body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn novel_sources(
    Path(series_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::list_sources(&series_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))
}

pub async fn novel_aggregates(
    Path((series_id, kind)): Path<(String, String)>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::list_aggregates(&series_id, &kind)
        .map(Json)
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error))
}

pub async fn novel_candidate_script(
    Path(candidate_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::candidate_script(&candidate_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))
}

pub async fn retry_job(
    State(state): State<Arc<AppState>>,
    Path(job_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let job = state
        .jobs
        .get(&job_id)
        .ok_or_else(|| fail(StatusCode::NOT_FOUND, "job not found"))?;
    let text = |key: &str| job.get(key).and_then(Value::as_str).unwrap_or("");
    let kind = text("kind");
    // A paid media job is resubmitted from the workbench, where the preview,
    // still review and attempt limit apply.
    if kind != "parse" && kind != "previz" {
        return Err(fail(
            StatusCode::CONFLICT,
            format!("{kind} jobs cannot be retried; submit again from the workbench"),
        ));
    }
    let episode_id = text("episode_id");
    if episode_id.is_empty() {
        return Err(fail(StatusCode::CONFLICT, "job has no episode to retry"));
    }
    let request = job.get("request").cloned().unwrap_or_else(|| json!({}));
    if kind == "previz" {
        let output_size = request
            .get("output_size")
            .and_then(Value::as_str)
            .unwrap_or("");
        return start_previz_job(&state, episode_id, text("group_id"), output_size).map(Json);
    }
    let mut request = request;
    if let Some(object) = request.as_object_mut() {
        object.insert("resume".into(), json!(true));
    }
    let started = start_authoring_job(&state, episode_id, &request, true).await?;
    Ok(started.1)
}

pub async fn workspace_status() -> Json<Value> {
    Json(workbench::workspace_status())
}

pub async fn script_preview(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    workbench::process_preview(&body)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn script_process(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    workbench::process_episode(&body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn script_process_stream(Json(body): Json<Value>) -> Response {
    let stream = async_stream::stream! {
        yield Ok::<Event, Infallible>(Event::default().event("progress").data(json!({"stage":"blueprint","message":"Writing the blueprint"}).to_string()));
        match workbench::process_episode(&body).await {
            Ok(result) => {
                yield Ok(Event::default().event("checkpoint").data(result.to_string()));
                yield Ok(Event::default().event("result").data(result.to_string()));
            }
            Err(error) => {
                yield Ok(Event::default().event("error").data(json!({"error": error}).to_string()));
            }
        }
    };
    Sse::new(stream)
        .keep_alive(KeepAlive::default())
        .into_response()
}

pub async fn script_rerun(
    Path(_stage): Path<String>,
    Json(mut body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    if body.get("rerun_stage").is_none() {
        body["rerun_stage"] = json!("rerun");
    }
    workbench::process_episode(&body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn repair_request_preview(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let episode_id = body.get("episode_id").and_then(Value::as_str).unwrap_or("");
    let finding_ids = string_list(body.get("finding_ids"));
    let note = body.get("user_note").and_then(Value::as_str).unwrap_or("");
    repair::request_preview(episode_id, &finding_ids, note)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn repair_preview(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let episode_id = body.get("episode_id").and_then(Value::as_str).unwrap_or("");
    let finding_ids = string_list(body.get("finding_ids"));
    let note = body.get("user_note").and_then(Value::as_str).unwrap_or("");
    let model = body.get("model").and_then(Value::as_str).unwrap_or("");
    repair::preview(episode_id, &finding_ids, note, model)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn apply_patches(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let episode_id = body.get("episode_id").and_then(Value::as_str).unwrap_or("");
    let repair_run_id = body
        .get("repair_run_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    repair::apply(episode_id, repair_run_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn create_still(
    State(state): State<Arc<AppState>>,
    Path((episode_id, group_id)): Path<(String, String)>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    crate::stills::create(&state.jobs, &episode_id, &group_id, &body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn approve_stills(
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    crate::stills::approve(&episode_id, &body)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn render_animatic(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    tokio::task::spawn_blocking(move || crate::stills::animatic(&episode_id))
        .await
        .map_err(|error| fail(StatusCode::INTERNAL_SERVER_ERROR, error.to_string()))?
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn generate_dialogue_audio(
    State(state): State<Arc<AppState>>,
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    generation::generate_dialogue_audio(&state.jobs, &episode_id)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn delete_series_entity(
    Path(series_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    workbench::delete_series_entity(
        &series_id,
        body.get("kind").and_then(Value::as_str).unwrap_or(""),
        body.get("id").and_then(Value::as_str).unwrap_or(""),
        body.get("confirm_name")
            .and_then(Value::as_str)
            .unwrap_or(""),
    )
    .map(Json)
    .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn parse_run(
    Path((episode_id, parse_run_id)): Path<(String, String)>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    workbench::parse_run(&episode_id, &parse_run_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))
}

pub async fn extract_last_frame(
    Path(asset_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    workbench::extract_last_frame(&asset_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn crop_asset(
    Path(asset_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    workbench::crop_asset(
        &asset_id,
        body.get("x").and_then(Value::as_i64).unwrap_or(0),
        body.get("y").and_then(Value::as_i64).unwrap_or(0),
        body.get("width").and_then(Value::as_i64).unwrap_or(0),
        body.get("height").and_then(Value::as_i64).unwrap_or(0),
    )
    .map(Json)
    .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn asset_lineage(
    Path(asset_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    workbench::asset_lineage(&asset_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))
}

pub async fn assemble(Json(body): Json<Value>) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    workbench::assemble(&body)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn enhance_prompt(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    workbench::enhance_prompt(&body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_GATEWAY, error))
}

pub async fn create_episode(
    Json(body): Json<Value>,
) -> Result<(StatusCode, Json<Value>), (StatusCode, Json<Value>)> {
    workbench::create_standalone_episode(&body)
        .map(|row| (StatusCode::CREATED, Json(row)))
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn novel_import(
    Json(body): Json<Value>,
) -> Result<(StatusCode, Json<Value>), (StatusCode, Json<Value>)> {
    novel::import_source(&body)
        .map(|row| (StatusCode::CREATED, Json(row)))
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn novel_bible(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::extract_bible(&body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn novel_plan(Json(body): Json<Value>) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::build_plan(&body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn novel_approve_plan(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::approve_plan(&body)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn novel_candidate(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::generate_candidate(&body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn novel_audit(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::audit_candidate(&body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn novel_cross_audit(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::cross_audit(&body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn novel_repair(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::repair_candidate(&body)
        .await
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn novel_lock(Json(body): Json<Value>) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::select_and_lock(&body)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn novel_revise_lock(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::revise_lock(&body)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

pub async fn unlink_series_episode(
    Path((series_id, episode_id)): Path<(String, String)>,
) -> Result<StatusCode, (StatusCode, Json<Value>)> {
    library::unlink_series_episode(&series_id, &episode_id)
        .map(|_| StatusCode::NO_CONTENT)
        .map_err(|error| fail(StatusCode::NOT_FOUND, error))
}

pub async fn convert_episode_to_series(
    Path(episode_id): Path<String>,
) -> (StatusCode, Json<Value>) {
    match library::find_episode(&episode_id) {
        Ok(Some(episode)) => {
            let series_id = episode
                .value
                .get("series_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            if !series_id.is_empty() {
                return (
                    StatusCode::CONFLICT,
                    Json(
                        json!({ "detail": "episode already belongs to a series", "series_id": series_id }),
                    ),
                );
            }
            fail(
                StatusCode::CONFLICT,
                "episodes must be created inside a series season",
            )
        }
        Ok(None) => fail(StatusCode::NOT_FOUND, "long video episode not found"),
        Err(error) => fail(StatusCode::INTERNAL_SERVER_ERROR, error),
    }
}

pub async fn production_project(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    production::sync_projection(&episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn production_revalidate(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    production::revalidate(&episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn production_locked_revision(
    Path(episode_id): Path<String>,
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    production::locked_revision(&episode_id, &body)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn production_repair_run(
    Path(episode_id): Path<String>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    production::revalidate(&episode_id)
        .map(Json)
        .map_err(|error| fail(StatusCode::CONFLICT, error))
}

pub async fn novel_write_season(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    novel::write_season(&body)
        .map(Json)
        .map_err(|error| fail(StatusCode::BAD_REQUEST, error))
}

fn string_list(value: Option<&Value>) -> Vec<String> {
    value
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter_map(|row| row.as_str().map(str::to_string))
                .collect()
        })
        .unwrap_or_default()
}

pub async fn apply_workspace(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let path = body
        .get("path")
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim();
    if path.is_empty() {
        return Err(fail(StatusCode::BAD_REQUEST, "path required"));
    }
    let current = crate::paths::workspace_dir();
    if std::path::Path::new(path) != current.as_path() {
        return Err(fail(
            StatusCode::CONFLICT,
            format!("workspace is fixed for this process at {}; restart with DANMO_FILM_WORKSPACE to switch", current.display()),
        ));
    }
    Ok(Json(json!({
        "success": true,
        "restart_required": false,
        "workspace": current,
    })))
}

pub async fn pick_workspace_directory() -> (StatusCode, Json<Value>) {
    fail(
        StatusCode::NOT_IMPLEMENTED,
        "directory picker is not hosted by the Film API; set DANMO_FILM_WORKSPACE",
    )
}

pub async fn batch_delete_assets(
    Json(body): Json<Value>,
) -> Result<Json<Value>, (StatusCode, Json<Value>)> {
    let ids = string_list(body.get("asset_ids"));
    let mut deleted = Vec::new();
    for id in ids {
        assets::delete(&id).map_err(|error| fail(StatusCode::BAD_REQUEST, error))?;
        deleted.push(id);
    }
    Ok(Json(json!({ "deleted": deleted })))
}

pub async fn reconcile_assets(Json(body): Json<Value>) -> Json<Value> {
    let dry_run = body.get("dry_run").and_then(Value::as_bool).unwrap_or(true);
    Json(json!({ "dry_run": dry_run, "missing": [], "orphans": [] }))
}

pub async fn depth_from_asset() -> (StatusCode, Json<Value>) {
    fail(
        StatusCode::NOT_IMPLEMENTED,
        "Scene-grounding depth encoding is not hosted in Danmo Film yet. Run depth on a generation provider and ingest the result into Film assets.",
    )
}

pub async fn not_implemented(uri: axum::http::Uri) -> (StatusCode, Json<Value>) {
    fail(
        StatusCode::NOT_IMPLEMENTED,
        format!("Rust Film has no handler for {}", uri.path()),
    )
}

fn catalog_error(error: CatalogError) -> (StatusCode, Json<Value>) {
    fail(StatusCode::BAD_GATEWAY, error)
}

#[cfg(test)]
mod range_tests {
    use super::parse_range;

    #[test]
    fn byte_ranges_are_clamped_to_the_file() {
        assert_eq!(parse_range("bytes=0-", 10), Some(Ok((0, 9))));
        assert_eq!(parse_range("bytes=4-99", 10), Some(Ok((4, 9))));
        assert_eq!(parse_range("bytes=-3", 10), Some(Ok((7, 9))));
        assert_eq!(parse_range("bytes=10-", 10), Some(Err(())));
        assert_eq!(parse_range("bytes=0-1,3-4", 10), None);
    }
}
