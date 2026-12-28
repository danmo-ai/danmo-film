//! One model call per blueprint stage. The message carries everything the model
//! needs and the reply is a single JSON object; the server writes the files and
//! runs the gates, so no tool loop replays the conversation.

use std::path::{Path, PathBuf};

use serde_json::{json, Map, Value};

use crate::{brief, library, llm, logs, shot_prose};

const STORY_RULES: &str = include_str!("../skills/film-story/SKILL.md");
const DIRECTION_RULES: &str = include_str!("../skills/film-direction/SKILL.md");

/// Shot fields the execution and review calls may write; the rest is locked.
pub const EXECUTION_FIELDS: &[&str] = &[
    "start_visual",
    "end_visual",
    "video_prompt",
    "audio_prompt",
    "negative_prompt",
    "composition",
    "performance",
];

const FILES_REPLY: &str = "Reply with one JSON object and nothing else: {\"files\":[{\"path\":\"…\",\"content\":{…}}],\"delete\":[\"path\"]}. `path` is a template path with its placeholders filled. A file that already exists is patched: send only what changes; nested objects merge, arrays are replaced whole, and null removes a field. In space.json alone, `entities` and `anchors` are merged by their id, so send just the rows you add or change. `delete` is optional. Line numbers, durations, lens, ratios and coordinates are JSON numbers, not strings. Write compact JSON without indentation.";
const FINDINGS_REPLY: &str = "Reply with one JSON object and nothing else: {\"findings\":[{\"shot_id\":\"…\",\"problem\":\"…\",\"fix\":\"…\"}]}. An empty list means the shots are sound. Write compact JSON without indentation.";
const SHOTS_REPLY: &str = "Reply with one JSON object and nothing else: {\"shots\":[{\"shot_id\":\"…\",\"start_visual\":\"…\",\"end_visual\":\"…\",\"video_prompt\":\"…\",\"audio_prompt\":\"…\",\"negative_prompt\":\"…\",\"composition\":\"…\",\"performance\":[{\"character_id\":\"…\",\"action\":\"…\",\"emotion\":\"…\",\"subtext\":\"…\"}],\"props_in_text\":[\"…\"]}]}. Include only the shots you were asked for. Write compact JSON without indentation.";

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Kind {
    Story,
    Intent,
    Execution,
    StoryReview,
    IntentReview,
    DirectionReview,
}

impl Kind {
    pub(crate) fn is_review(self) -> bool {
        matches!(
            self,
            Kind::StoryReview | Kind::IntentReview | Kind::DirectionReview
        )
    }

    /// Top-level array every reply of this kind must carry (empty for a no-op review).
    pub(crate) fn container(self) -> &'static str {
        match self {
            Kind::Story | Kind::StoryReview | Kind::Intent => "files",
            Kind::IntentReview => "findings",
            Kind::Execution | Kind::DirectionReview => "shots",
        }
    }

    pub fn system(self, templates: &str) -> String {
        let (story_templates, direction_templates) = split_templates(templates);
        let (rules, templates, reply) = match self {
            Kind::Story | Kind::StoryReview => {
                (STORY_RULES.to_string(), story_templates, FILES_REPLY)
            }
            Kind::Intent => (
                direction_rules("## Shot intent"),
                without_execution_fields(&direction_templates),
                FILES_REPLY,
            ),
            Kind::IntentReview => (
                direction_rules("## Intent review"),
                without_execution_fields(&direction_templates),
                FINDINGS_REPLY,
            ),
            Kind::Execution => (
                direction_rules("## Execution"),
                direction_templates,
                SHOTS_REPLY,
            ),
            Kind::DirectionReview => (
                direction_rules("## Review"),
                direction_templates,
                SHOTS_REPLY,
            ),
        };
        format!(
            "You author part of a Film episode blueprint. You have no tools: everything you need is in the message, and the server writes your reply and checks it.\n\n{rules}\n\n# Templates\n\n{templates}\n\n# Reply\n\n{reply}"
        )
    }
}

fn direction_rules(section: &str) -> String {
    let common = DIRECTION_RULES
        .split("\n## Shot intent")
        .next()
        .unwrap_or_default()
        .trim_end();
    format!("{common}\n\n{}", markdown_section(DIRECTION_RULES, section))
}

/// The heading that starts with `title` and its body, up to the next heading of
/// the same or a higher level.
fn markdown_section(doc: &str, title: &str) -> String {
    let level = title.chars().take_while(|ch| *ch == '#').count();
    let mut out = String::new();
    let mut inside = false;
    let mut fenced = false;
    for line in doc.lines() {
        if line.starts_with("```") {
            fenced = !fenced;
        }
        let hashes = line.chars().take_while(|ch| *ch == '#').count();
        if !fenced && hashes > 0 && hashes <= level {
            inside = line.starts_with(title);
        }
        if inside {
            out.push_str(line);
            out.push('\n');
        }
    }
    out.trim_end().to_string()
}

/// Story templates, and the shot template.
fn split_templates(templates: &str) -> (String, String) {
    let (story, direction) = templates.split_once("\n## 分镜").unwrap_or((templates, ""));
    (story.to_string(), format!("## 分镜{direction}"))
}

/// The shot template as the intent call sees it, without the fields the
/// execution call writes.
fn without_execution_fields(templates: &str) -> String {
    templates
        .lines()
        .filter(|line| {
            !EXECUTION_FIELDS
                .iter()
                .any(|field| line.starts_with(&format!("  {field}:")))
        })
        .collect::<Vec<_>>()
        .join("\n")
}

/// Templates quote their placeholders, so a model may send `"2"` for a number
/// that the gates and the compiler read only as a number.
fn coerce_numbers(value: &mut Value) {
    match value {
        Value::Object(map) => {
            for (key, item) in map {
                let numeric = matches!(
                    key.as_str(),
                    "source_start_line"
                        | "source_end_line"
                        | "duration_sec"
                        | "lens_mm"
                        | "aspect_ratio"
                        | "x"
                        | "y"
                        | "z"
                );
                match item.as_str().map(str::trim) {
                    Some(text) if numeric => {
                        if let Ok(number) = text.parse::<serde_json::Number>() {
                            *item = Value::Number(number);
                        }
                    }
                    _ => coerce_numbers(item),
                }
            }
        }
        Value::Array(rows) => rows.iter_mut().for_each(coerce_numbers),
        _ => {}
    }
}

/// Line numbers let the model cite `source_start_line` without counting.
pub fn numbered(script: &str) -> String {
    script
        .split('\n')
        .enumerate()
        .map(|(index, line)| format!("{}| {line}", index + 1))
        .collect::<Vec<_>>()
        .join("\n")
}

pub fn block(title: &str, body: impl std::fmt::Display) -> String {
    format!("## {title}\n{body}\n\n")
}

/// Workspace JSON files under `artifacts/` and `entities/` that `keep` accepts,
/// one `path: content` line each.
pub fn files_listing(workspace: &Path, keep: impl Fn(&str) -> bool) -> String {
    let mut paths = Vec::new();
    for root in ["artifacts", "entities"] {
        collect_json(&workspace.join(root), &mut paths);
    }
    paths.sort();
    paths
        .iter()
        .filter_map(|path| {
            let relative = path.strip_prefix(workspace).ok()?.to_str()?.to_string();
            let mut content = library::read_json(path).ok()?;
            drop_derived_anchors(&mut content);
            keep(&relative).then(|| format!("{relative}: {content}"))
        })
        .collect::<Vec<_>>()
        .join("\n")
}

fn drop_derived_anchors(value: &mut Value) {
    let anchors = match value.get_mut("body") {
        Some(body) => body.get_mut("anchors"),
        None => value.get_mut("anchors"),
    };
    if let Some(rows) = anchors.and_then(Value::as_array_mut) {
        rows.retain(|row| {
            row.get("anchor_id")
                .and_then(Value::as_str)
                .is_none_or(|id| !id.starts_with(crate::staging::DERIVED))
        });
    }
}

fn collect_json(dir: &Path, out: &mut Vec<PathBuf>) {
    for entry in std::fs::read_dir(dir).into_iter().flatten().flatten() {
        let path = entry.path();
        if path.is_dir() {
            collect_json(&path, out);
        } else if path.extension().is_some_and(|ext| ext == "json") {
            out.push(path);
        }
    }
}

/// The scene id of a path under `artifacts/scenes/`.
fn scene_of(path: &str) -> Option<&str> {
    path.strip_prefix("artifacts/scenes/")?.split('/').next()
}

fn in_scope(path: &str, scope: &[String]) -> bool {
    scope.is_empty() || scene_of(path).is_none_or(|id| scope.iter().any(|item| item == id))
}

pub fn is_story_path(path: &str, scope: &[String]) -> bool {
    if path.starts_with("entities/") || path == "artifacts/story.json" {
        return true;
    }
    let Some(rest) = path.strip_prefix("artifacts/scenes/") else {
        return false;
    };
    let parts = rest.split('/').collect::<Vec<_>>();
    let story_file = match parts.as_slice() {
        [_, name] => matches!(
            *name,
            "breakdown.json" | "analysis.json" | "space.json" | "staging.json"
        ),
        [_, "beats", _, "beat.json"] => true,
        _ => false,
    };
    story_file && in_scope(path, scope)
}

/// What the shared story setup writes: the registry, and each scene's header
/// and set.
pub fn is_story_setup_path(path: &str, scope: &[String]) -> bool {
    is_story_path(path, scope)
        && (path.starts_with("entities/")
            || path == "artifacts/story.json"
            || path.ends_with("/breakdown.json")
            || path.ends_with("/space.json"))
}

/// What the story call of one scene writes.
pub fn is_scene_story_path(path: &str, scene_id: &str) -> bool {
    scene_of(path) == Some(scene_id) && !path.ends_with("/space.json") && is_story_path(path, &[])
}

pub fn is_direction_path(path: &str, scope: &[String]) -> bool {
    let Some(rest) = path.strip_prefix("artifacts/scenes/") else {
        return false;
    };
    let parts = rest.split('/').collect::<Vec<_>>();
    let direction_file = matches!(parts.as_slice(), [_, "beats", _, "shots", _, "shot.json"]);
    direction_file && in_scope(path, scope)
}

#[derive(Debug, Default)]
pub struct Applied {
    /// Paths written, in reply order.
    pub written: Vec<String>,
    /// Paths the stage may not touch.
    pub rejected: Vec<String>,
}

/// Writes the `files` and removes the `delete` paths of a reply, keeping only
/// what `allowed` accepts for this stage.
pub fn apply_files(
    workspace: &Path,
    reply: &Value,
    allowed: impl Fn(&str) -> bool,
) -> Result<Applied, String> {
    let mut applied = Applied::default();
    let mut files = Vec::new();
    let mut spaces = Vec::new();
    let permitted = |path: &str| brief::validate_artifact_path(path).is_ok() && allowed(path);
    for file in reply
        .get("files")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
    {
        let path = clean_file_path(file.get("path").and_then(Value::as_str).unwrap_or(""));
        if !permitted(&path) || !file.get("content").is_some_and(Value::is_object) {
            applied.rejected.push(path);
            continue;
        }
        let mut content = file["content"].clone();
        coerce_numbers(&mut content);
        applied.written.push(path.clone());
        if scene_of(&path).is_some() && path.ends_with("/space.json") {
            spaces.push((path, content));
            continue;
        }
        // Patching keeps what a partial reply leaves out, including the
        // occurrences parsed from the script into a breakdown.
        files.push(json!({
            "path": path,
            "content": content,
            "merge": workspace.join(&path).exists(),
        }));
    }
    for path in reply
        .get("delete")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(Value::as_str)
    {
        if !permitted(path) {
            applied.rejected.push(path.to_string());
        } else if workspace.join(path).is_file() {
            std::fs::remove_file(workspace.join(path)).map_err(|error| error.to_string())?;
        }
    }
    if !files.is_empty() {
        brief::write_many(workspace, &json!({ "files": files }))?;
    }
    // Sets go last, so they bind to the scene headers of this same reply.
    for (path, content) in spaces {
        write_space(workspace, &path, content)?;
    }
    if !applied.written.is_empty() {
        bind_spaces(workspace)?;
    }
    Ok(applied)
}

/// Gives the shots of a reply the next ids of their scene, so calls that share
/// a scene cannot collide.
pub fn number_shots(reply: &mut Value, scene_id: &str, count: &mut usize) {
    let mut renamed = std::collections::BTreeMap::<String, String>::new();
    let mut files = reply.get_mut("files").and_then(Value::as_array_mut);
    // Ids follow the script, so a shot written late does not read as played late.
    if let Some(files) = files.as_deref_mut() {
        files.sort_by_key(|file| {
            file.pointer("/content/source_start_line")
                .and_then(Value::as_i64)
                .unwrap_or(i64::MAX)
        });
    }
    for file in files.into_iter().flatten() {
        let path = file.get("path").and_then(Value::as_str).unwrap_or("");
        let parts = path.trim().split('/').collect::<Vec<_>>();
        let [head @ .., "shots", old, "shot.json"] = parts.as_slice() else {
            continue;
        };
        let id = renamed.entry((*old).to_string()).or_insert_with(|| {
            *count += 1;
            format!("{scene_id}_SH{count:02}")
        });
        let path = format!("{}/shots/{id}/shot.json", head.join("/"));
        file["path"] = json!(path);
        if let Some(content) = file.get_mut("content").and_then(Value::as_object_mut) {
            content.remove("shot_id");
        }
    }
}

/// A direction repair may change a beat's type and nothing else about it.
pub fn keep_beat_type_only(reply: &mut Value) {
    let files = reply.get_mut("files").and_then(Value::as_array_mut);
    for file in files.into_iter().flatten() {
        let is_beat = file
            .get("path")
            .and_then(Value::as_str)
            .is_some_and(|path| path.trim().ends_with("/beat.json"));
        if let Some(content) = file.get_mut("content").and_then(Value::as_object_mut) {
            if is_beat {
                content.retain(|key, _| key == "beat_type");
            }
        }
    }
}

fn scene_dirs(workspace: &Path) -> Vec<PathBuf> {
    let mut dirs = std::fs::read_dir(workspace.join("artifacts/scenes"))
        .into_iter()
        .flatten()
        .flatten()
        .map(|entry| entry.path())
        .filter(|path| path.is_dir())
        .collect::<Vec<_>>();
    dirs.sort();
    dirs
}

fn id_in<'a>(doc: &'a Value, key: &str) -> Option<&'a str> {
    doc.get(key)
        .and_then(Value::as_str)
        .filter(|id| !id.is_empty())
}

/// Adds or updates the set's rows by id; other fields merge.
fn merge_space(base: &mut Value, patch: Value) {
    let (Some(base), Value::Object(mut patch)) = (base.as_object_mut(), patch) else {
        return;
    };
    for (list, key) in [("entities", "entity_id"), ("anchors", "anchor_id")] {
        let Some(Value::Array(rows)) = patch.remove(list) else {
            continue;
        };
        let held = base.entry(list).or_insert_with(|| json!([]));
        let Some(held) = held.as_array_mut() else {
            continue;
        };
        for row in rows {
            let id = id_in(&row, key).map(str::to_string);
            let same = held
                .iter_mut()
                .find(|old| id.is_some() && id_in(old, key) == id.as_deref());
            match (same.and_then(Value::as_object_mut), row.as_object()) {
                (Some(old), Some(new)) => brief::deep_merge(old, new),
                _ => held.push(row),
            }
        }
    }
    brief::deep_merge(base, &patch);
}

/// Writes a set from a reply. Scenes in one place share a set and each may hold
/// a copy of it, so a change reaches every copy, and a partial file written for
/// one of those scenes adds to the shared set.
fn write_space(workspace: &Path, path: &str, mut content: Value) -> Result<(), String> {
    let scene_id = scene_of(path).unwrap_or_default().to_string();
    let header = workspace
        .join("artifacts/scenes")
        .join(&scene_id)
        .join("breakdown.json");
    let mut breakdown = library::read_json(&header).ok();
    let here = library::read_json(&workspace.join(path)).ok();
    let id = id_in(&content, "space_id")
        .or_else(|| breakdown.as_ref().and_then(|row| id_in(row, "space_id")))
        .or_else(|| here.as_ref().and_then(|row| id_in(row, "space_id")))
        .map(str::to_string)
        .unwrap_or_else(|| format!("SPC_{scene_id}"));
    if let Some(breakdown) = breakdown.as_mut() {
        if id_in(breakdown, "space_id") != Some(&id) {
            breakdown["space_id"] = json!(id);
            library::write_json(&header, breakdown)?;
        }
    }
    let holders = scene_dirs(workspace)
        .into_iter()
        .map(|dir| dir.join("space.json"))
        .filter(|file| {
            library::read_json(file)
                .ok()
                .is_some_and(|doc| id_in(&doc, "space_id") == Some(&id))
        })
        .collect::<Vec<_>>();
    content["space_id"] = json!(id);
    let mut set = match holders.first() {
        Some(file) => library::read_json(file)?,
        None => here.unwrap_or_else(|| {
            let location = breakdown.as_ref().and_then(|row| id_in(row, "location_id"));
            json!({"location_id": location.unwrap_or_default()})
        }),
    };
    merge_space(&mut set, content);
    if holders.is_empty() {
        return library::write_json(&workspace.join(path), &set);
    }
    for file in holders {
        library::write_json(&file, &set)?;
    }
    Ok(())
}

/// Every stored set must be some scene's set: a header without one takes its
/// directory's, and a set no scene uses any more is removed.
fn bind_spaces(workspace: &Path) -> Result<(), String> {
    let mut used = std::collections::BTreeSet::new();
    let mut sets = Vec::new();
    for dir in scene_dirs(workspace) {
        let file = dir.join("space.json");
        let set = library::read_json(&file)
            .ok()
            .and_then(|doc| id_in(&doc, "space_id").map(str::to_string));
        let header = dir.join("breakdown.json");
        if let Ok(mut breakdown) = library::read_json(&header) {
            match (id_in(&breakdown, "space_id"), &set) {
                (Some(id), _) => {
                    used.insert(id.to_string());
                }
                (None, Some(id)) => {
                    used.insert(id.clone());
                    breakdown["space_id"] = json!(id);
                    library::write_json(&header, &breakdown)?;
                }
                (None, None) => {}
            }
        }
        if let Some(id) = set {
            sets.push((file, id));
        }
    }
    if used.is_empty() {
        return Ok(());
    }
    for (file, id) in sets {
        if !used.contains(&id) {
            std::fs::remove_file(file).map_err(|error| error.to_string())?;
        }
    }
    Ok(())
}

/// Removes execution fields an intent reply wrote anyway.
pub fn drop_execution_fields(reply: &mut Value) {
    let files = reply.get_mut("files").and_then(Value::as_array_mut);
    for file in files.into_iter().flatten() {
        if let Some(content) = file.get_mut("content").and_then(Value::as_object_mut) {
            for field in EXECUTION_FIELDS {
                content.remove(*field);
            }
        }
    }
}

/// Patches execution fields onto the shots named in a `shots` reply.
pub fn apply_shots(pipeline: &mut Value, reply: &Value, ids: &[String]) -> usize {
    let patches = reply
        .get("shots")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|row| Some((row.get("shot_id")?.as_str()?, row)))
        .filter(|(id, _)| ids.iter().any(|item| item == id))
        .collect::<std::collections::BTreeMap<_, _>>();
    let names = shot_prose::Names::from_pipeline(pipeline);
    let registered = pipeline
        .pointer("/entity_registry/props")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|row| Some(row.get("prop_id")?.as_str()?.to_string()))
        .collect::<std::collections::BTreeSet<_>>();
    let mut patched = 0;
    for shot in pipeline
        .get_mut("shot_list")
        .and_then(Value::as_array_mut)
        .into_iter()
        .flatten()
    {
        let Some(patch) = shot
            .get("shot_id")
            .and_then(Value::as_str)
            .and_then(|id| patches.get(id))
        else {
            continue;
        };
        for field in EXECUTION_FIELDS {
            if let Some(value) = patch.get(*field) {
                shot[*field] = value.clone();
            }
        }
        keep_bound_performance(shot);
        add_props(shot, patch, &registered);
        shot_prose::clean(shot, &names);
        patched += 1;
    }
    patched
}

/// Performance annotates the shot's locked cast bindings: it can never name
/// someone the structure did not bind. Empty actions on bound characters are
/// kept so the gate can ask for their wording; unbound rows are unrepresentable
/// while structure is locked and are dropped at the write boundary.
fn keep_bound_performance(shot: &mut Value) {
    let bound = shot["cast_bindings"]
        .as_array()
        .into_iter()
        .flatten()
        .filter_map(|row| row.get("character_id").and_then(Value::as_str))
        .map(str::to_string)
        .collect::<std::collections::BTreeSet<_>>();
    if let Some(rows) = shot.get_mut("performance").and_then(Value::as_array_mut) {
        rows.retain(|row| {
            row.get("character_id")
                .and_then(Value::as_str)
                .is_some_and(|id| bound.contains(id))
        });
    }
}

/// A call that writes a shot's text may name a registered prop its structure
/// left out, so the prop keeps its reference image. It cannot remove one.
fn add_props(shot: &mut Value, patch: &Value, registered: &std::collections::BTreeSet<String>) {
    let mut listed = shot["prop_ids"].as_array().cloned().unwrap_or_default();
    let before = listed.len();
    for id in patch["props_in_text"].as_array().into_iter().flatten() {
        if id.as_str().is_some_and(|id| registered.contains(id)) && !listed.contains(id) {
            listed.push(id.clone());
        }
    }
    if listed.len() > before {
        shot["prop_ids"] = Value::Array(listed);
    }
}

/// Shots a repair adds are named by the model; an id without its scene would
/// collide with the same id in another scene.
pub fn scope_shot_ids(reply: &mut Value, scene_id: &str) {
    let prefix = format!("{scene_id}_");
    let files = reply.get_mut("files").and_then(Value::as_array_mut);
    for file in files.into_iter().flatten() {
        let path = file.get("path").and_then(Value::as_str).unwrap_or("");
        let parts = path.trim().split('/').collect::<Vec<_>>();
        let [head @ .., "shots", old, "shot.json"] = parts.as_slice() else {
            continue;
        };
        if old.starts_with(&prefix) {
            continue;
        }
        let path = format!("{}/shots/{prefix}{old}/shot.json", head.join("/"));
        file["path"] = json!(path);
        if let Some(content) = file.get_mut("content").and_then(Value::as_object_mut) {
            content.remove("shot_id");
        }
    }
}

/// The listed fields of an object, skipping the ones it lacks.
pub fn pick(value: &Value, keys: &[&str]) -> Value {
    Value::Object(
        keys.iter()
            .filter_map(|key| Some((key.to_string(), value.get(*key)?.clone())))
            .collect::<Map<_, _>>(),
    )
}

pub(crate) fn clean_file_path(raw: &str) -> String {
    let trimmed = raw
        .trim()
        .trim_matches(|c| c == '"' || c == char::from(39) || c == char::from(96))
        .trim();
    trimmed
        .replace('\\', "/")
        .trim_start_matches("./")
        .trim_start_matches('/')
        .to_string()
}

/// Checks the structural container of a stage reply and normalizes
/// JSON-stringified content objects. A model answering {} when the contract
/// asks for a files or shots array is invalid even though {} parses as JSON;
/// empty arrays remain valid for a no-op review.
fn check_reply_contract(
    value: &mut Value,
    container: &str,
    allow_empty_shell: bool,
) -> Result<(), String> {
    if allow_empty_shell && value.as_object().is_some_and(|object| object.is_empty()) {
        *value = json!({ container: [] });
        return Ok(());
    }
    // A list reply is commonly returned as a bare JSON array rather than
    // wrapped in its named key; both carry the identical list payload.
    if value.is_array() {
        let rows = std::mem::replace(value, Value::Null);
        *value = json!({ container: rows });
    }
    let rows = value
        .get_mut(container)
        .and_then(Value::as_array_mut)
        .ok_or_else(|| format!("missing top-level array field {container:?}"))?;
    for row in rows.iter_mut() {
        if !row.is_object() {
            return Err(format!("{container} entries must be JSON objects"));
        }
        if container == "files" {
            let path = row
                .get("path")
                .and_then(Value::as_str)
                .map(clean_file_path)
                .unwrap_or_default();
            if path.is_empty() {
                return Err(format!("every {container} entry needs a non-empty path"));
            }
            if let Some(text) = row.get("content").and_then(Value::as_str) {
                if let Ok(parsed) = serde_json::from_str::<Value>(text) {
                    if parsed.is_object() {
                        row["content"] = parsed;
                    }
                }
            }
            if !row.get("content").is_some_and(Value::is_object) {
                return Err(format!("{path}: content must be a JSON object"));
            }
            row["path"] = json!(path);
        } else if container == "shots" {
            if row
                .get("shot_id")
                .and_then(Value::as_str)
                .unwrap_or("")
                .trim()
                .is_empty()
            {
                return Err("every shots entry needs a non-empty shot_id".into());
            }
        } else if container == "findings" {
            let shot_id = row
                .get("shot_id")
                .and_then(Value::as_str)
                .unwrap_or("")
                .trim();
            let problem = row
                .get("problem")
                .and_then(Value::as_str)
                .unwrap_or("")
                .trim();
            if shot_id.is_empty() || problem.is_empty() {
                return Err("every findings entry needs a non-empty shot_id and problem".into());
            }
        }
    }
    Ok(())
}

/// Marks a stage error whose reply could not be read, even when asked again.
pub const UNREADABLE: &str = "unreadable reply: ";

#[derive(Clone)]
pub struct Caller {
    pub episode_id: String,
    pub run_id: String,
    pub job_id: String,
    pub thinking: bool,
    /// Bounds the calls in flight across a run.
    pub limit: std::sync::Arc<tokio::sync::Semaphore>,
}

impl Caller {
    /// Sends one stage call and checks JSON syntax plus its top-level reply
    /// contract, retrying with the specific failure reason when a model emits
    /// broken JSON or an empty shell such as an empty object.
    pub async fn ask(
        &self,
        stage: &str,
        model: &str,
        system: &str,
        user: &str,
        container: &str,
        allow_empty_shell: bool,
    ) -> Result<Value, String> {
        let mut scope = logs::Scope::operation("blueprint")
            .episode(&self.episode_id)
            .run(&self.run_id);
        scope.job_id = self.job_id.clone();
        scope.step = stage.to_string();
        let thinking = self.thinking;
        let _slot = self
            .limit
            .acquire()
            .await
            .map_err(|error| error.to_string())?;
        logs::scoped(scope, async {
            let mut last_problem = String::new();
            for _attempt in 0..3 {
                let prompt = if last_problem.is_empty() {
                    user.to_string()
                } else {
                    format!(
                        "{user}\n\nYour previous reply violated the reply contract: {last_problem}. Send the complete reply again as one JSON object whose top-level \"{container}\" is an array of objects (use an empty {container} array only when nothing at all needs changing). Fill every placeholder with a concrete id from the task."
                    )
                };
                let raw = llm::chat_authoring(system, &prompt, model, thinking).await?;
                match llm::parse_json_object(&raw) {
                    Ok(mut value) => match check_reply_contract(
                        &mut value,
                        container,
                        allow_empty_shell,
                    ) {
                        Ok(()) => return Ok(value),
                        Err(problem) => {
                            last_problem = format!("{problem} (reply: {})", truncate(&raw, 1200));
                        }
                    },
                    Err(error) => {
                        last_problem = format!("{error} (reply: {})", truncate(&raw, 1200));
                    }
                }
            }
            Err(format!("{UNREADABLE}{last_problem}"))
        })
        .await
        .map_err(|error| format!("{stage}: {error}"))
    }
}

fn truncate(text: &str, max_chars: usize) -> String {
    let mut out = text.chars().take(max_chars).collect::<String>();
    if text.chars().count() > max_chars {
        out.push_str("...");
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reply_contract_rejects_empty_shells_and_parses_string_content() {
        let mut empty = json!({});
        assert!(check_reply_contract(&mut empty, "files", false).is_err());
        let mut review_noop = json!({});
        check_reply_contract(&mut review_noop, "shots", true).unwrap();
        assert_eq!(review_noop["shots"], json!([]));
        let mut bad_rows = json!({"shots": ["not an object"]});
        assert!(check_reply_contract(&mut bad_rows, "shots", false).is_err());
        let mut missing_shot_id = json!([{"start_visual": "门开了"}]);
        assert!(check_reply_contract(&mut missing_shot_id, "shots", false).is_err());
        let mut malformed_findings = json!([{"shot_id": "S1", "start_visual": "不是 finding"}]);
        assert!(check_reply_contract(&mut malformed_findings, "findings", true).is_err());
        let mut good_findings =
            json!([{"shot_id": "S1", "problem": "走位出画", "fix": "重选机位"}]);
        check_reply_contract(&mut good_findings, "findings", true).unwrap();
        let mut ok = json!({"files":[
            {"path":"./artifacts/scenes/S1/beat.json","content":"{\"beat_type\":\"hook\"}"}
        ]});
        check_reply_contract(&mut ok, "files", false).unwrap();
        assert_eq!(ok["files"][0]["path"], "artifacts/scenes/S1/beat.json");
        assert_eq!(ok["files"][0]["content"]["beat_type"], "hook");
        let mut bare = json!([{"shot_id": "S1_SH01", "start_visual": "门开了"}]);
        check_reply_contract(&mut bare, "shots", false).unwrap();
        assert_eq!(bare["shots"][0]["shot_id"], "S1_SH01");
        let mut noop = json!({"shots": []});
        assert!(check_reply_contract(&mut noop, "shots", false).is_ok());
    }

    #[test]
    fn performance_is_closed_over_locked_cast_bindings() {
        let mut pipeline = json!({
            "shot_list": [
                {"shot_id": "S1_SH01", "cast_bindings": [{"character_id": "A"}], "performance": []},
                {"shot_id": "S1_SH02", "cast_bindings": [], "performance": []}
            ]
        });
        let reply = json!({"shots": [
            {"shot_id": "S1_SH01", "performance": [
                {"character_id": "A", "action": "回头"},
                {"character_id": "B", "action": "走进来"}
            ]},
            {"shot_id": "S1_SH02", "performance": [
                {"character_id": "A", "action": "钻入洞口"}
            ]}
        ]});
        apply_shots(&mut pipeline, &reply, &["S1_SH01".into(), "S1_SH02".into()]);
        assert_eq!(
            pipeline["shot_list"][0]["performance"]
                .as_array()
                .unwrap()
                .len(),
            1
        );
        assert_eq!(
            pipeline["shot_list"][0]["performance"][0]["character_id"],
            "A"
        );
        assert_eq!(pipeline["shot_list"][1]["performance"], json!([]));
    }

    #[test]
    fn a_text_call_adds_registered_props_and_removes_none() {
        let mut pipeline = json!({
            "entity_registry": {"props": [{"prop_id": "PRP_CUP"}, {"prop_id": "PRP_KEY"}]},
            "shot_list": [{"shot_id": "S1_SH01", "prop_ids": ["PRP_KEY"]}]
        });
        let reply =
            json!({"shots": [{"shot_id": "S1_SH01", "props_in_text": ["PRP_CUP", "PRP_GHOST"]}]});
        apply_shots(&mut pipeline, &reply, &["S1_SH01".to_string()]);
        assert_eq!(
            pipeline["shot_list"][0]["prop_ids"],
            json!(["PRP_KEY", "PRP_CUP"])
        );
    }

    #[test]
    fn a_repair_shot_id_carries_its_scene() {
        let path = |id: &str| format!("artifacts/scenes/S4/beats/S4_B001/shots/{id}/shot.json");
        let mut reply = json!({"files": [{"path": path("SH001")}, {"path": path("S4_SH02")}]});
        scope_shot_ids(&mut reply, "S4");
        assert_eq!(reply["files"][0]["path"], path("S4_SH001"));
        assert_eq!(reply["files"][1]["path"], path("S4_SH02"));
    }

    #[test]
    fn shot_ids_follow_script_lines_not_writing_order() {
        let shot = |old: &str, line: i64| {
            json!({
                "path": format!("artifacts/scenes/S1/beats/S1_B001/shots/{old}/shot.json"),
                "content": {"source_start_line": line}
            })
        };
        let mut reply = json!({"files": [shot("a", 196), shot("b", 195)]});
        number_shots(&mut reply, "S1", &mut 0);
        assert_eq!(reply["files"][0]["content"]["source_start_line"], 195);
        assert!(reply["files"][0]["path"]
            .as_str()
            .unwrap()
            .contains("S1_SH01"));
    }

    fn templates() -> String {
        crate::templates::read_template_source(&crate::templates::template_source())
            .expect("templates")
    }

    #[test]
    fn each_stage_gets_only_its_rules_and_templates() {
        let templates = templates();
        for stage in [
            Kind::Intent,
            Kind::IntentReview,
            Kind::Execution,
            Kind::DirectionReview,
        ] {
            let prompt = stage.system(&templates);
            assert!(prompt.contains("## What to pin down, what to leave open"));
            assert!(prompt.contains("transition_in.handoff"));
        }
        let story = Kind::Story.system(&templates);
        assert!(story.contains("film.story.scene_beat"));
        assert!(!story.contains("film.direction.shot"));
        assert!(story.contains("  blocking:"));
        let intent = Kind::Intent.system(&templates);
        assert!(intent.contains("film.direction.shot"));
        assert!(intent.contains("## Shot intent"));
        assert!(!intent.contains("## Execution"));
        assert!(intent.contains("`worn_props`"));
        assert!(
            !intent.contains("沿用同场上一镜"),
            "props do not carry over between shots"
        );
        assert!(Kind::Execution.system(&templates).contains("## Execution"));
        assert!(Kind::DirectionReview
            .system(&templates)
            .contains("## Review"));
        for kind in [Kind::Story, Kind::Intent, Kind::Execution] {
            assert!(kind.system(&templates).contains("JSON"));
        }
    }

    #[test]
    fn a_stage_writes_only_its_own_paths_inside_its_scope() {
        let temp = tempfile::tempdir().expect("temp");
        let scope = vec!["S002".to_string()];
        let reply = json!({"files": [
            {"path": "artifacts/scenes/S002/beats/S002_B001/beat.json", "content": {"beat_type": "hook"}, "merge": true},
            {"path": "artifacts/scenes/S001/analysis.json", "content": {}},
            {"path": "artifacts/scenes/S002/beats/S002_B001/shots/SH1/shot.json", "content": {}},
            {"path": "pipeline.json", "content": {}},
            {"path": "entities/props/prp_key.json", "content": {"name": "钥匙"}}
        ]});
        let applied =
            apply_files(temp.path(), &reply, |path| is_story_path(path, &scope)).expect("apply");
        assert_eq!(applied.written.len(), 2);
        assert_eq!(applied.rejected.len(), 3);
        assert!(!temp.path().join("pipeline.json").exists());

        let delete = json!({"delete": ["entities/props/prp_key.json", "../x.json"]});
        let applied =
            apply_files(temp.path(), &delete, |path| is_story_path(path, &scope)).expect("delete");
        assert_eq!(applied.rejected, ["../x.json"]);
        assert!(!temp.path().join("entities/props/prp_key.json").exists());
        assert!(is_direction_path(
            "artifacts/scenes/S002/beats/B/shots/SH1/shot.json",
            &scope
        ));
        assert!(!is_direction_path(
            "artifacts/scenes/S002/space.json",
            &scope
        ));
    }

    #[test]
    fn scenes_sharing_a_set_stay_one_set() {
        let temp = tempfile::tempdir().expect("temp");
        let root = temp.path();
        let allowed = |path: &str| is_story_path(path, &[]);
        let file = |scene: &str, name: &str| format!("artifacts/scenes/{scene}/{name}.json");
        let setup = json!({"files": [
            {"path": file("S001", "space"), "content": {"space_id": "SPC_S001", "location_id": "loc",
                "anchors": [{"anchor_id": "cam", "kind": "camera_station"}]}},
            {"path": file("S001", "breakdown"), "content": {"space_id": "SPC_S001"}},
            {"path": file("S002", "breakdown"), "content": {"space_id": "SPC_S001"}},
            {"path": file("S003", "breakdown"), "content": {"location_id": "loc"}}
        ]});
        apply_files(root, &setup, allowed).expect("setup");
        // A repair adds a mark through the later scene's directory.
        let repair = json!({"files": [{"path": file("S002", "space"), "content": {
            "anchors": [{"anchor_id": "mark_a", "kind": "character_mark"}]}}]});
        apply_files(root, &repair, allowed).expect("repair");
        let set = library::read_json(&root.join(file("S001", "space"))).expect("set");
        assert_eq!(set["anchors"].as_array().unwrap().len(), 2);
        assert!(!root.join(file("S002", "space")).exists());

        // With a copy in both directories, a patch to one changes both.
        library::write_json(&root.join(file("S002", "space")), &set).expect("copy");
        let patch = json!({"files": [{"path": file("S002", "space"), "content": {
            "space_id": "SPC_S001", "anchors": [{"anchor_id": "cam", "name": "wide"}]}}]});
        apply_files(root, &patch, allowed).expect("patch");
        let first = library::read_json(&root.join(file("S001", "space"))).expect("first");
        let second = library::read_json(&root.join(file("S002", "space"))).expect("second");
        assert_eq!(first, second);
        assert_eq!(first["anchors"][0]["name"], "wide");
        assert_eq!(first["anchors"][0]["kind"], "camera_station");

        // A set without an id takes the scene's, and one nobody uses is dropped.
        let loose = json!({"files": [{"path": file("S003", "space"), "content": {"anchors": []}}]});
        apply_files(root, &loose, allowed).expect("loose");
        let own = library::read_json(&root.join(file("S003", "space"))).expect("own");
        assert_eq!(own["space_id"], "SPC_S003");
        assert_eq!(own["location_id"], "loc");
        let moved = json!({"files": [{"path": file("S003", "breakdown"), "content": {"space_id": "SPC_S001"}}]});
        apply_files(root, &moved, allowed).expect("moved");
        assert!(!root.join(file("S003", "space")).exists());
    }

    #[test]
    fn shot_replies_cannot_touch_locked_fields() {
        let mut pipeline = json!({"shot_list": [
            {"shot_id": "A", "duration_sec": 4},
            {"shot_id": "B", "duration_sec": 4}
        ]});
        let reply = json!({"shots": [
            {"shot_id": "A", "video_prompt": "推近", "duration_sec": 9},
            {"shot_id": "B", "video_prompt": "不在本批"}
        ]});
        assert_eq!(apply_shots(&mut pipeline, &reply, &["A".to_string()]), 1);
        assert_eq!(pipeline["shot_list"][0]["video_prompt"], "推近");
        assert_eq!(pipeline["shot_list"][0]["duration_sec"], 4);
        assert!(pipeline["shot_list"][1].get("video_prompt").is_none());
    }

    #[test]
    fn a_whole_breakdown_reply_keeps_parsed_occurrences() {
        let temp = tempfile::tempdir().expect("temp");
        let path = "artifacts/scenes/S001/breakdown.json";
        library::write_json(
            &temp.path().join(path),
            &json!({"dialogue_occurrences": [{"occurrence_id": "D1"}]}),
        )
        .expect("seed");
        let reply = json!({"files": [{"path": path, "content": {"summary": "雨夜"}}]});
        apply_files(temp.path(), &reply, |path| is_story_path(path, &[])).expect("apply");
        let saved = library::read_json(&temp.path().join(path)).expect("read");
        assert_eq!(saved["summary"], "雨夜");
        assert_eq!(saved["dialogue_occurrences"][0]["occurrence_id"], "D1");
    }

    #[test]
    fn a_partial_patch_keeps_nested_siblings_and_numbers_stay_numbers() {
        let temp = tempfile::tempdir().expect("temp");
        let path = "artifacts/scenes/S001/beats/B/shots/SH1/shot.json";
        let allowed = |path: &str| is_direction_path(path, &[]);
        let first = json!({"files": [{"path": path, "content": {
            "source_start_line": "2", "duration_sec": "4.5",
            "spatial_intent": {"space_id": "sp", "camera_station_id": "cam_a", "camera_end_station_id": "cam_b"}
        }}]});
        apply_files(temp.path(), &first, allowed).expect("write");
        let patch = json!({"files": [{"path": path, "content": {
            "spatial_intent": {"camera_station_id": "cam_c", "camera_end_station_id": null}
        }}]});
        apply_files(temp.path(), &patch, allowed).expect("patch");
        let shot = library::read_json(&temp.path().join(path)).expect("read");
        assert_eq!(shot["source_start_line"], 2);
        assert_eq!(shot["duration_sec"], 4.5);
        assert_eq!(
            shot["spatial_intent"],
            json!({"space_id": "sp", "camera_station_id": "cam_c"})
        );
    }

    #[test]
    fn intent_is_not_shown_the_execution_fields() {
        let templates = templates();
        let intent = Kind::Intent.system(&templates);
        assert!(!intent.contains("  video_prompt:"));
        assert!(intent.contains("  camera_move:"));
        assert!(Kind::Execution
            .system(&templates)
            .contains("  video_prompt:"));
    }

    #[test]
    fn several_patches_to_one_file_in_a_reply_all_apply() {
        let temp = tempfile::tempdir().expect("temp");
        let path = "artifacts/scenes/S001/beats/B/shots/SH1/shot.json";
        let allowed = |path: &str| is_direction_path(path, &[]);
        for existing in [false, true] {
            if existing {
                library::write_json(&temp.path().join(path), &json!({"shot_size": "wide"}))
                    .expect("seed");
            } else {
                std::fs::remove_file(temp.path().join(path)).ok();
            }
            let reply = json!({"files": [
                {"path": path, "content": {"transition_in": {"motivation": "她转身"}}},
                {"path": path, "content": {"duration_sec": 4, "transition_in": {"kind": "hard_cut"}}}
            ]});
            apply_files(temp.path(), &reply, allowed).expect("apply");
            let shot = library::read_json(&temp.path().join(path)).expect("read");
            assert_eq!(shot["transition_in"]["motivation"], "她转身");
            assert_eq!(shot["transition_in"]["kind"], "hard_cut");
            assert_eq!(shot["duration_sec"], 4);
            assert_eq!(shot.get("shot_size").is_some(), existing);
        }
    }
}
