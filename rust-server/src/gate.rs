use std::collections::{BTreeSet, HashSet};

use serde::{Deserialize, Serialize};
use serde_json::Value;

const BEAT_TYPES: &[&str] = &[
    "setup",
    "hook",
    "turn",
    "reveal",
    "reaction",
    "action",
    "resolution",
];

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct RepairTicket {
    pub kind: String,
    pub owner: String,
    pub action: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub options: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub must_not_touch: Vec<String>,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
pub struct GateFinding {
    pub finding_id: String,
    pub rule: String,
    pub stage: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub file: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub field_path: String,
    pub severity: String,
    pub blocking: bool,
    pub problem: String,
    pub expected: String,
    pub repair: RepairTicket,
    pub verify: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
pub struct StoryCatalog {
    #[serde(default)]
    pub character_ids: Vec<String>,
    #[serde(default)]
    pub location_ids: Vec<String>,
    #[serde(default)]
    pub prop_ids: Vec<String>,
}

#[derive(Debug, Clone, Default, Deserialize)]
pub struct StoryGateRequest {
    pub pipeline: Value,
    #[serde(default)]
    pub source_text: String,
    #[serde(default)]
    pub catalog: StoryCatalog,
    #[serde(default)]
    pub episode_id: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct StoryGateResponse {
    pub stage: String,
    pub blocking: bool,
    pub findings: Vec<GateFinding>,
}

pub fn run_story_gate(request: &StoryGateRequest) -> StoryGateResponse {
    let mut findings = Vec::new();
    let source_lines: Vec<&str> = request.source_text.split('\n').collect();
    scan_placeholders(&request.pipeline, "pipeline", &mut findings);

    let scene_index = request
        .pipeline
        .get("scene_index")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if scene_index.is_empty() {
        push(
            &mut findings,
            "structural.scene_index",
            "pipeline.json",
            "scene_index",
            "blocker",
            "scene_index is missing",
            "server-injected scene_index with locked headings and source lines",
            "needs_human",
            "locked",
            "re-run source split so scene_index exists",
            &[],
            &[
                "scene_id",
                "heading",
                "source_start_line",
                "source_end_line",
            ],
        );
    }
    cover_source_lines(&scene_index, &source_lines, &mut findings);

    let story_map = request.pipeline.get("story_map");
    if story_map.is_none() {
        push(
            &mut findings,
            "structural.story_map",
            "artifacts/story.json",
            "story_map",
            "blocker",
            "story_map is missing",
            "authored story_map with exactly one protagonist",
            "needs_llm",
            "authored",
            "write story_map from the story template",
            &[],
            &[],
        );
    }

    let registry = request
        .pipeline
        .get("entity_registry")
        .cloned()
        .or_else(|| story_map.cloned())
        .unwrap_or(Value::Null);
    check_characters(&registry, request, &mut findings);
    check_locations(&registry, request, &mut findings);
    check_props(&registry, request, &mut findings);

    let artifacts = request
        .pipeline
        .get("scene_artifacts")
        .and_then(Value::as_object);
    let spaces = request
        .pipeline
        .get("scene_spaces")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();

    for scene in &scene_index {
        let scene_id = scene
            .get("scene_id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        let artifact = artifacts.and_then(|map| map.get(&scene_id));
        let Some(artifact) = artifact else {
            push(
                &mut findings,
                "coverage.scene_artifact",
                "artifacts/scenes/{{scene_id}}/breakdown.json",
                &format!("scene_artifacts.{scene_id}"),
                "blocker",
                &format!("scene {scene_id} has no breakdown/beats"),
                "each scene_index entry has breakdown and analysis.beats",
                "needs_llm",
                "authored",
                "write scene breakdown and beats from the templates",
                &[],
                &[],
            );
            continue;
        };
        check_breakdown(scene, artifact, &source_lines, request, &mut findings);
        check_beats(scene, artifact, &mut findings);
        check_scene_space(scene, artifact, &spaces, &mut findings);
    }

    let blocking = findings.iter().any(|finding| finding.blocking);
    StoryGateResponse {
        stage: "story".into(),
        blocking,
        findings,
    }
}

fn cover_source_lines(
    scene_index: &[Value],
    source_lines: &[&str],
    findings: &mut Vec<GateFinding>,
) {
    if source_lines.iter().all(|line| line.trim().is_empty()) {
        return;
    }
    let mut covered = vec![false; source_lines.len()];
    for scene in scene_index {
        let start = scene
            .get("source_start_line")
            .and_then(Value::as_i64)
            .unwrap_or(0);
        let end = scene
            .get("source_end_line")
            .and_then(Value::as_i64)
            .unwrap_or(0);
        if start <= 0 || end < start {
            continue;
        }
        for line in start..=end {
            let idx = (line as usize).saturating_sub(1);
            if idx < covered.len() {
                covered[idx] = true;
            }
        }
    }
    for (idx, line) in source_lines.iter().enumerate() {
        if line.trim().is_empty() {
            continue;
        }
        if !covered[idx] {
            push(
                findings,
                "coverage.source_lines",
                "script",
                &format!("source_line.{}", idx + 1),
                "blocker",
                &format!("source line {} is not covered by scene_index", idx + 1),
                "every non-empty script line belongs to exactly the indexed scenes",
                "needs_human",
                "locked",
                "restore scene_index coverage from the locked source split",
                &[],
                &["source_start_line", "source_end_line"],
            );
        }
    }
}

fn check_characters(registry: &Value, request: &StoryGateRequest, findings: &mut Vec<GateFinding>) {
    let characters = registry
        .get("characters")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let catalog: HashSet<&str> = request
        .catalog
        .character_ids
        .iter()
        .map(String::as_str)
        .collect();
    let mut protagonists = 0;
    for character in &characters {
        let id = character
            .get("character_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        if id.is_empty()
            || id.contains("{{")
            || id.starts_with("tmp_")
            || id.starts_with("pending_")
        {
            push(
                findings,
                "structural.character_id",
                "entities/characters",
                "character_id",
                "blocker",
                "character_id is empty or unfinished",
                "server-injected locked character_id",
                "needs_human",
                "locked",
                "keep the injected character_id",
                &[],
                &["character_id"],
            );
        }
        let role = character.get("role").and_then(Value::as_str).unwrap_or("");
        if role == "protagonist" {
            protagonists += 1;
        }
        let decision = character
            .get("decision")
            .and_then(Value::as_str)
            .unwrap_or("create");
        if decision == "reuse" {
            let existing = character
                .get("existing_character_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            if existing.is_empty() || !catalog.contains(existing) {
                let options: Vec<String> = request.catalog.character_ids.clone();
                push(
                    findings,
                    "referential.reuse_exists",
                    &format!("entities/characters/{id}.json"),
                    "existing_character_id",
                    "blocker",
                    "reuse points at a character that is not in the catalog",
                    "existing_character_id must hit the series or episode catalog",
                    "deterministic_local",
                    "authored",
                    "replace with a catalog id, or change decision to create",
                    &options,
                    &["character_id"],
                );
            }
        } else {
            let scope = character.get("scope").and_then(Value::as_str).unwrap_or("");
            if scope != "episode" {
                push(
                    findings,
                    "ownership.new_scope",
                    &format!("entities/characters/{id}.json"),
                    "scope",
                    "blocker",
                    "new characters must stay episode-scoped",
                    "scope=episode for every newly created entity",
                    "deterministic_local",
                    "authored",
                    "set scope to episode",
                    &["episode".into()],
                    &["character_id"],
                );
            }
            if !request.episode_id.is_empty() {
                if let Some(owner) = character.get("owner_episode_id").and_then(Value::as_str) {
                    if !owner.is_empty() && owner != request.episode_id {
                        push(
                            findings,
                            "ownership.owner_episode",
                            &format!("entities/characters/{id}.json"),
                            "owner_episode_id",
                            "blocker",
                            "owner_episode_id was rewritten",
                            "owner_episode_id stays the locked episode id",
                            "needs_human",
                            "locked",
                            "restore the injected owner_episode_id",
                            &[],
                            &["owner_episode_id"],
                        );
                    }
                }
            }
        }
        let identity = character
            .get("identity_baseline")
            .and_then(Value::as_str)
            .unwrap_or("");
        if identity.contains('“') || identity.contains('"') || identity.contains("说道") {
            push(
                findings,
                "structural.identity_leak",
                &format!("entities/characters/{id}.json"),
                "identity_baseline",
                "major",
                "identity_baseline contains narrative or dialogue",
                "identity_baseline is appearance and identity, not plot action",
                "needs_llm",
                "authored",
                "rewrite identity_baseline without story events or quoted dialogue",
                &[],
                &[],
            );
        }
    }
    if protagonists != 1 {
        push(
            findings,
            "structural.protagonist",
            "artifacts/story.json",
            "entity_registry.characters.role",
            "blocker",
            &format!("expected exactly 1 protagonist, found {protagonists}"),
            "exactly one character has role=protagonist",
            "needs_llm",
            "authored",
            "mark exactly one protagonist",
            &[],
            &[],
        );
    }
}

fn check_locations(registry: &Value, request: &StoryGateRequest, findings: &mut Vec<GateFinding>) {
    let locations = registry
        .get("locations")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let catalog: HashSet<&str> = request
        .catalog
        .location_ids
        .iter()
        .map(String::as_str)
        .collect();
    for location in locations {
        let decision = location
            .get("decision")
            .and_then(Value::as_str)
            .unwrap_or("create");
        let id = location
            .get("location_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        if decision == "reuse" {
            let existing = location
                .get("existing_location_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            if existing.is_empty() || (!catalog.is_empty() && !catalog.contains(existing)) {
                push(
                    findings,
                    "referential.reuse_exists",
                    &format!("entities/locations/{id}.json"),
                    "existing_location_id",
                    "blocker",
                    "reuse points at a location that is not in the catalog",
                    "existing_location_id must hit the catalog",
                    "deterministic_local",
                    "authored",
                    "replace with a catalog id, or change decision to create",
                    &request.catalog.location_ids,
                    &["location_id"],
                );
            }
        } else if location.get("scope").and_then(Value::as_str).unwrap_or("") != "episode" {
            push(
                findings,
                "ownership.new_scope",
                &format!("entities/locations/{id}.json"),
                "scope",
                "blocker",
                "new locations must stay episode-scoped",
                "scope=episode",
                "deterministic_local",
                "authored",
                "set scope to episode",
                &["episode".into()],
                &["location_id"],
            );
        }
    }
}

fn check_props(registry: &Value, request: &StoryGateRequest, findings: &mut Vec<GateFinding>) {
    let props = registry
        .get("props")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let catalog: HashSet<&str> = request
        .catalog
        .prop_ids
        .iter()
        .map(String::as_str)
        .collect();
    for prop in props {
        let decision = prop
            .get("decision")
            .and_then(Value::as_str)
            .unwrap_or("create");
        let id = prop
            .get("prop_id")
            .or_else(|| prop.get("element_id"))
            .and_then(Value::as_str)
            .unwrap_or("");
        if decision == "reuse" {
            let existing = prop
                .get("existing_element_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            if existing.is_empty() || (!catalog.is_empty() && !catalog.contains(existing)) {
                push(
                    findings,
                    "referential.reuse_exists",
                    &format!("entities/props/{id}.json"),
                    "existing_element_id",
                    "blocker",
                    "reuse points at a prop that is not in the catalog",
                    "existing_element_id must hit the catalog",
                    "deterministic_local",
                    "authored",
                    "replace with a catalog id, or change decision to create",
                    &request.catalog.prop_ids,
                    &["element_id"],
                );
            }
        } else if prop.get("scope").and_then(Value::as_str).unwrap_or("") != "episode" {
            push(
                findings,
                "ownership.new_scope",
                &format!("entities/props/{id}.json"),
                "scope",
                "blocker",
                "new props must stay episode-scoped",
                "scope=episode",
                "deterministic_local",
                "authored",
                "set scope to episode",
                &["episode".into()],
                &["element_id"],
            );
        }
    }
}

fn check_breakdown(
    scene: &Value,
    artifact: &Value,
    source_lines: &[&str],
    request: &StoryGateRequest,
    findings: &mut Vec<GateFinding>,
) {
    let scene_id = scene.get("scene_id").and_then(Value::as_str).unwrap_or("");
    let breakdown = artifact.get("breakdown");
    let Some(breakdown) = breakdown else {
        push(
            findings,
            "structural.breakdown",
            "artifacts/scenes/{{scene_id}}/breakdown.json",
            &format!("scene_artifacts.{scene_id}.breakdown"),
            "blocker",
            "scene breakdown is missing",
            "authored breakdown with story_time, location, cast, occurrences",
            "needs_llm",
            "authored",
            "write the scene breakdown template",
            &[],
            &[],
        );
        return;
    };
    for field in [
        "scene_id",
        "heading",
        "source_start_line",
        "source_end_line",
    ] {
        if breakdown.get(field) != scene.get(field) && scene.get(field).is_some() {
            push(
                findings,
                "ownership.locked_scene",
                "artifacts/scenes/{{scene_id}}/breakdown.json",
                &format!("scene_artifacts.{scene_id}.breakdown.{field}"),
                "blocker",
                &format!("{field} does not match the locked scene_index"),
                "scene_id, heading, and source lines stay server-injected",
                "needs_human",
                "locked",
                "restore the locked scene_index values",
                &[],
                &[field],
            );
        }
    }
    if breakdown
        .get("story_time")
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim()
        .is_empty()
    {
        push(
            findings,
            "structural.story_time",
            "artifacts/scenes/{{scene_id}}/breakdown.json",
            &format!("scene_artifacts.{scene_id}.breakdown.story_time"),
            "blocker",
            "story_time is missing",
            "authored story_time",
            "needs_llm",
            "authored",
            "fill story_time from the script heading or action",
            &[],
            &[],
        );
    }
    let location_id = breakdown
        .get("location_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    if location_id.is_empty() {
        push(
            findings,
            "referential.location",
            "artifacts/scenes/{{scene_id}}/breakdown.json",
            &format!("scene_artifacts.{scene_id}.breakdown.location_id"),
            "blocker",
            "location_id is missing",
            "location_id hits the registry",
            "needs_llm",
            "authored",
            "bind an existing or newly created location",
            &request.catalog.location_ids,
            &[],
        );
    }
    let occurrences = breakdown
        .get("dialogue_occurrences")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let start = scene
        .get("source_start_line")
        .and_then(Value::as_i64)
        .unwrap_or(1) as usize;
    let end = scene
        .get("source_end_line")
        .and_then(Value::as_i64)
        .unwrap_or(start as i64) as usize;
    let slice = source_slice(source_lines, start, end);
    for occurrence in occurrences {
        let text = occurrence.get("text").and_then(Value::as_str).unwrap_or("");
        if text.is_empty() {
            continue;
        }
        if !slice.contains(text) {
            push(
                findings,
                "referential.dialogue_verbatim",
                "artifacts/scenes/{{scene_id}}/breakdown.json",
                &format!("scene_artifacts.{scene_id}.breakdown.dialogue_occurrences"),
                "blocker",
                &format!("dialogue occurrence is not verbatim in the scene source: {text}"),
                "dialogue text matches the script lines exactly",
                "needs_llm",
                "authored",
                "copy the spoken line from the source excerpt",
                &[],
                &[],
            );
        }
        let speaker = occurrence
            .get("speaker_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        if speaker.is_empty() {
            push(
                findings,
                "structural.speaker",
                "artifacts/scenes/{{scene_id}}/breakdown.json",
                &format!("scene_artifacts.{scene_id}.breakdown.dialogue_occurrences.speaker_id"),
                "major",
                "dialogue occurrence is missing speaker_id",
                "speaker_id hits a registry character",
                "needs_llm",
                "authored",
                "bind the speaker",
                &request.catalog.character_ids,
                &[],
            );
        }
    }
}

fn check_beats(scene: &Value, artifact: &Value, findings: &mut Vec<GateFinding>) {
    let scene_id = scene.get("scene_id").and_then(Value::as_str).unwrap_or("");
    let beats = artifact
        .get("analysis")
        .and_then(|analysis| analysis.get("beats"))
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if beats.is_empty() {
        push(
            findings,
            "structural.beats",
            "artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json",
            &format!("scene_artifacts.{scene_id}.analysis.beats"),
            "blocker",
            "scene beats are missing",
            "authored beats with beat_type and source lines",
            "needs_llm",
            "authored",
            "write scene beats from the template",
            &[],
            &[],
        );
        return;
    }
    let scene_start = scene
        .get("source_start_line")
        .and_then(Value::as_i64)
        .unwrap_or(0);
    let scene_end = scene
        .get("source_end_line")
        .and_then(Value::as_i64)
        .unwrap_or(0);
    for beat in beats {
        let beat_id = beat.get("beat_id").and_then(Value::as_str).unwrap_or("");
        if beat_id.is_empty() {
            push(
                findings,
                "ownership.beat_id",
                "artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json",
                &format!("scene_artifacts.{scene_id}.analysis.beats.beat_id"),
                "blocker",
                "beat_id is missing",
                "server-injected beat_id",
                "needs_human",
                "locked",
                "keep the injected beat_id",
                &[],
                &["beat_id"],
            );
        }
        let beat_type = beat.get("beat_type").and_then(Value::as_str).unwrap_or("");
        if !BEAT_TYPES.contains(&beat_type) {
            push(
                findings,
                "structural.beat_type",
                "artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json",
                &format!("scene_artifacts.{scene_id}.analysis.beats.{beat_id}.beat_type"),
                "blocker",
                &format!("beat_type {beat_type:?} is not in the story enum"),
                "setup|hook|turn|reveal|reaction|action|resolution",
                "deterministic_local",
                "authored",
                "replace beat_type with a legal enum value",
                &BEAT_TYPES
                    .iter()
                    .map(|value| (*value).to_string())
                    .collect::<Vec<_>>(),
                &[],
            );
        }
        let start = beat
            .get("source_start_line")
            .and_then(Value::as_i64)
            .unwrap_or(0);
        let end = beat
            .get("source_end_line")
            .and_then(Value::as_i64)
            .unwrap_or(0);
        if start < scene_start || end > scene_end || start <= 0 || end < start {
            push(
                findings,
                "referential.beat_lines",
                "artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json",
                &format!("scene_artifacts.{scene_id}.analysis.beats.{beat_id}"),
                "blocker",
                "beat source lines fall outside the locked scene range",
                "beat lines stay inside the scene source range",
                "needs_llm",
                "authored",
                "point the beat at lines inside the scene",
                &[],
                &["scene_id"],
            );
        }
    }
}

fn check_scene_space(
    scene: &Value,
    artifact: &Value,
    spaces: &[Value],
    findings: &mut Vec<GateFinding>,
) {
    let scene_id = scene.get("scene_id").and_then(Value::as_str).unwrap_or("");
    let breakdown = artifact.get("breakdown").cloned().unwrap_or(Value::Null);
    let cast = breakdown
        .get("cast_present_ids")
        .or_else(|| breakdown.get("cast_present"))
        .and_then(Value::as_array)
        .map(|items| items.len())
        .unwrap_or(0);
    if cast < 2 {
        return;
    }
    let location_id = breakdown
        .get("location_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let space = spaces.iter().find(|space| {
        space.get("location_id").and_then(Value::as_str) == Some(location_id)
            || space.get("space_id").and_then(Value::as_str)
                == breakdown.get("space_id").and_then(Value::as_str)
    });
    let Some(space) = space else {
        push(
            findings,
            "structural.scene_space",
            "artifacts/scenes/{{scene_id}}/space.json",
            &format!("scene_spaces.{location_id}"),
            "blocker",
            "complex scene has no SceneSpace",
            "metric SceneSpace with units=m and up_axis=z",
            "needs_llm",
            "authored",
            "author SceneSpace for this location",
            &[],
            &[],
        );
        return;
    };
    if space.get("units").and_then(Value::as_str) != Some("m")
        || space
            .get("up_axis")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_ascii_lowercase()
            != "z"
    {
        push(
            findings,
            "structural.scene_space_units",
            "artifacts/scenes/{{scene_id}}/space.json",
            "scene_spaces",
            "blocker",
            "SceneSpace must use metric units=m and up_axis=z",
            "units=m, up_axis=z",
            "deterministic_local",
            "authored",
            "set units to m and up_axis to z",
            &[],
            &[],
        );
    }
    let _ = scene_id;
}

fn scan_placeholders(value: &Value, path: &str, findings: &mut Vec<GateFinding>) {
    match value {
        Value::String(text) if text.contains("{{") && text.contains("}}") => {
            push(
                findings,
                "structural.placeholder",
                path,
                path,
                "blocker",
                &format!("unfinished placeholder remains: {text}"),
                "templates are instantiated; residual {{...}} is unfinished work",
                "needs_llm",
                "authored",
                "replace the placeholder with authored content",
                &[],
                &[],
            );
        }
        Value::Array(items) => {
            for (idx, item) in items.iter().enumerate() {
                scan_placeholders(item, &format!("{path}[{idx}]"), findings);
            }
        }
        Value::Object(map) => {
            for (key, item) in map {
                scan_placeholders(item, &format!("{path}.{key}"), findings);
            }
        }
        _ => {}
    }
}

fn source_slice(lines: &[&str], start: usize, end: usize) -> String {
    if start == 0 || lines.is_empty() {
        return String::new();
    }
    let from = start.saturating_sub(1).min(lines.len());
    let to = end.min(lines.len());
    lines[from..to].join("\n")
}

fn push(
    findings: &mut Vec<GateFinding>,
    rule: &str,
    file: &str,
    field_path: &str,
    severity: &str,
    problem: &str,
    expected: &str,
    kind: &str,
    owner: &str,
    action: &str,
    options: &[String],
    must_not_touch: &[&str],
) {
    let index = findings.len() + 1;
    findings.push(GateFinding {
        finding_id: format!("GATE_story_{index:03}"),
        rule: rule.into(),
        stage: "story".into(),
        file: file.into(),
        field_path: field_path.into(),
        severity: severity.into(),
        blocking: severity == "blocker" || severity == "major",
        problem: problem.into(),
        expected: expected.into(),
        repair: RepairTicket {
            kind: kind.into(),
            owner: owner.into(),
            action: action.into(),
            options: options.to_vec(),
            must_not_touch: must_not_touch
                .iter()
                .map(|value| (*value).to_string())
                .collect(),
        },
        verify: format!("gate.story --rule {rule}"),
    });
    let _ = BTreeSet::<String>::new();
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn valid_request() -> StoryGateRequest {
        StoryGateRequest {
            source_text: "INT. ROOM - NIGHT\nLIN: Stay.".into(),
            episode_id: "ep1".into(),
            catalog: StoryCatalog {
                character_ids: vec!["chr_old".into()],
                location_ids: vec![],
                prop_ids: vec![],
            },
            pipeline: json!({
                "scene_index": [{
                    "scene_id": "sc1",
                    "heading": "INT. ROOM - NIGHT",
                    "source_start_line": 1,
                    "source_end_line": 2
                }],
                "story_map": { "logline": "A wait." },
                "entity_registry": {
                    "characters": [{
                        "character_id": "chr_lin",
                        "decision": "create",
                        "scope": "episode",
                        "owner_episode_id": "ep1",
                        "name": "Lin",
                        "role": "protagonist",
                        "identity_baseline": "short hair"
                    }],
                    "locations": [{
                        "location_id": "loc_room",
                        "decision": "create",
                        "scope": "episode",
                        "name": "Room"
                    }],
                    "props": []
                },
                "scene_artifacts": {
                    "sc1": {
                        "breakdown": {
                            "scene_id": "sc1",
                            "heading": "INT. ROOM - NIGHT",
                            "source_start_line": 1,
                            "source_end_line": 2,
                            "story_time": "night",
                            "location_id": "loc_room",
                            "cast_present_ids": ["chr_lin"],
                            "dialogue_occurrences": [{
                                "occurrence_id": "d1",
                                "speaker_id": "chr_lin",
                                "text": "Stay."
                            }]
                        },
                        "analysis": {
                            "beats": [{
                                "beat_id": "b1",
                                "beat_type": "hook",
                                "source_event": "Lin speaks",
                                "source_start_line": 2,
                                "source_end_line": 2
                            }]
                        }
                    }
                },
                "scene_spaces": []
            }),
        }
    }

    #[test]
    fn valid_story_has_no_blocking_findings() {
        let result = run_story_gate(&valid_request());
        assert!(!result.blocking, "{:?}", result.findings);
    }

    #[test]
    fn leftover_placeholder_blocks() {
        let mut request = valid_request();
        request.pipeline["story_map"]["logline"] = json!("{{logline}}");
        let result = run_story_gate(&request);
        assert!(result.blocking);
        assert!(result
            .findings
            .iter()
            .any(|finding| finding.rule == "structural.placeholder"));
    }

    #[test]
    fn reuse_must_hit_catalog() {
        let mut request = valid_request();
        request.pipeline["entity_registry"]["characters"][0]["decision"] = json!("reuse");
        request.pipeline["entity_registry"]["characters"][0]["existing_character_id"] =
            json!("chr_missing");
        let result = run_story_gate(&request);
        assert!(result
            .findings
            .iter()
            .any(|finding| finding.rule == "referential.reuse_exists"));
    }
}
