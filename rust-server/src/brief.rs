//! Compact views and batch writes for blueprint authoring: the locked story as
//! one table going into a stage call, and many template files coming out of it.

use std::path::{Component, Path};

use serde_json::{json, Map, Value};

use crate::library::write_json;

const BEAT_CRAFT_KEYS: &[&str] = &["objective", "obstacle", "tactic", "subtext", "value_shift"];
const ANALYSIS_CRAFT_KEYS: &[&str] = &["pov_character_id", "dramatic_question"];

pub fn write_many(workspace: &Path, arguments: &Value) -> Result<Value, String> {
    let files = arguments
        .get("files")
        .and_then(Value::as_array)
        .filter(|rows| !rows.is_empty())
        .ok_or_else(|| "files must be a non-empty array of {path, content}".to_string())?;
    let mut planned: Vec<(String, Value)> = Vec::with_capacity(files.len());
    for (index, file) in files.iter().enumerate() {
        let path = file
            .get("path")
            .and_then(Value::as_str)
            .unwrap_or("")
            .trim();
        validate_artifact_path(path).map_err(|error| format!("files[{index}].path: {error}"))?;
        let content = file
            .get("content")
            .filter(|value| value.is_object())
            .ok_or_else(|| format!("files[{index}].content must be a JSON object"))?;
        let mut content = content.clone();
        // A reply may name one file several times, one patch per finding.
        let earlier = planned
            .iter()
            .position(|(planned_path, _)| planned_path == path)
            .map(|at| planned.remove(at).1);
        if earlier.is_some() || file.get("merge").and_then(Value::as_bool) == Some(true) {
            let mut current = match earlier {
                Some(current) => current,
                None => crate::library::read_json(&workspace.join(path))
                    .map_err(|error| format!("files[{index}] merge target {path}: {error}"))?,
            };
            let (Some(base), Some(patch)) = (current.as_object_mut(), content.as_object()) else {
                return Err(format!(
                    "files[{index}] merge target {path} is not an object"
                ));
            };
            deep_merge(base, patch);
            content = current;
        }
        planned.push((path.to_string(), content));
    }
    for (path, content) in &planned {
        write_json(&workspace.join(path), content)?;
    }
    let written = planned
        .iter()
        .map(|(path, _)| path.clone())
        .collect::<Vec<_>>();
    let load = match crate::artifacts::load_workspace(workspace) {
        Ok(_) => json!("ok"),
        Err(error) => json!(error),
    };
    Ok(json!({"written": written, "count": written.len(), "load": load}))
}

/// Objects merge key by key so a patch to one nested field keeps its
/// siblings; arrays and scalars are replaced, and `null` removes the key.
pub(crate) fn deep_merge(base: &mut Map<String, Value>, patch: &Map<String, Value>) {
    for (key, value) in patch {
        match (base.get_mut(key), value) {
            (_, Value::Null) => {
                base.remove(key);
            }
            (Some(Value::Object(current)), Value::Object(next)) => deep_merge(current, next),
            _ => {
                base.insert(key.clone(), value.clone());
            }
        }
    }
}

pub(crate) fn validate_artifact_path(path: &str) -> Result<(), String> {
    if !(path.starts_with("artifacts/") || path.starts_with("entities/")) {
        return Err("must be under artifacts/ or entities/".into());
    }
    if !path.ends_with(".json") {
        return Err("must be a .json template file".into());
    }
    if Path::new(path)
        .components()
        .any(|component| !matches!(component, Component::Normal(_)))
    {
        return Err("must be a plain relative path".into());
    }
    Ok(())
}

/// The locked story as one compact table: registry names and looks, per-scene
/// occurrences, beats and SceneSpace anchors (ids and kinds, no coordinates),
/// plus the current shot table when shots exist.
pub fn story_brief(pipeline: &Value) -> Value {
    let registry = pipeline
        .get("entity_registry")
        .cloned()
        .unwrap_or(json!({}));
    let characters = rows(&registry, "characters")
        .iter()
        .map(|row| {
            json!({
                "character_id": id_of(row, "character_id"),
                "name": text(row, "name"),
                "role": text(row, "role"),
                "looks": rows(row, "looks").iter().map(|look| json!({
                    "look_id": id_of(look, "look_id"),
                    "label": text(look, "label"),
                })).collect::<Vec<_>>(),
            })
        })
        .collect::<Vec<_>>();
    let locations = rows(&registry, "locations")
        .iter()
        .map(|row| json!({"location_id": id_of(row, "location_id"), "name": text(row, "name")}))
        .collect::<Vec<_>>();
    let props = rows(&registry, "props")
        .iter()
        .map(|row| json!({"prop_id": id_of(row, "prop_id"), "name": text(row, "name")}))
        .collect::<Vec<_>>();
    let spaces = pipeline
        .get("scene_spaces")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let artifacts = pipeline
        .get("scene_artifacts")
        .and_then(Value::as_object)
        .cloned()
        .unwrap_or_default();
    let scenes = pipeline
        .get("scene_index")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default()
        .iter()
        .map(|index| {
            let scene_id = text(index, "scene_id");
            let artifact = artifacts.get(&scene_id).cloned().unwrap_or(json!({}));
            let breakdown = artifact.get("breakdown").cloned().unwrap_or(json!({}));
            let analysis = artifact.get("analysis").cloned().unwrap_or(json!({}));
            let space_id = text(&breakdown, "space_id");
            let space = spaces
                .iter()
                .find(|row| text(row, "space_id") == space_id && !space_id.is_empty());
            let prop_names = rows(&registry, "props")
                .iter()
                .map(|row| text(row, "name"))
                .filter(|name| !name.is_empty())
                .collect::<Vec<_>>();
            let occurrence_text = |beat: &Value| {
                let ids = rows(beat, "occurrence_ids");
                ["dialogue_occurrences", "action_occurrences"]
                    .iter()
                    .flat_map(|key| rows(&breakdown, key))
                    .filter(|row| {
                        ids.iter()
                            .any(|id| id.as_str() == Some(&text(row, "occurrence_id")))
                    })
                    .map(|row| text(row, "text"))
                    .collect::<String>()
            };
            let mut scene = Map::new();
            if let Some(staging) = artifact.get("staging") {
                scene.insert("staging".into(), staging.clone());
            }
            scene.insert("scene_id".into(), json!(scene_id));
            scene.insert("heading".into(), json!(text(index, "heading")));
            scene.insert("lines".into(), lines(index));
            for key in ["story_time", "location_id", "location_look_id", "space_id"] {
                scene.insert(key.into(), json!(text(&breakdown, key)));
            }
            for key in ["weather", "light", "atmosphere", "set_dressing"] {
                let value = text(&breakdown, key);
                if !value.is_empty() {
                    scene.insert(key.into(), json!(value));
                }
            }
            if let Some(state) = breakdown.get("cast_state") {
                scene.insert("cast_state".into(), state.clone());
            }
            scene.insert(
                "cast_present".into(),
                breakdown.get("cast_present").cloned().unwrap_or(json!([])),
            );
            for key in ["dramatic_function", "entry_state", "exit_state"]
                .iter()
                .chain(ANALYSIS_CRAFT_KEYS)
                .chain(&["axis", "blocking", "emotional_arc", "size_rhythm"])
            {
                let value = text(&analysis, key);
                if !value.is_empty() {
                    scene.insert((*key).into(), json!(value));
                }
            }
            scene.insert(
                "beats".into(),
                json!(rows(&analysis, "beats")
                    .iter()
                    .map(|beat| {
                        let mut row = Map::new();
                        for key in ["beat_id", "beat_type"].iter().chain(BEAT_CRAFT_KEYS) {
                            let value = text(beat, key);
                            if !value.is_empty() {
                                row.insert((*key).into(), json!(value));
                            }
                        }
                        row.insert(
                            "occurrence_ids".into(),
                            beat.get("occurrence_ids").cloned().unwrap_or(json!([])),
                        );
                        row.insert("lines".into(), lines(beat));
                        let coverage = coverage_hint(&text(beat, "beat_type"), &{
                            let source = occurrence_text(beat);
                            prop_names
                                .iter()
                                .filter(|name| source.contains(name.as_str()))
                                .cloned()
                                .collect::<Vec<_>>()
                        });
                        if !coverage.is_empty() {
                            row.insert("coverage".into(), json!(coverage));
                        }
                        Value::Object(row)
                    })
                    .collect::<Vec<_>>()),
            );
            scene.insert(
                "dialogue".into(),
                json!(rows(&breakdown, "dialogue_occurrences")
                    .iter()
                    .map(|row| json!({
                        "occurrence_id": text(row, "occurrence_id"),
                        "speaker_id": text(row, "speaker_id"),
                        "text": text(row, "text"),
                        "visibility": text(row, "visibility"),
                        "lines": lines(row),
                    }))
                    .collect::<Vec<_>>()),
            );
            scene.insert(
                "actions".into(),
                json!(rows(&breakdown, "action_occurrences")
                    .iter()
                    .map(|row| json!({
                        "occurrence_id": text(row, "occurrence_id"),
                        "character_id": text(row, "character_id"),
                        "text": text(row, "text"),
                        "lines": lines(row),
                    }))
                    .collect::<Vec<_>>()),
            );
            if let Some(space) = space {
                scene.insert(
                    "anchors".into(),
                    json!(rows(space, "anchors")
                        .iter()
                        .map(|anchor| {
                            let mut row = Map::new();
                            for key in ["anchor_id", "kind", "name", "character_id", "prop_id"] {
                                let value = text(anchor, key);
                                if !value.is_empty() {
                                    row.insert(key.into(), json!(value));
                                }
                            }
                            Value::Object(row)
                        })
                        .collect::<Vec<_>>()),
                );
            }
            Value::Object(scene)
        })
        .collect::<Vec<_>>();
    let shots = pipeline
        .get("shot_list")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default()
        .iter()
        .map(|shot| {
            json!({
                "shot_id": text(shot, "shot_id"),
                "scene_id": text(shot, "scene_id"),
                "source_beat_ids": shot.get("source_beat_ids").cloned().unwrap_or(json!([])),
                "shot_size": text(shot, "shot_size"),
                "visual_focus": text(shot, "visual_focus"),
                "readable_text": text(shot, "readable_text"),
                "prop_transfer": shot.get("prop_transfer"),
                "duration_sec": shot.get("duration_sec").cloned().unwrap_or(Value::Null),
                "cast": rows(shot, "cast_bindings").iter().map(|row| text(row, "character_id")).collect::<Vec<_>>(),
                "dialogue_lines": rows(shot, "dialogue_lines").len(),
                "has_execution": !text(shot, "video_prompt").is_empty(),
            })
        })
        .collect::<Vec<_>>();
    json!({
        "target_duration_sec": pipeline.get("target_duration_sec").cloned().unwrap_or(Value::Null),
        "director_profile_id": pipeline.pointer("/story_map/director_profile_id").cloned().unwrap_or(json!("default")),
        "logline": pipeline.pointer("/story_map/logline").cloned().unwrap_or(json!("")),
        "characters": characters,
        "locations": locations,
        "props": props,
        "scenes": scenes,
        "shots": shots,
    })
}

/// Coverage a director would reach for first; the model may choose otherwise.
fn coverage_hint(beat_type: &str, props: &[String]) -> String {
    let mut hints = vec![match beat_type {
        "setup" => "wide or empty view that places everyone before any close-up",
        "hook" => "open close or on an insert and push_in",
        "turn" => "establish the two sides, then shot/reverse and hold on the listener's reaction",
        "reveal" => {
            "show the reaction before the information, or reverse that order only with a reason"
        }
        "reaction" => "medium_close or close on the listener, static or a slow push_in",
        "action" => "wide or track that keeps geography, cut on the action",
        "resolution" => "step back with a wider size or pull_out",
        _ => "",
    }
    .to_string()];
    if !props.is_empty() {
        hints.push(format!("insert on {}", props.join(", ")));
    }
    hints.retain(|hint| !hint.is_empty());
    hints.join("; ")
}

fn rows<'a>(value: &'a Value, key: &str) -> &'a [Value] {
    value
        .get(key)
        .and_then(Value::as_array)
        .map(Vec::as_slice)
        .unwrap_or(&[])
}

fn text(value: &Value, key: &str) -> String {
    value
        .get(key)
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string()
}

fn id_of(value: &Value, key: &str) -> String {
    value
        .get(key)
        .or_else(|| value.get("id"))
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string()
}

fn lines(value: &Value) -> Value {
    json!([
        value
            .get("source_start_line")
            .cloned()
            .unwrap_or(Value::Null),
        value.get("source_end_line").cloned().unwrap_or(Value::Null)
    ])
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn write_many_rejects_paths_outside_artifacts() {
        let temp = tempfile::tempdir().expect("temp");
        for path in [
            "pipeline.json",
            "artifacts/../pipeline.json",
            "artifacts/a.txt",
            "/etc/x.json",
        ] {
            let result = write_many(
                temp.path(),
                &json!({"files": [{"path": path, "content": {}}]}),
            );
            assert!(result.is_err(), "{path} should be rejected");
        }
        let result = write_many(
            temp.path(),
            &json!({"files": [
                {"path": "artifacts/story.json", "content": {"logline": "一次问候"}},
                {"path": "entities/props/prp_key.json", "content": {"name": "钥匙", "decision": "create"}}
            ]}),
        )
        .expect("batch write");
        assert_eq!(result["count"], 2);
        assert!(temp.path().join("entities/props/prp_key.json").exists());

        write_many(
            temp.path(),
            &json!({"files": [{"path": "entities/props/prp_key.json", "merge": true, "content": {"body": "黄铜钥匙"}}]}),
        )
        .expect("merge write");
        let merged = crate::library::read_json(&temp.path().join("entities/props/prp_key.json"))
            .expect("merged prop");
        assert_eq!(merged["name"], "钥匙");
        assert_eq!(merged["body"], "黄铜钥匙");
        assert!(write_many(
            temp.path(),
            &json!({"files": [{"path": "entities/props/prp_missing.json", "merge": true, "content": {}}]}),
        )
        .is_err());
    }

    #[test]
    fn story_brief_is_compact_and_coordinate_free() {
        let pipeline = json!({
            "target_duration_sec": 60,
            "story_map": {"director_profile_id": "hook_fast", "logline": "钥匙"},
            "scene_index": [{"scene_id": "S001", "heading": "内景 房间 夜", "source_start_line": 1, "source_end_line": 2}],
            "entity_registry": {"characters": [{"character_id": "chr_lin", "name": "林", "role": "protagonist", "identity_baseline": "长文本", "looks": [{"look_id": "clk_lin", "label": "睡衣", "wardrobe": "长文本"}]}]},
            "scene_artifacts": {"S001": {
                "breakdown": {"space_id": "sp_room", "cast_present": ["chr_lin"], "dialogue_occurrences": [{"occurrence_id": "d1", "speaker_id": "chr_lin", "text": "钥匙在这里。", "source_start_line": 2, "source_end_line": 2}]},
                "analysis": {"dramatic_function": "揭示", "beats": [{"beat_id": "S001_B01", "beat_type": "hook", "source_event": "林找到钥匙", "subtext": "松了口气", "occurrence_ids": ["d1"], "source_start_line": 2, "source_end_line": 2}]}
            }},
            "scene_spaces": [{"space_id": "sp_room", "anchors": [{"anchor_id": "cam_a", "kind": "camera_station", "position": {"x": 0, "y": -3, "z": 1.5}}]}]
        });
        let brief = story_brief(&pipeline);
        assert_eq!(brief["characters"][0]["looks"][0]["label"], "睡衣");
        assert_eq!(brief["scenes"][0]["beats"][0]["subtext"], "松了口气");
        assert_eq!(brief["scenes"][0]["dialogue"][0]["lines"], json!([2, 2]));
        assert_eq!(brief["scenes"][0]["anchors"][0]["anchor_id"], "cam_a");
        let rendered = brief.to_string();
        assert!(!rendered.contains("\"position\""));
        assert!(!rendered.contains("长文本"));
    }
}
