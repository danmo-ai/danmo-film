//! Scene staging: who stands where is written once per scene, and every shot's
//! marks and camera follow from it. A shot only says whom it frames, from which
//! side and how large.

use std::collections::BTreeMap;

use serde_json::{json, Value};

use crate::gate_stages::{compile_shot, crosses_the_line};

/// Camera anchors the server places. They are rebuilt on every pass and are
/// kept out of prompts.
pub const DERIVED: &str = "V_";

fn text<'a>(value: &'a Value, key: &str) -> &'a str {
    value.get(key).and_then(Value::as_str).unwrap_or("")
}

fn rows<'a>(value: &'a Value, key: &str) -> &'a [Value] {
    value
        .get(key)
        .and_then(Value::as_array)
        .map(Vec::as_slice)
        .unwrap_or_default()
}

fn ids(value: &Value, key: &str) -> Vec<String> {
    rows(value, key)
        .iter()
        .filter_map(Value::as_str)
        .map(str::to_string)
        .collect()
}

/// A scene that states where everyone starts is staged.
pub fn is_staged(artifact: &Value) -> bool {
    artifact
        .pointer("/staging/positions")
        .is_some_and(Value::is_array)
}

/// Where one character is, and how.
type State = BTreeMap<String, Value>;

const CARRIED: &[&str] = &["anchor_id", "posture", "gaze_ref", "worn_props"];

/// The set only knows standing, sitting and lying; the shot's text keeps the
/// finer action, such as crouching or kneeling.
fn pose(word: &str) -> &'static str {
    match word {
        "sit" => "sit",
        "lie" | "prone" | "lie_prone" | "lying" => "lie",
        _ => "stand",
    }
}

fn posed(mut row: Value) -> Value {
    if let Some(word) = row.get("posture").and_then(Value::as_str) {
        row["posture"] = json!(pose(word));
    }
    row
}

fn start_of(artifact: &Value) -> State {
    rows(&artifact["staging"], "positions")
        .iter()
        .map(|row| (text(row, "character_id").to_string(), posed(row.clone())))
        .filter(|(id, _)| !id.is_empty())
        .collect()
}

fn apply_move(state: &mut State, step: &Value) {
    let step = &posed(step.clone());
    let id = text(step, "character_id").to_string();
    if step["exit"] == true {
        state.remove(&id);
        return;
    }
    let row = state
        .entry(id.clone())
        .or_insert_with(|| json!({"character_id": id}));
    // Getting up and walking away ends a sitting pose unless the move says otherwise.
    if step.get("anchor_id").is_some() && step["anchor_id"] != row["anchor_id"] {
        if let Some(row) = row.as_object_mut() {
            row.remove("posture");
        }
    }
    for key in CARRIED {
        if let Some(value) = step.get(*key) {
            row[*key] = value.clone();
        }
    }
}

/// The mark of whoever stands closest, which is who a character turns to.
fn nearest_other(space: &Value, state: &State, id: &str) -> Option<(String, String)> {
    let at = spot(space, text(state.get(id)?, "anchor_id"))?;
    let far = |p: Ground| (p[0] - at[0]).hypot(p[1] - at[1]);
    state
        .iter()
        .filter(|(other, _)| other.as_str() != id)
        .filter_map(|(other, row)| {
            let anchor = text(row, "anchor_id");
            Some((other, anchor, spot(space, anchor)?))
        })
        .filter(|(_, _, spot)| far(*spot) > 0.05)
        .min_by(|a, b| far(a.2).total_cmp(&far(b.2)))
        .map(|(other, anchor, _)| (other.clone(), anchor.to_string()))
}

/// The marks and cast of one shot, from the state before and after it.
fn place(shot: &mut Value, space: &Value, before: &State, after: &State) {
    let intent = shot["spatial_intent"].clone();
    let size = text(shot, "shot_size").to_string();
    let present = |id: &str| before.contains_key(id) || after.contains_key(id);
    let everyone = before
        .keys()
        .chain(after.keys().filter(|id| !before.contains_key(*id)))
        .cloned()
        .collect::<Vec<_>>();
    let mut framed = ids(&intent, "framed");
    framed.retain(|id| present(id));
    if matches!(size.as_str(), "wide" | "extreme_wide") {
        framed.extend(
            everyone
                .iter()
                .filter(|id| !framed.contains(id))
                .cloned()
                .collect::<Vec<_>>(),
        );
    } else if framed.is_empty() && !matches!(size.as_str(), "insert" | "empty") {
        framed = rows(shot, "dialogue_lines")
            .iter()
            .map(|line| text(line, "speaker_id").to_string())
            .filter(|id| present(id))
            .collect();
        framed.dedup();
        if framed.is_empty() {
            framed = everyone.clone();
        }
    }
    let mark = |id: &str, first: &State, second: &State| {
        let row = first.get(id).or_else(|| second.get(id))?;
        let mut mark = json!({"character_id": id});
        for key in CARRIED {
            if let Some(value) = row.get(*key) {
                mark[*key] = value.clone();
            }
        }
        if let Some((other, anchor)) = nearest_other(space, first, id) {
            mark["faces"] = json!(anchor);
            mark["faces_id"] = json!(other);
        }
        Some(mark)
    };
    let entry = framed
        .iter()
        .filter_map(|id| mark(id, before, after))
        .collect::<Vec<_>>();
    let exit = framed
        .iter()
        .filter_map(|id| mark(id, after, before))
        .collect::<Vec<_>>();
    let moved = |from: &State, to: &State| {
        framed
            .iter()
            .filter(|id| !from.contains_key(*id) && to.contains_key(*id))
            .cloned()
            .collect::<Vec<_>>()
    };
    shot["spatial_intent"]["framed"] = json!(framed);
    shot["spatial_intent"]["enters"] = json!(moved(before, after));
    shot["spatial_intent"]["exits"] = json!(moved(after, before));
    shot["spatial_intent"]["entry_marks"] = Value::Array(entry);
    shot["spatial_intent"]["exit_marks"] = Value::Array(exit);
    let bound = rows(shot, "cast_bindings").to_vec();
    shot["cast_bindings"] = Value::Array(
        framed
            .iter()
            .map(|id| {
                bound
                    .iter()
                    .find(|row| text(row, "character_id") == id)
                    .cloned()
                    .unwrap_or_else(|| json!({"character_id": id}))
            })
            .collect(),
    );
}

type Ground = [f64; 2];

fn spot(space: &Value, anchor_id: &str) -> Option<Ground> {
    let row = rows(space, "anchors")
        .iter()
        .find(|row| text(row, "anchor_id") == anchor_id)?;
    Some([
        row["position"]["x"].as_f64()?,
        row["position"]["y"].as_f64()?,
    ])
}

fn unit(v: Ground) -> Option<Ground> {
    let length = v[0].hypot(v[1]);
    (length > 0.05).then(|| [v[0] / length, v[1] / length])
}

fn turned(v: Ground, degrees: f64) -> Ground {
    let (sin, cos) = degrees.to_radians().sin_cos();
    [v[0] * cos - v[1] * sin, v[0] * sin + v[1] * cos]
}

fn mix(a: Ground, b: Ground, degrees: f64) -> Ground {
    let (sin, cos) = degrees.to_radians().sin_cos();
    unit([a[0] * cos + b[0] * sin, a[1] * cos + b[1] * sin]).unwrap_or(a)
}

fn middle(points: &[Ground]) -> Ground {
    let n = points.len().max(1) as f64;
    [
        points.iter().map(|p| p[0]).sum::<f64>() / n,
        points.iter().map(|p| p[1]).sum::<f64>() / n,
    ]
}

/// Where the people of one shot are, in plan view.
struct Plan {
    subjects: Vec<Ground>,
    arrivals: Vec<Ground>,
    /// The other end of the relationship line, when there is one.
    partner: Option<Ground>,
    /// Unit normal of that line, on the scene's side of it.
    normal: Ground,
    eye: f64,
}

fn plan_of(shot: &Value, space: &Value, state: &State, previous: Option<Ground>) -> Plan {
    let marks = |field: &str| {
        rows(&shot["spatial_intent"], field)
            .iter()
            .filter_map(|mark| {
                Some((
                    text(mark, "character_id").to_string(),
                    spot(space, text(mark, "anchor_id"))?,
                    text(mark, "posture").to_string(),
                ))
            })
            .collect::<Vec<_>>()
    };
    let entry = marks("entry_marks");
    let exit = marks("exit_marks");
    let subjects = entry.iter().map(|row| row.1).collect::<Vec<_>>();
    let arrivals = exit.iter().map(|row| row.1).collect::<Vec<_>>();
    let other = |id: &str, at: Ground| {
        state
            .iter()
            .filter(|(other, _)| other.as_str() != id)
            .filter_map(|(other, row)| Some((other.clone(), spot(space, text(row, "anchor_id"))?)))
            .min_by(|a, b| {
                let far = |p: Ground| (p[0] - at[0]).hypot(p[1] - at[1]);
                far(a.1).total_cmp(&far(b.1))
            })
    };
    let (line, partner) = match entry.as_slice() {
        [] => (None, None),
        [(id, at, _)] => match other(id, *at) {
            // Ordered by id, so a shot and its reverse agree on the line.
            Some((other, there)) => {
                let (from, to) = if *id < other {
                    (*at, there)
                } else {
                    (there, *at)
                };
                (unit([to[0] - from[0], to[1] - from[1]]), Some(there))
            }
            None => (None, None),
        },
        [a, b, ..] => {
            let (from, to) = if a.0 < b.0 { (a.1, b.1) } else { (b.1, a.1) };
            (unit([to[0] - from[0], to[1] - from[1]]), None)
        }
    };
    let front = previous.unwrap_or([0.0, -1.0]);
    let mut normal = line.map_or(front, |u| [u[1], -u[0]]);
    if normal[0] * front[0] + normal[1] * front[1] < 0.0 {
        normal = [-normal[0], -normal[1]];
    }
    let eye = match entry.first().map(|row| row.2.as_str()) {
        Some("sit") => 1.05,
        Some("lie") => 0.65,
        _ => 1.35,
    };
    Plan {
        subjects,
        arrivals,
        partner,
        normal,
        eye,
    }
}

/// One camera setup: two stations and two aims, as anchors.
fn setup(shot: &Value, space: &Value, plan: &Plan, swing: f64, reach: f64) -> (Vec<Value>, Value) {
    let id = text(shot, "shot_id");
    let centre = if plan.subjects.is_empty() {
        // Where people stand is inside the room; a wall's own position is not.
        middle(&marked(space))
    } else {
        middle(&plan.subjects)
    };
    let arrival = if plan.arrivals.is_empty() {
        centre
    } else {
        middle(&plan.arrivals)
    };
    let size = text(shot, "shot_size");
    let spread = plan
        .subjects
        .iter()
        .map(|p| (p[0] - centre[0]).hypot(p[1] - centre[1]) * 2.0)
        .fold(0.0, f64::max);
    let mut distance = match size {
        "extreme_wide" => (spread * 2.4 + 4.0).max(6.0),
        "wide" => (spread * 1.8 + 2.2).max(3.8),
        _ => (spread * 1.5 + 1.6).max(2.6),
    } * reach;
    let toward = plan
        .partner
        .and_then(|p| unit([p[0] - centre[0], p[1] - centre[1]]));
    let mut direction = match (toward, text(&shot["spatial_intent"], "side")) {
        (_, "profile") | (None, _) => plan.normal,
        // Behind the subject, looking past them at whom they face.
        (Some(u), "back") => mix(plan.normal, [-u[0], -u[1]], 55.0),
        // From the partner's end of the line, onto the subject's face.
        (Some(u), _) => mix(plan.normal, u, 40.0),
    };
    direction = turned(direction, swing);
    let (mut height, aim_height) = match text(shot, "camera_angle") {
        "high" => (2.5, plan.eye - 0.3),
        "low" => (0.7, plan.eye),
        "overhead" => (4.0, 0.6),
        _ => (1.55, plan.eye),
    };
    if text(shot, "camera_angle") == "overhead" {
        distance = 0.8;
    }
    if text(shot, "camera_angle") == "eye" && plan.eye < 1.0 {
        height = 1.1;
    }
    let at = |from: Ground, far: f64| [from[0] + direction[0] * far, from[1] + direction[1] * far];
    let point = |p: Ground, z: f64| json!({"x": (p[0] * 100.0).round() / 100.0, "y": (p[1] * 100.0).round() / 100.0, "z": z});
    let station = |suffix: &str, p: Ground| json!({"anchor_id": format!("{DERIVED}CAM_{id}{suffix}"), "kind": "camera_station", "name": "机位", "position": point(p, height)});
    let target = |suffix: &str, p: Ground| json!({"anchor_id": format!("{DERIVED}AIM_{id}{suffix}"), "kind": "camera_target", "name": "主体", "position": point(p, aim_height)});
    let across = [-direction[1], direction[0]];
    let shifted = |p: Ground, by: f64| [p[0] + across[0] * by, p[1] + across[1] * by];
    let walked = (arrival[0] - centre[0]).hypot(arrival[1] - centre[1]) > 0.2;
    let movement = text(shot, "camera_move");
    let start = at(centre, distance);
    let (start, end, end_aim) = match movement {
        "push_in" => (start, Some(at(arrival, distance * 0.65)), Some(arrival)),
        "pull_out" => (start, Some(at(arrival, distance * 1.5)), Some(arrival)),
        "track" if walked => (start, Some(at(arrival, distance)), Some(arrival)),
        "track" => (
            shifted(start, -0.4),
            Some(shifted(start, 0.4)),
            Some(centre),
        ),
        "pan" => (
            start,
            None,
            Some(if walked {
                arrival
            } else {
                plan.partner.unwrap_or_else(|| shifted(centre, 0.8))
            }),
        ),
        _ => (start, None, None),
    };
    let mut anchors = vec![station("", start), target("", centre)];
    let mut intent = shot["spatial_intent"].clone();
    intent["camera_station_id"] = anchors[0]["anchor_id"].clone();
    intent["camera_target_id"] = anchors[1]["anchor_id"].clone();
    if let Some(map) = intent.as_object_mut() {
        map.remove("camera_end_station_id");
        map.remove("camera_end_target_id");
    }
    if let Some(end) = end {
        anchors.push(station("_END", end));
        intent["camera_end_station_id"] = anchors.last().expect("station")["anchor_id"].clone();
    }
    if let Some(end_aim) = end_aim.filter(|aim| *aim != centre) {
        anchors.push(target("_END", end_aim));
        intent["camera_end_target_id"] = anchors.last().expect("target")["anchor_id"].clone();
    }
    (anchors, intent)
}

/// Places the camera of one shot: the first setup that compiles and stays on
/// the scene's side of the line, starting from what the shot asked for.
/// A staged static camera whose subject walks out of its size is followed by a
/// same-station pan; camera and move are derived together before intent locks.
fn film(
    shot: &mut Value,
    space: &mut Value,
    plan: &Plan,
    previous: Option<&Value>,
    allow_pan_fallback: bool,
) -> Option<Value> {
    let authored = text(shot, "camera_move").to_string();
    let walked = !plan.subjects.is_empty()
        && plan.arrivals.len() == plan.subjects.len()
        && plan
            .subjects
            .iter()
            .zip(&plan.arrivals)
            .any(|(from, to)| (from[0] - to[0]).hypot(from[1] - to[1]) > 0.2);
    let mut moves = vec![authored.as_str()];
    if allow_pan_fallback && authored == "static" && walked {
        moves.push("pan");
    }
    let lenses = [35.0, 28.0, 24.0];
    let mut fallback = None;
    for mode in moves {
        let mut base = shot.clone();
        base["camera_move"] = json!(mode);
        for lens in lenses {
            for reach in [1.0, 1.4, 2.0] {
                for swing in [0.0, 20.0, -20.0, 40.0, -40.0] {
                    let (anchors, mut intent) = setup(&base, space, plan, swing, reach);
                    intent["lens_mm"] = json!(lens);
                    let mut set = space.clone();
                    set["anchors"]
                        .as_array_mut()
                        .expect("anchors")
                        .extend(anchors.clone());
                    let mut candidate = base.clone();
                    candidate["spatial_intent"] = intent;
                    let mut done = candidate.clone();
                    let compiled = compile_shot(&mut done, &json!([set.clone()])).is_ok();
                    // compile_shot only requires a head to be visible; without
                    // this check a failed reframe falls back to a wide 24mm pose
                    // that sees the walker but no longer shoots its shot_size.
                    let compiles = compiled
                        && crate::shot_framing::holds_size(
                            text(&candidate, "shot_size"),
                            &done["spatial"]["camera"]["start"],
                        );
                    if compiles && previous.is_none_or(|before| !crosses_the_line(before, &done)) {
                        *shot = candidate;
                        *space = set;
                        return Some(done);
                    }
                    fallback.get_or_insert((compiles, candidate, set, done));
                }
            }
        }
    }
    // Keep what was asked for, so the gate can say what is wrong with it.
    let (compiles, candidate, set, done) = fallback?;
    *shot = candidate;
    *space = set;
    compiles.then_some(done)
}

/// Writes every staged shot's marks, cast and camera from its scene's staging.
/// Authored camera_move is preserved on edit and post-lock paths.
pub fn derive(pipeline: &mut Value) {
    derive_with_policy(pipeline, false)
}

/// Before intent locks structure, a staged static camera that cannot frame a
/// walker may be derived as a same-station pan. Later edits never rewrite move.
pub(crate) fn derive_for_intent(pipeline: &mut Value) {
    derive_with_policy(pipeline, true)
}

fn derive_with_policy(pipeline: &mut Value, allow_pan_fallback: bool) {
    let scenes = pipeline.get("scene_artifacts").cloned().unwrap_or_default();
    let mut spaces = rows(pipeline, "scene_spaces").to_vec();
    let Some(shots) = pipeline.get_mut("shot_list").and_then(Value::as_array_mut) else {
        return;
    };
    let scene_space = |scene_id: &str| {
        scenes
            .pointer(&format!("/{scene_id}/breakdown/space_id"))
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string()
    };
    for space in &mut spaces {
        if let Some(anchors) = space.get_mut("anchors").and_then(Value::as_array_mut) {
            anchors.retain(|row| !text(row, "anchor_id").starts_with(DERIVED));
        } else if let Some(map) = space.as_object_mut() {
            map.insert("anchors".into(), json!([]));
        }
    }
    // Per scene: the state now, the beats already played, the last camera.
    let mut playing = BTreeMap::<String, (State, usize, Option<Ground>, Option<Value>)>::new();
    for shot in shots {
        let scene_id = text(shot, "scene_id").to_string();
        let Some(artifact) = scenes.get(&scene_id).filter(|row| is_staged(row)) else {
            continue;
        };
        let wanted = scene_space(&scene_id);
        let Some(at) = spaces
            .iter()
            .position(|space| text(space, "space_id") == wanted)
        else {
            continue;
        };
        if !shot["spatial_intent"].is_object() {
            shot["spatial_intent"] = json!({});
        }
        shot["spatial_intent"]["space_id"] = json!(wanted);
        let beats = artifact
            .pointer("/analysis/beats")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .map(|beat| text(beat, "beat_id"))
            .collect::<Vec<_>>();
        let (state, played, normal, previous) = playing
            .entry(scene_id)
            .or_insert_with(|| (start_of(artifact), 0, None, None));
        let last = ids(shot, "source_beat_ids")
            .iter()
            .filter_map(|id| beats.iter().position(|beat| beat == id))
            .max();
        let before = state.clone();
        if let Some(last) = last.filter(|last| *last >= *played) {
            for beat in &beats[*played..=last] {
                for step in rows(&artifact["staging"], "moves") {
                    if text(step, "beat_id") == *beat {
                        apply_move(state, step);
                    }
                }
            }
            *played = last + 1;
        }
        place(shot, &spaces[at], &before, state);
        let plan = plan_of(shot, &spaces[at], &before, *normal);
        *normal = Some(plan.normal);
        *previous = film(
            shot,
            &mut spaces[at],
            &plan,
            previous.as_ref(),
            allow_pan_fallback,
        );
    }
    if pipeline.get("scene_spaces").is_some() {
        pipeline["scene_spaces"] = Value::Array(spaces);
    }
}

fn marked(space: &Value) -> Vec<Ground> {
    rows(space, "anchors")
        .iter()
        .filter(|row| text(row, "kind") == "character_mark")
        .filter_map(|row| spot(space, text(row, "anchor_id")))
        .collect()
}

/// Adds to the set every mark the staging names and the set lacks, beside the
/// marks it has, and returns their ids. A scene written on its own cannot edit
/// a shared set, so a missing name must not stop the episode.
pub fn add_missing_marks(staging: &Value, space: &mut Value) -> Vec<String> {
    let centre = middle(&marked(space));
    let Some(anchors) = space.get_mut("anchors").and_then(Value::as_array_mut) else {
        return Vec::new();
    };
    let mut added = Vec::new();
    for row in rows(staging, "positions")
        .iter()
        .chain(rows(staging, "moves"))
    {
        let id = text(row, "anchor_id");
        if id.is_empty() || anchors.iter().any(|known| text(known, "anchor_id") == id) {
            continue;
        }
        let x = centre[0] + 0.7 * (added.len() + 1) as f64;
        anchors.push(json!({"anchor_id": id, "kind": "character_mark",
            "name": id.trim_start_matches("mark_"), "position": {"x": x, "y": centre[1], "z": 0.0}}));
        added.push(id.to_string());
    }
    added
}

/// What is wrong with a scene's staging, in words a repair can act on.
pub fn problems(artifact: &Value, space: &Value) -> Vec<String> {
    let marks = rows(space, "anchors")
        .iter()
        .filter(|row| text(row, "kind") == "character_mark")
        .map(|row| text(row, "anchor_id"))
        .collect::<Vec<_>>();
    let beats = artifact
        .pointer("/analysis/beats")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .map(|beat| text(beat, "beat_id"))
        .collect::<Vec<_>>();
    let staging = &artifact["staging"];
    let mut out = Vec::new();
    let check = |row: &Value, out: &mut Vec<String>| {
        let anchor = text(row, "anchor_id");
        if !anchor.is_empty() && !marks.contains(&anchor) {
            out.push(format!("{anchor} is not a character_mark of the set"));
        }
    };
    let mut known = Vec::new();
    for row in rows(staging, "positions") {
        let id = text(row, "character_id");
        if text(row, "anchor_id").is_empty() {
            out.push(format!("position of {id} names no anchor_id"));
        }
        check(row, &mut out);
        known.push(id);
    }
    for step in rows(staging, "moves") {
        let id = text(step, "character_id");
        let beat = text(step, "beat_id");
        if !beats.is_empty() && !beats.contains(&beat) {
            out.push(format!(
                "move of {id} names beat {beat}, which the scene does not have"
            ));
        }
        check(step, &mut out);
        if !known.contains(&id) {
            if text(step, "anchor_id").is_empty() {
                out.push(format!("{id} comes in without an anchor_id"));
            }
            known.push(id);
        }
    }
    let cast = artifact
        .pointer("/breakdown/cast_present")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    for row in cast
        .iter()
        .chain(rows(&artifact["breakdown"], "cast_state"))
    {
        let id = row.as_str().unwrap_or_else(|| text(row, "character_id"));
        if !id.is_empty() && !known.contains(&id) {
            out.push(format!(
                "{id} is in the scene but has neither a starting position nor a move that brings them in"
            ));
        }
    }
    out.sort();
    out.dedup();
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn mark(id: &str, x: f64, y: f64) -> Value {
        json!({"anchor_id": id, "kind": "character_mark", "position": {"x": x, "y": y, "z": 0.0}})
    }

    fn episode(shots: Value) -> Value {
        json!({
            "scene_spaces": [{"space_id": "sp", "units": "m", "up_axis": "z", "entities": [], "anchors": [
                mark("bed", -0.8, 0.0), mark("chair", 0.8, 0.0), mark("door", 2.5, 1.5),
            ]}],
            "scene_artifacts": {"S1": {
                "breakdown": {"space_id": "sp"},
                "analysis": {"beats": [{"beat_id": "B1"}, {"beat_id": "B2"}]},
                "staging": {
                    "positions": [
                        {"character_id": "a", "anchor_id": "bed", "posture": "sit"},
                        {"character_id": "b", "anchor_id": "chair"},
                    ],
                    "moves": [{"beat_id": "B2", "character_id": "b", "anchor_id": "door"}],
                },
            }},
            "shot_list": shots,
        })
    }

    fn shot(id: &str, beat: &str, size: &str, framed: &[&str]) -> Value {
        json!({"shot_id": id, "scene_id": "S1", "source_beat_ids": [beat], "shot_size": size,
            "camera_move": "static", "camera_angle": "eye", "spatial_intent": {"framed": framed}})
    }

    fn compiled(pipeline: &mut Value) -> Vec<Value> {
        derive(pipeline);
        crate::gate_stages::compile_spatial(pipeline).expect("compile");
        pipeline["shot_list"].as_array().unwrap().clone()
    }

    fn compiled_for_intent(pipeline: &mut Value) -> Vec<Value> {
        derive_for_intent(pipeline);
        crate::gate_stages::compile_spatial(pipeline).expect("compile");
        pipeline["shot_list"].as_array().unwrap().clone()
    }

    #[test]
    fn shots_take_positions_and_walks_from_the_scene() {
        let mut pipeline = episode(json!([
            shot("SH1", "B1", "wide", &[]),
            shot("SH2", "B1", "close", &["a"]),
            shot("SH3", "B2", "wide", &[]),
            shot("SH4", "B2", "medium", &["b"]),
        ]));
        let shots = compiled(&mut pipeline);
        for shot in &shots {
            assert_eq!(
                shot.get("spatial_compile_error"),
                None,
                "{}",
                shot["shot_id"]
            );
        }
        let anchors = |index: usize, end: &str| {
            rows(&shots[index]["spatial_intent"], end)
                .iter()
                .map(|row| text(row, "anchor_id").to_string())
                .collect::<Vec<_>>()
        };
        assert_eq!(anchors(0, "entry_marks"), ["bed", "chair"]);
        assert_eq!(anchors(1, "entry_marks"), ["bed"]);
        assert_eq!(
            shots[1]["spatial_intent"]["entry_marks"][0]["posture"],
            "sit"
        );
        assert_eq!(anchors(2, "entry_marks"), ["bed", "chair"]);
        assert_eq!(anchors(2, "exit_marks"), ["bed", "door"]);
        assert_eq!(anchors(3, "entry_marks"), ["door"]);
    }

    #[test]
    fn a_shot_and_its_reverse_stay_on_one_side_of_the_line() {
        let mut pipeline = episode(json!([
            shot("SH1", "B1", "medium", &["a"]),
            shot("SH2", "B1", "medium", &["b"]),
        ]));
        let shots = compiled(&mut pipeline);
        assert_eq!(
            shots[0]["spatial"]["axis"]["side"],
            shots[1]["spatial"]["axis"]["side"]
        );
        let y = |index: usize| {
            shots[index]["spatial"]["camera"]["start"]["position"]["y"]
                .as_f64()
                .unwrap()
        };
        assert!(y(0) < 0.0 && y(1) < 0.0, "{} {}", y(0), y(1));
    }

    #[test]
    fn a_walking_subject_in_a_static_tight_shot_gets_a_derived_pan_before_lock() {
        let mut pipeline = episode(json!([shot("SH1", "B1", "medium_close", &["b"])]));
        pipeline["scene_spaces"][0]["anchors"]
            .as_array_mut()
            .unwrap()
            .push(mark("far_side", -5.0, -3.0));
        pipeline["scene_artifacts"]["S1"]["staging"]["moves"] = json!([
            {"beat_id": "B1", "character_id": "b", "anchor_id": "far_side"}
        ]);
        // The post-lock derive used by edits preserves the authored move.
        assert_eq!(compiled(&mut pipeline)[0]["camera_move"], "static");
        // The intent settle may derive a pan only before the structural lock.
        let shots = compiled_for_intent(&mut pipeline);
        assert_eq!(shots[0]["spatial_compile_error"], Value::Null);
        assert_eq!(shots[0]["camera_move"], "pan");
        assert_eq!(
            shots[0]["spatial_intent"]["entry_marks"][0]["anchor_id"],
            "chair"
        );
        assert_eq!(
            shots[0]["spatial_intent"]["exit_marks"][0]["anchor_id"],
            "far_side"
        );
        derive_for_intent(&mut pipeline);
        let once = pipeline.clone();
        derive_for_intent(&mut pipeline);
        assert_eq!(pipeline, once);

        // A stationary subject keeps the authored static move.
        let mut still = episode(json!([shot("SH1", "B1", "medium_close", &["b"])]));
        still["scene_artifacts"]["S1"]["staging"]["moves"] = json!([]);
        assert_eq!(compiled(&mut still)[0]["camera_move"], "static");
    }

    #[test]
    fn deriving_twice_adds_no_anchors() {
        let mut pipeline = episode(json!([shot("SH1", "B1", "wide", &[])]));
        derive(&mut pipeline);
        let once = pipeline.clone();
        derive(&mut pipeline);
        assert_eq!(pipeline, once);
    }

    #[test]
    fn a_staged_scene_passes_the_spatial_checks_of_the_intent_gate() {
        let mut pipeline = episode(json!([
            shot("SH1", "B1", "wide", &[]),
            shot("SH2", "B1", "close", &["a"]),
            shot("SH3", "B1", "medium_close", &["b"]),
            shot("SH4", "B2", "wide", &[]),
            shot("SH5", "B2", "medium", &["b", "a"]),
        ]));
        pipeline["entity_registry"] = json!({"characters": [
            {"character_id": "a", "looks": [{"look_id": "la"}]},
            {"character_id": "b", "looks": [{"look_id": "lb"}]},
        ]});
        for (index, row) in pipeline["shot_list"]
            .as_array_mut()
            .unwrap()
            .iter_mut()
            .enumerate()
        {
            row["duration_sec"] = json!(3);
            if index == 1 {
                row["camera_move"] = json!("push_in");
            }
            if index == 3 {
                row["camera_move"] = json!("pan");
            }
        }
        crate::settle::settle(&mut pipeline, "");
        crate::gate_stages::compile_spatial(&mut pipeline).expect("compile");
        let spatial = crate::gate_stages::run_direction_intent_gate(&pipeline, "")
            .findings
            .iter()
            .map(|finding| format!("{finding:?}"))
            .filter(|line| {
                [
                    "spatial", "framing", "axis", "screen", "mark", "anchor", "camera",
                ]
                .iter()
                .any(|word| line.to_lowercase().contains(word))
                    && line.contains("blocker")
            })
            .collect::<Vec<_>>();
        assert!(spatial.is_empty(), "{spatial:#?}");
    }

    #[test]
    fn a_missing_mark_joins_the_set_and_finer_poses_are_accepted() {
        let mut space = json!({"anchors": [mark("bed", 0.0, 0.0)]});
        let staging = json!({"positions": [{"character_id": "a", "anchor_id": "bed", "posture": "crouch"}],
            "moves": [{"beat_id": "B1", "character_id": "a", "anchor_id": "mark_lounge"}]});
        assert_eq!(add_missing_marks(&staging, &mut space), ["mark_lounge"]);
        let artifact = json!({"staging": staging, "analysis": {"beats": [{"beat_id": "B1"}]}});
        assert!(problems(&artifact, &space).is_empty());
        assert_eq!(start_of(&artifact)["a"]["posture"], "stand");
    }

    #[test]
    fn people_face_each_other_and_a_walk_asks_for_video() {
        let mut pipeline = episode(json!([
            shot("SH1", "B1", "medium", &["a", "b"]),
            shot("SH2", "B1", "close", &["a"]),
            shot("SH3", "B2", "wide", &[]),
        ]));
        let shots = compiled(&mut pipeline);
        let heading = |index: usize| {
            shots[0]["spatial"]["entry"][index]["heading"]["x"]
                .as_f64()
                .unwrap()
        };
        assert!(heading(0) > 0.9 && heading(1) < -0.9);
        let tier = |index: usize| crate::previz_handoff::tier(&[&shots[index]]);
        assert_eq!([tier(0), tier(1), tier(2)], ["still", "none", "video"]);
    }

    #[test]
    fn a_position_off_the_set_and_a_missing_person_are_reported() {
        let artifact = json!({
            "breakdown": {"cast_state": [{"character_id": "c"}]},
            "staging": {"positions": [{"character_id": "a", "anchor_id": "roof"}]},
        });
        let found = problems(&artifact, &json!({"anchors": []}));
        assert_eq!(found.len(), 2, "{found:?}");
    }
}
