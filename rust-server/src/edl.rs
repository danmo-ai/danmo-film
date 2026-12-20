use serde_json::{json, Value};

use crate::{
    assets,
    library::{find_episode, find_record, now_stamp, read_json, write_json, write_record},
    media_runtime::live_groups,
    paths::library_root,
    production::production_snapshot,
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
    Ok(json!({
        "timeline": timeline,
        "timeline_ref": reference,
        "timeline_ref_hash": compiled,
        "timeline_hash": compiled,
        "render_status": snap.pointer("/state/render_status").cloned().unwrap_or(json!("pending")),
        "render_dirty": snap.pointer("/state/render_asset_id").is_none(),
        "render_asset_id": snap.pointer("/state/render_asset_id").cloned().unwrap_or(json!("")),
    }))
}

pub fn compile_timeline(episode_id: &str, options: &Value) -> Result<Value, String> {
    crate::media_runtime::require_blueprint_approved(episode_id)?;
    let groups = live_groups(episode_id)?;
    let mut clips = Vec::new();
    let mut cursor = 0.0;
    for group in groups {
        let group_id = crate::media_runtime::group_public_id(&group);
        let take_id = accepted_take_id(&group);
        if take_id.is_empty() {
            return Err(format!("group {group_id} has no accepted take"));
        }
        let take = find_record("media_take", &take_id)?
            .ok_or_else(|| format!("take {take_id} not found"))?;
        let asset_id = take
            .pointer("/state/asset_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        let duration = measured_duration(asset_id)
            .ok_or_else(|| format!("take {take_id} has no measured duration"))?;
        clips.push(json!({
            "clip_id": format!("clip_{group_id}"),
            "group_id": group_id,
            "take_id": take_id,
            "asset_id": asset_id,
            "start_sec": cursor,
            "duration_sec": duration,
        }));
        cursor += duration;
    }
    if clips.is_empty() {
        return Err("EDL compile requires accepted takes".into());
    }
    let fps = options.get("fps").and_then(Value::as_i64).unwrap_or(24);
    let width = options.get("width").and_then(Value::as_i64).unwrap_or(720);
    let height = options
        .get("height")
        .and_then(Value::as_i64)
        .unwrap_or(1280);
    let timeline = json!({
        "timeline_id": format!("prod_{episode_id}_timeline"),
        "production_ref": format!("prod_{episode_id}"),
        "fps": fps,
        "width": width,
        "height": height,
        "duration_sec": cursor,
        "tracks": [{"track_id": "video", "kind": "video", "clips": clips}],
    });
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
    let mut record = find_record("production_pipeline", &format!("prod_{episode_id}"))?
        .ok_or_else(|| format!("episode {episode_id} has no production"))?;
    record["state"]["timeline_ref"] = json!({
        "kind": "timeline",
        "series_id": series_id,
        "artifact_id": artifact_id,
    });
    write_record(episode_id, &record)?;
    timeline_status(episode_id)
}

pub fn save_timeline(episode_id: &str, timeline: &Value) -> Result<Value, String> {
    crate::media_runtime::require_blueprint_approved(episode_id)?;
    let mut status = timeline_status(episode_id)?;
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
    status["timeline"] = timeline.clone();
    Ok(status)
}

pub fn render_timeline(episode_id: &str) -> Result<Value, String> {
    crate::media_runtime::require_blueprint_approved(episode_id)?;
    let status = timeline_status(episode_id)?;
    let timeline = status.get("timeline").cloned().unwrap_or(json!({}));
    let clips = timeline
        .pointer("/tracks/0/clips")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if clips.is_empty() {
        return Err("EDL render requires a compiled timeline with clips".into());
    }
    let mut list = String::new();
    for clip in &clips {
        let asset_id = clip
            .get("asset_id")
            .or_else(|| clip.get("asset_ref"))
            .and_then(Value::as_str)
            .unwrap_or("");
        let asset =
            assets::get(asset_id)?.ok_or_else(|| format!("clip asset {asset_id} not found"))?;
        let escaped = asset.file_path.replace('\'', "'\\''");
        list.push_str(&format!("file '{escaped}'\n"));
    }
    let dir = crate::paths::workspace_dir()
        .join("renders")
        .join(episode_id);
    std::fs::create_dir_all(&dir).map_err(|error| error.to_string())?;
    let list_path = dir.join("concat.txt");
    std::fs::write(&list_path, list).map_err(|error| error.to_string())?;
    let output = dir.join(format!("render_{}.mp4", now_stamp()));
    let copied = std::process::Command::new("ffmpeg")
        .args([
            "-y",
            "-f",
            "concat",
            "-safe",
            "0",
            "-i",
            list_path.to_str().unwrap_or(""),
            "-c",
            "copy",
            output.to_str().unwrap_or(""),
        ])
        .output()
        .map_err(|error| format!("ffmpeg: {error}"))?;
    if !copied.status.success() {
        let encoded = std::process::Command::new("ffmpeg")
            .args([
                "-y",
                "-f",
                "concat",
                "-safe",
                "0",
                "-i",
                list_path.to_str().unwrap_or(""),
                "-c:v",
                "libx264",
                "-c:a",
                "aac",
                output.to_str().unwrap_or(""),
            ])
            .output()
            .map_err(|error| format!("ffmpeg: {error}"))?;
        if !encoded.status.success() {
            return Err(format!(
                "ffmpeg render failed: {}",
                String::from_utf8_lossy(&encoded.stderr)
            ));
        }
    }
    let bytes = std::fs::read(&output).map_err(|error| error.to_string())?;
    let asset_id = assets::create_from_bytes("video", "video/mp4", "film-render", &bytes)?;
    let mut record = find_record("production_pipeline", &format!("prod_{episode_id}"))?
        .ok_or_else(|| format!("episode {episode_id} has no production"))?;
    record["state"]["render_asset_id"] = json!(asset_id);
    record["state"]["render_status"] = json!("rendered");
    write_record(episode_id, &record)?;
    Ok(json!({
        "asset_id": asset_id,
        "output_path": output,
        "timeline_hash": status.get("timeline_hash").cloned().unwrap_or(json!("")),
        "status": "rendered",
    }))
}

pub fn final_review(episode_id: &str) -> Result<Value, String> {
    crate::media_runtime::require_blueprint_approved(episode_id)?;
    let snap = production_snapshot(episode_id)?;
    let render = snap
        .pointer("/state/render_asset_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    if render.is_empty() {
        return Err("final review requires a rendered episode".into());
    }
    let mut record = find_record("production_pipeline", &format!("prod_{episode_id}"))?
        .ok_or_else(|| format!("episode {episode_id} has no production"))?;
    record["status"] = json!("final_approved");
    record["state"]["final_review"] = json!({"status": "approved"});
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
