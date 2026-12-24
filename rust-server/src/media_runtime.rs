use serde_json::{json, Value};

use crate::{
    assets,
    gate_stages::run_media_gate,
    grouping::pack,
    library::{
        find_episode, find_record, list_episode_records, load_latest_pipeline, now_stamp,
        read_json, write_record,
    },
    paths::library_root,
    production::production_snapshot,
    video_plan::Planner,
    video_prompt::{package_by_shot, shot_by_id, shot_has_prompt, speech_kind, text_field},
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
    style_anchor: &str,
) -> Result<Value, String> {
    ensure_groups(episode_id)?;
    if require_blueprint_approved(episode_id).is_ok() {
        sync_groups(episode_id, model_profile)?;
    }
    let pipe = load_latest_pipeline(episode_id).unwrap_or(json!({}));
    let records = live_groups(episode_id)?;
    let planner = Planner::new(episode_id, &pipe, model_profile, output_size, style_anchor);
    // Without a video model each group still shows its prompt.
    let workbench = match &planner {
        Ok(_) => Value::Null,
        Err(_) => crate::library::workbench_entities(episode_id)?,
    };
    let groups = records
        .iter()
        .map(|record| {
            preview_one(
                record,
                &pipe,
                planner.as_ref(),
                &workbench,
                output_size,
                style_anchor,
            )
        })
        .collect::<Vec<_>>();
    Ok(json!({ "groups": groups }))
}

/// The fields of a group that its record holds, without planning a request.
pub fn group_summary(record: &Value) -> Value {
    let state = |key: &str| record.pointer(&format!("/state/{key}")).cloned();
    let guide = state("guide_video_asset_ref")
        .and_then(|value| value.as_str().map(str::to_string))
        .unwrap_or_default();
    json!({
        "group_id": group_public_id(record),
        "scene_id": state("scene_id").unwrap_or(json!("")),
        "shot_ids": state("shot_ids").filter(Value::is_array).unwrap_or(json!([])),
        "duration_sec": state("duration_sec").and_then(|value| value.as_f64()).unwrap_or(0.0),
        "generation_semantic": state("semantic").unwrap_or(json!("t2v")),
        "control_mode": state("control_mode").unwrap_or(json!("reference")),
        "status": record.get("status").cloned().unwrap_or(json!("")),
        "spatial_control_level": match (guide.is_empty(), state("guide_stills")) {
            (false, _) => "L2",
            (true, Some(Value::Array(rows))) if !rows.is_empty() => "L1",
            _ => "L0",
        },
        "guide_stills": state("guide_stills").filter(Value::is_array).unwrap_or(json!([])),
        "guide_video_asset_ref": guide,
        "guide_video_stale": state("guide_video_stale").unwrap_or(json!(false)),
    })
}

/// Every live group as `group_summary` with its white-model prompt, compiling
/// the groups first when there are none.
pub fn previz_groups(
    episode_id: &str,
    pipe: &Value,
    output_size: &str,
    only: Option<&str>,
) -> Result<Vec<Value>, String> {
    ensure_groups(episode_id)?;
    Ok(live_groups(episode_id)?
        .iter()
        .filter(|record| only.is_none_or(|wanted| group_public_id(record) == wanted))
        .map(|record| {
            let mut row = group_summary(record);
            let (prompt, error) = previz_prompt_of(pipe, &row, output_size);
            row["previz_prompt"] = json!(prompt);
            row["previz_error"] = json!(error);
            row
        })
        .collect())
}

fn previz_prompt_of(pipe: &Value, summary: &Value, output_size: &str) -> (String, String) {
    let shot_ids = summary["shot_ids"].as_array().map(Vec::as_slice);
    let duration = summary["duration_sec"].as_f64().unwrap_or(0.0);
    match crate::previz_prompt::build(pipe, shot_ids.unwrap_or(&[]), duration, output_size) {
        Ok(text) => (text, String::new()),
        Err(error) => (String::new(), error),
    }
}

pub fn compile_groups(episode_id: &str) -> Result<Value, String> {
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
    let views = groups
        .iter()
        .map(|record| {
            let summary = group_summary(record);
            json!({
                "group_id": summary["group_id"],
                "scene_id": summary["scene_id"],
                "shot_ids": summary["shot_ids"],
                "duration_sec": summary["duration_sec"],
                "generation_semantic": summary["generation_semantic"],
                "control_mode": summary["control_mode"],
                "request_hash": record.pointer("/state/request_hash").cloned().unwrap_or(json!("")),
                "group_ref": record.pointer("/state/group_ref").cloned().unwrap_or(json!({})),
                "package_ref": record.pointer("/state/package_ref").cloned().unwrap_or(json!({})),
                "status": summary["status"],
                "continuation_frame_asset_ref": record.pointer("/state/continuation_frame_asset_ref").cloned(),
                "continuation_video_asset_ref": record.pointer("/state/continuation_video_asset_ref").cloned(),
            })
        })
        .collect::<Vec<_>>();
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
    if let Some(bound_group) = asset.metadata.get("shot_group_id").and_then(Value::as_str) {
        if !bound_group.is_empty() && bound_group != group_id {
            return Err("guide video belongs to another shot group".into());
        }
    }
    let shots = group["state"]["shot_ids"].as_array().map_or(1, Vec::len);
    if let Some(cut) = asset.metadata.get("previz_cut_count") {
        let count = cut
            .as_i64()
            .or_else(|| cut.as_f64().map(|value| value as i64))
            .unwrap_or(0);
        if count != shots as i64 {
            return Err(format!(
                "guide video must contain the group's {shots} shots, not {count}"
            ));
        }
    }
    group["state"]["guide_video_asset_ref"] = json!(asset_id);
    group["state"]["guide_video_stale"] = json!(false);
    group["state"]["guide_video_duration_sec"] = json!(duration);
    group["state"]["guide_video_warnings"] = json!([]);
    // Stills from an earlier render would contradict a clip uploaded by hand.
    group["state"]["guide_stills"] = json!([]);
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
        state.remove("guide_video_warnings");
        state.remove("guide_stills");
        state.insert("guide_video_stale".into(), json!(false));
    }
    group["updated_at"] = json!(now_stamp());
    write_record(episode_id, &group)?;
    Ok(json!({ "group_id": group_id, "guide_video_asset_ref": "" }))
}

/// The white-model frames of the render, one per camera setup.
pub fn set_guide_stills(episode_id: &str, group_id: &str, stills: &Value) -> Result<(), String> {
    let mut group = require_live_group(episode_id, group_id)?;
    group["state"]["guide_stills"] = stills.clone();
    write_record(episode_id, &group)
}

/// Findings from the render that produced the bound clip.
pub fn set_guide_warnings(
    episode_id: &str,
    group_id: &str,
    warnings: &Value,
) -> Result<(), String> {
    let mut group = require_live_group(episode_id, group_id)?;
    group["state"]["guide_video_warnings"] = warnings.clone();
    write_record(episode_id, &group)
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

/// Compiles the shot groups when there are none.
fn ensure_groups(episode_id: &str) -> Result<(), String> {
    if !live_groups(episode_id)?.is_empty() {
        return Ok(());
    }
    if production_snapshot(episode_id)?
        .get("status")
        .and_then(Value::as_str)
        != Some("blueprint_approved")
    {
        return Err("shot groups are compiled only after blueprint approval".into());
    }
    sync_groups(episode_id, "")
}

/// A group someone has already generated or approved something for keeps its shots.
fn has_work(group: &Value) -> bool {
    let state = &group["state"];
    group["status"] == "accepted"
        || state["take_refs"]
            .as_array()
            .is_some_and(|rows| !rows.is_empty())
        || state["submit_count"].as_u64().unwrap_or(0) > 0
        || ["still_asset_ref", "guide_video_asset_ref"]
            .iter()
            .any(|key| state[*key].as_str().is_some_and(|id| !id.is_empty()))
        || state["guide_stills"]
            .as_array()
            .is_some_and(|rows| !rows.is_empty())
}

/// Brings the groups in line with the model and series setting. Groups with
/// work stay as they are and the shots between them are packed again.
fn sync_groups(episode_id: &str, model_profile: &str) -> Result<(), String> {
    let pipe = load_latest_pipeline(episode_id)?;
    let shots: Vec<&Value> = pipe
        .get("shot_list")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter(|shot| !text_field(shot, "shot_id").is_empty())
        .collect();
    if shots.is_empty() {
        return Err("compile.groups requires an approved shot list".into());
    }
    let existing = live_groups(episode_id)?;
    let shot_ids = |group: &Value| {
        group["state"]["shot_ids"]
            .as_array()
            .cloned()
            .unwrap_or_default()
    };
    let pinned: Vec<&Value> = existing.iter().filter(|group| has_work(group)).collect();
    let taken: Vec<Value> = pinned.iter().flat_map(|group| shot_ids(group)).collect();
    let limits = crate::video_plan::grouping_limits(episode_id, model_profile);

    // Play order, as runs of free shots around the pinned groups.
    let mut plan: Vec<(Vec<&Value>, Option<&Value>)> = Vec::new();
    let mut free: Vec<&Value> = Vec::new();
    for shot in &shots {
        let id = &shot["shot_id"];
        if !taken.contains(id) {
            free.push(shot);
            continue;
        }
        if let Some(group) = pinned
            .iter()
            .find(|group| shot_ids(group).first() == Some(id))
        {
            plan.extend(pack(&free, limits).into_iter().map(|row| (row, None)));
            free.clear();
            plan.push((vec![*shot], Some(group)));
        }
    }
    plan.extend(pack(&free, limits).into_iter().map(|row| (row, None)));

    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let series_id = text_field(&episode.value, "series_id");
    let production_id = format!("prod_{episode_id}");
    let compile_id = uuid::Uuid::new_v4().simple().to_string();
    let mut previous = String::new();
    let mut kept = Vec::new();
    for (members, pinned) in plan {
        let first = members[0];
        let continues = matches!(
            first
                .pointer("/transition_in/continuity")
                .and_then(Value::as_str),
            Some("pixel_frame" | "pixel_video")
        );
        let group_id = match pinned {
            Some(group) => group_public_id(group),
            None => format!("SG_{}", text_field(first, "shot_id")),
        };
        let upstream = std::mem::replace(&mut previous, group_id.clone());
        let depends_on = (continues && !upstream.is_empty()).then_some(upstream);
        kept.push(group_id.clone());

        if let Some(group) = pinned {
            if group["state"]["depends_on_group_id"].as_str() != depends_on.as_deref() {
                let mut group = (*group).clone();
                group["state"]["depends_on_group_id"] = json!(depends_on);
                write_record(episode_id, &group)?;
            }
            continue;
        }
        let ids: Vec<&Value> = members.iter().map(|shot| &shot["shot_id"]).collect();
        if existing.iter().any(|group| {
            group_public_id(group) == group_id
                && shot_ids(group).iter().eq(ids.iter().copied())
                && group["state"]["depends_on_group_id"].as_str() == depends_on.as_deref()
        }) {
            continue;
        }
        let record_id = format!("{production_id}_group_{group_id}");
        let mut record = json!({
            "kind": "shot_group",
            "id": record_id,
            "series_id": series_id,
            "episode_id": episode_id,
            "status": "locked",
            "state": {
                "production_id": production_id,
                "compile_id": compile_id,
                "compiled_group_id": group_id,
                "shot_ids": ids,
                "scene_id": first.get("scene_id").cloned().unwrap_or(json!("")),
                "duration_sec": members.iter().map(|shot| crate::grouping::duration(shot)).sum::<f64>(),
                "control_mode": first.get("control_mode").cloned().unwrap_or(json!("reference")),
                "input_manifest_hash": first.get("input_manifest_hash").cloned().unwrap_or(json!("")),
                "request_hash": first.get("input_manifest_hash").cloned().unwrap_or(json!("")),
            },
            "created_at": now_stamp(),
            "updated_at": now_stamp(),
        });
        // A still survives recompiling; it needs a new review.
        if let Some(superseded) = find_record("shot_group", &record_id)? {
            for key in ["still_asset_ref", "still_input_hash"] {
                if let Some(value) = superseded.pointer(&format!("/state/{key}")) {
                    record["state"][key] = value.clone();
                }
            }
        }
        if let Some(upstream) = depends_on {
            record["state"]["depends_on_group_id"] = json!(upstream);
        }
        write_record(episode_id, &record)?;
    }
    for mut group in existing {
        if !kept.contains(&group_public_id(&group)) {
            group["status"] = json!("superseded");
            group["state"]["superseded_reason"] = json!("regrouped");
            write_record(episode_id, &group)?;
        }
    }
    Ok(())
}

fn preview_one(
    record: &Value,
    pipe: &Value,
    planner: Result<&Planner, &String>,
    workbench: &Value,
    output_size: &str,
    style_anchor: &str,
) -> Value {
    let summary = group_summary(record);
    let shot_ids = summary["shot_ids"].as_array().cloned().unwrap_or_default();
    let (previz, previz_error) = previz_prompt_of(pipe, &summary, output_size);
    let shot_specs = shot_specs(pipe, &shot_ids);
    let members = shot_ids
        .iter()
        .filter_map(Value::as_str)
        .filter_map(|id| crate::video_prompt::shot_by_id(pipe, id))
        .collect::<Vec<_>>();
    let previz_tier = crate::previz_handoff::tier(&members);
    let (shots, packages, mut warnings) = group_artifacts(pipe, &shot_ids);
    let planned = planner.map(|planner| planner.plan(pipe, record));
    let scene_prompt;
    let mut references = Vec::new();
    let mut attempts = Value::Null;
    let mut max_attempts = Value::Null;
    let mut still_stale = false;
    let (generate_audio, needs_audio_track, pending_reason, output) = match planned {
        Ok((target, plan)) => {
            warnings.extend(plan.warnings.iter().map(|warning| json!(warning)));
            let request = plan.request;
            attempts = json!(plan.attempts);
            max_attempts = json!(plan.max_attempts);
            still_stale = plan.still_stale;
            scene_prompt = request.prompt.clone();
            references = plan
                .references
                .iter()
                .enumerate()
                .map(|(index, row)| row.preview(target.dialect, index + 1))
                .collect();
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
                    "first_frame_asset_id": request.first_frame_image,
                }),
            )
        }
        Err(error) => {
            scene_prompt = crate::video_prompt::compile(&crate::video_prompt::CompileInput {
                pipe,
                group: record,
                workbench,
                dialect: crate::video_prompt::Dialect::Plain,
                style: style_anchor,
                references: &[],
                generate_audio: true,
                portrait: false,
                first_frame: false,
                guide_video: false,
            })
            .prompt;
            (false, false, error.clone(), Value::Null)
        }
    };
    let mut view = json!({
        "scene_prompt": scene_prompt,
        "references": references,
        "previz_prompt": previz,
        "previz_error": previz_error,
        "generate_audio": generate_audio,
        "needs_audio_track": needs_audio_track,
        "pending_reason": pending_reason,
        "request": output,
        "still_asset_ref": record.pointer("/state/still_asset_ref").cloned(),
        "still_approved": record.pointer("/state/still_approved").cloned().unwrap_or(json!(false)),
        "still_stale": still_stale,
        "attempts": attempts,
        "max_attempts": max_attempts,
        "shot_specs": shot_specs,
        "previz_tier": previz_tier,
        "shots": shots,
        "packages": packages,
        "warnings": warnings,
        "guide_video_warnings": record.pointer("/state/guide_video_warnings").cloned().unwrap_or(json!([])),
        "depends_on_group_id": record.pointer("/state/depends_on_group_id").cloned().unwrap_or(json!("")),
        "continuation_frame_asset_ref": record.pointer("/state/continuation_frame_asset_ref").cloned(),
        "continuation_video_asset_ref": record.pointer("/state/continuation_video_asset_ref").cloned(),
    });
    if let (Some(view), Value::Object(summary)) = (view.as_object_mut(), summary) {
        view.extend(summary);
    }
    view
}

pub fn package_reference_ids(pipe: &Value, group: &Value) -> Vec<String> {
    let mut ids = Vec::new();
    for body in package_bodies(pipe, group) {
        let rows = body.get("reference_bindings").and_then(Value::as_array);
        for row in rows.into_iter().flatten() {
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

fn package_bodies(pipe: &Value, group: &Value) -> Vec<Value> {
    let bodies: Vec<Value> = group["state"]["shot_ids"]
        .as_array()
        .into_iter()
        .flatten()
        .filter_map(Value::as_str)
        .filter_map(|id| package_by_shot(pipe, id).cloned())
        .collect();
    if !bodies.is_empty() {
        return bodies;
    }
    stored_package_body(group).into_iter().collect()
}

fn stored_package_body(group: &Value) -> Result<Value, String> {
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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn shot_specs_read_template_dialogue_and_prompt() {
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
        let specs = shot_specs(&pipe, &[json!("S001_SH02")]);
        assert_eq!(specs[0]["dialogue"][0]["text"], "假基站！又是假基站！");
        assert_eq!(specs[0]["dialogue"][0]["kind"], "dialogue");
        assert_eq!(specs[0]["dialogue"][1]["kind"], "voiceover");
        assert_eq!(specs[0]["action"], "固定过肩中景，刘明把案卷拍在操作台上");
    }
}
