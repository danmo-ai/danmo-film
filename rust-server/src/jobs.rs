use std::{
    collections::BTreeMap,
    fs::OpenOptions,
    io::Write,
    path::Path,
    sync::{Arc, Mutex},
};

use serde_json::{json, Value};

use crate::{
    library::{fold_jsonl, now_stamp},
    paths::workspace_dir,
};

static JOB_WRITE_LOCK: Mutex<()> = Mutex::new(());

#[derive(Clone)]
pub struct JobStore {
    inner: Arc<Mutex<BTreeMap<String, Value>>>,
    persist: bool,
}

impl Default for JobStore {
    fn default() -> Self {
        Self {
            inner: Arc::new(Mutex::new(BTreeMap::new())),
            persist: true,
        }
    }
}

impl JobStore {
    fn persist_job(&self, job: &Value) {
        if self.persist {
            let _ = append_job_snapshot(&workspace_dir().join("logs").join("jobs.jsonl"), job);
        }
    }

    pub fn list(&self, episode_id: &str, limit: usize) -> Vec<Value> {
        let mut rows = fold_jsonl(&workspace_dir().join("logs").join("jobs.jsonl"));
        if let Ok(live) = self.inner.lock() {
            for job in live.values() {
                let id = job.get("id").and_then(Value::as_str).unwrap_or("");
                rows.retain(|row| row.get("id").and_then(Value::as_str) != Some(id));
                rows.push(job.clone());
            }
        }
        if !episode_id.is_empty() {
            rows.retain(|row| row.get("episode_id").and_then(Value::as_str) == Some(episode_id));
        }
        rows.sort_by(|a, b| {
            b.get("updated_at")
                .and_then(Value::as_str)
                .unwrap_or("")
                .cmp(a.get("updated_at").and_then(Value::as_str).unwrap_or(""))
        });
        rows.truncate(limit);
        rows
    }

    pub fn get(&self, id: &str) -> Option<Value> {
        if let Ok(live) = self.inner.lock() {
            if let Some(job) = live.get(id) {
                return Some(job.clone());
            }
        }
        self.list("", 5000)
            .into_iter()
            .find(|row| row.get("id").and_then(Value::as_str) == Some(id))
    }

    /// A job of this process that is still running for the same group.
    pub fn running(&self, kind: &str, episode_id: &str, group_id: &str) -> Option<Value> {
        let live = self.inner.lock().ok()?;
        live.values()
            .find(|job| {
                job["status"] == "running"
                    && job["kind"] == kind
                    && job["episode_id"] == episode_id
                    && job["group_id"] == group_id
            })
            .cloned()
    }

    pub fn create(&self, kind: &str, episode_id: &str, series_id: &str) -> Value {
        let id = format!("fjob_{}", uuid::Uuid::new_v4().simple());
        let now = now_stamp();
        let job = json!({
            "id": id,
            "kind": kind,
            "episode_id": episode_id,
            "series_id": series_id,
            "status": "running",
            "attempt": 1,
            "progress": 0.1,
            "created_at": now,
            "updated_at": now,
            "started_at": now,
        });
        if let Ok(mut live) = self.inner.lock() {
            live.insert(id, job.clone());
        }
        self.persist_job(&job);
        job
    }

    /// Advance a multi-stage job and keep a persisted-shape step timeline for
    /// the workbench and task log. The active step is closed by the next advance
    /// or by finish, so a failed run cannot leave a step looking stuck forever.
    pub fn advance(&self, id: &str, phase: &str, progress: f64) {
        let now = now_stamp();
        if let Ok(mut live) = self.inner.lock() {
            if let Some(job) = live.get_mut(id) {
                job["phase"] = json!(phase);
                job["progress"] = json!(progress.clamp(0.0, 1.0));
                job["updated_at"] = json!(now.clone());
                let steps = job["steps"].as_array_mut();
                if let Some(steps) = steps {
                    let already_running = steps.last().is_some_and(|step| {
                        step.get("name").and_then(Value::as_str) == Some(phase)
                            && step.get("status").and_then(Value::as_str) == Some("running")
                    });
                    if !already_running {
                        close_running_steps(steps, "completed", "", &now);
                        steps.push(json!({
                            "name": phase,
                            "status": "running",
                            "started_at": now,
                        }));
                    }
                } else {
                    job["steps"] = json!([{
                        "name": phase,
                        "status": "running",
                        "started_at": now,
                    }]);
                }
                self.persist_job(job);
            }
        }
    }

    pub fn finish(&self, id: &str, status: &str, error: &str) {
        let now = now_stamp();
        if let Ok(mut live) = self.inner.lock() {
            if let Some(job) = live.get_mut(id) {
                job["status"] = json!(status);
                if status == "completed" {
                    job["progress"] = json!(1.0);
                }
                job["updated_at"] = json!(now.clone());
                job["finished_at"] = json!(now.clone());
                if !error.is_empty() {
                    job["error"] = json!(error);
                }
                if let Some(steps) = job["steps"].as_array_mut() {
                    close_running_steps(steps, status, error, &now);
                }
                self.persist_job(job);
            }
        }
    }

    pub fn create_scoped(
        &self,
        kind: &str,
        episode_id: &str,
        series_id: &str,
        group_id: &str,
        model_profile: &str,
    ) -> Value {
        let mut job = self.create(kind, episode_id, series_id);
        let id = job
            .get("id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        job["group_id"] = json!(group_id);
        job["model_profile"] = json!(model_profile);
        if let Ok(mut live) = self.inner.lock() {
            live.insert(id, job.clone());
        }
        self.persist_job(&job);
        job
    }

    pub fn set_request(&self, id: &str, request: Value, model_profile: &str) {
        if let Ok(mut live) = self.inner.lock() {
            if let Some(job) = live.get_mut(id) {
                job["request"] = request;
                job["model_profile"] = json!(model_profile);
                job["updated_at"] = json!(now_stamp());
                self.persist_job(job);
            }
        }
    }

    pub fn set_provider_task(&self, id: &str, task_id: &str) {
        if let Ok(mut live) = self.inner.lock() {
            if let Some(job) = live.get_mut(id) {
                job["provider_task_id"] = json!(task_id);
                job["updated_at"] = json!(now_stamp());
                self.persist_job(job);
            }
        }
    }

    pub fn set_model_call(&self, id: &str, call_id: &str) {
        if let Ok(mut live) = self.inner.lock() {
            if let Some(job) = live.get_mut(id) {
                job["model_call_id"] = json!(call_id);
                job["updated_at"] = json!(now_stamp());
                self.persist_job(job);
            }
        }
    }

    pub fn finish_with_result(&self, id: &str, result: Value) {
        let now = now_stamp();
        if let Ok(mut live) = self.inner.lock() {
            if let Some(job) = live.get_mut(id) {
                job["status"] = json!("completed");
                job["progress"] = json!(1.0);
                job["result"] = result;
                job["updated_at"] = json!(now.clone());
                job["finished_at"] = json!(now.clone());
                if let Some(steps) = job["steps"].as_array_mut() {
                    close_running_steps(steps, "completed", "", &now);
                }
                self.persist_job(job);
            }
        }
    }

    pub fn cancel(&self, id: &str) -> Option<Value> {
        self.finish(id, "cancelled", "");
        self.get(id)
    }
}

fn append_job_snapshot(path: &Path, job: &Value) -> Result<(), String> {
    let _guard = JOB_WRITE_LOCK.lock().map_err(|error| error.to_string())?;
    if let Some(parent) = path.parent() {
        std::fs::create_dir_all(parent).map_err(|error| error.to_string())?;
    }
    let mut file = OpenOptions::new()
        .create(true)
        .append(true)
        .open(path)
        .map_err(|error| error.to_string())?;
    let line = serde_json::to_string(&json!({"event":"job","job":job}))
        .map_err(|error| error.to_string())?;
    writeln!(file, "{line}").map_err(|error| error.to_string())
}

fn close_running_steps(steps: &mut [Value], status: &str, error: &str, now: &str) {
    for step in steps
        .iter_mut()
        .filter(|step| step.get("status").and_then(Value::as_str) == Some("running"))
    {
        step["status"] = json!(status);
        step["finished_at"] = json!(now);
        if !error.is_empty() {
            step["error"] = json!(error);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn multistage_progress_closes_steps_and_preserves_failure_progress() {
        let jobs = JobStore {
            inner: Arc::new(Mutex::new(BTreeMap::new())),
            persist: false,
        };
        let job = jobs.create("parse", "ep1", "series1");
        let id = job["id"].as_str().unwrap();
        jobs.advance(id, "story_scenes", 0.1);
        jobs.advance(id, "story_review", 0.28);
        let running = jobs.get(id).unwrap();
        assert_eq!(running["phase"], "story_review");
        assert_eq!(running["progress"], 0.28);
        assert_eq!(running["steps"][0]["status"], "completed");
        assert_eq!(running["steps"][1]["status"], "running");

        jobs.finish(id, "failed", "gate blocked");
        let failed = jobs.get(id).unwrap();
        assert_eq!(failed["progress"], 0.28);
        assert_eq!(failed["steps"][1]["status"], "failed");
        assert_eq!(failed["steps"][1]["error"], "gate blocked");
        assert!(failed["steps"][1]["finished_at"].as_str().is_some());
    }

    #[test]
    fn job_snapshots_fold_to_the_latest_persistent_state() {
        let temp = tempfile::tempdir().expect("temp job log");
        let path = temp.path().join("jobs.jsonl");
        let mut job = json!({"id":"job1","status":"running","progress":0.46});
        append_job_snapshot(&path, &job).expect("write running snapshot");
        job["status"] = json!("failed");
        job["error"] = json!("gate blocked");
        append_job_snapshot(&path, &job).expect("write failed snapshot");
        let folded = crate::library::fold_jsonl(&path);
        assert_eq!(folded.len(), 1);
        assert_eq!(folded[0]["status"], "failed");
        assert_eq!(folded[0]["progress"], 0.46);
        assert_eq!(folded[0]["error"], "gate blocked");
    }
}
