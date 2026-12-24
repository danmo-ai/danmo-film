mod api;
mod artifacts;
mod assets;
mod authoring;
mod brief;
mod catalog;
mod catalogs;
mod craft_lint;
mod edits;
mod edl;
mod episode_plan;
mod film_settings;
mod gate;
mod gate_stages;
mod generation;
mod grouping;
mod jobs;
mod library;
mod llm;
mod logs;
mod mark_pose;
mod media_runtime;
mod model_dialect;
mod model_metadata;
mod normalize;
mod novel;
mod paths;
mod previz_handoff;
mod previz_job;
mod previz_prompt;
mod previz_render;
mod production;
mod repair;
mod review_rules;
mod script_scan;
mod settle;
mod shot_framing;
mod shot_prose;
mod speech;
mod stage_calls;
mod staging;
mod stills;
mod story_context;
mod takes;
mod templates;
mod timeline_build;
mod timeline_render;
mod video_capabilities;
mod video_plan;
mod video_prompt;
mod voices;
mod workbench;
mod world_sets;

use std::{net::SocketAddr, sync::Arc};

use axum::{
    routing::{get, post, put},
    Router,
};
use tower_http::cors::CorsLayer;

use crate::{
    api::AppState,
    catalog::ModelCatalog,
    jobs::JobStore,
    paths::{adopt_authoring_dir, catalog_cache_dir},
};

#[tokio::main]
async fn main() {
    adopt_authoring_dir();
    let cache_dir = catalog_cache_dir();
    let catalog = ModelCatalog::with_base_url(
        cache_dir,
        &std::env::var("FILM_MODELS_DEV_BASE")
            .unwrap_or_else(|_| "https://models.dev/experimental/v2.0".into()),
    )
    .expect("catalog cache");
    let state = Arc::new(AppState {
        catalog,
        jobs: JobStore::default(),
    });
    let app = Router::new()
        .route("/api/system/health", get(api::health))
        .route(
            "/api/settings",
            get(api::get_settings).put(api::put_settings),
        )
        .route("/api/settings/system", get(api::settings_system))
        .route("/api/settings/workspace-paths", get(api::workspace_paths))
        .route("/api/settings/workspace-status", get(api::workspace_status))
        .route("/api/settings/apply-workspace", post(api::apply_workspace))
        .route(
            "/api/settings/pick-workspace-directory",
            post(api::pick_workspace_directory),
        )
        .route(
            "/api/settings/loras/compatible/{model}",
            get(api::empty_items),
        )
        .route(
            "/api/settings/controlnets/compatible/{model}",
            get(api::empty_items),
        )
        .route("/api/settings/presets", get(api::empty_items))
        .route("/api/settings/llm/models", get(api::llm_models))
        .route("/api/settings/refresh-models", post(api::refresh_models))
        .route("/api/providers/status", get(api::providers_status))
        .route("/api/models", get(api::list_models))
        .route("/api/registry", get(api::registry))
        .route("/api/adapters", get(api::adapters))
        .route("/api/model-catalog/providers", get(api::list_providers))
        .route(
            "/api/model-catalog/providers/{id}/models",
            get(api::provider_models),
        )
        .route("/api/model-catalog/film-map/{id}", get(api::film_map))
        .route(
            "/api/long-video/series",
            get(api::list_series).post(api::create_series),
        )
        .route(
            "/api/long-video/series/{series_id}",
            get(api::get_series)
                .put(api::update_series)
                .delete(api::delete_series),
        )
        .route(
            "/api/long-video/series/{series_id}/episodes",
            get(api::list_series_episodes).post(api::create_series_episode),
        )
        .route(
            "/api/long-video/series/{series_id}/episodes/{episode_id}",
            put(api::update_series_episode).delete(api::unlink_series_episode),
        )
        .route(
            "/api/long-video/series/from-episode/{episode_id}",
            post(api::convert_episode_to_series),
        )
        .route(
            "/api/long-video/series/{series_id}/previz-world",
            get(api::get_previz_world).put(api::put_previz_world),
        )
        .route(
            "/api/long-video/episodes",
            get(api::list_episodes).post(api::create_episode),
        )
        .route("/api/long-video/assemble", post(api::assemble))
        .route(
            "/api/long-video/scene-grounding/depth-from-asset",
            post(api::depth_from_asset),
        )
        .route(
            "/api/long-video/series/{series_id}/entities/delete",
            post(api::delete_series_entity),
        )
        .route(
            "/api/long-video/episodes/{episode_id}/entities/promote",
            post(api::promote_episode_entity),
        )
        .route(
            "/api/long-video/episodes/{episode_id}/activity/parse-runs/{parse_run_id}",
            get(api::parse_run),
        )
        .route(
            "/api/long-video/episodes/{episode_id}",
            get(api::get_episode)
                .put(api::update_episode)
                .delete(api::delete_episode),
        )
        .route(
            "/api/long-video/episodes/{episode_id}/activity",
            get(api::activity),
        )
        .route(
            "/api/long-video/worlds",
            get(api::list_worlds).post(api::create_world),
        )
        .route(
            "/api/long-video/worlds/{world_id}/sets",
            get(api::world_sets),
        )
        .route(
            "/api/long-video/episodes/{episode_id}/world-proposal",
            get(api::world_proposal).post(api::confirm_world_proposal),
        )
        .route("/api/assets", get(api::list_assets).post(api::upload_asset))
        .route(
            "/api/assets/groups",
            get(|| async { axum::Json(serde_json::json!({"items": []})) }),
        )
        .route(
            "/api/assets/{asset_id}",
            get(api::get_asset).delete(api::delete_asset),
        )
        .route("/api/assets/{asset_id}/file", get(api::asset_file))
        .route("/api/assets/{asset_id}/preview", get(api::asset_file))
        .route("/api/assets/{asset_id}/thumbnail", get(api::asset_thumb))
        .route("/api/assets/{asset_id}/lineage", get(api::asset_lineage))
        .route("/api/assets/{asset_id}/crop", post(api::crop_asset))
        .route(
            "/api/assets/{asset_id}/extract-last-frame",
            post(api::extract_last_frame),
        )
        .route("/api/gallery/upload", post(api::upload_asset))
        .route("/api/assets/batch-delete", post(api::batch_delete_assets))
        .route("/api/assets/reconcile", post(api::reconcile_assets))
        .route("/api/productions/start", post(api::production_start))
        .route("/api/productions/visual-styles", get(api::visual_styles))
        .route("/api/productions/voice-presets", get(api::voice_presets))
        .route("/api/productions/voices", get(api::list_voices))
        .route("/api/productions/artifacts", get(api::load_artifact))
        .route(
            "/api/productions/episode/{episode_id}",
            get(api::production_get),
        )
        .route(
            "/api/productions/episode/{episode_id}/blueprint/run",
            post(api::blueprint_run),
        )
        .route(
            "/api/productions/episode/{episode_id}/project",
            post(api::production_project),
        )
        .route(
            "/api/productions/episode/{episode_id}/revalidate",
            post(api::production_revalidate),
        )
        .route(
            "/api/productions/episode/{episode_id}/locked-revision",
            post(api::production_locked_revision),
        )
        .route(
            "/api/productions/episode/{episode_id}/repair/run",
            post(api::production_repair_run),
        )
        .route(
            "/api/productions/episode/{episode_id}/reparse",
            post(api::reparse_run),
        )
        .route(
            "/api/productions/episode/{episode_id}/scenes/{scene_id}/staging",
            axum::routing::put(api::put_scene_staging),
        )
        .route(
            "/api/productions/episode/{episode_id}/shots/{shot_id}/edit",
            post(api::edit_production_shot),
        )
        .route(
            "/api/productions/episode/{episode_id}/voices/bind",
            post(api::bind_voice),
        )
        .route(
            "/api/productions/episode/{episode_id}/music-bed",
            post(api::bind_music_bed),
        )
        .route(
            "/api/productions/episode/{episode_id}/media/groups/{group_id}/still",
            post(api::create_still),
        )
        .route(
            "/api/productions/episode/{episode_id}/media/stills/approve",
            post(api::approve_stills),
        )
        .route(
            "/api/productions/episode/{episode_id}/animatic/render",
            post(api::render_animatic),
        )
        .route(
            "/api/productions/episode/{episode_id}/dialogue-audio/generate",
            post(api::generate_dialogue_audio),
        )
        .route(
            "/api/productions/episode/{episode_id}/media/groups/{group_id}/review",
            post(api::media_review),
        )
        .route(
            "/api/productions/episode/{episode_id}/spaces/{location_id}",
            put(api::save_scene_space),
        )
        .route(
            "/api/productions/episode/{episode_id}/edl/render",
            post(api::edl_render),
        )
        .route(
            "/api/productions/episode/{episode_id}/edl/review",
            post(api::edl_review),
        )
        .route(
            "/api/productions/episode/{episode_id}/render",
            post(api::edl_render),
        )
        .route(
            "/api/productions/episode/{episode_id}/final-review",
            post(api::edl_review),
        )
        .route(
            "/api/productions/episode/{episode_id}/blueprint/review",
            get(api::blueprint_review),
        )
        .route(
            "/api/productions/episode/{episode_id}/blueprint/approve",
            post(api::blueprint_approve),
        )
        .route(
            "/api/productions/episode/{episode_id}/artifact-inventory",
            get(api::artifact_inventory),
        )
        .route(
            "/api/productions/episode/{episode_id}/impact-report",
            get(api::impact_report),
        )
        .route(
            "/api/productions/episode/{episode_id}/references",
            post(api::bind_reference),
        )
        .route(
            "/api/productions/episode/{episode_id}/entity-inputs",
            post(api::bind_reference),
        )
        .route(
            "/api/productions/episode/{episode_id}/media/candidates",
            get(api::media_candidates),
        )
        .route(
            "/api/productions/episode/{episode_id}/media/compile",
            post(api::media_compile),
        )
        .route(
            "/api/productions/episode/{episode_id}/media/preview",
            post(api::media_preview),
        )
        .route(
            "/api/productions/episode/{episode_id}/media/groups/{group_id}/accept",
            post(api::accept_take),
        )
        .route(
            "/api/productions/episode/{episode_id}/media/groups/{group_id}/submit",
            post(api::media_submit),
        )
        .route(
            "/api/productions/episode/{episode_id}/media/groups/{group_id}/ingest",
            post(api::media_ingest),
        )
        .route(
            "/api/productions/episode/{episode_id}/media/groups/{group_id}/guide-video",
            post(api::bind_guide).delete(api::unbind_guide),
        )
        .route(
            "/api/productions/episode/{episode_id}/media/groups/{group_id}/previz/run",
            post(api::previz_run),
        )
        .route(
            "/api/productions/episode/{episode_id}/spaces",
            get(api::spaces),
        )
        .route(
            "/api/productions/episode/{episode_id}/previz/handoff",
            get(api::previz_handoff).post(api::previz_handoff_prepare),
        )
        .route(
            "/api/productions/episode/{episode_id}/edl",
            get(api::edl_get),
        )
        .route(
            "/api/productions/episode/{episode_id}/edl/status",
            get(api::edl_get),
        )
        .route(
            "/api/productions/episode/{episode_id}/edl/compile",
            post(api::edl_compile),
        )
        .route(
            "/api/productions/episode/{episode_id}/edl/save",
            post(api::edl_save),
        )
        .route("/api/script-parse/pipeline", get(api::pipeline_get))
        .route(
            "/api/script-parse/director-profiles",
            get(api::director_profiles),
        )
        .route("/api/script-parse/normalize", post(api::script_normalize))
        .route("/api/script-parse/preview", post(api::script_preview))
        .route("/api/script-parse/process", post(api::script_process))
        .route(
            "/api/script-parse/process/stream",
            post(api::script_process_stream),
        )
        .route("/api/script-parse/rerun/{stage}", post(api::script_rerun))
        .route(
            "/api/script-parse/repair-request-preview",
            post(api::repair_request_preview),
        )
        .route(
            "/api/script-parse/repair-preview",
            post(api::repair_preview),
        )
        .route("/api/script-parse/apply-patches", post(api::apply_patches))
        .route(
            "/api/script-parse/shots/{shot_id}/edit",
            post(api::edit_parse_shot),
        )
        .route("/api/chat/enhance-prompt", post(api::enhance_prompt))
        .route("/api/novel-adaptations/import", post(api::novel_import))
        .route("/api/novel-adaptations/bible", post(api::novel_bible))
        .route("/api/novel-adaptations/plan", post(api::novel_plan))
        .route(
            "/api/novel-adaptations/plan/approve",
            post(api::novel_approve_plan),
        )
        .route(
            "/api/novel-adaptations/candidate",
            post(api::novel_candidate),
        )
        .route(
            "/api/novel-adaptations/candidate/audit",
            post(api::novel_audit),
        )
        .route(
            "/api/novel-adaptations/cross-audit",
            post(api::novel_cross_audit),
        )
        .route(
            "/api/novel-adaptations/candidate/repair",
            post(api::novel_repair),
        )
        .route("/api/novel-adaptations/lock", post(api::novel_lock))
        .route(
            "/api/novel-adaptations/lock/revise",
            post(api::novel_revise_lock),
        )
        .route(
            "/api/novel-adaptations/write-season",
            post(api::novel_write_season),
        )
        .route(
            "/api/novel-adaptations/series/{series_id}/sources",
            get(api::novel_sources),
        )
        .route(
            "/api/novel-adaptations/series/{series_id}/aggregates/{kind}",
            get(api::novel_aggregates),
        )
        .route(
            "/api/novel-adaptations/candidates/{candidate_id}/script",
            get(api::novel_candidate_script),
        )
        .route("/api/images/generations", post(api::image_generation))
        .route("/api/images/edits", post(api::image_generation))
        .route("/api/videos/generations", post(api::video_generation))
        .route("/api/videos/edits", post(api::video_generation))
        .route("/api/audios/generations", post(api::audio_generation))
        .route("/api/jobs", get(api::list_jobs))
        .route(
            "/api/jobs/{job_id}",
            get(api::get_job).delete(api::cancel_job),
        )
        .route("/api/jobs/{job_id}/retry", post(api::retry_job))
        .route("/api/jobs/{job_id}/stream", get(api::stream_job))
        .route("/api/model-logs", get(api::model_logs))
        .route("/api/model-logs/runs", get(api::model_log_runs))
        .route("/api/model-logs/{call_id}", get(api::model_log))
        .route("/api/templates", get(api::get_templates))
        .route("/api/templates/{id}", get(api::get_template))
        .route(
            "/api/templates/{id}/instantiate",
            post(api::instantiate_template),
        )
        .route("/api/gates/story", post(api::story_gate))
        .route("/api/gates/direction", post(api::direction_gate))
        .route("/api/gates/media", post(api::media_gate))
        .route("/api/compile/spatial", post(api::compile_spatial_route))
        .fallback(api::not_implemented)
        .layer(CorsLayer::permissive())
        .with_state(state);

    let port: u16 = std::env::var("DQ_BACKEND_PORT")
        .or_else(|_| std::env::var("FILM_RUST_PORT"))
        .ok()
        .and_then(|value| value.parse().ok())
        .unwrap_or(7803);
    let addr = SocketAddr::from(([127, 0, 0, 1], port));
    let listener = tokio::net::TcpListener::bind(addr)
        .await
        .unwrap_or_else(|error| panic!("bind {addr}: {error}"));
    println!("danmo-film-rust listening on http://{addr}");
    axum::serve(listener, app).await.expect("serve");
}
