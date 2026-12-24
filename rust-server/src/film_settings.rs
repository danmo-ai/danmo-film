use model_client::{
    AuthStyle, DialectId, Protocol, ProviderModelMetadata, ResolveOptions, Resolver,
};
use serde_json::{json, Map, Value};

use crate::{
    catalog::{cached_provider_document, film_vendor_map, settings_metadata_from_catalog},
    library::{read_json, write_json},
    paths::{assets_root, film_db, settings_file, user_data_dir, workspace_dir},
};

const MASK: &str = "********";
const VERSION: u64 = 2;

pub fn load() -> Result<Value, String> {
    let path = settings_file();
    if !path.exists() {
        return Ok(empty_settings());
    }
    let raw = read_json(&path)?;
    if raw.get("version").and_then(Value::as_u64) != Some(VERSION) {
        return Err("settings.json must use model-client settings version 2".into());
    }
    Ok(canonicalize_v2(raw))
}

pub fn public_view() -> Result<Value, String> {
    let mut settings = load()?;
    mask_secrets(&mut settings);
    Ok(json!({
        "version": VERSION,
        "defaults": settings.get("defaults").cloned().unwrap_or(json!({})),
        "providers": settings.get("providers").cloned().unwrap_or(json!({})),
        "model_params": settings.get("model_params").cloned().unwrap_or(json!({})),
        "paths": {
            "settings_file": settings_file(),
            "user_data_dir": user_data_dir(),
            "workspace_dir": workspace_dir(),
            "assets_root": assets_root(),
            "film_db": film_db(),
        },
    }))
}

pub fn save_incoming(incoming: Value) -> Result<Value, String> {
    if incoming.get("version").and_then(Value::as_u64) != Some(VERSION) {
        return Err("settings payload must use model-client settings version 2".into());
    }
    let current = load()?;
    let mut next = canonicalize_v2(incoming);
    preserve_secrets(&current, &mut next);
    apply_catalog_metadata(&mut next)?;
    snapshot_enabled_models(&mut next)?;
    write_json(&settings_file(), &next)?;
    public_view()
}

pub fn chat_model_limits(metadata: &Value) -> Result<(u64, u64), String> {
    let context = metadata
        .pointer("/model/limit/context")
        .and_then(Value::as_u64)
        .filter(|value| *value > 0);
    let output = metadata
        .pointer("/model/limit/output")
        .and_then(Value::as_u64)
        .filter(|value| *value > 0);
    match (context, output) {
        (Some(context), Some(output)) => Ok((context, output)),
        _ => {
            let model_id = metadata
                .pointer("/model/id")
                .and_then(Value::as_str)
                .unwrap_or("model");
            Err(format!(
                "{model_id} is missing catalog context/output limits; save the model from models.dev"
            ))
        }
    }
}

pub fn enabled_llm_models() -> Result<Vec<Value>, String> {
    let settings = load()?;
    let mut out = Vec::new();
    for (provider_id, provider) in provider_map(&settings) {
        if !provider_enabled(&provider) {
            continue;
        }
        let label = first_nonempty(&text(&provider, "name"), &provider_id);
        for (model_id, model) in model_map(&provider) {
            if model_type(&model) != "chat" || !model_enabled(&model) {
                continue;
            }
            out.push(json!({
                "ref": format!("{provider_id}/{model_id}"),
                "id": model_id,
                "label": model_label(&model_id, &model),
                "provider_id": provider_id,
                "provider_label": label,
                "protocol": text(&provider, "protocol"),
            }));
        }
    }
    Ok(out)
}

pub fn enabled_media_models(media: &str) -> Result<Vec<Value>, String> {
    let settings = load()?;
    let wanted = media_type(media);
    let mut out = Vec::new();
    for (provider_id, provider) in provider_map(&settings) {
        if !provider_enabled(&provider) {
            continue;
        }
        let label = first_nonempty(&text(&provider, "name"), &provider_id);
        for (model_id, model) in model_map(&provider) {
            if model_type(&model) != wanted || !model_enabled(&model) {
                continue;
            }
            out.push(json!({
                "id": format!("{provider_id}/{model_id}"),
                "label": model_label(&model_id, &model),
                "media": if wanted == "speech" { "audio" } else { wanted },
                "provider_id": provider_id,
                "provider_label": label,
                "vendor": film_vendor(&provider),
            }));
        }
    }
    Ok(out)
}

pub fn default_media_model(media: &str) -> String {
    let settings = load().unwrap_or_else(|_| empty_settings());
    let key = match media_type(media) {
        "image" => "image",
        "speech" => "speech",
        _ => "video",
    };
    settings
        .pointer(&format!("/defaults/{key}"))
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string()
}

pub fn default_llm() -> Result<(String, String, String, String), String> {
    let settings = load()?;
    let default = llm_default_model();
    let (provider_id, model_id) = split_ref(&default);
    for (id, provider) in provider_map(&settings) {
        if !provider_id.is_empty() && id != provider_id {
            continue;
        }
        if !provider_enabled(&provider) {
            continue;
        }
        let chosen = if model_id.is_empty() {
            model_map(&provider)
                .into_iter()
                .find(|(_, model)| model_type(model) == "chat" && model_enabled(model))
                .map(|(id, _)| id)
                .unwrap_or_default()
        } else {
            model_id.clone()
        };
        if chosen.is_empty() {
            continue;
        }
        if !model_id.is_empty()
            && model_map(&provider)
                .into_iter()
                .find(|(id, model)| {
                    id == &chosen && model_type(model) == "chat" && model_enabled(model)
                })
                .is_none()
        {
            continue;
        }
        return Ok((
            id,
            chosen,
            text(&provider, "base_url"),
            text(&provider, "api_key"),
        ));
    }
    Err("no enabled LLM provider is configured".into())
}

pub fn profile_credentials(
    provider_id: &str,
    media: &str,
) -> Result<(String, String, String), String> {
    let settings = load()?;
    let provider = provider_map(&settings)
        .into_iter()
        .find(|(id, _)| id == provider_id)
        .map(|(_, provider)| provider)
        .ok_or_else(|| format!("provider {provider_id} is not configured"))?;
    let base = if media_type(media) == "chat" {
        text(&provider, "base_url")
    } else {
        first_nonempty(
            &text(&provider, "media_base_url"),
            &text(&provider, "base_url"),
        )
    };
    Ok((film_vendor(&provider), base, text(&provider, "api_key")))
}

pub fn saved_chat_resolve(
    provider_id: &str,
    model_id: &str,
    base_url: &str,
) -> Result<(Value, ResolveOptions, AuthStyle), String> {
    let settings = load()?;
    let provider = settings
        .get("providers")
        .and_then(Value::as_object)
        .and_then(|providers| providers.get(provider_id))
        .ok_or_else(|| format!("provider {provider_id} is not configured"))?;
    let model = provider
        .get("models")
        .and_then(Value::as_object)
        .and_then(|models| models.get(model_id))
        .ok_or_else(|| format!("{provider_id}/{model_id} is not configured"))?;
    let metadata = chat_model_metadata(&settings, provider_id, model_id)?;
    let mut options = resolve_options(provider, model)?;
    apply_chat_dialect(provider, model, &metadata, &mut options)?;
    let base_url = base_url.trim();
    if !base_url.is_empty() {
        options.endpoint.base_url = Some(
            base_url
                .parse()
                .map_err(|error: url::ParseError| error.to_string())?,
        );
    }
    let auth_style = options.endpoint.auth_style.unwrap_or(AuthStyle::Bearer);
    Ok((metadata, options, auth_style))
}

/// Optional blueprint stage model ref (`defaults.story_llm`, `direction_llm`,
/// `review_llm`) as `provider_id/model_id`; empty when the stage inherits.
pub fn blueprint_stage_model(key: &str) -> String {
    load()
        .ok()
        .and_then(|settings| {
            settings
                .pointer(&format!("/defaults/{key}"))
                .and_then(Value::as_str)
                .map(|value| value.trim().to_string())
        })
        .unwrap_or_default()
}

/// Optional blueprint switch under `defaults`; off when unset.
pub fn blueprint_flag(key: &str) -> bool {
    blueprint_flag_or(key, false)
}

pub fn blueprint_flag_or(key: &str, unset: bool) -> bool {
    load()
        .ok()
        .and_then(|settings| {
            settings
                .pointer(&format!("/defaults/{key}"))
                .and_then(Value::as_bool)
        })
        .unwrap_or(unset)
}

pub fn llm_default_model() -> String {
    load()
        .ok()
        .and_then(|settings| {
            settings
                .pointer("/defaults/chat")
                .and_then(Value::as_str)
                .map(str::to_string)
        })
        .unwrap_or_default()
}

pub fn connection_for_refresh(
    provider_id: &str,
) -> Result<(String, String, String, String), String> {
    let settings = load()?;
    let provider = provider_map(&settings)
        .into_iter()
        .find(|(id, _)| id == provider_id)
        .map(|(_, provider)| provider)
        .ok_or_else(|| format!("provider {provider_id} is not configured"))?;
    Ok((
        film_vendor(&provider),
        text(&provider, "base_url"),
        text(&provider, "media_base_url"),
        text(&provider, "api_key"),
    ))
}

fn empty_settings() -> Value {
    json!({
        "version": VERSION,
        "defaults": { "chat": "", "image": "", "video": "", "speech": "" },
        "providers": {},
        "model_params": { "llm": {}, "video": {}, "image": {} },
    })
}

fn apply_catalog_metadata(settings: &mut Value) -> Result<(), String> {
    let Some(providers) = settings.get_mut("providers").and_then(Value::as_object_mut) else {
        return Ok(());
    };
    for provider in providers.values_mut() {
        let catalog_id = text(provider, "catalog_provider_id");
        if catalog_id.is_empty() || catalog_id == "custom" {
            continue;
        }
        let has_models = provider
            .get("models")
            .and_then(Value::as_object)
            .is_some_and(|models| !models.is_empty());
        if !has_models {
            continue;
        }
        let document = match cached_provider_document(&catalog_id) {
            Ok(document) => document,
            Err(_) if catalog_id == "danmo-make" => continue,
            Err(error) => return Err(error.to_string()),
        };
        let provider_name = text(provider, "name");
        let base_url = first_nonempty(
            &text(provider, "base_url"),
            &text(provider, "media_base_url"),
        );
        let env = provider.get("env").cloned().unwrap_or_else(|| json!([]));
        let Some(models) = provider.get_mut("models").and_then(Value::as_object_mut) else {
            continue;
        };
        for (model_id, model) in models.iter_mut() {
            let film_type = model_type(model);
            if let Some(metadata) = settings_metadata_from_catalog(
                &provider_name,
                &catalog_id,
                &base_url,
                &env,
                &film_type,
                &document,
                model_id,
            )? {
                model["metadata"] = metadata;
            }
        }
    }
    Ok(())
}

fn snapshot_enabled_models(settings: &mut Value) -> Result<(), String> {
    let Some(providers) = settings.get_mut("providers").and_then(Value::as_object_mut) else {
        return Ok(());
    };
    for (provider_id, provider) in providers.iter_mut() {
        let connection = provider.clone();
        let catalog_id = text(&connection, "catalog_provider_id");
        let vendor = text(&connection, "film_vendor");
        let Some(models) = provider.get_mut("models").and_then(Value::as_object_mut) else {
            continue;
        };
        for (model_id, model) in models.iter_mut() {
            if !model_enabled(model) {
                continue;
            }
            let metadata_value = model
                .get("metadata")
                .cloned()
                .ok_or_else(|| format!("{provider_id}/{model_id} has no saved model metadata"))?;
            let metadata: ProviderModelMetadata = serde_json::from_value(metadata_value)
                .map_err(|error| format!("{provider_id}/{model_id} metadata: {error}"))?;
            model["metadata"] = serde_json::to_value(&metadata)
                .map_err(|error| format!("{provider_id}/{model_id} metadata: {error}"))?;
            let kind = model_type(model);
            if kind == "chat" {
                chat_model_limits(&model["metadata"])?;
                let mut options = resolve_options(&connection, model)?;
                map_chat_dialect(&connection, &model["metadata"], &mut options);
                let resolved = Resolver::builtin()
                    .resolve_metadata(metadata, options)
                    .map_err(|error| format!("{provider_id}/{model_id}: {error}"))?;
                model["dialect"] = json!(resolved.dialect.as_str());
                if let Some(object) = model.as_object_mut() {
                    object.remove("protocol_id");
                }
            } else {
                model["protocol_id"] = json!(crate::model_dialect::media_protocol_id(
                    &vendor,
                    &catalog_id,
                    &kind
                )?);
                if let Some(object) = model.as_object_mut() {
                    object.remove("dialect");
                }
            }
        }
    }
    Ok(())
}

fn resolve_options(provider: &Value, model: &Value) -> Result<ResolveOptions, String> {
    let base_url = text(provider, "base_url");
    let protocol = text(provider, "protocol");
    let auth_style = text(provider, "auth_style");
    let upstream = first_nonempty(
        &text(model, "upstream_model_id"),
        &text(provider, "upstream_model_id"),
    );
    Ok(ResolveOptions {
        endpoint: model_client::EndpointOverride {
            base_url: if base_url.is_empty() {
                None
            } else {
                Some(
                    base_url
                        .parse()
                        .map_err(|error: url::ParseError| error.to_string())?,
                )
            },
            protocol: if protocol.is_empty() {
                None
            } else {
                Some(parse_protocol(&protocol)?)
            },
            auth_style: if auth_style.is_empty() {
                None
            } else {
                Some(parse_auth_style(&auth_style)?)
            },
            upstream_model_id: if upstream.is_empty() {
                None
            } else {
                Some(upstream)
            },
            ..Default::default()
        },
    })
}

fn map_chat_dialect(provider: &Value, metadata: &Value, options: &mut ResolveOptions) {
    let protocol = options.endpoint.protocol.unwrap_or(Protocol::OpenAiChat);
    options.endpoint.dialect = crate::model_dialect::mapped_chat_dialect(
        &text(provider, "catalog_provider_id"),
        metadata
            .pointer("/model/id")
            .and_then(Value::as_str)
            .unwrap_or(""),
        metadata
            .pointer("/model/canonical_id")
            .and_then(Value::as_str),
        protocol,
    )
    .map(DialectId::new);
}

fn apply_chat_dialect(
    provider: &Value,
    model: &Value,
    metadata: &Value,
    options: &mut ResolveOptions,
) -> Result<(), String> {
    let saved = text(model, "dialect");
    if saved.is_empty() {
        map_chat_dialect(provider, metadata, options);
    } else {
        options.endpoint.dialect = Some(DialectId::new(saved));
    }
    Ok(())
}

pub fn saved_media_protocol(
    provider_id: &str,
    model_id: &str,
    kind: &str,
) -> Result<String, String> {
    let settings = load()?;
    let provider = settings
        .get("providers")
        .and_then(Value::as_object)
        .and_then(|providers| providers.get(provider_id))
        .ok_or_else(|| format!("provider {provider_id} is not configured"))?;
    let model = provider
        .get("models")
        .and_then(Value::as_object)
        .and_then(|models| models.get(model_id));
    if let Some(protocol_id) = model
        .and_then(|model| model.get("protocol_id"))
        .and_then(Value::as_str)
        .map(str::trim)
        .filter(|value| !value.is_empty())
    {
        return Ok(protocol_id.to_string());
    }
    crate::model_dialect::media_protocol_id(
        &film_vendor(provider),
        &text(provider, "catalog_provider_id"),
        kind,
    )
}

/// User-declared media facts for one model; they override the built-in table.
pub fn saved_model_capability(provider_id: &str, model_id: &str) -> Result<Option<Value>, String> {
    Ok(load()?
        .get("providers")
        .and_then(|providers| providers.get(provider_id))
        .and_then(|provider| provider.get("models"))
        .and_then(|models| models.get(model_id))
        .and_then(|model| model.get("capability"))
        .cloned())
}

fn parse_protocol(value: &str) -> Result<Protocol, String> {
    match value.trim() {
        "openai" | "openai_chat" | "chat-completions" => Ok(Protocol::OpenAiChat),
        "openai_responses" | "responses" => Ok(Protocol::OpenAiResponses),
        "anthropic" | "anthropic_messages" | "messages" => Ok(Protocol::AnthropicMessages),
        "gemini" | "gemini_generate_content" | "generate_content" => {
            Ok(Protocol::GeminiGenerateContent)
        }
        other => Err(format!("unsupported protocol {other:?}")),
    }
}

fn parse_auth_style(value: &str) -> Result<AuthStyle, String> {
    match value.trim().to_ascii_lowercase().replace('-', "_").as_str() {
        "bearer" => Ok(AuthStyle::Bearer),
        "x_api_key" | "xapikey" => Ok(AuthStyle::XApiKey),
        "x_goog_api_key" | "goog_api_key" => Ok(AuthStyle::XGoogApiKey),
        other => Err(format!("unsupported auth style {other:?}")),
    }
}

fn chat_model_metadata(
    settings: &Value,
    provider_id: &str,
    model_id: &str,
) -> Result<Value, String> {
    let provider = settings
        .get("providers")
        .and_then(Value::as_object)
        .and_then(|providers| providers.get(provider_id))
        .ok_or_else(|| format!("provider {provider_id} is not configured"))?;
    let model = provider
        .get("models")
        .and_then(Value::as_object)
        .and_then(|models| models.get(model_id))
        .ok_or_else(|| format!("{provider_id}/{model_id} is not configured"))?;
    if model_type(model) != "chat" {
        return Err(format!("{provider_id}/{model_id} is not a chat model"));
    }
    let metadata = model
        .get("metadata")
        .cloned()
        .ok_or_else(|| format!("{provider_id}/{model_id} has no saved model metadata"))?;
    chat_model_limits(&metadata)?;
    Ok(metadata)
}

fn canonicalize_v2(raw: Value) -> Value {
    let mut out = empty_settings();
    if let Some(defaults) = raw.get("defaults") {
        out["defaults"] = defaults.clone();
    }
    if let Some(params) = raw.get("model_params") {
        out["model_params"] = params.clone();
    }
    let mut providers = Map::new();
    if let Some(map) = raw.get("providers").and_then(Value::as_object) {
        for (id, provider) in map {
            providers.insert(id.clone(), canonicalize_provider(id, provider));
        }
    }
    out["providers"] = Value::Object(providers);
    out
}

fn canonicalize_provider(id: &str, provider: &Value) -> Value {
    let catalog_id = text(provider, "catalog_provider_id");
    let mapped = film_vendor_map(&catalog_id, "chat");
    let mut models = Map::new();
    if let Some(map) = provider.get("models").and_then(Value::as_object) {
        for (model_id, model) in map {
            models.insert(
                model_id.clone(),
                canonicalize_model(id, provider, model_id, model),
            );
        }
    }
    json!({
        "name": first_nonempty(&text(provider, "name"), id),
        "catalog_provider_id": catalog_id,
        "base_url": text(provider, "base_url"),
        "media_base_url": text(provider, "media_base_url"),
        "api_key": text(provider, "api_key"),
        "protocol": normalize_protocol(&text(provider, "protocol")),
        "auth_style": first_nonempty(&text(provider, "auth_style"), "bearer"),
        "env": provider.get("env").cloned().unwrap_or(json!([])),
        "film_vendor": first_nonempty(&text(provider, "film_vendor"), &mapped.film_vendor),
        "enabled": provider.get("enabled").and_then(Value::as_bool).unwrap_or(true),
        "models": models,
    })
}

fn canonicalize_model(provider_id: &str, provider: &Value, model_id: &str, model: &Value) -> Value {
    let kind = {
        let value = text(model, "type");
        if value.is_empty() {
            "chat".into()
        } else {
            media_type(&value).to_string()
        }
    };
    let metadata = model.get("metadata").cloned().unwrap_or_else(|| {
        model_metadata(
            &first_nonempty(&text(provider, "catalog_provider_id"), provider_id),
            &text(provider, "name"),
            &text(provider, "base_url"),
            model_id,
            &first_nonempty(&text(model, "name"), model_id),
            &kind,
        )
    });
    let mut out = json!({
        "enabled": model.get("enabled").and_then(Value::as_bool).unwrap_or(false),
        "type": kind,
        "metadata": metadata,
    });
    let dialect = text(model, "dialect");
    if !dialect.is_empty() {
        out["dialect"] = json!(dialect);
    }
    let protocol_id = text(model, "protocol_id");
    if !protocol_id.is_empty() {
        out["protocol_id"] = json!(protocol_id);
    }
    let upstream = text(model, "upstream_model_id");
    if !upstream.is_empty() {
        out["upstream_model_id"] = json!(upstream);
    }
    if let Some(capability) = model.get("capability").filter(|value| value.is_object()) {
        out["capability"] = capability.clone();
    }
    out
}

fn model_metadata(
    provider_id: &str,
    provider_name: &str,
    base_url: &str,
    model_id: &str,
    model_name: &str,
    model_type: &str,
) -> Value {
    json!({
        "provider": {
            "id": provider_id,
            "name": provider_name,
            "api": base_url,
            "env": [],
        },
        "model": {
            "id": model_id,
            "name": model_name,
            "release_date": "",
            "modalities": { "input": [], "output": [model_type] },
            "capabilities": {},
            "limit": {},
            "api": [],
            "extra": { "type": model_type },
        }
    })
}

fn normalize_protocol(value: &str) -> String {
    match value.trim() {
        "" | "openai" | "openai_chat" | "chat-completions" => "openai_chat".into(),
        "openai_responses" | "responses" => "openai_responses".into(),
        "anthropic" | "anthropic_messages" => "anthropic_messages".into(),
        other => other.to_string(),
    }
}

fn media_type(media: &str) -> &str {
    match media {
        "audio" | "speech" => "speech",
        "image" => "image",
        "video" => "video",
        _ => "chat",
    }
}

fn provider_map(settings: &Value) -> Vec<(String, Value)> {
    settings
        .get("providers")
        .and_then(Value::as_object)
        .map(|map| {
            map.iter()
                .map(|(id, value)| (id.clone(), value.clone()))
                .collect()
        })
        .unwrap_or_default()
}

fn model_map(provider: &Value) -> Vec<(String, Value)> {
    provider
        .get("models")
        .and_then(Value::as_object)
        .map(|map| {
            map.iter()
                .map(|(id, value)| (id.clone(), value.clone()))
                .collect()
        })
        .unwrap_or_default()
}

fn provider_enabled(provider: &Value) -> bool {
    provider
        .get("enabled")
        .and_then(Value::as_bool)
        .unwrap_or(true)
}

fn model_enabled(model: &Value) -> bool {
    model
        .get("enabled")
        .and_then(Value::as_bool)
        .unwrap_or(false)
}

fn model_type(model: &Value) -> String {
    let value = text(model, "type");
    if value.is_empty() {
        "chat".into()
    } else {
        media_type(&value).to_string()
    }
}

fn model_label(model_id: &str, model: &Value) -> String {
    let from_meta = model
        .pointer("/metadata/model/name")
        .and_then(Value::as_str)
        .unwrap_or("");
    first_nonempty(from_meta, model_id)
}

fn film_vendor(provider: &Value) -> String {
    first_nonempty(
        &text(provider, "film_vendor"),
        &text(provider, "catalog_provider_id"),
    )
}

fn text(value: &Value, key: &str) -> String {
    value
        .get(key)
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim()
        .to_string()
}

fn first_nonempty(primary: &str, fallback: &str) -> String {
    if primary.is_empty() {
        fallback.to_string()
    } else {
        primary.to_string()
    }
}

fn split_ref(value: &str) -> (String, String) {
    match value.split_once('/') {
        Some((provider, model)) => (provider.to_string(), model.to_string()),
        None => (String::new(), value.to_string()),
    }
}

fn mask_secrets(value: &mut Value) {
    match value {
        Value::Object(map) => {
            if let Some(Value::String(key)) = map.get_mut("api_key") {
                if !key.is_empty() {
                    *key = MASK.into();
                }
            }
            for child in map.values_mut() {
                mask_secrets(child);
            }
        }
        Value::Array(items) => {
            for item in items {
                mask_secrets(item);
            }
        }
        _ => {}
    }
}

fn preserve_secrets(current: &Value, next: &mut Value) {
    let Some(next_providers) = next.get_mut("providers").and_then(Value::as_object_mut) else {
        return;
    };
    let current_providers = current.get("providers").and_then(Value::as_object);
    for (id, provider) in next_providers.iter_mut() {
        let incoming = text(provider, "api_key");
        if incoming.is_empty() || incoming == MASK {
            if let Some(saved) = current_providers
                .and_then(|map| map.get(id))
                .and_then(|row| row.get("api_key"))
            {
                provider["api_key"] = saved.clone();
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn canonicalizes_v2_provider_models() {
        let settings = canonicalize_v2(json!({
            "version": 2,
            "defaults": { "chat": "token/qwen4-max", "video": "dashscope/wan3.0-video", "speech": "dashscope/qwen-audio-3.0-tts-plus" },
            "providers": {
                "token": {
                    "name": "Token Plan",
                    "catalog_provider_id": "alibaba-token-plan-cn",
                    "base_url": "https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
                    "api_key": "sk-test",
                    "protocol": "openai_chat",
                    "models": {
                        "qwen4-max": { "enabled": true, "type": "chat" }
                    }
                },
                "dashscope": {
                    "name": "阿里云",
                    "catalog_provider_id": "alibaba-token-plan-cn",
                    "media_base_url": "https://token-plan.cn-beijing.maas.aliyuncs.com",
                    "film_vendor": "dashscope",
                    "models": {
                        "wan3.0-video": { "enabled": true, "type": "video" },
                        "qwen-audio-3.0-tts-plus": { "enabled": true, "type": "speech" }
                    }
                }
            }
        }));
        assert_eq!(settings["version"], 2);
        assert_eq!(
            settings["providers"]["token"]["models"]["qwen4-max"]["type"],
            "chat"
        );
        assert_eq!(
            settings["providers"]["dashscope"]["models"]["wan3.0-video"]["type"],
            "video"
        );
        assert_eq!(
            settings["providers"]["dashscope"]["models"]["qwen-audio-3.0-tts-plus"]["type"],
            "speech"
        );
        assert_eq!(
            settings["providers"]["token"]["models"]["qwen4-max"]["metadata"]["model"]["id"],
            "qwen4-max"
        );
    }

    #[test]
    fn chat_submit_requires_saved_limits() {
        let settings = json!({
            "providers": {
                "dashscope": {
                    "models": {
                        "qwen4-max": {
                            "enabled": true,
                            "type": "chat",
                            "metadata": {
                                "model": {
                                    "id": "qwen4-max",
                                    "limit": { "context": 1000000, "output": 262144 }
                                }
                            }
                        },
                        "empty": {
                            "enabled": true,
                            "type": "chat",
                            "metadata": { "model": { "id": "empty", "limit": {} } }
                        }
                    }
                }
            }
        });
        let metadata = chat_model_metadata(&settings, "dashscope", "qwen4-max").unwrap();
        assert_eq!(chat_model_limits(&metadata).unwrap(), (1000000, 262144));
        let error = chat_model_metadata(&settings, "dashscope", "empty").unwrap_err();
        assert!(error.contains("missing catalog context/output limits"));
    }

    #[test]
    fn catalog_metadata_deserializes_for_agent_submit() {
        let document = json!({
            "name": "Alibaba Token Plan (China)",
            "env": ["ALIBABA_TOKEN_PLAN_API_KEY"],
            "models": {
                "qwen4-max": {
                    "id": "qwen4-max",
                    "name": "Qwen4 Max",
                    "release_date": "2026-11-16",
                    "modalities": { "input": ["text", "image/png"], "output": ["text"] },
                    "capabilities": {
                        "tools": { "supported": true },
                        "reasoning": {
                            "supported": true,
                            "default": { "type": "effort", "value": "high" },
                            "effort": ["none", "low", "high", "xhigh"],
                            "budget": { "min": 1, "max": 262144 }
                        },
                        "structured_output": true,
                        "temperature": true,
                        "stream_usage": true
                    },
                    "limit": { "context": 1000000, "output": 262144 },
                    "api": {
                        "chat-completions": {
                            "base_url": "https://example.test/compatible-mode/v1",
                            "compatibility": { "reasoning_field": "reasoning_content" }
                        }
                    },
                    "recommended_api": "chat-completions"
                }
            }
        });
        let metadata = crate::catalog::settings_metadata_from_catalog(
            "百炼 Token Plan",
            "alibaba-token-plan-cn",
            "https://token-plan.example/compatible-mode/v1",
            &json!([]),
            "chat",
            &document,
            "qwen4-max",
        )
        .unwrap()
        .unwrap();
        let parsed: model_client::ProviderModelMetadata = serde_json::from_value(metadata).unwrap();
        assert_eq!(parsed.model.limit.unwrap().context, Some(1000000));
        assert_eq!(parsed.model.capabilities.tool_call, Some(true));
    }

    fn chat_metadata(provider_id: &str, model_id: &str, canonical_id: &str) -> Value {
        json!({
            "provider": {
                "id": provider_id,
                "name": provider_id,
                "api": "https://example.test/v1",
                "env": [],
            },
            "model": {
                "id": model_id,
                "canonical_id": canonical_id,
                "name": model_id,
                "release_date": "2026-01-01",
                "modalities": { "input": ["text"], "output": ["text"] },
                "capabilities": { "tool_call": true },
                "limit": { "context": 128000, "output": 8192 },
                "api": [{ "protocol": "chat-completions", "base_url": "https://example.test/v1" }],
                "recommended_api": "chat-completions",
                "extra": { "type": "chat" },
            }
        })
    }

    fn resolve_saved(provider: &Value, model: &Value) -> (String, String) {
        let metadata_value = model.get("metadata").cloned().unwrap();
        let metadata: ProviderModelMetadata =
            serde_json::from_value(metadata_value.clone()).unwrap();
        let mut options = resolve_options(provider, model).unwrap();
        apply_chat_dialect(provider, model, &metadata_value, &mut options).unwrap();
        let resolved = Resolver::builtin()
            .resolve_metadata(metadata, options)
            .unwrap();
        (
            resolved.dialect.as_str().to_string(),
            resolved.upstream_model_id,
        )
    }

    #[test]
    fn save_mapping_resolves_qwen4_and_kimi_plan() {
        let qwen = json!({
            "catalog_provider_id": "alibaba-token-plan-cn",
            "base_url": "https://token-plan.example/compatible-mode/v1",
            "protocol": "openai_chat",
            "auth_style": "bearer",
        });
        let qwen_model = json!({
            "enabled": true,
            "type": "chat",
            "metadata": chat_metadata("alibaba-token-plan-cn", "qwen4-max", "alibaba/qwen4-max"),
        });
        assert_eq!(
            resolve_saved(&qwen, &qwen_model),
            ("openai_chat/qwen".into(), "qwen4-max".into())
        );

        let kimi = json!({
            "catalog_provider_id": "kimi-code-plan-cn",
            "base_url": "https://api.kimi.com/coding/v1",
            "protocol": "openai_chat",
            "auth_style": "bearer",
        });
        let kimi_model = json!({
            "enabled": true,
            "type": "chat",
            "metadata": chat_metadata("kimi-code-plan-cn", "k3-256k", "moonshotai/kimi-k3"),
        });
        assert_eq!(
            resolve_saved(&kimi, &kimi_model),
            ("openai_chat/kimi_k3".into(), "k3-256k".into())
        );
    }

    #[test]
    fn media_models_share_provider_model_metadata() {
        let document = json!({
            "id": "alibaba-token-plan-cn",
            "name": "Alibaba Token Plan",
            "env": [],
            "models": {
                "wan3.0-video": {
                    "id": "wan3.0-video",
                    "name": "Wan3.0",
                    "release_date": "2026-08-06",
                    "modalities": { "input": ["text"], "output": ["video/mp4"] },
                    "limit": { "context": 0, "output": 0 },
                    "api": { "videos": { "base_url": "https://example.test" } },
                    "recommended_api": "videos"
                }
            }
        });
        let metadata = crate::catalog::settings_metadata_from_catalog(
            "Token Plan",
            "alibaba-token-plan-cn",
            "https://example.test",
            &json!([]),
            "video",
            &document,
            "wan3.0-video",
        )
        .unwrap()
        .unwrap();
        let parsed: ProviderModelMetadata = serde_json::from_value(metadata).unwrap();
        assert_eq!(parsed.model.api[0].protocol, "videos");
        assert_eq!(
            crate::model_dialect::media_protocol_id("dashscope", "alibaba-token-plan-cn", "video")
                .unwrap(),
            "alibaba_video_synthesis"
        );
    }

    #[test]
    fn save_remaps_dialect_and_media_protocol() {
        let mut settings = json!({
            "providers": {
                "dashscope": {
                    "catalog_provider_id": "alibaba-token-plan-cn",
                    "film_vendor": "dashscope",
                    "base_url": "https://token-plan.example/compatible-mode/v1",
                    "protocol": "openai_chat",
                    "auth_style": "bearer",
                    "models": {
                        "qwen4-max": {
                            "enabled": true,
                            "type": "chat",
                            "dialect": "openai_chat/standard",
                            "metadata": chat_metadata("alibaba-token-plan-cn", "qwen4-max", "alibaba/qwen4-max"),
                        },
                        "wan3.0-video": {
                            "enabled": true,
                            "type": "video",
                            "dialect": "openai_chat/qwen",
                            "metadata": {
                                "provider": {
                                    "id": "alibaba-token-plan-cn",
                                    "name": "Token Plan",
                                    "api": "https://example.test",
                                    "env": [],
                                },
                                "model": {
                                    "id": "wan3.0-video",
                                    "name": "Wan3.0",
                                    "release_date": "2026-08-06",
                                    "modalities": { "input": ["text"], "output": ["video/mp4"] },
                                    "capabilities": {},
                                    "limit": { "context": 0, "output": 0 },
                                    "api": [{ "protocol": "videos", "base_url": "https://example.test" }],
                                    "recommended_api": "videos",
                                    "extra": { "type": "video" },
                                }
                            }
                        }
                    }
                }
            }
        });
        snapshot_enabled_models(&mut settings).unwrap();
        let chat = &settings["providers"]["dashscope"]["models"]["qwen4-max"];
        assert_eq!(chat["dialect"], "openai_chat/qwen");
        assert!(chat.get("protocol_id").is_none());
        let video = &settings["providers"]["dashscope"]["models"]["wan3.0-video"];
        assert_eq!(video["protocol_id"], "alibaba_video_synthesis");
        assert!(video.get("dialect").is_none());
    }

    #[test]
    fn cached_catalog_models_convert_for_save() {
        let cache = crate::paths::catalog_cache_dir();
        if !cache.join("alibaba-token-plan-cn.json").exists() {
            return;
        }
        let cases = [
            (
                "deepseek",
                "DeepSeek",
                "openai",
                "deepseek-flash",
                "chat",
                Some("openai_chat/deepseek"),
                None,
            ),
            (
                "kimi-code-plan-cn",
                "Kimi",
                "openai",
                "k3-256k",
                "chat",
                Some("openai_chat/kimi_k3"),
                None,
            ),
            (
                "kimi-code-plan-cn",
                "Kimi",
                "openai",
                "k3.1-pro",
                "chat",
                Some("openai_chat/kimi_k3"),
                None,
            ),
            (
                "alibaba-token-plan-cn",
                "Token Plan",
                "dashscope",
                "qwen4-max",
                "chat",
                Some("openai_chat/qwen"),
                None,
            ),
            (
                "alibaba-token-plan-cn",
                "Token Plan",
                "dashscope",
                "wan3.0-video",
                "video",
                None,
                Some("alibaba_video_synthesis"),
            ),
            (
                "alibaba-token-plan-cn",
                "Token Plan",
                "dashscope",
                "wan2.7-image",
                "image",
                None,
                Some("alibaba_image"),
            ),
            (
                "alibaba-token-plan-cn",
                "Token Plan",
                "dashscope",
                "qwen-audio-3.0-tts-plus",
                "speech",
                None,
                Some("alibaba_speech"),
            ),
            (
                "danmo-make",
                "Danmo Make",
                "danmo-make",
                "z-image-turbo",
                "image",
                None,
                Some("danmo_make"),
            ),
            (
                "danmo-make",
                "Danmo Make",
                "danmo-make",
                "ltx-2.5-distilled",
                "video",
                None,
                Some("danmo_make"),
            ),
        ];
        for (catalog_id, name, vendor, model_id, kind, dialect, protocol_id) in cases {
            let document = crate::catalog::cached_provider_document(catalog_id).unwrap();
            let metadata = crate::catalog::settings_metadata_from_catalog(
                name,
                catalog_id,
                "https://example.test/v1",
                &json!([]),
                kind,
                &document,
                model_id,
            )
            .unwrap_or_else(|error| panic!("{catalog_id}/{model_id}: {error}"))
            .unwrap_or_else(|| panic!("{catalog_id}/{model_id} missing from catalog"));
            let parsed: ProviderModelMetadata = serde_json::from_value(metadata.clone())
                .unwrap_or_else(|error| panic!("{catalog_id}/{model_id} metadata: {error}"));
            assert_eq!(parsed.model.id, model_id);
            assert_eq!(metadata["model"]["extra"]["type"], kind);
            let mut settings = json!({
                "providers": {
                    "conn": {
                        "catalog_provider_id": catalog_id,
                        "film_vendor": vendor,
                        "base_url": "https://example.test/v1",
                        "protocol": "openai_chat",
                        "auth_style": "bearer",
                        "models": {
                            model_id: {
                                "enabled": true,
                                "type": kind,
                                "metadata": metadata,
                            }
                        }
                    }
                }
            });
            snapshot_enabled_models(&mut settings)
                .unwrap_or_else(|error| panic!("{catalog_id}/{model_id} snapshot: {error}"));
            let saved = &settings["providers"]["conn"]["models"][model_id];
            if let Some(dialect) = dialect {
                assert_eq!(saved["dialect"], dialect, "{catalog_id}/{model_id}");
            }
            if let Some(protocol_id) = protocol_id {
                assert_eq!(saved["protocol_id"], protocol_id, "{catalog_id}/{model_id}");
            }
        }
    }
}
