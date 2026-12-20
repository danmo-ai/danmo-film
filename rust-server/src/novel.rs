use std::fs;

use serde_json::{json, Value};

use crate::{
    library::{list_series_episodes, now_rfc3339, read_json, sha256_hex, write_json},
    llm, logs,
    paths::library_root,
};

pub fn list_sources(series_id: &str) -> Result<Value, String> {
    let dir = library_root()
        .join("series")
        .join(series_id)
        .join("adaptation")
        .join("sources");
    let items = read_dir_json(&dir)
        .into_iter()
        .map(|row| decorate_source(series_id, row))
        .collect::<Vec<_>>();
    Ok(json!({ "items": items }))
}

pub fn list_aggregates(series_id: &str, kind: &str) -> Result<Value, String> {
    let mut items = Vec::new();
    let series = library_root().join("series").join(series_id);
    items.extend(read_kind_dir(
        &series.join("adaptation").join(kind_dir(kind)),
        kind,
    ));
    for episode in list_series_episodes(series_id)? {
        let episode_id = episode
            .get("episode_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        let season = episode
            .get("season_number")
            .and_then(Value::as_i64)
            .unwrap_or(1);
        let records = series
            .join("seasons")
            .join(format!("{season:02}"))
            .join("episodes")
            .join(episode_id)
            .join("records");
        items.extend(read_kind_dir(&records, kind));
    }
    let items = items
        .into_iter()
        .map(|row| decorate_aggregate(series_id, kind, row))
        .collect::<Vec<_>>();
    Ok(json!({ "items": items }))
}

pub fn candidate_script(candidate_id: &str) -> Result<Value, String> {
    let root = library_root().join("series");
    let entries = fs::read_dir(root).map_err(|error| error.to_string())?;
    for series in entries.flatten() {
        let path = series
            .path()
            .join("adaptation")
            .join("candidates")
            .join(format!("{candidate_id}.json"));
        if path.exists() {
            let row = read_json(&path)?;
            let script = row
                .pointer("/body/script_md")
                .or_else(|| row.pointer("/body/script_text"))
                .or_else(|| row.pointer("/body/script"))
                .cloned()
                .unwrap_or(json!(""));
            return Ok(json!({
                "candidate_id": candidate_id,
                "script_md": script,
                "script_text": script,
            }));
        }
    }
    Err(format!("candidate {candidate_id} not found"))
}

pub fn import_source(body: &Value) -> Result<Value, String> {
    let series_id = body.get("series_id").and_then(Value::as_str).unwrap_or("");
    let text = body
        .get("text")
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim();
    if series_id.is_empty() {
        return Err("series_id required".into());
    }
    if text.chars().count() < 50 {
        return Err("novel text too short (min 50 chars)".into());
    }
    let title = body
        .get("title")
        .and_then(Value::as_str)
        .filter(|value| !value.trim().is_empty())
        .unwrap_or("未命名小说");
    let import_kind = body
        .get("import_kind")
        .and_then(Value::as_str)
        .unwrap_or("paste");
    let locale = body.get("locale").and_then(Value::as_str).unwrap_or("zh");
    let text_hash = sha256_hex(text.as_bytes());
    let source_id = format!("nsrc_{}", &text_hash[..16]);
    let source_path = adaptation_path(series_id, "sources", &source_id);
    if source_path.exists() {
        let existing = read_json(&source_path)?;
        return Ok(json!({
            "source_id": source_id,
            "source_ref": artifact_ref(series_id, "novel.source", &source_id),
            "chapter_refs": existing.pointer("/body/chapter_refs").cloned().unwrap_or(json!([])),
            "chapters": split_chapters(text),
        }));
    }
    let chapters = split_chapters(text);
    let mut chapter_refs = Vec::new();
    let mut chapter_order = Vec::new();
    for chapter in &chapters {
        let order = chapter.get("order").and_then(Value::as_i64).unwrap_or(1);
        let chapter_text = chapter.get("text").and_then(Value::as_str).unwrap_or("");
        let chapter_hash = sha256_hex(chapter_text.as_bytes());
        let chapter_id = format!("nch_{order:02}_{}", &chapter_hash[..16]);
        let paragraphs = split_paragraphs(chapter_text);
        let mut paragraph_refs = Vec::new();
        for (index, paragraph) in paragraphs.iter().enumerate() {
            let para_hash = sha256_hex(paragraph.as_bytes());
            let para_id = format!("npara_{order:02}_{:04}_{}", index + 1, &para_hash[..16]);
            write_envelope(
                series_id,
                "paragraphs",
                "novel.paragraph",
                &para_id,
                json!({ "index": index + 1, "text": paragraph }),
            )?;
            paragraph_refs.push(artifact_ref(series_id, "novel.paragraph", &para_id));
        }
        write_envelope(
            series_id,
            "chapters",
            "novel.chapter",
            &chapter_id,
            json!({
                "order": order,
                "title": chapter.get("title").cloned().unwrap_or(json!("")),
                "char_count": chapter_text.chars().count(),
                "text_hash": format!("sha256:{chapter_hash}"),
                "paragraph_refs": paragraph_refs,
                "text": chapter_text,
            }),
        )?;
        chapter_refs.push(artifact_ref(series_id, "novel.chapter", &chapter_id));
        chapter_order.push(chapter.get("title").cloned().unwrap_or(json!("")));
    }
    write_envelope(
        series_id,
        "sources",
        "novel.source",
        &source_id,
        json!({
            "title": title,
            "import_kind": import_kind,
            "locale": locale,
            "text_hash": format!("sha256:{text_hash}"),
            "chapter_order": chapter_order,
            "chapter_refs": chapter_refs,
            "text": text,
        }),
    )?;
    Ok(json!({
        "source_id": source_id,
        "source_ref": artifact_ref(series_id, "novel.source", &source_id),
        "chapter_refs": chapter_refs,
        "chapters": chapters,
    }))
}

pub async fn extract_bible(body: &Value) -> Result<Value, String> {
    let series_id = required(body, "series_id")?;
    let source_id = required(body, "source_id")?;
    let source = read_json(&adaptation_path(&series_id, "sources", &source_id))?;
    let text = source
        .pointer("/body/text")
        .and_then(Value::as_str)
        .unwrap_or("");
    let model = body.get("model").and_then(Value::as_str).unwrap_or("");
    let extracted = logs::scoped(
        logs::Scope::operation("novel_bible").series(&series_id),
        llm::chat_json(
            "Extract a novel bible as JSON with keys characters, locations, events, findings.",
            &format!("Source id {source_id}\n{text}"),
            model,
        ),
    )
    .await?;
    let bible_id = format!("nbib_{}", &sha256_hex(source_id.as_bytes())[..16]);
    write_envelope(
        &series_id,
        "bibles",
        "novel.bible",
        &bible_id,
        extracted.clone(),
    )?;
    write_aggregate(
        &series_id,
        "bibles",
        "source_bible",
        &bible_id,
        json!({
            "source_id": source_id,
            "bible_ref": artifact_ref(&series_id, "novel.bible", &bible_id),
            "blockers": 0,
        }),
    )?;
    Ok(json!({
        "bible_id": bible_id,
        "bible_ref": artifact_ref(&series_id, "novel.bible", &bible_id),
        "event_refs": [],
        "findings": extracted.get("findings").cloned().unwrap_or(json!([])),
        "blockers": 0,
    }))
}

pub async fn build_plan(body: &Value) -> Result<Value, String> {
    let series_id = required(body, "series_id")?;
    let bible_id = required(body, "bible_id")?;
    let bible = read_json(&adaptation_path(&series_id, "bibles", &bible_id))?;
    let model = body.get("model").and_then(Value::as_str).unwrap_or("");
    let config = body.get("config").cloned().unwrap_or(json!({}));
    let plan = logs::scoped(
        logs::Scope::operation("novel_plan").series(&series_id),
        llm::chat_json(
            "Propose an adaptation plan as JSON with keys episodes and findings. Each episode needs episode_number, title, summary.",
            &format!("config: {config}\nbible: {}", bible.get("body").cloned().unwrap_or(bible)),
            model,
        ),
    )
    .await?;
    let plan_id = format!("nplan_{}", crate::library::now_stamp());
    write_envelope(
        &series_id,
        "plans",
        "novel.plan",
        &plan_id,
        json!({ "bible_id": bible_id, "config": config, "plan": plan, "approved": false }),
    )?;
    write_aggregate(
        &series_id,
        "plans",
        "adaptation_plan",
        &plan_id,
        json!({
            "bible_id": bible_id,
            "plan_ref": artifact_ref(&series_id, "novel.plan", &plan_id),
            "approved": false,
            "blockers": 0,
        }),
    )?;
    Ok(json!({
        "plan_id": plan_id,
        "plan_ref": artifact_ref(&series_id, "novel.plan", &plan_id),
        "outline_refs": [],
        "findings": plan.get("findings").cloned().unwrap_or(json!([])),
        "blockers": 0,
    }))
}

pub fn approve_plan(body: &Value) -> Result<Value, String> {
    let series_id = required(body, "series_id")?;
    let plan_id = required(body, "plan_id")?;
    let path = adaptation_path(&series_id, "plans", &plan_id);
    let mut row = read_json(&path)?;
    row["body"]["approved"] = json!(true);
    write_json(&path, &row)?;
    let agg_path = adaptation_path(&series_id, "plans", &format!("{plan_id}.aggregate"));
    if agg_path.exists() {
        let mut agg = read_json(&agg_path)?;
        agg["state"]["approved"] = json!(true);
        write_json(&agg_path, &agg)?;
    }
    Ok(json!({ "plan_id": plan_id, "approved": true }))
}

pub async fn generate_candidate(body: &Value) -> Result<Value, String> {
    let series_id = required(body, "series_id")?;
    let plan_id = required(body, "plan_id")?;
    let episode_number = body
        .get("episode_number")
        .and_then(Value::as_i64)
        .unwrap_or(1);
    let plan = read_json(&adaptation_path(&series_id, "plans", &plan_id))?;
    if plan.pointer("/body/approved").and_then(Value::as_bool) != Some(true) {
        return Err("adaptation plan must be approved before candidate generation".into());
    }
    let model = body.get("model").and_then(Value::as_str).unwrap_or("");
    let script = logs::scoped(
        logs::Scope::operation("novel_candidate").series(&series_id),
        llm::chat_text(
            "Write a screenplay markdown for one episode. Keep dialogue verbatim from the source when present.",
            &format!("episode {episode_number}\nplan: {}", plan.get("body").cloned().unwrap_or(plan)),
            model,
        ),
    )
    .await?;
    let candidate_id = format!("ncand_{episode_number}_{}", crate::library::now_stamp());
    write_envelope(
        &series_id,
        "candidates",
        "novel.candidate",
        &candidate_id,
        json!({
            "plan_id": plan_id,
            "episode_number": episode_number,
            "script_md": script,
        }),
    )?;
    write_aggregate(
        &series_id,
        "candidates",
        "script_candidate",
        &candidate_id,
        json!({
            "plan_id": plan_id,
            "episode_number": episode_number,
            "candidate_ref": artifact_ref(&series_id, "novel.candidate", &candidate_id),
        }),
    )?;
    Ok(json!({
        "candidate_id": candidate_id,
        "candidate_ref": artifact_ref(&series_id, "novel.candidate", &candidate_id),
        "scene_refs": [],
        "script_md": script,
        "preprocess_ok": true,
    }))
}

pub async fn audit_candidate(body: &Value) -> Result<Value, String> {
    let series_id = required(body, "series_id")?;
    let candidate_id = required(body, "candidate_id")?;
    let candidate = read_json(&adaptation_path(&series_id, "candidates", &candidate_id))?;
    let model = body.get("model").and_then(Value::as_str).unwrap_or("");
    let audit = logs::scoped(
        logs::Scope::operation("novel_audit").series(&series_id),
        llm::chat_json(
            "Audit the screenplay. Return JSON {\"findings\":[],\"blockers\":0}.",
            &candidate
                .pointer("/body/script_md")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string(),
            model,
        ),
    )
    .await?;
    Ok(json!({
        "run_id": format!("naudit_{}", crate::library::now_stamp()),
        "findings": audit.get("findings").cloned().unwrap_or(json!([])),
        "blockers": audit.get("blockers").cloned().unwrap_or(json!(0)),
    }))
}

pub async fn cross_audit(body: &Value) -> Result<Value, String> {
    let series_id = required(body, "series_id")?;
    let plan_id = required(body, "plan_id")?;
    let plan = read_json(&adaptation_path(&series_id, "plans", &plan_id))?;
    let model = body.get("model").and_then(Value::as_str).unwrap_or("");
    let audit = logs::scoped(
        logs::Scope::operation("novel_cross_audit").series(&series_id),
        llm::chat_json(
            "Cross-audit the adaptation plan. Return JSON {\"findings\":[],\"blockers\":0}.",
            &plan.to_string(),
            model,
        ),
    )
    .await?;
    Ok(json!({
        "run_id": format!("ncross_{}", crate::library::now_stamp()),
        "findings": audit.get("findings").cloned().unwrap_or(json!([])),
        "blockers": audit.get("blockers").cloned().unwrap_or(json!(0)),
    }))
}

pub async fn repair_candidate(body: &Value) -> Result<Value, String> {
    let series_id = required(body, "series_id")?;
    let candidate_id = required(body, "candidate_id")?;
    let path = adaptation_path(&series_id, "candidates", &candidate_id);
    let mut candidate = read_json(&path)?;
    let model = body.get("model").and_then(Value::as_str).unwrap_or("");
    let note = body.get("user_note").and_then(Value::as_str).unwrap_or("");
    let script = logs::scoped(
        logs::Scope::operation("novel_repair").series(&series_id),
        llm::chat_text(
            "Repair the screenplay. Return only the repaired markdown.",
            &format!(
                "note: {note}\n{}",
                candidate
                    .pointer("/body/script_md")
                    .and_then(Value::as_str)
                    .unwrap_or("")
            ),
            model,
        ),
    )
    .await?;
    candidate["body"]["script_md"] = json!(script);
    write_json(&path, &candidate)?;
    Ok(json!({
        "candidate_id": candidate_id,
        "candidate_ref": artifact_ref(&series_id, "novel.candidate", &candidate_id),
        "scene_refs": [],
        "script_md": script,
        "preprocess_ok": true,
    }))
}

pub fn select_and_lock(body: &Value) -> Result<Value, String> {
    let series_id = required(body, "series_id")?;
    let plan_id = required(body, "plan_id")?;
    let entries = body
        .get("entries")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    if entries.is_empty() {
        return Err("entries required".into());
    }
    let mut locks = Vec::new();
    for entry in entries {
        let candidate_id = entry
            .get("candidate_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        let episode_number = entry
            .get("episode_number")
            .and_then(Value::as_i64)
            .unwrap_or(0);
        let candidate = read_json(&adaptation_path(&series_id, "candidates", candidate_id))?;
        let script = candidate
            .pointer("/body/script_md")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string();
        let lock_id = format!("mlock_{candidate_id}");
        write_envelope(
            &series_id,
            "locked-scripts",
            "novel.locked_script",
            &lock_id,
            json!({
                "plan_id": plan_id,
                "candidate_id": candidate_id,
                "episode_number": episode_number,
                "script_md": script,
            }),
        )?;
        write_aggregate(
            &series_id,
            "locked-scripts",
            "locked_script",
            &lock_id,
            json!({
                "candidate_id": candidate_id,
                "episode_number": episode_number,
                "lock_ref": artifact_ref(&series_id, "novel.locked_script", &lock_id),
            }),
        )?;
        locks.push(json!({
            "locked_script_id": lock_id,
            "lock_ref": artifact_ref(&series_id, "novel.locked_script", &lock_id),
            "script_md": script,
        }));
    }
    Ok(json!({ "locks": locks }))
}

pub fn revise_lock(body: &Value) -> Result<Value, String> {
    let series_id = required(body, "series_id")?;
    let episode_id = required(body, "episode_id")?;
    let script = required(body, "script_md")?;
    let episode = crate::library::find_episode(&episode_id)?
        .ok_or_else(|| format!("episode {episode_id} not found"))?;
    if episode.value.get("series_id").and_then(Value::as_str) != Some(series_id.as_str()) {
        return Err(format!(
            "episode {episode_id} does not belong to series {series_id}"
        ));
    }
    let prev = episode
        .value
        .pointer("/state/locked_script_ref/artifact_id")
        .and_then(Value::as_str)
        .unwrap_or("");
    if prev.is_empty() {
        return Err(format!(
            "episode {episode_id} has no locked script to revise"
        ));
    }
    let script_hash = sha256_hex(script.as_bytes());
    let lock_id = format!(
        "nlock_rev_{}_{}",
        prev,
        &script_hash[..12.min(script_hash.len())]
    );
    write_envelope(
        &series_id,
        "locked-scripts",
        "novel.locked_script",
        &lock_id,
        json!({
            "previous_lock_id": prev,
            "script_md": script,
            "script_hash": script_hash,
            "revised_by": body.get("revised_by").and_then(Value::as_str).unwrap_or("user"),
            "revision_note": body.get("note").and_then(Value::as_str).unwrap_or(""),
        }),
    )?;
    Ok(json!({
        "lock_ref": artifact_ref(&series_id, "novel.locked_script", &lock_id),
    }))
}

pub fn write_season(body: &Value) -> Result<Value, String> {
    let series_id = required(body, "series_id")?;
    let season = body
        .get("season_number")
        .and_then(Value::as_i64)
        .unwrap_or(1);
    let writes = body
        .get("writes")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let confirm_replace = body
        .get("confirm_replace")
        .and_then(Value::as_bool)
        .unwrap_or(false);
    let mut episodes = Vec::new();
    for write in writes {
        let lock_id = write
            .get("locked_script_id")
            .and_then(Value::as_str)
            .unwrap_or("");
        let locked = read_json(&adaptation_path(&series_id, "locked-scripts", lock_id))?;
        let script = locked
            .pointer("/body/script_md")
            .and_then(Value::as_str)
            .unwrap_or("");
        let title = write.get("title").and_then(Value::as_str).unwrap_or("");
        if let Some(replace_id) = write.get("replace_episode_id").and_then(Value::as_str) {
            if !confirm_replace {
                return Err("replacing an episode script requires confirm_replace".into());
            }
            crate::library::update_episode(
                replace_id,
                None,
                Some(json!({ "script_text": script })),
            )?;
            let file = crate::library::find_episode(replace_id)?
                .ok_or_else(|| "episode not found".to_string())?;
            episodes.push(crate::library::episode_detail(&file));
            continue;
        }
        let created = crate::library::create_series_episode(&series_id, title, season)?;
        let episode_id = created
            .pointer("/episode/id")
            .and_then(Value::as_str)
            .unwrap_or("");
        crate::library::update_episode(episode_id, None, Some(json!({ "script_text": script })))?;
        episodes.push(created.get("membership").cloned().unwrap_or(created));
    }
    Ok(json!({ "episodes": episodes }))
}

pub fn load_adaptation_artifact(
    series_id: &str,
    kind: &str,
    artifact_id: &str,
) -> Result<Value, String> {
    let folder = match kind {
        "novel.source" | "novel_source" => "sources",
        "novel.chapter" => "chapters",
        "novel.paragraph" => "paragraphs",
        "novel.bible" | "source_bible" => "bibles",
        "novel.plan" | "adaptation_plan" => "plans",
        "novel.candidate" | "script_candidate" => "candidates",
        "novel.locked_script" | "locked_script" => "locked-scripts",
        other => other,
    };
    let path = adaptation_path(series_id, folder, artifact_id);
    if path.exists() {
        return read_json(&path);
    }
    Err(format!("artifact {kind}/{artifact_id} not found"))
}

fn kind_dir(kind: &str) -> &str {
    match kind {
        "novel_source" => "sources",
        "source_bible" => "bibles",
        "adaptation_plan" => "plans",
        "script_candidate" => "candidates",
        "locked_script" => "locked-scripts",
        other => other,
    }
}

fn read_dir_json(dir: &std::path::Path) -> Vec<Value> {
    let Ok(entries) = fs::read_dir(dir) else {
        return Vec::new();
    };
    let mut out = Vec::new();
    for entry in entries.flatten() {
        if entry.path().extension().and_then(|ext| ext.to_str()) != Some("json") {
            continue;
        }
        if entry
            .path()
            .file_name()
            .and_then(|name| name.to_str())
            .unwrap_or("")
            .contains(".aggregate.")
        {
            continue;
        }
        if let Ok(row) = read_json(&entry.path()) {
            out.push(row);
        }
    }
    out
}

fn read_kind_dir(dir: &std::path::Path, kind: &str) -> Vec<Value> {
    let Ok(entries) = fs::read_dir(dir) else {
        return Vec::new();
    };
    let mut aggregates = Vec::new();
    let mut envelopes = Vec::new();
    for entry in entries.flatten() {
        let name = entry.file_name().to_string_lossy().to_string();
        if !name.ends_with(".json") {
            continue;
        }
        let Ok(row) = read_json(&entry.path()) else {
            continue;
        };
        if name.ends_with(".aggregate.json") {
            if row.get("kind").and_then(Value::as_str) == Some(kind) {
                aggregates.push(row);
            }
            continue;
        }
        let row_kind = row.get("kind").and_then(Value::as_str).unwrap_or("");
        if row_kind.is_empty()
            || row_kind == kind
            || row_kind.ends_with(kind)
            || row.get("artifact_id").is_some()
        {
            envelopes.push(row);
        }
    }
    if !aggregates.is_empty() {
        aggregates
    } else {
        envelopes
    }
}

fn decorate_source(series_id: &str, row: Value) -> Value {
    let id = row
        .get("id")
        .or_else(|| row.get("artifact_id"))
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    json!({
        "id": id,
        "kind": "novel_source",
        "series_id": series_id,
        "status": "ready",
        "updated_at": row.get("created_at").cloned().unwrap_or(json!("")),
        "state": {
            "source_ref": artifact_ref(series_id, "novel.source", &id),
            "title": row.pointer("/body/title").cloned().unwrap_or(json!("")),
        },
        "body": row.get("body").cloned().unwrap_or(row),
    })
}

fn decorate_aggregate(series_id: &str, kind: &str, row: Value) -> Value {
    if row.get("state").is_some() && row.get("id").is_some() {
        return row;
    }
    let id = row
        .get("id")
        .or_else(|| row.get("artifact_id"))
        .and_then(Value::as_str)
        .unwrap_or("")
        .to_string();
    let ref_key = match kind {
        "novel_source" => "source_ref",
        "source_bible" => "bible_ref",
        "adaptation_plan" => "plan_ref",
        "script_candidate" => "candidate_ref",
        _ => "lock_ref",
    };
    let artifact_kind = match kind {
        "novel_source" => "novel.source",
        "source_bible" => "novel.bible",
        "adaptation_plan" => "novel.plan",
        "script_candidate" => "novel.candidate",
        _ => "novel.locked_script",
    };
    json!({
        "id": id,
        "kind": kind,
        "series_id": series_id,
        "status": "ready",
        "updated_at": row.get("created_at").cloned().unwrap_or(json!("")),
        "state": {
            ref_key: artifact_ref(series_id, artifact_kind, &id),
            "candidate_id": row.pointer("/body/candidate_id").cloned().unwrap_or(json!("")),
        },
        "body": row.get("body").cloned().unwrap_or(json!({})),
    })
}

fn split_chapters(text: &str) -> Vec<Value> {
    let lines: Vec<&str> = text.split('\n').collect();
    let mut markers = Vec::new();
    for (index, line) in lines.iter().enumerate() {
        let trimmed = line.trim();
        if trimmed.starts_with('第')
            && (trimmed.contains('章') || trimmed.contains('回') || trimmed.contains('节'))
            || trimmed.to_ascii_lowercase().starts_with("chapter ")
        {
            markers.push((index, trimmed.to_string()));
        }
    }
    if markers.is_empty() {
        return vec![json!({
            "order": 1,
            "title": "全文",
            "start_line": 1,
            "end_line": lines.len(),
            "text": text,
        })];
    }
    let mut out = Vec::new();
    for (i, (line, title)) in markers.iter().enumerate() {
        let end = markers.get(i + 1).map(|row| row.0).unwrap_or(lines.len());
        let start = if i == 0 { 0 } else { *line };
        let body = lines[start..end].join("\n").trim().to_string();
        if body.is_empty() {
            continue;
        }
        out.push(json!({
            "order": out.len() + 1,
            "title": title,
            "start_line": start + 1,
            "end_line": end,
            "text": body,
        }));
    }
    out
}

fn split_paragraphs(text: &str) -> Vec<String> {
    text.split("\n\n")
        .map(str::trim)
        .filter(|part| !part.is_empty())
        .map(str::to_string)
        .collect()
}

fn write_envelope(
    series_id: &str,
    folder: &str,
    kind: &str,
    id: &str,
    body: Value,
) -> Result<(), String> {
    write_json(
        &adaptation_path(series_id, folder, id),
        &json!({
            "kind": kind,
            "artifact_id": id,
            "producer": {},
            "created_at": now_rfc3339(),
            "body": body,
        }),
    )
}

fn write_aggregate(
    series_id: &str,
    folder: &str,
    kind: &str,
    id: &str,
    state: Value,
) -> Result<(), String> {
    write_json(
        &adaptation_path(series_id, folder, &format!("{id}.aggregate")),
        &json!({
            "id": id,
            "kind": kind,
            "series_id": series_id,
            "status": "ready",
            "updated_at": now_rfc3339(),
            "state": state,
        }),
    )
}

fn adaptation_path(series_id: &str, folder: &str, id: &str) -> std::path::PathBuf {
    library_root()
        .join("series")
        .join(series_id)
        .join("adaptation")
        .join(folder)
        .join(format!("{id}.json"))
}

fn artifact_ref(series_id: &str, kind: &str, artifact_id: &str) -> Value {
    json!({
        "kind": kind,
        "series_id": series_id,
        "artifact_id": artifact_id,
    })
}

fn required(body: &Value, key: &str) -> Result<String, String> {
    let value = body.get(key).and_then(Value::as_str).unwrap_or("").trim();
    if value.is_empty() {
        Err(format!("{key} required"))
    } else {
        Ok(value.to_string())
    }
}
