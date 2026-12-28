//! Makes `shot_size` show on screen. A camera station fixes where the camera
//! looks from; on a tighter size the camera aims at the shot's subject and comes
//! in along that line until the frame holds what the size names.

use serde_json::{json, Value};

use crate::{gate_stages::head_visible, mark_pose};

/// An authored aim this close to a character, on the ground, names them.
const AIM_REACH: f64 = 0.35;
/// Room above the head, as a share of the frame height below its centre.
const HEAD_AT: f64 = 0.35;
const WIDEST_LENS: f64 = 24.0;

/// Metres of the subject the frame holds top to bottom, and the shortest lens
/// that keeps a face that large from distorting.
fn framing_of(size: &str) -> Option<(f64, f64)> {
    match size {
        "medium" => Some((1.3, 60.0)),
        "medium_close" => Some((0.95, 75.0)),
        "close" => Some((0.68, 90.0)),
        "extreme_close" => Some((0.42, 110.0)),
        _ => None,
    }
}

pub struct Framed {
    pub start: Value,
    pub end: Value,
    pub subject_id: String,
}

/// Whether a compiled camera pose actually holds what `shot_size` names.
/// Wide, insert and empty sizes have no tight-frame height. The 25% headroom
/// allows for a pan that sizes between a nearer start and a farther arrival.
pub(crate) fn holds_size(size: &str, pose: &Value) -> bool {
    let Some((height, _)) = framing_of(size) else {
        return true;
    };
    let lens = number(pose, "lens_mm");
    let aspect = number(pose, "frame_aspect");
    if lens <= 0.0 || aspect <= 0.0 {
        return false;
    }
    let sensor = number(pose, "sensor_width_mm").max(1.0);
    let reach = distance(point(&pose["position"]), point(&pose["target"]));
    reach * sensor / (lens * aspect) <= height * 1.25
}

/// The poses that frame the subject at the shot's size, or `None` to keep the
/// authored ones: wide and insert sizes, shots without cast, and a locked-off
/// camera whose subject would walk out of the tighter frame.
pub fn reframe(
    shot: &Value,
    space: &Value,
    start: &Value,
    end: &Value,
    entry: &[Value],
    exit: &[Value],
) -> Option<Framed> {
    let size = shot.get("shot_size").and_then(Value::as_str)?;
    // A handoff must keep the two-person frame chosen by staging.
    if !shot["prop_transfer"].is_null() {
        return None;
    }
    let (height, lens_floor) = framing_of(size)?;
    let subject = subject(shot, &point(start.get("target")?), entry)?;
    let subject_id = text(subject, "character_id").to_string();
    let arrival = exit
        .iter()
        .find(|mark| text(mark, "character_id") == subject_id)
        .unwrap_or(subject);
    // A pan authored to something other than a character is kept as written.
    let end_subject = if end.get("target") == start.get("target") {
        arrival
    } else {
        named_by(&point(end.get("target")?), exit)?
    };

    let aspect = number(start, "frame_aspect");
    let sensor = number(start, "sensor_width_mm");
    let authored = number(start, "lens_mm");
    let mut lens = authored.max(lens_floor);
    let aim = centre(subject, height);
    let station = point(start.get("position")?);
    let reach = distance(station, aim);
    if reach <= 0.01 {
        return None;
    }
    let shot_move = shot
        .get("camera_move")
        .and_then(Value::as_str)
        .unwrap_or("");
    let locked = shot_move == "static";
    // A pan turns on the spot, so it stays on its station and zooms to size.
    let pans = shot_move == "pan";
    let end_station = point(end.get("position")?);
    // Distance at which `lens` holds `height`, and the lens that holds it from the station.
    let wanted = height * lens * aspect / sensor;
    let zoom = |reach: f64| (reach * sensor / (height * aspect)).max(WIDEST_LENS);
    let mut scale = wanted / reach;
    if pans {
        scale = 1.0;
        // Sized where the subject is closest, so the walk never crops them tighter.
        lens = zoom(reach).min(zoom(distance(station, centre(end_subject, height))));
    } else if scale >= 1.0 || inside_set(space, along(aim, station, scale)) {
        scale = 1.0;
        lens = zoom(reach);
    }
    let lens = lens.round();
    // A push or pull changes how much the end frame holds, so the head is placed
    // for that frame, not the opening one.
    let end_aim = if locked {
        aim
    } else {
        let away = distance(end_station, centre(end_subject, height)) * scale;
        centre(end_subject, away * sensor / (lens * aspect))
    };
    let pose = |base: &Value, at: [f64; 3], toward: [f64; 3]| {
        let mut pose = base.clone();
        pose["position"] = xyz(at);
        pose["target"] = xyz(toward);
        pose["lens_mm"] = json!(lens);
        pose
    };
    let framed_start = pose(start, along(aim, station, scale), aim);
    let framed_end = pose(end, along(end_aim, end_station, scale), end_aim);
    if locked && !head_visible(&framed_end, mark_pose::head_point(arrival)) {
        return None;
    }
    Some(Framed {
        start: framed_start,
        end: framed_end,
        subject_id,
    })
}

/// Whom the shot is about: the character the authored aim is on, else the one
/// speaking on camera, else the one nearest the middle of the authored frame.
fn subject<'a>(shot: &Value, aim: &[f64; 3], marks: &'a [Value]) -> Option<&'a Value> {
    let speaker = shot
        .get("dialogue_lines")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter(|line| text(line, "visibility") != "off_camera")
        .find_map(|line| {
            let id = text(line, "speaker_id");
            marks.iter().find(|mark| text(mark, "character_id") == id)
        });
    named_by(aim, marks).or(speaker).or_else(|| {
        marks
            .iter()
            .min_by(|left, right| ground(left, aim).total_cmp(&ground(right, aim)))
    })
}

fn named_by<'a>(aim: &[f64; 3], marks: &'a [Value]) -> Option<&'a Value> {
    marks
        .iter()
        .filter(|mark| ground(mark, aim) <= AIM_REACH)
        .min_by(|left, right| ground(left, aim).total_cmp(&ground(right, aim)))
}

fn ground(mark: &Value, aim: &[f64; 3]) -> f64 {
    let head = mark_pose::head_point(mark);
    (head[0] - aim[0]).hypot(head[1] - aim[1])
}

/// The middle of the frame for this subject. A lying head is centred; an upright
/// one sits near the top with the body running down.
fn centre(mark: &Value, height: f64) -> [f64; 3] {
    let mut head = mark_pose::head_point(mark);
    if text(mark, "posture") != "lie" {
        head[2] -= height * HEAD_AT;
    }
    head
}

fn inside_set(space: &Value, at: [f64; 3]) -> bool {
    space
        .get("entities")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter(|entity| text(entity, "kind") != "wall")
        .any(|entity| mark_pose::contains(entity, at))
}

fn along(from: [f64; 3], toward: [f64; 3], share: f64) -> [f64; 3] {
    [0, 1, 2].map(|axis| from[axis] + (toward[axis] - from[axis]) * share)
}

fn distance(left: [f64; 3], right: [f64; 3]) -> f64 {
    [0, 1, 2]
        .map(|axis| (left[axis] - right[axis]).powi(2))
        .iter()
        .sum::<f64>()
        .sqrt()
}

fn point(value: &Value) -> [f64; 3] {
    ["x", "y", "z"].map(|axis| number(value, axis))
}

fn xyz(at: [f64; 3]) -> Value {
    let round = |value: f64| (value * 1000.0).round() / 1000.0;
    json!({"x": round(at[0]), "y": round(at[1]), "z": round(at[2])})
}

fn number(value: &Value, key: &str) -> f64 {
    value.get(key).and_then(Value::as_f64).unwrap_or(0.0)
}

fn text<'a>(value: &'a Value, key: &str) -> &'a str {
    value.get(key).and_then(Value::as_str).unwrap_or("")
}

#[cfg(test)]
mod tests {
    use super::*;

    fn mark(id: &str, x: f64) -> Value {
        json!({"character_id": id, "position": {"x": x, "y": 0.0, "z": 0.0}})
    }

    fn pose(y: f64, aim_x: f64) -> Value {
        json!({"position": {"x": 0.0, "y": y, "z": 1.5}, "target": {"x": aim_x, "y": 0.0, "z": 1.4},
            "lens_mm": 35.0, "sensor_width_mm": 36, "frame_aspect": 0.5625})
    }

    fn framed_height(pose: &Value) -> f64 {
        let away = distance(point(&pose["position"]), point(&pose["target"]));
        away * 36.0 / (number(pose, "lens_mm") * 0.5625)
    }

    fn shot(size: &str) -> Value {
        json!({"shot_size": size, "camera_move": "static"})
    }

    fn run(shot: &Value, start: &Value, entry: &[Value], exit: &[Value]) -> Option<Framed> {
        reframe(shot, &json!({}), start, start, entry, exit)
    }

    #[test]
    fn each_tight_size_holds_its_own_height_of_the_subject() {
        let marks = [mark("a", -0.8), mark("b", 0.8)];
        for (size, height) in [("medium", 1.3), ("medium_close", 0.95), ("close", 0.68)] {
            let framed = run(&shot(size), &pose(-4.0, 0.8), &marks, &marks).expect(size);
            assert_eq!(framed.subject_id, "b");
            assert!(
                (framed_height(&framed.start) - height).abs() < 0.02,
                "{size}"
            );
            assert!(head_visible(
                &framed.start,
                mark_pose::head_point(&marks[1])
            ));
            // The camera comes in; it stays on the same side of the pair.
            assert!(number(&framed.start["position"], "y") > -4.0);
            assert!(number(&framed.start["position"], "y") < 0.0);
        }
        assert!(run(&shot("wide"), &pose(-4.0, 0.8), &marks, &marks).is_none());
    }

    #[test]
    fn the_speaker_is_the_subject_when_the_aim_names_nobody() {
        let marks = [mark("a", -0.8), mark("b", 0.8)];
        let mut spoken = shot("close");
        spoken["dialogue_lines"] = json!([{"speaker_id": "b", "visibility": "on_camera"}]);
        let framed = run(&spoken, &pose(-4.0, -0.1), &marks, &marks).expect("framed");
        assert_eq!(framed.subject_id, "b");
    }

    #[test]
    fn a_pan_turns_on_its_station_and_keeps_the_walker() {
        for others in [vec![], vec![mark("b", -0.6)]] {
            let entry = [vec![mark("a", 0.0)], others.clone()].concat();
            let exit = [vec![mark("a", 2.0)], others].concat();
            let mut panning = shot("medium");
            panning["camera_move"] = json!("pan");
            let framed = run(&panning, &pose(-4.0, 0.0), &entry, &exit).expect("framed");
            assert_eq!(framed.start["position"], pose(-4.0, 0.0)["position"]);
            assert_eq!(framed.end["position"], framed.start["position"]);
            assert_ne!(framed.end["target"], framed.start["target"]);
            assert!(head_visible(
                &framed.start,
                mark_pose::head_point(&entry[0])
            ));
            assert!(head_visible(&framed.end, mark_pose::head_point(&exit[0])));
        }
    }

    #[test]
    fn a_locked_camera_keeps_its_framing_when_the_subject_would_leave() {
        let entry = [mark("a", 0.0)];
        let exit = [mark("a", 2.0)];
        assert!(run(&shot("close"), &pose(-4.0, 0.0), &entry, &exit).is_none());
        let mut panning = shot("close");
        panning["camera_move"] = json!("pan");
        let framed = run(&panning, &pose(-4.0, 0.0), &entry, &exit).expect("follows");
        assert_eq!(framed.end["target"]["x"], 2.0);
        assert!(head_visible(&framed.end, mark_pose::head_point(&exit[0])));
    }

    #[test]
    fn a_push_in_keeps_the_head_in_its_smaller_end_frame() {
        let marks = [mark("a", 0.0)];
        let mut pushing = shot("medium");
        pushing["camera_move"] = json!("push_in");
        let framed = reframe(
            &pushing,
            &json!({}),
            &pose(-4.0, 0.0),
            &pose(-2.0, 0.0),
            &marks,
            &marks,
        )
        .expect("framed");
        assert!(framed_height(&framed.end) < framed_height(&framed.start) * 0.6);
        assert!(head_visible(&framed.end, mark_pose::head_point(&marks[0])));
    }

    #[test]
    fn a_camera_that_would_end_up_in_furniture_zooms_instead() {
        let space = json!({"entities": [{"kind": "prop", "position": {"x": 0.0, "y": -0.9, "z": 0.0},
            "dimensions": {"x": 1.0, "y": 0.6, "z": 2.0}}]});
        let marks = [mark("a", 0.0)];
        let framed = reframe(
            &shot("close"),
            &space,
            &pose(-4.0, 0.0),
            &pose(-4.0, 0.0),
            &marks,
            &marks,
        )
        .expect("framed");
        assert_eq!(number(&framed.start["position"], "y"), -4.0);
        assert!((framed_height(&framed.start) - 0.68).abs() < 0.02);
    }
}
