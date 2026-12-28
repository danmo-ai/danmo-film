//! Repairs the server can do by arithmetic and geometry, applied to shot intent
//! before its gate so model calls are only spent on authoring mistakes.

use std::f64::consts::{PI, TAU};

use serde_json::{json, Value};

use crate::gate_stages::{
    anchors_of_kind, compile_shot, crosses_the_line, excerpt_matches, speech_need, turn_shots,
};
use crate::mark_pose::head_point;

const MAX_SHOT_SEC: f64 = 20.0;
const MIN_SHOT_SEC: f64 = 1.0;
const FIRST_TURN_SEC: f64 = 3.0;
const TURN_GAP_SEC: f64 = 30.0;

/// Returns the prop ids it removed because no entity registers them.
pub fn settle(pipeline: &mut Value, script: &str) -> Vec<String> {
    fill_defaults(pipeline);
    crate::staging::derive_for_intent(pipeline);
    let dropped = drop_unknown_props(pipeline);
    lock_spaces(pipeline);
    bind_cast(pipeline);
    place_voices(pipeline);
    dress_cast(pipeline);
    quote_excerpts(pipeline, script);
    cover_actions(pipeline, script);
    fit_durations(pipeline);
    solve_cameras(pipeline);
    dropped
}

/// The intent call cannot register an entity, so repair turns cannot fix an
/// unregistered prop. The shot's text still names the thing; only the id goes.
fn drop_unknown_props(pipeline: &mut Value) -> Vec<String> {
    let known = pipeline
        .pointer("/entity_registry/props")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .flat_map(|row| ["prop_id", "element_id", "id"].map(|key| text(row, key).to_string()))
        .filter(|id| !id.is_empty())
        .collect::<std::collections::BTreeSet<_>>();
    let mut dropped = std::collections::BTreeSet::new();
    let mut keep = |list: Option<&mut Value>| {
        let Some(rows) = list.and_then(Value::as_array_mut) else {
            return;
        };
        rows.retain(|row| {
            let Some(entry) = row.as_str() else {
                return true;
            };
            let id = entry.split(':').next().unwrap_or(entry).trim();
            let registered = known.contains(id);
            if !registered {
                dropped.insert(id.to_string());
            }
            registered
        });
    };
    for shot in shots_mut(pipeline) {
        keep(shot.get_mut("prop_ids"));
        for marks in ["entry_marks", "exit_marks"] {
            let rows = shot
                .pointer_mut(&format!("/spatial_intent/{marks}"))
                .and_then(Value::as_array_mut);
            for mark in rows.into_iter().flatten() {
                // Held things are told by the shot's text, never by a mark.
                if let Some(mark) = mark.as_object_mut() {
                    mark.remove("hand_props");
                }
                keep(mark.get_mut("worn_props"));
            }
        }
    }
    dropped.into_iter().collect()
}

fn shots_mut(pipeline: &mut Value) -> Vec<&mut Value> {
    pipeline
        .get_mut("shot_list")
        .and_then(Value::as_array_mut)
        .map(|rows| rows.iter_mut().collect())
        .unwrap_or_default()
}

fn text<'a>(value: &'a Value, key: &str) -> &'a str {
    value.get(key).and_then(Value::as_str).unwrap_or("")
}

fn seconds(shot: &Value) -> f64 {
    shot.get("duration_sec")
        .and_then(Value::as_f64)
        .unwrap_or(0.0)
}

/// A shot that names a set nobody built is shot on its scene's set.
fn lock_spaces(pipeline: &mut Value) {
    let spaces = pipeline
        .get("scene_spaces")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .map(|space| text(space, "space_id").to_string())
        .collect::<Vec<_>>();
    let scenes = pipeline.get("scene_artifacts").cloned().unwrap_or_default();
    for shot in shots_mut(pipeline) {
        let scene_id = text(shot, "scene_id").to_string();
        let Some(intent) = shot.get_mut("spatial_intent").filter(|row| row.is_object()) else {
            continue;
        };
        if spaces.iter().any(|id| id == text(intent, "space_id")) {
            continue;
        }
        let of_scene = scenes
            .pointer(&format!("/{scene_id}/breakdown/space_id"))
            .and_then(Value::as_str);
        if let Some(id) = of_scene.filter(|id| spaces.iter().any(|item| item == id)) {
            intent["space_id"] = json!(id);
        }
    }
}

/// Fields with one usual value, or that follow from others, are left out by the
/// intent call.
fn fill_defaults(pipeline: &mut Value) {
    let beat_types = pipeline
        .get("scene_artifacts")
        .and_then(Value::as_object)
        .into_iter()
        .flatten()
        .filter_map(|(_, scene)| scene.pointer("/analysis/beats")?.as_array())
        .flatten()
        .map(|beat| {
            (
                text(beat, "beat_id").to_string(),
                text(beat, "beat_type").to_string(),
            )
        })
        .collect::<std::collections::BTreeMap<_, _>>();
    for shot in shots_mut(pipeline) {
        if !shot.is_object() {
            continue;
        }
        for key in ["prop_ids", "dialogue_lines"] {
            if !shot[key].is_array() {
                shot[key] = json!([]);
            }
        }
        if text(shot, "control_mode").is_empty() {
            shot["control_mode"] = json!("reference");
        }
        if !shot["transition_in"].is_object() {
            shot["transition_in"] = json!({});
        }
        for (key, value) in [("kind", "hard_cut"), ("continuity", "narrative")] {
            if text(&shot["transition_in"], key).is_empty() {
                shot["transition_in"][key] = json!(value);
            }
        }
        if text(shot, "shot_function").is_empty() {
            let beat = shot["source_beat_ids"]
                .get(0)
                .and_then(Value::as_str)
                .and_then(|id| beat_types.get(id))
                .map(String::as_str);
            let spoken = shot["dialogue_lines"]
                .as_array()
                .is_some_and(|lines| !lines.is_empty());
            let function = match (text(shot, "shot_size"), beat) {
                ("insert", _) => "insert",
                ("empty" | "extreme_wide", _) => "establishing",
                _ if spoken => "dialogue",
                (_, Some("action")) => "action",
                (_, Some("reaction")) => "emotion",
                _ => "narrative",
            };
            shot["shot_function"] = json!(function);
        }
    }
}

/// Everyone a shot places or moves is in its cast.
fn bind_cast(pipeline: &mut Value) {
    for shot in shots_mut(pipeline) {
        if !shot.is_object() {
            continue;
        }
        let intent = &shot["spatial_intent"];
        let placed = ["entry_marks", "exit_marks"]
            .iter()
            .filter_map(|key| intent[*key].as_array())
            .flatten()
            .map(|mark| text(mark, "character_id"));
        let moving = ["enters", "exits"]
            .iter()
            .filter_map(|key| intent[*key].as_array())
            .flatten()
            .filter_map(Value::as_str);
        let present = placed
            .chain(moving)
            .filter(|id| !id.is_empty())
            .map(str::to_string)
            .collect::<Vec<_>>();
        let mut bindings = shot["cast_bindings"]
            .as_array()
            .cloned()
            .unwrap_or_default();
        for id in present {
            if !bindings.iter().any(|row| text(row, "character_id") == id) {
                bindings.push(json!({"character_id": id}));
            }
        }
        shot["cast_bindings"] = Value::Array(bindings);
    }
}

/// A speaker the shot does not place, such as one on the phone or out of frame
/// during a reaction, is heard from off camera.
fn place_voices(pipeline: &mut Value) {
    for shot in shots_mut(pipeline) {
        let bound = shot["cast_bindings"]
            .as_array()
            .into_iter()
            .flatten()
            .map(|row| text(row, "character_id").to_string())
            .collect::<Vec<_>>();
        let lines = shot.get_mut("dialogue_lines").and_then(Value::as_array_mut);
        for line in lines.into_iter().flatten() {
            let speaker = text(line, "speaker_id");
            if !speaker.is_empty() && !bound.iter().any(|id| id == speaker) {
                line["visibility"] = json!("off_camera");
            }
        }
    }
}

/// A binding without a look wears the one the scene's `cast_state` gives.
fn dress_cast(pipeline: &mut Value) {
    let scenes = pipeline.get("scene_artifacts").cloned().unwrap_or_default();
    for shot in shots_mut(pipeline) {
        let state = scenes
            .pointer(&format!("/{}/breakdown/cast_state", text(shot, "scene_id")))
            .and_then(Value::as_array);
        let bindings = shot.get_mut("cast_bindings").and_then(Value::as_array_mut);
        for binding in bindings.into_iter().flatten() {
            if !text(binding, "look_id").is_empty() {
                continue;
            }
            let look = state
                .into_iter()
                .flatten()
                .find(|row| text(row, "character_id") == text(binding, "character_id"))
                .map(|row| text(row, "look_id"))
                .filter(|look| !look.is_empty());
            if let Some(look) = look {
                binding["look_id"] = json!(look);
            }
        }
    }
}

/// `excerpt` is only a trace, so a paraphrase is replaced by its source lines.
fn quote_excerpts(pipeline: &mut Value, script: &str) {
    let lines = script.split('\n').collect::<Vec<_>>();
    for shot in shots_mut(pipeline) {
        let line = |key: &str| shot.get(key).and_then(Value::as_i64).unwrap_or(0);
        let (start, end) = (line("source_start_line"), line("source_end_line"));
        let excerpt = text(shot, "excerpt");
        if !excerpt.trim().is_empty() && excerpt_matches(&lines, start, end, excerpt) {
            continue;
        }
        if start >= 1 && end >= start && end as usize <= lines.len() {
            let source = lines[start as usize - 1..end as usize].join("\n");
            if !source.trim().is_empty() {
                shot["excerpt"] = json!(source.trim());
            }
        }
    }
}

/// A written action no shot spans would never reach the screen, so the shot just
/// before it (or else just after) takes it into its source range.
fn cover_actions(pipeline: &mut Value, script: &str) {
    let lines = script.split('\n').collect::<Vec<_>>();
    let scenes = pipeline.get("scene_artifacts").cloned().unwrap_or_default();
    let mut shots = shots_mut(pipeline);
    for (scene_id, scene) in scenes.as_object().into_iter().flatten() {
        let actions = scene
            .pointer("/breakdown/action_occurrences")
            .and_then(Value::as_array)
            .into_iter()
            .flatten();
        for action in actions {
            let line = |key: &str| action.get(key).and_then(Value::as_i64).unwrap_or(0);
            let (from, to) = (line("source_start_line"), line("source_end_line"));
            if from < 1 || to < from || to as usize > lines.len() {
                continue;
            }
            let span = |shot: &Value| {
                let bound = |key: &str| shot.get(key).and_then(Value::as_i64).unwrap_or(0);
                (bound("source_start_line"), bound("source_end_line"))
            };
            let of_scene = shots
                .iter()
                .enumerate()
                .filter(|(_, shot)| text(shot, "scene_id") == scene_id)
                .map(|(index, shot)| (index, span(shot)))
                .filter(|(_, (start, end))| *start >= 1 && end >= start)
                .collect::<Vec<_>>();
            if of_scene
                .iter()
                .any(|(_, (start, end))| *start <= to && from <= *end)
            {
                continue;
            }
            let before = of_scene
                .iter()
                .filter(|(_, (_, end))| *end < from)
                .max_by_key(|(index, (_, end))| (*end, *index));
            let after = of_scene
                .iter()
                .filter(|(_, (start, _))| *start > to)
                .min_by_key(|(index, (start, _))| (*start, *index));
            let Some((index, (start, end))) = before.or(after).copied() else {
                continue;
            };
            let (start, end) = (start.min(from), end.max(to));
            let shot = &mut *shots[index];
            shot["source_start_line"] = json!(start);
            shot["source_end_line"] = json!(end);
            shot["excerpt"] = json!(lines[start as usize - 1..end as usize].join("\n").trim());
        }
    }
}

fn tenth(value: f64) -> f64 {
    (value * 10.0).round() / 10.0
}

/// Seconds that can be cut from `range` without going under what it must speak.
fn slack(durations: &[f64], floors: &[f64], range: std::ops::Range<usize>) -> f64 {
    range.map(|i| (durations[i] - floors[i]).max(0.0)).sum()
}

fn shrink(durations: &mut [f64], floors: &[f64], range: std::ops::Range<usize>, cut: f64) {
    let available = slack(durations, floors, range.clone());
    if available <= 0.0 || cut <= 0.0 {
        return;
    }
    let share = (cut / available).min(1.0);
    for i in range {
        durations[i] -= (durations[i] - floors[i]).max(0.0) * share;
    }
}

/// Runs of shots from one hook/turn shot to the next, with the longest each may
/// be: the run before the first one, then every gap and the tail.
fn pacing_runs(turns: &[usize], count: usize) -> Vec<(std::ops::Range<usize>, f64)> {
    let Some(first) = turns.first() else {
        return Vec::new();
    };
    let mut runs = vec![(0..*first, FIRST_TURN_SEC)];
    for (place, start) in turns.iter().enumerate() {
        let end = turns.get(place + 1).copied().unwrap_or(count);
        runs.push((*start..end, TURN_GAP_SEC));
    }
    runs
}

/// Stretches shots to hold their lines, then fits the episode budget and the
/// hook/turn spacing. A plan that already passes is left alone.
fn fit_durations(pipeline: &mut Value) {
    let shots = pipeline
        .get("shot_list")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let floors = shots
        .iter()
        .map(|shot| {
            ((speech_need(pipeline, shot) * 10.0).ceil() / 10.0).clamp(MIN_SHOT_SEC, MAX_SHOT_SEC)
        })
        .collect::<Vec<_>>();
    let mut durations = shots
        .iter()
        .zip(&floors)
        .map(|(shot, floor)| {
            let authored = seconds(shot);
            // Within the gate's tolerance the authored length stands.
            if authored <= 0.0 || speech_need(pipeline, shot) <= authored + 0.25 {
                authored.min(MAX_SHOT_SEC)
            } else {
                *floor
            }
        })
        .collect::<Vec<_>>();
    let target = pipeline
        .get("target_duration_sec")
        .and_then(Value::as_f64)
        .unwrap_or(0.0);
    // Never stretch a partial repair to fill the whole episode.
    let covered: std::collections::BTreeSet<_> = shots
        .iter()
        .filter_map(|shot| shot["source_beat_ids"].as_array())
        .flatten()
        .filter_map(Value::as_str)
        .collect();
    let complete = crate::gate_stages::collect_beat_ids(pipeline)
        .iter()
        .all(|id| covered.contains(id.as_str()));
    if target > 0.0 && complete {
        let total: f64 = durations.iter().sum();
        if total > target * 1.1 {
            let count = durations.len();
            shrink(&mut durations, &floors, 0..count, total - target * 1.08);
        } else if total > 0.0 && total < target * 0.8 {
            let scale = target * 0.82 / total;
            for value in &mut durations {
                *value = (*value * scale).min(MAX_SHOT_SEC);
            }
        }
        let runs = pacing_runs(&turn_shots(pipeline, &shots), shots.len());
        let length = |durations: &[f64], range: &std::ops::Range<usize>| {
            durations[range.clone()].iter().sum::<f64>()
        };
        for (range, limit) in &runs {
            let over = length(&durations, range) - limit;
            if over > 0.0 {
                shrink(&mut durations, &floors, range.clone(), over + 0.3);
            }
        }
        // Give back what the spacing cut cost, only where a run has room for it.
        let mut missing = target * 0.81 - durations.iter().sum::<f64>();
        for (range, limit) in &runs {
            let room = (limit - 0.3 - length(&durations, range)).min(missing);
            let current = length(&durations, range);
            if room <= 0.0 || current <= 0.0 {
                continue;
            }
            for i in range.clone() {
                durations[i] = (durations[i] * (1.0 + room / current)).min(MAX_SHOT_SEC);
            }
            missing -= room;
        }
    }
    for (shot, (value, before)) in shots_mut(pipeline)
        .into_iter()
        .zip(durations.into_iter().zip(shots.iter().map(seconds)))
    {
        if before > 0.0 && (value - before).abs() > 0.001 {
            shot["duration_sec"] = json!(tenth(value));
        }
    }
}

/// Lenses tried below the authored one, longest first.
const LENSES: [f64; 9] = [85.0, 70.0, 60.0, 50.0, 40.0, 35.0, 32.0, 28.0, 24.0];
/// A shorter lens than this is a last resort: it changes the look of the shot.
const NORMAL_LENS: f64 = 35.0;

fn lens_of(intent: &Value) -> f64 {
    intent
        .get("lens_mm")
        .and_then(Value::as_f64)
        .unwrap_or(35.0)
}

/// The authored lens and the shorter ones, split into usable and last resort.
fn lenses(authored: f64) -> (Vec<f64>, Vec<f64>) {
    std::iter::once(authored)
        .chain(LENSES.into_iter().filter(|lens| *lens < authored))
        .partition(|lens| *lens >= NORMAL_LENS.min(authored))
}

/// The point that centres these heads in a camera standing at `station`.
fn aim(station: &Value, marks: &[Value]) -> Option<Value> {
    let at = |axis: &str| station.get(axis).and_then(Value::as_f64).unwrap_or(0.0);
    let origin = [at("x"), at("y"), at("z")];
    let mut reference = None;
    let (mut turns, mut tilts, mut reach) = (Vec::new(), Vec::new(), 0.0);
    for mark in marks {
        let head = head_point(mark);
        let [x, y, z] = [0, 1, 2].map(|axis| head[axis] - origin[axis]);
        let flat = x.hypot(y);
        let turn = y.atan2(x);
        let first = *reference.get_or_insert(turn);
        turns.push((turn - first + PI).rem_euclid(TAU) - PI);
        tilts.push(z.atan2(flat));
        reach += flat;
    }
    let middle = |values: &[f64]| {
        let low = values.iter().copied().reduce(f64::min)?;
        Some((low + values.iter().copied().reduce(f64::max)?) / 2.0)
    };
    let turn = reference? + middle(&turns)?;
    let tilt = middle(&tilts)?;
    let reach = reach / marks.len() as f64;
    let round = |value: f64| (value * 100.0).round() / 100.0;
    Some(json!({
        "x": round(origin[0] + reach * turn.cos()),
        "y": round(origin[1] + reach * turn.sin()),
        "z": round(origin[2] + reach * tilt.tan()),
    }))
}

/// The set with a camera target added per station for this shot's cast, and the
/// pans that follow a cast who walks. A set often has targets on its furniture
/// only, so no authored one holds two people.
fn aimed(shot: &Value, space: &Value) -> Option<(Value, Vec<Value>)> {
    let station_ids = anchors_of_kind(space, "camera_station")
        .map(|(id, position)| (id.to_string(), position.clone()))
        .collect::<Vec<_>>();
    let (target_id, _) = anchors_of_kind(space, "camera_target").next()?;
    let mut probe = shot.clone();
    probe["shot_size"] = json!("empty");
    probe["camera_move"] = json!("static");
    let intent = probe["spatial_intent"].as_object_mut()?;
    intent.insert("camera_station_id".into(), json!(station_ids.first()?.0));
    intent.insert("camera_target_id".into(), json!(target_id));
    intent.remove("camera_end_station_id");
    intent.remove("camera_end_target_id");
    let probe = compiled(&probe, &json!([space]))?;
    let marks = |end: &str| {
        probe
            .pointer(&format!("/spatial/{end}"))
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default()
    };
    let (entry, exit) = (marks("entry"), marks("exit"));
    let both = [entry.clone(), exit.clone()].concat();
    let (normal, wide) = lenses(lens_of(&shot["spatial_intent"]));
    let mut anchors = Vec::new();
    let mut pans = Vec::new();
    for (station, position) in &station_ids {
        let id = format!("AIM_{}_{station}", text(shot, "shot_id"));
        let mut add = |id: &str, position: Value| {
            anchors.push(json!({"anchor_id": id, "name": "演员之间", "kind": "camera_target", "position": position}));
        };
        add(&id, aim(position, &both)?);
        let (from, to) = (aim(position, &entry)?, aim(position, &exit)?);
        if from == to {
            continue;
        }
        let (start, end) = (format!("{id}_A"), format!("{id}_B"));
        add(&start, from);
        add(&end, to);
        for lens in normal.iter().chain(&wide) {
            let mut pan = shot.clone();
            pan["camera_move"] = json!("pan");
            let row = pan["spatial_intent"].as_object_mut()?;
            row.insert("camera_station_id".into(), json!(station));
            row.insert("camera_target_id".into(), json!(start));
            row.insert("camera_end_target_id".into(), json!(end));
            row.insert("lens_mm".into(), json!(lens));
            row.remove("camera_end_station_id");
            pans.push(pan);
        }
    }
    let mut space = space.clone();
    space["anchors"].as_array_mut()?.extend(anchors);
    Some((space, pans))
}

/// Camera setups to try in place of a shot's own, nearest to what was authored
/// first: its lens or a slightly wider one, other stations, another target, and
/// only then a wide lens.
fn setups(shot: &Value, space: &Value) -> Vec<Value> {
    let intent = shot.get("spatial_intent").cloned().unwrap_or_default();
    let move_name = text(shot, "camera_move");
    let travelling = matches!(move_name, "push_in" | "pull_out" | "track");
    let ids = |kind: &'static str| {
        anchors_of_kind(space, kind)
            .map(|(id, _)| id.to_string())
            .collect::<Vec<_>>()
    };
    let stations = ids("camera_station");
    let authored_lens = lens_of(&intent);
    let (normal, wide) = lenses(authored_lens);
    let mut pairs = vec![(
        text(&intent, "camera_station_id").to_string(),
        text(&intent, "camera_end_station_id").to_string(),
    )];
    for from in &stations {
        if travelling {
            pairs.extend(
                stations
                    .iter()
                    .filter(|to| *to != from)
                    .map(|to| (from.clone(), to.clone())),
            );
        } else {
            pairs.push((from.clone(), String::new()));
        }
    }
    let mut targets = vec![text(&intent, "camera_target_id").to_string()];
    targets.extend(ids("camera_target"));
    targets.dedup();
    let mut out = Vec::new();
    for (lenses, target) in [&normal, &wide]
        .into_iter()
        .flat_map(|lenses| targets.iter().map(move |target| (lenses, target)))
    {
        for (from, to) in &pairs {
            for lens in lenses {
                let mut candidate = shot.clone();
                let row = &mut candidate["spatial_intent"];
                row["camera_station_id"] = json!(from);
                row["camera_target_id"] = json!(target);
                row["lens_mm"] = json!(lens);
                if to.is_empty() {
                    if let Some(map) = row.as_object_mut() {
                        map.remove("camera_end_station_id");
                    }
                } else {
                    row["camera_end_station_id"] = json!(to);
                }
                out.push(candidate);
            }
        }
    }
    out
}

/// The same setups with the camera locked off, for a move no station pair allows.
fn locked_off(shot: &Value, space: &Value) -> Vec<Value> {
    let mut still = shot.clone();
    still["camera_move"] = json!("static");
    if let Some(map) = still["spatial_intent"].as_object_mut() {
        map.remove("camera_end_station_id");
        map.remove("camera_end_target_id");
    }
    setups(&still, space)
}

fn compiled(shot: &Value, spaces: &Value) -> Option<Value> {
    let mut shot = shot.clone();
    compile_shot(&mut shot, spaces).ok()?;
    Some(shot)
}

/// Replaces a camera setup that cannot frame its cast, cannot make its move, or
/// swaps screen sides across a cut, when another setup on the same set can.
fn solve_cameras(pipeline: &mut Value) {
    let mut spaces = pipeline.get("scene_spaces").cloned().unwrap_or_default();
    let mut previous: Option<Value> = None;
    for shot in shots_mut(pipeline) {
        let id = shot
            .pointer("/spatial_intent/space_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        let index = spaces
            .as_array()
            .and_then(|rows| rows.iter().position(|row| text(row, "space_id") == id));
        let Some(index) = index else {
            previous = None;
            continue;
        };
        // A staged shot's camera was placed with its marks.
        if shot
            .pointer("/spatial_intent/camera_station_id")
            .and_then(Value::as_str)
            .is_some_and(|station| station.starts_with(crate::staging::DERIVED))
        {
            previous = compiled(shot, &spaces);
            continue;
        }
        let holds = |candidate: &Value| {
            previous
                .as_ref()
                .is_none_or(|before| !crosses_the_line(before, candidate))
        };
        let current = compiled(shot, &spaces);
        if current.as_ref().is_some_and(&holds) {
            previous = current;
            continue;
        }
        let space = spaces[index].clone();
        // Targets are only added for a shot that cannot be framed at all.
        let (set, pans) = match aimed(shot, &space).filter(|_| current.is_none()) {
            Some(added) => added,
            None => (space.clone(), Vec::new()),
        };
        let trial = json!([set]);
        let better = |candidates: Vec<Value>| {
            candidates.into_iter().find_map(|candidate| {
                let done = compiled(&candidate, &trial).filter(&holds)?;
                Some((candidate, done))
            })
        };
        let mut found = better(setups(shot, &set)).or_else(|| better(pans));
        if found.is_none() && current.is_none() {
            found = better(locked_off(shot, &set));
        }
        let Some((candidate, done)) = found else {
            previous = current;
            continue;
        };
        keep_targets(&mut spaces[index], &set, &candidate);
        *shot = candidate;
        previous = Some(done);
    }
    if spaces.is_array() {
        pipeline["scene_spaces"] = spaces;
    }
}

/// Adds to the stored set the targets the chosen setup uses.
fn keep_targets(space: &mut Value, set: &Value, shot: &Value) {
    for key in ["camera_target_id", "camera_end_target_id"] {
        let Some(id) = shot["spatial_intent"].get(key).and_then(Value::as_str) else {
            continue;
        };
        let held = |space: &Value| anchors_of_kind(space, "camera_target").any(|(at, _)| at == id);
        if held(space) {
            continue;
        }
        let row = set["anchors"]
            .as_array()
            .and_then(|rows| rows.iter().find(|row| text(row, "anchor_id") == id));
        if let (Some(row), Some(anchors)) = (row, space["anchors"].as_array_mut()) {
            anchors.push(row.clone());
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn anchor(id: &str, kind: &str, x: f64, y: f64, z: f64) -> Value {
        json!({"anchor_id": id, "kind": kind, "position": {"x": x, "y": y, "z": z}})
    }

    fn pipeline(shots: Value) -> Value {
        json!({
            "target_duration_sec": 60,
            "scene_artifacts": {"S1": {
                "breakdown": {"space_id": "sp"},
                "analysis": {"beats": [
                    {"beat_id": "B1", "beat_type": "hook"},
                    {"beat_id": "B2", "beat_type": "setup"},
                    {"beat_id": "B3", "beat_type": "turn"}
                ]}
            }},
            "scene_spaces": [{"space_id": "sp", "anchors": [
                anchor("front", "camera_station", 0.0, -5.0, 1.5),
                anchor("back", "camera_station", 0.0, 5.0, 1.5),
                anchor("near", "camera_station", 0.0, -0.6, 1.5),
                anchor("middle", "camera_target", 0.0, 0.0, 1.4),
                anchor("left", "character_mark", -0.8, 0.0, 0.0),
                anchor("right", "character_mark", 0.8, 0.0, 0.0)
            ]}],
            "shot_list": shots
        })
    }

    #[test]
    fn unregistered_prop_ids_are_removed_from_the_shot() {
        let mut state = json!({
            "entity_registry": {"props": [{"prop_id": "PRP_CUP"}]},
            "shot_list": [{
                "prop_ids": ["PRP_CUP", "PRP_NOODLES"],
                "spatial_intent": {"entry_marks": [{"hand_props": ["PRP_CUP"], "worn_props": ["PRP_CUP", "PRP_NOODLES"]}]}
            }]
        });
        assert_eq!(drop_unknown_props(&mut state), ["PRP_NOODLES"]);
        assert_eq!(state["shot_list"][0]["prop_ids"], json!(["PRP_CUP"]));
        assert_eq!(
            state["shot_list"][0]["spatial_intent"]["entry_marks"][0],
            json!({"worn_props": ["PRP_CUP"]})
        );
    }

    #[test]
    fn a_binding_without_a_look_wears_the_scene_one() {
        let mut shot = two_shot("S1_SH1", "front");
        shot["cast_bindings"][1]["look_id"] = json!("clk_changed");
        let mut state = pipeline(json!([shot]));
        state["scene_artifacts"]["S1"]["breakdown"]["cast_state"] = json!([
            {"character_id": "a", "look_id": "clk_a"},
            {"character_id": "b", "look_id": "clk_b"}
        ]);
        dress_cast(&mut state);
        let bindings = &state["shot_list"][0]["cast_bindings"];
        assert_eq!(bindings[0]["look_id"], "clk_a");
        assert_eq!(bindings[1]["look_id"], "clk_changed");
    }

    #[test]
    fn a_speaker_the_shot_does_not_place_is_off_camera() {
        let mut shot = two_shot("S1_SH1", "front");
        shot["dialogue_lines"] = json!([
            {"speaker_id": "a", "visibility": "on_camera"},
            {"speaker_id": "caller", "visibility": "on_camera"}
        ]);
        let mut state = pipeline(json!([shot]));
        place_voices(&mut state);
        let lines = &state["shot_list"][0]["dialogue_lines"];
        assert_eq!(lines[0]["visibility"], "on_camera");
        assert_eq!(lines[1]["visibility"], "off_camera");
    }

    #[test]
    fn fields_the_intent_call_leaves_out_are_filled() {
        let mut shot = two_shot("S1_SH1", "front");
        shot.as_object_mut().expect("shot").remove("cast_bindings");
        let mut state = pipeline(json!([shot]));
        fill_defaults(&mut state);
        bind_cast(&mut state);
        let shot = &state["shot_list"][0];
        assert_eq!(shot["control_mode"], "reference");
        assert_eq!(
            shot["transition_in"],
            json!({"kind": "hard_cut", "continuity": "narrative"})
        );
        assert_eq!(shot["shot_function"], "narrative");
        assert_eq!(shot["dialogue_lines"], json!([]));
        assert_eq!(
            shot["cast_bindings"],
            json!([{"character_id": "a"}, {"character_id": "b"}])
        );
    }

    fn two_shot(id: &str, station: &str) -> Value {
        let marks = json!([{"character_id": "a", "anchor_id": "left"}, {"character_id": "b", "anchor_id": "right"}]);
        json!({
            "shot_id": id, "scene_id": "S1", "shot_size": "wide", "camera_move": "static",
            "duration_sec": 4, "source_beat_ids": ["B1"],
            "cast_bindings": [{"character_id": "a"}, {"character_id": "b"}],
            "spatial_intent": {"space_id": "sp", "camera_station_id": station, "camera_target_id": "middle",
                "entry_marks": marks}
        })
    }

    #[test]
    fn a_camera_that_crosses_the_line_or_misses_the_cast_is_moved() {
        let mut work = pipeline(json!([
            two_shot("A", "front"),
            two_shot("B", "back"),
            two_shot("C", "near")
        ]));
        solve_cameras(&mut work);
        for index in [1, 2] {
            assert_eq!(
                work["shot_list"][index]["spatial_intent"]["camera_station_id"],
                "front"
            );
        }
        // A written reason keeps the crossing.
        let mut meant = pipeline(json!([two_shot("A", "front"), two_shot("B", "back")]));
        meant["shot_list"][1]["transition_in"] = json!({"motivation": "她绕到身后"});
        solve_cameras(&mut meant);
        assert_eq!(
            meant["shot_list"][1]["spatial_intent"]["camera_station_id"],
            "back"
        );
    }

    #[test]
    fn a_long_lens_is_only_widened_as_far_as_it_must_be() {
        let mut shot = two_shot("A", "front");
        shot["spatial_intent"]["lens_mm"] = json!(135);
        let mut work = pipeline(json!([shot]));
        solve_cameras(&mut work);
        let intent = &work["shot_list"][0]["spatial_intent"];
        assert_eq!(intent["camera_station_id"], "front");
        assert!(intent["lens_mm"].as_f64().unwrap() >= 50.0, "{intent}");
    }

    fn furniture_only(marks: [(f64, f64); 2]) -> Value {
        let mut work = pipeline(json!([two_shot("A", "front")]));
        let anchors = work["scene_spaces"][0]["anchors"].as_array_mut().unwrap();
        anchors.retain(|row| row["anchor_id"] == "front");
        anchors.push(anchor("chair", "camera_target", 4.0, 0.0, 0.8));
        for (id, (x, y)) in ["left", "right"].iter().zip(marks) {
            anchors.push(anchor(id, "character_mark", x, y, 0.0));
        }
        work["shot_list"][0]["spatial_intent"]["camera_target_id"] = json!("chair");
        work
    }

    #[test]
    fn a_target_is_added_when_no_authored_one_holds_the_cast() {
        let mut work = furniture_only([(-0.8, 0.0), (0.8, 0.0)]);
        solve_cameras(&mut work);
        let spaces = work["scene_spaces"].clone();
        let shot = &work["shot_list"][0];
        assert_eq!(shot["spatial_intent"]["camera_target_id"], "AIM_A_front");
        assert_eq!(shot["spatial_intent"]["lens_mm"], 35.0);
        assert!(compiled(shot, &spaces).is_some());
        assert_eq!(anchors_of_kind(&spaces[0], "camera_target").count(), 2);
    }

    #[test]
    fn a_static_shot_of_a_long_walk_becomes_a_pan() {
        let mut work = furniture_only([(-6.0, 0.0), (-5.2, 0.0)]);
        let anchors = work["scene_spaces"][0]["anchors"].as_array_mut().unwrap();
        anchors.push(anchor("far_left", "character_mark", 5.2, 0.0, 0.0));
        anchors.push(anchor("far_right", "character_mark", 6.0, 0.0, 0.0));
        work["shot_list"][0]["spatial_intent"]["exit_marks"] = json!([
            {"character_id": "a", "anchor_id": "far_left"},
            {"character_id": "b", "anchor_id": "far_right"}
        ]);
        solve_cameras(&mut work);
        let spaces = work["scene_spaces"].clone();
        let shot = &work["shot_list"][0];
        assert_eq!(shot["camera_move"], "pan", "{shot}");
        assert!(compiled(shot, &spaces).is_some());
    }

    #[test]
    fn a_move_no_station_pair_allows_becomes_a_locked_shot() {
        let mut shot = two_shot("A", "front");
        shot["camera_move"] = json!("pull_out");
        shot["spatial_intent"]["camera_end_station_id"] = json!("front");
        let mut work = pipeline(json!([shot]));
        work["scene_spaces"][0]["anchors"]
            .as_array_mut()
            .unwrap()
            .retain(|row| row["anchor_id"] != "back" && row["anchor_id"] != "near");
        solve_cameras(&mut work);
        assert_eq!(work["shot_list"][0]["camera_move"], "static");
        assert!(work["shot_list"][0]["spatial_intent"]
            .get("camera_end_station_id")
            .is_none());
    }

    #[test]
    fn an_action_no_shot_spans_joins_the_shot_before_it() {
        let script = "老范进门。\n老范坐下。\n老范把泡面放下，走了。\n他看表。";
        let action = |line: i64| json!({"source_start_line": line, "source_end_line": line});
        let shot = |line: i64| json!({"scene_id": "S1", "source_start_line": line, "source_end_line": line, "excerpt": "x"});
        let mut pipeline = json!({
            "scene_artifacts": {"S1": {"breakdown": {"action_occurrences": [action(1), action(3), action(4)]}}},
            "shot_list": [shot(2), shot(4)]
        });
        cover_actions(&mut pipeline, script);
        let first = &pipeline["shot_list"][0];
        // Line 1 has nothing before it, line 3 follows the first shot.
        assert_eq!(first["source_start_line"], 1);
        assert_eq!(first["source_end_line"], 3);
        assert_eq!(
            first["excerpt"],
            "老范进门。\n老范坐下。\n老范把泡面放下，走了。"
        );
        assert_eq!(pipeline["shot_list"][1]["excerpt"], "x");
    }

    #[test]
    fn incomplete_coverage_does_not_stretch_the_opening() {
        let mut pipeline = json!({"target_duration_sec":120,
            "scene_beats":[{"beat_id":"B1"},{"beat_id":"B2"}],
            "shot_list":[{"source_beat_ids":["B1"],"duration_sec":2.5}]});
        fit_durations(&mut pipeline);
        assert_eq!(pipeline["shot_list"][0]["duration_sec"], 2.5);
    }

    #[test]
    fn durations_hold_their_lines_and_keep_turns_close() {
        let shot = |id: &str, beat: &str, secs: f64, line: &str| {
            json!({"shot_id": id, "source_beat_ids": [beat], "duration_sec": secs,
                   "dialogue_lines": [{"text": line}]})
        };
        let mut work = pipeline(json!([
            shot("A", "B1", 1.0, "一二三四五六七八九"),
            shot("B", "B2", 20.0, ""),
            shot("C", "B2", 20.0, ""),
            shot("D", "B3", 5.0, "")
        ]));
        fit_durations(&mut work);
        let secs = work["shot_list"]
            .as_array()
            .unwrap()
            .iter()
            .map(seconds)
            .collect::<Vec<_>>();
        assert!(secs[0] >= 2.2, "{secs:?}");
        assert!(secs[0] + secs[1] + secs[2] <= 30.0, "{secs:?}");
        assert!(secs.iter().sum::<f64>() >= 48.0, "{secs:?}");

        let before = work.clone();
        fit_durations(&mut work);
        assert_eq!(before, work);
    }
}
