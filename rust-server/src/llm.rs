use std::{pin::Pin, time::Instant};

use futures_core::Stream;
use model_client::{
    dialect::ReasoningDialect, AuthStyle, ChatEvent, Credential, LlmClient, ProviderModelMetadata,
    ResolvedModel, Resolver,
};
use model_types::{
    ChatRequest, ChatResponse, ContentPart, FinishReason, ImageSource, Message, Protocol,
    ReasoningConfig, Role,
};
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
    let response = logged_chat(model_ref, request, 0, false).await?;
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
    let response = logged_chat(model_ref, request, images.len(), false).await?;
    Ok(response.content)
}

/// Output budget of one blueprint stage call, capped by the model's own limit.
const AUTHORING_MAX_TOKENS: u64 = 65_536;

/// One streamed blueprint stage call. Thinking is off unless asked for: with it
/// on, the reasoning dwarfs the answer and the stage takes minutes.
pub async fn chat_authoring(
    system: &str,
    user: &str,
    model_ref: &str,
    thinking: bool,
) -> Result<String, String> {
    let request = ChatRequest {
        messages: vec![Message::system(system), Message::user(user)],
        tools: vec![],
        tool_choice: None,
        max_tokens: Some(AUTHORING_MAX_TOKENS),
        temperature: Some(0.2),
        top_p: None,
        frequency_penalty: None,
        presence_penalty: None,
        stop: None,
        reasoning: (!thinking).then(|| ReasoningConfig {
            enabled: Some(false),
            effort: None,
            budget_tokens: None,
        }),
        extensions: Default::default(),
    };
    let response = logged_chat(model_ref, request, 0, true).await?;
    if response.finish_reason == Some(FinishReason::Length) {
        return Err("the model reply was cut off at its output limit".into());
    }
    Ok(response.content)
}

/// `provider_id/model_id` that `model_ref` resolves to, the default chat model
/// when it is empty.
pub fn model_identity(model_ref: &str) -> Result<(String, String), String> {
    let (profile_id, model_id, _, _) = resolve_llm(model_ref)?;
    Ok((profile_id, model_id))
}

async fn logged_chat(
    model_ref: &str,
    request: ChatRequest,
    image_count: usize,
    authoring: bool,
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
                chat_once(
                    &profile_id,
                    &model_id,
                    &base_url,
                    &api_key,
                    request,
                    authoring,
                )
                .await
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
    mut request: ChatRequest,
    authoring: bool,
) -> Result<ChatResponse, String> {
    let (metadata_value, options, auth_style) =
        film_settings::saved_chat_resolve(profile_id, model_id, base_url)?;
    let metadata: ProviderModelMetadata = serde_json::from_value(metadata_value)
        .map_err(|error| format!("{profile_id}/{model_id} metadata: {error}"))?;
    let resolved = Resolver::builtin()
        .resolve_metadata(metadata, options)
        .map_err(|error| error.to_string())?;
    if authoring {
        fit_to_model(&resolved, &mut request);
    }
    let mut builder = LlmClient::builder(resolved);
    if !api_key.trim().is_empty() {
        builder = builder.credential(chat_credential(auth_style, api_key));
    }
    let client = builder.build().map_err(|error| error.to_string())?;
    if authoring {
        return collect_stream(&client, request).await;
    }
    client
        .chat(request)
        .await
        .map_err(|error| error.to_string())
}

/// Drops what this model cannot take, so one request shape serves every provider.
fn fit_to_model(resolved: &ResolvedModel, request: &mut ChatRequest) {
    let model = &resolved.metadata.model;
    if let Some(limit) = model.limit.as_ref().and_then(|limit| limit.output) {
        request.max_tokens = request.max_tokens.map(|wanted| wanted.min(limit));
    }
    let forced = matches!(
        resolved.dialect_spec.request.reasoning,
        ReasoningDialect::Thinking {
            force_enabled: true,
            ..
        }
    );
    if forced {
        request.reasoning = None;
    }
    if resolved.protocol == Protocol::OpenAiChat
        && model.capabilities.structured_output == Some(true)
    {
        request
            .extensions
            .insert("response_format".into(), json!({"type": "json_object"}));
    }
}

/// Streaming keeps a long reply from hitting the whole-response timeouts.
async fn collect_stream(client: &LlmClient, request: ChatRequest) -> Result<ChatResponse, String> {
    let mut stream = client
        .chat_stream(request)
        .await
        .map_err(|error| error.to_string())?;
    let mut response = ChatResponse::default();
    while let Some(event) = std::future::poll_fn(|cx| Pin::new(&mut stream).poll_next(cx)).await {
        match event.map_err(|error| error.to_string())? {
            ChatEvent::TextDelta(text) => response.content.push_str(&text),
            ChatEvent::ReasoningDelta(text) => response.reasoning.push_str(&text),
            ChatEvent::Usage(usage) => response.usage = Some(usage),
            ChatEvent::Finished(finish) => response.finish_reason = Some(finish.reason),
            _ => {}
        }
    }
    Ok(response)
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
    if let (Some(start), Some(end)) = (trimmed.find('{'), trimmed.rfind('}')) {
        if start < end {
            if let Ok(value @ Value::Object(_)) =
                serde_json::from_str::<Value>(&trimmed[start..=end])
            {
                return Ok(value);
            }
        }
    }
    // A list reply may be fenced or wrapped in prose; extract the outer array
    // after object extraction failed on its inner elements.
    if let (Some(start), Some(end)) = (trimmed.find('['), trimmed.rfind(']')) {
        if start < end {
            if let Ok(value @ Value::Array(_)) =
                serde_json::from_str::<Value>(&trimmed[start..=end])
            {
                return Ok(value);
            }
        }
    }
    Err("model response is not JSON".to_string())
}

#[cfg(test)]
mod tests {
    #[test]
    fn parses_fenced_bare_arrays_and_objects() {
        let bare = "```json\n[{\"shot_id\":\"A\"},{\"shot_id\":\"B\"}]\n```";
        let value = super::parse_json_object(bare).unwrap();
        assert_eq!(value[1]["shot_id"], "B");
        let object = "Here is JSON:\n{\"files\":[]}\nthanks";
        assert!(super::parse_json_object(object).unwrap().is_object());
    }
}
