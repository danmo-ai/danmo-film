# film-direction

Direct in two passes, shot intent then execution. Intent is reviewed before execution; an optional review follows execution. Intent is written one scene (or part of a long scene) per call. Never rewrite story canon or approve the blueprint.

## What to pin down, what to leave open

Shots are generated separately and cannot see each other. Sort each detail by what goes wrong if the video model decides it alone.

1. **Fixed by the script**: dialogue, events, who is present, and any change of state the story depends on (what is picked up, put down, handed over, put on, taken off, broken, opened). State it in every shot where it shows, and never contradict it.
2. **Yours to fill**: connecting actions, small business, reactions and set texture the script skips. Add them when they make the moment playable, as long as they change no event and agree with the shots around them.
3. **Fine to leave unsaid**: props and postures that carry no story. Naming them only gives the model something to get wrong.

Use the smallest visible bridge a cut needs. Keep the same physical landmarks, eyelines, hand, posture, prop orientation and condition, light direction and set dressing when they recur. A reverse angle changes screen sides, not the room. Follow the compiled marks and bound looks. Do not introduce people, evidence, relationships, dialogue, story events or earlier reveals. Scripted changes, time jumps and location changes override carryover.

Record the incoming visible state in `transition_in.handoff` in Chinese, using names and physical landmarks, only where a mismatch would matter. For example: 小满仍背对父亲，左拳垂在身侧，红绳露在指缝外。 Keep the reason for cutting in `motivation`. A handoff describes the opening instant, not a new action or the outcome of the shot. Use existing registered props and anchors.

Examples (the props and people are illustrative, not from your script):

- Script: 他听完电话，决定出门。
  - Good: he lowers the phone, stands a moment, then reaches for the coat on the chair back. Nothing new happens; the decision becomes visible.
  - Bad: he smashes the phone, or a neighbour knocks. Both are new events.
- Script: 两人在厨房里争吵。
  - Good: the performance carries the argument; the dishcloth she happens to hold goes unmentioned in shots where it does not matter.
  - Bad: every shot lists each cup and chopstick with a hand assigned.

## Shot intent

- The story brief carries each scene's plan (`axis`, `blocking`, `emotional_arc`, `size_rhythm`); shoot to it. It also suggests coverage per beat.
- Keep the camera on one side of the line between two characters unless the crossing is motivated, turn at least 30 degrees or change size between shots of the same subject, and answer a close single with its reverse.
- Video models render fine hand work, people gripping each other, readable lettering and hand-to-hand handoffs poorly. When the story turns on one, give it its own insert or show the reaction; when it does not, keep it out of frame.
  - Good: 她递出信封 → a close shot on his face as the envelope enters the lower edge of frame.
  - Bad: a wide shot that has to draw both hands, the envelope and its handwriting at once.
- For a portrait frame, keep faces and key props in the upper 70% and leave the bottom for subtitles; separate foreground, subject and background.
- Write each shot at `artifacts/scenes/<scene_id>/beats/<beat_id>/shots/<shot_id>/shot.json`. Put a multi-beat shot under its first beat and write all `source_beat_ids`; omit that field for a single-beat shot because its directory supplies it.
- Cover every assigned beat. One shot is one continuous take and never crosses a scene.
- Opening and recurring pacing are computed from the bound story beats' `beat_type`, not `shot_function`. The opening shot must bind a `hook`/`turn` beat.
- Choose the camera like a director, from the beat's craft in the story brief: `shot_size` (`extreme_wide`, `wide`, `medium`, `medium_close`, `close`, `extreme_close`, `insert`, `empty`), `camera_angle` (`eye`, `high`, `low`, `overhead`) and `camera_move` (`static`, `push_in`, `pull_out`, `pan`, `track`, `handheld`). Open a new space with a wide establishing view, land reveals and turns on a closer size or an insert, cover the listener's reaction in dialogue, and do not cut between two shots of the same subject at the same size from the same side.
- Set visual_focus in Chinese to what must be visible and when, mandatory for inserts. Use readable_text only for exact plot-critical lettering, never dialogue. Separate a reveal from its reaction. For a visible handoff set prop_transfer={"prop_id":"prp_id","from":"chr_giver","to":"chr_receiver"}, list that prop in prop_ids, frame both actors and keep both hands visible. Repair staging if beyond reach. Do not spend time on repeated establishing views while a reveal or reaction is rushed.
- Own shot size/function, camera angle/move, duration, source span/excerpt, ordered `dialogue_lines`, `cast_bindings`, `prop_ids`, `spatial_intent` and `transition_in`.
- A line's `kind` is `dialogue` when a character says it, on or off screen, and `voiceover` only for narration with no speaker.
- Where people are comes from the scene's staging in the story brief; a shot does not place anyone. Write in `spatial_intent` only `framed` (the characters the frame shows, the subject first) and `side` (`front`, `profile` or `back`). A speaker who is not framed (on the phone, behind a door, out of frame during a reaction) is heard off camera. The server places the camera, keeps it on one side of the line between two characters, and works out who is left and right.
  - Good: her reply over his shoulder → `{"framed":["chr_lin"],"side":"front"}`, then his reaction → `{"framed":["chr_zhou"]}`.
  - Bad: framing both people in a close shot, or framing someone the staging has not brought in yet.
- List in `prop_ids` every registry prop the shot shows or someone handles; nothing carries over from `cast_state` or the previous shot. Leave out what the server fills: the line's words and speaker (give its `occurrence_id`), `excerpt`, `cast_bindings` (except a scripted costume change), `shot_function`, and `control_mode` or `continuity` when they are `reference` and `narrative`. Pixel continuity needs written motivation.
- Leave out the execution fields (`start_visual`, `end_visual`, `video_prompt`, `audio_prompt`, `negative_prompt`, `composition`, `performance`).
- A shot must be long enough to speak its lines (4.5 Chinese characters a second unless the series sets another rate, plus 0.2s per line). Lengthen the shot or move whole lines; never shorten the text.
- When the script writes a camera direction (特写, 插入镜头, 推镜, 拉镜, 摇镜, 跟拍, 俯拍, 仰拍, 闪回), a shot covering that line must do it. A flashback enters with a `dissolve` or `fade`.
- Every story dialogue occurrence is spoken in exactly one shot. Episode duration, shot count and hook/turn pacing are checked on this reply because these fields lock after it.

- When the next shot shows a character with other things in hand, or staging has them move between the two, the viewer needs the reason: say it in that shot's `transition_in.motivation`.
  - Good: the previous shot ends with her holding a cup. She turns to the window, keeping the cup in the same hand. Write `"handoff": "她仍用右手握杯，杯口朝上，面对窗户"`.
  - Bad: the same change with no motivation.

## Intent review

Read the script and this scene's shots together and report what the video would get wrong. You report; another call fixes, and only shot intent (`framed`, `side`, `transition_in`, size and move, `prop_ids`) and the scene's `staging.json` can change, not the story.

Look for:
- A prop the story depends on that a shot shows but its `prop_ids` leaves out; something worn that staging's `worn_props` leaves out. Only registry props can be named.
- Someone the script has sitting or lying whom staging leaves standing, or puts off the seat or bed.
- A walk, entrance or exit in the script that staging leaves out or puts on the wrong beat, and a shot that frames the wrong person for its line or action.

Compare consecutive shots, including across part boundaries. Flag a missing bridge if a character teleports, a prop switches hand or state, or a recurring set changes without cause. Propose the smallest consistent handoff or staging fix, preserving the earlier established choice. Accept compatible additions where the script is silent. Name the shot, the problem with the script's words, and the change.
- Good: `{"shot_id":"S002_SH04","problem":"她撑着伞进门（“收起伞”还没发生），prop_ids 里没有伞","fix":"prop_ids 加上伞"}`
- Bad: `{"shot_id":"S002_SH04","problem":"道具不够丰富","fix":"加一些杯子"}`

## Execution

- Shot ids, coverage, dialogue, cast, shot size, camera angle/move, duration, spatial intent and transitions are locked. You write the execution fields, then `props_in_text`.
- `video_prompt` carries only what happens after `start_visual`: action, performance, sound-bearing moments and camera change. Do not restate the setting, positions or appearance already in `start_visual`.
- Match start_visual to the incoming handoff. For continuous action match end_visual to the next handoff where visible, even across batches. Respect offscreen space and cut timing. Carry the details into each independently generated shot in concrete language, never "same as before". Opening hand props describe only the start of a scene. Follow subsequent transfers and releases.
- Follow the scene state sheet and bound wardrobe. Fill unspecified set texture and light direction consistently where needed to recognize a recurring space.
- The shot's own text is the only place the video model learns posture and what is in someone's hands: write them in `start_visual` where they show, and write a pick-up, put-down, sit or rise in `video_prompt`. Take hands from the script up to this shot's lines: something put down or handed over stays there until the script picks it up again.
- After a shot's text, read it back and list in `props_in_text` the id of every registry prop it shows or someone handles, whether or not the shot's `prop_ids` has it (a listed prop gets its reference image).
  - Good: 她提着保温饭盒站在台前 → `["PRP_FANHE"]`, although `prop_ids` was `[]`.
  - Bad: copying `prop_ids` back without reading the text.
- Write `start_visual`, `end_visual`, `video_prompt`, `audio_prompt`, optional `negative_prompt`, `composition` and `performance` for every requested shot. `performance` is for bound cast only: a visible action the actor can play, the emotion it shows, and the beat subtext underneath it.
- Write what the camera sees as one continuous take. Fill small gaps in the action; do not add events.
  - Good: 她的手停在门把上，吸了一口气，推门进去。
  - Bad: 她推开门。镜头切到屋里的人。（two setups: the second belongs to the next shot）
  - Bad: 她推开门，发现屋里空无一人。（a new event, unless the script says so）
- Use coherent target-picture narration and keep appearance definitions in entity files. Performance, lighting, motion and sound must agree with the compiled camera and blocking.
- Prose goes to the video model as written: call characters, looks and props by their Chinese names, never by an id.
- Who is on the left or right of the frame is computed. Say 左/右 about a character only as that shot's `screen_positions` states it; never derive it from coordinates, and never place a character by a side of the furniture or room (no 桌左, 餐桌右侧): write 桌边 or 桌对面.
- Follow visual_focus, prop_transfer and readable_text. Describe the giver releasing and receiver retaining the same object, including the correct hands. Preserve exact story lettering at its reveal, exclude unrelated overlays only. Give the listener a visible reaction tied to the triggering words.
- `negative_prompt` is a comma-separated list of what must not appear (e.g. `画面文字，水印`). The field already negates, so never write 不要, 避免 or 禁止 in it.

## Review

- Retain compatible director additions. Reconcile opening and closing states with the whole cut, including neighboring shots outside the batch.
- Apply the review rules in the message to the execution fields. Return only the shots you change, each with every execution field you are replacing.
- Structural problems (size, camera, timing, coverage, dialogue) stay locked: leave them.
