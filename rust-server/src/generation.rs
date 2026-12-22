use std::time::Duration;

use model_client::{builtin_registry, EndpointFlavor, MediaClient, MediaEndpoint};
use model_types::{ImageRequest, SpeechRequest, VideoRequest};
use serde_json::{json, Value};

use crate::{
    assets, film_settings,
    jobs::JobStore,
    library::{find_episode, load_latest_pipeline, now_stamp, save_pipeline, write_record},
    logs,
    media_runtime::scene_prompt,
    production::production_snapshot,
};

pub async fn submit_group(
    jobs: &JobStore,
    episode_id: &str,
    group_id: &str,
    model_profile: &str,
) -> Result<Value, String> {
    let snap = production_snapshot(episode_id)?;
    if snap.get("status").and_then(Value::as_str) != Some("blueprint_approved") {
        return Err("media submit requires blueprint approval".into());
    }
    let group = crate::media_runtime::require_live_group(episode_id, group_id)?;
    if group
        .pointer("/state/guide_video_stale")
        .and_then(Value::as_bool)
        == Some(true)
    {
        return Err("guide video is stale; render or bind the current group guide again".into());
    }
    let profile = if model_profile.trim().is_empty() {
        film_settings::default_media_model("video")
    } else {
        model_profile.trim().to_string()
    };
    let (profile_id, model_id) = split_ref(&profile)?;
    let (vendor, base_url, api_key) = film_settings::profile_credentials(&profile_id, "video")?;
    let prompt = scene_prompt(episode_id, &group);
    if prompt.trim().is_empty() {
        return Err(format!("group {group_id} has no compiled scene prompt"));
    }
    let duration = group.pointer("/state/duration_sec").and_then(Value::as_f64);
    let client = media_client(&profile_id, &model_id, "video", &base_url, &api_key)?;
    let (image_ids, video_id) = group_reference_ids(episode_id, &group)?;
    let vendor = vendor_id(&vendor, &profile_id);
    let mut reference_image_urls = Vec::new();
    for asset_id in &image_ids {
        reference_image_urls.push(
            stage_asset(
                &asset_id,
                &vendor,
                client.endpoint().base_url.as_str(),
                client.endpoint().api_key.as_str(),
            )
            .await?,
        );
    }
    let reference_video_url = if video_id.is_empty() {
        String::new()
    } else {
        stage_asset(
            &video_id,
            &vendor,
            client.endpoint().base_url.as_str(),
            client.endpoint().api_key.as_str(),
        )
        .await?
    };
    let started = std::time::Instant::now();
    let request_log = json!({
        "prompt": logs::clip_text(&prompt, 4000),
        "duration_sec": duration,
        "group_id": group_id,
        "reference_asset_ids": image_ids,
    });
    let task = match client
        .create_video(VideoRequest {
            model: model_id.clone(),
            prompt,
            duration_sec: duration,
            negative_prompt: String::new(),
            reference_image_urls,
            reference_video_url: if reference_video_url.is_empty() {
                None
            } else {
                Some(reference_video_url)
            },
            ..Default::default()
        })
        .await
    {
        Ok(task) => task,
        Err(error) => {
            let message = error.to_string();
            let _ = logs::append(json!({
                "kind": "video",
                "operation": "segment",
                "provider": vendor,
                "model": profile,
                "episode_id": episode_id,
                "status": "failed",
                "duration_ms": started.elapsed().as_millis() as i64,
                "error": message,
                "request": request_log,
            }));
            return Err(message);
        }
    };
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let job = jobs.create_scoped("video_group", episode_id, series_id, group_id, &profile);
    let job_id = job
        .get("id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    jobs.set_provider_task(&job_id, &task.id);
    let call = logs::append(json!({
        "kind": "video",
        "operation": "segment",
        "provider": vendor,
        "model": profile,
        "series_id": series_id,
        "episode_id": episode_id,
        "job_id": job_id,
        "task_id": task.id,
        "status": "running",
        "duration_ms": started.elapsed().as_millis() as i64,
        "request": request_log,
        "response": { "id": task.id },
    }))
    .unwrap_or(json!({}));
    let call_id = call
        .get("id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    jobs.set_model_call(&job_id, &call_id);
    let jobs_bg = jobs.clone();
    let episode_bg = episode_id.to_string();
    let group_bg = group_id.to_string();
    let vendor_bg = vendor.clone();
    let base_bg = client.endpoint().base_url.clone();
    let key_bg = client.endpoint().api_key.clone();
    let task_id = task.id.clone();
    let immediate = task.result_url.clone();
    let call_bg = call_id.clone();
    tokio::spawn(async move {
        let outcome = finish_video_job(
            &jobs_bg,
            &job_id,
            &episode_bg,
            &group_bg,
            &vendor_bg,
            &base_bg,
            &key_bg,
            &task_id,
            immediate,
        )
        .await;
        match outcome {
            Ok(asset_id) => {
                let _ = logs::update(
                    &call_bg,
                    json!({
                        "status": "completed",
                        "response": { "id": task_id, "asset_ids": [asset_id] },
                    })
                    .as_object()
                    .cloned()
                    .unwrap_or_default(),
                );
            }
            Err(error) => {
                jobs_bg.finish(&job_id, "failed", &error);
                let _ = logs::update(
                    &call_bg,
                    json!({ "status": "failed", "error": error })
                        .as_object()
                        .cloned()
                        .unwrap_or_default(),
                );
            }
        }
    });
    Ok(json!({
        "id": task.id,
        "job_id": job.get("id").cloned().unwrap_or(json!("")),
        "status": "running",
        "kind": "video",
    }))
}

pub async fn generate_dialogue_audio(jobs: &JobStore, episode_id: &str) -> Result<Value, String> {
    let mut pipe = load_latest_pipeline(episode_id)?;
    let characters = pipe
        .get("characters")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let mut generated: i64 = 0;
    let mut pending: i64 = 0;
    let mut missing = Vec::new();
    let shot_count = pipe
        .get("shot_list")
        .and_then(Value::as_array)
        .map(|rows| rows.len())
        .unwrap_or(0);
    for index in 0..shot_count {
        let line_count = pipe
            .pointer(&format!("/shot_list/{index}/dialogue_lines"))
            .and_then(Value::as_array)
            .map(|rows| rows.len())
            .unwrap_or(0);
        for line_index in 0..line_count {
            let line = pipe
                .pointer(&format!("/shot_list/{index}/dialogue_lines/{line_index}"))
                .cloned()
                .unwrap_or(json!({}));
            if line
                .get("audio_asset_id")
                .and_then(Value::as_str)
                .unwrap_or("")
                .trim()
                != ""
            {
                continue;
            }
            let text = line
                .get("text")
                .and_then(Value::as_str)
                .unwrap_or("")
                .trim();
            if text.is_empty() {
                continue;
            }
            pending += 1;
            let kind = line
                .get("kind")
                .and_then(Value::as_str)
                .unwrap_or("dialogue");
            if kind == "voiceover" {
                missing.push(format!(
                    "{} (voiceover has no narrator voice)",
                    line.get("occurrence_id")
                        .and_then(Value::as_str)
                        .unwrap_or("line")
                ));
                continue;
            }
            let speaker = line.get("speaker_id").and_then(Value::as_str).unwrap_or("");
            let character = characters.iter().find(|row| {
                row.get("character_id").and_then(Value::as_str) == Some(speaker)
                    || row.get("id").and_then(Value::as_str) == Some(speaker)
            });
            let voice = character
                .and_then(|row| row.get("vendor_voice_id").and_then(Value::as_str))
                .unwrap_or("");
            let model = character
                .and_then(|row| row.get("voice_model_ref").and_then(Value::as_str))
                .unwrap_or("");
            if voice.is_empty() {
                missing.push(format!(
                    "{} ({speaker})",
                    line.get("occurrence_id")
                        .and_then(Value::as_str)
                        .unwrap_or("line")
                ));
                continue;
            }
            let result = submit_audio(
                jobs,
                &json!({
                    "model": model,
                    "text": text,
                    "voice": voice,
                }),
            )
            .await?;
            let asset_id = result
                .get("asset_ids")
                .and_then(Value::as_array)
                .and_then(|rows| rows.first())
                .and_then(Value::as_str)
                .unwrap_or("");
            if asset_id.is_empty() {
                return Err(format!(
                    "dialogue TTS for {speaker} returned no audio asset"
                ));
            }
            pipe["shot_list"][index]["dialogue_lines"][line_index]["audio_asset_id"] =
                json!(asset_id);
            generated += 1;
        }
    }
    if !missing.is_empty() {
        return Err(format!(
            "dialogue occurrences have no bound voice; bind character voices first: {}",
            missing.join(", ")
        ));
    }
    if generated > 0 {
        save_pipeline(episode_id, &pipe)?;
    }
    Ok(json!({ "generated": generated, "pending": pending.saturating_sub(generated) }))
}

pub async fn generate_preview_frame(
    jobs: &JobStore,
    episode_id: &str,
    body: &Value,
) -> Result<Value, String> {
    let shot_id = body.get("shot_id").and_then(Value::as_str).unwrap_or("");
    if shot_id.is_empty() {
        return Err("shot_id required".into());
    }
    let pipe = load_latest_pipeline(episode_id)?;
    let shot = pipe
        .get("shot_list")
        .and_then(Value::as_array)
        .and_then(|rows| {
            rows.iter()
                .find(|row| row.get("shot_id").and_then(Value::as_str) == Some(shot_id))
        })
        .ok_or_else(|| format!("shot {shot_id} not found"))?;
    let prompt = shot
        .get("keyframe_prompt")
        .or_else(|| shot.get("start_visual"))
        .or_else(|| shot.get("visual_action"))
        .and_then(Value::as_str)
        .unwrap_or("");
    if prompt.trim().is_empty() {
        return Err(format!("shot {shot_id} has no preview prompt"));
    }
    let mut payload = json!({
        "model": body.get("model_profile").cloned().unwrap_or(json!("")),
        "prompt": prompt,
        "size": body.get("size").cloned().unwrap_or(json!("")),
        "mode": "t2i",
        "metadata": {"long_video_episode_id": episode_id, "long_video_shot_id": shot_id},
    });
    if let Some(refs) = body.get("reference_asset_ids").cloned() {
        payload["reference_asset_ids"] = refs;
        payload["mode"] = json!("i2i");
    }
    submit_image(jobs, &payload).await
}

pub fn render_animatic(episode_id: &str) -> Result<Value, String> {
    let pipe = load_latest_pipeline(episode_id)?;
    let shots = pipe
        .get("shot_list")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let dir = crate::paths::workspace_dir()
        .join("renders")
        .join(episode_id)
        .join(format!("animatic_{}", now_stamp()));
    std::fs::create_dir_all(&dir).map_err(|error| error.to_string())?;
    let mut list = String::new();
    let mut used = 0;
    for (index, shot) in shots.iter().enumerate() {
        let asset_id = shot
            .get("preview_frame_asset_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        if asset_id.is_empty() {
            continue;
        }
        let asset =
            assets::get(asset_id)?.ok_or_else(|| format!("preview asset {asset_id} not found"))?;
        let duration = shot
            .get("duration_sec")
            .and_then(Value::as_f64)
            .unwrap_or(0.0);
        if duration <= 0.0 {
            return Err(format!(
                "shot {} has no positive duration",
                shot.get("shot_id").and_then(Value::as_str).unwrap_or("")
            ));
        }
        let clip = dir.join(format!("clip_{index:03}.mp4"));
        let status = std::process::Command::new("ffmpeg")
            .args([
                "-y", "-loop", "1", "-i", &asset.file_path, "-t", &format!("{duration:.3}"),
                "-vf", "scale=1280:720:force_original_aspect_ratio=decrease,pad=1280:720:(ow-iw)/2:(oh-ih)/2",
                "-pix_fmt", "yuv420p", clip.to_str().unwrap_or(""),
            ])
            .status()
            .map_err(|error| format!("ffmpeg: {error}"))?;
        if !status.success() {
            return Err("ffmpeg could not render an animatic clip".into());
        }
        list.push_str(&format!(
            "file '{}'\n",
            clip.to_string_lossy().replace('\'', "'\\''")
        ));
        used += 1;
    }
    if used == 0 {
        return Err("animatic requires at least one bound preview frame".into());
    }
    let list_path = dir.join("concat.txt");
    std::fs::write(&list_path, list).map_err(|error| error.to_string())?;
    let output = dir.join("animatic.mp4");
    let status = std::process::Command::new("ffmpeg")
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
        .status()
        .map_err(|error| format!("ffmpeg: {error}"))?;
    if !status.success() {
        return Err("ffmpeg could not concat the animatic".into());
    }
    let bytes = std::fs::read(&output).map_err(|error| error.to_string())?;
    let asset_id = assets::create_from_bytes("video", "video/mp4", "film-animatic", &bytes)?;
    Ok(json!({
        "asset_id": asset_id,
        "file_url": format!("/api/assets/{asset_id}/file"),
        "timeline_hash": crate::library::sha256_hex(&bytes),
        "status": "ready",
    }))
}

fn group_reference_ids(episode_id: &str, group: &Value) -> Result<(Vec<String>, String), String> {
    let mut images = crate::media_runtime::package_reference_ids(group);
    if let Some(frame) = group
        .pointer("/state/continuation_frame_asset_ref")
        .and_then(Value::as_str)
    {
        push_asset(&mut images, frame);
    }
    let pipe = load_latest_pipeline(episode_id).unwrap_or(json!({}));
    let shot_ids = group
        .pointer("/state/shot_ids")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    for shot_id in shot_ids {
        let Some(id) = shot_id.as_str() else { continue };
        let Some(shot) = pipe
            .get("shot_list")
            .and_then(Value::as_array)
            .and_then(|rows| {
                rows.iter()
                    .find(|row| row.get("shot_id").and_then(Value::as_str) == Some(id))
            })
        else {
            continue;
        };
        if let Some(bindings) = shot.get("cast_bindings").and_then(Value::as_array) {
            for binding in bindings {
                let character_id = binding
                    .get("character_id")
                    .and_then(Value::as_str)
                    .unwrap_or("");
                let look_id = binding.get("look_id").and_then(Value::as_str).unwrap_or("");
                if let Some(asset) = entity_look_asset(&pipe, "characters", character_id, look_id) {
                    push_asset(&mut images, &asset);
                }
            }
        }
        let location_id = shot
            .get("location_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        let location_look = shot
            .get("location_look_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        if let Some(asset) = entity_look_asset(&pipe, "locations", location_id, location_look)
            .or_else(|| entity_look_asset(&pipe, "scenes", location_id, location_look))
        {
            push_asset(&mut images, &asset);
        }
        if let Some(props) = shot.get("prop_ids").and_then(Value::as_array) {
            for prop in props {
                if let Some(prop_id) = prop.as_str() {
                    if let Some(asset) = entity_prop_asset(&pipe, prop_id) {
                        push_asset(&mut images, &asset);
                    }
                }
            }
        }
    }
    let video = group
        .pointer("/state/guide_video_asset_ref")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    Ok((images, video))
}

fn push_asset(ids: &mut Vec<String>, asset_id: &str) {
    if asset_id.starts_with("fas_") && !ids.iter().any(|seen| seen == asset_id) {
        ids.push(asset_id.to_string());
    }
}

fn entity_look_asset(
    pipe: &Value,
    collection: &str,
    entity_id: &str,
    look_id: &str,
) -> Option<String> {
    let rows = pipe
        .get(collection)
        .or_else(|| pipe.pointer(&format!("/entity_registry/{collection}")))
        .and_then(Value::as_array)?;
    let entity = rows.iter().find(|row| {
        row.get("id").and_then(Value::as_str) == Some(entity_id)
            || row.get("character_id").and_then(Value::as_str) == Some(entity_id)
            || row.get("location_id").and_then(Value::as_str) == Some(entity_id)
    })?;
    let looks = entity.get("looks").and_then(Value::as_array)?;
    let look = looks.iter().find(|look| {
        look_id.is_empty()
            || look.get("id").and_then(Value::as_str) == Some(look_id)
            || look.get("look_id").and_then(Value::as_str) == Some(look_id)
    })?;
    for key in ["reference_asset_id", "wardrobe_ref_asset_id"] {
        if let Some(asset) = look.get(key).and_then(Value::as_str) {
            if asset.starts_with("fas_") {
                return Some(asset.to_string());
            }
        }
    }
    None
}

fn entity_prop_asset(pipe: &Value, prop_id: &str) -> Option<String> {
    let rows = pipe
        .get("props")
        .or_else(|| pipe.pointer("/entity_registry/props"))
        .and_then(Value::as_array)?;
    let prop = rows.iter().find(|row| {
        row.get("id").and_then(Value::as_str) == Some(prop_id)
            || row.get("prop_id").and_then(Value::as_str) == Some(prop_id)
    })?;
    prop.get("reference_asset_id")
        .and_then(Value::as_str)
        .filter(|id| id.starts_with("fas_"))
        .map(str::to_string)
}

async fn stage_asset(
    asset_id: &str,
    vendor: &str,
    base_url: &str,
    api_key: &str,
) -> Result<String, String> {
    if asset_id.starts_with("http://")
        || asset_id.starts_with("https://")
        || asset_id.starts_with("data:")
    {
        return Ok(asset_id.to_string());
    }
    let asset = assets::get(asset_id)?.ok_or_else(|| format!("asset not found: {asset_id}"))?;
    let bytes =
        std::fs::read(&asset.file_path).map_err(|error| format!("stage {asset_id}: {error}"))?;
    if vendor == "danmo-make" {
        return stage_make(base_url, api_key, &asset, bytes).await;
    }
    let mime = if asset.mime_type.trim().is_empty() {
        "application/octet-stream"
    } else {
        asset.mime_type.as_str()
    };
    Ok(format!(
        "data:{mime};base64,{}",
        base64::Engine::encode(&base64::engine::general_purpose::STANDARD, bytes)
    ))
}

async fn stage_make(
    base_url: &str,
    api_key: &str,
    asset: &assets::FilmAsset,
    bytes: Vec<u8>,
) -> Result<String, String> {
    let file_name = std::path::Path::new(&asset.file_path)
        .file_name()
        .and_then(|name| name.to_str())
        .unwrap_or("stage.bin")
        .to_string();
    let part = reqwest::multipart::Part::bytes(bytes)
        .file_name(file_name)
        .mime_str(if asset.mime_type.is_empty() {
            "application/octet-stream"
        } else {
            &asset.mime_type
        })
        .map_err(|error| error.to_string())?;
    let form = reqwest::multipart::Form::new().part("file", part);
    let mut request = reqwest::Client::new()
        .post(format!("{}/api/assets", base_url.trim_end_matches('/')))
        .multipart(form);
    if !api_key.is_empty() {
        request = request.bearer_auth(api_key);
    }
    let response = request.send().await.map_err(|error| error.to_string())?;
    let status = response.status();
    let raw: Value = response.json().await.unwrap_or(json!({}));
    if !status.is_success() {
        return Err(format!("Make stage_input failed ({status}): {raw}"));
    }
    raw.get("id")
        .or_else(|| raw.get("asset_id"))
        .and_then(Value::as_str)
        .map(str::to_string)
        .ok_or_else(|| format!("Make stage_input missing id: {raw}"))
}

pub async fn submit_image(jobs: &JobStore, body: &Value) -> Result<Value, String> {
    let model_ref = body
        .get("model")
        .and_then(Value::as_str)
        .or_else(|| {
            body.pointer("/metadata/model_profile")
                .and_then(Value::as_str)
        })
        .unwrap_or("");
    let profile = if model_ref.contains('/') {
        model_ref.to_string()
    } else {
        film_settings::default_media_model("image")
    };
    let (profile_id, model_id) = split_ref(&profile)?;
    let prompt = body.get("prompt").and_then(Value::as_str).unwrap_or("");
    let (vendor, base_url, api_key) = film_settings::profile_credentials(&profile_id, "image")?;
    let vendor = vendor_id(&vendor, &profile_id);
    let client = media_client(&profile_id, &model_id, "image", &base_url, &api_key)?;
    let mut reference_image_urls = Vec::new();
    for asset_id in image_reference_ids(body) {
        reference_image_urls.push(stage_asset(&asset_id, &vendor, &base_url, &api_key).await?);
    }
    let mode = body.get("mode").and_then(Value::as_str).unwrap_or("");
    let mode = if !reference_image_urls.is_empty() && (mode.is_empty() || mode == "t2i") {
        "i2i"
    } else {
        mode
    };
    let started = std::time::Instant::now();
    let reference_ids = image_reference_ids(body);
    let request_log = json!({
        "prompt": logs::clip_text(prompt, 4000),
        "size": body.get("size").and_then(Value::as_str).unwrap_or(""),
        "mode": mode,
        "reference_asset_ids": reference_ids,
        "long_video_episode_id": body.pointer("/metadata/long_video_episode_id").cloned().unwrap_or(json!("")),
        "long_video_shot_id": body.pointer("/metadata/long_video_shot_id").cloned().unwrap_or(json!("")),
    });
    let model_label = if model_ref.contains('/') {
        profile.clone()
    } else {
        model_ref.to_string()
    };
    let task = match client
        .create_image(ImageRequest {
            model: if model_ref.contains('/') {
                model_id.clone()
            } else {
                model_ref.to_string()
            },
            prompt: prompt.to_string(),
            size: body
                .get("size")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string(),
            mode: mode.to_string(),
            negative_prompt: body
                .get("negative_prompt")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string(),
            reference_image_urls,
        })
        .await
    {
        Ok(task) => task,
        Err(error) => {
            let message = error.to_string();
            let _ = logs::append(json!({
                "kind": "image",
                "operation": "image",
                "provider": vendor,
                "model": model_label,
                "episode_id": body.pointer("/metadata/long_video_episode_id").and_then(Value::as_str).unwrap_or(""),
                "status": "failed",
                "duration_ms": started.elapsed().as_millis() as i64,
                "error": message,
                "request": request_log,
            }));
            return Err(message);
        }
    };
    let episode_id = body
        .pointer("/metadata/long_video_episode_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let job = jobs.create("image", episode_id, "");
    let job_id = job
        .get("id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    jobs.set_provider_task(&job_id, &task.id);
    let call = logs::append(json!({
        "kind": "image",
        "operation": "image",
        "provider": vendor,
        "model": model_label,
        "episode_id": episode_id,
        "job_id": job_id,
        "task_id": task.id,
        "status": "running",
        "request": request_log,
        "response": { "id": task.id },
    }))
    .unwrap_or(json!({}));
    let call_id = call
        .get("id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    jobs.set_model_call(&job_id, &call_id);
    let url = if let Some(url) = task.result_url.clone() {
        url
    } else {
        match poll_video(&vendor, &base_url, &api_key, &task.id).await {
            Ok(url) => url,
            Err(error) => {
                jobs.finish(&job_id, "failed", &error);
                let _ = logs::update(
                    &call_id,
                    json!({ "status": "failed", "error": error, "duration_ms": started.elapsed().as_millis() as i64 })
                        .as_object()
                        .cloned()
                        .unwrap_or_default(),
                );
                return Err(error);
            }
        }
    };
    let asset_id = match ingest_url(&url, "image").await {
        Ok(asset_id) => asset_id,
        Err(error) => {
            jobs.finish(&job_id, "failed", &error);
            let _ = logs::update(
                &call_id,
                json!({ "status": "failed", "error": error, "duration_ms": started.elapsed().as_millis() as i64 })
                    .as_object()
                    .cloned()
                    .unwrap_or_default(),
            );
            return Err(error);
        }
    };
    jobs.finish_with_result(&job_id, json!({ "asset_ids": [asset_id] }));
    let _ = logs::update(
        &call_id,
        json!({
            "status": "completed",
            "duration_ms": started.elapsed().as_millis() as i64,
            "response": { "id": task.id, "asset_ids": [asset_id] },
        })
        .as_object()
        .cloned()
        .unwrap_or_default(),
    );
    Ok(json!({
        "id": task.id,
        "job_id": job_id,
        "status": "completed",
        "kind": "image",
        "asset_ids": [asset_id],
    }))
}

fn image_reference_ids(body: &Value) -> Vec<String> {
    let mut ids = Vec::new();
    for key in ["reference_asset_ids", "reference_images"] {
        if let Some(rows) = body.get(key).and_then(Value::as_array) {
            for row in rows {
                if let Some(id) = row.as_str() {
                    if !id.is_empty() && !ids.iter().any(|seen| seen == id) {
                        ids.push(id.to_string());
                    }
                }
            }
        }
    }
    ids
}

pub async fn submit_audio(jobs: &JobStore, body: &Value) -> Result<Value, String> {
    let model_ref = body.get("model").and_then(Value::as_str).unwrap_or("");
    let profile = if model_ref.contains('/') {
        model_ref.to_string()
    } else {
        film_settings::default_media_model("audio")
    };
    let (profile_id, model_id) = split_ref(&profile)?;
    let text = body
        .get("text")
        .or_else(|| body.get("input"))
        .and_then(Value::as_str)
        .unwrap_or("");
    let voice = body
        .get("voice")
        .or_else(|| body.get("voice_id"))
        .and_then(Value::as_str)
        .unwrap_or("");
    let (vendor, base_url, api_key) = film_settings::profile_credentials(&profile_id, "audio")?;
    let client = media_client(&profile_id, &model_id, "speech", &base_url, &api_key)?;
    let started = std::time::Instant::now();
    let vendor_name = vendor_id(&vendor, &profile_id);
    let model_label = if model_ref.contains('/') {
        profile.clone()
    } else {
        model_ref.to_string()
    };
    let request_log = json!({
        "prompt": logs::clip_text(text, 4000),
        "voice": voice,
    });
    let task = match client
        .create_speech(SpeechRequest {
            model: if model_ref.contains('/') {
                model_id
            } else {
                model_ref.to_string()
            },
            text: text.to_string(),
            voice: voice.to_string(),
            format: "wav".into(),
            speed: None,
            emotion: None,
        })
        .await
    {
        Ok(task) => task,
        Err(error) => {
            let message = error.to_string();
            let _ = logs::append(json!({
                "kind": "audio",
                "operation": "audio",
                "provider": vendor_name,
                "model": model_label,
                "status": "failed",
                "duration_ms": started.elapsed().as_millis() as i64,
                "error": message,
                "request": request_log,
            }));
            return Err(message);
        }
    };
    let job = jobs.create("audio", "", "");
    let job_id = job
        .get("id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    jobs.set_provider_task(&job_id, &task.id);
    let call = logs::append(json!({
        "kind": "audio",
        "operation": "audio",
        "provider": vendor_name,
        "model": model_label,
        "job_id": job_id,
        "task_id": task.id,
        "status": "running",
        "request": request_log,
        "response": { "id": task.id },
    }))
    .unwrap_or(json!({}));
    let call_id = call
        .get("id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    jobs.set_model_call(&job_id, &call_id);
    let url = if let Some(url) = task.result_url.clone() {
        url
    } else {
        match poll_video(&vendor_name, &base_url, &api_key, &task.id).await {
            Ok(url) => url,
            Err(error) => {
                jobs.finish(&job_id, "failed", &error);
                let _ = logs::update(
                    &call_id,
                    json!({ "status": "failed", "error": error, "duration_ms": started.elapsed().as_millis() as i64 })
                        .as_object()
                        .cloned()
                        .unwrap_or_default(),
                );
                return Err(error);
            }
        }
    };
    let asset_id = match ingest_url(&url, "audio").await {
        Ok(asset_id) => asset_id,
        Err(error) => {
            jobs.finish(&job_id, "failed", &error);
            let _ = logs::update(
                &call_id,
                json!({ "status": "failed", "error": error, "duration_ms": started.elapsed().as_millis() as i64 })
                    .as_object()
                    .cloned()
                    .unwrap_or_default(),
            );
            return Err(error);
        }
    };
    jobs.finish_with_result(&job_id, json!({ "asset_ids": [asset_id] }));
    let _ = logs::update(
        &call_id,
        json!({
            "status": "completed",
            "duration_ms": started.elapsed().as_millis() as i64,
            "response": { "id": task.id, "asset_ids": [asset_id] },
        })
        .as_object()
        .cloned()
        .unwrap_or_default(),
    );
    Ok(json!({
        "id": task.id,
        "job_id": job_id,
        "status": "completed",
        "kind": "audio",
        "asset_ids": [asset_id],
    }))
}

async fn finish_video_job(
    jobs: &JobStore,
    job_id: &str,
    episode_id: &str,
    group_id: &str,
    vendor: &str,
    base_url: &str,
    api_key: &str,
    task_id: &str,
    immediate: Option<String>,
) -> Result<String, String> {
    let url = if let Some(url) = immediate {
        url
    } else {
        poll_video(vendor, base_url, api_key, task_id).await?
    };
    let asset_id = ingest_url(&url, "video").await?;
    let duration = probe_duration(&asset_id).unwrap_or(0.0);
    let finished_asset = asset_id.clone();
    let take_id = format!("take_{}", uuid::Uuid::new_v4().simple());
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let live = crate::media_runtime::require_blueprint_approved(episode_id).is_ok()
        && crate::media_runtime::require_live_group(episode_id, group_id).is_ok();
    let take = json!({
        "kind": "media_take",
        "id": take_id,
        "series_id": series_id,
        "episode_id": episode_id,
        "status": if live { "candidate" } else { "superseded" },
        "state": {
            "asset_id": asset_id,
            "group_id": group_id,
            "duration_sec": duration,
            "source_task_id": task_id,
        },
        "created_at": now_stamp(),
        "updated_at": now_stamp(),
    });
    write_record(episode_id, &take)?;
    if !live {
        return Err(
            "blueprint changed during generation; the take was stored and not attached".into(),
        );
    }
    let mut group = crate::media_runtime::require_live_group(episode_id, group_id)?;
    let mut refs = group
        .pointer("/state/take_refs")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    refs.push(json!({
        "kind": "media_take",
        "artifact_id": take_id,
        "series_id": series_id,
    }));
    group["state"]["take_refs"] = json!(refs);
    group["status"] = json!("review");
    group["updated_at"] = json!(now_stamp());
    write_record(episode_id, &group)?;
    jobs.finish_with_result(
        job_id,
        json!({ "asset_ids": [finished_asset], "take_id": take_id, "group_id": group_id }),
    );
    Ok(finished_asset)
}

async fn poll_video(
    vendor: &str,
    base_url: &str,
    api_key: &str,
    task_id: &str,
) -> Result<String, String> {
    let client = reqwest::Client::new();
    for _ in 0..450 {
        let url = poll_url(vendor, base_url, task_id)?;
        let mut request = client.get(url);
        if !api_key.is_empty() {
            request = request.bearer_auth(api_key);
        }
        let response = request.send().await.map_err(|error| error.to_string())?;
        let raw: Value = response.json().await.unwrap_or(json!({}));
        if let Some(url) = result_url(&raw) {
            return Ok(url);
        }
        let status = task_status(&raw);
        if matches!(
            status.as_str(),
            "failed" | "FAILED" | "error" | "canceled" | "cancelled"
        ) {
            return Err(format!("provider task {task_id} failed: {raw}"));
        }
        tokio::time::sleep(Duration::from_secs(2)).await;
    }
    Err(format!("provider task {task_id} timed out"))
}

fn poll_url(vendor: &str, base_url: &str, task_id: &str) -> Result<String, String> {
    let base = base_url.trim_end_matches('/');
    Ok(match vendor {
        "dashscope"
        | "alibaba"
        | "alibaba-cn"
        | "dashscope-token-plan"
        | "alibaba-token-plan"
        | "alibaba-token-plan-cn" => {
            format!("{base}/api/v1/tasks/{task_id}")
        }
        "volcengine" => format!("{base}/api/v3/contents/generations/tasks/{task_id}"),
        "minimax" | "minimax-cn" => format!("{base}/v1/query/video_generation?task_id={task_id}"),
        "danmo-make" => format!("{base}/api/tasks/{task_id}"),
        other => return Err(format!("no task poller for video vendor {other}")),
    })
}

async fn ingest_url(url: &str, kind: &str) -> Result<String, String> {
    let bytes = reqwest::get(url)
        .await
        .map_err(|error| error.to_string())?
        .bytes()
        .await
        .map_err(|error| error.to_string())?;
    let mime = match kind {
        "video" => "video/mp4",
        "audio" => "audio/wav",
        _ => "image/png",
    };
    assets::create_from_bytes(kind, mime, "provider", &bytes)
}

fn probe_duration(asset_id: &str) -> Option<f64> {
    let asset = assets::get(asset_id).ok().flatten()?;
    let output = std::process::Command::new("ffprobe")
        .args([
            "-v",
            "error",
            "-show_entries",
            "format=duration",
            "-of",
            "default=noprint_wrappers=1:nokey=1",
            &asset.file_path,
        ])
        .output()
        .ok()?;
    String::from_utf8_lossy(&output.stdout).trim().parse().ok()
}

fn split_ref(value: &str) -> Result<(String, String), String> {
    value
        .split_once('/')
        .map(|(profile, model)| (profile.to_string(), model.to_string()))
        .ok_or_else(|| format!("model profile must be profile_id/model_id, got {value}"))
}

fn media_client(
    profile_id: &str,
    model_id: &str,
    kind: &str,
    base_url: &str,
    api_key: &str,
) -> Result<MediaClient, String> {
    let protocol_id = film_settings::saved_media_protocol(profile_id, model_id, kind)?;
    let registry = builtin_registry();
    MediaClient::builder(
        MediaEndpoint {
            protocol_id,
            base_url: base_url.to_string(),
            api_key: api_key.to_string(),
            flavor: EndpointFlavor::Native,
        },
        &registry,
    )
    .and_then(|builder| builder.build())
    .map_err(|error| error.to_string())
}

fn vendor_id(vendor: &str, profile_id: &str) -> String {
    if vendor.trim().is_empty() {
        profile_id.to_string()
    } else {
        vendor.trim().to_string()
    }
}

fn task_status(raw: &Value) -> String {
    raw.get("status")
        .and_then(Value::as_str)
        .or_else(|| raw.pointer("/output/task_status").and_then(Value::as_str))
        .or_else(|| raw.pointer("/data/status").and_then(Value::as_str))
        .unwrap_or("")
        .to_string()
}

fn result_url(raw: &Value) -> Option<String> {
    for pointer in [
        "/output/video_url",
        "/output/url",
        "/output/results/0/url",
        "/output/choices/0/message/content/0/image",
        "/content/video_url",
        "/data/video_url",
        "/data/0/url",
        "/video_url",
        "/image_url",
        "/url",
    ] {
        if let Some(url) = raw.pointer(pointer).and_then(Value::as_str) {
            if !url.is_empty() {
                return Some(url.to_string());
            }
        }
    }
    None
}
