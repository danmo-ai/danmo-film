use serde_json::{json, Value};

use crate::{
    gate::GateFinding,
    gate_stages::{compile_spatial, run_direction_gate},
    library::{find_episode, load_latest_pipeline, now_stamp, save_pipeline, write_json},
    llm, logs,
    paths::workspace_dir,
    production::{pipeline_response, run_stage_gates},
};

pub fn request_preview(
    episode_id: &str,
    finding_ids: &[String],
    user_note: &str,
) -> Result<Value, String> {
    if finding_ids.is_empty() {
        return Err("finding_ids required".into());
    }
    let pipe = load_latest_pipeline(episode_id)?;
    let findings = selected_findings(episode_id, finding_ids)?;
    let mut calls = Vec::new();
    let mut blocks = Vec::new();
    for finding in &findings {
        let prompt = repair_prompt(&pipe, finding, user_note);
        calls.push(json!({
            "id": format!("repair_{}", finding.finding_id),
            "stage": "direction_repair",
            "label": format!("Field repair / 字段修复 · {}", finding.finding_id),
            "system": "Repair only the listed field. Do not change story canon. Return JSON.",
            "user": prompt,
            "maxCalls": 1,
        }));
        blocks.push(json!({
            "id": format!("repair_target_{}", finding.finding_id),
            "label": format!("Repair context / 修复上下文 · {}", finding.finding_id),
            "source": "repair_targets",
            "content": prompt,
            "bytes": prompt.len(),
        }));
    }
    Ok(json!({
        "contractVersion": "film-run-preview-v2",
        "kind": "direction_repair",
        "sourceHash": pipe.get("source_hash").cloned().unwrap_or(json!("")),
        "blocks": blocks,
        "calls": calls,
        "policy": {
            "minCalls": calls.len(),
            "maxCalls": calls.len(),
            "allowRepair": false,
            "maxRepairs": 0,
            "noAutoCommit": true,
        },
    }))
}

pub async fn preview(
    episode_id: &str,
    finding_ids: &[String],
    user_note: &str,
    model: &str,
) -> Result<Value, String> {
    if finding_ids.is_empty() {
        return Err("finding_ids required".into());
    }
    let mut pipe = load_latest_pipeline(episode_id)?;
    let findings = selected_findings(episode_id, finding_ids)?;
    if findings.is_empty() {
        return Err("no matching findings for finding_ids".into());
    }
    let repair_run_id = format!("repair_{}", now_stamp());
    let mut patches = Vec::new();
    let mut llm_calls = 0;
    for finding in &findings {
        let kind = finding.repair.kind.as_str();
        if kind == "needs_compile" {
            let before = pointer_value(&pipe, &finding.field_path);
            compile_spatial(&mut pipe)?;
            patches.push(json!({
                "finding_id": finding.finding_id,
                "field_path": finding.field_path,
                "action": "compile.spatial",
                "before": before,
                "after": pointer_value(&pipe, &finding.field_path),
                "applied_locally": true,
            }));
            continue;
        }
        if kind == "deterministic_local" {
            let before = pointer_value(&pipe, &finding.field_path);
            let after = deterministic_value(finding, &before);
            set_path(&mut pipe, &finding.field_path, after.clone())?;
            patches.push(json!({
                "finding_id": finding.finding_id,
                "field_path": finding.field_path,
                "action": finding.repair.action,
                "before": before,
                "after": after,
                "applied_locally": true,
            }));
            continue;
        }
        if finding.field_path.trim().is_empty() {
            patches.push(json!({
                "finding_id": finding.finding_id,
                "field_path": finding.field_path,
                "applied_locally": false,
                "note": "missing field_path; not auto-repairable",
            }));
            continue;
        }
        let before = pointer_value(&pipe, &finding.field_path);
        let prompt = repair_prompt(&pipe, finding, user_note);
        let repaired = logs::scoped(
            logs::Scope::operation("repair")
                .episode(episode_id)
                .run(&repair_run_id),
            llm::chat_json(
                "Return JSON {\"after\": <replacement value>} for the requested field only.",
                &prompt,
                model,
            ),
        )
        .await?;
        llm_calls += 1;
        let after = repaired.get("after").cloned().unwrap_or(repaired);
        set_path(&mut pipe, &finding.field_path, after.clone())?;
        patches.push(json!({
            "finding_id": finding.finding_id,
            "field_path": finding.field_path,
            "action": "needs_llm",
            "before": before,
            "after": after,
            "applied_locally": false,
        }));
    }
    pipe["repair_run_id"] = json!(repair_run_id);
    let dir = workspace_dir().join("route-t").join("repairs");
    std::fs::create_dir_all(&dir).map_err(|error| error.to_string())?;
    write_json(
        &dir.join(format!("{repair_run_id}.json")),
        &json!({
            "episode_id": episode_id,
            "repair_run_id": repair_run_id,
            "pipeline": pipe,
            "patches": patches,
        }),
    )?;
    let mut response = pipeline_response(episode_id)?;
    response["script_pipeline"] = crate::library::pipeline_for_client(pipe);
    response["patches"] = json!(patches);
    response["llm_calls"] = json!(llm_calls);
    response["repair_run_id"] = json!(repair_run_id);
    Ok(response)
}

pub fn apply(episode_id: &str, repair_run_id: &str) -> Result<Value, String> {
    if repair_run_id.trim().is_empty() {
        return Err("repair_run_id required".into());
    }
    let path = workspace_dir()
        .join("route-t")
        .join("repairs")
        .join(format!("{repair_run_id}.json"));
    let stored = crate::library::read_json(&path)?;
    if stored.get("episode_id").and_then(Value::as_str) != Some(episode_id) {
        return Err("repair preview belongs to another episode".into());
    }
    let mut pipe = stored
        .get("pipeline")
        .cloned()
        .ok_or_else(|| "repair preview has no pipeline".to_string())?;
    if let Some(workflow) = pipe.get_mut("workflow").and_then(Value::as_object_mut) {
        workflow.insert("shots_approved".into(), json!(false));
        workflow.insert("awaiting_review".into(), json!("blueprint"));
    }
    save_pipeline(episode_id, &pipe)?;
    crate::edits::reopen_blueprint(episode_id)?;
    pipeline_response(episode_id)
}

fn selected_findings(episode_id: &str, finding_ids: &[String]) -> Result<Vec<GateFinding>, String> {
    let gates = run_stage_gates(episode_id)?;
    let mut out = Vec::new();
    for stage in ["story", "direction", "media"] {
        if let Some(rows) = gates
            .pointer(&format!("/{stage}/findings"))
            .and_then(Value::as_array)
        {
            for row in rows {
                let finding: GateFinding =
                    serde_json::from_value(row.clone()).map_err(|error| error.to_string())?;
                if finding_ids.iter().any(|id| id == &finding.finding_id) {
                    out.push(finding);
                }
            }
        }
    }
    if out.is_empty() {
        let pipe = load_latest_pipeline(episode_id)?;
        let source = find_episode(episode_id)?
            .and_then(|episode| {
                episode
                    .value
                    .pointer("/state/script_text")
                    .and_then(Value::as_str)
                    .map(str::to_string)
            })
            .unwrap_or_default();
        let direction = run_direction_gate(&pipe, &source);
        for finding in direction.findings {
            if finding_ids.iter().any(|id| id == &finding.finding_id) {
                out.push(finding);
            }
        }
    }
    Ok(out)
}

fn repair_prompt(pipe: &Value, finding: &GateFinding, user_note: &str) -> String {
    format!(
        "finding_id: {}\nfield_path: {}\nproblem: {}\nexpected: {}\ncurrent: {}\nuser_note: {}\npipeline excerpt: {}",
        finding.finding_id,
        finding.field_path,
        finding.problem,
        finding.expected,
        pointer_value(pipe, &finding.field_path),
        user_note,
        pipe.get("title").cloned().unwrap_or(json!("")),
    )
}

fn deterministic_value(finding: &GateFinding, before: &Value) -> Value {
    if finding.field_path.ends_with("control_mode") {
        return json!("reference");
    }
    if let Some(option) = finding.repair.options.first() {
        return json!(option);
    }
    before.clone()
}

fn pointer_value(root: &Value, path: &str) -> Value {
    resolve(root, path).cloned().unwrap_or(Value::Null)
}

fn set_path(root: &mut Value, path: &str, value: Value) -> Result<(), String> {
    let target =
        resolve_mut(root, path).ok_or_else(|| format!("field_path {path} is not writable"))?;
    *target = value;
    Ok(())
}

fn resolve<'a>(root: &'a Value, path: &str) -> Option<&'a Value> {
    let mut current = root;
    for part in split_path(path) {
        current = match part {
            PathPart::Key(key) => current.get(key)?,
            PathPart::Index(index) => current.get(index)?,
        };
    }
    Some(current)
}

fn resolve_mut<'a>(root: &'a mut Value, path: &str) -> Option<&'a mut Value> {
    let parts = split_path(path);
    let mut current = root;
    for part in parts {
        current = match part {
            PathPart::Key(key) => current.get_mut(key)?,
            PathPart::Index(index) => current.get_mut(index)?,
        };
    }
    Some(current)
}

enum PathPart {
    Key(String),
    Index(usize),
}

fn split_path(path: &str) -> Vec<PathPart> {
    let mut out = Vec::new();
    for raw in path.split('.').filter(|part| !part.is_empty()) {
        if let Some((key, rest)) = raw.split_once('[') {
            if !key.is_empty() {
                out.push(PathPart::Key(key.to_string()));
            }
            if let Some(index) = rest.trim_end_matches(']').parse::<usize>().ok() {
                out.push(PathPart::Index(index));
            }
        } else {
            out.push(PathPart::Key(raw.to_string()));
        }
    }
    out
}
