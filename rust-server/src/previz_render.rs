use std::{
    fs::File,
    io::{BufRead, BufReader, Write},
    path::{Path, PathBuf},
    process::{Command, ExitStatus, Stdio},
    sync::{
        mpsc::{self, RecvTimeoutError},
        Arc,
    },
    time::{Duration, Instant},
};

use serde_json::{json, Value};

use crate::library::read_json;

const TOLERANCE: f64 = 1.0 / 24.0 + 0.01;

/// Renders the single group of a prepared packet. `progress` gets the share of
/// frames done; `cancelled` is polled while Blender runs.
pub fn render_group(
    handoff: &Value,
    group_id: &str,
    still_only: bool,
    progress: impl Fn(f64),
    cancelled: impl Fn() -> bool + Send + Sync + 'static,
) -> Result<Value, String> {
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
    let expected = group
        .get("duration_frames")
        .and_then(Value::as_i64)
        .unwrap_or(0);
    let frames_dir = workdir.join("frames");
    if frames_dir.exists() {
        std::fs::remove_dir_all(&frames_dir).map_err(|error| error.to_string())?;
    }
    std::fs::create_dir_all(&frames_dir).map_err(|error| error.to_string())?;
    let projection_path = workdir.join("projection.json");
    let _ = std::fs::remove_file(&projection_path);
    let script = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("src/previz_blender.py");
    let blender = blender_bin()?;
    let cancelled = Arc::new(cancelled);
    let render = Render {
        blender: &blender,
        script: &script,
        shot_config: &shot_config,
        group_id,
        workdir: &workdir,
        still_only,
    };
    let segments = group
        .get("segments")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if still_only {
        return render_stills(&render, &segments, &workdir, group_id, progress, cancelled);
    }
    let mut projections = Vec::new();
    if segments.len() > 1 {
        let parts = workdir.join("segments");
        let _ = std::fs::remove_dir_all(&parts);
        let mut done = 0;
        for (index, segment) in segments.iter().enumerate() {
            let count = segment
                .get("duration_frames")
                .and_then(Value::as_i64)
                .unwrap_or(0);
            let part = parts.join(index.to_string());
            std::fs::create_dir_all(part.join("frames")).map_err(|error| error.to_string())?;
            let cancel = cancelled.clone();
            render
                .run(
                    &part,
                    Some(index),
                    count,
                    move || cancel(),
                    |frame| progress((done + frame) as f64 / expected.max(1) as f64),
                )
                .map_err(|error| format!("镜头 {}：{error}", index + 1))?;
            for frame in 1..=count {
                std::fs::rename(
                    part.join("frames")
                        .join(format!("{group_id}_{frame:04}.png")),
                    frames_dir.join(format!("{group_id}_{:04}.png", done + frame)),
                )
                .map_err(|error| format!("镜头 {} 缺少第 {frame} 帧：{error}", index + 1))?;
            }
            if index == 0 {
                let _ = std::fs::copy(part.join("start.png"), workdir.join("start.png"));
            }
            if index + 1 == segments.len() {
                let _ = std::fs::copy(part.join("end.png"), workdir.join("end.png"));
            }
            projections.push(read_json(&part.join("projection.json")).unwrap_or(json!({})));
            done += count;
        }
    } else {
        let cancel = cancelled.clone();
        render.run(
            &workdir,
            None,
            expected,
            move || cancel(),
            |frame| progress(frame as f64 / expected.max(1) as f64),
        )?;
    }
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
    // start.png and end.png stay; the frame sequence is only encoder input.
    let _ = std::fs::remove_dir_all(&frames_dir);
    let openings = if segments.len() > 1 {
        (0..segments.len())
            .map(|index| {
                workdir
                    .join("segments")
                    .join(index.to_string())
                    .join("start.png")
            })
            .collect()
    } else {
        vec![workdir.join("start.png")]
    };
    let (projection, warnings) = if projections.is_empty() {
        let projection = read_json(&projection_path).unwrap_or(json!({}));
        let warnings = projection.get("warnings").cloned().unwrap_or(json!([]));
        (projection, warnings)
    } else {
        let warnings = shot_warnings(&projections);
        (json!({ "segments": projections }), json!(warnings))
    };
    Ok(json!({
        "group_id": group_id,
        "output_video": output_video,
        "stills": camera_setups(&segments, &openings),
        "start_frame": group.get("start_frame").cloned().unwrap_or(json!("")),
        "end_frame": group.get("end_frame").cloned().unwrap_or(json!("")),
        "validation": group.get("validation").cloned().unwrap_or(json!("")),
        "frames": probe.frames,
        "fps": fps,
        "width": probe.width,
        "height": probe.height,
        "duration": probe.duration,
        "projection": projection,
        "warnings": warnings,
        "blender": blender,
        "world_read_only": handoff.pointer("/world/read_only").cloned().unwrap_or(json!(false)),
    }))
}

fn shot_warnings(projections: &[Value]) -> Vec<String> {
    projections
        .iter()
        .enumerate()
        .flat_map(|(index, row)| {
            row.get("warnings")
                .and_then(Value::as_array)
                .into_iter()
                .flatten()
                .filter_map(Value::as_str)
                .map(move |text| format!("镜头 {}：{text}", index + 1))
        })
        .collect()
}

/// The opening frame of each different camera setup and the shots it stands for.
fn camera_setups(segments: &[Value], openings: &[PathBuf]) -> Vec<Value> {
    let mut seen = Vec::<(Value, Vec<usize>, &PathBuf)>::new();
    for (index, opening) in openings.iter().enumerate() {
        let segment = segments.get(index).cloned().unwrap_or_default();
        let key = json!([
            segment["spatial"]["camera"]["start"],
            segment["spatial"]["entry"],
            segment["shot_size"]
        ]);
        match seen.iter_mut().find(|row| row.0 == key && !key[0].is_null()) {
            Some(row) => row.1.push(index + 1),
            None => seen.push((key, vec![index + 1], opening)),
        }
    }
    seen.into_iter()
        .map(|(_, shots, path)| json!({"path": path, "shots": shots}))
        .collect()
}

/// One frame per shot and no video, for groups whose people and camera hold still.
fn render_stills(
    render: &Render,
    segments: &[Value],
    workdir: &Path,
    group_id: &str,
    progress: impl Fn(f64),
    cancelled: Arc<impl Fn() -> bool + Send + Sync + 'static>,
) -> Result<Value, String> {
    let mut openings = Vec::new();
    let mut projections = Vec::new();
    let count = segments.len().max(1);
    for index in 0..count {
        let many = segments.len() > 1;
        let part = if many {
            workdir.join("segments").join(index.to_string())
        } else {
            workdir.to_path_buf()
        };
        std::fs::create_dir_all(part.join("frames")).map_err(|error| error.to_string())?;
        let _ = std::fs::remove_file(part.join("start.png"));
        let cancel = cancelled.clone();
        render
            .run(&part, many.then_some(index), 1, move || cancel(), |_| {})
            .map_err(|error| format!("镜头 {}：{error}", index + 1))?;
        let opening = part.join("start.png");
        if !opening.is_file() {
            return Err(format!("{group_id}: 镜头 {} 没有渲出静帧", index + 1));
        }
        openings.push(opening);
        projections.push(read_json(&part.join("projection.json")).unwrap_or(json!({})));
        progress((index + 1) as f64 / count as f64);
    }
    Ok(json!({
        "group_id": group_id,
        "stills": camera_setups(segments, &openings),
        "warnings": shot_warnings(&projections),
        "projection": { "segments": projections },
        "blender": render.blender,
    }))
}

struct Render<'a> {
    blender: &'a Path,
    script: &'a Path,
    shot_config: &'a Path,
    group_id: &'a str,
    workdir: &'a Path,
    still_only: bool,
}

impl Render<'_> {
    /// One Blender run: the whole group, or one shot of a group that cuts.
    fn run(
        &self,
        workdir: &Path,
        segment: Option<usize>,
        frames: i64,
        cancelled: impl Fn() -> bool + Send + 'static,
        on_frame: impl Fn(i64),
    ) -> Result<(), String> {
        let mut command = blender_command(self.blender)?;
        command
            .args(["--background", "--python-exit-code", "1", "--python"])
            .arg(self.script)
            .arg("--")
            .arg(self.shot_config)
            .arg(self.group_id)
            .args(segment.map(|index| index.to_string()))
            .current_dir(self.workdir);
        if self.still_only {
            command.env("PREVIZ_STILL", "1");
        }
        let log_path = workdir.join("blender.log");
        let mut reason = String::new();
        // Software GL renders a 720x1280 frame in well under a second; this is
        // the point where a render is stuck, not slow.
        let limit = Duration::from_secs(180 + 4 * frames.max(0) as u64);
        let status = run_watched(command, &log_path, limit, cancelled, |line| {
            if let Some(frame) = line.strip_prefix("PREVIZ_FRAME ") {
                if let Ok(frame) = frame.trim().parse::<i64>() {
                    on_frame(frame);
                }
            } else if let Some(message) = line.strip_prefix("PREVIZ_ERROR ") {
                reason = message.trim().to_string();
            }
        })?;
        if status.success() {
            return Ok(());
        }
        if reason.is_empty() {
            reason = format!("Blender 渲染失败（{status}）：{}", last_error(&log_path));
        }
        Err(format!("{reason}。完整日志：{}", log_path.display()))
    }
}

/// Runs a command with stdout and stderr in `log_path`, feeding stdout lines to
/// `on_line`. The whole process tree is killed on timeout or cancellation.
fn run_watched(
    mut command: Command,
    log_path: &Path,
    limit: Duration,
    cancelled: impl Fn() -> bool + Send + 'static,
    mut on_line: impl FnMut(&str),
) -> Result<ExitStatus, String> {
    let mut log = File::create(log_path).map_err(|error| error.to_string())?;
    let stderr = log.try_clone().map_err(|error| error.to_string())?;
    command.stdout(Stdio::piped()).stderr(stderr);
    #[cfg(unix)]
    std::os::unix::process::CommandExt::process_group(&mut command, 0);
    let mut child = command
        .spawn()
        .map_err(|error| format!("failed to start Blender: {error}"))?;
    let stdout = child.stdout.take().ok_or("Blender stdout is not piped")?;
    let pid = child.id();
    let (done, finished) = mpsc::channel::<()>();
    let watchdog = std::thread::spawn(move || {
        let deadline = Instant::now() + limit;
        loop {
            match finished.recv_timeout(Duration::from_millis(200)) {
                Err(RecvTimeoutError::Timeout) => {}
                _ => return None,
            }
            let stop = if cancelled() {
                Some("白模渲染已取消".to_string())
            } else if Instant::now() >= deadline {
                Some(format!("Blender 渲染超过 {} 秒，已终止", limit.as_secs()))
            } else {
                None
            };
            if stop.is_some() {
                kill_tree(pid);
                return stop;
            }
        }
    });
    for line in BufReader::new(stdout).split(b'\n').map_while(Result::ok) {
        let _ = log.write_all(&line);
        let _ = log.write_all(b"\n");
        on_line(&String::from_utf8_lossy(&line));
    }
    let status = child.wait().map_err(|error| error.to_string());
    drop(done);
    if let Ok(Some(stopped)) = watchdog.join() {
        return Err(stopped);
    }
    status
}

/// `xvfb-run` wraps Blender, so killing only the child would orphan the render.
fn kill_tree(pid: u32) {
    let mut command = if cfg!(windows) {
        let mut command = Command::new("taskkill");
        command.args(["/T", "/F", "/PID", &pid.to_string()]);
        command
    } else {
        let mut command = Command::new("kill");
        command.args(["-KILL", "--", &format!("-{pid}")]);
        command
    };
    let _ = command.status();
}

fn last_error(log_path: &Path) -> String {
    let text = std::fs::read(log_path)
        .map(|bytes| String::from_utf8_lossy(&bytes).into_owned())
        .unwrap_or_default();
    let lines = || text.lines().map(str::trim).filter(|line| !line.is_empty());
    lines()
        .filter(|line| line.contains("Error") || line.contains("error:"))
        .last()
        .or_else(|| lines().last())
        .unwrap_or("没有输出")
        .to_string()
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
    let shots = group
        .get("shot_ids")
        .and_then(Value::as_array)
        .map_or(1, Vec::len);
    if group.get("editorial_cut_count").and_then(Value::as_u64) != Some(shots as u64) {
        return Err(format!("{group_id}: editorial_cut_count must be {shots}"));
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

    #[cfg(unix)]
    #[test]
    fn watched_commands_are_killed_on_timeout_and_cancel() {
        let temp = tempfile::tempdir().unwrap();
        let log = temp.path().join("run.log");
        // A grandchild that keeps the pipe open, like Blender under xvfb-run.
        let script = "echo started; sh -c 'sleep 30' ; true";
        let command = || {
            let mut command = super::Command::new("sh");
            command.args(["-c", script]);
            command
        };
        let began = std::time::Instant::now();
        let mut lines = Vec::new();
        let error = super::run_watched(
            command(),
            &log,
            std::time::Duration::from_millis(300),
            || false,
            |line| lines.push(line.to_string()),
        )
        .unwrap_err();
        assert!(error.contains("已终止"), "{error}");
        assert_eq!(lines, ["started"]);
        let error = super::run_watched(
            command(),
            &log,
            std::time::Duration::from_secs(20),
            || true,
            |_| {},
        )
        .unwrap_err();
        assert!(error.contains("取消"), "{error}");
        assert!(began.elapsed() < std::time::Duration::from_secs(10));
    }
}
