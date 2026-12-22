//! Repairs the server can do by arithmetic and geometry, applied to shot intent
//! before its gate so model calls are only spent on authoring mistakes.

use serde_json::{json, Value};

use crate::gate_stages::{
    anchors_of_kind, compile_shot, crosses_the_line, excerpt_matches, speech_need, turn_shots,
};

const MAX_SHOT_SEC: f64 = 20.0;
const MIN_SHOT_SEC: f64 = 1.0;
const FIRST_TURN_SEC: f64 = 3.0;
const TURN_GAP_SEC: f64 = 30.0;

pub fn settle(pipeline: &mut Value, script: &str) {
    lock_spaces(pipeline);
    quote_excerpts(pipeline, script);
    fit_durations(pipeline);
    solve_cameras(pipeline);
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
    if target > 0.0 {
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
    let authored_lens = intent
        .get("lens_mm")
        .and_then(Value::as_f64)
        .unwrap_or(35.0);
    let mut lenses = vec![authored_lens];
    lenses.extend(LENSES.into_iter().filter(|lens| *lens < authored_lens));
    let (normal, wide): (Vec<f64>, Vec<f64>) = lenses
        .into_iter()
        .partition(|lens| *lens >= NORMAL_LENS.min(authored_lens));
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
    let spaces = pipeline.get("scene_spaces").cloned().unwrap_or_default();
    let mut previous: Option<Value> = None;
    for shot in shots_mut(pipeline) {
        let space = spaces.as_array().into_iter().flatten().find(|row| {
            text(row, "space_id")
                == shot
                    .pointer("/spatial_intent/space_id")
                    .and_then(Value::as_str)
                    .unwrap_or("")
        });
        let Some(space) = space else {
            previous = None;
            continue;
        };
        let holds = |candidate: &Value| {
            previous
                .as_ref()
                .is_none_or(|before| !crosses_the_line(before, candidate))
        };
        let current = compiled(shot, &spaces);
        if !current.as_ref().is_some_and(&holds) {
            let better = |candidates: Vec<Value>| {
                candidates.into_iter().find_map(|candidate| {
                    let done = compiled(&candidate, &spaces).filter(&holds)?;
                    Some((candidate, done))
                })
            };
            let mut found = better(setups(shot, space));
            if found.is_none() && current.is_none() {
                found = better(locked_off(shot, space));
            }
            if let Some((candidate, done)) = found {
                *shot = candidate;
                previous = Some(done);
                continue;
            }
        }
        previous = current;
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
