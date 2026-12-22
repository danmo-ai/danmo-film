# film-direction

Direct in three separate turns: shot intent, execution, then review. Never rewrite story canon or approve the blueprint.

## Shot intent turn

- Read `script.txt`, `template_list` and `story_brief`. The brief already carries registry names and looks, beats, dialogue/action occurrences and SceneSpace anchor ids; read individual story files only when a detail is missing.
- First stage each scene in `artifacts/scenes/<scene_id>/staging.json` (`axis`, `blocking`, `key_light`, `emotional_arc`, `size_rhythm`), then shoot to that plan. `story_brief` returns it and suggests coverage per beat.
- Keep the camera on one side of the line between two characters unless the crossing is motivated, turn at least 30 degrees or change size between shots of the same subject, and answer a close single with its reverse.
- Video models render fine hand work, body contact, readable text and handoffs poorly: cut to an insert or a reaction, or let them happen out of frame.
- For a portrait frame, keep faces and key props in the upper 70% and leave the bottom for subtitles; separate foreground, subject and background.
- Write all shots of a scene with one `artifacts_write_many` call.
- Write each shot at `artifacts/scenes/<scene_id>/beats/<beat_id>/shots/<shot_id>/shot.json`. Put a multi-beat shot under its first beat and write all `source_beat_ids`; omit that field for a single-beat shot because its directory supplies it.
- Cover every assigned beat. One shot is one continuous take and never crosses a scene.
- Opening and recurring pacing are computed from the bound story beats' `beat_type`, not `shot_function`. The opening shot must bind a `hook`/`turn` beat; the intent gate enforces episode pacing before structure is locked.
- Choose the camera like a director, from the beat's craft in `story_brief`: `shot_size` (`extreme_wide`, `wide`, `medium`, `medium_close`, `close`, `extreme_close`, `insert`, `empty`), `camera_angle` (`eye`, `high`, `low`, `overhead`) and `camera_move` (`static`, `push_in`, `pull_out`, `pan`, `track`, `handheld`). Open a new space with a wide establishing view, land reveals and turns on a closer size or an insert, cover the listener's reaction in dialogue, and do not cut between two shots of the same subject at the same size from the same station. `push_in`/`pull_out`/`track` need a different end station (push ends closer to the target, pull farther); `static`/`pan` keep one station. A `pan` turns from `camera_target_id` to `camera_end_target_id`; set it unless the pan follows a character who walks in this shot.
- Own shot size/function, camera angle/move, duration, source span/excerpt, ordered `dialogue_lines`, `cast_bindings`, `prop_ids`, `spatial_intent` and `transition_in`.
- `kind` is explicit: `dialogue` has a registry `speaker_id`; `voiceover` has no `speaker_id`. Spoken text is verbatim inside the shot source span; `excerpt` is trace only.
- Select existing SceneSpace anchors. Bind every visible cast member to a look and give them entry/exit character marks. A mark may set `posture` to `sit` or `lie` when the script has the character seated or lying at that point (leave it out for standing), and uses the anchor on that seat or bed. Pixel continuity needs written motivation.
- Do not write visual/audio execution prompts in this pass.
- A shot must be long enough to speak its lines (4.5 Chinese characters a second unless the series sets another rate, plus 0.2s per line). Lengthen the shot or move whole lines; never shorten the text.
- When the script writes a camera direction (特写, 插入镜头, 推镜, 拉镜, 摇镜, 跟拍, 俯拍, 仰拍, 闪回), a shot covering that line must do it. A flashback enters with a `dissolve` or `fade`.
- Every story dialogue occurrence is spoken in exactly one shot. Episode duration, shot count and hook/turn pacing are checked here because these fields lock after this turn.
- Run `compile_spatial`, then `gate_direction` with `phase=intent`; repair blockers inside the turn.

## Execution turn

- Call `compile_spatial` and read its locked shot table. Shot ids, coverage, dialogue, cast/props, shot size, camera angle/move, duration, spatial intent and transitions are read-only.
- Write `start_visual`, `end_visual`, `video_prompt`, `audio_prompt`, optional `negative_prompt`, `composition` and `performance` on the same shot file. `performance` is `[{character_id, action, emotion, subtext}]` for bound cast only: a visible action the actor can play, the emotion it shows, and the beat subtext underneath it. Patch a scene's shots in one `artifacts_write_many` call with `merge: true` and only the execution fields, so locked fields stay untouched.
- Use coherent target-picture narration, name the bound characters/looks, and keep appearance definitions in entity files. Performance, lighting, motion and sound must agree with the compiled camera and blocking.
- Run `gate_direction` with `phase=execution`; repair execution fields only.

## Review turn

Apply the review rules in the goal, repair allowed production fields, then run `compile_spatial` and `gate_direction` again. Respect the turn's writable scene list during incremental reparse.