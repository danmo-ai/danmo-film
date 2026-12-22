# film-story

Author Film story artifacts from the artifact templates. Direction starts only after the story gate passes. Do not approve or accept.

## Rules

- The templates below are the only product source. Write each candidate to its template path.
- The script is locked. The scene index is server-owned: never change its scene boundaries, source lines, hashes or ids.
- The catalog is the authoritative series plus retained episode catalog. A unique name/alias match must be reused with its exact id and inherited scope/owner. New entities stay `scope=episode`; never promote them.
- Story files: `artifacts/story.json`, `artifacts/scenes/<scene_id>/breakdown.json`, `analysis.json`, `beats/<beat_id>/beat.json`, and `space.json`. Beat ids are episode-wide unique: prefix each with its scene id (e.g. `S001_B001`); never reuse `B001` in another scene because shots reference beat ids without a scene prefix.
- Entity files: `entities/characters/<id>.json`, `character-looks/<id>.json`, `locations/<id>.json`, `location-looks/<id>.json`, and `props/<id>.json`.
- A screenplay-formatted scene already has `dialogue_occurrences` and `action_occurrences` in its `breakdown.json`, parsed verbatim from the script. Do not resend them: reference their ids from beats and send only the other breakdown fields; that file is patched. The server sets `speaker_id` where `speaker_name` equals a character name or alias; when it cannot, add that name to the character's `aliases`.
- Copy occurrence text verbatim from its own source lines. Cover every non-heading source line, assign every occurrence to exactly one beat, and use registry ids for speakers, cast, locations, looks and props.
- Dramatic craft feeds direction and performance: in `analysis.json` write `pov_character_id` (the present character whose experience the scene follows) and a one-line `dramatic_question`; in each beat write `objective`, `obstacle`, `tactic`, `subtext` and `value_shift` (`from->to`). Set `character_id` on every action occurrence you write. `hook`, `turn` and `reveal` beats need a `value_shift`. Infer these only from the script's actions, lines and context; they are interpretation, not new canon. Leave a field empty when the script gives no evidence.
- The first story beat must use `beat_type=hook`; later `hook`/`turn` beats must support the target's at-least-every-30-seconds pacing. Direction reads these story beat types, not `shot_function`.
- Shots can only use the anchors a SceneSpace already has, so build it for coverage: at least three `camera_station`s (a wide one that holds the whole set and every character, plus one on each side for closer angles) at eye height and at different distances; a `camera_target` for each place a character occupies and each prop the script handles; and a `character_mark` for every place the script puts or walks a character, including where they enter. Each character has their own mark: two never share a point. Every piece of furniture someone sits, lies or works at is a box in `entities`, with the mark on it, so a seated body has something under it.
- Exactly one protagonist. Keep stable identity, stable appearance, per-look changes, scene state and production proposals in their own fields.
- Each scene's `breakdown.json` carries its state sheet: `story_time`, `weather`, `light`, `atmosphere`, `set_dressing` and `cast_state` (one row per present character: `character_id`, `look_id`, `hand_props`). Decide them for the whole episode at once so time of day, weather, looks and carried props follow on from the scene before.
- A location look is reused by several scenes, so it holds only what is true at any time. Anything that depends on the hour or the event (light, sound, mist, crowds, posted notices, things left lying about) goes in that scene's state sheet. A place that is rebuilt or redecorated gets a second look.
- Anything the script has someone pick up, put down, take off, put on or hand over is a prop listed in `hand_props`, never part of `visual_identity`, a look's `wardrobe` or `accessories`.
- Write only scenes in the turn's writable list; other scenes are read-only during incremental reparse.
