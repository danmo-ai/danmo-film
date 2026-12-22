use serde_json::Value;

use crate::gate::{GateFinding, RepairTicket, StoryGateResponse};

pub const SHOT_SIZES: &[&str] = &[
    "extreme_wide",
    "wide",
    "medium",
    "medium_close",
    "close",
    "extreme_close",
    "insert",
    "empty",
];
pub const CAMERA_ANGLES: &[&str] = &["eye", "high", "low", "overhead"];
pub const CAMERA_MOVES: &[&str] = &["static", "push_in", "pull_out", "pan", "track", "handheld"];

pub fn run_direction_gate(pipeline: &Value, source_text: &str) -> StoryGateResponse {
    run_direction_gate_phase(pipeline, source_text, true)
}

pub fn run_direction_intent_gate(pipeline: &Value, source_text: &str) -> StoryGateResponse {
    run_direction_gate_phase(pipeline, source_text, false)
}

fn run_direction_gate_phase(
    pipeline: &Value,
    source_text: &str,
    execution: bool,
) -> StoryGateResponse {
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
    let beat_ids = collect_beat_ids(pipeline)
        .into_iter()
        .collect::<std::collections::BTreeSet<_>>();
    let beat_scenes = beat_scene_map(pipeline);
    let mut covered = std::collections::BTreeSet::new();
    let lines: Vec<&str> = source_text.split('\n').collect();
    for (index, shot) in shots.iter().enumerate() {
        let shot_id = shot.get("shot_id").and_then(Value::as_str).unwrap_or("");
        let path = format!("shot_list[{index}]");
        for field in [
            "shot_id",
            "shot_size",
            "shot_function",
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
        if mode != "reference" && mode != "keyframe" {
            findings.push(finding(
                &format!("GATE_direction_mode_{index}"),
                "structural.control_mode",
                &format!("{path}.control_mode"),
                "control_mode must be reference or keyframe",
                "continue_tail and extend_tail are derived, never authored",
                "deterministic_local",
            ));
        }
        let size = shot.get("shot_size").and_then(Value::as_str).unwrap_or("");
        if !SHOT_SIZES.contains(&size) {
            findings.push(finding(
                &format!("GATE_direction_size_{index}"),
                "structural.shot_size",
                &format!("{path}.shot_size"),
                &format!("shot_size must be one of {}", SHOT_SIZES.join(", ")),
                "use the t1 shot-size enum",
                "deterministic_local",
            ));
        }
        for (field, allowed) in [
            ("camera_angle", CAMERA_ANGLES),
            ("camera_move", CAMERA_MOVES),
        ] {
            let value = shot.get(field).and_then(Value::as_str).unwrap_or("");
            if !value.is_empty() && !allowed.contains(&value) {
                findings.push(finding(
                    &format!("GATE_direction_{field}_{index}"),
                    &format!("structural.{field}"),
                    &format!("{path}.{field}"),
                    &format!("{field} must be one of {}", allowed.join(", ")),
                    &format!("use the t1 {field} enum or leave it empty"),
                    "deterministic_local",
                ));
            }
        }
        let duration = shot
            .get("duration_sec")
            .and_then(Value::as_f64)
            .unwrap_or(0.0);
        if duration <= 0.0 || duration > 20.0 {
            findings.push(finding(
                &format!("GATE_direction_duration_{index}"),
                "structural.duration",
                &format!("{path}.duration_sec"),
                "shot duration must be greater than 0 and at most 20 seconds",
                "0 < duration_sec <= 20",
                "needs_llm",
            ));
        }
        if shot.get("spatial").is_none() || shot.get("spatial") == Some(&Value::Null) {
            let error = shot
                .get("spatial_compile_error")
                .and_then(Value::as_str)
                .unwrap_or("computed spatial geometry is missing");
            findings.push(finding(
                &format!("GATE_direction_spatial_{index}"),
                "ownership.computed_spatial",
                &format!("{path}.spatial_intent"),
                error,
                "a camera move, station, target, lens and shot size that work together on the scene's anchors",
                "needs_llm",
            ));
        }
        let ids = shot
            .get("source_beat_ids")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        if ids.is_empty() {
            findings.push(finding(
                &format!("GATE_direction_beats_{index}"),
                "coverage.shot_beats",
                &format!("{path}.source_beat_ids"),
                "shot has no source beat",
                "each shot covers at least one known story beat",
                "needs_llm",
            ));
        }
        for id in ids.iter().filter_map(Value::as_str) {
            if !beat_ids.contains(id) {
                findings.push(finding(
                    &format!("GATE_direction_unknown_beat_{index}_{id}"),
                    "referential.shot_beat",
                    &format!("{path}.source_beat_ids"),
                    &format!("shot references unknown beat {id}"),
                    "source_beat_ids hit story beats",
                    "needs_llm",
                ));
            }
            if beat_scenes.get(id).is_some_and(|scene| {
                shot.get("scene_id")
                    .and_then(Value::as_str)
                    .is_some_and(|shot_scene| shot_scene != scene)
            }) {
                findings.push(finding(
                    &format!("GATE_direction_beat_scene_{index}_{id}"),
                    "referential.shot_beat_scene",
                    &format!("{path}.source_beat_ids"),
                    "shot and beat belong to different scenes",
                    "a shot cannot cross a scene boundary",
                    "needs_llm",
                ));
            }
            covered.insert(id.to_string());
        }
        let start = shot
            .get("source_start_line")
            .and_then(Value::as_i64)
            .unwrap_or(0);
        let end = shot
            .get("source_end_line")
            .and_then(Value::as_i64)
            .unwrap_or(0);
        let excerpt = shot.get("excerpt").and_then(Value::as_str).unwrap_or("");
        if excerpt.trim().is_empty() || !excerpt_matches(&lines, start, end, excerpt) {
            // The model tends to quote a paraphrase from the story, so show the source.
            let source = usize::try_from(start - 1)
                .ok()
                .zip(usize::try_from(end).ok())
                .and_then(|(from, to)| lines.get(from..to))
                .filter(|span| !span.is_empty())
                .map(|span| format!("; lines {start}-{end} read: {}", span.join(" ")))
                .unwrap_or_default();
            findings.push(finding(
                &format!("GATE_direction_excerpt_{index}"),
                "coverage.shot_excerpt",
                &format!("{path}.excerpt"),
                "shot excerpt does not match the source lines",
                &format!("excerpt must be a non-empty verbatim source span{source}"),
                "needs_llm",
            ));
        }
        if let Some(seam) = shot.get("transition_in") {
            let kind = seam.get("kind").and_then(Value::as_str).unwrap_or("");
            let continuity = seam.get("continuity").and_then(Value::as_str).unwrap_or("");
            if ![
                "hard_cut",
                "cut_on_action",
                "match_cut",
                "insert",
                "dissolve",
                "fade",
                "sound_bridge",
            ]
            .contains(&kind)
            {
                findings.push(finding(
                    &format!("GATE_direction_transition_{index}"),
                    "structural.transition",
                    &format!("{path}.transition_in.kind"),
                    "unknown transition_in.kind",
                    "use the t1 transition enum",
                    "deterministic_local",
                ));
            }
            if !["narrative", "pixel_frame", "pixel_video"].contains(&continuity) {
                findings.push(finding(
                    &format!("GATE_direction_continuity_{index}"),
                    "structural.continuity",
                    &format!("{path}.transition_in.continuity"),
                    "unknown transition continuity",
                    "use narrative, pixel_frame or pixel_video",
                    "deterministic_local",
                ));
            }
            if continuity != "narrative"
                && (index == 0
                    || seam
                        .get("motivation")
                        .and_then(Value::as_str)
                        .unwrap_or("")
                        .trim()
                        .is_empty())
            {
                findings.push(finding(
                    &format!("GATE_direction_pixel_motivation_{index}"),
                    "continuity.pixel_motivation",
                    &format!("{path}.transition_in.motivation"),
                    "pixel continuity requires a previous shot and written motivation",
                    "only a motivated continuous action or match cut may use pixel continuity",
                    "needs_llm",
                ));
            }
        }
        check_shot_speech(
            pipeline,
            shot,
            index,
            &path,
            (start, end, &lines),
            &mut findings,
        );
        check_speech_fit(pipeline, shot, index, &path, &mut findings);
        check_shot_props(pipeline, shot, index, &path, &mut findings);
        check_shot_cast_and_presence(pipeline, shot, index, &path, &mut findings);
        if execution {
            for field in ["start_visual", "end_visual", "video_prompt"] {
                if shot
                    .get(field)
                    .and_then(Value::as_str)
                    .unwrap_or("")
                    .trim()
                    .is_empty()
                {
                    findings.push(finding(
                        &format!("GATE_direction_execution_{index}_{field}"),
                        "structural.execution_prompt",
                        &format!("{path}.{field}"),
                        &format!("shot execution field {field} is empty"),
                        "direction execution writes a coherent visual narrative",
                        "needs_llm",
                    ));
                }
            }
            check_shot_performance(shot, index, &path, &mut findings);
            check_shot_atomicity(shot, index, &path, &mut findings);
            if !shot.get("audio_prompt").is_some_and(Value::is_string) {
                findings.push(finding(
                    &format!("GATE_direction_execution_{index}_audio"),
                    "structural.execution_prompt",
                    &format!("{path}.audio_prompt"),
                    "audio_prompt must be a string; use an empty string for intentional silence",
                    "direction execution owns shot audio guidance",
                    "needs_llm",
                ));
            }
        }
    }
    check_shot_seams(&shots, &mut findings);
    check_camera_directives(&shots, &lines, &mut findings);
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
    // Duration, beat binding and dialogue lines are locked after intent, so the
    // budget checks must block there; execution only re-verifies them.
    check_dialogue_coverage(pipeline, &shots, &mut findings);
    check_episode_pacing(pipeline, &shots, &mut findings);
    findings.extend(crate::craft_lint::lint_craft(pipeline, execution).findings);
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
        .ok_or_else(|| "shot_list is required before compile_spatial".to_string())?;
    let mut compiled = 0;
    let mut errors = Vec::new();
    for shot in shots.iter_mut() {
        if let Some(map) = shot.as_object_mut() {
            map.remove("spatial");
            map.remove("blocking");
            map.remove("spatial_compile_error");
        }
        match compile_shot(shot, &spaces) {
            Ok(()) => compiled += 1,
            Err(error) => {
                let shot_id = shot
                    .get("shot_id")
                    .and_then(Value::as_str)
                    .unwrap_or("shot")
                    .to_string();
                shot["spatial_compile_error"] = serde_json::json!(error.clone());
                errors.push(serde_json::json!({"shot_id": shot_id, "field_path": "spatial_intent", "error": error}));
            }
        }
    }
    settle_props(pipeline);
    let shots = pipeline
        .get("shot_list")
        .and_then(Value::as_array)
        .map(Vec::as_slice)
        .unwrap_or_default();
    let table = shots
        .iter()
        .map(|shot| {
            serde_json::json!({
                "shot_id": shot.get("shot_id").cloned().unwrap_or_default(),
                "source_beat_ids": shot.get("source_beat_ids").cloned().unwrap_or_default(),
                "spatial_intent": shot.get("spatial_intent").cloned().unwrap_or_default(),
                "spatial": shot.get("spatial").cloned().unwrap_or_default(),
                "blocking": shot.get("blocking").cloned().unwrap_or_default(),
            })
        })
        .collect::<Vec<_>>();
    Ok(serde_json::json!({"compiled": compiled, "errors": errors, "shots": table}))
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
            map.remove("spatial_compile_error");
        }
        if let Err(error) = compile_shot(shot, &spaces) {
            shot["spatial_compile_error"] = serde_json::json!(error);
        }
    }
    settle_props(pipeline);
}

/// What each character holds and wears, as `hand_props` then `worn_props`.
type Props = [Vec<Value>; 2];
const PROP_KEYS: [&str; 2] = ["hand_props", "worn_props"];

/// A mark that writes `hand_props` or `worn_props` is taken at its word. One
/// that does not keeps the state from `cast_state` or the previous shot, but
/// only for props this shot's text mentions: carrying everything turns one
/// missed put-down into a wrong prompt for the rest of the scene, and carrying
/// nothing loses what the model simply did not repeat. The result lands in the
/// compiled geometry, and each prop joins `prop_ids` because it is in the picture.
fn settle_props(pipeline: &mut Value) {
    let scenes = pipeline.get("scene_artifacts").cloned().unwrap_or_default();
    let names = pipeline
        .pointer("/entity_registry/props")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|row| {
            let id = row.get("prop_id").or_else(|| row.get("id"))?.as_str()?;
            Some((id.to_string(), row.get("name")?.as_str()?.to_string()))
        })
        .collect::<std::collections::BTreeMap<_, _>>();
    let Some(shots) = pipeline.get_mut("shot_list").and_then(Value::as_array_mut) else {
        return;
    };
    let prop = |entry: &Value| {
        let entry = entry.as_str().unwrap_or("");
        entry.split(':').next().unwrap_or(entry).to_string()
    };
    let mut state = std::collections::BTreeMap::<(String, String), Props>::new();
    for shot in shots {
        let scene_id = shot
            .get("scene_id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        let intent = shot.get("spatial_intent").cloned().unwrap_or_default();
        let text = shot_text(shot);
        let shown = |rows: &[Value]| {
            rows.iter()
                .filter(|row| {
                    names
                        .get(&prop(row))
                        .is_some_and(|name| mentions(&text, name))
                })
                .cloned()
                .collect::<Vec<_>>()
        };
        let mut in_picture = Vec::new();
        // The entry's full state and what of it shows, which the exit starts from.
        let mut entered = std::collections::BTreeMap::<String, (Props, Props)>::new();
        for (end, field, held_key) in [
            ("entry", "entry_marks", "hand_props"),
            ("exit", "exit_marks", "exit_hand_props"),
        ] {
            let written = |id: &str, key: &str| {
                intent
                    .get(field)
                    .and_then(Value::as_array)
                    .into_iter()
                    .flatten()
                    .find(|row| row.get("character_id").and_then(Value::as_str) == Some(id))
                    .and_then(|row| row.get(key))
                    .and_then(Value::as_array)
                    .cloned()
            };
            // A prop written on anyone at this end has left whoever had it.
            let claimed = intent
                .get(field)
                .and_then(Value::as_array)
                .into_iter()
                .flatten()
                .flat_map(|row| {
                    PROP_KEYS
                        .iter()
                        .filter_map(|key| row.get(*key).and_then(Value::as_array))
                })
                .flatten()
                .map(prop)
                .collect::<Vec<_>>();
            let Some(marks) = shot
                .pointer_mut(&format!("/spatial/{end}"))
                .and_then(Value::as_array_mut)
            else {
                continue;
            };
            let mut settled = Vec::new();
            for mark in marks {
                let id = mark
                    .get("character_id")
                    .and_then(Value::as_str)
                    .unwrap_or("")
                    .to_string();
                let (full_before, visible_before) =
                    entered.get(&id).cloned().unwrap_or_else(|| {
                        let full = state
                            .entry((scene_id.clone(), id.clone()))
                            .or_insert_with(|| opening(&scenes, &scene_id, &id))
                            .clone();
                        let visible = [shown(&full[0]), shown(&full[1])];
                        (full, visible)
                    });
                let here = PROP_KEYS.map(|key| written(&id, key));
                let settle = |before: &Props| -> Props {
                    let mut rows = [0, 1].map(|slot| {
                        here[slot].clone().unwrap_or_else(|| {
                            let mut kept = before[slot].clone();
                            kept.retain(|row| !claimed.contains(&prop(row)));
                            kept
                        })
                    });
                    let [held, worn] = &mut rows;
                    // Written into a hand, it is off the body; otherwise worn wins.
                    if here[0].is_some() && here[1].is_none() {
                        worn.retain(|on| !held.iter().any(|row| prop(row) == prop(on)));
                    } else {
                        held.retain(|row| !worn.iter().any(|on| prop(on) == prop(row)));
                    }
                    rows
                };
                let full = settle(&full_before);
                let visible = settle(&visible_before);
                in_picture.extend(visible.iter().flatten().map(prop));
                mark["hand_props"] = Value::Array(visible[0].clone());
                if visible[1].is_empty() {
                    if let Some(mark) = mark.as_object_mut() {
                        mark.remove("worn_props");
                    }
                } else {
                    mark["worn_props"] = Value::Array(visible[1].clone());
                }
                settled.push((id.clone(), Value::Array(visible[0].clone())));
                if end == "entry" {
                    entered.insert(id.clone(), (full.clone(), visible));
                }
                state.insert((scene_id.clone(), id), full);
            }
            for ((scene, id), rows) in &mut state {
                if *scene == scene_id && !settled.iter().any(|(row, _)| row == id) {
                    for held in rows {
                        held.retain(|row| !claimed.contains(&prop(row)));
                    }
                }
            }
            let subjects = shot
                .pointer_mut("/blocking/subjects")
                .and_then(Value::as_array_mut);
            for subject in subjects.into_iter().flatten() {
                let id = subject.get("character_id").and_then(Value::as_str);
                if let Some((_, props)) = settled.iter().find(|(row, _)| Some(row.as_str()) == id) {
                    subject[held_key] = props.clone();
                }
            }
        }
        if !in_picture.is_empty() {
            let Some(shot) = shot.as_object_mut() else {
                continue;
            };
            let listed = shot
                .entry("prop_ids")
                .or_insert_with(|| serde_json::json!([]));
            let Some(listed) = listed.as_array_mut() else {
                continue;
            };
            for id in in_picture {
                if !listed.iter().any(|row| row.as_str() == Some(id.as_str())) {
                    listed.push(serde_json::json!(id));
                }
            }
        }
    }
}

/// The scene state sheet's row for a character.
fn opening(scenes: &Value, scene_id: &str, character_id: &str) -> Props {
    let row = scenes
        .pointer(&format!("/{scene_id}/breakdown/cast_state"))
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .find(|row| row.get("character_id").and_then(Value::as_str) == Some(character_id));
    PROP_KEYS.map(|key| {
        row.and_then(|row| row.get(key))
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default()
    })
}

/// Everything a shot says is on screen or happening, without the mark fields.
fn shot_text(shot: &Value) -> String {
    let mut text = [
        "excerpt",
        "composition",
        "start_visual",
        "end_visual",
        "video_prompt",
    ]
    .iter()
    .filter_map(|key| shot.get(*key).and_then(Value::as_str))
    .collect::<Vec<_>>()
    .join("\n");
    let actions = shot.get("performance").and_then(Value::as_array);
    for action in actions
        .into_iter()
        .flatten()
        .filter_map(|row| row.get("action").and_then(Value::as_str))
    {
        text.push('\n');
        text.push_str(action);
    }
    text
}

/// Whether the text names the prop, by its full name or, for a longer name, by
/// its last two characters, which in Chinese carry the noun (铁皮钱匣, 钱匣).
fn mentions(text: &str, name: &str) -> bool {
    let length = name.chars().count();
    let noun = name
        .chars()
        .skip(length.saturating_sub(2))
        .collect::<String>();
    !name.is_empty() && (text.contains(name) || (length > 2 && text.contains(&noun)))
}

pub(crate) fn compile_shot(shot: &mut Value, spaces: &Value) -> Result<(), String> {
    let intent = shot
        .get("spatial_intent")
        .cloned()
        .ok_or_else(|| "spatial_intent is required before compile_spatial".to_string())?;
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
    if station.2.as_deref() != Some("camera_station") {
        return Err(format!("anchor {station_id} is not a camera_station"));
    }
    let target = anchor(space, target_id)?;
    if target.2.as_deref() != Some("camera_target") {
        return Err(format!("anchor {target_id} is not a camera_target"));
    }
    let end_station_id = intent
        .get("camera_end_station_id")
        .and_then(Value::as_str)
        .filter(|id| !id.is_empty())
        .unwrap_or(station_id);
    let end_station = anchor(space, end_station_id)?;
    if end_station.2.as_deref() != Some("camera_station") {
        return Err(format!("anchor {end_station_id} is not a camera_station"));
    }
    let lens = intent
        .get("lens_mm")
        .and_then(Value::as_f64)
        .unwrap_or(35.0);
    let aspect = intent
        .get("aspect_ratio")
        .and_then(Value::as_f64)
        .unwrap_or(0.5625);
    if !lens.is_finite() || lens <= 0.0 || !aspect.is_finite() || aspect <= 0.0 {
        return Err("lens_mm and aspect_ratio must be positive finite numbers".into());
    }
    let shot_id = shot
        .get("shot_id")
        .and_then(Value::as_str)
        .unwrap_or("shot");
    let authored_move = shot
        .get("camera_move")
        .and_then(Value::as_str)
        .unwrap_or("");
    let end_target_id = intent
        .get("camera_end_target_id")
        .and_then(Value::as_str)
        .filter(|id| !id.is_empty());
    let mut end_target = match end_target_id {
        Some(_) if authored_move == "static" => {
            return Err("camera_move=static keeps one aim; clear camera_end_target_id".into())
        }
        Some(id) => {
            let row = anchor(space, id)?;
            if row.2.as_deref() != Some("camera_target") {
                return Err(format!("anchor {id} is not a camera_target"));
            }
            row.1
        }
        None => target.1.clone(),
    };
    let mut start_pose = serde_json::json!({"position": station.1, "target": target.1, "lens_mm": lens, "sensor_width_mm": 36, "frame_aspect": aspect});
    let mut entry = compile_marks(space, &intent, "entry_marks", &station.1, &target.1)?;
    let exit_field = if intent
        .get("exit_marks")
        .and_then(Value::as_array)
        .is_some_and(|marks| !marks.is_empty())
    {
        "exit_marks"
    } else {
        "entry_marks"
    };
    let mut exit = compile_marks(space, &intent, exit_field, &end_station.1, &end_target)?;
    // A pan or track without an authored end aim follows whoever walks furthest,
    // as long as the end frame still satisfies the shot size.
    let mut follows = String::new();
    if end_target_id.is_none() && matches!(authored_move, "pan" | "track") {
        if let Some((character_id, arrival)) = longest_walk(&entry, &exit) {
            let aim = serde_json::json!({
                "x": arrival[0],
                "y": arrival[1],
                "z": num(&target.1, "z"),
            });
            let followed = compile_marks(space, &intent, exit_field, &end_station.1, &aim)?;
            let pose = serde_json::json!({"position": end_station.1, "target": aim, "lens_mm": lens, "sensor_width_mm": 36, "frame_aspect": aspect});
            if validate_framing(shot, &pose, &followed, "end").is_ok() {
                end_target = aim;
                exit = followed;
                follows = character_id;
            }
        }
    }
    let mut end_pose = serde_json::json!({"position": end_station.1, "target": end_target, "lens_mm": lens, "sensor_width_mm": 36, "frame_aspect": aspect});
    let axis = axis_from_intent(&intent, space, &station.1);
    let end_axis = axis_from_intent(&intent, space, &end_station.1);
    if !axis
        .get("from_ref")
        .and_then(Value::as_str)
        .unwrap_or("")
        .is_empty()
        && axis.get("side") != end_axis.get("side")
    {
        return Err("camera start/end cross the declared relationship axis".into());
    }
    validate_cast_marks(shot, &entry, &exit)?;
    let mut movement = validate_camera_move(
        shot,
        station_id,
        end_station_id,
        &station.1,
        &end_station.1,
        &target.1,
        &end_target,
    )
    .map_err(|error| {
        if matches!(authored_move, "push_in" | "pull_out" | "track") {
            format!(
                "{error}. {}",
                move_options(space, authored_move, &target.1, &end_target)
            )
        } else {
            error
        }
    })?;
    if movement == "static" && end_target != target.1 {
        movement = "pan";
    }
    let mut subject = String::new();
    if let Some(framed) =
        crate::shot_framing::reframe(shot, space, &start_pose, &end_pose, &entry, &exit)
    {
        (start_pose, end_pose) = (framed.start, framed.end);
        subject = framed.subject_id;
        entry = compile_marks(
            space,
            &intent,
            "entry_marks",
            &start_pose["position"],
            &start_pose["target"],
        )?;
        exit = compile_marks(
            space,
            &intent,
            exit_field,
            &end_pose["position"],
            &end_pose["target"],
        )?;
        if movement == "static" && end_pose["target"] != start_pose["target"] {
            movement = "pan";
        }
    }
    for (pose, marks, end) in [(&start_pose, &entry, "start"), (&end_pose, &exit, "end")] {
        validate_framing(shot, pose, marks, end)
            .map_err(|error| format!("{error}. {}", framing_options(space, shot, pose, marks)))?;
    }
    let subjects = entry.iter().map(|subject| {
        let character_id = subject.get("character_id").and_then(Value::as_str).unwrap_or("");
        let exit_subject = exit.iter().find(|row| row.get("character_id").and_then(Value::as_str) == Some(character_id));
        serde_json::json!({
            "character_id": character_id,
            "screen_side": subject.get("screen_side").cloned().unwrap_or_default(),
            "facing": "toward",
            "gaze_ref": subject.get("gaze_ref").cloned().unwrap_or(Value::Null),
            "hand_props": subject.get("hand_props").cloned().unwrap_or(serde_json::json!([])),
            "exit_screen_side": exit_subject.and_then(|row| row.get("screen_side")).cloned().unwrap_or_default(),
            "exit_facing": "toward",
            "exit_hand_props": exit_subject.and_then(|row| row.get("hand_props")).cloned().unwrap_or(serde_json::json!([])),
        })
    }).collect::<Vec<_>>();
    shot["spatial"] = serde_json::json!({
        "space_id": space_id,
        "camera": {
            "camera_id": format!("CAM_{shot_id}"), "space_id": space_id,
            "station_anchor_id": station_id, "target_anchor_id": target_id,
            "station_name": station.0, "target_name": target.0,
            "start": start_pose, "end": end_pose,
            "movement": movement,
            "end_target_anchor_id": end_target_id.unwrap_or(""),
            "follows_character_id": follows,
            "authored_lens_mm": lens,
            "subject_character_id": subject,
            "frame_aspect": aspect,
        },
        "axis": axis, "entry": entry, "exit": exit,
    });
    shot["blocking"] = serde_json::json!({
        "subjects": subjects, "axis_id": axis.get("axis_id").cloned().unwrap_or(serde_json::json!("")),
        "enters": intent.get("enters").cloned().unwrap_or(serde_json::json!([])),
        "exits": intent.get("exits").cloned().unwrap_or(serde_json::json!([])),
    });
    Ok(())
}

/// The character who covers the most ground, with the point they arrive at.
fn longest_walk(entry: &[Value], exit: &[Value]) -> Option<(String, [f64; 2])> {
    entry
        .iter()
        .filter_map(|from| {
            let id = from.get("character_id")?.as_str()?;
            let to = exit
                .iter()
                .find(|row| row.get("character_id").and_then(Value::as_str) == Some(id))?;
            let arrival = [num(&to["position"], "x"), num(&to["position"], "y")];
            let length = (arrival[0] - num(&from["position"], "x"))
                .hypot(arrival[1] - num(&from["position"], "y"));
            (length > 0.3).then(|| (length, id.to_string(), arrival))
        })
        .max_by(|left, right| left.0.total_cmp(&right.0))
        .map(|(_, id, arrival)| (id, arrival))
}

fn compile_marks(
    space: &Value,
    intent: &Value,
    field: &str,
    camera: &Value,
    target: &Value,
) -> Result<Vec<Value>, String> {
    let mut out = Vec::new();
    let Some(marks) = intent.get(field).and_then(Value::as_array) else {
        return Ok(out);
    };
    let spread = stacking_offsets(space, marks)?;
    for (mark, offset) in marks.iter().zip(spread) {
        let character_id = mark
            .get("character_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        let anchor_id = mark.get("anchor_id").and_then(Value::as_str).unwrap_or("");
        if character_id.is_empty() {
            return Err(format!("{field} mark is missing character_id"));
        }
        let placed = anchor(space, anchor_id)?;
        if placed
            .2
            .as_deref()
            .is_some_and(|kind| kind != "character_mark")
        {
            return Err(format!("anchor {anchor_id} is not a character_mark"));
        }
        let mut position = placed.1.clone();
        if offset != 0.0 {
            position["x"] = serde_json::json!(num(&position, "x") + offset);
        }
        let side = screen_side(camera, target, &position);
        let mut compiled = serde_json::json!({
            "character_id": character_id, "anchor_id": anchor_id, "position": position,
            "screen_side": side, "facing": "toward", "gaze_ref": mark.get("gaze_ref").cloned().unwrap_or(Value::Null),
            "hand_props": mark.get("hand_props").cloned().unwrap_or(serde_json::json!([])),
        });
        crate::mark_pose::pose_mark(&mut compiled, mark, space, marks, camera)?;
        out.push(compiled);
    }
    Ok(out)
}

/// Two characters cannot stand in one spot: those sharing a point are spread
/// shoulder to shoulder along x, in character id order so every shot agrees.
fn stacking_offsets(space: &Value, marks: &[Value]) -> Result<Vec<f64>, String> {
    const SHOULDER: f64 = 0.6;
    let mut groups = std::collections::BTreeMap::<String, Vec<(&str, usize)>>::new();
    for (index, mark) in marks.iter().enumerate() {
        let anchor_id = mark.get("anchor_id").and_then(Value::as_str).unwrap_or("");
        let position = anchor(space, anchor_id)?.1;
        let spot = format!("{:.1} {:.1}", num(&position, "x"), num(&position, "y"));
        let id = mark
            .get("character_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        groups.entry(spot).or_default().push((id, index));
    }
    let mut offsets = vec![0.0; marks.len()];
    for group in groups.values_mut() {
        group.sort();
        let middle = (group.len() as f64 - 1.0) / 2.0;
        for (place, (_, index)) in group.iter().enumerate() {
            offsets[*index] = (place as f64 - middle) * SHOULDER;
        }
    }
    Ok(offsets)
}

fn validate_cast_marks(shot: &Value, entry: &[Value], exit: &[Value]) -> Result<(), String> {
    let cast = shot
        .get("cast_bindings")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    for binding in cast {
        let id = binding
            .get("character_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        if id.is_empty() {
            continue;
        }
        if !entry
            .iter()
            .any(|mark| mark.get("character_id").and_then(Value::as_str) == Some(id))
        {
            return Err(format!("cast member {id} has no entry mark"));
        }
        if !exit
            .iter()
            .any(|mark| mark.get("character_id").and_then(Value::as_str) == Some(id))
        {
            return Err(format!("cast member {id} has no exit mark"));
        }
    }
    Ok(())
}

/// The authored move must be physically possible on the selected anchors:
/// dolly moves need a second station, push/pull must change the distance to
/// the target in the named direction, and locked-off moves stay on one station.
fn validate_camera_move(
    shot: &Value,
    station_id: &str,
    end_station_id: &str,
    start: &Value,
    end: &Value,
    target: &Value,
    end_target: &Value,
) -> Result<&'static str, String> {
    let moves = station_id != end_station_id;
    let authored = shot
        .get("camera_move")
        .and_then(Value::as_str)
        .unwrap_or("");
    let distance = |from: &Value, to: &Value| {
        let delta = [
            num(to, "x") - num(from, "x"),
            num(to, "y") - num(from, "y"),
            num(to, "z") - num(from, "z"),
        ];
        dot(delta, delta).sqrt()
    };
    match authored {
        "" => Ok(if moves { "dolly" } else { "static" }),
        "static" | "pan" if moves => Err(format!(
            "camera_move={authored} keeps the camera on one station; clear camera_end_station_id or choose a travelling move"
        )),
        "static" | "pan" => Ok(if authored == "pan" { "pan" } else { "static" }),
        "push_in" | "pull_out" | "track" if !moves => Err(format!(
            "camera_move={authored} needs a camera_end_station_id different from camera_station_id"
        )),
        "push_in" if distance(end, end_target) >= distance(start, target) - 0.05 => {
            Err("camera_move=push_in must end closer to the camera target".into())
        }
        "pull_out" if distance(end, end_target) <= distance(start, target) + 0.05 => {
            Err("camera_move=pull_out must end farther from the camera target".into())
        }
        "push_in" => Ok("push_in"),
        "pull_out" => Ok("pull_out"),
        "track" => Ok("track"),
        "handheld" => Ok("handheld"),
        other => Err(format!("unknown camera_move {other}")),
    }
}

fn validate_framing(
    shot: &Value,
    camera: &Value,
    marks: &[Value],
    end: &str,
) -> Result<(), String> {
    let size = shot.get("shot_size").and_then(Value::as_str).unwrap_or("");
    if size == "empty" || size == "insert" || marks.is_empty() {
        return Ok(());
    }
    let outside = marks
        .iter()
        .filter(|mark| !head_visible(camera, crate::mark_pose::head_point(mark)))
        .filter_map(|mark| mark.get("character_id").and_then(Value::as_str))
        .collect::<Vec<_>>();
    let visible = marks.len() - outside.len();
    let full_cast = size == "wide" || size == "extreme_wide";
    if (full_cast && visible != marks.len()) || (!full_cast && visible == 0) {
        return Err(format!(
            "{end} framing shows {visible}/{} cast heads for shot_size={size}; out of frame: {}",
            marks.len(),
            outside.join(", ")
        ));
    }
    Ok(())
}

pub(crate) fn anchors_of_kind<'a>(
    space: &'a Value,
    kind: &'a str,
) -> impl Iterator<Item = (&'a str, &'a Value)> {
    space
        .get("anchors")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter(move |row| row.get("kind").and_then(Value::as_str) == Some(kind))
        .filter_map(|row| Some((row.get("anchor_id")?.as_str()?, row.get("position")?)))
}

/// The station pairs that satisfy a travelling move, largest change first.
/// Each end is measured to its own aim, as `validate_camera_move` does.
fn move_options(space: &Value, authored: &str, start: &Value, end: &Value) -> String {
    let distance = |position: &Value, aim: &Value| {
        let delta = ["x", "y", "z"].map(|axis| num(position, axis) - num(aim, axis));
        dot(delta, delta).sqrt()
    };
    let mut pairs = Vec::new();
    for (from_id, from) in anchors_of_kind(space, "camera_station") {
        for (to_id, to) in anchors_of_kind(space, "camera_station") {
            let (near, far) = (distance(from, start), distance(to, end));
            let fits = from_id != to_id
                && match authored {
                    "push_in" => far < near - 0.05,
                    "pull_out" => far > near + 0.05,
                    _ => true,
                };
            if fits {
                let row = format!("{from_id} -> {to_id} ({near:.1}m -> {far:.1}m)");
                pairs.push(((far - near).abs(), row));
            }
        }
    }
    let fallback = "camera_move=static with camera_end_station_id set to null";
    if pairs.is_empty() {
        return format!(
            "No pair of stations works for {authored} with these targets: use {fallback}"
        );
    }
    pairs.sort_by(|left, right| right.0.total_cmp(&left.0));
    let listed = pairs
        .into_iter()
        .take(4)
        .map(|(_, row)| row)
        .collect::<Vec<_>>()
        .join(", ");
    format!(
        "Pairs that work for {authored} with these targets (camera_station_id -> camera_end_station_id): {listed}. Otherwise use {fallback}"
    )
}

/// Station and lens changes that would bring the required heads into frame.
fn framing_options(space: &Value, shot: &Value, pose: &Value, marks: &[Value]) -> String {
    let fits = |candidate: &Value| validate_framing(shot, candidate, marks, "").is_ok();
    let stations = anchors_of_kind(space, "camera_station")
        .filter(|(_, position)| {
            let mut candidate = pose.clone();
            candidate["position"] = (*position).clone();
            fits(&candidate)
        })
        .filter(|(id, _)| {
            let intent = shot.get("spatial_intent");
            let named = |key: &str| intent.and_then(|row| row.get(key)).and_then(Value::as_str);
            let other = named("camera_end_station_id").filter(|end| !end.is_empty());
            other.is_none_or(|end| end != *id || named("camera_station_id") == Some(end))
        })
        .map(|(id, _)| id)
        .collect::<Vec<_>>();
    let current = pose.get("lens_mm").and_then(Value::as_f64).unwrap_or(35.0);
    let lens = [28.0, 24.0, 20.0, 18.0, 15.0]
        .into_iter()
        .filter(|lens| *lens < current)
        .find(|lens| {
            let mut candidate = pose.clone();
            candidate["lens_mm"] = serde_json::json!(lens);
            fits(&candidate)
        });
    let mut options = Vec::new();
    if !stations.is_empty() {
        options.push(format!(
            "use station {} with the same target and lens",
            stations.join(" or ")
        ));
    }
    if let Some(lens) = lens {
        options.push(format!("set lens_mm to {lens} from the same station"));
    }
    if options.is_empty() {
        options
            .push("choose a camera_target between the characters, or a tighter shot_size".into());
    }
    format!("To fix: {}", options.join(", or "))
}

pub(crate) fn head_visible(camera: &Value, head: [f64; 3]) -> bool {
    let origin = camera.get("position").cloned().unwrap_or(Value::Null);
    let target = camera.get("target").cloned().unwrap_or(Value::Null);
    let lens = camera
        .get("lens_mm")
        .and_then(Value::as_f64)
        .unwrap_or(35.0);
    let aspect = camera
        .pointer("/frame_aspect")
        .and_then(Value::as_f64)
        .or_else(|| camera.get("aspect_ratio").and_then(Value::as_f64))
        .unwrap_or(0.5625);
    let sensor = camera
        .get("sensor_width_mm")
        .and_then(Value::as_f64)
        .unwrap_or(36.0);
    let forward = [
        num(&target, "x") - num(&origin, "x"),
        num(&target, "y") - num(&origin, "y"),
        num(&target, "z") - num(&origin, "z"),
    ];
    let length = dot(forward, forward).sqrt();
    if length <= 0.0001 {
        return false;
    }
    let forward = forward.map(|value| value / length);
    let mut right = [forward[1], -forward[0], 0.0];
    let right_length = dot(right, right).sqrt();
    if right_length <= 0.0001 {
        right = [1.0, 0.0, 0.0]
    } else {
        right = right.map(|value| value / right_length);
    }
    let up = [
        right[1] * forward[2],
        -right[0] * forward[2],
        right[0] * forward[1] - right[1] * forward[0],
    ];
    let point = [
        head[0] - num(&origin, "x"),
        head[1] - num(&origin, "y"),
        head[2] - num(&origin, "z"),
    ];
    let depth = dot(point, forward);
    if depth <= 0.0 {
        return false;
    }
    let horizontal = dot(point, right).abs() / depth;
    let vertical = dot(point, up).abs() / depth;
    horizontal <= sensor / (2.0 * lens) && vertical <= sensor / aspect / (2.0 * lens)
}

fn dot(left: [f64; 3], right: [f64; 3]) -> f64 {
    left[0] * right[0] + left[1] * right[1] + left[2] * right[2]
}
fn anchor(space: &Value, anchor_id: &str) -> Result<(String, Value, Option<String>), String> {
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
    let kind = row.get("kind").and_then(Value::as_str).map(str::to_string);
    Ok((name, position, kind))
}

/// The relationship line between two characters, from where this shot puts them.
/// A two-hander that names no line takes the one between its two characters.
fn axis_from_intent(intent: &Value, space: &Value, camera: &Value) -> Value {
    let marks = intent
        .get("entry_marks")
        .and_then(Value::as_array)
        .map(Vec::as_slice)
        .unwrap_or_default();
    let field = |row: &Value, key: &str| {
        row.get(key)
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string()
    };
    let mut from_ref = field(intent, "axis_from_ref");
    let mut to_ref = field(intent, "axis_to_ref");
    if from_ref.is_empty() && to_ref.is_empty() && marks.len() == 2 {
        let mut ids = [
            field(&marks[0], "character_id"),
            field(&marks[1], "character_id"),
        ];
        ids.sort();
        [from_ref, to_ref] = ids.map(|id| format!("character:{id}"));
    }
    let place = |reference: &str| {
        let id = reference.strip_prefix("character:")?;
        marks
            .iter()
            .find(|mark| field(mark, "character_id") == id)
            .and_then(|mark| anchor(space, &field(mark, "anchor_id")).ok())
            .map(|placed| placed.1)
            .or_else(|| character_mark(space, reference))
    };
    let from = place(&from_ref);
    let to = place(&to_ref);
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
        let declared = row.get("character_id").and_then(Value::as_str);
        if declared == Some(character_id)
            || (declared.is_none()
                && (id == character_id
                    || id == format!("mark_character_{character_id}")
                    || id.ends_with(&format!("_{character_id}"))))
        {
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

fn check_shot_seams(shots: &[Value], findings: &mut Vec<GateFinding>) {
    for index in 1..shots.len() {
        let previous = &shots[index - 1];
        let current = &shots[index];
        // A new scene is a new time or place: nothing carries across it.
        if previous.get("scene_id") != current.get("scene_id") {
            continue;
        }
        let previous_exits = previous
            .pointer("/spatial_intent/exits")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default()
            .into_iter()
            .filter_map(|row| {
                row.as_str().map(str::to_string).or_else(|| {
                    row.get("character_id")
                        .and_then(Value::as_str)
                        .map(str::to_string)
                })
            })
            .collect::<std::collections::BTreeSet<_>>();
        let current_enters = current
            .pointer("/spatial_intent/enters")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default()
            .into_iter()
            .filter_map(|row| {
                row.as_str().map(str::to_string).or_else(|| {
                    row.get("character_id")
                        .and_then(Value::as_str)
                        .map(str::to_string)
                })
            })
            .collect::<std::collections::BTreeSet<_>>();
        let current_entry = current
            .pointer("/spatial/entry")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        for id in &previous_exits {
            if current_entry
                .iter()
                .any(|mark| mark.get("character_id").and_then(Value::as_str) == Some(id))
                && !current_enters.contains(id)
            {
                findings.push(finding(
                    &format!("GATE_direction_reentry_{index}_{id}"),
                    "continuity.presence_handoff",
                    &format!("shot_list[{index}].spatial_intent.enters"),
                    &format!("character {id} returns after an exit without a declared re-entry"),
                    "declare enters for a character who exited the previous shot",
                    "needs_llm",
                ));
            }
        }
        let previous_exit = previous
            .pointer("/spatial/exit")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        let motivated = current
            .pointer("/transition_in/motivation")
            .and_then(Value::as_str)
            .is_some_and(|text| !text.trim().is_empty());
        for before in previous_exit {
            let Some(id) = before.get("character_id").and_then(Value::as_str) else {
                continue;
            };
            let Some(after) = current_entry
                .iter()
                .find(|mark| mark.get("character_id").and_then(Value::as_str) == Some(id))
            else {
                continue;
            };
            let same_space =
                previous.pointer("/spatial/space_id") == current.pointer("/spatial/space_id");
            let shown = |mark: &Value, key: &str| match mark.get(key) {
                None | Some(Value::Null) => "none".to_string(),
                Some(Value::String(text)) => text.clone(),
                Some(other) => other.to_string(),
            };
            let mut changes = Vec::new();
            if same_space && before.get("anchor_id") != after.get("anchor_id") {
                changes.push(format!(
                    "position {} -> {}",
                    shown(&before, "anchor_id"),
                    shown(after, "anchor_id")
                ));
            }
            for key in ["posture", "screen_side", "facing", "hand_props"] {
                // Centre to a side is ordinary coverage; only swapping sides crosses the line.
                if key == "screen_side" && !swaps_sides(&before, after) {
                    continue;
                }
                // Props are written where they show, so a shot that names none says nothing.
                let unsaid = |mark: &Value| {
                    mark.get(key)
                        .and_then(Value::as_array)
                        .is_none_or(Vec::is_empty)
                };
                if key == "hand_props" && (unsaid(&before) || unsaid(after)) {
                    continue;
                }
                if before.get(key) != after.get(key) {
                    changes.push(format!(
                        "{key} {} -> {}",
                        shown(&before, key),
                        shown(after, key)
                    ));
                }
            }
            if motivated || changes.is_empty() {
                continue;
            }
            let from = previous
                .get("shot_id")
                .and_then(Value::as_str)
                .unwrap_or("the previous shot");
            findings.push(finding(
                &format!("GATE_direction_seam_{index}_{id}"),
                "continuity.spatial_handoff",
                &format!("shot_list[{index}].transition_in.motivation"),
                &format!(
                    "{id} changes across the cut from {from}: {}",
                    changes.join(", ")
                ),
                &format!(
                    "write transition_in.motivation on this shot saying why. Only if the change was a mistake, match {from}: anchor and posture come from spatial_intent.entry_marks, but screen_side is computed from the camera station and target, so marks alone cannot change it"
                ),
                "needs_llm",
            ));
        }
    }
}

fn swaps_sides(before: &Value, after: &Value) -> bool {
    let side = |mark: &Value| {
        mark.get("screen_side")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string()
    };
    matches!(
        (side(before).as_str(), side(after).as_str()),
        ("left", "right") | ("right", "left")
    )
}

/// Whether someone changes screen side across the cut without a written reason.
pub(crate) fn crosses_the_line(previous: &Value, current: &Value) -> bool {
    let motivated = current
        .pointer("/transition_in/motivation")
        .and_then(Value::as_str)
        .is_some_and(|text| !text.trim().is_empty());
    if motivated || previous.get("scene_id") != current.get("scene_id") {
        return false;
    }
    let marks = |shot: &Value, pointer: &str| {
        shot.pointer(pointer)
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default()
    };
    let entry = marks(current, "/spatial/entry");
    marks(previous, "/spatial/exit").iter().any(|before| {
        entry.iter().any(|after| {
            after.get("character_id") == before.get("character_id") && swaps_sides(before, after)
        })
    })
}

fn beat_scene_map(pipeline: &Value) -> std::collections::BTreeMap<String, String> {
    let mut out = std::collections::BTreeMap::new();
    if let Some(scenes) = pipeline.get("scene_artifacts").and_then(Value::as_object) {
        for (scene_id, scene) in scenes {
            if let Some(beats) = scene.pointer("/analysis/beats").and_then(Value::as_array) {
                for beat in beats {
                    if let Some(id) = beat.get("beat_id").and_then(Value::as_str) {
                        out.insert(id.to_string(), scene_id.clone());
                    }
                }
            }
        }
    }
    out
}

fn check_shot_cast_and_presence(
    pipeline: &Value,
    shot: &Value,
    index: usize,
    path: &str,
    findings: &mut Vec<GateFinding>,
) {
    let characters = pipeline
        .pointer("/entity_registry/characters")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let character_ids = characters
        .iter()
        .filter_map(|row| {
            row.get("character_id")
                .or_else(|| row.get("id"))
                .and_then(Value::as_str)
        })
        .collect::<Vec<_>>();
    let bindings = shot
        .get("cast_bindings")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let mut bound = std::collections::BTreeSet::new();
    for (binding_index, binding) in bindings.iter().enumerate() {
        let character_id = binding
            .get("character_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        let look_id = binding.get("look_id").and_then(Value::as_str).unwrap_or("");
        if !character_ids.contains(&character_id) {
            findings.push(finding(
                &format!("GATE_direction_cast_{index}_{binding_index}"),
                "referential.shot_cast",
                &format!("{path}.cast_bindings[{binding_index}].character_id"),
                "shot cast character is not registered",
                "cast_bindings hit registry characters",
                "needs_llm",
            ));
            continue;
        }
        bound.insert(character_id);
        let character = characters.iter().find(|row| {
            row.get("character_id")
                .or_else(|| row.get("id"))
                .and_then(Value::as_str)
                == Some(character_id)
        });
        let valid_look = character.is_some_and(|row| {
            row.get("looks")
                .and_then(Value::as_array)
                .is_some_and(|looks| {
                    looks.iter().any(|look| {
                        look.get("look_id")
                            .or_else(|| look.get("id"))
                            .and_then(Value::as_str)
                            == Some(look_id)
                    })
                })
        });
        if look_id.is_empty() || !valid_look {
            findings.push(finding(
                &format!("GATE_direction_look_{index}_{binding_index}"),
                "referential.shot_look",
                &format!("{path}.cast_bindings[{binding_index}].look_id"),
                "shot look is missing or belongs to another character",
                "look_id hits a look owned by character_id",
                "needs_llm",
            ));
        }
        if let Some(scene_cast) = shot
            .get("scene_id")
            .and_then(Value::as_str)
            .and_then(|scene| {
                pipeline.pointer(&format!("/scene_artifacts/{scene}/breakdown/cast_present"))
            })
            .and_then(Value::as_array)
        {
            if !scene_cast.iter().any(|row| {
                row.as_str() == Some(character_id)
                    || row.get("character_id").and_then(Value::as_str) == Some(character_id)
            }) {
                findings.push(finding(
                    &format!("GATE_direction_scene_cast_{index}_{binding_index}"),
                    "referential.shot_scene_cast",
                    &format!("{path}.cast_bindings[{binding_index}]"),
                    "shot cast member is not present in the story scene",
                    "shot cast is a subset of scene cast_present",
                    "needs_llm",
                ));
            }
        }
    }
    if let Some(lines) = shot.get("dialogue_lines").and_then(Value::as_array) {
        for (line_index, line) in lines.iter().enumerate() {
            if line
                .get("visibility")
                .and_then(Value::as_str)
                .unwrap_or("on_camera")
                == "on_camera"
                && line
                    .get("kind")
                    .and_then(Value::as_str)
                    .unwrap_or("dialogue")
                    == "dialogue"
            {
                let speaker = line.get("speaker_id").and_then(Value::as_str).unwrap_or("");
                if !bound.contains(speaker) {
                    findings.push(finding(
                        &format!("GATE_direction_speaker_cast_{index}_{line_index}"),
                        "referential.speaker_cast",
                        &format!("{path}.dialogue_lines[{line_index}].speaker_id"),
                        "on-camera speaker has no cast/look binding",
                        "on-camera speakers are bound in cast_bindings",
                        "needs_llm",
                    ));
                }
            }
        }
    }
    let prop_ids = shot
        .get("prop_ids")
        .and_then(Value::as_array)
        .map(|rows| rows.iter().filter_map(Value::as_str).collect::<Vec<_>>())
        .unwrap_or_default();
    for field in ["entry_marks", "exit_marks"] {
        if let Some(marks) = shot
            .pointer(&format!("/spatial_intent/{field}"))
            .and_then(Value::as_array)
        {
            for (mark_index, mark) in marks.iter().enumerate() {
                let character_id = mark
                    .get("character_id")
                    .and_then(Value::as_str)
                    .unwrap_or("");
                if !bound.contains(character_id) {
                    findings.push(finding(
                        &format!("GATE_direction_mark_cast_{index}_{field}_{mark_index}"),
                        "referential.mark_cast",
                        &format!("{path}.spatial_intent.{field}[{mark_index}].character_id"),
                        "spatial mark character has no cast binding",
                        "spatial marks reference shot cast",
                        "needs_llm",
                    ));
                }
                for key in ["hand_props", "worn_props"] {
                    let Some(props) = mark.get(key).and_then(Value::as_array) else {
                        continue;
                    };
                    for prop in props.iter().filter_map(Value::as_str) {
                        if !prop_ids.contains(&prop.split(':').next().unwrap_or(prop)) {
                            findings.push(finding(
                                &format!("GATE_direction_{key}_{index}_{field}_{mark_index}"),
                                "referential.hand_prop",
                                &format!("{path}.spatial_intent.{field}[{mark_index}].{key}"),
                                "held or worn prop is not listed in shot prop_ids",
                                "held and worn props also appear in shot prop_ids",
                                "needs_llm",
                            ));
                        }
                    }
                }
            }
        }
    }
    for field in ["enters", "exits"] {
        if let Some(rows) = shot
            .pointer(&format!("/spatial_intent/{field}"))
            .and_then(Value::as_array)
        {
            for (row_index, row) in rows.iter().enumerate() {
                let id = row
                    .as_str()
                    .or_else(|| row.get("character_id").and_then(Value::as_str))
                    .unwrap_or("");
                if !character_ids.contains(&id) {
                    findings.push(finding(
                        &format!("GATE_direction_presence_{index}_{field}_{row_index}"),
                        "referential.presence",
                        &format!("{path}.spatial_intent.{field}[{row_index}]"),
                        "presence event references an unknown character",
                        "enters/exits contain registry character ids",
                        "needs_llm",
                    ));
                }
            }
        }
    }
}

fn check_dialogue_coverage(pipeline: &Value, shots: &[Value], findings: &mut Vec<GateFinding>) {
    let Some(scenes) = pipeline.get("scene_artifacts").and_then(Value::as_object) else {
        return;
    };
    for (scene_id, scene) in scenes {
        let occurrences = scene
            .pointer("/breakdown/dialogue_occurrences")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        for occurrence in occurrences {
            let id = occurrence
                .get("occurrence_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            let text = occurrence.get("text").and_then(Value::as_str).unwrap_or("");
            let speaker = occurrence
                .get("speaker_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            let covered = shots.iter().any(|shot| {
                shot.get("scene_id").and_then(Value::as_str) == Some(scene_id)
                    && shot
                        .get("dialogue_lines")
                        .and_then(Value::as_array)
                        .is_some_and(|lines| {
                            lines.iter().any(|line| {
                                line.get("text").and_then(Value::as_str) == Some(text)
                                    && line.get("speaker_id").and_then(Value::as_str)
                                        == Some(speaker)
                            })
                        })
            });
            if !covered {
                findings.push(finding(
                    &format!("GATE_direction_dialogue_coverage_{id}"),
                    "coverage.dialogue_occurrence",
                    "shot_list.dialogue_lines",
                    &format!("story dialogue occurrence {id} is not covered by a shot"),
                    "every story dialogue occurrence is spoken once in direction",
                    "needs_llm",
                ));
            }
        }
    }
}

/// Positions of the shots that bind a hook or turn beat.
pub(crate) fn turn_shots(pipeline: &Value, shots: &[Value]) -> Vec<usize> {
    let beat_types = pipeline
        .get("scene_artifacts")
        .and_then(Value::as_object)
        .into_iter()
        .flat_map(|scenes| scenes.values())
        .filter_map(|scene| scene.pointer("/analysis/beats").and_then(Value::as_array))
        .flatten()
        .filter_map(|beat| {
            let kind = beat.get("beat_type")?.as_str()?;
            (kind == "hook" || kind == "turn").then(|| beat.get("beat_id")?.as_str())?
        })
        .collect::<std::collections::BTreeSet<_>>();
    shots
        .iter()
        .enumerate()
        .filter(|(_, shot)| {
            shot.get("source_beat_ids")
                .and_then(Value::as_array)
                .into_iter()
                .flatten()
                .filter_map(Value::as_str)
                .any(|id| beat_types.contains(id))
        })
        .map(|(index, _)| index)
        .collect()
}

fn check_episode_pacing(pipeline: &Value, shots: &[Value], findings: &mut Vec<GateFinding>) {
    let Some(target) = pipeline
        .get("target_duration_sec")
        .and_then(Value::as_f64)
        .filter(|value| *value > 0.0)
    else {
        return;
    };
    let total = shots
        .iter()
        .filter_map(|shot| shot.get("duration_sec").and_then(Value::as_f64))
        .sum::<f64>();
    if total < target * 0.8 || total > target * 1.1 {
        findings.push(finding(
            "GATE_direction_episode_duration",
            "budget.episode_duration",
            "shot_list.duration_sec",
            &format!(
                "episode duration {total:.2}s is outside the 80%-110% budget for target {target:.2}s"
            ),
            &format!(
                "shot durations summing to {:.1}-{:.1}s: {} {:.1}s or more",
                target * 0.8,
                target * 1.1,
                if total > target { "cut" } else { "add" },
                if total > target {
                    total - target * 1.1
                } else {
                    target * 0.8 - total
                }
            ),
            "needs_llm",
        ));
    }
    let max_shots = (target / 2.0).ceil().max(1.0) as usize;
    if shots.len() > max_shots {
        findings.push(finding(
            "GATE_direction_shot_budget",
            "budget.shot_count",
            "shot_list",
            &format!(
                "{} shots exceed the short-drama budget of {max_shots}",
                shots.len()
            ),
            "keep at most ceil(target_duration_sec / 2) shots",
            "needs_llm",
        ));
    }
    let mut cursor = 0.0;
    let mut turns = Vec::new();
    let turning = turn_shots(pipeline, shots);
    for (index, shot) in shots.iter().enumerate() {
        if turning.contains(&index) {
            let id = shot.get("shot_id").and_then(Value::as_str).unwrap_or("?");
            turns.push((cursor, id, index));
        }
        cursor += shot
            .get("duration_sec")
            .and_then(Value::as_f64)
            .unwrap_or(0.0);
    }
    // Naming the shots inside a gap keeps the fix from landing outside it.
    let timed = |range: &[Value]| {
        range
            .iter()
            .map(|shot| {
                format!(
                    "{} {}s",
                    shot.get("shot_id").and_then(Value::as_str).unwrap_or("?"),
                    shot.get("duration_sec")
                        .and_then(Value::as_f64)
                        .unwrap_or(0.0)
                )
            })
            .collect::<Vec<_>>()
            .join(", ")
    };
    let mut problems = Vec::new();
    match turns.first() {
        None => problems.push("no shot binds a hook or turn beat".to_string()),
        Some((time, id, index)) if *time > 3.0 => problems.push(format!(
            "the first hook/turn shot {id} starts at {time:.1}s; before it: {}",
            timed(&shots[..*index])
        )),
        _ => {}
    }
    for pair in turns.windows(2) {
        let gap = pair[1].0 - pair[0].0;
        if gap > 30.0 {
            problems.push(format!(
                "{gap:.1}s pass between hook/turn shots {} and {}; shorten these by {:.1}s in total or bind a hook/turn beat to a middle one: {}",
                pair[0].1,
                pair[1].1,
                gap - 30.0,
                timed(&shots[pair[0].2..pair[1].2])
            ));
        }
    }
    if let Some((time, id, index)) = turns.last() {
        let tail = cursor - time;
        if tail > 30.0 {
            problems.push(format!(
                "the last hook/turn shot {id} starts at {time:.1}s and the episode ends at {cursor:.1}s, {:.1}s too long a tail: {}",
                tail - 30.0,
                timed(&shots[*index..])
            ));
        }
    }
    if !problems.is_empty() {
        findings.push(finding(
            "GATE_direction_episode_pacing",
            "budget.episode_pacing",
            "shot_list.source_beat_ids",
            &problems.join("; "),
            "a hook/turn shot starting within 3s and no more than 30s from each to the next or to the end; change shot durations, bind a hook/turn beat to a shot, or set beat_type to turn in a middle beat's beat.json, without dropping story coverage",
            "needs_llm",
        ));
    }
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

fn check_shot_speech(
    pipeline: &Value,
    shot: &Value,
    index: usize,
    path: &str,
    source: (i64, i64, &[&str]),
    findings: &mut Vec<GateFinding>,
) {
    let (source_start, source_end, source_lines) = source;
    let Some(lines) = shot.get("dialogue_lines").and_then(Value::as_array) else {
        return;
    };
    let character_ids = registry_ids(pipeline, "characters", &["character_id", "id"]);
    for (line_index, line) in lines.iter().enumerate() {
        let text = line
            .get("text")
            .and_then(Value::as_str)
            .unwrap_or("")
            .trim();
        let field = format!("{path}.dialogue_lines[{line_index}]");
        if text.is_empty() {
            findings.push(finding(
                &format!("GATE_direction_speech_empty_{index}_{line_index}"),
                "structural.speech_text",
                &format!("{field}.text"),
                "spoken text is empty",
                "dialogue_lines contain verbatim source text",
                "needs_llm",
            ));
            continue;
        }
        if source_start < 1
            || source_end < source_start
            || !excerpt_matches(source_lines, source_start, source_end, text)
        {
            findings.push(finding(
                &format!("GATE_direction_speech_source_{index}_{line_index}"),
                "referential.speech_source",
                &format!("{field}.text"),
                "spoken text is not verbatim in the shot source lines",
                "spoken text stays inside source_start_line/source_end_line",
                "needs_llm",
            ));
        }
        let kind = line
            .get("kind")
            .and_then(Value::as_str)
            .unwrap_or("dialogue");
        if kind != "dialogue" && kind != "voiceover" {
            findings.push(finding(
                &format!("GATE_direction_speech_kind_{index}_{line_index}"),
                "structural.speech_kind",
                &format!("{field}.kind"),
                "speech kind must be dialogue or voiceover",
                "kind is dialogue or voiceover",
                "needs_llm",
            ));
            continue;
        }
        let speaker = line
            .get("speaker_id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .trim();
        if kind == "dialogue" {
            if let Some(occurrences) = shot
                .get("scene_id")
                .and_then(Value::as_str)
                .and_then(|scene| {
                    pipeline.pointer(&format!(
                        "/scene_artifacts/{scene}/breakdown/dialogue_occurrences"
                    ))
                })
                .and_then(Value::as_array)
            {
                let matching = occurrences
                    .iter()
                    .filter(|occurrence| {
                        occurrence.get("text").and_then(Value::as_str) == Some(text)
                    })
                    .collect::<Vec<_>>();
                if matching.is_empty() {
                    findings.push(finding(
                        &format!("GATE_direction_speech_occurrence_{index}_{line_index}"),
                        "referential.speech_occurrence",
                        &format!("{field}.text"),
                        "dialogue does not match a story dialogue occurrence",
                        "direction reuses story occurrence text and speaker",
                        "needs_llm",
                    ));
                } else if !matching.iter().any(|occurrence| {
                    occurrence.get("speaker_id").and_then(Value::as_str) == Some(speaker)
                }) {
                    findings.push(finding(
                        &format!("GATE_direction_speech_occurrence_speaker_{index}_{line_index}"),
                        "referential.speech_occurrence_speaker",
                        &format!("{field}.speaker_id"),
                        "dialogue speaker differs from the story occurrence",
                        "direction preserves the story occurrence speaker",
                        "needs_llm",
                    ));
                }
            }
        }
        if kind == "voiceover" {
            if !speaker.is_empty() {
                findings.push(finding(
                    &format!("GATE_direction_voiceover_speaker_{index}_{line_index}"),
                    "structural.voiceover_speaker",
                    &format!("{field}.speaker_id"),
                    "voiceover must not name a speaker",
                    "voiceover lines have no speaker_id",
                    "needs_llm",
                ));
            }
        } else if speaker.is_empty() {
            findings.push(finding(
                &format!("GATE_direction_dialogue_speaker_{index}_{line_index}"),
                "structural.dialogue_speaker",
                &format!("{field}.speaker_id"),
                "dialogue is missing speaker_id",
                "dialogue speaker_id hits a registry character",
                "needs_llm",
            ));
        } else if !character_ids.iter().any(|id| id == speaker) {
            findings.push(finding(
                &format!("GATE_direction_dialogue_registry_{index}_{line_index}"),
                "referential.dialogue_speaker",
                &format!("{field}.speaker_id"),
                &format!("dialogue speaker {speaker} is not in the registry"),
                "speaker_id hits a registry character",
                "needs_llm",
            ));
        }
        {
            let visibility = line.get("visibility").and_then(Value::as_str).unwrap_or("");
            if visibility != "on_camera" && visibility != "off_camera" {
                findings.push(finding(
                    &format!("GATE_direction_speech_visibility_{index}_{line_index}"),
                    "structural.speech_visibility",
                    &format!("{field}.visibility"),
                    "speech visibility must be on_camera or off_camera",
                    "visibility is on_camera or off_camera",
                    "needs_llm",
                ));
            }
        }
    }
}

/// Room a shot may be short of its lines before it cannot be played.
const SPEECH_FIT_TOLERANCE_SEC: f64 = 0.25;

/// Seconds the shot's lines take to speak.
pub(crate) fn speech_need(pipeline: &Value, shot: &Value) -> f64 {
    let rate = crate::speech::pipeline_rate(pipeline);
    crate::speech::spoken_lines(shot)
        .iter()
        .filter_map(|line| line.get("text").and_then(Value::as_str))
        .map(|text| crate::speech::line_seconds(text, rate) + crate::speech::LINE_GAP_SEC)
        .sum()
}

fn check_speech_fit(
    pipeline: &Value,
    shot: &Value,
    index: usize,
    path: &str,
    findings: &mut Vec<GateFinding>,
) {
    let rate = crate::speech::pipeline_rate(pipeline);
    let needed = speech_need(pipeline, shot);
    let duration = num(shot, "duration_sec");
    if duration > 0.0 && needed > duration + SPEECH_FIT_TOLERANCE_SEC {
        findings.push(finding(
            &format!("GATE_direction_speech_fit_{index}"),
            "budget.speech_fit",
            &format!("{path}.duration_sec"),
            &format!(
                "dialogue needs {needed:.1}s at {rate} characters a second but the shot lasts {duration:.1}s"
            ),
            "lengthen the shot to hold its lines, or move whole lines to another shot",
            "needs_llm",
        ));
    }
}

/// Wording that puts a second camera setup inside one take.
const INTERNAL_CUTS: &[&str] = &[
    "随后切",
    "镜头切",
    "画面切",
    "切换至",
    "切换到",
    "切至",
    "交替近景",
    "近景交替",
    "正反打交替",
    "镜头交替",
    "交替切换",
];

fn check_shot_atomicity(shot: &Value, index: usize, path: &str, findings: &mut Vec<GateFinding>) {
    for field in ["video_prompt", "start_visual", "end_visual", "composition"] {
        let text = shot.get(field).and_then(Value::as_str).unwrap_or("");
        if let Some(word) = INTERNAL_CUTS.iter().find(|word| text.contains(*word)) {
            findings.push(finding(
                &format!("GATE_direction_internal_cut_{index}_{field}"),
                "continuity.internal_cut",
                &format!("{path}.{field}"),
                &format!("one shot describes a cut inside it ({word})"),
                "describe one continuous camera take; a cut belongs to the next shot",
                "needs_llm",
            ));
        }
    }
}

/// A close-up, push-in or flashback the author wrote must be shot that way by a
/// shot covering that line.
fn check_camera_directives(shots: &[Value], lines: &[&str], findings: &mut Vec<GateFinding>) {
    use crate::script_scan::Directive;
    for (offset, line) in lines.iter().enumerate() {
        let number = offset as i64 + 1;
        let covering = shots
            .iter()
            .filter(|shot| {
                let bound = |key: &str| shot.get(key).and_then(Value::as_i64).unwrap_or(0);
                bound("source_start_line") <= number && number <= bound("source_end_line")
            })
            .collect::<Vec<_>>();
        if covering.is_empty() {
            continue;
        }
        for directive in crate::script_scan::directives(line) {
            let is = |shot: &Value, key: &str, values: &[&str]| {
                values.contains(&shot.get(key).and_then(Value::as_str).unwrap_or(""))
            };
            let close: &[&str] = &["close", "extreme_close", "insert"];
            let (field, expected): (&str, &[&str]) = match directive {
                Directive::CloseUp => ("shot_size", close),
                Directive::Insert => ("shot_size", &["insert", "extreme_close"]),
                Directive::PushIn => ("camera_move", &["push_in"]),
                Directive::PullOut => ("camera_move", &["pull_out"]),
                Directive::Pan => ("camera_move", &["pan"]),
                Directive::Track => ("camera_move", &["track", "handheld"]),
                Directive::HighAngle => ("camera_angle", &["high", "overhead"]),
                Directive::LowAngle => ("camera_angle", &["low"]),
                Directive::Flashback => ("transition_in.kind", &["dissolve", "fade"]),
            };
            let honored = covering.iter().any(|shot| {
                if directive == Directive::Flashback {
                    shot.get("transition_in")
                        .is_some_and(|seam| is(seam, "kind", expected))
                } else {
                    is(shot, field, expected)
                }
            });
            if !honored {
                findings.push(finding(
                    &format!(
                        "GATE_direction_author_camera_{number}_{}",
                        directive.label()
                    ),
                    "author.camera_direction",
                    "shot_list",
                    &format!(
                        "the script asks for {} on line {number} and no shot covering it does that",
                        directive.label()
                    ),
                    &format!(
                        "a shot covering line {number} sets {field} to {}",
                        expected.join(" or ")
                    ),
                    "needs_llm",
                ));
            }
        }
    }
}

/// Performance notes are authored per visible character; a note for someone
/// outside cast_bindings would put an unbound face into the prompt.
fn check_shot_performance(shot: &Value, index: usize, path: &str, findings: &mut Vec<GateFinding>) {
    let Some(rows) = shot.get("performance") else {
        return;
    };
    let Some(rows) = rows.as_array() else {
        findings.push(finding(
            &format!("GATE_direction_performance_{index}"),
            "structural.performance",
            &format!("{path}.performance"),
            "performance must be an array",
            "performance is [{character_id, action, emotion, subtext}]",
            "needs_llm",
        ));
        return;
    };
    let cast = shot
        .get("cast_bindings")
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter_map(|row| row.get("character_id").and_then(Value::as_str))
                .collect::<Vec<_>>()
        })
        .unwrap_or_default();
    for (row_index, row) in rows.iter().enumerate() {
        let character_id = row
            .get("character_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        let action = row
            .get("action")
            .and_then(Value::as_str)
            .unwrap_or("")
            .trim();
        if !cast.contains(&character_id) || action.is_empty() {
            findings.push(finding(
                &format!("GATE_direction_performance_{index}_{row_index}"),
                "referential.performance",
                &format!("{path}.performance[{row_index}]"),
                &format!("performance row for {character_id:?} is not a bound cast member with an action"),
                "each performance row names a cast_bindings character and a visible action",
                "needs_llm",
            ));
        }
    }
}

fn check_shot_props(
    pipeline: &Value,
    shot: &Value,
    index: usize,
    path: &str,
    findings: &mut Vec<GateFinding>,
) {
    let Some(props) = shot.get("prop_ids") else {
        return;
    };
    let Some(ids) = props.as_array() else {
        findings.push(finding(
            &format!("GATE_direction_prop_ids_{index}"),
            "structural.shot_props",
            &format!("{path}.prop_ids"),
            "shot prop_ids must be a list",
            "prop_ids lists the props visible or held in this shot",
            "needs_llm",
        ));
        return;
    };
    let prop_ids = registry_ids(pipeline, "props", &["prop_id", "element_id", "id"]);
    if prop_ids.is_empty() && ids.is_empty() {
        return;
    }
    for (prop_index, prop) in ids.iter().enumerate() {
        let prop_id = prop.as_str().unwrap_or("").trim();
        if prop_id.is_empty() || !prop_ids.iter().any(|id| id == prop_id) {
            findings.push(finding(
                &format!("GATE_direction_prop_{index}_{prop_index}"),
                "referential.shot_prop",
                &format!("{path}.prop_ids[{prop_index}]"),
                &format!("shot prop {prop_id} is not in the registry"),
                "prop_ids hit registry props visible or held in this shot",
                "needs_llm",
            ));
        }
    }
}

fn registry_ids(pipeline: &Value, collection: &str, keys: &[&str]) -> Vec<String> {
    let rows = pipeline
        .pointer(&format!("/entity_registry/{collection}"))
        .and_then(Value::as_array)
        .or_else(|| pipeline.get(collection).and_then(Value::as_array));
    let Some(rows) = rows else {
        return Vec::new();
    };
    rows.iter()
        .filter_map(|row| {
            keys.iter().find_map(|key| {
                row.get(*key)
                    .and_then(Value::as_str)
                    .map(str::trim)
                    .filter(|id| !id.is_empty())
                    .map(str::to_string)
            })
        })
        .collect()
}

pub(crate) fn excerpt_matches(lines: &[&str], start: i64, end: i64, excerpt: &str) -> bool {
    if start < 1 || end < start {
        return false;
    }
    let start = (start as usize).saturating_sub(1);
    let end = end as usize;
    if end > lines.len() {
        return false;
    }
    // A quote across lines rarely reproduces the line breaks.
    let solid = |text: &str| text.split_whitespace().collect::<String>();
    solid(&lines[start..end].join("\n")).contains(&solid(excerpt))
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
        verify: format!("gate_direction --rule {rule}"),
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

    #[test]
    fn intent_gate_checks_story_beat_pacing_before_structure_is_locked() {
        let mut pipeline = json!({
            "target_duration_sec": 10,
            "shot_list": [
                {
                    "shot_id":"SH001", "scene_id":"S001", "shot_size":"close",
                    "duration_sec":4, "spatial_intent":{}, "spatial":{},
                    "source_start_line":1, "source_end_line":1, "excerpt":"opening",
                    "cast_bindings":[], "prop_ids":[], "dialogue_lines":[],
                    "transition_in":{"kind":"hard_cut","continuity":"narrative"},
                    "control_mode":"reference", "source_beat_ids":["B001"]
                },
                {
                    "shot_id":"SH002", "scene_id":"S001", "shot_size":"close",
                    "duration_sec":6, "spatial_intent":{}, "spatial":{},
                    "source_start_line":2, "source_end_line":2, "excerpt":"danger",
                    "cast_bindings":[], "prop_ids":[], "dialogue_lines":[],
                    "transition_in":{"kind":"hard_cut","continuity":"narrative"},
                    "control_mode":"reference", "source_beat_ids":["B002"]
                }
            ],
            "scene_artifacts": {"S001": {
                "breakdown": {},
                "analysis": {"beats":[
                    {"beat_id":"B001","beat_type":"setup"},
                    {"beat_id":"B002","beat_type":"hook"}
                ]}
            }}
        });
        let rejected = run_direction_intent_gate(&pipeline, "opening\ndanger");
        assert!(rejected
            .findings
            .iter()
            .any(|finding| finding.rule == "budget.episode_pacing"));

        pipeline["scene_artifacts"]["S001"]["analysis"]["beats"][0]["beat_type"] = json!("hook");
        let accepted = run_direction_intent_gate(&pipeline, "opening\ndanger");
        assert!(!accepted
            .findings
            .iter()
            .any(|finding| finding.rule == "budget.episode_pacing"));
    }

    #[test]
    fn spatial_compiles_end_camera_and_reports_field_bound_errors() {
        let mut pipeline = json!({
            "scene_spaces": [{
                "space_id": "sp_room", "location_id": "loc_room", "units": "m", "up_axis": "z",
                "anchors": [
                    {"anchor_id":"cam_a","kind":"camera_station","position":{"x":0.0,"y":-5.0,"z":1.5}},
                    {"anchor_id":"cam_b","kind":"camera_station","position":{"x":1.0,"y":-5.0,"z":1.5}},
                    {"anchor_id":"target","kind":"camera_target","position":{"x":0.0,"y":0.0,"z":1.2}},
                    {"anchor_id":"mark_lin","kind":"character_mark","character_id":"char_lin","position":{"x":0.0,"y":0.0,"z":0.0}}
                ]
            }],
            "shot_list": [{
                "shot_id":"S001_SH01", "shot_size":"wide",
                "cast_bindings":[{"character_id":"char_lin","look_id":"look_lin"}],
                "spatial_intent":{"space_id":"sp_room","camera_station_id":"cam_a","camera_end_station_id":"cam_b","camera_target_id":"target","entry_marks":[{"character_id":"char_lin","anchor_id":"mark_lin"}]}
            }]
        });
        let result = compile_spatial(&mut pipeline).expect("compile result");
        assert_eq!(result["compiled"], 1);
        assert_eq!(
            pipeline["shot_list"][0]["spatial"]["camera"]["end"]["position"]["x"],
            1.0
        );
        assert_eq!(
            pipeline["shot_list"][0]["spatial"]["exit"][0]["character_id"],
            "char_lin"
        );

        pipeline["shot_list"][0]["spatial_intent"]["camera_station_id"] = json!("missing");
        let result = compile_spatial(&mut pipeline).expect("compile errors are data");
        assert_eq!(result["errors"][0]["field_path"], "spatial_intent");
        assert!(pipeline["shot_list"][0]["spatial_compile_error"]
            .as_str()
            .unwrap()
            .contains("missing"));
    }

    #[test]
    fn props_carry_only_into_shots_that_mention_them() {
        let mark = |props: Value| {
            let mut mark = json!({"character_id":"chr_a","anchor_id":"mark"});
            for (key, value) in props.as_object().into_iter().flatten() {
                mark[key] = value.clone();
            }
            mark
        };
        let shot = |entry: Value, exit: Value| {
            json!({
                "shot_id": "S001_SH01", "scene_id": "S001", "shot_size": "medium",
                "spatial_intent": {
                    "space_id":"sp_room","camera_station_id":"cam","camera_target_id":"target",
                    "entry_marks":[mark(entry)], "exit_marks":[mark(exit)]
                }
            })
        };
        let mut pipeline = json!({
            "scene_spaces": [{
                "space_id": "sp_room", "units": "m", "up_axis": "z",
                "anchors": [
                    {"anchor_id":"cam","kind":"camera_station","position":{"x":0.0,"y":-6.0,"z":1.5}},
                    {"anchor_id":"target","kind":"camera_target","position":{"x":0.0,"y":0.0,"z":1.3}},
                    {"anchor_id":"mark","kind":"character_mark","position":{"x":0.0,"y":0.0,"z":0.0}}
                ]
            }],
            "scene_artifacts": {"S001": {"breakdown": {"cast_state": [
                {"character_id":"chr_a","look_id":"clk_a","hand_props":["prp_hat"]}
            ]}}},
            "entity_registry": {"props": [
                {"prop_id":"prp_hat","name":"旧毡帽"},
                {"prop_id":"prp_cup","name":"搪瓷杯"},
                {"prop_id":"prp_glasses","name":"老花镜"}
            ]},
            "shot_list": [
                shot(Value::Null, Value::Null),
                shot(json!({"hand_props": ["prp_cup:left"]}), json!({"hand_props": []})),
                shot(json!({"worn_props": ["prp_glasses"], "hand_props": ["prp_glasses"]}), Value::Null),
                shot(json!({"worn_props": ["prp_glasses"]}), json!({"hand_props": ["prp_glasses"]}))
            ]
        });
        compile_spatial(&mut pipeline).expect("compile result");
        let at = |index: usize, end: &str, key: &str| {
            pipeline["shot_list"][index]["spatial"][end][0][key].clone()
        };
        // The scene's opening state stays out of a shot whose text does not mention it.
        assert_eq!(at(0, "entry", "hand_props"), json!([]));
        assert!(pipeline["shot_list"][0].get("prop_ids").is_none());
        assert_eq!(at(1, "entry", "hand_props"), json!(["prp_cup:left"]));
        assert_eq!(at(1, "exit", "hand_props"), json!([]));
        assert_eq!(pipeline["shot_list"][1]["prop_ids"], json!(["prp_cup"]));
        assert_eq!(at(2, "exit", "worn_props"), json!(["prp_glasses"]));
        assert_eq!(at(2, "exit", "hand_props"), json!([]));
        assert_eq!(at(3, "exit", "hand_props"), json!(["prp_glasses"]));
        assert!(at(3, "exit", "worn_props").is_null());

        // Nothing written: the hat shows only where the text names it, by its noun.
        let mut said = shot(Value::Null, Value::Null);
        said["excerpt"] = json!("他按了按毡帽。杯子还在窗台上。");
        let mut quiet = shot(Value::Null, Value::Null);
        quiet["excerpt"] = json!("他看向窗外。");
        let mut again = shot(Value::Null, Value::Null);
        again["video_prompt"] = json!("毡帽压得很低");
        pipeline["shot_list"] = json!([said, quiet, again]);
        compile_spatial(&mut pipeline).expect("compile result");
        let held = |index: usize| {
            pipeline["shot_list"][index]["spatial"]["entry"][0]["hand_props"].clone()
        };
        assert_eq!(held(0), json!(["prp_hat"]));
        assert_eq!(held(1), json!([]));
        assert_eq!(held(2), json!(["prp_hat"]));
    }

    #[test]
    fn pan_aims_at_the_authored_end_or_follows_the_walker() {
        let space = json!([{
            "space_id": "sp_room", "units": "m", "up_axis": "z",
            "anchors": [
                {"anchor_id":"cam","kind":"camera_station","position":{"x":0.0,"y":-6.0,"z":1.5}},
                {"anchor_id":"left","kind":"camera_target","position":{"x":-1.0,"y":0.0,"z":1.3}},
                {"anchor_id":"right","kind":"camera_target","position":{"x":1.0,"y":0.0,"z":1.3}},
                {"anchor_id":"mark_a","kind":"character_mark","position":{"x":-1.0,"y":0.0,"z":0.0}},
                {"anchor_id":"mark_b","kind":"character_mark","position":{"x":1.0,"y":0.5,"z":0.0}}
            ]
        }]);
        let compile = |camera_move: &str, end_target: &str, exit: &str| {
            let mut pipeline = json!({
                "scene_spaces": space.clone(),
                "shot_list": [{
                    "shot_id": "S001_SH01", "shot_size": "medium", "camera_move": camera_move,
                    "spatial_intent": {
                        "space_id":"sp_room","camera_station_id":"cam","camera_target_id":"left",
                        "camera_end_target_id": end_target,
                        "entry_marks":[{"character_id":"chr_a","anchor_id":"mark_a"}],
                        "exit_marks":[{"character_id":"chr_a","anchor_id":exit}]
                    }
                }]
            });
            compile_spatial(&mut pipeline).expect("compile result");
            pipeline["shot_list"][0].clone()
        };
        let follow = compile("pan", "", "mark_b");
        let camera = &follow["spatial"]["camera"];
        assert_eq!(camera["follows_character_id"], "chr_a");
        assert_eq!(camera["end"]["target"]["x"], 1.0);
        assert_eq!(camera["end"]["target"]["y"], 0.5);
        assert_eq!(camera["start"]["target"]["x"], -1.0);

        let authored = compile("pan", "right", "mark_a");
        assert_eq!(authored["spatial"]["camera"]["end"]["target"]["x"], 1.0);
        assert_eq!(authored["spatial"]["camera"]["follows_character_id"], "");

        let implied = compile("", "right", "mark_a");
        assert_eq!(implied["spatial"]["camera"]["movement"], "pan");

        let still = compile("static", "right", "mark_a");
        assert!(still["spatial_compile_error"]
            .as_str()
            .is_some_and(|error| error.contains("camera_end_target_id")));
    }

    #[test]
    fn camera_move_must_match_the_selected_stations() {
        let space = json!([{
            "space_id": "sp_room", "units": "m", "up_axis": "z",
            "anchors": [
                {"anchor_id":"cam_far","kind":"camera_station","position":{"x":0.0,"y":-6.0,"z":1.5}},
                {"anchor_id":"cam_near","kind":"camera_station","position":{"x":0.0,"y":-2.5,"z":1.5}},
                {"anchor_id":"target","kind":"camera_target","position":{"x":0.0,"y":0.0,"z":1.5}}
            ]
        }]);
        let compile = |camera_move: &str, start: &str, end: &str| {
            let mut pipeline = json!({
                "scene_spaces": space.clone(),
                "shot_list": [{
                    "shot_id": "S001_SH01", "shot_size": "empty", "camera_move": camera_move,
                    "spatial_intent": {"space_id":"sp_room","camera_station_id":start,"camera_end_station_id":end,"camera_target_id":"target"}
                }]
            });
            compile_spatial(&mut pipeline).expect("compile result");
            pipeline["shot_list"][0].clone()
        };
        let shot = compile("push_in", "cam_far", "cam_near");
        assert_eq!(shot["spatial"]["camera"]["movement"], "push_in");
        assert_eq!(
            compile("pull_out", "cam_near", "cam_far")["spatial"]["camera"]["movement"],
            "pull_out"
        );
        assert_eq!(
            compile("", "cam_far", "cam_near")["spatial"]["camera"]["movement"],
            "dolly"
        );
        for (camera_move, start, end, needle) in [
            ("push_in", "cam_near", "cam_far", "closer"),
            ("pull_out", "cam_far", "cam_near", "farther"),
            ("track", "cam_far", "cam_far", "camera_end_station_id"),
            ("static", "cam_far", "cam_near", "one station"),
        ] {
            let shot = compile(camera_move, start, end);
            assert!(
                shot["spatial"].is_null(),
                "{camera_move} should not compile"
            );
            assert!(shot["spatial_compile_error"]
                .as_str()
                .unwrap()
                .contains(needle));
        }
    }

    #[test]
    fn performance_rows_must_name_bound_cast() {
        let mut findings = Vec::new();
        let shot = json!({
            "cast_bindings": [{"character_id": "char_lin", "look_id": "look_lin"}],
            "performance": [
                {"character_id": "char_lin", "action": "攥紧钥匙", "emotion": "紧张", "subtext": "不想让他看见"},
                {"character_id": "char_ghost", "action": "走近"},
                {"character_id": "char_lin", "action": " "}
            ]
        });
        check_shot_performance(&shot, 0, "shot_list[0]", &mut findings);
        let paths: Vec<_> = findings.iter().map(|f| f.field_path.as_str()).collect();
        assert_eq!(
            paths,
            ["shot_list[0].performance[1]", "shot_list[0].performance[2]"]
        );
    }

    #[test]
    fn lines_must_fit_their_shot_at_the_series_rate() {
        let shot = json!({"duration_sec": 2, "dialogue_lines": [{"text": "一二三四五六七八九"}]});
        let fit = |pipeline: Value| {
            let mut findings = Vec::new();
            check_speech_fit(&pipeline, &shot, 0, "shot_list[0]", &mut findings);
            findings
        };
        assert!(fit(json!({})).is_empty());
        let slow = fit(json!({"speech_chars_per_sec": 3}));
        assert_eq!(slow[0].rule, "budget.speech_fit");
        assert!(slow[0].blocking && slow[0].problem.contains("3.2s"));
    }

    #[test]
    fn author_camera_directions_must_be_shot() {
        let lines = ["【特写】回执单。", "镜头推近她。", "（闪回）雨夜。"];
        let shot = |line: i64, size: &str, movement: &str, seam: &str| {
            json!({"source_start_line": line, "source_end_line": line, "shot_size": size,
                "camera_move": movement, "transition_in": {"kind": seam}})
        };
        let mut findings = Vec::new();
        check_camera_directives(
            &[
                shot(1, "wide", "static", "hard_cut"),
                shot(2, "medium", "static", "hard_cut"),
                shot(3, "medium", "static", "hard_cut"),
            ],
            &lines,
            &mut findings,
        );
        assert_eq!(findings.len(), 3);
        findings.clear();
        check_camera_directives(
            &[
                shot(1, "close", "static", "hard_cut"),
                shot(2, "medium", "push_in", "hard_cut"),
                shot(3, "medium", "static", "dissolve"),
            ],
            &lines,
            &mut findings,
        );
        assert!(findings.is_empty(), "{findings:?}");
    }

    #[test]
    fn a_cut_inside_one_take_is_blocked_but_cutting_food_is_not() {
        let mut findings = Vec::new();
        let shot = json!({"video_prompt": "他切到手指后抬头", "end_visual": "随后切至她的脸"});
        check_shot_atomicity(&shot, 0, "shot_list[0]", &mut findings);
        assert_eq!(findings.len(), 1);
        assert_eq!(findings[0].field_path, "shot_list[0].end_visual");
    }

    #[test]
    fn direction_accepts_legacy_dialogue_and_checks_speech_and_props() {
        let pipeline = json!({
            "entity_registry": {
                "characters": [{"character_id": "char_lin", "looks": [{"look_id": "look_lin"}]}],
                "props": [{"prop_id": "prp_key"}]
            },
            "shot_list": [{
                "shot_id": "S001_SH01",
                "scene_id": "S001",
                "shot_size": "wide",
                "shot_function": "dialogue",
                "duration_sec": 3,
                "spatial_intent": {},
                "spatial": {},
                "source_start_line": 1,
                "source_end_line": 1,
                "excerpt": "钥匙在这里。",
                "cast_bindings": [{"character_id": "char_lin", "look_id": "look_lin"}],
                "transition_in": {"kind": "hard_cut", "continuity": "narrative"},
                "control_mode": "reference",
                "source_beat_ids": ["b1"],
                "start_visual": "林手持钥匙",
                "end_visual": "林看向门口",
                "video_prompt": "林举起钥匙后看向门口",
                "audio_prompt": "钥匙碰撞声",
                "dialogue_lines": [{
                    "speaker_id": "char_lin",
                    "text": "钥匙在这里。",
                    "visibility": "on_camera"
                }],
                "prop_ids": ["prp_key"]
            }],
            "scene_beats": [{"beat_id": "b1"}],
            "scene_artifacts": {"S001": {
                "breakdown": {"cast_present":["char_lin"],"dialogue_occurrences":[{"occurrence_id":"d1","speaker_id":"char_lin","text":"钥匙在这里。","source_start_line":1,"source_end_line":1}]},
                "analysis": {"beats":[{"beat_id":"b1","beat_type":"hook"}]}
            }}
        });
        let accepted = run_direction_gate(&pipeline, "钥匙在这里。");
        assert!(!accepted.blocking, "{:?}", accepted.findings);

        let mut rewritten = pipeline.clone();
        rewritten["shot_list"][0]["dialogue_lines"][0]["text"] = json!("改写的台词");
        let rejected_text = run_direction_gate(&rewritten, "钥匙在这里。");
        assert!(rejected_text
            .findings
            .iter()
            .any(|item| item.rule == "referential.speech_source"));

        let mut unknown_look = pipeline.clone();
        unknown_look["shot_list"][0]["cast_bindings"][0]["look_id"] = json!("look_missing");
        let rejected_look = run_direction_gate(&unknown_look, "钥匙在这里。");
        assert!(rejected_look
            .findings
            .iter()
            .any(|item| item.rule == "referential.shot_look"));

        let mut voiceover = pipeline.clone();
        voiceover["shot_list"][0]["dialogue_lines"] = json!([{
            "kind": "voiceover",
            "speaker_id": "char_lin",
            "text": "钥匙在这里。",
            "visibility": "off_camera"
        }]);
        let rejected = run_direction_gate(&voiceover, "钥匙在这里。");
        assert!(rejected
            .findings
            .iter()
            .any(|item| item.rule == "structural.voiceover_speaker"));

        let mut unknown_prop = pipeline.clone();
        unknown_prop["shot_list"][0]["prop_ids"] = json!(["prp_missing"]);
        let missing = run_direction_gate(&unknown_prop, "钥匙在这里。");
        assert!(missing
            .findings
            .iter()
            .any(|item| item.rule == "referential.shot_prop"));
    }

    #[test]
    fn a_camera_move_across_two_characters_is_refused_without_authored_axis_refs() {
        let space = json!({"anchors": [
            {"anchor_id": "mark_bed", "kind": "character_mark", "position": {"x": -1.0, "y": 0.0, "z": 0.0}},
            {"anchor_id": "mark_door", "kind": "character_mark", "position": {"x": 1.0, "y": 0.0, "z": 0.0}}
        ]});
        let marks = json!([{"character_id": "chr_b", "anchor_id": "mark_door"}, {"character_id": "chr_a", "anchor_id": "mark_bed"}]);
        let side = |intent: &Value, y: f64| {
            axis_from_intent(intent, &space, &json!({"x": 0.0, "y": y, "z": 1.5}))["side"].clone()
        };
        let unnamed = json!({"entry_marks": marks});
        assert_ne!(side(&unnamed, -3.0), side(&unnamed, 3.0));
        let named = json!({"entry_marks": marks, "axis_from_ref": "character:chr_a", "axis_to_ref": "character:chr_b"});
        assert_eq!(side(&named, -3.0), side(&unnamed, -3.0));
        assert_ne!(side(&named, -3.0), side(&named, 3.0));
    }

    #[test]
    fn intent_gate_blocks_locked_budget_and_dialogue_coverage() {
        let pipeline = json!({
            "target_duration_sec": 60.0,
            "shot_list": [{
                "shot_id": "S001_SH01", "scene_id": "S001", "shot_size": "wide",
                "shot_function": "setup", "duration_sec": 4, "spatial_intent": {}, "spatial": {},
                "source_start_line": 1, "source_end_line": 1, "excerpt": "林走进房间。",
                "cast_bindings": [], "prop_ids": [], "dialogue_lines": [],
                "transition_in": {"kind": "hard_cut", "continuity": "narrative"},
                "control_mode": "reference", "source_beat_ids": ["b1"]
            }],
            "scene_beats": [{"beat_id": "b1"}],
            "scene_artifacts": {"S001": {
                "breakdown": {"dialogue_occurrences":[{"occurrence_id":"d1","speaker_id":"char_lin","text":"钥匙在这里。"}]},
                "analysis": {"beats":[{"beat_id":"b1","beat_type":"setup"}]}
            }}
        });
        let result = run_direction_intent_gate(&pipeline, "林走进房间。\n钥匙在这里。");
        assert!(result.blocking);
        for rule in [
            "budget.episode_duration",
            "budget.episode_pacing",
            "coverage.dialogue_occurrence",
        ] {
            assert!(
                result.findings.iter().any(|item| item.rule == rule),
                "intent gate missing {rule}: {:?}",
                result.findings
            );
        }
    }

    #[test]
    fn a_seam_finding_names_what_changed_and_how_to_fix_it() {
        let mark = |anchor: &str, x: f64, side: &str| {
            serde_json::json!({
                "character_id": "chr_a", "anchor_id": anchor, "position": {"x": x},
                "screen_side": side, "posture": "stand"
            })
        };
        let shots = vec![
            serde_json::json!({"shot_id": "SH001", "spatial": {"space_id": "sp", "exit": [mark("door", 0.0, "left")]}}),
            serde_json::json!({"shot_id": "SH002", "spatial": {"space_id": "sp", "entry": [mark("bed", 2.0, "right")]}}),
        ];
        let mut findings = Vec::new();
        check_shot_seams(&shots, &mut findings);
        assert_eq!(
            findings[0].problem,
            "chr_a changes across the cut from SH001: position door -> bed, screen_side left -> right"
        );
        assert_eq!(
            findings[0].field_path,
            "shot_list[1].transition_in.motivation"
        );
        assert!(findings[0].expected.contains("entry_marks"));
    }

    #[test]
    fn camera_findings_say_which_stations_would_work() {
        let space = serde_json::json!({"anchors": [
            {"anchor_id": "near", "kind": "camera_station", "position": {"x": 3.0, "y": 0.0, "z": 1.5}},
            {"anchor_id": "far", "kind": "camera_station", "position": {"x": 0.0, "y": -8.0, "z": 1.5}}
        ]});
        let target = serde_json::json!({"x": 0.0, "y": 0.0, "z": 1.5});
        let pull = move_options(&space, "pull_out", &target, &target);
        assert!(pull.contains("near -> far (3.0m -> 8.0m)") && !pull.contains("far -> near"));
        // Aiming the end frame beside the far station leaves no way to pull out.
        let beside = serde_json::json!({"x": 0.0, "y": -7.0, "z": 1.5});
        assert!(move_options(&space, "pull_out", &target, &beside).starts_with("No pair"));

        let marks = [
            serde_json::json!({"character_id": "a", "position": {"x": -1.2, "y": 0.0, "z": 0.0}}),
            serde_json::json!({"character_id": "b", "position": {"x": 1.2, "y": 0.0, "z": 0.0}}),
        ];
        let shot = serde_json::json!({"shot_size": "wide"});
        let pose = serde_json::json!({
            "position": {"x": 0.0, "y": -2.0, "z": 1.5}, "target": target,
            "lens_mm": 35.0, "sensor_width_mm": 36, "frame_aspect": 0.5625
        });
        let error = validate_framing(&shot, &pose, &marks, "start").expect_err("too close");
        assert!(error.ends_with("out of frame: a, b"), "{error}");
        let options = framing_options(&space, &shot, &pose, &marks);
        assert!(options.contains("use station near or far"), "{options}");
        assert!(options.contains("set lens_mm to 28"), "{options}");
    }

    #[test]
    fn an_excerpt_may_drop_the_line_breaks_but_not_the_words() {
        let lines = ["她推开门。", "  雨还在下。"];
        assert!(excerpt_matches(&lines, 1, 2, "她推开门。雨还在下。"));
        assert!(!excerpt_matches(&lines, 1, 2, "她推开门。雨停了。"));
        assert!(!excerpt_matches(&lines, 1, 1, "雨还在下。"));
    }
}
