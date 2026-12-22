use std::{
    path::{Path, PathBuf},
    process::Command,
};

use serde_json::{json, Value};

use crate::library::read_json;

const TOLERANCE: f64 = 1.0 / 24.0 + 0.01;

pub fn render_group(previz_dir: &Path, group_id: &str) -> Result<Value, String> {
    let handoff = read_json(&previz_dir.join("handoff.json"))?;
    let group = handoff
        .get("groups")
        .and_then(Value::as_array)
        .and_then(|rows| {
            rows.iter()
                .find(|row| row.get("group_id").and_then(Value::as_str) == Some(group_id))
        })
        .cloned()
        .ok_or_else(|| format!("prepared handoff has no group {group_id}"))?;
    let workdir = PathBuf::from(group.get("workdir").and_then(Value::as_str).unwrap_or(""));
    let shot_config = PathBuf::from(
        group
            .get("shot_config")
            .and_then(Value::as_str)
            .unwrap_or(""),
    );
    if !shot_config.is_file() {
        return Err(format!("shot_config missing: {}", shot_config.display()));
    }
    let packet = read_json(&shot_config)?;
    if packet.pointer("/group/group_id").and_then(Value::as_str) != Some(group_id) {
        return Err(format!(
            "{group_id}: shot_config group_id does not match handoff"
        ));
    }
    let frames_dir = workdir.join("frames");
    if frames_dir.exists() {
        std::fs::remove_dir_all(&frames_dir).map_err(|error| error.to_string())?;
    }
    std::fs::create_dir_all(&frames_dir).map_err(|error| error.to_string())?;
    let script = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("src/previz_blender.py");
    let blender = blender_bin()?;
    let output = blender_command(&blender)?
        .args(["--background", "--python-exit-code", "1", "--python"])
        .arg(&script)
        .arg("--")
        .arg(&shot_config)
        .arg(group_id)
        .current_dir(&workdir)
        .output()
        .map_err(|error| format!("failed to start Blender: {error}"))?;
    if !output.status.success() {
        let stderr = String::from_utf8_lossy(&output.stderr);
        let stdout = String::from_utf8_lossy(&output.stdout);
        return Err(format!("Blender previz failed: {stderr}\n{stdout}"));
    }
    let expected = group
        .get("duration_frames")
        .and_then(Value::as_i64)
        .unwrap_or(0);
    let rendered = count_frames(&frames_dir, group_id)?;
    if rendered != expected {
        return Err(format!(
            "{group_id}: rendered frames {rendered} != {expected}"
        ));
    }
    let fps = handoff.get("fps").and_then(Value::as_i64).unwrap_or(24);
    let output_video = PathBuf::from(
        group
            .get("output_video")
            .and_then(Value::as_str)
            .unwrap_or(""),
    );
    let temp_video = workdir.join(format!("{group_id}.tmp.mp4"));
    let pattern = frames_dir.join(format!("{group_id}_%04d.png"));
    let ffmpeg = Command::new("ffmpeg")
        .args(["-y", "-framerate", &fps.to_string(), "-i"])
        .arg(&pattern)
        .args([
            "-c:v",
            "libx264",
            "-pix_fmt",
            "yuv420p",
            "-movflags",
            "+faststart",
        ])
        .arg(&temp_video)
        .output()
        .map_err(|error| format!("failed to start ffmpeg: {error}"))?;
    if !ffmpeg.status.success() || !temp_video.exists() {
        return Err(format!(
            "previz encode failed: {}",
            String::from_utf8_lossy(&ffmpeg.stderr)
        ));
    }
    let probe = probe_video(&temp_video)?;
    let output_size = handoff
        .get("output_size")
        .and_then(Value::as_str)
        .unwrap_or("");
    check_probe(group_id, &probe, expected, fps, output_size)?;
    std::fs::rename(&temp_video, &output_video).map_err(|error| error.to_string())?;
    let projection = read_json(&workdir.join("projection.json")).unwrap_or(json!({}));
    let yavg = static_yavg(&group, &output_video)?;
    Ok(json!({
        "group_id": group_id,
        "output_video": output_video,
        "start_frame": group.get("start_frame").cloned().unwrap_or(json!("")),
        "end_frame": group.get("end_frame").cloned().unwrap_or(json!("")),
        "validation": group.get("validation").cloned().unwrap_or(json!("")),
        "frames": probe.frames,
        "fps": fps,
        "width": probe.width,
        "height": probe.height,
        "duration": probe.duration,
        "projection": projection,
        "static_yavg": yavg,
        "blender": blender,
        "world_read_only": handoff.pointer("/world/read_only").cloned().unwrap_or(json!(false)),
    }))
}

pub fn validate_clip(handoff: &Value, group_id: &str) -> Result<Value, String> {
    if handoff.get("contract_version").and_then(Value::as_str) != Some("previz_handoff.v1") {
        return Err("contract_version must be previz_handoff.v1".into());
    }
    let group = handoff
        .get("groups")
        .and_then(Value::as_array)
        .and_then(|rows| {
            rows.iter()
                .find(|row| row.get("group_id").and_then(Value::as_str) == Some(group_id))
        })
        .ok_or_else(|| format!("live handoff has no group {group_id}"))?;
    if group.get("editorial_cut_count").and_then(Value::as_i64) != Some(1) {
        return Err(format!("{group_id}: editorial_cut_count must be 1"));
    }
    let clip = PathBuf::from(
        group
            .get("output_video")
            .and_then(Value::as_str)
            .unwrap_or(""),
    );
    if !clip.is_file() {
        return Err(format!("missing clip {}", clip.display()));
    }
    let shot_config = PathBuf::from(
        group
            .get("shot_config")
            .and_then(Value::as_str)
            .unwrap_or(""),
    );
    let packet = read_json(&shot_config)?;
    if packet.pointer("/group/group_id").and_then(Value::as_str) != Some(group_id) {
        return Err(format!(
            "{group_id}: shot_config group_id does not match handoff"
        ));
    }
    let expected = group
        .get("duration_frames")
        .and_then(Value::as_i64)
        .unwrap_or(0);
    let fps = handoff.get("fps").and_then(Value::as_i64).unwrap_or(24);
    let probe = probe_video(&clip)?;
    check_probe(
        group_id,
        &probe,
        expected,
        fps,
        handoff
            .get("output_size")
            .and_then(Value::as_str)
            .unwrap_or(""),
    )?;
    Ok(json!({
        "ok": true,
        "group_id": group_id,
        "frames": probe.frames,
        "fps": fps,
        "width": probe.width,
        "height": probe.height,
        "duration": probe.duration,
    }))
}

struct Probe {
    frames: i64,
    fps: f64,
    width: i64,
    height: i64,
    duration: f64,
}

fn check_probe(
    group_id: &str,
    probe: &Probe,
    expected: i64,
    fps: i64,
    output_size: &str,
) -> Result<(), String> {
    if probe.frames != expected {
        return Err(format!("{group_id}: frames {} != {expected}", probe.frames));
    }
    if (probe.fps - fps as f64).abs() > 0.01 {
        return Err(format!("{group_id}: fps {} != {fps}", probe.fps));
    }
    if (probe.duration - expected as f64 / fps as f64).abs() > TOLERANCE {
        return Err(format!(
            "{group_id}: duration {:.3}s != {:.3}s",
            probe.duration,
            expected as f64 / fps as f64
        ));
    }
    if !output_size.is_empty() {
        let mut parts = output_size.split(['x', 'X']);
        let width = parts
            .next()
            .and_then(|value| value.parse::<i64>().ok())
            .unwrap_or(0);
        let height = parts
            .next()
            .and_then(|value| value.parse::<i64>().ok())
            .unwrap_or(0);
        if (probe.width, probe.height) != (width, height) {
            return Err(format!(
                "{group_id}: resolution {}x{} != {output_size}",
                probe.width, probe.height
            ));
        }
    }
    Ok(())
}

pub fn video_duration(path: &Path) -> Result<f64, String> {
    Ok(probe_video(path)?.duration)
}

fn probe_video(path: &Path) -> Result<Probe, String> {
    let output = Command::new("ffprobe")
        .args([
            "-v",
            "error",
            "-select_streams",
            "v:0",
            "-count_frames",
            "-show_entries",
            "stream=width,height,r_frame_rate,nb_frames,nb_read_frames,duration",
            "-of",
            "json",
        ])
        .arg(path)
        .output()
        .map_err(|error| format!("ffprobe failed: {error}"))?;
    if !output.status.success() {
        return Err(format!(
            "cannot ffprobe {}: {}",
            path.display(),
            String::from_utf8_lossy(&output.stderr)
        ));
    }
    let parsed: Value =
        serde_json::from_slice(&output.stdout).map_err(|error| error.to_string())?;
    let stream = parsed
        .get("streams")
        .and_then(Value::as_array)
        .and_then(|rows| rows.first())
        .ok_or_else(|| format!("no video stream in {}", path.display()))?;
    let frames = stream
        .get("nb_read_frames")
        .or_else(|| stream.get("nb_frames"))
        .and_then(Value::as_str)
        .and_then(|value| value.parse::<i64>().ok())
        .ok_or_else(|| format!("cannot determine frames for {}", path.display()))?;
    let rate = stream
        .get("r_frame_rate")
        .and_then(Value::as_str)
        .unwrap_or("0/1");
    let mut rate_parts = rate.split('/');
    let num = rate_parts
        .next()
        .and_then(|value| value.parse::<f64>().ok())
        .unwrap_or(0.0);
    let den = rate_parts
        .next()
        .and_then(|value| value.parse::<f64>().ok())
        .unwrap_or(1.0);
    Ok(Probe {
        frames,
        fps: if den == 0.0 { 0.0 } else { num / den },
        width: stream.get("width").and_then(Value::as_i64).unwrap_or(0),
        height: stream.get("height").and_then(Value::as_i64).unwrap_or(0),
        duration: stream
            .get("duration")
            .and_then(Value::as_str)
            .and_then(|value| value.parse::<f64>().ok())
            .unwrap_or(0.0),
    })
}

fn static_yavg(group: &Value, clip: &Path) -> Result<Value, String> {
    let start = group.pointer("/spatial/camera/start");
    let end = group.pointer("/spatial/camera/end");
    if start != end {
        return Ok(json!({"checked": false, "reason": "camera moves"}));
    }
    let output = Command::new("ffmpeg")
        .args(["-i"])
        .arg(clip)
        .args([
            "-vf",
            "crop=iw/5:ih/5:0:0,signalstats,metadata=print:key=lavfi.signalstats.YAVG:file=-",
            "-f",
            "null",
            "-",
        ])
        .output()
        .map_err(|error| format!("YAVG probe failed: {error}"))?;
    let text = String::from_utf8_lossy(&output.stdout);
    let mut values = Vec::new();
    for line in text.lines() {
        if let Some((_, value)) = line.split_once("lavfi.signalstats.YAVG=") {
            if let Ok(number) = value.trim().parse::<f64>() {
                values.push(number);
            }
        }
    }
    if values.is_empty() {
        return Err("static camera YAVG produced no samples".into());
    }
    let min = values.iter().copied().fold(f64::INFINITY, f64::min);
    let max = values.iter().copied().fold(f64::NEG_INFINITY, f64::max);
    let range = max - min;
    if range > 2.0 {
        return Err(format!("static camera YAVG range {range:.4} is not stable"));
    }
    Ok(json!({
        "checked": true,
        "samples": values.len(),
        "min": min,
        "max": max,
        "range": range,
    }))
}

fn count_frames(dir: &Path, group_id: &str) -> Result<i64, String> {
    let mut count = 0;
    for entry in std::fs::read_dir(dir).map_err(|error| error.to_string())? {
        let name = entry.map_err(|error| error.to_string())?.file_name();
        let name = name.to_string_lossy();
        if name.starts_with(&format!("{group_id}_"))
            && name.ends_with(".png")
            && !name.contains("%04d")
        {
            count += 1;
        }
    }
    Ok(count)
}

/// Workbench needs a GL context. On Linux a virtual display is used whenever it is
/// installed, so a render never depends on the session's `DISPLAY` being usable.
fn blender_command(blender: &Path) -> Result<Command, String> {
    if !cfg!(target_os = "linux") {
        return Ok(Command::new(blender));
    }
    if Command::new("xvfb-run").arg("--help").output().is_ok() {
        let mut command = Command::new("xvfb-run");
        command.arg("-a").arg(blender);
        return Ok(command);
    }
    let has_display = ["DISPLAY", "WAYLAND_DISPLAY"]
        .iter()
        .any(|key| std::env::var_os(key).is_some());
    if !has_display {
        return Err("Blender 在无显示器的 Linux 上需要 xvfb-run，请安装 xvfb".into());
    }
    Ok(Command::new(blender))
}

fn blender_bin() -> Result<PathBuf, String> {
    if let Ok(path) = std::env::var("BLENDER_BIN") {
        let path = PathBuf::from(path);
        if path.exists() {
            return Ok(path);
        }
        return Err(format!("BLENDER_BIN does not exist: {}", path.display()));
    }
    let app = PathBuf::from("/Applications/Blender.app/Contents/MacOS/Blender");
    if app.exists() {
        return Ok(app);
    }
    Ok(PathBuf::from("blender"))
}

#[cfg(test)]
mod tests {
    #[test]
    fn blender_script_keeps_handoff_render_rules() {
        let script = include_str!("previz_blender.py");
        assert!(script.contains("HORIZONTAL"));
        assert!(script.contains("world_to_camera_view"));
        assert!(script.contains("####"));
        assert!(script.contains("1.75"));
        assert!(script.contains("kind\") == \"wall\""));
        assert!(!script.contains("%04d"));
    }
}
