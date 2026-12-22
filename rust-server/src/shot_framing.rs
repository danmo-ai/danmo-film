//! Makes `shot_size` show on screen. A camera station fixes where the camera
//! looks from; on a tighter size the camera aims at the shot's subject and comes
//! in along that line until the frame holds what the size names. A medium or
//! medium close shot in which several people act holds all of them instead.

use serde_json::{json, Value};

use crate::{gate_stages::head_visible, mark_pose};

/// An authored aim this close to a character, on the ground, names them.
const AIM_REACH: f64 = 0.35;
/// Room above the head, as a share of the frame height below its centre.
const HEAD_AT: f64 = 0.35;
const WIDEST_LENS: f64 = 24.0;
/// Half a body and some air, kept clear beside each head in a group frame.
const SHOULDER: f64 = 0.3;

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
    /// Everyone the frame is built to hold; the subject alone on a single.
    pub framed_ids: Vec<String>,
    /// People who act in a medium shot but do not fit it from its station.
    pub cut_ids: Vec<String>,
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
    let (height, lens_floor) = framing_of(size)?;
    let together = matches!(size, "medium" | "medium_close");
    let candidates = if together {
        performers(shot, entry)
    } else {
        entry.iter().collect()
    };
    let subject = subject(shot, &point(start.get("target")?), &candidates)?;
    let subject_id = text(subject, "character_id").to_string();
    let arrival = arrival_of(subject, exit);
    // A pan authored to something other than a character is kept as written.
    let end_subject = if end.get("target") == start.get("target") {
        arrival
    } else {
        named_by(&point(end.get("target")?), &exit.iter().collect::<Vec<_>>())?
    };
    let shot_move = shot
        .get("camera_move")
        .and_then(Value::as_str)
        .unwrap_or("");
    let locked = shot_move == "static";
    // A pan turns on the spot, so it stays on its station and zooms to size.
    let pans = shot_move == "pan";

    let aspect = number(start, "frame_aspect");
    let sensor = number(start, "sensor_width_mm");
    let authored = number(start, "lens_mm");
    let mut lens = authored.max(lens_floor);
    let aim = centre(subject, height);
    let station = point(start.get("position")?);
    let end_station = point(end.get("position")?);
    let mut cut_ids = Vec::new();
    if together && candidates.len() >= 2 {
        let frame = Lens {
            height,
            length: lens,
            sensor,
            aspect,
        };
        let mut held = candidates.clone();
        while held.len() >= 2 {
            let at = ends(&held, exit, locked);
            if let Some((start, end)) = frame_group(space, pans, frame, [start, end], &at) {
                return Some(Framed {
                    start,
                    end,
                    subject_id,
                    framed_ids: ids_of(held.iter()),
                    cut_ids: ids_of(candidates.iter().filter(|mark| !held.contains(mark))),
                });
            }
            drop_furthest(station, &mut held, subject);
        }
        cut_ids = ids_of(candidates.iter().filter(|mark| **mark != subject));
    }
    let reach = distance(station, aim);
    if reach <= 0.01 {
        return None;
    }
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
    let framed_start = posed(start, along(aim, station, scale), aim, lens);
    let framed_end = posed(end, along(end_aim, end_station, scale), end_aim, lens);
    if locked && !head_visible(&framed_end, mark_pose::head_point(arrival)) {
        return None;
    }
    Some(Framed {
        start: framed_start,
        end: framed_end,
        framed_ids: vec![subject_id.clone()],
        subject_id,
        cut_ids,
    })
}

fn ids_of<'a>(marks: impl Iterator<Item = &'a &'a Value>) -> Vec<String> {
    marks
        .map(|mark| text(mark, "character_id").to_string())
        .collect()
}

/// Where the people stand at each end of the shot. A locked-off camera has to
/// hold wherever anyone starts or finishes.
fn ends<'a>(held: &[&'a Value], exit: &'a [Value], locked: bool) -> [Vec<&'a Value>; 2] {
    let mut first = held.to_vec();
    let mut last = held
        .iter()
        .map(|mark| arrival_of(mark, exit))
        .collect::<Vec<_>>();
    if locked {
        first.append(&mut last);
        last = first.clone();
    }
    [first, last]
}

/// Takes out whoever stands furthest round from the subject, seen from the station.
fn drop_furthest(station: [f64; 3], held: &mut Vec<&Value>, subject: &Value) {
    let bearing = |mark: &Value| {
        let head = mark_pose::head_point(mark);
        (head[0] - station[0]).atan2(head[1] - station[1])
    };
    let apart = |mark: &Value| turn(bearing(subject), bearing(mark)).abs();
    let furthest = (0..held.len())
        .filter(|&index| held[index] != subject)
        .max_by(|&left, &right| apart(held[left]).total_cmp(&apart(held[right])));
    if let Some(furthest) = furthest {
        held.remove(furthest);
    }
}

/// The signed angle from one bearing to another, the short way round.
fn turn(from: f64, to: f64) -> f64 {
    (to - from + std::f64::consts::PI).rem_euclid(std::f64::consts::TAU) - std::f64::consts::PI
}

fn posed(base: &Value, at: [f64; 3], toward: [f64; 3], lens: f64) -> Value {
    let mut pose = base.clone();
    pose["position"] = xyz(at);
    pose["target"] = xyz(toward);
    pose["lens_mm"] = json!(lens);
    pose
}

fn arrival_of<'a>(mark: &'a Value, exit: &'a [Value]) -> &'a Value {
    exit.iter()
        .find(|row| text(row, "character_id") == text(mark, "character_id"))
        .unwrap_or(mark)
}

/// The marked cast the shot gives something to do. Performance is written after
/// the camera is first solved, so until then everyone marked counts.
fn performers<'a>(shot: &Value, marks: &'a [Value]) -> Vec<&'a Value> {
    let acting = shot
        .get("performance")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter(|row| !text(row, "action").trim().is_empty())
        .map(|row| text(row, "character_id"))
        .collect::<Vec<_>>();
    let found = marks
        .iter()
        .filter(|mark| acting.contains(&text(mark, "character_id")))
        .collect::<Vec<_>>();
    if found.is_empty() {
        marks.iter().collect()
    } else {
        found
    }
}

/// The people at one end of a group shot, as seen from that end's station.
struct Group {
    station: [f64; 3],
    /// Ground point that centres them across the frame.
    aim: [f64; 2],
    /// Each head's offset from the aim: across the view, and away from the camera.
    heads: Vec<(f64, f64)>,
    top: f64,
    low: f64,
    floor: f64,
}

impl Group {
    /// Aimed so that this lens holds everyone from as close in as it can. Someone
    /// nearer the camera gets less room across, so the aim leans their way.
    fn seen(station: [f64; 3], marks: &[&Value], lens: &Lens) -> Self {
        let spread = lens.sensor / (2.0 * lens.length);
        let heads = heads_of(marks);
        let mut aim = [0, 1].map(|axis| {
            let (low, high) = span(heads.iter().map(|head| head[axis]));
            (low + high) / 2.0
        });
        // Turning to the new aim shifts what counts as across, so settle it.
        for _ in 0..4 {
            let group = Group::aimed(station, aim, marks);
            let across = |side: f64| {
                group
                    .heads
                    .iter()
                    .map(move |(across, away)| side * across + SHOULDER - spread * away)
            };
            let shift = (span(across(1.0)).1 - span(across(-1.0)).1) / 2.0;
            let right = group.right();
            aim = [0, 1].map(|axis| aim[axis] + right[axis] * shift);
        }
        Group::aimed(station, aim, marks)
    }

    /// Centred by angle from the station itself, where someone close by takes up
    /// far more of the view than someone across the room.
    fn faced(station: [f64; 3], marks: &[&Value]) -> Self {
        let heads = heads_of(marks);
        let bearing = |x: f64, y: f64| (x - station[0]).atan2(y - station[1]);
        let count = heads.len() as f64;
        let middle = bearing(
            heads.iter().map(|head| head[0]).sum::<f64>() / count,
            heads.iter().map(|head| head[1]).sum::<f64>() / count,
        );
        let (low, high) = span(heads.iter().flat_map(|head| {
            let off = turn(middle, bearing(head[0], head[1]));
            let width = (SHOULDER / (head[0] - station[0]).hypot(head[1] - station[1])).atan();
            [off - width, off + width]
        }));
        let facing = middle + (low + high) / 2.0;
        let forward = [facing.sin(), facing.cos()];
        let (near, far) =
            span(heads.iter().map(|head| {
                (head[0] - station[0]) * forward[0] + (head[1] - station[1]) * forward[1]
            }));
        let reach = ((near + far) / 2.0).max(0.5);
        let aim = [0, 1].map(|axis| station[axis] + forward[axis] * reach);
        Group::aimed(station, aim, marks)
    }

    fn aimed(station: [f64; 3], aim: [f64; 2], marks: &[&Value]) -> Self {
        let heads = heads_of(marks);
        let (low, top) = span(heads.iter().map(|head| head[2]));
        let floor = span(marks.iter().map(|mark| number(&mark["position"], "z"))).0;
        let mut group = Group {
            station,
            aim,
            heads: Vec::new(),
            top,
            low,
            floor,
        };
        let right = group.right();
        group.heads = heads
            .iter()
            .map(|head| {
                let to = [head[0] - aim[0], head[1] - aim[1]];
                (
                    to[0] * right[0] + to[1] * right[1],
                    to[1] * right[0] - to[0] * right[1],
                )
            })
            .collect();
        group
    }

    /// The ground direction to the right of the view from the station to the aim.
    fn right(&self) -> [f64; 2] {
        let away = [self.aim[0] - self.station[0], self.aim[1] - self.station[1]];
        let length = away[0].hypot(away[1]).max(0.01);
        [away[1] / length, -away[0] / length]
    }

    fn reach(&self) -> f64 {
        (self.aim[0] - self.station[0])
            .hypot(self.aim[1] - self.station[1])
            .max(0.01)
    }

    /// The least height the frame needs: the size's own, or enough for a seated
    /// head under a standing one.
    fn height(&self, lens: &Lens) -> f64 {
        lens.height.max((self.top - self.low) * 2.0)
    }

    /// Distance back from the aim at which the lens holds the height and everyone.
    fn distance(&self, lens: &Lens) -> f64 {
        let tall = self.height(lens) * lens.length * lens.aspect / lens.sensor;
        self.heads.iter().fold(tall, |far, (across, away)| {
            far.max((across.abs() + SHOULDER) * 2.0 * lens.length / lens.sensor - away)
        })
    }

    /// The longest lens that holds the height and everyone from the station.
    fn zoom(&self, lens: &Lens) -> f64 {
        let reach = self.reach();
        let tall = reach * lens.sensor / (self.height(lens) * lens.aspect);
        self.heads.iter().fold(tall, |long, (across, away)| {
            long.min((reach + away) * lens.sensor / (2.0 * (across.abs() + SHOULDER)))
        })
    }

    /// Where to aim a frame this tall: heads near the top, but never below the
    /// middle of the bodies once the frame is wide enough to hold them.
    fn target(&self, frame: f64) -> [f64; 3] {
        let z = (self.top - frame * HEAD_AT).max((self.top + self.floor) / 2.0);
        [self.aim[0], self.aim[1], z]
    }
}

fn heads_of(marks: &[&Value]) -> Vec<[f64; 3]> {
    marks
        .iter()
        .map(|mark| mark_pose::head_point(mark))
        .collect()
}

fn span(values: impl Iterator<Item = f64>) -> (f64, f64) {
    values.fold((f64::MAX, f64::MIN), |(low, high), value| {
        (low.min(value), high.max(value))
    })
}

/// The size's height and lens, on this sensor and aspect.
#[derive(Clone, Copy)]
struct Lens {
    height: f64,
    length: f64,
    sensor: f64,
    aspect: f64,
}

/// Comes in along both stations' lines only as far as everyone still fits. When
/// that is no closer than the station, turns and zooms on it, and when even the
/// widest lens is too long there, backs away along the same line. `None` when a
/// pan cannot hold them from its station, or backing away ends inside a prop.
fn frame_group(
    space: &Value,
    pans: bool,
    mut lens: Lens,
    base: [&Value; 2],
    at: &[Vec<&Value>; 2],
) -> Option<(Value, Value)> {
    let stations = base.map(|pose| point(&pose["position"]));
    let seen = |lens: &Lens| [0, 1].map(|end| Group::seen(stations[end], &at[end], lens));
    let mut ends = seen(&lens);
    let place = |end: &Group, scale: f64, lens: &Lens| {
        let frame = end.reach() * scale * lens.sensor / (lens.length * lens.aspect);
        let target = end.target(frame);
        (along(target, end.station, scale), target)
    };
    let needed = |ends: &[Group; 2], lens: &Lens| {
        ends.iter()
            .map(|end| end.distance(lens) / end.reach())
            .fold(0.0, f64::max)
    };
    let blocked = |ends: &[Group; 2], scale: f64, lens: &Lens| {
        ends.iter()
            .any(|end| inside_set(space, place(end, scale, lens).0))
    };
    let mut scale = needed(&ends, &lens);
    if pans || scale >= 1.0 || blocked(&ends, scale, &lens) {
        let faced = [0, 1].map(|end| Group::faced(stations[end], &at[end]));
        let zoom = faced
            .iter()
            .map(|end| end.zoom(&lens))
            .fold(f64::MAX, f64::min)
            .floor();
        if zoom >= WIDEST_LENS {
            (ends, scale, lens.length) = (faced, 1.0, zoom);
        } else {
            lens.length = WIDEST_LENS;
            ends = seen(&lens);
            scale = needed(&ends, &lens).max(1.0);
            if pans || blocked(&ends, scale, &lens) {
                return None;
            }
        }
    }
    lens.length = lens.length.round();
    let [start, end] = [0, 1].map(|index| {
        let (at, toward) = place(&ends[index], scale, &lens);
        posed(base[index], at, toward, lens.length)
    });
    Some((start, end))
}

/// Whom the shot is about: the character the authored aim is on, else the one
/// speaking on camera, else the one nearest the middle of the authored frame.
fn subject<'a>(shot: &Value, aim: &[f64; 3], marks: &[&'a Value]) -> Option<&'a Value> {
    let speaker = shot
        .get("dialogue_lines")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter(|line| text(line, "visibility") != "off_camera")
        .find_map(|line| {
            let id = text(line, "speaker_id");
            marks
                .iter()
                .copied()
                .find(|mark| text(mark, "character_id") == id)
        });
    named_by(aim, marks).or(speaker).or_else(|| {
        marks
            .iter()
            .copied()
            .min_by(|left, right| ground(left, aim).total_cmp(&ground(right, aim)))
    })
}

fn named_by<'a>(aim: &[f64; 3], marks: &[&'a Value]) -> Option<&'a Value> {
    marks
        .iter()
        .copied()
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
            let mut alone = shot(size);
            alone["performance"] = json!([{"character_id": "b", "action": "抬头"}]);
            let framed = run(&alone, &pose(-4.0, 0.8), &marks, &marks).expect(size);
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
    fn a_medium_shot_holds_everyone_who_acts_and_a_close_up_does_not() {
        let marks = [mark("a", -0.5), mark("b", 0.5)];
        for size in ["medium", "medium_close"] {
            let framed = run(&shot(size), &pose(-4.0, 0.0), &marks, &marks).expect(size);
            assert_eq!(framed.framed_ids, ["a", "b"]);
            for mark in &marks {
                assert!(head_visible(&framed.start, mark_pose::head_point(mark)));
            }
            // 1 m apart plus shoulders is 1.6 m across, so 2.84 m tall on 9:16.
            assert!((framed_height(&framed.start) - 2.84).abs() < 0.06, "{size}");
        }
        let close = run(&shot("close"), &pose(-4.0, 0.5), &marks, &marks).expect("close");
        assert_eq!(close.framed_ids, ["b"]);
        assert!(!head_visible(
            &close.start,
            mark_pose::head_point(&marks[0])
        ));
    }

    #[test]
    fn a_silent_listener_does_not_widen_the_shot() {
        let marks = [mark("a", -0.8), mark("b", 0.8)];
        let mut speaking = shot("medium_close");
        speaking["performance"] = json!([
            {"character_id": "a", "action": "开口"},
            {"character_id": "b", "action": " "}
        ]);
        // The aim is on the listener, and the shot is still about who acts.
        let framed = run(&speaking, &pose(-4.0, 0.8), &marks, &marks).expect("framed");
        assert_eq!(framed.framed_ids, ["a"]);
        assert!((framed_height(&framed.start) - 0.95).abs() < 0.02);
    }

    #[test]
    fn a_locked_group_holds_where_each_of_them_starts_and_ends() {
        let entry = [mark("a", -0.5), mark("b", 0.5)];
        let exit = [mark("a", -0.5), mark("b", 1.6)];
        let framed = run(&shot("medium"), &pose(-4.0, 0.0), &entry, &exit).expect("framed");
        assert_eq!(framed.start, framed.end);
        for mark in entry.iter().chain(&exit) {
            assert!(head_visible(&framed.start, mark_pose::head_point(mark)));
        }
    }

    #[test]
    fn a_group_too_wide_for_the_station_backs_the_camera_off_or_cuts_on_a_pan() {
        let mut beside = mark("c", -3.0);
        beside["position"]["y"] = json!(-3.8);
        let marks = [mark("a", -2.2), mark("b", 0.0), beside];
        let mut held = shot("medium");
        held["dialogue_lines"] = json!([{"speaker_id": "a", "visibility": "on_camera"}]);
        let station = pose(-4.0, 5.0);
        let framed = run(&held, &station, &marks, &marks).expect("framed");
        assert_eq!(framed.framed_ids, ["a", "b", "c"]);
        assert!(number(&framed.start["position"], "y") < -4.0);
        assert_eq!(number(&framed.start, "lens_mm"), WIDEST_LENS);
        for mark in &marks {
            assert!(head_visible(&framed.start, mark_pose::head_point(mark)));
        }

        held["camera_move"] = json!("pan");
        let framed = run(&held, &station, &marks, &marks).expect("framed");
        assert_eq!(framed.framed_ids, ["a", "b"]);
        assert_eq!(framed.cut_ids, ["c"]);
        assert_eq!(framed.start["position"], station["position"]);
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
