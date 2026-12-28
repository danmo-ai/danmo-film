use std::collections::{BTreeMap, BTreeSet, HashSet};

use serde::{Deserialize, Serialize};
use serde_json::{json, Value};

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
    #[serde(default)]
    pub character_look_ids: Vec<String>,
    #[serde(default)]
    pub location_look_ids: Vec<String>,
    #[serde(default)]
    pub entity_scopes: BTreeMap<String, String>,
    #[serde(default)]
    pub entity_names: BTreeMap<String, String>,
    #[serde(default)]
    pub entity_aliases: BTreeMap<String, Vec<String>>,
    #[serde(default)]
    pub look_owners: BTreeMap<String, String>,
}

impl StoryCatalog {
    pub fn from_value(catalog: &Value) -> Self {
        let mut out = Self::default();
        for (collection, id_keys, ids, owner_key) in [
            (
                "characters",
                &["character_id", "id"][..],
                &mut out.character_ids,
                "character_id",
            ),
            (
                "locations",
                &["location_id", "id"][..],
                &mut out.location_ids,
                "location_id",
            ),
            (
                "props",
                &["prop_id", "element_id", "id"][..],
                &mut out.prop_ids,
                "prop_id",
            ),
        ] {
            let Some(rows) = catalog.get(collection).and_then(Value::as_array) else {
                continue;
            };
            for row in rows {
                let Some(id) = id_keys
                    .iter()
                    .find_map(|key| row.get(*key).and_then(Value::as_str))
                else {
                    continue;
                };
                if id.is_empty() {
                    continue;
                }
                ids.push(id.to_string());
                out.entity_scopes.insert(
                    format!("{collection}:{id}"),
                    row.get("scope")
                        .and_then(Value::as_str)
                        .unwrap_or("episode")
                        .to_string(),
                );
                out.entity_names.insert(
                    format!("{collection}:{id}"),
                    row.get("name")
                        .and_then(Value::as_str)
                        .unwrap_or("")
                        .to_string(),
                );
                out.entity_aliases.insert(
                    format!("{collection}:{id}"),
                    row.get("aliases")
                        .and_then(Value::as_array)
                        .map(|rows| {
                            rows.iter()
                                .filter_map(Value::as_str)
                                .map(str::to_string)
                                .collect()
                        })
                        .unwrap_or_default(),
                );
                let look_ids = if collection == "characters" {
                    &mut out.character_look_ids
                } else {
                    &mut out.location_look_ids
                };
                if collection != "props" {
                    if let Some(looks) = row.get("looks").and_then(Value::as_array) {
                        for look in looks {
                            if let Some(look_id) = look
                                .get("look_id")
                                .or_else(|| look.get("id"))
                                .and_then(Value::as_str)
                            {
                                if look_id.is_empty() {
                                    continue;
                                }
                                look_ids.push(look_id.to_string());
                                out.look_owners.insert(
                                    look_id.to_string(),
                                    row.get(owner_key)
                                        .or_else(|| row.get("id"))
                                        .and_then(Value::as_str)
                                        .unwrap_or(id)
                                        .to_string(),
                                );
                                out.entity_scopes.insert(
                                    format!("looks:{look_id}"),
                                    look.get("scope")
                                        .and_then(Value::as_str)
                                        .unwrap_or("series")
                                        .to_string(),
                                );
                            }
                        }
                    }
                }
            }
        }
        out
    }

    pub fn scope(&self, collection: &str, id: &str) -> Option<&str> {
        self.entity_scopes
            .get(&format!("{collection}:{id}"))
            .map(String::as_str)
    }

    pub fn name_match_except(
        &self,
        collection: &str,
        name: &str,
        aliases: &[String],
        exclude: &str,
    ) -> Option<String> {
        let mut names: Vec<&str> = aliases.iter().map(String::as_str).collect();
        names.push(name);
        let mut matches = self
            .entity_names
            .iter()
            .filter(|(key, candidate)| {
                key.starts_with(&format!("{collection}:"))
                    && names.iter().any(|name| same_name(name, candidate))
                    || key.starts_with(&format!("{collection}:"))
                        && self.entity_aliases.get(*key).is_some_and(|existing| {
                            existing
                                .iter()
                                .any(|existing| names.iter().any(|name| same_name(name, existing)))
                        })
            })
            .filter_map(|(key, _)| key.split_once(':').map(|(_, id)| id.to_string()))
            .filter(|id| id != exclude)
            .collect::<Vec<_>>();
        matches.sort();
        matches.dedup();
        if matches.len() > 1 {
            let series = matches
                .iter()
                .filter(|id| self.scope(collection, id) == Some("series"))
                .cloned()
                .collect::<Vec<_>>();
            if series.len() == 1 {
                return Some(series[0].clone());
            }
        }
        (matches.len() == 1).then(|| matches.remove(0))
    }
}

fn same_name(left: &str, right: &str) -> bool {
    !left.trim().is_empty() && left.trim() == right.trim()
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
    check_new_names(&registry, &request.source_text, &mut findings);
    check_story_map(request, &registry, &mut findings);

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
        check_scene_craft(scene, artifact, &registry, &mut findings);
        check_scene_space(scene, artifact, &spaces, &mut findings);
    }

    let timed_episode = request
        .pipeline
        .get("target_duration_sec")
        .and_then(Value::as_f64)
        .is_some_and(|target| target > 0.0);
    if timed_episode {
        if let Some(first_scene) = scene_index.first() {
            let scene_id = first_scene
                .get("scene_id")
                .and_then(Value::as_str)
                .unwrap_or_default();
            let first_beat = artifacts
                .and_then(|map| map.get(scene_id))
                .and_then(|artifact| artifact.pointer("/analysis/beats/0"));
            if let Some(first_beat) = first_beat {
                if first_beat.get("beat_type").and_then(Value::as_str) != Some("hook") {
                    push(
                        &mut findings,
                        "budget.episode_opening_hook",
                        &format!("artifacts/scenes/{scene_id}/beats"),
                        &format!("scene_artifacts.{scene_id}.analysis.beats[0].beat_type"),
                        "blocker",
                        "the opening story beat must be a hook for the short-drama pacing contract",
                        "set the first story beat_type to hook; direction pacing reads beat_type, not shot_function",
                        "needs_llm",
                        "authored",
                        "repair the opening beat without changing source occurrences or scene boundaries",
                        &[],
                        &[],
                    );
                }
            }
        }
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
    let mut covered = vec![0usize; source_lines.len()];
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
                covered[idx] += 1;
            }
        }
    }
    for (idx, line) in source_lines.iter().enumerate() {
        if line.trim().is_empty() {
            continue;
        }
        if covered[idx] == 0 {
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
        } else if covered[idx] > 1 {
            push(
                findings,
                "coverage.source_line_overlap",
                "pipeline.json",
                &format!("scene_index.source_line.{}", idx + 1),
                "blocker",
                &format!("source line {} is covered by more than one scene", idx + 1),
                "every non-empty script line belongs to exactly one scene",
                "needs_human",
                "locked",
                "restore non-overlapping scene ranges",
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
            if !existing.is_empty() && id != existing {
                push(
                    findings,
                    "referential.reuse_canonical_id",
                    &format!("entities/characters/{id}.json"),
                    "character_id",
                    "blocker",
                    "reuse must use the canonical catalog character id as its path id",
                    "character_id equals existing_character_id",
                    "deterministic_local",
                    "authored",
                    "rename the reference to the catalog id",
                    &[existing.to_string()],
                    &[],
                );
            }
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
            } else if let Some(expected) = request.catalog.scope("characters", existing) {
                let actual = character.get("scope").and_then(Value::as_str).unwrap_or("");
                if actual != expected {
                    push(
                        findings,
                        "ownership.reuse_scope",
                        &format!("entities/characters/{id}.json"),
                        "scope",
                        "blocker",
                        "reused character scope differs from the catalog",
                        "reuse inherits the authoritative catalog scope",
                        "deterministic_local",
                        "authored",
                        "copy scope from the catalog entry",
                        &[expected.to_string()],
                        &["character_id"],
                    );
                }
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
            let name = character.get("name").and_then(Value::as_str).unwrap_or("");
            let aliases = character
                .get("aliases")
                .and_then(Value::as_array)
                .map(|rows| {
                    rows.iter()
                        .filter_map(Value::as_str)
                        .map(str::to_string)
                        .collect::<Vec<_>>()
                })
                .unwrap_or_default();
            if let Some(existing) =
                request
                    .catalog
                    .name_match_except("characters", name, &aliases, id)
            {
                push(
                    findings,
                    "referential.reuse_required",
                    &format!("entities/characters/{id}.json"),
                    "decision",
                    "blocker",
                    "a new character duplicates a unique catalog name or alias",
                    "reuse the unique catalog character instead of creating a duplicate",
                    "deterministic_local",
                    "authored",
                    "use the catalog character_id",
                    &[existing],
                    &["owner_episode_id"],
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
        // Flag unsupported specific family ties without guessing a family tree.
        if !catalog.contains(id) && !request.source_text.is_empty() {
            for relation in [
                "外甥女",
                "外甥",
                "侄女",
                "侄子",
                "舅舅",
                "姑父",
                "姨父",
                "继父",
                "继母",
            ] {
                if identity.contains(relation) && !request.source_text.contains(relation) {
                    push(
                        findings,
                        "story.unverified_relationship",
                        &format!("entities/characters/{id}.json"),
                        "identity_baseline",
                        "minor",
                        &format!("剧本未明确称谓「{relation}」，请核实人物关系"),
                        "人物关系应有剧本或既有角色档案支持",
                        "needs_llm",
                        "authored",
                        "保留明确身份，未证实关系放入 open_questions",
                        &[],
                        &[],
                    );
                    break;
                }
            }
        }
        if identity.contains('“') || identity.contains('"') || identity.contains("说道") {
            push(
                findings,
                "structural.identity_leak",
                &format!("entities/characters/{id}.json"),
                "identity_baseline",
                "minor",
                "identity_baseline contains narrative or dialogue",
                "identity_baseline is appearance and identity, not plot action",
                "needs_llm",
                "authored",
                "rewrite identity_baseline without story events or quoted dialogue",
                &[],
                &[],
            );
        }
        check_looks(
            character,
            "character_id",
            id,
            "characters",
            request,
            findings,
        );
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
            if !existing.is_empty() && id != existing {
                push(
                    findings,
                    "referential.reuse_canonical_id",
                    &format!("entities/locations/{id}.json"),
                    "location_id",
                    "blocker",
                    "reuse must use the canonical catalog location id",
                    "location_id equals existing_location_id",
                    "deterministic_local",
                    "authored",
                    "rename the reference to the catalog id",
                    &[existing.to_string()],
                    &[],
                );
            }
            if existing.is_empty() || !catalog.contains(existing) {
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
            } else if let Some(expected) = request.catalog.scope("locations", existing) {
                let actual = location.get("scope").and_then(Value::as_str).unwrap_or("");
                if actual != expected {
                    push(
                        findings,
                        "ownership.reuse_scope",
                        &format!("entities/locations/{id}.json"),
                        "scope",
                        "blocker",
                        "reused location scope differs from the catalog",
                        "reuse inherits the authoritative catalog scope",
                        "deterministic_local",
                        "authored",
                        "copy scope from the catalog entry",
                        &[expected.to_string()],
                        &["location_id"],
                    );
                }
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
        } else {
            let name = location.get("name").and_then(Value::as_str).unwrap_or("");
            if let Some(existing) = request
                .catalog
                .name_match_except("locations", name, &[], id)
            {
                push(
                    findings,
                    "referential.reuse_required",
                    &format!("entities/locations/{id}.json"),
                    "decision",
                    "blocker",
                    "a new location duplicates a unique catalog name",
                    "reuse the unique catalog location",
                    "deterministic_local",
                    "authored",
                    "use the catalog location_id",
                    &[existing],
                    &[],
                );
            }
        }
        check_looks(&location, "location_id", id, "locations", request, findings);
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
                .get("existing_prop_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            if !existing.is_empty() && id != existing {
                push(
                    findings,
                    "referential.reuse_canonical_id",
                    &format!("entities/props/{id}.json"),
                    "prop_id",
                    "blocker",
                    "reuse must use the canonical catalog prop id",
                    "prop_id equals existing_prop_id",
                    "deterministic_local",
                    "authored",
                    "rename the reference to the catalog id",
                    &[existing.to_string()],
                    &[],
                );
            }
            if existing.is_empty() || !catalog.contains(existing) {
                push(
                    findings,
                    "referential.reuse_exists",
                    &format!("entities/props/{id}.json"),
                    "existing_prop_id",
                    "blocker",
                    "reuse points at a prop that is not in the catalog",
                    "existing_prop_id must hit the catalog",
                    "deterministic_local",
                    "authored",
                    "replace with a catalog id, or change decision to create",
                    &request.catalog.prop_ids,
                    &["prop_id"],
                );
            } else if let Some(expected) = request.catalog.scope("props", existing) {
                let actual = prop.get("scope").and_then(Value::as_str).unwrap_or("");
                if actual != expected {
                    push(
                        findings,
                        "ownership.reuse_scope",
                        &format!("entities/props/{id}.json"),
                        "scope",
                        "blocker",
                        "reused prop scope differs from the catalog",
                        "reuse inherits the authoritative catalog scope",
                        "deterministic_local",
                        "authored",
                        "copy scope from the catalog entry",
                        &[expected.to_string()],
                        &["prop_id"],
                    );
                }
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
                &["prop_id"],
            );
        } else {
            let name = prop.get("name").and_then(Value::as_str).unwrap_or("");
            if let Some(existing) = request.catalog.name_match_except("props", name, &[], id) {
                push(
                    findings,
                    "referential.reuse_required",
                    &format!("entities/props/{id}.json"),
                    "decision",
                    "blocker",
                    "a new prop duplicates a unique catalog name",
                    "reuse the unique catalog prop",
                    "deterministic_local",
                    "authored",
                    "use the catalog prop_id",
                    &[existing],
                    &[],
                );
            }
        }
    }
}

/// A new character or prop the script never names may be invented canon.
fn check_new_names(registry: &Value, source: &str, findings: &mut Vec<GateFinding>) {
    let source = source.to_lowercase();
    for (collection, key) in [("characters", "character_id"), ("props", "prop_id")] {
        let rows = registry.get(collection).and_then(Value::as_array);
        for row in rows.into_iter().flatten() {
            if row.get("decision").and_then(Value::as_str) == Some("reuse") {
                continue;
            }
            let aliases = row.get("aliases").and_then(Value::as_array);
            let names: Vec<&str> = row
                .get("name")
                .into_iter()
                .chain(aliases.into_iter().flatten())
                .filter_map(Value::as_str)
                .filter(|name| !name.trim().is_empty())
                .collect();
            if names.is_empty()
                || names
                    .iter()
                    .any(|name| source.contains(&name.to_lowercase()))
            {
                continue;
            }
            let id = row.get(key).and_then(Value::as_str).unwrap_or("");
            push(
                findings,
                "referential.name_in_script",
                &format!("entities/{collection}/{id}.json"),
                "name",
                "minor",
                &format!("{} does not appear in the script", names[0]),
                "name or an alias is wording the script uses",
                "needs_llm",
                "authored",
                "use the script's wording or add it as an alias",
                &[],
                &[],
            );
        }
    }
}

fn registry_ids(registry: &Value, collection: &str, keys: &[&str]) -> Vec<String> {
    registry
        .get(collection)
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter_map(|row| {
                    keys.iter()
                        .find_map(|key| row.get(*key).and_then(Value::as_str))
                        .map(str::to_string)
                })
                .collect()
        })
        .unwrap_or_default()
}

fn check_story_map(request: &StoryGateRequest, registry: &Value, findings: &mut Vec<GateFinding>) {
    let Some(story) = request.pipeline.get("story_map") else {
        return;
    };
    for (field, collection, id_keys) in [
        ("character_ids", "characters", &["character_id", "id"][..]),
        ("location_ids", "locations", &["location_id", "id"][..]),
    ] {
        let registered = registry
            .get(collection)
            .and_then(Value::as_array)
            .map(|rows| {
                rows.iter()
                    .filter_map(|row| {
                        id_keys
                            .iter()
                            .find_map(|key| row.get(*key).and_then(Value::as_str))
                    })
                    .collect::<HashSet<_>>()
            })
            .unwrap_or_default();
        let Some(ids) = story.get(field).and_then(Value::as_array) else {
            push(
                findings,
                "structural.story_registry_index",
                "artifacts/story.json",
                field,
                "blocker",
                &format!("story {field} is missing"),
                "story indexes registry ids only",
                "needs_llm",
                "authored",
                "write the registry id list",
                &[],
                &[],
            );
            continue;
        };
        for (index, id) in ids.iter().enumerate() {
            let id = id.as_str().unwrap_or("");
            if !registered.contains(id) {
                push(
                    findings,
                    "referential.story_registry_index",
                    "artifacts/story.json",
                    &format!("{field}[{index}]"),
                    "blocker",
                    &format!("story id {id} is not in the registry"),
                    "story ids hit the current entity registry",
                    "needs_llm",
                    "authored",
                    "repair the id or registry entry",
                    &[],
                    &[],
                );
            }
        }
    }
    if let Some(profile) = story.get("director_profile_id").and_then(Value::as_str) {
        if ![
            "default",
            "hook_fast",
            "emotional_close",
            "action_clean",
            "noir_tension",
            "slice_of_life",
        ]
        .contains(&profile)
        {
            push(
                findings,
                "structural.director_profile",
                "artifacts/story.json",
                "director_profile_id",
                "blocker",
                "unknown director profile",
                "use a supported functional director profile",
                "deterministic_local",
                "authored",
                "choose a supported profile",
                &[
                    "default".into(),
                    "hook_fast".into(),
                    "emotional_close".into(),
                    "action_clean".into(),
                    "noir_tension".into(),
                    "slice_of_life".into(),
                ],
                &[],
            );
        }
    }
}

fn check_looks(
    entity: &Value,
    owner_key: &str,
    owner_id: &str,
    collection: &str,
    request: &StoryGateRequest,
    findings: &mut Vec<GateFinding>,
) {
    let Some(looks) = entity.get("looks").and_then(Value::as_array) else {
        return;
    };
    let catalog_ids = if collection == "characters" {
        &request.catalog.character_look_ids
    } else {
        &request.catalog.location_look_ids
    };
    for look in looks {
        let look_id = look
            .get("look_id")
            .or_else(|| look.get("id"))
            .and_then(Value::as_str)
            .unwrap_or("");
        let path = format!("entities/{collection}/{owner_id}.json.looks[{look_id}]");
        if look
            .get(owner_key)
            .and_then(Value::as_str)
            .is_some_and(|owner| owner != owner_id)
        {
            push(
                findings,
                "referential.look_owner",
                &path,
                owner_key,
                "blocker",
                "look belongs to a different entity",
                "look owner matches its parent entity",
                "deterministic_local",
                "authored",
                "repair the look owner",
                &[],
                &[],
            );
        }
        if look
            .get("decision")
            .and_then(Value::as_str)
            .unwrap_or("create")
            == "reuse"
        {
            let existing = look
                .get("existing_look_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            if !existing.is_empty() && look_id != existing {
                push(
                    findings,
                    "referential.reuse_look_canonical_id",
                    &path,
                    "look_id",
                    "blocker",
                    "reuse must use the canonical catalog look id",
                    "look_id equals existing_look_id",
                    "deterministic_local",
                    "authored",
                    "rename the look reference to the catalog id",
                    &[existing.to_string()],
                    &[],
                );
            }
            if existing.is_empty() || !catalog_ids.iter().any(|id| id == existing) {
                push(
                    findings,
                    "referential.reuse_look_exists",
                    &path,
                    "existing_look_id",
                    "blocker",
                    "reused look is not in the authoritative catalog",
                    "existing_look_id hits a catalog look",
                    "deterministic_local",
                    "authored",
                    "select a catalog look or create an episode look",
                    catalog_ids,
                    &[],
                );
            } else {
                if request
                    .catalog
                    .look_owners
                    .get(existing)
                    .is_some_and(|owner| owner != owner_id)
                {
                    push(
                        findings,
                        "referential.reuse_look_owner",
                        &path,
                        "existing_look_id",
                        "blocker",
                        "reused look belongs to another entity",
                        "look reuse stays under the same character or location",
                        "needs_llm",
                        "authored",
                        "select a look owned by this entity",
                        &[],
                        &[],
                    );
                }
                if let Some(expected) = request.catalog.scope("looks", existing) {
                    if look.get("scope").and_then(Value::as_str).unwrap_or("") != expected {
                        push(
                            findings,
                            "ownership.reuse_look_scope",
                            &path,
                            "scope",
                            "blocker",
                            "reused look scope differs from the catalog",
                            "look reuse inherits catalog scope",
                            "deterministic_local",
                            "authored",
                            "copy scope from the catalog",
                            &[expected.to_string()],
                            &[],
                        );
                    }
                }
            }
        } else if look.get("scope").and_then(Value::as_str).unwrap_or("") != "episode" {
            push(
                findings,
                "ownership.new_look_scope",
                &path,
                "scope",
                "blocker",
                "new looks must stay episode-scoped",
                "scope=episode for a new look",
                "deterministic_local",
                "authored",
                "set scope=episode",
                &["episode".into()],
                &[],
            );
        }
    }
}
/// The scene's light, and who is in it wearing and holding what.
fn check_scene_state(
    scene_id: &str,
    breakdown: &Value,
    registry: &Value,
    findings: &mut Vec<GateFinding>,
) {
    let file = "artifacts/scenes/{{scene_id}}/breakdown.json";
    let text = |value: &Value, key: &str| {
        value
            .get(key)
            .and_then(Value::as_str)
            .unwrap_or("")
            .trim()
            .to_string()
    };
    let mut report = |rule: &str, field: &str, problem: String, expected: &str| {
        push(
            findings,
            rule,
            file,
            &format!("scene_artifacts.{scene_id}.breakdown.{field}"),
            "blocker",
            &problem,
            expected,
            "needs_llm",
            "authored",
            expected,
            &[],
            &[],
        );
    };
    if text(breakdown, "light").is_empty() {
        report(
            "structural.scene_light",
            "light",
            format!("scene {scene_id} has no light"),
            "the scene's main light direction, colour and contrast",
        );
    }
    let characters = registry
        .get("characters")
        .and_then(Value::as_array)
        .map(Vec::as_slice)
        .unwrap_or_default();
    let props = registry_ids(registry, "props", &["prop_id", "id"]);
    let rows = breakdown
        .get("cast_state")
        .and_then(Value::as_array)
        .map(Vec::as_slice)
        .unwrap_or_default();
    for (index, row) in rows.iter().enumerate() {
        let id = text(row, "character_id");
        let look = text(row, "look_id");
        let owned = characters
            .iter()
            .find(|character| text(character, "character_id") == id)
            .and_then(|character| character.get("looks")?.as_array());
        if !look.is_empty()
            && owned.is_some_and(|looks| {
                !looks
                    .iter()
                    .any(|item| text(item, "look_id") == look || text(item, "id") == look)
            })
        {
            report(
                "referential.scene_look",
                &format!("cast_state[{index}].look_id"),
                format!("{look} is not a look of {id}"),
                "a look_id owned by character_id",
            );
        }
        let held = row.get("hand_props").and_then(Value::as_array);
        for prop in held.into_iter().flatten().filter_map(Value::as_str) {
            let prop = prop.split(':').next().unwrap_or(prop);
            if !props.iter().any(|known| known == prop) {
                report(
                    "referential.scene_prop",
                    &format!("cast_state[{index}].hand_props"),
                    format!("{prop} is not a registered prop"),
                    "hand_props lists registry prp_id values; create the prop or drop it",
                );
            }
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
    let Some(breakdown) = artifact.get("breakdown") else {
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

    let registry = request
        .pipeline
        .get("entity_registry")
        .cloned()
        .unwrap_or(json!({}));
    let character_ids = registry_ids(&registry, "characters", &["character_id", "id"]);
    let location_ids = registry_ids(&registry, "locations", &["location_id", "id"]);
    let location_id = breakdown
        .get("location_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    if location_id.is_empty() || !location_ids.iter().any(|id| id == location_id) {
        push(
            findings,
            "referential.location",
            "artifacts/scenes/{{scene_id}}/breakdown.json",
            &format!("scene_artifacts.{scene_id}.breakdown.location_id"),
            "blocker",
            "location_id is missing or not registered",
            "location_id hits the episode-visible registry",
            "needs_llm",
            "authored",
            "bind an existing or newly created location",
            &request.catalog.location_ids,
            &[],
        );
    }
    if let Some(look_id) = breakdown
        .get("location_look_id")
        .and_then(Value::as_str)
        .filter(|id| !id.is_empty())
    {
        let valid = registry
            .get("locations")
            .and_then(Value::as_array)
            .is_some_and(|rows| {
                rows.iter()
                    .filter(|row| {
                        row.get("location_id").and_then(Value::as_str) == Some(location_id)
                    })
                    .any(|row| {
                        row.get("looks")
                            .and_then(Value::as_array)
                            .is_some_and(|looks| {
                                looks.iter().any(|look| {
                                    look.get("look_id")
                                        .or_else(|| look.get("id"))
                                        .and_then(Value::as_str)
                                        == Some(look_id)
                                })
                            })
                    })
            });
        if !valid {
            push(
                findings,
                "referential.location_look",
                "artifacts/scenes/{{scene_id}}/breakdown.json",
                &format!("scene_artifacts.{scene_id}.breakdown.location_look_id"),
                "blocker",
                "location look is not owned by the scene location",
                "location_look_id hits a look under location_id",
                "needs_llm",
                "authored",
                "select a look owned by this location",
                &[],
                &[],
            );
        }
    }
    if let Some(cast) = breakdown.get("cast_present").and_then(Value::as_array) {
        for (index, row) in cast.iter().enumerate() {
            let id = row
                .as_str()
                .or_else(|| row.get("character_id").and_then(Value::as_str))
                .unwrap_or("");
            if !character_ids.iter().any(|known| known == id) {
                push(
                    findings,
                    "referential.scene_cast",
                    "artifacts/scenes/{{scene_id}}/breakdown.json",
                    &format!("scene_artifacts.{scene_id}.breakdown.cast_present[{index}]"),
                    "blocker",
                    "scene cast member is not registered",
                    "cast_present contains registry character ids",
                    "needs_llm",
                    "authored",
                    "bind a registry character",
                    &character_ids,
                    &[],
                );
            }
        }
    }

    check_scene_state(scene_id, breakdown, &registry, findings);

    let start = scene
        .get("source_start_line")
        .and_then(Value::as_i64)
        .unwrap_or(1)
        .max(1) as usize;
    let end = scene
        .get("source_end_line")
        .and_then(Value::as_i64)
        .unwrap_or(start as i64)
        .max(0) as usize;
    let mut covered = vec![false; source_lines.len()];
    let mut occurrence_ids = BTreeSet::new();
    for (field, dialogue) in [
        ("dialogue_occurrences", true),
        ("action_occurrences", false),
    ] {
        let rows = breakdown
            .get(field)
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        for (index, occurrence) in rows.iter().enumerate() {
            let path = format!("scene_artifacts.{scene_id}.breakdown.{field}[{index}]");
            let occurrence_id = occurrence
                .get("occurrence_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            if occurrence_id.is_empty() || !occurrence_ids.insert(occurrence_id.to_string()) {
                push(
                    findings,
                    "structural.occurrence_id",
                    "artifacts/scenes/{{scene_id}}/breakdown.json",
                    &format!("{path}.occurrence_id"),
                    "blocker",
                    "occurrence id is empty or duplicated",
                    "occurrence ids are unique within the episode",
                    "needs_llm",
                    "authored",
                    "assign a unique occurrence id",
                    &[],
                    &[],
                );
            }
            let occurrence_start = occurrence
                .get("source_start_line")
                .and_then(Value::as_i64)
                .unwrap_or(0);
            let occurrence_end = occurrence
                .get("source_end_line")
                .and_then(Value::as_i64)
                .unwrap_or(0);
            if occurrence_start < start as i64
                || occurrence_end < occurrence_start
                || occurrence_end > end as i64
            {
                push(
                    findings,
                    "referential.occurrence_lines",
                    "artifacts/scenes/{{scene_id}}/breakdown.json",
                    &path,
                    "blocker",
                    "occurrence lines fall outside the locked scene",
                    "occurrence lines stay inside the scene",
                    "needs_llm",
                    "authored",
                    "repair occurrence source lines",
                    &[],
                    &[],
                );
                continue;
            }
            for line in occurrence_start..=occurrence_end {
                if let Some(slot) = covered.get_mut(line as usize - 1) {
                    *slot = true;
                }
            }
            let text = occurrence.get("text").and_then(Value::as_str).unwrap_or("");
            let exact_source = source_slice(
                source_lines,
                occurrence_start as usize,
                occurrence_end as usize,
            );
            if text.trim().is_empty() || !exact_source.contains(text) {
                push(
                    findings,
                    "referential.occurrence_verbatim",
                    "artifacts/scenes/{{scene_id}}/breakdown.json",
                    &format!("{path}.text"),
                    "blocker",
                    "occurrence text is not verbatim in its own source lines",
                    "occurrence text is copied from the referenced source span",
                    "needs_llm",
                    "authored",
                    "copy the source text and repair the line range",
                    &[],
                    &[],
                );
            }
            let owner_key = if dialogue {
                "speaker_id"
            } else {
                "character_id"
            };
            let owner = occurrence
                .get(owner_key)
                .and_then(Value::as_str)
                .unwrap_or("");
            if (dialogue && owner.is_empty())
                || (!owner.is_empty() && !character_ids.iter().any(|id| id == owner))
            {
                push(
                    findings,
                    "referential.occurrence_character",
                    "artifacts/scenes/{{scene_id}}/breakdown.json",
                    &format!("{path}.{owner_key}"),
                    "blocker",
                    &match occurrence.get("speaker_name").and_then(Value::as_str) {
                        Some(name) if owner.is_empty() => format!(
                            "no character is named {name}; add it to that character's name or aliases"
                        ),
                        _ => "occurrence character is missing or unregistered".to_string(),
                    },
                    "character references hit the registry",
                    "needs_llm",
                    "authored",
                    "bind a registry character",
                    &character_ids,
                    &[],
                );
            }
            if dialogue
                && occurrence
                    .get("visibility")
                    .and_then(Value::as_str)
                    .is_some_and(|value| value != "on_camera" && value != "off_camera")
            {
                push(
                    findings,
                    "structural.dialogue_visibility",
                    "artifacts/scenes/{{scene_id}}/breakdown.json",
                    &format!("{path}.visibility"),
                    "blocker",
                    "dialogue visibility is invalid",
                    "visibility is on_camera or off_camera",
                    "deterministic_local",
                    "authored",
                    "choose on_camera or off_camera",
                    &["on_camera".into(), "off_camera".into()],
                    &[],
                );
            }
        }
    }
    let heading = scene.get("heading").and_then(Value::as_str).unwrap_or("");
    let missing = (start..=end)
        .filter(|line| {
            source_lines.get(*line - 1).is_some_and(|text| {
                let trimmed = text.trim();
                let skip = trimmed.is_empty()
                    || covered[*line - 1]
                    || crate::story_context::is_scene_heading(trimmed)
                    || crate::script_scan::is_document_header(trimmed)
                    || (*line == start && trimmed == heading.trim());
                !skip
            })
        })
        .collect::<Vec<_>>();
    if !missing.is_empty() {
        push(
            findings,
            "coverage.scene_occurrences",
            "artifacts/scenes/{{scene_id}}/breakdown.json",
            &format!("scene_artifacts.{scene_id}.breakdown.occurrences"),
            "blocker",
            &format!("scene source lines are not covered by occurrences: {missing:?}"),
            "every non-heading, non-empty source line is covered by dialogue/action occurrences",
            "needs_llm",
            "authored",
            "add the missing verbatim occurrences",
            &[],
            &[],
        );
    }
}
/// Performance grounding. Reference errors block; missing craft on dramatic
/// beats is minor so the story stays approvable when the script is thin.
fn check_scene_craft(
    scene: &Value,
    artifact: &Value,
    registry: &Value,
    findings: &mut Vec<GateFinding>,
) {
    let scene_id = scene.get("scene_id").and_then(Value::as_str).unwrap_or("");
    let analysis_file = "artifacts/scenes/{{scene_id}}/analysis.json";
    let beat_file = "artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json";
    let pov = artifact
        .pointer("/analysis/pov_character_id")
        .and_then(Value::as_str)
        .map(authored_text)
        .unwrap_or("");
    if !pov.is_empty() {
        let known = registry
            .get("characters")
            .and_then(Value::as_array)
            .is_some_and(|rows| {
                rows.iter().any(|row| {
                    row.get("character_id")
                        .or_else(|| row.get("id"))
                        .and_then(Value::as_str)
                        == Some(pov)
                })
            });
        let present = artifact
            .pointer("/breakdown/cast_present")
            .and_then(Value::as_array)
            .is_some_and(|rows| rows.iter().any(|row| row.as_str() == Some(pov)));
        if !known {
            push(
                findings,
                "referential.scene_pov",
                analysis_file,
                &format!("scene_artifacts.{scene_id}.analysis.pov_character_id"),
                "blocker",
                &format!("POV character {pov} is not in the registry"),
                "pov_character_id is a registry character present in the scene",
                "needs_llm",
                "authored",
                "pick the character whose experience the scene follows",
                &[],
                &[],
            );
        } else if !present {
            push(
                findings,
                "craft.scene_pov_presence",
                analysis_file,
                &format!("scene_artifacts.{scene_id}.analysis.pov_character_id"),
                "minor",
                &format!("POV character {pov} is not in the scene's cast_state"),
                "the POV character is present in the scene",
                "needs_llm",
                "authored",
                "pick a present character or add them to the scene's cast_state when the script supports it",
                &[],
                &[],
            );
        }
    }
    for beat in artifact
        .pointer("/analysis/beats")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default()
    {
        let beat_id = beat.get("beat_id").and_then(Value::as_str).unwrap_or("");
        let path = format!("scene_artifacts.{scene_id}.analysis.beats.{beat_id}");
        let shift = beat
            .get("value_shift")
            .and_then(Value::as_str)
            .map(authored_text)
            .unwrap_or("");
        if !shift.is_empty() {
            let valid = shift.split_once("->").is_some_and(|(from, to)| {
                !from.trim().is_empty() && !to.trim().is_empty() && from.trim() != to.trim()
            });
            if !valid {
                push(
                    findings,
                    "craft.value_shift_format",
                    beat_file,
                    &format!("{path}.value_shift"),
                    "minor",
                    "value_shift must read from->to with two different states",
                    "value_shift like hope->despair",
                    "needs_llm",
                    "authored",
                    "rewrite the shift as from->to",
                    &[],
                    &[],
                );
            }
        }
        let dramatic = matches!(
            beat.get("beat_type").and_then(Value::as_str).unwrap_or(""),
            "hook" | "turn" | "reveal"
        );
        if dramatic && shift.is_empty() {
            push(
                findings,
                "craft.dramatic_beat_shift",
                beat_file,
                &format!("{path}.value_shift"),
                "minor",
                "a hook/turn/reveal beat has no value_shift",
                "dramatic beats state the emotional or power change they cause",
                "needs_llm",
                "authored",
                "state the from->to change the script shows",
                &[],
                &[],
            );
        }
    }
}

/// Residual placeholders are reported by `scan_placeholders`.
fn authored_text(text: &str) -> &str {
    let text = text.trim();
    if text.contains("{{") {
        ""
    } else {
        text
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
            "authored beats with beat_type, occurrences and source lines",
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
    let occurrence_ids = ["dialogue_occurrences", "action_occurrences"]
        .into_iter()
        .flat_map(|field| {
            artifact
                .pointer(&format!("/breakdown/{field}"))
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default()
        })
        .filter_map(|row| {
            row.get("occurrence_id")
                .and_then(Value::as_str)
                .map(str::to_string)
        })
        .collect::<BTreeSet<_>>();
    let mut assigned = BTreeMap::<String, usize>::new();
    let mut beat_ids = BTreeSet::new();
    for beat in beats {
        let beat_id = beat.get("beat_id").and_then(Value::as_str).unwrap_or("");
        let path = format!("scene_artifacts.{scene_id}.analysis.beats.{beat_id}");
        if beat_id.is_empty() || !beat_ids.insert(beat_id.to_string()) {
            push(
                findings,
                "ownership.beat_id",
                "artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json",
                &format!("{path}.beat_id"),
                "blocker",
                "beat id is empty or duplicated",
                "beat ids are unique and path-owned",
                "needs_human",
                "locked",
                "keep a unique injected beat_id",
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
                &format!("{path}.beat_type"),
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
                &path,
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
        let ids = beat
            .get("occurrence_ids")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        if ids.is_empty() {
            push(
                findings,
                "coverage.beat_occurrences",
                "artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json",
                &format!("{path}.occurrence_ids"),
                "blocker",
                "beat has no source occurrences",
                "every beat references at least one source occurrence",
                "needs_llm",
                "authored",
                "bind source occurrence ids",
                &occurrence_ids.iter().cloned().collect::<Vec<_>>(),
                &[],
            );
        }
        for id in ids.iter().filter_map(Value::as_str) {
            if !occurrence_ids.contains(id) {
                push(
                    findings,
                    "referential.beat_occurrence",
                    "artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json",
                    &format!("{path}.occurrence_ids"),
                    "blocker",
                    &format!("beat references unknown occurrence {id}"),
                    "occurrence_ids hit this scene's occurrences",
                    "needs_llm",
                    "authored",
                    "repair the occurrence reference",
                    &[],
                    &[],
                );
            }
            *assigned.entry(id.to_string()).or_default() += 1;
        }
    }
    for id in occurrence_ids {
        match assigned.get(&id).copied().unwrap_or(0) {
            0 => push(
                findings,
                "coverage.occurrence_beat",
                "artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json",
                &format!("scene_artifacts.{scene_id}.analysis.beats"),
                "blocker",
                &format!("occurrence {id} is not assigned to a beat"),
                "every source occurrence belongs to exactly one beat",
                "needs_llm",
                "authored",
                "assign the occurrence to its beat",
                &[],
                &[],
            ),
            1 => {}
            _ => push(
                findings,
                "coverage.occurrence_beat_duplicate",
                "artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json",
                &format!("scene_artifacts.{scene_id}.analysis.beats"),
                "blocker",
                &format!("occurrence {id} is assigned to multiple beats"),
                "every source occurrence belongs to exactly one beat",
                "needs_llm",
                "authored",
                "keep exactly one beat assignment",
                &[],
                &[],
            ),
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
    let location_id = breakdown
        .get("location_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let space_id = breakdown.get("space_id").and_then(Value::as_str);
    let named = space_id.filter(|id| !id.is_empty());
    let space = spaces.iter().find(|space| match named {
        Some(id) => space.get("space_id").and_then(Value::as_str) == Some(id),
        None => space.get("location_id").and_then(Value::as_str) == Some(location_id),
    });
    let Some(space) = space else {
        push(
            findings,
            "structural.scene_space",
            "artifacts/scenes/{{scene_id}}/space.json",
            &format!("scene_spaces.{location_id}"),
            "blocker",
            &match named {
                Some(id) => {
                    format!("scene {scene_id} names space_id {id} but no space.json defines it")
                }
                None => format!("scene {scene_id} has no SceneSpace"),
            },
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
        || !space
            .get("up_axis")
            .and_then(Value::as_str)
            .unwrap_or("")
            .eq_ignore_ascii_case("z")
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
    if !crate::staging::is_staged(artifact) {
        push(
            findings,
            "structural.scene_staging",
            &format!("artifacts/scenes/{scene_id}/staging.json"),
            &format!("scene_artifacts.{scene_id}.staging"),
            "blocker",
            &format!("scene {scene_id} has no staging positions"),
            "staging.json lists where everyone starts and the moves",
            "needs_llm",
            "authored",
            "write staging.json with the positions everyone starts from and the moves",
            &[],
            &[],
        );
        return;
    }
    for problem in crate::staging::problems(artifact, space) {
        push(
            findings,
            "structural.scene_staging",
            &format!("artifacts/scenes/{scene_id}/staging.json"),
            &format!("scene_artifacts.{scene_id}.staging"),
            "blocker",
            &format!("staging of scene {scene_id}: {problem}"),
            "everyone in the scene starts on or walks to a character_mark of the set",
            "needs_llm",
            "authored",
            "correct staging.json, or add the named mark to the set",
            &[],
            &[],
        );
    }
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
        verify: format!("gate_story --rule {rule}"),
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
                ..Default::default()
            },
            pipeline: json!({
                "scene_index": [{
                    "scene_id": "sc1",
                    "heading": "INT. ROOM - NIGHT",
                    "source_start_line": 1,
                    "source_end_line": 2
                }],
                "story_map": { "logline": "A wait.", "director_profile_id": "default", "character_ids": ["chr_lin"], "location_ids": ["loc_room"] },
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
                            "light": "cold window light from the left",
                            "location_id": "loc_room",
                            "space_id": "sp_room",
                            "cast_present": ["chr_lin"],
                            "dialogue_occurrences": [{
                                "occurrence_id": "d1",
                                "speaker_id": "chr_lin",
                                "text": "Stay.",
                                "source_start_line": 2,
                                "source_end_line": 2,
                                "visibility": "on_camera"
                            }]
                        },
                        "analysis": {
                            "beats": [{
                                "beat_id": "b1",
                                "beat_type": "hook",
                                "source_event": "Lin speaks",
                                "occurrence_ids": ["d1"],
                                "source_start_line": 2,
                                "source_end_line": 2
                            }]
                        },
                        "staging": {"positions": [{"character_id": "chr_lin", "anchor_id": "mark_lin"}], "moves": []}
                    }
                },
                "scene_spaces": [{"space_id": "sp_room", "location_id": "loc_room", "units": "m", "up_axis": "z", "anchors": [{"anchor_id":"mark_lin","kind":"character_mark","character_id":"chr_lin","position":{"x":0,"y":0,"z":0}}]}]
            }),
        }
    }

    #[test]
    fn a_quoted_name_in_an_identity_does_not_block() {
        let mut request = valid_request();
        request.pipeline["entity_registry"]["characters"][0]["identity_baseline"] =
            json!("老渡轮“鹭渡三号”的船长");
        let gate = run_story_gate(&request);
        assert!(gate
            .findings
            .iter()
            .any(|row| row.rule == "structural.identity_leak" && !row.blocking));
        assert!(gate.findings.iter().all(|row| !row.blocking));
    }

    #[test]
    fn episode_title_before_first_heading_is_exempt_from_occurrence_coverage() {
        let script = "第1集 雨夜\n内景 房间 夜\n林夏：等一下。";
        let index = crate::story_context::build_scene_index(script, &[]).unwrap();
        assert_eq!(index.len(), 1);
        let lines: Vec<&str> = script.split('\n').collect();
        let (mut dialogue, actions) =
            crate::script_scan::occurrences("S001", &lines, 1, 3).unwrap();
        assert!(actions.is_empty());
        dialogue[0]["speaker_id"] = json!("chr_lin");
        let mut request = valid_request();
        request.source_text = script.into();
        request.pipeline["scene_index"] = json!(index);
        let mut artifact = request.pipeline["scene_artifacts"]["sc1"].clone();
        artifact["breakdown"]["heading"] = json!("内景 房间 夜");
        artifact["breakdown"]["source_start_line"] = json!(1);
        artifact["breakdown"]["source_end_line"] = json!(3);
        artifact["breakdown"]["dialogue_occurrences"] = json!(dialogue);
        artifact["breakdown"]["action_occurrences"] = json!(actions);
        artifact["analysis"]["beats"][0]["occurrence_ids"] = json!(["S001_D01"]);
        artifact["analysis"]["beats"][0]["source_start_line"] = json!(3);
        artifact["analysis"]["beats"][0]["source_end_line"] = json!(3);
        request.pipeline["scene_artifacts"] = json!({"S001": artifact});
        let gate = run_story_gate(&request);
        assert!(
            gate.findings
                .iter()
                .all(|row| row.rule != "coverage.scene_occurrences"),
            "{:?}",
            gate.findings
        );
    }

    #[test]
    fn valid_story_has_no_blocking_findings() {
        let result = run_story_gate(&valid_request());
        assert!(!result.blocking, "{:?}", result.findings);
    }

    #[test]
    fn a_scene_needs_light_and_a_sound_cast_state() {
        let mut request = valid_request();
        request.pipeline["scene_artifacts"]["sc1"]["breakdown"]["light"] = json!("");
        let rules = |request: &StoryGateRequest| {
            run_story_gate(request)
                .findings
                .into_iter()
                .filter(|finding| finding.blocking)
                .map(|finding| finding.rule)
                .collect::<Vec<_>>()
        };
        assert_eq!(rules(&request), ["structural.scene_light"]);

        let breakdown = &mut request.pipeline["scene_artifacts"]["sc1"]["breakdown"];
        breakdown["light"] = json!("cold window light from the left");
        breakdown["cast_state"] =
            json!([{"character_id": "chr_lin", "look_id": "", "hand_props": ["prp_ghost"]}]);
        assert_eq!(rules(&request), ["referential.scene_prop"]);
    }

    #[test]
    fn scene_craft_is_checked_without_blocking_thin_scripts() {
        let result = run_story_gate(&valid_request());
        assert!(result
            .findings
            .iter()
            .any(|finding| finding.rule == "craft.dramatic_beat_shift" && !finding.blocking));

        let mut request = valid_request();
        let scene = &mut request.pipeline["scene_artifacts"]["sc1"]["analysis"];
        scene["pov_character_id"] = json!("chr_lin");
        scene["dramatic_question"] = json!("Will he stay?");
        scene["beats"][0]["value_shift"] = json!("hope->fear");
        let result = run_story_gate(&request);
        assert!(!result.blocking, "{:?}", result.findings);
        assert!(!result
            .findings
            .iter()
            .any(|finding| finding.rule.starts_with("craft.")));

        request.pipeline["scene_artifacts"]["sc1"]["analysis"]["beats"][0]["value_shift"] =
            json!("fear");
        request.pipeline["scene_artifacts"]["sc1"]["analysis"]["pov_character_id"] =
            json!("chr_ghost");
        let result = run_story_gate(&request);
        assert!(result.blocking);
        let rules: Vec<_> = result.findings.iter().map(|f| f.rule.as_str()).collect();
        assert!(rules.contains(&"referential.scene_pov"));
        assert!(rules.contains(&"craft.value_shift_format"));
    }

    #[test]
    fn timed_story_requires_an_opening_hook_beat() {
        let mut request = valid_request();
        request.pipeline["target_duration_sec"] = json!(60);
        request.pipeline["scene_artifacts"]["sc1"]["analysis"]["beats"][0]["beat_type"] =
            json!("setup");
        let rejected = run_story_gate(&request);
        assert!(rejected
            .findings
            .iter()
            .any(|finding| finding.rule == "budget.episode_opening_hook"));

        request.pipeline["scene_artifacts"]["sc1"]["analysis"]["beats"][0]["beat_type"] =
            json!("hook");
        let accepted = run_story_gate(&request);
        assert!(!accepted.blocking, "{:?}", accepted.findings);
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
    fn catalog_reuse_inherits_series_scope_and_duplicate_create_is_blocked() {
        let catalog = json!({
            "characters": [{"character_id":"chr_old","name":"Lin","scope":"series","owner_episode_id":"","looks":[]}],
            "locations": [], "props": []
        });
        let mut reused = valid_request();
        reused.catalog = StoryCatalog::from_value(&catalog);
        reused.pipeline["entity_registry"]["characters"][0] = json!({
            "character_id":"chr_old","decision":"reuse","existing_character_id":"chr_old",
            "scope":"series","owner_episode_id":"","name":"Lin","role":"protagonist","looks":[]
        });
        reused.pipeline["story_map"]["character_ids"] = json!(["chr_old"]);
        reused.pipeline["scene_artifacts"]["sc1"]["breakdown"]["cast_present"] = json!(["chr_old"]);
        reused.pipeline["scene_artifacts"]["sc1"]["breakdown"]["dialogue_occurrences"][0]
            ["speaker_id"] = json!("chr_old");
        reused.pipeline["scene_spaces"][0]["anchors"][0]["character_id"] = json!("chr_old");
        reused.pipeline["scene_artifacts"]["sc1"]["staging"]["positions"][0]["character_id"] =
            json!("chr_old");
        let accepted = run_story_gate(&reused);
        assert!(!accepted.blocking, "{:?}", accepted.findings);

        let mut duplicate = valid_request();
        duplicate.catalog = StoryCatalog::from_value(&catalog);
        let rejected = run_story_gate(&duplicate);
        assert!(rejected
            .findings
            .iter()
            .any(|finding| finding.rule == "referential.reuse_required"));
    }

    #[test]
    fn occurrences_must_use_their_own_lines_and_scenes_must_not_overlap() {
        let mut wrong_lines = valid_request();
        wrong_lines.pipeline["scene_artifacts"]["sc1"]["breakdown"]["dialogue_occurrences"][0]
            ["source_start_line"] = json!(1);
        wrong_lines.pipeline["scene_artifacts"]["sc1"]["breakdown"]["dialogue_occurrences"][0]
            ["source_end_line"] = json!(1);
        let rejected = run_story_gate(&wrong_lines);
        assert!(rejected
            .findings
            .iter()
            .any(|finding| finding.rule == "referential.occurrence_verbatim"));

        let mut overlap = valid_request();
        let mut second = overlap.pipeline["scene_index"][0].clone();
        second["scene_id"] = json!("sc2");
        overlap.pipeline["scene_index"]
            .as_array_mut()
            .unwrap()
            .push(second);
        let rejected = run_story_gate(&overlap);
        assert!(rejected
            .findings
            .iter()
            .any(|finding| finding.rule == "coverage.source_line_overlap"));
    }
    #[test]
    fn a_name_the_script_never_uses_is_noted_without_blocking() {
        let noted = |request: &StoryGateRequest| {
            let result = run_story_gate(request);
            assert!(!result.blocking, "{:?}", result.findings);
            result
                .findings
                .iter()
                .any(|finding| finding.rule == "referential.name_in_script")
        };
        let mut request = valid_request();
        assert!(!noted(&request));
        request.pipeline["entity_registry"]["characters"][0]["name"] = json!("Wang");
        assert!(noted(&request));
        request.pipeline["entity_registry"]["characters"][0]["aliases"] = json!(["LIN"]);
        assert!(!noted(&request));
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
