use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;

use serde_json::{json, Value};

use crate::{
    gate::StoryCatalog,
    library::{self, sha256_hex, write_json},
    normalize,
};

pub const SCHEMA_VERSION: &str = "t1";
pub const CONTRACT_VERSION: &str = "t1:spatial-v5";

#[derive(Clone, Debug)]
pub struct PrepareOptions {
    pub scene_hints: Vec<Value>,
    pub target_duration_sec: Option<f64>,
    pub director_profile_id: Option<String>,
    pub only_scene_ids: Option<Vec<String>>,
    pub preserve_characters: bool,
    pub preserve_scenes: bool,
    pub preserve_props: bool,
}

impl Default for PrepareOptions {
    fn default() -> Self {
        Self {
            scene_hints: vec![],
            target_duration_sec: None,
            director_profile_id: None,
            only_scene_ids: None,
            preserve_characters: true,
            preserve_scenes: true,
            preserve_props: true,
        }
    }
}

#[derive(Debug)]
pub struct PreparedPipeline {
    pub pipeline: Value,
    pub catalog: Value,
    /// Scenes whose direction (shots) must be regenerated.
    pub changed_scene_ids: Vec<String>,
    /// Scenes whose story products must be regenerated; a subset of
    /// `changed_scene_ids`.
    pub story_scene_ids: Vec<String>,
    pub no_content_changes: bool,
}

pub fn saved_catalog(episode_id: &str) -> Result<Value, String> {
    let existing = library::load_latest_pipeline(episode_id).unwrap_or(json!({}));
    catalog_for(episode_id, &existing, true, true, true)
}

pub fn saved_gate_catalog(episode_id: &str) -> Result<StoryCatalog, String> {
    Ok(StoryCatalog::from_value(&saved_catalog(episode_id)?))
}

pub fn write_workspace_catalog(
    workspace: &Path,
    episode_id: &str,
    catalog: &Value,
) -> Result<(), String> {
    write_json(&workspace.join("catalog.json"), catalog)?;
    write_json(
        &workspace.join("run-context.json"),
        &json!({"episode_id": episode_id, "contract_version": CONTRACT_VERSION}),
    )
}

pub fn prepare(
    episode_id: &str,
    script: &str,
    existing: &Value,
    options: &PrepareOptions,
) -> Result<PreparedPipeline, String> {
    let scene_index = build_scene_index(script, &options.scene_hints)?;
    let source_hash = sha256_hex(script.as_bytes());
    let target_duration_sec = options
        .target_duration_sec
        .or_else(|| existing.get("target_duration_sec").and_then(Value::as_f64))
        .unwrap_or(90.0);
    if target_duration_sec <= 0.0 {
        return Err("target_duration_sec must be positive".into());
    }
    let director_profile_id = options
        .director_profile_id
        .clone()
        .filter(|value| !value.trim().is_empty())
        .or_else(|| {
            existing
                .pointer("/story_map/director_profile_id")
                .and_then(Value::as_str)
                .map(str::to_string)
        })
        .unwrap_or_else(|| "default".into());

    let old_scenes = existing
        .get("scene_index")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default()
        .into_iter()
        .filter_map(|row| Some((row.get("scene_id")?.as_str()?.to_string(), row)))
        .collect::<BTreeMap<_, _>>();
    let contract_same =
        existing.get("contract_version").and_then(Value::as_str) == Some(CONTRACT_VERSION);
    let duration_same =
        existing.get("target_duration_sec").and_then(Value::as_f64) == Some(target_duration_sec);
    let old_profile = existing
        .pointer("/story_map/director_profile_id")
        .and_then(Value::as_str)
        .unwrap_or("default");
    let profile_same = old_profile == director_profile_id;
    let has_products = existing.get("story_map").is_some()
        && existing
            .get("shot_list")
            .and_then(Value::as_array)
            .is_some_and(|rows| !rows.is_empty());
    let retain_episode_entities =
        options.preserve_characters && options.preserve_scenes && options.preserve_props;

    let all_scene_ids = scene_index
        .iter()
        .map(|row| row["scene_id"].as_str().unwrap_or("").to_string())
        .collect::<Vec<_>>();
    // Story products depend on scene bytes, contract and retained entities.
    // Duration and director profile only shape direction. A scene whose bytes
    // are unchanged but whose lines moved keeps its products, shifted.
    let mut story_changed = Vec::new();
    let mut relocations = BTreeMap::new();
    for scene in &scene_index {
        let id = scene["scene_id"].as_str().unwrap_or("").to_string();
        let old = old_scenes
            .get(&id)
            .filter(|old| old.get("source_hash") == scene.get("source_hash"));
        match old {
            Some(old) if contract_same && retain_episode_entities => {
                let delta = scene["source_start_line"].as_i64().unwrap_or(0)
                    - old
                        .get("source_start_line")
                        .and_then(Value::as_i64)
                        .unwrap_or(0);
                if delta != 0 {
                    relocations.insert(id, delta);
                }
            }
            _ => story_changed.push(id),
        }
    }
    let mut actually_changed = if duration_same && profile_same {
        story_changed.clone()
    } else {
        all_scene_ids.clone()
    };
    if !has_products {
        actually_changed = all_scene_ids.clone();
        story_changed = all_scene_ids.clone();
    }
    actually_changed.sort();
    actually_changed.dedup();

    let changed_scene_ids = if let Some(selected) = &options.only_scene_ids {
        let selected = selected.iter().map(String::as_str).collect::<BTreeSet<_>>();
        let missing = actually_changed
            .iter()
            .filter(|id| !selected.contains(id.as_str()))
            .cloned()
            .collect::<Vec<_>>();
        if !missing.is_empty() {
            return Err(format!(
                "only_scene_ids excludes changed scenes: {}",
                missing.join(", ")
            ));
        }
        scene_index
            .iter()
            .map(|row| row["scene_id"].as_str().unwrap_or("").to_string())
            .filter(|id| selected.contains(id.as_str()))
            .collect()
    } else {
        actually_changed.clone()
    };
    let story_scene_ids = if options.only_scene_ids.is_some() {
        changed_scene_ids.clone()
    } else {
        let mut ids = story_changed;
        ids.sort();
        ids.dedup();
        ids
    };

    let catalog = catalog_for(
        episode_id,
        existing,
        options.preserve_characters,
        options.preserve_scenes,
        options.preserve_props,
    )?;
    let mut pipeline = existing.clone();
    pipeline["schema_version"] = json!(SCHEMA_VERSION);
    pipeline["contract_version"] = json!(CONTRACT_VERSION);
    pipeline["script_id"] = json!(format!("script_{}", &source_hash[..12]));
    pipeline["source_hash"] = json!(source_hash);
    pipeline["target_duration_sec"] = json!(target_duration_sec);
    pipeline["speech_chars_per_sec"] = json!(crate::speech::configured_rate(episode_id));
    pipeline["scene_index"] = json!(scene_index);
    if !pipeline.get("story_map").is_some_and(Value::is_object) {
        pipeline["story_map"] = json!({});
    }
    pipeline["story_map"]["director_profile_id"] = json!(director_profile_id);
    if let Some(registry) = pipeline
        .get_mut("entity_registry")
        .and_then(Value::as_object_mut)
    {
        for (preserve, collection) in [
            (options.preserve_characters, "characters"),
            (options.preserve_scenes, "locations"),
            (options.preserve_props, "props"),
        ] {
            if !preserve {
                registry.insert(collection.into(), json!([]));
            }
        }
    }

    for (scene_id, delta) in &relocations {
        relocate_scene_lines(&mut pipeline, scene_id, *delta);
    }

    if !changed_scene_ids.is_empty() {
        let changed = changed_scene_ids
            .iter()
            .map(String::as_str)
            .collect::<BTreeSet<_>>();
        let story_rewrite = story_scene_ids
            .iter()
            .map(String::as_str)
            .collect::<BTreeSet<_>>();
        let old_scenes = pipeline
            .get("scene_artifacts")
            .and_then(Value::as_object)
            .cloned()
            .unwrap_or_default();
        let changed_spaces = old_scenes
            .iter()
            .filter(|(id, _)| story_rewrite.contains(id.as_str()))
            .filter_map(|(_, scene)| {
                scene
                    .pointer("/breakdown/space_id")
                    .and_then(Value::as_str)
                    .map(str::to_string)
            })
            .collect::<BTreeSet<_>>();
        let shared_spaces = old_scenes
            .iter()
            .filter(|(id, _)| !story_rewrite.contains(id.as_str()))
            .filter_map(|(_, scene)| {
                scene
                    .pointer("/breakdown/space_id")
                    .and_then(Value::as_str)
                    .map(str::to_string)
            })
            .collect::<BTreeSet<_>>();
        let mut scenes = old_scenes;
        for id in &story_rewrite {
            scenes.remove(*id);
        }
        prefill_occurrences(&mut scenes, &scene_index, script, &story_rewrite);
        pipeline["scene_artifacts"] = json!(scenes);
        if let Some(spaces) = pipeline
            .get("scene_spaces")
            .and_then(Value::as_array)
            .cloned()
        {
            pipeline["scene_spaces"] = json!(spaces
                .into_iter()
                .filter(|space| {
                    let id = space.get("space_id").and_then(Value::as_str).unwrap_or("");
                    !changed_spaces.contains(id) || shared_spaces.contains(id)
                })
                .collect::<Vec<_>>());
        }
        if let Some(shots) = pipeline.get("shot_list").and_then(Value::as_array).cloned() {
            pipeline["shot_list"] = json!(shots
                .into_iter()
                .filter(|shot| {
                    let scene_id = shot.get("scene_id").and_then(Value::as_str).unwrap_or("");
                    !changed.contains(scene_id)
                })
                .collect::<Vec<_>>());
        }
        let order = pipeline
            .get("shot_list")
            .and_then(Value::as_array)
            .map(|shots| {
                shots
                    .iter()
                    .filter_map(|shot| shot.get("shot_id").and_then(Value::as_str))
                    .collect::<Vec<_>>()
            })
            .unwrap_or_default();
        pipeline["shot_order"] = json!(order);
    }
    Ok(PreparedPipeline {
        pipeline,
        catalog,
        no_content_changes: changed_scene_ids.is_empty(),
        changed_scene_ids,
        story_scene_ids,
    })
}

/// Screenplay scenes start with their verbatim occurrences already written, so
/// the story turn only adds analysis and never retypes the script.
fn prefill_occurrences(
    scenes: &mut serde_json::Map<String, Value>,
    scene_index: &[Value],
    script: &str,
    rewrite: &BTreeSet<&str>,
) {
    let lines = script.split('\n').collect::<Vec<_>>();
    for scene in scene_index {
        let id = scene["scene_id"].as_str().unwrap_or("");
        let line = |key: &str| scene[key].as_u64().unwrap_or(0) as usize;
        let (start, end) = (line("source_start_line"), line("source_end_line"));
        if !rewrite.contains(id) || start == 0 {
            continue;
        }
        if let Some((dialogue, actions)) = crate::script_scan::occurrences(id, &lines, start, end) {
            scenes.insert(
                id.to_string(),
                json!({"breakdown": {
                    "scene_id": id,
                    "heading": scene["heading"],
                    "source_start_line": start,
                    "source_end_line": end,
                    "dialogue_occurrences": dialogue,
                    "action_occurrences": actions,
                }}),
            );
        }
    }
}

fn relocate_scene_lines(pipeline: &mut Value, scene_id: &str, delta: i64) {
    if let Some(scene) = pipeline.pointer_mut(&format!("/scene_artifacts/{scene_id}")) {
        shift_source_lines(scene, delta);
    }
    for collection in ["shot_list", "scene_beats"] {
        if let Some(rows) = pipeline.get_mut(collection).and_then(Value::as_array_mut) {
            for row in rows
                .iter_mut()
                .filter(|row| row.get("scene_id").and_then(Value::as_str) == Some(scene_id))
            {
                shift_source_lines(row, delta);
            }
        }
    }
}

fn shift_source_lines(value: &mut Value, delta: i64) {
    match value {
        Value::Object(map) => {
            for (key, child) in map.iter_mut() {
                if key == "source_start_line" || key == "source_end_line" {
                    if let Some(line) = child.as_i64() {
                        *child = json!(line + delta);
                    }
                } else {
                    shift_source_lines(child, delta);
                }
            }
        }
        Value::Array(rows) => {
            for row in rows {
                shift_source_lines(row, delta);
            }
        }
        _ => {}
    }
}

fn catalog_for(
    episode_id: &str,
    existing: &Value,
    preserve_characters: bool,
    preserve_scenes: bool,
    preserve_props: bool,
) -> Result<Value, String> {
    let episode = library::find_episode(episode_id)?
        .ok_or_else(|| "long video episode not found".to_string())?;
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let mut catalog = if series_id.is_empty() {
        json!({"characters": [], "locations": [], "props": []})
    } else {
        library::series_entity_catalog(series_id)?
    };
    let preserve = [preserve_characters, preserve_scenes, preserve_props];
    for (index, collection) in ["characters", "locations", "props"].iter().enumerate() {
        if !preserve[index] {
            continue;
        }
        let Some(rows) = existing
            .pointer(&format!("/entity_registry/{collection}"))
            .and_then(Value::as_array)
        else {
            continue;
        };
        for row in rows {
            let id_key = match *collection {
                "characters" => "character_id",
                "locations" => "location_id",
                _ => "prop_id",
            };
            let id = row
                .get(id_key)
                .or_else(|| row.get("element_id"))
                .or_else(|| row.get("id"))
                .and_then(Value::as_str)
                .unwrap_or("");
            if id.is_empty() {
                continue;
            }
            let mut row = row.clone();
            row[id_key] = json!(id);
            if row
                .get("scope")
                .and_then(Value::as_str)
                .unwrap_or("episode")
                == "episode"
            {
                row["owner_episode_id"] = json!(row
                    .get("owner_episode_id")
                    .and_then(Value::as_str)
                    .filter(|owner| !owner.is_empty())
                    .unwrap_or(episode_id));
            }
            let target = catalog[*collection]
                .as_array_mut()
                .expect("catalog collection");
            if let Some(current) = target.iter_mut().find(|current| {
                current
                    .get(id_key)
                    .or_else(|| current.get("id"))
                    .and_then(Value::as_str)
                    == Some(id)
            }) {
                if current.get("scope").and_then(Value::as_str) != Some("series") {
                    *current = row;
                }
            } else {
                target.push(row);
            }
        }
    }
    Ok(catalog)
}

pub fn build_scene_index(script: &str, hints: &[Value]) -> Result<Vec<Value>, String> {
    let lines = script.split('\n').collect::<Vec<_>>();
    if lines.iter().all(|line| line.trim().is_empty()) {
        return Err("script is empty".into());
    }
    let mut rows = if hints.is_empty() {
        scenes_from_headings(&lines)
    } else {
        normalize::validate_hints(&lines, hints.to_vec())?
    };
    let mut previous_end = 0;
    for (index, row) in rows.iter_mut().enumerate() {
        let start = row
            .get("source_start_line")
            .and_then(Value::as_i64)
            .unwrap_or(0) as usize;
        let end = row
            .get("source_end_line")
            .and_then(Value::as_i64)
            .unwrap_or(0) as usize;
        if start == 0 || end < start || end > lines.len() || start as i64 != previous_end + 1 {
            return Err("scene_index must be ordered, contiguous and complete".into());
        }
        row["scene_id"] = json!(format!("S{:03}", index + 1));
        previous_end = end as i64;
        // Keep blank lines for stable legacy hashes, but do not let episode
        // title or production metadata edits invalidate the first scene.
        let hash_source = lines[start - 1..end]
            .iter()
            .filter(|line| line.trim().is_empty() || !crate::script_scan::is_document_header(line))
            .copied()
            .collect::<Vec<_>>()
            .join("\n");
        row["source_hash"] = json!(sha256_hex(hash_source.as_bytes()));
        if row
            .get("heading")
            .and_then(Value::as_str)
            .unwrap_or("")
            .trim()
            .is_empty()
        {
            row["heading"] = json!(lines[start - 1].trim());
        }
    }
    if rows
        .last()
        .and_then(|row| row.get("source_end_line"))
        .and_then(Value::as_i64)
        != Some(lines.len() as i64)
    {
        return Err("scene_index does not cover the last source line".into());
    }
    Ok(rows)
}

fn scenes_from_headings(lines: &[&str]) -> Vec<Value> {
    let mut scene_starts = lines
        .iter()
        .enumerate()
        .filter_map(|(index, line)| {
            if is_scene_heading(line) {
                Some((index + 1, line.trim().to_string()))
            } else {
                None
            }
        })
        .collect::<Vec<_>>();
    if scene_starts.is_empty() {
        return vec![json!({
            "heading": "无显式场头 / 单场",
            "source_start_line": 1,
            "source_end_line": lines.len(),
            "synopsis": "",
        })];
    }
    if scene_starts[0].0 != 1 {
        let before = &lines[..scene_starts[0].0 - 1];
        if before
            .iter()
            .all(|line| crate::script_scan::is_document_header(line))
        {
            // Episode title / metadata lines travel inside the first scene's
            // contiguous range, without inventing a non-narrative scene.
            scene_starts[0].0 = 1;
        } else {
            scene_starts.insert(0, (1, "场头前引文".to_string()));
        }
    }
    scene_starts
        .iter()
        .enumerate()
        .map(|(index, (start, heading))| {
            let end = scene_starts
                .get(index + 1)
                .map(|row| row.0)
                .unwrap_or(lines.len() + 1)
                - 1;
            json!({
                "heading": heading,
                "source_start_line": start,
                "source_end_line": end,
                "synopsis": "",
            })
        })
        .collect()
}

pub(crate) fn is_scene_heading(line: &str) -> bool {
    let line = line.trim();
    let upper = line.to_ascii_uppercase();
    upper.starts_with("INT.")
        || upper.starts_with("EXT.")
        || upper.starts_with("INT ")
        || upper.starts_with("EXT ")
        || line.starts_with("内景")
        || line.starts_with("外景")
        || is_numbered_heading(line)
}

/// 第N场 followed by nothing, a separator, or a time or place word, so prose
/// such as 第二天广场上 or 第一场雨 is not read as a heading.
fn is_numbered_heading(line: &str) -> bool {
    let Some(rest) = line.strip_prefix('第').map(str::trim_start) else {
        return false;
    };
    let after = rest.trim_start_matches(|c: char| {
        c.is_ascii_digit() || "０１２３４５６７８９零一二三四五六七八九十百两 ".contains(c)
    });
    let Some(tail) = after.strip_prefix('场') else {
        return false;
    };
    after.len() < rest.len()
        && tail
            .chars()
            .next()
            .is_none_or(|c| !c.is_alphanumeric() || "日夜晨昏清傍黄内外景".contains(c))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_real_headings_count_as_scene_headings() {
        for line in [
            "内景 病房 夜",
            "INT. ROOM - NIGHT",
            "第一场",
            "第 12 场 日 内",
            "第3场：天台",
            "第二场夜",
        ] {
            assert!(is_scene_heading(line), "{line}");
        }
        for line in [
            "清晨，她一个人走到广场",
            "第二天广场上站满了人",
            "第一场雨下了整夜",
            "第场",
            "他错过了开场",
        ] {
            assert!(!is_scene_heading(line), "{line}");
        }
    }

    #[test]
    fn prefill_writes_occurrences_only_for_rewritten_screenplay_scenes() {
        let script = "内景 房间 夜\n甲：你好。\n外景 街道 日\n他低声说：“走。”";
        let index = build_scene_index(script, &[]).unwrap();
        let mut scenes = serde_json::Map::new();
        prefill_occurrences(&mut scenes, &index, script, &["S001", "S002"].into());
        assert_eq!(scenes.len(), 1);
        let row = &scenes["S001"]["breakdown"]["dialogue_occurrences"][0];
        assert_eq!(row["speaker_name"], "甲");
        assert_eq!(row["source_start_line"], 2);
        scenes.clear();
        prefill_occurrences(&mut scenes, &index, script, &["S002"].into());
        assert!(scenes.is_empty());
    }

    #[test]
    fn prose_without_headings_defaults_to_one_scene() {
        let rows =
            build_scene_index("第一章\n\n甲走进房间。\n甲：你好。", &[]).expect("scene index");
        assert_eq!(rows.len(), 1);
        assert_eq!(rows[0]["source_start_line"], 1);
        assert_eq!(rows[0]["source_end_line"], 4);
        assert_eq!(rows[0]["scene_id"], "S001");
    }

    #[test]
    fn episode_title_before_headings_stays_in_first_scene_without_a_prelude_scene() {
        let script = "第1集 雨夜录音\n编剧：某甲\n\n内景 传达室 夜\n林夏：你是谁？\n外景 街道 夜\n她跑出门。";
        let index = build_scene_index(script, &[]).unwrap();
        assert_eq!(index.len(), 2);
        assert_eq!(index[0]["source_start_line"], 1);
        assert_eq!(index[0]["source_end_line"], 5);
        assert_eq!(index[0]["heading"], "内景 传达室 夜");
        let lines: Vec<&str> = script.split('\n').collect();
        let (d, a) = crate::script_scan::occurrences("S001", &lines, 1, 5).unwrap();
        assert_eq!((d.len(), a.len()), (1, 0));

        let renamed = script
            .replace("第1集 雨夜录音", "第1集 另一个集名")
            .replace("编剧：某甲", "编剧：某乙");
        assert_eq!(
            index[0]["source_hash"],
            build_scene_index(&renamed, &[]).unwrap()[0]["source_hash"]
        );
        let changed_story = script.replace("你是谁？", "你在哪？");
        assert_ne!(
            index[0]["source_hash"],
            build_scene_index(&changed_story, &[]).unwrap()[0]["source_hash"]
        );

        // Narrative cold-open prose before a heading is a real prelude scene.
        let cold =
            build_scene_index("雨点砸在铁门上。\n内景 传达室 夜\n林夏：进来。", &[]).unwrap();
        assert_eq!(cold.len(), 2);
        assert_eq!(cold[0]["heading"], "场头前引文");
    }

    #[test]
    fn explicit_headings_create_locked_contiguous_scenes() {
        let rows = build_scene_index("内景 房间 夜\n甲：你好。\n外景 街道 日\n甲离开。", &[])
            .expect("scene index");
        assert_eq!(rows.len(), 2);
        assert_eq!(rows[0]["source_end_line"], 2);
        assert_eq!(rows[1]["source_start_line"], 3);
        assert_ne!(rows[0]["source_hash"], rows[1]["source_hash"]);
    }

    #[test]
    fn golden_eval_scripts_split_into_their_expected_scenes() {
        let dir =
            std::path::PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/scripts");
        let mut seen = 0;
        for entry in std::fs::read_dir(&dir).expect("fixture dir") {
            let path = entry.expect("fixture").path();
            if path.extension().and_then(|ext| ext.to_str()) != Some("txt") {
                continue;
            }
            let script = std::fs::read_to_string(&path).expect("script");
            let meta: Value = serde_json::from_str(
                &std::fs::read_to_string(path.with_extension("json")).expect("fixture meta"),
            )
            .expect("fixture meta json");
            let rows = build_scene_index(&script, &[]).expect("scene index");
            let expected = meta
                .pointer("/expect/min_scenes")
                .and_then(Value::as_u64)
                .unwrap_or(1) as usize;
            assert!(
                rows.len() >= expected,
                "{}: {} scenes",
                path.display(),
                rows.len()
            );
            seen += 1;
        }
        assert!(seen >= 3, "expected at least three golden scripts");
    }

    #[test]
    fn prepare_bootstraps_fresh_episode_and_reuses_unchanged_scene_hashes() {
        let temp = crate::paths::TestWorkspace::new();
        let series = library::create_series("测试", json!({})).expect("series");
        let series_id = series["id"].as_str().unwrap();
        library::update_series(
            series_id,
            None,
            Some(json!({"characters":[{"id":"char_lin","name":"林","role":"protagonist"}]})),
        )
        .expect("series roster");
        let created = library::create_series_episode(series_id, "第一集", 1).expect("episode");
        let episode_id = created["episode"]["id"].as_str().unwrap();
        let script = "内景 房间 夜\n林：你好。";
        let first = prepare(episode_id, script, &json!({}), &PrepareOptions::default())
            .expect("fresh prepare");
        assert_eq!(first.changed_scene_ids, vec!["S001"]);
        assert!(!first.no_content_changes);
        assert_eq!(first.pipeline["scene_index"][0]["source_end_line"], 2);
        assert_eq!(first.catalog["characters"][0]["character_id"], "char_lin");
        let mut to_save = first.pipeline.clone();
        to_save["entity_registry"] = json!({"characters":[{"character_id":"char_new","name":"新角色","scope":"episode","owner_episode_id":episode_id}],"locations":[],"props":[]});
        library::save_pipeline(episode_id, &to_save).expect("save episode entities");
        assert!(!temp
            .dir
            .path()
            .join("library/series")
            .join(series_id)
            .join("entities/characters/char_new.json")
            .exists());
        let episode = library::find_episode(episode_id)
            .expect("find episode")
            .expect("episode");
        assert!(episode
            .path
            .parent()
            .unwrap()
            .join("entities/characters/char_new.json")
            .exists());

        let mut existing = first.pipeline.clone();
        existing["story_map"]["logline"] = json!("一次问候");
        existing["shot_list"] =
            json!([{"shot_id":"S001_SH01","scene_id":"S001","source_beat_ids":["S001_B01"]}]);
        let unchanged = prepare(episode_id, script, &existing, &PrepareOptions::default())
            .expect("unchanged prepare");
        assert!(unchanged.no_content_changes);
        assert!(unchanged.changed_scene_ids.is_empty());

        let changed = prepare(
            episode_id,
            "内景 房间 夜\n林：再见。",
            &existing,
            &PrepareOptions::default(),
        )
        .expect("changed prepare");
        assert_eq!(changed.changed_scene_ids, vec!["S001"]);
        assert_eq!(changed.story_scene_ids, vec!["S001"]);
        assert!(changed.pipeline["shot_list"].as_array().unwrap().is_empty());

        let two = "内景 房间 夜\n林：你好。\n外景 街道 日\n林离开。";
        let mut two_scene = prepare(episode_id, two, &json!({}), &PrepareOptions::default())
            .expect("two scenes")
            .pipeline;
        two_scene["story_map"]["logline"] = json!("离开");
        two_scene["scene_artifacts"] = json!({
            "S001": {"breakdown": {"action_occurrences": []}},
            "S002": {"breakdown": {"action_occurrences": [{"text": "林离开。", "source_start_line": 4, "source_end_line": 4}]}}
        });
        two_scene["shot_list"] = json!([
            {"shot_id": "S001_SH01", "scene_id": "S001", "source_start_line": 2, "source_end_line": 2},
            {"shot_id": "S002_SH01", "scene_id": "S002", "source_start_line": 4, "source_end_line": 4}
        ]);
        let shifted = prepare(
            episode_id,
            "内景 房间 夜\n林：你好。\n林坐下。\n外景 街道 日\n林离开。",
            &two_scene,
            &PrepareOptions::default(),
        )
        .expect("shifted prepare");
        assert_eq!(shifted.changed_scene_ids, vec!["S001"]);
        assert_eq!(shifted.story_scene_ids, vec!["S001"]);
        assert_eq!(
            shifted.pipeline["scene_artifacts"]["S002"]["breakdown"]["action_occurrences"][0]
                ["source_start_line"],
            5
        );
        assert_eq!(shifted.pipeline["shot_list"][0]["shot_id"], "S002_SH01");
        assert_eq!(shifted.pipeline["shot_list"][0]["source_end_line"], 5);

        let longer = prepare(
            episode_id,
            two,
            &two_scene,
            &PrepareOptions {
                target_duration_sec: Some(120.0),
                ..PrepareOptions::default()
            },
        )
        .expect("duration-only prepare");
        assert_eq!(longer.changed_scene_ids, vec!["S001", "S002"]);
        assert!(longer.story_scene_ids.is_empty());
        assert!(longer.pipeline["scene_artifacts"]["S002"].is_object());
        assert!(longer.pipeline["shot_list"].as_array().unwrap().is_empty());

        library::promote_episode_entity(episode_id, &json!({
            "kind":"character","entity_id":"char_new","entity":{
                "character_id":"char_new","name":"新角色","role":"supporting","scope":"episode",
                "default_look_id":"clk_new","looks":[{"look_id":"clk_new","character_id":"char_new","label":"本集","wardrobe":"灰色外套","scope":"episode"}]
            }
        })).expect("promote character and look");
        let current = library::load_latest_pipeline(episode_id).expect("current registry");
        assert_eq!(
            current["entity_registry"]["characters"][0]["decision"],
            "reuse"
        );
        assert_eq!(
            current["entity_registry"]["characters"][0]["scope"],
            "series"
        );
        let mut with_scene_prop = current.clone();
        with_scene_prop["entity_registry"]["locations"] = json!([{"location_id":"loc_new","name":"新场景","scope":"episode","owner_episode_id":episode_id}]);
        with_scene_prop["entity_registry"]["props"] = json!([{"prop_id":"prp_new","name":"新道具","body":"银色金属外壳","scope":"episode","owner_episode_id":episode_id}]);
        library::save_pipeline(episode_id, &with_scene_prop).expect("scene and prop drafts");
        library::promote_episode_entity(episode_id, &json!({"kind":"scene","entity_id":"loc_new","entity":{"location_id":"loc_new","name":"新场景","default_look_id":"llk_new","looks":[{"look_id":"llk_new","location_id":"loc_new","label":"夜景","base_lighting":"冷色顶灯","scope":"episode"}]}})).expect("promote scene");
        library::promote_episode_entity(episode_id, &json!({"kind":"prop","entity_id":"prp_new","entity":{"prop_id":"prp_new","name":"新道具","body":"银色金属外壳","scope":"episode"}})).expect("promote prop");

        let other = library::create_series_episode(series_id, "第二集", 1).expect("other episode");
        let other_id = other["episode"]["id"].as_str().unwrap();
        let other_catalog = saved_catalog(other_id).expect("other episode catalog");
        let promoted = other_catalog["characters"]
            .as_array()
            .unwrap()
            .iter()
            .find(|row| row["character_id"] == "char_new")
            .expect("promoted character visible to new episode");
        assert_eq!(promoted["looks"][0]["look_id"], "clk_new");
        assert_eq!(promoted["looks"][0]["wardrobe"], "灰色外套");
        let scene = other_catalog["locations"]
            .as_array()
            .unwrap()
            .iter()
            .find(|row| row["location_id"] == "loc_new")
            .expect("series scene visible");
        assert_eq!(scene["looks"][0]["base_lighting"], "冷色顶灯");
        let prop = other_catalog["props"]
            .as_array()
            .unwrap()
            .iter()
            .find(|row| row["prop_id"] == "prp_new")
            .expect("series prop visible");
        assert_eq!(prop["body"], "银色金属外壳");
    }
    #[test]
    fn supplied_hints_keep_complete_coverage_and_add_hashes() {
        let hints =
            vec![json!({"heading":"内景 房间 夜","source_start_line":1,"source_end_line":2})];
        let rows = build_scene_index("内景 房间 夜\n甲：你好。", &hints).expect("hints");
        assert_eq!(rows.len(), 1);
        assert!(rows[0]["source_hash"].as_str().unwrap().len() == 64);
    }
}
