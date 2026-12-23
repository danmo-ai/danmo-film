# film-direction

Direct in two passes, shot intent then execution. Intent is reviewed before execution; an optional review follows execution. Intent is written one scene (or part of a long scene) per call. Never rewrite story canon or approve the blueprint.

## What to pin down, what to leave open

Shots are generated separately and cannot see each other. Sort each detail by what goes wrong if the video model decides it alone.

1. **Fixed by the script**: dialogue, events, who is present, and any change of state the story depends on (what is picked up, put down, handed over, put on, taken off, broken, opened). State it in every shot where it shows, and never contradict it.
2. **Yours to fill**: connecting actions, small business, reactions and set texture the script skips. Add them when they make the moment playable, as long as they change no event and agree with the shots around them.
3. **Fine to leave unsaid**: props and postures that carry no story. Naming them only gives the model something to get wrong.

Examples (the props and people are illustrative, not from your script):

- Script: 她把伞收起来放在门边，走到桌前。
  - Good: the shot at the door has her holding the umbrella on entry and `[]` on exit; the shots at the table name no umbrella.
  - Bad: the umbrella stays in `hand_props` for the rest of the scene (it was put down), or the entry mark omits it (the putting down is the event).
- Script: 他听完电话，决定出门。
  - Good: he lowers the phone, stands a moment, then reaches for the coat on the chair back. Nothing new happens; the decision becomes visible.
  - Bad: he smashes the phone, or a neighbour knocks. Both are new events.
- Script: 两人在厨房里争吵。
  - Good: the performance carries the argument; the dishcloth she happens to hold goes unmentioned in shots where it does not matter.
  - Bad: every shot lists each cup and chopstick with a hand assigned.
- Script: 钥匙一直攥在他手里，直到最后才交出来。
  - Good: every shot that shows his hands before the handover writes the key in `hand_props`, because the story turns on it.
  - Bad: the key is named in the first shot only and left to chance until the payoff.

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
- Choose the camera like a director, from the beat's craft in the story brief: `shot_size` (`extreme_wide`, `wide`, `medium`, `medium_close`, `close`, `extreme_close`, `insert`, `empty`), `camera_angle` (`eye`, `high`, `low`, `overhead`) and `camera_move` (`static`, `push_in`, `pull_out`, `pan`, `track`, `handheld`). Open a new space with a wide establishing view, land reveals and turns on a closer size or an insert, cover the listener's reaction in dialogue, and do not cut between two shots of the same subject at the same size from the same station. `push_in`/`pull_out`/`track` need a different end station (push ends closer to the target, pull farther); `static`/`pan` keep one station. A `pan` turns from `camera_target_id` to `camera_end_target_id`; set it unless the pan follows a character who walks in this shot.
- Own shot size/function, camera angle/move, duration, source span/excerpt, ordered `dialogue_lines`, `cast_bindings`, `prop_ids`, `spatial_intent` and `transition_in`.
- A line's `kind` is `dialogue` when a character says it, on or off screen, and `voiceover` only for narration with no speaker. Give marks only to the characters the frame shows: a speaker without one (on the phone, behind a door, out of frame during a reaction) is heard off camera.
- Select existing SceneSpace anchors. `camera_station_id` takes a `camera_station`, `camera_target_id` a `camera_target` (never a character mark), and `entry_marks`/`exit_marks` take a `character_mark`. Bind every visible cast member to a look and give each an entry mark, plus an exit mark for whoever ends somewhere else or changes posture or props. Write `posture` (`sit` or `lie`) when the body is sitting or lying, and `stand` on the mark where someone gets up; leave it out when someone is simply on their feet. Write `gaze_ref` (that character, anchor or set entity id) when the character looks at someone or something. Bind each character to the look in the scene's `cast_state`. A prop reaches the picture only if that shot's marks name it, and nothing carries over from `cast_state` or the previous shot: for a prop the story depends on, list it in every shot where it shows, held in `hand_props` or on the body (glasses, hat, bag) in `worn_props`. An exit mark keeps its entry mark's props unless it rewrites them (`[]` for none). Held and worn props join `prop_ids` by themselves. Leave out what the server fills: the line's words and speaker (give its `occurrence_id`), `excerpt`, `cast_bindings` (except a scripted costume change), `shot_function`, and `control_mode` or `continuity` when they are `reference` and `narrative`. A seated or lying character uses the anchor on that seat or bed, and two characters never share one anchor. When two characters face each other, set `axis_from_ref` and `axis_to_ref` to `character:<character_id>` on their shots. Pixel continuity needs written motivation.
- Leave out the execution fields (`start_visual`, `end_visual`, `video_prompt`, `audio_prompt`, `negative_prompt`, `composition`, `performance`).
- A shot must be long enough to speak its lines (4.5 Chinese characters a second unless the series sets another rate, plus 0.2s per line). Lengthen the shot or move whole lines; never shorten the text.
- When the script writes a camera direction (特写, 插入镜头, 推镜, 拉镜, 摇镜, 跟拍, 俯拍, 仰拍, 闪回), a shot covering that line must do it. A flashback enters with a `dissolve` or `fade`.
- Every story dialogue occurrence is spoken in exactly one shot. Episode duration, shot count and hook/turn pacing are checked on this reply because these fields lock after it.

- When the next shot shows a character somewhere else, sitting or standing differently, or with other things in hand, the viewer needs the reason: say it in that shot's `transition_in.motivation`.
  - Good: the previous shot ends with her holding the cup, this one starts with cup and thimble → `"motivation": "切镜间隙她顺手捡起顶针"`.
  - Bad: the same change with no motivation.

## Intent review

Read the script and this scene's shots together and report what the video would get wrong. You report; another call fixes, and only shot intent can change (`spatial_intent` marks, `transition_in`, framing), not the story.

Look for:
- A prop the story depends on that a shot shows but its marks do not name: held goes in `hand_props`, on the body in `worn_props`. Only registry props can be named.
- A prop still in a hand after the script has it put down, handed over or lost.
- Someone the script has sitting or lying whose mark says nothing or says standing, or is not on the seat or bed.
- Two neighbouring shots that disagree about where someone is or what they hold, with nothing explaining it.

Do not report what the script leaves open, props that carry no story, or a framing you would merely choose differently. Name the shot, the problem with the script's words, and the change.
- Good: `{"shot_id":"S002_SH04","problem":"她撑着伞进门（“收起伞”还没发生），标记里没有伞","fix":"entry_marks 中她的 hand_props 写上伞"}`
- Bad: `{"shot_id":"S002_SH04","problem":"道具不够丰富","fix":"加一些杯子"}`

## Execution

- Shot ids, coverage, dialogue, cast/props, shot size, camera angle/move, duration, spatial intent and transitions are locked. You write only the execution fields.
- `video_prompt` carries only what happens after `start_visual`: action, performance, sound-bearing moments and camera change. Do not restate the setting, positions or appearance already in `start_visual`.
- Light, weather, sound and dressing come from the scene's state sheet in the story brief; do not invent others. Wardrobe follows the bound look.
- The shot's own text is the only place the video model learns posture and what is in someone's hands: write them in `start_visual` where they show, and write a pick-up, put-down, sit or rise in `video_prompt`. Follow the script where a mark disagrees with it.
- Write `start_visual`, `end_visual`, `video_prompt`, `audio_prompt`, optional `negative_prompt`, `composition` and `performance` for every requested shot. `performance` is for bound cast only: a visible action the actor can play, the emotion it shows, and the beat subtext underneath it.
- Write what the camera sees as one continuous take. Fill small gaps in the action; do not add events.
  - Good: 她的手停在门把上，吸了一口气，推门进去。
  - Bad: 她推开门。镜头切到屋里的人。（two setups: the second belongs to the next shot）
  - Bad: 她推开门，发现屋里空无一人。（a new event, unless the script says so）
- Use coherent target-picture narration and keep appearance definitions in entity files. Performance, lighting, motion and sound must agree with the compiled camera and blocking.
- Prose goes to the video model as written: call characters, looks and props by their Chinese names, never by an id.
- Who is on the left or right of the frame is computed. Say 左/右 about a character only as that shot's `screen_positions` states it; never derive it from coordinates, and never place a character by a side of the furniture or room (no 桌左, 餐桌右侧): write 桌边 or 桌对面.
- `negative_prompt` is a comma-separated list of what must not appear (e.g. `画面文字，水印`). The field already negates, so never write 不要, 避免 or 禁止 in it.

## Review

- Apply the review rules in the message to the execution fields. Return only the shots you change, each with every execution field you are replacing.
- Structural problems (size, camera, timing, coverage, dialogue) stay locked: leave them.
