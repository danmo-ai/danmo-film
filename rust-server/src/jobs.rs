use std::{
    collections::BTreeMap,
    sync::{Arc, Mutex},
};

use serde_json::{json, Value};

use crate::{
    library::{fold_jsonl, now_stamp},
    paths::workspace_dir,
};

#[derive(Clone, Default)]
pub struct JobStore {
    inner: Arc<Mutex<BTreeMap<String, Value>>>,
}

impl JobStore {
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
        job
    }

    pub fn finish(&self, id: &str, status: &str, error: &str) {
        if let Ok(mut live) = self.inner.lock() {
            if let Some(job) = live.get_mut(id) {
                job["status"] = json!(status);
                job["progress"] = json!(1.0);
                job["updated_at"] = json!(now_stamp());
                job["finished_at"] = json!(now_stamp());
                if !error.is_empty() {
                    job["error"] = json!(error);
                }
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
        job
    }

    pub fn set_provider_task(&self, id: &str, task_id: &str) {
        if let Ok(mut live) = self.inner.lock() {
            if let Some(job) = live.get_mut(id) {
                job["provider_task_id"] = json!(task_id);
                job["updated_at"] = json!(now_stamp());
            }
        }
    }

    pub fn set_model_call(&self, id: &str, call_id: &str) {
        if let Ok(mut live) = self.inner.lock() {
            if let Some(job) = live.get_mut(id) {
                job["model_call_id"] = json!(call_id);
                job["updated_at"] = json!(now_stamp());
            }
        }
    }

    pub fn finish_with_result(&self, id: &str, result: Value) {
        if let Ok(mut live) = self.inner.lock() {
            if let Some(job) = live.get_mut(id) {
                job["status"] = json!("completed");
                job["progress"] = json!(1.0);
                job["result"] = result;
                job["updated_at"] = json!(now_stamp());
                job["finished_at"] = json!(now_stamp());
            }
        }
    }

    pub fn cancel(&self, id: &str) -> Option<Value> {
        self.finish(id, "cancelled", "");
        self.get(id)
    }
}
