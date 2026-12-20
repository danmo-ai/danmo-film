//! models.dev v2 → model-client `ProviderModelMetadata`.
//! Pure conversion. Catalog fetch stays in the host.

use model_client::metadata::{
    ApiMetadata, Capabilities, CompatibilityMetadata, JsonMap, MetadataAdapter, Modalities,
    ModelLimit, ModelMetadata, ProviderMetadata, ProviderModelMetadata, ReasoningDefault,
    ReasoningOption,
};
use model_client::request::Effort;
use serde_json::{json, Value};

#[derive(Debug, Clone)]
pub struct ModelsDevV2Input {
    pub provider: Value,
    pub model: Value,
}

#[derive(Debug, Clone, Default)]
pub struct ModelsDevV2Adapter;

impl MetadataAdapter for ModelsDevV2Adapter {
    type Source = ModelsDevV2Input;
    fn adapt(&self, source: Self::Source) -> model_client::Result<ProviderModelMetadata> {
        let provider = adapt_provider(&source.provider)?;
        let model = adapt_v2_model(&source.model)?;
        Ok(ProviderModelMetadata { provider, model })
    }
}

fn adapt_provider(value: &Value) -> model_client::Result<ProviderMetadata> {
    Ok(ProviderMetadata {
        id: required_string(value, "id")?,
        name: optional_string(value, "name").unwrap_or_default(),
        npm: optional_string(value, "npm"),
        api: optional_string(value, "api"),
        env: value
            .get("env")
            .and_then(Value::as_array)
            .map(|items| {
                items
                    .iter()
                    .filter_map(Value::as_str)
                    .map(str::to_string)
                    .collect()
            })
            .unwrap_or_default(),
        extra: object(value, "metadata"),
    })
}

fn adapt_v2_model(value: &Value) -> model_client::Result<ModelMetadata> {
    let capabilities_value = value
        .get("capabilities")
        .cloned()
        .unwrap_or_else(|| json!({}));
    let reasoning_value = capabilities_value
        .get("reasoning")
        .cloned()
        .unwrap_or_else(|| json!({}));
    let api_value = value
        .get("api")
        .and_then(Value::as_object)
        .cloned()
        .unwrap_or_default();
    let api = api_value
        .into_iter()
        .map(|(protocol, entry)| ApiMetadata {
            protocol,
            base_url: optional_string(&entry, "base_url"),
            path: optional_string(&entry, "path"),
            compatibility: CompatibilityMetadata {
                reasoning_field: entry
                    .pointer("/compatibility/reasoning_field")
                    .and_then(Value::as_str)
                    .map(str::to_string),
                max_tokens_field: entry
                    .pointer("/compatibility/max_tokens_field")
                    .and_then(Value::as_str)
                    .map(str::to_string),
            },
            extra: object(&entry, "capabilities"),
        })
        .collect();
    Ok(ModelMetadata {
        id: required_string(value, "id")?,
        canonical_id: optional_string(value, "canonical_id"),
        name: optional_string(value, "name").unwrap_or_default(),
        release_date: optional_string(value, "release_date").unwrap_or_default(),
        status: optional_string(value, "status"),
        modalities: modalities(value),
        capabilities: Capabilities {
            tool_call: capabilities_value
                .pointer("/tools/supported")
                .and_then(Value::as_bool),
            reasoning: reasoning_value.get("supported").and_then(Value::as_bool),
            structured_output: bool_field(&capabilities_value, "structured_output"),
            temperature: bool_field(&capabilities_value, "temperature"),
            stream_usage: bool_field(&capabilities_value, "stream_usage"),
            reasoning_options: adapt_v2_reasoning_options(&reasoning_value),
            reasoning_default: adapt_v2_reasoning_default(&reasoning_value),
        },
        limit: limit(value),
        cost: value.get("cost").cloned(),
        api,
        recommended_api: optional_string(value, "recommended_api"),
        provider: None,
        extra: object(value, "metadata"),
    })
}

fn modalities(value: &Value) -> Modalities {
    let values = |field: &str| {
        value
            .pointer(&format!("/modalities/{field}"))
            .and_then(Value::as_array)
            .map(|items| {
                items
                    .iter()
                    .filter_map(Value::as_str)
                    .map(str::to_string)
                    .collect()
            })
            .unwrap_or_default()
    };
    Modalities {
        input: values("input"),
        output: values("output"),
    }
}

fn limit(value: &Value) -> Option<ModelLimit> {
    value.get("limit").map(|limit| ModelLimit {
        context: u64_field(limit, "context"),
        input: u64_field(limit, "input"),
        output: u64_field(limit, "output"),
        extra: JsonMap::new(),
    })
}

fn adapt_v2_reasoning_default(value: &Value) -> Option<ReasoningDefault> {
    let default = value.get("default")?;
    match default.get("type")?.as_str()? {
        "toggle" => Some(ReasoningDefault::Toggle(default.get("value")?.as_bool()?)),
        "effort" => {
            let effort = match default.get("value")? {
                Value::Null => None,
                Value::String(value) if value == "none" => None,
                Value::String(value) => Some(parse_effort(value)?),
                _ => return None,
            };
            Some(ReasoningDefault::Effort(effort))
        }
        "budget" => Some(ReasoningDefault::Budget(u64_field(default, "value")?)),
        _ => None,
    }
}

fn adapt_v2_reasoning_options(value: &Value) -> Vec<ReasoningOption> {
    if value.get("supported").and_then(Value::as_bool) != Some(true) {
        return vec![];
    }
    let mut result = vec![];
    if value.get("toggle").and_then(Value::as_bool) == Some(true) {
        result.push(ReasoningOption::Toggle);
    }
    if let Some(values) = value.get("effort").and_then(Value::as_array) {
        result.push(ReasoningOption::Effort {
            values: values
                .iter()
                .filter_map(Value::as_str)
                .map(|value| match value {
                    "none" => None,
                    _ => parse_effort(value),
                })
                .collect(),
        });
    }
    if let Some(budget) = value.get("budget") {
        result.push(ReasoningOption::BudgetTokens {
            min: budget.get("min").and_then(Value::as_i64),
            max: u64_field(budget, "max"),
        });
    }
    result
}

fn required_string(value: &Value, field: &str) -> model_client::Result<String> {
    value
        .get(field)
        .and_then(Value::as_str)
        .filter(|value| !value.is_empty())
        .map(str::to_string)
        .ok_or_else(|| {
            model_client::Error::InvalidMetadata(format!("missing string field {field}"))
        })
}

fn optional_string(value: &Value, field: &str) -> Option<String> {
    value.get(field).and_then(Value::as_str).map(str::to_string)
}

fn object(value: &Value, field: &str) -> JsonMap {
    value
        .get(field)
        .and_then(Value::as_object)
        .cloned()
        .unwrap_or_default()
}

fn bool_field(value: &Value, field: &str) -> Option<bool> {
    value.get(field).and_then(Value::as_bool)
}

fn u64_field(value: &Value, field: &str) -> Option<u64> {
    value.get(field).and_then(Value::as_u64)
}

fn parse_effort(value: &str) -> Option<Effort> {
    match value {
        "minimal" => Some(Effort::Minimal),
        "low" => Some(Effort::Low),
        "medium" => Some(Effort::Medium),
        "high" => Some(Effort::High),
        "xhigh" | "x_high" => Some(Effort::XHigh),
        "max" => Some(Effort::Max),
        "ultra" => Some(Effort::Ultra),
        _ => None,
    }
}
