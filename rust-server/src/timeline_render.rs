//! ffmpeg rendering of an EDL: trimmed video, native or dubbed sound, burned-in
//! subtitles.

use std::{
    path::{Path, PathBuf},
    process::Command,
};

use serde_json::Value;

const AUDIO_TRACKS: [&str; 4] = ["dialogue", "voiceover", "ambience", "music"];
const SAMPLE_RATE: u32 = 48_000;

pub struct Rendered {
    pub video: PathBuf,
    pub subtitles: Option<PathBuf>,
}

fn number(value: &Value, key: &str) -> f64 {
    value.get(key).and_then(Value::as_f64).unwrap_or(0.0)
}

fn track<'a>(timeline: &'a Value, kind: &str) -> Option<&'a Value> {
    timeline
        .get("tracks")
        .and_then(Value::as_array)?
        .iter()
        .find(|track| track.get("kind").and_then(Value::as_str) == Some(kind))
}

fn muted(track: &Value) -> bool {
    track.get("muted").and_then(Value::as_bool).unwrap_or(false)
}

fn rows<'a>(track: Option<&'a Value>, key: &str) -> Vec<&'a Value> {
    track
        .and_then(|track| track.get(key))
        .and_then(Value::as_array)
        .map(|rows| rows.iter().collect())
        .unwrap_or_default()
}

fn clip_asset(clip: &Value) -> Result<&str, String> {
    clip.get("asset_ref")
        .or_else(|| clip.get("asset_id"))
        .and_then(Value::as_str)
        .filter(|id| !id.is_empty())
        .ok_or_else(|| "EDL clip has no asset".to_string())
}

/// `(source_in, length)`; clips written before trimming carry only a duration.
fn clip_range(clip: &Value) -> Result<(f64, f64), String> {
    let source_in = number(clip, "source_in_sec");
    let length = match clip.get("source_out_sec").and_then(Value::as_f64) {
        Some(source_out) => source_out - source_in,
        None => number(clip, "duration_sec"),
    };
    if length <= 0.0 {
        return Err("EDL clip has no positive length".into());
    }
    Ok((source_in, length))
}

fn run(command: &mut Command) -> Result<(), String> {
    let output = command
        .output()
        .map_err(|error| format!("ffmpeg: {error}"))?;
    if output.status.success() {
        return Ok(());
    }
    let stderr = String::from_utf8_lossy(&output.stderr);
    let lines: Vec<&str> = stderr.lines().collect();
    let tail = lines[lines.len().saturating_sub(8)..].join("\n");
    Err(format!("ffmpeg render failed: {tail}"))
}

pub fn has_audio_stream(path: &Path) -> bool {
    Command::new("ffprobe")
        .args([
            "-v",
            "error",
            "-select_streams",
            "a",
            "-show_entries",
            "stream=index",
            "-of",
            "csv=p=0",
        ])
        .arg(path)
        .output()
        .map(|output| !output.stdout.is_empty())
        .unwrap_or(false)
}

fn ffmpeg() -> Command {
    let mut command = Command::new("ffmpeg");
    command.args(["-y", "-hide_banner", "-nostdin"]);
    command
}

struct Frame {
    width: i64,
    height: i64,
    fps: i64,
}

fn segment(
    frame: &Frame,
    source: Option<(&Path, f64)>,
    length: f64,
    native_gain: Option<f64>,
    fades: (f64, f64),
    output: &Path,
) -> Result<(), String> {
    let Frame { width, height, fps } = *frame;
    let mut command = ffmpeg();
    match source {
        Some((path, source_in)) => {
            command
                .args(["-ss", &format!("{source_in:.3}")])
                .arg("-i")
                .arg(path);
        }
        None => {
            command.args([
                "-f",
                "lavfi",
                "-i",
                &format!("color=c=black:s={width}x{height}:r={fps}"),
            ]);
        }
    }
    let use_native =
        native_gain.is_some() && source.is_some_and(|(path, _)| has_audio_stream(path));
    if !use_native {
        command.args([
            "-f",
            "lavfi",
            "-i",
            &format!("anullsrc=r={SAMPLE_RATE}:cl=stereo"),
        ]);
    }
    let mut video = format!(
        "scale={width}:{height}:force_original_aspect_ratio=decrease,pad={width}:{height}:(ow-iw)/2:(oh-ih)/2,setsar=1,fps={fps},tpad=stop_mode=clone:stop_duration={length:.3},format=yuv420p"
    );
    let (fade_in, fade_out) = fades;
    if fade_in > 0.0 {
        video.push_str(&format!(",fade=t=in:st=0:d={fade_in:.3}"));
    }
    if fade_out > 0.0 {
        video.push_str(&format!(
            ",fade=t=out:st={:.3}:d={fade_out:.3}",
            (length - fade_out).max(0.0)
        ));
    }
    command.args(["-t", &format!("{length:.3}")]);
    command.args(["-map", "0:v:0", "-map"]);
    command.arg(if use_native { "0:a:0" } else { "1:a:0" });
    let audio = match native_gain.filter(|_| use_native) {
        Some(gain) => format!("volume={gain:.3},apad"),
        None => "apad".into(),
    };
    command.args(["-vf", &video, "-af", &audio]);
    command.args([
        "-c:v",
        "libx264",
        "-preset",
        "veryfast",
        "-crf",
        "18",
        "-c:a",
        "pcm_s16le",
        "-ar",
    ]);
    command.args([&SAMPLE_RATE.to_string(), "-ac", "2", "-shortest"]);
    command.arg(output);
    run(&mut command)
}

fn wrap(text: &str, width: usize) -> String {
    let mut lines = vec![String::new()];
    let mut word = String::new();
    let mut tokens = Vec::new();
    for ch in text.trim().chars() {
        if ch.is_ascii_alphanumeric() || ch == '\'' {
            word.push(ch);
            continue;
        }
        if !word.is_empty() {
            tokens.push(std::mem::take(&mut word));
        }
        if ch != '\n' {
            tokens.push(ch.to_string());
        }
    }
    if !word.is_empty() {
        tokens.push(word);
    }
    for token in tokens {
        let current = lines.last_mut().expect("at least one line");
        let punctuation = token
            .chars()
            .all(|ch| "，。！？、；：,.!?;:…”’）)".contains(ch));
        if !punctuation
            && !current.is_empty()
            && current.chars().count() + token.chars().count() > width
        {
            lines.push(token.trim_start().to_string());
        } else {
            current.push_str(&token);
        }
    }
    lines.retain(|line| !line.trim().is_empty());
    lines.join("\n")
}

fn srt_time(seconds: f64) -> String {
    let millis = (seconds.max(0.0) * 1000.0).round() as u64;
    format!(
        "{:02}:{:02}:{:02},{:03}",
        millis / 3_600_000,
        millis / 60_000 % 60,
        millis / 1000 % 60,
        millis % 1000
    )
}

pub fn srt(cues: &[&Value], wrap_at: usize) -> String {
    let mut out = String::new();
    let mut index = 0;
    for cue in cues {
        let text = cue.get("text").and_then(Value::as_str).unwrap_or("");
        let text = wrap(text, wrap_at);
        if text.is_empty() {
            continue;
        }
        index += 1;
        out.push_str(&format!(
            "{index}\n{} --> {}\n{text}\n\n",
            srt_time(number(cue, "start_sec")),
            srt_time(number(cue, "end_sec"))
        ));
    }
    out
}

fn require_subtitle_support() -> Result<(), String> {
    let filters = Command::new("ffmpeg")
        .args(["-hide_banner", "-filters"])
        .output()
        .map_err(|error| format!("ffmpeg: {error}"))?;
    if !String::from_utf8_lossy(&filters.stdout).contains(" subtitles ") {
        return Err("烧录字幕需要带 libass 的 ffmpeg；安装后重试，或静音字幕轨".into());
    }
    if let Ok(fonts) = Command::new("fc-list").arg(":lang=zh").output() {
        if fonts.status.success() && fonts.stdout.is_empty() {
            return Err("系统没有中文字体，字幕会变成方框；请安装 CJK 字体或静音字幕轨".into());
        }
    }
    Ok(())
}

pub fn render(
    timeline: &Value,
    resolve: impl Fn(&str) -> Result<PathBuf, String>,
    dir: &Path,
    name: &str,
) -> Result<Rendered, String> {
    std::fs::create_dir_all(dir).map_err(|error| error.to_string())?;
    let dir = dir.canonicalize().map_err(|error| error.to_string())?;
    let absolute = |id: &str| -> Result<PathBuf, String> {
        resolve(id)?
            .canonicalize()
            .map_err(|error| format!("asset {id}: {error}"))
    };
    let frame = Frame {
        width: timeline.get("width").and_then(Value::as_i64).unwrap_or(720),
        height: timeline
            .get("height")
            .and_then(Value::as_i64)
            .unwrap_or(1280),
        fps: timeline.get("fps").and_then(Value::as_i64).unwrap_or(24),
    };
    let video_track = track(timeline, "video");
    let video_muted = video_track.is_some_and(muted);
    let mut clips = rows(video_track, "clips");
    if clips.is_empty() {
        return Err("EDL render requires a compiled timeline with clips".into());
    }
    let start_of = |clip: &Value| {
        clip.get("timeline_start_sec")
            .or_else(|| clip.get("start_sec"))
            .and_then(Value::as_f64)
    };
    clips.sort_by(|a, b| {
        start_of(a)
            .unwrap_or(0.0)
            .total_cmp(&start_of(b).unwrap_or(0.0))
    });

    let mut list = String::new();
    let mut cursor = 0.0;
    let mut count = 0;
    let mut add = |source: Option<(&Path, f64)>,
                   length: f64,
                   native: Option<f64>,
                   fades: (f64, f64)|
     -> Result<(), String> {
        let file = format!("{name}_seg{count:03}.mkv");
        segment(&frame, source, length, native, fades, &dir.join(&file))?;
        list.push_str(&format!("file '{file}'\n"));
        count += 1;
        Ok(())
    };
    for clip in clips {
        let start = start_of(clip).unwrap_or(cursor);
        if start > cursor + 0.02 {
            add(None, start - cursor, None, (0.0, 0.0))?;
            cursor = start;
        }
        let (source_in, length) = clip_range(clip)?;
        let path = absolute(clip_asset(clip)?)?;
        let native = !video_muted
            && !muted(clip)
            && clip
                .get("native_audio")
                .and_then(Value::as_bool)
                // Clips written before trimming kept the take's own sound.
                .unwrap_or_else(|| clip.get("source_in_sec").is_none());
        add(
            Some((&path, source_in)),
            length,
            native.then(|| clip.get("gain").and_then(Value::as_f64).unwrap_or(1.0)),
            (number(clip, "fade_in_sec"), number(clip, "fade_out_sec")),
        )?;
        cursor += length;
    }
    let list_path = dir.join(format!("{name}_segments.txt"));
    std::fs::write(&list_path, &list).map_err(|error| error.to_string())?;

    let subtitle_track = track(timeline, "subtitle");
    let cues = rows(subtitle_track, "cues");
    let portrait = frame.height > frame.width;
    let text = srt(&cues, if portrait { 14 } else { 26 });
    let subtitle_file = format!("{name}.srt");
    let subtitles = if text.is_empty() {
        None
    } else {
        std::fs::write(dir.join(&subtitle_file), &text).map_err(|error| error.to_string())?;
        Some(dir.join(&subtitle_file))
    };
    let burn = subtitles.is_some() && !subtitle_track.is_some_and(muted);
    if burn {
        require_subtitle_support()?;
    }

    let mut command = ffmpeg();
    command.current_dir(&dir);
    command
        .args(["-f", "concat", "-safe", "0", "-i"])
        .arg(&list_path);
    let mut graph = Vec::new();
    let mut inputs = vec!["[0:a]".to_string()];
    for kind in AUDIO_TRACKS {
        let Some(audio) = track(timeline, kind).filter(|track| !muted(track)) else {
            continue;
        };
        for clip in rows(Some(audio), "clips").into_iter().filter(|clip| !muted(clip)) {
            let (source_in, length) = clip_range(clip)?;
            command.arg("-i").arg(absolute(clip_asset(clip)?)?);
            let index = inputs.len();
            let gain = clip.get("gain").and_then(Value::as_f64).unwrap_or(1.0);
            let delay = (number(clip, "timeline_start_sec") * 1000.0).round() as i64;
            let mut chain = format!(
                "[{index}:a]atrim={source_in:.3}:{:.3},asetpts=PTS-STARTPTS,aresample={SAMPLE_RATE},aformat=channel_layouts=stereo,volume={gain:.3}",
                source_in + length
            );
            let fade_in = number(clip, "fade_in_sec");
            if fade_in > 0.0 {
                chain.push_str(&format!(",afade=t=in:st=0:d={fade_in:.3}"));
            }
            let fade_out = number(clip, "fade_out_sec");
            if fade_out > 0.0 {
                chain.push_str(&format!(
                    ",afade=t=out:st={:.3}:d={fade_out:.3}",
                    (length - fade_out).max(0.0)
                ));
            }
            chain.push_str(&format!(",adelay={delay}:all=1[a{index}]"));
            graph.push(chain);
            inputs.push(format!("[a{index}]"));
        }
    }
    let target = timeline
        .get("loudness_target")
        .and_then(Value::as_f64)
        .unwrap_or(-14.0);
    graph.push(format!(
        "{}amix=inputs={}:duration=first:normalize=0,loudnorm=I={target}:TP=-1.5:LRA=11,aresample={SAMPLE_RATE}[aout]",
        inputs.join(""),
        inputs.len()
    ));
    if burn {
        let (size, margin) = if portrait { (11, 48) } else { (17, 18) };
        graph.push(format!(
            "[0:v]subtitles={subtitle_file}:force_style='FontSize={size},Outline=1,Shadow=0,MarginV={margin}'[vout]"
        ));
    }
    let output = dir.join(format!("{name}.mp4"));
    command.args(["-filter_complex", &graph.join(";")]);
    command.args([
        "-map",
        if burn { "[vout]" } else { "0:v:0" },
        "-map",
        "[aout]",
    ]);
    if burn {
        command.args(["-c:v", "libx264", "-preset", "medium", "-crf", "19"]);
    } else {
        command.args(["-c:v", "copy"]);
    }
    command.args(["-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart"]);
    command.args(["-t", &format!("{cursor:.3}")]);
    command.arg(&output);
    run(&mut command)?;
    for index in 0..list.lines().count() {
        let _ = std::fs::remove_file(dir.join(format!("{name}_seg{index:03}.mkv")));
    }
    let _ = std::fs::remove_file(&list_path);
    Ok(Rendered {
        video: output,
        subtitles,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn make(args: &[&str], output: &Path) {
        run(ffmpeg().args(args).arg(output)).unwrap();
    }

    fn duration(path: &Path) -> f64 {
        let output = Command::new("ffprobe")
            .args(["-v", "error", "-show_entries", "format=duration", "-of"])
            .arg("default=noprint_wrappers=1:nokey=1")
            .arg(path)
            .output()
            .unwrap();
        String::from_utf8_lossy(&output.stdout)
            .trim()
            .parse()
            .unwrap()
    }

    #[test]
    fn wraps_chinese_subtitles_without_orphan_punctuation() {
        assert_eq!(wrap("一二三四五六。七八", 6), "一二三四五六。\n七八");
        assert_eq!(wrap("hello brave world", 11), "hello brave\nworld");
    }

    #[test]
    fn render_trims_clips_and_mixes_dubbing_and_subtitles() {
        let dir = std::env::temp_dir().join(format!("film-render-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let first = dir.join("first.mp4");
        make(
            &[
                "-f",
                "lavfi",
                "-i",
                "testsrc=s=64x112:r=24:d=4",
                "-f",
                "lavfi",
                "-i",
                "sine=f=300:d=4",
                "-shortest",
                "-pix_fmt",
                "yuv420p",
            ],
            &first,
        );
        let second = dir.join("second.mp4");
        make(
            &[
                "-f",
                "lavfi",
                "-i",
                "testsrc=s=112x64:r=30:d=5",
                "-pix_fmt",
                "yuv420p",
            ],
            &second,
        );
        let voice = dir.join("voice.wav");
        make(&["-f", "lavfi", "-i", "sine=f=500:d=1"], &voice);
        let timeline = json!({
            "width": 180, "height": 320, "fps": 24,
            "tracks": [
                {"kind": "video", "clips": [
                    {"asset_ref": "first", "source_in_sec": 0, "source_out_sec": 2, "timeline_start_sec": 0, "native_audio": true},
                    {"asset_ref": "second", "source_in_sec": 0, "source_out_sec": 3, "timeline_start_sec": 2}
                ]},
                {"kind": "dialogue", "clips": [
                    {"asset_ref": "voice", "source_in_sec": 0, "source_out_sec": 1, "timeline_start_sec": 2.2}
                ]},
                {"kind": "subtitle", "cues": [{"start_sec": 2.2, "end_sec": 3.2, "text": "别走"}]}
            ]
        });
        let rendered = render(
            &timeline,
            |id| {
                Ok(match id {
                    "first" => first.clone(),
                    "second" => second.clone(),
                    _ => voice.clone(),
                })
            },
            &dir.join("out"),
            "render",
        )
        .unwrap();
        assert!((duration(&rendered.video) - 5.0).abs() < 0.1);
        assert!(has_audio_stream(&rendered.video));
        assert!(std::fs::read_to_string(rendered.subtitles.unwrap())
            .unwrap()
            .contains("别走"));
        std::fs::remove_dir_all(&dir).unwrap();
    }
}
