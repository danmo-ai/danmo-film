use std::path::{Path, PathBuf};

use std::collections::{BTreeMap, BTreeSet};

use serde_json::{json, Value};

use crate::{
    edits::mark_awaiting_blueprint,
    episode_plan::{Part, Plan},
    film_settings,
    gate::{run_story_gate, GateFinding, StoryCatalog, StoryGateRequest},
    gate_stages::{compile_spatial, run_direction_gate, run_direction_intent_gate},
    jobs::JobStore,
    library::{
        find_episode, load_latest_pipeline, read_json, save_pipeline, sha256_hex, write_json,
    },
    llm, logs,
    paths::authoring_dir,
    production::run_stage_gates,
    review_rules::{direction_review_goal, story_review_goal},
    stage_calls::{self, block, Caller, Kind},
    story_context::{self, PrepareOptions, PreparedPipeline},
};

#[derive(Clone, Debug, Default)]
pub struct AuthoringOptions {
    pub instruction: String,
    pub model: String,
    /// Run the review calls; unset follows `defaults.blueprint_review`.
    pub review: Option<bool>,
    /// Let the model think before answering; unset follows
    /// `defaults.blueprint_thinking`.
    pub thinking: Option<bool>,
    /// Keep the stages a failed run of the same inputs already finished.
    pub resume: bool,
    pub prepare: PrepareOptions,
}

impl AuthoringOptions {
    pub fn from_body(body: &Value) -> Self {
        let only_scene_ids = body
            .get("only_scene_ids")
            .and_then(Value::as_array)
            .map(|rows| {
                rows.iter()
                    .filter_map(Value::as_str)
                    .map(str::to_string)
                    .collect::<Vec<_>>()
            });
        Self {
            resume: body.get("resume").and_then(Value::as_bool).unwrap_or(false),
            instruction: body
                .get("instruction")
                .and_then(Value::as_str)
                .unwrap_or("")
                .trim()
                .to_string(),
            model: body
                .get("model")
                .and_then(Value::as_str)
                .unwrap_or("")
                .trim()
                .to_string(),
            review: body.get("review").and_then(Value::as_bool),
            thinking: body.get("thinking").and_then(Value::as_bool),
            prepare: PrepareOptions {
                scene_hints: body
                    .get("scene_hints")
                    .and_then(Value::as_array)
                    .cloned()
                    .unwrap_or_default(),
                target_duration_sec: body.get("target_duration_sec").and_then(Value::as_f64),
                director_profile_id: body
                    .get("director_profile_id")
                    .and_then(Value::as_str)
                    .map(str::to_string),
                only_scene_ids,
                preserve_characters: body
                    .get("preserve_characters")
                    .and_then(Value::as_bool)
                    .unwrap_or(true),
                preserve_scenes: body
                    .get("preserve_scenes")
                    .and_then(Value::as_bool)
                    .unwrap_or(true),
                preserve_props: body
                    .get("preserve_props")
                    .and_then(Value::as_bool)
                    .unwrap_or(true),
            },
        }
    }

    pub fn reviews(&self) -> bool {
        self.review
            .unwrap_or_else(|| film_settings::blueprint_flag("blueprint_review"))
    }
}

pub fn has_shots(episode_id: &str) -> bool {
    load_latest_pipeline(episode_id)
        .ok()
        .and_then(|pipe| {
            pipe.get("shot_list")
                .and_then(Value::as_array)
                .map(|rows| !rows.is_empty())
        })
        .unwrap_or(false)
}

pub async fn run_now(
    episode_id: &str,
    force: bool,
    options: AuthoringOptions,
) -> Result<(), String> {
    run_blueprint(episode_id, force, &options, None)
        .await
        .map(|_| ())
}

type BlueprintProgress<'a> = Option<(&'a JobStore, &'a str)>;

fn report_progress(progress: BlueprintProgress<'_>, phase: &str, value: f64) {
    if let Some((jobs, job_id)) = progress {
        jobs.advance(job_id, phase, value);
    }
}

pub async fn run_blueprint_job(
    jobs: JobStore,
    job_id: String,
    episode_id: String,
    force: bool,
    options: AuthoringOptions,
) {
    let result = run_blueprint(&episode_id, force, &options, Some((&jobs, &job_id))).await;
    match result {
        Ok(report) => jobs.finish_with_result(&job_id, report),
        Err(error) => jobs.finish(&job_id, "failed", &error),
    }
}

async fn run_blueprint(
    episode_id: &str,
    force: bool,
    options: &AuthoringOptions,
    progress: BlueprintProgress<'_>,
) -> Result<Value, String> {
    if !force && has_shots(episode_id) {
        report_progress(progress, "blueprint", 0.95);
        let gates = run_stage_gates(episode_id)?;
        let story_blocking = gates
            .pointer("/story/blocking")
            .and_then(Value::as_bool)
            .unwrap_or(true);
        let direction_blocking = gates
            .pointer("/direction/blocking")
            .and_then(Value::as_bool)
            .unwrap_or(true);
        if story_blocking || direction_blocking {
            return Err(format!("existing blueprint is blocked: story={story_blocking}, direction={direction_blocking}"));
        }
        return Ok(json!({}));
    }
    author_episode(episode_id, options, progress).await
}

pub(crate) fn story_goal_scoped(
    instruction: &str,
    scene_ids: &[String],
    target: f64,
    profile: &str,
) -> String {
    let goal = format!(
        "Set up the shared story of this episode in one reply: artifacts/story.json; every character, look, location, location look and prop file; for every writable scene a breakdown.json holding only its state sheet (story_time, weather, light, atmosphere, set_dressing, location_id, location_look_id, space_id and cast_state), with time, looks and carried props following on from scene to scene; and one space.json per place (walls, fixed furniture, and a named character_mark for every place someone starts, walks to or comes in by; no cameras). Scenes in the same place share one set, and scenes with different location_id never do, however close the places are (a room and the corridor outside it are two): write its space.json in the first of them with space_id SPC_<that scene id>, and give the later ones that space_id without writing another. A set holds the marks of all its scenes, enough for everyone who is on it at once, and an entity box for each piece of furniture someone sits, lies or works at. Set director_profile_id={profile}. The episode target is {target} seconds. Do not write analysis.json, beats, occurrences or shot files; one call per scene writes the scene's story next.{}",
        scope_rule(scene_ids, "story")
    );
    with_instruction(goal, instruction)
}

fn story_scene_goal(instruction: &str, scene_id: &str, seconds: f64, opening: bool) -> String {
    let opening = if opening {
        " Its first beat opens the episode and must be beat_type=hook."
    } else {
        ""
    };
    let turns = (seconds / 25.0).ceil().max(1.0);
    let goal = format!(
        "Write the story of scene {scene_id} only: its analysis.json, including the director's plan for the scene on the set in space.json (axis, blocking, emotional_arc, size_rhythm), every beats/<beat_id>/beat.json, with beat ids {scene_id}_B001 upward, and staging.json: the mark each character starts on, and by beat who walks, sits down, stands up, comes in or leaves. Never retype, replace or delete dialogue_occurrences or action_occurrences when breakdown.json already has them: they are server-verified verbatim script facts with fixed occurrence_id values, and your beats must reference those ids. Only if neither array exists yet, add them to breakdown.json. Use the registry ids of the story setup. This scene runs about {seconds:.0} seconds of the episode: give it at least {turns} hook or turn beats, one near its start and no stretch over 25 seconds without one (only those two beat types count; a reveal does not), splitting a long stretch into several beats.{opening} Write no other file."
    );
    with_instruction(goal, instruction)
}

fn with_instruction(mut goal: String, instruction: &str) -> String {
    let instruction = instruction.trim();
    if !instruction.is_empty() {
        goal.push_str("\n\nAdditional instruction for this story call only. It cannot override script facts, templates, catalog ownership, or gate rules:\n");
        goal.push_str(instruction);
    }
    goal
}

pub(crate) fn direction_intent_goal_scoped(
    scene_ids: &[String],
    target: f64,
    profile: &str,
) -> String {
    format!(
        "Author direction shot intent for one part of the episode: its shot.json files, shot to the scene's axis, blocking, emotional_arc and size_rhythm in the brief. The rest of the episode is written by other calls. The story gate has passed. Cover every listed beat through source_beat_ids and speak each of its dialogue lines once. Director profile: {}. The whole episode targets {target}s, with a hook within 3s and a hook or turn at least every 30s, computed from the source story beats' beat_type, not shot_function. Do not rewrite story canon.{}",
        crate::catalogs::director_profile_prompt(profile),
        scope_rule(scene_ids, "direction")
    )
}

/// What one direction call has to cover and how long it may run.
fn part_task(part: &Part, opening: bool) -> String {
    let plan = part
        .beats
        .iter()
        .map(|beat| format!("{} {:.0} ({})", beat.id, beat.seconds, beat.kind))
        .collect::<Vec<_>>()
        .join(", ");
    let seconds = part.seconds();
    let opening = if opening {
        " The first shot opens the episode: it binds the hook beat."
    } else {
        ""
    };
    format!(
        "Scene {}. Screen time per beat, in seconds: {plan}. Keep this part's shot durations summing to about {seconds:.0}s with at most {} shots, each long enough to speak its lines. A hook or turn beat gets its own shot at the start of that beat. This one reply holds the shots of every beat listed above, through the last one.{opening}",
        part.scene_id,
        (seconds / 2.0).ceil().max(1.0)
    )
}

pub(crate) fn direction_execution_goal_scoped(profile: &str) -> String {
    format!(
        "Write the execution fields of the listed shots. Their structure, camera, blocking and timing are locked and compiled. Show every action written in a shot's excerpt. Director profile: {}.",
        crate::catalogs::director_profile_prompt(profile),
    )
}

/// Shots per execution call; the calls run side by side.
const SHOTS_PER_CALL: usize = 6;
const SHOTS_PER_REVIEW: usize = 30;
/// Model calls in flight at once.
const CALLS_AT_ONCE: usize = 8;
/// Repair calls a blocked stage gets before the run fails.
const MAX_REPAIRS: usize = 3;
/// Further calls allowed while every open finding is one the model has not been
/// told about: some only surface once an earlier repair lets a shot compile.
const MAX_UNSEEN_REPAIRS: usize = 2;

const SHOT_STRUCTURE: &[&str] = &[
    "shot_id",
    "scene_id",
    "source_beat_ids",
    "shot_size",
    "shot_function",
    "visual_focus",
    "readable_text",
    "prop_transfer",
    "camera_angle",
    "camera_move",
    "duration_sec",
    "transition_in",
    "source_start_line",
    "source_end_line",
    "excerpt",
    "dialogue_lines",
    "cast_bindings",
    "prop_ids",
    "spatial",
    "blocking",
];

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum Stage {
    Story,
    StoryReview,
    Intent,
    IntentReview,
    Execution,
    DirectionReview,
}

impl Stage {
    fn key(self) -> &'static str {
        match self {
            Stage::Story => "story",
            Stage::StoryReview => "story_review",
            Stage::Intent => "direction_intent",
            Stage::IntentReview => "direction_intent_review",
            Stage::Execution => "direction_execution",
            Stage::DirectionReview => "direction_review",
        }
    }
}

/// One authoring run: the locked inputs and the workspace the stages fill.
struct Blueprint {
    episode_id: String,
    script: String,
    workspace: PathBuf,
    prepared: PreparedPipeline,
    target: f64,
    profile: String,
    templates: String,
    models: StageModels,
    caller: Caller,
}

impl Blueprint {
    /// Scenes whose shots this run writes.
    fn direction_scenes(&self) -> Vec<String> {
        if !self.prepared.changed_scene_ids.is_empty() {
            return self.prepared.changed_scene_ids.clone();
        }
        self.scene_ids()
    }

    fn scene_ids(&self) -> Vec<String> {
        self.prepared
            .pipeline
            .get("scene_index")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter_map(|scene| scene.get("scene_id")?.as_str().map(str::to_string))
            .collect()
    }

    fn load(&self) -> Result<Value, String> {
        let mut pipeline = crate::artifacts::load_workspace(&self.workspace)?;
        apply_source_lock(&mut pipeline, &self.prepared.pipeline);
        Ok(pipeline)
    }

    async fn ask(&self, stage: Stage, kind: Kind, user: &str) -> Result<Value, String> {
        let model = self.models.of(stage);
        self.caller
            .ask(
                stage.key(),
                model,
                &kind.system(&self.templates),
                user,
                kind.container(),
                kind.is_review(),
            )
            .await
    }

    fn script_block(&self) -> String {
        block("Script (line numbers)", stage_calls::numbered(&self.script))
    }

    fn world_block(&self) -> String {
        crate::world_sets::story_block(&self.episode_id).unwrap_or_else(|error| {
            tracing::warn!(%error, "world sets unavailable");
            String::new()
        })
    }

    fn story_context(&self) -> String {
        let scene_index = self
            .prepared
            .pipeline
            .get("scene_index")
            .cloned()
            .unwrap_or_default();
        format!(
            "{}{}{}{}{}",
            self.script_block(),
            block("Scene index (locked)", scene_index),
            block("Catalog", &self.prepared.catalog),
            self.world_block(),
            block(
                "Current story files",
                stage_calls::files_listing(&self.workspace, |path| {
                    stage_calls::is_story_path(path, &[])
                })
            )
        )
    }

    fn plan(&self, pipeline: &Value) -> Plan {
        Plan::new(&self.script, pipeline)
    }

    /// Sends calls side by side; replies come back in the order given.
    async fn ask_all(
        &self,
        stage: Stage,
        kind: Kind,
        users: Vec<String>,
    ) -> Result<Vec<Result<Value, String>>, String> {
        let system = kind.system(&self.templates);
        let mut replies = users.iter().map(|_| Err(String::new())).collect::<Vec<_>>();
        let mut calls = tokio::task::JoinSet::new();
        for (index, user) in users.into_iter().enumerate() {
            let (caller, system) = (self.caller.clone(), system.clone());
            let model = self.models.of(stage).to_string();
            let container = kind.container();
            let allow_empty_shell = kind.is_review();
            calls.spawn(async move {
                let reply = caller
                    .ask(
                        stage.key(),
                        &model,
                        &system,
                        &user,
                        container,
                        allow_empty_shell,
                    )
                    .await;
                (index, reply)
            });
        }
        while let Some(done) = calls.join_next().await {
            let (index, reply) = done.map_err(|error| error.to_string())?;
            replies[index] = reply;
        }
        Ok(replies)
    }

    /// Writes the story: the shared setup first, then each scene on its own.
    async fn author_story(&self, instruction: &str) -> Result<(), String> {
        let scope = &self.prepared.story_scene_ids;
        let goal = story_goal_scoped(instruction, scope, self.target, &self.profile);
        let user = format!("{}{}", self.story_context(), block("Task", goal));
        let reply = self.ask(Stage::Story, Kind::Story, &user).await?;
        let applied = stage_calls::apply_files(&self.workspace, &reply, |path| {
            stage_calls::is_story_setup_path(path, scope)
        })?;
        self.note_rejected(Stage::Story, &applied.rejected);
        self.restore_prefill()?;
        // The scene calls stage their action on the set as it really is.
        crate::world_sets::overlay_workspace(&self.workspace)?;

        let all = self.scene_ids();
        let scenes = if scope.is_empty() { &all } else { scope };
        let pipeline = self.load()?;
        let plan = self.plan(&pipeline);
        let scene_index = self
            .prepared
            .pipeline
            .get("scene_index")
            .cloned()
            .unwrap_or_default();
        let shared = format!(
            "{}{}{}{}{}",
            self.script_block(),
            block("Scene index (locked)", scene_index),
            block("Catalog", &self.prepared.catalog),
            block(
                "Story setup",
                stage_calls::files_listing(&self.workspace, |path| {
                    path == "artifacts/story.json" || path.starts_with("entities/")
                })
            ),
            block("Scene state sheets", self.state_sheets(all.iter()))
        );
        let users = scenes
            .iter()
            .map(|id| {
                let breakdown = format!("artifacts/scenes/{id}/breakdown.json");
                let space = self.space_path(&pipeline, id);
                let goal = story_scene_goal(
                    instruction,
                    id,
                    plan.scene_seconds(id),
                    all.first() == Some(id),
                );
                format!(
                    "{shared}{}{}",
                    block(
                        "This scene",
                        stage_calls::files_listing(&self.workspace, |path| {
                            path == breakdown || path == space
                        })
                    ),
                    block("Task", goal)
                )
            })
            .collect();
        let replies = self.ask_all(Stage::Story, Kind::Story, users).await?;
        for (id, reply) in scenes.iter().zip(replies) {
            // The story gate reports a scene left unwritten and repair fills it.
            let Some(reply) = readable(reply)? else {
                continue;
            };
            let applied = stage_calls::apply_files(&self.workspace, &reply, |path| {
                stage_calls::is_scene_story_path(path, id)
            })?;
            self.note_rejected(Stage::Story, &applied.rejected);
        }
        self.restore_prefill()?;
        self.complete_sets()?;
        crate::artifacts::normalize_duplicate_beat_ids(&self.workspace)?;
        Ok(())
    }

    /// One call over the whole story, for review and repair.
    async fn write_story(&self, stage: Stage, kind: Kind, task: &str) -> Result<(), String> {
        let user = format!("{}{}", block("Task", task), self.story_context());
        let reply = self.ask(stage, kind, &user).await?;
        let scope = &self.prepared.story_scene_ids;
        let applied = stage_calls::apply_files(&self.workspace, &reply, |path| {
            stage_calls::is_story_path(path, scope)
        })?;
        self.note_rejected(stage, &applied.rejected);
        self.restore_prefill()?;
        self.complete_sets()?;
        crate::artifacts::normalize_duplicate_beat_ids(&self.workspace)?;
        Ok(())
    }

    /// Occurrences the scanner can read verbatim are mechanical facts. A
    /// story setup, scene or repair reply may write around them, but never
    /// delete or renumber their ids.
    fn restore_prefill(&self) -> Result<(), String> {
        let lines = self.script.split('\n').collect::<Vec<_>>();
        for scene in self
            .prepared
            .pipeline
            .get("scene_index")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
        {
            let id = scene.get("scene_id").and_then(Value::as_str).unwrap_or("");
            let line = |key: &str| scene.get(key).and_then(Value::as_u64).unwrap_or(0) as usize;
            let (start, end) = (line("source_start_line"), line("source_end_line"));
            if id.is_empty() || start == 0 {
                continue;
            }
            let Some((dialogue, actions)) = crate::script_scan::occurrences(id, &lines, start, end)
            else {
                continue;
            };
            let path = self
                .workspace
                .join(format!("artifacts/scenes/{id}/breakdown.json"));
            let mut breakdown = read_json(&path).unwrap_or_else(|_| json!({}));
            breakdown["dialogue_occurrences"] = json!(dialogue);
            breakdown["action_occurrences"] = json!(actions);
            write_json(&path, &breakdown)?;
        }
        Ok(())
    }

    /// Completes each staged set with the marks its scenes name.
    fn complete_sets(&self) -> Result<(), String> {
        let pipeline = self.load()?;
        for scene_id in self.scene_ids() {
            let path = self.workspace.join(self.space_path(&pipeline, &scene_id));
            let staging = self
                .workspace
                .join(format!("artifacts/scenes/{scene_id}/staging.json"));
            let (Ok(staging), Ok(mut space)) = (read_json(&staging), read_json(&path)) else {
                continue;
            };
            let added = crate::staging::add_missing_marks(&staging, &mut space);
            if !added.is_empty() {
                tracing::warn!(%scene_id, ?added, "added marks the staging names");
                write_json(&path, &space)?;
            }
        }
        Ok(())
    }

    /// The story table without the shots this run is about to replace.
    fn brief(&self, scene_ids: &[String]) -> Result<Value, String> {
        let mut brief = crate::brief::story_brief(&self.load()?);
        if let Some(map) = brief.as_object_mut() {
            map.remove("shots");
        }
        if let Some(scenes) = brief.get_mut("scenes").and_then(Value::as_array_mut) {
            scenes.retain(|scene| {
                let id = scene.get("scene_id").and_then(Value::as_str).unwrap_or("");
                scene_ids.iter().any(|item| item == id)
            });
            // Label opening props explicitly so a transfer can supersede them.
            for scene in scenes {
                let cast = scene.get_mut("cast_state").and_then(Value::as_array_mut);
                for row in cast.into_iter().flatten() {
                    if let Some(row) = row.as_object_mut() {
                        if let Some(props) = row.remove("hand_props") {
                            row.insert("scene_opening_hand_props".into(), props);
                        }
                    }
                }
            }
        }
        Ok(brief)
    }

    /// Every scene's time, light, looks and carried props, so a scene written
    /// on its own still follows on from its neighbours.
    fn state_sheets<'a>(&self, scene_ids: impl Iterator<Item = &'a String>) -> Value {
        const KEYS: [&str; 8] = [
            "scene_id",
            "story_time",
            "weather",
            "light",
            "atmosphere",
            "set_dressing",
            "location_id",
            "cast_state",
        ];
        scene_ids
            .filter_map(|id| {
                let path = format!("artifacts/scenes/{id}/breakdown.json");
                let sheet = read_json(&self.workspace.join(path)).ok()?;
                let mut row = sheet.as_object()?.clone();
                row.retain(|key, _| KEYS.contains(&key.as_str()));
                Some(Value::Object(row))
            })
            .collect()
    }

    /// The file holding the set a scene is shot on; scenes may share one.
    fn space_path(&self, pipeline: &Value, scene_id: &str) -> String {
        let path = |id: &str| format!("artifacts/scenes/{id}/space.json");
        let wanted = pipeline
            .pointer(&format!("/scene_artifacts/{scene_id}/breakdown/space_id"))
            .and_then(Value::as_str)
            .unwrap_or("");
        self.scene_ids()
            .iter()
            .map(|id| path(id))
            .find(|candidate| {
                read_json(&self.workspace.join(candidate))
                    .ok()
                    .is_some_and(|space| {
                        space.get("space_id").and_then(Value::as_str) == Some(wanted)
                    })
            })
            .unwrap_or_else(|| path(scene_id))
    }

    /// Script, story table and set for direction calls about one scene. The
    /// script comes first so every call shares a cached prefix.
    fn scene_context(
        &self,
        pipeline: &Value,
        part: Option<&Part>,
        scene_id: &str,
    ) -> Result<String, String> {
        let mut brief = self.brief(&[scene_id.to_string()])?;
        if let Some(part) = part {
            keep_part(&mut brief, part);
        }
        if part.is_none() {
            // Initial intent calls run in parallel. Review and repair can see
            // the assembled cut, including other scenes they cannot edit.
            brief["continuity"] = json!(continuity_cut(pipeline, &[]));
        }
        let space = self.space_path(pipeline, scene_id);
        Ok(format!(
            "{}{}{}",
            self.script_block(),
            block("Story brief", brief),
            block(
                "SceneSpace",
                stage_calls::files_listing(&self.workspace, |path| path == space)
            ),
        ))
    }

    /// First pass of shot intent: one call per part, side by side.
    async fn author_intent(&self) -> Result<(), String> {
        let scenes = self.direction_scenes();
        let pipeline = self.load()?;
        let parts = self.plan(&pipeline).parts(&pipeline, &scenes);
        if parts.is_empty() {
            return Err("story has no beats to direct".into());
        }
        let opening = self.scene_ids().first().cloned();
        let goal = direction_intent_goal_scoped(
            &self.prepared.changed_scene_ids,
            self.target,
            &self.profile,
        );
        let users = parts
            .iter()
            .map(|part| {
                let opens = part.index == 0 && opening.as_deref() == Some(&part.scene_id);
                Ok(format!(
                    "{}{}",
                    self.scene_context(&pipeline, Some(part), &part.scene_id)?,
                    block("Task", format!("{goal}\n\n{}", part_task(part, opens)))
                ))
            })
            .collect::<Result<Vec<_>, String>>()?;
        let replies = self
            .ask_all(Stage::Intent, Kind::Intent, users.clone())
            .await?;
        // Retry incomplete parts before replacing any scene's current shots.
        let mut replies = replies
            .into_iter()
            .map(|reply| Ok(readable(reply)?.unwrap_or_default()))
            .collect::<Result<Vec<Value>, String>>()?;
        for ((part, user), reply) in parts.iter().zip(users).zip(&mut replies) {
            let mut raw_sample = sample_file_paths(reply);
            normalize_part_reply(part, reply);
            let mut missing = missing_beats(part, reply);
            for _attempt in 0..2 {
                if missing.is_empty() {
                    break;
                }
                let _ = logs::append(json!({
                    "kind":"gate", "operation":"blueprint", "episode_id":self.episode_id,
                    "run_id":self.caller.run_id, "step":Stage::Intent.key(),
                    "gate":"intent_coverage", "status":"completed", "blocking":true,
                    "scene_id":part.scene_id, "missing_beats":missing, "blocking_findings":missing.len(),
                    "sample_files":raw_sample
                }));
                // Concrete examples with real ids: models copy placeholder
                // syntax when a prompt shows <beat_id> literally.
                let examples = missing
                    .iter()
                    .take(3)
                    .map(|beat| {
                        format!(
                            "{{\"path\":\"artifacts/scenes/{scene}/beats/{beat}/shots/{beat}_shot_01/shot.json\",\"content\":{{\"source_beat_ids\":[\"{beat}\"]}}}}",
                            scene = part.scene_id,
                        )
                    })
                    .collect::<Vec<_>>()
                    .join(", ");
                let retry = format!(
                    "{user}\nReturn the COMPLETE part again. Missing beats: {}. Fill every path and source_beat_ids with real ids (never angle brackets or double braces). Concrete example file objects: [{}].",
                    missing.join(", "),
                    examples
                );
                let candidate = match self.ask(Stage::Intent, Kind::Intent, &retry).await {
                    Ok(candidate) => candidate,
                    Err(error) if error.contains(stage_calls::UNREADABLE) => continue,
                    Err(error) => return Err(error),
                };
                let mut candidate = candidate;
                let candidate_sample = sample_file_paths(&candidate);
                normalize_part_reply(part, &mut candidate);
                let candidate_missing = missing_beats(part, &candidate);
                if candidate_missing.len() < missing.len() {
                    *reply = candidate;
                    raw_sample = candidate_sample;
                    missing = candidate_missing;
                }
            }
            if missing.len() == part.beats.len() {
                return Err(format!(
                    "{}: no usable shots for {}; received sample files: {}",
                    part.scene_id,
                    missing.join(", "),
                    json!(raw_sample)
                ));
            }
        }
        remove_shots(&self.workspace, &scenes)?;
        let mut written = Vec::new();
        let mut counts = BTreeMap::<String, usize>::new();
        for (part, mut reply) in parts.iter().zip(replies) {
            stage_calls::drop_execution_fields(&mut reply);
            let count = counts.entry(part.scene_id.clone()).or_default();
            stage_calls::number_shots(&mut reply, &part.scene_id, count);
            let applied =
                stage_calls::apply_files(&self.workspace, &reply, |path| is_part_path(path, part))?;
            self.note_rejected(Stage::Intent, &applied.rejected);
            written.extend(applied.written);
        }
        self.order_shots(&written, false)
    }

    /// Finds problems two ways, fixes them in one repair and leaves the gate to
    /// confirm: the gate reads the structure while the model reads each scene's
    /// shots against the script for what no rule can judge. Returns whether a
    /// repair ran.
    async fn review_intent(&self) -> Result<bool, String> {
        let pipeline = self.load()?;
        let scenes = self.direction_scenes();
        let users = scenes
            .iter()
            .map(|scene_id| {
                let mine = [scene_id.clone()];
                Ok(format!(
                    "{}{}{}",
                    self.scene_context(&pipeline, None, scene_id)?,
                    block(
                        "Current direction files",
                        stage_calls::files_listing(&self.workspace, |path| {
                            stage_calls::is_direction_path(path, &mine)
                        })
                    ),
                    block(
                        "Task",
                        format!("Review the shot intent of scene {scene_id} against the script.")
                    )
                ))
            })
            .collect::<Result<Vec<_>, String>>()?;
        let mut open = self.blockers(Stage::Intent)?;
        self.log_gate(Stage::IntentReview, open.len());
        let replies = self
            .ask_all(Stage::IntentReview, Kind::IntentReview, users)
            .await?;
        for reply in replies {
            if let Some(reply) = readable(reply)? {
                open.extend(review_findings(&pipeline, &reply));
            }
        }
        if open.is_empty() {
            return Ok(false);
        }
        if let Err(error) = self.repair_intent(&open).await {
            if !error.contains(stage_calls::UNREADABLE) {
                return Err(error);
            }
            tracing::warn!(%error, "intent review repair ignored");
        }
        Ok(true)
    }

    /// One repair call per scene that has findings, side by side.
    async fn repair_intent(&self, open: &[String]) -> Result<(), String> {
        let pipeline = self.load()?;
        let routed = route_findings(&pipeline, &self.direction_scenes(), open);
        let users = routed
            .iter()
            .map(|(scene_id, lines)| {
                let mine = [scene_id.clone()];
                Ok(format!(
                    "{}{}{}",
                    self.scene_context(&pipeline, None, scene_id)?,
                    block(
                        "Current direction files",
                        stage_calls::files_listing(&self.workspace, |path| {
                            stage_calls::is_direction_path(path, &mine)
                        })
                    ),
                    block(
                        "Task",
                        format!("{} Only scene {scene_id} is yours.", repair_task(lines))
                    )
                ))
            })
            .collect::<Result<Vec<_>, String>>()?;
        let replies = self.ask_all(Stage::Intent, Kind::Intent, users).await?;
        let mut written = Vec::new();
        let mut failure = None;
        for ((scene_id, lines), reply) in routed.iter().zip(replies) {
            let mut reply = match reply {
                Ok(reply) => reply,
                Err(error) => {
                    failure = Some(error);
                    continue;
                }
            };
            stage_calls::drop_execution_fields(&mut reply);
            stage_calls::scope_shot_ids(&mut reply, scene_id);
            let pacing = lines.iter().any(|line| line.contains("hook/turn"));
            if pacing {
                stage_calls::keep_beat_type_only(&mut reply);
            }
            let mine = [scene_id.clone()];
            let space = self.space_path(&pipeline, scene_id);
            let own_space = format!("artifacts/scenes/{scene_id}/space.json");
            let staging = format!("artifacts/scenes/{scene_id}/staging.json");
            let beats = format!("artifacts/scenes/{scene_id}/beats/");
            let applied = stage_calls::apply_files(&self.workspace, &reply, |path| {
                // A blocked repair may need a camera station the scene lacks, or
                // a turn where the story left too long a stretch without one.
                stage_calls::is_direction_path(path, &mine)
                    || path == space
                    || path == own_space
                    || path == staging
                    || (pacing && path.starts_with(&beats) && path.ends_with("/beat.json"))
            })?;
            self.note_rejected(Stage::Intent, &applied.rejected);
            written.extend(applied.written);
        }
        self.order_shots(&written, true)?;
        failure.map_or(Ok(()), Err)
    }

    /// Records the editorial order. A repair keeps the current order of the
    /// shots it did not add.
    fn order_shots(&self, written: &[String], repairing: bool) -> Result<(), String> {
        let written = written
            .iter()
            .filter_map(|path| path.strip_suffix("/shot.json")?.rsplit('/').next())
            .collect::<Vec<_>>();
        let shots = self
            .load()?
            .get("shot_list")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        let index_path = self.workspace.join("pipeline.json");
        let mut index = read_json(&index_path)?;
        let previous = if repairing {
            index.get("shot_order").cloned().unwrap_or_default()
        } else {
            Value::Null
        };
        index["shot_order"] = json!(editorial_order(
            &shots,
            &self.scene_ids(),
            &previous,
            &written
        ));
        write_json(&index_path, &index)
    }

    /// Ids of the shots this run writes, in editorial order.
    fn target_shots(&self, pipeline: &Value) -> Vec<String> {
        let scenes = self.direction_scenes();
        pipeline
            .get("shot_list")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter(|shot| {
                let id = shot.get("scene_id").and_then(Value::as_str).unwrap_or("");
                scenes.iter().any(|item| item == id)
            })
            .filter_map(|shot| shot.get("shot_id")?.as_str().map(str::to_string))
            .collect()
    }

    /// The message for a call that writes the execution fields of `ids`.
    fn shot_message(&self, task: &str, pipeline: &Value, ids: &[String]) -> Result<String, String> {
        let shots = pipeline
            .get("shot_list")
            .and_then(Value::as_array)
            .map(Vec::as_slice)
            .unwrap_or_default();
        let text = |shot: &Value, key: &str| {
            shot.get(key)
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string()
        };
        let wanted = shots
            .iter()
            .filter(|shot| ids.contains(&text(shot, "shot_id")))
            .collect::<Vec<_>>();
        let scenes = wanted
            .iter()
            .map(|shot| text(shot, "scene_id"))
            .collect::<std::collections::BTreeSet<_>>()
            .into_iter()
            .collect::<Vec<_>>();
        let fields = [SHOT_STRUCTURE, stage_calls::EXECUTION_FIELDS].concat();
        let table = wanted
            .iter()
            .map(|shot| {
                let mut row = stage_calls::pick(shot, &fields);
                let positions = crate::video_prompt::blocking_language(shot, pipeline, true);
                if !positions.is_empty() {
                    row["screen_positions"] = json!(positions);
                }
                row.to_string()
            })
            .collect::<Vec<_>>()
            .join("\n");
        let sequence = continuity_cut(pipeline, ids);
        Ok(format!(
            "{}{}{}{}{}",
            block("Task", task),
            self.script_block(),
            block("Story brief", self.brief(&scenes)?),
            block("Whole cut, for continuity", sequence),
            block(
                format!("Shots to write ({})", ids.join(", ")).as_str(),
                table
            ),
        ))
    }

    /// Writes execution fields for `ids`, several calls at once.
    async fn write_execution(&self, task: &str, ids: &[String]) -> Result<(), String> {
        let mut pipeline = self.load()?;
        let system = Kind::Execution.system(&self.templates);
        let mut calls = tokio::task::JoinSet::new();
        for batch in ids.chunks(SHOTS_PER_CALL) {
            let batch = batch.to_vec();
            let user = self.shot_message(task, &pipeline, &batch)?;
            let (caller, system) = (self.caller.clone(), system.clone());
            let model = self.models.of(Stage::Execution).to_string();
            calls.spawn(async move {
                let stage = Stage::Execution.key();
                let reply = caller
                    .ask(stage, &model, &system, &user, "shots", false)
                    .await;
                (batch, reply)
            });
        }
        while let Some(done) = calls.join_next().await {
            let (batch, reply) = done.map_err(|error| error.to_string())?;
            // The gate names the shots a garbled batch left empty.
            if let Some(reply) = readable(reply)? {
                stage_calls::apply_shots(&mut pipeline, &reply, &batch);
            }
        }
        crate::artifacts::write_workspace(&self.workspace, &pipeline)
    }

    fn blockers(&self, stage: Stage) -> Result<Vec<String>, String> {
        let source = &self.prepared.pipeline;
        match stage {
            Stage::Story | Stage::StoryReview => {
                let mut blockers = story_gate_blockers(
                    &self.workspace,
                    &self.script,
                    &self.episode_id,
                    &self.prepared.catalog,
                    source,
                )?;
                blockers.extend(unstaged_scenes(
                    &self.workspace,
                    &self.prepared.story_scene_ids,
                ));
                Ok(blockers)
            }
            Stage::Intent | Stage::IntentReview => {
                direction_gate_blockers(&self.workspace, &self.script, false, source)
            }
            Stage::Execution | Stage::DirectionReview => {
                direction_gate_blockers(&self.workspace, &self.script, true, source)
            }
        }
    }

    /// Runs the stage gate and, while it blocks, asks for a fix of only what the
    /// findings name. Returns whether a repair ran.
    async fn close_gate(&self, stage: Stage) -> Result<bool, String> {
        let mut repairs = 0;
        let mut told = BTreeSet::new();
        loop {
            let mut open = self.blockers(stage)?;
            let required = open.len();
            self.log_gate(stage, required);
            // Estimated story pacing earns one repair and never blocks.
            if matches!(stage, Stage::Story | Stage::StoryReview) && (repairs == 0 || required > 0)
            {
                let pipeline = self.load()?;
                open.extend(self.plan(&pipeline).pacing_gaps(&pipeline));
            }
            if open.is_empty() {
                return Ok(repairs > 0);
            }
            if !may_repair(repairs, &told, &open) {
                if required == 0 {
                    return Ok(true);
                }
                return Err(format!(
                    "{} gate is blocking: {}",
                    stage.key().replace('_', " "),
                    open.iter().take(5).cloned().collect::<Vec<_>>().join(" | ")
                ));
            }
            repairs += 1;
            told.extend(open.iter().map(|line| finding_key(line).to_string()));
            let task = repair_task(&open);
            let repaired = match stage {
                Stage::Story | Stage::StoryReview => {
                    let kind = if stage == Stage::Story {
                        Kind::Story
                    } else {
                        Kind::StoryReview
                    };
                    self.write_story(stage, kind, &task).await
                }
                Stage::Intent | Stage::IntentReview => self.repair_intent(&open).await,
                Stage::Execution | Stage::DirectionReview => {
                    let pipeline = self.load()?;
                    let targets = self.target_shots(&pipeline);
                    let named = targets
                        .iter()
                        .filter(|id| {
                            open.iter()
                                .any(|line| line.split(['.', ' ', ':']).any(|word| word == *id))
                        })
                        .cloned()
                        .collect::<Vec<_>>();
                    let ids = if named.is_empty() { targets } else { named };
                    self.write_execution(&task, &ids).await
                }
            };
            if let Err(error) = repaired {
                // A garbled reply changes nothing; it only uses up this repair.
                if !error.contains(stage_calls::UNREADABLE) {
                    return Err(error);
                }
                tracing::warn!(stage = stage.key(), %error, "repair reply ignored");
            }
        }
    }

    fn log_gate(&self, stage: Stage, blocking: usize) {
        let gate = match stage {
            Stage::Story | Stage::StoryReview => "gate_story",
            _ => "gate_direction",
        };
        let _ = logs::append(json!({
            "kind": "gate",
            "operation": "blueprint",
            "episode_id": self.episode_id,
            "run_id": self.caller.run_id,
            "step": stage.key(),
            "gate": gate,
            "status": "completed",
            "blocking": blocking > 0,
            "blocking_findings": blocking,
        }));
    }

    fn note_rejected(&self, stage: Stage, rejected: &[String]) {
        if !rejected.is_empty() {
            tracing::warn!(
                stage = stage.key(),
                ?rejected,
                "stage reply touched files outside its scope; ignored"
            );
        }
    }
}

/// `None` for a reply that could not be read even when asked again.
fn readable(reply: Result<Value, String>) -> Result<Option<Value>, String> {
    match reply {
        Ok(reply) => Ok(Some(reply)),
        Err(error) if error.contains(stage_calls::UNREADABLE) => {
            tracing::warn!(%error, "stage reply ignored");
            Ok(None)
        }
        Err(error) => Err(error),
    }
}

fn repair_task(open: &[String]) -> String {
    format!(
        "The gate and the review found these problems. Fix only what these findings name and return only what you change. For missing beats or dialogue add the missing shot files under their exact beat paths. Preserve all unaffected shots.\n\n- {}",
        open.join("\n- ")
    )
}

/// Model findings as repair lines, led by the shot id that routes them to their
/// scene. A finding about no existing shot is dropped.
fn review_findings(pipeline: &Value, reply: &Value) -> Vec<String> {
    let shots = pipeline
        .get("shot_list")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|shot| shot.get("shot_id")?.as_str())
        .collect::<BTreeSet<_>>();
    reply
        .get("findings")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|row| {
            let text = |key: &str| row.get(key).and_then(Value::as_str).unwrap_or("").trim();
            let (id, problem) = (text("shot_id"), text("problem"));
            (shots.contains(id) && !problem.is_empty())
                .then(|| format!("{id}: {problem} (fix: {})", text("fix")))
        })
        .collect()
}

/// Narrows a story brief to the beats of one part and the lines they cover.
fn keep_part(brief: &mut Value, part: &Part) {
    let inside = |row: &Value| {
        let start = row.pointer("/lines/0").and_then(Value::as_u64).unwrap_or(0) as usize;
        part.beats
            .iter()
            .any(|beat| (beat.lines.0..=beat.lines.1).contains(&start))
    };
    let Some(scene) = brief.pointer_mut("/scenes/0") else {
        return;
    };
    if let Some(beats) = scene.get_mut("beats").and_then(Value::as_array_mut) {
        beats.retain(|row| {
            let id = row.get("beat_id").and_then(Value::as_str).unwrap_or("");
            part.beats.iter().any(|beat| beat.id == id)
        });
    }
    for key in ["dialogue", "actions"] {
        if let Some(rows) = scene.get_mut(key).and_then(Value::as_array_mut) {
            rows.retain(|row| inside(row));
        }
    }
}

/// Shared editorial order for parallel batches. Never feed the output of a
/// concurrently finishing batch into another batch's prompt.
fn continuity_cut(pipeline: &Value, batch: &[String]) -> String {
    let mut lines = Vec::new();
    let shots = pipeline["shot_list"]
        .as_array()
        .map(Vec::as_slice)
        .unwrap_or_default();
    let in_batch = |shot: &Value| batch.iter().any(|id| shot["shot_id"] == *id);
    for (index, shot) in shots.iter().enumerate() {
        let handoff = crate::video_prompt::text_field(&shot["transition_in"], "handoff");
        let transfer = &shot["prop_transfer"];
        let mut facts = Vec::new();
        if !handoff.is_empty() {
            facts.push(format!("handoff={handoff}"));
        }
        if !transfer.is_null() {
            facts.push(format!("prop_transfer={transfer}"));
        }
        if batch.is_empty() && facts.is_empty() {
            continue;
        }
        if !batch.is_empty() {
            facts.push(crate::video_prompt::text_field(shot, "excerpt"));
            // On review or partial rewrites, include only the facing edge of
            // the adjacent finished shot. A scene break may reset continuity.
            if !in_batch(shot) {
                for (neighbor, field) in [
                    (shots.get(index + 1), "end_visual"),
                    (
                        index.checked_sub(1).and_then(|i| shots.get(i)),
                        "start_visual",
                    ),
                ] {
                    if neighbor.is_some_and(in_batch) {
                        let visual = crate::video_prompt::text_field(shot, field);
                        if !visual.is_empty() {
                            facts.push(format!("{field}={visual}"));
                        }
                    }
                }
            }
        }
        lines.push(format!(
            "{} {} {} {} {}",
            crate::video_prompt::text_field(shot, "scene_id"),
            crate::video_prompt::text_field(shot, "shot_id"),
            crate::video_prompt::text_field(shot, "shot_size"),
            crate::video_prompt::text_field(shot, "camera_move"),
            facts.join(" | ")
        ));
    }
    lines.join("\n")
}

fn missing_beats(part: &Part, reply: &Value) -> Vec<String> {
    let mut covered = BTreeSet::new();
    for file in reply["files"].as_array().into_iter().flatten() {
        let path = stage_calls::clean_file_path(file["path"].as_str().unwrap_or(""));
        if !is_part_path(&path, part)
            || !file["content"].is_object()
            || file["content"].get("shots").is_some()
        {
            continue;
        }
        if let Some(ids) = file["content"]["source_beat_ids"]
            .as_array()
            .filter(|ids| !ids.is_empty())
        {
            covered.extend(ids.iter().filter_map(Value::as_str).map(str::to_string));
        } else if let Some(id) = path.split('/').nth(4) {
            covered.insert(id.to_string());
        }
    }
    part.beats
        .iter()
        .filter(|beat| !covered.contains(beat.id.as_str()))
        .map(|beat| beat.id.clone())
        .collect()
}

fn valid_source_beat_ids(part: &Part, content: &Value) -> Vec<String> {
    let mut out = Vec::new();
    for id in content["source_beat_ids"]
        .as_array()
        .into_iter()
        .flatten()
        .filter_map(Value::as_str)
    {
        if part.beats.iter().any(|row| row.id == id) && !out.iter().any(|known| known == id) {
            out.push(id.to_string());
        }
    }
    out
}

/// Beat ids and source line ranges let the server recover a shot's beat even
/// when a model uses a different folder layout or omits source_beat_ids.
fn beat_for_shot_file(part: &Part, path: &str, content: &Value) -> Option<String> {
    if let Some(id) = valid_source_beat_ids(part, content).first() {
        return Some(id.clone());
    }
    for segment in path.split('/') {
        if let Some(beat) = part
            .beats
            .iter()
            .find(|row| !row.id.is_empty() && segment.contains(&row.id))
        {
            return Some(beat.id.clone());
        }
    }
    let start = content.get("source_start_line").and_then(Value::as_u64)? as usize;
    let end = content
        .get("source_end_line")
        .and_then(Value::as_u64)
        .unwrap_or(start as u64) as usize;
    if start == 0 || end < start {
        return None;
    }
    part.beats
        .iter()
        .filter_map(|beat| {
            let left = start.max(beat.lines.0);
            let right = end.min(beat.lines.1);
            if right >= left {
                Some((right - left + 1, beat))
            } else {
                None
            }
        })
        .max_by_key(|(overlap, _)| *overlap)
        .map(|(_, beat)| beat.id.clone())
}

/// Canonicalizes shot file paths using the part's real beats. Recognition is
/// driven by content (shot fields) plus recoverable beat identity, not by one
/// exact folder string.
fn normalize_part_reply(part: &Part, reply: &mut Value) {
    let Some(files) = reply.get_mut("files").and_then(Value::as_array_mut) else {
        return;
    };
    // A beat-level wrapper is not one shot: expand each nested shot into its
    // own file, preserving the parent path as beat evidence. Malformed wrappers
    // stay unexpanded and are excluded from coverage below.
    let mut expanded = Vec::new();
    for mut file in std::mem::take(files) {
        let nested = file
            .get_mut("content")
            .and_then(Value::as_object_mut)
            .and_then(|content| content.remove("shots"));
        match nested {
            Some(Value::Array(rows)) if !rows.is_empty() && rows.iter().all(Value::is_object) => {
                let base = file["path"].as_str().unwrap_or("").to_string();
                let inherited = file["content"].get("source_beat_ids").cloned();
                for (index, mut content) in rows.into_iter().enumerate() {
                    if content.get("source_beat_ids").is_none() {
                        if let Some(ids) = &inherited {
                            content["source_beat_ids"] = ids.clone();
                        }
                    }
                    expanded.push(json!({"path": format!("{base}#{index}"), "content": content}));
                }
            }
            Some(other) => {
                file["content"]["shots"] = other;
                expanded.push(file);
            }
            None => expanded.push(file),
        }
    }
    *files = expanded;
    for (index, file) in files.iter_mut().enumerate() {
        let clean = stage_calls::clean_file_path(file["path"].as_str().unwrap_or(""));
        let file_name = clean.rsplit('/').next().unwrap_or("");
        let metadata_file = matches!(
            file_name,
            "beat.json"
                | "analysis.json"
                | "breakdown.json"
                | "staging.json"
                | "space.json"
                | "story.json"
        ) || (file["content"].get("beat_type").is_some()
            && file["content"].get("shot_size").is_none()
            && file["content"].get("spatial_intent").is_none())
            || file["content"].get("shots").is_some();
        if metadata_file || !file["content"].is_object() {
            continue;
        }
        let Some(beat) = beat_for_shot_file(part, &clean, &file["content"]) else {
            file["path"] = json!(clean);
            continue;
        };
        let valid_ids = valid_source_beat_ids(part, &file["content"]);
        file["content"]["source_beat_ids"] = if valid_ids.is_empty() {
            json!([beat])
        } else {
            // A shot may legitimately span multiple beats; canonicalizing its
            // path must never discard the other valid beat references.
            json!(valid_ids)
        };
        if !is_part_path(&clean, part) || !clean.contains(&format!("/beats/{beat}/")) {
            let standard_shot = clean
                .split('/')
                .collect::<Vec<_>>()
                .windows(4)
                .find(|w| w[0] == "beats" && w[2] == "shots")
                .map(|w| w[3]);
            let shot = standard_shot
                .filter(|s| !s.is_empty() && !s.contains('<') && !s.contains("{{"))
                .map(str::to_string)
                .unwrap_or_else(|| format!("{}_shot_{:03}", part.scene_id, index + 1));
            file["path"] = json!(format!(
                "artifacts/scenes/{}/beats/{beat}/shots/{shot}/shot.json",
                part.scene_id
            ));
        } else {
            file["path"] = json!(clean);
        }
    }
    // A malformed nested wrapper is never a writable shot, even if its path
    // already happens to match the canonical shot.json shape.
    files.retain(|file| file["content"].get("shots").is_none());
    // Two differently shaped input paths must never collapse onto one file.
    let mut seen = BTreeSet::new();
    for (index, file) in files.iter_mut().enumerate() {
        let path = file["path"].as_str().unwrap_or("").to_string();
        if !seen.insert(path) {
            let beat = file["content"]["source_beat_ids"][0]
                .as_str()
                .unwrap_or("beat");
            file["path"] = json!(format!(
                "artifacts/scenes/{}/beats/{beat}/shots/{}_shot_{:03}/shot.json",
                part.scene_id,
                part.scene_id,
                index + 1
            ));
            seen.insert(file["path"].as_str().unwrap_or("").to_string());
        }
    }
}

fn sample_file_paths(reply: &Value) -> Vec<Value> {
    reply["files"]
        .as_array()
        .into_iter()
        .flatten()
        .take(4)
        .map(|file| {
            json!({
                "path": file.get("path").cloned().unwrap_or(Value::Null),
                "content_keys": file.get("content").and_then(Value::as_object).map(|m| m.keys().take(8).cloned().collect::<Vec<_>>()),
                "source_beat_ids": file.pointer("/content/source_beat_ids").cloned().unwrap_or(Value::Null),
            })
        })
        .collect()
}

/// The files a direction call for this part may write.
fn is_part_path(path: &str, part: &Part) -> bool {
    let path = stage_calls::clean_file_path(path);
    let mine = [part.scene_id.clone()];
    if !stage_calls::is_direction_path(&path, &mine) {
        return false;
    }
    match path.split('/').collect::<Vec<_>>().as_slice() {
        [.., "beats", beat, "shots", _, "shot.json"] => {
            part.beats.iter().any(|row| row.id == *beat)
        }
        _ => false,
    }
}

/// Each scene's findings, going by the shot, beat, line or scene ids they name.
/// A finding that names none goes to every scene.
fn route_findings(
    pipeline: &Value,
    scenes: &[String],
    open: &[String],
) -> Vec<(String, Vec<String>)> {
    let mut owner = BTreeMap::<String, String>::new();
    let shots = pipeline.get("shot_list").and_then(Value::as_array);
    for shot in shots.into_iter().flatten() {
        let text = |key: &str| shot.get(key).and_then(Value::as_str);
        if let (Some(id), Some(scene)) = (text("shot_id"), text("scene_id")) {
            owner.insert(id.into(), scene.into());
        }
    }
    for scene in scenes {
        owner.insert(scene.clone(), scene.clone());
        for (pointer, key) in [
            ("analysis/beats", "beat_id"),
            ("breakdown/dialogue_occurrences", "occurrence_id"),
        ] {
            let rows = pipeline
                .pointer(&format!("/scene_artifacts/{scene}/{pointer}"))
                .and_then(Value::as_array);
            for row in rows.into_iter().flatten() {
                if let Some(id) = row.get(key).and_then(Value::as_str) {
                    owner.insert(id.into(), scene.clone());
                }
            }
        }
    }
    let mut routed = vec![Vec::new(); scenes.len()];
    for line in open {
        let named = line
            .split(|ch: char| !(ch.is_alphanumeric() || ch == '_' || ch == '-'))
            .filter_map(|word| owner.get(word))
            .collect::<BTreeSet<_>>();
        for (index, scene) in scenes.iter().enumerate() {
            if named.is_empty() || named.contains(scene) {
                routed[index].push(line.clone());
            }
        }
    }
    scenes
        .iter()
        .cloned()
        .zip(routed)
        .filter(|(_, lines)| !lines.is_empty())
        .collect()
}

/// The file or field a blocker line is about, without its changing detail.
fn finding_key(line: &str) -> &str {
    line.split_once(':').map_or(line, |(key, _)| key)
}

fn may_repair(repairs: usize, told: &BTreeSet<String>, open: &[String]) -> bool {
    repairs < MAX_REPAIRS
        || (repairs < MAX_REPAIRS + MAX_UNSEEN_REPAIRS
            && open.iter().all(|line| !told.contains(finding_key(line))))
}

/// Shot ids by scene, then source line, then their place in `previous`, then
/// the order the model wrote them.
fn editorial_order(
    shots: &[Value],
    scenes: &[String],
    previous: &Value,
    written: &[&str],
) -> Vec<String> {
    let previous = previous
        .as_array()
        .map(|rows| rows.iter().filter_map(Value::as_str).collect::<Vec<_>>())
        .unwrap_or_default();
    let text = |shot: &Value, key: &str| {
        shot.get(key)
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string()
    };
    let mut sorted = shots.iter().collect::<Vec<_>>();
    sorted.sort_by_key(|shot| {
        let id = text(shot, "shot_id");
        (
            scenes
                .iter()
                .position(|scene| *scene == text(shot, "scene_id")),
            shot.get("source_start_line").and_then(Value::as_i64),
            previous
                .iter()
                .position(|item| *item == id)
                .unwrap_or(usize::MAX),
            written.iter().position(|item| *item == id),
        )
    });
    sorted
        .into_iter()
        .map(|shot| text(shot, "shot_id"))
        .filter(|id| !id.is_empty())
        .collect()
}

fn remove_shots(workspace: &Path, scene_ids: &[String]) -> Result<(), String> {
    for scene_id in scene_ids {
        let beats = workspace
            .join("artifacts/scenes")
            .join(scene_id)
            .join("beats");
        for beat in std::fs::read_dir(beats).into_iter().flatten().flatten() {
            let shots = beat.path().join("shots");
            if shots.exists() {
                std::fs::remove_dir_all(&shots).map_err(|error| error.to_string())?;
            }
        }
    }
    Ok(())
}

/// How far a run got before it stopped.
#[derive(Clone, Copy, Debug, PartialEq, Eq, PartialOrd, Ord)]
enum Done {
    Nothing,
    Story,
    Intent,
    Execution,
}

const CHECKPOINT: &str = "checkpoint.json";

/// Everything the finished stages were written from. A checkpoint made from
/// anything else must not be continued.
fn checkpoint_key(prepared: &PreparedPipeline, instruction: &str) -> Value {
    let field = |key: &str| prepared.pipeline.get(key).cloned().unwrap_or_default();
    json!({
        "source_hash": field("source_hash"),
        "contract_version": field("contract_version"),
        "target_duration_sec": field("target_duration_sec"),
        "director_profile_id": prepared.pipeline.pointer("/story_map/director_profile_id"),
        "story_scene_ids": prepared.story_scene_ids,
        "changed_scene_ids": prepared.changed_scene_ids,
        "instruction": instruction,
    })
}

fn done_name(done: Done) -> &'static str {
    match done {
        Done::Nothing => "nothing",
        Done::Story => "story",
        Done::Intent => "intent",
        Done::Execution => "execution",
    }
}

fn snapshots_root(workspace: &Path) -> PathBuf {
    workspace.join(".stage-snapshots")
}

fn snapshot_dir(workspace: &Path, done: Done) -> PathBuf {
    snapshots_root(workspace).join(done_name(done))
}

fn copy_tree(src: &Path, dst: &Path) -> Result<(), String> {
    std::fs::create_dir_all(dst).map_err(|error| error.to_string())?;
    for entry in std::fs::read_dir(src).map_err(|error| error.to_string())? {
        let entry = entry.map_err(|error| error.to_string())?;
        let target = dst.join(entry.file_name());
        if entry.path().is_dir() {
            copy_tree(&entry.path(), &target)?;
        } else {
            std::fs::copy(entry.path(), &target).map_err(|error| error.to_string())?;
        }
    }
    Ok(())
}

/// Persists the exact working products of a completed stage milestone. The
/// snapshot is written aside and renamed before the checkpoint pointer moves.
fn save_stage_snapshot(workspace: &Path, done: Done) -> Result<(), String> {
    if done == Done::Nothing {
        return Ok(());
    }
    let tmp = snapshots_root(workspace).join(format!(
        ".tmp-{}-{}",
        done_name(done),
        uuid::Uuid::new_v4().simple()
    ));
    std::fs::create_dir_all(&tmp).map_err(|error| error.to_string())?;
    for name in ["artifacts", "entities"] {
        let src = workspace.join(name);
        if src.is_dir() {
            copy_tree(&src, &tmp.join(name))?;
        }
    }
    let index = workspace.join("pipeline.json");
    if index.is_file() {
        std::fs::copy(&index, tmp.join("pipeline.json")).map_err(|error| error.to_string())?;
    }
    write_json(
        &tmp.join("manifest.json"),
        &json!({"done": done_name(done)}),
    )?;
    let target = snapshot_dir(workspace, done);
    if target.exists() {
        std::fs::remove_dir_all(&target).map_err(|error| error.to_string())?;
    }
    std::fs::rename(&tmp, &target).map_err(|error| error.to_string())
}

/// Rolls the working products back to the last committed stage milestone, so a
/// failed later stage's partial file patches never leak into a resumed run.
fn restore_stage_snapshot(workspace: &Path, done: Done) -> Result<(), String> {
    let snap = snapshot_dir(workspace, done);
    if !snap.join("manifest.json").is_file() {
        return Err(format!("missing stage snapshot for {}", done_name(done)));
    }
    for name in ["artifacts", "entities"] {
        let dst = workspace.join(name);
        if dst.exists() {
            std::fs::remove_dir_all(&dst).map_err(|error| error.to_string())?;
        }
        let src = snap.join(name);
        if src.is_dir() {
            copy_tree(&src, &dst)?;
        }
    }
    let snap_index = snap.join("pipeline.json");
    let index = workspace.join("pipeline.json");
    if snap_index.is_file() {
        std::fs::copy(&snap_index, &index).map_err(|error| error.to_string())?;
    } else if index.exists() {
        std::fs::remove_file(&index).map_err(|error| error.to_string())?;
    }
    Ok(())
}

fn read_checkpoint(workspace: &Path, key: &Value) -> Done {
    let Ok(saved) = read_json(&workspace.join(CHECKPOINT)) else {
        return Done::Nothing;
    };
    if saved.get("key") != Some(key) {
        return Done::Nothing;
    }
    let done = match saved.get("done").and_then(Value::as_str) {
        Some("story") => Done::Story,
        Some("intent") => Done::Intent,
        Some("execution") => Done::Execution,
        _ => Done::Nothing,
    };
    // A legacy or interrupted checkpoint without its committed products cannot
    // prove what state its workspace is in; start clean instead of trusting it.
    if done != Done::Nothing
        && !snapshot_dir(workspace, done)
            .join("manifest.json")
            .is_file()
    {
        return Done::Nothing;
    }
    done
}

fn write_checkpoint(workspace: &Path, key: &Value, done: Done) -> Result<(), String> {
    write_json(
        &workspace.join(CHECKPOINT),
        &json!({"key": key, "done": done_name(done)}),
    )
}

fn clear_checkpoint_artifacts(workspace: &Path) {
    let _ = std::fs::remove_file(workspace.join(CHECKPOINT));
    if snapshots_root(workspace).exists() {
        let _ = std::fs::remove_dir_all(snapshots_root(workspace));
    }
}

async fn author_episode(
    episode_id: &str,
    options: &AuthoringOptions,
    progress: BlueprintProgress<'_>,
) -> Result<Value, String> {
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let script = episode
        .value
        .pointer("/state/script_text")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    if script.trim().chars().count() < 20 {
        return Err("episode has no script_text to author".into());
    }
    let models = StageModels::resolve(&options.model)?;
    let workspace = authoring_dir().join(episode_id);
    std::fs::create_dir_all(&workspace).map_err(|error| error.to_string())?;
    std::fs::write(workspace.join("script.txt"), &script).map_err(|error| error.to_string())?;
    let existing = load_latest_pipeline(episode_id).unwrap_or(json!({}));
    let prepared = story_context::prepare(episode_id, &script, &existing, &options.prepare)?;
    let target = prepared
        .pipeline
        .get("target_duration_sec")
        .and_then(Value::as_f64)
        .unwrap_or(90.0);
    let profile = prepared
        .pipeline
        .pointer("/story_map/director_profile_id")
        .and_then(Value::as_str)
        .unwrap_or("default")
        .to_string();
    let key = checkpoint_key(&prepared, &options.instruction);
    let done = if options.resume {
        read_checkpoint(&workspace, &key)
    } else {
        Done::Nothing
    };
    if done == Done::Nothing {
        if snapshots_root(&workspace).exists() {
            std::fs::remove_dir_all(snapshots_root(&workspace))
                .map_err(|error| error.to_string())?;
        }
        write_checkpoint(&workspace, &key, done)?;
        // A reused workspace must not hand a rewritten scene its previous story.
        for scene_id in &prepared.story_scene_ids {
            let stale = workspace.join("artifacts/scenes").join(scene_id);
            if stale.exists() {
                std::fs::remove_dir_all(&stale).map_err(|error| error.to_string())?;
            }
        }
        crate::artifacts::write_workspace(&workspace, &prepared.pipeline)?;
    } else {
        restore_stage_snapshot(&workspace, done)?;
    }
    story_context::write_workspace_catalog(&workspace, episode_id, &prepared.catalog)?;

    if prepared.no_content_changes && options.instruction.is_empty() {
        report_progress(progress, "blueprint", 0.95);
        require_same_script(episode_id, &prepared.pipeline)?;
        save_pipeline(episode_id, &prepared.pipeline)?;
        let gates = run_stage_gates(episode_id)?;
        if gates
            .pointer("/story/blocking")
            .and_then(Value::as_bool)
            .unwrap_or(true)
            || gates
                .pointer("/direction/blocking")
                .and_then(Value::as_bool)
                .unwrap_or(true)
        {
            return Err("unchanged blueprint still has blocking gates".into());
        }
        clear_checkpoint_artifacts(&workspace);
        return Ok(json!({}));
    }

    let run = Blueprint {
        episode_id: episode_id.to_string(),
        script,
        workspace,
        prepared,
        target,
        profile,
        templates: crate::templates::read_template_source(&crate::templates::template_source())?,
        models,
        caller: Caller {
            episode_id: episode_id.to_string(),
            run_id: format!("blueprint_{}", uuid::Uuid::new_v4().simple()),
            job_id: progress
                .map(|(_, job_id)| job_id.to_string())
                .unwrap_or_default(),
            thinking: options
                .thinking
                .unwrap_or_else(|| film_settings::blueprint_flag("blueprint_thinking")),
            limit: std::sync::Arc::new(tokio::sync::Semaphore::new(CALLS_AT_ONCE)),
        },
    };
    let review = options.reviews();
    let mut repairs = Vec::new();
    let mut reviews = serde_json::Map::new();

    let story_wanted = !run.prepared.story_scene_ids.is_empty() || !options.instruction.is_empty();
    if done < Done::Story && story_wanted {
        report_progress(progress, "story_scenes", 0.1);
        run.author_story(&options.instruction).await?;
        if run.close_gate(Stage::Story).await? {
            repairs.push("story");
        }
        if review {
            report_progress(progress, "story_review", 0.28);
            let before = run.load()?;
            let task = with_scope(
                story_review_goal(),
                &run.prepared.story_scene_ids,
                "story review",
            );
            run.write_story(Stage::StoryReview, Kind::StoryReview, &task)
                .await?;
            if run.close_gate(Stage::StoryReview).await? {
                repairs.push("story_review");
            }
            reviews.insert(
                "story".into(),
                json!({"changed": changed_artifacts(&before, &run.load()?)}),
            );
        }
    }
    // Catches a story that was reused but no longer passes.
    let open = run.blockers(Stage::Story)?;
    if !open.is_empty() {
        return Err(format!(
            "story gate is blocking: {}",
            open.iter().take(5).cloned().collect::<Vec<_>>().join(" | ")
        ));
    }

    if done < Done::Intent {
        save_stage_snapshot(&run.workspace, Done::Story)?;
        write_checkpoint(&run.workspace, &key, Done::Story)?;
        report_progress(progress, "direction_scenes", 0.46);
        run.author_intent().await?;
        let reviewed = film_settings::blueprint_flag_or("blueprint_intent_review", true)
            && run.review_intent().await?;
        if run.close_gate(Stage::Intent).await? || reviewed {
            repairs.push("direction_intent");
        }
        save_stage_snapshot(&run.workspace, Done::Intent)?;
        write_checkpoint(&run.workspace, &key, Done::Intent)?;
    }

    let targets = run.target_shots(&run.load()?);
    if targets.is_empty() {
        return Err("direction produced no shots".into());
    }
    if done < Done::Execution {
        report_progress(progress, "direction_execution", 0.64);
        run.write_execution(&direction_execution_goal_scoped(&run.profile), &targets)
            .await?;
        if run.close_gate(Stage::Execution).await? {
            repairs.push("direction_execution");
        }
        save_stage_snapshot(&run.workspace, Done::Execution)?;
        write_checkpoint(&run.workspace, &key, Done::Execution)?;
    }

    if review {
        report_progress(progress, "direction_review", 0.82);
        let before = run.load()?;
        let craft = crate::craft_lint::lint_craft(&before, true);
        let task = format!(
            "{}\n\n{}",
            direction_review_goal(),
            crate::craft_lint::craft_summary(&craft, 12)
        );
        let users = targets
            .chunks(SHOTS_PER_REVIEW)
            .map(|batch| run.shot_message(&task, &before, batch))
            .collect::<Result<Vec<_>, _>>()?;
        let replies = run
            .ask_all(Stage::DirectionReview, Kind::DirectionReview, users)
            .await?;
        let mut pipeline = run.load()?;
        for (batch, reply) in targets.chunks(SHOTS_PER_REVIEW).zip(replies) {
            stage_calls::apply_shots(&mut pipeline, &reply?, batch);
        }
        crate::artifacts::write_workspace(&run.workspace, &pipeline)?;
        if run.close_gate(Stage::DirectionReview).await? {
            repairs.push("direction_review");
        }
        let after = run.load()?;
        reviews.insert(
            "direction".into(),
            json!({
                "changed": changed_artifacts(&before, &after),
                "craft_before": craft.score(),
                "craft_after": crate::craft_lint::lint_craft(&after, true).score(),
            }),
        );
    }

    let mut pipeline = run.load()?;
    report_progress(progress, "blueprint", 0.95);
    normalize_entity_ownership(&mut pipeline, episode_id, &run.prepared.catalog);
    compile_spatial(&mut pipeline)?;
    require_same_script(episode_id, &pipeline)?;
    save_pipeline(episode_id, &pipeline)?;
    crate::library::ensure_production(episode_id)?;
    mark_awaiting_blueprint(episode_id)?;
    let gates = run_stage_gates(episode_id)?;
    let story_blocking = gates
        .pointer("/story/blocking")
        .and_then(Value::as_bool)
        .unwrap_or(true);
    let direction_blocking = gates
        .pointer("/direction/blocking")
        .and_then(Value::as_bool)
        .unwrap_or(true);
    if story_blocking || direction_blocking {
        let blocking_summary = |stage: &str| {
            let rows = gates
                .pointer(&format!("/{stage}/findings"))
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default();
            let blocking = rows
                .iter()
                .filter(|row| row.get("blocking").and_then(Value::as_bool) == Some(true))
                .map(|row| {
                    format!(
                        "{}: {}",
                        row.get("field_path").and_then(Value::as_str).unwrap_or(""),
                        row.get("problem").and_then(Value::as_str).unwrap_or("")
                    )
                })
                .collect::<Vec<_>>();
            format!(
                "{} blocking [{}]",
                blocking.len(),
                blocking
                    .iter()
                    .take(5)
                    .cloned()
                    .collect::<Vec<_>>()
                    .join(" | ")
            )
        };
        return Err(format!(
            "authored blueprint is blocked: story={}; direction={}",
            blocking_summary("story"),
            blocking_summary("direction")
        ));
    }
    clear_checkpoint_artifacts(&run.workspace);
    Ok(json!({"repair_turns": repairs, "reviews": reviews}))
}

fn apply_source_lock(pipeline: &mut Value, lock: &Value) {
    for key in [
        "schema_version",
        "contract_version",
        "script_id",
        "source_hash",
        "target_duration_sec",
        "speech_chars_per_sec",
        "scene_index",
    ] {
        if let Some(value) = lock.get(key) {
            pipeline[key] = value.clone();
        }
    }
}
pub fn model_label(model_ref: &str) -> Result<String, String> {
    let (provider_id, model_id) = llm::model_identity(model_ref)?;
    Ok(format!("{provider_id}/{model_id}"))
}

/// Settings key that pins the model for one blueprint stage.
pub fn stage_model_key(stage: &str) -> &'static str {
    match stage {
        "story" => "story_llm",
        "direction_intent" | "direction_execution" => "direction_llm",
        _ => "review_llm",
    }
}

/// Model ref for one blueprint stage: the stage setting when pinned, otherwise
/// the run (series) model; empty means the default create model.
pub fn stage_model_ref(stage: &str, run_model: &str) -> String {
    let pinned = film_settings::blueprint_stage_model(stage_model_key(stage));
    if pinned.is_empty() {
        run_model.trim().to_string()
    } else {
        pinned
    }
}

pub fn stage_model_label(stage: &str, run_model: &str) -> Result<String, String> {
    model_label(&stage_model_ref(stage, run_model))
}

struct StageModels([(Stage, String); 6]);

impl StageModels {
    fn resolve(run_model: &str) -> Result<Self, String> {
        let pick = |stage: Stage| {
            stage_model_label(stage.key(), run_model)
                .map(|model| (stage, model))
                .map_err(|error| format!("{} model: {error}", stage.key()))
        };
        Ok(Self([
            pick(Stage::Story)?,
            pick(Stage::StoryReview)?,
            pick(Stage::Intent)?,
            pick(Stage::IntentReview)?,
            pick(Stage::Execution)?,
            pick(Stage::DirectionReview)?,
        ]))
    }

    fn of(&self, stage: Stage) -> &str {
        self.0
            .iter()
            .find(|(key, _)| *key == stage)
            .map(|(_, model)| model.as_str())
            .unwrap_or("")
    }
}

/// A scene without staging positions cannot be directed.
fn unstaged_scenes(workspace: &std::path::Path, scene_ids: &[String]) -> Vec<String> {
    scene_ids
        .iter()
        .filter(|id| {
            let path = workspace.join(format!("artifacts/scenes/{id}/staging.json"));
            read_json(&path).ok().is_none_or(|staging| {
                !staging["positions"].is_array()
            })
        })
        .map(|id| {
            format!(
                "scene {id}: write artifacts/scenes/{id}/staging.json with the positions everyone starts from and the moves"
            )
        })
        .collect()
}

/// The blocking findings of the story gate; empty when the stage may move on.
fn story_gate_blockers(
    workspace: &std::path::Path,
    script: &str,
    episode_id: &str,
    catalog: &Value,
    source_lock: &Value,
) -> Result<Vec<String>, String> {
    crate::artifacts::resolve_occurrence_speakers(workspace)?;
    crate::world_sets::overlay_workspace(workspace)?;
    let mut story_pipeline = crate::artifacts::load_workspace(workspace)?;
    apply_source_lock(&mut story_pipeline, source_lock);
    normalize_entity_ownership(&mut story_pipeline, episode_id, catalog);
    let story_gate = run_story_gate(&StoryGateRequest {
        pipeline: story_pipeline,
        source_text: script.to_string(),
        catalog: StoryCatalog::from_value(catalog),
        episode_id: episode_id.into(),
    });
    Ok(blocker_lines(&story_gate.findings, &[]))
}

fn direction_gate_blockers(
    workspace: &std::path::Path,
    script: &str,
    execution: bool,
    source_lock: &Value,
) -> Result<Vec<String>, String> {
    crate::world_sets::overlay_workspace(workspace)?;
    let mut pipeline = crate::artifacts::load_workspace(workspace)?;
    apply_source_lock(&mut pipeline, source_lock);
    if !execution {
        let dropped = crate::settle::settle(&mut pipeline, script);
        if !dropped.is_empty() {
            let _ = logs::append(json!({
                "kind": "gate",
                "operation": "blueprint",
                "step": "direction_intent",
                "gate": "unregistered_props_removed",
                "status": "completed",
                "episode_id": workspace.file_name().and_then(|name| name.to_str()),
                "prop_ids": dropped,
            }));
        }
    }
    compile_spatial(&mut pipeline)?;
    crate::artifacts::write_workspace(workspace, &pipeline)?;
    let gate = if execution {
        run_direction_gate(&pipeline, script)
    } else {
        run_direction_intent_gate(&pipeline, script)
    };
    let shots = pipeline
        .get("shot_list")
        .and_then(Value::as_array)
        .map(Vec::as_slice)
        .unwrap_or_default();
    Ok(blocker_lines(&gate.findings, shots))
}

/// One line per blocking finding, naming shots by id rather than list position.
fn blocker_lines(findings: &[GateFinding], shots: &[Value]) -> Vec<String> {
    findings
        .iter()
        .filter(|finding| finding.blocking)
        .map(|finding| {
            let mut path = finding.field_path.clone();
            if let Some((index, rest)) = path
                .strip_prefix("shot_list[")
                .and_then(|tail| tail.split_once(']'))
            {
                if let Some(id) = index
                    .parse::<usize>()
                    .ok()
                    .and_then(|index| shots.get(index))
                    .and_then(|shot| shot.get("shot_id"))
                    .and_then(Value::as_str)
                {
                    path = format!("{id}{rest}");
                }
            }
            if finding.file.ends_with(".json")
                && finding.file != "pipeline.json"
                && !finding.file.contains("{{")
            {
                path = format!("{} {path}", finding.file);
            }
            format!(
                "{path}: {} (expected: {})",
                finding.problem, finding.expected
            )
        })
        .collect()
}

/// How many story, scene, entity and shot records a turn added, removed or edited.
fn changed_artifacts(before: &Value, after: &Value) -> usize {
    fn records(pipeline: &Value) -> std::collections::BTreeMap<String, Value> {
        let mut out = std::collections::BTreeMap::new();
        if let Some(story) = pipeline.get("story_map") {
            out.insert("story".into(), story.clone());
        }
        if let Some(scenes) = pipeline.get("scene_artifacts").and_then(Value::as_object) {
            for (id, scene) in scenes {
                out.insert(format!("scene:{id}"), scene.clone());
            }
        }
        for (collection, key) in [
            ("characters", "character_id"),
            ("locations", "location_id"),
            ("props", "prop_id"),
        ] {
            let rows = pipeline.pointer(&format!("/entity_registry/{collection}"));
            for row in rows.and_then(Value::as_array).into_iter().flatten() {
                let id = row.get(key).and_then(Value::as_str).unwrap_or("");
                out.insert(format!("{collection}:{id}"), row.clone());
            }
        }
        let shots = pipeline.get("shot_list").and_then(Value::as_array);
        for shot in shots.into_iter().flatten() {
            let mut shot = shot.clone();
            if let Some(fields) = shot.as_object_mut() {
                for computed in ["spatial", "blocking", "spatial_compile_error"] {
                    fields.remove(computed);
                }
            }
            let id = shot.get("shot_id").and_then(Value::as_str).unwrap_or("");
            out.insert(format!("shot:{id}"), shot);
        }
        out
    }
    let (before, after) = (records(before), records(after));
    let removed = before
        .keys()
        .filter(|key| !after.contains_key(*key))
        .count();
    let changed = after
        .iter()
        .filter(|(key, value)| before.get(*key) != Some(value))
        .count();
    removed + changed
}

/// A result authored from a script that has since been edited is stale.
fn require_same_script(episode_id: &str, pipeline: &Value) -> Result<(), String> {
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let script = episode
        .value
        .pointer("/state/script_text")
        .and_then(Value::as_str)
        .unwrap_or("");
    if pipeline.get("source_hash").and_then(Value::as_str) != Some(&sha256_hex(script.as_bytes())) {
        return Err("剧本在解析过程中被修改，本次结果未保存，请重新解析".into());
    }
    Ok(())
}

fn scope_rule(scene_ids: &[String], stage: &str) -> String {
    if scene_ids.is_empty() {
        return String::new();
    }
    format!(" Your writable scene scope for this {stage} turn is exactly: {}. Do not edit or delete artifacts/shots under any other scene.", scene_ids.join(", "))
}

fn with_scope(mut goal: String, scene_ids: &[String], stage: &str) -> String {
    goal.push_str(&scope_rule(scene_ids, stage));
    goal
}

/// The ids a catalog collection holds, or with `nested`, the ids of its looks.
fn catalog_ids<'a>(
    catalog: &'a Value,
    collection: &str,
    nested: Option<&'a str>,
) -> impl Iterator<Item = &'a str> {
    let id_key = match (collection, nested) {
        (_, Some(_)) => "look_id",
        ("characters", _) => "character_id",
        ("locations", _) => "location_id",
        _ => "prop_id",
    };
    catalog
        .get(collection)
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .flat_map(move |row| match nested {
            Some(key) => row
                .get(key)
                .and_then(Value::as_array)
                .map(Vec::as_slice)
                .unwrap_or_default(),
            None => std::slice::from_ref(row),
        })
        .filter_map(move |row| row.get(id_key).or_else(|| row.get("id"))?.as_str())
}

/// Keeping a catalog id is what says an entity is reused.
fn decide(row: &mut Value, existing_key: &str, reused: Option<&str>) {
    let written = row.get("decision").and_then(Value::as_str);
    if written.is_some_and(|decision| !decision.is_empty()) || !row.is_object() {
        return;
    }
    match reused {
        Some(id) => {
            row["decision"] = json!("reuse");
            row[existing_key] = json!(id);
        }
        None => row["decision"] = json!("create"),
    }
}

fn normalize_entity_ownership(pipeline: &mut Value, episode_id: &str, catalog: &Value) {
    let Some(registry) = pipeline
        .get_mut("entity_registry")
        .and_then(Value::as_object_mut)
    else {
        return;
    };
    for (collection, id_key, existing_key) in [
        ("characters", "character_id", "existing_character_id"),
        ("locations", "location_id", "existing_location_id"),
        ("props", "prop_id", "existing_prop_id"),
    ] {
        let Some(rows) = registry.get_mut(collection).and_then(Value::as_array_mut) else {
            continue;
        };
        for row in rows {
            let id = row.get(id_key).and_then(Value::as_str).unwrap_or("");
            let reused = catalog_ids(catalog, collection, None).find(|known| *known == id);
            decide(row, existing_key, reused);
            if row
                .get("decision")
                .and_then(Value::as_str)
                .unwrap_or("create")
                == "reuse"
            {
                let existing = row.get(existing_key).and_then(Value::as_str).unwrap_or("");
                if let Some(source) =
                    catalog
                        .get(collection)
                        .and_then(Value::as_array)
                        .and_then(|catalog_rows| {
                            catalog_rows.iter().find(|candidate| {
                                candidate
                                    .get(id_key)
                                    .or_else(|| candidate.get("id"))
                                    .and_then(Value::as_str)
                                    == Some(existing)
                            })
                        })
                {
                    row["scope"] = source.get("scope").cloned().unwrap_or(json!("episode"));
                    row["owner_episode_id"] =
                        source.get("owner_episode_id").cloned().unwrap_or(json!(""));
                }
            } else {
                row["scope"] = json!("episode");
                row["owner_episode_id"] = json!(episode_id);
            }
            if let Some(looks) = row.get_mut("looks").and_then(Value::as_array_mut) {
                for look in looks {
                    let id = look
                        .get("look_id")
                        .or_else(|| look.get("id"))
                        .and_then(Value::as_str)
                        .unwrap_or("");
                    let reused =
                        catalog_ids(catalog, collection, Some("looks")).find(|known| *known == id);
                    decide(look, "existing_look_id", reused);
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
                        let source = catalog.get(collection).and_then(Value::as_array).and_then(
                            |entities| {
                                entities
                                    .iter()
                                    .filter_map(|entity| {
                                        entity.get("looks").and_then(Value::as_array)
                                    })
                                    .flatten()
                                    .find(|candidate| {
                                        candidate
                                            .get("look_id")
                                            .or_else(|| candidate.get("id"))
                                            .and_then(Value::as_str)
                                            == Some(existing)
                                    })
                            },
                        );
                        look["scope"] = source
                            .and_then(|source| source.get("scope"))
                            .cloned()
                            .unwrap_or(json!("episode"));
                        look["owner_episode_id"] = source
                            .and_then(|source| source.get("owner_episode_id"))
                            .cloned()
                            .unwrap_or(json!(""));
                    } else {
                        look["scope"] = json!("episode");
                        look["owner_episode_id"] = json!(episode_id);
                    }
                }
            }
        }
    }
}

pub fn store_script(episode_id: &str, script: &str) -> Result<(), String> {
    let mut episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    if !episode
        .value
        .get("state")
        .map(Value::is_object)
        .unwrap_or(false)
    {
        episode.value["state"] = json!({});
    }
    episode.value["state"]["script_text"] = json!(script);
    write_json(&episode.path, &episode.value)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parallel_batches_share_ordered_handoffs_without_future_execution_prose() {
        let pipe = json!({"shot_list":[
            {"shot_id":"A","excerpt":"递钥匙","prop_transfer":{"from":"a","to":"b","prop_id":"key"}},
            {"shot_id":"B","start_visual":"小满握拳","transition_in":{"handoff":"左拳露出红绳"},"end_visual":"后来才出现的信"},
            {"shot_id":"C","excerpt":"离开"}
        ]});
        let review = continuity_cut(&pipe, &[]);
        assert_eq!(review.lines().count(), 2);
        assert!(review.contains("左拳露出红绳"));
        assert!(!review.contains("递钥匙"));
        let execution = continuity_cut(&pipe, &["A".into()]);
        assert_eq!(execution.lines().count(), 3);
        assert!(execution.lines().next().unwrap().contains("prop_transfer"));
        assert!(execution.contains("左拳露出红绳"));
        assert!(execution.contains("start_visual=小满握拳"));
        assert!(!execution.contains("后来才出现的信"));
        let after = continuity_cut(&pipe, &["C".into()]);
        assert!(after.contains("end_visual=后来才出现的信"));
        assert!(!after.contains("小满握拳"));
    }

    #[test]
    fn part_coverage_uses_only_writable_shots_and_supports_multi_beat_files() {
        let part = Part {
            scene_id: "S1".into(),
            index: 0,
            beats: ["B1", "B2"]
                .into_iter()
                .map(|id| crate::episode_plan::Beat {
                    id: id.into(),
                    kind: "action".into(),
                    lines: (1, 2),
                    seconds: 3.0,
                })
                .collect(),
        };
        let mut reply = json!({"files":[
            {"path":"artifacts/scenes/S1/beats/B1/shots/X/shot.json","content":{}},
            {"path":"artifacts/scenes/S2/beats/B2/shots/Y/shot.json","content":{}}
        ]});
        assert_eq!(missing_beats(&part, &reply), ["B2"]);
        reply["files"][0]["content"]["source_beat_ids"] = json!(["B1", "B2"]);
        assert!(missing_beats(&part, &reply).is_empty());
    }

    #[test]
    fn a_checkpoint_resumes_only_committed_snapshots_and_rolls_back_dirty_work() {
        let dir = std::env::temp_dir().join(format!("checkpoint-{}", uuid::Uuid::new_v4()));
        std::fs::create_dir_all(dir.join("artifacts")).unwrap();
        std::fs::write(dir.join("artifacts/state.json"), "clean").unwrap();
        write_json(&dir.join("pipeline.json"), &json!({"clean": true})).unwrap();
        let key = json!({"source_hash": "a", "instruction": ""});
        assert_eq!(read_checkpoint(&dir, &key), Done::Nothing);

        // A pointer without its committed snapshot is never trusted.
        write_checkpoint(&dir, &key, Done::Intent).unwrap();
        assert_eq!(read_checkpoint(&dir, &key), Done::Nothing);

        save_stage_snapshot(&dir, Done::Execution).unwrap();
        write_checkpoint(&dir, &key, Done::Execution).unwrap();
        assert_eq!(read_checkpoint(&dir, &key), Done::Execution);

        // Simulate a later review stage mutating files before failing.
        std::fs::write(dir.join("artifacts/state.json"), "dirty review patch").unwrap();
        write_json(&dir.join("artifacts/extra.json"), &json!({"bad": 1})).unwrap();
        write_json(&dir.join("pipeline.json"), &json!({"clean": false})).unwrap();
        restore_stage_snapshot(&dir, read_checkpoint(&dir, &key)).unwrap();
        assert_eq!(
            std::fs::read_to_string(dir.join("artifacts/state.json")).unwrap(),
            "clean"
        );
        assert!(!dir.join("artifacts/extra.json").exists());
        assert_eq!(
            read_json(&dir.join("pipeline.json")).unwrap(),
            json!({"clean": true})
        );

        let edited = json!({"source_hash": "b", "instruction": ""});
        assert_eq!(read_checkpoint(&dir, &edited), Done::Nothing);
        clear_checkpoint_artifacts(&dir);
        assert!(!dir.join(CHECKPOINT).exists());
        assert!(!snapshots_root(&dir).exists());
        std::fs::remove_dir_all(dir).unwrap();
    }

    #[test]
    fn nonstandard_shot_paths_recover_beats_from_line_ranges_and_never_collide() {
        let part = Part {
            scene_id: "S1".into(),
            index: 0,
            beats: [("S1_B001", 1, 5), ("S1_B002", 6, 10)]
                .into_iter()
                .map(|(id, a, b)| crate::episode_plan::Beat {
                    id: id.into(),
                    kind: "action".into(),
                    lines: (a, b),
                    seconds: 5.0,
                })
                .collect(),
        };
        let mut reply = json!({"files":[
            {"path":"artifacts/scenes/S1/shots/take_a.json","content":{"shot_size":"wide","source_start_line":2,"source_end_line":3}},
            {"path":"artifacts/scenes/S1/shots/take_a.json","content":{"shot_size":"close","source_start_line":8,"source_end_line":9}}
        ]});
        normalize_part_reply(&part, &mut reply);
        assert!(missing_beats(&part, &reply).is_empty());
        let paths: Vec<&str> = reply["files"]
            .as_array()
            .unwrap()
            .iter()
            .map(|f| f["path"].as_str().unwrap())
            .collect();
        assert_ne!(paths[0], paths[1]);
        assert!(paths.iter().all(|p| is_part_path(p, &part)));
        assert_eq!(
            reply["files"][0]["content"]["source_beat_ids"],
            json!(["S1_B001"])
        );
        assert_eq!(
            reply["files"][1]["content"]["source_beat_ids"],
            json!(["S1_B002"])
        );
    }

    #[test]
    fn multi_beat_ids_survive_and_nested_shot_arrays_expand() {
        let part = Part {
            scene_id: "S1".into(),
            index: 0,
            beats: [("S1_B001", 1, 5), ("S1_B002", 6, 10)]
                .into_iter()
                .map(|(id, a, b)| crate::episode_plan::Beat {
                    id: id.into(),
                    kind: "action".into(),
                    lines: (a, b),
                    seconds: 5.0,
                })
                .collect(),
        };
        let mut reply = json!({"files":[
            {"path":"artifacts/scenes/S1/custom/take.json",
             "content":{"shot_size":"wide","source_beat_ids":["S1_B001","S1_B002"],"source_start_line":1,"source_end_line":10}},
            {"path":"artifacts/scenes/S1/beats/S1_B002/shots.json",
             "content":{"shots":[
                {"shot_size":"close","source_start_line":6,"source_end_line":7},
                {"shot_size":"close","source_start_line":8,"source_end_line":9}
             ]}}
        ]});
        normalize_part_reply(&part, &mut reply);
        assert_eq!(reply["files"].as_array().unwrap().len(), 3);
        assert_eq!(
            reply["files"][0]["content"]["source_beat_ids"],
            json!(["S1_B001", "S1_B002"])
        );
        assert!(missing_beats(&part, &reply).is_empty());
        let paths: Vec<&str> = reply["files"]
            .as_array()
            .unwrap()
            .iter()
            .map(|f| f["path"].as_str().unwrap())
            .collect();
        assert!(paths.iter().all(|p| is_part_path(p, &part)));
        assert_eq!(
            paths
                .iter()
                .collect::<std::collections::BTreeSet<_>>()
                .len(),
            3
        );

        let mut malformed = json!({"files":[
            {"path":"artifacts/scenes/S1/beats/S1_B001/shots/SH01/shot.json",
             "content":{"shots":[],"source_beat_ids":["S1_B001"]}}
        ]});
        normalize_part_reply(&part, &mut malformed);
        assert_eq!(malformed["files"].as_array().unwrap().len(), 0);
        assert_eq!(missing_beats(&part, &malformed), vec!["S1_B001", "S1_B002"]);
    }

    #[test]
    fn placeholder_shot_paths_are_recovered_from_real_source_beat_ids() {
        let part = Part {
            scene_id: "S1".into(),
            index: 0,
            beats: ["S1_B001", "S1_B002"]
                .into_iter()
                .map(|id| crate::episode_plan::Beat {
                    id: id.into(),
                    kind: "action".into(),
                    lines: (1, 2),
                    seconds: 3.0,
                })
                .collect(),
        };
        let mut reply = json!({"files":[
            {"path":"./artifacts/scenes/S1/beats/<beat_id>/shots/<unique_shot_id>/shot.json",
             "content":{"source_beat_ids":["S1_B001"]}},
            {"path":"wrong/place/shot.json",
             "content":{"source_beat_ids":["S1_B002"]}}
        ]});
        normalize_part_reply(&part, &mut reply);
        assert!(missing_beats(&part, &reply).is_empty());
        assert_eq!(
            reply["files"][0]["path"],
            "artifacts/scenes/S1/beats/S1_B001/shots/S1_shot_001/shot.json"
        );
        assert_eq!(
            reply["files"][1]["path"],
            "artifacts/scenes/S1/beats/S1_B002/shots/S1_shot_002/shot.json"
        );
        // Gate repair applies the same paths.
        let mut count = 0;
        stage_calls::number_shots(&mut reply, "S1", &mut count);
        for file in reply["files"].as_array().unwrap() {
            assert!(is_part_path(file["path"].as_str().unwrap(), &part));
        }
    }

    #[test]
    fn review_findings_become_repair_lines_for_shots_that_exist() {
        let pipeline = json!({"shot_list": [{"shot_id": "S001_SH01", "scene_id": "S001"}]});
        let reply = json!({"findings": [
            {"shot_id": "S001_SH01", "problem": "the umbrella is missing", "fix": "name it in prop_ids"},
            {"shot_id": "S009_SH09", "problem": "no such shot"},
            {"shot_id": "S001_SH01", "problem": "  "}
        ]});
        let lines = review_findings(&pipeline, &reply);
        assert_eq!(
            lines,
            ["S001_SH01: the umbrella is missing (fix: name it in prop_ids)"]
        );
        assert_eq!(
            route_findings(&pipeline, &["S001".into()], &lines),
            [("S001".to_string(), lines)]
        );
    }

    #[test]
    fn a_catalog_id_means_the_entity_is_reused() {
        let catalog = json!({"characters": [{
            "character_id": "chr_old", "scope": "series",
            "looks": [{"look_id": "clk_old", "scope": "series"}]
        }]});
        let mut pipeline = json!({"entity_registry": {"characters": [
            {"character_id": "chr_old", "looks": [{"look_id": "clk_old"}, {"look_id": "clk_new"}]},
            {"character_id": "chr_new"}
        ]}});
        normalize_entity_ownership(&mut pipeline, "ep1", &catalog);
        let rows = &pipeline["entity_registry"]["characters"];
        assert_eq!(rows[0]["decision"], "reuse");
        assert_eq!(rows[0]["existing_character_id"], "chr_old");
        assert_eq!(rows[0]["scope"], "series");
        assert_eq!(rows[0]["looks"][0]["existing_look_id"], "clk_old");
        assert_eq!(rows[0]["looks"][1]["decision"], "create");
        assert_eq!(rows[1]["decision"], "create");
        assert_eq!(rows[1]["owner_episode_id"], "ep1");
    }

    #[test]
    fn completed_execution_without_prompt_fields_is_blocked_by_gate() {
        let temp = tempfile::tempdir().expect("temp workspace");
        let workspace = temp.path();
        let mut pipeline = json!({
            "schema_version":"t1", "contract_version":"t1:spatial-v2",
            "script_id":"script_test", "source_hash":"hash", "target_duration_sec":10,
            "scene_index":[{"scene_id":"S001","source_start_line":1,"source_end_line":1}],
            "scene_artifacts":{"S001":{
                "breakdown":{"scene_id":"S001","source_start_line":1,"source_end_line":1},
                "analysis":{"beats":[{"beat_id":"B001","beat_type":"hook","source_start_line":1,"source_end_line":1}]}
            }},
            "scene_spaces":[{
                "space_id":"sp_room","location_id":"loc_room","units":"m","up_axis":"z",
                "anchors":[
                    {"anchor_id":"cam","kind":"camera_station","position":{"x":0.0,"y":-3.0,"z":1.5}},
                    {"anchor_id":"target","kind":"camera_target","position":{"x":0.0,"y":0.0,"z":1.0}}
                ]
            }],
            "shot_list":[{
                "shot_id":"SH001","scene_id":"S001","source_beat_ids":["B001"],
                "shot_size":"empty","shot_function":"hook","duration_sec":10,"source_start_line":1,"source_end_line":1,
                "excerpt":"opening","dialogue_lines":[],"cast_bindings":[],"prop_ids":[],
                "spatial_intent":{"space_id":"sp_room","camera_station_id":"cam","camera_target_id":"target"},
                "transition_in":{"kind":"hard_cut","continuity":"narrative"},"control_mode":"reference"
            }]
        });
        crate::artifacts::write_workspace(workspace, &pipeline).expect("write intent");
        let rejected = direction_gate_blockers(workspace, "opening", true, &pipeline)
            .expect("gate runs")
            .join(" | ");
        assert!(rejected.contains("SH001.start_visual"), "{rejected}");

        pipeline["shot_list"][0]["start_visual"] = json!("空实验室");
        pipeline["shot_list"][0]["end_visual"] = json!("门口亮起");
        pipeline["shot_list"][0]["video_prompt"] = json!("门口灯光逐渐亮起");
        pipeline["shot_list"][0]["audio_prompt"] = json!("");
        crate::artifacts::write_workspace(workspace, &pipeline).expect("write execution");
        let open = direction_gate_blockers(workspace, "opening", true, &pipeline).expect("gate");
        assert!(open.is_empty(), "complete execution passes: {open:?}");
    }

    #[test]
    fn review_changes_are_counted_without_computed_geometry() {
        let before = json!({
            "shot_list": [{"shot_id": "S1", "video_prompt": "a"}, {"shot_id": "S2"}],
            "entity_registry": {"characters": [{"character_id": "c1", "name": "Lin"}]}
        });
        let mut after = before.clone();
        after["shot_list"][0]["spatial"] = json!({"camera": 1});
        assert_eq!(changed_artifacts(&before, &after), 0);
        after["shot_list"][0]["video_prompt"] = json!("b");
        after["shot_list"].as_array_mut().unwrap().pop();
        assert_eq!(changed_artifacts(&before, &after), 2);
    }

    #[test]
    fn a_repair_keeps_the_order_of_shots_it_did_not_touch() {
        let shot = |id: &str, line: i64| json!({"shot_id": id, "scene_id": "S1", "source_start_line": line});
        let shots = [shot("A", 3), shot("B", 3), shot("C", 3), shot("D", 1)];
        let scenes = ["S1".to_string()];
        assert_eq!(
            editorial_order(&shots, &scenes, &Value::Null, &["C", "A", "B", "D"]),
            ["D", "C", "A", "B"]
        );
        // Only A was patched; B and C must not jump ahead of it.
        assert_eq!(
            editorial_order(&shots, &scenes, &json!(["D", "A", "B", "C"]), &["A"]),
            ["D", "A", "B", "C"]
        );
    }

    #[test]
    fn findings_reach_only_the_scenes_they_name() {
        let pipeline = json!({
            "shot_list": [{"shot_id": "S001_SH01", "scene_id": "S001"}, {"shot_id": "S002_SH01", "scene_id": "S002"}],
            "scene_artifacts": {"S002": {"breakdown": {"dialogue_occurrences": [{"occurrence_id": "D7"}]}}}
        });
        let scenes = ["S001".to_string(), "S002".to_string()];
        let open = [
            "S001_SH01.duration_sec: too short".to_string(),
            "shot_list.dialogue_lines: story dialogue occurrence D7 is not covered".to_string(),
            "shot_list: too many shots".to_string(),
        ];
        let routed = route_findings(&pipeline, &scenes, &open);
        assert_eq!(routed[0].1, [open[0].clone(), open[2].clone()]);
        assert_eq!(routed[1].1, [open[1].clone(), open[2].clone()]);
    }

    #[test]
    fn only_unseen_findings_earn_repairs_past_the_limit() {
        let open = ["S1_SH02.transition_in.motivation: a changes".to_string()];
        let none = BTreeSet::new();
        let seen = BTreeSet::from(["S1_SH02.transition_in.motivation".to_string()]);
        assert!(may_repair(0, &seen, &open));
        assert!(!may_repair(MAX_REPAIRS, &seen, &open));
        assert!(may_repair(MAX_REPAIRS, &none, &open));
        assert!(!may_repair(MAX_REPAIRS + MAX_UNSEEN_REPAIRS, &none, &open));
    }
}
