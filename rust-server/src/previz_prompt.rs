//! The white-model brief an operator copies into an external 3D tool.
//!
//! It states the same camera, blocking and seam facts as the video prompt, plus
//! the geometry a blockout needs. Looks, references, lighting and style are left out.

use std::collections::{BTreeMap, BTreeSet};

use serde_json::{json, Value};

use crate::video_prompt::{
    blocking_language, camera_language, camera_move_label, character_name, derived_movement,
    package_by_shot, registry_row, shot_by_id, speech_kind, text_field, transition_language,
};

/// Body and head gray levels that tell the stand-ins apart, in linear light.
/// Colour would risk leaking into a video that uses the clip as a motion
/// reference, and more than four plain grays stop being distinct.
const SHADES: [(&str, f64, f64); 6] = [
    ("白色", 0.85, 0.85),
    ("黑色", 0.004, 0.004),
    ("浅灰", 0.42, 0.42),
    ("深灰", 0.07, 0.07),
    ("白身黑头", 0.85, 0.004),
    ("黑身白头", 0.004, 0.85),
];

fn cast_ids(spatial: &Value) -> Vec<String> {
    let mut ids: Vec<String> = Vec::new();
    for key in ["entry", "exit"] {
        for mark in rows(spatial, key) {
            let id = text_field(mark, "character_id");
            if !id.is_empty() && !ids.contains(&id) {
                ids.push(id);
            }
        }
    }
    ids
}

/// A shade index per character for the whole episode, so a stand-in keeps its
/// gray from shot to shot and those sharing a frame differ.
fn episode_shades(pipe: &Value) -> BTreeMap<String, usize> {
    let casts = rows(pipe, "shot_list")
        .into_iter()
        .filter_map(|shot| shot.get("spatial"))
        .map(cast_ids)
        .collect::<Vec<_>>();
    let mut seen = BTreeMap::<&String, usize>::new();
    for id in casts.iter().flatten() {
        *seen.entry(id).or_default() += 1;
    }
    // The characters on screen most get the two strongest shades.
    let mut order = seen.into_iter().collect::<Vec<_>>();
    order.sort_by(|left, right| right.1.cmp(&left.1).then(left.0.cmp(right.0)));
    let mut shades = BTreeMap::<String, usize>::new();
    for (place, (id, _)) in order.into_iter().enumerate() {
        let taken = casts
            .iter()
            .filter(|cast| cast.contains(id))
            .flatten()
            .filter_map(|other| shades.get(other))
            .collect::<BTreeSet<_>>();
        let free = (0..SHADES.len()).find(|index| !taken.contains(index));
        shades.insert(id.clone(), free.unwrap_or(place % SHADES.len()));
    }
    shades
}

/// One shade per character of a shot, entries first. The renderer reads this list.
pub fn cast_shades(pipe: &Value, spatial: &Value) -> Vec<Value> {
    let shades = episode_shades(pipe);
    cast_ids(spatial)
        .iter()
        .enumerate()
        .map(|(order, id)| {
            let index = shades.get(id).copied().unwrap_or(order);
            let (label, value, head) = SHADES[index % SHADES.len()];
            json!({"character_id": id, "label": label, "value": value, "head_value": head})
        })
        .collect()
}

pub fn build(
    pipe: &Value,
    shot_ids: &[Value],
    duration: f64,
    output_size: &str,
) -> Result<String, String> {
    let ids: Vec<&str> = shot_ids.iter().filter_map(Value::as_str).collect();
    let mut shots = Vec::new();
    for id in &ids {
        let shot = shot_by_id(pipe, id).ok_or_else(|| format!("缺少镜头文件 {id}"))?;
        if !shot.get("spatial").is_some_and(Value::is_object) {
            let reason = text_field(shot, "spatial_compile_error");
            return Err(if reason.is_empty() {
                format!("镜头 {id} 没有空间数据，无法写白模提示词")
            } else {
                format!("镜头 {id} 的空间编译失败：{reason}")
            });
        }
        shots.push(shot);
    }
    if shots.is_empty() {
        return Err("镜头组里没有镜头".into());
    }

    let size = if output_size.is_empty() {
        String::new()
    } else {
        format!("{output_size}，")
    };
    let (take, cuts) = if shots.len() > 1 {
        (
            format!("{} 个镜头按下面的时间硬切", shots.len()),
            "镜头内不切镜，不越轴。",
        )
    } else {
        ("一个连续镜头".to_string(), "不切镜，不越轴。")
    };
    let mut lines = vec![
        format!("白模预演：{} 秒，{take}，{size}24 fps，输出 MP4。", number(duration)),
        format!("只做灰模体块，不做材质、灯光、五官和服装。人物用不同明度的替身区分，站高约 1.75 米，正面带朝向标记。{cuts}"),
    ];

    let mut space_id = String::new();
    let mut start_sec = 0.0;
    for (index, shot) in shots.iter().enumerate() {
        let next = text_field(&shot["spatial"], "space_id");
        let space = space_by_id(pipe, &next)
            .ok_or_else(|| format!("找不到镜头 {} 的场景 {next}", ids[index]))?;
        if next != space_id {
            space_id = next;
            lines.push(String::new());
            lines.extend(scene_lines(space));
        }
        let seconds = shot
            .get("duration_sec")
            .and_then(Value::as_f64)
            .unwrap_or(0.0);
        lines.push(String::new());
        if shots.len() > 1 {
            lines.push(format!(
                "第 {} 段（{}–{} 秒）",
                index + 1,
                number(start_sec),
                number(start_sec + seconds)
            ));
        }
        lines.extend(shot_lines(pipe, space, shot, ids[index]));
        start_sec += seconds;
    }
    Ok(lines.join("\n"))
}

fn scene_lines(space: &Value) -> Vec<String> {
    let name = text_field(space, "name");
    let title = if name.is_empty() {
        "场景".to_string()
    } else {
        format!("场景“{name}”")
    };
    let mut lines = vec![format!("{title}（米，Z 向上；底面中心坐标，宽×深×高）")];
    for entity in rows(space, "entities") {
        let mut label = text_field(entity, "name");
        if label.is_empty() {
            label = text_field(entity, "entity_id");
        }
        if text_field(entity, "kind") == "wall" {
            label.push_str("（剖切墙，不挡机位）");
        }
        let dims = &entity["dimensions"];
        let mut line = format!(
            "- {label} {}  {}×{}×{}",
            point(&entity["position"]),
            number(axis(dims, "x")),
            number(axis(dims, "y")),
            number(axis(dims, "z"))
        );
        let yaw = axis(entity, "yaw_deg");
        if yaw != 0.0 {
            line.push_str(&format!("，绕 Z 轴转 {}°", number(yaw)));
        }
        lines.push(line);
    }
    lines
}

fn shot_lines(pipe: &Value, space: &Value, shot: &Value, shot_id: &str) -> Vec<String> {
    let spatial = &shot["spatial"];
    let camera = &spatial["camera"];
    let start = &camera["start"];
    let end = &camera["end"];
    let lens = start.get("lens_mm").and_then(Value::as_f64).unwrap_or(35.0);
    let sensor = start
        .get("sensor_width_mm")
        .and_then(Value::as_f64)
        .unwrap_or(36.0);
    let field_of_view = 2.0 * (sensor / (2.0 * lens)).atan().to_degrees();
    let mut optics = format!(
        "{}mm（{}mm 传感器按水平方向适配，水平视角 {:.0}°）",
        number(lens),
        number(sensor),
        field_of_view
    );
    let followed = text_field(camera, "follows_character_id");
    if !followed.is_empty() {
        optics.push_str(&format!("，镜头跟着{}走", name_of(pipe, &followed)));
    }
    if text_field(camera, "movement") == "handheld" {
        optics.push_str("，带轻微手持晃动");
    }
    let authored = camera_move_label(&text_field(shot, "camera_move"));
    let movement = if authored.is_empty() {
        derived_movement(start, end)
    } else {
        authored
    };
    let mut lines = vec![if start == end {
        format!(
            "机位：{movement}，{} 对准 {}，{optics}",
            point(&start["position"]),
            point(&start["target"])
        )
    } else {
        format!(
            "机位：{movement}，从 {} 对准 {}，缓入缓出到 {} 对准 {}，{optics}",
            point(&start["position"]),
            point(&start["target"]),
            point(&end["position"]),
            point(&end["target"])
        )
    }];
    push(&mut lines, "景别", camera_language(shot, false));
    push(&mut lines, "构图", text_field(shot, "composition"));
    push(&mut lines, "画面站位", blocking_language(shot, pipe, true));
    if text_field(shot, "shot_size").ends_with("wide") {
        lines.push("全部出场人物的头和脚都要在画内。".into());
    }

    let entry = rows(spatial, "entry");
    if !entry.is_empty() {
        lines.push("人物".into());
    }
    for shade in cast_shades(pipe, spatial) {
        let id = text_field(&shade, "character_id");
        let find = |key: &str| {
            rows(spatial, key)
                .into_iter()
                .find(|row| text_field(row, "character_id") == id)
        };
        let Some(first) = find("entry").or_else(|| find("exit")) else {
            continue;
        };
        let last = find("exit").unwrap_or(first);
        let (from, to) = (place(first), place(last));
        let walking = walks(first, last);
        let mut facts = vec![if from == to {
            from
        } else if !walking {
            format!("从{from} 变为{to}")
        } else {
            let rise = if stands(first) { "" } else { "起身" };
            let arrive = if stands(last) {
                format!("走到 {}", point(&last["position"]))
            } else {
                format!("走过去{to}")
            };
            format!("{from}，{rise}面朝行进方向{arrive}")
        }];
        let look = |mark: &Value| {
            let gaze = text_field(mark, "gaze_ref");
            if gaze.is_empty() {
                "面向镜头".to_string()
            } else {
                format!("看向{}", gaze_target(pipe, space, &gaze))
            }
        };
        let (before, after) = (look(first), look(last));
        if walking {
            facts.push(format!("停下后{after}"));
        } else if before == after {
            facts.push(before);
        } else {
            facts.push(format!("先{before}，再{after}"));
        }
        facts.extend(rows(first, "hand_props").iter().filter_map(|prop| {
            let text = hand_prop(pipe, prop.as_str()?);
            (!text.is_empty()).then_some(text)
        }));
        lines.push(format!(
            "- {}（{}替身）：{}",
            name_of(pipe, &id),
            text_field(&shade, "label"),
            facts.join("，")
        ));
    }

    let actions: Vec<String> = rows(shot, "performance")
        .iter()
        .filter_map(|row| {
            let action = text_field(row, "action");
            (!action.is_empty()).then(|| {
                format!(
                    "- {}：{action}",
                    name_of(pipe, &text_field(row, "character_id"))
                )
            })
        })
        .collect();
    if actions.is_empty() {
        let mut picture = text_field(shot, "video_prompt");
        if picture.is_empty() {
            picture = package_by_shot(pipe, shot_id)
                .map(|row| text_field(row, "video_prompt"))
                .unwrap_or_default();
        }
        push(&mut lines, "动作", picture);
    } else {
        lines.push("动作".into());
        lines.extend(actions);
    }
    push(&mut lines, "台词节拍", speech_beats(pipe, shot));
    push(&mut lines, "衔接", transition_language(shot));
    lines
}

fn stands(mark: &Value) -> bool {
    matches!(text_field(mark, "posture").as_str(), "" | "stand")
}

/// Same threshold as the renderer: a shorter move is a shift of weight.
fn walks(from: &Value, to: &Value) -> bool {
    (axis(&to["position"], "x") - axis(&from["position"], "x"))
        .hypot(axis(&to["position"], "y") - axis(&from["position"], "y"))
        > 0.15
}

/// Posture, support and position of one mark, e.g. `坐在病床上 (0, 0, 0.55)`.
fn place(mark: &Value) -> String {
    let posture = text_field(mark, "posture");
    let verb = match posture.as_str() {
        "sit" => "坐",
        "lie" => "躺",
        _ => return format!("站在 {}", point(&mark["position"])),
    };
    let support = text_field(mark, "support_name");
    let on = if support.is_empty() {
        "着".to_string()
    } else {
        format!("在{support}上")
    };
    let position = &mark["position"];
    format!(
        "{verb}{on} ({}, {}, {})",
        number(axis(position, "x")),
        number(axis(position, "y")),
        number(axis(mark, "support_z"))
    )
}

/// When each on-screen speaker talks. The blockout needs the beat, not the words.
fn speech_beats(pipe: &Value, shot: &Value) -> String {
    rows(shot, "dialogue_lines")
        .iter()
        .filter(|line| {
            speech_kind(line) == "dialogue" && text_field(line, "visibility") != "off_camera"
        })
        .filter_map(|line| {
            let mut name = text_field(line, "speaker_name");
            if name.is_empty() {
                name = character_name(pipe, &text_field(line, "speaker_id"));
            }
            if name.is_empty() {
                return None;
            }
            let start = line.get("start_sec").and_then(Value::as_f64);
            let end = line.get("end_sec").and_then(Value::as_f64);
            Some(match (start, end) {
                (Some(start), Some(end)) if end > start => {
                    format!("{name} {}–{} 秒开口", number(start), number(end))
                }
                _ => format!("{name}开口说话"),
            })
        })
        .collect::<Vec<_>>()
        .join("；")
}

/// A gaze ref names a character or a SceneSpace row. A blockout needs a person or a point.
fn gaze_target(pipe: &Value, space: &Value, reference: &str) -> String {
    if reference == "offscreen" {
        return "画外".to_string();
    }
    let reference = reference.strip_prefix("character:").unwrap_or(reference);
    let name = character_name(pipe, reference);
    if !name.is_empty() {
        return name;
    }
    if let Some(anchor) = rows(space, "anchors")
        .into_iter()
        .find(|row| text_field(row, "anchor_id") == reference)
    {
        let name = character_name(pipe, &text_field(anchor, "character_id"));
        if !name.is_empty() {
            return name;
        }
        return format!(
            "{} {}",
            text_field(anchor, "name"),
            point(&anchor["position"])
        );
    }
    rows(space, "entities")
        .into_iter()
        .find(|row| text_field(row, "entity_id") == reference)
        .map(|row| format!("{} {}", text_field(row, "name"), point(&row["position"])))
        .unwrap_or_else(|| reference.to_string())
}

/// Hand props are stored as `prop_id` or `prop_id:hand`.
fn hand_prop(pipe: &Value, raw: &str) -> String {
    let (id, hand) = raw.split_once(':').unwrap_or((raw, ""));
    let id = id.trim();
    if id.is_empty() {
        return String::new();
    }
    let name = registry_row(pipe, "props", "prop_id", id)
        .map(|row| text_field(row, "name"))
        .filter(|name| !name.is_empty())
        .unwrap_or_else(|| id.to_string());
    let hand = match hand.trim() {
        "left" | "left_hand" | "左手" => "左手",
        "right" | "right_hand" | "右手" => "右手",
        "both" | "both_hands" | "双手" => "双手",
        _ => "手",
    };
    format!("{hand}持{name}")
}

fn name_of(pipe: &Value, id: &str) -> String {
    let name = character_name(pipe, id);
    if name.is_empty() {
        id.to_string()
    } else {
        name
    }
}

fn space_by_id<'a>(pipe: &'a Value, space_id: &str) -> Option<&'a Value> {
    rows(pipe, "scene_spaces")
        .into_iter()
        .find(|row| text_field(row, "space_id") == space_id)
}

fn rows<'a>(value: &'a Value, key: &str) -> Vec<&'a Value> {
    value
        .get(key)
        .and_then(Value::as_array)
        .map(|rows| rows.iter().collect())
        .unwrap_or_default()
}

fn axis(value: &Value, key: &str) -> f64 {
    value.get(key).and_then(Value::as_f64).unwrap_or(0.0)
}

fn point(value: &Value) -> String {
    format!(
        "({}, {}, {})",
        number(axis(value, "x")),
        number(axis(value, "y")),
        number(axis(value, "z"))
    )
}

/// Two decimals at most, without trailing zeros.
fn number(value: f64) -> String {
    let text = format!("{value:.2}");
    let text = text.trim_end_matches('0').trim_end_matches('.');
    if text == "-0" {
        "0".into()
    } else {
        text.into()
    }
}

fn push(lines: &mut Vec<String>, label: &str, value: String) {
    if !value.is_empty() {
        lines.push(format!("{label}：{value}"));
    }
}

#[cfg(test)]
mod tests {
    use serde_json::json;

    use super::*;
    use crate::gate_stages::fill_compiled_spatial;

    fn pipe(end_station: &str) -> Value {
        let mut pipe = json!({
            "entity_registry": {
                "characters": [{"character_id": "chr_zhou", "name": "周敏", "visual_identity": "短发",
                    "looks": [{"look_id": "clk_zhou", "label": "病号服"}]}],
                "props": [{"prop_id": "prp_cup", "name": "保温杯"}]
            },
            "scene_spaces": [{
                "space_id": "sp_ward", "name": "病房",
                "entities": [
                    {"entity_id": "wall_back", "name": "后墙", "kind": "wall", "position": {"x": 0.0, "y": 2.5, "z": 0.0}, "dimensions": {"x": 5.0, "y": 0.2, "z": 2.8}},
                    {"entity_id": "bed", "name": "病床", "kind": "prop", "support": true, "position": {"x": -0.7, "y": 0.8, "z": 0.0}, "dimensions": {"x": 1.0, "y": 2.0, "z": 0.55}}
                ],
                "anchors": [
                    {"anchor_id": "cam_far", "kind": "camera_station", "position": {"x": 0.0, "y": -4.0, "z": 1.5}},
                    {"anchor_id": "cam_near", "kind": "camera_station", "position": {"x": 0.0, "y": -2.5, "z": 1.5}},
                    {"anchor_id": "tgt", "kind": "camera_target", "position": {"x": -0.6, "y": 0.6, "z": 1.3}},
                    {"anchor_id": "mark_bed", "kind": "character_mark", "character_id": "chr_zhou", "position": {"x": -0.6, "y": 0.6, "z": 0.0}},
                    {"anchor_id": "mark_door", "name": "门口", "kind": "character_mark", "position": {"x": 1.5, "y": 2.0, "z": 0.0}}
                ]
            }],
            "shot_list": [{
                "shot_id": "S001_SH01", "shot_size": "medium", "duration_sec": 4.0,
                "cast_bindings": [{"character_id": "chr_zhou", "look_id": "clk_zhou"}],
                "spatial_intent": {
                    "space_id": "sp_ward", "camera_station_id": "cam_far", "camera_end_station_id": end_station,
                    "camera_target_id": "tgt",
                    "entry_marks": [{"character_id": "chr_zhou", "anchor_id": "mark_bed", "posture": "sit", "gaze_ref": "mark_door", "hand_props": ["prp_cup:right"]}]
                },
                "performance": [{"character_id": "chr_zhou", "action": "抬头看向门口", "emotion": "委屈", "subtext": "等了很久"}],
                "dialogue_lines": [{"speaker_id": "chr_zhou", "text": "你怎么现在才来？", "start_sec": 1.0, "end_sec": 2.5}],
                "video_prompt": "周敏眼眶泛红"
            }]
        });
        fill_compiled_spatial(&mut pipe);
        pipe
    }

    #[test]
    fn a_character_keeps_one_shade_whoever_enters_first() {
        let shot = |ids: &[&str]| json!({"spatial": {"entry": ids.iter().map(|id| json!({"character_id": id})).collect::<Vec<_>>()}});
        let pipe = json!({"shot_list": [shot(&["a", "b"]), shot(&["b", "a"]), shot(&["a"]), shot(&["c", "a"])]});
        let shade = |index: usize| {
            cast_shades(&pipe, &pipe["shot_list"][index]["spatial"])
                .into_iter()
                .map(|row| (text_field(&row, "character_id"), text_field(&row, "label")))
                .collect::<BTreeMap<_, _>>()
        };
        assert_eq!(shade(0), shade(1));
        assert_eq!(shade(0)["a"], shade(3)["a"]);
        assert_ne!(shade(3)["a"], shade(3)["c"]);
    }

    #[test]
    fn six_characters_sharing_a_frame_all_look_different() {
        let marks = ["a", "b", "c", "d", "e", "f"].map(|id| json!({"character_id": id}));
        let pipe = json!({"shot_list": [{"spatial": {"entry": marks}}]});
        let looks = cast_shades(&pipe, &pipe["shot_list"][0]["spatial"])
            .iter()
            .map(|row| (row["value"].to_string(), row["head_value"].to_string()))
            .collect::<BTreeSet<_>>();
        assert_eq!(looks.len(), 6);
    }

    #[test]
    fn brief_has_the_set_camera_cast_and_beats() {
        let text = build(&pipe("cam_far"), &[json!("S001_SH01")], 4.0, "720x1280").unwrap();
        for want in [
            "白模预演：4 秒，一个连续镜头，720x1280，24 fps，输出 MP4。",
            "场景“病房”",
            "- 后墙（剖切墙，不挡机位） (0, 2.5, 0)  5×0.2×2.8",
            "- 病床 (-0.7, 0.8, 0)  1×2×0.55",
            "机位：固定机位，(-0.44, -0.6, 1.09) 对准 (-0.6, 0.6, 0.94)，60mm",
            "景别：中景",
            "- 周敏（白色替身）：坐在病床上 (-0.6, 0.6, 0.55)，看向门口 (1.5, 2, 0)，右手持保温杯",
            "- 周敏：抬头看向门口",
            "台词节拍：周敏 1–2.5 秒开口",
        ] {
            assert!(text.contains(want), "missing {want}\n{text}");
        }
        for unwanted in [
            "chr_",
            "cam_",
            "mark_",
            "sp_ward",
            "病号服",
            "短发",
            "委屈",
            "眼眶泛红",
            "你怎么现在才来",
        ] {
            assert!(!text.contains(unwanted), "kept {unwanted}\n{text}");
        }
    }

    #[test]
    fn a_moving_camera_states_both_ends() {
        let text = build(&pipe("cam_near"), &[json!("S001_SH01")], 4.0, "").unwrap();
        assert!(
            text.contains(
                "机位：缓慢推近，从 (-0.44, -0.6, 1.09) 对准 (-0.6, 0.6, 0.94)，缓入缓出到 (-0.44, -0.21, 1.2)"
            ),
            "{text}"
        );
    }

    #[test]
    fn missing_spatial_data_is_an_error() {
        let error = build(&pipe("nowhere"), &[json!("S001_SH01")], 4.0, "").unwrap_err();
        assert!(error.contains("S001_SH01"), "{error}");
        assert!(error.contains("nowhere"), "{error}");
    }
}
