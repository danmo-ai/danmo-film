use std::{
    fs,
    path::{Path, PathBuf},
};

use serde::{Deserialize, Serialize};
use serde_json::Value;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ArtifactTemplate {
    pub template_id: String,
    pub template_version: String,
    pub path: String,
    #[serde(default)]
    pub inputs: Vec<String>,
    #[serde(default)]
    pub ownership: Value,
    #[serde(default)]
    pub gate_rules: Vec<String>,
    #[serde(default)]
    pub scaffold: Value,
}

pub fn template_source() -> PathBuf {
    PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../docs/template-schema.md")
}

pub fn read_template_source(path: &Path) -> Result<String, String> {
    fs::read_to_string(path).map_err(|error| format!("{}: {error}", path.display()))
}

pub fn list_templates(path: &Path) -> Result<Vec<ArtifactTemplate>, String> {
    let markdown = read_template_source(path)?;
    parse_templates(&markdown)
}

pub fn load_template_by_id(path: &Path, template_id: &str) -> Result<ArtifactTemplate, String> {
    list_templates(path)?
        .into_iter()
        .find(|template| template.template_id == template_id)
        .ok_or_else(|| format!("unknown template {template_id}"))
}

pub fn parse_templates(markdown: &str) -> Result<Vec<ArtifactTemplate>, String> {
    let mut out = Vec::new();
    let mut rest = markdown;
    while let Some(start) = rest.find("```yaml") {
        let after = &rest[start + "```yaml".len()..];
        let end = after
            .find("```")
            .ok_or_else(|| "unclosed yaml fence in template schema".to_string())?;
        let block = after[..end].trim();
        rest = &after[end + 3..];
        if !block.lines().any(|line| line.starts_with("template_id:")) {
            continue;
        }
        let value: Value = serde_yaml::from_str(block).map_err(|error| error.to_string())?;
        let template: ArtifactTemplate =
            serde_json::from_value(value).map_err(|error| error.to_string())?;
        if out
            .iter()
            .any(|existing: &ArtifactTemplate| existing.template_id == template.template_id)
        {
            return Err(format!("duplicate template {}", template.template_id));
        }
        out.push(template);
    }
    if out.is_empty() {
        return Err("template schema contains no yaml templates".into());
    }
    out.sort_by(|a, b| a.template_id.cmp(&b.template_id));
    Ok(out)
}

pub fn instantiate(template: &ArtifactTemplate, replacements: &Value) -> Value {
    let mut scaffold = template.scaffold.clone();
    apply_replacements(&mut scaffold, replacements);
    scaffold
}

fn apply_replacements(value: &mut Value, replacements: &Value) {
    match value {
        Value::String(text) => {
            if let Some(map) = replacements.as_object() {
                let mut next = text.clone();
                for (key, replacement) in map {
                    if let Some(as_str) = replacement.as_str() {
                        next = next.replace(&format!("{{{{{key}}}}}"), as_str);
                    }
                }
                *text = next;
            }
        }
        Value::Array(items) => {
            for item in items {
                apply_replacements(item, replacements);
            }
        }
        Value::Object(map) => {
            for item in map.values_mut() {
                apply_replacements(item, replacements);
            }
        }
        _ => {}
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn schema_is_the_only_template_source() {
        let templates = list_templates(&template_source()).expect("parse template schema");
        let ids: Vec<_> = templates
            .iter()
            .map(|template| template.template_id.as_str())
            .collect();
        assert!(ids.contains(&"film.story.story_map"));
        assert!(ids.contains(&"film.story.character"));
        assert!(ids.contains(&"film.direction.shot"));
        assert!(ids.contains(&"film.story.scene_analysis"));
        assert!(!ids.contains(&"film.direction.package"));
        assert!(!ids.contains(&"film.previz.validation"));
        let source = std::fs::read_to_string(template_source()).expect("template source");
        assert!(!source.contains("computed"));
        assert!(!source.contains("pipeline.json："));
        assert!(!source.contains("records/"));
        let shot = templates
            .iter()
            .find(|template| template.template_id == "film.direction.shot")
            .unwrap();
        assert_eq!(
            shot.path,
            "artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/shots/{{shot_id}}/shot.json"
        );
        assert!(shot.scaffold.get("spatial").is_none());
        assert!(shot.scaffold.get("input_manifest_hash").is_none());
        assert!(shot.scaffold.get("shot_id").is_none());
        assert!(shot.scaffold.get("dialogue_lines").is_some());
        assert!(shot.scaffold.get("prop_ids").is_some());
        assert_eq!(shot.scaffold["dialogue_lines"][0]["kind"], "dialogue");
        assert!(shot.scaffold.get("video_prompt").is_some());
        assert!(shot
            .scaffold
            .pointer("/spatial_intent/exit_marks")
            .is_some());
        let prop = templates
            .iter()
            .find(|template| template.template_id == "film.story.prop")
            .unwrap();
        assert!(prop.scaffold.get("decision").is_some());
        assert!(prop.scaffold.get("existing_prop_id").is_some());
        assert!(prop.scaffold.get("body").is_some());
        for id in ["film.story.character_look", "film.story.location_look"] {
            let look = templates
                .iter()
                .find(|template| template.template_id == id)
                .unwrap();
            assert!(look.scaffold.get("existing_look_id").is_some());
        }
    }
}
