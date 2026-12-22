use std::path::PathBuf;

use serde_json::{json, Value};

use crate::{
    assets,
    jobs::JobStore,
    library::{find_episode, write_json},
    media_runtime::{bind_guide, compile_groups},
    previz_handoff::{live, prepare},
    previz_render::{render_group, validate_clip},
    production::production_snapshot,
};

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
    match result {
        Ok(()) => jobs.finish(&job_id, "completed", ""),
        Err(error) => jobs.finish(&job_id, "failed", &error),
    }
}

fn require_approval(episode_id: &str, message: &str) -> Result<(), String> {
    let snap = production_snapshot(episode_id)?;
    if snap.get("status").and_then(Value::as_str) != Some("blueprint_approved") {
        return Err(message.into());
    }
    Ok(())
}

fn group_of<'a>(packet: &'a Value, group_id: &str) -> Option<&'a Value> {
    packet
        .get("groups")
        .and_then(Value::as_array)?
        .iter()
        .find(|row| row.get("group_id").and_then(Value::as_str) == Some(group_id))
}

fn render_and_bind(
    jobs: &JobStore,
    job_id: &str,
    episode_id: &str,
    group_id: &str,
    output_size: &str,
) -> Result<(), String> {
    require_approval(episode_id, "previz requires blueprint approval")?;
    let prepared = prepare(episode_id, output_size)?;
    if group_of(&prepared, group_id).is_none() {
        return Err(format!("group {group_id} missing from prepared handoff"));
    }
    let previz_dir = PathBuf::from(
        prepared
            .get("previz_dir")
            .and_then(Value::as_str)
            .unwrap_or(""),
    );
    jobs.advance(job_id, "render", 0.2);
    let rendered = render_group(&previz_dir, group_id)?;

    jobs.advance(job_id, "bind", 0.85);
    require_approval(
        episode_id,
        &format!("blueprint changed during render; group {group_id} clip was not bound"),
    )?;
    let live_packet = live(episode_id, output_size)?;
    let Some(live_group) = group_of(&live_packet, group_id) else {
        return Err(format!(
            "group {group_id} disappeared from the live handoff; clip was not bound"
        ));
    };
    let path = |key: &str| PathBuf::from(live_group.get(key).and_then(Value::as_str).unwrap_or(""));
    validate_clip(&live_packet, group_id)?;
    write_json(&path("validation"), &rendered)?;
    let bytes = std::fs::read(path("output_video")).map_err(|error| error.to_string())?;
    let metadata = json!({
        "previz_world_id": live_packet.pointer("/world/world_id").cloned().unwrap_or(json!("")),
        "previz_cut_count": 1,
        "shot_group_id": group_id,
    });
    let asset_id = assets::create_from_bytes_with_metadata(
        "video",
        "video/mp4",
        "film-previz",
        &bytes,
        metadata,
    )?;
    bind_guide(episode_id, group_id, &asset_id)?;
    compile_groups(episode_id, output_size)?;
    Ok(())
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
