//! Turns a shot group into the text a video model reads: reference image
//! declarations, the scene and character locks that keep shots consistent, and
//! one film-language block per shot, in the dialect of the target model.

use serde_json::{json, Value};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Dialect {
    Seedance,
    MiniMax,
    Wan,
    Make,
    Plain,
}

impl Dialect {
    pub fn for_protocol(protocol_id: &str) -> Self {
        match protocol_id {
            "volcengine_video" => Self::Seedance,
            "minimax_hailuo_video" => Self::MiniMax,
            "alibaba_video_synthesis" => Self::Wan,
            "danmo_make" => Self::Make,
            _ => Self::Plain,
        }
    }

    /// How this model refers to the n-th reference image (1-based).
    pub fn image_tag(self, n: usize) -> String {
        match self {
            Self::Seedance => format!("@图像{n}"),
            Self::MiniMax => format!("Image {n}"),
            Self::Make => format!("pic{n}"),
            Self::Wan | Self::Plain => format!("图{n}"),
        }
    }

    pub fn has_negative_field(self) -> bool {
        self == Self::Make
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RefKind {
    /// Tail frame of the previous shot.
    Frame,
    /// Approved still of the first shot in a group of shots.
    Still,
    /// White-model frame; the label says which shots and which figure is who.
    Blockout,
    Scene,
    Character,
    Prop,
    Extra,
}

impl RefKind {
    /// Lower keeps longer when the model caps reference images.
    fn keep_rank(self, detail: bool) -> u8 {
        match self {
            Self::Frame | Self::Still => 0,
            Self::Character => 1,
            Self::Prop if detail => 2,
            Self::Scene if detail => 3,
            Self::Scene => 2,
            Self::Prop => 3,
            Self::Blockout => 4,
            Self::Extra => 5,
        }
    }

    fn send_rank(self, dialect: Dialect) -> u8 {
        match self {
            Self::Frame | Self::Still => 0,
            // Make's multi-subject reference LoRA expects the background last.
            Self::Scene if dialect == Dialect::Make => 6,
            Self::Scene => 1,
            Self::Character => 2,
            Self::Prop => 3,
            Self::Blockout => 4,
            Self::Extra => 5,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Reference {
    pub asset_id: String,
    pub kind: RefKind,
    pub label: String,
    /// Registry id of the character, location or prop.
    pub entity_id: String,
}

impl Reference {
    /// The row the workbench shows for this image.
    pub fn preview(&self, dialect: Dialect, position: usize) -> Value {
        let role = match self.kind {
            RefKind::Scene => "location",
            RefKind::Character => "look",
            RefKind::Frame
            | RefKind::Still
            | RefKind::Blockout
            | RefKind::Prop
            | RefKind::Extra => "entity",
        };
        json!({
            "asset_ref": self.asset_id,
            "kind": "image",
            "role": role,
            "prompt_alias": dialect.image_tag(position),
            "entity_id": self.entity_id,
            "entity_name": self.label,
        })
    }
}

/// Orders references for the model and drops the least important ones over the
/// cap. Returns the kept list and what was dropped.
pub fn arrange(
    mut refs: Vec<Reference>,
    dialect: Dialect,
    max: Option<usize>,
    detail: bool,
) -> (Vec<Reference>, Vec<Reference>) {
    let mut dropped = Vec::new();
    if let Some(max) = max {
        while refs.len() > max {
            let index = refs
                .iter()
                .enumerate()
                .max_by_key(|(index, row)| (row.kind.keep_rank(detail), *index))
                .map(|(index, _)| index)
                .unwrap_or(0);
            dropped.push(refs.remove(index));
        }
    }
    refs.sort_by_key(|row| row.kind.send_rank(dialect));
    dropped.reverse();
    (refs, dropped)
}

fn reference_lines(refs: &[Reference], dialect: Dialect) -> Vec<String> {
    refs.iter()
        .enumerate()
        .map(|(index, row)| {
            let tag = dialect.image_tag(index + 1);
            let label = &row.label;
            match row.kind {
                RefKind::Frame => format!("{tag}：上一镜的结尾画面，本镜从这个画面接续。"),
                RefKind::Still => {
                    format!("{tag}：镜头 1 开场的构图参考，之后的镜头按各自描述取景。")
                }
                RefKind::Blockout => format!(
                    "{tag}：{label}的灰模站位图，仅辅助判断左右前后和朝向，构图和动作以分镜为准；灰色人偶和空白场景的外观不采用。"
                ),
                RefKind::Scene => format!(
                    "{tag}：场景“{label}”，只决定空间结构、陈设和光线基调，不要照搬图里的人物。"
                ),
                RefKind::Character => format!(
                    "{tag}：{label}的造型，只决定该角色的长相、发型和服装，背景、姿势和构图按本镜描述。"
                ),
                RefKind::Prop => format!("{tag}：道具“{label}”，只决定道具的外形和材质。"),
                RefKind::Extra => format!("{tag}：补充参考，只采用与画面描述一致的内容。"),
            }
        })
        .collect()
}

pub struct CompileInput<'a> {
    pub pipe: &'a Value,
    pub group: &'a Value,
    /// Rosters as the workbench shows them; their text wins over the registry.
    pub workbench: &'a Value,
    pub dialect: Dialect,
    /// Series visual style, repeated verbatim in every shot.
    pub style: &'a str,
    pub references: &'a [Reference],
    pub generate_audio: bool,
    /// Taller than wide: faces must stay clear of the subtitle band.
    pub portrait: bool,
    /// The video starts from a supplied frame instead of reference images.
    pub first_frame: bool,
    /// A white-model clip of the group goes along as the reference video.
    pub guide_video: bool,
}

#[derive(Debug, Clone, Default)]
pub struct CompiledPrompt {
    pub prompt: String,
    /// Only filled for models with a negative prompt field.
    pub negative_prompt: String,
}

pub(crate) fn needs_detail(shot: &Value) -> bool {
    shot["shot_size"] == "insert" || !shot["prop_transfer"].is_null() || story_lettering(shot)
}

fn story_lettering(shot: &Value) -> bool {
    !text_field(shot, "readable_text").is_empty()
        || ["start_visual", "end_visual", "video_prompt"]
            .iter()
            .any(|field| {
                let description = text_field(shot, field);
                ["写着", "写有", "字迹清晰", "清晰可读", "刻着"]
                    .iter()
                    .any(|cue| description.contains(cue))
            })
}

fn negative(package: &Value, lettering: bool) -> String {
    let source = text_field(package, "negative_prompt");
    if !lettering {
        return source;
    }
    crate::shot_prose::negative_list(&source)
        .split('，')
        .filter(|word| {
            !matches!(
                *word,
                "文字"
                    | "画面文字"
                    | "文字出现"
                    | "任何文字"
                    | "所有文字"
                    | "画面中出现文字"
                    | "文字入画"
                    | "text"
            )
        })
        .collect::<Vec<_>>()
        .join("，")
}

fn focus_language(shot: &Value, pipe: &Value, moving: bool) -> String {
    let mut facts = Vec::new();
    let mut focus = text_field(shot, "visual_focus");
    if focus.is_empty() && shot["shot_size"] == "insert" {
        focus = prop_names(shot, pipe);
    }
    if !focus.is_empty() {
        facts.push(format!("清晰呈现{focus}，保留关键细节，避免遮挡"));
    }
    let lettering = text_field(shot, "readable_text");
    if !lettering.is_empty() {
        facts.push(format!(
            "道具文字露出时准确保留「{lettering}」，不提前揭示，不叠加字幕"
        ));
    }
    let transfer = &shot["prop_transfer"];
    if transfer.is_object() {
        let giver = character_name(pipe, &text_field(transfer, "from"));
        let receiver = character_name(pipe, &text_field(transfer, "to"));
        let prop = prop_name(pipe, &text_field(transfer, "prop_id"));
        facts.push(format!("取景覆盖{giver}持有的{prop}与{receiver}的接物手"));
        if moving {
            facts.push(format!(
                "{receiver}接稳后{giver}松手，结束时仅{receiver}持有同一件{prop}"
            ));
        }
    }
    facts.join("。")
}

pub fn compile(input: &CompileInput) -> CompiledPrompt {
    let pipe = input.pipe;
    let shot_ids = input
        .group
        .pointer("/state/shot_ids")
        .and_then(Value::as_array)
        .map(Vec::as_slice)
        .unwrap_or_default();
    let shots: Vec<&Value> = shot_ids
        .iter()
        .filter_map(Value::as_str)
        .filter_map(|id| shot_by_id(pipe, id))
        .collect();
    let lettering = shots.iter().any(|shot| story_lettering(shot));
    let body = shot_blocks(input, shot_ids, lettering);
    if body.is_empty() {
        return CompiledPrompt::default();
    }

    let mut sections = shared_sections(input, &shots);
    if input.first_frame {
        sections.push(
            "以给定首帧为起点，人物长相、服装、场景和构图保持一致，只按下面的描述运动。".into(),
        );
    }
    if input.guide_video {
        sections.push(
            "参考视频是本组的灰模预演：仅辅助走位和节奏，优先保证分镜指定的主体、动作和细节清晰可见；灰色人偶和空白场景的外观不采用，外观以参考图和下面的描述为准。".into(),
        );
    }
    sections.push(body);
    if !input.generate_audio && shots.iter().any(|shot| has_on_camera_line(shot)) {
        sections.push("不要生成人声，说话的角色按台词做出口型。".into());
    }

    let negative_prompt = if input.dialect.has_negative_field() {
        let mut parts: Vec<String> = Vec::new();
        for id in shot_ids.iter().filter_map(Value::as_str) {
            let package = shot_by_id(pipe, id)
                .filter(|row| shot_has_prompt(row))
                .or_else(|| package_by_shot(pipe, id));
            let text = package.map(|row| negative(row, lettering));
            if let Some(text) = text.filter(|text| !text.is_empty() && !parts.contains(text)) {
                parts.push(text);
            }
        }
        parts.join("，")
    } else {
        String::new()
    };
    CompiledPrompt {
        prompt: sections.join("\n\n"),
        negative_prompt,
    }
}

/// Reference declarations, locks and framing, shared by videos and stills.
fn shared_sections(input: &CompileInput, shots: &[&Value]) -> Vec<String> {
    let pipe = input.pipe;
    let mut sections = Vec::new();
    let references = reference_lines(input.references, input.dialect);
    if !references.is_empty() {
        sections.push(format!("参考图说明：\n{}", references.join("\n")));
    }
    let mut locks = scene_locks(pipe, input.workbench, shots, input.style);
    locks.extend(character_locks(
        pipe,
        input.workbench,
        shots,
        input.references,
        input.dialect,
    ));
    locks.extend(prop_locks(pipe, input.workbench, shots));
    if !locks.is_empty() {
        sections.push(locks.join("\n"));
    }
    if input.portrait {
        sections.push(
            "竖屏构图：人脸和关键道具放在画面上部约七成，底部留给字幕，用前中后景分层。".into(),
        );
    }
    sections
}

/// The group's opening frame as a single image.
pub fn compile_still(input: &CompileInput) -> CompiledPrompt {
    let pipe = input.pipe;
    let Some(shot) = input
        .group
        .pointer("/state/shot_ids/0")
        .and_then(Value::as_str)
        .and_then(|id| shot_by_id(pipe, id))
    else {
        return CompiledPrompt::default();
    };
    let package = Some(shot)
        .filter(|row| shot_has_prompt(row))
        .or_else(|| package_by_shot(pipe, &text_field(shot, "shot_id")));
    let described = |key: &str| {
        [Some(shot), package]
            .into_iter()
            .flatten()
            .map(|row| text_field(row, key))
            .find(|text| !text.is_empty())
    };
    let Some(picture) = [
        "start_visual",
        "keyframe_prompt",
        "visual_action",
        "video_prompt",
    ]
    .iter()
    .find_map(|key| described(key)) else {
        return CompiledPrompt::default();
    };
    let mut lines = Vec::new();
    push_fact(&mut lines, "镜头", camera_language(shot, false));
    push_fact(&mut lines, "视觉重点", focus_language(shot, pipe, false));
    push_fact(&mut lines, "构图", text_field(shot, "composition"));
    push_fact(&mut lines, "出场人物", cast_summary(shot, pipe));
    push_fact(&mut lines, "站位", blocking_language(shot, pipe, false));
    push_fact(&mut lines, "表演", performance_language(shot, pipe));
    push_fact(&mut lines, "道具", prop_names(shot, pipe));
    if pipe["contract_version"] == crate::story_context::CONTRACT_VERSION {
        push_fact(
            &mut lines,
            "开场接续",
            text_field(&shot["transition_in"], "handoff"),
        );
    }
    push_fact(&mut lines, "画面", picture);

    let mut sections = shared_sections(input, &[shot]);
    sections.push(lines.join("\n"));
    let lettering = story_lettering(shot);
    sections.push(if lettering {
        "单张静帧，只画动作开始的瞬间，保留此时可见的剧情文字，不叠加字幕或水印。".into()
    } else {
        "单张静帧，作为本镜第一帧：只画动作开始的瞬间，画面上不要字幕和文字。".into()
    });
    let negative = package
        .map(|row| negative(row, lettering))
        .unwrap_or_default();
    let negative_prompt = if input.dialect.has_negative_field() {
        negative
    } else {
        if !negative.is_empty() {
            sections.push(format!("避免：{negative}"));
        }
        String::new()
    };
    CompiledPrompt {
        prompt: sections.join("\n\n"),
        negative_prompt,
    }
}

fn has_on_camera_line(shot: &Value) -> bool {
    shot.get("dialogue_lines")
        .and_then(Value::as_array)
        .is_some_and(|rows| {
            rows.iter().any(|line| {
                !text_field(line, "text").is_empty()
                    && speech_kind(line) != "voiceover"
                    && text_field(line, "visibility") != "off_camera"
            })
        })
}

/// A workbench row and its registry row for one entity.
struct Facts<'a> {
    workbench: Option<&'a Value>,
    registry: Option<&'a Value>,
}

impl<'a> Facts<'a> {
    fn of(
        pipe: &'a Value,
        workbench: &'a Value,
        collections: (&str, &str),
        id_key: &str,
        id: &str,
    ) -> Self {
        Self {
            workbench: workbench
                .get(collections.0)
                .and_then(Value::as_array)
                .and_then(|rows| rows.iter().find(|row| text_field(row, "id") == id)),
            registry: registry_row(pipe, collections.1, id_key, id),
        }
    }

    fn look(&self, look_id: &str) -> Self {
        Self {
            workbench: self.workbench.and_then(|row| find_look(row, look_id)),
            registry: self.registry.and_then(|row| find_look(row, look_id)),
        }
    }

    fn text(&self, key: &str) -> String {
        [self.workbench, self.registry]
            .into_iter()
            .flatten()
            .map(|row| text_field(row, key))
            .find(|value| !value.is_empty())
            .unwrap_or_default()
    }
}

/// One line per scene, built only from scene-level facts so every shot of the
/// scene repeats it byte for byte.
fn scene_locks(pipe: &Value, workbench: &Value, shots: &[&Value], style: &str) -> Vec<String> {
    let mut lines: Vec<String> = Vec::new();
    for shot in shots {
        let scene_id = text_field(shot, "scene_id");
        let breakdown = pipe.pointer(&format!("/scene_artifacts/{scene_id}/breakdown"));
        let scene_fact = |key: &str| {
            breakdown
                .map(|row| text_field(row, key))
                .unwrap_or_default()
        };
        let location_id = text_field(shot, "location_id");
        let location = Facts::of(
            pipe,
            workbench,
            ("scenes", "locations"),
            "location_id",
            &location_id,
        );
        let look = location.look(&text_field(shot, "location_look_id"));
        // A look is shared by scenes at different hours, so light and
        // atmosphere come from the scene, never the look.
        let parts = [
            ("地点", location.text("name")),
            ("时间", scene_fact("story_time")),
            ("天气", scene_fact("weather")),
            ("光线", scene_fact("light")),
            ("气氛", scene_fact("atmosphere")),
            ("环境", look.text("body")),
            ("陈设", scene_fact("set_dressing")),
            ("画风", style.trim().to_string()),
        ]
        .into_iter()
        .filter(|(_, value)| !value.is_empty())
        .map(|(label, value)| format!("{label} {value}"))
        .collect::<Vec<_>>();
        if parts.is_empty() {
            continue;
        }
        let line = format!("场景锁定：{}", parts.join("；"));
        if !lines.contains(&line) {
            lines.push(line);
        }
    }
    lines
}

fn prop_locks(pipe: &Value, workbench: &Value, shots: &[&Value]) -> Vec<String> {
    let mut lines: Vec<String> = Vec::new();
    for shot in shots {
        let ids = shot
            .get("prop_ids")
            .and_then(Value::as_array)
            .map(Vec::as_slice)
            .unwrap_or_default();
        for id in ids.iter().filter_map(Value::as_str) {
            let prop = Facts::of(pipe, workbench, ("props", "props"), "prop_id", id);
            let name = prop.text("name");
            let look = [prop.text("description"), prop.text("body")]
                .into_iter()
                .find(|value| !value.is_empty());
            if let (false, Some(look)) = (name.is_empty(), look) {
                let line = format!("道具锁定：{name}——{look}");
                if !lines.contains(&line) {
                    lines.push(line);
                }
            }
        }
    }
    lines
}

/// The look's locking phrase, derived from registry and workbench facts so it
/// never varies between shots. An appearance written in the workbench replaces
/// the script's hair, wardrobe and accessory fields.
fn lock_phrase(character: &Facts, look: &Facts) -> String {
    let written = look
        .workbench
        .map(|row| text_field(row, "body"))
        .unwrap_or_default();
    let details = if written.is_empty() {
        vec![
            ("发型：", look.text("hair")),
            ("服装：", look.text("wardrobe")),
            ("配饰：", look.text("accessories")),
        ]
    } else {
        vec![("", written.clone())]
    };
    let makeup = look.text("makeup");
    let mut parts: Vec<(&str, String)> = vec![("", character.text("visual_identity"))];
    parts.extend(details);
    if !written.contains(&makeup) {
        parts.push(("妆容：", makeup));
    }
    if parts.iter().skip(1).all(|(_, value)| value.is_empty()) {
        let described = ["visual_prompt", "body", "vision_description"]
            .iter()
            .map(|key| look.text(key))
            .find(|value| !value.is_empty());
        parts.extend(described.map(|value| ("", value)));
    }
    parts
        .into_iter()
        .filter(|(_, value)| !value.is_empty())
        .map(|(label, value)| format!("{label}{value}"))
        .collect::<Vec<_>>()
        .join("；")
}

fn character_locks(
    pipe: &Value,
    workbench: &Value,
    shots: &[&Value],
    references: &[Reference],
    dialect: Dialect,
) -> Vec<String> {
    let mut lines: Vec<String> = Vec::new();
    for shot in shots {
        let bindings = shot
            .get("cast_bindings")
            .and_then(Value::as_array)
            .map(Vec::as_slice)
            .unwrap_or_default();
        for binding in bindings {
            let id = text_field(binding, "character_id");
            let character = Facts::of(
                pipe,
                workbench,
                ("characters", "characters"),
                "character_id",
                &id,
            );
            let look = character.look(&text_field(binding, "look_id"));
            let name = character.text("name");
            let phrase = lock_phrase(&character, &look);
            if name.is_empty() || phrase.is_empty() {
                continue;
            }
            let label = look.text("label");
            let who = if label.is_empty() {
                name
            } else {
                format!("{name}（{label}）")
            };
            let tag = references
                .iter()
                .position(|row| row.kind == RefKind::Character && row.entity_id == id)
                .map(|index| format!("，见{}", dialect.image_tag(index + 1)))
                .unwrap_or_default();
            let line = format!("角色锁定：{who}{tag}——{phrase}");
            if !lines.contains(&line) {
                lines.push(line);
            }
        }
    }
    lines
}

fn find_look<'a>(owner: &'a Value, look_id: &str) -> Option<&'a Value> {
    owner
        .get("looks")
        .and_then(Value::as_array)?
        .iter()
        .find(|row| {
            look_id.is_empty()
                || text_field(row, "look_id") == look_id
                || text_field(row, "id") == look_id
        })
}

/// Per-shot blocks in play order, written in film language. Video models do
/// not read Film's ids, enums or metric coordinates, so every structured field
/// is translated and ids resolve to registry names.
fn shot_blocks(input: &CompileInput, shot_ids: &[Value], lettering: bool) -> String {
    let pipe = input.pipe;
    let mut blocks = Vec::new();
    for id in shot_ids.iter().filter_map(Value::as_str) {
        let shot = shot_by_id(pipe, id);
        let package = shot
            .filter(|row| shot_has_prompt(row))
            .or_else(|| package_by_shot(pipe, id));
        if shot.is_none() && package.is_none() {
            continue;
        }
        let seconds = shot.map(crate::grouping::duration).unwrap_or(0.0);
        let several = shot_ids.len() > 1;
        blocks.push((
            seconds,
            shot_block(shot, package, input, several, lettering),
        ));
    }
    if blocks.len() < 2 {
        return blocks.into_iter().map(|(_, block)| block).collect();
    }
    let mut start = 0.0;
    let timed = blocks
        .iter()
        .enumerate()
        .map(|(index, (seconds, block))| {
            let end = start + seconds;
            let head = format!("镜头 {}（{}–{} 秒）", index + 1, clock(start), clock(end));
            start = end;
            format!("{head}\n{block}")
        })
        .collect::<Vec<_>>();
    format!(
        "本片由 {} 个镜头硬切组成，总长 {} 秒，按下面的时间顺序切换。各镜头之间场景、光线、角色长相和服装保持一致；不要叠化，不要增删镜头。\n\n{}",
        timed.len(),
        clock(start),
        timed.join("\n\n")
    )
}

fn clock(seconds: f64) -> f64 {
    (seconds * 10.0).round() / 10.0
}

fn shot_block(
    shot: Option<&Value>,
    package: Option<&Value>,
    input: &CompileInput,
    several: bool,
    lettering: bool,
) -> String {
    let pipe = input.pipe;
    let dialect = input.dialect;
    let mut lines = Vec::new();
    if let Some(shot) = shot {
        if let Some(duration) = shot.get("duration_sec").and_then(Value::as_f64) {
            let within = if several {
                "本镜内不切镜"
            } else {
                "一个连续镜头，不切镜"
            };
            lines.push(format!("时长：{duration} 秒，{within}。"));
        }
        push_fact(&mut lines, "镜头", camera_language(shot, true));
        push_fact(&mut lines, "视觉重点", focus_language(shot, pipe, true));
        push_fact(&mut lines, "构图", text_field(shot, "composition"));
        push_fact(&mut lines, "出场人物", cast_summary(shot, pipe));
        push_fact(&mut lines, "站位", blocking_language(shot, pipe, true));
        push_fact(&mut lines, "表演", performance_language(shot, pipe));
        push_fact(&mut lines, "衔接", transition_language(shot));
        if let Some(rows) = shot.get("dialogue_lines").and_then(Value::as_array) {
            lines.extend(
                rows.iter()
                    .filter_map(|line| dialogue_text(line, pipe, dialect)),
            );
        }
        push_fact(&mut lines, "道具", prop_names(shot, pipe));
    }
    if let Some(package) = package {
        let references = shot
            .map(|shot| shot_reference_names(shot, input))
            .unwrap_or_default();
        for (label, field) in [
            ("起始画面", "start_visual"),
            ("画面", "video_prompt"),
            ("结束画面", "end_visual"),
        ] {
            let prose = text_field(package, field);
            push_fact(&mut lines, label, annotate_references(&prose, &references));
        }
        push_fact(&mut lines, "声音", text_field(package, "audio_prompt"));
        if !dialect.has_negative_field() {
            push_fact(&mut lines, "避免", negative(package, lettering));
        }
    }
    lines.join("\n")
}

/// Resolve only entities in this shot. Include unbound names so a shorter
/// referenced name cannot match the prefix of a different, unbound entity.
fn shot_reference_names(shot: &Value, input: &CompileInput) -> Vec<(String, Option<String>)> {
    let pipe = input.pipe;
    let mut names = std::collections::BTreeMap::new();
    let mut add = |kind, id: &str, name: String| {
        if name.is_empty() {
            return;
        }
        let tag = input
            .references
            .iter()
            .position(|row| row.kind == kind && row.entity_id == id)
            .map(|index| input.dialect.image_tag(index + 1));
        names
            .entry(name)
            .and_modify(|previous| {
                if *previous != tag {
                    *previous = None;
                }
            })
            .or_insert(tag);
    };
    let location = text_field(shot, "location_id");
    let name = Facts::of(
        pipe,
        input.workbench,
        ("locations", "locations"),
        "location_id",
        &location,
    )
    .text("name");
    add(RefKind::Scene, &location, name);
    for binding in shot["cast_bindings"].as_array().into_iter().flatten() {
        let id = text_field(binding, "character_id");
        add(RefKind::Character, &id, character_name(pipe, &id));
    }
    for id in shot["prop_ids"]
        .as_array()
        .into_iter()
        .flatten()
        .filter_map(Value::as_str)
    {
        add(RefKind::Prop, id, prop_name(pipe, id));
    }
    let mut names: Vec<_> = names.into_iter().collect();
    names.sort_by_key(|(name, _)| std::cmp::Reverse(name.len()));
    names
}

fn annotate_references(prose: &str, names: &[(String, Option<String>)]) -> String {
    if !names.iter().any(|(_, tag)| tag.is_some()) {
        return prose.to_string();
    }
    let mut rendered = String::with_capacity(prose.len());
    let mut annotated = std::collections::BTreeSet::new();
    let mut rest = prose;
    while !rest.is_empty() {
        let close = match rest.chars().next() {
            Some('“') => Some('”'),
            Some('「') => Some('」'),
            Some('"') => Some('"'),
            _ => None,
        };
        // Keep quoted dialogue and exact lettering intact in visual prose.
        if let Some(close) = close {
            let opening_len = rest.chars().next().unwrap().len_utf8();
            if let Some(end) = rest[opening_len..].find(close) {
                let length = opening_len + end + close.len_utf8();
                rendered.push_str(&rest[..length]);
                rest = &rest[length..];
                continue;
            }
        }
        if let Some((name, tag)) = names.iter().find(|(name, _)| rest.starts_with(name)) {
            rendered.push_str(name);
            rest = &rest[name.len()..];
            if let Some(tag) = tag.as_ref().filter(|_| annotated.insert(name)) {
                let marker = format!("（{tag}）");
                if !rest.starts_with(&marker) {
                    rendered.push_str(&marker);
                }
            }
        } else if let Some(ch) = rest.chars().next() {
            rendered.push(ch);
            rest = &rest[ch.len_utf8()..];
        }
    }
    rendered
}

fn dialogue_text(line: &Value, pipe: &Value, dialect: Dialect) -> Option<String> {
    let text = text_field(line, "text");
    if text.is_empty() {
        return None;
    }
    let voiceover = speech_kind(line) == "voiceover";
    let speaker = if voiceover {
        "旁白".to_string()
    } else {
        let name = text_field(line, "speaker_name");
        if name.is_empty() {
            character_name(pipe, &text_field(line, "speaker_id"))
        } else {
            name
        }
    };
    let off = if !voiceover && text_field(line, "visibility") == "off_camera" {
        "，画外音"
    } else {
        ""
    };
    Some(match dialect {
        // Ark asks for spoken text in double quotes to drive voice and lips.
        Dialect::Seedance if speaker.is_empty() => format!("有人{off}说：\u{201c}{text}\u{201d}"),
        Dialect::Seedance => format!("{speaker}{off}说：\u{201c}{text}\u{201d}"),
        _ if voiceover => format!("旁白：{text}"),
        _ if speaker.is_empty() => format!("台词{off}：{text}"),
        _ => format!("台词（{speaker}{off}）：{text}"),
    })
}

pub(crate) fn shot_size_label(size: &str) -> &'static str {
    match size {
        "extreme_wide" => "大远景",
        "wide" => "全景",
        "medium" => "中景",
        "medium_close" => "中近景",
        "close" => "近景特写",
        "extreme_close" => "大特写",
        "insert" => "插入特写",
        "empty" => "空镜",
        _ => "",
    }
}

fn camera_angle_label(angle: &str) -> &'static str {
    match angle {
        "eye" => "平视",
        "high" => "俯拍",
        "low" => "仰拍",
        "overhead" => "顶拍",
        _ => "",
    }
}

pub(crate) fn camera_move_label(movement: &str) -> &'static str {
    match movement {
        "static" => "固定机位",
        "push_in" => "缓慢推近",
        "pull_out" => "缓慢拉远",
        "pan" => "摇镜",
        "track" => "横移跟拍",
        "handheld" => "手持跟随",
        _ => "",
    }
}

pub(crate) fn camera_language(shot: &Value, moving: bool) -> String {
    let mut parts = Vec::new();
    let size = shot_size_label(&text_field(shot, "shot_size"));
    if !size.is_empty() {
        parts.push(size.to_string());
    }
    let camera = shot.pointer("/spatial/camera");
    let start = camera.and_then(|row| row.get("start"));
    let end = camera.and_then(|row| row.get("end")).or(start);
    let angle = camera_angle_label(&text_field(shot, "camera_angle"));
    if !angle.is_empty() {
        parts.push(angle.to_string());
    } else if let Some(start) = start {
        parts.push(derived_angle(start).to_string());
    }
    // The director's lens, not the one the framing pass reached the size with.
    let authored_lens = camera.and_then(|row| row.get("authored_lens_mm"));
    if let Some(lens) = authored_lens
        .or_else(|| start.and_then(|row| row.get("lens_mm")))
        .and_then(Value::as_f64)
    {
        parts.push(
            if lens < 28.0 {
                "广角"
            } else if lens <= 60.0 {
                "标准焦段"
            } else {
                "长焦压缩"
            }
            .to_string(),
        );
    }
    let movement = camera_move_label(&text_field(shot, "camera_move"));
    if !moving {
    } else if !movement.is_empty() {
        parts.push(movement.to_string());
    } else if let (Some(start), Some(end)) = (start, end) {
        parts.push(derived_movement(start, end).to_string());
    }
    parts.retain(|part| !part.is_empty());
    parts.join("，")
}

fn derived_angle(pose: &Value) -> &'static str {
    let position = pose.get("position").cloned().unwrap_or(Value::Null);
    let target = pose.get("target").cloned().unwrap_or(Value::Null);
    let dx = num(&target, "x") - num(&position, "x");
    let dy = num(&target, "y") - num(&position, "y");
    let dz = num(&target, "z") - num(&position, "z");
    let pitch = dz.atan2((dx * dx + dy * dy).sqrt()).to_degrees();
    if pitch < -45.0 {
        "顶拍"
    } else if pitch < -10.0 {
        "俯拍"
    } else if pitch > 10.0 {
        "仰拍"
    } else {
        "平视"
    }
}

pub(crate) fn derived_movement(start: &Value, end: &Value) -> &'static str {
    let from = start.get("position").cloned().unwrap_or(Value::Null);
    let to = end.get("position").cloned().unwrap_or(Value::Null);
    let target = start.get("target").cloned().unwrap_or(Value::Null);
    let travel = distance(&from, &to);
    if travel < 0.05 {
        return "固定机位";
    }
    let closer = distance(&from, &target) - distance(&to, &target);
    if closer > travel * 0.5 {
        "缓慢推近"
    } else if closer < -travel * 0.5 {
        "缓慢拉远"
    } else {
        "横移"
    }
}

fn distance(left: &Value, right: &Value) -> f64 {
    let dx = num(left, "x") - num(right, "x");
    let dy = num(left, "y") - num(right, "y");
    let dz = num(left, "z") - num(right, "z");
    (dx * dx + dy * dy + dz * dz).sqrt()
}

fn num(value: &Value, key: &str) -> f64 {
    value.get(key).and_then(Value::as_f64).unwrap_or(0.0)
}

pub(crate) fn registry_row<'a>(
    pipe: &'a Value,
    collection: &str,
    id_key: &str,
    id: &str,
) -> Option<&'a Value> {
    if id.is_empty() {
        return None;
    }
    pipe.pointer(&format!("/entity_registry/{collection}"))
        .and_then(Value::as_array)?
        .iter()
        .find(|row| {
            row.get(id_key)
                .or_else(|| row.get("id"))
                .and_then(Value::as_str)
                == Some(id)
        })
}

pub(crate) fn character_name(pipe: &Value, id: &str) -> String {
    registry_row(pipe, "characters", "character_id", id)
        .map(|row| text_field(row, "name"))
        .filter(|name| !name.is_empty())
        .unwrap_or_default()
}

fn cast_summary(shot: &Value, pipe: &Value) -> String {
    shot.get("cast_bindings")
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter_map(|binding| {
                    let id = text_field(binding, "character_id");
                    let character = registry_row(pipe, "characters", "character_id", &id)?;
                    let name = text_field(character, "name");
                    if name.is_empty() {
                        return None;
                    }
                    let look_id = text_field(binding, "look_id");
                    let label = character
                        .get("looks")
                        .and_then(Value::as_array)
                        .and_then(|looks| {
                            looks.iter().find(|look| {
                                look.get("look_id")
                                    .or_else(|| look.get("id"))
                                    .and_then(Value::as_str)
                                    == Some(look_id.as_str())
                            })
                        })
                        .map(|look| text_field(look, "label"))
                        .unwrap_or_default();
                    Some(if label.is_empty() {
                        name
                    } else {
                        format!("{name}（{label}）")
                    })
                })
                .collect::<Vec<_>>()
                .join("、")
        })
        .unwrap_or_default()
}

fn prop_name(pipe: &Value, id: &str) -> String {
    registry_row(pipe, "props", "prop_id", id)
        .map(|row| text_field(row, "name"))
        .unwrap_or_default()
}

fn prop_names(shot: &Value, pipe: &Value) -> String {
    shot.get("prop_ids")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(Value::as_str)
        .map(|id| prop_name(pipe, id))
        .filter(|name| !name.is_empty())
        .collect::<Vec<_>>()
        .join("、")
}

fn screen_side_label(side: &str) -> &'static str {
    match side {
        "left" => "画面左侧",
        "right" => "画面右侧",
        "center" => "画面中央",
        _ => "",
    }
}

/// Screen positions; `moving` adds where each subject ends up and who leaves.
pub(crate) fn blocking_language(shot: &Value, pipe: &Value, moving: bool) -> String {
    let Some(blocking) = shot.get("blocking") else {
        return String::new();
    };
    let mut parts = Vec::new();
    for subject in blocking
        .get("subjects")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default()
    {
        let name = character_name(pipe, &text_field(&subject, "character_id"));
        let start = screen_side_label(&text_field(&subject, "screen_side"));
        if name.is_empty() || start.is_empty() {
            continue;
        }
        let end = screen_side_label(&text_field(&subject, "exit_screen_side"));
        if !moving || end.is_empty() || end == start {
            parts.push(format!("{name}在{start}"));
        } else {
            parts.push(format!("{name}从{start}移到{end}"));
        }
    }
    let changes: &[(&str, &str)] = if moving {
        &[("enters", "入画"), ("exits", "出画，本镜之后不再出现")]
    } else {
        &[]
    };
    for (key, verb) in changes {
        for id in blocking
            .get(*key)
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default()
        {
            let name = character_name(pipe, id.as_str().unwrap_or(""));
            if !name.is_empty() {
                parts.push(format!("{name}{verb}"));
            }
        }
    }
    parts.join("；")
}

fn performance_language(shot: &Value, pipe: &Value) -> String {
    shot.get("performance")
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter_map(|row| {
                    let name = character_name(pipe, &text_field(row, "character_id"));
                    let parts = ["action", "emotion", "subtext"]
                        .iter()
                        .map(|key| text_field(row, key))
                        .filter(|text| !text.is_empty())
                        .collect::<Vec<_>>();
                    if name.is_empty() || parts.is_empty() {
                        None
                    } else {
                        Some(format!("{name}：{}", parts.join("，")))
                    }
                })
                .collect::<Vec<_>>()
                .join("；")
        })
        .unwrap_or_default()
}

pub(crate) fn transition_language(shot: &Value) -> String {
    let Some(seam) = shot.get("transition_in") else {
        return String::new();
    };
    let mut parts = Vec::new();
    match text_field(seam, "continuity").as_str() {
        "pixel_frame" => parts.push("首帧与上一镜尾帧完全连续".to_string()),
        "pixel_video" => parts.push("动作从上一镜无缝延续".to_string()),
        _ => {}
    }
    match text_field(seam, "kind").as_str() {
        "cut_on_action" => parts.push("承接上一镜动作切入".to_string()),
        "match_cut" => parts.push("与上一镜形状或动作匹配".to_string()),
        "dissolve" => parts.push("由上一镜叠化进入".to_string()),
        "fade" => parts.push("由黑场渐显".to_string()),
        _ => {}
    }
    let handoff = text_field(seam, "handoff");
    if !handoff.is_empty() {
        parts.push(handoff);
    }
    parts.join("，")
}

fn push_fact(lines: &mut Vec<String>, label: &str, value: String) {
    if !value.is_empty() {
        lines.push(format!("{label}：{value}"));
    }
}

pub(crate) fn text_field(value: &Value, key: &str) -> String {
    value
        .get(key)
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim()
        .to_string()
}

pub(crate) fn shot_has_prompt(shot: &Value) -> bool {
    ["start_visual", "end_visual", "video_prompt", "audio_prompt"]
        .iter()
        .any(|key| {
            shot.get(*key)
                .and_then(Value::as_str)
                .map(|text| !text.is_empty())
                .unwrap_or(false)
        })
}

pub(crate) fn package_by_shot<'a>(pipe: &'a Value, shot_id: &str) -> Option<&'a Value> {
    pipe.get("generation_packages")
        .and_then(Value::as_array)?
        .iter()
        .find(|row| {
            row.get("shot_id").and_then(Value::as_str) == Some(shot_id)
                || row.get("package_id").and_then(Value::as_str) == Some(shot_id)
        })
}

pub(crate) fn speech_kind(line: &Value) -> String {
    let kind = text_field(line, "kind");
    if kind.is_empty() {
        "dialogue".into()
    } else {
        kind
    }
}

pub(crate) fn shot_by_id<'a>(pipe: &'a Value, shot_id: &str) -> Option<&'a Value> {
    pipe.get("shot_list")
        .and_then(Value::as_array)?
        .iter()
        .find(|shot| shot.get("shot_id").and_then(Value::as_str) == Some(shot_id))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn pipe() -> Value {
        json!({
            "entity_registry": {
                "characters": [{
                    "character_id": "chr_liu", "name": "刘明", "visual_identity": "方脸左眉有痣",
                    "looks": [{"look_id": "clk_suit", "label": "值班制服", "hair": "寸头", "wardrobe": "藏蓝制服", "makeup": "淡妆", "accessories": "银色胸牌"}]
                }],
                "locations": [{"location_id": "loc_hall", "name": "指挥大厅", "looks": [{"look_id": "llk_night", "body": "弧形大屏墙", "atmosphere": "压抑安静", "base_lighting": "冷白顶灯"}]}],
                "props": [{"prop_id": "prp_box", "name": "工具箱", "body": "掉漆红色铁皮箱"}]
            },
            "scene_artifacts": {"S001": {
                "breakdown": {"story_time": "深夜", "weather": "暴雨", "set_dressing": "散落案卷", "light": "大屏红光从右侧打来", "atmosphere": "压抑安静"}
            }},
            "shot_list": [{
                "shot_id": "S001_SH01", "scene_id": "S001", "location_id": "loc_hall", "location_look_id": "llk_night",
                "duration_sec": 9, "shot_size": "medium", "camera_angle": "low", "camera_move": "push_in",
                "composition": "刘明压在画面下三分线",
                "cast_bindings": [{"character_id": "chr_liu", "look_id": "clk_suit"}],
                "blocking": {"subjects": [{"character_id": "chr_liu", "screen_side": "left", "exit_screen_side": "right"}], "enters": [], "exits": ["chr_liu"]},
                "performance": [{"character_id": "chr_liu", "action": "猛拍桌面", "emotion": "愤怒", "subtext": "怕来不及"}],
                "transition_in": {"kind": "cut_on_action", "continuity": "narrative", "handoff": "拍桌动作延续"},
                "dialogue_lines": [
                    {"speaker_id": "chr_liu", "text": "假基站！又是假基站！"},
                    {"kind": "voiceover", "text": "两小时后。", "visibility": "off_camera"}
                ],
                "prop_ids": ["prp_box"],
                "excerpt": "原文不应进入提示词。",
                "spatial_intent": {"space_id": "sp_hall", "camera_station_id": "cam_station_a"},
                "start_visual": "刘明举起案卷", "video_prompt": "刘明把案卷拍在操作台上", "end_visual": "手指戳向大屏红点",
                "audio_prompt": "案卷拍击台面的闷响", "negative_prompt": "画面文字"
            }, {
                "shot_id": "S001_SH02", "scene_id": "S001", "location_id": "loc_hall", "location_look_id": "llk_night",
                "duration_sec": 3, "cast_bindings": [{"character_id": "chr_liu", "look_id": "clk_suit"}],
                "video_prompt": "刘明抬头"
            }]
        })
    }

    fn reference(kind: RefKind, label: &str, id: &str) -> Reference {
        Reference {
            asset_id: format!("fas_{id}"),
            kind,
            label: label.into(),
            entity_id: id.into(),
        }
    }

    fn compiled(dialect: Dialect, shots: &[&str], generate_audio: bool) -> CompiledPrompt {
        let pipe = pipe();
        let (refs, _) = arrange(
            vec![
                reference(RefKind::Character, "刘明（值班制服）", "chr_liu"),
                reference(RefKind::Scene, "指挥大厅", "loc_hall"),
            ],
            dialect,
            None,
            false,
        );
        compile(&CompileInput {
            pipe: &pipe,
            group: &json!({"state": {"shot_ids": shots}}),
            workbench: &json!({}),
            dialect,
            style: "写实刑侦",
            references: &refs,
            generate_audio,
            portrait: false,
            first_frame: false,
            guide_video: false,
        })
    }

    #[test]
    fn a_group_of_shots_is_one_prompt_with_timed_cuts() {
        let prompt = compiled(Dialect::Seedance, &["S001_SH01", "S001_SH02"], true).prompt;
        assert!(prompt.contains("本片由 2 个镜头硬切组成，总长 12 秒"));
        assert!(prompt.contains("镜头 1（0–9 秒）"));
        assert!(prompt.contains("镜头 2（9–12 秒）"));
        assert_eq!(prompt.matches("场景锁定：").count(), 1);
        assert_eq!(prompt.matches("角色锁定：").count(), 1);
        assert!(!prompt.contains("一个连续镜头"));
    }

    #[test]
    fn every_prompt_field_reaches_the_model() {
        for dialect in [
            Dialect::Seedance,
            Dialect::MiniMax,
            Dialect::Wan,
            Dialect::Make,
            Dialect::Plain,
        ] {
            let out = compiled(dialect, &["S001_SH01"], true);
            let all = format!("{}\n{}", out.prompt, out.negative_prompt);
            for expected in [
                "时长：9 秒",
                "中景",
                "仰拍",
                "缓慢推近",
                "刘明压在画面下三分线",
                "刘明（值班制服）",
                "刘明从画面左侧移到画面右侧",
                "刘明出画，本镜之后不再出现",
                "猛拍桌面，愤怒，怕来不及",
                "承接上一镜动作切入，拍桌动作延续",
                "假基站！又是假基站！",
                "两小时后。",
                "道具：工具箱",
                &format!(
                    "刘明（{}）举起案卷",
                    dialect.image_tag(if dialect == Dialect::Make { 1 } else { 2 })
                ),
                &format!(
                    "刘明（{}）把案卷拍在操作台上",
                    dialect.image_tag(if dialect == Dialect::Make { 1 } else { 2 })
                ),
                "手指戳向大屏红点",
                "案卷拍击台面的闷响",
                "画面文字",
                "地点 指挥大厅",
                "时间 深夜",
                "天气 暴雨",
                "光线 大屏红光从右侧打来",
                "气氛 压抑安静",
                "环境 弧形大屏墙",
                "陈设 散落案卷",
                "画风 写实刑侦",
                "方脸左眉有痣",
                "发型：寸头",
                "服装：藏蓝制服",
                "妆容：淡妆",
                "配饰：银色胸牌",
                "道具锁定：工具箱——掉漆红色铁皮箱",
            ] {
                assert!(all.contains(expected), "{dialect:?} lost {expected}: {all}");
            }
            for leaked in [
                "S001",
                "prp_",
                "chr_",
                "clk_",
                "sp_hall",
                "cam_station_a",
                "cut_on_action",
                "narrative",
                "原文不应进入提示词",
            ] {
                assert!(!all.contains(leaked), "{dialect:?} leaked {leaked}: {all}");
            }
        }
    }

    #[test]
    fn action_references_follow_the_final_image_list() {
        let mut pipe = pipe();
        let shot = &mut pipe["shot_list"][0];
        shot["video_prompt"] = json!("刘明在指挥大厅打开工具箱，取出案卷。刘明抬头。");
        shot["dialogue_lines"][0]["text"] = json!("刘明，打开工具箱。");
        let group = json!({"state":{"shot_ids":["S001_SH01"]}});
        let render = |cap| {
            let (refs, _) = arrange(
                vec![
                    reference(RefKind::Scene, "指挥大厅", "loc_hall"),
                    reference(RefKind::Character, "刘明", "chr_liu"),
                    reference(RefKind::Prop, "工具箱", "prp_box"),
                ],
                Dialect::Make,
                Some(cap),
                false,
            );
            compile(&CompileInput {
                pipe: &pipe,
                group: &group,
                workbench: &Value::Null,
                dialect: Dialect::Make,
                style: "",
                references: &refs,
                generate_audio: true,
                portrait: false,
                first_frame: false,
                guide_video: false,
            })
            .prompt
        };
        let full = render(3);
        assert!(full.contains(
            "画面：刘明（pic1）在指挥大厅（pic3）打开工具箱（pic2），取出案卷。刘明抬头。"
        ));
        let capped = render(2);
        assert!(capped.contains("画面：刘明（pic1）在指挥大厅（pic2）打开工具箱，取出案卷。"));
        assert!(capped.contains("台词（刘明）：刘明，打开工具箱。"));
        assert!(!capped.contains("pic3"));
        let names = [("刘明".into(), Some("pic1".into()))];
        assert_eq!(
            annotate_references("信封写着「刘明」，刘明接过信。", &names),
            "信封写着「刘明」，刘明（pic1）接过信。"
        );
        assert!(render(0).contains("画面：刘明在指挥大厅打开工具箱"));
    }

    #[test]
    fn dialects_name_images_and_carry_negatives_their_own_way() {
        let seedance = compiled(Dialect::Seedance, &["S001_SH01"], true);
        assert!(seedance.prompt.contains("@图像1：场景“指挥大厅”"));
        assert!(seedance.prompt.contains("@图像2：刘明（值班制服）的造型"));
        assert!(seedance
            .prompt
            .contains("角色锁定：刘明（值班制服），见@图像2"));
        assert!(seedance
            .prompt
            .contains("刘明说：\u{201c}假基站！又是假基站！\u{201d}"));
        assert!(seedance.prompt.contains("避免：画面文字"));
        assert!(seedance.negative_prompt.is_empty());

        let make = compiled(Dialect::Make, &["S001_SH01"], true);
        assert!(make.prompt.contains("pic1：刘明（值班制服）的造型"));
        assert!(make.prompt.contains("pic2：场景“指挥大厅”"));
        assert_eq!(make.negative_prompt, "画面文字");
        assert!(!make.prompt.contains("避免："));

        assert!(compiled(Dialect::MiniMax, &["S001_SH01"], true)
            .prompt
            .contains("Image 1：场景“指挥大厅”"));
        let wan = compiled(Dialect::Wan, &["S001_SH01"], true);
        assert!(wan.prompt.contains("图1：场景“指挥大厅”"));
        assert!(wan.prompt.contains("避免：画面文字"));
        assert!(wan.negative_prompt.is_empty());
    }

    #[test]
    fn every_shot_of_a_scene_repeats_the_same_locks() {
        let locks = |shot: &str| {
            compiled(Dialect::Plain, &[shot], true)
                .prompt
                .lines()
                .filter(|line| line.starts_with("场景锁定") || line.starts_with("角色锁定"))
                .map(str::to_string)
                .collect::<Vec<_>>()
        };
        assert_eq!(locks("S001_SH01").len(), 2);
        assert_eq!(locks("S001_SH01"), locks("S001_SH02"));
    }

    fn prompt_of(pipe: &Value) -> String {
        compile(&CompileInput {
            pipe,
            group: &json!({"state": {"shot_ids": ["S001_SH01"]}}),
            workbench: &json!({}),
            dialect: Dialect::Plain,
            style: "",
            references: &[],
            generate_audio: true,
            portrait: false,
            first_frame: false,
            guide_video: false,
        })
        .prompt
    }

    #[test]
    fn the_scene_light_wins_over_the_shared_location_look() {
        let mut pipe = pipe();
        pipe["scene_artifacts"]["S001"]["breakdown"]["light"] = json!("上午顶光，明亮");
        pipe["scene_artifacts"]["S001"]["breakdown"]["atmosphere"] = json!("人声嘈杂");
        let out = prompt_of(&pipe);
        assert!(out.contains("光线 上午顶光，明亮"));
        assert!(out.contains("气氛 人声嘈杂"));
        for stale in ["冷白顶灯", "压抑安静", "大屏红光从右侧打来"] {
            assert!(!out.contains(stale), "kept {stale}: {out}");
        }
    }

    #[test]
    fn marked_posture_adds_no_sentence_of_its_own() {
        let mut pipe = pipe();
        pipe["shot_list"][0]["spatial"] = json!({
            "entry": [{"character_id": "chr_liu", "posture": "sit"}],
            "exit": [{"character_id": "chr_liu", "posture": "stand"}]
        });
        let out = prompt_of(&pipe);
        for derived in ["姿态", "坐着起身"] {
            assert!(!out.contains(derived), "{out}");
        }
    }

    #[test]
    fn workbench_edits_replace_script_appearance() {
        let pipe = pipe();
        let workbench = json!({
            "characters": [{"id": "chr_liu", "visual_identity": "圆脸", "looks": [{"id": "clk_suit", "body": "灰色便装夹克"}]}],
            "scenes": [{"id": "loc_hall", "looks": [{"id": "llk_night", "base_lighting": "红色应急灯"}]}],
        });
        let out = compile(&CompileInput {
            pipe: &pipe,
            group: &json!({"state": {"shot_ids": ["S001_SH01"]}}),
            workbench: &workbench,
            dialect: Dialect::Plain,
            style: "",
            references: &[],
            generate_audio: true,
            portrait: true,
            first_frame: false,
            guide_video: false,
        })
        .prompt;
        assert!(out.contains("角色锁定：刘明（值班制服）——圆脸；灰色便装夹克；妆容：淡妆"));
        assert!(!out.contains("藏蓝制服"));
        assert!(out.contains("竖屏构图"));
        assert!(!out.contains("红色应急灯"));
    }

    #[test]
    fn a_lettered_still_allows_the_name_but_excludes_watermarks() {
        let mut pipe = pipe();
        let shot = &mut pipe["shot_list"][0];
        shot["start_visual"] = json!("信封写着小满的名字");
        shot["negative_prompt"] = json!("画面文字，水印");
        let still = compile_still(&CompileInput {
            pipe: &pipe,
            group: &json!({"state":{"shot_ids":["S001_SH01"]}}),
            workbench: &Value::Null,
            dialect: Dialect::Make,
            style: "",
            references: &[],
            generate_audio: false,
            portrait: true,
            first_frame: false,
            guide_video: false,
        });
        assert_eq!(still.negative_prompt, "水印");
        assert!(!still.prompt.contains("不要字幕和文字"));
        assert!(still.prompt.contains("小满"));
    }

    #[test]
    fn still_and_video_share_the_directors_incoming_state() {
        let mut pipe = pipe();
        pipe["contract_version"] = json!(crate::story_context::CONTRACT_VERSION);
        pipe["shot_list"][0]["transition_in"]["handoff"] = json!("右手仍握着案卷");
        let input = CompileInput {
            pipe: &pipe,
            group: &json!({"state":{"shot_ids":["S001_SH01"]}}),
            workbench: &Value::Null,
            dialect: Dialect::Plain,
            style: "",
            references: &[],
            generate_audio: false,
            portrait: true,
            first_frame: false,
            guide_video: false,
        };
        assert!(compile_still(&input).prompt.contains("右手仍握着案卷"));
        assert!(compile(&input).prompt.contains("右手仍握着案卷"));
    }

    #[test]
    fn a_still_shows_the_opening_moment_only() {
        let pipe = pipe();
        let still = compile_still(&CompileInput {
            pipe: &pipe,
            group: &json!({"state": {"shot_ids": ["S001_SH01"]}}),
            workbench: &json!({}),
            dialect: Dialect::Plain,
            style: "写实刑侦",
            references: &[],
            generate_audio: false,
            portrait: false,
            first_frame: false,
            guide_video: false,
        });
        for expected in [
            "刘明举起案卷",
            "刘明在画面左侧",
            "角色锁定",
            "场景锁定",
            "避免：画面文字",
        ] {
            assert!(
                still.prompt.contains(expected),
                "lost {expected}: {}",
                still.prompt
            );
        }
        for motion in ["缓慢推近", "手指戳向大屏红点", "假基站", "时长", "出画"]
        {
            assert!(
                !still.prompt.contains(motion),
                "kept {motion}: {}",
                still.prompt
            );
        }
    }

    #[test]
    fn dubbed_shots_ask_for_lips_without_voice() {
        assert!(compiled(Dialect::Seedance, &["S001_SH01"], false)
            .prompt
            .contains("不要生成人声"));
        assert!(!compiled(Dialect::Seedance, &["S001_SH02"], false)
            .prompt
            .contains("不要生成人声"));
    }

    #[test]
    fn insert_keeps_the_prop_before_the_set_and_blockout() {
        let refs = vec![
            reference(RefKind::Scene, "售票厅", "loc"),
            reference(RefKind::Blockout, "", "guide"),
            reference(RefKind::Prop, "信封", "letter"),
            reference(RefKind::Character, "小满", "person"),
        ];
        let (kept, _) = arrange(refs, Dialect::Plain, Some(2), true);
        assert_eq!(kept[0].kind, RefKind::Character);
        assert_eq!(kept[1].kind, RefKind::Prop);
    }

    #[test]
    fn cap_drops_props_and_extras_before_scene_and_cast() {
        let refs = vec![
            reference(RefKind::Scene, "大厅", "loc"),
            reference(RefKind::Character, "甲", "a"),
            reference(RefKind::Prop, "工具箱", "p"),
            reference(RefKind::Extra, "", "x"),
        ];
        let (kept, dropped) = arrange(refs, Dialect::Plain, Some(2), false);
        assert_eq!(
            kept.iter().map(|row| row.kind).collect::<Vec<_>>(),
            [RefKind::Scene, RefKind::Character]
        );
        assert_eq!(
            dropped.iter().map(|row| row.kind).collect::<Vec<_>>(),
            [RefKind::Prop, RefKind::Extra]
        );
    }
}
