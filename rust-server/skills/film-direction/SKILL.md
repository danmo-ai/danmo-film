# film-direction

Direct in two passes, shot intent then execution, with an optional review. Intent is written one scene (or part of a long scene) per call. Never rewrite story canon or approve the blueprint.

## Shot intent

- The story brief carries each scene's plan (`axis`, `blocking`, `emotional_arc`, `size_rhythm`); shoot to it. It also suggests coverage per beat.
- Keep the camera on one side of the line between two characters unless the crossing is motivated, turn at least 30 degrees or change size between shots of the same subject, and answer a close single with its reverse.
- Video models render fine hand work, body contact, readable text and handoffs poorly: cut to an insert or a reaction, or let them happen out of frame.
- For a portrait frame, keep faces and key props in the upper 70% and leave the bottom for subtitles; separate foreground, subject and background.
- Write each shot at `artifacts/scenes/<scene_id>/beats/<beat_id>/shots/<shot_id>/shot.json`. Put a multi-beat shot under its first beat and write all `source_beat_ids`; omit that field for a single-beat shot because its directory supplies it.
- Cover every assigned beat. One shot is one continuous take and never crosses a scene.
- Opening and recurring pacing are computed from the bound story beats' `beat_type`, not `shot_function`. The opening shot must bind a `hook`/`turn` beat.
- Choose the camera like a director, from the beat's craft in the story brief: `shot_size` (`extreme_wide`, `wide`, `medium`, `medium_close`, `close`, `extreme_close`, `insert`, `empty`), `camera_angle` (`eye`, `high`, `low`, `overhead`) and `camera_move` (`static`, `push_in`, `pull_out`, `pan`, `track`, `handheld`). Open a new space with a wide establishing view, land reveals and turns on a closer size or an insert, cover the listener's reaction in dialogue, and do not cut between two shots of the same subject at the same size from the same station. `push_in`/`pull_out`/`track` need a different end station (push ends closer to the target, pull farther); `static`/`pan` keep one station. A `pan` turns from `camera_target_id` to `camera_end_target_id`; set it unless the pan follows a character who walks in this shot.
- Own shot size/function, camera angle/move, duration, source span/excerpt, ordered `dialogue_lines`, `cast_bindings`, `prop_ids`, `spatial_intent` and `transition_in`.
- A line's `kind` is `dialogue` when a character says it, on or off screen, and `voiceover` only for narration with no speaker. Give marks only to the characters the frame shows: a speaker without one (on the phone, behind a door, out of frame during a reaction) is heard off camera.
- Select existing SceneSpace anchors. `camera_station_id` takes a `camera_station`, `camera_target_id` a `camera_target` (never a character mark), and `entry_marks`/`exit_marks` take a `character_mark`. Bind every visible cast member to a look and give them entry/exit character marks. Every mark states `posture` (`stand`, `sit` or `lie`) and, when the character looks at someone or something, `gaze_ref` (that character, anchor or set entity id). Bind each character to the look in the scene's `cast_state`. In every shot where a prop shows, list what the character holds in `hand_props` and what is on them (glasses, hat, bag) in `worn_props`. An exit mark keeps its entry mark's props unless it rewrites them (`[]` for none). A mark without these fields keeps the previous state only for props the shot's text mentions, so write `[]` whenever something is put down or taken off. Held and worn props join `prop_ids` by themselves. Leave out what the server fills: the line's words and speaker (give its `occurrence_id`), `excerpt`, `cast_bindings` (except a scripted costume change), `shot_function`, and `control_mode` or `continuity` when they are `reference` and `narrative`. A seated or lying character uses the anchor on that seat or bed, and two characters never share one anchor. When two characters face each other, set `axis_from_ref` and `axis_to_ref` to `character:<character_id>` on their shots. Pixel continuity needs written motivation.
- Leave out the execution fields (`start_visual`, `end_visual`, `video_prompt`, `audio_prompt`, `negative_prompt`, `composition`, `performance`).
- A shot must be long enough to speak its lines (4.5 Chinese characters a second unless the series sets another rate, plus 0.2s per line). Lengthen the shot or move whole lines; never shorten the text.
- When the script writes a camera direction (特写, 插入镜头, 推镜, 拉镜, 摇镜, 跟拍, 俯拍, 仰拍, 闪回), a shot covering that line must do it. A flashback enters with a `dissolve` or `fade`.
- Every story dialogue occurrence is spoken in exactly one shot. Episode duration, shot count and hook/turn pacing are checked on this reply because these fields lock after it.

## Execution

- Shot ids, coverage, dialogue, cast/props, shot size, camera angle/move, duration, spatial intent and transitions are locked. You write only the execution fields.
- `video_prompt` carries only what happens after `start_visual`: action, performance, sound-bearing moments and camera change. Do not restate the setting, positions or appearance already in `start_visual`.
- Light, weather, sound and dressing come from the scene's state sheet in the story brief; do not invent others. Posture and held props follow the shot's `states`; wardrobe follows its bound look.
- Write `start_visual`, `end_visual`, `video_prompt`, `audio_prompt`, optional `negative_prompt`, `composition` and `performance` for every requested shot. `performance` is for bound cast only: a visible action the actor can play, the emotion it shows, and the beat subtext underneath it.
- Use coherent target-picture narration and keep appearance definitions in entity files. Performance, lighting, motion and sound must agree with the compiled camera and blocking.
- Prose goes to the video model as written: call characters, looks and props by their Chinese names, never by an id.
- Who is on the left or right of the frame is computed. Say 左/右 about a character only as that shot's `screen_positions` states it; never derive it from coordinates, and never place a character by a side of the furniture or room (no 桌左, 餐桌右侧): write 桌边 or 桌对面.
- `negative_prompt` is a comma-separated list of what must not appear (e.g. `画面文字，水印`). The field already negates, so never write 不要, 避免 or 禁止 in it.

## Review

- Apply the review rules in the message to the execution fields. Return only the shots you change, each with every execution field you are replacing.
- Structural problems (size, camera, timing, coverage, dialogue) stay locked: leave them.
