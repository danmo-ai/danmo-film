use serde_json::Value;

use crate::gate::{GateFinding, RepairTicket, StoryGateResponse};

pub fn run_direction_gate(pipeline: &Value, source_text: &str) -> StoryGateResponse {
    let mut findings = Vec::new();
    let shots = pipeline
        .get("shot_list")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if shots.is_empty() {
        findings.push(finding(
            "GATE_direction_001",
            "structural.shot_list",
            "shot_list",
            "direction has no shots",
            "shot_list must cover every story beat",
            "needs_llm",
        ));
    }
    let beat_ids = collect_beat_ids(pipeline);
    let mut covered = std::collections::BTreeSet::new();
    let lines: Vec<&str> = source_text.split('\n').collect();
    for (index, shot) in shots.iter().enumerate() {
        let shot_id = shot.get("shot_id").and_then(Value::as_str).unwrap_or("");
        let path = format!("shot_list[{index}]");
        for field in [
            "shot_id",
            "shot_size",
            "duration_sec",
            "spatial_intent",
            "transition_in",
            "control_mode",
        ] {
            if shot.get(field).is_none() || shot.get(field) == Some(&Value::Null) {
                findings.push(finding(
                    &format!("GATE_direction_field_{index}_{field}"),
                    "structural.shot_field",
                    &format!("{path}.{field}"),
                    &format!("shot {shot_id} is missing {field}"),
                    &format!("{field} is required on every shot"),
                    "needs_llm",
                ));
            }
        }
        let mode = shot
            .get("control_mode")
            .and_then(Value::as_str)
            .unwrap_or("");
        if !mode.is_empty() && mode != "reference" && mode != "keyframe" {
            findings.push(finding(
                &format!("GATE_direction_mode_{index}"),
                "structural.control_mode",
                &format!("{path}.control_mode"),
                "control_mode must be reference or keyframe",
                "continue_tail and extend_tail are derived, never authored",
                "deterministic_local",
            ));
        }
        if shot.get("spatial").is_none() || shot.get("spatial") == Some(&Value::Null) {
            findings.push(finding(
                &format!("GATE_direction_spatial_{index}"),
                "ownership.computed_spatial",
                &format!("{path}.spatial"),
                "computed spatial geometry is missing",
                "compile.spatial must fill spatial before the direction gate passes",
                "needs_compile",
            ));
        }
        if let Some(ids) = shot.get("source_beat_ids").and_then(Value::as_array) {
            for id in ids {
                if let Some(id) = id.as_str() {
                    covered.insert(id.to_string());
                }
            }
        }
        if let (Some(start), Some(end), Some(excerpt)) = (
            shot.get("source_start_line").and_then(Value::as_i64),
            shot.get("source_end_line").and_then(Value::as_i64),
            shot.get("excerpt").and_then(Value::as_str),
        ) {
            if !excerpt_matches(&lines, start, end, excerpt) {
                findings.push(finding(
                    &format!("GATE_direction_excerpt_{index}"),
                    "coverage.shot_excerpt",
                    &format!("{path}.excerpt"),
                    "shot excerpt does not match the source lines",
                    "excerpt must be the verbatim source span",
                    "needs_llm",
                ));
            }
        }
    }
    for beat in beat_ids {
        if !covered.contains(&beat) {
            findings.push(finding(
                &format!("GATE_direction_beat_{beat}"),
                "coverage.beat",
                "shot_list",
                &format!("beat {beat} is not covered by any shot"),
                "every story beat must be covered",
                "needs_llm",
            ));
        }
    }
    StoryGateResponse {
        stage: "direction".into(),
        blocking: findings.iter().any(|item| item.blocking),
        findings,
    }
}

pub fn run_media_gate(pipeline: &Value, groups: &[Value]) -> StoryGateResponse {
    let mut findings = Vec::new();
    let approved = pipeline
        .pointer("/workflow/shots_approved")
        .and_then(Value::as_bool)
        .unwrap_or(false);
    if !approved {
        findings.push(finding(
            "GATE_media_001",
            "structural.blueprint_approval",
            "workflow.shots_approved",
            "media cannot start before the blueprint is approved",
            "one blueprint approval unlocks group compile and media",
            "needs_human",
        ));
    }
    if groups.is_empty() {
        findings.push(finding(
            "GATE_media_002",
            "structural.shot_groups",
            "shot_groups",
            "no shot groups are compiled",
            "compile.groups runs after blueprint approval",
            "needs_compile",
        ));
    }
    for group in groups {
        let status = group.get("status").and_then(Value::as_str).unwrap_or("");
        if status == "superseded" {
            continue;
        }
        let stale = group
            .pointer("/state/guide_video_stale")
            .and_then(Value::as_bool)
            .unwrap_or(false);
        if stale {
            findings.push(finding(
                "GATE_media_guide",
                "media.guide_video_stale",
                "guide_video_asset_ref",
                "guide video is stale",
                "render or bind the current group guide again",
                "needs_human",
            ));
        }
    }
    StoryGateResponse {
        stage: "media".into(),
        blocking: findings.iter().any(|item| item.blocking),
        findings,
    }
}

pub fn compile_spatial(pipeline: &mut Value) -> Result<Value, String> {
    let spaces = pipeline.get("scene_spaces").cloned().unwrap_or(Value::Null);
    let shots = pipeline
        .get_mut("shot_list")
        .and_then(Value::as_array_mut)
        .ok_or_else(|| "shot_list is required before compile.spatial".to_string())?;
    let mut compiled = 0;
    for shot in shots.iter_mut() {
        if let Some(map) = shot.as_object_mut() {
            map.remove("spatial");
        }
        compile_shot(shot, &spaces)?;
        compiled += 1;
    }
    Ok(serde_json::json!({"compiled": compiled}))
}

pub fn fill_compiled_spatial(pipeline: &mut Value) {
    let spaces = pipeline.get("scene_spaces").cloned().unwrap_or(Value::Null);
    let Some(shots) = pipeline.get_mut("shot_list").and_then(Value::as_array_mut) else {
        return;
    };
    for shot in shots {
        if shot.get("spatial_intent").is_none() {
            continue;
        }
        if let Some(map) = shot.as_object_mut() {
            map.remove("spatial");
        }
        let _ = compile_shot(shot, &spaces);
    }
}

fn compile_shot(shot: &mut Value, spaces: &Value) -> Result<(), String> {
    let intent = shot
        .get("spatial_intent")
        .cloned()
        .ok_or_else(|| "spatial_intent is required before compile.spatial".to_string())?;
    let space_id = intent.get("space_id").and_then(Value::as_str).unwrap_or("");
    let space = spaces
        .as_array()
        .and_then(|rows| {
            rows.iter()
                .find(|row| row.get("space_id").and_then(Value::as_str) == Some(space_id))
        })
        .ok_or_else(|| format!("SceneSpace {space_id} is missing"))?;
    let station_id = intent
        .get("camera_station_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let target_id = intent
        .get("camera_target_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let station = anchor(space, station_id)?;
    let target = anchor(space, target_id)?;
    let lens = intent
        .get("lens_mm")
        .and_then(Value::as_f64)
        .unwrap_or(35.0);
    let aspect = intent
        .get("aspect_ratio")
        .and_then(Value::as_f64)
        .unwrap_or(0.5625);
    let shot_id = shot
        .get("shot_id")
        .and_then(Value::as_str)
        .unwrap_or("shot");
    let camera_pose = serde_json::json!({
        "position": station.1,
        "target": target.1,
        "lens_mm": lens,
        "sensor_width_mm": 36,
    });
    let mut entry = Vec::new();
    let mut subjects = Vec::new();
    if let Some(marks) = intent.get("entry_marks").and_then(Value::as_array) {
        for mark in marks {
            let character_id = mark
                .get("character_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            let anchor_id = mark.get("anchor_id").and_then(Value::as_str).unwrap_or("");
            let placed = anchor(space, anchor_id)?;
            let side = screen_side(&station.1, &target.1, &placed.1);
            entry.push(serde_json::json!({
                "character_id": character_id,
                "anchor_id": anchor_id,
                "position": placed.1,
                "screen_side": side,
                "facing": "toward",
                "gaze_ref": mark.get("gaze_ref").cloned().unwrap_or(Value::Null),
                "hand_props": mark.get("hand_props").cloned().unwrap_or(serde_json::json!([])),
            }));
            subjects.push(serde_json::json!({
                "character_id": character_id,
                "screen_side": side,
                "facing": "toward",
                "gaze_ref": mark.get("gaze_ref").cloned().unwrap_or(Value::Null),
                "hand_props": mark.get("hand_props").cloned().unwrap_or(serde_json::json!([])),
                "exit_screen_side": side,
                "exit_facing": "toward",
                "exit_hand_props": mark.get("hand_props").cloned().unwrap_or(serde_json::json!([])),
            }));
        }
    }
    let axis = axis_from_intent(&intent, space, &station.1);
    shot["spatial"] = serde_json::json!({
        "space_id": space_id,
        "camera": {
            "camera_id": format!("CAM_{shot_id}"),
            "space_id": space_id,
            "station_anchor_id": station_id,
            "target_anchor_id": target_id,
            "station_name": station.0,
            "target_name": target.0,
            "start": camera_pose,
            "end": camera_pose,
            "movement": shot.get("camera_movement").cloned().unwrap_or(serde_json::json!("static")),
            "frame_aspect": aspect,
        },
        "axis": axis,
        "entry": entry,
        "exit": entry,
    });
    shot["blocking"] = serde_json::json!({
        "subjects": subjects,
        "axis_id": axis.get("axis_id").cloned().unwrap_or(serde_json::json!("")),
        "enters": intent.get("enters").cloned().unwrap_or(serde_json::json!([])),
        "exits": intent.get("exits").cloned().unwrap_or(serde_json::json!([])),
    });
    Ok(())
}

fn anchor(space: &Value, anchor_id: &str) -> Result<(String, Value), String> {
    let rows = space
        .get("anchors")
        .and_then(Value::as_array)
        .ok_or_else(|| "SceneSpace has no anchors".to_string())?;
    let row = rows
        .iter()
        .find(|row| row.get("anchor_id").and_then(Value::as_str) == Some(anchor_id))
        .ok_or_else(|| format!("anchor {anchor_id} is not in the SceneSpace"))?;
    let position = row
        .get("position")
        .cloned()
        .ok_or_else(|| format!("anchor {anchor_id} has no position"))?;
    let name = row
        .get("name")
        .and_then(Value::as_str)
        .unwrap_or(anchor_id)
        .to_string();
    Ok((name, position))
}

fn axis_from_intent(intent: &Value, space: &Value, camera: &Value) -> Value {
    let from_ref = intent
        .get("axis_from_ref")
        .and_then(Value::as_str)
        .unwrap_or("");
    let to_ref = intent
        .get("axis_to_ref")
        .and_then(Value::as_str)
        .unwrap_or("");
    let from = character_mark(space, from_ref);
    let to = character_mark(space, to_ref);
    let (side, signed) = match (from, to) {
        (Some(from), Some(to)) => {
            let signed = cross_z(camera, &from, &to);
            (if signed >= 0.0 { "A" } else { "B" }, signed)
        }
        _ => ("A", 0.0),
    };
    serde_json::json!({
        "axis_id": format!("AX_{from_ref}_{to_ref}"),
        "from_ref": from_ref,
        "to_ref": to_ref,
        "side": side,
        "signed_distance": signed,
        "source": "intent",
    })
}

fn character_mark(space: &Value, reference: &str) -> Option<Value> {
    let character_id = reference.strip_prefix("character:")?;
    let anchors = space.get("anchors").and_then(Value::as_array)?;
    anchors.iter().find_map(|row| {
        let id = row.get("anchor_id").and_then(Value::as_str).unwrap_or("");
        if id.contains(character_id) {
            row.get("position").cloned()
        } else {
            None
        }
    })
}

fn screen_side(camera: &Value, target: &Value, point: &Value) -> &'static str {
    let signed = cross_z(camera, target, point);
    if signed > 0.15 {
        "left"
    } else if signed < -0.15 {
        "right"
    } else {
        "center"
    }
}

fn cross_z(origin: &Value, through: &Value, point: &Value) -> f64 {
    let ax = num(through, "x") - num(origin, "x");
    let ay = num(through, "y") - num(origin, "y");
    let bx = num(point, "x") - num(origin, "x");
    let by = num(point, "y") - num(origin, "y");
    ax * by - ay * bx
}

fn num(value: &Value, key: &str) -> f64 {
    value.get(key).and_then(Value::as_f64).unwrap_or(0.0)
}

fn collect_beat_ids(pipeline: &Value) -> Vec<String> {
    let mut out = Vec::new();
    if let Some(beats) = pipeline.get("scene_beats").and_then(Value::as_array) {
        for beat in beats {
            if let Some(id) = beat.get("beat_id").and_then(Value::as_str) {
                out.push(id.to_string());
            }
        }
    }
    if let Some(scenes) = pipeline.get("scene_artifacts").and_then(Value::as_object) {
        for scene in scenes.values() {
            if let Some(beats) = scene.pointer("/analysis/beats").and_then(Value::as_array) {
                for beat in beats {
                    if let Some(id) = beat.get("beat_id").and_then(Value::as_str) {
                        out.push(id.to_string());
                    }
                }
            }
        }
    }
    out
}

fn excerpt_matches(lines: &[&str], start: i64, end: i64, excerpt: &str) -> bool {
    if start < 1 || end < start {
        return false;
    }
    let start = (start as usize).saturating_sub(1);
    let end = end as usize;
    if end > lines.len() {
        return false;
    }
    let span = lines[start..end].join("\n");
    span.contains(excerpt.trim())
}

fn finding(
    id: &str,
    rule: &str,
    field: &str,
    problem: &str,
    expected: &str,
    kind: &str,
) -> GateFinding {
    GateFinding {
        finding_id: id.into(),
        rule: rule.into(),
        stage: if rule.starts_with("media")
            || field.contains("guide")
            || field.contains("shots_approved")
            || field == "shot_groups"
        {
            "media".into()
        } else {
            "direction".into()
        },
        file: "artifacts/scenes".into(),
        field_path: field.into(),
        severity: "blocker".into(),
        blocking: true,
        problem: problem.into(),
        expected: expected.into(),
        repair: RepairTicket {
            kind: kind.into(),
            owner: if kind == "needs_compile" {
                "computed".into()
            } else {
                "authored".into()
            },
            action: expected.into(),
            options: vec![],
            must_not_touch: vec![],
        },
        verify: format!("gate.direction --rule {rule}"),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn direction_requires_compiled_spatial() {
        let pipeline = json!({
            "shot_list": [{
                "shot_id": "S001_SH01",
                "shot_size": "wide",
                "duration_sec": 3,
                "spatial_intent": {},
                "transition_in": {"kind": "hard_cut"},
                "control_mode": "reference",
                "source_beat_ids": ["b1"]
            }],
            "scene_beats": [{"beat_id": "b1"}]
        });
        let result = run_direction_gate(&pipeline, "hello");
        assert!(result.blocking);
        assert!(result
            .findings
            .iter()
            .any(|item| item.rule == "ownership.computed_spatial"));
    }
}
