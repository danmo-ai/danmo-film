use std::path::{Path, PathBuf};

use std::collections::BTreeSet;

use serde_json::{json, Value};

use crate::{
    edits::mark_awaiting_blueprint,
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
    let mut goal = format!(
        "Author the story artifacts for this episode in one reply: artifacts/story.json; for every writable scene breakdown.json, analysis.json, space.json and beats/*/beat.json; and every entity, look, location and prop file it needs. Set director_profile_id={profile}. The episode target is {target} seconds. The opening story beat must use beat_type=hook, and hook/turn beats must support the short-drama pacing contract at least every 30 seconds; direction pacing is computed from story beat_type, never shot_function. Do not write shot files.{}",
        scope_rule(scene_ids, "story")
    );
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
        "Author the direction shot intent for this episode in one reply: a staging.json and the shot.json files of every writable scene. The story gate has passed. Cover every beat exactly through source_beat_ids. Shot ids are unique across the episode: prefix each with its scene id (e.g. S001_SH01). Director profile: {}. Target duration: {target}s; fit the episode within 80%-110% and at most ceil(target/2) shots, with a hook within 3s and hook/turn at least every 30s. Pacing is computed from the source story beats' beat_type, not shot_function; the opening shot must bind a hook/turn story beat. Do not rewrite story canon.{}",
        crate::catalogs::director_profile_prompt(profile),
        scope_rule(scene_ids, "direction")
    )
}

pub(crate) fn direction_execution_goal_scoped(profile: &str) -> String {
    format!(
        "Write the execution fields of the listed shots. Their structure, camera, blocking and timing are locked and compiled. Director profile: {}.",
        crate::catalogs::director_profile_prompt(profile),
    )
}

/// Shots per execution call; the calls run side by side.
const SHOTS_PER_CALL: usize = 6;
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
    Execution,
    DirectionReview,
}

impl Stage {
    fn key(self) -> &'static str {
        match self {
            Stage::Story => "story",
            Stage::StoryReview => "story_review",
            Stage::Intent => "direction_intent",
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
            .ask(stage.key(), model, &kind.system(&self.templates), user)
            .await
    }

    fn script_block(&self) -> String {
        block("Script (line numbers)", stage_calls::numbered(&self.script))
    }

    fn story_context(&self) -> String {
        let scene_index = self
            .prepared
            .pipeline
            .get("scene_index")
            .cloned()
            .unwrap_or_default();
        format!(
            "{}{}{}{}",
            self.script_block(),
            block("Scene index (locked)", scene_index),
            block("Catalog", &self.prepared.catalog),
            block(
                "Current story files",
                stage_calls::files_listing(&self.workspace, |path| {
                    stage_calls::is_story_path(path, &[])
                })
            )
        )
    }

    async fn write_story(&self, stage: Stage, kind: Kind, task: &str) -> Result<(), String> {
        let user = format!("{}{}", block("Task", task), self.story_context());
        let reply = self.ask(stage, kind, &user).await?;
        let scope = &self.prepared.story_scene_ids;
        let applied = stage_calls::apply_files(&self.workspace, &reply, |path| {
            stage_calls::is_story_path(path, scope)
        })?;
        self.note_rejected(stage, &applied.rejected);
        crate::artifacts::normalize_duplicate_beat_ids(&self.workspace)?;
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
        }
        Ok(brief)
    }

    fn spaces(&self, scene_ids: &[String]) -> String {
        stage_calls::files_listing(&self.workspace, |path| {
            scene_ids
                .iter()
                .any(|id| path == format!("artifacts/scenes/{id}/space.json"))
        })
    }

    async fn write_intent(&self, task: &str, repairing: bool) -> Result<(), String> {
        let scenes = self.direction_scenes();
        let mut user = format!(
            "{}{}{}{}",
            block("Task", task),
            self.script_block(),
            block("Story brief", self.brief(&scenes)?),
            block("SceneSpace", self.spaces(&scenes)),
        );
        if repairing {
            user.push_str(&block(
                "Current direction files",
                stage_calls::files_listing(&self.workspace, |path| {
                    stage_calls::is_direction_path(path, &scenes)
                }),
            ));
        }
        let reply = self.ask(Stage::Intent, Kind::Intent, &user).await?;
        if !repairing {
            remove_shots(&self.workspace, &scenes)?;
        }
        let mut reply = reply;
        stage_calls::drop_execution_fields(&mut reply);
        let applied = stage_calls::apply_files(&self.workspace, &reply, |path| {
            // A blocked repair may need a camera station the scene lacks.
            stage_calls::is_direction_path(path, &scenes)
                || (repairing
                    && path.ends_with("/space.json")
                    && stage_calls::is_story_path(path, &scenes))
        })?;
        self.note_rejected(Stage::Intent, &applied.rejected);
        self.order_shots(&applied.written, repairing)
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
        let sequence = shots
            .iter()
            .map(|shot| {
                format!(
                    "{} {} {} {}",
                    text(shot, "shot_id"),
                    text(shot, "shot_size"),
                    text(shot, "camera_move"),
                    text(shot, "excerpt")
                )
            })
            .collect::<Vec<_>>()
            .join("\n");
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
                let reply = caller.ask(stage, &model, &system, &user).await?;
                Ok::<_, String>((batch, reply))
            });
        }
        while let Some(done) = calls.join_next().await {
            let (batch, reply) = done.map_err(|error| error.to_string())??;
            stage_calls::apply_shots(&mut pipeline, &reply, &batch);
        }
        crate::artifacts::write_workspace(&self.workspace, &pipeline)
    }

    fn blockers(&self, stage: Stage) -> Result<Vec<String>, String> {
        let source = &self.prepared.pipeline;
        match stage {
            Stage::Story | Stage::StoryReview => story_gate_blockers(
                &self.workspace,
                &self.script,
                &self.episode_id,
                &self.prepared.catalog,
                source,
            ),
            Stage::Intent => direction_gate_blockers(&self.workspace, &self.script, false, source),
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
            let open = self.blockers(stage)?;
            self.log_gate(stage, open.len());
            if open.is_empty() {
                return Ok(repairs > 0);
            }
            if !may_repair(repairs, &told, &open) {
                return Err(format!(
                    "{} gate is blocking: {}",
                    stage.key().replace('_', " "),
                    open.iter().take(5).cloned().collect::<Vec<_>>().join(" | ")
                ));
            }
            repairs += 1;
            told.extend(open.iter().map(|line| finding_key(line).to_string()));
            let task = format!(
                "The gate still blocks. Fix only what these findings name and return only what you change. Do not rewrite, add or delete anything else.\n\n- {}",
                open.join("\n- ")
            );
            let repaired = match stage {
                Stage::Story | Stage::StoryReview => {
                    let kind = if stage == Stage::Story {
                        Kind::Story
                    } else {
                        Kind::StoryReview
                    };
                    self.write_story(stage, kind, &task).await
                }
                Stage::Intent => self.write_intent(&task, true).await,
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
            scenes.iter().position(|scene| *scene == text(shot, "scene_id")),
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
    // A reused workspace must not hand a rewritten scene its previous story.
    for scene_id in &prepared.story_scene_ids {
        let stale = workspace.join("artifacts/scenes").join(scene_id);
        if stale.exists() {
            std::fs::remove_dir_all(&stale).map_err(|error| error.to_string())?;
        }
    }
    crate::artifacts::write_workspace(&workspace, &prepared.pipeline)?;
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
        },
    };
    let review = options.reviews();
    let mut repairs = Vec::new();
    let mut reviews = serde_json::Map::new();

    if !run.prepared.story_scene_ids.is_empty() || !options.instruction.is_empty() {
        report_progress(progress, "story_scenes", 0.1);
        let task = story_goal_scoped(
            &options.instruction,
            &run.prepared.story_scene_ids,
            run.target,
            &run.profile,
        );
        run.write_story(Stage::Story, Kind::Story, &task).await?;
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

    report_progress(progress, "direction_scenes", 0.46);
    let task =
        direction_intent_goal_scoped(&run.prepared.changed_scene_ids, run.target, &run.profile);
    run.write_intent(&task, false).await?;
    if run.close_gate(Stage::Intent).await? {
        repairs.push("direction_intent");
    }

    report_progress(progress, "direction_execution", 0.64);
    let targets = run.target_shots(&run.load()?);
    if targets.is_empty() {
        return Err("direction produced no shots".into());
    }
    run.write_execution(&direction_execution_goal_scoped(&run.profile), &targets)
        .await?;
    if run.close_gate(Stage::Execution).await? {
        repairs.push("direction_execution");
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
        let user = run.shot_message(&task, &before, &targets)?;
        let reply = run
            .ask(Stage::DirectionReview, Kind::DirectionReview, &user)
            .await?;
        let mut pipeline = run.load()?;
        stage_calls::apply_shots(&mut pipeline, &reply, &targets);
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
        return Err(format!(
            "authored blueprint is blocked: story={} findings, direction={} findings",
            gates
                .pointer("/story/findings")
                .and_then(Value::as_array)
                .map(|rows| rows.len())
                .unwrap_or(0),
            gates
                .pointer("/direction/findings")
                .and_then(Value::as_array)
                .map(|rows| rows.len())
                .unwrap_or(0)
        ));
    }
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

struct StageModels([(Stage, String); 5]);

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

/// The blocking findings of the story gate; empty when the stage may move on.
fn story_gate_blockers(
    workspace: &std::path::Path,
    script: &str,
    episode_id: &str,
    catalog: &Value,
    source_lock: &Value,
) -> Result<Vec<String>, String> {
    crate::artifacts::resolve_occurrence_speakers(workspace)?;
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
    let mut pipeline = crate::artifacts::load_workspace(workspace)?;
    apply_source_lock(&mut pipeline, source_lock);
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
            if finding.file.ends_with(".json") && finding.file != "pipeline.json" {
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
    fn completed_execution_without_prompt_fields_is_blocked_by_gate() {
        let temp = tempfile::tempdir().expect("temp workspace");
        let workspace = temp.path();
        let mut pipeline = json!({
            "schema_version":"t1", "contract_version":"t1:spatial-v1",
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
