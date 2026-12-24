//! Preview-first media: one still per shot group, reviewed as an animatic and
//! then used as the video's first frame.

use serde_json::{json, Value};

use crate::{
    assets, edl, generation,
    jobs::JobStore,
    library::{load_latest_pipeline, now_stamp, sha256_hex, write_record},
    media_runtime::{group_public_id, live_groups, require_blueprint_approved, require_live_group},
    timeline_build::{build_timeline, GroupFacts},
    timeline_render, video_plan,
};

fn state_text<'a>(group: &'a Value, key: &str) -> &'a str {
    group
        .pointer(&format!("/state/{key}"))
        .and_then(Value::as_str)
        .unwrap_or("")
}

fn save_still(
    episode_id: &str,
    group_id: &str,
    asset_id: &str,
    input_hash: &str,
) -> Result<Value, String> {
    let mut group = require_live_group(episode_id, group_id)?;
    group["state"]["still_asset_ref"] = json!(asset_id);
    group["state"]["still_input_hash"] = json!(input_hash);
    group["state"]["still_approved"] = json!(false);
    group["updated_at"] = json!(now_stamp());
    write_record(episode_id, &group)?;
    Ok(json!({"group_id": group_id, "asset_id": asset_id, "approved": false}))
}

/// Generates the group's still, or binds `asset_id` when the body names one.
/// Either way it needs a new review before a video may start from it.
pub async fn create(
    jobs: &JobStore,
    episode_id: &str,
    group_id: &str,
    body: &Value,
) -> Result<Value, String> {
    require_blueprint_approved(episode_id)?;
    let group = require_live_group(episode_id, group_id)?;
    let text = |key: &str| body.get(key).and_then(Value::as_str).unwrap_or("").trim();
    let chosen = text("asset_id");
    if !chosen.is_empty() {
        let asset = assets::get(chosen)?.ok_or_else(|| format!("asset {chosen} not found"))?;
        if asset.kind != "image" {
            return Err("a still must be an image asset".into());
        }
        return save_still(episode_id, group_id, chosen, "");
    }
    let pipe = load_latest_pipeline(episode_id)?;
    let size = video_plan::episode_output_size(episode_id, text("output_size"));
    let request = video_plan::plan_still(episode_id, &group, &pipe, &size, text("style_anchor"))?;
    if !request.missing_cast.is_empty() {
        return Err(format!(
            "出场角色缺少参考图：{}",
            request.missing_cast.join("、")
        ));
    }
    if request.prompt.is_empty() {
        return Err(format!("group {group_id} has no picture description"));
    }
    let model = video_plan::still_model(episode_id, text("model_profile"));
    let shot_id = group
        .pointer("/state/shot_ids/0")
        .and_then(Value::as_str)
        .unwrap_or("");
    let result = generation::submit_image(
        jobs,
        &json!({
            "model": model,
            "prompt": request.prompt,
            "negative_prompt": request.negative_prompt,
            "size": size,
            "reference_asset_ids": request.reference_asset_ids,
            "metadata": {"long_video_episode_id": episode_id, "long_video_shot_id": shot_id},
        }),
    )
    .await?;
    let asset_id = result
        .pointer("/asset_ids/0")
        .and_then(Value::as_str)
        .ok_or_else(|| "image provider returned no asset".to_string())?;
    save_still(episode_id, group_id, asset_id, &request.input_hash())
}

/// Marks reviewed stills. An empty `group_ids` means every group with a still.
pub fn approve(episode_id: &str, body: &Value) -> Result<Value, String> {
    require_blueprint_approved(episode_id)?;
    let approved = body.get("approved").and_then(Value::as_bool) != Some(false);
    let wanted: Vec<&str> = body
        .get("group_ids")
        .and_then(Value::as_array)
        .map(|ids| ids.iter().filter_map(Value::as_str).collect())
        .unwrap_or_default();
    let mut changed = Vec::new();
    for mut group in live_groups(episode_id)? {
        let group_id = group_public_id(&group);
        if (!wanted.is_empty() && !wanted.contains(&group_id.as_str()))
            || state_text(&group, "still_asset_ref").is_empty()
        {
            continue;
        }
        group["state"]["still_approved"] = json!(approved);
        group["updated_at"] = json!(now_stamp());
        write_record(episode_id, &group)?;
        changed.push(group_id);
    }
    if changed.is_empty() {
        return Err("没有可审的静帧，请先生成".into());
    }
    Ok(json!({"group_ids": changed, "approved": approved}))
}

/// The episode cut from its stills at planned lengths, with subtitles and any
/// dubbed lines, so pacing and staging are judged before paying for video.
pub fn animatic(episode_id: &str) -> Result<Value, String> {
    require_blueprint_approved(episode_id)?;
    let pipe = load_latest_pipeline(episode_id)?;
    let order: Vec<&str> = pipe
        .get("shot_list")
        .and_then(Value::as_array)
        .map(|shots| {
            shots
                .iter()
                .filter_map(|shot| shot.get("shot_id").and_then(Value::as_str))
                .collect()
        })
        .unwrap_or_default();
    let mut groups = live_groups(episode_id)?;
    groups.sort_by_key(|group| {
        let first = group.pointer("/state/shot_ids/0").and_then(Value::as_str);
        order.iter().position(|id| Some(*id) == first)
    });
    let mut facts = Vec::new();
    let mut missing = Vec::new();
    for group in &groups {
        let group_id = group_public_id(group);
        let still = state_text(group, "still_asset_ref");
        if still.is_empty() {
            missing.push(group_id);
            continue;
        }
        let planned = group
            .pointer("/state/duration_sec")
            .and_then(Value::as_f64)
            .unwrap_or(0.0);
        facts.push(GroupFacts {
            group_id,
            take_id: "still".into(),
            asset_id: still.to_string(),
            planned_sec: planned,
            measured_sec: planned,
            native_audio: false,
            still: true,
            lines: edl::group_lines(&pipe, group)?,
        });
    }
    if facts.is_empty() || !missing.is_empty() {
        return Err(format!("这些镜头还没有静帧：{}", missing.join("、")));
    }
    let size = video_plan::episode_output_size(episode_id, "");
    let (width, height) = video_plan::parse_size(&size)
        .ok_or_else(|| format!("output size {size} must be WIDTHxHEIGHT"))?;
    let mut timeline = build_timeline(episode_id, 24, width.into(), height.into(), &facts)?;
    edl::apply_music_bed(episode_id, &mut timeline)?;
    let dir = crate::paths::workspace_dir()
        .join("renders")
        .join(episode_id);
    let rendered = timeline_render::render(
        &timeline,
        |asset_id| {
            assets::get(asset_id)?
                .map(|asset| assets::resolved_path(&asset))
                .ok_or_else(|| format!("asset {asset_id} not found"))
        },
        &dir,
        &format!("animatic_{}", now_stamp()),
    )?;
    let bytes = std::fs::read(&rendered.video).map_err(|error| error.to_string())?;
    let asset_id = assets::create_from_bytes("video", "video/mp4", "film-animatic", &bytes)?;
    Ok(json!({
        "asset_id": asset_id,
        "file_url": format!("/api/assets/{asset_id}/file"),
        "timeline_hash": sha256_hex(&bytes),
        "status": "ready",
        "warnings": timeline["warnings"],
    }))
}
