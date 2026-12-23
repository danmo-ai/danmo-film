//! Review-turn rules borrowed from the frozen Go story and direction audits.
//! The review turn reads these rules, edits the current artifacts, and re-runs
//! the stage gate. Findings stay inside that loop.

pub fn story_review_goal() -> String {
    format!(
        "Review and repair the story artifacts of this episode. Apply the story review rules below and return only the files you change. Do not write shot files.\n\n{}",
        story_review_rules()
    )
}

pub fn direction_review_goal() -> String {
    format!(
        "Review and repair the listed shots. Apply the direction review rules below to their execution fields and return only the shots you change. Do not rewrite story canon.\n\n{}",
        direction_review_rules()
    )
}

pub fn story_review_rules() -> &'static str {
    r#"Story review rules:
- Independently review the complete story for occurrence grounding, dialogue/speaker consistency, whole-story coherence, cross-scene state, and entity semantic ownership.
- Review the FULL entity registry, including every character identity_baseline, visual_identity, looks, and every location.
- Flag and repair narrative actions, current objectives, temporary states, clothing, environment, props, or scene content that leaked into the wrong field.
- Dialogue occurrence text stays verbatim with the script. Speaker ids must match the registry.
- Cross-scene state must stay consistent with the previous scene exit: story day/time, location, cast present, looks, and held props. These are each scene's breakdown story_time, weather, light and cast_state; fix a jump there.
- The opening story beat must be beat_type=hook, with hook/turn beats able to support at least one every 30 seconds. Direction pacing reads story beat_type, not shot_function.
- Dramatic craft: each scene's pov_character_id is a present character and its dramatic_question is what the scene actually keeps open. Each beat's objective/obstacle/tactic/subtext must be readable from the script's actions and lines, and value_shift (from->to) must name a real change; hook, turn and reveal beats must shift something. Tighten vague or generic craft ("情绪变化", "推进剧情"); clear any craft that invents motives the script does not support.
- Locked scene_index fields stay unchanged. Do not invent canon the script does not support. If a required fact is absent from the script, leave the field empty.
- Do not approve by repeating the generation rationale. Repair the artifact.

Entity semantic ownership
These are cross-language semantic rules, not keyword filters. Judge meaning.
- identity_baseline: stable identity/function/relationship only. Never current actions, objectives, emotions, episode events, current location, clothing, or environmental description. Example: "网络安全工程师，主角的搭档" is valid; "正排查网络异常" and "在指挥中心" belong to scene facts, never this field.
- visual_identity: durable physical appearance only (build, face, hair when stable, distinguishing permanent features). Never current actions, clothing, temporary styling, accessories, background, lighting, camera, props, or set dressing.
- looks: episode/series wardrobe and styling state only. Keep clothing, hair changes, accessories, and temporary appearance changes here; never scene actions, location descriptions, or unrelated objects.
- locations: unpopulated environment description only. Never people, portraits, character actions, dialogue, or person-owned props. Set dressing belongs to the location only when it belongs to the place itself. A location look is reused across scenes, so it holds only what is true at any time. Fixed geometry belongs to SceneSpace entities and shared props to the prop registry. Anything tied to an hour or event (light, sound, weather, crowds, notices, moved props) belongs to the scene's light/atmosphere/weather/set_dressing, never the location.
- No duplication across fields: if a fact belongs to looks or a scene, remove it from identity fields rather than paraphrasing it.
- If evidence does not support a field, leave it empty. Do not invent visual details to make a prompt richer."#
}

pub fn direction_review_rules() -> &'static str {
    r#"Direction review rules:
- Independently review only production risks: beat coverage, timing capacity, space/camera/performance conflict, audio mode, static frame vs dynamic video boundary, and environment-only locations.
- Every story beat must be covered by shot source_beat_ids. Do not drop coverage while repairing.
- Shot duration must be able to carry the dialogue and action in that shot.
- dialogue_lines stay in speaking order. kind is dialogue or voiceover. dialogue has speaker_id. voiceover has no speaker_id. excerpt stays source trace and is not spoken.
- prop_ids lists only props visible or held in that shot.
- What someone holds in the shot text follows the script's pick-ups, put-downs and handovers in this and earlier lines.
- Camera station, target, axis, entry/exit marks, and the performance/lighting prose in visual prompts must agree with the selected SceneSpace and the shot's visual action.
- audio_prompt and dialogue_lines must agree about speech, ambience and intentional silence; there is no separate persisted audio_plan field.
- A static frame description and a dynamic video action must not contradict each other.
- Locations stay environment-only. Do not put people or character action into location text.
- One shot is one continuous take. Judge the meaning of the prose, not its words: rewrite anything that needs a second camera setup (cutting to another face, alternating close-ups). Cutting bread or a door swinging shut is action, not an edit.
- Video models draw fine hand work, people gripping each other, readable lettering and hand-to-hand handoffs badly. Where the story does not turn on that detail, stage it simply or leave it just outside the frame.
- Keep what the script states (events, who is present, what someone picks up, puts down, puts on or takes off). Small connecting actions and set detail that change no event are welcome; a prop or posture that does not matter may simply go unmentioned.
- Story facts, dialogue occurrences, and entity ids stay as the story turn left them. Repair only shot intent and production fields.
- Director craft: the craft lint below lists non-blocking notes (rhythm, establishing views, emphasis on hook/turn/reveal, jump cuts, size variety, listener reactions, camera angle vs station height, performance notes). Fix the ones execution fields can fix: performance notes, composition, and prose that makes a reaction or reveal readable. Never reopen locked size, camera or timing to satisfy craft lint.
- Shot ids, beat/source coverage, dialogue, cast/props, duration, spatial intent and transitions are locked."#
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn story_review_rules_keep_the_go_audit_checks() {
        let rules = story_review_rules();
        for needle in [
            "occurrence grounding",
            "dialogue/speaker consistency",
            "whole-story coherence",
            "cross-scene state",
            "entity semantic ownership",
            "identity_baseline",
            "visual_identity",
        ] {
            assert!(
                rules.contains(needle),
                "missing story review rule: {needle}"
            );
        }
        let goal = story_review_goal();
        assert!(goal.contains("Do not write shot files"));
    }

    #[test]
    fn direction_review_rules_keep_the_go_audit_checks() {
        let rules = direction_review_rules();
        for needle in [
            "beat coverage",
            "timing capacity",
            "space/camera/performance conflict",
            "audio mode",
            "static frame vs dynamic video",
            "environment-only locations",
        ] {
            assert!(
                rules.contains(needle),
                "missing direction review rule: {needle}"
            );
        }
        let goal = direction_review_goal();
        assert!(goal.contains("Do not rewrite story canon"));
    }
}
