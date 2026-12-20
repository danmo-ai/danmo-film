use serde_json::{json, Value};

use crate::film_settings;

pub async fn list_voices(profile_id: &str) -> Result<Vec<Value>, String> {
    let (vendor, base_url, api_key) = film_settings::profile_credentials(profile_id, "audio")?;
    let catalog: Value =
        serde_json::from_str(include_str!("voices_catalog.json")).unwrap_or(json!({}));
    match vendor.as_str() {
        "volcengine" => {
            if api_key.trim().is_empty() {
                return Err("volcengine API key not configured".into());
            }
            Ok(catalog
                .get("volcengine")
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default())
        }
        "dashscope" | "dashscope-token-plan" => {
            if api_key.trim().is_empty() {
                return Err("dashscope API key not configured".into());
            }
            Ok(catalog
                .get("dashscope")
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default())
        }
        "danmo-make" => live_make(&base_url).await,
        "minimax" => live_minimax(&base_url, &api_key).await,
        other => Err(format!("voice list is not available for vendor {other}")),
    }
}

async fn live_make(base_url: &str) -> Result<Vec<Value>, String> {
    let url = format!("{}/api/voices", base_url.trim_end_matches('/'));
    let response = reqwest::Client::new()
        .get(url)
        .send()
        .await
        .map_err(|error| format!("danmo-make voice list unavailable: {error}"))?;
    if !response.status().is_success() {
        return Err(format!(
            "danmo-make voice list unavailable: HTTP {}",
            response.status()
        ));
    }
    let body: Value = response.json().await.map_err(|error| error.to_string())?;
    let rows = body
        .get("items")
        .or_else(|| body.get("voices"))
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let mut out = Vec::new();
    for row in rows {
        let id = row
            .get("voice_id")
            .or_else(|| row.get("id"))
            .and_then(Value::as_str)
            .unwrap_or("");
        if id.is_empty() {
            continue;
        }
        out.push(json!({
            "voice_id": id,
            "name": row.get("name").or_else(|| row.get("label")).and_then(Value::as_str).unwrap_or(id),
            "type": "local",
        }));
    }
    if out.is_empty() {
        return Err("danmo-make /api/voices returned no voices".into());
    }
    Ok(out)
}

async fn live_minimax(base_url: &str, api_key: &str) -> Result<Vec<Value>, String> {
    if api_key.trim().is_empty() {
        return Err("minimax API key not configured".into());
    }
    let client = reqwest::Client::new();
    let mut out = Vec::new();
    for voice_type in ["system", "voice_cloning"] {
        let url = format!("{}/v1/get_voice", base_url.trim_end_matches('/'));
        let response = client
            .post(url)
            .bearer_auth(api_key)
            .json(&json!({"voice_type": voice_type}))
            .send()
            .await
            .map_err(|error| format!("minimax get_voice ({voice_type}): {error}"))?;
        if !response.status().is_success() {
            return Err(format!(
                "minimax get_voice ({voice_type}): HTTP {}",
                response.status()
            ));
        }
        let body: Value = response.json().await.map_err(|error| error.to_string())?;
        for key in ["system_voice", "voice_cloning"] {
            for row in body
                .get(key)
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default()
            {
                let id = row.get("voice_id").and_then(Value::as_str).unwrap_or("");
                if id.is_empty() {
                    continue;
                }
                out.push(json!({
                    "voice_id": id,
                    "name": row.get("voice_name").or_else(|| row.get("name")).and_then(Value::as_str).unwrap_or(id),
                    "type": key,
                }));
            }
        }
    }
    if out.is_empty() {
        return Err("minimax get_voice returned no voices".into());
    }
    Ok(out)
}
