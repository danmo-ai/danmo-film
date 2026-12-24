use std::{path::PathBuf, sync::Mutex};

use serde_json::{json, Value};

use crate::{
    assets,
    jobs::JobStore,
    library::{find_episode, write_json},
    media_runtime::{
        bind_guide, compile_groups, set_guide_stills, set_guide_warnings, unbind_guide,
    },
    previz_handoff::{live_group, prepare_group},
    previz_render::{render_group, validate_clip},
    production::production_snapshot,
};

/// Blender saturates the machine, so renders take turns.
static RENDER_QUEUE: Mutex<()> = Mutex::new(());

/// Renders one group's white model straight from its compiled spatial data. No model is involved.
pub async fn run_previz_job(
    jobs: JobStore,
    job_id: String,
    episode_id: String,
    group_id: String,
    output_size: String,
) {
    let worker = (jobs.clone(), job_id.clone());
    let result = tokio::task::spawn_blocking(move || {
        render_and_bind(&worker.0, &worker.1, &episode_id, &group_id, &output_size)
    })
    .await
    .unwrap_or_else(|error| Err(error.to_string()));
    if is_cancelled(&jobs, &job_id) {
        return;
    }
    match result {
        Ok(warnings) => jobs.finish_with_result(&job_id, json!({ "warnings": warnings })),
        Err(error) => jobs.finish(&job_id, "failed", &error),
    }
}

fn is_cancelled(jobs: &JobStore, job_id: &str) -> bool {
    jobs.get(job_id)
        .is_some_and(|job| job["status"] == "cancelled")
}

fn require_approval(episode_id: &str, message: &str) -> Result<(), String> {
    let snap = production_snapshot(episode_id)?;
    if snap.get("status").and_then(Value::as_str) != Some("blueprint_approved") {
        return Err(message.into());
    }
    Ok(())
}

fn require_wanted(jobs: &JobStore, job_id: &str) -> Result<(), String> {
    if is_cancelled(jobs, job_id) {
        return Err("白模渲染已取消".into());
    }
    Ok(())
}

fn render_and_bind(
    jobs: &JobStore,
    job_id: &str,
    episode_id: &str,
    group_id: &str,
    output_size: &str,
) -> Result<Value, String> {
    jobs.advance(job_id, "queued", 0.05);
    let _turn = RENDER_QUEUE
        .lock()
        .unwrap_or_else(|poisoned| poisoned.into_inner());
    require_wanted(jobs, job_id)?;
    require_approval(episode_id, "previz requires blueprint approval")?;
    let prepared = prepare_group(episode_id, output_size, group_id)?;
    jobs.advance(job_id, "render", 0.1);
    let watcher = (jobs.clone(), job_id.to_string());
    let reported = std::cell::Cell::new(0.0);
    let still_only = prepared["groups"][0]["previz_tier"] != "video";
    let rendered = render_group(
        &prepared,
        group_id,
        still_only,
        |share| {
            // Each advance appends to the job log, so report in tenths.
            if share - reported.get() >= 0.1 {
                reported.set(share);
                jobs.advance(job_id, "render", 0.1 + 0.75 * share);
            }
        },
        move || is_cancelled(&watcher.0, &watcher.1),
    )?;

    require_wanted(jobs, job_id)?;
    jobs.advance(job_id, "bind", 0.9);
    require_approval(
        episode_id,
        &format!("blueprint changed during render; group {group_id} clip was not bound"),
    )?;
    let live_packet = live_group(episode_id, output_size, group_id).map_err(|error| {
        format!("group {group_id} changed during render; clip was not bound: {error}")
    })?;
    let path = |key: &str| {
        PathBuf::from(
            live_packet["groups"][0]
                .get(key)
                .and_then(Value::as_str)
                .unwrap_or(""),
        )
    };
    let metadata = json!({
        "previz_world_id": live_packet.pointer("/world/world_id").cloned().unwrap_or(json!("")),
        "previz_cut_count": live_packet["groups"][0]["editorial_cut_count"],
        "shot_group_id": group_id,
    });
    let mut stills = Vec::new();
    for still in rendered["stills"].as_array().into_iter().flatten() {
        let bytes = std::fs::read(still["path"].as_str().unwrap_or(""))
            .map_err(|error| format!("白模静帧缺失：{error}"))?;
        let asset_id = assets::create_from_bytes_with_metadata(
            "image",
            "image/png",
            "film-previz",
            &bytes,
            metadata.clone(),
        )?;
        stills.push(json!({"asset_ref": asset_id, "shots": still["shots"]}));
    }
    if still_only {
        unbind_guide(episode_id, group_id)?;
    } else {
        validate_clip(&live_packet, group_id)?;
        write_json(&path("validation"), &rendered)?;
        let bytes = std::fs::read(path("output_video")).map_err(|error| error.to_string())?;
        let asset_id = assets::create_from_bytes_with_metadata(
            "video",
            "video/mp4",
            "film-previz",
            &bytes,
            metadata,
        )?;
        bind_guide(episode_id, group_id, &asset_id)?;
    }
    set_guide_stills(episode_id, group_id, &Value::Array(stills))?;
    let mut warnings = live_packet["groups"][0]["warnings"]
        .as_array()
        .cloned()
        .unwrap_or_default();
    warnings.extend(rendered["warnings"].as_array().cloned().unwrap_or_default());
    let warnings = Value::Array(warnings);
    set_guide_warnings(episode_id, group_id, &warnings)?;
    compile_groups(episode_id)?;
    Ok(warnings)
}

pub fn episode_series_id(episode_id: &str) -> Result<String, String> {
    Ok(find_episode(episode_id)?
        .and_then(|episode| {
            episode
                .value
                .get("series_id")
                .and_then(Value::as_str)
                .map(str::to_string)
        })
        .unwrap_or_default())
}
