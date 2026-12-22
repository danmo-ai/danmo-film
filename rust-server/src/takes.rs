//! What happens to a finished take: cheap defect checks, and handing its tail
//! to the shots that continue from it.

use std::{path::Path, process::Command};

use serde_json::{json, Value};

use crate::{
    assets,
    library::{find_record, now_stamp, write_record},
    media_runtime::{group_public_id, live_groups},
};

const TAIL_CLIP_SEC: f64 = 2.0;

fn filter_log(path: &Path, filter: &str) -> Result<String, String> {
    let output = Command::new("ffmpeg")
        .args(["-hide_banner", "-nostdin", "-i"])
        .arg(path)
        .args(["-vf", filter, "-an", "-f", "null", "-"])
        .output()
        .map_err(|error| format!("ffmpeg: {error}"))?;
    let log = String::from_utf8_lossy(&output.stderr).into_owned();
    if !output.status.success() {
        return Err(format!("ffmpeg could not read {}", path.display()));
    }
    Ok(log)
}

/// Every number that follows `key` in an ffmpeg log.
fn logged(log: &str, key: &str) -> Vec<f64> {
    log.split(key)
        .skip(1)
        .filter_map(|rest| {
            rest.trim_start_matches([':', '=', ' '])
                .split(|ch: char| !(ch.is_ascii_digit() || ch == '.'))
                .next()?
                .parse()
                .ok()
        })
        .collect()
}

/// Short, black or frozen footage, described for the take browser. These never
/// reject a take; the operator decides.
pub fn defects(path: &Path, planned: f64, measured: f64) -> Vec<String> {
    let mut found = Vec::new();
    if planned > 0.0 && measured + 0.25 < planned {
        found.push(format!("素材 {measured:.1} 秒，短于计划的 {planned} 秒"));
    }
    let log = match filter_log(
        path,
        "blackdetect=d=0.2:pix_th=0.10,freezedetect=n=-60dB:d=1",
    ) {
        Ok(log) => log,
        Err(error) => {
            found.push(error);
            return found;
        }
    };
    let black: f64 = logged(&log, "black_duration").iter().sum();
    if black > 0.5 || (measured > 0.0 && black > measured * 0.25) {
        found.push(format!("黑场 {black:.1} 秒"));
    }
    let starts = logged(&log, "freeze_start");
    let durations = logged(&log, "freeze_duration");
    let mut frozen: f64 = durations.iter().sum();
    // A freeze that lasts to the end has a start and no duration.
    if starts.len() > durations.len() {
        frozen += (measured - starts[starts.len() - 1]).max(0.0);
    }
    if measured >= 2.0 && frozen > measured * 0.5 {
        found.push(format!("画面静止 {frozen:.1} 秒"));
    }
    found
}

/// A black or blown-out frame carries no blocking or lighting to continue from.
fn require_usable_frame(path: &Path) -> Result<(), String> {
    let log = filter_log(
        path,
        "signalstats,metadata=print:key=lavfi.signalstats.YAVG",
    )?;
    let luminance = *logged(&log, "lavfi.signalstats.YAVG")
        .first()
        .ok_or_else(|| "无法测量尾帧亮度".to_string())?;
    // Video is usually limited range: black sits at 16 and white at 235.
    if !(24.0..=235.0).contains(&luminance) {
        return Err(format!(
            "尾帧过黑或过曝（平均亮度 {luminance:.0}），请重做上一镜"
        ));
    }
    Ok(())
}

fn cut(args: &[&str], source: &Path, rest: &[&str], suffix: &str) -> Result<Vec<u8>, String> {
    let output = std::env::temp_dir().join(format!(
        "film_tail_{}.{suffix}",
        uuid::Uuid::new_v4().simple()
    ));
    let status = Command::new("ffmpeg")
        .args(["-y", "-hide_banner", "-loglevel", "error", "-nostdin"])
        .args(args)
        .arg("-i")
        .arg(source)
        .args(rest)
        .arg(&output)
        .status()
        .map_err(|error| format!("ffmpeg: {error}"))?;
    let bytes = std::fs::read(&output).map_err(|error| format!("尾部提取失败：{error}"));
    let _ = std::fs::remove_file(&output);
    if !status.success() {
        return Err("ffmpeg could not cut the tail of the take".into());
    }
    bytes
}

/// The frame just before the end (the very last one is often blurred), and for
/// a split action also the last two seconds as a clip.
fn extract_tail(source: &Path, duration: f64, clip: bool) -> Result<(String, String), String> {
    let at = format!("{:.3}", (duration - 1.0 / 12.0).max(0.0));
    let frame = cut(&["-ss", &at], source, &["-frames:v", "1"], "png")?;
    let check = std::env::temp_dir().join(format!(
        "film_tail_check_{}.png",
        uuid::Uuid::new_v4().simple()
    ));
    std::fs::write(&check, &frame).map_err(|error| error.to_string())?;
    let usable = require_usable_frame(&check);
    let _ = std::fs::remove_file(&check);
    usable?;
    let frame_id = assets::create_from_bytes("image", "image/png", "film-tail-frame", &frame)?;
    if !clip {
        return Ok((frame_id, String::new()));
    }
    let from = format!("{:.3}", (duration - TAIL_CLIP_SEC).max(0.0));
    let video = cut(
        &["-ss", &from],
        source,
        &["-an", "-c:v", "libx264", "-pix_fmt", "yuv420p"],
        "mp4",
    )?;
    let video_id = assets::create_from_bytes("video", "video/mp4", "film-tail-clip", &video)?;
    Ok((frame_id, video_id))
}

/// Locks the accepted take's tail onto every group that continues from it. A
/// dependent that already has takes from another tail goes stale.
pub fn relay_tail(episode_id: &str, upstream_id: &str, take_id: &str) -> Result<(), String> {
    let take =
        find_record("media_take", take_id)?.ok_or_else(|| format!("take {take_id} not found"))?;
    let asset_id = take
        .pointer("/state/asset_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let duration = take
        .pointer("/state/duration_sec")
        .and_then(Value::as_f64)
        .unwrap_or(0.0);
    let pipe = crate::library::load_latest_pipeline(episode_id)?;
    for mut group in live_groups(episode_id)? {
        let text = |key: &str| {
            group
                .pointer(&format!("/state/{key}"))
                .and_then(Value::as_str)
                .unwrap_or("")
        };
        if text("depends_on_group_id") != upstream_id
            || text("continuation_source_take_id") == take_id
        {
            continue;
        }
        let split_action = group
            .pointer("/state/shot_ids/0")
            .and_then(Value::as_str)
            .and_then(|id| crate::video_prompt::shot_by_id(&pipe, id))
            .and_then(|shot| shot.pointer("/transition_in/continuity"))
            .and_then(Value::as_str)
            == Some("pixel_video");
        let tail = assets::get(asset_id)?
            .ok_or_else(|| format!("asset {asset_id} not found"))
            .and_then(|asset| {
                if duration <= 0.0 {
                    return Err("上一镜没有实测时长".to_string());
                }
                extract_tail(&assets::resolved_path(&asset), duration, split_action)
            });
        let group_id = group_public_id(&group);
        let state = group["state"]
            .as_object_mut()
            .ok_or_else(|| format!("group {group_id} has no state"))?;
        state.insert("continuation_source_take_id".into(), json!(take_id));
        state.remove("continuation_frame_asset_ref");
        state.remove("continuation_video_asset_ref");
        state.remove("continuation_error");
        match tail {
            Ok((frame, video)) => {
                state.insert("continuation_frame_asset_ref".into(), json!(frame));
                if !video.is_empty() {
                    state.insert("continuation_video_asset_ref".into(), json!(video));
                }
            }
            Err(error) => {
                state.insert("continuation_error".into(), json!(error));
            }
        }
        let take_refs = group
            .pointer("/state/take_refs")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        if !take_refs.is_empty() {
            for reference in &take_refs {
                let id = reference
                    .get("artifact_id")
                    .and_then(Value::as_str)
                    .unwrap_or("");
                let Some(mut downstream) = find_record("media_take", id)? else {
                    continue;
                };
                if downstream.get("status").and_then(Value::as_str) == Some("accepted") {
                    downstream["status"] = json!("candidate");
                    write_record(episode_id, &downstream)?;
                }
            }
            group["status"] = json!("stale");
        }
        group["updated_at"] = json!(now_stamp());
        write_record(episode_id, &group)?;
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn render(name: &str, source: &str) -> std::path::PathBuf {
        let path =
            std::env::temp_dir().join(format!("film-take-{}-{name}.mp4", std::process::id()));
        let status = Command::new("ffmpeg")
            .args(["-y", "-loglevel", "error", "-f", "lavfi", "-i", source])
            .args(["-t", "3", "-pix_fmt", "yuv420p"])
            .arg(&path)
            .status()
            .unwrap();
        assert!(status.success());
        path
    }

    #[test]
    fn flags_short_black_and_frozen_footage() {
        let moving = render("moving", "testsrc2=size=128x128:rate=12");
        assert_eq!(defects(&moving, 3.0, 3.0), Vec::<String>::new());
        assert!(require_usable_frame(&moving).is_ok());

        let black = render("black", "color=c=black:size=128x128:rate=12");
        let found = defects(&black, 5.0, 3.0).join("；");
        for expected in ["短于计划", "黑场", "画面静止"] {
            assert!(found.contains(expected), "{found}");
        }
        assert!(require_usable_frame(&black).is_err());
        let _ = std::fs::remove_file(moving);
        let _ = std::fs::remove_file(black);
    }
}
