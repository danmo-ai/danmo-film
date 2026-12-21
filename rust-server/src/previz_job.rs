use std::path::PathBuf;

use serde_json::{json, Value};

use crate::{
    agent_host::{build_story_agent, previz_submit, ProviderRouting, StoryLlmConfig},
    assets, film_settings,
    library::{find_episode, write_json},
    media_runtime::{bind_guide, compile_groups},
    paths::authoring_dir,
    previz_handoff::{live, prepare},
    previz_render::validate_clip,
    production::production_snapshot,
};

pub async fn run_previz_job(
    jobs: crate::jobs::JobStore,
    job_id: String,
    episode_id: String,
    group_id: String,
    output_size: String,
) {
    let result = render_group(&episode_id, &group_id, &output_size).await;
    match result {
        Ok(()) => jobs.finish(&job_id, "completed", ""),
        Err(error) => jobs.finish(&job_id, "failed", &error),
    }
}

async fn render_group(episode_id: &str, group_id: &str, output_size: &str) -> Result<(), String> {
    let snap = production_snapshot(episode_id)?;
    if snap.get("status").and_then(Value::as_str) != Some("blueprint_approved") {
        return Err("previz requires blueprint approval".into());
    }
    let prepared = prepare(episode_id, output_size)?;
    let present = prepared
        .get("groups")
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .any(|row| row.get("group_id").and_then(Value::as_str) == Some(group_id))
        })
        .unwrap_or(false);
    if !present {
        return Err(format!("group {group_id} missing from prepared handoff"));
    }
    let previz_dir = PathBuf::from(
        prepared
            .get("previz_dir")
            .and_then(Value::as_str)
            .unwrap_or(""),
    );
    write_json(
        &previz_dir.join("previz-context.json"),
        &json!({
            "episode_id": episode_id,
            "group_id": group_id,
            "output_size": prepared.get("output_size").cloned().unwrap_or(json!("")),
        }),
    )?;
    let (profile_id, model_id, base_url, api_key) = film_settings::default_llm()?;
    let skills = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("skills");
    let store = authoring_dir().join("agent.db");
    let llm = StoryLlmConfig {
        provider_id: profile_id,
        model_id,
        base_url,
        api_key,
    };
    let agent = build_story_agent(
        &store,
        previz_dir.clone(),
        skills,
        ProviderRouting::single(llm.clone(), "previz", episode_id),
        Default::default(),
    )?;
    let goal = format!(
        "Render the white-model guide for group {group_id}. Follow film-previz. Call previz_handoff, confirm group_id {group_id}, call previz_render, write shots/{group_id}/validation.json, then call previz_handoff again. If the live group is missing or the blueprint is no longer approved, stop. Do not approve, accept, or submit paid generation."
    );
    agent
        .agent
        .submit_and_wait(previz_submit(
            &previz_dir.to_string_lossy(),
            episode_id,
            group_id,
            &goal,
            &llm,
        ))
        .await
        .map_err(|error| error.to_string())?;
    let snap = production_snapshot(episode_id)?;
    if snap.get("status").and_then(Value::as_str) != Some("blueprint_approved") {
        return Err(format!(
            "blueprint changed during render; group {group_id} clip was not bound"
        ));
    }
    let live_packet = live(episode_id, output_size)?;
    let live_group = live_packet
        .get("groups")
        .and_then(Value::as_array)
        .and_then(|rows| {
            rows.iter()
                .find(|row| row.get("group_id").and_then(Value::as_str) == Some(group_id))
        });
    let Some(live_group) = live_group else {
        return Err(format!(
            "group {group_id} disappeared from the live handoff; clip was not bound"
        ));
    };
    let validation = PathBuf::from(
        live_group
            .get("validation")
            .and_then(Value::as_str)
            .unwrap_or(""),
    );
    if !validation.is_file() {
        return Err(format!(
            "film-previz finished without {}",
            validation.display()
        ));
    }
    validate_clip(&live_packet, group_id)?;
    let video = PathBuf::from(
        live_group
            .get("output_video")
            .and_then(Value::as_str)
            .unwrap_or(""),
    );
    let bytes = std::fs::read(&video).map_err(|error| error.to_string())?;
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
