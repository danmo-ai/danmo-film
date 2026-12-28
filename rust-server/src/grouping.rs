//! Packs adjacent shots into one generation group, so a model that can cut
//! within a clip renders them together and keeps them consistent.

use std::collections::BTreeSet;

use serde_json::Value;

/// Past this the per-shot timing in one prompt stops being followed.
pub const MAX_SHOTS_PER_GROUP: usize = 6;

#[derive(Debug, Clone, Copy)]
pub struct Limits {
    pub max_duration_sec: f64,
    pub max_reference_images: Option<usize>,
}

fn text<'a>(value: &'a Value, pointer: &str) -> &'a str {
    value.pointer(pointer).and_then(Value::as_str).unwrap_or("")
}

pub fn duration(shot: &Value) -> f64 {
    shot.get("duration_sec")
        .and_then(Value::as_f64)
        .unwrap_or(0.0)
}

fn cast(shot: &Value) -> impl Iterator<Item = (&str, &str)> {
    shot.get("cast_bindings")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .map(|row| (text(row, "/character_id"), text(row, "/look_id")))
        .filter(|(id, _)| !id.is_empty())
}

/// The distinct reference images these shots would ask for.
fn references<'a>(shots: &[&'a Value]) -> usize {
    let mut seen: BTreeSet<(&str, &str)> = BTreeSet::new();
    for shot in shots {
        let location = text(shot, "/location_id");
        if !location.is_empty() {
            seen.insert((location, text(shot, "/location_look_id")));
        }
        seen.extend(cast(shot));
        let props = shot.get("prop_ids").and_then(Value::as_array);
        seen.extend(
            props
                .into_iter()
                .flatten()
                .filter_map(Value::as_str)
                .map(|id| (id, "")),
        );
    }
    seen.len()
}

/// Whether `shot` may follow `group` inside one generated clip.
fn joins(group: &[&Value], shot: &Value, limits: Limits) -> bool {
    let Some(last) = group.last() else {
        return true;
    };
    if [*last, shot].iter().any(|s| {
        !s["prop_transfer"].is_null()
            || !text(s, "/readable_text").is_empty()
            || text(s, "/shot_size") == "insert"
    }) {
        return false;
    }
    let same = |pointer: &str| text(last, pointer) == text(shot, pointer);
    if !(same("/scene_id")
        && same("/location_id")
        && same("/location_look_id")
        && same("/spatial/space_id"))
    {
        return false;
    }
    let changes_look = cast(shot).any(|(id, look)| {
        group
            .iter()
            .flat_map(|row| cast(row))
            .any(|(seen, worn)| seen == id && worn != look)
    });
    if changes_look
        || matches!(
            text(shot, "/transition_in/kind"),
            "dissolve" | "fade" | "fade_in" | "fade_out"
        )
        || matches!(
            text(shot, "/transition_in/continuity"),
            "pixel_frame" | "pixel_video"
        )
        || text(shot, "/control_mode") == "keyframe"
        || group.len() >= MAX_SHOTS_PER_GROUP
    {
        return false;
    }
    let with: Vec<&Value> = group.iter().copied().chain([shot]).collect();
    with.iter().map(|row| duration(row)).sum::<f64>() <= limits.max_duration_sec + 1e-6
        && limits
            .max_reference_images
            // One slot stays free for the group's opening still.
            .is_none_or(|max| references(&with) < max)
}

/// Consecutive shots of one beat, which a group should not split when it can
/// hold them all.
fn beat_runs<'a>(shots: &[&'a Value]) -> Vec<Vec<&'a Value>> {
    let mut runs: Vec<Vec<&Value>> = Vec::new();
    let mut previous = None;
    for shot in shots {
        let beat = Some(text(shot, "/source_beat_ids/0")).filter(|id| !id.is_empty());
        match runs.last_mut() {
            Some(run) if beat.is_some() && beat == previous => run.push(shot),
            _ => runs.push(vec![shot]),
        }
        previous = beat;
    }
    runs
}

fn fits(group: &[&Value], run: &[&Value], limits: Limits) -> bool {
    let mut with = group.to_vec();
    run.iter().all(|shot| {
        let ok = joins(&with, shot, limits);
        with.push(shot);
        ok
    })
}

/// Splits shots, in play order, into groups. Without limits every shot is its
/// own group.
pub fn pack<'a>(shots: &[&'a Value], limits: Option<Limits>) -> Vec<Vec<&'a Value>> {
    let Some(limits) = limits else {
        return shots.iter().map(|shot| vec![*shot]).collect();
    };
    let mut groups: Vec<Vec<&Value>> = Vec::new();
    let mut open: Vec<&Value> = Vec::new();
    for run in beat_runs(shots) {
        // Start the beat in a fresh group rather than cutting it in two.
        if !open.is_empty() && !fits(&open, &run, limits) && fits(&[], &run, limits) {
            groups.push(std::mem::take(&mut open));
        }
        for shot in run {
            if !joins(&open, shot, limits) {
                groups.push(std::mem::take(&mut open));
            }
            open.push(shot);
        }
    }
    if !open.is_empty() {
        groups.push(open);
    }
    groups
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    const LIMITS: Option<Limits> = Some(Limits {
        max_duration_sec: 15.0,
        max_reference_images: Some(9),
    });

    fn shot(id: &str, beat: &str, seconds: f64) -> Value {
        json!({
            "shot_id": id, "scene_id": "S1", "source_beat_ids": [beat], "duration_sec": seconds,
            "location_id": "loc", "location_look_id": "llk",
            "cast_bindings": [{"character_id": "chr_a", "look_id": "clk_a"}],
        })
    }

    fn ids(shots: &[Value], limits: Option<Limits>) -> Vec<Vec<String>> {
        pack(&shots.iter().collect::<Vec<_>>(), limits)
            .iter()
            .map(|group| {
                group
                    .iter()
                    .map(|shot| text(shot, "/shot_id").to_string())
                    .collect()
            })
            .collect()
    }

    #[test]
    fn a_reveal_keeps_its_own_cut_even_within_one_beat() {
        let mut shots = [
            shot("a", "b", 2.0),
            shot("b", "b", 2.0),
            shot("c", "b", 2.0),
        ];
        shots[1]["readable_text"] = json!("小满");
        assert_eq!(ids(&shots, LIMITS).len(), 3);
    }

    #[test]
    fn short_shots_fill_a_group_and_keep_a_beat_whole() {
        let shots = [
            shot("a", "B1", 5.0),
            shot("b", "B1", 5.0),
            shot("c", "B2", 3.0),
            shot("d", "B2", 4.0),
        ];
        assert_eq!(ids(&shots, LIMITS), [vec!["a", "b"], vec!["c", "d"]]);
        assert_eq!(ids(&shots, None).len(), 4);
    }

    #[test]
    fn a_change_of_scene_look_seam_or_count_starts_a_new_group() {
        let change = |pointer: &str, value: Value| {
            let mut second = shot("b", "B1", 2.0);
            match pointer.split_once('.') {
                Some((outer, inner)) => second[outer] = json!({ inner: value }),
                None => second[pointer] = value,
            }
            ids(&[shot("a", "B1", 2.0), second], LIMITS).len()
        };
        assert_eq!(change("scene_id", json!("S2")), 2);
        assert_eq!(change("location_look_id", json!("llk_night")), 2);
        assert_eq!(
            change(
                "cast_bindings",
                json!([{"character_id": "chr_a", "look_id": "clk_b"}])
            ),
            2
        );
        assert_eq!(change("transition_in.kind", json!("dissolve")), 2);
        assert_eq!(change("transition_in.continuity", json!("pixel_frame")), 2);
        assert_eq!(change("control_mode", json!("keyframe")), 2);
        assert_eq!(change("transition_in.kind", json!("cut_on_action")), 1);

        let many: Vec<Value> = (0..8).map(|i| shot(&i.to_string(), "B1", 1.0)).collect();
        assert_eq!(ids(&many, LIMITS)[0].len(), MAX_SHOTS_PER_GROUP);
    }

    #[test]
    fn the_model_reference_cap_bounds_a_group() {
        let mut second = shot("b", "B1", 2.0);
        second["prop_ids"] = json!(["prp_1", "prp_2"]);
        let tight = Some(Limits {
            max_duration_sec: 15.0,
            max_reference_images: Some(4),
        });
        assert_eq!(ids(&[shot("a", "B1", 2.0), second], tight).len(), 2);
    }
}
