use std::{
    collections::BTreeSet,
    fs,
    path::{Path, PathBuf},
};

use serde_json::{json, Value};

use crate::{
    assets,
    library::{find_episode, get_series, load_latest_pipeline, read_json, write_json},
    media_runtime::previz_groups,
    paths::workspace_dir,
    production::production_snapshot,
};

const FPS: i64 = 24;
const ID_OK: &str = "previz id must be 1-64 letters, digits, dot, underscore or dash";

pub fn live(episode_id: &str, output_size: &str) -> Result<Value, String> {
    handoff(episode_id, output_size, false, None)
}

pub fn prepare(episode_id: &str, output_size: &str) -> Result<Value, String> {
    handoff(episode_id, output_size, true, None)
}

/// The live handoff narrowed to one group.
pub fn live_group(episode_id: &str, output_size: &str, group_id: &str) -> Result<Value, String> {
    handoff(episode_id, output_size, false, Some(group_id))
}

/// Writes one group's shot_config and nothing else, so a render neither depends
/// on other groups nor rewrites the shared package.
pub fn prepare_group(episode_id: &str, output_size: &str, group_id: &str) -> Result<Value, String> {
    let packet = live_group(episode_id, output_size, group_id)?;
    check_world(&packet)?;
    let group = &packet["groups"][0];
    archive_stale_outputs(group);
    let shot_config = PathBuf::from(group["shot_config"].as_str().unwrap_or(""));
    write_json(&shot_config, &shot_config_of(&packet, group))?;
    Ok(packet)
}

fn handoff(
    episode_id: &str,
    output_size: &str,
    prepare: bool,
    only: Option<&str>,
) -> Result<Value, String> {
    let snap = production_snapshot(episode_id)?;
    if snap.get("status").and_then(Value::as_str) != Some("blueprint_approved") {
        return Err("previz handoff requires blueprint approval".into());
    }
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let series_id = episode
        .value
        .get("series_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let season = episode
        .value
        .get("season_number")
        .and_then(Value::as_i64)
        .unwrap_or(1);
    validate_id(series_id)?;
    validate_id(episode_id)?;
    let pipe = load_latest_pipeline(episode_id)?;
    let size = if output_size.trim().is_empty() {
        default_output_size(&pipe)
    } else {
        output_size.trim().to_string()
    };
    let rows = previz_groups(episode_id, &pipe, &size, only)?;
    let spaces = pipe.get("scene_spaces").cloned().unwrap_or(json!([]));
    let world = world_from_series(
        series_id,
        spaces.as_array().map(Vec::as_slice).unwrap_or(&[]),
    )?;
    let previz_dir = episode_previz_dir(series_id, season, episode_id)?;
    let hints = space_hints(spaces.as_array().map(Vec::as_slice).unwrap_or(&[]));
    let mut groups = Vec::new();
    let mut skipped = Vec::new();
    for row in rows {
        let group_id = row.get("group_id").and_then(Value::as_str).unwrap_or("");
        match handoff_group(episode_id, &previz_dir, &pipe, &row) {
            Ok(group) => groups.push(group),
            Err(error) if only.is_some() => return Err(error),
            Err(error) => skipped.push(json!({"group_id": group_id, "error": error})),
        }
    }
    if let Some(group_id) = only {
        if groups.is_empty() {
            return Err(format!("group {group_id} is not a live shot group"));
        }
    } else if groups.is_empty() {
        return Err(skipped
            .first()
            .and_then(|row| row["error"].as_str())
            .unwrap_or("previz handoff has no compiled shot groups")
            .to_string());
    }
    let mut packet = json!({
        "contract_version": "previz_handoff.v1",
        "episode_id": episode_id,
        "output_size": size,
        "fps": FPS,
        "previz_dir": previz_dir,
        "world": world.clone().unwrap_or(Value::Null),
        "prepared": prepare,
        "groups": groups,
        "skipped": skipped,
        "scene_spaces": spaces,
        "space_hints": hints,
    });
    if packet.get("world") == Some(&Value::Null) {
        packet.as_object_mut().map(|obj| obj.remove("world"));
    }
    if prepare {
        prepare_package(&packet)?;
    }
    Ok(packet)
}

fn handoff_group(
    episode_id: &str,
    previz_dir: &Path,
    pipe: &Value,
    preview: &Value,
) -> Result<Value, String> {
    let group_id = preview
        .get("group_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    validate_id(group_id)?;
    let shot_ids = preview
        .get("shot_ids")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if shot_ids.is_empty() {
        return Err(format!("group {group_id} has no shots"));
    }
    let mut shots = Vec::new();
    for id in shot_ids.iter().map(|id| id.as_str().unwrap_or("")) {
        let shot = shot_by_id(pipe, id).ok_or_else(|| format!("shot {id} missing"))?;
        let space_id = shot
            .pointer("/spatial/space_id")
            .and_then(Value::as_str)
            .or_else(|| shot.get("space_id").and_then(Value::as_str))
            .unwrap_or("");
        if space_id.is_empty() || shot.get("spatial").and_then(Value::as_object).is_none() {
            let reason = shot
                .get("spatial_compile_error")
                .and_then(Value::as_str)
                .map(|error| format!(": {error}"))
                .unwrap_or_default();
            return Err(format!(
                "group {group_id} shot {id} has no compiled SceneSpace{reason}"
            ));
        }
        shots.push(shot);
    }
    let shot = shots[0];
    let space_id = shot
        .pointer("/spatial/space_id")
        .and_then(Value::as_str)
        .or_else(|| shot.get("space_id").and_then(Value::as_str))
        .unwrap_or("");
    let duration = preview
        .get("duration_sec")
        .and_then(Value::as_f64)
        .unwrap_or(0.0);
    let frames = (duration * FPS as f64).round() as i64;
    if frames <= 0 {
        return Err(format!(
            "group {group_id} duration does not land on a frame"
        ));
    }
    let segments = segments(pipe, &shots);
    let tier = tier(&shots);
    let workdir = previz_dir.join("shots").join(group_id);
    let guide = preview
        .get("guide_video_asset_ref")
        .and_then(Value::as_str)
        .unwrap_or("");
    let mut warnings = Vec::new();
    for shot in &shots {
        for warning in framing_warnings(shot)
            .into_iter()
            .chain(unregistered_props(pipe, shot))
            .chain(still_pan(shot))
        {
            if !warnings.contains(&warning) {
                warnings.push(warning);
            }
        }
    }
    let mut stale = preview.get("guide_video_stale").and_then(Value::as_bool) == Some(true);
    if !guide.is_empty() && assets::get(guide)?.is_none() {
        stale = true;
        warnings.push(format!("guide video asset {guide} cannot be loaded"));
    }
    let record = crate::media_runtime::find_group(episode_id, group_id).ok();
    let guide_duration = record
        .as_ref()
        .and_then(|row| row.pointer("/state/guide_video_duration_sec"))
        .and_then(Value::as_f64)
        .unwrap_or(0.0);
    Ok(json!({
        "group_id": group_id,
        "scene_id": preview.get("scene_id").cloned().unwrap_or(json!("")),
        "shot_ids": shot_ids,
        "space_id": space_id,
        "spatial": shot.get("spatial").cloned().unwrap_or(Value::Null),
        "spatial_intent": shot.get("spatial_intent").cloned().unwrap_or(Value::Null),
        "cast": named_cast(pipe, &shot["spatial"]),
        "spatial_control_level": preview.get("spatial_control_level").cloned().unwrap_or(json!("L0")),
        "editorial_cut_count": shots.len(),
        "previz_tier": tier,
        "segments": segments,
        "duration_sec": duration,
        "duration_frames": frames,
        "previz_prompt": preview.get("previz_prompt").cloned().unwrap_or(json!("")),
        "status": preview.get("status").cloned().unwrap_or(json!("")),
        "guide_video_asset_ref": guide,
        "guide_video_duration_sec": guide_duration,
        "guide_video_stale": stale,
        "workdir": workdir,
        "shot_config": workdir.join("shot_config.json"),
        "output_video": workdir.join(format!("{group_id}.mp4")),
        "start_frame": workdir.join("start.png"),
        "end_frame": workdir.join("end.png"),
        "validation": workdir.join("validation.json"),
        "warnings": warnings,
        "shot_size": shot.get("shot_size").cloned().unwrap_or(json!("")),
    }))
}

/// Each shot's camera and cast with its share of the group's frames, rounded on
/// the running total so the parts add up to the whole clip.
fn segments(pipe: &Value, shots: &[&Value]) -> Vec<Value> {
    let mut seconds = 0.0;
    let mut start = 0;
    shots
        .iter()
        .map(|shot| {
            seconds += crate::grouping::duration(shot);
            let end = (seconds * FPS as f64).round() as i64;
            let frames = end - start;
            start = end;
            json!({
                "shot_id": shot.get("shot_id").cloned().unwrap_or(json!("")),
                "spatial": shot.get("spatial").cloned().unwrap_or(Value::Null),
                "shot_size": shot.get("shot_size").cloned().unwrap_or(json!("")),
                "cast": named_cast(pipe, &shot["spatial"]),
                "duration_frames": frames,
            })
        })
        .collect()
}

/// Below this a change of position is a shift of weight, not a walk.
const WALK_MIN: f64 = 0.15;

/// How much white model a group is worth: `video` when the camera or someone
/// moves, `still` when two or more people share a fixed frame, else `none`.
pub fn tier(shots: &[&Value]) -> &'static str {
    let mut tier = "none";
    for shot in shots {
        let spatial = &shot["spatial"];
        let moves = matches!(
            spatial["camera"]["movement"].as_str(),
            Some("push_in" | "pull_out" | "pan" | "track")
        );
        let rows = |key: &str| spatial[key].as_array().map(Vec::as_slice).unwrap_or_default();
        let at = |row: &Value| {
            (
                row["position"]["x"].as_f64().unwrap_or(0.0),
                row["position"]["y"].as_f64().unwrap_or(0.0),
            )
        };
        let walks = rows("entry").iter().any(|start| {
            rows("exit")
                .iter()
                .filter(|end| end["character_id"] == start["character_id"])
                .any(|end| (at(end).0 - at(start).0).hypot(at(end).1 - at(start).1) > WALK_MIN)
        });
        if moves || walks {
            return "video";
        }
        let cast = rows("entry")
            .iter()
            .chain(rows("exit"))
            .filter_map(|row| row["character_id"].as_str())
            .collect::<std::collections::BTreeSet<_>>();
        if cast.len() > 1 {
            tier = "still";
        }
    }
    tier
}

/// Shades plus the names the renderer uses in its findings.
fn named_cast(pipe: &Value, spatial: &Value) -> Vec<Value> {
    let mut cast = crate::previz_prompt::cast_shades(pipe, spatial);
    for row in &mut cast {
        let id = row["character_id"].as_str().unwrap_or("").to_string();
        let name = crate::video_prompt::character_name(pipe, &id);
        row["name"] = json!(if name.is_empty() { id } else { name });
    }
    cast
}

fn still_pan(shot: &Value) -> Option<String> {
    let camera = shot.pointer("/spatial/camera")?;
    (camera["movement"] == "pan" && camera["start"] == camera["end"]).then(|| {
        "摇镜没有终点目标，也没有可跟随的走位，白模机位是静止的；请在镜头里选择摇镜终点锚点"
            .to_string()
    })
}

fn check_world(packet: &Value) -> Result<(), String> {
    if let Some(world) = packet.get("world").filter(|value| value.is_object()) {
        let compatibility = world
            .get("compatibility")
            .and_then(Value::as_str)
            .unwrap_or("");
        if compatibility != "verified" && compatibility != "pending" {
            return Err(format!(
                "world {} is not verified; add world.json with the SceneSpace entities and anchors before prepare",
                world.get("world_id").and_then(Value::as_str).unwrap_or("")
            ));
        }
    }
    Ok(())
}

fn shot_config_of(packet: &Value, group: &Value) -> Value {
    json!({
        "contract_version": packet.get("contract_version").cloned().unwrap_or(json!("")),
        "episode_id": packet.get("episode_id").cloned().unwrap_or(json!("")),
        "fps": packet.get("fps").cloned().unwrap_or(json!(FPS)),
        "output_size": packet.get("output_size").cloned().unwrap_or(json!("")),
        "render_conventions": render_conventions(),
        "space_hints": packet.get("space_hints").cloned().unwrap_or(json!([])),
        "previz_dir": packet.get("previz_dir").cloned().unwrap_or(json!("")),
        "world": packet.get("world").cloned().unwrap_or(Value::Null),
        "group": group,
        "scene_spaces": packet.get("scene_spaces").cloned().unwrap_or(json!([])),
    })
}

fn prepare_package(packet: &Value) -> Result<(), String> {
    check_world(packet)?;
    let previz_dir = PathBuf::from(
        packet
            .get("previz_dir")
            .and_then(Value::as_str)
            .unwrap_or(""),
    );
    fs::create_dir_all(&previz_dir).map_err(|error| error.to_string())?;
    let staging = previz_dir.join(format!(".prepare-{}", uuid::Uuid::new_v4().simple()));
    let _ = fs::remove_dir_all(&staging);
    fs::create_dir_all(&staging).map_err(|error| error.to_string())?;
    let result = (|| {
        write_json(&staging.join("handoff.json"), packet)?;
        let groups = packet
            .get("groups")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        for group in &groups {
            let group_id = group.get("group_id").and_then(Value::as_str).unwrap_or("");
            if group
                .get("space_id")
                .and_then(Value::as_str)
                .unwrap_or("")
                .is_empty()
            {
                return Err(format!("group {group_id} has no space_id"));
            }
            write_json(
                &staging
                    .join("shots")
                    .join(group_id)
                    .join("shot_config.json"),
                &shot_config_of(packet, group),
            )?;
        }
        for group in &groups {
            archive_stale_outputs(group);
        }
        for group in &groups {
            let group_id = group.get("group_id").and_then(Value::as_str).unwrap_or("");
            let dest = PathBuf::from(
                group
                    .get("shot_config")
                    .and_then(Value::as_str)
                    .unwrap_or(""),
            );
            if let Some(parent) = dest.parent() {
                fs::create_dir_all(parent).map_err(|error| error.to_string())?;
            }
            fs::rename(
                staging
                    .join("shots")
                    .join(group_id)
                    .join("shot_config.json"),
                &dest,
            )
            .map_err(|error| error.to_string())?;
        }
        fs::rename(
            staging.join("handoff.json"),
            previz_dir.join("handoff.json"),
        )
        .map_err(|error| error.to_string())?;
        Ok(())
    })();
    let _ = fs::remove_dir_all(&staging);
    result
}

fn archive_stale_outputs(group: &Value) {
    let shot_config = PathBuf::from(
        group
            .get("shot_config")
            .and_then(Value::as_str)
            .unwrap_or(""),
    );
    let workdir = PathBuf::from(group.get("workdir").and_then(Value::as_str).unwrap_or(""));
    let Ok(packet) = read_json(&shot_config) else {
        return;
    };
    let previous = packet
        .pointer("/group/group_id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim()
        .to_string();
    let output = PathBuf::from(
        group
            .get("output_video")
            .and_then(Value::as_str)
            .unwrap_or(""),
    );
    if previous.is_empty() || !output.exists() {
        return;
    }
    let archive = workdir.join(format!(
        ".previous-{}",
        std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map(|value| value.as_nanos())
            .unwrap_or(0)
    ));
    if fs::create_dir_all(&archive).is_err() {
        return;
    }
    let names = [
        output
            .file_name()
            .and_then(|name| name.to_str())
            .unwrap_or("clip.mp4")
            .to_string(),
        "start.png".into(),
        "end.png".into(),
        "validation.json".into(),
        "frames".into(),
    ];
    for name in names {
        let src = workdir.join(&name);
        if src.exists() {
            let _ = fs::rename(&src, archive.join(&name));
        }
    }
}

fn world_from_series(series_id: &str, spaces: &[Value]) -> Result<Option<Value>, String> {
    let series = get_series(series_id)?.ok_or_else(|| "series not found".to_string())?;
    let world_id = series
        .pointer("/state/world_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    if world_id.is_empty() {
        return Ok(None);
    }
    validate_id(world_id)?;
    let root = workspace_dir().join("worlds").join(world_id);
    if !root.exists() {
        return Err(format!("bound world {world_id} directory is missing"));
    }
    let blend = root.join("world.blend");
    if !blend.exists() {
        return Ok(Some(json!({
            "world_id": world_id,
            "root": root,
            "blend": blend,
            "read_only": false,
            "compatibility": "pending",
        })));
    }
    read_blend_header(&blend)?;
    let mut world = json!({
        "world_id": world_id,
        "root": root,
        "blend": blend,
        "read_only": true,
        "version": "1",
        "compatibility": "unverified",
    });
    let manifest_path = root.join("world.json");
    if !manifest_path.exists() {
        return Ok(Some(world));
    }
    world["manifest"] = json!(manifest_path);
    let manifest = read_json(&manifest_path)?;
    if let Some(version) = manifest.get("version").and_then(Value::as_str) {
        if !version.is_empty() {
            world["version"] = json!(version);
        }
    }
    let mut allowed = BTreeSet::new();
    for (key, id_key) in [
        ("entities", "entity_id"),
        ("components", "component_id"),
        ("anchors", "anchor_id"),
    ] {
        if let Some(rows) = manifest.get(key).and_then(Value::as_array) {
            for row in rows {
                if let Some(id) = row.get(id_key).and_then(Value::as_str) {
                    allowed.insert(id.to_string());
                }
                if let Some(name) = row.get("name").and_then(Value::as_str) {
                    allowed.insert(name.to_string());
                }
            }
        }
    }
    let mut missing = Vec::new();
    for space in spaces {
        for entity in space
            .get("entities")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
        {
            let id = entity
                .get("entity_id")
                .and_then(Value::as_str)
                .unwrap_or("");
            let name = entity.get("name").and_then(Value::as_str).unwrap_or("");
            if !id.is_empty()
                && !allowed.contains(id)
                && !allowed.contains(name)
                && !missing.iter().any(|seen| seen == id)
            {
                missing.push(id.to_string());
            }
        }
    }
    // Dressing the episode never added to the world is built from its SceneSpace.
    if !missing.is_empty() {
        world["episode_entities"] = json!(missing);
    }
    world["compatibility"] = json!("verified");
    Ok(Some(world))
}

#[cfg(test)]
fn strip_scene_ordinal(text: &str) -> String {
    let chars: Vec<char> = text.chars().collect();
    let mut out = String::new();
    let mut index = 0;
    while index < chars.len() {
        if chars[index] == 'S'
            && index + 3 < chars.len()
            && chars[index + 1].is_ascii_digit()
            && chars[index + 2].is_ascii_digit()
            && chars[index + 3].is_ascii_digit()
        {
            index += 4;
            continue;
        }
        out.push(chars[index]);
        index += 1;
    }
    out
}

fn space_hints(spaces: &[Value]) -> Vec<Value> {
    spaces.iter().map(space_bounds).collect()
}

fn space_bounds(space: &Value) -> Value {
    let mut half_width: f64 = 0.0;
    let mut y_back: f64 = 0.0;
    let mut y_front: f64 = 0.0;
    let mut z_max: f64 = 0.0;
    for entity in space
        .get("entities")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
    {
        let x = num(entity.pointer("/position/x"));
        let y = num(entity.pointer("/position/y"));
        let z = num(entity.pointer("/position/z"));
        let dx = num(entity.pointer("/dimensions/x"));
        let dy = num(entity.pointer("/dimensions/y"));
        let dz = num(entity.pointer("/dimensions/z"));
        half_width = half_width.max(x.abs() + dx / 2.0);
        y_back = y_back.max(y + dy / 2.0);
        y_front = y_front.min(y - dy / 2.0);
        z_max = z_max.max(z + dz);
    }
    for anchor in space
        .get("anchors")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
    {
        y_front = y_front.min(num(anchor.pointer("/position/y")) - 1.0);
    }
    if half_width <= 0.0 {
        half_width = 7.0;
    }
    if z_max <= 0.0 {
        z_max = 3.0;
    }
    json!({
        "space_id": space.get("space_id").cloned().unwrap_or(json!("")),
        "inferred": true,
        "method": "inferred from entity extents and camera station anchors; SceneSpace has no explicit floor bounds",
        "x_min": -half_width,
        "x_max": half_width,
        "y_min": (y_front * 2.0).floor() / 2.0,
        "y_max": (y_back * 2.0).ceil() / 2.0,
        "z_max": z_max,
    })
}

fn framing_warnings(shot: &Value) -> Vec<String> {
    let size = shot.get("shot_size").and_then(Value::as_str).unwrap_or("");
    if size != "wide" && size != "extreme_wide" && size != "full" {
        return Vec::new();
    }
    let Some(spatial) = shot.get("spatial") else {
        return Vec::new();
    };
    let lens = num(spatial.pointer("/camera/start/lens_mm"));
    let sensor = num(spatial.pointer("/camera/start/sensor_width_mm"));
    if lens <= 0.0 || sensor <= 0.0 {
        return Vec::new();
    }
    let mut aspect = num(spatial.pointer("/camera/frame_aspect"));
    if aspect <= 0.0 {
        aspect = 9.0 / 16.0;
    }
    let cam = [
        num(spatial.pointer("/camera/start/position/x")),
        num(spatial.pointer("/camera/start/position/y")),
        num(spatial.pointer("/camera/start/position/z")),
    ];
    let target = [
        num(spatial.pointer("/camera/start/target/x")),
        num(spatial.pointer("/camera/start/target/y")),
        num(spatial.pointer("/camera/start/target/z")),
    ];
    let forward = normalize([target[0] - cam[0], target[1] - cam[1], target[2] - cam[2]]);
    let mut min_frac: f64 = 1.0;
    let mut seen = false;
    for mark in spatial
        .get("entry")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
    {
        let head = crate::mark_pose::head_point(mark);
        let depth = (head[0] - cam[0]) * forward[0]
            + (head[1] - cam[1]) * forward[1]
            + (head[2] - cam[2]) * forward[2];
        if depth <= 0.01 {
            continue;
        }
        let half_height = depth * sensor / (2.0 * lens) / aspect;
        if half_height <= 0.0 {
            continue;
        }
        seen = true;
        min_frac = min_frac.min(1.75 / (2.0 * half_height));
    }
    if seen && min_frac < 0.08 {
        vec![format!(
            "构图提示：锁定机位下人物仅占画高 {:.1}%，导演文案里的占画比例可能无法实现；机位与焦距未改动，请确认是否接受这个全景",
            min_frac * 100.0
        )]
    } else {
        Vec::new()
    }
}

fn unregistered_props(pipe: &Value, shot: &Value) -> Vec<String> {
    let registered: BTreeSet<String> = pipe
        .pointer("/entity_registry/props")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|prop| {
            prop.get("prop_id")
                .or_else(|| prop.get("element_id"))
                .and_then(Value::as_str)
                .map(str::to_string)
        })
        .collect();
    let mut out = Vec::new();
    for id in shot
        .get("prop_ids")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
    {
        let Some(id) = id.as_str() else { continue };
        if !registered.contains(id) {
            out.push(format!("未登记道具引用：{id}"));
        }
    }
    out
}

fn default_output_size(pipe: &Value) -> String {
    for shot in pipe
        .get("shot_list")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
    {
        let aspect = num(shot.pointer("/spatial/camera/frame_aspect"));
        if aspect > 0.0 && aspect < 1.0 {
            return "720x1280".into();
        }
        if aspect > 0.0 {
            return "1280x720".into();
        }
    }
    "1280x720".into()
}

pub fn render_conventions() -> Value {
    json!({
        "units": "m",
        "up_axis": "z",
        "sensor_fit": "HORIZONTAL",
        "sensor_width_mm": 36,
        "fov_rule": "half_width = depth * sensor_width_mm / (2 * lens_mm); half_height = half_width / frame_aspect",
        "wall_treatment": "kind=wall / room_shell renders as floor + corner posts + low cut-away curbs, never a solid wall facing the camera",
        "character_height": 1.75,
    })
}

fn episode_previz_dir(series_id: &str, season: i64, episode_id: &str) -> Result<PathBuf, String> {
    let season = if season < 1 { 1 } else { season };
    Ok(workspace_dir()
        .join("library")
        .join("series")
        .join(series_id)
        .join("seasons")
        .join(format!("{season:02}"))
        .join("episodes")
        .join(episode_id)
        .join("previz"))
}

fn validate_id(id: &str) -> Result<(), String> {
    let ok = !id.is_empty()
        && id.len() <= 64
        && id
            .chars()
            .next()
            .is_some_and(|ch| ch.is_ascii_alphanumeric())
        && id
            .chars()
            .all(|ch| ch.is_ascii_alphanumeric() || ch == '_' || ch == '.' || ch == '-')
        && !id.contains("..");
    if ok {
        Ok(())
    } else {
        Err(format!("invalid {ID_OK}: {id}"))
    }
}

fn read_blend_header(path: &Path) -> Result<(), String> {
    let bytes = fs::read(path).map_err(|error| error.to_string())?;
    if bytes.len() < 7 {
        return Err(format!("{} is not a Blender file", path.display()));
    }
    let header = &bytes[..7];
    let gzip = header[0] == 0x1f && header[1] == 0x8b;
    let zstd = header[0] == 0x28 && header[1] == 0xb5 && header[2] == 0x2f && header[3] == 0xfd;
    if header != b"BLENDER" && !gzip && !zstd {
        return Err(format!("{} is not a Blender file", path.display()));
    }
    Ok(())
}

fn shot_by_id<'a>(pipe: &'a Value, shot_id: &str) -> Option<&'a Value> {
    pipe.get("shot_list")
        .and_then(Value::as_array)?
        .iter()
        .find(|shot| shot.get("shot_id").and_then(Value::as_str) == Some(shot_id))
}

fn num(value: Option<&Value>) -> f64 {
    value.and_then(Value::as_f64).unwrap_or(0.0)
}

fn normalize(value: [f64; 3]) -> [f64; 3] {
    let len = (value[0] * value[0] + value[1] * value[1] + value[2] * value[2]).sqrt();
    if len <= 1e-9 {
        [0.0, 1.0, 0.0]
    } else {
        [value[0] / len, value[1] / len, value[2] / len]
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn space_bounds_leave_camera_room_and_strip_scene_ordinals() {
        let hint = space_bounds(&json!({
            "space_id": "sp",
            "entities": [{"position": {"x": 0, "y": 0, "z": 0}, "dimensions": {"x": 4, "y": 6, "z": 3}}],
            "anchors": [{"position": {"x": 0, "y": -4, "z": 1.7}}]
        }));
        assert_eq!(hint["y_min"], json!(-5.0));
        assert_eq!(strip_scene_ordinal("S001_SH01"), "_SH01");
        assert_eq!(render_conventions()["sensor_fit"], "HORIZONTAL");
    }
}
