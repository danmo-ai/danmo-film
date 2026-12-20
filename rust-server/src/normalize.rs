use serde_json::{json, Value};

use crate::{llm, logs};

const SPLIT_SYSTEM: &str = r#"你是剧本场次划分助手。输入是带行号的剧本或小说原文。只输出严格 JSON：
{"scenes":[{"heading":"内景 茶室 夜","int_ext":"INT|EXT|I/E","location_text":"茶室","story_time":"夜","synopsis":"本场一句话内容","source_start_line":1,"source_end_line":6,"boundary_evidence":""}],"open_questions":["需要创作者确认的歧义"]}
规则：
- 只在真实转场时切分：地点改变、时间跳跃、人物进出导致的场面改变、明确的闪回或插叙。同一地点、同一时间的连续叙事永远保持一场。
- 行号区间必须连续、不重叠、按顺序覆盖第 1 行到最后一行。
- 绝不改写、增删或概括原文；你只输出行号、场头与证据。
- 第 1 场的 boundary_evidence 留空；之后每场必须给出 boundary_evidence：紧邻切点、能证明转场的原文原句。"#;

const SPLIT_REVIEW_SYSTEM: &str = r#"你是独立切场复核编辑。你不沿用首次切分者的结论。核对带行号原文与候选场界：无显式场头的连续叙事默认一整场；只有逐字原文证据支持的真实地点/时间/叙事时空转换才能新增一场。合并无证据或过细的边界，只输出与首次切分相同的严格 JSON scenes/open_questions 结构。行号区间仍须连续、完整、不改原文；第 1 场证据为空，其余每场证据必须紧邻切点。"#;

const REWRITE_SYSTEM: &str = r#"你是剧本整理与改写编辑。按用户指令整理或改写这份剧本。只输出严格 JSON：
{"script":"整理后的完整剧本","changes":["本次改动清单，逐条说明"],"open_questions":["需要创作者确认的问题"]}
规则：保留原对白原文；不要添加剧本没有的情节。"#;

pub async fn normalize_script(body: &Value) -> Result<Value, String> {
    let script = body
        .get("script_text")
        .and_then(Value::as_str)
        .unwrap_or("");
    if script.trim().chars().count() < 20 {
        return Err("script_text is too short".into());
    }
    let title = body.get("title").and_then(Value::as_str).unwrap_or("");
    let instruction = body
        .get("instruction")
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim();
    let model = body.get("model").and_then(Value::as_str).unwrap_or("");
    let mut text = script.to_string();
    let mut mode = "none";
    let mut used_llm = false;
    let mut changes = Vec::new();
    let mut open_questions = Vec::new();
    let mut dialogue_warnings = Vec::new();

    if !instruction.is_empty() {
        let user = format!("## 用户指令\n{instruction}\n\n## 剧本原文\n{text}");
        let data = logs::scoped(
            logs::Scope::operation("normalize"),
            llm::chat_json(REWRITE_SYSTEM, &user, model),
        )
        .await?;
        let rewritten = data
            .get("script")
            .and_then(Value::as_str)
            .unwrap_or("")
            .trim();
        if rewritten.is_empty() {
            return Err("rewrite returned an empty script".into());
        }
        dialogue_warnings = dialogue_drift(script, rewritten);
        text = rewritten.to_string();
        mode = "rewrite";
        used_llm = true;
        changes = string_list(data.get("changes"));
        open_questions = string_list(data.get("open_questions"));
    }

    let lines: Vec<&str> = text.lines().collect();
    if has_scene_headings(&lines) {
        return Ok(json!({
            "mode": mode,
            "script_text": text,
            "title": title,
            "used_llm": used_llm,
            "changes": changes,
            "open_questions": open_questions,
            "dialogue_warnings": dialogue_warnings,
        }));
    }

    let numbered = lines
        .iter()
        .enumerate()
        .map(|(index, line)| format!("{}|{line}", index + 1))
        .collect::<Vec<_>>()
        .join("\n");
    let user = format!("## 带行号的原文（共 {} 行）\n{numbered}", lines.len());
    let data = logs::scoped(
        logs::Scope::operation("normalize"),
        llm::chat_json(SPLIT_SYSTEM, &user, model),
    )
    .await?;
    let mut hints = validate_hints(
        &lines,
        data.get("scenes")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default(),
    )?;
    open_questions.extend(string_list(data.get("open_questions")));
    if hints.len() > 1 {
        let review_input = format!(
            "## 带行号原文\n{numbered}\n\n## 候选切场\n{}",
            serde_json::to_string(&json!({"scenes": hints})).map_err(|error| error.to_string())?
        );
        let reviewed = logs::scoped(
            logs::Scope::operation("normalize_review"),
            llm::chat_json(SPLIT_REVIEW_SYSTEM, &review_input, model),
        )
        .await?;
        hints = validate_hints(
            &lines,
            reviewed
                .get("scenes")
                .and_then(Value::as_array)
                .cloned()
                .unwrap_or_default(),
        )?;
        open_questions.extend(string_list(reviewed.get("open_questions")));
    }
    Ok(json!({
        "mode": "split",
        "script_text": text,
        "title": title,
        "used_llm": true,
        "changes": changes,
        "open_questions": open_questions,
        "dialogue_warnings": dialogue_warnings,
        "scene_hints": hints,
    }))
}

fn has_scene_headings(lines: &[&str]) -> bool {
    lines.iter().any(|line| {
        let trimmed = line.trim();
        let upper = trimmed.to_ascii_uppercase();
        upper.starts_with("INT")
            || upper.starts_with("EXT")
            || trimmed.starts_with("内景")
            || trimmed.starts_with("外景")
            || trimmed.contains("场 ")
            || trimmed.ends_with('场')
            || trimmed.contains("场.")
            || trimmed.contains("场、")
    })
}

pub fn validate_hints(lines: &[&str], rows: Vec<Value>) -> Result<Vec<Value>, String> {
    if rows.is_empty() {
        return Err("scene split returned no scenes".into());
    }
    let total = lines.len() as i64;
    let mut cursor = 1;
    let mut out = Vec::new();
    for (index, row) in rows.into_iter().enumerate() {
        let start = row
            .get("source_start_line")
            .and_then(Value::as_i64)
            .unwrap_or(0);
        let end = row
            .get("source_end_line")
            .and_then(Value::as_i64)
            .unwrap_or(0);
        if start != cursor {
            return Err(format!(
                "scene {} must start at line {cursor} (got {start}); coverage must be contiguous and complete",
                index + 1
            ));
        }
        if end < start || end > total {
            return Err(format!(
                "scene {} has an invalid line range {start}-{end}",
                index + 1
            ));
        }
        if index > 0 {
            let evidence = row
                .get("boundary_evidence")
                .and_then(Value::as_str)
                .unwrap_or("")
                .trim();
            if evidence.is_empty() {
                return Err(format!("scene {} is missing boundary_evidence", index + 1));
            }
            let window_start = (start - 2).max(1) as usize;
            let window_end = (start as usize).min(lines.len());
            let window = lines[window_start - 1..window_end].join("\n");
            if !window.contains(evidence) {
                return Err(format!(
                    "scene {} boundary_evidence is not in the source",
                    index + 1
                ));
            }
        }
        cursor = end + 1;
        out.push(row);
    }
    if cursor != total + 1 {
        return Err("scene split does not cover the last source line".into());
    }
    Ok(out)
}

fn dialogue_drift(before: &str, after: &str) -> Vec<String> {
    let mut warnings = Vec::new();
    for line in before.lines() {
        let trimmed = line.trim();
        if trimmed.contains('：') || trimmed.contains(':') {
            if let Some((_, spoken)) = trimmed.split_once('：').or_else(|| trimmed.split_once(':'))
            {
                let spoken = spoken.trim();
                if spoken.chars().count() >= 4 && !after.contains(spoken) {
                    warnings.push(spoken.to_string());
                }
            }
        }
    }
    warnings
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn boundary_evidence_must_be_next_to_the_cut() {
        let lines = vec!["甲在家。", "甲出门。", "外景 街道", "路人经过。"];
        let hints = vec![
            json!({"heading":"内景 家","source_start_line":1,"source_end_line":2,"boundary_evidence":""}),
            json!({"heading":"外景 街道","source_start_line":3,"source_end_line":4,"boundary_evidence":"路人经过。"}),
        ];
        assert!(validate_hints(&lines, hints).is_err());
    }
}

fn string_list(value: Option<&Value>) -> Vec<String> {
    value
        .and_then(Value::as_array)
        .map(|rows| {
            rows.iter()
                .filter_map(Value::as_str)
                .map(str::to_string)
                .collect()
        })
        .unwrap_or_default()
}
