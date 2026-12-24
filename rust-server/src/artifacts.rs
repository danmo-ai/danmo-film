//! Template artifacts live as one JSON file each.
//! `pipeline.json` keeps the episode index. Loaders assemble the in-memory
//! pipeline the gates and workbench already read.

use std::{
    fs,
    path::{Path, PathBuf},
};

use serde_json::{json, Map, Value};

#[cfg(test)]
use crate::library::now_rfc3339;
use crate::library::{read_json, write_json};

const PRODUCT_KEYS: &[&str] = &[
    "story_map",
    "global_beats",
    "episode_exit",
    "continuity_report",
    "scene_artifacts",
    "scene_spaces",
    "shot_list",
    "generation_packages",
    "entity_registry",
];

const INDEX_KEYS: &[&str] = &[
    "schema_version",
    "contract_version",
    "script_id",
    "source_hash",
    "locale",
    "target_duration_sec",
    "speech_chars_per_sec",
    "title",
    "scene_index",
    "shot_order",
    "workflow",
    "source_path",
];

const STORY_KEYS: &[&str] = &[
    "logline",
    "genre",
    "mood",
    "director_profile_id",
    "character_ids",
    "location_ids",
    "open_questions",
];

const SCENE_INDEX_KEYS: &[&str] = &[
    "scene_id",
    "heading",
    "int_ext",
    "location_text",
    "story_time",
    "source_start_line",
    "source_end_line",
    "source_hash",
    "synopsis",
];

const BREAKDOWN_KEYS: &[&str] = &[
    "scene_id",
    "heading",
    "source_start_line",
    "source_end_line",
    "story_time",
    "weather",
    "light",
    "atmosphere",
    "set_dressing",
    "location_id",
    "location_look_id",
    "space_id",
    "cast_present",
    "cast_state",
    "dialogue_occurrences",
    "action_occurrences",
];

const ANALYSIS_KEYS: &[&str] = &[
    "scene_id",
    "dramatic_function",
    "entry_state",
    "exit_state",
    "pov_character_id",
    "dramatic_question",
    "axis",
    "blocking",
    "emotional_arc",
    "size_rhythm",
    "open_questions",
];

/// The director's per-scene plan, written before the shots.
const STAGING_KEYS: &[&str] = &[
    "axis",
    "blocking",
    "key_light",
    "emotional_arc",
    "size_rhythm",
    "positions",
    "moves",
];

const BEAT_KEYS: &[&str] = &[
    "beat_id",
    "beat_type",
    "source_event",
    "objective",
    "obstacle",
    "tactic",
    "subtext",
    "value_shift",
    "occurrence_ids",
    "source_start_line",
    "source_end_line",
];

const SPACE_KEYS: &[&str] = &[
    "space_id",
    "world_set_id",
    "location_id",
    "name",
    "units",
    "up_axis",
    "entities",
    "anchors",
];

const SHOT_KEYS: &[&str] = &[
    "shot_id",
    "source_beat_ids",
    "shot_size",
    "shot_function",
    "camera_angle",
    "camera_move",
    "duration_sec",
    "spatial_intent",
    "transition_in",
    "control_mode",
    "source_start_line",
    "source_end_line",
    "excerpt",
    "dialogue_lines",
    "cast_bindings",
    "prop_ids",
    "composition",
    "performance",
    "start_visual",
    "end_visual",
    "video_prompt",
    "audio_prompt",
    "negative_prompt",
    "spatial",
    "input_manifest_hash",
    "review_status",
];

const PACKAGE_KEYS: &[&str] = &[
    "package_id",
    "shot_id",
    "start_visual",
    "end_visual",
    "video_prompt",
    "audio_prompt",
    "negative_prompt",
    "input_manifest_hash",
    "review_status",
];

const CHARACTER_KEYS: &[&str] = &[
    "character_id",
    "scope",
    "owner_episode_id",
    "decision",
    "existing_character_id",
    "name",
    "aliases",
    "role",
    "identity_baseline",
    "visual_identity",
];

const CHARACTER_LOOK_KEYS: &[&str] = &[
    "look_id",
    "character_id",
    "decision",
    "existing_look_id",
    "scope",
    "owner_episode_id",
    "label",
    "wardrobe",
    "hair",
    "accessories",
];

const LOCATION_KEYS: &[&str] = &[
    "location_id",
    "scope",
    "owner_episode_id",
    "decision",
    "existing_location_id",
    "name",
];

const LOCATION_LOOK_KEYS: &[&str] = &[
    "look_id",
    "location_id",
    "decision",
    "existing_look_id",
    "scope",
    "owner_episode_id",
    "label",
    "body",
    "atmosphere",
    "base_lighting",
    "spatial_anchors",
];

const PROP_KEYS: &[&str] = &[
    "prop_id",
    "decision",
    "existing_prop_id",
    "scope",
    "owner_episode_id",
    "name",
    "body",
    "scene_ids",
    "holder_character_id",
];

pub fn workspace_has_products(root: &Path) -> bool {
    root.join("artifacts").is_dir() || root.join("entities").is_dir()
}

/// Scene-local beat ids like `B001` are allowed inside one scene, but the
/// direction pipeline keys beats globally. When two scenes use the same beat
/// directory name, rename both to scene-prefixed ids (`S001_B001`) before the
/// story locks and direction starts. File contents and shots in the same scene
/// are updated together.
pub fn normalize_duplicate_beat_ids(root: &Path) -> Result<usize, String> {
    let scenes_root = root.join("artifacts/scenes");
    if !scenes_root.is_dir() {
        return Ok(0);
    }
    let mut scene_dirs = fs::read_dir(&scenes_root)
        .map_err(|error| error.to_string())?
        .flatten()
        .filter(|entry| entry.path().is_dir())
        .filter_map(|entry| entry.file_name().to_str().map(str::to_string))
        .collect::<Vec<_>>();
    scene_dirs.sort();
    let mut counts = std::collections::BTreeMap::<String, usize>::new();
    let mut pairs = Vec::<(String, String, PathBuf)>::new();
    for scene_id in &scene_dirs {
        let beats_dir = scenes_root.join(scene_id).join("beats");
        let Ok(entries) = fs::read_dir(&beats_dir) else {
            continue;
        };
        let mut beat_dirs = entries
            .flatten()
            .filter(|entry| entry.path().is_dir())
            .filter_map(|entry| entry.file_name().to_str().map(str::to_string))
            .collect::<Vec<_>>();
        beat_dirs.sort();
        for beat_id in beat_dirs {
            *counts.entry(beat_id.clone()).or_insert(0) += 1;
            pairs.push((scene_id.clone(), beat_id.clone(), beats_dir.join(&beat_id)));
        }
    }
    let mut renamed = 0usize;
    for (scene_id, beat_id, old_dir) in pairs {
        if counts.get(&beat_id).copied().unwrap_or(0) <= 1 {
            continue;
        }
        let prefix = format!("{scene_id}_");
        if beat_id.starts_with(&prefix) {
            continue;
        }
        let canonical = format!("{scene_id}_{beat_id}");
        let new_dir = old_dir.with_file_name(&canonical);
        if new_dir.exists() {
            return Err(format!(
                "cannot normalize beat {beat_id} in {scene_id}: {canonical} already exists"
            ));
        }
        fs::rename(&old_dir, &new_dir).map_err(|error| error.to_string())?;
        let beat_path = new_dir.join("beat.json");
        if beat_path.exists() {
            let mut beat = read_json(&beat_path)?;
            if let Some(map) = beat.as_object_mut() {
                if map.contains_key("beat_id") {
                    map.insert("beat_id".into(), json!(canonical));
                    write_json(&beat_path, &beat)?;
                }
            }
        }
        let analysis_path = scenes_root.join(&scene_id).join("analysis.json");
        if analysis_path.exists() {
            let mut analysis = read_json(&analysis_path)?;
            if let Some(beats) = analysis.get_mut("beats").and_then(Value::as_array_mut) {
                for row in beats {
                    if row.get("beat_id").and_then(Value::as_str) == Some(beat_id.as_str()) {
                        row["beat_id"] = json!(canonical);
                    }
                }
                write_json(&analysis_path, &analysis)?;
            }
        }
        let shots_dir = new_dir.join("shots");
        if shots_dir.is_dir() {
            let replacements = [("source_beat_ids", beat_id.clone(), canonical.clone())];
            rewrite_shot_text(&shots_dir, &replacements)?;
        }
        renamed += 1;
    }
    Ok(renamed)
}

fn rewrite_shot_text(dir: &Path, replacements: &[(&str, String, String)]) -> Result<(), String> {
    let Ok(entries) = fs::read_dir(dir) else {
        return Ok(());
    };
    for entry in entries.flatten() {
        let path = entry.path();
        if path.is_dir() {
            rewrite_shot_text(&path, replacements)?;
            continue;
        }
        if path.file_name().and_then(|name| name.to_str()) != Some("shot.json") {
            continue;
        }
        let mut shot = read_json(&path)?;
        let Some(map) = shot.as_object_mut() else {
            continue;
        };
        let mut changed = false;
        for (field, old_id, new_id) in replacements {
            if let Some(ids) = map.get_mut(*field).and_then(Value::as_array_mut) {
                for id in ids {
                    if id.as_str() == Some(old_id.as_str()) {
                        *id = json!(new_id);
                        changed = true;
                    }
                }
            }
        }
        if changed {
            write_json(&path, &shot)?;
        }
    }
    Ok(())
}

pub fn load_workspace(root: &Path) -> Result<Value, String> {
    let index_path = root.join("pipeline.json");
    let mut index = if index_path.exists() {
        read_json(&index_path)?
    } else {
        json!({})
    };
    if workspace_has_products(root) {
        assemble_into(root, &root.join("entities"), &mut index)?;
        return Ok(index);
    }
    if index_path.exists() {
        return Ok(index);
    }
    Err("session workspace has no pipeline.json or artifact files".into())
}

/// Fills the character ids of occurrences read from the script: a speaker from
/// the written name, an action from the one character it names.
pub fn resolve_occurrence_speakers(root: &Path) -> Result<(), String> {
    let mut names: std::collections::BTreeMap<String, Option<String>> = Default::default();
    // Character files name their id by file name, so read them through the loader.
    for character in read_dir_values(&root.join("entities/characters"))? {
        let Some(id) = character.get("character_id").and_then(Value::as_str) else {
            continue;
        };
        let aliases = character
            .get("aliases")
            .and_then(Value::as_array)
            .into_iter()
            .flatten();
        for name in character.get("name").into_iter().chain(aliases) {
            let Some(name) = name.as_str().map(str::trim).filter(|name| !name.is_empty()) else {
                continue;
            };
            let slot = names
                .entry(name.to_string())
                .or_insert_with(|| Some(id.to_string()));
            if slot.as_deref() != Some(id) {
                *slot = None;
            }
        }
    }
    for entry in fs::read_dir(root.join("artifacts/scenes"))
        .into_iter()
        .flatten()
        .flatten()
    {
        let path = entry.path().join("breakdown.json");
        if !path.exists() {
            continue;
        }
        let mut breakdown = read_json(&path)?;
        let mut changed = false;
        let actions = breakdown
            .get_mut("action_occurrences")
            .and_then(Value::as_array_mut);
        for row in actions.into_iter().flatten() {
            let text = row.get("text").and_then(Value::as_str).unwrap_or("");
            let empty = row
                .get("character_id")
                .and_then(Value::as_str)
                .unwrap_or("")
                .is_empty();
            let named = names
                .iter()
                .filter(|(name, _)| text.contains(name.as_str()))
                .map(|(_, id)| id.as_deref())
                .collect::<std::collections::BTreeSet<_>>();
            if let (true, 1, Some(Some(id))) = (empty, named.len(), named.first()) {
                row["character_id"] = json!(id);
                changed = true;
            }
        }
        let rows = breakdown
            .get_mut("dialogue_occurrences")
            .and_then(Value::as_array_mut);
        for row in rows.into_iter().flatten() {
            let empty = row
                .get("speaker_id")
                .and_then(Value::as_str)
                .unwrap_or("")
                .is_empty();
            let found = row
                .get("speaker_name")
                .and_then(Value::as_str)
                .and_then(|name| names.get(name)?.clone());
            if let (true, Some(id)) = (empty, found) {
                row["speaker_id"] = json!(id);
                changed = true;
            }
        }
        if changed {
            write_json(&path, &breakdown)?;
        }
    }
    Ok(())
}

pub fn write_workspace(root: &Path, pipeline: &Value) -> Result<(), String> {
    fs::create_dir_all(root).map_err(|error| error.to_string())?;
    let index = split_into(root, &root.join("entities"), pipeline)?;
    write_json(&root.join("pipeline.json"), &index)
}

pub fn hydrate_episode(
    episode_dir: &Path,
    series_id: &str,
    mut pipeline: Value,
) -> Result<Value, String> {
    if embeds_products(&pipeline) {
        persist_episode(episode_dir, series_id, &pipeline)?;
        pipeline = read_json(&episode_dir.join("pipeline.json"))?;
    }
    if episode_dir.join("artifacts").is_dir() || episode_dir.join("entities").is_dir() {
        assemble_into(episode_dir, &episode_dir.join("entities"), &mut pipeline)?;
    }
    Ok(pipeline)
}

pub fn persist_episode(
    episode_dir: &Path,
    series_id: &str,
    pipeline: &Value,
) -> Result<(), String> {
    let _ = series_id; // series promotion is an explicit library action, never a parse side effect.
    let index = split_into(episode_dir, &episode_dir.join("entities"), pipeline)?;
    write_json(&episode_dir.join("pipeline.json"), &index)
}

fn embeds_products(pipeline: &Value) -> bool {
    PRODUCT_KEYS.iter().any(|key| match pipeline.get(*key) {
        Some(Value::Array(rows)) => !rows.is_empty(),
        Some(Value::Object(map)) => !map.is_empty(),
        Some(Value::Null) | None => false,
        Some(_) => true,
    })
}

fn split_into(root: &Path, entity_root: &Path, pipeline: &Value) -> Result<Value, String> {
    let mut index = pipeline.clone();
    let Some(obj) = index.as_object_mut() else {
        return Err("pipeline must be an object".into());
    };

    if let Some(story_map) = pipeline.get("story_map") {
        if story_map.is_object() {
            write_json(
                &root.join("artifacts/story.json"),
                &story_document(story_map),
            )?;
        }
    }

    let breakdowns = pipeline
        .get("scene_artifacts")
        .and_then(Value::as_object)
        .map(|scenes| {
            scenes
                .iter()
                .filter_map(|(scene_id, artifact)| {
                    artifact
                        .get("breakdown")
                        .cloned()
                        .map(|breakdown| (scene_id.clone(), breakdown))
                })
                .collect::<std::collections::BTreeMap<_, _>>()
        })
        .unwrap_or_default();
    let shot_ids = write_scene_tree(root, pipeline, &breakdowns)?;
    remove_legacy_artifact_dirs(root)?;
    write_registry(entity_root, pipeline.get("entity_registry"))?;

    if !shot_ids.is_empty() {
        obj.insert("shot_order".into(), json!(shot_ids));
    }
    for key in PRODUCT_KEYS {
        obj.remove(*key);
    }
    obj.retain(|key, _| INDEX_KEYS.contains(&key.as_str()));
    if let Some(rows) = obj.get("scene_index").and_then(Value::as_array) {
        obj.insert(
            "scene_index".into(),
            json!(rows
                .iter()
                .map(|row| keep_object(row, SCENE_INDEX_KEYS))
                .collect::<Vec<_>>()),
        );
    }
    Ok(index)
}

fn assemble_into(root: &Path, entity_root: &Path, pipeline: &mut Value) -> Result<(), String> {
    migrate_legacy_artifacts(root)?;
    fold_shot_owned_files(root)?;
    let Some(obj) = pipeline.as_object_mut() else {
        return Err("pipeline must be an object".into());
    };
    let story_path = root.join("artifacts/story.json");
    if story_path.exists() {
        let story = read_json(&story_path)?;
        if story.get("story_map").is_some() {
            if let Some(value) = story.get("story_map") {
                if !value.is_null() {
                    obj.insert("story_map".into(), story_document(value));
                }
            }
        } else if story.get("logline").is_some()
            || story.get("characters").is_some()
            || story.get("character_ids").is_some()
        {
            obj.insert("story_map".into(), story_document(&story));
        }
    }

    let tree = read_scene_tree(root)?;
    let breakdowns = tree.breakdowns;
    if !breakdowns.is_empty() || !tree.analyses.is_empty() || !tree.beats.is_empty() {
        let mut scenes = Map::new();
        for (scene_id, breakdown) in &breakdowns {
            scenes.insert(
                scene_id.clone(),
                json!({
                    "scene_id": scene_id,
                    "breakdown": breakdown,
                    "analysis": {"scene_id": scene_id, "beats": []},
                }),
            );
        }
        for (scene_id, analysis) in tree.analyses {
            let entry = scenes.entry(scene_id.clone()).or_insert_with(
                || json!({"scene_id": scene_id, "breakdown": {}, "analysis": {"beats": []}}),
            );
            entry["analysis"] = analysis;
            if entry["analysis"].get("beats").is_none() {
                entry["analysis"]["beats"] = json!([]);
            }
        }
        for (scene_id, beat) in tree.beats {
            let entry = scenes.entry(scene_id.clone()).or_insert_with(
                || json!({"scene_id": scene_id, "breakdown": {}, "analysis": {"beats": []}}),
            );
            if !entry["analysis"].get("beats").is_some_and(Value::is_array) {
                entry["analysis"]["beats"] = json!([]);
            }
            if let Some(rows) = entry["analysis"]["beats"].as_array_mut() {
                rows.push(beat);
            }
        }
        for (scene_id, staging) in tree.staging {
            let entry = scenes.entry(scene_id.clone()).or_insert_with(
                || json!({"scene_id": scene_id, "breakdown": {}, "analysis": {"beats": []}}),
            );
            entry["staging"] = staging;
        }
        for artifact in scenes.values_mut() {
            if let Some(rows) = artifact
                .pointer_mut("/analysis/beats")
                .and_then(Value::as_array_mut)
            {
                rows.sort_by(|left, right| {
                    left.get("beat_id")
                        .and_then(Value::as_str)
                        .unwrap_or("")
                        .cmp(right.get("beat_id").and_then(Value::as_str).unwrap_or(""))
                });
            }
        }
        inject_locked_scene_fields(&mut scenes, obj.get("scene_index"));
        list_cast_present(&mut scenes);
        quote_beat_events(&mut scenes);
        obj.insert("scene_artifacts".into(), Value::Object(scenes));
    }

    if !tree.spaces.is_empty() {
        let mut spaces = tree.spaces;
        for space in &mut spaces {
            if let Some(map) = space.as_object_mut() {
                map.entry("units").or_insert(json!("m"));
                map.entry("up_axis").or_insert(json!("z"));
            }
        }
        obj.insert("scene_spaces".into(), json!(spaces));
    }
    let mut shots = tree.shots;
    if !shots.is_empty() {
        order_shots(&mut shots, obj.get("shot_order"));
        let breakdown_map = breakdowns
            .iter()
            .cloned()
            .collect::<std::collections::BTreeMap<_, _>>();
        enrich_shots(&mut shots, &breakdown_map);
        let packages = shots
            .iter()
            .filter(|shot| shot_has_generation_prompt(shot))
            .map(package_from_shot)
            .collect::<Vec<_>>();
        obj.insert("shot_list".into(), json!(shots));
        if !packages.is_empty() {
            obj.insert("generation_packages".into(), json!(packages));
        }
    }
    if let Some(registry) = read_registry(entity_root)? {
        obj.insert("entity_registry".into(), registry);
    }
    let _ = obj;
    crate::gate_stages::fill_compiled_spatial(pipeline);
    Ok(())
}

struct SceneTree {
    breakdowns: Vec<(String, Value)>,
    analyses: Vec<(String, Value)>,
    staging: Vec<(String, Value)>,
    beats: Vec<(String, Value)>,
    spaces: Vec<Value>,
    shots: Vec<Value>,
    packages: Vec<Value>,
}

fn write_scene_tree(
    root: &Path,
    pipeline: &Value,
    breakdowns: &std::collections::BTreeMap<String, Value>,
) -> Result<Vec<String>, String> {
    let scenes_root = root.join("artifacts/scenes");
    fs::create_dir_all(&scenes_root).map_err(|error| error.to_string())?;
    let mut keep_scenes = Vec::new();
    if let Some(scenes) = pipeline.get("scene_artifacts").and_then(Value::as_object) {
        for (scene_id, artifact) in scenes {
            let scene_dir = scenes_root.join(scene_id);
            fs::create_dir_all(&scene_dir).map_err(|error| error.to_string())?;
            keep_scenes.push(scene_id.clone());
            if let Some(breakdown) = artifact.get("breakdown") {
                write_json(
                    &scene_dir.join("breakdown.json"),
                    &breakdown_document(breakdown),
                )?;
            }
            let staging_path = scene_dir.join("staging.json");
            if let Some(staging) = artifact.get("staging") {
                write_json(&staging_path, &keep_object(staging, STAGING_KEYS))?;
            } else if staging_path.exists() {
                fs::remove_file(&staging_path).map_err(|error| error.to_string())?;
            }
            let mut beat_ids = Vec::new();
            if let Some(analysis) = artifact.get("analysis") {
                let mut meta = analysis.clone();
                if let Some(map) = meta.as_object_mut() {
                    map.remove("beats");
                }
                let mut analysis_doc = keep_object(&meta, ANALYSIS_KEYS);
                drop_keys(&mut analysis_doc, &["scene_id"]);
                write_json(&scene_dir.join("analysis.json"), &analysis_doc)?;
                if let Some(beats) = analysis.get("beats").and_then(Value::as_array) {
                    for beat in beats {
                        let beat_id = beat
                            .get("beat_id")
                            .and_then(Value::as_str)
                            .unwrap_or("")
                            .trim();
                        if beat_id.is_empty() {
                            continue;
                        }
                        let beat_dir = scene_dir.join("beats").join(beat_id);
                        fs::create_dir_all(&beat_dir).map_err(|error| error.to_string())?;
                        let mut beat_doc = keep_object(beat, BEAT_KEYS);
                        drop_keys(&mut beat_doc, &["beat_id", "scene_id"]);
                        write_json(&beat_dir.join("beat.json"), &beat_doc)?;
                        beat_ids.push(beat_id.to_string());
                    }
                }
            }
            remove_missing_dirs(&scene_dir.join("beats"), &beat_ids)?;
        }
    }
    if let Some(spaces) = pipeline.get("scene_spaces").map(space_rows) {
        if let Some(rows) = spaces.as_array() {
            for space in rows {
                for scene_id in scenes_for_space(space, breakdowns, pipeline)? {
                    let scene_dir = scenes_root.join(&scene_id);
                    fs::create_dir_all(&scene_dir).map_err(|error| error.to_string())?;
                    if !keep_scenes.iter().any(|id| id == &scene_id) {
                        keep_scenes.push(scene_id);
                    }
                    let mut space_doc = space_document(space);
                    drop_keys(&mut space_doc, &["units", "up_axis"]);
                    write_json(&scene_dir.join("space.json"), &space_doc)?;
                }
            }
        }
    }
    let shots = pipeline
        .get("shot_list")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let packages = pipeline
        .get("generation_packages")
        .map(package_rows)
        .and_then(|value| value.as_array().cloned())
        .unwrap_or_default();
    let mut shot_ids = Vec::new();
    let mut keep_shots: std::collections::BTreeMap<(String, String), Vec<String>> =
        std::collections::BTreeMap::new();
    for shot in &shots {
        let shot_id = row_id(shot, &["shot_id"]);
        if shot_id.is_empty() {
            continue;
        }
        let (scene_id, beat_id) = shot_parent(shot)?;
        if !keep_scenes.iter().any(|id| id == &scene_id) {
            keep_scenes.push(scene_id.clone());
        }
        let shot_dir = scenes_root
            .join(&scene_id)
            .join("beats")
            .join(&beat_id)
            .join("shots")
            .join(&shot_id);
        fs::create_dir_all(&shot_dir).map_err(|error| error.to_string())?;
        let package = packages
            .iter()
            .find(|row| row.get("shot_id").and_then(Value::as_str) == Some(shot_id.as_str()));
        let mut doc = shot_document(shot, breakdowns, package);
        if let Some(map) = doc.as_object_mut() {
            let ids = map
                .get("source_beat_ids")
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default();
            if ids.len() <= 1 {
                map.remove("source_beat_ids");
            }
        }
        write_json(&shot_dir.join("shot.json"), &doc)?;
        let package_path = shot_dir.join("package.json");
        if package_path.exists() {
            fs::remove_file(&package_path).map_err(|error| error.to_string())?;
        }
        keep_shots
            .entry((scene_id, beat_id))
            .or_default()
            .push(shot_id.clone());
        shot_ids.push(shot_id);
    }
    for ((scene_id, beat_id), ids) in &keep_shots {
        remove_missing_dirs(
            &scenes_root
                .join(scene_id)
                .join("beats")
                .join(beat_id)
                .join("shots"),
            ids,
        )?;
    }
    remove_missing_dirs(&scenes_root, &keep_scenes)?;
    Ok(shot_ids)
}

fn shot_parent(shot: &Value) -> Result<(String, String), String> {
    let shot_id = row_id(shot, &["shot_id"]);
    let beat_id = shot
        .get("source_beat_ids")
        .and_then(Value::as_array)
        .and_then(|ids| ids.first())
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim()
        .to_string();
    if beat_id.is_empty() {
        return Err(format!("shot {shot_id} has no beat"));
    }
    let scene_id = shot
        .get("scene_id")
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|id| !id.is_empty())
        .map(str::to_string)
        .or_else(|| beat_id.split("_B").next().map(str::to_string))
        .unwrap_or_default();
    if scene_id.is_empty() {
        return Err(format!("shot {shot_id} has no scene"));
    }
    Ok((scene_id, beat_id))
}

fn scenes_for_space(
    space: &Value,
    breakdowns: &std::collections::BTreeMap<String, Value>,
    pipeline: &Value,
) -> Result<Vec<String>, String> {
    let space_id = row_id(space, &["space_id"]);
    let mut scenes = breakdowns
        .iter()
        .filter(|(_, breakdown)| {
            breakdown.get("space_id").and_then(Value::as_str) == Some(space_id.as_str())
        })
        .map(|(scene_id, _)| scene_id.clone())
        .collect::<Vec<_>>();
    if scenes.is_empty() {
        if let Some(rows) = pipeline.get("scene_index").and_then(Value::as_array) {
            if rows.len() == 1 {
                if let Some(scene_id) = rows[0].get("scene_id").and_then(Value::as_str) {
                    scenes.push(scene_id.to_string());
                }
            }
        }
    }
    if scenes.is_empty() {
        return Err(format!("SceneSpace {space_id} is not bound to a scene"));
    }
    Ok(scenes)
}

pub fn shot_artifact_path(shot: &Value) -> String {
    let shot_id = row_id(shot, &["shot_id", "id"]);
    match shot_parent(shot) {
        Ok((scene_id, beat_id)) => {
            format!("artifacts/scenes/{scene_id}/beats/{beat_id}/shots/{shot_id}/shot.json")
        }
        Err(_) => String::new(),
    }
}

pub fn package_artifact_path(shot: &Value) -> String {
    shot_artifact_path(shot)
}

fn read_scene_tree(root: &Path) -> Result<SceneTree, String> {
    let mut tree = SceneTree {
        breakdowns: Vec::new(),
        analyses: Vec::new(),
        staging: Vec::new(),
        beats: Vec::new(),
        spaces: Vec::new(),
        shots: Vec::new(),
        packages: Vec::new(),
    };
    let scenes_root = root.join("artifacts/scenes");
    let Ok(entries) = fs::read_dir(&scenes_root) else {
        return Ok(tree);
    };
    let mut scene_ids = entries
        .flatten()
        .filter(|entry| entry.path().is_dir())
        .filter_map(|entry| entry.file_name().to_str().map(str::to_string))
        .collect::<Vec<_>>();
    scene_ids.sort();
    for scene_id in scene_ids {
        let scene_dir = scenes_root.join(&scene_id);
        let breakdown_path = scene_dir.join("breakdown.json");
        if breakdown_path.exists() {
            tree.breakdowns
                .push((scene_id.clone(), unwrap_body(read_json(&breakdown_path)?)));
        }
        let analysis_path = scene_dir.join("analysis.json");
        if analysis_path.exists() {
            tree.analyses
                .push((scene_id.clone(), unwrap_body(read_json(&analysis_path)?)));
        }
        let staging_path = scene_dir.join("staging.json");
        if staging_path.exists() {
            tree.staging
                .push((scene_id.clone(), unwrap_body(read_json(&staging_path)?)));
        }
        let space_path = scene_dir.join("space.json");
        if space_path.exists() {
            let space = unwrap_body(read_json(&space_path)?);
            let space_id = row_id(&space, &["space_id"]);
            if let Some(existing) = tree
                .spaces
                .iter()
                .find(|row| row_id(row, &["space_id"]) == space_id)
            {
                if existing != &space {
                    return Err(format!(
                        "SceneSpace {space_id} differs between scene directories"
                    ));
                }
            } else {
                tree.spaces.push(space);
            }
        }
        let beats_dir = scene_dir.join("beats");
        let Ok(beat_entries) = fs::read_dir(&beats_dir) else {
            continue;
        };
        let mut beat_ids = beat_entries
            .flatten()
            .filter(|entry| entry.path().is_dir())
            .filter_map(|entry| entry.file_name().to_str().map(str::to_string))
            .collect::<Vec<_>>();
        beat_ids.sort();
        for beat_id in beat_ids {
            let beat_dir = beats_dir.join(&beat_id);
            let beat_path = beat_dir.join("beat.json");
            if beat_path.exists() {
                let mut beat = unwrap_body(read_json(&beat_path)?);
                if let Some(map) = beat.as_object_mut() {
                    map.entry("beat_id").or_insert(json!(beat_id));
                    map.insert("scene_id".into(), json!(scene_id));
                }
                tree.beats.push((scene_id.clone(), beat));
            }
            let shots_dir = beat_dir.join("shots");
            let Ok(shot_entries) = fs::read_dir(&shots_dir) else {
                continue;
            };
            let mut shot_ids = shot_entries
                .flatten()
                .filter(|entry| entry.path().is_dir())
                .filter_map(|entry| entry.file_name().to_str().map(str::to_string))
                .collect::<Vec<_>>();
            shot_ids.sort();
            for shot_id in shot_ids {
                let shot_dir = shots_dir.join(&shot_id);
                let shot_path = shot_dir.join("shot.json");
                if shot_path.exists() {
                    let mut shot = unwrap_body(read_json(&shot_path)?);
                    if let Some(map) = shot.as_object_mut() {
                        map.entry("shot_id").or_insert(json!(shot_id));
                        map.insert("scene_id".into(), json!(scene_id));
                        let missing_beats = map
                            .get("source_beat_ids")
                            .and_then(Value::as_array)
                            .map(|ids| ids.is_empty())
                            .unwrap_or(true);
                        if missing_beats {
                            map.insert("source_beat_ids".into(), json!([beat_id]));
                        }
                    }
                    tree.shots.push(shot);
                }
                let package_path = shot_dir.join("package.json");
                if package_path.exists() {
                    let mut package = unwrap_body(read_json(&package_path)?);
                    if let Some(map) = package.as_object_mut() {
                        map.entry("shot_id").or_insert(json!(shot_id));
                        map.insert("scene_id".into(), json!(scene_id));
                    }
                    tree.packages.push(package);
                }
            }
        }
    }
    Ok(tree)
}

fn legacy_artifact_present(root: &Path) -> bool {
    [
        "scene-breakdowns",
        "scene-analyses",
        "scene-beats",
        "scene-spaces",
        "shots",
        "generation-packages",
    ]
    .iter()
    .any(|name| root.join("artifacts").join(name).is_dir())
}

fn migrate_legacy_artifacts(root: &Path) -> Result<(), String> {
    if !legacy_artifact_present(root) {
        return Ok(());
    }
    let artifacts = root.join("artifacts");
    let breakdowns = read_dir_json(&artifacts.join("scene-breakdowns"))?;
    let analyses = read_dir_json(&artifacts.join("scene-analyses"))?;
    let beats = read_dir_json(&artifacts.join("scene-beats"))?;
    let spaces = read_dir_values(&artifacts.join("scene-spaces"))?;
    let shots = read_dir_values(&artifacts.join("shots"))?;
    let packages = read_dir_values(&artifacts.join("generation-packages"))?;
    let scenes_root = artifacts.join("scenes");
    for (scene_id, breakdown) in &breakdowns {
        write_if_missing(
            &scenes_root.join(scene_id).join("breakdown.json"),
            breakdown,
        )?;
    }
    for (scene_id, analysis) in &analyses {
        let mut meta = analysis.clone();
        if let Some(map) = meta.as_object_mut() {
            map.remove("beats");
        }
        write_if_missing(&scenes_root.join(scene_id).join("analysis.json"), &meta)?;
    }
    let mut beat_scene = std::collections::BTreeMap::new();
    for (beat_id, beat) in &beats {
        let scene_id = beat
            .get("scene_id")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|id| !id.is_empty())
            .map(str::to_string)
            .or_else(|| beat_id.split("_B").next().map(str::to_string))
            .unwrap_or_default();
        if scene_id.is_empty() {
            return Err(format!("beat {beat_id} has no scene"));
        }
        let mut row = beat.clone();
        if let Some(map) = row.as_object_mut() {
            map.remove("scene_id");
            map.entry("beat_id").or_insert(json!(beat_id));
        }
        write_if_missing(
            &scenes_root
                .join(&scene_id)
                .join("beats")
                .join(beat_id)
                .join("beat.json"),
            &row,
        )?;
        beat_scene.insert(beat_id.clone(), scene_id);
    }
    let breakdown_map = breakdowns
        .iter()
        .cloned()
        .collect::<std::collections::BTreeMap<_, _>>();
    let scene_index = json!(breakdowns
        .iter()
        .map(|(scene_id, _)| json!({"scene_id": scene_id}))
        .collect::<Vec<_>>());
    for space in &spaces {
        for scene_id in
            scenes_for_space(space, &breakdown_map, &json!({"scene_index": scene_index}))?
        {
            write_if_missing(&scenes_root.join(scene_id).join("space.json"), space)?;
        }
    }
    let mut shot_parent_by_id = std::collections::BTreeMap::new();
    for shot in &shots {
        let shot_id = row_id(shot, &["shot_id"]);
        let (scene_id, beat_id) = shot_parent(shot)?;
        if let Some(known) = beat_scene.get(&beat_id) {
            if known != &scene_id {
                return Err(format!(
                    "shot {shot_id} beat {beat_id} is not under scene {scene_id}"
                ));
            }
        }
        let mut row = shot.clone();
        if let Some(map) = row.as_object_mut() {
            map.remove("scene_id");
            let ids = map
                .get("source_beat_ids")
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default();
            if ids.len() <= 1 {
                map.remove("source_beat_ids");
            }
        }
        let shot_dir = scenes_root
            .join(&scene_id)
            .join("beats")
            .join(&beat_id)
            .join("shots")
            .join(&shot_id);
        write_if_missing(&shot_dir.join("shot.json"), &row)?;
        shot_parent_by_id.insert(shot_id, (scene_id, beat_id));
    }
    for package in &packages {
        let shot_id = package
            .get("shot_id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        let Some((scene_id, beat_id)) = shot_parent_by_id.get(&shot_id) else {
            return Err(format!("package for {shot_id} has no shot"));
        };
        let mut row = package.clone();
        if let Some(map) = row.as_object_mut() {
            map.remove("scene_id");
        }
        write_if_missing(
            &scenes_root
                .join(scene_id)
                .join("beats")
                .join(beat_id)
                .join("shots")
                .join(&shot_id)
                .join("package.json"),
            &row,
        )?;
    }
    remove_legacy_artifact_dirs(root)
}

fn write_if_missing(path: &Path, value: &Value) -> Result<(), String> {
    if path.exists() {
        return Ok(());
    }
    write_json(path, value)
}

fn remove_legacy_artifact_dirs(root: &Path) -> Result<(), String> {
    for name in [
        "scene-breakdowns",
        "scene-analyses",
        "scene-beats",
        "scene-spaces",
        "shots",
        "generation-packages",
    ] {
        let path = root.join("artifacts").join(name);
        if path.exists() {
            fs::remove_dir_all(&path).map_err(|error| error.to_string())?;
        }
    }
    Ok(())
}

fn remove_missing_dirs(dir: &Path, keep: &[String]) -> Result<(), String> {
    let Ok(entries) = fs::read_dir(dir) else {
        return Ok(());
    };
    for entry in entries.flatten() {
        let path = entry.path();
        if !path.is_dir() {
            continue;
        }
        let name = entry.file_name().to_string_lossy().to_string();
        if !keep.iter().any(|id| id == &name) {
            fs::remove_dir_all(&path).map_err(|error| error.to_string())?;
        }
    }
    Ok(())
}

fn write_registry(entity_root: &Path, registry: Option<&Value>) -> Result<(), String> {
    let Some(registry) = registry else {
        return Ok(());
    };
    let characters = registry.get("characters").map(character_rows);
    let locations = registry.get("locations").map(location_rows);
    let props = registry.get("props").map(prop_rows);
    write_entity_rows(
        &entity_root.join("characters"),
        characters.as_ref(),
        &["character_id", "id"],
    )?;
    write_entity_rows(
        &entity_root.join("locations"),
        locations.as_ref(),
        &["location_id", "id"],
    )?;
    write_entity_rows(
        &entity_root.join("props"),
        props.as_ref(),
        &["prop_id", "element_id", "id"],
    )?;
    let mut character_looks = Vec::new();
    if let Some(rows) = registry.get("characters").and_then(Value::as_array) {
        for row in rows {
            let character_id = row_id(row, &["character_id", "id"]);
            if let Some(looks) = row.get("looks").and_then(Value::as_array) {
                for look in looks {
                    let mut look = look.clone();
                    if let Some(map) = look.as_object_mut() {
                        if !character_id.is_empty() {
                            map.entry("character_id").or_insert(json!(character_id));
                        }
                    }
                    character_looks.push(character_look_document(&look));
                }
            }
        }
    }
    write_entity_rows(
        &entity_root.join("character-looks"),
        Some(&json!(character_looks)),
        &["look_id", "id"],
    )?;
    let mut location_looks = Vec::new();
    if let Some(rows) = registry.get("locations").and_then(Value::as_array) {
        for row in rows {
            let location_id = row_id(row, &["location_id", "id"]);
            if let Some(looks) = row.get("looks").and_then(Value::as_array) {
                for look in looks {
                    let mut look = look.clone();
                    if let Some(map) = look.as_object_mut() {
                        if !location_id.is_empty() {
                            map.entry("location_id").or_insert(json!(location_id));
                        }
                    }
                    if look
                        .get("body")
                        .and_then(Value::as_str)
                        .unwrap_or("")
                        .is_empty()
                    {
                        if let Some(body) = row.get("body").cloned() {
                            look["body"] = body;
                        }
                    }
                    location_looks.push(location_look_document(&look));
                }
            }
        }
    }
    write_entity_rows(
        &entity_root.join("location-looks"),
        Some(&json!(location_looks)),
        &["look_id", "id"],
    )?;
    Ok(())
}

fn read_registry(entity_root: &Path) -> Result<Option<Value>, String> {
    if !entity_root.is_dir() {
        return Ok(None);
    }
    let mut characters = read_dir_values(&entity_root.join("characters"))?;
    let character_looks = read_dir_values(&entity_root.join("character-looks"))?;
    attach_looks(&mut characters, &character_looks, "character_id");
    let mut locations = read_dir_values(&entity_root.join("locations"))?;
    let location_looks = read_dir_values(&entity_root.join("location-looks"))?;
    attach_looks(&mut locations, &location_looks, "location_id");
    let props = read_dir_values(&entity_root.join("props"))?;
    if characters.is_empty() && locations.is_empty() && props.is_empty() {
        return Ok(None);
    }
    Ok(Some(json!({
        "characters": characters,
        "locations": locations,
        "props": props,
    })))
}

fn attach_looks(rows: &mut [Value], looks: &[Value], owner_key: &str) {
    for row in rows {
        let owner = row_id(row, &[owner_key, "id"]);
        let matched: Vec<Value> = looks
            .iter()
            .filter(|look| look.get(owner_key).and_then(Value::as_str) == Some(owner.as_str()))
            .cloned()
            .collect();
        if !matched.is_empty() {
            row["looks"] = json!(matched);
        }
    }
}

fn write_rows(dir: &Path, rows: Option<&Value>, id_keys: &[&str]) -> Result<Vec<String>, String> {
    let mut ids = Vec::new();
    let Some(rows) = rows.and_then(Value::as_array) else {
        return Ok(ids);
    };
    let own_id = match dir.file_name().and_then(|name| name.to_str()).unwrap_or("") {
        "characters" => "character_id",
        "character-looks" | "location-looks" => "look_id",
        "locations" => "location_id",
        "props" => "prop_id",
        _ => "",
    };
    for row in rows {
        let id = row_id(row, id_keys);
        if id.is_empty() {
            continue;
        }
        let mut stored = row.clone();
        drop_keys(&mut stored, &[own_id, "id"]);
        write_json(&dir.join(format!("{id}.json")), &stored)?;
        ids.push(id);
    }
    remove_missing(dir, &ids)?;
    Ok(ids)
}

fn write_entity_rows(dir: &Path, rows: Option<&Value>, id_keys: &[&str]) -> Result<(), String> {
    write_rows(dir, rows, id_keys).map(|_| ())
}

fn remove_missing(dir: &Path, keep: &[String]) -> Result<(), String> {
    let Ok(entries) = fs::read_dir(dir) else {
        return Ok(());
    };
    for entry in entries.flatten() {
        let path = entry.path();
        if path.extension().and_then(|ext| ext.to_str()) != Some("json") {
            continue;
        }
        let stem = path
            .file_stem()
            .and_then(|name| name.to_str())
            .unwrap_or("");
        if !keep.iter().any(|id| id == stem) {
            fs::remove_file(&path).map_err(|error| error.to_string())?;
        }
    }
    Ok(())
}

fn read_dir_json(dir: &Path) -> Result<Vec<(String, Value)>, String> {
    let mut out = Vec::new();
    let Ok(entries) = fs::read_dir(dir) else {
        return Ok(out);
    };
    for entry in entries.flatten() {
        let path = entry.path();
        if path.extension().and_then(|ext| ext.to_str()) != Some("json") {
            continue;
        }
        let id = path
            .file_stem()
            .and_then(|name| name.to_str())
            .unwrap_or("")
            .to_string();
        out.push((id, unwrap_body(read_json(&path)?)));
    }
    out.sort_by(|left, right| left.0.cmp(&right.0));
    Ok(out)
}

fn read_dir_values(dir: &Path) -> Result<Vec<Value>, String> {
    let id_key = match dir.file_name().and_then(|name| name.to_str()).unwrap_or("") {
        "characters" => "character_id",
        "character-looks" | "location-looks" => "look_id",
        "locations" => "location_id",
        "props" => "prop_id",
        _ => "",
    };
    Ok(read_dir_json(dir)?
        .into_iter()
        .map(|(id, mut value)| {
            if !id_key.is_empty() {
                if let Some(map) = value.as_object_mut() {
                    map.entry(id_key).or_insert(json!(id));
                }
            }
            value
        })
        .collect())
}

fn inject_locked_scene_fields(
    scenes: &mut serde_json::Map<String, Value>,
    scene_index: Option<&Value>,
) {
    let locked = scene_index
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter_map(|row| {
                    let scene_id = row.get("scene_id").and_then(Value::as_str)?;
                    Some((scene_id.to_string(), row.clone()))
                })
                .collect::<std::collections::BTreeMap<_, _>>()
        })
        .unwrap_or_default();
    for (scene_id, artifact) in scenes.iter_mut() {
        if let Some(map) = artifact.as_object_mut() {
            map.insert("scene_id".into(), json!(scene_id));
        }
        if let Some(breakdown) = artifact.get_mut("breakdown").and_then(Value::as_object_mut) {
            breakdown.insert("scene_id".into(), json!(scene_id));
            if let Some(scene) = locked.get(scene_id) {
                for field in ["heading", "source_start_line", "source_end_line"] {
                    if let Some(value) = scene.get(field) {
                        breakdown.insert(field.into(), value.clone());
                    }
                }
            }
        }
        if let Some(analysis) = artifact.get_mut("analysis").and_then(Value::as_object_mut) {
            analysis.insert("scene_id".into(), json!(scene_id));
        }
    }
}

fn unwrap_body(value: Value) -> Value {
    let is_legacy_envelope = value.get("kind").is_some()
        && value.get("artifact_id").is_some()
        && value.get("body").is_some_and(Value::is_object);
    if is_legacy_envelope {
        value.get("body").cloned().unwrap_or(value)
    } else {
        value
    }
}

fn order_shots(shots: &mut [Value], order: Option<&Value>) {
    let Some(order) = order.and_then(Value::as_array) else {
        shots.sort_by_key(|left| row_id(left, &["shot_id"]));
        return;
    };
    let rank = |shot: &Value| {
        let id = row_id(shot, &["shot_id"]);
        order
            .iter()
            .position(|item| item.as_str() == Some(id.as_str()))
            .unwrap_or(usize::MAX)
    };
    shots.sort_by_key(rank);
}

const STORYBOARD_MEDIA_KEYS: &[&str] = &[
    "status",
    "error",
    "segment_asset_id",
    "keyframe_asset_id",
    "preview_frame_asset_id",
    "start_frame_asset_id",
    "prev_tail_frame_asset_id",
    "start_frame_asset_ref",
    "end_frame_asset_ref",
    "end_frame_asset_id",
    "source_video_asset_ref",
    "audio_track_asset_id",
    "keyframe_takes",
    "segment_takes",
    "selected_keyframe_take_id",
    "selected_segment_take_id",
    "stale",
    "quality_tier",
    "reference_assets",
    "generation_model",
    "generation_seed",
    "asset_revision",
];

/// Storyboard rows come from the shot file and the matching generation package.
pub fn project_storyboard_shots(pipe: &Value, stored: &[Value]) -> Vec<Value> {
    let shots = pipe
        .get("shot_list")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if shots.is_empty() {
        return stored.to_vec();
    }
    let packages = pipe
        .get("generation_packages")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    shots
        .iter()
        .enumerate()
        .map(|(index, shot)| {
            let shot_id = row_id(shot, &["shot_id", "id"]);
            let stored_shot = stored
                .iter()
                .find(|row| row_id(row, &["id", "shot_id"]) == shot_id);
            let package = packages
                .iter()
                .find(|row| row_id(row, &["shot_id"]) == shot_id);
            project_one_shot(index, shot, package, stored_shot)
        })
        .collect()
}

fn project_one_shot(
    index: usize,
    shot: &Value,
    package: Option<&Value>,
    stored: Option<&Value>,
) -> Value {
    let mut row = shot.clone();
    let Some(obj) = row.as_object_mut() else {
        return shot.clone();
    };
    let shot_id = row_id(shot, &["shot_id", "id"]);
    obj.insert("id".into(), json!(shot_id));
    obj.insert("order".into(), json!(index));
    obj.insert("shot_file".into(), json!(shot_artifact_path(shot)));
    if let Some(package) = package {
        obj.insert("package_file".into(), json!(package_artifact_path(shot)));
        for key in [
            "video_prompt",
            "audio_prompt",
            "negative_prompt",
            "keyframe_prompt",
            "start_visual",
            "end_visual",
        ] {
            if let Some(value) = package.get(key) {
                obj.insert(key.into(), value.clone());
            }
        }
        let start = package
            .get("start_visual")
            .and_then(Value::as_str)
            .unwrap_or("");
        let end = package
            .get("end_visual")
            .and_then(Value::as_str)
            .unwrap_or("");
        let video = package
            .get("video_prompt")
            .and_then(Value::as_str)
            .unwrap_or("");
        obj.insert("start_visual_prompt".into(), json!(start));
        obj.insert("end_visual_prompt".into(), json!(end));
        obj.insert("visual_prompt".into(), json!(start));
        obj.insert("motion_prompt".into(), json!(video));
        obj.insert("clip_start_state".into(), json!(start));
        obj.insert("clip_end_state".into(), json!(end));
        if let Some(location_id) = package.get("location_id").cloned() {
            obj.entry("location_id").or_insert(location_id);
        }
        if let Some(look_id) = package.get("location_look_id").cloned() {
            obj.entry("location_look_id").or_insert(look_id);
        }
    }
    let look_ids = package
        .and_then(|row| row.get("look_ids"))
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter_map(Value::as_str)
                .map(str::to_string)
                .collect::<Vec<_>>()
        })
        .unwrap_or_default();
    let mut cast_looks = Vec::new();
    if let Some(bindings) = shot.get("cast_bindings").and_then(Value::as_array) {
        for binding in bindings {
            let character_id = binding
                .get("character_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            if character_id.is_empty() {
                continue;
            }
            let look_id = binding
                .get("look_id")
                .and_then(Value::as_str)
                .filter(|value| !value.is_empty())
                .map(str::to_string)
                .unwrap_or_else(|| look_for_character(character_id, &look_ids));
            cast_looks.push(json!({
                "character_id": character_id,
                "look_id": look_id,
            }));
        }
    }
    if !cast_looks.is_empty() {
        obj.insert("cast_looks".into(), json!(cast_looks));
    }
    let location_id = obj
        .get("location_id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    let location_look_id = obj
        .get("location_look_id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    if !location_id.is_empty() {
        obj.insert(
            "scene_look".into(),
            json!({
                "scene_id": location_id,
                "look_id": location_look_id,
            }),
        );
    }
    if let Some(lines) = shot.get("dialogue_lines").and_then(Value::as_array) {
        let dialogue = lines
            .iter()
            .filter_map(|line| line.get("text").and_then(Value::as_str))
            .filter(|text| !text.is_empty())
            .collect::<Vec<_>>()
            .join("\n");
        if !dialogue.is_empty() {
            obj.insert("dialogue".into(), json!(dialogue));
        }
    }
    if let Some(stored) = stored {
        for key in STORYBOARD_MEDIA_KEYS {
            if let Some(value) = stored.get(*key) {
                obj.insert((*key).into(), value.clone());
            }
        }
    }
    row
}

fn look_for_character(character_id: &str, look_ids: &[String]) -> String {
    let stem = character_id.strip_prefix("char_").unwrap_or(character_id);
    look_ids
        .iter()
        .find(|look_id| look_id.contains(stem))
        .cloned()
        .unwrap_or_default()
}

fn keep_object(value: &Value, keys: &[&str]) -> Value {
    let Some(source) = value.as_object() else {
        return value.clone();
    };
    let mut out = Map::new();
    for key in keys {
        if let Some(item) = source.get(*key) {
            if !item.is_null() {
                out.insert((*key).into(), item.clone());
            }
        }
    }
    Value::Object(out)
}

fn story_document(story: &Value) -> Value {
    let mut doc = keep_object(story, STORY_KEYS);
    if doc.get("character_ids").is_none() {
        doc["character_ids"] = json!(ids_from_rows(
            story.get("characters"),
            &["character_id", "id"],
        ));
    }
    if doc.get("location_ids").is_none() {
        doc["location_ids"] = json!(ids_from_rows(
            story.get("locations"),
            &["location_id", "id"],
        ));
    }
    doc
}

fn ids_from_rows(rows: Option<&Value>, keys: &[&str]) -> Vec<String> {
    rows.and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter_map(|row| {
                    row.as_str().map(str::to_string).or_else(|| {
                        let id = row_id(row, keys);
                        if id.is_empty() {
                            None
                        } else {
                            Some(id)
                        }
                    })
                })
                .collect()
        })
        .unwrap_or_default()
}

fn story_character(row: &Value) -> Value {
    let mut character = keep_object(row, CHARACTER_KEYS);
    if character.get("character_id").is_none() {
        if let Some(id) = row.get("id").cloned() {
            character["character_id"] = id;
        }
    }
    character
}

fn story_location(row: &Value) -> Value {
    let mut location = keep_object(row, LOCATION_KEYS);
    if location.get("location_id").is_none() {
        if let Some(id) = row.get("id").cloned() {
            location["location_id"] = id;
        }
    }
    location
}

fn drop_keys(value: &mut Value, keys: &[&str]) {
    let Some(map) = value.as_object_mut() else {
        return;
    };
    for key in keys {
        if !key.is_empty() {
            map.remove(*key);
        }
    }
}

fn breakdown_document(breakdown: &Value) -> Value {
    let mut doc = keep_object(breakdown, BREAKDOWN_KEYS);
    drop_keys(
        &mut doc,
        &[
            "scene_id",
            "heading",
            "source_start_line",
            "source_end_line",
        ],
    );
    if let Some(rows) = doc.get("dialogue_occurrences").and_then(Value::as_array) {
        doc["dialogue_occurrences"] =
            json!(rows.iter().map(occurrence_document).collect::<Vec<_>>());
    }
    if let Some(rows) = doc.get("action_occurrences").and_then(Value::as_array) {
        doc["action_occurrences"] = json!(rows
            .iter()
            .map(|row| {
                let mut item = occurrence_document(row);
                if let Some(map) = item.as_object_mut() {
                    map.remove("speaker_id");
                    map.remove("visibility");
                    if let Some(character_id) = row.get("character_id") {
                        map.insert("character_id".into(), character_id.clone());
                    }
                }
                item
            })
            .collect::<Vec<_>>());
    }
    doc
}

fn occurrence_document(row: &Value) -> Value {
    let mut item = keep_object(
        row,
        &[
            "occurrence_id",
            "speaker_name",
            "speaker_id",
            "text",
            "source_start_line",
            "source_end_line",
            "visibility",
        ],
    );
    if item.get("source_start_line").is_none() {
        if let Some(start) = row.pointer("/evidence/source_start_line") {
            item["source_start_line"] = start.clone();
        }
    }
    if item.get("source_end_line").is_none() {
        if let Some(end) = row.pointer("/evidence/source_end_line") {
            item["source_end_line"] = end.clone();
        }
    }
    item
}

fn space_rows(value: &Value) -> Value {
    let rows = value.as_array().cloned().unwrap_or_default();
    json!(rows.iter().map(space_document).collect::<Vec<_>>())
}

fn space_document(space: &Value) -> Value {
    let mut doc = keep_object(space, SPACE_KEYS);
    if let Some(rows) = doc.get("entities").and_then(Value::as_array) {
        doc["entities"] = json!(rows
            .iter()
            .map(|row| keep_object(
                row,
                &[
                    "entity_id",
                    "name",
                    "kind",
                    "shape",
                    "position",
                    "dimensions",
                    "yaw_deg",
                    "support",
                ],
            ))
            .collect::<Vec<_>>());
    }
    if let Some(rows) = doc.get("anchors").and_then(Value::as_array) {
        doc["anchors"] = json!(rows
            .iter()
            .map(|row| keep_object(
                row,
                &[
                    "anchor_id",
                    "kind",
                    "name",
                    "character_id",
                    "prop_id",
                    "position"
                ]
            ))
            .collect::<Vec<_>>());
    }
    doc
}

/// `cast_state` names everyone in the scene, so `cast_present` follows it.
fn list_cast_present(scenes: &mut Map<String, Value>) {
    for scene in scenes.values_mut() {
        let Some(breakdown) = scene.get_mut("breakdown").and_then(Value::as_object_mut) else {
            continue;
        };
        let ids = breakdown
            .get("cast_state")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(|row| row.get("character_id")?.as_str())
            .filter(|id| !id.is_empty())
            .map(|id| json!(id))
            .collect::<Vec<_>>();
        if !ids.is_empty() {
            breakdown.insert("cast_present".into(), Value::Array(ids));
        }
    }
}

/// A beat's event is the script lines it covers, so nobody has to write it.
fn quote_beat_events(scenes: &mut Map<String, Value>) {
    for scene in scenes.values_mut() {
        let texts = ["dialogue_occurrences", "action_occurrences"]
            .iter()
            .filter_map(|key| scene.pointer(&format!("/breakdown/{key}"))?.as_array())
            .flatten()
            .filter_map(|row| {
                let id = row.get("occurrence_id")?.as_str()?;
                Some((id.to_string(), row.get("text")?.as_str()?.to_string()))
            })
            .collect::<std::collections::BTreeMap<_, _>>();
        let beats = scene
            .pointer_mut("/analysis/beats")
            .and_then(Value::as_array_mut);
        for beat in beats.into_iter().flatten() {
            let written = beat.get("source_event").and_then(Value::as_str);
            if written.is_some_and(|event| !event.trim().is_empty()) {
                continue;
            }
            let event = beat
                .get("occurrence_ids")
                .and_then(Value::as_array)
                .into_iter()
                .flatten()
                .filter_map(|id| texts.get(id.as_str()?).map(String::as_str))
                .collect::<Vec<_>>()
                .join(" ");
            if !event.is_empty() {
                beat["source_event"] = json!(event);
            }
        }
    }
}

/// A shot names the occurrences it speaks; their words and speaker come from the
/// breakdown. Anything the line writes itself, such as `kind`, stays, except that
/// `voiceover` on a character's line means the character is heard from off
/// camera: a voiceover has no speaker, so keeping it would drop the line's one.
fn spoken_line(line: &Value, occurrences: &[Value]) -> Value {
    let written = line.get("text").and_then(Value::as_str).unwrap_or("");
    let source = line.get("occurrence_id").and_then(|id| {
        occurrences
            .iter()
            .find(|row| row.get("occurrence_id") == Some(id))
    });
    match (source.and_then(Value::as_object), line.as_object()) {
        (Some(source), Some(own)) if written.is_empty() => {
            let mut row = source.clone();
            row.extend(
                own.iter()
                    .filter(|(key, _)| *key != "text")
                    .map(|(key, value)| (key.clone(), value.clone())),
            );
            let has_speaker = source
                .get("speaker_id")
                .and_then(Value::as_str)
                .is_some_and(|id| !id.is_empty());
            if has_speaker && row.get("kind").and_then(Value::as_str) == Some("voiceover") {
                row.insert("kind".into(), json!("dialogue"));
                row.insert("visibility".into(), json!("off_camera"));
            }
            Value::Object(row)
        }
        _ => line.clone(),
    }
}

fn shot_document(
    shot: &Value,
    breakdowns: &std::collections::BTreeMap<String, Value>,
    package: Option<&Value>,
) -> Value {
    let mut doc = keep_object(shot, SHOT_KEYS);
    doc["dialogue_lines"] = json!(dialogue_lines_for_store(shot, breakdowns));
    if let Some(bindings) = shot.get("cast_bindings").and_then(Value::as_array) {
        let package_chars = package
            .and_then(|row| row.get("character_ids"))
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        let package_looks = package
            .and_then(|row| row.get("look_ids"))
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        doc["cast_bindings"] = json!(bindings
            .iter()
            .map(|row| {
                let mut binding = keep_object(row, &["character_id", "look_id"]);
                let missing_look = binding
                    .get("look_id")
                    .and_then(Value::as_str)
                    .map(|id| id.is_empty())
                    .unwrap_or(true);
                if missing_look {
                    let character_id = binding
                        .get("character_id")
                        .and_then(Value::as_str)
                        .unwrap_or("");
                    if let Some(index) = package_chars
                        .iter()
                        .position(|id| id.as_str() == Some(character_id))
                    {
                        if let Some(look) = package_looks.get(index) {
                            binding["look_id"] = look.clone();
                        }
                    }
                }
                binding
            })
            .collect::<Vec<_>>());
    }
    if let Some(package) = package {
        for key in [
            "start_visual",
            "end_visual",
            "video_prompt",
            "audio_prompt",
            "negative_prompt",
        ] {
            let missing = doc
                .get(key)
                .and_then(Value::as_str)
                .map(|text| text.is_empty())
                .unwrap_or(true);
            if missing {
                if let Some(value) = package.get(key) {
                    doc[key] = value.clone();
                }
            }
        }
    }
    if let Some(intent) = shot.get("spatial_intent") {
        doc["spatial_intent"] = keep_object(
            intent,
            &[
                "space_id",
                "camera_station_id",
                "camera_target_id",
                "camera_end_station_id",
                "camera_end_target_id",
                "lens_mm",
                "aspect_ratio",
                "axis_from_ref",
                "axis_to_ref",
                "entry_marks",
                "exit_marks",
                "enters",
                "exits",
                "framed",
                "side",
            ],
        );
    }
    if let Some(seam) = shot.get("transition_in") {
        doc["transition_in"] = keep_object(
            seam,
            &["kind", "continuity", "motivation", "handoff", "group_merge"],
        );
    }
    drop_keys(
        &mut doc,
        &[
            "shot_id",
            "scene_id",
            "spatial",
            "input_manifest_hash",
            "review_status",
        ],
    );
    doc
}

fn dialogue_lines_for_store(
    shot: &Value,
    breakdowns: &std::collections::BTreeMap<String, Value>,
) -> Vec<Value> {
    let scene_id = shot.get("scene_id").and_then(Value::as_str).unwrap_or("");
    let occurrences = breakdowns
        .get(scene_id)
        .and_then(|breakdown| breakdown.get("dialogue_occurrences"))
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if let Some(lines) = shot.get("dialogue_lines").and_then(Value::as_array) {
        let rows = lines
            .iter()
            .map(|line| dialogue_line_document(&spoken_line(line, &occurrences)))
            .filter(|row| {
                row.get("text")
                    .and_then(Value::as_str)
                    .map(|text| !text.is_empty())
                    .unwrap_or(false)
            })
            .collect::<Vec<_>>();
        if !rows.is_empty() {
            return rows;
        }
    }
    let ids = dialogue_occurrence_ids(shot, breakdowns);
    ids.iter()
        .filter_map(|id| {
            occurrences
                .iter()
                .find(|row| row.get("occurrence_id").and_then(Value::as_str) == Some(id.as_str()))
        })
        .map(dialogue_line_document)
        .collect()
}

fn dialogue_line_document(line: &Value) -> Value {
    let mut row = keep_object(
        line,
        &[
            "occurrence_id",
            "kind",
            "speaker_id",
            "text",
            "visibility",
            "audio_asset_id",
        ],
    );
    let kind = row
        .get("kind")
        .and_then(Value::as_str)
        .unwrap_or("dialogue");
    if kind == "voiceover" {
        if let Some(map) = row.as_object_mut() {
            map.remove("speaker_id");
        }
        if row.get("visibility").is_none() {
            row["visibility"] = json!("off_camera");
        }
    } else {
        row["kind"] = json!("dialogue");
        if row.get("visibility").is_none() {
            row["visibility"] = json!("on_camera");
        }
    }
    row
}

fn shot_has_generation_prompt(shot: &Value) -> bool {
    [
        "start_visual",
        "end_visual",
        "video_prompt",
        "audio_prompt",
        "negative_prompt",
    ]
    .iter()
    .any(|key| {
        shot.get(*key)
            .and_then(Value::as_str)
            .map(|text| !text.is_empty())
            .unwrap_or(false)
    })
}

fn package_from_shot(shot: &Value) -> Value {
    let shot_id = row_id(shot, &["shot_id", "id"]);
    json!({
        "package_id": format!("GP_{shot_id}"),
        "shot_id": shot_id,
        "scene_id": shot.get("scene_id").cloned().unwrap_or(json!("")),
        "location_id": shot.get("location_id").cloned().unwrap_or(json!("")),
        "location_look_id": shot.get("location_look_id").cloned().unwrap_or(json!("")),
        "start_visual": shot.get("start_visual").cloned().unwrap_or(json!("")),
        "end_visual": shot.get("end_visual").cloned().unwrap_or(json!("")),
        "video_prompt": shot.get("video_prompt").cloned().unwrap_or(json!("")),
        "audio_prompt": shot.get("audio_prompt").cloned().unwrap_or(json!("")),
        "negative_prompt": shot.get("negative_prompt").cloned().unwrap_or(json!("")),
    })
}

fn fold_shot_owned_files(root: &Path) -> Result<(), String> {
    let scenes_root = root.join("artifacts/scenes");
    let Ok(scene_entries) = fs::read_dir(&scenes_root) else {
        return Ok(());
    };
    let mut breakdowns = std::collections::BTreeMap::new();
    for entry in scene_entries.flatten() {
        let scene_dir = entry.path();
        if !scene_dir.is_dir() {
            continue;
        }
        let scene_id = entry.file_name().to_string_lossy().to_string();
        let breakdown_path = scene_dir.join("breakdown.json");
        if breakdown_path.exists() {
            breakdowns.insert(scene_id.clone(), unwrap_body(read_json(&breakdown_path)?));
        }
        let beats_dir = scene_dir.join("beats");
        let Ok(beat_entries) = fs::read_dir(&beats_dir) else {
            continue;
        };
        for beat in beat_entries.flatten() {
            let shots_dir = beat.path().join("shots");
            let Ok(shot_entries) = fs::read_dir(&shots_dir) else {
                continue;
            };
            for shot_entry in shot_entries.flatten() {
                let shot_dir = shot_entry.path();
                if !shot_dir.is_dir() {
                    continue;
                }
                let shot_path = shot_dir.join("shot.json");
                if !shot_path.exists() {
                    continue;
                }
                let mut shot = unwrap_body(read_json(&shot_path)?);
                if let Some(map) = shot.as_object_mut() {
                    map.entry("scene_id").or_insert(json!(scene_id));
                }
                let package_path = shot_dir.join("package.json");
                let package = if package_path.exists() {
                    Some(unwrap_body(read_json(&package_path)?))
                } else {
                    None
                };
                let doc = shot_document(&shot, &breakdowns, package.as_ref());
                let mut stored = doc;
                if let Some(map) = stored.as_object_mut() {
                    map.remove("scene_id");
                    let ids = map
                        .get("source_beat_ids")
                        .and_then(Value::as_array)
                        .cloned()
                        .unwrap_or_default();
                    if ids.len() <= 1 {
                        map.remove("source_beat_ids");
                    }
                }
                if stored != unwrap_body(read_json(&shot_path)?) || package_path.exists() {
                    write_json(&shot_path, &stored)?;
                }
                if package_path.exists() {
                    fs::remove_file(&package_path).map_err(|error| error.to_string())?;
                }
            }
        }
    }
    Ok(())
}

fn dialogue_occurrence_ids(
    shot: &Value,
    breakdowns: &std::collections::BTreeMap<String, Value>,
) -> Vec<String> {
    if let Some(ids) = shot
        .get("dialogue_occurrence_ids")
        .and_then(Value::as_array)
    {
        let ids = ids
            .iter()
            .filter_map(Value::as_str)
            .filter(|id| !id.is_empty())
            .map(str::to_string)
            .collect::<Vec<_>>();
        if !ids.is_empty() {
            return ids;
        }
    }
    let scene_id = shot.get("scene_id").and_then(Value::as_str).unwrap_or("");
    let occurrences = breakdowns
        .get(scene_id)
        .and_then(|breakdown| breakdown.get("dialogue_occurrences"))
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    shot.get("dialogue_lines")
        .and_then(Value::as_array)
        .map(|lines| {
            lines
                .iter()
                .filter_map(|line| {
                    if let Some(id) = line.get("occurrence_id").and_then(Value::as_str) {
                        if !id.is_empty() {
                            return Some(id.to_string());
                        }
                    }
                    let text = line.get("text").and_then(Value::as_str).unwrap_or("");
                    occurrences.iter().find_map(|row| {
                        (row.get("text").and_then(Value::as_str) == Some(text))
                            .then(|| {
                                row.get("occurrence_id")
                                    .and_then(Value::as_str)
                                    .unwrap_or("")
                                    .to_string()
                            })
                            .filter(|id| !id.is_empty())
                    })
                })
                .collect()
        })
        .unwrap_or_default()
}

fn enrich_shots(shots: &mut [Value], breakdowns: &std::collections::BTreeMap<String, Value>) {
    for shot in shots {
        let ids = dialogue_occurrence_ids(shot, breakdowns);
        let scene_id = shot
            .get("scene_id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        let occurrences = breakdowns
            .get(&scene_id)
            .and_then(|breakdown| breakdown.get("dialogue_occurrences"))
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        let existing = shot
            .get("dialogue_lines")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        let existing = existing
            .iter()
            .map(|line| spoken_line(line, &occurrences))
            .collect::<Vec<_>>();
        let lines = if existing.iter().any(|line| {
            line.get("text")
                .and_then(Value::as_str)
                .map(|text| !text.is_empty())
                .unwrap_or(false)
        }) {
            existing
                .iter()
                .map(|line| {
                    let mut row = line.clone();
                    if row
                        .get("speaker_name")
                        .and_then(Value::as_str)
                        .unwrap_or("")
                        .is_empty()
                    {
                        let text = line.get("text").and_then(Value::as_str).unwrap_or("");
                        if let Some(found) = occurrences
                            .iter()
                            .find(|item| item.get("text").and_then(Value::as_str) == Some(text))
                        {
                            if let Some(name) = found.get("speaker_name") {
                                row["speaker_name"] = name.clone();
                            }
                            let voiceover =
                                row.get("kind").and_then(Value::as_str) == Some("voiceover");
                            if !voiceover && row.get("speaker_id").is_none() {
                                if let Some(speaker) = found.get("speaker_id") {
                                    row["speaker_id"] = speaker.clone();
                                }
                            }
                        }
                    }
                    row
                })
                .collect::<Vec<_>>()
        } else {
            ids.iter()
                .filter_map(|id| {
                    occurrences.iter().find(|row| {
                        row.get("occurrence_id").and_then(Value::as_str) == Some(id.as_str())
                    })
                })
                .cloned()
                .collect::<Vec<_>>()
        };
        let blocking = if shot.get("blocking").is_none() {
            derived_blocking(shot)
        } else {
            None
        };
        if let Some(map) = shot.as_object_mut() {
            if let Some(breakdown) = breakdowns.get(&scene_id) {
                for key in ["location_id", "location_look_id"] {
                    if let Some(value) = breakdown.get(key) {
                        map.insert(key.into(), value.clone());
                    }
                }
            }
            map.insert("dialogue_occurrence_ids".into(), json!(ids));
            if !lines.is_empty() {
                map.insert("dialogue_lines".into(), json!(lines));
            }
            if let Some(blocking) = blocking {
                map.insert("blocking".into(), blocking);
            }
        }
    }
}

fn derived_blocking(shot: &Value) -> Option<Value> {
    let spatial = shot.get("spatial")?;
    if spatial.is_null() {
        return None;
    }
    let subjects = spatial
        .get("entry")
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .map(|row| {
                    json!({
                        "character_id": row.get("character_id").cloned().unwrap_or(json!("")),
                        "screen_side": row.get("screen_side").cloned().unwrap_or(json!("")),
                        "facing": row.get("facing").cloned().unwrap_or(json!("toward")),
                        "gaze_ref": row.get("gaze_ref").cloned().unwrap_or(Value::Null),
                    })
                })
                .collect::<Vec<_>>()
        })
        .unwrap_or_default();
    Some(json!({
        "subjects": subjects,
        "axis_id": spatial.pointer("/axis/axis_id").cloned().unwrap_or(json!("")),
        "enters": shot.pointer("/spatial_intent/enters").cloned().unwrap_or(json!([])),
        "exits": shot.pointer("/spatial_intent/exits").cloned().unwrap_or(json!([])),
    }))
}

fn package_rows(value: &Value) -> Value {
    let rows = value.as_array().cloned().unwrap_or_default();
    json!(rows
        .iter()
        .map(|row| keep_object(row, PACKAGE_KEYS))
        .collect::<Vec<_>>())
}

fn character_rows(value: &Value) -> Value {
    let rows = value.as_array().cloned().unwrap_or_default();
    json!(rows.iter().map(story_character).collect::<Vec<_>>())
}

fn location_rows(value: &Value) -> Value {
    let rows = value.as_array().cloned().unwrap_or_default();
    json!(rows.iter().map(story_location).collect::<Vec<_>>())
}

fn prop_rows(value: &Value) -> Value {
    let rows = value.as_array().cloned().unwrap_or_default();
    json!(rows.iter().map(prop_document).collect::<Vec<_>>())
}

fn prop_document(row: &Value) -> Value {
    let mut doc = keep_object(row, PROP_KEYS);
    if doc.get("prop_id").is_none() {
        let id = row_id(row, &["prop_id", "element_id", "id"]);
        if !id.is_empty() {
            doc["prop_id"] = json!(id);
        }
    }
    doc
}

fn character_look_document(row: &Value) -> Value {
    keep_object(row, CHARACTER_LOOK_KEYS)
}

fn location_look_document(row: &Value) -> Value {
    keep_object(row, LOCATION_LOOK_KEYS)
}

/// Episode state keeps shot media status. Shot products live in artifact files.
pub fn episode_media_shots(shots: &[Value]) -> Vec<Value> {
    shots
        .iter()
        .filter_map(|shot| {
            let id = row_id(shot, &["id", "shot_id"]);
            if id.is_empty() {
                return None;
            }
            let mut row = keep_object(shot, STORYBOARD_MEDIA_KEYS);
            row["id"] = json!(id);
            Some(row)
        })
        .collect()
}

fn row_id(row: &Value, keys: &[&str]) -> String {
    for key in keys {
        if let Some(id) = row.get(*key).and_then(Value::as_str) {
            if !id.is_empty() {
                return id.to_string();
            }
        }
    }
    String::new()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_saved_space_keeps_its_world_set_and_turns() {
        let space = json!({"space_id": "sp", "world_set_id": "set_1",
            "entities": [{"entity_id": "bench", "yaw_deg": 90}]});
        let saved = space_document(&space);
        assert_eq!(saved["world_set_id"], "set_1");
        assert_eq!(saved["entities"][0]["yaw_deg"], 90);
    }
    use serde_json::json;

    #[test]
    fn script_speakers_resolve_to_one_character_by_name_or_alias() {
        let dir = tempfile::tempdir().unwrap();
        let root = dir.path();
        for (id, name, aliases) in [
            ("chr_zhou", "周敏", json!(["小周"])),
            ("chr_a", "护士", json!([])),
            ("chr_b", "护士", json!([])),
        ] {
            write_json(
                &root.join(format!("entities/characters/{id}.json")),
                &json!({"name": name, "aliases": aliases}),
            )
            .unwrap();
        }
        let path = root.join("artifacts/scenes/S001/breakdown.json");
        write_json(
            &path,
            &json!({"dialogue_occurrences": [
                {"speaker_name": "小周", "speaker_id": ""},
                {"speaker_name": "护士", "speaker_id": ""},
                {"speaker_name": "周敏", "speaker_id": "chr_kept"},
            ]}),
        )
        .unwrap();
        resolve_occurrence_speakers(root).unwrap();
        let rows = read_json(&path).unwrap()["dialogue_occurrences"].clone();
        assert_eq!(rows[0]["speaker_id"], "chr_zhou");
        assert_eq!(rows[1]["speaker_id"], "");
        assert_eq!(rows[2]["speaker_id"], "chr_kept");
    }

    #[test]
    fn split_and_assemble_round_trip_keeps_shot_and_scene_files() {
        let root = std::env::temp_dir().join(format!(
            "film-artifacts-{}-{}",
            std::process::id(),
            now_rfc3339()
        ));
        let pipeline = json!({
            "script_id": "script_1",
            "scene_index": [{"scene_id": "S001"}],
            "story_map": {"logline": "钥匙"},
            "global_beats": [{"beat_id": "GB01"}],
            "scene_artifacts": {
                "S001": {
                    "scene_id": "S001",
                    "breakdown": {"scene_id": "S001", "heading": "内景", "location_id": "loc_1", "location_look_id": "llk_1"},
                    "analysis": {
                        "scene_id": "S001",
                        "dramatic_function": "hook",
                        "beats": [{"beat_id": "S001_B01", "beat_type": "hook"}]
                    }
                }
            },
            "scene_spaces": [{"space_id": "sp_1", "location_id": "loc_1"}],
            "shot_list": [
                {"shot_id": "S001_SH02", "scene_id": "S001", "source_beat_ids": ["S001_B01"]},
                {"shot_id": "S001_SH01", "scene_id": "S001", "source_beat_ids": ["S001_B01"]}
            ],
            "generation_packages": [{"package_id": "GP_S001_SH01", "shot_id": "S001_SH01"}],
            "entity_registry": {
                "characters": [{
                    "character_id": "char_a",
                    "name": "甲",
                    "scope": "episode",
                    "owner_episode_id": "ep_1",
                    "looks": [{"look_id": "look_a", "label": "默认"}]
                }],
                "locations": [{"location_id": "loc_1", "name": "房间", "scope": "episode"}],
                "props": [{"element_id": "S001_E01", "name": "钥匙", "body": "旧铜钥匙", "decision": "create", "scope": "episode", "owner_episode_id": "ep_1"}]
            }
        });
        write_workspace(&root, &pipeline).expect("write");
        assert!(root
            .join("artifacts/scenes/S001/beats/S001_B01/shots/S001_SH01/shot.json")
            .exists());
        assert!(root.join("artifacts/scenes/S001/breakdown.json").exists());
        assert!(root
            .join("artifacts/scenes/S001/beats/S001_B01/beat.json")
            .exists());
        assert!(!root.join("artifacts/shots").exists());
        assert!(!root.join("artifacts/scene-breakdowns").exists());
        assert!(root.join("entities/characters/char_a.json").exists());
        let stored_character =
            read_json(&root.join("entities/characters/char_a.json")).expect("character");
        assert_eq!(stored_character["owner_episode_id"], "ep_1");
        assert!(root.join("entities/character-looks/look_a.json").exists());
        let index = read_json(&root.join("pipeline.json")).expect("index");
        assert!(index.get("shot_list").is_none());
        assert!(index.get("scene_artifacts").is_none());
        assert_eq!(index["shot_order"][0], "S001_SH02");
        let assembled = load_workspace(&root).expect("assemble");
        assert_eq!(assembled["shot_list"][0]["shot_id"], "S001_SH02");
        assert_eq!(assembled["shot_list"][1]["shot_id"], "S001_SH01");
        assert_eq!(
            assembled["scene_artifacts"]["S001"]["analysis"]["beats"][0]["beat_id"],
            "S001_B01"
        );
        assert_eq!(
            assembled["entity_registry"]["characters"][0]["looks"][0]["look_id"],
            "look_a"
        );
        assert_eq!(assembled["story_map"]["logline"], "钥匙");
        let story = read_json(&root.join("artifacts/story.json")).expect("story");
        assert_eq!(story["logline"], "钥匙");
        assert!(story.get("story_map").is_none());
        assert!(story.get("global_beats").is_none());
        let shot =
            read_json(&root.join("artifacts/scenes/S001/beats/S001_B01/shots/S001_SH01/shot.json"))
                .expect("shot");
        assert!(shot.get("execution_ir").is_none());
        assert!(shot.get("scene_id").is_none());
        assert!(shot.get("shot_id").is_none());
        assert!(shot.get("spatial").is_none());
        assert!(shot.get("source_beat_ids").is_none());
        assert_eq!(assembled["shot_list"][1]["scene_id"], "S001");
        assert_eq!(assembled["shot_list"][1]["source_beat_ids"][0], "S001_B01");
        assert_eq!(assembled["shot_list"][1]["location_id"], "loc_1");
        assert_eq!(assembled["shot_list"][1]["location_look_id"], "llk_1");
        let prop = read_json(&root.join("entities/props/S001_E01.json")).expect("prop");
        assert_eq!(prop["owner_episode_id"], "ep_1");
        assert_eq!(prop["body"], "旧铜钥匙");
        assert_eq!(prop["decision"], "create");
        assert!(prop.get("prop_id").is_none());
        assert!(prop.get("element_id").is_none());
        assert_eq!(
            assembled["entity_registry"]["props"][0]["prop_id"],
            "S001_E01"
        );
        let stored_breakdown =
            read_json(&root.join("artifacts/scenes/S001/breakdown.json")).expect("breakdown");
        assert!(stored_breakdown.get("heading").is_none());
        assert!(stored_breakdown.get("scene_id").is_none());
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn persist_drops_fields_outside_the_template() {
        let root = std::env::temp_dir().join(format!(
            "film-artifacts-strip-{}-{}",
            std::process::id(),
            now_rfc3339()
        ));
        let pipeline = json!({
            "scene_index": [{"scene_id": "S001"}],
            "rule_findings": [{"finding_id": "r1"}],
            "story_map": {
                "logline": "钥匙",
                "core_conflict": "旧冲突",
                "characters": [{"character_id": "char_a", "name": "甲", "voice_preset_id": "x"}]
            },
            "shot_list": [{
                "shot_id": "S001_SH01",
                "scene_id": "S001",
                "source_beat_ids": ["S001_B01"],
                "shot_size": "wide",
                "dialogue_lines": [{
                    "speaker_id": "char_a",
                    "text": "钥匙",
                    "visibility": "on_camera",
                    "audio_asset_id": "fas_dub"
                }, {
                    "kind": "voiceover",
                    "text": "后来。",
                    "visibility": "off_camera"
                }],
                "prop_ids": ["S001_E01"],
                "execution_ir": {"drop": true},
                "visual_action": "旧画面"
            }],
            "generation_packages": [{
                "package_id": "GP_S001_SH01",
                "shot_id": "S001_SH01",
                "video_prompt": "固定机位",
                "keyframe_prompt": "旧首帧",
                "artifact_version": "ver_1"
            }]
        });
        write_workspace(&root, &pipeline).expect("write");
        let index = read_json(&root.join("pipeline.json")).expect("index");
        assert!(index.get("rule_findings").is_none());
        assert_eq!(index["scene_index"][0]["scene_id"], "S001");
        let shot =
            read_json(&root.join("artifacts/scenes/S001/beats/S001_B01/shots/S001_SH01/shot.json"))
                .expect("shot");
        assert_eq!(shot["dialogue_lines"][0]["audio_asset_id"], "fas_dub");
        assert_eq!(shot["shot_size"], "wide");
        assert_eq!(shot["video_prompt"], "固定机位");
        assert_eq!(shot["dialogue_lines"][0]["kind"], "dialogue");
        assert_eq!(shot["dialogue_lines"][1]["kind"], "voiceover");
        assert!(shot["dialogue_lines"][1].get("speaker_id").is_none());
        assert_eq!(shot["prop_ids"][0], "S001_E01");
        assert!(shot.get("execution_ir").is_none());
        assert!(shot.get("visual_action").is_none());
        assert!(shot.get("keyframe_prompt").is_none());
        assert!(shot.get("shot_id").is_none());
        assert!(!root
            .join("artifacts/scenes/S001/beats/S001_B01/shots/S001_SH01/package.json")
            .exists());
        let story = read_json(&root.join("artifacts/story.json")).expect("story");
        assert!(story.get("core_conflict").is_none());
        assert_eq!(story["character_ids"][0], "char_a");
        assert!(story.get("characters").is_none());
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn storyboard_projection_keeps_template_shot_and_package_fields() {
        let pipe = json!({
            "shot_list": [{
                "shot_id": "S001_SH02",
                "scene_id": "S001",
                "source_beat_ids": ["S001_B01"],
                "duration_sec": 9,
                "dialogue_lines": [{"speaker_name": "刘明", "text": "假基站！"}],
                "cast_bindings": [{"character_id": "char_liuming", "look_id": "look_liuming_default"}],
                "prop_ids": ["prp_case"],
                "spatial_intent": {"space_id": "sp_loc_command_center"},
                "control_mode": "reference",
                "video_prompt": "固定过肩中景",
                "start_visual": "举案卷",
                "end_visual": "戳屏幕",
                "audio_prompt": "拍案闷响",
                "negative_prompt": "不要字幕"
            }],
            "generation_packages": [{
                "shot_id": "S001_SH02",
                "package_id": "GP_S001_SH02",
                "video_prompt": "固定过肩中景",
                "start_visual": "举案卷",
                "end_visual": "戳屏幕",
                "audio_prompt": "拍案闷响",
                "negative_prompt": "不要字幕"
            }]
        });
        let stored = vec![json!({
            "id": "S001_SH02",
            "status": "draft",
            "segment_asset_id": "fas_keep"
        })];
        let rows = project_storyboard_shots(&pipe, &stored);
        assert_eq!(rows[0]["id"], "S001_SH02");
        assert_eq!(
            rows[0]["shot_file"],
            "artifacts/scenes/S001/beats/S001_B01/shots/S001_SH02/shot.json"
        );
        assert_eq!(
            rows[0]["package_file"],
            "artifacts/scenes/S001/beats/S001_B01/shots/S001_SH02/shot.json"
        );
        assert_eq!(rows[0]["video_prompt"], "固定过肩中景");
        assert_eq!(rows[0]["dialogue_lines"][0]["text"], "假基站！");
        assert_eq!(rows[0]["prop_ids"][0], "prp_case");
        assert_eq!(
            rows[0]["spatial_intent"]["space_id"],
            "sp_loc_command_center"
        );
        assert_eq!(rows[0]["cast_looks"][0]["look_id"], "look_liuming_default");
        assert_eq!(rows[0]["segment_asset_id"], "fas_keep");
    }

    #[test]
    fn migrate_legacy_flat_artifacts_into_the_scene_tree() {
        let root = std::env::temp_dir().join(format!(
            "film-artifacts-migrate-{}-{}",
            std::process::id(),
            now_rfc3339()
        ));
        write_json(
            &root.join("pipeline.json"),
            &json!({"scene_index": [{"scene_id": "S001"}], "shot_order": ["S001_SH01"]}),
        )
        .expect("index");
        write_json(
            &root.join("artifacts/scene-breakdowns/S001.json"),
            &json!({"scene_id": "S001", "space_id": "sp_1"}),
        )
        .expect("breakdown");
        write_json(
            &root.join("artifacts/scene-beats/S001_B01.json"),
            &json!({"beat_id": "S001_B01", "beat_type": "hook"}),
        )
        .expect("beat");
        write_json(
            &root.join("artifacts/scene-spaces/sp_1.json"),
            &json!({"space_id": "sp_1", "units": "m", "up_axis": "z"}),
        )
        .expect("space");
        write_json(
            &root.join("artifacts/shots/S001_SH01.json"),
            &json!({
                "shot_id": "S001_SH01",
                "scene_id": "S001",
                "source_beat_ids": ["S001_B01"]
            }),
        )
        .expect("shot");
        write_json(
            &root.join("artifacts/generation-packages/S001_SH01.json"),
            &json!({"package_id": "GP_S001_SH01", "shot_id": "S001_SH01", "scene_id": "S001"}),
        )
        .expect("package");
        let assembled = load_workspace(&root).expect("migrate");
        assert_eq!(assembled["shot_list"][0]["shot_id"], "S001_SH01");
        assert_eq!(assembled["shot_list"][0]["scene_id"], "S001");
        assert_eq!(assembled["shot_list"][0]["source_beat_ids"][0], "S001_B01");
        assert_eq!(assembled["scene_spaces"][0]["space_id"], "sp_1");
        assert!(!root
            .join("artifacts/scenes/S001/beats/S001_B01/shots/S001_SH01/package.json")
            .exists());
        assert!(!root.join("artifacts/shots").exists());
        let shot =
            read_json(&root.join("artifacts/scenes/S001/beats/S001_B01/shots/S001_SH01/shot.json"))
                .expect("shot");
        assert!(shot.get("scene_id").is_none());
        assert!(shot.get("source_beat_ids").is_none());
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn a_line_named_by_occurrence_carries_its_words_and_speaker() {
        let breakdowns = std::collections::BTreeMap::from([(
            "S001".to_string(),
            json!({"dialogue_occurrences": [
                {"occurrence_id": "d1", "speaker_id": "chr_lin", "text": "走吧。"},
                {"occurrence_id": "d2", "speaker_id": "chr_lin", "text": "那年冬天。"},
                {"occurrence_id": "d3", "speaker_id": "", "text": "多年以后。"}
            ]}),
        )]);
        let shot = json!({"scene_id": "S001", "dialogue_lines": [
            {"occurrence_id": "d1"},
            {"occurrence_id": "d2", "kind": "voiceover"},
            {"occurrence_id": "d3", "kind": "voiceover"}
        ]});
        assert_eq!(
            dialogue_lines_for_store(&shot, &breakdowns),
            vec![
                json!({"occurrence_id": "d1", "kind": "dialogue", "speaker_id": "chr_lin", "text": "走吧。", "visibility": "on_camera"}),
                json!({"occurrence_id": "d2", "kind": "dialogue", "speaker_id": "chr_lin", "text": "那年冬天。", "visibility": "off_camera"}),
                json!({"occurrence_id": "d3", "kind": "voiceover", "text": "多年以后。", "visibility": "off_camera"}),
            ]
        );
        let mut shots = vec![shot];
        enrich_shots(&mut shots, &breakdowns);
        assert_eq!(shots[0]["dialogue_lines"][0]["text"], "走吧。");
        assert_eq!(shots[0]["dialogue_lines"][1]["visibility"], "off_camera");
        assert_eq!(shots[0]["dialogue_lines"][2]["kind"], "voiceover");
    }

    #[test]
    fn a_beat_quotes_the_occurrences_it_covers() {
        let mut scenes = json!({"S001": {
            "breakdown": {"action_occurrences": [{"occurrence_id": "a1", "text": "她推开门。"}]},
            "analysis": {"beats": [{"beat_id": "S001_B001", "occurrence_ids": ["a1"]}]}
        }});
        quote_beat_events(scenes.as_object_mut().expect("scenes"));
        assert_eq!(
            scenes["S001"]["analysis"]["beats"][0]["source_event"],
            "她推开门。"
        );
    }

    #[test]
    fn load_injects_locked_fields_the_template_omits() {
        let root = std::env::temp_dir().join(format!(
            "film-artifacts-locked-{}-{}",
            std::process::id(),
            now_rfc3339()
        ));
        write_json(
            &root.join("pipeline.json"),
            &json!({
                "scene_index": [{
                    "scene_id": "S001",
                    "heading": "内景 房间 夜",
                    "source_start_line": 1,
                    "source_end_line": 4
                }]
            }),
        )
        .expect("index");
        fs::create_dir_all(root.join("artifacts/scenes/S001/beats/S001_B01/shots/S001_SH01"))
            .expect("dirs");
        fs::create_dir_all(root.join("entities/characters")).expect("entities");
        write_json(
            &root.join("artifacts/scenes/S001/breakdown.json"),
            &json!({"story_time": "夜", "location_id": "loc_1",
                "cast_state": [{"character_id": "chr_lin", "look_id": "clk_1", "hand_props": []}]}),
        )
        .expect("breakdown");
        write_json(
            &root.join("artifacts/scenes/S001/analysis.json"),
            &json!({"dramatic_function": "hook"}),
        )
        .expect("analysis");
        write_json(
            &root.join("artifacts/scenes/S001/beats/S001_B01/beat.json"),
            &json!({"beat_type": "hook", "source_event": "进入"}),
        )
        .expect("beat");
        write_json(
            &root.join("artifacts/scenes/S001/space.json"),
            &json!({"space_id": "sp_1", "location_id": "loc_1", "name": "房间"}),
        )
        .expect("space");
        write_json(
            &root.join("artifacts/scenes/S001/beats/S001_B01/shots/S001_SH01/shot.json"),
            &json!({"shot_size": "wide", "duration_sec": 3}),
        )
        .expect("shot");
        write_json(
            &root.join("entities/characters/chr_lin.json"),
            &json!({"name": "林", "scope": "episode", "role": "protagonist"}),
        )
        .expect("character");
        let assembled = load_workspace(&root).expect("load");
        let breakdown = &assembled["scene_artifacts"]["S001"]["breakdown"];
        assert_eq!(breakdown["scene_id"], "S001");
        assert_eq!(breakdown["heading"], "内景 房间 夜");
        assert_eq!(breakdown["cast_present"], json!(["chr_lin"]));
        assert_eq!(breakdown["source_start_line"], 1);
        assert_eq!(
            assembled["scene_artifacts"]["S001"]["analysis"]["scene_id"],
            "S001"
        );
        assert_eq!(
            assembled["scene_artifacts"]["S001"]["analysis"]["beats"][0]["beat_id"],
            "S001_B01"
        );
        assert_eq!(assembled["scene_spaces"][0]["units"], "m");
        assert_eq!(assembled["scene_spaces"][0]["up_axis"], "z");
        assert_eq!(assembled["shot_list"][0]["shot_id"], "S001_SH01");
        assert_eq!(
            assembled["entity_registry"]["characters"][0]["character_id"],
            "chr_lin"
        );
        let stored = read_json(&root.join("artifacts/scenes/S001/breakdown.json")).expect("stored");
        assert!(stored.get("heading").is_none());
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn duplicate_beat_ids_across_scenes_are_scene_prefixed() {
        let root = std::env::temp_dir().join(format!(
            "film-artifacts-beats-{}-{}",
            std::process::id(),
            now_rfc3339()
        ));
        write_json(
            &root.join("pipeline.json"),
            &json!({"scene_index": [
                {"scene_id": "S001", "source_start_line": 1, "source_end_line": 2},
                {"scene_id": "S002", "source_start_line": 3, "source_end_line": 4}
            ]}),
        )
        .expect("index");
        for (scene, line) in [("S001", 2), ("S002", 4)] {
            write_json(
                &root.join(format!("artifacts/scenes/{scene}/analysis.json")),
                &json!({"dramatic_function": "hook"}),
            )
            .expect("analysis");
            write_json(
                &root.join(format!("artifacts/scenes/{scene}/beats/B001/beat.json")),
                &json!({"beat_type": "hook", "source_start_line": line, "source_end_line": line}),
            )
            .expect("beat");
            write_json(
                &root.join(format!(
                    "artifacts/scenes/{scene}/beats/B001/shots/{scene}_SH01/shot.json"
                )),
                &json!({"shot_size": "wide", "duration_sec": 3}),
            )
            .expect("shot");
        }
        write_json(
            &root.join("artifacts/scenes/S001/beats/B002/beat.json"),
            &json!({"beat_type": "turn", "source_start_line": 2, "source_end_line": 2}),
        )
        .expect("unique beat");
        let renamed = normalize_duplicate_beat_ids(&root).expect("normalize");
        assert_eq!(renamed, 2);
        assert!(root
            .join("artifacts/scenes/S001/beats/S001_B001/beat.json")
            .exists());
        assert!(root
            .join("artifacts/scenes/S002/beats/S002_B001/beat.json")
            .exists());
        assert!(root
            .join("artifacts/scenes/S001/beats/B002/beat.json")
            .exists());
        assert!(!root.join("artifacts/scenes/S001/beats/B001").exists());
        let assembled = load_workspace(&root).expect("load");
        let s1 = assembled["scene_artifacts"]["S001"]["analysis"]["beats"]
            .as_array()
            .expect("s1 beats");
        let s2 = assembled["scene_artifacts"]["S002"]["analysis"]["beats"]
            .as_array()
            .expect("s2 beats");
        let ids = |rows: &[Value]| {
            rows.iter()
                .filter_map(|row| row["beat_id"].as_str().map(str::to_string))
                .collect::<Vec<_>>()
        };
        assert_eq!(ids(s1), vec!["B002", "S001_B001"]);
        assert_eq!(ids(s2), vec!["S002_B001"]);
        let shots = assembled["shot_list"].as_array().expect("shots");
        assert_eq!(shots[0]["source_beat_ids"], json!(["S001_B001"]));
        assert_eq!(shots[1]["source_beat_ids"], json!(["S002_B001"]));
        let _ = fs::remove_dir_all(root);
    }
}
