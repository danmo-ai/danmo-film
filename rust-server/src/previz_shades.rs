//! Which gray each stand-in gets in a white-model render.

use std::collections::{BTreeMap, BTreeSet};

use serde_json::{json, Value};

use crate::video_prompt::text_field;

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

fn rows<'a>(value: &'a Value, key: &str) -> Vec<&'a Value> {
    value
        .get(key)
        .and_then(Value::as_array)
        .map(|rows| rows.iter().collect())
        .unwrap_or_default()
}

#[cfg(test)]
mod tests {
    use serde_json::json;

    use super::*;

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
}
