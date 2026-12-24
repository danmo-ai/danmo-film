use serde_json::{json, Value};

use crate::{
    assets,
    library::{
        find_episode, find_record, load_latest_pipeline, now_stamp, read_json, write_json,
        write_record,
    },
    media_runtime::live_groups,
    paths::library_root,
    production::production_snapshot,
    speech,
    timeline_build::{build_timeline, lay_music_bed, GroupFacts, LineFacts},
    timeline_render, video_plan,
};

pub fn timeline_status(episode_id: &str) -> Result<Value, String> {
    let snap = production_snapshot(episode_id)?;
    let reference = snap
        .pointer("/state/timeline_ref")
        .cloned()
        .ok_or_else(|| format!("episode {episode_id} has no compiled EDL"))?;
    let timeline = load_timeline(episode_id, &reference)?;
    let compiled = reference
        .get("artifact_id")
        .and_then(Value::as_str)
        .unwrap_or("compiled");
    let state = snap.get("state").cloned().unwrap_or(json!({}));
    let render_asset_id = state
        .get("render_asset_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let dirty = render_dirty(&state);
    let approval = state
        .get("final_review_ref")
        .filter(|_| !dirty)
        .cloned()
        .unwrap_or(Value::Null);
    Ok(json!({
        "timeline": timeline,
        "timeline_ref": reference,
        "timeline_ref_hash": compiled,
        "timeline_hash": compiled,
        "render_status": state.get("render_status").cloned().unwrap_or(json!("pending")),
        "render_dirty": dirty,
        "render_asset_id": render_asset_id,
        "final_review_invalid": approval.is_null(),
        "final_review_ref": approval,
    }))
}

/// The last render no longer shows the saved timeline.
fn render_dirty(state: &Value) -> bool {
    state
        .get("render_dirty")
        .and_then(Value::as_bool)
        .unwrap_or(false)
        || state
            .get("render_asset_id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .is_empty()
}

/// A changed timeline outdates the render and any approval of it.
fn mark_changed(record: &mut Value) {
    if let Some(state) = record.get_mut("state").and_then(Value::as_object_mut) {
        state.insert("render_status".into(), json!("pending"));
        state.insert("render_dirty".into(), json!(true));
        state.remove("final_review");
        state.remove("final_review_ref");
    }
}

fn production_record(episode_id: &str) -> Result<Value, String> {
    find_record("production_pipeline", &format!("prod_{episode_id}"))?
        .ok_or_else(|| format!("episode {episode_id} has no production"))
}

/// Repeats the episode's background music under the whole picture.
pub(crate) fn apply_music_bed(episode_id: &str, timeline: &mut Value) -> Result<(), String> {
    let snap = production_snapshot(episode_id)?;
    let Some(bed) = snap.pointer("/state/music_bed") else {
        return Ok(());
    };
    let asset_id = bed.get("asset_id").and_then(Value::as_str).unwrap_or("");
    if asset_id.is_empty() {
        return Ok(());
    }
    let length = measured_duration(asset_id)
        .ok_or_else(|| format!("background music {asset_id} has no measured duration"))?;
    let gain = bed.get("gain").and_then(Value::as_f64).unwrap_or(1.0);
    lay_music_bed(timeline, asset_id, length, gain);
    Ok(())
}

pub fn compile_timeline(episode_id: &str, options: &Value) -> Result<Value, String> {
    crate::media_runtime::require_blueprint_approved(episode_id)?;
    let pipe = load_latest_pipeline(episode_id)?;
    let mut groups = Vec::new();
    for group in live_groups(episode_id)? {
        groups.push(group_facts(&pipe, &group)?);
    }
    if groups.is_empty() {
        return Err("EDL compile requires accepted takes".into());
    }
    let size = video_plan::episode_output_size(episode_id, "");
    let (default_width, default_height) = video_plan::parse_size(&size)
        .ok_or_else(|| format!("output size {size} must be WIDTHxHEIGHT"))?;
    let option = |key: &str| {
        options
            .get(key)
            .and_then(Value::as_i64)
            .filter(|value| *value > 0)
    };
    let mut timeline = build_timeline(
        episode_id,
        option("fps").unwrap_or(24),
        option("width").unwrap_or(i64::from(default_width)),
        option("height").unwrap_or(i64::from(default_height)),
        &groups,
    )?;
    apply_music_bed(episode_id, &mut timeline)?;
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let artifact_id = format!("prod_{episode_id}_timeline");
    let path = library_root()
        .join("series")
        .join(series_id)
        .join("artifacts")
        .join("timelines")
        .join(format!("{artifact_id}.json"));
    write_json(
        &path,
        &json!({
            "kind": "timeline",
            "artifact_id": artifact_id,
            "created_at": now_stamp(),
            "body": timeline,
        }),
    )?;
    let mut record = production_record(episode_id)?;
    record["state"]["timeline_ref"] = json!({
        "kind": "timeline",
        "series_id": series_id,
        "artifact_id": artifact_id,
    });
    mark_changed(&mut record);
    write_record(episode_id, &record)?;
    timeline_status(episode_id)
}

pub fn save_timeline(episode_id: &str, timeline: &Value) -> Result<Value, String> {
    crate::media_runtime::require_blueprint_approved(episode_id)?;
    let status = timeline_status(episode_id)?;
    let series_id = status
        .pointer("/timeline_ref/series_id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    let artifact_id = status
        .pointer("/timeline_ref/artifact_id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    let path = library_root()
        .join("series")
        .join(&series_id)
        .join("artifacts")
        .join("timelines")
        .join(format!("{artifact_id}.json"));
    write_json(
        &path,
        &json!({
            "kind": "timeline",
            "artifact_id": artifact_id,
            "created_at": now_stamp(),
            "body": timeline,
        }),
    )?;
    let mut record = production_record(episode_id)?;
    mark_changed(&mut record);
    write_record(episode_id, &record)?;
    timeline_status(episode_id)
}

pub fn render_timeline(episode_id: &str) -> Result<Value, String> {
    crate::media_runtime::require_blueprint_approved(episode_id)?;
    let status = timeline_status(episode_id)?;
    let timeline = status.get("timeline").cloned().unwrap_or(json!({}));
    let dir = crate::paths::workspace_dir()
        .join("renders")
        .join(episode_id);
    let rendered = timeline_render::render(
        &timeline,
        |asset_id| {
            let asset =
                assets::get(asset_id)?.ok_or_else(|| format!("clip asset {asset_id} not found"))?;
            Ok(assets::resolved_path(&asset))
        },
        &dir,
        &format!("render_{}", now_stamp()),
    )?;
    let output = rendered.video;
    let bytes = std::fs::read(&output).map_err(|error| error.to_string())?;
    let asset_id = assets::create_from_bytes("video", "video/mp4", "film-render", &bytes)?;
    let mut record = production_record(episode_id)?;
    mark_changed(&mut record);
    record["state"]["render_asset_id"] = json!(asset_id);
    record["state"]["render_status"] = json!("rendered");
    record["state"]["render_dirty"] = json!(false);
    write_record(episode_id, &record)?;
    Ok(json!({
        "asset_id": asset_id,
        "output_path": output,
        "subtitles_path": rendered.subtitles,
        "timeline_hash": status.get("timeline_hash").cloned().unwrap_or(json!("")),
        "status": "rendered",
    }))
}

pub fn final_review(episode_id: &str, body: &Value) -> Result<Value, String> {
    crate::media_runtime::require_blueprint_approved(episode_id)?;
    let status = timeline_status(episode_id)?;
    if status["render_dirty"] != json!(false) {
        return Err("final review requires a render of the current timeline".into());
    }
    let text = |key: &str| {
        body.get(key)
            .and_then(Value::as_str)
            .unwrap_or("")
            .trim()
            .to_string()
    };
    let approved_by = text("approved_by");
    if approved_by.is_empty() {
        return Err("approved_by is required".into());
    }
    let mut record = production_record(episode_id)?;
    record["state"]["final_review"] = json!({"status": "approved"});
    record["state"]["final_review_ref"] = json!({
        "kind": "final_review",
        "artifact_id": status["render_asset_id"],
        "approved_by": approved_by,
        "note": text("note"),
        "approved_at": now_stamp(),
    });
    write_record(episode_id, &record)?;
    production_snapshot(episode_id)
}

fn load_timeline(episode_id: &str, reference: &Value) -> Result<Value, String> {
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let series_id = reference
        .get("series_id")
        .and_then(Value::as_str)
        .or_else(|| episode.value.get("series_id").and_then(Value::as_str))
        .unwrap_or("");
    let artifact_id = reference
        .get("artifact_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let path = library_root()
        .join("series")
        .join(series_id)
        .join("artifacts")
        .join("timelines")
        .join(format!("{artifact_id}.json"));
    let env = read_json(&path)?;
    Ok(env.get("body").cloned().unwrap_or(env))
}

fn group_facts(pipe: &Value, group: &Value) -> Result<GroupFacts, String> {
    let group_id = crate::media_runtime::group_public_id(group);
    let take_id = accepted_take_id(group);
    if take_id.is_empty() {
        return Err(format!("group {group_id} has no accepted take"));
    }
    let take =
        find_record("media_take", &take_id)?.ok_or_else(|| format!("take {take_id} not found"))?;
    let asset_id = take
        .pointer("/state/asset_id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    let measured_sec = measured_duration(&asset_id)
        .ok_or_else(|| format!("take {take_id} has no measured duration"))?;
    let native_audio = match take
        .pointer("/state/generate_audio")
        .and_then(Value::as_bool)
    {
        Some(value) => value,
        None => assets::get(&asset_id)?
            .is_some_and(|asset| timeline_render::has_audio_stream(&assets::resolved_path(&asset))),
    };
    let lines = group_lines(pipe, group)?;
    Ok(GroupFacts {
        planned_sec: group
            .pointer("/state/duration_sec")
            .and_then(Value::as_f64)
            .unwrap_or(0.0),
        group_id,
        take_id,
        asset_id,
        measured_sec,
        native_audio,
        still: false,
        lines,
    })
}

pub(crate) fn group_lines(pipe: &Value, group: &Value) -> Result<Vec<LineFacts>, String> {
    let mut lines = Vec::new();
    let mut shot_start_sec = 0.0;
    for shot in video_plan::group_shots(pipe, group) {
        for line in speech::spoken_lines(shot) {
            let audio = match speech::audio_asset(line) {
                Some(id) => Some((
                    id.to_string(),
                    measured_duration(id)
                        .ok_or_else(|| format!("dialogue audio {id} has no measured duration"))?,
                )),
                None => None,
            };
            let text = |key: &str| {
                line.get(key)
                    .and_then(Value::as_str)
                    .unwrap_or("")
                    .trim()
                    .to_string()
            };
            lines.push(LineFacts {
                text: text("text"),
                speaker: text("speaker_id"),
                voiceover: speech::is_voiceover(line),
                shot_start_sec,
                audio,
            });
        }
        shot_start_sec += crate::grouping::duration(shot);
    }
    Ok(lines)
}

fn accepted_take_id(group: &Value) -> String {
    if let Some(refs) = group.pointer("/state/take_refs").and_then(Value::as_array) {
        for raw in refs {
            let take_id = raw.get("artifact_id").and_then(Value::as_str).unwrap_or("");
            if let Ok(Some(take)) = find_record("media_take", take_id) {
                if take.get("status").and_then(Value::as_str) == Some("accepted") {
                    return take_id.to_string();
                }
            }
        }
    }
    String::new()
}

fn measured_duration(asset_id: &str) -> Option<f64> {
    let asset = assets::get(asset_id).ok().flatten()?;
    if let Some(duration) = asset.metadata.get("duration_sec").and_then(Value::as_f64) {
        if duration > 0.0 {
            return Some(duration);
        }
    }
    let output = std::process::Command::new("ffprobe")
        .args([
            "-v",
            "error",
            "-show_entries",
            "format=duration",
            "-of",
            "default=noprint_wrappers=1:nokey=1",
            &asset.file_path,
        ])
        .output()
        .ok()?;
    String::from_utf8_lossy(&output.stdout).trim().parse().ok()
}
