//! Repairs to model-written shot prose before it is saved. The text reaches the
//! video model verbatim, so registry ids and doubled negatives must not survive.

use serde_json::Value;

struct Name {
    id: String,
    name: String,
    /// Set for a character look: what to call it when the owner is already named.
    look: Option<String>,
}

/// Registry ids and what each one is called on screen, longest id first.
pub struct Names(Vec<Name>);

fn text<'a>(row: &'a Value, key: &str) -> &'a str {
    row.get(key).and_then(Value::as_str).unwrap_or("").trim()
}

fn rows<'a>(owner: &'a Value, key: &str) -> impl Iterator<Item = &'a Value> {
    owner
        .get(key)
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
}

impl Names {
    pub fn from_pipeline(pipeline: &Value) -> Self {
        let registry = pipeline.get("entity_registry").cloned().unwrap_or_default();
        let mut names = Vec::new();
        for (collection, id_key) in [
            ("characters", "character_id"),
            ("locations", "location_id"),
            ("props", "prop_id"),
        ] {
            for row in rows(&registry, collection) {
                let name = text(row, "name");
                let mut push = |id: &str, look: Option<String>| {
                    if !id.is_empty() && !name.is_empty() && id != name {
                        names.push(Name {
                            id: id.to_string(),
                            name: name.to_string(),
                            look,
                        });
                    }
                };
                push(text(row, id_key), None);
                push(text(row, "id"), None);
                for look in rows(row, "looks") {
                    let label = Some(text(look, "label"))
                        .filter(|label| !label.is_empty())
                        .unwrap_or("造型");
                    push(text(look, "look_id"), Some(label.to_string()));
                    push(text(look, "id"), Some(label.to_string()));
                }
            }
        }
        names.sort_by(|a, b| b.id.len().cmp(&a.id.len()).then(a.id.cmp(&b.id)));
        names.dedup_by(|a, b| a.id == b.id);
        Self(names)
    }

    /// Replaces each registry id with its name. A bracketed id that only
    /// annotates the words before it is dropped with its brackets.
    pub fn replace_ids(&self, source: &str) -> String {
        let mut out = source.to_string();
        for entry in &self.0 {
            let mut from = 0;
            while let Some(found) = out[from..].find(&entry.id) {
                let start = from + found;
                let end = start + entry.id.len();
                let joins = |ch: char| ch.is_ascii_alphanumeric() || ch == '_';
                if out[..start].chars().next_back().is_some_and(joins)
                    || out[end..].chars().next().is_some_and(joins)
                {
                    from = end;
                    continue;
                }
                let (range, replacement) = entry.replacement(&out, start, end);
                from = range.start + replacement.len();
                out.replace_range(range, &replacement);
            }
        }
        out
    }
}

impl Name {
    fn replacement(
        &self,
        source: &str,
        start: usize,
        end: usize,
    ) -> (std::ops::Range<usize>, String) {
        let open = source[..start].chars().next_back();
        let close = source[end..].chars().next();
        let bracketed = matches!(
            (open, close),
            (Some('（'), Some('）'))
                | (Some('('), Some(')'))
                | (Some('['), Some(']'))
                | (Some('【'), Some('】'))
        );
        if let (true, Some(open), Some(close)) = (bracketed, open, close) {
            let range = start - open.len_utf8()..end + close.len_utf8();
            let annotates = source[..range.start]
                .chars()
                .next_back()
                .is_some_and(char::is_alphanumeric);
            let replacement = if annotates { "" } else { &self.name };
            return (range, replacement.to_string());
        }
        let before = source[..start].trim_end();
        let named = before
            .strip_suffix('的')
            .unwrap_or(before)
            .ends_with(&self.name);
        let replacement = match (&self.look, named) {
            (Some(look), true) => look.clone(),
            (None, true) if before.ends_with(&self.name) => String::new(),
            _ => self.name.clone(),
        };
        (start..end, replacement)
    }
}

const LEADING_NEGATORS: &[&str] = &[
    "不要出现",
    "不要让",
    "不要有",
    "不能出现",
    "不能有",
    "不得出现",
    "避免出现",
    "禁止出现",
    "严禁出现",
    "请勿出现",
    "切勿出现",
    "不出现",
    "不要",
    "不能",
    "不得",
    "避免",
    "禁止",
    "严禁",
    "请勿",
    "切勿",
    "别让",
    "勿",
];

/// A negative prompt lists what must not appear; the field itself negates, so
/// "不要起身" would ask for the opposite.
pub fn negative_list(source: &str) -> String {
    let mut items: Vec<String> = Vec::new();
    for raw in source.split(['，', ',', '、', '；', ';', '。', '\n']) {
        let mut item = raw.trim();
        while let Some(rest) = LEADING_NEGATORS
            .iter()
            .find_map(|word| item.strip_prefix(word))
        {
            item = rest.trim_start();
        }
        let item = item.replace("不要", "");
        if !item.is_empty() && !items.contains(&item) {
            items.push(item);
        }
    }
    items.join("，")
}

/// Cleans the execution fields of one shot.
pub fn clean(shot: &mut Value, names: &Names) {
    for field in [
        "start_visual",
        "end_visual",
        "video_prompt",
        "audio_prompt",
        "negative_prompt",
        "composition",
    ] {
        let Some(source) = shot.get(field).and_then(Value::as_str) else {
            continue;
        };
        let mut cleaned = names.replace_ids(source);
        if field == "negative_prompt" {
            cleaned = negative_list(&cleaned);
        }
        shot[field] = Value::String(cleaned);
    }
    let performance = shot.get_mut("performance").and_then(Value::as_array_mut);
    for row in performance.into_iter().flatten() {
        for key in ["action", "emotion", "subtext"] {
            if let Some(source) = row.get(key).and_then(Value::as_str) {
                row[key] = Value::String(names.replace_ids(source));
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn names() -> Names {
        Names::from_pipeline(&json!({"entity_registry": {
            "characters": [{"character_id": "CHR_LIN", "name": "林夏", "looks": [
                {"look_id": "CLK_LIN_HOME", "label": "居家装"}
            ]}],
            "props": [
                {"prop_id": "PRP_BOWL", "name": "碗"},
                {"prop_id": "PRP_BOWLS", "name": "两只碗"}
            ]
        }}))
    }

    #[test]
    fn ids_become_names() {
        let names = names();
        for (source, expected) in [
            ("林夏（CLK_LIN_HOME）低头", "林夏低头"),
            ("CLK_LIN_HOME坐在桌边", "林夏坐在桌边"),
            ("林夏的CLK_LIN_HOME袖口", "林夏的居家装袖口"),
            ("CHR_LIN推开PRP_BOWLS", "林夏推开两只碗"),
            (
                "桌上的碗(PRP_BOWL)，（PRP_BOWL）冒热气",
                "桌上的碗，碗冒热气",
            ),
            ("型号XPRP_BOWL_2保持原样", "型号XPRP_BOWL_2保持原样"),
        ] {
            assert_eq!(names.replace_ids(source), expected, "{source}");
        }
    }

    #[test]
    fn negatives_are_listed_not_commanded() {
        assert_eq!(
            negative_list("不要让林夏起身，禁止出现字幕；画面中不要有水印、字幕。别人入画"),
            "林夏起身，字幕，画面中有水印，别人入画"
        );
        assert_eq!(negative_list("画面文字，无人机"), "画面文字，无人机");
    }

    #[test]
    fn every_prose_field_of_a_shot_is_cleaned() {
        let mut shot = json!({
            "shot_id": "A",
            "video_prompt": "CHR_LIN放下PRP_BOWL",
            "negative_prompt": "不要出现PRP_BOWLS",
            "performance": [{"character_id": "CHR_LIN", "action": "CHR_LIN抬头"}]
        });
        clean(&mut shot, &names());
        assert_eq!(shot["video_prompt"], "林夏放下碗");
        assert_eq!(shot["negative_prompt"], "两只碗");
        assert_eq!(shot["performance"][0]["action"], "林夏抬头");
        assert_eq!(shot["performance"][0]["character_id"], "CHR_LIN");
    }
}
