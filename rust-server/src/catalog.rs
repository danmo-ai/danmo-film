use std::{
    collections::BTreeMap,
    path::{Path, PathBuf},
    time::{SystemTime, UNIX_EPOCH},
};

use reqwest::Url;
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};

const INDEX_CACHE_FILE: &str = "providers-index.json";

#[derive(Debug, thiserror::Error)]
pub enum CatalogError {
    #[error("invalid provider id: {0}")]
    InvalidProvider(String),
    #[error("catalog HTTP error: {0}")]
    Http(#[from] reqwest::Error),
    #[error("catalog IO error: {0}")]
    Io(#[from] std::io::Error),
    #[error("catalog JSON error: {0}")]
    Json(#[from] serde_json::Error),
    #[error("{0}")]
    Unavailable(String),
}

#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct CatalogProvider {
    pub id: String,
    pub name: String,
    pub doc: String,
    pub env: Vec<String>,
    pub hash: String,
    pub bytes: u64,
    pub model_count: usize,
    pub types: Vec<String>,
}

#[derive(Debug, Clone, Default, Deserialize)]
struct ProviderIndex {
    #[allow(dead_code)]
    version: u32,
    providers: BTreeMap<String, CatalogProvider>,
}

#[derive(Debug, Clone, Serialize)]
pub struct CatalogModel {
    pub id: String,
    pub name: String,
    #[serde(rename = "type")]
    pub model_type: String,
    pub family: String,
    pub status: String,
    pub release_date: String,
    pub modalities: Value,
    pub capabilities: Value,
    pub cost: Value,
    pub limit: Value,
    pub api: Value,
    pub canonical_id: String,
    pub recommended_api: String,
}

#[derive(Clone)]
pub struct ModelCatalog {
    cache_dir: PathBuf,
    base_url: Url,
    http: reqwest::Client,
}

impl ModelCatalog {
    pub fn with_base_url(
        cache_dir: impl Into<PathBuf>,
        base_url: &str,
    ) -> Result<Self, CatalogError> {
        let cache_dir = cache_dir.into();
        std::fs::create_dir_all(&cache_dir)?;
        let mut base_url =
            Url::parse(base_url).map_err(|_| CatalogError::InvalidProvider(base_url.into()))?;
        if !base_url.path().ends_with('/') {
            let path = format!("{}/", base_url.path());
            base_url.set_path(&path);
        }
        Ok(Self {
            cache_dir,
            base_url,
            http: reqwest::Client::new(),
        })
    }

    pub async fn list_providers(
        &self,
        force_refresh: bool,
        model_type: Option<&str>,
    ) -> Result<Vec<CatalogProvider>, CatalogError> {
        let mut providers = if !force_refresh {
            self.read_cached_index()?.unwrap_or_default()
        } else {
            Vec::new()
        };
        if providers.is_empty() || force_refresh {
            providers = match self.fetch_index().await {
                Ok(entries) => entries,
                Err(error) => {
                    if let Some(cached) = self.read_cached_index()? {
                        cached
                    } else {
                        return Err(error);
                    }
                }
            };
        }
        if let Some(model_type) = model_type.filter(|value| !value.is_empty()) {
            providers.retain(|provider| provider.types.iter().any(|item| item == model_type));
        }
        providers.sort_by(|a, b| a.id.cmp(&b.id));
        Ok(providers)
    }

    pub async fn provider_models(
        &self,
        provider_id: &str,
        force_refresh: bool,
        model_type: Option<&str>,
    ) -> Result<Vec<CatalogModel>, CatalogError> {
        validate_provider(provider_id)?;
        let document = self.provider_document(provider_id, force_refresh).await?;
        models_from_document(&document, model_type)
    }

    pub async fn provider_document(
        &self,
        provider_id: &str,
        force_refresh: bool,
    ) -> Result<Value, CatalogError> {
        validate_provider(provider_id)?;
        let path = self.cache_dir.join(format!("{provider_id}.json"));
        if !force_refresh {
            if let Some(value) = read_json(&path)? {
                return Ok(value);
            }
        }
        match self.fetch_provider(provider_id).await {
            Ok(value) => Ok(value),
            Err(error) => {
                if let Some(value) = read_json(&path)? {
                    Ok(value)
                } else {
                    Err(error)
                }
            }
        }
    }

    fn read_cached_index(&self) -> Result<Option<Vec<CatalogProvider>>, CatalogError> {
        let path = self.cache_dir.join(INDEX_CACHE_FILE);
        match read_json(&path)? {
            Some(value) => Ok(Some(parse_index(value)?)),
            None => Ok(None),
        }
    }

    async fn fetch_index(&self) -> Result<Vec<CatalogProvider>, CatalogError> {
        let url = self
            .base_url
            .join("index.json")
            .map_err(|error| CatalogError::Unavailable(error.to_string()))?;
        let response = self.http.get(url).send().await?.error_for_status()?;
        let bytes = response.bytes().await?;
        let value: Value = serde_json::from_slice(&bytes)?;
        parse_index(value)?;
        atomic_write(&self.cache_dir.join(INDEX_CACHE_FILE), &bytes)?;
        self.ensure_local_make_in_index()?;
        self.read_cached_index()?.ok_or_else(|| {
            CatalogError::Unavailable("catalog index cache missing after refresh".into())
        })
    }

    fn ensure_local_make_in_index(&self) -> Result<(), CatalogError> {
        append_local_make_provider(&self.cache_dir)
    }

    async fn fetch_provider(&self, provider_id: &str) -> Result<Value, CatalogError> {
        let url = self
            .base_url
            .join(&format!("providers/{provider_id}.json"))
            .map_err(|error| CatalogError::Unavailable(error.to_string()))?;
        let response = self.http.get(url).send().await?.error_for_status()?;
        let bytes = response.bytes().await?;
        let value: Value = serde_json::from_slice(&bytes)?;
        atomic_write(&self.cache_dir.join(format!("{provider_id}.json")), &bytes)?;
        let _ = SystemTime::now().duration_since(UNIX_EPOCH);
        Ok(value)
    }
}

pub fn append_local_make_provider(cache_dir: &Path) -> Result<(), CatalogError> {
    let path = cache_dir.join(INDEX_CACHE_FILE);
    let Some(mut value) = read_json(&path)? else {
        return Ok(());
    };
    let Some(providers) = value.get_mut("providers").and_then(Value::as_object_mut) else {
        return Err(CatalogError::Unavailable(
            "catalog index missing providers".into(),
        ));
    };
    providers.insert("danmo-make".into(), local_make_index_entry(cache_dir)?);
    let bytes = serde_json::to_vec(&value)?;
    atomic_write(&path, &bytes)
}

fn local_make_index_entry(cache_dir: &Path) -> Result<Value, CatalogError> {
    let shard = cache_dir.join("danmo-make.json");
    let mut model_count = 0usize;
    let mut types = vec![
        "image".to_string(),
        "video".to_string(),
        "speech".to_string(),
    ];
    let mut bytes = 0u64;
    if let Some(document) = read_json(&shard)? {
        if let Some(models) = document.get("models").and_then(Value::as_object) {
            model_count = models.len();
            let mut found = Vec::new();
            for model in models.values() {
                if let Some(model_type) = model.get("type").and_then(Value::as_str) {
                    if !found.iter().any(|item| item == model_type) {
                        found.push(model_type.to_string());
                    }
                }
            }
            if !found.is_empty() {
                found.sort();
                types = found;
            }
        }
        bytes = std::fs::metadata(&shard)?.len();
    }
    Ok(json!({
        "id": "danmo-make",
        "name": "Danmo Make",
        "doc": "",
        "env": [],
        "hash": "",
        "bytes": bytes,
        "model_count": model_count,
        "types": types,
    }))
}

fn parse_index(value: Value) -> Result<Vec<CatalogProvider>, CatalogError> {
    let index: ProviderIndex = serde_json::from_value(value)?;
    let mut entries: Vec<CatalogProvider> = index
        .providers
        .into_iter()
        .map(|(key, mut entry)| {
            if entry.id.is_empty() {
                entry.id = key;
            }
            entry
        })
        .collect();
    entries.sort_by(|a, b| a.id.cmp(&b.id));
    Ok(entries)
}

pub fn models_from_document(
    document: &Value,
    model_type: Option<&str>,
) -> Result<Vec<CatalogModel>, CatalogError> {
    let mut models = parse_models(document)?;
    if let Some(model_type) = model_type.filter(|value| !value.is_empty()) {
        models.retain(|model| model.model_type == model_type);
    }
    models.sort_by(|a, b| a.id.cmp(&b.id));
    Ok(models)
}

fn parse_models(document: &Value) -> Result<Vec<CatalogModel>, CatalogError> {
    let models = document
        .get("models")
        .and_then(Value::as_object)
        .ok_or_else(|| CatalogError::Unavailable("provider shard missing models".into()))?;
    let mut out = Vec::new();
    for (key, value) in models {
        let id = value
            .get("id")
            .and_then(Value::as_str)
            .unwrap_or(key)
            .to_string();
        out.push(CatalogModel {
            id,
            name: value
                .get("name")
                .and_then(Value::as_str)
                .unwrap_or(key)
                .to_string(),
            model_type: value
                .get("type")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string(),
            family: value
                .get("family")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string(),
            status: value
                .get("status")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string(),
            release_date: value
                .get("release_date")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string(),
            modalities: value.get("modalities").cloned().unwrap_or(Value::Null),
            capabilities: value.get("capabilities").cloned().unwrap_or(Value::Null),
            cost: value.get("cost").cloned().unwrap_or(Value::Null),
            limit: value.get("limit").cloned().unwrap_or(Value::Null),
            api: value.get("api").cloned().unwrap_or(Value::Null),
            canonical_id: value
                .get("canonical_id")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string(),
            recommended_api: value
                .get("recommended_api")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string(),
        });
    }
    Ok(out)
}

fn validate_provider(provider_id: &str) -> Result<(), CatalogError> {
    if provider_id.is_empty()
        || !provider_id
            .chars()
            .all(|ch| ch.is_ascii_alphanumeric() || ch == '-' || ch == '_' || ch == '.')
    {
        return Err(CatalogError::InvalidProvider(provider_id.into()));
    }
    Ok(())
}

fn read_json(path: &Path) -> Result<Option<Value>, CatalogError> {
    if !path.exists() {
        return Ok(None);
    }
    Ok(Some(serde_json::from_slice(&std::fs::read(path)?)?))
}

fn atomic_write(path: &Path, bytes: &[u8]) -> Result<(), CatalogError> {
    let tmp = path.with_extension("json.tmp");
    std::fs::write(&tmp, bytes)?;
    std::fs::rename(tmp, path)?;
    Ok(())
}

#[derive(Debug, Clone, Serialize)]
pub struct FilmVendorMap {
    pub catalog_provider_id: String,
    pub film_vendor: String,
    pub media: String,
    pub plan: bool,
    pub supported: bool,
    pub base_url: String,
    pub note: String,
}

fn catalog_media(media: &str) -> &str {
    if media == "speech" {
        "audio"
    } else {
        media
    }
}

pub fn film_vendor_map(catalog_provider_id: &str, media: &str) -> FilmVendorMap {
    let media_key = catalog_media(media);
    let plan = catalog_provider_id.contains("coding-plan")
        || catalog_provider_id.contains("token-plan")
        || catalog_provider_id.contains("step-plan");
    let (film_vendor, supported, base_url, note) = match (catalog_provider_id, media_key) {
        ("danmo-make", "image" | "video" | "audio") => (
            "danmo-make",
            true,
            "http://127.0.0.1:7800",
            "Local Make provider. Models come from vendor live refresh.",
        ),
        ("danmo-make", _) => (
            "",
            false,
            "",
            "Danmo Make is a local image/video/audio provider",
        ),
        ("volcengine", _) => (
            "volcengine",
            true,
            "https://ark.cn-beijing.volces.com",
            "",
        ),
        ("alibaba-cn" | "alibaba", _) => (
            "dashscope",
            true,
            "https://dashscope.aliyuncs.com",
            "",
        ),
        ("alibaba-token-plan-cn" | "alibaba-token-plan", "chat") => (
            "dashscope",
            true,
            "https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
            "Plan host and key stay on the Token Plan connection",
        ),
        ("alibaba-token-plan-cn" | "alibaba-token-plan", _) => (
            "dashscope",
            true,
            "https://token-plan.cn-beijing.maas.aliyuncs.com",
            "Plan host and key stay on the Token Plan connection",
        ),
        ("minimax-cn" | "minimax", _) => ("minimax", true, "https://api.minimax.chat", ""),
        ("openai", "video") => ("", false, "", "OpenAI is not a Film video vendor"),
        ("openai", _) => ("openai", true, "https://api.openai.com/v1", ""),
        ("volcengine-coding-plan", _) => (
            "",
            false,
            "",
            "Coding Plan uses a different key and must not be filled into the open-platform endpoint",
        ),
        _ if plan => (
            "",
            false,
            "",
            "Plan providers stay separate from open-platform connections",
        ),
        _ => (
            "",
            false,
            "",
            "Catalog identity only; live refresh still decides generation parameters",
        ),
    };
    FilmVendorMap {
        catalog_provider_id: catalog_provider_id.into(),
        film_vendor: film_vendor.into(),
        media: media.into(),
        plan,
        supported,
        base_url: base_url.into(),
        note: note.into(),
    }
}

pub fn cached_provider_document(provider_id: &str) -> Result<Value, CatalogError> {
    validate_provider(provider_id)?;
    let path = crate::paths::catalog_cache_dir().join(format!("{provider_id}.json"));
    read_json(&path)?.ok_or_else(|| {
        CatalogError::Unavailable(format!(
            "models.dev cache for {provider_id} is missing; open settings so the catalog can load"
        ))
    })
}

pub fn settings_metadata_from_catalog(
    provider_name: &str,
    catalog_provider_id: &str,
    base_url: &str,
    env: &Value,
    film_type: &str,
    document: &Value,
    model_id: &str,
) -> Result<Option<Value>, String> {
    let Some(model) = document
        .get("models")
        .and_then(Value::as_object)
        .and_then(|models| models.get(model_id))
        .cloned()
    else {
        return Ok(None);
    };
    let mut provider = document.clone();
    if let Some(object) = provider.as_object_mut() {
        object.remove("models");
        if object
            .get("id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .is_empty()
        {
            object.insert("id".into(), json!(catalog_provider_id));
        }
    }
    let adapted = model_client::metadata::MetadataAdapter::adapt(
        &crate::model_metadata::ModelsDevV2Adapter,
        crate::model_metadata::ModelsDevV2Input { provider, model },
    )
    .map_err(|error| error.to_string())?;
    let mut metadata = serde_json::to_value(adapted).map_err(|error| error.to_string())?;
    let catalog_name = document
        .get("name")
        .and_then(Value::as_str)
        .unwrap_or(catalog_provider_id);
    metadata["provider"]["id"] = json!(catalog_provider_id);
    metadata["provider"]["name"] = json!(if provider_name.trim().is_empty() {
        catalog_name
    } else {
        provider_name
    });
    metadata["provider"]["api"] = json!(base_url);
    if env.as_array().is_some_and(|items| !items.is_empty()) {
        metadata["provider"]["env"] = env.clone();
    }
    metadata["model"]["extra"]["type"] = json!(film_type);
    Ok(Some(metadata))
}

pub fn local_make_provider() -> CatalogProvider {
    CatalogProvider {
        id: "danmo-make".into(),
        name: "Danmo Make".into(),
        doc: String::new(),
        env: vec![],
        hash: String::new(),
        bytes: 0,
        model_count: 0,
        types: vec![
            "chat".into(),
            "image".into(),
            "video".into(),
            "speech".into(),
        ],
    }
}

#[cfg(test)]
mod tests {
    use super::{append_local_make_provider, film_vendor_map, settings_metadata_from_catalog};
    use serde_json::json;
    use std::fs;

    #[test]
    fn token_plan_audio_accepts_speech_media() {
        let mapped = film_vendor_map("alibaba-token-plan-cn", "speech");
        assert!(mapped.supported);
        assert_eq!(mapped.film_vendor, "dashscope");
        assert_eq!(
            mapped.base_url,
            "https://token-plan.cn-beijing.maas.aliyuncs.com"
        );
        let chat = film_vendor_map("alibaba-token-plan-cn", "chat");
        assert!(chat.supported);
        assert_eq!(
            chat.base_url,
            "https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
        );
    }

    #[test]
    fn catalog_chat_metadata_keeps_limits_and_tool_calling() {
        let document = json!({
            "id": "alibaba-token-plan-cn",
            "name": "Alibaba Token Plan (China)",
            "env": ["ALIBABA_TOKEN_PLAN_API_KEY"],
            "models": {
                "qwen4-max": {
                    "id": "qwen4-max",
                    "canonical_id": "alibaba/qwen4-max",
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
                        "messages": { "base_url": "https://example.test/apps/anthropic/v1" },
                        "chat-completions": {
                            "base_url": "https://example.test/compatible-mode/v1",
                            "compatibility": { "reasoning_field": "reasoning_content" }
                        }
                    },
                    "recommended_api": "chat-completions"
                }
            }
        });
        let metadata = settings_metadata_from_catalog(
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
        assert_eq!(metadata["model"]["limit"]["context"], 1000000);
        assert_eq!(metadata["model"]["limit"]["output"], 262144);
        assert_eq!(metadata["model"]["capabilities"]["tool_call"], true);
        assert_eq!(metadata["model"]["capabilities"]["reasoning"], true);
        assert!(metadata["model"]["api"]
            .as_array()
            .unwrap()
            .iter()
            .any(|api| api["protocol"] == "chat-completions"));
        let parsed: model_client::ProviderModelMetadata =
            serde_json::from_value(metadata.clone()).unwrap();
        assert_eq!(parsed.model.capabilities.tool_call, Some(true));
        assert_eq!(
            metadata["model"]["capabilities"]["reasoning_options"][0]["values"],
            json!([null, "low", "high", "x_high"])
        );
        assert!(settings_metadata_from_catalog(
            "百炼 Token Plan",
            "alibaba-token-plan-cn",
            "https://token-plan.example/compatible-mode/v1",
            &json!([]),
            "chat",
            &document,
            "missing-model",
        )
        .unwrap()
        .is_none());
    }

    #[test]
    fn index_refresh_appends_danmo_make() {
        let dir = std::env::temp_dir().join(format!("film-catalog-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        fs::write(
            dir.join("providers-index.json"),
            r#"{"version":1,"providers":{"deepseek":{"id":"deepseek","name":"DeepSeek","types":["chat"]}}}"#,
        )
        .unwrap();
        fs::write(
            dir.join("danmo-make.json"),
            r#"{"id":"danmo-make","name":"Danmo Make","models":{"z-image-turbo":{"id":"z-image-turbo","type":"image","name":"Z-Image Turbo"}}}"#,
        )
        .unwrap();
        append_local_make_provider(&dir).unwrap();
        let index: serde_json::Value =
            serde_json::from_slice(&fs::read(dir.join("providers-index.json")).unwrap()).unwrap();
        assert_eq!(index["providers"]["deepseek"]["id"], "deepseek");
        assert_eq!(index["providers"]["danmo-make"]["id"], "danmo-make");
        assert_eq!(index["providers"]["danmo-make"]["model_count"], 1);
        assert_eq!(index["providers"]["danmo-make"]["types"], json!(["image"]));
        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn danmo_make_maps_media_vendors_only() {
        assert!(film_vendor_map("danmo-make", "video").supported);
        assert!(!film_vendor_map("danmo-make", "chat").supported);
        assert!(!film_vendor_map("volcengine-coding-plan", "chat").supported);
    }
}
