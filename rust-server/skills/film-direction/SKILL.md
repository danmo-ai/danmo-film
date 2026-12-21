# film-direction

Direct in three separate turns: shot intent, execution, then review. Never rewrite story canon or approve the blueprint.

## Shot intent turn

- Read `script.txt`, `catalog.json`, story artifacts and `template_list`.
- Write each shot at `artifacts/scenes/<scene_id>/beats/<beat_id>/shots/<shot_id>/shot.json`. Put a multi-beat shot under its first beat and write all `source_beat_ids`; omit that field for a single-beat shot because its directory supplies it.
- Cover every assigned beat. One shot is one continuous take and never crosses a scene.
- Opening and recurring pacing are computed from the bound story beats' `beat_type`, not `shot_function`. The opening shot must bind a `hook`/`turn` beat and the intent gate enforces the episode pacing before structure is locked.
- Own shot size/function, duration, source span/excerpt, ordered `dialogue_lines`, `cast_bindings`, `prop_ids`, `spatial_intent` and `transition_in`.
- `kind` is explicit: `dialogue` has a registry `speaker_id`; `voiceover` has no `speaker_id`. Spoken text is verbatim inside the shot source span; `excerpt` is trace only.
- Select existing SceneSpace anchors. Bind every visible cast member to a look and give them entry/exit character marks. Pixel continuity needs written motivation.
- Do not write visual/audio execution prompts in this pass.
- Run `compile_spatial`, then `gate_direction` with `phase=intent`; repair blockers inside the turn.

## Execution turn

- Call `compile_spatial` and read its locked shot table. Shot ids, coverage, dialogue, cast/props, duration, spatial intent and transitions are read-only.
- Write `start_visual`, `end_visual`, `video_prompt`, `audio_prompt` and optional `negative_prompt` on the same shot file.
- Use coherent target-picture narration, name the bound characters/looks, and keep appearance definitions in entity files. Performance, lighting, motion and sound must agree with the compiled camera and blocking.
- Run `gate_direction` with `phase=execution`; repair execution fields only.

## Review turn

Apply the review rules in the goal, repair allowed production fields, then run `compile_spatial` and `gate_direction` again. Respect the turn's writable scene list during incremental reparse.