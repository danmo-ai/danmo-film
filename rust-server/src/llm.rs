use std::time::Instant;

use model_client::{AuthStyle, Credential, LlmClient, ProviderModelMetadata, Resolver};
use model_types::{ChatRequest, ChatResponse, ContentPart, ImageSource, Message, Role};
use serde_json::{json, Value};

use crate::{film_settings, logs};

pub async fn chat_json(system: &str, user: &str, model_ref: &str) -> Result<Value, String> {
    let text = chat_text(system, user, model_ref).await?;
    parse_json_object(&text)
}

pub async fn chat_text(system: &str, user: &str, model_ref: &str) -> Result<String, String> {
    let request = ChatRequest {
        messages: vec![Message::system(system), Message::user(user)],
        tools: vec![],
        tool_choice: None,
        max_tokens: Some(8192),
        temperature: Some(0.2),
        top_p: None,
        frequency_penalty: None,
        presence_penalty: None,
        stop: None,
        reasoning: None,
        extensions: Default::default(),
    };
    let response = logged_chat(model_ref, request, 0).await?;
    Ok(response.content)
}

pub async fn chat_vision(
    system: &str,
    user: &str,
    images: &[(String, String)],
    model_ref: &str,
) -> Result<String, String> {
    let mut content = vec![ContentPart::text(user)];
    for (media_type, data) in images {
        content.push(ContentPart::Image {
            image: ImageSource::Base64 {
                media_type: media_type.clone(),
                data: data.clone(),
            },
        });
    }
    let request = ChatRequest {
        messages: vec![Message::system(system), Message::new(Role::User, content)],
        tools: vec![],
        tool_choice: None,
        max_tokens: Some(4096),
        temperature: Some(0.1),
        top_p: None,
        frequency_penalty: None,
        presence_penalty: None,
        stop: None,
        reasoning: None,
        extensions: Default::default(),
    };
    let response = logged_chat(model_ref, request, images.len()).await?;
    Ok(response.content)
}

async fn logged_chat(
    model_ref: &str,
    request: ChatRequest,
    image_count: usize,
) -> Result<ChatResponse, String> {
    let started = Instant::now();
    let resolved = resolve_llm(model_ref);
    let (profile_id, model_id) = match &resolved {
        Ok((profile_id, model_id, _, _)) => (profile_id.clone(), model_id.clone()),
        Err(_) => (String::new(), model_ref.to_string()),
    };
    let model = if profile_id.is_empty() {
        model_id.clone()
    } else {
        format!("{profile_id}/{model_id}")
    };
    let scope = logs::current_scope();
    let request_log = json!({
        "messages": request.messages.len(),
        "images": image_count,
        "max_tokens": request.max_tokens,
        "temperature": request.temperature,
    });
    let outcome = match resolved {
        Ok((profile_id, model_id, base_url, api_key)) => {
            if api_key.trim().is_empty() && profile_id != "danmo-make" {
                Err("LLM API key is not configured".into())
            } else {
                chat_once(&profile_id, &model_id, &base_url, &api_key, request).await
            }
        }
        Err(error) => Err(error),
    };
    let duration_ms = started.elapsed().as_millis() as i64;
    match &outcome {
        Ok(response) => {
            let usage = response.usage.clone().unwrap_or_default();
            let _ = logs::append(json!({
                "kind": "llm",
                "operation": if scope.operation.is_empty() { "llm" } else { scope.operation.as_str() },
                "provider": profile_id,
                "model": model,
                "series_id": scope.series_id,
                "episode_id": scope.episode_id,
                "job_id": scope.job_id,
                "run_id": scope.run_id,
                "step": scope.step,
                "status": "completed",
                "duration_ms": duration_ms,
                "input_tokens": usage.input_tokens,
                "output_tokens": usage.output_tokens,
                "cache_read_tokens": usage.cache_read_tokens,
                "cache_creation_tokens": usage.cache_write_tokens,
                "request": request_log,
                "response": {
                    "content_chars": response.content.chars().count(),
                    "reasoning_chars": response.reasoning.chars().count(),
                    "tool_calls": response.tool_calls.len(),
                },
            }));
        }
        Err(error) => {
            let _ = logs::append(json!({
                "kind": "llm",
                "operation": if scope.operation.is_empty() { "llm" } else { scope.operation.as_str() },
                "provider": profile_id,
                "model": model,
                "series_id": scope.series_id,
                "episode_id": scope.episode_id,
                "job_id": scope.job_id,
                "run_id": scope.run_id,
                "step": scope.step,
                "status": "failed",
                "duration_ms": duration_ms,
                "error": error,
                "request": request_log,
            }));
        }
    }
    outcome
}

async fn chat_once(
    profile_id: &str,
    model_id: &str,
    base_url: &str,
    api_key: &str,
    request: ChatRequest,
) -> Result<ChatResponse, String> {
    let (metadata_value, options, auth_style) =
        film_settings::saved_chat_resolve(profile_id, model_id, base_url)?;
    let metadata: ProviderModelMetadata = serde_json::from_value(metadata_value)
        .map_err(|error| format!("{profile_id}/{model_id} metadata: {error}"))?;
    let resolved = Resolver::builtin()
        .resolve_metadata(metadata, options)
        .map_err(|error| error.to_string())?;
    let mut builder = LlmClient::builder(resolved);
    if !api_key.trim().is_empty() {
        builder = builder.credential(chat_credential(auth_style, api_key));
    }
    let client = builder.build().map_err(|error| error.to_string())?;
    client
        .chat(request)
        .await
        .map_err(|error| error.to_string())
}

fn chat_credential(auth_style: AuthStyle, api_key: &str) -> Credential {
    match auth_style {
        AuthStyle::XApiKey => Credential::x_api_key(api_key.to_string()),
        AuthStyle::XGoogApiKey => Credential::x_goog_api_key(api_key.to_string()),
        AuthStyle::Bearer => Credential::bearer(api_key.to_string()),
    }
}

fn resolve_llm(model_ref: &str) -> Result<(String, String, String, String), String> {
    let model_ref = model_ref.trim();
    if let Some((profile_id, model_id)) = model_ref.split_once('/') {
        let (vendor, base, key) = film_settings::profile_credentials(profile_id, "chat")?;
        let _ = vendor;
        return Ok((profile_id.to_string(), model_id.to_string(), base, key));
    }
    film_settings::default_llm()
}

pub fn parse_json_object(text: &str) -> Result<Value, String> {
    let trimmed = text.trim();
    if let Ok(value) = serde_json::from_str::<Value>(trimmed) {
        return Ok(value);
    }
    let start = trimmed
        .find('{')
        .ok_or_else(|| "model response is not JSON".to_string())?;
    let end = trimmed
        .rfind('}')
        .ok_or_else(|| "model response is not JSON".to_string())?;
    serde_json::from_str(&trimmed[start..=end]).map_err(|error| format!("model JSON: {error}"))
}
