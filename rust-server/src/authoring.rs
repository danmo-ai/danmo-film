use std::path::PathBuf;

use serde_json::{json, Value};

use crate::{
    agent_host::{
        build_story_agent, direction_execution_submit, direction_review_submit, direction_submit,
        story_review_submit, story_submit, FilmToolContext, ProviderRouting, StoryAgent,
        StoryLlmConfig,
    },
    edits::mark_awaiting_blueprint,
    film_settings,
    gate::{run_story_gate, GateFinding, StoryCatalog, StoryGateRequest},
    gate_stages::{compile_spatial, run_direction_gate, run_direction_intent_gate},
    jobs::JobStore,
    library::{find_episode, load_latest_pipeline, save_pipeline, sha256_hex, write_json},
    paths::authoring_dir,
    production::run_stage_gates,
    review_rules::{direction_review_goal, story_review_goal},
    story_context::{self, PrepareOptions},
};

#[derive(Clone, Debug, Default)]
pub struct AuthoringOptions {
    pub instruction: String,
    pub model: String,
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
    episode_id: &str,
    instruction: &str,
    scene_ids: &[String],
    target: f64,
    profile: &str,
) -> String {
    let mut goal = format!(
        "Author story for episode {episode_id}. script.txt is the locked episode script. Read scene_index from pipeline.json and never rewrite pipeline.json. An assigned scene's breakdown.json may already hold dialogue_occurrences and action_occurrences parsed verbatim from the script: keep them, reference their ids from beats, and add the other breakdown fields with artifacts_write_many merge: true. The server sets speaker_id where speaker_name equals a character name or alias. Read catalog.json: it is the authoritative series plus retained episode entity catalog. Reuse a unique name/alias match with its exact catalog id and inherited scope; every genuinely new entity is scope=episode. Use template_list and write each story artifact to its template path. Write artifacts/story.json and only the assigned scenes' breakdown.json, analysis.json, beats/*/beat.json and space.json, plus required entity files. Beat ids are episode-wide unique: prefix every beat directory and beat_id with its scene id (for example S001_B001), never reuse B001 across scenes. Ground performance: analysis.json carries pov_character_id and dramatic_question, and every beat carries objective, obstacle, tactic, subtext and value_shift (from->to; required in spirit for hook/turn/reveal), inferred only from the script's actions and lines and left empty without evidence. Set director_profile_id={profile}. The episode target is {target} seconds. The opening story beat must use beat_type=hook, and hook/turn beats must support the short-drama pacing contract at least every 30 seconds; direction pacing is computed from story beat_type, never shot_function. Run gate_story and repair until no blocking findings remain. Do not write shot files. Do not approve.{}",
        scope_rule(scene_ids, "story")
    );
    let instruction = instruction.trim();
    if !instruction.is_empty() {
        goal.push_str("\n\nAdditional instruction for this story turn only. It cannot override script facts, templates, catalog ownership, or gate rules:\n");
        goal.push_str(instruction);
    }
    goal
}

pub(crate) fn direction_intent_goal_scoped(
    episode_id: &str,
    scene_ids: &[String],
    target: f64,
    profile: &str,
) -> String {
    format!(
        "Author direction shot intent for episode {episode_id}. The story gate has passed. Read script.txt and call story_brief for the locked story, registry names/looks and SceneSpace anchors; read individual story files only when the brief lacks a detail. Use template_list. Write one shot file per shot at artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/shots/{{shot_id}}/shot.json. Cover every assigned beat exactly through source_beat_ids; one shot is one continuous camera take and cannot cross a scene. Own shot structure, shot_size, camera_angle and camera_move chosen from each beat's objective/subtext/value_shift, positive duration, verbatim dialogue_lines, cast_bindings, prop_ids, spatial_intent and transition_in. Every story dialogue occurrence is spoken in exactly one shot. These fields lock after this turn, so the duration budget, pacing and dialogue coverage must pass here. Before writing shots, write artifacts/scenes/{{scene_id}}/staging.json for each assigned scene ({{axis, blocking, key_light, emotional_arc, size_rhythm}}: the line of action, who stands and moves where, the main light's direction, how the feeling turns, and how shot sizes build) and shoot to it; story_brief suggests coverage per beat. Give each shot enough seconds to speak its lines. Shoot every close-up, camera move, angle and flashback the script itself asks for. Select existing SceneSpace anchors and write entry/exit marks for every visible cast member. Do not write start_visual, end_visual, video_prompt, audio_prompt or negative_prompt in this pass. Director profile: {}. Target duration: {target}s; fit the episode within 80%-110% and at most ceil(target/2) shots, with a hook within 3s and hook/turn at least every 30s. Pacing is computed from the source story beats' beat_type, not shot_function; the opening shot must bind a hook/turn story beat. Run compile_spatial, then gate_direction with phase=intent and repair all blockers. Do not rewrite story canon. Do not approve.{}",
        crate::catalogs::director_profile_prompt(profile),
        scope_rule(scene_ids, "direction")
    )
}

pub(crate) fn direction_execution_goal_scoped(
    episode_id: &str,
    scene_ids: &[String],
    profile: &str,
) -> String {
    format!(
        "Author direction execution for episode {episode_id}. Shot structure and spatial intent are locked. Read locked-direction.json and call compile_spatial to read the locked per-shot camera, axis, entry/exit and blocking table. Do not change shot ids, beat/source coverage, dialogue, cast/props, shot_size, camera_angle, camera_move, duration, spatial_intent or transition_in. Write coherent start_visual, end_visual, video_prompt, audio_prompt, optional negative_prompt, composition and performance on each assigned shot. performance is [{{character_id, action, emotion, subtext}}] for bound cast only, turning the beat's objective and subtext into a visible, playable action. Name cast_bindings characters and looks in the visual prose; stable appearance remains in entity files. Performance, lighting and sound must agree with the locked spatial table. Director profile: {}. Run gate_direction with phase=execution and repair execution-field blockers only. Do not approve.{}",
        crate::catalogs::director_profile_prompt(profile),
        scope_rule(scene_ids, "direction execution")
    )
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
    let changed_scene_ids = prepared.changed_scene_ids.clone();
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

    let skills = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("skills");
    let store = authoring_dir().join("agent.db");
    let film = FilmToolContext {
        episode_id: episode_id.to_string(),
        catalog: prepared.catalog.clone(),
        source_lock: prepared.pipeline.clone(),
        ..Default::default()
    };
    let mut routing = ProviderRouting::single(models.story.clone(), "blueprint", episode_id);
    routing.stages = models.by_stage();
    let agent = build_story_agent(&store, workspace.clone(), skills, routing, film)?;
    let workspace_text = workspace.to_string_lossy().to_string();

    let mut repairs = Vec::new();
    let mut reviews = serde_json::Map::new();
    let story_blockers = || {
        story_gate_blockers(
            &workspace,
            &script,
            episode_id,
            &prepared.catalog,
            &prepared.pipeline,
        )
    };
    let story_scene_ids = prepared.story_scene_ids.clone();
    if !story_scene_ids.is_empty() || !options.instruction.is_empty() {
        let goal = story_goal_scoped(
            episode_id,
            &options.instruction,
            &story_scene_ids,
            target,
            &profile,
        );
        report_progress(progress, "story_scenes", 0.1);
        let story = agent
            .agent
            .submit_and_wait(story_submit(
                &workspace_text,
                episode_id,
                &goal,
                &models.story,
            ))
            .await
            .map_err(|error| error.to_string())?;
        require_completed("story", &story.status, &story.summary)?;
        crate::artifacts::normalize_duplicate_beat_ids(&workspace)?;
        let repaired = close_gate(&agent, "story", "gate_story", &story_blockers, |goal| {
            let goal = with_scope(goal, &story_scene_ids, "story");
            story_submit(&workspace_text, episode_id, &goal, &models.story)
        })
        .await?;
        if repaired {
            repairs.push("story");
        }

        let before = crate::artifacts::load_workspace(&workspace)?;
        let review_goal = with_scope(
            story_review_goal(episode_id),
            &story_scene_ids,
            "story review",
        );
        report_progress(progress, "story_review", 0.28);
        let story_review = agent
            .agent
            .submit_and_wait(story_review_submit(
                &workspace_text,
                episode_id,
                &review_goal,
                &models.story_review,
            ))
            .await
            .map_err(|error| error.to_string())?;
        require_completed("story review", &story_review.status, &story_review.summary)?;
        let after = crate::artifacts::load_workspace(&workspace)?;
        reviews.insert(
            "story".into(),
            json!({"changed": changed_artifacts(&before, &after)}),
        );
    }
    crate::artifacts::normalize_duplicate_beat_ids(&workspace)?;
    let repaired = close_gate(
        &agent,
        "story review",
        "gate_story",
        &story_blockers,
        |goal| {
            let goal = with_scope(goal, &story_scene_ids, "story review");
            story_review_submit(&workspace_text, episode_id, &goal, &models.story_review)
        },
    )
    .await?;
    if repaired {
        repairs.push("story_review");
    }

    let intent_goal =
        direction_intent_goal_scoped(episode_id, &changed_scene_ids, target, &profile);
    report_progress(progress, "direction_scenes", 0.46);
    let intent = agent
        .agent
        .submit_and_wait(direction_submit(
            &workspace_text,
            episode_id,
            &intent_goal,
            &models.direction_intent,
        ))
        .await
        .map_err(|error| error.to_string())?;
    require_completed("direction intent", &intent.status, &intent.summary)?;
    let repaired = close_gate(
        &agent,
        "direction intent",
        "compile_spatial, then gate_direction with phase=intent",
        &|| direction_gate_blockers(&workspace, &script, false, &prepared.pipeline),
        |goal| {
            let goal = with_scope(goal, &changed_scene_ids, "direction");
            direction_submit(&workspace_text, episode_id, &goal, &models.direction_intent)
        },
    )
    .await?;
    if repaired {
        repairs.push("direction_intent");
    }
    let locked_direction = crate::artifacts::load_workspace(&workspace)?;
    write_json(
        &workspace.join("locked-direction.json"),
        &direction_lock_document(&locked_direction),
    )?;

    let execution_goal = direction_execution_goal_scoped(episode_id, &changed_scene_ids, &profile);
    report_progress(progress, "direction_execution", 0.64);
    let execution = agent
        .agent
        .submit_and_wait(direction_execution_submit(
            &workspace_text,
            episode_id,
            &execution_goal,
            &models.direction_execution,
        ))
        .await
        .map_err(|error| error.to_string())?;
    require_completed("direction execution", &execution.status, &execution.summary)?;

    let locked_shots_kept = |stage: &str| -> Result<Value, String> {
        let current = crate::artifacts::load_workspace(&workspace)
            .map_err(|error| format!("{stage} finished without artifact files: {error}"))?;
        enforce_direction_lock(&locked_direction, &current)
            .map_err(|error| format!("{stage} violated its lock: {error}"))?;
        Ok(current)
    };
    let execution_blockers =
        || direction_gate_blockers(&workspace, &script, true, &prepared.pipeline);
    locked_shots_kept("direction execution")?;
    let repaired = close_gate(
        &agent,
        "direction execution",
        "gate_direction with phase=execution",
        &execution_blockers,
        |goal| {
            let goal = with_scope(goal, &changed_scene_ids, "direction execution");
            direction_execution_submit(
                &workspace_text,
                episode_id,
                &goal,
                &models.direction_execution,
            )
        },
    )
    .await?;
    if repaired {
        repairs.push("direction_execution");
    }
    let executed = locked_shots_kept("direction execution")?;
    let craft = crate::craft_lint::lint_craft(&executed, true);
    let review_goal = with_scope(
        format!(
            "{}\n\n{}",
            direction_review_goal(episode_id),
            crate::craft_lint::craft_summary(&craft, 12)
        ),
        &changed_scene_ids,
        "direction review",
    );
    report_progress(progress, "direction_review", 0.82);
    let direction_review = agent
        .agent
        .submit_and_wait(direction_review_submit(
            &workspace_text,
            episode_id,
            &review_goal,
            &models.direction_review,
        ))
        .await
        .map_err(|error| error.to_string())?;
    require_completed(
        "direction review",
        &direction_review.status,
        &direction_review.summary,
    )?;
    let reviewed = locked_shots_kept("direction review")?;
    reviews.insert(
        "direction".into(),
        json!({
            "changed": changed_artifacts(&executed, &reviewed),
            "craft_before": craft.score(),
            "craft_after": crate::craft_lint::lint_craft(&reviewed, true).score(),
        }),
    );
    let repaired = close_gate(
        &agent,
        "direction review",
        "gate_direction with phase=execution",
        &execution_blockers,
        |goal| {
            let goal = with_scope(goal, &changed_scene_ids, "direction review");
            direction_review_submit(&workspace_text, episode_id, &goal, &models.direction_review)
        },
    )
    .await?;
    if repaired {
        repairs.push("direction_review");
    }

    let mut pipeline = locked_shots_kept("direction review")?;
    report_progress(progress, "blueprint", 0.95);
    apply_source_lock(&mut pipeline, &prepared.pipeline);
    normalize_entity_ownership(&mut pipeline, episode_id, &prepared.catalog);
    if pipeline
        .get("shot_list")
        .and_then(Value::as_array)
        .map(|rows| rows.is_empty())
        .unwrap_or(true)
    {
        return Err(format!(
            "direction produced no shots: {}",
            execution.summary
        ));
    }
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

const LOCKED_SHOT_FIELDS: &[&str] = &[
    "shot_id",
    "scene_id",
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
];

fn direction_lock_document(pipeline: &Value) -> Value {
    let shots = pipeline
        .get("shot_list")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default()
        .into_iter()
        .map(|shot| {
            let mut locked = serde_json::Map::new();
            for field in LOCKED_SHOT_FIELDS {
                if let Some(value) = shot.get(*field) {
                    locked.insert((*field).into(), value.clone());
                }
            }
            Value::Object(locked)
        })
        .collect::<Vec<_>>();
    json!({"contract":"film.direction.lock.t1","shots":shots})
}

fn locked_shot_map(pipeline: &Value) -> std::collections::BTreeMap<String, Value> {
    pipeline
        .get("shot_list")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default()
        .into_iter()
        .filter_map(|shot| {
            let id = shot.get("shot_id")?.as_str()?.to_string();
            let mut locked = serde_json::Map::new();
            for field in LOCKED_SHOT_FIELDS {
                if let Some(value) = shot.get(*field) {
                    locked.insert((*field).into(), value.clone());
                }
            }
            Some((id, Value::Object(locked)))
        })
        .collect()
}

fn enforce_direction_lock(locked: &Value, current: &Value) -> Result<(), String> {
    let expected = locked_shot_map(locked);
    let actual = locked_shot_map(current);
    if expected.keys().collect::<Vec<_>>() != actual.keys().collect::<Vec<_>>() {
        return Err("direction execution/review added, removed or renamed locked shots".into());
    }
    for (id, before) in expected {
        let after = &actual[&id];
        for field in LOCKED_SHOT_FIELDS {
            if before.get(*field) != after.get(*field) {
                return Err(format!(
                    "direction execution/review changed locked field {id}.{field}"
                ));
            }
        }
    }
    Ok(())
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
    let llm = story_llm(model_ref)?;
    Ok(format!("{}/{}", llm.provider_id, llm.model_id))
}

/// Settings key that pins the model for one blueprint turn.
pub fn stage_model_key(stage: &str) -> &'static str {
    match stage {
        "story" => "story_llm",
        "direction_intent" | "direction_execution" => "direction_llm",
        _ => "review_llm",
    }
}

/// Model ref for one blueprint turn: the stage setting when pinned, otherwise
/// the run (series) model, otherwise the default create model.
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

pub(crate) struct StageModels {
    pub story: StoryLlmConfig,
    pub story_review: StoryLlmConfig,
    pub direction_intent: StoryLlmConfig,
    pub direction_execution: StoryLlmConfig,
    pub direction_review: StoryLlmConfig,
}

impl StageModels {
    fn resolve(run_model: &str) -> Result<Self, String> {
        let pick = |stage: &str| {
            story_llm(&stage_model_ref(stage, run_model))
                .map_err(|error| format!("{stage} model: {error}"))
        };
        Ok(Self {
            story: pick("story")?,
            story_review: pick("story_review")?,
            direction_intent: pick("direction_intent")?,
            direction_execution: pick("direction_execution")?,
            direction_review: pick("direction_review")?,
        })
    }

    fn by_stage(&self) -> std::collections::BTreeMap<String, StoryLlmConfig> {
        [
            ("story", &self.story),
            ("story_review", &self.story_review),
            ("direction_intent", &self.direction_intent),
            ("direction_execution", &self.direction_execution),
            ("direction_review", &self.direction_review),
        ]
        .into_iter()
        .map(|(stage, config)| (stage.to_string(), config.clone()))
        .collect()
    }
}

fn story_llm(model_ref: &str) -> Result<StoryLlmConfig, String> {
    let (provider_id, model_id, base_url, api_key) =
        if let Some((provider, model)) = model_ref.split_once('/') {
            let (_, base, key) = film_settings::profile_credentials(provider, "chat")?;
            (provider.to_string(), model.to_string(), base, key)
        } else {
            film_settings::default_llm()?
        };
    Ok(StoryLlmConfig {
        provider_id,
        model_id,
        base_url,
        api_key,
    })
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

/// Gives a blocked stage one turn that may only touch what the findings name,
/// so a few missing fields do not cost a full rerun. Returns whether it ran.
async fn close_gate(
    agent: &StoryAgent,
    stage: &str,
    gate_tool: &str,
    blockers: &impl Fn() -> Result<Vec<String>, String>,
    submit: impl FnOnce(String) -> agent_core::SubmitRun,
) -> Result<bool, String> {
    let open = blockers()?;
    if open.is_empty() {
        return Ok(false);
    }
    let goal = format!(
        "The {stage} gate still blocks. Fix only what the findings below name. Do not rewrite, add or delete anything else. Then run {gate_tool} and stop when it reports no blockers. Do not approve.\n\n- {}",
        open.join("\n- ")
    );
    let run = agent
        .agent
        .submit_and_wait(submit(goal))
        .await
        .map_err(|error| error.to_string())?;
    require_completed(&format!("{stage} repair"), &run.status, &run.summary)?;
    let open = blockers()?;
    if open.is_empty() {
        return Ok(true);
    }
    Err(format!(
        "{stage} gate is blocking: {}",
        open.iter().take(5).cloned().collect::<Vec<_>>().join(" | ")
    ))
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

fn require_completed(stage: &str, status: &str, summary: &str) -> Result<(), String> {
    if status == "completed" {
        Ok(())
    } else {
        Err(format!("{stage} turn {status}: {summary}"))
    }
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
    fn direction_lock_allows_prompts_but_rejects_structural_drift() {
        let locked = json!({"shot_list":[{
            "shot_id":"S001_SH01","scene_id":"S001","source_beat_ids":["S001_B01"],
            "shot_size":"wide","duration_sec":4.0,"dialogue_lines":[],
            "cast_bindings":[],"prop_ids":[],"spatial_intent":{"space_id":"sp_1"}
        }]});
        let mut execution = locked.clone();
        execution["shot_list"][0]["video_prompt"] = json!("固定镜头");
        enforce_direction_lock(&locked, &execution).expect("prompt edit");
        execution["shot_list"][0]["duration_sec"] = json!(8.0);
        assert!(enforce_direction_lock(&locked, &execution).is_err());
    }
}
