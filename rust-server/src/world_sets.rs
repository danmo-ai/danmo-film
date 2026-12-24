//! Permanent sets of a shared world. `world.json` only ever grows: an episode
//! proposes what its spaces add, the operator confirms, and later episodes are
//! shot on the same geometry. Movable props stay with the episode.

use std::path::{Path, PathBuf};

use serde_json::{json, Value};

use crate::library::{find_episode, get_series, load_latest_pipeline};
use crate::paths::workspace_dir;

const GEOMETRY: &[&str] = &[
    "kind",
    "shape",
    "position",
    "dimensions",
    "yaw_deg",
    "support",
];

fn text<'a>(value: &'a Value, key: &str) -> &'a str {
    value.get(key).and_then(Value::as_str).unwrap_or("")
}

fn rows<'a>(value: &'a Value, key: &str) -> &'a [Value] {
    value
        .get(key)
        .and_then(Value::as_array)
        .map(Vec::as_slice)
        .unwrap_or_default()
}

fn key_of(name: &str) -> String {
    name.split_whitespace().collect::<String>().to_lowercase()
}

/// Anything that belongs to the place itself rather than to a story's props.
fn is_fixture(entity: &Value) -> bool {
    !text(entity, "entity_id").is_empty()
        && text(entity, "prop_id").is_empty()
        && text(entity, "kind") != "mark"
}

/// A named standing point of the place, as opposed to one bound to a character.
const POSITION: &str = "position";

fn is_named_position(anchor: &Value) -> bool {
    text(anchor, "kind") == "character_mark"
        && text(anchor, "character_id").is_empty()
        && !text(anchor, "name").is_empty()
}

/// What a space could give its set: its furniture and its named positions.
fn dressing(space: &Value) -> Vec<Value> {
    let positions = rows(space, "anchors")
        .iter()
        .filter(|row| is_named_position(row))
        .map(|row| {
            json!({"entity_id": row["anchor_id"], "name": row["name"], "kind": POSITION, "position": row["position"]})
        });
    rows(space, "entities")
        .iter()
        .cloned()
        .chain(positions)
        .collect()
}

/// Whether the episode registers this entity as a prop, linked or only by name.
fn is_story_prop(pipeline: &Value, entity: &Value) -> bool {
    let name = key_of(text(entity, "name"));
    !name.is_empty()
        && pipeline
            .pointer("/entity_registry/props")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .any(|prop| key_of(text(prop, "name")) == name)
}

fn same_fixture(a: &Value, b: &Value) -> bool {
    text(a, "entity_id") == text(b, "entity_id")
        || (!text(a, "name").is_empty() && key_of(text(a, "name")) == key_of(text(b, "name")))
}

fn location_name(pipeline: &Value, space: &Value) -> String {
    let id = text(space, "location_id");
    pipeline
        .pointer("/entity_registry/locations")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .find(|row| text(row, "location_id") == id)
        .map(|row| text(row, "name").to_string())
        .unwrap_or_default()
}

/// How many of the set's fixtures the space carries under the same id and name.
fn carried(set: &Value, space: &Value) -> usize {
    rows(set, "fixtures")
        .iter()
        .filter(|fixture| text(fixture, "kind") != POSITION)
        .filter(|fixture| {
            rows(space, "entities").iter().any(|row| {
                text(row, "entity_id") == text(fixture, "entity_id")
                    && key_of(text(row, "name")) == key_of(text(fixture, "name"))
            })
        })
        .count()
}

/// The set a space is shot on: the one it names, else one known by its place
/// name, else the one whose fixtures it mostly carries. Headings reword a place
/// from episode to episode, the dressing stays.
fn set_of<'a>(manifest: &'a Value, pipeline: &Value, space: &Value) -> Option<&'a Value> {
    let sets = rows(manifest, "sets");
    let named = text(space, "world_set_id");
    if let Some(set) = sets.iter().find(|set| text(set, "set_id") == named) {
        return Some(set);
    }
    let names = [
        location_name(pipeline, space),
        text(space, "name").to_string(),
    ]
    .map(|name| key_of(&name));
    let by_name = sets.iter().find(|set| {
        std::iter::once(set.get("name"))
            .flatten()
            .chain(rows(set, "location_names"))
            .filter_map(Value::as_str)
            .any(|known| {
                names
                    .iter()
                    .any(|name| !name.is_empty() && *name == key_of(known))
            })
    });
    by_name.or_else(|| {
        sets.iter()
            .map(|set| (carried(set, space), set))
            // One shared piece (a bed, a desk) is common to unrelated rooms.
            .filter(|(count, set)| {
                let pieces = rows(set, "fixtures")
                    .iter()
                    .filter(|row| text(row, "kind") != POSITION)
                    .count();
                *count >= 2 && count * 2 >= pieces
            })
            .max_by_key(|(count, _)| *count)
            .map(|(_, set)| set)
    })
}

/// Puts the permanent fixtures into every space shot on a world set. The world's
/// geometry wins; what the episode adds stays. Returns whether anything changed.
pub fn overlay(pipeline: &mut Value, manifest: &Value) -> bool {
    let source = pipeline.clone();
    let mut changed = false;
    let spaces = pipeline
        .get_mut("scene_spaces")
        .and_then(Value::as_array_mut);
    for space in spaces.into_iter().flatten() {
        let Some(set) = set_of(manifest, &source, space) else {
            continue;
        };
        let before = space.clone();
        space["world_set_id"] = json!(text(set, "set_id"));
        let mut entities = rows(space, "entities").to_vec();
        let mut anchors = rows(space, "anchors").to_vec();
        for fixture in rows(set, "fixtures") {
            if text(fixture, "kind") == POSITION {
                let id = text(fixture, "entity_id");
                match anchors.iter_mut().find(|row| text(row, "anchor_id") == id) {
                    Some(row) => row["position"] = fixture["position"].clone(),
                    None => anchors.push(json!({"anchor_id": id, "kind": "character_mark",
                        "name": fixture["name"], "position": fixture["position"]})),
                }
                continue;
            }
            match entities.iter_mut().find(|row| same_fixture(row, fixture)) {
                Some(row) => {
                    for key in GEOMETRY {
                        if let Some(value) = fixture.get(*key) {
                            row[*key] = value.clone();
                        }
                    }
                }
                None => {
                    let mut row = fixture.clone();
                    if let Some(row) = row.as_object_mut() {
                        row.remove("source_episode_id");
                        row.remove("description");
                    }
                    entities.push(row);
                }
            }
        }
        space["entities"] = json!(entities);
        if !anchors.is_empty() {
            space["anchors"] = json!(anchors);
        }
        changed |= *space != before;
    }
    changed
}

fn manifest_path(world_id: &str) -> PathBuf {
    workspace_dir()
        .join("worlds")
        .join(world_id)
        .join("world.json")
}

fn read_manifest(world_id: &str) -> Result<Value, String> {
    let body = std::fs::read(manifest_path(world_id))
        .map_err(|error| format!("world {world_id} manifest: {error}"))?;
    serde_json::from_slice(&body).map_err(|error| format!("world {world_id} manifest: {error}"))
}

/// The world bound to the episode's series, if any.
fn world_of(episode_id: &str) -> Result<Option<String>, String> {
    let Some(episode) = find_episode(episode_id)? else {
        return Ok(None);
    };
    let series_id = text(&episode.value, "series_id");
    if series_id.is_empty() {
        return Ok(None);
    }
    Ok(get_series(series_id)?
        .and_then(|series| {
            series
                .pointer("/state/world_id")
                .and_then(Value::as_str)
                .map(str::to_string)
        })
        .filter(|id| !id.is_empty()))
}

fn manifest_of(episode_id: &str) -> Result<Option<(String, Value)>, String> {
    let Some(world_id) = world_of(episode_id)? else {
        return Ok(None);
    };
    let manifest = read_manifest(&world_id)?;
    Ok(Some((world_id, manifest)))
}

/// Overlays the bound world onto the spaces of an authoring workspace.
pub fn overlay_workspace(workspace: &Path) -> Result<(), String> {
    let episode_id = workspace
        .file_name()
        .and_then(|name| name.to_str())
        .unwrap_or("");
    let Some((_, manifest)) = manifest_of(episode_id)? else {
        return Ok(());
    };
    if rows(&manifest, "sets").is_empty() {
        return Ok(());
    }
    let mut pipeline = crate::artifacts::load_workspace(workspace)?;
    if overlay(&mut pipeline, &manifest) {
        crate::artifacts::write_workspace(workspace, &pipeline)?;
    }
    Ok(())
}

/// The sets as the story calls see them; empty when there is nothing to reuse,
/// so episodes without a world send the same prompts as before.
pub fn story_block(episode_id: &str) -> Result<String, String> {
    let Some((_, manifest)) = manifest_of(episode_id)? else {
        return Ok(String::new());
    };
    Ok(describe(&manifest))
}

fn describe(manifest: &Value) -> String {
    let sets = rows(manifest, "sets");
    if sets.is_empty() {
        return String::new();
    }
    let listed = sets
        .iter()
        .map(|set| {
            json!({
                "world_set_id": set["set_id"],
                "name": set["name"],
                "description": set["description"],
                "parent": set["parent_id"],
                "fixtures": rows(set, "fixtures").iter().map(|row| json!({
                    "entity_id": row["entity_id"],
                    "name": row["name"],
                    "kind": row["kind"],
                    "position": row["position"],
                    "dimensions": row.get("dimensions"),
                })).collect::<Vec<_>>(),
            })
            .to_string()
        })
        .collect::<Vec<_>>()
        .join("\n");
    format!(
        "## Permanent sets of this series' world\nThese places already exist, and a script may word one of them differently. When a scene happens in one of them, name its location as the set is named and give its space.json the field \"world_set_id\" next to \"space_id\", for example {{\"space_id\":\"SPC_S001\",\"world_set_id\":\"<id from the list>\",...}}. Keep each fixture's entity_id and geometry, keep the anchor_id and coordinates of each listed position as a character_mark, and add only what the set lacks.\n{listed}\n\n"
    )
}

fn episode_spaces(episode_id: &str) -> Result<(String, Value, Value), String> {
    let (world_id, manifest) = manifest_of(episode_id)?
        .ok_or_else(|| "the series of this episode has no bound world".to_string())?;
    let pipeline = load_latest_pipeline(episode_id)?;
    Ok((world_id, manifest, pipeline))
}

fn proposals(manifest: &Value, pipeline: &Value) -> Vec<Value> {
    rows(pipeline, "scene_spaces")
        .iter()
        .filter_map(|space| {
            let set = set_of(manifest, pipeline, space);
            let known = set.map(|set| rows(set, "fixtures")).unwrap_or_default();
            let fresh = dressing(space)
                .into_iter()
                .filter(|row| is_fixture(row) && !is_story_prop(pipeline, row))
                .filter(|row| !known.iter().any(|old| same_fixture(old, row)))
                .collect::<Vec<_>>();
            if set.is_some() && fresh.is_empty() {
                return None;
            }
            let place = location_name(pipeline, space);
            let name = set
                .map(|set| text(set, "name").to_string())
                .filter(|name| !name.is_empty())
                .or_else(|| Some(place.clone()).filter(|name| !name.is_empty()))
                .unwrap_or_else(|| text(space, "name").to_string());
            Some(json!({
                "space_id": space["space_id"],
                "set_id": set.map(|set| text(set, "set_id")).unwrap_or(""),
                "name": name,
                "location_name": place,
                "new_fixtures": fresh,
            }))
        })
        .collect()
}

/// What the episode would add to its world.
pub fn proposal(episode_id: &str) -> Result<Value, String> {
    let (world_id, manifest, pipeline) = episode_spaces(episode_id)?;
    Ok(json!({
        "world_id": world_id,
        "sets": rows(&manifest, "sets"),
        "items": proposals(&manifest, &pipeline),
    }))
}

/// Adds the confirmed rows. Geometry comes from the episode's own spaces; an
/// existing set or fixture is never changed.
fn merge(
    manifest: &mut Value,
    pipeline: &Value,
    episode_id: &str,
    items: &[Value],
) -> Result<(usize, usize), String> {
    if !manifest["sets"].is_array() {
        manifest["sets"] = json!([]);
    }
    let (mut new_sets, mut new_fixtures) = (0, 0);
    for item in items {
        let space_id = text(item, "space_id");
        let space = rows(pipeline, "scene_spaces")
            .iter()
            .find(|row| text(row, "space_id") == space_id)
            .ok_or_else(|| format!("episode has no space {space_id}"))?;
        let name = text(item, "name").trim().to_string();
        let target = text(item, "set_id");
        let parent = text(item, "parent_id");
        let sets = manifest["sets"].as_array_mut().expect("sets");
        if !parent.is_empty() && !sets.iter().any(|set| text(set, "set_id") == parent) {
            return Err(format!("parent set {parent} does not exist"));
        }
        let at = if target.is_empty() {
            if name.is_empty() {
                return Err(format!("space {space_id} needs a set name"));
            }
            match sets
                .iter()
                .position(|set| key_of(text(set, "name")) == key_of(&name))
            {
                Some(at) => at,
                None => {
                    let id = uuid::Uuid::new_v4().simple().to_string();
                    sets.push(json!({
                        "set_id": format!("set_{}", &id[..8]),
                        "name": name,
                        "description": text(item, "description").trim(),
                        "parent_id": parent,
                        "source_episode_id": episode_id,
                        "location_names": [],
                        "fixtures": [],
                    }));
                    new_sets += 1;
                    sets.len() - 1
                }
            }
        } else {
            sets.iter()
                .position(|set| text(set, "set_id") == target)
                .ok_or_else(|| format!("set {target} does not exist"))?
        };
        let place = location_name(pipeline, space);
        let set = &mut sets[at];
        if let Some(names) = set["location_names"].as_array_mut() {
            if !place.is_empty() && !names.iter().any(|row| row.as_str() == Some(&place)) {
                names.push(json!(place));
            }
        }
        let Some(fixtures) = set["fixtures"].as_array_mut() else {
            return Err(format!("set {target} has no fixture list"));
        };
        let wanted = rows(item, "entity_ids");
        for entity in &dressing(space) {
            let picked = wanted
                .iter()
                .any(|id| id.as_str() == Some(text(entity, "entity_id")));
            if picked && is_fixture(entity) && !fixtures.iter().any(|old| same_fixture(old, entity))
            {
                let mut row = entity.clone();
                row["source_episode_id"] = json!(episode_id);
                fixtures.push(row);
                new_fixtures += 1;
            }
        }
    }
    // The previz world check reads the flat list.
    let mut entities = rows(manifest, "entities").to_vec();
    for set in rows(manifest, "sets") {
        for fixture in rows(set, "fixtures") {
            if !entities
                .iter()
                .any(|row| row["entity_id"] == fixture["entity_id"])
            {
                entities.push(fixture.clone());
            }
        }
    }
    manifest["entities"] = json!(entities);
    Ok((new_sets, new_fixtures))
}

pub fn confirm(episode_id: &str, items: &[Value]) -> Result<Value, String> {
    static WRITING: std::sync::Mutex<()> = std::sync::Mutex::new(());
    let _writing = WRITING.lock().map_err(|error| error.to_string())?;
    let (world_id, mut manifest, pipeline) = episode_spaces(episode_id)?;
    let (new_sets, new_fixtures) = merge(&mut manifest, &pipeline, episode_id, items)?;
    let path = manifest_path(&world_id);
    let draft = path.with_extension("json.tmp");
    let body = serde_json::to_vec_pretty(&manifest).map_err(|error| error.to_string())?;
    std::fs::write(&draft, body).map_err(|error| error.to_string())?;
    std::fs::rename(&draft, &path).map_err(|error| error.to_string())?;
    Ok(json!({"world_id": world_id, "new_sets": new_sets, "new_fixtures": new_fixtures}))
}

pub fn sets(world_id: &str) -> Result<Value, String> {
    if world_id.is_empty() || world_id.contains('/') || world_id.contains("..") {
        return Err("world_id is invalid".into());
    }
    Ok(json!({"sets": rows(&read_manifest(world_id)?, "sets")}))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn named_positions_join_the_set_and_come_back_as_marks() {
        let at = json!({"x": 1.0, "y": 0.0, "z": 0.0});
        let pipeline = json!({"scene_spaces": [{"space_id": "sp", "name": "病房", "entities": [], "anchors": [
            {"anchor_id": "mark_door", "name": "门口", "kind": "character_mark", "position": at},
            {"anchor_id": "mark_zhou", "name": "周衡", "kind": "character_mark", "character_id": "chr_zhou", "position": at},
        ]}]});
        let mut manifest = json!({});
        let items = proposals(&manifest, &pipeline);
        assert_eq!(items[0]["new_fixtures"].as_array().unwrap().len(), 1);
        merge(
            &mut manifest,
            &pipeline,
            "ep",
            &[json!({"space_id": "sp", "set_id": "", "name": "病房",
            "entity_ids": ["mark_door"]})],
        )
        .unwrap();
        let mut next = json!({"scene_spaces": [{"space_id": "sp2", "name": "病房"}]});
        assert!(overlay(&mut next, &manifest));
        assert_eq!(
            next["scene_spaces"][0]["anchors"][0]["anchor_id"],
            "mark_door"
        );
        assert_eq!(
            next["scene_spaces"][0]["anchors"][0]["kind"],
            "character_mark"
        );
    }

    #[test]
    fn a_registered_prop_is_not_offered_as_dressing() {
        let pipeline = json!({
            "entity_registry": {"props": [{"prop_id": "prp_wheel", "name": "轮椅"}]},
            "scene_spaces": [{"space_id": "sp", "name": "走廊", "entities": [
                {"entity_id": "bench", "name": "连椅"}, {"entity_id": "wheel", "name": "轮椅"},
            ]}],
        });
        let items = proposals(&json!({}), &pipeline);
        assert_eq!(items[0]["new_fixtures"].as_array().unwrap().len(), 1);
    }

    #[test]
    fn a_reworded_place_is_known_by_its_dressing() {
        let fixture = |id: &str, name: &str| {
            json!({"entity_id": id, "name": name,
            "position": {"x": 1, "y": 0, "z": 0}})
        };
        let manifest = json!({"sets": [{"set_id": "set_ward", "name": "病房",
            "fixtures": [fixture("bed", "病床"), fixture("iv", "输液架"), fixture("chair", "陪护椅")]}]});
        let mut pipeline = json!({"scene_spaces": [
            {"space_id": "a", "name": "住院病房", "entities": [fixture("bed", "病床"), fixture("iv", "输液架")]},
            {"space_id": "b", "name": "宿舍", "entities": [fixture("bed", "病床")]},
        ]});
        assert!(overlay(&mut pipeline, &manifest));
        let spaces = pipeline["scene_spaces"].as_array().unwrap();
        assert_eq!(spaces[0]["world_set_id"], "set_ward");
        assert_eq!(spaces[0]["entities"].as_array().unwrap().len(), 3);
        assert!(spaces[1].get("world_set_id").is_none());
    }

    fn entity(id: &str, name: &str, x: f64) -> Value {
        json!({"entity_id": id, "name": name, "kind": "prop",
               "position": {"x": x, "y": 0.0, "z": 0.0}, "dimensions": {"x": 1, "y": 1, "z": 1}})
    }

    fn episode(space_id: &str, entities: Value) -> Value {
        json!({
            "entity_registry": {"locations": [{"location_id": "loc_1", "name": "渡口"}]},
            "scene_spaces": [{"space_id": space_id, "location_id": "loc_1", "name": "渡口白天", "entities": entities}]
        })
    }

    fn accept(manifest: &mut Value, pipeline: &Value) -> (usize, usize) {
        let items = proposals(manifest, pipeline)
            .into_iter()
            .map(|mut item| {
                item["entity_ids"] = json!(rows(&item, "new_fixtures")
                    .iter()
                    .map(|row| row["entity_id"].clone())
                    .collect::<Vec<_>>());
                item
            })
            .collect::<Vec<_>>();
        merge(manifest, pipeline, "ep", &items).unwrap()
    }

    #[test]
    fn a_later_episode_reuses_the_set_and_only_adds_to_it() {
        let mut manifest = json!({"entities": []});
        let mut rope = entity("rope", "缆绳", 0.0);
        rope["prop_id"] = json!("prp_rope");
        let first = episode("sp_1", json!([entity("bench", "长椅", 1.0), rope]));
        assert_eq!(accept(&mut manifest, &first), (1, 1));

        let second = episode(
            "sp_9",
            json!([entity("seat", "长椅", 5.0), entity("lamp", "路灯", 2.0)]),
        );
        assert_eq!(accept(&mut manifest, &second), (0, 1));
        assert_eq!(rows(&manifest, "sets").len(), 1);
        let bench = &manifest["sets"][0]["fixtures"][0];
        assert_eq!(bench["position"]["x"], 1.0);
        assert_eq!(rows(&manifest, "entities").len(), 2);
    }

    #[test]
    fn the_world_geometry_wins_and_missing_fixtures_appear() {
        let mut manifest = json!({});
        accept(
            &mut manifest,
            &episode(
                "sp_1",
                json!([entity("bench", "长椅", 1.0), entity("lamp", "路灯", 2.0)]),
            ),
        );
        let mut later = episode("sp_2", json!([entity("seat", "长椅", 5.0)]));
        assert!(overlay(&mut later, &manifest));
        let space = &later["scene_spaces"][0];
        assert_eq!(space["world_set_id"], manifest["sets"][0]["set_id"]);
        assert_eq!(space["entities"][0]["entity_id"], "seat");
        assert_eq!(space["entities"][0]["position"]["x"], 1.0);
        assert_eq!(space["entities"][1]["entity_id"], "lamp");
        assert!(!overlay(&mut later, &manifest));
    }

    #[test]
    fn nothing_is_said_about_an_empty_world() {
        assert!(describe(&json!({"sets": []})).is_empty());
    }
}
