use serde_json::{json, Value};

use crate::{
    assets,
    gate::{run_story_gate, StoryGateRequest},
    gate_stages::{compile_spatial, run_direction_gate, run_media_gate},
    library::{
        find_episode, find_record, list_episode_records, load_latest_pipeline, write_record,
    },
    story_context,
};

pub fn production_snapshot(episode_id: &str) -> Result<Value, String> {
    let agg = find_record("production_pipeline", &format!("prod_{episode_id}"))?
        .ok_or_else(|| format!("episode {episode_id} has no production"))?;
    let mut state = agg.get("state").cloned().unwrap_or(json!({}));
    let workflow = state.get("workflow").cloned().unwrap_or(json!({}));
    if let Some(obj) = state.as_object_mut() {
        obj.remove("workflow");
    }
    let mut status = agg
        .get("status")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    if status == "awaiting_blueprint"
        && workflow.get("shots_approved").and_then(Value::as_bool) == Some(true)
    {
        status = "blueprint_approved".into();
    }
    // Earlier builds overwrote the production status on final review, which
    // locked the episode out of every later edit.
    if status == "final_approved" {
        status = "blueprint_approved".into();
    }
    Ok(json!({
        "production_id": agg.get("id").cloned().unwrap_or(json!("")),
        "episode_id": agg.get("episode_id").cloned().unwrap_or(json!(episode_id)),
        "series_id": agg.get("series_id").cloned().unwrap_or(json!("")),
        "status": status,
        "locked_script_ref": state.get("locked_script_ref").cloned().unwrap_or(json!({})),
        "story_lock_ref": state.get("story_lock_ref").cloned().unwrap_or(json!({})),
        "direction_lock_ref": state.get("direction_lock_ref").cloned().unwrap_or(json!({})),
        "workflow": workflow,
        "state": state,
        "llm_calls": state_i64(agg.get("state").unwrap_or(&json!({})), "llm_calls"),
    }))
}

pub fn pipeline_response(episode_id: &str) -> Result<Value, String> {
    let episode =
        find_episode(episode_id)?.ok_or_else(|| "long video episode not found".to_string())?;
    let pipe = load_latest_pipeline(episode_id)?;
    let story = pipe.get("story_map").cloned().unwrap_or(json!({}));
    let scene_beats = pipe
        .get("scene_artifacts")
        .and_then(Value::as_object)
        .map(|scenes| {
            scenes
                .values()
                .flat_map(|scene| {
                    scene
                        .pointer("/analysis/beats")
                        .and_then(Value::as_array)
                        .cloned()
                        .unwrap_or_default()
                })
                .collect::<Vec<_>>()
        })
        .unwrap_or_default();
    let (roster_characters, roster_scenes) = crate::library::roster_from_pipeline(&pipe);
    let mut response = json!({
        "script_pipeline": crate::library::pipeline_for_client(pipe.clone()),
        "characters": roster_characters,
        "scenes": roster_scenes,
        "scene_beats": scene_beats,
        "llm_calls": pipe.get("llm_calls").cloned().unwrap_or(json!(0)),
        "parse_run_id": pipe.get("parse_run_id").cloned().unwrap_or(json!("")),
        "episode_id": episode_id,
        "synopsis": story.get("logline").cloned().unwrap_or(json!("")),
        "mood": story.get("mood").cloned().unwrap_or(json!("")),
        "style_anchor": story.get("style_anchor").cloned().unwrap_or(json!("")),
        "episode_state": crate::library::episode_detail(&episode)
            .get("state")
            .cloned()
            .unwrap_or(json!({})),
    });
    if pipe
        .get("shot_list")
        .and_then(Value::as_array)
        .map(|rows| !rows.is_empty())
        .unwrap_or(false)
    {
        response["shots"] = pipe.get("shot_list").cloned().unwrap_or(json!([]));
    }
    Ok(response)
}

pub fn artifact_inventory(episode_id: &str) -> Result<Value, String> {
    let snap = production_snapshot(episode_id)?;
    let mut groups = Vec::new();
    for kind in [
        "story_artifact",
        "scene_artifact",
        "shot_artifact",
        "shot_group",
        "media_take",
    ] {
        let rows = list_episode_records(episode_id, kind)?;
        groups.push(json!({
            "id": kind,
            "items": rows.iter().map(|row| json!({
                "aggregate_kind": row.get("kind").cloned().unwrap_or(json!("")),
                "id": row.get("id").cloned().unwrap_or(json!("")),
                "status": row.get("status").cloned().unwrap_or(json!("")),
                "updated_at": row.get("updated_at").cloned().unwrap_or(json!("")),
            })).collect::<Vec<_>>(),
        }));
    }
    Ok(json!({
        "production_id": snap.get("production_id").cloned().unwrap_or(json!("")),
        "episode_id": episode_id,
        "series_id": snap.get("series_id").cloned().unwrap_or(json!("")),
        "status": snap.get("status").cloned().unwrap_or(json!("")),
        "locked_script_ref": snap.get("locked_script_ref").cloned().unwrap_or(json!({})),
        "story_lock_ref": snap.get("story_lock_ref").cloned().unwrap_or(json!({})),
        "direction_lock_ref": snap.get("direction_lock_ref").cloned().unwrap_or(json!({})),
        "group_refs": snap.pointer("/state/group_refs").cloned().unwrap_or(json!([])),
        "shot_refs": snap.pointer("/state/shot_refs").cloned().unwrap_or(json!([])),
        "registry_ref": snap.pointer("/state/registry_ref").cloned().unwrap_or(json!({})),
        "groups": groups,
    }))
}

pub fn media_candidates(episode_id: &str) -> Result<Value, String> {
    let snap = production_snapshot(episode_id)?;
    let production_id = snap
        .get("production_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let groups = list_episode_records(episode_id, "shot_group")?;
    let mut boards = Vec::new();
    for group in groups {
        if group.get("status").and_then(Value::as_str) == Some("superseded")
            || !group
                .pointer("/state/superseded_reason")
                .and_then(Value::as_str)
                .unwrap_or("")
                .is_empty()
        {
            continue;
        }
        if group
            .pointer("/state/production_id")
            .and_then(Value::as_str)
            .unwrap_or(production_id)
            != production_id
            && !production_id.is_empty()
            && group.pointer("/state/production_id").is_some()
        {
            continue;
        }
        let group_id = group
            .get("id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .trim_start_matches(&format!("{production_id}_group_"))
            .to_string();
        let mut takes = Vec::new();
        let mut accepted = String::new();
        if let Some(refs) = group.pointer("/state/take_refs").and_then(Value::as_array) {
            for raw in refs {
                let take_id = raw.get("artifact_id").and_then(Value::as_str).unwrap_or("");
                let Some(take) = find_record("media_take", take_id)? else {
                    continue;
                };
                let asset_id = take
                    .pointer("/state/asset_id")
                    .and_then(Value::as_str)
                    .unwrap_or("");
                let selected = take.get("status").and_then(Value::as_str) == Some("accepted");
                if selected {
                    accepted = take_id.to_string();
                }
                let duration = take
                    .pointer("/state/duration_sec")
                    .and_then(Value::as_f64)
                    .filter(|seconds| *seconds > 0.0)
                    .or_else(|| {
                        assets::get(asset_id).ok().flatten().and_then(|asset| {
                            asset.metadata.get("duration_sec").and_then(Value::as_f64)
                        })
                    })
                    .unwrap_or_else(|| {
                        group
                            .pointer("/state/duration_sec")
                            .and_then(Value::as_f64)
                            .unwrap_or(0.0)
                    });
                takes.push(json!({
                    "checks": take.pointer("/state/checks").cloned().unwrap_or(json!([])),
                    "take_id": take_id,
                    "asset_id": asset_id,
                    "asset_ref": asset_id,
                    "url": format!("/api/assets/{asset_id}/file"),
                    "file_url": format!("/api/assets/{asset_id}/file"),
                    "duration_sec": duration,
                    "status": take.get("status").cloned().unwrap_or(json!("")),
                    "selected": selected,
                    "accepted": selected,
                    "take_ref": raw,
                }));
            }
        }
        boards.push(json!({
            "group_id": group_id,
            "shot_ids": group.pointer("/state/shot_ids").cloned().unwrap_or(json!([])),
            "status": group.get("status").cloned().unwrap_or(json!("")),
            "current_input_hash": group.pointer("/state/input_manifest_hash").cloned().unwrap_or(json!("")),
            "duration_sec": group.pointer("/state/duration_sec").cloned().unwrap_or(json!(0)),
            "approved": group.get("status").and_then(Value::as_str) == Some("accepted"),
            "accepted_take_id": accepted,
            "takes": takes,
        }));
    }
    Ok(json!({"groups": boards, "candidates": boards}))
}

pub fn scene_spaces(episode_id: &str) -> Result<Value, String> {
    let pipe = load_latest_pipeline(episode_id).unwrap_or(json!({}));
    Ok(json!({
        "schema_version": pipe.get("spatial_schema_version").cloned().unwrap_or(json!("1.0")),
        "spaces": pipe.get("scene_spaces").cloned().unwrap_or(json!([])),
    }))
}

pub fn blueprint_review(episode_id: &str) -> Result<Value, String> {
    let pipe = load_latest_pipeline(episode_id)?;
    let source = episode_script(episode_id);
    let story = run_story_gate(&StoryGateRequest {
        pipeline: pipe.clone(),
        source_text: source.clone(),
        catalog: story_context::saved_gate_catalog(episode_id)?,
        episode_id: episode_id.into(),
    });
    let mut compiled = pipe.clone();
    let _ = compile_spatial(&mut compiled);
    let direction = run_direction_gate(&compiled, &source);
    let blocking = story.blocking || direction.blocking;
    let mut findings = Vec::new();
    for finding in &story.findings {
        findings.push(review_finding("story", finding));
    }
    for finding in &direction.findings {
        findings.push(review_finding("direction", finding));
    }
    let approved = find_record("production_pipeline", &format!("prod_{episode_id}"))?
        .and_then(|record| {
            record
                .get("status")
                .and_then(Value::as_str)
                .map(|status| status == "blueprint_approved")
        })
        .unwrap_or(false);
    let kind = if pipe
        .get("shot_list")
        .and_then(Value::as_array)
        .map(|rows| !rows.is_empty())
        .unwrap_or(false)
    {
        "production_blueprint"
    } else {
        "episode_story"
    };
    Ok(json!({
        "packet_id": format!("prod_{episode_id}_{kind}"),
        "artifact_kind": kind,
        "artifact_id": format!("prod_{episode_id}"),
        "reviewed": approved,
        "status": if blocking { "needs_human" } else { "ready_for_review" },
        "repair_round": 0,
        "findings": findings,
        "allowed_actions": if blocking { json!([]) } else { json!(["approve"]) },
        "turns": ["story", "story_review", "direction_intent", "direction_intent_review", "direction_execution", "direction_review"],
        "story": {
            "blocking": story.blocking,
            "findings": story.findings.len(),
        },
        "direction": {
            "blocking": direction.blocking,
            "findings": direction.findings.len(),
        },
        "artifacts": {
            "characters": registry_len(&pipe, "characters"),
            "locations": registry_len(&pipe, "locations"),
            "props": registry_len(&pipe, "props"),
            "scenes": pipe.get("scene_index").and_then(Value::as_array).map(|rows| rows.len()).unwrap_or(0),
            "scene_spaces": pipe.get("scene_spaces").and_then(Value::as_array).map(|rows| rows.len()).unwrap_or(0),
            "beats": pipe.get("scene_artifacts").and_then(Value::as_object).map(|scenes| scenes.values().filter_map(|scene| scene.pointer("/analysis/beats").and_then(Value::as_array)).map(|rows| rows.len()).sum::<usize>()).unwrap_or(0),
            "shots": pipe.get("shot_list").and_then(Value::as_array).map(|rows| rows.len()).unwrap_or(0),
        },
    }))
}

fn review_finding(stage: &str, finding: &crate::gate::GateFinding) -> Value {
    json!({
        "finding_id": finding.finding_id,
        "stage": stage,
        "source": "rule",
        "severity": finding.severity,
        "field_path": finding.field_path,
        "problem": finding.problem,
        "repair_instruction": finding.repair.action,
        "needs_llm": finding.repair.owner != "server",
    })
}

fn registry_len(pipe: &Value, key: &str) -> usize {
    pipe.pointer(&format!("/entity_registry/{key}"))
        .and_then(Value::as_array)
        .map(|rows| rows.len())
        .unwrap_or(0)
}

fn episode_script(episode_id: &str) -> String {
    find_episode(episode_id)
        .ok()
        .flatten()
        .and_then(|episode| {
            episode
                .value
                .pointer("/state/script_text")
                .and_then(Value::as_str)
                .map(str::to_string)
        })
        .unwrap_or_default()
}

pub fn approve_blueprint(episode_id: &str) -> Result<Value, String> {
    let pipe = load_latest_pipeline(episode_id)?;
    let source = episode_script(episode_id);
    let story = run_story_gate(&StoryGateRequest {
        pipeline: pipe.clone(),
        source_text: source.clone(),
        catalog: story_context::saved_gate_catalog(episode_id)?,
        episode_id: episode_id.into(),
    });
    let mut compiled = pipe.clone();
    let _ = compile_spatial(&mut compiled);
    let direction = run_direction_gate(&compiled, &source);
    if story.blocking || direction.blocking {
        return Err(format!(
            "blueprint approval blocked: {} story findings, {} direction findings",
            story.findings.len(),
            direction.findings.len()
        ));
    }
    let mut record = find_record("production_pipeline", &format!("prod_{episode_id}"))?
        .ok_or_else(|| format!("episode {episode_id} has no production"))?;
    record["status"] = json!("blueprint_approved");
    record["state"]["workflow"] = json!({
        "facts_approved": true,
        "shots_approved": true,
        "stage": "completed",
        "status": "completed",
    });
    write_record(episode_id, &record)?;
    crate::library::stamp_pipeline_confirmation(episode_id, true)?;
    production_snapshot(episode_id)
}

pub fn accept_take(episode_id: &str, group_id: &str, take_id: &str) -> Result<Value, String> {
    crate::media_runtime::require_blueprint_approved(episode_id)?;
    let mut group = crate::media_runtime::require_live_group(episode_id, group_id)?;
    let mut take =
        find_record("media_take", take_id)?.ok_or_else(|| format!("take {take_id} not found"))?;
    if take.get("status").and_then(Value::as_str) == Some("superseded") {
        return Err(format!("take {take_id} was invalidated"));
    }
    take["status"] = json!("accepted");
    group["status"] = json!("accepted");
    write_record(episode_id, &take)?;
    write_record(episode_id, &group)?;
    crate::takes::relay_tail(episode_id, group_id, take_id)?;
    media_candidates(episode_id)
}

pub fn run_stage_gates(episode_id: &str) -> Result<Value, String> {
    let pipe = load_latest_pipeline(episode_id)?;
    let source = episode_script(episode_id);
    let story = run_story_gate(&StoryGateRequest {
        pipeline: pipe.clone(),
        source_text: source.clone(),
        catalog: story_context::saved_gate_catalog(episode_id)?,
        episode_id: episode_id.into(),
    });
    let mut compiled = pipe.clone();
    let compile = compile_spatial(&mut compiled);
    let direction = run_direction_gate(&compiled, &source);
    let groups = list_episode_records(episode_id, "shot_group").unwrap_or_default();
    let media = run_media_gate(&compiled, &groups);
    Ok(json!({
        "story": story,
        "compile_spatial": compile.as_ref().ok(),
        "compile_error": compile.err(),
        "direction": direction,
        "craft": crate::craft_lint::lint_craft(&compiled, true).to_json(),
        "media": media,
    }))
}

pub fn sync_projection(episode_id: &str) -> Result<Value, String> {
    let _ = pipeline_response(episode_id)?;
    Ok(json!({ "synced": true, "episode_id": episode_id }))
}

pub fn revalidate(episode_id: &str) -> Result<Value, String> {
    let gates = run_stage_gates(episode_id)?;
    let mut snap = production_snapshot(episode_id)?;
    snap["gates"] = gates;
    Ok(snap)
}

pub fn locked_revision(episode_id: &str, body: &Value) -> Result<Value, String> {
    let snap = production_snapshot(episode_id)?;
    let current = snap
        .pointer("/locked_script_ref/artifact_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    let next = body
        .pointer("/lock_ref/artifact_id")
        .and_then(Value::as_str)
        .unwrap_or(current);
    let mut stale = Vec::new();
    if !next.is_empty() && next != current {
        let mut record = find_record("production_pipeline", &format!("prod_{episode_id}"))?
            .ok_or_else(|| format!("episode {episode_id} has no production"))?;
        record["state"]["locked_script_ref"] = body.get("lock_ref").cloned().unwrap_or(json!({}));
        crate::library::write_record(episode_id, &record)?;
        for group in list_episode_records(episode_id, "shot_group")? {
            if group.get("status").and_then(Value::as_str) != Some("superseded") {
                stale.push(crate::media_runtime::group_public_id(&group));
            }
        }
        crate::edits::reopen_blueprint(episode_id)?;
    }
    Ok(json!({
        "episode_id": episode_id,
        "previous_lock": current,
        "lock_ref": body.get("lock_ref").cloned().unwrap_or(json!({})),
        "stale_groups": stale,
        "impact": {
            "rerun_scenes": [],
            "stale_groups": stale,
        }
    }))
}

fn state_i64(state: &Value, key: &str) -> i64 {
    state.get(key).and_then(Value::as_i64).unwrap_or(0)
}
