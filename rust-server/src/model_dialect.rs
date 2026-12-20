//! Host-owned catalog → dialect mapping.
//! model-client executes an explicit dialect or the protocol standard.

use model_client::Protocol;

pub fn canonical_vendor(catalog_provider_id: &str) -> &str {
    match catalog_provider_id {
        "alibaba-cn"
        | "alibaba-coding-plan"
        | "alibaba-coding-plan-cn"
        | "alibaba-token-plan"
        | "alibaba-token-plan-cn"
        | "dashscope" => "alibaba",
        "kimi-code-plan" | "kimi-code-plan-cn" | "moonshotai-cn" => "moonshotai",
        "minimax-cn" => "minimax",
        "zai" | "zhipuai" | "zhipuai-cn" => "zhipu",
        other => other,
    }
}

#[derive(Clone, Copy)]
enum ModelMatch {
    Any,
    Exact(&'static str),
    Prefix(&'static str),
}

#[derive(Clone, Copy)]
struct Binding {
    vendor: &'static str,
    model: ModelMatch,
    protocol: Protocol,
    dialect: &'static str,
}

fn bindings() -> Vec<Binding> {
    use ModelMatch::{Any, Exact, Prefix};
    use Protocol::{AnthropicMessages, OpenAiChat, OpenAiResponses};
    vec![
        Binding {
            vendor: "deepseek",
            model: Any,
            protocol: OpenAiChat,
            dialect: "deepseek",
        },
        Binding {
            vendor: "moonshotai",
            model: Any,
            protocol: OpenAiChat,
            dialect: "kimi",
        },
        Binding {
            vendor: "moonshotai",
            model: Exact("kimi-code"),
            protocol: OpenAiChat,
            dialect: "kimi_code",
        },
        Binding {
            vendor: "moonshotai",
            model: Exact("kimi-for-coding"),
            protocol: OpenAiChat,
            dialect: "kimi_code",
        },
        Binding {
            vendor: "moonshotai",
            model: Prefix("kimi-k2.7-code"),
            protocol: OpenAiChat,
            dialect: "kimi_code",
        },
        Binding {
            vendor: "moonshotai",
            model: Prefix("kimi-k3"),
            protocol: OpenAiChat,
            dialect: "kimi_k3",
        },
        Binding {
            vendor: "zhipu",
            model: Any,
            protocol: OpenAiChat,
            dialect: "glm",
        },
        Binding {
            vendor: "minimax",
            model: Any,
            protocol: OpenAiChat,
            dialect: "minimax",
        },
        Binding {
            vendor: "minimax",
            model: Any,
            protocol: AnthropicMessages,
            dialect: "minimax",
        },
        Binding {
            vendor: "xai",
            model: Any,
            protocol: OpenAiChat,
            dialect: "grok",
        },
        Binding {
            vendor: "qianfan",
            model: Any,
            protocol: OpenAiChat,
            dialect: "qianfan",
        },
        Binding {
            vendor: "hunyuan",
            model: Any,
            protocol: OpenAiChat,
            dialect: "hunyuan",
        },
        Binding {
            vendor: "alibaba",
            model: Prefix("qwen"),
            protocol: OpenAiChat,
            dialect: "qwen",
        },
        Binding {
            vendor: "alibaba",
            model: Prefix("qwen"),
            protocol: OpenAiResponses,
            dialect: "qwen",
        },
        Binding {
            vendor: "alibaba",
            model: Prefix("ernie"),
            protocol: OpenAiChat,
            dialect: "qianfan_ernie",
        },
    ]
}

fn family_version(value: &str) -> Option<(&str, f64, &str)> {
    let start = value.find(|ch: char| ch.is_ascii_digit())?;
    let rest = &value[start..];
    let end = rest
        .find(|ch: char| !ch.is_ascii_digit() && ch != '.')
        .unwrap_or(rest.len());
    let token = &rest[..end];
    if token.ends_with('.') {
        return None;
    }
    let version = token.parse::<f64>().ok()?;
    Some((&value[..start], version, &rest[end..]))
}

fn match_name(model: ModelMatch) -> Option<&'static str> {
    match model {
        ModelMatch::Exact(name) | ModelMatch::Prefix(name) => Some(name),
        ModelMatch::Any => None,
    }
}

/// Dialect id for a catalog model, or None for the protocol standard.
pub fn resolve_dialect(
    catalog_provider_id: &str,
    model_id: &str,
    protocol: Protocol,
) -> Option<String> {
    let vendor = canonical_vendor(catalog_provider_id);
    let scoped: Vec<Binding> = bindings()
        .into_iter()
        .filter(|binding| binding.vendor == vendor && binding.protocol == protocol)
        .collect();
    let qualify = |dialect: &str| format!("{}/{}", protocol.as_str(), dialect);
    if let Some(binding) = scoped
        .iter()
        .rev()
        .find(|binding| matches!(binding.model, ModelMatch::Exact(name) if name == model_id))
    {
        return Some(qualify(binding.dialect));
    }
    if let Some(binding) = scoped
        .iter()
        .filter_map(|binding| match binding.model {
            ModelMatch::Prefix(prefix) if model_id.starts_with(prefix) => {
                Some((prefix.len(), binding))
            }
            _ => None,
        })
        .max_by_key(|(len, _)| *len)
        .map(|(_, binding)| binding)
    {
        return Some(qualify(binding.dialect));
    }
    if let Some((stem, version, tail)) = family_version(model_id) {
        if let Some(binding) = scoped
            .iter()
            .filter_map(|binding| {
                let name = match_name(binding.model)?;
                let (donor_stem, donor_version, donor_tail) = family_version(name)?;
                (donor_stem == stem && donor_tail == tail && donor_version <= version)
                    .then_some((donor_version, binding))
            })
            .max_by(|(left, _), (right, _)| left.total_cmp(right))
            .map(|(_, binding)| binding)
        {
            return Some(qualify(binding.dialect));
        }
    }
    scoped
        .iter()
        .rev()
        .find(|binding| matches!(binding.model, ModelMatch::Any))
        .map(|binding| qualify(binding.dialect))
}

/// Use the canonical model name only when it belongs to the connection vendor.
pub fn mapped_chat_dialect(
    catalog_provider_id: &str,
    model_id: &str,
    canonical_id: Option<&str>,
    protocol: Protocol,
) -> Option<String> {
    let vendor = canonical_vendor(catalog_provider_id);
    let lookup_model = canonical_id
        .and_then(|value| value.split_once('/'))
        .filter(|(canonical_vendor, model)| !model.is_empty() && canonical_vendor == &vendor)
        .map(|(_, model)| model)
        .unwrap_or(model_id);
    resolve_dialect(vendor, lookup_model, protocol)
}

pub fn media_protocol_id(
    vendor: &str,
    catalog_provider_id: &str,
    kind: &str,
) -> Result<String, String> {
    let vendor = if vendor.trim().is_empty() {
        catalog_provider_id
    } else {
        vendor
    };
    let id = match (vendor, kind) {
        ("danmo-make" | "danmo_make", _) => "danmo_make",
        ("dashscope" | "alibaba" | "alibaba-cn", "video") => "alibaba_video_synthesis",
        ("dashscope" | "alibaba" | "alibaba-cn", "image") => "alibaba_image",
        ("dashscope" | "alibaba" | "alibaba-cn", "speech" | "audio") => "alibaba_speech",
        ("volcengine", "video") => "volcengine_video",
        ("volcengine", "image") => "volcengine_image",
        ("volcengine", "speech" | "audio") => "volcengine_speech",
        ("minimax" | "minimax-cn", "video") => "minimax_hailuo_video",
        ("minimax" | "minimax-cn", "image") => "minimax_image",
        ("minimax" | "minimax-cn", "speech" | "audio") => "minimax_speech",
        ("openai", "image") => "openai_image",
        ("openai", "speech" | "audio") => "openai_speech",
        _ => {
            return Err(format!(
                "no model-client media protocol for {vendor}/{kind}"
            ))
        }
    };
    Ok(id.into())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn qwen4_and_kimi_plan_aliases_map() {
        assert_eq!(
            mapped_chat_dialect(
                "alibaba-token-plan-cn",
                "qwen4-max",
                Some("alibaba/qwen4-max"),
                Protocol::OpenAiChat
            )
            .as_deref(),
            Some("openai_chat/qwen")
        );
        assert_eq!(
            mapped_chat_dialect(
                "kimi-code-plan-cn",
                "k3-256k",
                Some("moonshotai/kimi-k3"),
                Protocol::OpenAiChat
            )
            .as_deref(),
            Some("openai_chat/kimi_k3")
        );
        assert_eq!(
            mapped_chat_dialect(
                "alibaba-token-plan-cn",
                "kimi-k3",
                Some("moonshotai/kimi-k3"),
                Protocol::OpenAiChat
            ),
            None
        );
    }
}
