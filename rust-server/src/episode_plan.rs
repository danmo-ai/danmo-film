//! How an episode's running time divides over its scenes and beats, worked out
//! from the script so each scene can be authored on its own.

use std::collections::BTreeMap;

use serde_json::Value;

/// Running time one direction call covers; a longer scene is split by beats.
const PART_SEC: f64 = 60.0;
/// A leftover shorter than this joins the part before it.
const PART_MIN_SEC: f64 = 20.0;
/// Estimated spacing the story keeps, inside the 30s the shots are held to.
const PLANNED_TURN_GAP_SEC: f64 = 27.0;
/// A line that is not spoken still takes screen time.
const LINE_MIN_SEC: f64 = 1.5;

fn text<'a>(value: &'a Value, key: &str) -> &'a str {
    value.get(key).and_then(Value::as_str).unwrap_or("")
}

fn line_range(value: &Value) -> (usize, usize) {
    let line = |key: &str| value.get(key).and_then(Value::as_u64).unwrap_or(0) as usize;
    (line("source_start_line"), line("source_end_line"))
}

pub struct Plan {
    /// Screen time weight of each script line; headings and blank lines are 0.
    weights: Vec<f64>,
    /// `(scene_id, seconds)` in episode order.
    scenes: Vec<(String, f64)>,
}

#[derive(Debug, Clone)]
pub struct Beat {
    pub id: String,
    pub kind: String,
    pub lines: (usize, usize),
    pub seconds: f64,
}

/// A contiguous run of one scene's beats, authored by one direction call.
#[derive(Debug, Clone)]
pub struct Part {
    pub scene_id: String,
    /// Place of this part inside its scene, from 0.
    pub index: usize,
    pub beats: Vec<Beat>,
}

impl Part {
    pub fn seconds(&self) -> f64 {
        self.beats.iter().map(|beat| beat.seconds).sum()
    }
}

impl Plan {
    pub fn new(script: &str, pipeline: &Value) -> Self {
        let rate = crate::speech::pipeline_rate(pipeline);
        let mut weights = script
            .split('\n')
            .map(|line| {
                if line.trim().is_empty() {
                    0.0
                } else {
                    (crate::speech::line_seconds(line, rate) + crate::speech::LINE_GAP_SEC)
                        .max(LINE_MIN_SEC)
                }
            })
            .collect::<Vec<_>>();
        let index = pipeline
            .get("scene_index")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        for scene in &index {
            let (start, _) = line_range(scene);
            if !text(scene, "heading").is_empty() && (1..=weights.len()).contains(&start) {
                weights[start - 1] = 0.0;
            }
        }
        let weighed = index
            .iter()
            .map(|scene| {
                let weight = sum(&weights, line_range(scene)).max(LINE_MIN_SEC);
                (text(scene, "scene_id").to_string(), weight)
            })
            .collect::<Vec<_>>();
        let total: f64 = weighed.iter().map(|(_, weight)| weight).sum();
        let target = pipeline
            .get("target_duration_sec")
            .and_then(Value::as_f64)
            .unwrap_or(total);
        let scenes = weighed
            .into_iter()
            .map(|(id, weight)| (id, target * weight / total))
            .collect();
        Self { weights, scenes }
    }

    pub fn scene_seconds(&self, scene_id: &str) -> f64 {
        self.scenes
            .iter()
            .find(|(id, _)| id == scene_id)
            .map_or(0.0, |(_, seconds)| *seconds)
    }

    /// The scene's story beats with their share of its time.
    pub fn beats(&self, pipeline: &Value, scene_id: &str) -> Vec<Beat> {
        let rows = pipeline
            .pointer(&format!("/scene_artifacts/{scene_id}/analysis/beats"))
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        let weighed = rows
            .iter()
            .map(|beat| {
                let lines = line_range(beat);
                (beat, lines, sum(&self.weights, lines).max(LINE_MIN_SEC))
            })
            .collect::<Vec<_>>();
        let total: f64 = weighed.iter().map(|(_, _, weight)| weight).sum();
        let seconds = self.scene_seconds(scene_id);
        weighed
            .into_iter()
            .map(|(beat, lines, weight)| Beat {
                id: text(beat, "beat_id").to_string(),
                kind: text(beat, "beat_type").to_string(),
                lines,
                seconds: seconds * weight / total,
            })
            .collect()
    }

    pub fn parts(&self, pipeline: &Value, scene_ids: &[String]) -> Vec<Part> {
        let mut parts = Vec::new();
        for scene_id in scene_ids {
            let mut groups: Vec<Vec<Beat>> = vec![Vec::new()];
            let mut length = 0.0;
            for beat in self.beats(pipeline, scene_id) {
                let full = length + beat.seconds > PART_SEC;
                if full && groups.last().is_some_and(|group| !group.is_empty()) {
                    groups.push(Vec::new());
                    length = 0.0;
                }
                length += beat.seconds;
                groups.last_mut().expect("one group").push(beat);
            }
            if groups.len() > 1 && length < PART_MIN_SEC {
                let rest = groups.pop().expect("more than one group");
                groups.last_mut().expect("one group").extend(rest);
            }
            parts.extend(
                groups
                    .into_iter()
                    .filter(|beats| !beats.is_empty())
                    .enumerate()
                    .map(|(index, beats)| Part {
                        scene_id: scene_id.clone(),
                        index,
                        beats,
                    }),
            );
        }
        parts
    }

    /// Stretches of the episode that look too long without a hook or turn beat,
    /// in story-gate finding form. Shot timing is not known yet, so these ask
    /// for a repair but cannot block.
    pub fn pacing_gaps(&self, pipeline: &Value) -> Vec<String> {
        let mut beats = Vec::new();
        for (scene_id, _) in &self.scenes {
            beats.extend(
                self.beats(pipeline, scene_id)
                    .into_iter()
                    .map(|beat| (scene_id.as_str(), beat)),
            );
        }
        let mut gaps = Vec::new();
        let mut since = 0.0;
        let mut clock = 0.0;
        let mut open = Vec::<(&str, String)>::new();
        let mut close = |since: f64, until: f64, open: &[(&str, String)]| {
            if until - since <= PLANNED_TURN_GAP_SEC || open.is_empty() {
                return;
            }
            let mut by_scene = BTreeMap::<&str, Vec<&str>>::new();
            for (scene, beat) in open {
                by_scene.entry(scene).or_default().push(beat);
            }
            let listed = by_scene
                .values()
                .flatten()
                .copied()
                .collect::<Vec<_>>()
                .join(", ");
            gaps.push(format!(
                "story pacing from {since:.0}s: about {:.0}s pass without a hook or turn beat, through {listed} (expected: a hook or turn at least every 30s; change the beat_type of one of the middle beats to turn, or split a long beat)",
                until - since
            ));
        };
        for (scene_id, beat) in beats {
            if beat.kind == "hook" || beat.kind == "turn" {
                close(since, clock, &open);
                since = clock;
                open.clear();
            }
            open.push((scene_id, beat.id.clone()));
            clock += beat.seconds;
        }
        close(since, clock, &open);
        gaps
    }
}

fn sum(weights: &[f64], (start, end): (usize, usize)) -> f64 {
    if start == 0 || end < start {
        return 0.0;
    }
    weights
        .iter()
        .take(end)
        .skip(start - 1)
        .copied()
        .sum::<f64>()
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn pipeline(kinds: [&str; 4]) -> Value {
        let beat = |id: &str, kind: &str, line: u64| json!({"beat_id": id, "beat_type": kind, "source_start_line": line, "source_end_line": line});
        json!({
            "target_duration_sec": 200,
            "scene_index": [
                {"scene_id": "S1", "heading": "内景 一", "source_start_line": 1, "source_end_line": 4},
                {"scene_id": "S2", "heading": "内景 二", "source_start_line": 5, "source_end_line": 6}
            ],
            "scene_artifacts": {
                "S1": {"analysis": {"beats": [beat("S1_B1", kinds[0], 2), beat("S1_B2", kinds[1], 3), beat("S1_B3", kinds[2], 4)]}},
                "S2": {"analysis": {"beats": [beat("S2_B1", kinds[3], 6)]}}
            }
        })
    }

    const SCRIPT: &str = "内景 一\n她推门。\n他抬头。\n灯灭了。\n内景 二\n两人对视。";

    #[test]
    fn time_is_shared_by_lines_and_long_scenes_are_split() {
        let work = pipeline(["hook", "setup", "setup", "turn"]);
        let plan = Plan::new(SCRIPT, &work);
        assert_eq!(plan.scene_seconds("S1"), 150.0);
        assert_eq!(plan.scene_seconds("S2"), 50.0);
        let parts = plan.parts(&work, &["S1".into(), "S2".into()]);
        let shape = parts
            .iter()
            .map(|part| (part.scene_id.as_str(), part.index, part.beats.len()))
            .collect::<Vec<_>>();
        assert_eq!(
            shape,
            [("S1", 0, 1), ("S1", 1, 1), ("S1", 2, 1), ("S2", 0, 1)]
        );
    }

    #[test]
    fn a_long_stretch_without_a_turn_is_reported_with_its_beats() {
        let flat = pipeline(["hook", "setup", "setup", "setup"]);
        let gaps = Plan::new(SCRIPT, &flat).pacing_gaps(&flat);
        assert_eq!(gaps.len(), 1);
        assert!(
            gaps[0].contains("S1_B2") && gaps[0].contains("S2_B1"),
            "{gaps:?}"
        );
        let mut short = pipeline(["hook", "turn", "turn", "turn"]);
        short["target_duration_sec"] = json!(80);
        assert!(Plan::new(SCRIPT, &short).pacing_gaps(&short).is_empty());
    }
}
