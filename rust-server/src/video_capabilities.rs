use model_types::{MediaCapability, MediaKind};
use serde_json::{json, Map, Value};

use crate::video_prompt::Dialect;

const TABLE: &str = include_str!("video_capabilities.json");

#[derive(Debug, Clone)]
pub struct VideoModelSpec {
    pub capability: MediaCapability,
    pub dialect: Dialect,
    /// The table or the user's settings describe this exact model.
    pub verified: bool,
    /// Adapters the model needs when it is given reference images.
    pub reference_adapters: Vec<String>,
    pub requires_first_frame: bool,
    /// One request can hold several shots with cuts between them.
    pub multi_shot: bool,
}

pub fn spec_for(
    protocol_id: &str,
    model_id: &str,
    user_override: Option<&Value>,
) -> Result<VideoModelSpec, String> {
    let table: Value = serde_json::from_str(TABLE).map_err(|error| error.to_string())?;
    let bare = model_id.split(':').next().unwrap_or(model_id);
    let entry = table["entries"].as_array().and_then(|rows| {
        rows.iter().find(|row| {
            row["protocol"] == protocol_id
                && row["models"].as_array().is_some_and(|models| {
                    models
                        .iter()
                        .filter_map(Value::as_str)
                        .any(|known| same_model(bare, known))
                })
        })
    });
    let user = user_override.and_then(Value::as_object);
    let mut facts = match entry {
        Some(row) => row["capability"].as_object().cloned().unwrap_or_default(),
        None => protocol_defaults(protocol_id, model_id, user.is_some())?,
    };
    if let Some(user) = user {
        for (key, value) in user {
            facts.insert(key.clone(), value.clone());
        }
    }
    let list = |key: &str| -> Vec<String> {
        user.and_then(|user| user.get(key))
            .or_else(|| entry.and_then(|row| row.get(key)))
            .and_then(Value::as_array)
            .map(|rows| {
                rows.iter()
                    .filter_map(Value::as_str)
                    .map(str::to_string)
                    .collect()
            })
            .unwrap_or_default()
    };
    let reference_adapters = list("reference_adapters");
    let requires_first_frame = user
        .and_then(|user| user.get("requires_first_frame"))
        .or_else(|| entry.and_then(|row| row.get("requires_first_frame")))
        .and_then(Value::as_bool)
        .unwrap_or(false);
    let multi_shot = user
        .and_then(|user| user.get("multi_shot"))
        .or_else(|| entry.and_then(|row| row["capability"].get("multi_shot")))
        .and_then(Value::as_bool)
        .unwrap_or(false);
    facts.remove("multi_shot");
    facts.remove("reference_adapters");
    facts.remove("requires_first_frame");
    facts.insert("model_id".into(), json!(model_id));
    facts.insert("kind".into(), json!(MediaKind::Video));
    let capability: MediaCapability = serde_json::from_value(Value::Object(facts))
        .map_err(|error| format!("video capability for {model_id}: {error}"))?;
    Ok(VideoModelSpec {
        capability,
        dialect: Dialect::for_protocol(protocol_id),
        verified: entry.is_some() || user.is_some(),
        reference_adapters,
        requires_first_frame,
        multi_shot,
    })
}

/// Exact id, or the id followed by a `-YYMMDD` release date.
fn same_model(model: &str, known: &str) -> bool {
    model == known
        || model
            .strip_prefix(known)
            .and_then(|rest| rest.strip_prefix('-'))
            .is_some_and(|date| date.len() >= 6 && date.bytes().all(|b| b.is_ascii_digit()))
}

fn protocol_defaults(
    protocol_id: &str,
    model_id: &str,
    has_override: bool,
) -> Result<Map<String, Value>, String> {
    let facts = match protocol_id {
        "volcengine_video" | "alibaba_video_synthesis" => json!({
            "first_frame": true, "last_frame": true, "reference_image": true,
            "reference_video": true, "reference_audio": true, "native_audio": true,
        }),
        "minimax_hailuo_video" => json!({
            "first_frame": true, "last_frame": true, "reference_image": true,
            "reference_video": true, "reference_audio": true, "native_audio": true,
            "first_frame_sets_aspect": true,
        }),
        "danmo_make" if has_override => json!({}),
        "danmo_make" => {
            return Err(format!(
                "Make 视频模型 {model_id} 没有能力记录（需要 fps 等）。请在设置文件的该模型上添加 capability"
            ))
        }
        other => return Err(format!("video protocol {other} has no capability record")),
    };
    Ok(facts.as_object().cloned().unwrap_or_default())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn dated_release_matches_and_variants_do_not() {
        let spec = spec_for("volcengine_video", "doubao-seedance-2-0-260128", None).unwrap();
        assert!(spec.verified);
        assert_eq!(spec.capability.max_duration_sec, Some(15.0));
        let fast = spec_for("volcengine_video", "doubao-seedance-2-0-fast", None).unwrap();
        assert_eq!(fast.capability.supported_resolutions, vec!["480P", "720P"]);
        let unknown = spec_for("volcengine_video", "doubao-seedance-9-0", None).unwrap();
        assert!(!unknown.verified);
        assert!(unknown.capability.max_duration_sec.is_none());
    }

    #[test]
    fn settings_override_the_table_and_make_needs_facts() {
        let spec = spec_for(
            "alibaba_video_synthesis",
            "wan3.0-video",
            Some(&json!({ "max_duration_sec": 10 })),
        )
        .unwrap();
        assert_eq!(spec.capability.max_duration_sec, Some(10.0));
        assert_eq!(spec.capability.min_duration_sec, Some(2.0));
        assert!(spec_for("danmo_make", "my-model", None).is_err());
        let ltx = spec_for("danmo_make", "ltx-2.5-distilled", None).unwrap();
        assert_eq!(ltx.reference_adapters, vec!["ltx25-msr-lora"]);
    }

    #[test]
    fn happywan_supports_multi_shot_groups() {
        let spec = spec_for("alibaba_video_synthesis", "happywan", None).unwrap();
        assert!(spec.verified);
        assert!(spec.multi_shot);
        assert_eq!(spec.capability.min_duration_sec, Some(2.0));
        assert_eq!(spec.capability.max_duration_sec, Some(45.0));
        assert_eq!(spec.capability.max_reference_images, Some(50));
    }

    #[test]
    fn recent_seedance_and_wan_variants_match_vendor_limits() {
        let flash = spec_for("volcengine_video", "doubao-seedance-2-6-flash", None).unwrap();
        assert!(flash.multi_shot);
        assert_eq!(flash.capability.max_duration_sec, Some(30.0));
        assert_eq!(flash.capability.max_reference_images, Some(10));
        assert_eq!(
            flash.capability.supported_resolutions,
            vec!["480P", "720P", "1080P"]
        );
        let old_flash = spec_for("volcengine_video", "doubao-seedance-2-5-flash", None).unwrap();
        assert_eq!(old_flash.capability.max_reference_images, Some(10));

        for model in ["wan2.7-t2v", "wan2.7-i2v", "wan2.6-t2v", "wan2.6-i2v-flash"] {
            let spec = spec_for("alibaba_video_synthesis", model, None).unwrap();
            assert!(spec.verified, "{model}");
            assert!(spec.multi_shot, "{model}");
            assert_eq!(spec.capability.max_duration_sec, Some(15.0), "{model}");
        }
        let prime = spec_for("alibaba_video_synthesis", "happywan-prime", None).unwrap();
        assert!(prime.multi_shot);
        assert!(prime
            .capability
            .supported_resolutions
            .contains(&"4K".into()));
        let horse = spec_for("alibaba_video_synthesis", "happyhorse-1.1-r2v", None).unwrap();
        assert!(horse.verified);
        assert!(!horse.multi_shot);
        assert_eq!(horse.capability.max_reference_images, Some(9));
    }

    #[test]
    fn every_table_row_parses() {
        let table: Value = serde_json::from_str(TABLE).unwrap();
        for row in table["entries"].as_array().unwrap() {
            let protocol = row["protocol"].as_str().unwrap();
            for model in row["models"].as_array().unwrap() {
                spec_for(protocol, model.as_str().unwrap(), None).unwrap();
            }
        }
    }
}
