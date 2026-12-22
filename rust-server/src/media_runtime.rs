use serde_json::{json, Value};

use crate::{
    assets,
    gate_stages::run_media_gate,
    library::{
        find_episode, find_record, list_episode_records, load_latest_pipeline, now_stamp,
        read_json, write_record,
    },
    paths::library_root,
    production::production_snapshot,
};

pub fn group_public_id(record: &Value) -> String {
    let id = record.get("id").and_then(Value::as_str).unwrap_or("");
    if let Some((_, group_id)) = id.rsplit_once("_group_") {
        return group_id.to_string();
    }
    record
        .pointer("/state/compiled_group_id")
        .and_then(Value::as_str)
        .unwrap_or(id)
        .to_string()
}

pub fn live_groups(episode_id: &str) -> Result<Vec<Value>, String> {
    let production_id = format!("prod_{episode_id}");
    let mut rows = list_episode_records(episode_id, "shot_group")?;
    rows.retain(|group| {
        group.get("status").and_then(Value::as_str) != Some("superseded")
            && group
                .pointer("/state/superseded_reason")
                .and_then(Value::as_str)
                .unwrap_or("")
                .is_empty()
            && (group
                .pointer("/state/production_id")
                .and_then(Value::as_str)
                .unwrap_or(&production_id)
                == production_id
                || group.pointer("/state/production_id").is_none())
    });
    rows.sort_by_key(group_public_id);
    Ok(rows)
}

pub fn find_group(episode_id: &str, group_id: &str) -> Result<Value, String> {
    let record_id = format!("prod_{episode_id}_group_{group_id}");
    if let Some(row) = find_record("shot_group", &record_id)? {
        return Ok(row);
    }
    live_groups(episode_id)?
        .into_iter()
        .find(|row| group_public_id(row) == group_id)
        .ok_or_else(|| format!("shot group {group_id} not found"))
}

pub fn require_live_group(episode_id: &str, group_id: &str) -> Result<Value, String> {
    let group = find_group(episode_id, group_id)?;
    let superseded = group.get("status").and_then(Value::as_str) == Some("superseded")
        || !group
            .pointer("/state/superseded_reason")
            .and_then(Value::as_str)
            .unwrap_or("")
            .is_empty();
    if superseded {
        return Err(format!(
            "shot group {group_id} was invalidated; reapprove the blueprint and compile groups again"
        ));
    }
    Ok(group)
}

pub fn require_blueprint_approved(episode_id: &str) -> Result<(), String> {
    let snap = production_snapshot(episode_id)?;
    if snap.get("status").and_then(Value::as_str) != Some("blueprint_approved") {
        return Err("blueprint is not approved".into());
    }
    Ok(())
}

pub fn preview_groups(
    episode_id: &str,
    model_profile: &str,
    output_size: &str,
) -> Result<Value, String> {
    ensure_groups(episode_id)?;
    let pipe = load_latest_pipeline(episode_id).unwrap_or(json!({}));
    let mut groups = Vec::new();
    for record in live_groups(episode_id)? {
        groups.push(preview_one(
            episode_id,
            &record,
            &pipe,
            model_profile,
            output_size,
        )?);
    }
    Ok(json!({ "groups": groups }))
}

pub fn compile_groups(episode_id: &str, output_size: &str) -> Result<Value, String> {
    let snap = production_snapshot(episode_id)?;
    if snap.get("status").and_then(Value::as_str) != Some("blueprint_approved") {
        return Err("compile.groups requires blueprint approval".into());
    }
    ensure_groups(episode_id)?;
    let pipe = load_latest_pipeline(episode_id).unwrap_or(json!({}));
    let groups = live_groups(episode_id)?;
    let gate = run_media_gate(&pipe, &groups);
    if gate.blocking {
        return Err(format!(
            "media gate blocked compile: {}",
            gate.findings
                .first()
                .map(|item| item.problem.clone())
                .unwrap_or_else(|| "blocking finding".into())
        ));
    }
    let mut views = Vec::new();
    for record in &groups {
        let preview = preview_one(episode_id, record, &pipe, "", output_size)?;
        views.push(json!({
            "group_id": preview.get("group_id").cloned().unwrap_or(json!("")),
            "scene_id": preview.get("scene_id").cloned().unwrap_or(json!("")),
            "shot_ids": preview.get("shot_ids").cloned().unwrap_or(json!([])),
            "duration_sec": preview.get("duration_sec").cloned().unwrap_or(json!(0)),
            "generation_semantic": preview.get("generation_semantic").cloned().unwrap_or(json!("t2v")),
            "control_mode": preview.get("control_mode").cloned().unwrap_or(json!("reference")),
            "request_hash": record.pointer("/state/request_hash").cloned().unwrap_or(json!("")),
            "group_ref": record.pointer("/state/group_ref").cloned().unwrap_or(json!({})),
            "package_ref": record.pointer("/state/package_ref").cloned().unwrap_or(json!({})),
            "status": record.get("status").cloned().unwrap_or(json!("")),
            "continuation_frame_asset_ref": record.pointer("/state/continuation_frame_asset_ref").cloned(),
            "continuation_video_asset_ref": record.pointer("/state/continuation_video_asset_ref").cloned(),
        }));
    }
    Ok(json!({ "groups": views, "gate": gate }))
}

pub fn bind_guide(episode_id: &str, group_id: &str, asset_id: &str) -> Result<Value, String> {
    require_blueprint_approved(episode_id)?;
    let asset = assets::get(asset_id)?.ok_or_else(|| format!("asset not found: {asset_id}"))?;
    if asset.kind != "video" {
        return Err("guide video must be a Film video asset".into());
    }
    let path = assets::resolved_path(&asset);
    let duration = crate::previz_render::video_duration(&path).map_err(|error| {
        format!("guide video must be ffprobe-readable with positive duration: {error}")
    })?;
    if duration <= 0.0 {
        return Err("guide video must be ffprobe-readable with positive duration".into());
    }
    let mut group = require_live_group(episode_id, group_id)?;
    let expected_duration = group
        .pointer("/state/duration_sec")
        .and_then(Value::as_f64)
        .unwrap_or(0.0);
    if expected_duration > 0.0 && (duration - expected_duration).abs() > 1.0 / 24.0 + 0.01 {
        return Err(format!(
            "guide video duration {duration:.3}s does not match group duration {expected_duration:.3}s"
        ));
    }
    if let Some(cut) = asset.metadata.get("previz_cut_count") {
        let count = cut
            .as_i64()
            .or_else(|| cut.as_f64().map(|value| value as i64))
            .unwrap_or(0);
        if count != 1 {
            return Err("guide video must contain exactly one continuous camera take".into());
        }
    }
    if let Some(bound_group) = asset.metadata.get("shot_group_id").and_then(Value::as_str) {
        if !bound_group.is_empty() && bound_group != group_id {
            return Err("guide video belongs to another shot group".into());
        }
    }
    group["state"]["guide_video_asset_ref"] = json!(asset_id);
    group["state"]["guide_video_stale"] = json!(false);
    group["state"]["guide_video_duration_sec"] = json!(duration);
    group["updated_at"] = json!(now_stamp());
    write_record(episode_id, &group)?;
    Ok(json!({
        "group_id": group_id,
        "guide_video_asset_ref": asset_id,
        "guide_video_duration_sec": duration,
        "guide_video_stale": false,
    }))
}

pub fn unbind_guide(episode_id: &str, group_id: &str) -> Result<Value, String> {
    require_blueprint_approved(episode_id)?;
    let mut group = require_live_group(episode_id, group_id)?;
    if let Some(state) = group.get_mut("state").and_then(Value::as_object_mut) {
        state.remove("guide_video_asset_ref");
        state.insert("guide_video_stale".into(), json!(false));
    }
    group["updated_at"] = json!(now_stamp());
    write_record(episode_id, &group)?;
    Ok(json!({ "group_id": group_id, "guide_video_asset_ref": "" }))
}

pub fn assemble_group_prompt(pipe: &Value, group: &Value) -> String {
    let shot_ids = group
        .pointer("/state/shot_ids")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let mut blocks = Vec::new();
    for shot_id in shot_ids {
        let Some(id) = shot_id.as_str() else { continue };
        let shot = shot_by_id(pipe, id);
        let package = shot
            .filter(|row| shot_has_prompt(row))
            .or_else(|| package_by_shot(pipe, id));
        if shot.is_none() && package.is_none() {
            continue;
        }
        blocks.push(assemble_shot_prompt(shot, package, pipe));
    }
    if blocks.len() > 1 {
        blocks = blocks
            .into_iter()
            .enumerate()
            .map(|(index, block)| format!("第 {} 段\n{block}", index + 1))
            .collect();
    }
    blocks.join("\n\n")
}

/// Provider-facing prompt. Video models read film language, not Film's
/// internal ids, enums or metric coordinates, so every structured field is
/// translated here and ids are resolved to registry names.
fn assemble_shot_prompt(shot: Option<&Value>, package: Option<&Value>, pipe: &Value) -> String {
    let mut lines = Vec::new();
    if let Some(shot) = shot {
        if let Some(duration) = shot.get("duration_sec").and_then(Value::as_f64) {
            lines.push(format!("时长：{duration} 秒，一个连续镜头，不切镜。"));
        }
        push_fact(&mut lines, "镜头", camera_language(shot));
        push_fact(&mut lines, "构图", text_field(shot, "composition"));
        push_fact(&mut lines, "出场人物", cast_summary(shot, pipe));
        push_fact(&mut lines, "站位", blocking_language(shot, pipe));
        push_fact(&mut lines, "表演", performance_language(shot, pipe));
        push_fact(&mut lines, "衔接", transition_language(shot));
        if let Some(rows) = shot.get("dialogue_lines").and_then(Value::as_array) {
            for line in rows {
                let text = text_field(line, "text");
                if text.is_empty() {
                    continue;
                }
                if speech_kind(line) == "voiceover" {
                    lines.push(format!("旁白：{text}"));
                    continue;
                }
                let speaker = {
                    let name = text_field(line, "speaker_name");
                    if name.is_empty() {
                        character_name(pipe, &text_field(line, "speaker_id"))
                    } else {
                        name
                    }
                };
                let off = if text_field(line, "visibility") == "off_camera" {
                    "，画外音"
                } else {
                    ""
                };
                if speaker.is_empty() {
                    lines.push(format!("台词{off}：{text}"));
                } else {
                    lines.push(format!("台词（{speaker}{off}）：{text}"));
                }
            }
        }
        push_fact(&mut lines, "道具", prop_names(shot, pipe));
    }
    if let Some(package) = package {
        push_fact(&mut lines, "起始画面", text_field(package, "start_visual"));
        push_fact(&mut lines, "画面", text_field(package, "video_prompt"));
        push_fact(&mut lines, "结束画面", text_field(package, "end_visual"));
        push_fact(&mut lines, "声音", text_field(package, "audio_prompt"));
        push_fact(&mut lines, "避免", text_field(package, "negative_prompt"));
    }
    lines.join("\n")
}

pub fn shot_size_label(size: &str) -> &'static str {
    match size {
        "extreme_wide" => "大远景",
        "wide" => "全景",
        "medium" => "中景",
        "medium_close" => "中近景",
        "close" => "近景特写",
        "extreme_close" => "大特写",
        "insert" => "插入特写",
        "empty" => "空镜",
        _ => "",
    }
}

fn camera_angle_label(angle: &str) -> &'static str {
    match angle {
        "eye" => "平视",
        "high" => "俯拍",
        "low" => "仰拍",
        "overhead" => "顶拍",
        _ => "",
    }
}

fn camera_move_label(movement: &str) -> &'static str {
    match movement {
        "static" => "固定机位",
        "push_in" => "缓慢推近",
        "pull_out" => "缓慢拉远",
        "pan" => "摇镜",
        "track" => "横移跟拍",
        "handheld" => "手持跟随",
        _ => "",
    }
}

fn camera_language(shot: &Value) -> String {
    let mut parts = Vec::new();
    let size = shot_size_label(&text_field(shot, "shot_size"));
    if !size.is_empty() {
        parts.push(size.to_string());
    }
    let camera = shot.pointer("/spatial/camera");
    let start = camera.and_then(|row| row.get("start"));
    let end = camera.and_then(|row| row.get("end")).or(start);
    let angle = camera_angle_label(&text_field(shot, "camera_angle"));
    if !angle.is_empty() {
        parts.push(angle.to_string());
    } else if let Some(start) = start {
        parts.push(derived_angle(start).to_string());
    }
    if let Some(lens) = start
        .and_then(|row| row.get("lens_mm"))
        .and_then(Value::as_f64)
    {
        parts.push(
            if lens < 28.0 {
                "广角"
            } else if lens <= 60.0 {
                "标准焦段"
            } else {
                "长焦压缩"
            }
            .to_string(),
        );
    }
    let movement = camera_move_label(&text_field(shot, "camera_move"));
    if !movement.is_empty() {
        parts.push(movement.to_string());
    } else if let (Some(start), Some(end)) = (start, end) {
        parts.push(derived_movement(start, end).to_string());
    }
    parts.retain(|part| !part.is_empty());
    parts.join("，")
}

fn derived_angle(pose: &Value) -> &'static str {
    let position = pose.get("position").cloned().unwrap_or(Value::Null);
    let target = pose.get("target").cloned().unwrap_or(Value::Null);
    let dx = num(&target, "x") - num(&position, "x");
    let dy = num(&target, "y") - num(&position, "y");
    let dz = num(&target, "z") - num(&position, "z");
    let pitch = dz.atan2((dx * dx + dy * dy).sqrt()).to_degrees();
    if pitch < -45.0 {
        "顶拍"
    } else if pitch < -10.0 {
        "俯拍"
    } else if pitch > 10.0 {
        "仰拍"
    } else {
        "平视"
    }
}

fn derived_movement(start: &Value, end: &Value) -> &'static str {
    let from = start.get("position").cloned().unwrap_or(Value::Null);
    let to = end.get("position").cloned().unwrap_or(Value::Null);
    let target = start.get("target").cloned().unwrap_or(Value::Null);
    let travel = distance(&from, &to);
    if travel < 0.05 {
        return "固定机位";
    }
    let closer = distance(&from, &target) - distance(&to, &target);
    if closer > travel * 0.5 {
        "缓慢推近"
    } else if closer < -travel * 0.5 {
        "缓慢拉远"
    } else {
        "横移"
    }
}

fn distance(left: &Value, right: &Value) -> f64 {
    let dx = num(left, "x") - num(right, "x");
    let dy = num(left, "y") - num(right, "y");
    let dz = num(left, "z") - num(right, "z");
    (dx * dx + dy * dy + dz * dz).sqrt()
}

fn num(value: &Value, key: &str) -> f64 {
    value.get(key).and_then(Value::as_f64).unwrap_or(0.0)
}

fn registry_row<'a>(
    pipe: &'a Value,
    collection: &str,
    id_key: &str,
    id: &str,
) -> Option<&'a Value> {
    if id.is_empty() {
        return None;
    }
    pipe.pointer(&format!("/entity_registry/{collection}"))
        .and_then(Value::as_array)?
        .iter()
        .find(|row| {
            row.get(id_key)
                .or_else(|| row.get("id"))
                .and_then(Value::as_str)
                == Some(id)
        })
}

fn character_name(pipe: &Value, id: &str) -> String {
    registry_row(pipe, "characters", "character_id", id)
        .map(|row| text_field(row, "name"))
        .filter(|name| !name.is_empty())
        .unwrap_or_default()
}

fn cast_summary(shot: &Value, pipe: &Value) -> String {
    shot.get("cast_bindings")
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter_map(|binding| {
                    let id = text_field(binding, "character_id");
                    let character = registry_row(pipe, "characters", "character_id", &id)?;
                    let name = text_field(character, "name");
                    if name.is_empty() {
                        return None;
                    }
                    let look_id = text_field(binding, "look_id");
                    let label = character
                        .get("looks")
                        .and_then(Value::as_array)
                        .and_then(|looks| {
                            looks.iter().find(|look| {
                                look.get("look_id")
                                    .or_else(|| look.get("id"))
                                    .and_then(Value::as_str)
                                    == Some(look_id.as_str())
                            })
                        })
                        .map(|look| text_field(look, "label"))
                        .unwrap_or_default();
                    Some(if label.is_empty() {
                        name
                    } else {
                        format!("{name}（{label}）")
                    })
                })
                .collect::<Vec<_>>()
                .join("、")
        })
        .unwrap_or_default()
}

fn prop_names(shot: &Value, pipe: &Value) -> String {
    shot.get("prop_ids")
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter_map(Value::as_str)
                .filter_map(|id| registry_row(pipe, "props", "prop_id", id))
                .map(|row| text_field(row, "name"))
                .filter(|name| !name.is_empty())
                .collect::<Vec<_>>()
                .join("、")
        })
        .unwrap_or_default()
}

fn screen_side_label(side: &str) -> &'static str {
    match side {
        "left" => "画面左侧",
        "right" => "画面右侧",
        "center" => "画面中央",
        _ => "",
    }
}

fn blocking_language(shot: &Value, pipe: &Value) -> String {
    let Some(blocking) = shot.get("blocking") else {
        return String::new();
    };
    let mut parts = Vec::new();
    for subject in blocking
        .get("subjects")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default()
    {
        let name = character_name(pipe, &text_field(&subject, "character_id"));
        let start = screen_side_label(&text_field(&subject, "screen_side"));
        if name.is_empty() || start.is_empty() {
            continue;
        }
        let end = screen_side_label(&text_field(&subject, "exit_screen_side"));
        if end.is_empty() || end == start {
            parts.push(format!("{name}在{start}"));
        } else {
            parts.push(format!("{name}从{start}移到{end}"));
        }
    }
    for (key, verb) in [("enters", "入画"), ("exits", "出画，本镜之后不再出现")] {
        for id in blocking
            .get(key)
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default()
        {
            let name = character_name(pipe, id.as_str().unwrap_or(""));
            if !name.is_empty() {
                parts.push(format!("{name}{verb}"));
            }
        }
    }
    parts.join("；")
}

fn performance_language(shot: &Value, pipe: &Value) -> String {
    shot.get("performance")
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter_map(|row| {
                    let name = character_name(pipe, &text_field(row, "character_id"));
                    let parts = ["action", "emotion", "subtext"]
                        .iter()
                        .map(|key| text_field(row, key))
                        .filter(|text| !text.is_empty())
                        .collect::<Vec<_>>();
                    if name.is_empty() || parts.is_empty() {
                        None
                    } else {
                        Some(format!("{name}：{}", parts.join("，")))
                    }
                })
                .collect::<Vec<_>>()
                .join("；")
        })
        .unwrap_or_default()
}

fn transition_language(shot: &Value) -> String {
    let Some(seam) = shot.get("transition_in") else {
        return String::new();
    };
    let mut parts = Vec::new();
    match text_field(seam, "continuity").as_str() {
        "pixel_frame" => parts.push("首帧与上一镜尾帧完全连续".to_string()),
        "pixel_video" => parts.push("动作从上一镜无缝延续".to_string()),
        _ => {}
    }
    match text_field(seam, "kind").as_str() {
        "cut_on_action" => parts.push("承接上一镜动作切入".to_string()),
        "match_cut" => parts.push("与上一镜形状或动作匹配".to_string()),
        "dissolve" => parts.push("由上一镜叠化进入".to_string()),
        "fade" => parts.push("由黑场渐显".to_string()),
        _ => {}
    }
    let handoff = text_field(seam, "handoff");
    if !handoff.is_empty() {
        parts.push(handoff);
    }
    parts.join("，")
}

fn push_fact(lines: &mut Vec<String>, label: &str, value: String) {
    if !value.is_empty() {
        lines.push(format!("{label}：{value}"));
    }
}

fn text_field(value: &Value, key: &str) -> String {
    value
        .get(key)
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim()
        .to_string()
}

fn blocking_summary(blocking: &Value) -> String {
    let Some(subjects) = blocking.get("subjects").and_then(Value::as_array) else {
        return String::new();
    };
    subjects
        .iter()
        .map(|subject| {
            let id = text_field(subject, "character_id");
            let side = text_field(subject, "screen_side");
            let facing = text_field(subject, "facing");
            [id, side, facing]
                .into_iter()
                .filter(|part| !part.is_empty())
                .collect::<Vec<_>>()
                .join(" ")
        })
        .filter(|part| !part.is_empty())
        .collect::<Vec<_>>()
        .join("；")
}

fn ensure_groups(episode_id: &str) -> Result<(), String> {
    if !live_groups(episode_id)?.is_empty() {
        return Ok(());
    }
    let snap = production_snapshot(episode_id)?;
    if snap.get("status").and_then(Value::as_str) != Some("blueprint_approved") {
        return Err("shot groups are compiled only after blueprint approval".into());
    }
    let pipe = load_latest_pipeline(episode_id)?;
    let shots = pipe
        .get("shot_list")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if shots.is_empty() {
        return Err("compile.groups requires an approved shot list".into());
    }
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let production_id = format!("prod_{episode_id}");
    for shot in shots {
        let shot_id = shot.get("shot_id").and_then(Value::as_str).unwrap_or("");
        if shot_id.is_empty() {
            continue;
        }
        let group_id = format!("SG_{shot_id}");
        let record_id = format!("{production_id}_group_{group_id}");
        let duration = shot
            .get("duration_sec")
            .and_then(Value::as_f64)
            .unwrap_or(0.0);
        let record = json!({
            "kind": "shot_group",
            "id": record_id,
            "series_id": series_id,
            "episode_id": episode_id,
            "status": "locked",
            "state": {
                "production_id": production_id,
                "compiled_group_id": group_id,
                "shot_ids": [shot_id],
                "scene_id": shot.get("scene_id").cloned().unwrap_or(json!("")),
                "duration_sec": duration,
                "control_mode": shot.get("control_mode").cloned().unwrap_or(json!("reference")),
                "input_manifest_hash": shot.get("input_manifest_hash").cloned().unwrap_or(json!("")),
                "request_hash": shot.get("input_manifest_hash").cloned().unwrap_or(json!("")),
            },
            "created_at": now_stamp(),
            "updated_at": now_stamp(),
        });
        write_record(episode_id, &record)?;
    }
    Ok(())
}

fn preview_one(
    episode_id: &str,
    record: &Value,
    pipe: &Value,
    model_profile: &str,
    output_size: &str,
) -> Result<Value, String> {
    let group_id = group_public_id(record);
    let shot_ids = record
        .pointer("/state/shot_ids")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let duration = record
        .pointer("/state/duration_sec")
        .and_then(Value::as_f64)
        .unwrap_or(0.0);
    let scene_prompt = assemble_group_prompt(pipe, record);
    let previz = previz_prompt(pipe, &shot_ids, duration, output_size);
    let shot_specs = shot_specs(pipe, &shot_ids);
    let (shots, packages, mut warnings) = group_artifacts(pipe, &shot_ids);
    let guide = record
        .pointer("/state/guide_video_asset_ref")
        .and_then(Value::as_str)
        .unwrap_or("");
    let planned =
        crate::video_plan::plan_group(episode_id, record, pipe, model_profile, output_size);
    let (generate_audio, needs_audio_track, pending_reason, output) = match planned {
        Ok((target, plan)) => {
            warnings.extend(plan.warnings.iter().map(|warning| json!(warning)));
            let request = plan.request;
            (
                request.generate_audio,
                plan.needs_audio_track,
                plan.blockers.join("；"),
                json!({
                    "model_profile": target.profile,
                    "planned_duration_sec": plan.planned_duration_sec,
                    "requested_duration_sec": request.duration_sec,
                    "resolution": request.resolution,
                    "aspect_ratio": request.aspect_ratio,
                    "reference_asset_ids": request.reference_image_urls,
                }),
            )
        }
        Err(error) => (false, false, error, Value::Null),
    };
    Ok(json!({
        "group_id": group_id,
        "scene_id": record.pointer("/state/scene_id").cloned().unwrap_or(json!("")),
        "shot_ids": shot_ids,
        "duration_sec": duration,
        "generation_semantic": record.pointer("/state/semantic").cloned().unwrap_or(json!("t2v")),
        "control_mode": record.pointer("/state/control_mode").cloned().unwrap_or(json!("reference")),
        "status": record.get("status").cloned().unwrap_or(json!("")),
        "scene_prompt": scene_prompt,
        "previz_prompt": previz,
        "generate_audio": generate_audio,
        "needs_audio_track": needs_audio_track,
        "pending_reason": pending_reason,
        "request": output,
        "shot_specs": shot_specs,
        "shots": shots,
        "packages": packages,
        "warnings": warnings,
        "guide_video_asset_ref": guide,
        "guide_video_stale": record.pointer("/state/guide_video_stale").cloned().unwrap_or(json!(false)),
        "spatial_control_level": if guide.is_empty() { "L0" } else { "L2" },
        "depends_on_group_id": record.pointer("/state/depends_on_group_id").cloned().unwrap_or(json!("")),
        "continuation_frame_asset_ref": record.pointer("/state/continuation_frame_asset_ref").cloned(),
        "continuation_video_asset_ref": record.pointer("/state/continuation_video_asset_ref").cloned(),
    }))
}

pub fn package_reference_ids(group: &Value) -> Vec<String> {
    let Ok(body) = package_body(group) else {
        return Vec::new();
    };
    let mut ids = Vec::new();
    if let Some(rows) = body.get("reference_bindings").and_then(Value::as_array) {
        for row in rows {
            let kind = row.get("kind").and_then(Value::as_str).unwrap_or("image");
            if kind != "image" {
                continue;
            }
            if let Some(id) = row.get("asset_ref").and_then(Value::as_str) {
                if id.starts_with("fas_") && !ids.iter().any(|seen| seen == id) {
                    ids.push(id.to_string());
                }
            }
        }
    }
    ids
}

fn package_body(group: &Value) -> Result<Value, String> {
    if let Some(body) = episode_package_body(group) {
        return Ok(body);
    }
    let series_id = group.get("series_id").and_then(Value::as_str).unwrap_or("");
    let artifact_id = group
        .pointer("/state/package_ref/artifact_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    if series_id.is_empty() || artifact_id.is_empty() {
        return Err("group has no generation package".into());
    }
    let path = library_root()
        .join("series")
        .join(series_id)
        .join("artifacts")
        .join("generation-packages")
        .join(format!("{artifact_id}.json"));
    let env = read_json(&path)?;
    Ok(env.get("body").cloned().unwrap_or(env))
}

fn episode_package_body(group: &Value) -> Option<Value> {
    let episode_id = group.get("episode_id").and_then(Value::as_str)?;
    let shot_id = group
        .pointer("/state/shot_ids")
        .and_then(Value::as_array)
        .and_then(|rows| rows.first())
        .and_then(Value::as_str)?;
    let pipe = load_latest_pipeline(episode_id).ok()?;
    package_by_shot(&pipe, shot_id).cloned()
}

fn shot_has_prompt(shot: &Value) -> bool {
    ["start_visual", "end_visual", "video_prompt", "audio_prompt"]
        .iter()
        .any(|key| {
            shot.get(*key)
                .and_then(Value::as_str)
                .map(|text| !text.is_empty())
                .unwrap_or(false)
        })
}

fn package_by_shot<'a>(pipe: &'a Value, shot_id: &str) -> Option<&'a Value> {
    pipe.get("generation_packages")
        .and_then(Value::as_array)?
        .iter()
        .find(|row| {
            row.get("shot_id").and_then(Value::as_str) == Some(shot_id)
                || row.get("package_id").and_then(Value::as_str) == Some(shot_id)
        })
}

fn group_artifacts(pipe: &Value, shot_ids: &[Value]) -> (Vec<Value>, Vec<Value>, Vec<Value>) {
    let mut shots = Vec::new();
    let mut packages = Vec::new();
    let mut warnings = Vec::new();
    for shot_id in shot_ids {
        let Some(id) = shot_id.as_str() else { continue };
        if let Some(shot) = shot_by_id(pipe, id) {
            let mut row = shot.clone();
            if let Some(obj) = row.as_object_mut() {
                obj.insert(
                    "artifact_path".into(),
                    json!(crate::artifacts::shot_artifact_path(shot)),
                );
            }
            shots.push(row);
        } else {
            warnings.push(json!(format!("缺少镜头文件 {id}")));
        }
        if let Some(shot) = shot_by_id(pipe, id) {
            if shot_has_prompt(shot) {
                let mut row = shot.clone();
                if let Some(obj) = row.as_object_mut() {
                    obj.insert(
                        "artifact_path".into(),
                        json!(crate::artifacts::shot_artifact_path(shot)),
                    );
                }
                packages.push(row);
            } else if let Some(package) = package_by_shot(pipe, id) {
                let mut row = package.clone();
                if let Some(obj) = row.as_object_mut() {
                    obj.insert(
                        "artifact_path".into(),
                        json!(crate::artifacts::shot_artifact_path(shot)),
                    );
                }
                packages.push(row);
            } else {
                warnings.push(json!(format!("缺少镜头生成说明 {id}")));
            }
        }
    }
    (shots, packages, warnings)
}

fn previz_prompt(pipe: &Value, shot_ids: &[Value], duration: f64, output_size: &str) -> String {
    if shot_ids.is_empty() {
        return String::new();
    }
    let mut out = String::from(
        "你是一名专业 3D 预演师。请根据以下锁定数据制作一段白模预演。\n只做空间体块、人物粗模、站位、朝向、视线、动作节拍、机位与运镜。\n",
    );
    out.push_str(&format!(
        "- 一个连续镜头，总时长 {:.3} 秒，24 fps。\n",
        duration
    ));
    if !output_size.is_empty() {
        out.push_str(&format!("- 输出分辨率：{output_size}。\n"));
    }
    out.push_str("- 米制 Z-up；sensor_fit=HORIZONTAL；kind=wall 做成地板加柱的剖切墙。\n");
    out.push_str("- 人物替身直立，身高约 1.75 米；wide 镜头必须框住全部出场人物头部。\n");
    out.push_str("- 严格一个连续机位，不要切镜、不要越轴。\n");
    for shot_id in shot_ids {
        let Some(id) = shot_id.as_str() else { continue };
        let Some(shot) = shot_by_id(pipe, id) else {
            continue;
        };
        out.push_str(&format!("\n## {id}\n"));
        if let Some(spatial) = shot.get("spatial") {
            out.push_str(&serde_json::to_string_pretty(spatial).unwrap_or_default());
            out.push('\n');
        }
    }
    out
}

fn shot_specs(pipe: &Value, shot_ids: &[Value]) -> Vec<Value> {
    let mut cursor = 0.0;
    let mut out = Vec::new();
    for shot_id in shot_ids {
        let Some(id) = shot_id.as_str() else { continue };
        let Some(shot) = shot_by_id(pipe, id) else {
            continue;
        };
        let duration = shot
            .get("duration_sec")
            .and_then(Value::as_f64)
            .unwrap_or(0.0);
        let package = if shot_has_prompt(shot) {
            Some(shot)
        } else {
            package_by_shot(pipe, id)
        };
        let dialogue = shot
            .get("dialogue_lines")
            .and_then(Value::as_array)
            .map(|rows| {
                rows.iter()
                    .map(|line| {
                        json!({
                            "occurrence_id": line.get("occurrence_id").cloned().unwrap_or(json!("")),
                            "kind": speech_kind(line),
                            "speaker_ref": line.get("speaker_id").cloned().unwrap_or(json!("")),
                            "speaker_name": line.get("speaker_name").cloned().unwrap_or(json!("")),
                            "text": line.get("text").cloned().unwrap_or(json!("")),
                            "visibility": line.get("visibility").cloned().unwrap_or(json!("")),
                            "start_sec": line.get("start_sec").cloned(),
                            "end_sec": line.get("end_sec").cloned(),
                            "delivery": line.get("delivery").cloned(),
                        })
                    })
                    .collect::<Vec<_>>()
            })
            .unwrap_or_default();
        let action = package
            .map(|row| text_field(row, "video_prompt"))
            .filter(|text| !text.is_empty())
            .or_else(|| {
                package
                    .map(|row| text_field(row, "start_visual"))
                    .filter(|text| !text.is_empty())
            })
            .unwrap_or_else(|| text_field(shot, "excerpt"));
        out.push(json!({
            "shot_ref": id,
            "start_sec": cursor,
            "end_sec": cursor + duration,
            "framing": shot.get("shot_size").cloned().unwrap_or(json!("")),
            "action": action,
            "dialogue": dialogue,
            "camera": shot
                .pointer("/spatial/camera/movement")
                .cloned()
                .or_else(|| shot.get("camera_movement").cloned())
                .unwrap_or(json!("")),
            "composition": shot.get("composition").cloned().unwrap_or(json!("")),
            "entry_state": package.map(|row| text_field(row, "start_visual")).unwrap_or_default(),
            "exit_state": package.map(|row| text_field(row, "end_visual")).unwrap_or_default(),
            "continuity": shot.pointer("/transition_in/kind").cloned().unwrap_or(json!("")),
            "blocking": shot.get("blocking").map(blocking_summary).unwrap_or_default(),
        }));
        cursor += duration;
    }
    out
}

fn speech_kind(line: &Value) -> String {
    let kind = text_field(line, "kind");
    if kind.is_empty() {
        "dialogue".into()
    } else {
        kind
    }
}

fn shot_by_id<'a>(pipe: &'a Value, shot_id: &str) -> Option<&'a Value> {
    pipe.get("shot_list")
        .and_then(Value::as_array)?
        .iter()
        .find(|shot| shot.get("shot_id").and_then(Value::as_str) == Some(shot_id))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn group_prompt_reads_template_package_and_dialogue() {
        let pipe = json!({
            "entity_registry": {
                "characters": [{"character_id": "chr_liu", "name": "刘明", "looks": [{"look_id": "clk_liu_suit", "label": "值班制服"}]}],
                "props": [{"prop_id": "prp_toolbox", "name": "工具箱"}]
            },
            "shot_list": [{
                "shot_id": "S001_SH02",
                "cast_bindings": [{"character_id": "chr_liu", "look_id": "clk_liu_suit"}],
                "blocking": {"subjects": [{"character_id": "chr_liu", "screen_side": "left", "exit_screen_side": "right"}], "enters": [], "exits": ["chr_liu"]},
                "transition_in": {"kind": "cut_on_action", "continuity": "narrative", "handoff": "拍桌动作延续"},
                "scene_id": "S001",
                "source_beat_ids": ["S001_B01"],
                "shot_size": "medium",
                "shot_function": "dialogue",
                "duration_sec": 9,
                "control_mode": "reference",
                "dialogue_lines": [{
                    "speaker_name": "刘明",
                    "text": "假基站！又是假基站！"
                }, {
                    "kind": "voiceover",
                    "text": "两小时后。",
                    "visibility": "off_camera"
                }],
                "prop_ids": ["prp_toolbox"],
                "excerpt": "原文不应进入配音。",
                "spatial_intent": {
                    "space_id": "sp_loc_command_center",
                    "camera_station_id": "cam_station_a_ots",
                    "camera_target_id": "target_character_liuming"
                },
                "spatial": {"camera":{"start":{"position":{"x":0,"y":-3,"z":1.5},"target":{"x":0,"y":0,"z":1.2},"lens_mm":35,"sensor_width_mm":36},"end":{"position":{"x":0,"y":-3,"z":1.5}},"camera_id":"CAM_INTERNAL_ONLY"}},
                "start_visual": "刘明侧身举案卷至肩高",
                "video_prompt": "固定过肩中景，刘明把案卷拍在操作台上",
                "end_visual": "手指戳向大屏红点",
                "audio_prompt": "案卷拍击操作台的闷响",
                "negative_prompt": "不要出现可读文字"
            }]
        });
        let group = json!({ "state": { "shot_ids": ["S001_SH02"] } });
        let prompt = assemble_group_prompt(&pipe, &group);
        assert!(prompt.contains("固定过肩中景，刘明把案卷拍在操作台上"));
        assert!(prompt.contains("台词（刘明）：假基站！又是假基站！"));
        assert!(prompt.contains("旁白：两小时后。"));
        assert!(prompt.contains("道具：工具箱"));
        assert!(!prompt.contains("原文不应进入配音。"));
        assert!(prompt.contains("起始画面：刘明侧身举案卷至肩高"));
        assert!(prompt.contains("镜头：中景，平视，标准焦段，固定机位"));
        assert!(prompt.contains("出场人物：刘明（值班制服）"));
        assert!(prompt.contains("刘明从画面左侧移到画面右侧"));
        assert!(prompt.contains("刘明出画，本镜之后不再出现"));
        assert!(prompt.contains("衔接：承接上一镜动作切入，拍桌动作延续"));
        for leaked in [
            "S001",
            "prp_",
            "chr_",
            "clk_",
            "CAM_INTERNAL_ONLY",
            "cam_station_a_ots",
            "{\"x\"",
            "reference",
            "cut_on_action",
            "narrative",
        ] {
            assert!(!prompt.contains(leaked), "prompt leaked {leaked}: {prompt}");
        }
        let specs = shot_specs(&pipe, &[json!("S001_SH02")]);
        assert_eq!(specs[0]["dialogue"][0]["text"], "假基站！又是假基站！");
        assert_eq!(specs[0]["dialogue"][0]["kind"], "dialogue");
        assert_eq!(specs[0]["dialogue"][1]["kind"], "voiceover");
        assert_eq!(specs[0]["action"], "固定过肩中景，刘明把案卷拍在操作台上");
    }
}
