use std::path::PathBuf;

use serde_json::{json, Value};

use crate::{
    agent_host::{
        build_story_agent, direction_review_submit, direction_submit, story_review_submit,
        story_submit, StoryLlmConfig,
    },
    edits::mark_awaiting_blueprint,
    film_settings,
    gate::{run_story_gate, StoryCatalog, StoryGateRequest},
    gate_stages::compile_spatial,
    jobs::JobStore,
    library::{find_episode, load_latest_pipeline, save_pipeline, sha256_hex, write_json},
    paths::workspace_dir,
    production::run_stage_gates,
    review_rules::{direction_review_goal, story_review_goal},
};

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

pub async fn run_now_with_instruction(
    episode_id: &str,
    force: bool,
    instruction: &str,
) -> Result<(), String> {
    run_blueprint(episode_id, force, instruction).await
}

pub async fn run_blueprint_job(
    jobs: JobStore,
    job_id: String,
    episode_id: String,
    force: bool,
    instruction: String,
) {
    let result = run_blueprint(&episode_id, force, &instruction).await;
    match result {
        Ok(()) => jobs.finish(&job_id, "completed", ""),
        Err(error) => jobs.finish(&job_id, "failed", &error),
    }
}

async fn run_blueprint(episode_id: &str, force: bool, instruction: &str) -> Result<(), String> {
    if !force && has_shots(episode_id) {
        let gates = run_stage_gates(episode_id)?;
        let direction_blocking = gates
            .pointer("/direction/blocking")
            .and_then(Value::as_bool)
            .unwrap_or(true);
        if direction_blocking && !has_shots(episode_id) {
            return Err("direction gate is blocking".into());
        }
        return Ok(());
    }
    author_episode(episode_id, instruction).await
}

pub fn story_goal(episode_id: &str, instruction: &str) -> String {
    let mut goal = format!(
        "Author story for episode {episode_id}. In this session workspace, script.txt is a copy of the episode script saved in episode.json state.script_text. Read scene_index from pipeline.json. Do not rewrite pipeline.json. Use template.list to get the templates. Write each story artifact to its template path: artifacts/story.json, artifacts/scenes/{{scene_id}}/breakdown.json, artifacts/scenes/{{scene_id}}/analysis.json, artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json, artifacts/scenes/{{scene_id}}/space.json, and entities/characters, entities/character-looks, entities/locations, entities/location-looks, entities/props. Run gate.story and repair until the story gate has no blocking findings. Do not write shot files. Do not approve."
    );
    let instruction = instruction.trim();
    if !instruction.is_empty() {
        goal.push_str("\n\nAdditional instruction for this story turn only. It cannot override script facts, templates, or gate rules:\n");
        goal.push_str(instruction);
    }
    goal
}

pub fn direction_goal(episode_id: &str) -> String {
    format!(
        "Author direction for episode {episode_id}. The story gate has passed. Read script.txt and the story artifact files in this session workspace. Use template.list to get the templates. Write one shot file per shot at artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/shots/{{shot_id}}/shot.json. Place each shot under the beat it covers. Put this shot's dialogue_lines, cast_bindings, start_visual, end_visual, video_prompt, audio_prompt, and negative_prompt on that shot file. Run compile.spatial, then gate.direction, and repair until the direction gate has no blocking findings. Do not rewrite story canon. Do not approve."
    )
}

async fn author_episode(episode_id: &str, instruction: &str) -> Result<(), String> {
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let script = episode
        .value
        .pointer("/state/script_text")
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim()
        .to_string();
    if script.chars().count() < 20 {
        return Err("episode has no script_text to author".into());
    }
    let (profile_id, model_id, base_url, api_key) = film_settings::default_llm()?;
    let workspace = workspace_dir().join("route-t").join(episode_id);
    std::fs::create_dir_all(&workspace).map_err(|error| error.to_string())?;
    std::fs::write(workspace.join("script.txt"), &script).map_err(|error| error.to_string())?;
    let existing = load_latest_pipeline(episode_id).unwrap_or(json!({}));
    if existing.get("script_id").is_some() || existing.get("scene_index").is_some() {
        crate::artifacts::write_workspace(&workspace, &existing)?;
    }
    let skills = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("skills");
    let store = workspace_dir().join("route-t").join("agent.db");
    let llm = StoryLlmConfig {
        provider_id: profile_id,
        model_id,
        base_url,
        api_key,
    };
    let agent = build_story_agent(&store, workspace.clone(), skills, llm.clone())?;
    let workspace_text = workspace.to_string_lossy().to_string();
    let story_goal = story_goal(episode_id, instruction);
    let story = agent
        .agent
        .submit_and_wait(story_submit(&workspace_text, episode_id, &story_goal, &llm))
        .await
        .map_err(|error| error.to_string())?;
    require_completed("story", &story.status, &story.summary)?;
    require_story_gate(&workspace, &script, episode_id)?;
    let story_review_goal = story_review_goal(episode_id);
    let story_review = agent
        .agent
        .submit_and_wait(story_review_submit(
            &workspace_text,
            episode_id,
            &story_review_goal,
            &llm,
        ))
        .await
        .map_err(|error| error.to_string())?;
    require_completed("story review", &story_review.status, &story_review.summary)?;
    require_story_gate(&workspace, &script, episode_id)?;
    let direction_goal = direction_goal(episode_id);
    let direction = agent
        .agent
        .submit_and_wait(direction_submit(
            &workspace_text,
            episode_id,
            &direction_goal,
            &llm,
        ))
        .await
        .map_err(|error| error.to_string())?;
    require_completed("direction", &direction.status, &direction.summary)?;
    let direction_review_goal = direction_review_goal(episode_id);
    let direction_review = agent
        .agent
        .submit_and_wait(direction_review_submit(
            &workspace_text,
            episode_id,
            &direction_review_goal,
            &llm,
        ))
        .await
        .map_err(|error| error.to_string())?;
    require_completed(
        "direction review",
        &direction_review.status,
        &direction_review.summary,
    )?;
    let mut pipeline = crate::artifacts::load_workspace(&workspace).map_err(|error| {
        format!(
            "direction review finished without artifact files: {error}; {}",
            direction_review.summary
        )
    })?;
    ensure_identity(&mut pipeline, &script);
    if pipeline
        .get("shot_list")
        .and_then(Value::as_array)
        .map(|rows| rows.is_empty())
        .unwrap_or(true)
    {
        return Err(format!(
            "direction produced no shots: {}",
            direction.summary
        ));
    }
    compile_spatial(&mut pipeline)?;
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
            "authored blueprint is blocked: story={}, direction={}",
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
    Ok(())
}

fn require_story_gate(
    workspace: &std::path::Path,
    script: &str,
    episode_id: &str,
) -> Result<(), String> {
    let story_pipeline = crate::artifacts::load_workspace(workspace)?;
    let story_gate = run_story_gate(&StoryGateRequest {
        pipeline: story_pipeline,
        source_text: script.to_string(),
        catalog: StoryCatalog::default(),
        episode_id: episode_id.into(),
    });
    if story_gate.blocking {
        return Err(format!(
            "story gate is blocking: {} findings",
            story_gate.findings.len()
        ));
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

fn ensure_identity(pipeline: &mut Value, script: &str) {
    if pipeline
        .get("script_id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .is_empty()
    {
        let hash = sha256_hex(script.as_bytes());
        pipeline["script_id"] = json!(format!("script_{}", &hash[..12]));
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
