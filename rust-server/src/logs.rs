use std::{
    collections::BTreeMap,
    fs::{self, OpenOptions},
    io::Write,
    sync::Mutex,
};

use serde_json::{json, Map, Value};

use crate::{
    library::{list_all_episodes, list_series, now_rfc3339},
    paths::workspace_dir,
};

static WRITE_LOCK: Mutex<()> = Mutex::new(());

tokio::task_local! {
    static SCOPE: Scope;
}

#[derive(Clone, Debug, Default)]
pub struct Scope {
    pub operation: String,
    pub series_id: String,
    pub episode_id: String,
    pub job_id: String,
    pub run_id: String,
    pub step: String,
}

impl Scope {
    pub fn operation(operation: &str) -> Self {
        Self {
            operation: operation.to_string(),
            ..Self::default()
        }
    }

    pub fn series(mut self, series_id: &str) -> Self {
        self.series_id = series_id.to_string();
        self
    }

    pub fn episode(mut self, episode_id: &str) -> Self {
        self.episode_id = episode_id.to_string();
        self
    }

    pub fn run(mut self, run_id: &str) -> Self {
        self.run_id = run_id.to_string();
        self
    }
}

pub async fn scoped<T>(scope: Scope, fut: impl std::future::Future<Output = T>) -> T {
    SCOPE.scope(scope, fut).await
}

pub fn current_scope() -> Scope {
    SCOPE.try_with(Clone::clone).unwrap_or_default()
}

pub fn append(call: Value) -> Result<Value, String> {
    let mut call = call;
    if call
        .get("id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .is_empty()
    {
        call["id"] = json!(format!("fmc_{}", uuid::Uuid::new_v4().simple()));
    }
    let now = now_rfc3339();
    if call
        .get("created_at")
        .and_then(Value::as_str)
        .unwrap_or("")
        .is_empty()
    {
        call["created_at"] = json!(now.clone());
    }
    call["updated_at"] = json!(now);
    write_line(&call)?;
    Ok(call)
}

pub fn update(id: &str, patch: Map<String, Value>) -> Result<(), String> {
    if id.trim().is_empty() {
        return Ok(());
    }
    let Some(mut call) = model_call(id) else {
        return Ok(());
    };
    if let Some(obj) = call.as_object_mut() {
        for (key, value) in patch {
            obj.insert(key, value);
        }
    }
    call["updated_at"] = json!(now_rfc3339());
    write_line(&call)
}

pub fn model_calls(
    limit: usize,
    kind: &str,
    model: &str,
    status: &str,
    job_id: &str,
) -> Vec<Value> {
    let mut items = folded_calls();
    items.retain(|row| {
        let row_kind = row.get("kind").and_then(Value::as_str);
        (if kind.is_empty() {
            row_kind != Some("gate")
        } else {
            row_kind == Some(kind)
        }) && (model.is_empty() || row.get("model").and_then(Value::as_str) == Some(model))
            && (status.is_empty() || row.get("status").and_then(Value::as_str) == Some(status))
            && (job_id.is_empty() || row.get("job_id").and_then(Value::as_str) == Some(job_id))
    });
    items.sort_by(|a, b| {
        stamp(b)
            .cmp(&stamp(a))
            .then_with(|| id_of(b).cmp(&id_of(a)))
    });
    items.truncate(limit.max(1));
    items
}

pub fn model_call(id: &str) -> Option<Value> {
    folded_calls()
        .into_iter()
        .find(|row| row.get("id").and_then(Value::as_str) == Some(id))
}

pub fn model_runs(limit: usize, job_id: &str) -> Vec<Value> {
    let mut calls: Vec<Value> = folded_calls()
        .into_iter()
        .filter(|row| {
            matches!(
                row.get("kind").and_then(Value::as_str).unwrap_or("llm"),
                "llm" | "gate"
            )
        })
        .filter(|row| {
            job_id.is_empty() || row.get("job_id").and_then(Value::as_str) == Some(job_id)
        })
        .collect();
    calls.sort_by(|a, b| {
        stamp(a)
            .cmp(&stamp(b))
            .then_with(|| id_of(a).cmp(&id_of(b)))
    });

    let mut runs: Vec<Value> = Vec::new();
    let mut stamped: BTreeMap<String, usize> = BTreeMap::new();
    for call in calls {
        let run_id = call
            .get("run_id")
            .and_then(Value::as_str)
            .filter(|value| !value.is_empty())
            .map(str::to_string)
            .unwrap_or_else(|| id_of(&call));
        let slot = if let Some(index) = stamped.get(&run_id).copied() {
            index
        } else {
            let index = runs.len();
            runs.push(new_run(&run_id));
            stamped.insert(run_id, index);
            index
        };
        if call.get("kind").and_then(Value::as_str) == Some("gate") {
            record_gate(&mut runs[slot], &call);
        } else {
            append_call(&mut runs[slot], &call);
        }
    }
    runs.sort_by(|a, b| {
        stamp_field(b, "started_at")
            .cmp(&stamp_field(a, "started_at"))
            .then_with(|| id_of(b).cmp(&id_of(a)))
    });
    runs.truncate(limit.max(1));
    runs
}

fn write_line(call: &Value) -> Result<(), String> {
    let _guard = WRITE_LOCK.lock().map_err(|error| error.to_string())?;
    let dir = workspace_dir().join("logs");
    fs::create_dir_all(&dir).map_err(|error| error.to_string())?;
    let path = dir.join("model-calls.jsonl");
    let mut file = OpenOptions::new()
        .create(true)
        .append(true)
        .open(&path)
        .map_err(|error| error.to_string())?;
    writeln!(file, "{}", call).map_err(|error| error.to_string())
}

fn folded_calls() -> Vec<Value> {
    let path = workspace_dir().join("logs").join("model-calls.jsonl");
    let Ok(text) = fs::read_to_string(path) else {
        return Vec::new();
    };
    let mut by_id: BTreeMap<String, Value> = BTreeMap::new();
    let mut order: Vec<String> = Vec::new();
    for line in text.lines() {
        let Ok(row) = serde_json::from_str::<Value>(line) else {
            continue;
        };
        let id = row
            .get("id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        if id.is_empty() {
            continue;
        }
        if !by_id.contains_key(&id) {
            order.push(id.clone());
        }
        by_id.insert(id, row);
    }
    let mut items: Vec<Value> = order
        .into_iter()
        .filter_map(|id| by_id.remove(&id))
        .collect();
    decorate_titles(&mut items);
    items
}

pub fn decorate_titles(items: &mut [Value]) {
    let episodes = episode_index();
    let series = series_index();
    for item in items {
        let episode_id = item
            .get("episode_id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        if !episode_id.is_empty() {
            if let Some((title, series_id)) = episodes.get(&episode_id) {
                item["episode_title"] = json!(title);
                if item
                    .get("series_id")
                    .and_then(Value::as_str)
                    .unwrap_or("")
                    .is_empty()
                {
                    item["series_id"] = json!(series_id);
                }
            }
        }
        let series_id = item
            .get("series_id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        if !series_id.is_empty()
            && item
                .get("series_title")
                .and_then(Value::as_str)
                .unwrap_or("")
                .is_empty()
        {
            if let Some(title) = series.get(&series_id) {
                item["series_title"] = json!(title);
            }
        }
    }
}

fn episode_index() -> BTreeMap<String, (String, String)> {
    let mut out = BTreeMap::new();
    if let Ok(rows) = list_all_episodes(500) {
        for row in rows {
            let id = row
                .get("episode_id")
                .or_else(|| row.get("id"))
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string();
            if id.is_empty() {
                continue;
            }
            out.insert(
                id,
                (
                    row.get("title")
                        .and_then(Value::as_str)
                        .unwrap_or("")
                        .to_string(),
                    row.get("series_id")
                        .and_then(Value::as_str)
                        .unwrap_or("")
                        .to_string(),
                ),
            );
        }
    }
    out
}

fn series_index() -> BTreeMap<String, String> {
    let mut out = BTreeMap::new();
    if let Ok(rows) = list_series(500) {
        for row in rows {
            let id = row.get("id").and_then(Value::as_str).unwrap_or("");
            if id.is_empty() {
                continue;
            }
            out.insert(
                id.to_string(),
                row.get("title")
                    .and_then(Value::as_str)
                    .unwrap_or("")
                    .to_string(),
            );
        }
    }
    out
}

fn new_run(id: &str) -> Value {
    json!({
        "id": id,
        "inferred": false,
        "operation": "",
        "episode_id": "",
        "episode_title": "",
        "series_id": "",
        "series_title": "",
        "models": [],
        "status": "completed",
        "started_at": "",
        "finished_at": "",
        "duration_ms": 0,
        "call_count": 0,
        "input_tokens": 0,
        "output_tokens": 0,
        "cache_read_tokens": 0,
        "cache_creation_tokens": 0,
        "error": "",
        "steps": [],
        "calls": [],
    })
}

fn append_call(run: &mut Value, call: &Value) {
    let first = run.get("call_count").and_then(Value::as_i64).unwrap_or(0) == 0;
    if first {
        run["operation"] = call.get("operation").cloned().unwrap_or(json!(""));
        run["episode_id"] = call.get("episode_id").cloned().unwrap_or(json!(""));
        run["episode_title"] = call.get("episode_title").cloned().unwrap_or(json!(""));
        run["series_id"] = call.get("series_id").cloned().unwrap_or(json!(""));
        run["series_title"] = call.get("series_title").cloned().unwrap_or(json!(""));
        run["started_at"] = call.get("created_at").cloned().unwrap_or(json!(""));
        run["status"] = json!("completed");
    }
    let model = call.get("model").and_then(Value::as_str).unwrap_or("");
    if !model.is_empty() {
        let mut models = run
            .get("models")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        if !models.iter().any(|item| item.as_str() == Some(model)) {
            models.push(json!(model));
        }
        run["models"] = json!(models);
    }
    let mut calls = run
        .get("calls")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    calls.push(call.clone());
    run["call_count"] = json!(calls.len());
    run["calls"] = json!(calls);
    run["finished_at"] = call
        .get("created_at")
        .cloned()
        .unwrap_or(run["finished_at"].clone());
    run["duration_ms"] = json!(
        run["duration_ms"].as_i64().unwrap_or(0)
            + call.get("duration_ms").and_then(Value::as_i64).unwrap_or(0)
    );
    run["input_tokens"] =
        json!(run["input_tokens"].as_i64().unwrap_or(0) + token(call, "input_tokens"));
    run["output_tokens"] =
        json!(run["output_tokens"].as_i64().unwrap_or(0) + token(call, "output_tokens"));
    run["cache_read_tokens"] =
        json!(run["cache_read_tokens"].as_i64().unwrap_or(0) + token(call, "cache_read_tokens"));
    run["cache_creation_tokens"] = json!(
        run["cache_creation_tokens"].as_i64().unwrap_or(0) + token(call, "cache_creation_tokens")
    );
    match call.get("status").and_then(Value::as_str).unwrap_or("") {
        "failed" => {
            run["status"] = json!("failed");
            if run
                .get("error")
                .and_then(Value::as_str)
                .unwrap_or("")
                .is_empty()
            {
                run["error"] = call.get("error").cloned().unwrap_or(json!(""));
            }
        }
        "running" | "queued" => {
            if run.get("status").and_then(Value::as_str) != Some("failed") {
                run["status"] = json!("running");
            }
        }
        _ => {}
    }
    bump_step(run, call);
}

/// Gate tool calls fold into their stage: how often the stage checked its
/// work, how often it was still blocked, and whether the first check passed.
fn record_gate(run: &mut Value, call: &Value) {
    let name = call.get("step").and_then(Value::as_str).unwrap_or("");
    let blocking = call
        .get("blocking")
        .and_then(Value::as_bool)
        .unwrap_or(false);
    let mut steps = run
        .get("steps")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let index = match steps
        .iter()
        .position(|step| step.get("name").and_then(Value::as_str) == Some(name))
    {
        Some(index) => index,
        None => {
            steps.push(json!({
                "name": name,
                "calls": 0,
                "input_tokens": 0,
                "output_tokens": 0,
                "cache_read_tokens": 0,
                "duration_ms": 0,
                "status": "completed",
                "error": "",
            }));
            steps.len() - 1
        }
    };
    let step = &mut steps[index];
    step["gate_checks"] = json!(step["gate_checks"].as_i64().unwrap_or(0) + 1);
    step["gate_blocked"] = json!(step["gate_blocked"].as_i64().unwrap_or(0) + i64::from(blocking));
    if step.get("gate_first_pass").is_none() {
        step["gate_first_pass"] = json!(!blocking);
    }
    step["craft_findings"] = call.get("craft_findings").cloned().unwrap_or(json!(0));
    run["steps"] = Value::Array(steps);
}

fn bump_step(run: &mut Value, call: &Value) {
    let name = call.get("step").and_then(Value::as_str).unwrap_or("");
    let mut steps = run
        .get("steps")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let index = steps
        .iter()
        .position(|step| step.get("name").and_then(Value::as_str) == Some(name));
    let mut step = match index {
        Some(index) => steps[index].clone(),
        None => json!({
            "name": name,
            "calls": 0,
            "input_tokens": 0,
            "output_tokens": 0,
            "cache_read_tokens": 0,
            "duration_ms": 0,
            "status": "completed",
            "error": "",
        }),
    };
    step["calls"] = json!(step["calls"].as_i64().unwrap_or(0) + 1);
    step["input_tokens"] =
        json!(step["input_tokens"].as_i64().unwrap_or(0) + token(call, "input_tokens"));
    step["output_tokens"] =
        json!(step["output_tokens"].as_i64().unwrap_or(0) + token(call, "output_tokens"));
    step["cache_read_tokens"] =
        json!(step["cache_read_tokens"].as_i64().unwrap_or(0) + token(call, "cache_read_tokens"));
    step["duration_ms"] = json!(
        step["duration_ms"].as_i64().unwrap_or(0)
            + call.get("duration_ms").and_then(Value::as_i64).unwrap_or(0)
    );
    match call.get("status").and_then(Value::as_str).unwrap_or("") {
        "failed" => {
            step["status"] = json!("failed");
            if step
                .get("error")
                .and_then(Value::as_str)
                .unwrap_or("")
                .is_empty()
            {
                step["error"] = call.get("error").cloned().unwrap_or(json!(""));
            }
        }
        "running" | "queued" => {
            if step.get("status").and_then(Value::as_str) != Some("failed") {
                step["status"] = json!("running");
            }
        }
        _ => {}
    }
    if let Some(index) = index {
        steps[index] = step;
    } else {
        steps.push(step);
    }
    run["steps"] = json!(steps);
}

fn token(call: &Value, key: &str) -> i64 {
    call.get(key).and_then(Value::as_i64).unwrap_or(0)
}

fn stamp(row: &Value) -> String {
    row.get("created_at")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string()
}

fn stamp_field(row: &Value, key: &str) -> String {
    row.get(key)
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string()
}

fn id_of(row: &Value) -> String {
    row.get("id")
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string()
}

pub fn clip_text(text: &str, limit: usize) -> String {
    let mut chars = text.chars();
    let clipped: String = chars.by_ref().take(limit).collect();
    if chars.next().is_some() {
        format!("{clipped}…")
    } else {
        clipped
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn gate_rows_fold_into_stage_first_pass() {
        let mut run = new_run("blueprint_1");
        append_call(
            &mut run,
            &json!({"kind": "llm", "step": "direction_intent", "input_tokens": 100, "status": "completed"}),
        );
        for blocking in [true, false] {
            record_gate(
                &mut run,
                &json!({"kind": "gate", "step": "direction_intent", "blocking": blocking, "craft_findings": 2}),
            );
        }
        record_gate(
            &mut run,
            &json!({"kind": "gate", "step": "story", "blocking": false}),
        );
        let steps = run["steps"].as_array().unwrap();
        let intent = steps
            .iter()
            .find(|step| step["name"] == "direction_intent")
            .unwrap();
        assert_eq!(intent["calls"], 1);
        assert_eq!(intent["gate_checks"], 2);
        assert_eq!(intent["gate_blocked"], 1);
        assert_eq!(intent["gate_first_pass"], false);
        assert_eq!(intent["craft_findings"], 2);
        let story = steps.iter().find(|step| step["name"] == "story").unwrap();
        assert_eq!(story["gate_first_pass"], true);
        assert_eq!(run["call_count"], 1);
    }

    #[test]
    fn later_line_replaces_same_call_id() {
        let first = json!({"id":"fmc_1","status":"running"});
        let second = json!({"id":"fmc_1","status":"completed"});
        let mut by_id = BTreeMap::new();
        for row in [first, second] {
            let id = row.get("id").and_then(Value::as_str).unwrap().to_string();
            by_id.insert(id, row);
        }
        assert_eq!(by_id["fmc_1"]["status"], "completed");
    }
}
