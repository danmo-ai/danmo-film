//! Reads a Chinese screenplay without a model: which lines are speech, action
//! or camera direction, and how long the script runs when spoken.

use serde_json::{json, Value};

use crate::{
    speech::{line_seconds, LINE_GAP_SEC},
    story_context::is_scene_heading,
};

/// Screen time of one written action.
pub const ACTION_SECONDS: f64 = 2.5;

/// Labels that look like `name：text` but are not speech.
const LABELS: &[&str] = &[
    "时间", "地点", "人物", "场景", "内景", "外景", "备注", "说明", "道具", "服装", "镜头", "画面",
    "字幕", "音效", "配乐", "BGM", "特写", "插入", "闪回", "转场", "标题", "片名",
];

#[derive(Debug, Clone, PartialEq)]
pub struct Speech<'a> {
    pub speaker: &'a str,
    /// The spoken words, a substring of the source line.
    pub text: &'a str,
    /// Heard but not seen (OS, on the phone).
    pub off_camera: bool,
    /// Narration or inner voice (VO), spoken by no on-screen mouth.
    pub voiceover: bool,
}

pub fn parse_speech(line: &str) -> Option<Speech<'_>> {
    let line = line.trim();
    let (colon, mark) = line.char_indices().find(|(_, c)| matches!(c, '：' | ':'))?;
    let head = line[..colon].trim();
    let (name, note) = match head.find(['（', '(']) {
        Some(open) => (head[..open].trim(), &head[open..]),
        None => (head, ""),
    };
    let mut name = name;
    let mut marks = note.to_ascii_uppercase();
    for suffix in ["O.S.", "V.O.", "OS", "VO"] {
        if name.to_ascii_uppercase().ends_with(suffix) && name.len() > suffix.len() {
            marks.push_str(suffix);
            name = name[..name.len() - suffix.len()].trim();
            break;
        }
    }
    let not_a_name = name.is_empty()
        || name.chars().count() > 8
        || name.contains(|c: char| "。，,！？!?、\"“”△【】写着".contains(c))
        || LABELS.contains(&name)
        || [
            "说",
            "问",
            "喊",
            "说道",
            "问道",
            "喊道",
            "笑道",
            "叫道",
            "低声道",
        ]
        .iter()
        .any(|verb| name.ends_with(verb));
    if not_a_name {
        return None;
    }
    let mut text = line[colon + mark.len_utf8()..].trim();
    while let Some(rest) = text.strip_prefix(['（', '(']) {
        let close = rest.find(['）', ')'])?;
        marks.push_str(&rest[..close].to_ascii_uppercase());
        text = rest[close..].trim_start_matches(['）', ')']).trim_start();
    }
    let text = text.trim_matches(['"', '“', '”', '「', '」']).trim();
    if text.is_empty() {
        return None;
    }
    let has = |words: &[&str]| words.iter().any(|word| marks.contains(word));
    Some(Speech {
        speaker: name,
        text,
        off_camera: has(&["OS", "O.S", "画外", "电话"]),
        voiceover: matches!(name, "旁白" | "解说") || has(&["VO", "V.O", "内心", "独白"]),
    })
}

/// Speech quoted inside a prose line.
fn quotes(line: &str) -> Vec<&str> {
    let mut found = Vec::new();
    let mut rest = line;
    while let Some(open) = rest.find(['“', '「']) {
        let body = &rest[open..];
        let body = &body[body.chars().next().map_or(0, char::len_utf8)..];
        let Some(close) = body.find(['”', '」']) else {
            break;
        };
        if close > 0 {
            found.push(&body[..close]);
        }
        rest = &body[close..];
        rest = &rest[rest.chars().next().map_or(0, char::len_utf8)..];
    }
    found
}

fn sentences(line: &str) -> usize {
    let mut narration = line.to_string();
    for quote in quotes(line) {
        narration = narration.replacen(quote, "", 1);
    }
    narration
        .split(['。', '！', '？', '!', '?', '；', ';'])
        .filter(|part| part.chars().any(char::is_alphanumeric))
        .count()
}

fn is_label(line: &str) -> bool {
    line.split_once(['：', ':'])
        .is_some_and(|(head, _)| matches!(head.trim(), "时间" | "地点" | "人物" | "场景" | "备注"))
}

/// Non-narrative lines in the document header: episode titles, markdown titles
/// and production metadata labels. They sit inside a scene's contiguous line
/// range but are not story content that occurrences have to cover.
pub fn is_document_header(line: &str) -> bool {
    let line = line.trim();
    if line.is_empty() {
        return true;
    }
    let hashes = line.chars().take_while(|c| *c == '#').count();
    if hashes > 0 && line[hashes..].starts_with(char::is_whitespace) {
        return true;
    }
    if let Some(rest) = line.strip_prefix('第') {
        let after_digits = rest.trim_start_matches(|c: char| {
            c.is_ascii_digit() || "０１２３４５６７８９零一二三四五六七八九十百两 ".contains(c)
        });
        // Unlike 第N场, 第N集 / 第N章 name the document, never a scene.
        if after_digits.len() < rest.len()
            && ['集', '章', '回']
                .iter()
                .any(|unit| after_digits.starts_with(*unit))
        {
            return true;
        }
    }
    line.split_once(['：', ':']).is_some_and(|(head, _)| {
        matches!(
            head.trim().trim_start_matches(['#', '*', ' ']),
            "剧名"
                | "片名"
                | "标题"
                | "作者"
                | "编剧"
                | "原著"
                | "日期"
                | "版本"
                | "题材"
                | "类型"
        )
    })
}

#[derive(Debug, Clone, Copy, Default)]
pub struct Estimate {
    pub dialogue_sec: f64,
    pub action_sec: f64,
}

impl Estimate {
    pub fn total(&self) -> f64 {
        self.dialogue_sec + self.action_sec
    }
}

/// Rough running time: speech at `rate` characters a second plus 2.5s for each
/// written action.
pub fn estimate(script: &str, rate: f64) -> Estimate {
    let mut out = Estimate::default();
    for line in script.lines().map(str::trim) {
        if line.is_empty() || is_scene_heading(line) || is_label(line) || is_document_header(line) {
            continue;
        }
        if let Some(speech) = parse_speech(line) {
            out.dialogue_sec += line_seconds(speech.text, rate) + LINE_GAP_SEC;
            continue;
        }
        for quote in quotes(line) {
            out.dialogue_sec += line_seconds(quote, rate) + LINE_GAP_SEC;
        }
        out.action_sec += sentences(line) as f64 * ACTION_SECONDS;
    }
    out
}

/// Verbatim occurrences of one screenplay-formatted scene. A scene with
/// standard speech lines always gets complete coverage: non-speech lines,
/// including narration with quoted speech, are action occurrences. Returns
/// `None` only for pure prose where the model must identify speakers.
pub fn occurrences(
    scene_id: &str,
    lines: &[&str],
    start: usize,
    end: usize,
) -> Option<(Vec<Value>, Vec<Value>)> {
    let mut dialogue = Vec::new();
    let mut actions = Vec::new();
    for number in start..=end.min(lines.len()) {
        let line = lines[number - 1].trim();
        if line.is_empty() || is_scene_heading(line) || is_document_header(line) {
            continue;
        }
        match parse_speech(line) {
            // Narration has no speaker to own a dialogue occurrence.
            Some(speech) if !speech.voiceover => dialogue.push(json!({
                "occurrence_id": format!("{scene_id}_D{:02}", dialogue.len() + 1),
                "speaker_name": speech.speaker,
                "speaker_id": "",
                "text": speech.text,
                "source_start_line": number,
                "source_end_line": number,
                "visibility": if speech.off_camera { "off_camera" } else { "on_camera" },
            })),
            _ => actions.push(json!({
                "occurrence_id": format!("{scene_id}_A{:02}", actions.len() + 1),
                "text": line.trim_start_matches('△').trim(),
                "source_start_line": number,
                "source_end_line": number,
            })),
        }
    }
    (!dialogue.is_empty()).then_some((dialogue, actions))
}

/// A camera instruction the author wrote into the script.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Directive {
    CloseUp,
    Insert,
    PushIn,
    PullOut,
    Pan,
    Track,
    HighAngle,
    LowAngle,
    Flashback,
}

impl Directive {
    pub fn label(self) -> &'static str {
        match self {
            Self::CloseUp => "特写",
            Self::Insert => "插入镜头",
            Self::PushIn => "推镜",
            Self::PullOut => "拉镜",
            Self::Pan => "摇镜",
            Self::Track => "跟拍",
            Self::HighAngle => "俯拍",
            Self::LowAngle => "仰拍",
            Self::Flashback => "闪回",
        }
    }
}

pub fn directives(line: &str) -> Vec<Directive> {
    let line = line.trim();
    // Words inside spoken text are not camera instructions.
    let scanned = match parse_speech(line) {
        Some(speech) => line.replacen(speech.text, "", 1),
        None => {
            let mut narration = line.to_string();
            for quote in quotes(line) {
                narration = narration.replacen(quote, "", 1);
            }
            narration
        }
    };
    let has = |words: &[&str]| words.iter().any(|word| scanned.contains(word));
    let mut found = Vec::new();
    for (directive, words) in [
        (Directive::CloseUp, &["特写"][..]),
        (Directive::Insert, &["插入镜头", "插入：", "【插入"][..]),
        (
            Directive::PushIn,
            &["推镜", "镜头推", "缓推", "【推近", "（推近"][..],
        ),
        (
            Directive::PullOut,
            &["拉镜", "镜头拉", "拉远镜头", "【拉远", "（拉远"][..],
        ),
        (Directive::Pan, &["摇镜", "镜头摇"][..]),
        (Directive::Track, &["跟拍", "跟镜", "镜头跟"][..]),
        (Directive::HighAngle, &["俯拍", "俯视镜头"][..]),
        (Directive::LowAngle, &["仰拍", "仰视镜头"][..]),
    ] {
        if has(words) {
            found.push(directive);
        }
    }
    if scanned.contains("闪回") && !has(&["闪回结束", "结束闪回"]) {
        found.push(Directive::Flashback);
    }
    found
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_speakers_delivery_marks_and_leaves_labels_alone() {
        let speech = parse_speech("周敏（低声）：你怎么现在才来？").unwrap();
        assert_eq!((speech.speaker, speech.text), ("周敏", "你怎么现在才来？"));
        assert!(!speech.off_camera && !speech.voiceover);
        assert!(parse_speech("陈屿（OS）：开门。").unwrap().off_camera);
        assert!(parse_speech("林夏VO：他在撒谎。").unwrap().voiceover);
        assert_eq!(parse_speech("林夏VO：他在撒谎。").unwrap().speaker, "林夏");
        assert!(parse_speech("旁白：三年后。").unwrap().voiceover);
        assert_eq!(parse_speech("老陈：（虚弱）水……").unwrap().text, "水……");
        for line in [
            "人物：林夏、陈屿",
            "时间：深夜",
            "她看见纸条上写着：快跑",
            "走廊尽头的灯一闪一闪。",
        ] {
            assert!(parse_speech(line).is_none(), "{line}");
        }
    }

    #[test]
    fn estimate_counts_speech_at_the_series_rate_and_actions_at_two_and_a_half() {
        let script = "内景 病房 夜\n人物：周敏\n周敏推门进来。她停住。\n周敏：一二三四五六七八九";
        let out = estimate(script, 4.5);
        assert!((out.action_sec - 5.0).abs() < 1e-9);
        assert!((out.dialogue_sec - 2.2).abs() < 1e-9);
        assert!(estimate(script, 3.0).dialogue_sec > out.dialogue_sec);
        let prose = estimate("他低声说：“快走。”然后关上门。", 4.5);
        assert!(prose.dialogue_sec > 0.0 && prose.action_sec > 0.0);
    }

    #[test]
    fn screenplay_scenes_yield_verbatim_occurrences_and_prose_does_not() {
        let lines = [
            "内景 病房 夜",
            "△监护仪滴滴作响。",
            "老陈：你是新来的护工？",
            "旁白：他忘了。",
        ];
        let (dialogue, actions) = occurrences("S001", &lines, 1, 4).unwrap();
        assert_eq!(dialogue.len(), 1);
        assert_eq!(dialogue[0]["occurrence_id"], "S001_D01");
        assert_eq!(dialogue[0]["speaker_name"], "老陈");
        assert_eq!(dialogue[0]["source_start_line"], 3);
        assert_eq!(actions.len(), 2);
        assert_eq!(actions[0]["text"], "监护仪滴滴作响。");
        for row in dialogue.iter().chain(&actions) {
            let line = row["source_start_line"].as_u64().unwrap() as usize;
            assert!(lines[line - 1].contains(row["text"].as_str().unwrap()));
        }
        let (quoted_d, quoted_a) =
            occurrences("S001", &["男人说。“拿包烟。”", "小唐：好。"], 1, 2).unwrap();
        assert_eq!(quoted_d.len(), 1);
        assert_eq!(quoted_a.len(), 1);
        assert!(occurrences("S001", &["走廊很长。"], 1, 1).is_none());
    }

    #[test]
    fn episode_titles_and_metadata_are_document_headers_not_scenes_or_actions() {
        for line in [
            "第1集 雨夜录音",
            "第十二集",
            "第十二章 雨夜",
            "# 雨夜录音",
            "编剧：张三",
            "剧名：雨夜录音",
        ] {
            assert!(is_document_header(line), "{line}");
        }
        for line in ["内景 传达室 夜", "第1场 传达室 夜", "第二天林夏赶到"] {
            assert!(!is_document_header(line), "{line}");
        }
        let script = "第1集 雨夜录音\n编剧：张三\n内景 传达室 夜\n录音笔里传出林父的声音：“保险柜密码是林夏生日。”\n林夏：关掉。";
        let lines: Vec<&str> = script.split('\n').collect();
        let (d, a) = occurrences("S001", &lines, 1, 5).unwrap();
        assert_eq!((d.len(), a.len()), (1, 1));
        assert_eq!(a[0]["source_start_line"], 4);
    }

    #[test]
    fn author_camera_directions_are_read_outside_speech() {
        assert_eq!(directives("【特写】回执单上的数字。"), [Directive::CloseUp]);
        assert_eq!(directives("镜头推近她的眼睛。"), [Directive::PushIn]);
        assert_eq!(directives("（闪回）三年前的雨夜。"), [Directive::Flashback]);
        assert!(directives("（闪回结束）").is_empty());
        assert!(directives("陈屿：给我个特写啊。").is_empty());
        assert!(directives("他把杯子推近一点。").is_empty());
    }
}
