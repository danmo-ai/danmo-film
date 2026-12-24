//! Cuts accepted takes back to their planned length and lays dialogue and
//! subtitles over them, in the six-track EDL the workbench edits.

use serde_json::{json, Value};

use crate::speech::{self, CHARS_PER_SEC, LINE_GAP_SEC};

const SLACK_SEC: f64 = 0.05;

#[derive(Debug, Clone)]
pub struct LineFacts {
    pub text: String,
    pub speaker: String,
    pub voiceover: bool,
    /// Where this line's shot starts inside the group.
    pub shot_start_sec: f64,
    /// Dubbed audio asset and its measured length.
    pub audio: Option<(String, f64)>,
}

#[derive(Debug, Clone)]
pub struct GroupFacts {
    pub group_id: String,
    pub take_id: String,
    pub asset_id: String,
    pub planned_sec: f64,
    pub measured_sec: f64,
    /// The take was generated with the model's own sound.
    pub native_audio: bool,
    /// A still can be held for as long as its lines need.
    pub still: bool,
    pub lines: Vec<LineFacts>,
}

#[derive(Debug, Clone, PartialEq)]
struct Placed {
    start: f64,
    end: f64,
    line: usize,
}

struct Cut {
    out: f64,
    placed: Vec<Placed>,
    dubbed: Vec<Placed>,
}

fn place(lines: &[LineFacts]) -> Vec<Placed> {
    let mut cursor = 0.0;
    lines
        .iter()
        .enumerate()
        .map(|(line, facts)| {
            let start = f64::max(cursor, facts.shot_start_sec) + LINE_GAP_SEC;
            let length = match &facts.audio {
                Some((_, seconds)) => *seconds,
                None => speech::line_seconds(&facts.text, CHARS_PER_SEC),
            };
            cursor = start + length;
            Placed {
                start,
                end: cursor,
                line,
            }
        })
        .collect()
}

/// Out point of one take: the planned length, extended only as far as needed to
/// finish a line, never past the footage.
fn cut_group(group: &GroupFacts, warnings: &mut Vec<String>) -> Result<Cut, String> {
    let GroupFacts {
        group_id,
        measured_sec,
        ..
    } = group;
    let measured = *measured_sec;
    let planned = if group.planned_sec > 0.0 {
        group.planned_sec
    } else {
        measured
    };
    if measured + SLACK_SEC < planned {
        warnings.push(format!(
            "{group_id}: 素材 {measured:.2} 秒短于计划 {planned:.2} 秒"
        ));
    }
    let lines: Vec<LineFacts> = if group.native_audio {
        if group.lines.iter().any(|line| line.audio.is_some()) {
            warnings.push(format!("{group_id}: 使用模型原声，未混入配音"));
        }
        group
            .lines
            .iter()
            .map(|line| LineFacts {
                audio: None,
                ..line.clone()
            })
            .collect()
    } else {
        group.lines.clone()
    };
    let mut placed = place(&lines);
    let mut dubbed = Vec::new();
    let speech_end;
    if group.still {
        dubbed = placed
            .iter()
            .filter(|row| lines[row.line].audio.is_some())
            .cloned()
            .collect();
        speech_end = placed.last().map(|row| row.end).unwrap_or(0.0);
        if speech_end > planned + SLACK_SEC {
            warnings.push(format!(
                "{group_id}: 台词需要 {speech_end:.2} 秒，超过镜头计划 {planned:.2} 秒，请加长镜头或缩短台词"
            ));
        }
    } else if group.native_audio {
        speech_end = placed.last().map(|row| row.end).unwrap_or(0.0);
        if speech_end > measured {
            warnings.push(format!(
                "{group_id}: 台词按正常语速需要 {speech_end:.2} 秒，超过素材，请检查是否被截断"
            ));
            let scale = measured / speech_end;
            for row in &mut placed {
                row.start *= scale;
                row.end *= scale;
            }
        }
    } else {
        for row in &placed {
            let line = &lines[row.line];
            if line.audio.is_some() {
                dubbed.push(row.clone());
            } else if line.voiceover {
                warnings.push(format!("{group_id}: 旁白没有配音，仅保留字幕"));
            } else {
                return Err(format!(
                    "{group_id}: 素材没有原声且台词缺少配音，请先生成对白配音：{}",
                    line.text
                ));
            }
        }
        speech_end = dubbed.last().map(|row| row.end).unwrap_or(0.0);
        if speech_end > measured + SLACK_SEC {
            return Err(format!(
                "{group_id}: 配音需要 {speech_end:.2} 秒，超过素材 {measured:.2} 秒，请生成更长的镜头或缩短台词"
            ));
        }
    }
    let out = planned.max(speech_end);
    let out = if group.still { out } else { out.min(measured) };
    for row in placed.iter_mut().chain(dubbed.iter_mut()) {
        row.end = row.end.min(out);
    }
    let before = placed.len();
    placed.retain(|row| row.end - row.start > 0.05);
    if placed.len() < before {
        warnings.push(format!("{group_id}: 部分字幕超出画面时长，已省略"));
    }
    Ok(Cut {
        out,
        placed,
        dubbed,
    })
}

fn seconds(value: f64) -> f64 {
    (value * 1000.0).round() / 1000.0
}

const MUSIC_FADE_SEC: f64 = 1.5;

/// Replaces the music track with one asset looped to the picture length.
pub fn lay_music_bed(timeline: &mut Value, asset_id: &str, asset_sec: f64, gain: f64) {
    let total = timeline["duration_sec"].as_f64().unwrap_or(0.0);
    let mut clips = Vec::new();
    let mut start = 0.0;
    while asset_sec > SLACK_SEC && start + SLACK_SEC < total {
        let length = seconds(asset_sec.min(total - start));
        let last = start + length + SLACK_SEC >= total;
        clips.push(json!({
            "clip_id": format!("music_bed_{}", clips.len() + 1),
            "asset_ref": asset_id,
            "asset_id": asset_id,
            "source_in_sec": 0.0,
            "source_out_sec": length,
            "timeline_start_sec": seconds(start),
            "duration_sec": length,
            "gain": gain,
            "fade_out_sec": if last { MUSIC_FADE_SEC.min(length) } else { 0.0 },
        }));
        start += length;
    }
    if let Some(track) = timeline["tracks"]
        .as_array_mut()
        .and_then(|tracks| tracks.iter_mut().find(|track| track["kind"] == "music"))
    {
        track["clips"] = Value::Array(clips);
    }
}

pub fn build_timeline(
    episode_id: &str,
    fps: i64,
    width: i64,
    height: i64,
    groups: &[GroupFacts],
) -> Result<Value, String> {
    let mut video = Vec::new();
    let mut dialogue = Vec::new();
    let mut voiceover = Vec::new();
    let mut cues = Vec::new();
    let mut warnings = Vec::new();
    let mut cursor = 0.0;
    for group in groups {
        let cut = cut_group(group, &mut warnings)?;
        let group_id = &group.group_id;
        let length = seconds(cut.out);
        video.push(json!({
            "clip_id": format!("clip_{group_id}"),
            "group_id": group_id,
            "take_id": group.take_id,
            "take_ref": group.take_id,
            "asset_ref": group.asset_id,
            "asset_id": group.asset_id,
            "source_in_sec": 0.0,
            "source_out_sec": length,
            "timeline_start_sec": seconds(cursor),
            "duration_sec": length,
            "native_audio": group.native_audio,
        }));
        for (index, row) in cut.dubbed.iter().enumerate() {
            let line = &group.lines[row.line];
            let Some((asset, _)) = &line.audio else {
                continue;
            };
            let length = seconds(row.end - row.start);
            let clip = json!({
                "clip_id": format!("dlg_{group_id}_{index}"),
                "asset_ref": asset,
                "asset_id": asset,
                "source_in_sec": 0.0,
                "source_out_sec": length,
                "timeline_start_sec": seconds(cursor + row.start),
                "duration_sec": length,
                "gain": 1.0,
            });
            if line.voiceover {
                voiceover.push(clip);
            } else {
                dialogue.push(clip);
            }
        }
        for (index, row) in cut.placed.iter().enumerate() {
            let line = &group.lines[row.line];
            cues.push(json!({
                "cue_id": format!("cue_{group_id}_{index}"),
                "start_sec": seconds(cursor + row.start),
                "end_sec": seconds(cursor + row.end),
                "text": line.text,
                "speaker_ref": line.speaker,
            }));
        }
        cursor += length;
    }
    let total = seconds(cursor);
    Ok(json!({
        "timeline_id": format!("prod_{episode_id}_timeline"),
        "production_ref": format!("prod_{episode_id}"),
        "fps": fps,
        "width": width,
        "height": height,
        "sample_rate": 48000,
        "loudness_target": -14,
        "duration_sec": total,
        "warnings": warnings,
        "tracks": [
            {"kind": "video", "order": 0, "clips": video},
            {"kind": "dialogue", "order": 1, "clips": dialogue},
            {"kind": "voiceover", "order": 2, "clips": voiceover},
            {"kind": "ambience", "order": 3, "clips": []},
            {"kind": "music", "order": 4, "clips": []},
            {"kind": "subtitle", "order": 5, "cues": cues},
        ],
    }))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn group(planned: f64, measured: f64, native: bool, lines: Vec<LineFacts>) -> GroupFacts {
        GroupFacts {
            group_id: "SG_1".into(),
            take_id: "take_1".into(),
            asset_id: "fas_v".into(),
            planned_sec: planned,
            measured_sec: measured,
            native_audio: native,
            still: false,
            lines,
        }
    }

    fn line(text: &str, audio: Option<f64>) -> LineFacts {
        LineFacts {
            text: text.into(),
            speaker: "chr_a".into(),
            voiceover: false,
            shot_start_sec: 0.0,
            audio: audio.map(|seconds| ("fas_a".to_string(), seconds)),
        }
    }

    #[test]
    fn total_duration_follows_the_plan_after_trimming() {
        let groups = [
            group(2.0, 4.0, false, vec![]),
            group(3.0, 5.0, false, vec![]),
        ];
        let timeline = build_timeline("ep", 24, 720, 1280, &groups).unwrap();
        assert_eq!(timeline["duration_sec"], 5.0);
        assert_eq!(timeline["tracks"][0]["clips"][0]["source_out_sec"], 2.0);
        assert_eq!(timeline["tracks"][0]["clips"][1]["timeline_start_sec"], 2.0);
    }

    #[test]
    fn a_dubbed_line_holds_the_cut_until_it_ends() {
        let groups = [group(2.0, 4.0, false, vec![line("别走", Some(2.5))])];
        let timeline = build_timeline("ep", 24, 720, 1280, &groups).unwrap();
        assert_eq!(timeline["duration_sec"], 2.7);
        assert_eq!(timeline["tracks"][1]["clips"][0]["timeline_start_sec"], 0.2);
        assert_eq!(timeline["tracks"][5]["cues"][0]["end_sec"], 2.7);
    }

    #[test]
    fn a_later_shot_in_the_group_speaks_after_its_cut() {
        let mut second = line("别走", Some(1.0));
        second.shot_start_sec = 3.0;
        let groups = [group(5.0, 5.0, false, vec![second])];
        let timeline = build_timeline("ep", 24, 720, 1280, &groups).unwrap();
        assert_eq!(timeline["tracks"][5]["cues"][0]["start_sec"], 3.2);
    }

    #[test]
    fn native_sound_never_gets_a_second_voice() {
        let groups = [group(
            1.0,
            4.0,
            true,
            vec![line("一二三四五六七八九", Some(3.0))],
        )];
        let timeline = build_timeline("ep", 24, 720, 1280, &groups).unwrap();
        assert!(timeline["tracks"][1]["clips"]
            .as_array()
            .unwrap()
            .is_empty());
        assert_eq!(timeline["duration_sec"], 2.2);
        assert_eq!(timeline["tracks"][5]["cues"][0]["end_sec"], 2.2);
    }

    #[test]
    fn a_still_is_held_for_an_undubbed_line_and_says_so() {
        let mut still = group(
            2.0,
            2.0,
            false,
            vec![line("一二三四五六七八九十一二", None)],
        );
        still.still = true;
        let timeline = build_timeline("ep", 24, 720, 1280, &[still]).unwrap();
        assert!(timeline["duration_sec"].as_f64().unwrap() > 2.0);
        assert_eq!(timeline["tracks"][5]["cues"].as_array().unwrap().len(), 1);
        assert!(timeline["warnings"][0]
            .as_str()
            .unwrap()
            .contains("超过镜头计划"));
    }

    #[test]
    fn background_music_loops_to_the_picture_and_fades_out() {
        let groups = [group(5.0, 5.0, false, vec![])];
        let mut timeline = build_timeline("ep", 24, 720, 1280, &groups).unwrap();
        lay_music_bed(&mut timeline, "fas_m", 2.0, 0.3);
        let clips = timeline["tracks"][4]["clips"].as_array().unwrap();
        assert_eq!(clips.len(), 3);
        assert_eq!(clips[2]["timeline_start_sec"], 4.0);
        assert_eq!(clips[2]["duration_sec"], 1.0);
        assert_eq!(clips[2]["fade_out_sec"], 1.0);
        assert_eq!(clips[0]["fade_out_sec"], 0.0);
    }

    #[test]
    fn silent_take_without_dubbing_fails_loud() {
        let groups = [group(2.0, 4.0, false, vec![line("别走", None)])];
        assert!(build_timeline("ep", 24, 720, 1280, &groups)
            .unwrap_err()
            .contains("缺少配音"));
        let long = [group(2.0, 3.0, false, vec![line("别走", Some(4.0))])];
        assert!(build_timeline("ep", 24, 720, 1280, &long)
            .unwrap_err()
            .contains("超过素材"));
    }
}
