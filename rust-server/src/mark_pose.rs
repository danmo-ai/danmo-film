//! How a character mark sits in the set: posture, what holds it up, and which way
//! it faces. The framing gate, the white-model prompt and the renderer read these.

use serde_json::{json, Value};

/// A supporting surface is a bed or a seat, not a cabinet top or a door.
const MAX_SUPPORT_HEIGHT: f64 = 1.2;
const CHAIR_SEAT_HEIGHT: f64 = 0.45;
/// An entity has no furniture kind, so the last word of its name is what tells a
/// bed or a seat from anything else low enough to sit on.
const SUPPORT_NOUNS: &[&str] = &[
    "床", "床铺", "上铺", "下铺", "地铺", "通铺", "铺位", "床垫", "榻", "炕", "草席", "凉席",
    "担架", "椅", "凳", "沙发", "座位", "座椅", "后座", "长座", "马扎", "蒲团", "石墩", "木墩",
    "树墩", "阶",
];
const SUPPORT_WORDS: &[&str] = &[
    "bed",
    "bunk",
    "cot",
    "stretcher",
    "mattress",
    "chair",
    "armchair",
    "seat",
    "stool",
    "bench",
    "sofa",
    "couch",
];
/// Machine tools and river beds are written with the same word as a bed.
const NOT_BEDS: &[&str] = &[
    "车床", "机床", "铣床", "刨床", "磨床", "钻床", "冲床", "河床", "矿床",
];

fn is_bed_or_seat(name: &str) -> bool {
    let name = name.split(['（', '(']).next().unwrap_or_default();
    let name = name
        .trim_end_matches(|c: char| {
            c.is_whitespace()
                || c.is_ascii_digit()
                || c.is_ascii_uppercase()
                || "一二三四五六七八九十甲乙丙丁号子-_".contains(c)
        })
        .to_lowercase();
    let last_word = name
        .rsplit(|c: char| !c.is_ascii_alphabetic())
        .next()
        .unwrap_or_default();
    SUPPORT_WORDS.contains(&last_word)
        || (SUPPORT_NOUNS.iter().any(|noun| name.ends_with(noun))
            && !NOT_BEDS.iter().any(|other| name.ends_with(other)))
}

pub fn posture_of(mark: &Value) -> Result<&'static str, String> {
    match mark.get("posture").and_then(Value::as_str).unwrap_or("") {
        "" | "stand" => Ok("stand"),
        "sit" => Ok("sit"),
        "lie" => Ok("lie"),
        other => Err(format!("posture must be stand, sit or lie, not {other}")),
    }
}

/// Adds `posture`, `support_z`, `support_name` and `heading` to a compiled mark.
/// `marks` are the authored marks of the same moment, used to look at another character.
pub fn pose_mark(
    compiled: &mut Value,
    authored: &Value,
    space: &Value,
    marks: &[Value],
    camera: &Value,
) -> Result<(), String> {
    let posture = posture_of(authored)?;
    let position = plane(&compiled["position"]);
    let floor = number(&compiled["position"], "z");
    let support = if posture == "stand" {
        None
    } else {
        support_under(space, position)
    };
    let support_z = match (posture, support) {
        ("stand", _) => floor,
        (_, Some(entity)) => floor.max(top(entity)),
        ("sit", None) => floor + CHAIR_SEAT_HEIGHT,
        _ => floor,
    };
    let gaze = authored
        .get("gaze_ref")
        .and_then(Value::as_str)
        .and_then(|reference| gaze_point(space, marks, reference));
    let toward = gaze.unwrap_or_else(|| plane(camera));
    let mut heading = direction(position, toward);
    // A lying body follows the bed, head towards what it looks at or away from camera.
    if let (true, Some(entity)) = (posture == "lie", support) {
        let dims = &entity["dimensions"];
        let (sin, cos) = number(entity, "yaw_deg").to_radians().sin_cos();
        let along = if number(dims, "x") > number(dims, "y") {
            [cos, sin]
        } else {
            [-sin, cos]
        };
        let wanted = gaze.map_or_else(
            || direction(plane(camera), position),
            |point| direction(position, point),
        );
        let sign = if along[0] * wanted[0] + along[1] * wanted[1] < 0.0 {
            -1.0
        } else {
            1.0
        };
        heading = [along[0] * sign, along[1] * sign];
    }
    compiled["posture"] = json!(posture);
    compiled["support_z"] = json!(support_z);
    compiled["support_name"] = json!(support
        .and_then(|entity| entity.get("name"))
        .and_then(Value::as_str)
        .unwrap_or(""));
    compiled["heading"] = json!({"x": heading[0], "y": heading[1]});
    Ok(())
}

/// Where the head is, for framing.
pub fn head_point(mark: &Value) -> [f64; 3] {
    let position = plane(&mark["position"]);
    let floor = number(&mark["position"], "z");
    let support = mark
        .get("support_z")
        .and_then(Value::as_f64)
        .unwrap_or(floor);
    match mark.get("posture").and_then(Value::as_str) {
        Some("sit") => [position[0], position[1], support + 0.85],
        Some("lie") => [
            position[0] + number(&mark["heading"], "x") * 0.75,
            position[1] + number(&mark["heading"], "y") * 0.75,
            support + 0.3,
        ],
        _ => [position[0], position[1], floor + 1.75],
    }
}

fn gaze_point(space: &Value, marks: &[Value], reference: &str) -> Option<[f64; 2]> {
    let reference = reference.strip_prefix("character:").unwrap_or(reference);
    if reference.is_empty() {
        return None;
    }
    let anchor_id = marks
        .iter()
        .find(|mark| mark.get("character_id").and_then(Value::as_str) == Some(reference))
        .and_then(|mark| mark.get("anchor_id").and_then(Value::as_str))
        .unwrap_or(reference);
    row(space, "anchors", "anchor_id", anchor_id)
        .or_else(|| row(space, "entities", "entity_id", reference))
        .map(|row| plane(&row["position"]))
}

fn support_under(space: &Value, position: [f64; 2]) -> Option<&Value> {
    space
        .get("entities")
        .and_then(Value::as_array)?
        .iter()
        .filter(|entity| {
            entity.get("kind").and_then(Value::as_str) != Some("wall")
                && entity
                    .get("name")
                    .and_then(Value::as_str)
                    .is_some_and(is_bed_or_seat)
                && top(entity) <= MAX_SUPPORT_HEIGHT
                && covers(entity, position)
        })
        .max_by(|left, right| top(left).total_cmp(&top(right)))
}

/// Whether a point is within the entity's volume.
pub fn contains(entity: &Value, at: [f64; 3]) -> bool {
    covers(entity, [at[0], at[1]])
        && at[2] >= number(&entity["position"], "z")
        && at[2] <= top(entity)
}

/// Whether a ground point is inside the entity's footprint, rotation included.
fn covers(entity: &Value, position: [f64; 2]) -> bool {
    let center = plane(&entity["position"]);
    let (sin, cos) = (-number(entity, "yaw_deg")).to_radians().sin_cos();
    let (dx, dy) = (position[0] - center[0], position[1] - center[1]);
    let dims = &entity["dimensions"];
    (dx * cos - dy * sin).abs() <= number(dims, "x") / 2.0
        && (dx * sin + dy * cos).abs() <= number(dims, "y") / 2.0
}

fn row<'a>(space: &'a Value, collection: &str, key: &str, id: &str) -> Option<&'a Value> {
    space
        .get(collection)
        .and_then(Value::as_array)?
        .iter()
        .find(|row| row.get(key).and_then(Value::as_str) == Some(id))
}

fn top(entity: &Value) -> f64 {
    number(&entity["position"], "z") + number(&entity["dimensions"], "z")
}

fn direction(from: [f64; 2], to: [f64; 2]) -> [f64; 2] {
    let delta = [to[0] - from[0], to[1] - from[1]];
    let length = (delta[0] * delta[0] + delta[1] * delta[1]).sqrt();
    if length <= 1e-6 {
        [0.0, -1.0]
    } else {
        [delta[0] / length, delta[1] / length]
    }
}

fn plane(value: &Value) -> [f64; 2] {
    [number(value, "x"), number(value, "y")]
}

fn number(value: &Value, key: &str) -> f64 {
    value.get(key).and_then(Value::as_f64).unwrap_or(0.0)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn space() -> Value {
        json!({
            "entities": [
                {"entity_id": "bed", "name": "病床", "kind": "prop", "position": {"x": 0.0, "y": 0.0, "z": 0.0}, "dimensions": {"x": 1.0, "y": 2.0, "z": 0.55}},
                {"entity_id": "door", "kind": "prop", "position": {"x": 3.0, "y": 0.0, "z": 0.0}, "dimensions": {"x": 0.9, "y": 0.1, "z": 2.1}}
            ],
            "anchors": [{"anchor_id": "mark_far", "position": {"x": 0.0, "y": 5.0, "z": 0.0}}]
        })
    }

    fn posed(authored: Value) -> Value {
        let mut compiled = json!({"position": {"x": 0.0, "y": 0.0, "z": 0.0}});
        let camera = json!({"x": 0.0, "y": -4.0, "z": 1.5});
        pose_mark(&mut compiled, &authored, &space(), &[], &camera).unwrap();
        compiled
    }

    #[test]
    fn sitting_and_lying_rest_on_the_bed_under_the_mark() {
        let sit = posed(json!({"posture": "sit", "gaze_ref": "door"}));
        assert_eq!(sit["support_z"], 0.55);
        assert_eq!(sit["support_name"], "病床");
        assert_eq!(sit["heading"], json!({"x": 1.0, "y": 0.0}));
        assert_eq!(head_point(&sit), [0.0, 0.0, 0.55 + 0.85]);

        let lie = posed(json!({"posture": "lie"}));
        assert_eq!(lie["heading"], json!({"x": 0.0, "y": 1.0}));
        assert_eq!(head_point(&lie)[1], 0.75);
    }

    #[test]
    fn a_turned_bed_moves_its_footprint_and_long_axis() {
        let bed = json!({"entity_id": "bed", "name": "床", "position": {"x": 0.0, "y": 0.0, "z": 0.0}, "dimensions": {"x": 1.0, "y": 2.0, "z": 0.55}, "yaw_deg": 90.0});
        assert!(covers(&bed, [0.9, 0.0]));
        assert!(!covers(&bed, [0.0, 0.9]));
        let space = json!({"entities": [bed]});
        let mut compiled = json!({"position": {"x": 0.9, "y": 0.0, "z": 0.0}});
        let camera = json!({"x": 0.0, "y": -4.0, "z": 1.5});
        pose_mark(
            &mut compiled,
            &json!({"posture": "lie"}),
            &space,
            &[],
            &camera,
        )
        .unwrap();
        assert_eq!(compiled["support_z"], 0.55);
        assert!(compiled["heading"]["x"].as_f64().unwrap().abs() > 0.99);
    }

    #[test]
    fn only_a_bed_or_a_seat_holds_the_body() {
        for name in [
            "病床",
            "下铺",
            "长条木椅二",
            "椅子",
            "琴凳",
            "沙发",
            "河堤石阶",
            "候船亭长椅（旧）",
            "Sofa",
            "park bench 2",
            "Chair A",
        ] {
            assert!(is_bed_or_seat(name), "{name}");
        }
        for name in [
            "柴油机",
            "床头柜",
            "车床",
            "河床",
            "餐桌",
            "工具箱",
            "店铺",
            "底座",
            "桥墩",
            "bedside table",
            "",
        ] {
            assert!(!is_bed_or_seat(name), "{name}");
        }

        let engine = json!({"entities": [{"entity_id": "engine", "name": "柴油机", "kind": "prop", "position": {"x": 0.0, "y": 0.0, "z": 0.0}, "dimensions": {"x": 2.5, "y": 1.5, "z": 1.2}}]});
        let mut compiled = json!({"position": {"x": 0.0, "y": 0.0, "z": 0.0}});
        let camera = json!({"x": 0.0, "y": -4.0, "z": 1.5});
        pose_mark(
            &mut compiled,
            &json!({"posture": "lie"}),
            &engine,
            &[],
            &camera,
        )
        .unwrap();
        assert_eq!(compiled["support_name"], "");
        assert_eq!(compiled["support_z"], 0.0);
    }

    #[test]
    fn standing_faces_its_gaze_or_the_camera() {
        assert_eq!(
            posed(json!({"gaze_ref": "mark_far"}))["heading"],
            json!({"x": 0.0, "y": 1.0})
        );
        let mut compiled = json!({"position": {"x": 0.0, "y": 0.0, "z": 0.0}});
        let other = [json!({"character_id": "chr_b", "anchor_id": "mark_far"})];
        let authored = json!({"gaze_ref": "character:chr_b"});
        pose_mark(&mut compiled, &authored, &space(), &other, &json!({})).unwrap();
        assert_eq!(compiled["heading"], json!({"x": 0.0, "y": 1.0}));

        let plain = posed(json!({}));
        assert_eq!(plain["heading"], json!({"x": 0.0, "y": -1.0}));
        assert_eq!(head_point(&plain), [0.0, 0.0, 1.75]);
        assert!(posture_of(&json!({"posture": "kneel"})).is_err());
    }
}
