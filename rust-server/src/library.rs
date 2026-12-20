use std::{
    fs,
    path::{Path, PathBuf},
    time::{SystemTime, UNIX_EPOCH},
};

use serde_json::{json, Map, Value};
use sha2::{Digest, Sha256};

use crate::paths::{library_root, workspace_dir};

#[derive(Debug, Clone)]
pub struct EpisodeFile {
    pub path: PathBuf,
    pub value: Value,
}

pub fn now_stamp() -> String {
    let secs = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0);
    format!("{secs}")
}

pub fn now_rfc3339() -> String {
    chrono::Utc::now().to_rfc3339_opts(chrono::SecondsFormat::Micros, true)
}

pub fn new_id(prefix: &str) -> String {
    let nanos = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_nanos())
        .unwrap_or(0);
    format!("{prefix}{nanos:x}")
}

pub fn read_json(path: &Path) -> Result<Value, String> {
    let bytes = fs::read(path).map_err(|error| error.to_string())?;
    serde_json::from_slice(&bytes).map_err(|error| format!("{}: {error}", path.display()))
}

pub fn write_json(path: &Path, value: &Value) -> Result<(), String> {
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent).map_err(|error| error.to_string())?;
    }
    let bytes = serde_json::to_vec_pretty(value).map_err(|error| error.to_string())?;
    let tmp = path.with_extension("json.tmp");
    fs::write(&tmp, bytes).map_err(|error| error.to_string())?;
    fs::rename(&tmp, path).map_err(|error| error.to_string())
}

pub fn sha256_hex(bytes: &[u8]) -> String {
    let mut hasher = Sha256::new();
    hasher.update(bytes);
    hex::encode(hasher.finalize())
}

pub fn list_series(limit: usize) -> Result<Vec<Value>, String> {
    let dir = library_root().join("series");
    let mut rows = Vec::new();
    let entries = match fs::read_dir(&dir) {
        Ok(entries) => entries,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Ok(rows),
        Err(error) => return Err(error.to_string()),
    };
    for entry in entries.flatten() {
        if !entry.path().is_dir() {
            continue;
        }
        let path = entry.path().join("series.json");
        let Ok(row) = read_json(&path) else { continue };
        let id = row
            .get("id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        if id.is_empty() {
            continue;
        }
        rows.push(json!({
            "id": id,
            "title": row.get("title").and_then(Value::as_str).unwrap_or(""),
            "episode_count": episode_paths(&id).len(),
            "created_at": row.get("created_at").cloned().unwrap_or(json!("")),
            "updated_at": row.get("updated_at").cloned().unwrap_or(json!("")),
        }));
    }
    rows.sort_by(|a, b| {
        b.get("updated_at")
            .and_then(Value::as_str)
            .unwrap_or("")
            .cmp(a.get("updated_at").and_then(Value::as_str).unwrap_or(""))
    });
    rows.truncate(limit);
    Ok(rows)
}

pub fn get_series(id: &str) -> Result<Option<Value>, String> {
    let path = library_root().join("series").join(id).join("series.json");
    if !path.exists() {
        return Ok(None);
    }
    let mut row = read_json(&path)?;
    hydrate_series(&mut row, id)?;
    Ok(Some(row))
}

pub fn create_series(title: &str, state: Value) -> Result<Value, String> {
    let id = new_id("lvs_");
    let now = now_stamp();
    let mut stored = state.as_object().cloned().unwrap_or_default();
    for key in ["seasons", "characters", "scenes", "props"] {
        stored.remove(key);
    }
    let row = json!({
        "id": id,
        "title": if title.trim().is_empty() { "Untitled series" } else { title },
        "state": stored,
        "created_at": now,
        "updated_at": now,
    });
    let series_dir = library_root().join("series").join(&id);
    write_json(&series_dir.join("series.json"), &row)?;
    write_json(
        &series_dir.join("seasons").join("01").join("season.json"),
        &json!({
            "id": "seas_1",
            "season_number": 1,
            "title": "第 1 季",
            "created_at": now,
            "updated_at": now,
        }),
    )?;
    Ok(row)
}

pub fn update_series(
    id: &str,
    title: Option<String>,
    state: Option<Value>,
) -> Result<Value, String> {
    let path = library_root().join("series").join(id).join("series.json");
    if !path.exists() {
        return Err("series not found".into());
    }
    let mut row = read_json(&path)?;
    if let Some(title) = title {
        row["title"] = json!(title);
    }
    if let Some(mut state) = state {
        save_series_entities(id, &state)?;
        if let Some(obj) = state.as_object_mut() {
            obj.remove("characters");
            obj.remove("scenes");
            obj.remove("props");
            obj.remove("seasons");
        }
        row["state"] = state;
    }
    row["updated_at"] = json!(now_rfc3339());
    let stored = row.clone();
    write_json(
        &library_root().join("series").join(id).join("series.json"),
        &stored,
    )?;
    hydrate_series(&mut row, id)?;
    Ok(row)
}

fn hydrate_series(row: &mut Value, series_id: &str) -> Result<(), String> {
    if !row.get("state").map(Value::is_object).unwrap_or(false) {
        row["state"] = json!({});
    }
    let (characters, scenes, props) = load_series_entities(series_id)?;
    row["state"]["characters"] = json!(characters);
    row["state"]["scenes"] = json!(scenes);
    row["state"]["props"] = json!(props);
    row["state"]["seasons"] = json!(list_seasons(series_id)?);
    Ok(())
}

fn list_seasons(series_id: &str) -> Result<Vec<Value>, String> {
    let dir = library_root()
        .join("series")
        .join(series_id)
        .join("seasons");
    let mut out = Vec::new();
    if let Ok(entries) = fs::read_dir(dir) {
        for entry in entries.flatten() {
            let path = entry.path().join("season.json");
            if path.exists() {
                out.push(read_json(&path)?);
            }
        }
    }
    out.sort_by_key(|row| {
        row.get("season_number")
            .and_then(Value::as_i64)
            .unwrap_or(0)
    });
    if out.is_empty() {
        out.push(json!({"id": "seas_1", "season_number": 1, "title": "第 1 季"}));
    }
    Ok(out)
}

fn load_series_entities(series_id: &str) -> Result<(Vec<Value>, Vec<Value>, Vec<Value>), String> {
    let base = library_root()
        .join("series")
        .join(series_id)
        .join("entities");
    let mut characters = Vec::new();
    for (id, body) in entity_bodies(&base.join("characters"))? {
        if entity_scope(&body) != "series" {
            continue;
        }
        let mut looks = Vec::new();
        if let Some(refs) = body.get("look_refs").and_then(Value::as_array) {
            for reference in refs {
                let look_id = reference
                    .get("artifact_id")
                    .and_then(Value::as_str)
                    .unwrap_or("");
                if look_id.is_empty() {
                    continue;
                }
                let Some((_, look_body)) =
                    read_entity(&base.join("character-looks").join(format!("{look_id}.json")))?
                else {
                    continue;
                };
                if !series_look_visible(&look_body) {
                    continue;
                }
                let mut look = json!({
                    "id": look_id,
                    "label": look_body.get("label").cloned().unwrap_or(json!("")),
                    "body": first_text(&look_body, &["visual_prompt", "body"]),
                    "reference_asset_id": look_body.get("reference_asset_id").cloned().unwrap_or(json!("")),
                    "wardrobe_ref_asset_id": look_body.get("wardrobe_ref_asset_id").cloned().unwrap_or(json!("")),
                });
                copy_keys(
                    &mut look,
                    &look_body,
                    &[
                        "wardrobe",
                        "hair",
                        "accessories",
                        "makeup",
                        "visual_prompt",
                        "negative_prompt",
                        "identity_sheet_ref",
                        "master_asset_ref",
                    ],
                );
                looks.push(look);
            }
        }
        let mut character = json!({
            "id": id,
            "name": body.get("name").cloned().unwrap_or(json!("")),
            "looks": looks,
            "default_look_id": body.pointer("/default_look_ref/artifact_id").cloned().unwrap_or(json!("")),
        });
        copy_keys(
            &mut character,
            &body,
            &[
                "role",
                "aliases",
                "age_range",
                "gender_presentation",
                "identity_baseline",
                "visual_identity",
                "voice_manner",
                "voice_id",
                "voice_model_ref",
                "voice_vendor_id",
                "voice_timbre",
                "voice_label",
                "voice_preset_id",
                "voice_description",
                "voice_sample_asset_id",
                "identity_sheet",
                "asset_status",
            ],
        );
        characters.push(character);
    }
    let mut scenes = Vec::new();
    for (id, body) in entity_bodies(&base.join("locations"))? {
        if entity_scope(&body) != "series" {
            continue;
        }
        let mut looks = Vec::new();
        if let Some(refs) = body.get("look_refs").and_then(Value::as_array) {
            for reference in refs {
                let look_id = reference
                    .get("artifact_id")
                    .and_then(Value::as_str)
                    .unwrap_or("");
                let Some((_, look_body)) =
                    read_entity(&base.join("location-looks").join(format!("{look_id}.json")))?
                else {
                    continue;
                };
                if !series_look_visible(&look_body) {
                    continue;
                }
                let mut look = json!({
                    "id": look_id,
                    "label": look_body.get("label").cloned().unwrap_or(json!("")),
                    "body": look_body.get("body").cloned().unwrap_or(json!("")),
                    "reference_asset_id": look_body.get("reference_asset_id").cloned().unwrap_or(json!("")),
                });
                copy_keys(
                    &mut look,
                    &look_body,
                    &[
                        "atmosphere",
                        "base_lighting",
                        "spatial_anchors",
                        "negative_prompt",
                        "master_asset_ref",
                    ],
                );
                looks.push(look);
            }
        }
        let mut scene = json!({
            "id": id,
            "name": body.get("name").cloned().unwrap_or(json!("")),
            "looks": looks,
            "default_look_id": body.pointer("/default_look_ref/artifact_id").cloned().unwrap_or(json!("")),
        });
        copy_keys(
            &mut scene,
            &body,
            &["time_of_day", "weather", "spatial_layout_json"],
        );
        scenes.push(scene);
    }
    let mut props = Vec::new();
    for (id, body) in entity_bodies(&base.join("props"))? {
        if entity_scope(&body) != "series" {
            continue;
        }
        let mut prop = json!({
            "id": id,
            "name": body.get("name").cloned().unwrap_or(json!("")),
        });
        copy_keys(
            &mut prop,
            &body,
            &[
                "description",
                "body",
                "aliases",
                "category",
                "scope",
                "reference_asset_id",
                "holder_character_id",
                "scene_ids",
            ],
        );
        props.push(prop);
    }
    Ok((characters, scenes, props))
}

pub fn series_entity_catalog(series_id: &str) -> Result<Value, String> {
    let (characters, locations, props) = load_series_entities(series_id)?;
    let convert = |rows: Vec<Value>, id_key: &str, owner_key: &str| {
        rows.into_iter()
            .map(|mut row| {
                let id = row
                    .get("id")
                    .and_then(Value::as_str)
                    .unwrap_or("")
                    .to_string();
                if let Some(map) = row.as_object_mut() {
                    map.remove("id");
                }
                row[id_key] = json!(id);
                row["scope"] = json!("series");
                row["owner_episode_id"] = json!("");
                if let Some(looks) = row.get("looks").and_then(Value::as_array).cloned() {
                    row["looks"] = json!(looks
                        .into_iter()
                        .map(|mut look| {
                            let look_id = look
                                .get("id")
                                .and_then(Value::as_str)
                                .unwrap_or("")
                                .to_string();
                            if let Some(map) = look.as_object_mut() {
                                map.remove("id");
                            }
                            look["look_id"] = json!(look_id);
                            look[owner_key] = json!(id);
                            look["scope"] = json!("series");
                            look["owner_episode_id"] = json!("");
                            look
                        })
                        .collect::<Vec<_>>());
                }
                row
            })
            .collect::<Vec<_>>()
    };
    Ok(json!({
        "characters": convert(characters, "character_id", "character_id"),
        "locations": convert(locations, "location_id", "location_id"),
        "props": convert(props, "prop_id", ""),
    }))
}

pub fn promote_episode_entity(episode_id: &str, request: &Value) -> Result<Value, String> {
    let kind = request.get("kind").and_then(Value::as_str).unwrap_or("");
    let (collection, id_key, master_kind, look_kind) = match kind {
        "character" => (
            "characters",
            "character_id",
            "production.character",
            Some("production.character_look"),
        ),
        "scene" | "location" => (
            "locations",
            "location_id",
            "production.location",
            Some("production.location_look"),
        ),
        "prop" => ("props", "prop_id", "production.prop", None),
        _ => return Err("promotion kind must be character, scene/location or prop".into()),
    };
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    if series_id.is_empty() {
        return Err("episode is not attached to a series".into());
    }
    let look_id = request
        .get("look_id")
        .and_then(Value::as_str)
        .filter(|id| !id.is_empty());
    if look_id.is_some() && look_kind.is_none() {
        return Err("props do not have looks".into());
    }
    let mut pipeline = load_latest_pipeline(episode_id).unwrap_or(json!({}));
    let existing = pipeline
        .pointer(&format!("/entity_registry/{collection}"))
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let requested_id = request
        .get("entity_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let registry_entity = existing.iter().find(|row| {
        row.get(id_key)
            .or_else(|| row.get("element_id"))
            .or_else(|| row.get("id"))
            .and_then(Value::as_str)
            == Some(requested_id)
    });
    let entity = request
        .get("entity")
        .cloned()
        .or_else(|| registry_entity.cloned())
        .ok_or_else(|| format!("{kind} {requested_id} was not found"))?;
    let id = entity
        .get(id_key)
        .or_else(|| entity.get("element_id"))
        .or_else(|| entity.get("id"))
        .and_then(Value::as_str)
        .unwrap_or(requested_id)
        .to_string();
    if id.is_empty() {
        return Err("entity_id is required".into());
    }
    let look = if let Some(look_id) = look_id {
        entity
            .get("looks")
            .and_then(Value::as_array)
            .and_then(|looks| {
                looks
                    .iter()
                    .find(|look| {
                        look.get("look_id")
                            .or_else(|| look.get("id"))
                            .and_then(Value::as_str)
                            == Some(look_id)
                    })
                    .cloned()
            })
            .or_else(|| request.get("look").cloned())
            .ok_or_else(|| format!("look {look_id} was not found"))?
    } else {
        Value::Null
    };

    write_series_master(
        series_id,
        id_key,
        master_kind,
        look_kind,
        &id,
        &entity,
        look_id,
        &look,
    )?;

    let existing_key = match kind {
        "character" => "existing_character_id",
        "prop" => "existing_prop_id",
        _ => "existing_location_id",
    };
    if let Some(rows) = pipeline
        .get_mut("entity_registry")
        .and_then(|registry| registry.get_mut(collection))
        .and_then(Value::as_array_mut)
    {
        if let Some(row) = rows.iter_mut().find(|row| {
            row.get(id_key)
                .or_else(|| row.get("element_id"))
                .or_else(|| row.get("id"))
                .and_then(Value::as_str)
                == Some(id.as_str())
        }) {
            row["decision"] = json!("reuse");
            row[existing_key] = json!(id);
            row["scope"] = json!("series");
            row["owner_episode_id"] = json!("");
            if let Some(looks) = row.get_mut("looks").and_then(Value::as_array_mut) {
                for item in looks.iter_mut() {
                    let item_id = item
                        .get("look_id")
                        .or_else(|| item.get("id"))
                        .and_then(Value::as_str)
                        .unwrap_or("")
                        .to_string();
                    if look_id.is_none() || look_id == Some(item_id.as_str()) {
                        item["decision"] = json!("reuse");
                        item["existing_look_id"] = json!(item_id);
                        item["scope"] = json!("series");
                        item["owner_episode_id"] = json!("");
                    }
                }
            }
        }
    }
    save_pipeline(episode_id, &pipeline)?;
    update_episode_promotion_state(&episode, kind, &id, look_id, &entity, &look)?;
    let updated_episode =
        find_episode(episode_id)?.ok_or_else(|| "episode not found after promotion".to_string())?;
    Ok(
        json!({"series": get_series(series_id)?.ok_or_else(|| "series not found after promotion".to_string())?, "episode": episode_detail(&updated_episode)}),
    )
}

fn write_series_master(
    series_id: &str,
    id_key: &str,
    master_kind: &str,
    look_kind: Option<&str>,
    id: &str,
    entity: &Value,
    look_id: Option<&str>,
    look: &Value,
) -> Result<(), String> {
    let base = library_root()
        .join("series")
        .join(series_id)
        .join("entities");
    let entity_path = base
        .join(if id_key == "character_id" {
            "characters"
        } else if id_key == "location_id" {
            "locations"
        } else {
            "props"
        })
        .join(format!("{id}.json"));
    let mut master = if look_id.is_some() {
        read_entity(&entity_path)?
            .map(|(_, body)| body)
            .unwrap_or_else(|| entity.clone())
    } else {
        entity.clone()
    };
    if let Some(map) = master.as_object_mut() {
        for key in [
            "id",
            "element_id",
            "decision",
            "existing_character_id",
            "existing_location_id",
            "existing_prop_id",
            "source",
            "series_look_ids",
            "looks",
        ] {
            map.remove(key);
        }
    }
    master[id_key] = json!(id);
    master["scope"] = json!("series");
    master["owner_episode_id"] = json!("");

    let mut selected_looks = entity
        .get("looks")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if look_id.is_some() {
        selected_looks = vec![look.clone()];
    }
    if let Some(look_kind) = look_kind {
        let look_dir = base.join(if id_key == "character_id" {
            "character-looks"
        } else {
            "location-looks"
        });
        let mut refs = master
            .get("look_refs")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        for mut item in selected_looks {
            let item_id = item
                .get("look_id")
                .or_else(|| item.get("id"))
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string();
            if item_id.is_empty() {
                continue;
            }
            if let Some(map) = item.as_object_mut() {
                for key in ["id", "decision", "existing_look_id"] {
                    map.remove(key);
                }
            }
            item["look_id"] = json!(item_id);
            item[id_key] = json!(id);
            item["scope"] = json!("series");
            item["owner_episode_id"] = json!("");
            write_entity(
                &look_dir.join(format!("{item_id}.json")),
                look_kind,
                &item_id,
                item,
            )?;
            if !refs.iter().any(|reference| {
                reference.get("artifact_id").and_then(Value::as_str) == Some(item_id.as_str())
            }) {
                refs.push(json!({"artifact_id": item_id}));
            }
        }
        master["look_refs"] = json!(refs);
        let default_id = entity
            .get("default_look_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        if !default_id.is_empty()
            && refs.iter().any(|reference| {
                reference.get("artifact_id").and_then(Value::as_str) == Some(default_id)
            })
        {
            master["default_look_ref"] = json!({"artifact_id":default_id});
        }
    }
    write_entity(&entity_path, master_kind, id, master)
}

fn update_episode_promotion_state(
    episode: &EpisodeFile,
    kind: &str,
    id: &str,
    look_id: Option<&str>,
    entity: &Value,
    look: &Value,
) -> Result<(), String> {
    let mut document = episode.value.clone();
    if !document.get("state").is_some_and(Value::is_object) {
        document["state"] = json!({});
    }
    let state = document
        .get_mut("state")
        .and_then(Value::as_object_mut)
        .expect("state object");
    let default_look = entity.get("default_look_id").cloned().unwrap_or(json!(""));
    match kind {
        "character" => {
            if look_id.is_none() {
                if let Some(rows) = state.get_mut("characters").and_then(Value::as_array_mut) {
                    rows.retain(|row| row.get("id").and_then(Value::as_str) != Some(id));
                }
            }
            if let Some(rows) = state.get_mut("cast").and_then(Value::as_array_mut) {
                let mut found = false;
                for row in rows
                    .iter_mut()
                    .filter(|row| row.get("character_id").and_then(Value::as_str) == Some(id))
                {
                    found = true;
                    row["source"] = json!("series");
                    row["default_look_id"] = default_look.clone();
                    if let Some(look_id) = look_id {
                        if let Some(looks) =
                            row.get_mut("episode_looks").and_then(Value::as_array_mut)
                        {
                            looks.retain(|item| {
                                item.get("id").and_then(Value::as_str) != Some(look_id)
                            });
                        }
                    }
                }
                if !found && look_id.is_none() {
                    rows.push(
                        json!({"character_id":id,"source":"series","default_look_id":default_look}),
                    );
                }
            }
        }
        "scene" | "location" => {
            if look_id.is_none() {
                if let Some(rows) = state.get_mut("scenes").and_then(Value::as_array_mut) {
                    rows.retain(|row| row.get("id").and_then(Value::as_str) != Some(id));
                }
            }
            if let Some(rows) = state.get_mut("scene_cast").and_then(Value::as_array_mut) {
                let mut found = false;
                for row in rows
                    .iter_mut()
                    .filter(|row| row.get("scene_id").and_then(Value::as_str) == Some(id))
                {
                    found = true;
                    row["source"] = json!("series");
                    row["default_look_id"] = default_look.clone();
                    if let Some(look_id) = look_id {
                        if let Some(looks) =
                            row.get_mut("episode_looks").and_then(Value::as_array_mut)
                        {
                            looks.retain(|item| {
                                item.get("id").and_then(Value::as_str) != Some(look_id)
                            });
                        }
                    }
                }
                if !found && look_id.is_none() {
                    rows.push(
                        json!({"scene_id":id,"source":"series","default_look_id":default_look}),
                    );
                }
            }
        }
        "prop" => {
            if let Some(rows) = state.get_mut("props").and_then(Value::as_array_mut) {
                rows.retain(|row| row.get("id").and_then(Value::as_str) != Some(id));
            }
        }
        _ => {}
    }
    let _ = look;
    write_json(&episode.path, &document)
}
fn save_series_entities(series_id: &str, state: &Value) -> Result<(), String> {
    for (key, id_key, master_kind, look_kind) in [
        (
            "characters",
            "character_id",
            "production.character",
            Some("production.character_look"),
        ),
        (
            "scenes",
            "location_id",
            "production.location",
            Some("production.location_look"),
        ),
        ("props", "prop_id", "production.prop", None),
    ] {
        let Some(rows) = state.get(key).and_then(Value::as_array) else {
            continue;
        };
        for row in rows {
            let id = row
                .get("id")
                .or_else(|| row.get(id_key))
                .and_then(Value::as_str)
                .unwrap_or("");
            if id.is_empty() {
                continue;
            }
            write_series_master(
                series_id,
                id_key,
                master_kind,
                look_kind,
                id,
                row,
                None,
                &Value::Null,
            )?;
        }
    }
    Ok(())
}
fn entity_bodies(dir: &Path) -> Result<Vec<(String, Value)>, String> {
    let mut out = Vec::new();
    let Ok(entries) = fs::read_dir(dir) else {
        return Ok(out);
    };
    for entry in entries.flatten() {
        if entry.path().extension().and_then(|ext| ext.to_str()) != Some("json") {
            continue;
        }
        if let Some(row) = read_entity(&entry.path())? {
            out.push(row);
        }
    }
    Ok(out)
}

fn read_entity(path: &Path) -> Result<Option<(String, Value)>, String> {
    if !path.exists() {
        return Ok(None);
    }
    let row = read_json(path)?;
    let id = row
        .get("artifact_id")
        .and_then(Value::as_str)
        .map(str::to_string)
        .unwrap_or_else(|| {
            path.file_stem()
                .and_then(|name| name.to_str())
                .unwrap_or("")
                .to_string()
        });
    let is_envelope = row.get("kind").is_some()
        && row.get("artifact_id").is_some()
        && row.get("body").is_some_and(Value::is_object);
    let body = if is_envelope {
        row.get("body").cloned().unwrap_or(row)
    } else {
        row
    };
    Ok(Some((id, body)))
}

fn write_entity(path: &Path, kind: &str, id: &str, body: Value) -> Result<(), String> {
    write_json(
        path,
        &json!({
            "kind": kind,
            "artifact_id": id,
            "producer": {},
            "created_at": now_rfc3339(),
            "body": body,
        }),
    )
}

fn entity_scope(body: &Value) -> &str {
    if let Some(scope) = body.get("scope").and_then(Value::as_str) {
        if !scope.is_empty() {
            return scope;
        }
    }
    if !body
        .get("owner_episode_id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .is_empty()
    {
        "episode"
    } else {
        ""
    }
}

fn series_look_visible(body: &Value) -> bool {
    let scope = entity_scope(body);
    scope == "series" || scope.is_empty()
}

fn first_text(body: &Value, keys: &[&str]) -> Value {
    for key in keys {
        if let Some(text) = body.get(*key).and_then(Value::as_str) {
            if !text.is_empty() {
                return json!(text);
            }
        }
    }
    json!("")
}

fn copy_keys(dst: &mut Value, src: &Value, keys: &[&str]) {
    for key in keys {
        if let Some(value) = src.get(*key) {
            if !value.is_null() {
                dst[*key] = value.clone();
            }
        }
    }
}

pub fn delete_series(id: &str) -> Result<(), String> {
    if !episode_paths(id).is_empty() {
        return Err("series still has episodes; remove episodes first".into());
    }
    let dir = library_root().join("series").join(id);
    if dir.exists() {
        fs::remove_dir_all(dir).map_err(|error| error.to_string())?;
    }
    Ok(())
}

pub fn list_series_episodes(series_id: &str) -> Result<Vec<Value>, String> {
    let mut out = Vec::new();
    for path in episode_paths(series_id) {
        let Ok(ep) = read_json(&path) else { continue };
        let state = ep.get("state").cloned().unwrap_or(json!({}));
        let number = ep
            .get("episode_number")
            .and_then(Value::as_i64)
            .unwrap_or(0);
        let title = ep
            .get("title")
            .and_then(Value::as_str)
            .filter(|value| !value.is_empty())
            .map(str::to_string)
            .unwrap_or_else(|| format!("Episode {number}"));
        out.push(json!({
            "series_id": series_id,
            "episode_id": ep.get("id").cloned().unwrap_or(json!("")),
            "season_number": ep.get("season_number").cloned().unwrap_or(json!(1)),
            "episode_number": number,
            "title": title,
            "chapter_title": state.get("chapter_title").and_then(Value::as_str).unwrap_or(""),
            "shot_count": episode_shot_count(path.parent().unwrap_or(Path::new("")), &state),
            "segment_count": 0,
            "has_final": false,
            "production_status": production_status(path.parent().unwrap_or(Path::new(""))),
            "created_at": ep.get("created_at").cloned().unwrap_or(json!("")),
            "updated_at": ep.get("updated_at").cloned().unwrap_or(json!("")),
        }));
    }
    out.sort_by(|a, b| {
        let season = a["season_number"]
            .as_i64()
            .unwrap_or(0)
            .cmp(&b["season_number"].as_i64().unwrap_or(0));
        if season == std::cmp::Ordering::Equal {
            a["episode_number"]
                .as_i64()
                .unwrap_or(0)
                .cmp(&b["episode_number"].as_i64().unwrap_or(0))
        } else {
            season
        }
    });
    Ok(out)
}

pub fn find_episode(episode_id: &str) -> Result<Option<EpisodeFile>, String> {
    let root = library_root().join("series");
    let entries = match fs::read_dir(&root) {
        Ok(entries) => entries,
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => return Ok(None),
        Err(error) => return Err(error.to_string()),
    };
    for series in entries.flatten() {
        let seasons = series.path().join("seasons");
        let Ok(season_entries) = fs::read_dir(seasons) else {
            continue;
        };
        for season in season_entries.flatten() {
            let path = season
                .path()
                .join("episodes")
                .join(episode_id)
                .join("episode.json");
            if path.exists() {
                let value = read_json(&path)?;
                return Ok(Some(EpisodeFile { path, value }));
            }
        }
    }
    Ok(None)
}

pub fn episode_detail(file: &EpisodeFile) -> Value {
    let mut row = file.value.clone();
    let mut state = row.get("state").cloned().unwrap_or(json!({}));
    if let Some(obj) = state.as_object_mut() {
        obj.insert(
            "series_id".into(),
            row.get("series_id").cloned().unwrap_or(json!("")),
        );
        obj.insert(
            "season_number".into(),
            row.get("season_number").cloned().unwrap_or(json!(1)),
        );
        obj.insert(
            "episode_number".into(),
            row.get("episode_number").cloned().unwrap_or(json!(1)),
        );
        obj.insert(
            "title".into(),
            row.get("title").cloned().unwrap_or(json!("")),
        );
        obj.remove("script_pipeline");
        if let Ok(pipe) = load_episode_pipeline(file) {
            let stored = obj
                .get("shots")
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default();
            obj.insert(
                "shots".into(),
                json!(crate::artifacts::project_storyboard_shots(&pipe, &stored)),
            );
            obj.insert("script_pipeline".into(), pipeline_for_client(pipe));
        }
    }
    row["state"] = state;
    row
}

pub fn update_episode(
    episode_id: &str,
    title: Option<String>,
    state: Option<Value>,
) -> Result<Value, String> {
    let mut file =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    if let Some(title) = title {
        file.value["title"] = json!(title);
    }
    if let Some(mut state) = state {
        if let Some(obj) = state.as_object_mut() {
            obj.remove("script_pipeline");
            if let Some(shots) = obj.get("shots").and_then(Value::as_array) {
                obj.insert(
                    "shots".into(),
                    json!(crate::artifacts::episode_media_shots(shots)),
                );
            }
        }
        file.value["state"] = state;
    }
    file.value["updated_at"] = json!(now_stamp());
    write_json(&file.path, &file.value)?;
    Ok(episode_detail(&file))
}

pub fn create_series_episode(
    series_id: &str,
    title: &str,
    season_number: i64,
) -> Result<Value, String> {
    if get_series(series_id)?.is_none() {
        return Err("series not found".into());
    }
    let season = if season_number < 1 { 1 } else { season_number };
    let existing = list_series_episodes(series_id)?;
    let next = existing
        .iter()
        .filter(|row| row["season_number"].as_i64() == Some(season))
        .filter_map(|row| row["episode_number"].as_i64())
        .max()
        .unwrap_or(0)
        + 1;
    let id = new_id("lvp_");
    let now = now_stamp();
    let title = if title.trim().is_empty() {
        format!("第 {next} 集")
    } else {
        title.to_string()
    };
    let episode = json!({
        "id": id,
        "title": title,
        "series_id": series_id,
        "season_number": season,
        "episode_number": next,
        "state": {
            "series_id": series_id,
            "season_number": season,
            "episode_number": next,
            "title": title,
        },
        "created_at": now,
        "updated_at": now,
    });
    let dir = library_root()
        .join("series")
        .join(series_id)
        .join("seasons")
        .join(format!("{season:02}"))
        .join("episodes")
        .join(&id);
    write_json(&dir.join("episode.json"), &episode)?;
    Ok(json!({
        "membership": {
            "series_id": series_id,
            "episode_id": id,
            "season_number": season,
            "episode_number": next,
            "title": title,
            "created_at": now,
            "updated_at": now,
        },
        "episode": episode,
    }))
}

pub fn find_record(kind: &str, id: &str) -> Result<Option<Value>, String> {
    let name = format!("{kind}__{id}.json");
    let root = library_root().join("series");
    let Ok(series_entries) = fs::read_dir(root) else {
        return Ok(None);
    };
    for series in series_entries.flatten() {
        let series_record = series.path().join("records").join(&name);
        if series_record.exists() {
            return Ok(Some(read_json(&series_record)?));
        }
        let seasons = series.path().join("seasons");
        let Ok(season_entries) = fs::read_dir(seasons) else {
            continue;
        };
        for season in season_entries.flatten() {
            let episodes = season.path().join("episodes");
            let Ok(episode_entries) = fs::read_dir(episodes) else {
                continue;
            };
            for episode in episode_entries.flatten() {
                let path = episode.path().join("records").join(&name);
                if path.exists() {
                    return Ok(Some(read_json(&path)?));
                }
            }
        }
    }
    Ok(None)
}

pub fn list_episode_records(episode_id: &str, kind: &str) -> Result<Vec<Value>, String> {
    let Some(episode) = find_episode(episode_id)? else {
        return Err("long video episode not found".into());
    };
    let dir = episode
        .path
        .parent()
        .unwrap_or(Path::new(""))
        .join("records");
    let mut out = Vec::new();
    let Ok(entries) = fs::read_dir(dir) else {
        return Ok(out);
    };
    let prefix = format!("{kind}__");
    for entry in entries.flatten() {
        let name = entry.file_name().to_string_lossy().to_string();
        if name.starts_with(&prefix) && name.ends_with(".json") {
            if let Ok(row) = read_json(&entry.path()) {
                out.push(row);
            }
        }
    }
    Ok(out)
}

pub fn write_record(episode_id: &str, record: &Value) -> Result<(), String> {
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let kind = record.get("kind").and_then(Value::as_str).unwrap_or("");
    let id = record.get("id").and_then(Value::as_str).unwrap_or("");
    if kind.is_empty() || id.is_empty() {
        return Err("record kind and id are required".into());
    }
    let path = episode
        .path
        .parent()
        .unwrap_or(Path::new(""))
        .join("records")
        .join(format!("{kind}__{id}.json"));
    write_json(&path, record)
}

/// Fields the blueprint pipeline does not write. Client responses omit them.
pub fn pipeline_for_client(mut pipe: Value) -> Value {
    if let Some(obj) = pipe.as_object_mut() {
        for key in [
            "rule_findings",
            "story_review",
            "audit_report",
            "continuity_report",
            "repair_run_id",
            "episode_exit",
            "story_lock_hash",
            "bundle_records",
            "artifact_runs",
        ] {
            obj.remove(key);
        }
    }
    pipe
}

pub fn load_latest_pipeline(episode_id: &str) -> Result<Value, String> {
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    load_episode_pipeline(&episode)
}

pub fn save_pipeline(episode_id: &str, pipeline: &Value) -> Result<(), String> {
    if !pipeline.is_object() {
        return Err("pipeline must be an object".into());
    }
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let dir = episode.path.parent().unwrap_or(Path::new(""));
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    crate::artifacts::persist_episode(dir, series_id, pipeline)
}

pub fn stamp_pipeline_confirmation(episode_id: &str, approved: bool) -> Result<(), String> {
    let mut pipe = match load_latest_pipeline(episode_id) {
        Ok(pipe) => pipe,
        Err(_) => return Ok(()),
    };
    if !pipe.is_object() {
        return Ok(());
    }
    pipe["workflow"] = if approved {
        json!({
            "facts_approved": true,
            "shots_approved": true,
            "awaiting_review": "",
            "stage": "completed",
            "status": "completed",
        })
    } else {
        json!({
            "facts_approved": true,
            "shots_approved": false,
            "awaiting_review": "blueprint",
            "stage": "blueprint",
            "status": "awaiting_review",
        })
    };
    save_pipeline(episode_id, &pipe)
}

fn current_pipeline_path(episode: &EpisodeFile) -> PathBuf {
    episode
        .path
        .parent()
        .unwrap_or(Path::new(""))
        .join("pipeline.json")
}

fn episode_shot_count(episode_dir: &Path, state: &Value) -> usize {
    let index_path = episode_dir.join("pipeline.json");
    if let Ok(index) = read_json(&index_path) {
        if let Some(order) = index.get("shot_order").and_then(Value::as_array) {
            if !order.is_empty() {
                return order.len();
            }
        }
    }
    state
        .get("shots")
        .and_then(Value::as_array)
        .map(|rows| rows.len())
        .unwrap_or(0)
}

fn load_episode_pipeline(episode: &EpisodeFile) -> Result<Value, String> {
    let current = current_pipeline_path(episode);
    let dir = episode.path.parent().unwrap_or(Path::new(""));
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    if current.exists() {
        let pipeline = read_json(&current)?;
        return crate::artifacts::hydrate_episode(dir, series_id, pipeline);
    }
    if dir.join("artifacts").is_dir() || dir.join("entities").is_dir() {
        return crate::artifacts::hydrate_episode(dir, series_id, json!({}));
    }
    Err("episode has no saved script pipeline".into())
}

pub fn list_all_episodes(limit: usize) -> Result<Vec<Value>, String> {
    let mut out = Vec::new();
    for series in list_series(500)? {
        let id = series.get("id").and_then(Value::as_str).unwrap_or("");
        out.extend(list_series_episodes(id)?);
    }
    out.truncate(limit);
    Ok(out)
}

pub fn unlink_series_episode(series_id: &str, episode_id: &str) -> Result<(), String> {
    let episode = find_episode(episode_id)?.ok_or_else(|| "episode not found".to_string())?;
    if episode.value.get("series_id").and_then(Value::as_str) != Some(series_id) {
        return Err("episode not found".into());
    }
    delete_episode(episode_id)
}

pub fn delete_episode(episode_id: &str) -> Result<(), String> {
    let file =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let dir = file.path.parent().unwrap_or(Path::new(""));
    if dir.exists() {
        fs::remove_dir_all(dir).map_err(|error| error.to_string())?;
    }
    Ok(())
}

pub fn update_series_episode(episode_id: &str, title: Option<String>) -> Result<Value, String> {
    let detail = update_episode(episode_id, title, None)?;
    Ok(json!({
        "series_id": detail.get("series_id").cloned().unwrap_or(json!("")),
        "episode_id": detail.get("id").cloned().unwrap_or(json!("")),
        "season_number": detail.get("season_number").cloned().unwrap_or(json!(1)),
        "episode_number": detail.get("episode_number").cloned().unwrap_or(json!(1)),
        "title": detail.get("title").cloned().unwrap_or(json!("")),
        "updated_at": detail.get("updated_at").cloned().unwrap_or(json!("")),
    }))
}

pub fn series_world(series_id: &str) -> Result<Value, String> {
    let series = get_series(series_id)?.ok_or_else(|| "series not found".to_string())?;
    let world_id = series
        .pointer("/state/world_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    if world_id.is_empty() {
        return Ok(json!({ "world": Value::Null }));
    }
    let root = workspace_dir().join("worlds").join(world_id);
    Ok(json!({
        "world": {
            "world_id": world_id,
            "root": root,
            "blend": root.join("world.blend"),
            "manifest": root.join("world.json"),
            "status": if root.join("world.blend").exists() { "ready" } else { "pending" },
        }
    }))
}

pub fn bind_series_world(series_id: &str, world_id: &str) -> Result<Value, String> {
    if world_id.is_empty() || world_id.contains('/') || world_id.contains("..") {
        return Err("world_id is invalid".into());
    }
    let root = workspace_dir().join("worlds").join(world_id);
    if !root.exists() {
        return Err(format!("world {world_id} does not exist"));
    }
    let mut series = get_series(series_id)?.ok_or_else(|| "series not found".to_string())?;
    if !series.get("state").map(Value::is_object).unwrap_or(false) {
        series["state"] = json!({});
    }
    let previous = series
        .pointer("/state/world_id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    series["state"]["world_id"] = json!(world_id);
    series["updated_at"] = json!(now_stamp());
    write_json(
        &library_root()
            .join("series")
            .join(series_id)
            .join("series.json"),
        &series,
    )?;
    if previous != world_id {
        for episode in list_series_episodes(series_id)? {
            let episode_id = episode
                .get("episode_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            if episode_id.is_empty() {
                continue;
            }
            if find_record("production_pipeline", &format!("prod_{episode_id}"))?.is_some() {
                crate::edits::reopen_blueprint(episode_id)?;
            }
        }
    }
    series_world(series_id)
}

pub fn create_world(world_id: &str) -> Result<Value, String> {
    if world_id.is_empty() || world_id.contains('/') || world_id.contains("..") {
        return Err("world_id is invalid".into());
    }
    let root = workspace_dir().join("worlds").join(world_id);
    if root.join("world.blend").exists() {
        return Err(format!("world {world_id} already has world.blend"));
    }
    fs::create_dir_all(&root).map_err(|error| error.to_string())?;
    let blend = include_bytes!("../templates/blank_world.blend");
    fs::write(root.join("world.blend"), blend).map_err(|error| error.to_string())?;
    write_json(
        &root.join("world.json"),
        &json!({
            "world_id": world_id,
            "units": "m",
            "up_axis": "z",
            "entities": [],
            "anchors": [],
        }),
    )?;
    Ok(json!({
        "world_id": world_id,
        "root": root,
        "blend": root.join("world.blend"),
        "manifest": root.join("world.json"),
        "status": "ready",
        "bound_series": [],
    }))
}

pub fn ensure_production(episode_id: &str) -> Result<Value, String> {
    let id = format!("prod_{episode_id}");
    if find_record("production_pipeline", &id)?.is_some() {
        return crate::production::production_snapshot(episode_id);
    }
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let record = json!({
        "kind": "production_pipeline",
        "id": id,
        "series_id": series_id,
        "episode_id": episode_id,
        "status": "created",
        "state": {
            "title": episode.value.get("title").cloned().unwrap_or(json!("")),
            "llm_calls": 0,
            "workflow": {"stage": "created", "status": "created"},
        },
        "created_at": now_stamp(),
        "updated_at": now_stamp(),
    });
    write_record(episode_id, &record)?;
    crate::production::production_snapshot(episode_id)
}

pub fn bind_reference(episode_id: &str, body: &Value) -> Result<Value, String> {
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let entity_id = body.get("entity_id").and_then(Value::as_str).unwrap_or("");
    let asset_id = body.get("asset_id").and_then(Value::as_str).unwrap_or("");
    if entity_id.is_empty() {
        return Err("entity_id required".into());
    }
    let id = format!("prod_{episode_id}_ref_{entity_id}");
    let record = json!({
        "kind": "asset_binding",
        "id": id,
        "series_id": series_id,
        "episode_id": episode_id,
        "status": "bound",
        "state": body,
        "updated_at": now_stamp(),
    });
    write_record(episode_id, &record)?;
    Ok(json!({
        "reference": {"kind": "asset_binding", "series_id": series_id, "artifact_id": id},
        "binding": {"kind": "asset_binding", "series_id": series_id, "artifact_id": id},
        "asset_id": asset_id,
    }))
}

pub fn list_worlds() -> Result<Vec<Value>, String> {
    let root = workspace_dir().join("worlds");
    let mut out = Vec::new();
    let Ok(entries) = fs::read_dir(&root) else {
        return Ok(out);
    };
    let series = list_series(200).unwrap_or_default();
    for entry in entries.flatten() {
        if !entry.path().is_dir() {
            continue;
        }
        let world_id = entry.file_name().to_string_lossy().to_string();
        let blend = entry.path().join("world.blend");
        let manifest = entry.path().join("world.json");
        let status = if blend.exists() { "ready" } else { "pending" };
        let mut bound = Vec::new();
        for summary in &series {
            let id = summary.get("id").and_then(Value::as_str).unwrap_or("");
            if let Ok(Some(detail)) = get_series(id) {
                if detail.pointer("/state/world_id").and_then(Value::as_str)
                    == Some(world_id.as_str())
                {
                    bound.push(json!({"series_id": id, "title": detail.get("title").cloned().unwrap_or(json!(""))}));
                }
            }
        }
        out.push(json!({
            "world_id": world_id,
            "root": entry.path(),
            "blend": blend,
            "manifest": if manifest.exists() { json!(manifest) } else { Value::Null },
            "status": status,
            "bound_series": bound,
        }));
    }
    out.sort_by(|a, b| {
        a["world_id"]
            .as_str()
            .unwrap_or("")
            .cmp(b["world_id"].as_str().unwrap_or(""))
    });
    Ok(out)
}

pub fn fold_jsonl(path: &Path) -> Vec<Value> {
    let Ok(text) = fs::read_to_string(path) else {
        return Vec::new();
    };
    let mut jobs: Map<String, Value> = Map::new();
    for line in text.lines() {
        let Ok(row) = serde_json::from_str::<Value>(line) else {
            continue;
        };
        if let Some(job) = row.get("job") {
            if let Some(id) = job.get("id").and_then(Value::as_str) {
                jobs.insert(id.to_string(), job.clone());
            }
            continue;
        }
        let Some(id) = row.get("id").and_then(Value::as_str) else {
            continue;
        };
        let entry = jobs
            .entry(id.to_string())
            .or_insert_with(|| json!({"id": id}));
        if let (Some(dst), Some(patch)) = (
            entry.as_object_mut(),
            row.get("patch").and_then(Value::as_object),
        ) {
            for (key, value) in patch {
                dst.insert(key.clone(), value.clone());
            }
        }
    }
    jobs.into_values().collect()
}

fn episode_paths(series_id: &str) -> Vec<PathBuf> {
    let mut out = Vec::new();
    let seasons = library_root()
        .join("series")
        .join(series_id)
        .join("seasons");
    let Ok(season_entries) = fs::read_dir(seasons) else {
        return out;
    };
    for season in season_entries.flatten() {
        let episodes = season.path().join("episodes");
        let Ok(episode_entries) = fs::read_dir(episodes) else {
            continue;
        };
        for episode in episode_entries.flatten() {
            let path = episode.path().join("episode.json");
            if path.exists() {
                out.push(path);
            }
        }
    }
    out
}

fn production_status(episode_dir: &Path) -> String {
    let Ok(entries) = fs::read_dir(episode_dir.join("records")) else {
        return String::new();
    };
    for entry in entries.flatten() {
        let name = entry.file_name().to_string_lossy().to_string();
        if !name.starts_with("production_pipeline__") {
            continue;
        }
        if let Ok(row) = read_json(&entry.path()) {
            return row
                .get("status")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string();
        }
    }
    String::new()
}

#[cfg(test)]
mod tests {
    use super::pipeline_for_client;
    use serde_json::json;

    #[test]
    fn client_pipeline_omits_fields_the_current_flow_does_not_write() {
        let pipe = pipeline_for_client(json!({
            "story_map": {"logline": "钥匙"},
            "shot_list": [],
            "rule_findings": [{"finding_id": "r1"}],
            "story_review": {"reviewed": true},
            "audit_report": {"issues": []},
            "continuity_report": {"scene_states": []},
            "generation_packages": [{"package_id": "GP_1"}],
            "repair_run_id": "repair_1",
            "episode_exit": {"ending_summary": "离开"},
            "story_lock_hash": "abc",
            "bundle_records": [],
            "artifact_runs": [],
        }));
        let obj = pipe.as_object().expect("pipeline object");
        assert!(obj.contains_key("story_map"));
        assert!(obj.contains_key("generation_packages"));
        for key in [
            "rule_findings",
            "story_review",
            "audit_report",
            "continuity_report",
            "repair_run_id",
            "episode_exit",
            "story_lock_hash",
            "bundle_records",
            "artifact_runs",
        ] {
            assert!(
                !obj.contains_key(key),
                "{key} should stay off the client pipeline"
            );
        }
    }
}
