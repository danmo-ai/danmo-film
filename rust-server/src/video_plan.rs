//! Decides the exact video request for one shot group. Preview and submit both
//! use it, so what the workbench shows is what the vendor receives.

use std::collections::HashMap;

use model_types::VideoRequest;
use serde_json::Value;

use crate::{
    film_settings,
    library::{find_episode, get_series, reference_bindings},
    speech,
    video_capabilities::{spec_for, VideoModelSpec},
};

pub const DEFAULT_OUTPUT_SIZE: &str = "720x1280";

const TIERS: [&str; 6] = ["480P", "720P", "768P", "1080P", "2K", "4K"];

const RATIOS: [(&str, f64); 6] = [
    ("9:16", 9.0 / 16.0),
    ("16:9", 16.0 / 9.0),
    ("1:1", 1.0),
    ("3:4", 3.0 / 4.0),
    ("4:3", 4.0 / 3.0),
    ("21:9", 21.0 / 9.0),
];

#[derive(Debug, Clone)]
pub struct VideoPlan {
    /// Reference fields hold Film asset ids until they are staged.
    pub request: VideoRequest,
    pub planned_duration_sec: f64,
    pub needs_audio_track: bool,
    pub warnings: Vec<String>,
    pub blockers: Vec<String>,
}

pub struct PlanInput<'a> {
    pub pipe: &'a Value,
    pub group: &'a Value,
    pub spec: &'a VideoModelSpec,
    pub model_id: &'a str,
    pub prompt: String,
    pub package_reference_ids: Vec<String>,
    /// Workbench bindings; they win over the look fields in the pipeline.
    pub bindings: HashMap<(String, String), String>,
    pub output_size: &'a str,
}

#[derive(Debug, Clone)]
pub struct VideoTarget {
    pub profile: String,
    pub profile_id: String,
    pub model_id: String,
}

pub fn video_target(model_profile: &str) -> Result<VideoTarget, String> {
    let profile = if model_profile.trim().is_empty() {
        film_settings::default_media_model("video")
    } else {
        model_profile.trim().to_string()
    };
    let (profile_id, model_id) = profile
        .split_once('/')
        .ok_or_else(|| format!("model profile must be profile_id/model_id, got {profile}"))?;
    Ok(VideoTarget {
        profile_id: profile_id.to_string(),
        model_id: model_id.to_string(),
        profile: profile.clone(),
    })
}

pub fn plan_group(
    episode_id: &str,
    group: &Value,
    pipe: &Value,
    model_profile: &str,
    output_size: &str,
) -> Result<(VideoTarget, VideoPlan), String> {
    let target = video_target(model_profile)?;
    let protocol =
        film_settings::saved_media_protocol(&target.profile_id, &target.model_id, "video")?;
    let user = film_settings::saved_model_capability(&target.profile_id, &target.model_id)?;
    let spec = spec_for(&protocol, &target.model_id, user.as_ref())?;
    let size = episode_output_size(episode_id, output_size);
    let plan = build_plan(PlanInput {
        pipe,
        group,
        spec: &spec,
        model_id: &target.model_id,
        prompt: crate::media_runtime::assemble_group_prompt(pipe, group),
        package_reference_ids: crate::media_runtime::package_reference_ids(group),
        bindings: reference_bindings(episode_id)?,
        output_size: &size,
    });
    Ok((target, plan))
}

/// Requested size, else the series setting, else the episode setting, else 9:16.
pub fn episode_output_size(episode_id: &str, requested: &str) -> String {
    if !requested.trim().is_empty() {
        return requested.trim().to_string();
    }
    let episode = find_episode(episode_id).ok().flatten();
    let stored = |value: Option<&Value>| {
        value
            .and_then(|row| row.pointer("/state/output_size"))
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|size| !size.is_empty())
            .map(str::to_string)
    };
    let series = episode
        .as_ref()
        .and_then(|file| file.value.get("series_id").and_then(Value::as_str))
        .and_then(|id| get_series(id).ok().flatten());
    stored(series.as_ref())
        .or_else(|| stored(episode.as_ref().map(|file| &file.value)))
        .unwrap_or_else(|| DEFAULT_OUTPUT_SIZE.to_string())
}

pub fn parse_size(value: &str) -> Option<(u32, u32)> {
    let (width, height) = value.trim().split_once(['x', 'X', '*', '×'])?;
    let width = width.trim().parse().ok()?;
    let height = height.trim().parse().ok()?;
    (width > 0 && height > 0).then_some((width, height))
}

fn tier_of(width: u32, height: u32) -> &'static str {
    match width.min(height) {
        0..=540 => "480P",
        541..=736 => "720P",
        737..=832 => "768P",
        833..=1100 => "1080P",
        1101..=1600 => "2K",
        _ => "4K",
    }
}

fn aspect_of(width: u32, height: u32) -> Option<&'static str> {
    let ratio = f64::from(width) / f64::from(height);
    RATIOS
        .iter()
        .map(|(label, value)| (*label, (ratio - value).abs() / value))
        .min_by(|a, b| a.1.total_cmp(&b.1))
        .filter(|(_, error)| *error < 0.05)
        .map(|(label, _)| label)
}

fn supported_tier(requested: &str, supported: &[String]) -> Option<String> {
    if supported.is_empty() {
        return Some(requested.to_string());
    }
    let rank = |tier: &str| {
        TIERS
            .iter()
            .position(|known| known.eq_ignore_ascii_case(tier))
    };
    let wanted = rank(requested)?;
    supported
        .iter()
        .filter_map(|tier| rank(tier).map(|index| (index, tier)))
        .filter(|(index, _)| *index >= wanted)
        .min_by_key(|(index, _)| *index)
        .map(|(_, tier)| tier.clone())
}

pub fn group_shots<'a>(pipe: &'a Value, group: &Value) -> Vec<&'a Value> {
    let rows = pipe.get("shot_list").and_then(Value::as_array);
    group
        .pointer("/state/shot_ids")
        .and_then(Value::as_array)
        .map(|ids| {
            ids.iter()
                .filter_map(|id| rows?.iter().find(|shot| shot.get("shot_id") == Some(id)))
                .collect()
        })
        .unwrap_or_default()
}

fn text<'a>(value: &'a Value, key: &str) -> &'a str {
    value.get(key).and_then(Value::as_str).unwrap_or("").trim()
}

fn entity<'a>(pipe: &'a Value, collection: &str, id: &str) -> Option<&'a Value> {
    if id.is_empty() {
        return None;
    }
    pipe.get(collection)
        .or_else(|| pipe.pointer(&format!("/entity_registry/{collection}")))
        .and_then(Value::as_array)?
        .iter()
        .find(|row| {
            ["id", "character_id", "location_id", "prop_id"]
                .iter()
                .any(|key| row.get(*key).and_then(Value::as_str) == Some(id))
        })
}

fn film_asset(value: &Value, keys: &[&str]) -> Option<String> {
    keys.iter()
        .filter_map(|key| value.get(*key).and_then(Value::as_str))
        .find(|id| id.starts_with("fas_"))
        .map(str::to_string)
}

fn look<'a>(entity: &'a Value, look_id: &str) -> Option<&'a Value> {
    entity
        .get("looks")
        .and_then(Value::as_array)?
        .iter()
        .find(|row| {
            look_id.is_empty() || text(row, "id") == look_id || text(row, "look_id") == look_id
        })
}

/// The bound asset for one entity look, else the look's own reference field.
fn look_asset(input: &PlanInput, collection: &str, id: &str, look_id: &str) -> Option<String> {
    if let Some(asset) = bound(input, id, look_id) {
        return Some(asset.clone()).filter(|asset| asset.starts_with("fas_"));
    }
    let owner = entity(input.pipe, collection, id)?;
    let look = look(owner, look_id)?;
    film_asset(look, &["wardrobe_ref_asset_id"])
        .or_else(|| identity_front(owner))
        .or_else(|| film_asset(look, &["reference_asset_id"]))
}

fn identity_front(character: &Value) -> Option<String> {
    let views = character.pointer("/identity_sheet/views")?.as_array()?;
    let front = views
        .iter()
        .find(|view| view.get("angle").and_then(Value::as_str) == Some("front"))?;
    film_asset(front, &["asset_id"])
}

fn bound<'a>(input: &'a PlanInput, id: &str, look_id: &str) -> Option<&'a String> {
    let key = |look: &str| (id.to_string(), look.to_string());
    input
        .bindings
        .get(&key(look_id))
        .or_else(|| input.bindings.get(&key("")))
        .or_else(|| {
            // A shot without a look id takes whichever look was bound.
            look_id.is_empty().then(|| {
                input
                    .bindings
                    .iter()
                    .filter(|((entity, _), _)| entity == id)
                    .min_by(|a, b| a.0.cmp(b.0))
                    .map(|(_, asset)| asset)
            })?
        })
}

fn push_unique(ids: &mut Vec<String>, id: String) {
    if id.starts_with("fas_") && !ids.contains(&id) {
        ids.push(id);
    }
}

struct References {
    images: Vec<String>,
    has_cast: bool,
    missing_cast: Vec<String>,
}

fn references(input: &PlanInput) -> References {
    let pipe = input.pipe;
    let mut images = Vec::new();
    let mut missing_cast = Vec::new();
    let mut has_cast = false;
    for id in &input.package_reference_ids {
        push_unique(&mut images, id.clone());
    }
    if let Some(frame) = input
        .group
        .pointer("/state/continuation_frame_asset_ref")
        .and_then(Value::as_str)
    {
        push_unique(&mut images, frame.to_string());
    }
    for shot in group_shots(pipe, input.group) {
        let bindings = shot
            .get("cast_bindings")
            .and_then(Value::as_array)
            .map(Vec::as_slice)
            .unwrap_or_default();
        for binding in bindings {
            let character_id = text(binding, "character_id");
            if character_id.is_empty() {
                continue;
            }
            has_cast = true;
            let look_id = text(binding, "look_id");
            match look_asset(input, "characters", character_id, look_id) {
                Some(asset) => push_unique(&mut images, asset),
                None => {
                    let character = entity(pipe, "characters", character_id);
                    let name = character
                        .map(|row| text(row, "name"))
                        .filter(|name| !name.is_empty())
                        .unwrap_or(character_id);
                    let label = character
                        .and_then(|row| look(row, look_id))
                        .map(|row| text(row, "label"))
                        .unwrap_or("");
                    let who = if label.is_empty() {
                        name.to_string()
                    } else {
                        format!("{name}（{label}）")
                    };
                    if !missing_cast.contains(&who) {
                        missing_cast.push(who);
                    }
                }
            }
        }
        let location_id = text(shot, "location_id");
        let location_look = text(shot, "location_look_id");
        if let Some(asset) = look_asset(input, "locations", location_id, location_look)
            .or_else(|| look_asset(input, "scenes", location_id, location_look))
        {
            push_unique(&mut images, asset);
        }
        if let Some(props) = shot.get("prop_ids").and_then(Value::as_array) {
            for prop_id in props.iter().filter_map(Value::as_str) {
                let asset = match bound(input, prop_id, "") {
                    Some(asset) => Some(asset.clone()),
                    None => entity(pipe, "props", prop_id)
                        .and_then(|row| film_asset(row, &["reference_asset_id"])),
                };
                if let Some(asset) = asset {
                    push_unique(&mut images, asset);
                }
            }
        }
    }
    References {
        images,
        has_cast,
        missing_cast,
    }
}

pub fn build_plan(input: PlanInput) -> VideoPlan {
    let cap = &input.spec.capability;
    let mut warnings = Vec::new();
    let mut blockers = Vec::new();
    if !input.spec.verified {
        warnings.push(format!(
            "模型 {} 不在能力表中，时长与分辨率限制由供应商校验",
            input.model_id
        ));
    }
    if input.prompt.trim().is_empty() {
        blockers.push("镜头组没有可用的提示词".into());
    }

    let planned = input
        .group
        .pointer("/state/duration_sec")
        .and_then(Value::as_f64)
        .unwrap_or(0.0);
    let duration = match cap.generation_duration(planned) {
        Ok(seconds) => {
            if seconds - planned >= 1.0 {
                warnings.push(format!(
                    "模型按 {seconds} 秒生成，成片时裁到计划的 {planned} 秒"
                ));
            }
            Some(seconds)
        }
        Err(error) => {
            blockers.push(error);
            None
        }
    };

    let refs = references(&input);
    if !refs.missing_cast.is_empty() {
        blockers.push(format!(
            "出场角色缺少参考图：{}",
            refs.missing_cast.join("、")
        ));
    }
    let mut images = refs.images;
    if !cap.reference_image && !refs.has_cast && !images.is_empty() {
        warnings.push("该模型不接收参考图，场景与道具参考图未发送".into());
        images.clear();
    }

    let mut resolution = None;
    let mut aspect_ratio = None;
    match parse_size(input.output_size) {
        Some((width, height)) => {
            let wanted = tier_of(width, height);
            match supported_tier(wanted, &cap.supported_resolutions) {
                Some(tier) => {
                    if !tier.eq_ignore_ascii_case(wanted) {
                        warnings.push(format!("模型不支持 {wanted}，按 {tier} 生成"));
                    }
                    resolution = Some(tier);
                }
                None => blockers.push(format!("模型不支持输出尺寸 {}", input.output_size)),
            }
            match aspect_of(width, height) {
                Some(ratio) => aspect_ratio = Some(ratio.to_string()),
                None => blockers.push(format!("输出尺寸 {} 的画幅无法识别", input.output_size)),
            }
        }
        None => blockers.push(format!("输出尺寸 {} 格式应为 宽x高", input.output_size)),
    }

    let lines: Vec<&Value> = group_shots(input.pipe, input.group)
        .into_iter()
        .flat_map(speech::spoken_lines)
        .collect();
    let dubbed = lines.iter().any(|line| speech::audio_asset(line).is_some())
        && lines
            .iter()
            .filter(|line| !speech::is_voiceover(line))
            .all(|line| speech::audio_asset(line).is_some());
    let generate_audio = cap.native_audio && !dubbed;
    let needs_audio_track = !lines.is_empty() && !generate_audio;
    if needs_audio_track && !dubbed {
        warnings.push("该模型不出声，成片前需要先生成对白配音".into());
    }

    if input.spec.requires_first_frame {
        blockers.push("该模型只支持首帧生视频，请先为本镜生成并选定静帧".into());
    }

    let guide = input
        .group
        .pointer("/state/guide_video_asset_ref")
        .and_then(Value::as_str)
        .filter(|id| !id.is_empty())
        .map(str::to_string);
    let adapters = if images.is_empty() {
        Vec::new()
    } else {
        input.spec.reference_adapters.clone()
    };
    let request = VideoRequest {
        model: input.model_id.to_string(),
        prompt: input.prompt,
        duration_sec: duration,
        reference_image_urls: images,
        reference_video_url: guide,
        resolution,
        aspect_ratio,
        fps: cap.fps.first().copied(),
        generate_audio,
        adapters,
        ..Default::default()
    };
    if blockers.is_empty() {
        if let Err(error) = request.validate_capability(cap) {
            blockers.push(error);
        }
    }
    VideoPlan {
        request,
        planned_duration_sec: planned,
        needs_audio_track,
        warnings,
        blockers,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn pipe(cast_asset: &str, line_audio: &str) -> Value {
        json!({
            "entity_registry": {
                "characters": [{"character_id": "chr_a", "name": "周敏", "looks": [
                    {"look_id": "clk_a", "label": "病号服", "reference_asset_id": cast_asset}
                ]}],
                "locations": [{"location_id": "loc_a", "looks": [{"look_id": "llk", "reference_asset_id": "fas_loc"}]}],
            },
            "shot_list": [{
                "shot_id": "S1",
                "duration_sec": 2.5,
                "location_id": "loc_a",
                "cast_bindings": [{"character_id": "chr_a", "look_id": "clk_a"}],
                "dialogue_lines": [{"kind": "dialogue", "text": "别走", "audio_asset_id": line_audio}]
            }]
        })
    }

    fn plan(pipe: &Value, protocol: &str, model: &str, size: &str) -> VideoPlan {
        let spec = spec_for(protocol, model, None).unwrap();
        let group = json!({"state": {"shot_ids": ["S1"], "duration_sec": 2.5}});
        build_plan(PlanInput {
            pipe,
            group: &group,
            spec: &spec,
            model_id: model,
            prompt: "画面".into(),
            package_reference_ids: Vec::new(),
            bindings: HashMap::new(),
            output_size: size,
        })
    }

    #[test]
    fn request_carries_duration_tier_aspect_references_and_audio() {
        let plan = plan(
            &pipe("fas_cast", ""),
            "volcengine_video",
            "doubao-seedance-2-0-260128",
            "720x1280",
        );
        assert_eq!(plan.blockers, Vec::<String>::new());
        assert_eq!(plan.request.duration_sec, Some(4.0));
        assert_eq!(plan.planned_duration_sec, 2.5);
        assert_eq!(plan.request.resolution.as_deref(), Some("720P"));
        assert_eq!(plan.request.aspect_ratio.as_deref(), Some("9:16"));
        assert_eq!(plan.request.reference_image_urls, ["fas_cast", "fas_loc"]);
        assert!(plan.request.generate_audio);
    }

    #[test]
    fn workbench_bindings_supply_identity_references() {
        let pipe = pipe("", "");
        let spec = spec_for("minimax_hailuo_video", "MiniMax-H3", None).unwrap();
        let group = json!({"state": {"shot_ids": ["S1"], "duration_sec": 2.5}});
        let plan = build_plan(PlanInput {
            pipe: &pipe,
            group: &group,
            spec: &spec,
            model_id: "MiniMax-H3",
            prompt: "画面".into(),
            package_reference_ids: Vec::new(),
            bindings: HashMap::from([
                (("chr_a".into(), "clk_a".into()), "fas_front".into()),
                (("loc_a".into(), "llk".into()), "".into()),
            ]),
            output_size: "720x1280",
        });
        assert_eq!(plan.blockers, Vec::<String>::new());
        assert_eq!(plan.request.reference_image_urls, ["fas_front"]);
    }

    #[test]
    fn unbound_character_uses_identity_front() {
        let mut pipe = pipe("", "");
        pipe["entity_registry"]["characters"][0]["identity_sheet"] =
            json!({"views": [{"angle": "front", "asset_id": "fas_front"}]});
        let plan = plan(&pipe, "minimax_hailuo_video", "MiniMax-H3", "720x1280");
        assert_eq!(plan.blockers, Vec::<String>::new());
        assert_eq!(plan.request.reference_image_urls, ["fas_front", "fas_loc"]);
    }

    #[test]
    fn tts_lines_turn_native_audio_off() {
        let plan = plan(
            &pipe("fas_cast", "fas_line"),
            "volcengine_video",
            "doubao-seedance-2-0-260128",
            "720x1280",
        );
        assert!(!plan.request.generate_audio);
        assert!(plan.needs_audio_track);
    }

    #[test]
    fn cast_without_reference_blocks_submit() {
        let plan = plan(
            &pipe("", ""),
            "minimax_hailuo_video",
            "MiniMax-H3",
            "720x1280",
        );
        assert_eq!(plan.blockers, ["出场角色缺少参考图：周敏（病号服）"]);
        assert_eq!(plan.request.resolution.as_deref(), Some("768P"));
    }

    #[test]
    fn make_gets_fps_and_the_reference_adapter() {
        let plan = plan(
            &pipe("fas_cast", ""),
            "danmo_make",
            "ltx-2.5-distilled",
            "1280x720",
        );
        assert_eq!(plan.blockers, Vec::<String>::new());
        assert_eq!(plan.request.fps, Some(24.0));
        assert_eq!(plan.request.duration_sec, Some(3.0));
        assert_eq!(plan.request.aspect_ratio.as_deref(), Some("16:9"));
        assert_eq!(plan.request.adapters, ["ltx25-msr-lora"]);
        assert!(!plan.request.generate_audio);
    }

    #[test]
    fn text_only_model_refuses_a_cast_shot() {
        let plan = plan(
            &pipe("fas_cast", ""),
            "danmo_make",
            "wan-2.2-t2v-14b",
            "720x1280",
        );
        assert!(plan.blockers[0].contains("reference_image"));
    }
}
