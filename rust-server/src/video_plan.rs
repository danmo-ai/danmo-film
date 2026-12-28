//! Decides the exact video request for one shot group. Preview and submit both
//! use it, so what the workbench shows is what the vendor receives.

use std::collections::HashMap;

use model_types::VideoRequest;
use serde_json::Value;

use crate::{
    film_settings,
    library::{find_episode, get_series, reference_bindings, workbench_entities},
    speech,
    video_capabilities::{spec_for, VideoModelSpec},
    video_prompt::{self, CompileInput, Dialect, RefKind, Reference},
};

pub const DEFAULT_OUTPUT_SIZE: &str = "720x1280";
pub const DEFAULT_MAX_TAKE_ATTEMPTS: u32 = 3;
/// Image protocols that take reference images, so a still keeps each look.
const REFERENCE_IMAGE_PROTOCOLS: [&str; 3] = ["alibaba_image", "volcengine_image", "danmo_make"];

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
    /// The reference images in send order, as the prompt numbers them.
    pub references: Vec<Reference>,
    /// Paid submissions of this group so far, and the cap.
    pub attempts: u32,
    pub max_attempts: u32,
    /// The still was generated from a prompt or references that changed since.
    pub still_stale: bool,
}

/// The image request for one group's opening still.
#[derive(Debug, Clone)]
pub struct StillRequest {
    pub prompt: String,
    pub negative_prompt: String,
    pub reference_asset_ids: Vec<String>,
    pub missing_cast: Vec<String>,
}

impl StillRequest {
    pub fn input_hash(&self) -> String {
        crate::library::sha256_hex(
            format!("{}\n{}", self.prompt, self.reference_asset_ids.join(",")).as_bytes(),
        )
    }
}

pub struct PlanInput<'a> {
    pub pipe: &'a Value,
    pub group: &'a Value,
    pub spec: &'a VideoModelSpec,
    pub model_id: &'a str,
    pub style: String,
    pub package_reference_ids: Vec<String>,
    /// Workbench bindings; they win over the look fields in the pipeline.
    pub bindings: HashMap<(String, String), String>,
    pub workbench: Value,
    pub output_size: &'a str,
    /// Videos wait for an approved still.
    pub preview_first: bool,
    pub max_attempts: u32,
}

/// What reference images are chosen from.
#[derive(Clone, Copy)]
struct Sources<'a> {
    pipe: &'a Value,
    group: &'a Value,
    /// Workbench bindings; they win over the look fields in the pipeline.
    bindings: &'a HashMap<(String, String), String>,
    package_reference_ids: &'a [String],
}

impl PlanInput<'_> {
    fn sources(&self) -> Sources<'_> {
        Sources {
            pipe: self.pipe,
            group: self.group,
            bindings: &self.bindings,
            package_reference_ids: &self.package_reference_ids,
        }
    }
}

#[derive(Debug, Clone)]
pub struct VideoTarget {
    pub profile: String,
    pub dialect: Dialect,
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
        dialect: Dialect::Plain,
    })
}

/// What every group of an episode shares when its video request is planned.
/// Reading it loads the whole episode, so a list of groups builds it once.
pub struct Planner {
    target: VideoTarget,
    spec: VideoModelSpec,
    style: String,
    bindings: HashMap<(String, String), String>,
    workbench: Value,
    size: String,
    preview_first: bool,
    max_attempts: u32,
    stills_cannot_keep_looks: bool,
}

impl Planner {
    pub fn new(
        episode_id: &str,
        pipe: &Value,
        model_profile: &str,
        output_size: &str,
        style_anchor: &str,
    ) -> Result<Self, String> {
        let mut target = video_target(model_profile)?;
        let protocol =
            film_settings::saved_media_protocol(&target.profile_id, &target.model_id, "video")?;
        let user = film_settings::saved_model_capability(&target.profile_id, &target.model_id)?;
        let spec = spec_for(&protocol, &target.model_id, user.as_ref())?;
        target.dialect = spec.dialect;
        let preview_setting = episode_setting(episode_id, "", "preview_first");
        let stills_keep_looks = takes_references(&still_model(episode_id, ""));
        Ok(Self {
            target,
            spec,
            style: episode_style(episode_id, style_anchor, pipe),
            bindings: reference_bindings(episode_id)?,
            workbench: workbench_entities(episode_id)?,
            size: episode_output_size(episode_id, output_size),
            preview_first: match preview_setting.as_deref() {
                Some("on") => true,
                Some("off") => false,
                _ => stills_keep_looks,
            },
            max_attempts: episode_setting(episode_id, "", "max_take_attempts")
                .and_then(|value| value.parse().ok())
                .filter(|value| *value > 0)
                .unwrap_or(DEFAULT_MAX_TAKE_ATTEMPTS),
            stills_cannot_keep_looks: preview_setting.is_none() && !stills_keep_looks,
        })
    }

    pub fn plan(&self, pipe: &Value, group: &Value) -> (VideoTarget, VideoPlan) {
        let mut plan = build_plan(PlanInput {
            pipe,
            group,
            spec: &self.spec,
            model_id: &self.target.model_id,
            style: self.style.clone(),
            package_reference_ids: crate::media_runtime::package_reference_ids(pipe, group),
            bindings: self.bindings.clone(),
            workbench: self.workbench.clone(),
            output_size: &self.size,
            preview_first: self.preview_first,
            max_attempts: self.max_attempts,
        });
        if self.stills_cannot_keep_looks {
            plan.warnings
                .push("图片模型不能带参考图生成静帧，本次不要求先审静帧".into());
        }
        (self.target.clone(), plan)
    }
}

/// How large a shot group the model can generate in one request, or `None`
/// when it takes one shot at a time or the series asks for that.
pub fn grouping_limits(episode_id: &str, model_profile: &str) -> Option<crate::grouping::Limits> {
    if episode_setting(episode_id, "", "shot_grouping").as_deref() == Some("off") {
        return None;
    }
    let requested = episode_setting(episode_id, model_profile, "segment_video_model")
        .filter(|model| model.contains('/'))
        .unwrap_or_default();
    let target = video_target(&requested).ok()?;
    let protocol =
        film_settings::saved_media_protocol(&target.profile_id, &target.model_id, "video").ok()?;
    let user = film_settings::saved_model_capability(&target.profile_id, &target.model_id).ok()?;
    let spec = spec_for(&protocol, &target.model_id, user.as_ref()).ok()?;
    let max_duration_sec = spec
        .capability
        .max_duration_sec
        .filter(|_| spec.multi_shot)?;
    Some(crate::grouping::Limits {
        max_duration_sec,
        max_reference_images: spec.capability.max_reference_images.map(|max| max as usize),
    })
}

pub fn plan_group(
    episode_id: &str,
    group: &Value,
    pipe: &Value,
    model_profile: &str,
    output_size: &str,
    style_anchor: &str,
) -> Result<(VideoTarget, VideoPlan), String> {
    let planner = Planner::new(episode_id, pipe, model_profile, output_size, style_anchor)?;
    Ok(planner.plan(pipe, group))
}

/// Every bound reference image of a group, before any model cap.
pub fn reference_images(
    episode_id: &str,
    group: &Value,
    pipe: &Value,
) -> Result<Vec<Reference>, String> {
    let bindings = reference_bindings(episode_id)?;
    let package_reference_ids = crate::media_runtime::package_reference_ids(pipe, group);
    let sources = Sources {
        pipe,
        group,
        bindings: &bindings,
        package_reference_ids: &package_reference_ids,
    };
    Ok(references(&sources, false).images)
}

/// The image model for stills: the requested one, else the series keyframe
/// model, else the default.
pub fn still_model(episode_id: &str, requested: &str) -> String {
    episode_setting(episode_id, requested, "keyframe_model")
        .filter(|model| model.contains('/'))
        .unwrap_or_else(|| film_settings::default_media_model("image"))
}

fn takes_references(model: &str) -> bool {
    model.split_once('/').is_some_and(|(profile_id, model_id)| {
        film_settings::saved_media_protocol(profile_id, model_id, "image")
            .is_ok_and(|protocol| REFERENCE_IMAGE_PROTOCOLS.contains(&protocol.as_str()))
    })
}

/// The still request does not depend on the video model.
pub fn plan_still(
    episode_id: &str,
    group: &Value,
    pipe: &Value,
    output_size: &str,
    style_anchor: &str,
) -> Result<StillRequest, String> {
    let bindings = reference_bindings(episode_id)?;
    let package_reference_ids = crate::media_runtime::package_reference_ids(pipe, group);
    Ok(still_request(
        &Sources {
            pipe,
            group,
            bindings: &bindings,
            package_reference_ids: &package_reference_ids,
        },
        &workbench_entities(episode_id)?,
        &episode_style(episode_id, style_anchor, pipe),
        &episode_output_size(episode_id, output_size),
    ))
}

fn still_request(sources: &Sources, workbench: &Value, style: &str, size: &str) -> StillRequest {
    // The still is the first shot's frame, so later shots add no references.
    let mut opening = sources.group.clone();
    if let Some(ids) = opening
        .pointer_mut("/state/shot_ids")
        .and_then(Value::as_array_mut)
    {
        ids.truncate(1);
    }
    let refs = references(
        &Sources {
            group: &opening,
            ..*sources
        },
        false,
    );
    let (images, _) = video_prompt::arrange(refs.images, Dialect::Plain, None, false);
    let compiled = video_prompt::compile_still(&CompileInput {
        pipe: sources.pipe,
        group: sources.group,
        workbench,
        dialect: Dialect::Plain,
        style,
        references: &images,
        generate_audio: false,
        portrait: is_portrait(size),
        first_frame: false,
        guide_video: false,
    });
    StillRequest {
        prompt: compiled.prompt,
        negative_prompt: compiled.negative_prompt,
        reference_asset_ids: images.into_iter().map(|row| row.asset_id).collect(),
        missing_cast: refs.missing_cast,
    }
}

/// The requested value, else the series setting, else the episode setting.
fn episode_setting(episode_id: &str, requested: &str, key: &str) -> Option<String> {
    if !requested.trim().is_empty() {
        return Some(requested.trim().to_string());
    }
    let episode = find_episode(episode_id).ok().flatten();
    let stored = |value: Option<&Value>| {
        value
            .and_then(|row| row.pointer(&format!("/state/{key}")))
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|text| !text.is_empty())
            .map(str::to_string)
    };
    let series = episode
        .as_ref()
        .and_then(|file| file.value.get("series_id").and_then(Value::as_str))
        .and_then(|id| get_series(id).ok().flatten());
    stored(series.as_ref()).or_else(|| stored(episode.as_ref().map(|file| &file.value)))
}

fn is_portrait(size: &str) -> bool {
    parse_size(size).is_some_and(|(width, height)| height > width)
}

pub fn episode_output_size(episode_id: &str, requested: &str) -> String {
    episode_setting(episode_id, requested, "output_size")
        .unwrap_or_else(|| DEFAULT_OUTPUT_SIZE.to_string())
}

fn episode_style(episode_id: &str, requested: &str, pipe: &Value) -> String {
    episode_setting(episode_id, requested, "style_anchor").unwrap_or_else(|| {
        pipe.pointer("/story_map/style_anchor")
            .and_then(Value::as_str)
            .unwrap_or("")
            .trim()
            .to_string()
    })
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
fn look_asset(input: &Sources, collection: &str, id: &str, look_id: &str) -> Option<String> {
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

fn bound<'a>(input: &Sources<'a>, id: &str, look_id: &str) -> Option<&'a String> {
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

fn push_reference(
    refs: &mut Vec<Reference>,
    asset_id: String,
    kind: RefKind,
    id: &str,
    label: &str,
) {
    if asset_id.starts_with("fas_") && !refs.iter().any(|row| row.asset_id == asset_id) {
        refs.push(Reference {
            asset_id,
            kind,
            label: label.to_string(),
            entity_id: id.to_string(),
        });
    }
}

fn name_of<'a>(pipe: &'a Value, collection: &str, id: &'a str) -> &'a str {
    entity(pipe, collection, id)
        .map(|row| text(row, "name"))
        .filter(|name| !name.is_empty())
        .unwrap_or(id)
}

struct References {
    images: Vec<Reference>,
    has_cast: bool,
    missing_cast: Vec<String>,
}

fn state_text<'a>(group: &'a Value, key: &str) -> Option<&'a str> {
    group
        .pointer(&format!("/state/{key}"))
        .and_then(Value::as_str)
        .filter(|id| !id.is_empty())
}

fn references(input: &Sources, with_tail_frame: bool) -> References {
    let pipe = input.pipe;
    let mut images = Vec::new();
    let mut missing_cast = Vec::new();
    let mut has_cast = false;
    if let Some(frame) =
        state_text(input.group, "continuation_frame_asset_ref").filter(|_| with_tail_frame)
    {
        push_reference(&mut images, frame.to_string(), RefKind::Frame, "", "");
    }
    for shot in group_shots(pipe, input.group) {
        let location_id = text(shot, "location_id");
        let location_look = text(shot, "location_look_id");
        if let Some(asset) = look_asset(input, "locations", location_id, location_look)
            .or_else(|| look_asset(input, "scenes", location_id, location_look))
        {
            let name = name_of(pipe, "locations", location_id);
            push_reference(&mut images, asset, RefKind::Scene, location_id, name);
        }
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
            let name = name_of(pipe, "characters", character_id);
            let label = entity(pipe, "characters", character_id)
                .and_then(|row| look(row, look_id))
                .map(|row| text(row, "label"))
                .unwrap_or("");
            let who = if label.is_empty() {
                name.to_string()
            } else {
                format!("{name}（{label}）")
            };
            match look_asset(input, "characters", character_id, look_id) {
                Some(asset) => {
                    push_reference(&mut images, asset, RefKind::Character, character_id, &who)
                }
                None if !missing_cast.contains(&who) => missing_cast.push(who),
                None => {}
            }
        }
        if let Some(props) = shot.get("prop_ids").and_then(Value::as_array) {
            for prop_id in props.iter().filter_map(Value::as_str) {
                let asset = match bound(input, prop_id, "") {
                    Some(asset) => Some(asset.clone()),
                    None => entity(pipe, "props", prop_id)
                        .and_then(|row| film_asset(row, &["reference_asset_id"])),
                };
                if let Some(asset) = asset {
                    let name = name_of(pipe, "props", prop_id);
                    push_reference(&mut images, asset, RefKind::Prop, prop_id, name);
                }
            }
        }
    }
    for id in input.package_reference_ids {
        push_reference(&mut images, id.clone(), RefKind::Extra, "", "");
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

    let shots = group_shots(input.pipe, input.group);
    for shot in &shots {
        if let Err(reason) = crate::gate_stages::check_transfer(shot) {
            blockers.push(format!("{}：{reason}", text(shot, "shot_id")));
        }
    }
    let detail = shots
        .iter()
        .any(|shot| crate::video_prompt::needs_detail(shot));
    if !detail && input.group.pointer("/state/guide_video_stale") == Some(&Value::Bool(true)) {
        blockers.push("白模引导已过期，请重新生成、绑定或移除引导".into());
    }
    let bound = state_text(input.group, "guide_video_asset_ref").map(str::to_string);
    if detail
        && (bound.is_some()
            || input
                .group
                .pointer("/state/guide_stills")
                .and_then(Value::as_array)
                .is_some_and(|rows| !rows.is_empty()))
    {
        warnings.push("关键细节镜头以道具、人物参考与动作描述为准，跳过白模引导".into());
    }
    let bound = bound.filter(|_| !detail);
    if bound.is_some() && !cap.reference_video {
        warnings.push("该模型不接收参考视频，白模视频未发送".into());
    }
    let guide = bound.filter(|_| cap.reference_video);
    let tail_video = state_text(input.group, "continuation_video_asset_ref");
    let tail_frame = state_text(input.group, "continuation_frame_asset_ref");
    let depends_on = state_text(input.group, "depends_on_group_id");
    if let (Some(upstream), None) = (depends_on, tail_frame) {
        match state_text(input.group, "continuation_error") {
            Some(error) => blockers.push(format!("无法接续上一镜 {upstream}：{error}")),
            None => blockers.push(format!("等待上一镜 {upstream} 选定镜头后接续")),
        }
    }
    let still = state_text(input.group, "still_asset_ref");
    let still_approved = input
        .group
        .pointer("/state/still_approved")
        .and_then(Value::as_bool)
        == Some(true);
    let still_stale = still.is_some()
        && state_text(input.group, "still_input_hash").is_some_and(|hash| {
            let current = still_request(
                &input.sources(),
                &input.workbench,
                &input.style,
                input.output_size,
            );
            hash != current.input_hash()
        });
    if still_stale {
        warnings.push("静帧是按修改前的描述或参考图生成的".into());
    }

    let extends_video = guide.is_none() && tail_video.is_some() && cap.reference_video;
    if tail_video.is_some() && !extends_video {
        warnings.push("未使用上一镜尾段视频，改为接续尾帧".into());
    }
    // Frame anchoring and reference media are separate vendor modes. A first
    // frame drops the references, so a group of shots, whose later cuts need
    // them, sends its opening still as one more reference.
    let multi_shot = shots.len() > 1;
    let keeps_references = multi_shot && cap.reference_image;
    let first_frame = if guide.is_some() || extends_video || !cap.first_frame || keeps_references {
        None
    } else if depends_on.is_some() {
        tail_frame
    } else {
        still.filter(|_| still_approved)
    }
    .map(str::to_string);
    if input.preview_first
        && cap.first_frame
        && guide.is_none()
        && depends_on.is_none()
        && first_frame.is_none()
        && !(keeps_references && still_approved && still.is_some())
    {
        blockers.push("本镜还没有审过的静帧：先生成并通过静帧，或在剧设定里关闭静帧先行".into());
    }

    let attempts = input
        .group
        .pointer("/state/submit_count")
        .and_then(Value::as_u64)
        .unwrap_or(0) as u32;
    if attempts >= input.max_attempts {
        blockers.push(format!(
            "本镜已提交 {attempts} 次，达到重试上限；改好提示词或参考图后在剧设定里提高上限"
        ));
    }

    let mut refs = references(&input.sources(), first_frame.is_none());
    if first_frame.is_some() {
        refs.images.clear();
        refs.missing_cast.clear();
    }
    if let Some(still) = still.filter(|_| keeps_references && still_approved) {
        push_reference(&mut refs.images, still.to_string(), RefKind::Still, "", "");
    }
    let blockouts = input
        .group
        .pointer("/state/guide_stills")
        .and_then(Value::as_array)
        .map(Vec::as_slice)
        .unwrap_or_default();
    if !detail && guide.is_none() && !blockouts.is_empty() {
        if first_frame.is_some() {
            warnings.push("以首帧生成时不发送白模静帧".into());
        } else if !cap.reference_image {
            warnings.push("该模型不接收参考图，白模静帧未发送".into());
        } else {
            for row in blockouts {
                let asset = row["asset_ref"].as_str().unwrap_or("");
                let label = blockout_label(input.pipe, input.group, row);
                push_reference(
                    &mut refs.images,
                    asset.to_string(),
                    RefKind::Blockout,
                    "",
                    &label,
                );
            }
        }
    }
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
    // Keep the exchanged object ahead of incidental accessories at the cap.
    if let Some(prop) = shots
        .iter()
        .find_map(|shot| shot.pointer("/prop_transfer/prop_id")?.as_str())
    {
        images.sort_by_key(|item| item.entity_id != prop);
    }
    let (images, dropped) =
        video_prompt::arrange(images, input.spec.dialect, cap.max_reference_images, detail);
    if dropped.iter().any(|row| row.kind == RefKind::Character) {
        blockers.push(format!(
            "出场角色超过该模型 {} 张参考图的上限，请拆镜或换模型",
            cap.max_reference_images.unwrap_or_default()
        ));
    } else if !dropped.is_empty() {
        let names = dropped
            .iter()
            .map(|row| match row.kind {
                RefKind::Scene => format!("场景“{}”", row.label),
                RefKind::Prop => format!("道具“{}”", row.label),
                RefKind::Blockout => "白模静帧".to_string(),
                _ => "补充参考图".to_string(),
            })
            .collect::<Vec<_>>();
        warnings.push(format!("参考图超过模型上限，未发送：{}", names.join("、")));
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

    let lines: Vec<&Value> = shots.into_iter().flat_map(speech::spoken_lines).collect();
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

    if input.spec.requires_first_frame && first_frame.is_none() {
        blockers.push("该模型只支持首帧生视频，请先为本镜生成并通过静帧".into());
    }

    let mut compiled = video_prompt::compile(&CompileInput {
        pipe: input.pipe,
        group: input.group,
        workbench: &input.workbench,
        dialect: input.spec.dialect,
        style: &input.style,
        references: &images,
        generate_audio,
        portrait: is_portrait(input.output_size),
        first_frame: first_frame.is_some(),
        guide_video: guide.is_some() && !extends_video,
    });
    if compiled.prompt.is_empty() {
        blockers.push("镜头组没有可用的提示词".into());
    } else if planned > 0.0 && duration.is_some_and(|seconds| seconds > planned + 0.1) {
        compiled.prompt.push_str(&format!(
            "\n在第 {planned} 秒前完成全部动作、台词和揭示，剩余时间保持结束状态自然延续，不新增动作或切镜。"
        ));
    }
    let adapters = if images.is_empty() {
        Vec::new()
    } else {
        input.spec.reference_adapters.clone()
    };
    if first_frame.is_some() && cap.first_frame_sets_aspect {
        aspect_ratio = None;
    }
    let reference_video_url = match tail_video {
        Some(video) if extends_video => Some(video.to_string()),
        _ => guide,
    };
    let request = VideoRequest {
        model: input.model_id.to_string(),
        prompt: compiled.prompt,
        negative_prompt: compiled.negative_prompt,
        duration_sec: duration,
        reference_image_urls: images.iter().map(|row| row.asset_id.clone()).collect(),
        reference_video_url,
        first_frame_image: first_frame,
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
        references: images,
        attempts,
        max_attempts: input.max_attempts,
        still_stale,
    }
}

/// Which shots a white-model frame covers and which gray figure is whom.
fn blockout_label(pipe: &Value, group: &Value, row: &Value) -> String {
    let numbers = row["shots"]
        .as_array()
        .into_iter()
        .flatten()
        .filter_map(Value::as_u64)
        .map(|number| number as usize)
        .collect::<Vec<_>>();
    let shots = group_shots(pipe, group);
    let figures = numbers
        .first()
        .and_then(|number| shots.get(number.checked_sub(1)?))
        .map(|shot| crate::previz_shades::cast_shades(pipe, &shot["spatial"]))
        .unwrap_or_default()
        .iter()
        .map(|cast| {
            let id = cast["character_id"].as_str().unwrap_or("");
            let name = video_prompt::character_name(pipe, id);
            format!("{}人偶是{name}", cast["label"].as_str().unwrap_or(""))
        })
        .collect::<Vec<_>>()
        .join("，");
    let which = numbers
        .iter()
        .map(usize::to_string)
        .collect::<Vec<_>>()
        .join("、");
    if figures.is_empty() {
        format!("镜头 {which} ")
    } else {
        format!("镜头 {which}（{figures}）")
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
        plan_from(pipe, protocol, model, size, &json!({}))
    }

    fn plan_from(
        pipe: &Value,
        protocol: &str,
        model: &str,
        size: &str,
        state: &Value,
    ) -> VideoPlan {
        let spec = spec_for(protocol, model, None).unwrap();
        let mut group = json!({"state": {"shot_ids": ["S1"], "duration_sec": 2.5}});
        for (key, value) in state.as_object().unwrap() {
            group["state"][key] = value.clone();
        }
        build_plan(PlanInput {
            pipe,
            group: &group,
            spec: &spec,
            model_id: model,
            style: String::new(),
            package_reference_ids: Vec::new(),
            bindings: HashMap::new(),
            workbench: Value::Null,
            output_size: size,
            preview_first: false,
            max_attempts: 3,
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
        assert_eq!(plan.request.reference_image_urls, ["fas_loc", "fas_cast"]);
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
            style: String::new(),
            package_reference_ids: Vec::new(),
            bindings: HashMap::from([
                (("chr_a".into(), "clk_a".into()), "fas_front".into()),
                (("loc_a".into(), "llk".into()), "".into()),
            ]),
            workbench: Value::Null,
            output_size: "720x1280",
            preview_first: false,
            max_attempts: 3,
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
        assert_eq!(plan.request.reference_image_urls, ["fas_loc", "fas_front"]);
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

    fn plan_group_state(state: Value) -> VideoPlan {
        let pipe = pipe("fas_cast", "");
        let spec = spec_for("minimax_hailuo_video", "MiniMax-H3", None).unwrap();
        let mut group = json!({"state": {"shot_ids": ["S1"], "duration_sec": 2.5}});
        for (key, value) in state.as_object().unwrap() {
            group["state"][key] = value.clone();
        }
        build_plan(PlanInput {
            pipe: &pipe,
            group: &group,
            spec: &spec,
            model_id: "MiniMax-H3",
            style: String::new(),
            package_reference_ids: Vec::new(),
            bindings: HashMap::new(),
            workbench: Value::Null,
            output_size: "720x1280",
            preview_first: true,
            max_attempts: 3,
        })
    }

    #[test]
    fn an_approved_still_becomes_the_first_frame() {
        let waiting = plan_group_state(json!({"still_asset_ref": "fas_still"}));
        assert!(waiting.blockers[0].contains("审过的静帧"));

        let plan =
            plan_group_state(json!({"still_asset_ref": "fas_still", "still_approved": true}));
        assert_eq!(plan.blockers, Vec::<String>::new());
        assert_eq!(plan.request.first_frame_image.as_deref(), Some("fas_still"));
        assert!(plan.request.reference_image_urls.is_empty());
        assert_eq!(plan.request.aspect_ratio, None);
        assert!(plan.request.prompt.contains("以给定首帧为起点"));
    }

    #[test]
    fn a_dependent_shot_waits_for_the_tail_frame() {
        let waiting = plan_group_state(json!({"depends_on_group_id": "SG_S0"}));
        assert_eq!(waiting.blockers, ["等待上一镜 SG_S0 选定镜头后接续"]);

        let relayed = plan_group_state(
            json!({"depends_on_group_id": "SG_S0", "continuation_frame_asset_ref": "fas_tail"}),
        );
        assert_eq!(relayed.blockers, Vec::<String>::new());
        assert_eq!(
            relayed.request.first_frame_image.as_deref(),
            Some("fas_tail")
        );
    }

    #[test]
    fn a_white_model_goes_out_in_the_form_the_model_can_read() {
        let state = json!({"guide_video_asset_ref": "fas_guide",
            "guide_stills": [{"asset_ref": "fas_block", "shots": [1]}]});
        let video = plan_from(
            &pipe("fas_cast", ""),
            "volcengine_video",
            "doubao-seedance-2-0",
            "720x1280",
            &state,
        );
        assert_eq!(
            video.request.reference_video_url.as_deref(),
            Some("fas_guide")
        );
        assert!(video.request.prompt.contains("灰模预演"));
        assert!(!video
            .request
            .reference_image_urls
            .contains(&"fas_block".to_string()));

        let stills = json!({"guide_stills": state["guide_stills"]});
        let still = plan_from(
            &pipe("fas_cast", ""),
            "volcengine_video",
            "doubao-seedance-2-0",
            "720x1280",
            &stills,
        );
        assert!(still.request.reference_video_url.is_none());
        assert!(still
            .request
            .reference_image_urls
            .contains(&"fas_block".to_string()));
        assert!(
            still.request.prompt.contains("镜头 1 的灰模站位图"),
            "{}",
            still.request.prompt
        );
    }

    #[test]
    fn detail_requests_keep_story_text_and_exclude_blockouts() {
        let mut data = pipe("fas_cast", "");
        let shot = &mut data["shot_list"][0];
        shot["shot_size"] = json!("insert");
        shot["visual_focus"] = json!("信封上的姓名");
        shot["readable_text"] = json!("小满");
        shot["start_visual"] = json!("信封写着小满");
        shot["negative_prompt"] = json!("画面文字，水印");
        let state = json!({"guide_video_asset_ref":"fas_guide",
            "guide_video_stale":true,"guide_stills":[{"asset_ref":"fas_block","shots":[1]}]});
        let plan = plan_from(
            &data,
            "volcengine_video",
            "doubao-seedance-2-0",
            "720x1280",
            &state,
        );
        assert!(plan.blockers.is_empty(), "{:?}", plan.blockers);
        assert!(plan.request.reference_video_url.is_none());
        assert!(!plan
            .request
            .reference_image_urls
            .contains(&"fas_block".to_string()));
        assert!(plan.request.prompt.contains("信封上的姓名"));
        assert!(plan.request.prompt.contains("「小满」"));
        assert!(!plan.request.prompt.contains("画面文字"));
        assert!(plan.request.prompt.contains("水印"));
    }

    #[test]
    fn a_handoff_needs_a_reachable_pair_before_submission() {
        let mut data = pipe("fas_cast", "");
        let positions = json!([
            {"character_id":"chr_a","position":{"x":-3.6,"y":0}},
            {"character_id":"chr_b","position":{"x":1.2,"y":-0.9}}
        ]);
        let shot = &mut data["shot_list"][0];
        shot["prop_ids"] = json!(["key"]);
        shot["prop_transfer"] = json!({"from":"chr_a","to":"chr_b","prop_id":"key"});
        shot["spatial"] = json!({"entry":positions,"exit":positions});
        let mut legacy = shot.clone();
        legacy["prop_transfer"] = Value::Null;
        legacy["performance"] = json!([{"action":"右手把钥匙按进她左掌后撤回"}]);
        assert!(crate::gate_stages::check_transfer(&legacy).is_err());
        let result = plan(&data, "volcengine_video", "doubao-seedance-2-0", "720x1280");
        assert!(result.blockers.iter().any(|line| line.contains("4.88")));
        data["shot_list"][0]["spatial"]["exit"][0]["position"]["x"] = json!(1.0);
        assert!(crate::gate_stages::check_transfer(&data["shot_list"][0]).is_ok());
    }

    #[test]
    fn paid_attempts_are_capped() {
        let plan = plan_group_state(
            json!({"still_asset_ref": "fas_still", "still_approved": true, "submit_count": 3}),
        );
        assert!(plan.blockers[0].contains("重试上限"));
    }

    #[test]
    fn every_listed_model_accepts_what_the_planner_sends() {
        let registry = model_client::builtin_registry();
        let listed: Value = serde_json::from_str(include_str!("video_capabilities.json")).unwrap();
        let mut data = pipe("fas_cast", "");
        data["shot_list"][0]["video_prompt"] = json!("周敏抓住门把手");
        data["shot_list"][0]["negative_prompt"] = json!("画面文字");
        let mut no_cast = data.clone();
        no_cast["shot_list"][0]["cast_bindings"] = json!([]);
        no_cast["shot_list"][0]["location_id"] = json!("");
        let states = [
            json!({}),
            json!({"still_asset_ref": "fas_still", "still_approved": true}),
            json!({"depends_on_group_id": "SG_S0", "continuation_frame_asset_ref": "fas_tail"}),
            json!({"depends_on_group_id": "SG_S0", "continuation_frame_asset_ref": "fas_tail",
                "continuation_video_asset_ref": "fas_clip"}),
            json!({"guide_video_asset_ref": "fas_guide"}),
        ];

        for entry in listed["entries"].as_array().unwrap() {
            let protocol = entry["protocol"].as_str().unwrap();
            for model in entry["models"].as_array().unwrap() {
                let model = model.as_str().unwrap();
                let mut sent = 0;
                for (data, state) in [&data, &no_cast]
                    .into_iter()
                    .flat_map(|data| states.iter().map(move |state| (data, state)))
                {
                    let plan = plan_from(data, protocol, model, "720x1280", state);
                    if !plan.blockers.is_empty() {
                        continue;
                    }
                    let endpoint = model_client::MediaEndpoint {
                        protocol_id: protocol.into(),
                        base_url: "http://vendor".into(),
                        api_key: "key".into(),
                        flavor: model_client::EndpointFlavor::default(),
                    };
                    let request = model_client::MediaRequest::Video(plan.request);
                    if let Err(error) = registry.get(protocol).unwrap().create(&request, &endpoint)
                    {
                        panic!("{protocol}/{model} with {state}: {error}");
                    }
                    sent += 1;
                }
                assert!(sent > 0, "{protocol}/{model} was never sent");
            }
        }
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

    #[test]
    fn a_group_of_shots_keeps_references_and_adds_the_still() {
        let mut pipe = pipe("fas_cast", "");
        let mut second = pipe["shot_list"][0].clone();
        second["shot_id"] = json!("S2");
        pipe["shot_list"].as_array_mut().unwrap().push(second);
        let state = json!({"shot_ids": ["S1", "S2"], "duration_sec": 5.0,
            "still_asset_ref": "fas_still", "still_approved": true});
        let plan = plan_from(
            &pipe,
            "volcengine_video",
            "doubao-seedance-2-0",
            "720x1280",
            &state,
        );
        assert_eq!(plan.request.first_frame_image, None);
        assert_eq!(
            plan.request.reference_image_urls,
            ["fas_still", "fas_loc", "fas_cast"]
        );
        assert!(plan.request.prompt.contains("镜头 2（2.5–5 秒）"));
    }
}
