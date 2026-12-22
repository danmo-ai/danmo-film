use std::collections::{BTreeMap, BTreeSet};

use serde_json::{json, Value};

use crate::gate::{GateFinding, RepairTicket};

/// Measurable editing grammar behind a director profile. The prose preset
/// tells the model the intent; these numbers are what `lint_craft` checks.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct DirectorGrammar {
    pub asl_min: f64,
    pub asl_max: f64,
    /// Share of shots at medium_close or tighter (inserts included).
    pub tight_share_min: f64,
    /// Open every new location with an extreme_wide, wide or empty view.
    pub establish_scenes: bool,
}

pub fn director_grammar(profile: &str) -> DirectorGrammar {
    let (asl_min, asl_max, tight_share_min, establish_scenes) = match profile {
        "hook_fast" => (2.0, 3.5, 0.35, false),
        "emotional_close" => (3.5, 7.0, 0.45, true),
        "action_clean" => (2.0, 4.0, 0.2, true),
        "noir_tension" => (3.0, 6.0, 0.35, false),
        "slice_of_life" => (4.0, 8.0, 0.15, true),
        _ => (2.5, 5.0, 0.3, true),
    };
    DirectorGrammar {
        asl_min,
        asl_max,
        tight_share_min,
        establish_scenes,
    }
}

pub fn director_grammar_prompt(profile: &str) -> String {
    let grammar = director_grammar(profile);
    let establish = if grammar.establish_scenes {
        "open each new location with an extreme_wide, wide or empty establishing view"
    } else {
        "a scene may open close and withhold geography, but give the space a wide view before its first turn"
    };
    format!(
        "Editing grammar: average shot length {:.1}-{:.1}s; at least {:.0}% of shots medium_close or tighter; {establish}; land every hook, turn and reveal on medium_close or tighter, an insert, or a push_in; cover the listener's reaction in dialogue scenes; never cut between two shots of the same subject at the same size from the same station.",
        grammar.asl_min,
        grammar.asl_max,
        grammar.tight_share_min * 100.0
    )
}

const TIGHT_SIZES: &[&str] = &["medium_close", "close", "extreme_close", "insert"];
const ESTABLISHING_SIZES: &[&str] = &["extreme_wide", "wide", "empty"];

#[derive(Debug, Clone)]
pub struct CraftReport {
    pub findings: Vec<GateFinding>,
    pub checks: usize,
}

impl CraftReport {
    /// Share of craft checks that passed, 0-100.
    pub fn score(&self) -> f64 {
        if self.checks == 0 {
            return 100.0;
        }
        let failed = self.findings.len().min(self.checks);
        ((self.checks - failed) as f64 / self.checks as f64 * 100.0).round()
    }

    pub fn to_json(&self) -> Value {
        json!({
            "score": self.score(),
            "checks": self.checks,
            "findings": self.findings,
        })
    }
}

/// Non-blocking director craft checks over the shot list. `execution` adds
/// the checks for fields the execution pass owns.
pub fn lint_craft(pipeline: &Value, execution: bool) -> CraftReport {
    let profile = pipeline
        .pointer("/story_map/director_profile_id")
        .and_then(Value::as_str)
        .unwrap_or("default");
    let grammar = director_grammar(profile);
    let shots = pipeline
        .get("shot_list")
        .and_then(Value::as_array)
        .cloned()
        .unwrap_or_default();
    let mut report = CraftReport {
        findings: Vec::new(),
        checks: 0,
    };
    if shots.is_empty() {
        return report;
    }
    check_rhythm(&shots, &grammar, &mut report);
    check_scene_openings(&shots, &grammar, &mut report);
    check_dramatic_beats(pipeline, &shots, &mut report);
    check_jump_cuts(&shots, &mut report);
    check_scene_variety(&shots, &mut report);
    check_dialogue_reactions(&shots, &mut report);
    check_camera_angles(&shots, &mut report);
    check_thirty_degrees(&shots, &mut report);
    check_line_of_action(&shots, &mut report);
    check_reverse_pairs(&shots, &mut report);
    check_generation_risks(&shots, execution, &mut report);
    check_staging(pipeline, &shots, &mut report);
    if execution {
        check_performance(&shots, &mut report);
    }
    report
}

fn check_rhythm(shots: &[Value], grammar: &DirectorGrammar, report: &mut CraftReport) {
    let total: f64 = shots.iter().map(duration).sum();
    let asl = total / shots.len() as f64;
    report.checks += 1;
    if asl < grammar.asl_min || asl > grammar.asl_max {
        report.push(
            "craft.asl",
            "shot_list",
            format!(
                "average shot length is {asl:.1}s, outside the profile range {:.1}-{:.1}s",
                grammar.asl_min, grammar.asl_max
            ),
            "split long takes or merge fragments to match the profile rhythm".into(),
        );
    }
    let tight = shots
        .iter()
        .filter(|shot| TIGHT_SIZES.contains(&size(shot)))
        .count();
    let share = tight as f64 / shots.len() as f64;
    report.checks += 1;
    if share + 1e-9 < grammar.tight_share_min {
        report.push(
            "craft.tight_share",
            "shot_list",
            format!(
                "{:.0}% of shots are medium_close or tighter; the profile asks for at least {:.0}%",
                share * 100.0,
                grammar.tight_share_min * 100.0
            ),
            "move emotional and reveal moments closer to the face or the object".into(),
        );
    }
}

fn check_scene_openings(shots: &[Value], grammar: &DirectorGrammar, report: &mut CraftReport) {
    if !grammar.establish_scenes {
        return;
    }
    let mut seen_locations = BTreeSet::new();
    let mut previous_scene = String::new();
    for (index, shot) in shots.iter().enumerate() {
        let scene = text(shot, "scene_id");
        if scene == previous_scene {
            continue;
        }
        previous_scene = scene.clone();
        let space = shot
            .pointer("/spatial_intent/space_id")
            .and_then(Value::as_str)
            .unwrap_or(&scene)
            .to_string();
        if !seen_locations.insert(space) {
            continue;
        }
        report.checks += 1;
        if !ESTABLISHING_SIZES.contains(&size(shot)) {
            report.push(
                "craft.establishing",
                &format!("shot_list[{index}].shot_size"),
                format!(
                    "scene {scene} opens a new space on {} without an establishing view",
                    size(shot)
                ),
                "open the new space with an extreme_wide, wide or empty shot".into(),
            );
        }
    }
}

fn check_dramatic_beats(pipeline: &Value, shots: &[Value], report: &mut CraftReport) {
    let mut beat_types = BTreeMap::new();
    if let Some(scenes) = pipeline.get("scene_artifacts").and_then(Value::as_object) {
        for artifact in scenes.values() {
            for beat in artifact
                .pointer("/analysis/beats")
                .and_then(Value::as_array)
                .into_iter()
                .flatten()
            {
                beat_types.insert(text(beat, "beat_id"), text(beat, "beat_type"));
            }
        }
    }
    for (beat_id, beat_type) in &beat_types {
        if !matches!(beat_type.as_str(), "hook" | "turn" | "reveal") {
            continue;
        }
        let covering: Vec<&Value> = shots
            .iter()
            .filter(|shot| {
                shot.get("source_beat_ids")
                    .and_then(Value::as_array)
                    .is_some_and(|ids| ids.iter().any(|id| id.as_str() == Some(beat_id)))
            })
            .collect();
        if covering.is_empty() {
            continue;
        }
        report.checks += 1;
        let emphasized = covering.iter().any(|shot| {
            TIGHT_SIZES.contains(&size(shot)) || text(shot, "camera_move") == "push_in"
        });
        if !emphasized {
            report.push(
                "craft.dramatic_emphasis",
                &format!("beat {beat_id}"),
                format!("{beat_type} beat {beat_id} is only covered at wide or medium size"),
                "land the beat on medium_close or tighter, an insert, or a push_in".into(),
            );
        }
    }
}

fn check_jump_cuts(shots: &[Value], report: &mut CraftReport) {
    for (index, pair) in shots.windows(2).enumerate() {
        let (previous, next) = (&pair[0], &pair[1]);
        if text(previous, "scene_id") != text(next, "scene_id") {
            continue;
        }
        report.checks += 1;
        let kind = next
            .pointer("/transition_in/kind")
            .and_then(Value::as_str)
            .unwrap_or("hard_cut");
        let same_station = station(previous) != "" && station(previous) == station(next);
        if kind == "hard_cut"
            && size(previous) == size(next)
            && same_station
            && cast(previous) == cast(next)
        {
            report.push(
                "craft.jump_cut",
                &format!("shot_list[{}]", index + 1),
                format!(
                    "{} cuts to the same subject at the same size from the same station",
                    text(next, "shot_id")
                ),
                "change the size or the station by a clear step, or merge the two shots into one take".into(),
            );
        }
    }
}

fn check_scene_variety(shots: &[Value], report: &mut CraftReport) {
    let mut sizes: BTreeMap<String, (usize, BTreeSet<String>)> = BTreeMap::new();
    for shot in shots {
        let entry = sizes.entry(text(shot, "scene_id")).or_default();
        entry.0 += 1;
        entry.1.insert(size(shot).to_string());
    }
    for (scene, (count, distinct)) in sizes {
        if count < 3 {
            continue;
        }
        report.checks += 1;
        if distinct.len() < 2 {
            report.push(
                "craft.size_variety",
                &format!("scene {scene}"),
                format!("scene {scene} has {count} shots at a single size"),
                "vary the size with the dramatic intensity of the beats".into(),
            );
        }
    }
}

fn check_dialogue_reactions(shots: &[Value], report: &mut CraftReport) {
    let mut scenes: BTreeMap<String, (BTreeSet<String>, bool)> = BTreeMap::new();
    for shot in shots {
        let speakers = speakers(shot);
        let entry = scenes.entry(text(shot, "scene_id")).or_default();
        entry.0.extend(speakers.iter().cloned());
        if cast(shot).iter().any(|id| !speakers.contains(id)) {
            entry.1 = true;
        }
    }
    for (scene, (speakers, has_reaction)) in scenes {
        if speakers.len() < 2 {
            continue;
        }
        report.checks += 1;
        if !has_reaction {
            report.push(
                "craft.dialogue_reaction",
                &format!("scene {scene}"),
                format!("dialogue scene {scene} never shows a listener reacting"),
                "keep the listener in frame for a key line or give the reaction its own shot"
                    .into(),
            );
        }
    }
}

fn check_camera_angles(shots: &[Value], report: &mut CraftReport) {
    for (index, shot) in shots.iter().enumerate() {
        let angle = text(shot, "camera_angle");
        let (Some(camera), Some(target)) = (
            shot.pointer("/spatial/camera/start/position"),
            shot.pointer("/spatial/camera/start/target"),
        ) else {
            continue;
        };
        if angle.is_empty() {
            continue;
        }
        let rise = coordinate(camera, "z") - coordinate(target, "z");
        let ground = (coordinate(camera, "x") - coordinate(target, "x"))
            .hypot(coordinate(camera, "y") - coordinate(target, "y"));
        let pitch = rise.atan2(ground).to_degrees();
        let fits = match angle.as_str() {
            "eye" => pitch.abs() <= 12.0,
            "high" => pitch > 8.0,
            "low" => pitch < -8.0,
            "overhead" => pitch >= 60.0,
            _ => true,
        };
        report.checks += 1;
        if !fits {
            report.push(
                "craft.camera_angle",
                &format!("shot_list[{index}].camera_angle"),
                format!(
                    "{} is authored {angle} but the selected station looks {pitch:.0} degrees {}",
                    text(shot, "shot_id"),
                    if pitch >= 0.0 { "down" } else { "up" }
                ),
                "pick a camera station at the matching height or change camera_angle".into(),
            );
        }
    }
}

/// Heading of the camera around its target on the floor plane, in degrees.
fn heading(shot: &Value) -> Option<f64> {
    let camera = shot.pointer("/spatial/camera/start/position")?;
    let target = shot.pointer("/spatial/camera/start/target")?;
    Some(
        (coordinate(camera, "y") - coordinate(target, "y"))
            .atan2(coordinate(camera, "x") - coordinate(target, "x"))
            .to_degrees(),
    )
}

/// A cut on the same subject needs a clear change of angle or of size.
fn check_thirty_degrees(shots: &[Value], report: &mut CraftReport) {
    for (index, pair) in shots.windows(2).enumerate() {
        let (previous, next) = (&pair[0], &pair[1]);
        if !same_space_cut(previous, next)
            || cast(previous) != cast(next)
            || size(previous) != size(next)
            || station(previous) == station(next)
        {
            continue;
        }
        let (Some(before), Some(after)) = (heading(previous), heading(next)) else {
            continue;
        };
        let turn = (before - after).rem_euclid(360.0);
        let turn = turn.min(360.0 - turn);
        report.checks += 1;
        if turn < 30.0 {
            report.push(
                "craft.thirty_degrees",
                &format!("shot_list[{}]", index + 1),
                format!(
                    "{} moves the camera only {turn:.0} degrees on the same subject at the same size",
                    text(next, "shot_id")
                ),
                "move at least 30 degrees or change the shot size".into(),
            );
        }
    }
}

fn same_space_cut(previous: &Value, next: &Value) -> bool {
    let space = |shot: &Value| {
        shot.pointer("/spatial/space_id")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string()
    };
    text(previous, "scene_id") == text(next, "scene_id")
        && !space(previous).is_empty()
        && space(previous) == space(next)
}

fn marks(shot: &Value) -> BTreeMap<String, (f64, f64)> {
    shot.pointer("/spatial/entry")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|mark| {
            let at = mark.get("position")?;
            Some((
                text(mark, "character_id"),
                (coordinate(at, "x"), coordinate(at, "y")),
            ))
        })
        .collect()
}

/// Which side of the line between two characters the camera stands on.
fn side_of_line(shot: &Value, from: (f64, f64), to: (f64, f64)) -> Option<bool> {
    let camera = shot.pointer("/spatial/camera/start/position")?;
    let cross = (to.0 - from.0) * (coordinate(camera, "y") - from.1)
        - (to.1 - from.1) * (coordinate(camera, "x") - from.0);
    (cross.abs() > 0.15).then_some(cross > 0.0)
}

/// Keeping the camera on one side of two characters is what keeps their
/// screen order and eyelines matched across a cut.
fn check_line_of_action(shots: &[Value], report: &mut CraftReport) {
    for (index, pair) in shots.windows(2).enumerate() {
        let (previous, next) = (&pair[0], &pair[1]);
        let motivated = next
            .pointer("/transition_in/motivation")
            .and_then(Value::as_str)
            .is_some_and(|reason| !reason.trim().is_empty());
        if motivated || !same_space_cut(previous, next) {
            continue;
        }
        let mut places = marks(previous);
        places.extend(marks(next));
        let on_screen: Vec<String> = cast(previous).union(&cast(next)).cloned().collect();
        let [first, second] = on_screen.as_slice() else {
            continue;
        };
        let (Some(from), Some(to)) = (places.get(first), places.get(second)) else {
            continue;
        };
        let (Some(before), Some(after)) = (
            side_of_line(previous, *from, *to),
            side_of_line(next, *from, *to),
        ) else {
            continue;
        };
        report.checks += 1;
        if before != after {
            report.push(
                "craft.line_of_action",
                &format!("shot_list[{}]", index + 1),
                format!(
                    "{} crosses the line between {first} and {second}, so eyelines and screen order flip",
                    text(next, "shot_id")
                ),
                "take a station on the same side of the line, or write the motivation for crossing".into(),
            );
        }
    }
}

/// Shot/reverse: if one side of a conversation gets a close single, so should
/// the other.
fn check_reverse_pairs(shots: &[Value], report: &mut CraftReport) {
    let mut scenes: BTreeMap<String, (BTreeSet<String>, BTreeSet<String>)> = BTreeMap::new();
    for shot in shots {
        let entry = scenes.entry(text(shot, "scene_id")).or_default();
        entry.0.extend(speakers(shot));
        if TIGHT_SIZES.contains(&size(shot)) && cast(shot).len() == 1 {
            entry.1.extend(cast(shot));
        }
    }
    for (scene, (speaking, singles)) in scenes {
        if speaking.len() != 2 || speaking.is_disjoint(&singles) {
            continue;
        }
        report.checks += 1;
        if !speaking.is_subset(&singles) {
            report.push(
                "craft.reverse_pair",
                &format!("scene {scene}"),
                format!("scene {scene} closes in on only one side of the conversation"),
                "answer the single with a matching reverse on the other character".into(),
            );
        }
    }
}

/// Actions current video models render badly, with the minimum cast that makes
/// them risky.
const GENERATION_RISKS: &[(&str, usize, &[&str])] = &[
    (
        "fine hand work",
        0,
        &["手指", "系扣", "解扣", "打字", "写字", "穿针", "数钱", "按键"],
    ),
    (
        "body contact between people",
        2,
        &["拥抱", "扭打", "厮打", "握手", "搀扶", "推搡", "亲吻", "抱起", "背起"],
    ),
    (
        "readable on-screen text",
        0,
        &["屏幕上写", "字条上", "短信", "招牌上", "写着", "字样"],
    ),
    (
        "a hand-to-hand handoff",
        0,
        &["递给", "交给", "接过", "塞给"],
    ),
];

fn check_generation_risks(shots: &[Value], execution: bool, report: &mut CraftReport) {
    for (index, shot) in shots.iter().enumerate() {
        if matches!(size(shot), "insert" | "empty") {
            continue;
        }
        let mut staged = text(shot, "excerpt");
        if execution {
            staged = text(shot, "video_prompt");
            for row in shot
                .get("performance")
                .and_then(Value::as_array)
                .into_iter()
                .flatten()
            {
                staged.push_str(&text(row, "action"));
            }
        }
        if staged.is_empty() {
            continue;
        }
        report.checks += 1;
        let risk = GENERATION_RISKS.iter().find_map(|(name, people, words)| {
            let word = words.iter().find(|word| staged.contains(*word))?;
            (cast(shot).len() >= *people).then_some((*name, *word))
        });
        if let Some((name, word)) = risk {
            report.push(
                "craft.generation_risk",
                &format!("shot_list[{index}]"),
                format!(
                    "{} stages {name} ({word}), which video models render poorly",
                    text(shot, "shot_id")
                ),
                "cut to an insert or a reaction, or let it happen out of frame".into(),
            );
        }
    }
}

fn check_staging(pipeline: &Value, shots: &[Value], report: &mut CraftReport) {
    let scenes: BTreeSet<String> = shots.iter().map(|shot| text(shot, "scene_id")).collect();
    for scene in scenes {
        report.checks += 1;
        let planned = pipeline
            .pointer(&format!("/scene_artifacts/{scene}/staging/blocking"))
            .and_then(Value::as_str)
            .is_some_and(|plan| !plan.trim().is_empty());
        if !planned {
            report.push(
                "craft.staging",
                &format!("scene {scene}"),
                format!("scene {scene} has no staging plan"),
                "write staging.json: line of action, blocking, key light, emotional arc, size rhythm".into(),
            );
        }
    }
}

fn check_performance(shots: &[Value], report: &mut CraftReport) {
    for (index, shot) in shots.iter().enumerate() {
        if cast(shot).is_empty()
            || !matches!(size(shot), "medium_close" | "close" | "extreme_close")
        {
            continue;
        }
        report.checks += 1;
        let has_performance = shot
            .get("performance")
            .and_then(Value::as_array)
            .is_some_and(|rows| !rows.is_empty());
        if !has_performance {
            report.push(
                "craft.performance",
                &format!("shot_list[{index}].performance"),
                format!(
                    "close shot {} has no performance note",
                    text(shot, "shot_id")
                ),
                "write the visible action, emotion and subtext the actor plays".into(),
            );
        }
    }
}

impl CraftReport {
    fn push(&mut self, rule: &str, field_path: &str, problem: String, expected: String) {
        let index = self.findings.len() + 1;
        self.findings.push(GateFinding {
            finding_id: format!("CRAFT_{index:03}"),
            rule: rule.into(),
            stage: "direction".into(),
            file: "artifacts/scenes".into(),
            field_path: field_path.into(),
            severity: "minor".into(),
            blocking: false,
            problem,
            expected: expected.clone(),
            repair: RepairTicket {
                kind: "needs_llm".into(),
                owner: "authored".into(),
                action: expected,
                options: vec![],
                must_not_touch: vec![],
            },
            verify: format!("gate_direction --rule {rule}"),
        });
    }
}

/// One-line summaries for a review goal.
pub fn craft_summary(report: &CraftReport, limit: usize) -> String {
    let mut lines = vec![format!(
        "Craft lint score {} ({} checks, {} findings). These are non-blocking director notes; fix the ones the execution and review fields can fix, and report structural ones without reopening locked fields:",
        report.score(),
        report.checks,
        report.findings.len()
    )];
    for finding in report.findings.iter().take(limit) {
        lines.push(format!(
            "- [{}] {} -> {}",
            finding.rule, finding.problem, finding.expected
        ));
    }
    lines.join("\n")
}

fn text(value: &Value, key: &str) -> String {
    value
        .get(key)
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim()
        .to_string()
}

fn size(shot: &Value) -> &str {
    shot.get("shot_size").and_then(Value::as_str).unwrap_or("")
}

fn station(shot: &Value) -> &str {
    shot.pointer("/spatial_intent/camera_station_id")
        .and_then(Value::as_str)
        .unwrap_or("")
}

fn duration(shot: &Value) -> f64 {
    shot.get("duration_sec")
        .and_then(Value::as_f64)
        .unwrap_or(0.0)
}

fn cast(shot: &Value) -> BTreeSet<String> {
    shot.get("cast_bindings")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|row| row.get("character_id").and_then(Value::as_str))
        .map(str::to_string)
        .collect()
}

fn speakers(shot: &Value) -> BTreeSet<String> {
    shot.get("dialogue_lines")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter(|line| line.get("kind").and_then(Value::as_str) != Some("voiceover"))
        .filter_map(|line| line.get("speaker_id").and_then(Value::as_str))
        .map(str::to_string)
        .collect()
}

fn coordinate(value: &Value, key: &str) -> f64 {
    value.get(key).and_then(Value::as_f64).unwrap_or(0.0)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn shot(
        id: &str,
        scene: &str,
        size: &str,
        station: &str,
        cast: &[&str],
        beats: &[&str],
    ) -> Value {
        json!({
            "shot_id": id,
            "scene_id": scene,
            "shot_size": size,
            "duration_sec": 3.0,
            "source_beat_ids": beats,
            "spatial_intent": {"space_id": format!("sp_{scene}"), "camera_station_id": station},
            "cast_bindings": cast.iter().map(|id| json!({"character_id": id})).collect::<Vec<_>>(),
            "transition_in": {"kind": "hard_cut", "continuity": "narrative"}
        })
    }

    fn placed(mut shot: Value, camera: (f64, f64), marks: &[(&str, f64, f64)]) -> Value {
        shot["spatial"] = json!({
            "space_id": "sp",
            "camera": {"start": {
                "position": {"x": camera.0, "y": camera.1, "z": 1.5},
                "target": {"x": 0.0, "y": 0.0, "z": 1.5}
            }},
            "entry": marks.iter().map(|(id, x, y)| json!({"character_id": id, "position": {"x": x, "y": y}})).collect::<Vec<_>>(),
        });
        shot
    }

    fn rules(shots: Vec<Value>) -> BTreeSet<String> {
        lint_craft(&pipeline(shots), false)
            .findings
            .into_iter()
            .map(|finding| finding.rule)
            .collect()
    }

    #[test]
    fn cuts_keep_the_line_of_action_and_turn_at_least_30_degrees() {
        let pair = [("lin", -1.0, 0.0), ("chen", 1.0, 0.0)];
        let first = placed(
            shot("SH1", "S1", "close", "cam_a", &["lin"], &["b1"]),
            (1.0, -3.0),
            &pair,
        );
        let across = placed(
            shot("SH2", "S1", "close", "cam_b", &["chen"], &["b1"]),
            (-1.0, 3.0),
            &pair,
        );
        assert!(rules(vec![first.clone(), across]).contains("craft.line_of_action"));
        let same_side = placed(
            shot("SH2", "S1", "close", "cam_b", &["chen"], &["b1"]),
            (-1.0, -3.0),
            &pair,
        );
        assert!(!rules(vec![first.clone(), same_side]).contains("craft.line_of_action"));
        let nudged = placed(
            shot("SH2", "S1", "close", "cam_b", &["lin"], &["b1"]),
            (1.4, -3.0),
            &pair,
        );
        assert!(rules(vec![first, nudged]).contains("craft.thirty_degrees"));
    }

    #[test]
    fn one_sided_singles_and_risky_actions_are_noted() {
        let mut first = shot("SH1", "S1", "close", "cam_a", &["lin"], &["b1"]);
        first["dialogue_lines"] = json!([{"speaker_id": "lin"}]);
        first["excerpt"] = json!("他把信递给她。");
        let mut second = shot("SH2", "S1", "wide", "cam_b", &["lin", "chen"], &["b2"]);
        second["dialogue_lines"] = json!([{"speaker_id": "chen"}]);
        second["excerpt"] = json!("两人拥抱。");
        let found = lint_craft(&pipeline(vec![first, second]), false);
        let risks = found
            .findings
            .iter()
            .filter(|finding| finding.rule == "craft.generation_risk")
            .count();
        assert_eq!(risks, 2);
        assert!(found
            .findings
            .iter()
            .any(|finding| finding.rule == "craft.reverse_pair"));
        assert!(found.findings.iter().all(|finding| !finding.blocking));
    }

    fn pipeline(shots: Vec<Value>) -> Value {
        json!({
            "story_map": {"director_profile_id": "default"},
            "scene_artifacts": {"S1": {"staging": {"blocking": "两人对坐"}, "analysis": {"beats": [
                {"beat_id": "b1", "beat_type": "setup"},
                {"beat_id": "b2", "beat_type": "reveal"}
            ]}}},
            "shot_list": shots
        })
    }

    #[test]
    fn director_grammar_flags_flat_coverage() {
        let mut flat = vec![
            shot("SH1", "S1", "medium", "cam_a", &["lin"], &["b1"]),
            shot("SH2", "S1", "medium", "cam_a", &["lin"], &["b2"]),
            shot("SH3", "S1", "medium", "cam_b", &["lin", "chen"], &["b2"]),
        ];
        flat[0]["dialogue_lines"] = json!([{"kind": "dialogue", "speaker_id": "lin"}]);
        flat[1]["dialogue_lines"] = json!([{"kind": "dialogue", "speaker_id": "lin"}]);
        flat[2]["dialogue_lines"] = json!([{"kind": "dialogue", "speaker_id": "chen"}]);
        let report = lint_craft(&pipeline(flat), false);
        let rules: BTreeSet<_> = report.findings.iter().map(|f| f.rule.as_str()).collect();
        for rule in [
            "craft.tight_share",
            "craft.establishing",
            "craft.dramatic_emphasis",
            "craft.jump_cut",
            "craft.size_variety",
        ] {
            assert!(rules.contains(rule), "missing {rule}: {rules:?}");
        }
        assert!(!rules.contains("craft.dialogue_reaction"));
        assert!(report.findings.iter().all(|f| !f.blocking));
        assert!(report.score() < 50.0);
    }

    #[test]
    fn director_grammar_accepts_motivated_coverage() {
        let mut good = vec![
            shot("SH1", "S1", "wide", "cam_a", &["lin", "chen"], &["b1"]),
            shot("SH2", "S1", "medium_close", "cam_b", &["lin"], &["b1"]),
            shot("SH3", "S1", "close", "cam_c", &["chen"], &["b2"]),
        ];
        good[1]["performance"] = json!([{"character_id": "lin", "action": "攥紧钥匙"}]);
        good[2]["performance"] = json!([{"character_id": "chen", "action": "愣住"}]);
        let report = lint_craft(&pipeline(good), true);
        assert!(report.findings.is_empty(), "{:?}", report.findings);
        assert_eq!(report.score(), 100.0);
    }

    #[test]
    fn camera_angle_must_match_station_height() {
        let mut low = shot("SH1", "S1", "wide", "cam_a", &[], &["b1"]);
        low["camera_angle"] = json!("low");
        low["spatial"] = json!({"camera": {"start": {
            "position": {"x": 0.0, "y": -4.0, "z": 3.0},
            "target": {"x": 0.0, "y": 0.0, "z": 1.5}
        }}});
        let report = lint_craft(&pipeline(vec![low]), false);
        assert!(report
            .findings
            .iter()
            .any(|f| f.rule == "craft.camera_angle"));
    }

    #[test]
    fn grammar_prompt_states_measurable_targets() {
        let prompt = director_grammar_prompt("emotional_close");
        assert!(prompt.contains("3.5-7.0s"));
        assert!(prompt.contains("45%"));
        assert!(director_grammar_prompt("noir_tension").contains("withhold geography"));
    }
}
