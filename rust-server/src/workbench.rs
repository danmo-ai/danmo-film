use serde_json::{json, Value};

use crate::{
    agent_host::{
        direction_tool_grants, story_tool_grants, BLUEPRINT_MAX_STEPS, BLUEPRINT_SYSTEM_PROMPT,
    },
    assets, authoring,
    library::{find_episode, fold_jsonl, now_stamp, read_json, write_json},
    llm, logs,
    paths::{library_root, workspace_dir},
    production::pipeline_response,
    review_rules::{direction_review_goal, story_review_goal},
};

pub fn process_preview(body: &Value) -> Result<Value, String> {
    let episode_id = body
        .get("long_video_episode_id")
        .or_else(|| body.get("episode_id"))
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim()
        .to_string();
    let mut script = body
        .get("script_text")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    if script.trim().is_empty() && !episode_id.is_empty() {
        script = find_episode(&episode_id)?
            .and_then(|episode| {
                episode
                    .value
                    .pointer("/state/script_text")
                    .and_then(Value::as_str)
                    .map(str::to_string)
            })
            .unwrap_or_default();
    }
    if script.trim().is_empty() {
        return Err("script_text required".into());
    }
    let options = authoring::AuthoringOptions::from_body(body);
    let model = authoring::model_label(&options.model)?;
    let goal_episode = if episode_id.is_empty() {
        "this episode".to_string()
    } else {
        episode_id.clone()
    };
    let instruction = body
        .get("instruction")
        .and_then(Value::as_str)
        .unwrap_or("");
    let target = options.prepare.target_duration_sec.unwrap_or(90.0);
    let profile = options
        .prepare
        .director_profile_id
        .as_deref()
        .unwrap_or("default");
    let mut turns = blueprint_turns(&goal_episode, instruction, target, profile);
    for turn in &mut turns {
        let stage = turn["stage"].as_str().unwrap_or("").to_string();
        turn["model"] = json!(authoring::stage_model_label(&stage, &options.model)?);
    }
    let calls: Vec<Value> = turns
        .iter()
        .map(|turn| {
            json!({
                "id": turn["id"],
                "stage": turn["stage"],
                "label": turn["label"],
                "model": turn["model"],
                "system": BLUEPRINT_SYSTEM_PROMPT,
                "user": turn["goal"],
                "maxCalls": 1,
            })
        })
        .collect();
    let rate = crate::speech::configured_rate(&episode_id);
    let estimate = crate::script_scan::estimate(&script, rate);
    let excerpt: String = script.chars().take(240).collect();
    Ok(json!({
        "contractVersion": "film-run-preview-v3",
        "kind": "blueprint",
        "sourceHash": crate::library::sha256_hex(script.as_bytes()),
        "model": model,
        "episodeId": episode_id,
        "estimate": {
            "totalSec": estimate.total().round(),
            "dialogueSec": estimate.dialogue_sec.round(),
            "actionSec": estimate.action_sec.round(),
            "targetSec": target,
            "charsPerSec": rate,
        },
        "warnings": duration_warning(estimate.total(), target, rate),
        "script": {
            "chars": script.chars().count(),
            "excerpt": excerpt,
        },
        "turns": turns,
        "blocks": [
            {
                "id": "script",
                "label": "Script",
                "source": "script",
                "content": script,
                "bytes": script.len(),
            }
        ],
        "calls": calls,
        "policy": {
            "minCalls": 5,
            "maxCalls": 5,
            "turns": 5,
            "maxStepsPerTurn": BLUEPRINT_MAX_STEPS,
            "repairInLoop": true,
            "allowRepair": true,
            "maxRepairs": 0,
            "noAutoCommit": true,
        },
    }))
}

/// Said before any model call when the script and the target clearly disagree.
fn duration_warning(estimated: f64, target: f64, rate: f64) -> Vec<String> {
    let gap = (estimated - target) / target.max(1.0);
    if gap.abs() <= 0.15 {
        return Vec::new();
    }
    let (direction, advice) = if gap > 0.0 {
        ("长", "提高目标时长、删减剧本或拆成两集")
    } else {
        ("短", "降低目标时长或补充剧情")
    };
    vec![format!(
        "按对白每秒 {rate} 字、动作每个 2.5 秒估算，剧本约 {estimated:.0} 秒，比目标 {target:.0} 秒{direction} {:.0}%。建议{advice}。",
        gap.abs() * 100.0
    )]
}

fn blueprint_turns(episode_id: &str, instruction: &str, target: f64, profile: &str) -> Vec<Value> {
    vec![
        json!({
            "id": "story",
            "stage": "story",
            "label": "Story turn",
            "skill": "film-story",
            "tools": story_tool_grants(),
            "goal": authoring::story_goal_scoped(episode_id, instruction, &[], target, profile),
            "maxSteps": BLUEPRINT_MAX_STEPS,
        }),
        json!({
            "id": "story_review",
            "stage": "story_review",
            "label": "Story review turn",
            "skill": "film-story",
            "tools": story_tool_grants(),
            "goal": story_review_goal(episode_id),
            "maxSteps": BLUEPRINT_MAX_STEPS,
        }),
        json!({
            "id": "direction_intent",
            "stage": "direction_intent",
            "label": "Direction shot intent turn",
            "skill": "film-direction",
            "tools": direction_tool_grants(),
            "goal": authoring::direction_intent_goal_scoped(episode_id, &[], target, profile),
            "maxSteps": BLUEPRINT_MAX_STEPS,
        }),
        json!({
            "id": "direction_execution",
            "stage": "direction_execution",
            "label": "Direction execution turn",
            "skill": "film-direction",
            "tools": direction_tool_grants(),
            "goal": authoring::direction_execution_goal_scoped(episode_id, &[], profile),
            "maxSteps": BLUEPRINT_MAX_STEPS,
        }),
        json!({
            "id": "direction_review",
            "stage": "direction_review",
            "label": "Direction review turn",
            "skill": "film-direction",
            "tools": direction_tool_grants(),
            "goal": direction_review_goal(episode_id),
            "maxSteps": BLUEPRINT_MAX_STEPS,
        }),
    ]
}

pub async fn process_episode(body: &Value) -> Result<Value, String> {
    let episode_id = body
        .get("long_video_episode_id")
        .or_else(|| body.get("episode_id"))
        .and_then(Value::as_str)
        .unwrap_or("");
    if episode_id.is_empty() {
        return Err("long_video_episode_id required".into());
    }
    if let Some(script) = body.get("script_text").and_then(Value::as_str) {
        if !script.trim().is_empty() {
            authoring::store_script(episode_id, script)?;
        }
    }
    let force = !body
        .get("rerun_stage")
        .and_then(Value::as_str)
        .unwrap_or("")
        .is_empty()
        || !authoring::has_shots(episode_id);
    let options = authoring::AuthoringOptions::from_body(body);
    authoring::run_now(episode_id, force, options).await?;
    pipeline_response(episode_id)
}

pub fn workspace_status() -> Value {
    let root = workspace_dir();
    json!({
        "configured": true,
        "effective_root": root,
        "bootstrap_root": root,
        "control_plane": "rust",
    })
}

pub fn parse_run(episode_id: &str, parse_run_id: &str) -> Result<Value, String> {
    let items = fold_jsonl(&workspace_dir().join("logs").join("activity.jsonl"));
    items
        .into_iter()
        .find(|row| {
            row.get("episode_id").and_then(Value::as_str) == Some(episode_id)
                && (row.get("parse_run_id").and_then(Value::as_str) == Some(parse_run_id)
                    || row.get("id").and_then(Value::as_str) == Some(parse_run_id))
        })
        .ok_or_else(|| "parse run not found".to_string())
}

pub fn delete_series_entity(
    series_id: &str,
    kind: &str,
    id: &str,
    confirm_name: &str,
) -> Result<Value, String> {
    let folder = match kind {
        "character" => "characters",
        "scene" | "location" => "locations",
        "prop" => "props",
        _ => return Err("entity kind must be character, scene, or prop".into()),
    };
    let path = library_root()
        .join("series")
        .join(series_id)
        .join("entities")
        .join(folder)
        .join(format!("{id}.json"));
    let row = read_json(&path)?;
    let name = row
        .pointer("/body/name")
        .or_else(|| row.get("name"))
        .and_then(Value::as_str)
        .unwrap_or("");
    if name != confirm_name {
        return Err(format!("confirm_name does not match entity name {name}"));
    }
    let stamp = now_stamp();
    let backup_dir = library_root()
        .join(".history")
        .join(&stamp)
        .join(series_id)
        .join(folder)
        .join(id);
    std::fs::create_dir_all(&backup_dir).map_err(|error| error.to_string())?;
    std::fs::rename(&path, backup_dir.join("entity.json")).map_err(|error| error.to_string())?;
    write_json(
        &backup_dir.join("manifest.json"),
        &json!({
            "series_id": series_id,
            "kind": kind,
            "id": id,
            "name": name,
            "archived_at": stamp,
        }),
    )?;
    Ok(json!({
        "ok": true,
        "backup": backup_dir.to_string_lossy(),
    }))
}

pub fn extract_last_frame(asset_id: &str) -> Result<Value, String> {
    let asset = assets::get(asset_id)?.ok_or_else(|| format!("asset not found: {asset_id}"))?;
    if asset.kind != "video" {
        return Err("extract-last-frame requires a video asset".into());
    }
    let output = std::env::temp_dir().join(format!("film_lastframe_{}.png", now_stamp()));
    let status = std::process::Command::new("ffmpeg")
        .args([
            "-y",
            "-sseof",
            "-0.08",
            "-i",
            &asset.file_path,
            "-frames:v",
            "1",
            output.to_str().unwrap_or(""),
        ])
        .status()
        .map_err(|error| format!("ffmpeg: {error}"))?;
    if !status.success() {
        return Err("ffmpeg could not extract the last frame".into());
    }
    let bytes = std::fs::read(&output).map_err(|error| error.to_string())?;
    let _ = std::fs::remove_file(&output);
    let id = assets::create_from_bytes("image", "image/png", "film-extract-last-frame", &bytes)?;
    assets::get(&id)?
        .map(|row| row.to_json())
        .ok_or_else(|| "extracted frame missing".to_string())
}

pub fn crop_asset(
    asset_id: &str,
    x: i64,
    y: i64,
    width: i64,
    height: i64,
) -> Result<Value, String> {
    if width < 1 || height < 1 {
        return Err("crop requires x, y, width, height".into());
    }
    let asset = assets::get(asset_id)?.ok_or_else(|| format!("asset not found: {asset_id}"))?;
    let output = std::env::temp_dir().join(format!("film_crop_{}.png", now_stamp()));
    let filter = format!("crop={width}:{height}:{x}:{y}");
    let status = std::process::Command::new("ffmpeg")
        .args([
            "-y",
            "-i",
            &asset.file_path,
            "-vf",
            &filter,
            output.to_str().unwrap_or(""),
        ])
        .status()
        .map_err(|error| format!("ffmpeg: {error}"))?;
    if !status.success() {
        return Err("ffmpeg could not crop the asset".into());
    }
    let bytes = std::fs::read(&output).map_err(|error| error.to_string())?;
    let _ = std::fs::remove_file(&output);
    let id = assets::create_from_bytes("image", "image/png", "film-crop", &bytes)?;
    assets::get(&id)?
        .map(|row| row.to_json())
        .ok_or_else(|| "cropped asset missing".to_string())
}

pub fn asset_lineage(asset_id: &str) -> Result<Value, String> {
    let asset = assets::get(asset_id)?.ok_or_else(|| format!("asset not found: {asset_id}"))?;
    Ok(json!({
        "asset_id": asset_id,
        "source_provider": asset.source_provider,
        "source_task_id": asset.source_task_id,
        "metadata": asset.metadata,
        "parents": [],
    }))
}

pub fn assemble(body: &Value) -> Result<Value, String> {
    let ids = body
        .get("segment_asset_ids")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if ids.is_empty() {
        return Err("segment_asset_ids is required".into());
    }
    let dir = workspace_dir()
        .join("renders")
        .join(format!("assemble_{}", now_stamp()));
    std::fs::create_dir_all(&dir).map_err(|error| error.to_string())?;
    let mut list = String::new();
    for id in &ids {
        let asset_id = id.as_str().unwrap_or("");
        let asset = assets::get(asset_id)?.ok_or_else(|| format!("asset not found: {asset_id}"))?;
        list.push_str(&format!(
            "file '{}'\n",
            asset.file_path.replace('\'', "'\\''")
        ));
    }
    let list_path = dir.join("concat.txt");
    std::fs::write(&list_path, list).map_err(|error| error.to_string())?;
    let output = dir.join("assemble.mp4");
    let copied = std::process::Command::new("ffmpeg")
        .args([
            "-y",
            "-f",
            "concat",
            "-safe",
            "0",
            "-i",
            list_path.to_str().unwrap_or(""),
            "-c",
            "copy",
            output.to_str().unwrap_or(""),
        ])
        .output()
        .map_err(|error| format!("ffmpeg: {error}"))?;
    if !copied.status.success() {
        let encoded = std::process::Command::new("ffmpeg")
            .args([
                "-y",
                "-f",
                "concat",
                "-safe",
                "0",
                "-i",
                list_path.to_str().unwrap_or(""),
                "-c:v",
                "libx264",
                "-c:a",
                "aac",
                output.to_str().unwrap_or(""),
            ])
            .output()
            .map_err(|error| format!("ffmpeg: {error}"))?;
        if !encoded.status.success() {
            return Err(String::from_utf8_lossy(&encoded.stderr).to_string());
        }
    }
    let bytes = std::fs::read(&output).map_err(|error| error.to_string())?;
    let asset_id = assets::create_from_bytes("video", "video/mp4", "film-assemble", &bytes)?;
    Ok(json!({
        "asset_id": asset_id,
        "title": body.get("title").cloned().unwrap_or(json!("")),
        "segment_count": ids.len(),
    }))
}

pub async fn enhance_prompt(body: &Value) -> Result<Value, String> {
    let prompt = body.get("prompt").and_then(Value::as_str).unwrap_or("");
    if prompt.trim().is_empty() {
        return Err("prompt required".into());
    }
    let style = body
        .get("style_positive")
        .and_then(Value::as_str)
        .unwrap_or("");
    let action = body
        .get("target_action")
        .and_then(Value::as_str)
        .unwrap_or("");
    let model = body.get("model_id").and_then(Value::as_str).unwrap_or("");
    let text = logs::scoped(
        logs::Scope::operation("enhance_prompt"),
        llm::chat_text(
            "Rewrite the prompt for generation. Return only the enhanced prompt text.",
            &format!("action: {action}\nstyle: {style}\nprompt: {prompt}"),
            model,
        ),
    )
    .await?;
    Ok(json!({ "enhanced_prompt": text.trim() }))
}

pub fn create_standalone_episode(body: &Value) -> Result<Value, String> {
    let series = crate::library::create_series(
        body.get("title")
            .and_then(Value::as_str)
            .unwrap_or("未命名剧"),
        json!({}),
    )?;
    let series_id = series.get("id").and_then(Value::as_str).unwrap_or("");
    let created = crate::library::create_series_episode(
        series_id,
        body.get("title").and_then(Value::as_str).unwrap_or(""),
        1,
    )?;
    let episode_id = created
        .pointer("/episode/id")
        .and_then(Value::as_str)
        .unwrap_or("");
    if let Some(state) = body.get("state") {
        crate::library::update_episode(episode_id, None, Some(state.clone()))?;
    }
    let file = find_episode(episode_id)?.ok_or_else(|| "created episode missing".to_string())?;
    Ok(crate::library::episode_detail(&file))
}

#[cfg(test)]
mod tests {
    use super::process_preview;
    use serde_json::json;

    #[test]
    fn preview_lists_the_five_blueprint_turns() {
        let user_data = tempfile::tempdir().expect("user data");
        std::fs::create_dir_all(user_data.path().join("config")).expect("config dir");
        std::fs::write(
            user_data.path().join("config/settings.json"),
            json!({
                "version": 2,
                "defaults": {"chat": "token/qwen4-max", "review_llm": "token/qwen4-plus"},
                "providers": {"token": {
                    "name": "Token Plan",
                    "base_url": "https://example.test/v1",
                    "api_key": "sk-test",
                    "protocol": "openai_chat",
                    "models": {
                        "qwen4-max": {"enabled": true, "type": "chat"},
                        "qwen4-plus": {"enabled": true, "type": "chat"}
                    }
                }}
            })
            .to_string(),
        )
        .expect("settings");
        let previous = std::env::var_os("DANMO_FILM_USER_DATA_DIR");
        std::env::set_var("DANMO_FILM_USER_DATA_DIR", user_data.path());
        let preview = process_preview(&json!({
            "script_text": "INT. ROOM - DAY\nA courier sets a sealed envelope on the table and waits.",
            "long_video_episode_id": "ep_preview",
            "instruction": "keep the radio scene quiet",
            "target_duration_sec": 90,
            "director_profile_id": "hook_fast",
        }))
        .expect("preview");
        assert_eq!(preview["contractVersion"], "film-run-preview-v3");
        assert_eq!(preview["kind"], "blueprint");
        assert_eq!(preview["turns"].as_array().map(|rows| rows.len()), Some(5));
        assert_eq!(preview["turns"][0]["id"], "story");
        assert_eq!(preview["turns"][1]["id"], "story_review");
        assert_eq!(preview["turns"][2]["id"], "direction_intent");
        assert_eq!(preview["turns"][3]["id"], "direction_execution");
        assert_eq!(preview["turns"][4]["id"], "direction_review");
        assert!(preview["turns"][1]["system"].is_null());
        let story_goal = preview["turns"][0]["goal"].as_str().unwrap_or("");
        assert!(story_goal.contains("script.txt"));
        assert!(story_goal.contains("template_list"));
        assert!(!story_goal.contains("docs/template-schema.md"));
        assert!(story_goal.contains("keep the radio scene quiet"));
        assert!(story_goal.contains("this story turn only"));
        for index in 1..5 {
            assert!(!preview["turns"][index]["goal"]
                .as_str()
                .unwrap_or("")
                .contains("keep the radio scene quiet"));
        }
        assert!(preview["turns"][1]["goal"]
            .as_str()
            .unwrap_or("")
            .contains("story review rules"));
        assert!(preview["turns"][4]["goal"]
            .as_str()
            .unwrap_or("")
            .contains("direction review rules"));
        let rendered = preview.to_string();
        assert!(rendered.contains("Target duration"));
        assert!(preview["turns"][2]["goal"]
            .as_str()
            .unwrap()
            .contains("Strong hook and fast pace"));
        assert!(rendered.contains("keep the radio scene quiet"));
        assert_eq!(preview["policy"]["turns"], 5);
        assert_eq!(preview["policy"]["maxStepsPerTurn"], 160);
        assert_eq!(preview["model"], "token/qwen4-max");
        assert_eq!(preview["turns"][0]["model"], "token/qwen4-max");
        assert_eq!(preview["turns"][1]["model"], "token/qwen4-plus");
        assert_eq!(preview["turns"][2]["model"], "token/qwen4-max");
        assert_eq!(preview["turns"][4]["model"], "token/qwen4-plus");
        match previous {
            Some(value) => std::env::set_var("DANMO_FILM_USER_DATA_DIR", value),
            None => std::env::remove_var("DANMO_FILM_USER_DATA_DIR"),
        }
    }
}
