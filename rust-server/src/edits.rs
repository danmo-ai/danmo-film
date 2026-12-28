use serde_json::{json, Value};

use crate::{
    gate_stages::compile_spatial,
    library::{
        episode_detail, find_episode, find_record, list_episode_records, load_latest_pipeline,
        save_pipeline, update_episode, write_json, write_record,
    },
    logs,
    production::{pipeline_response, production_snapshot},
};

const SHOT_FIELDS: &[&str] = &[
    "scene_id",
    "source_beat_ids",
    "shot_size",
    "shot_function",
    "camera_angle",
    "camera_move",
    "composition",
    "performance",
    "duration_sec",
    "spatial_intent",
    "transition_in",
    "control_mode",
    "source_start_line",
    "source_end_line",
    "excerpt",
    "dialogue_lines",
    "cast_bindings",
    "prop_ids",
    "visual_focus",
    "readable_text",
    "prop_transfer",
    "start_visual",
    "end_visual",
    "video_prompt",
    "audio_prompt",
    "negative_prompt",
];

/// Replaces who stands where in one scene, then recomputes its shots.
pub fn set_staging(episode_id: &str, scene_id: &str, edit: &Value) -> Result<Value, String> {
    let mut pipe = load_latest_pipeline(episode_id)?;
    stage_scene(&mut pipe, scene_id, edit)?;
    compile_spatial(&mut pipe)?;
    save_pipeline(episode_id, &pipe)?;
    reopen_blueprint(episode_id)?;
    production_snapshot(episode_id)
}

fn stage_scene(pipe: &mut Value, scene_id: &str, edit: &Value) -> Result<(), String> {
    let spaces = pipe["scene_spaces"].clone();
    let artifact = pipe
        .get_mut("scene_artifacts")
        .and_then(|scenes| scenes.get_mut(scene_id))
        .ok_or_else(|| format!("scene {scene_id} not found"))?;
    for key in ["positions", "moves"] {
        let rows = edit
            .get(key)
            .filter(|rows| rows.is_array())
            .ok_or_else(|| format!("{key} must be a list"))?;
        artifact["staging"][key] = rows.clone();
    }
    let space_id = artifact["breakdown"]["space_id"].as_str().unwrap_or("");
    let space = spaces
        .as_array()
        .into_iter()
        .flatten()
        .find(|space| space["space_id"] == space_id)
        .ok_or_else(|| format!("scene {scene_id} has no set"))?;
    let problems = crate::staging::problems(artifact, space);
    if !problems.is_empty() {
        return Err(problems.join("; "));
    }
    crate::staging::derive(pipe);
    Ok(())
}

pub fn edit_shot(episode_id: &str, shot_id: &str, edit: &Value) -> Result<Value, String> {
    if edit.get("blocking").is_some() {
        return Err("blocking is derived; edit spatial_intent and SceneSpace instead".into());
    }
    let mut pipe = load_latest_pipeline(episode_id)?;
    let shots = pipe
        .get_mut("shot_list")
        .and_then(Value::as_array_mut)
        .ok_or_else(|| "pipeline has no shot_list".to_string())?;
    let shot = shots
        .iter_mut()
        .find(|row| row.get("shot_id").and_then(Value::as_str) == Some(shot_id))
        .ok_or_else(|| format!("shot {shot_id} not found"))?;
    if let Some(duration) = edit.get("duration_sec").and_then(Value::as_f64) {
        if duration <= 0.0 {
            return Err("duration_sec must be positive".into());
        }
    }
    if let Some(mode) = edit.get("control_mode").and_then(Value::as_str) {
        if mode != "reference" && mode != "keyframe" {
            return Err("control_mode must be reference or keyframe".into());
        }
    }
    for field in SHOT_FIELDS {
        if let Some(value) = edit.get(*field) {
            shot[*field] = value.clone();
        }
    }
    if edit.get("spatial_intent").is_some() {
        shot.as_object_mut().map(|obj| obj.remove("spatial"));
        shot.as_object_mut().map(|obj| obj.remove("blocking"));
    }
    let spatial_changed = [
        "spatial_intent",
        "camera_move",
        "camera_angle",
        "shot_size",
        "prop_transfer",
    ]
    .iter()
    .any(|field| edit.get(*field).is_some());
    if spatial_changed {
        // Staged scenes take their marks and camera from the staging.
        crate::staging::derive(&mut pipe);
        compile_spatial(&mut pipe)?;
    }
    save_pipeline(episode_id, &pipe)?;
    reopen_blueprint(episode_id)?;
    production_snapshot(episode_id)
}

pub fn edit_shot_pipeline(episode_id: &str, shot_id: &str, edit: &Value) -> Result<Value, String> {
    edit_shot(episode_id, shot_id, edit)?;
    pipeline_response(episode_id)
}

pub fn upsert_scene_space(
    episode_id: &str,
    location_id: &str,
    space: &Value,
) -> Result<Value, String> {
    let mut pipe = load_latest_pipeline(episode_id)?;
    let mut spaces = pipe
        .get("scene_spaces")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let mut stored = space.clone();
    if stored
        .get("location_id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .is_empty()
    {
        stored["location_id"] = json!(location_id);
    }
    let space_id = stored
        .get("space_id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    if let Some(existing) = spaces.iter_mut().find(|row| {
        row.get("location_id").and_then(Value::as_str) == Some(location_id)
            || (!space_id.is_empty()
                && row.get("space_id").and_then(Value::as_str) == Some(space_id.as_str()))
    }) {
        *existing = stored.clone();
    } else {
        spaces.push(stored.clone());
    }
    pipe["scene_spaces"] = json!(spaces);
    if pipe
        .get("shot_list")
        .and_then(Value::as_array)
        .map(|rows| !rows.is_empty())
        .unwrap_or(false)
    {
        let _ = compile_spatial(&mut pipe);
    }
    save_pipeline(episode_id, &pipe)?;
    reopen_blueprint(episode_id)?;
    Ok(json!({
        "saved": true,
        "space_id": stored.get("space_id").cloned().unwrap_or(json!("")),
        "location_id": location_id,
    }))
}

pub fn bind_voice(episode_id: &str, body: &Value) -> Result<Value, String> {
    let character_id = body
        .get("character_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let model_ref = body.get("model_ref").and_then(Value::as_str).unwrap_or("");
    let vendor_voice_id = body
        .get("vendor_voice_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let timbre = body.get("timbre").and_then(Value::as_str).unwrap_or("");
    if character_id.is_empty() || model_ref.is_empty() || vendor_voice_id.is_empty() {
        return Err("voice binding requires character_id, model_ref and vendor_voice_id".into());
    }
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    // The voice lives on the episode's own character row in episode.json.
    // Saving a pipeline keeps no character registry to hold it.
    let is_character = |row: &&Value| row.get("id").and_then(Value::as_str) == Some(character_id);
    let shown = episode_detail(&episode)
        .pointer("/state/characters")
        .and_then(Value::as_array)
        .and_then(|rows| rows.iter().find(is_character).cloned())
        .ok_or_else(|| {
            format!("{character_id} is not an episode character; a series character takes its voice from the series")
        })?;
    let mut state = episode
        .value
        .get("state")
        .cloned()
        .unwrap_or_else(|| json!({}));
    let mut characters = state
        .get("characters")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let index = match characters.iter().position(|row| is_character(&row)) {
        Some(index) => index,
        None => {
            characters.push(shown);
            characters.len() - 1
        }
    };
    let voice_id = format!("voice_{character_id}");
    let character = &mut characters[index];
    character["voice_id"] = json!(voice_id);
    character["voice_vendor_id"] = json!(vendor_voice_id);
    character["voice_model_ref"] = json!(model_ref);
    if !timbre.is_empty() {
        character["voice_timbre"] = json!(timbre);
    }
    state["characters"] = json!(characters);
    update_episode(episode_id, None, Some(state))?;
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    Ok(json!({
        "voice_ref": {
            "kind": "production.voice",
            "series_id": series_id,
            "artifact_id": voice_id,
        }
    }))
}

/// An empty `asset_id` removes the episode's background music.
pub fn bind_music_bed(episode_id: &str, body: &Value) -> Result<Value, String> {
    let asset_id = body.get("asset_id").and_then(Value::as_str).unwrap_or("");
    if !asset_id.is_empty() && crate::assets::get(asset_id)?.is_none() {
        return Err(format!("asset {asset_id} not found"));
    }
    let mut record = find_record("production_pipeline", &format!("prod_{episode_id}"))?
        .ok_or_else(|| format!("episode {episode_id} has no production"))?;
    record["state"]["music_bed"] = json!({
        "asset_id": asset_id,
        "gain": body.get("gain").and_then(Value::as_f64).unwrap_or(1.0),
    });
    write_record(episode_id, &record)?;
    Ok(json!({ "status": if asset_id.is_empty() { "removed" } else { "bound" } }))
}

/// A JPEG of one asset for a vision model; `at` picks a moment of a video.
fn review_image(asset_id: &str, at: Option<f64>) -> Result<(String, String), String> {
    let asset =
        crate::assets::get(asset_id)?.ok_or_else(|| format!("asset {asset_id} not found"))?;
    let frame =
        std::env::temp_dir().join(format!("film_review_{}.jpg", uuid::Uuid::new_v4().simple()));
    let mut command = std::process::Command::new("ffmpeg");
    command.args(["-y", "-hide_banner", "-loglevel", "error"]);
    if let Some(at) = at {
        command.args(["-ss", &format!("{at:.3}")]);
    }
    let status = command
        .arg("-i")
        .arg(crate::assets::resolved_path(&asset))
        .args(["-frames:v", "1", "-vf", "scale='min(768,iw)':-2"])
        .arg(&frame)
        .status()
        .map_err(|error| format!("ffmpeg: {error}"))?;
    let bytes = std::fs::read(&frame);
    let _ = std::fs::remove_file(&frame);
    if !status.success() {
        return Err(format!("could not extract a review frame from {asset_id}"));
    }
    let bytes = bytes.map_err(|error| error.to_string())?;
    Ok((
        "image/jpeg".to_string(),
        base64::Engine::encode(&base64::engine::general_purpose::STANDARD, bytes),
    ))
}

fn group_identity_references(
    episode_id: &str,
    group: &Value,
    pipe: &Value,
) -> Result<Vec<crate::video_prompt::Reference>, String> {
    Ok(
        crate::video_plan::reference_images(episode_id, group, pipe)?
            .into_iter()
            .filter(|row| row.kind == crate::video_prompt::RefKind::Character)
            .collect(),
    )
}

pub async fn review_group(
    episode_id: &str,
    group_id: &str,
    model_ref: &str,
) -> Result<Value, String> {
    crate::media_runtime::require_blueprint_approved(episode_id)?;
    let group = crate::media_runtime::require_live_group(episode_id, group_id)?;
    let takes = group
        .pointer("/state/take_refs")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if takes.is_empty() {
        return Err(format!("group {group_id} has no takes to review"));
    }
    let pipe = load_latest_pipeline(episode_id)?;
    let shots = crate::video_plan::group_shots(&pipe, &group);
    let staging: Vec<String> = shots
        .iter()
        .map(|shot| crate::video_prompt::blocking_language(shot, &pipe, true))
        .filter(|text| !text.is_empty())
        .collect();
    let mut images = Vec::new();
    let mut labels = Vec::new();
    for reference in group_identity_references(episode_id, &group, &pipe)? {
        labels.push(format!("reference for {}", reference.label));
        images.push(review_image(&reference.asset_id, None)?);
    }
    let identity_count = images.len();
    for take_ref in &takes {
        let take_id = take_ref
            .get("artifact_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        let Some(take) = crate::library::find_record("media_take", take_id)? else {
            continue;
        };
        let asset_id = take
            .pointer("/state/asset_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        let duration = take
            .pointer("/state/duration_sec")
            .and_then(Value::as_f64)
            .unwrap_or(0.0);
        for (label, at) in [("start", 0.4), ("end", (duration - 0.3).max(0.4))] {
            images.push(review_image(asset_id, Some(at))?);
            labels.push(format!("take {take_id} {label}"));
        }
    }
    if images.len() == identity_count {
        return Err(format!("group {group_id} has no reviewable take frames"));
    }
    let model = if model_ref.trim().is_empty() {
        let (profile_id, model_id, _, _) = crate::film_settings::default_llm()?;
        format!("{profile_id}/{model_id}")
    } else {
        model_ref.trim().to_string()
    };
    let prompt = format!(
        "Review these take frames for shot group {group_id}. Images in order: {}. Check that each character looks like their reference and stands where the blocking says (screen left/right). Blocking: {}. Return JSON {{\"takes\":[{{\"take_id\":\"\",\"content_status\":\"passed|failed\",\"findings\":[{{\"severity\":\"blocker|major|minor\",\"problem\":\"\"}}]}}]}}.",
        labels.join(", "),
        staging.join("; ")
    );
    let text = logs::scoped(
        logs::Scope::operation("media_review").episode(episode_id),
        crate::llm::chat_vision(
            "You are an independent media reviewer. Judge only what the frames show. Emit JSON only.",
            &prompt,
            &images,
            &model,
        ),
    )
    .await?;
    let verdict = crate::llm::parse_json_object(&text).unwrap_or(json!({ "raw": text }));
    let failed = verdict
        .get("takes")
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .any(|row| row.get("content_status").and_then(Value::as_str) == Some("failed"))
        })
        .unwrap_or(true);
    Ok(json!({
        "group_id": group_id,
        "status": if failed { "needs_human" } else { "passed" },
        "repair_round": 0,
        "auto_accepted_take_id": "",
        "findings": verdict.get("takes").cloned().unwrap_or(json!([])),
        "packet": {
            "packet_id": format!("review_{group_id}"),
            "artifact_kind": "media_take",
            "artifact_id": group_id,
            "status": if failed { "needs_human" } else { "passed" },
            "allowed_actions": ["accept"],
        }
    }))
}

pub fn reopen_blueprint(episode_id: &str) -> Result<(), String> {
    invalidate_downstream(episode_id, "blueprint reopened")?;
    let mut record = find_record("production_pipeline", &format!("prod_{episode_id}"))?
        .ok_or_else(|| format!("episode {episode_id} has no production"))?;
    record["status"] = json!("awaiting_blueprint");
    record["state"]["workflow"] = json!({
        "facts_approved": true,
        "shots_approved": false,
        "awaiting_review": "blueprint",
        "stage": "blueprint",
        "status": "awaiting_review",
    });
    if let Some(state) = record.get_mut("state").and_then(Value::as_object_mut) {
        state.remove("blueprint_approval_hash");
        state.remove("timeline_ref");
        state.remove("render_asset_id");
        state.insert("render_status".into(), json!("pending"));
        state.insert("render_dirty".into(), json!(true));
    }
    write_record(episode_id, &record)?;
    crate::library::stamp_pipeline_confirmation(episode_id, false)
}

fn invalidate_downstream(episode_id: &str, reason: &str) -> Result<(), String> {
    for mut group in list_episode_records(episode_id, "shot_group")? {
        if group.get("status").and_then(Value::as_str) == Some("superseded") {
            continue;
        }
        group["status"] = json!("superseded");
        if let Some(state) = group.get_mut("state").and_then(Value::as_object_mut) {
            state.insert("superseded_reason".into(), json!(reason));
            state.remove("guide_video_asset_ref");
            state.remove("guide_stills");
            state.remove("guide_video_duration_sec");
            state.remove("guide_video_source_hash");
            state.remove("guide_source_hash");
            state.insert("guide_video_stale".into(), json!(false));
            state.remove("take_refs");
            state.remove("accepted_take_id");
        }
        write_record(episode_id, &group)?;
    }
    for mut take in list_episode_records(episode_id, "media_take")? {
        if take.get("status").and_then(Value::as_str) == Some("superseded") {
            continue;
        }
        take["status"] = json!("superseded");
        write_record(episode_id, &take)?;
    }
    Ok(())
}

pub fn mark_awaiting_blueprint(episode_id: &str) -> Result<(), String> {
    reopen_blueprint(episode_id)
}

#[allow(dead_code)]
fn write_entity_voice(path: &std::path::Path, voice_id: &str) -> Result<(), String> {
    let mut row = crate::library::read_json(path)?;
    row["voice_id"] = json!(voice_id);
    write_json(path, &row)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn edited_staging_moves_the_shot_or_is_refused() {
        let mark = |id: &str, x: f64| json!({"anchor_id": id, "kind": "character_mark", "position": {"x": x, "y": 0.0, "z": 0.0}});
        let mut pipe = json!({
            "scene_spaces": [{"space_id": "sp", "units": "m", "up_axis": "z", "entities": [], "anchors": [mark("bed", -1.0), mark("door", 2.0)]}],
            "scene_artifacts": {"S1": {"breakdown": {"space_id": "sp"}, "analysis": {"beats": [{"beat_id": "B1"}]},
                "staging": {"positions": [{"character_id": "a", "anchor_id": "bed"}], "moves": []}}},
            "shot_list": [{"shot_id": "SH1", "scene_id": "S1", "source_beat_ids": ["B1"], "shot_size": "medium", "spatial_intent": {}}],
        });
        let at_door =
            json!({"positions": [{"character_id": "a", "anchor_id": "door"}], "moves": []});
        stage_scene(&mut pipe, "S1", &at_door).unwrap();
        assert_eq!(
            pipe["shot_list"][0]["spatial_intent"]["entry_marks"][0]["anchor_id"],
            "door"
        );
        let nowhere =
            json!({"positions": [{"character_id": "a", "anchor_id": "roof"}], "moves": []});
        assert!(stage_scene(&mut pipe, "S1", &nowhere)
            .unwrap_err()
            .contains("roof"));
    }
    use crate::library::{create_series, create_series_episode, update_series, workbench_entities};

    #[test]
    fn a_bound_voice_is_still_there_when_the_episode_is_read_again() {
        let _workspace = crate::paths::TestWorkspace::new();
        let series = create_series("配音", json!({})).expect("series");
        let series_id = series["id"].as_str().unwrap();
        update_series(
            series_id,
            None,
            Some(json!({"characters": [{
                "id": "chr_series", "name": "林", "voice_vendor_id": "male-qn",
                "voice_model_ref": "mm/speech",
            }]})),
        )
        .expect("series roster");
        let created = create_series_episode(series_id, "第一集", 1).expect("episode");
        let episode_id = created["episode"]["id"].as_str().unwrap();
        save_pipeline(
            episode_id,
            &json!({"entity_registry": {"characters": [
                {"character_id": "chr_zhou", "name": "周敏", "scope": "episode"},
                {"character_id": "chr_series", "name": "林", "scope": "series", "decision": "reuse"},
            ], "locations": [], "props": []}}),
        )
        .expect("pipeline");

        let bind = |id: &str| {
            bind_voice(
                episode_id,
                &json!({"character_id": id, "model_ref": "mm/speech", "vendor_voice_id": "female-shaonv", "timbre": "清亮"}),
            )
        };
        bind("chr_zhou").expect("bind");
        assert!(bind("chr_series").unwrap_err().contains("series"));

        let rows = workbench_entities(episode_id).expect("entities")["characters"].clone();
        let voice = |id: &str| {
            let row = rows.as_array().unwrap().iter().find(|row| row["id"] == id);
            row.expect("character")["voice_vendor_id"].clone()
        };
        assert_eq!(voice("chr_zhou"), "female-shaonv");
        assert_eq!(voice("chr_series"), "male-qn");
    }
}
