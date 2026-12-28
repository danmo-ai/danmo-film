# film-story

Author Film story artifacts from the artifact templates. Direction starts only after the story gate passes. Do not approve or accept.

## Rules

- The templates below are the only product source. Write each candidate to its template path.
- The script is locked. The scene index is server-owned: never change its scene boundaries, source lines, hashes or ids.
- The catalog is the authoritative series plus retained episode catalog. A unique name/alias match must be reused with its exact id and inherited scope/owner. New entities stay `scope=episode`; never promote them.
- Story files: `artifacts/story.json`, `artifacts/scenes/<scene_id>/breakdown.json`, `analysis.json`, `beats/<beat_id>/beat.json`, `space.json` and `staging.json`. Beat ids are episode-wide unique: prefix each with its scene id (e.g. `S001_B001`); never reuse `B001` in another scene because shots reference beat ids without a scene prefix.
- Entity files: `entities/characters/<id>.json`, `character-looks/<id>.json`, `locations/<id>.json`, `location-looks/<id>.json`, and `props/<id>.json`.
- A screenplay-formatted scene already has `dialogue_occurrences` and `action_occurrences` in its `breakdown.json`, parsed verbatim from the script. Do not resend them: reference their ids from beats and send only the other breakdown fields; that file is patched. The server sets `speaker_id` where `speaker_name` equals a character name or alias; when it cannot, add that name to the character's `aliases`.
- Copy occurrence text verbatim from its own source lines. Cover every non-heading source line, assign every occurrence to exactly one beat, and use registry ids for speakers, cast, locations, looks and props.
- Dramatic craft feeds direction and performance: in `analysis.json` write `pov_character_id` (the present character whose experience the scene follows) and a one-line `dramatic_question`; in each beat write `objective`, `obstacle`, `tactic`, `subtext` and `value_shift` (`from->to`). Set `character_id` on every action occurrence you write. `hook`, `turn` and `reveal` beats need a `value_shift`. Infer these only from the script's actions, lines and context; they are interpretation, not new canon. Leave a field empty when the script gives no evidence.
- The first story beat must use `beat_type=hook`; later `hook`/`turn` beats must support the target's at-least-every-30-seconds pacing (`reveal` and other types do not count, so a turning point meant to carry the rhythm is typed `turn`). Direction reads these story beat types, not `shot_function`.
- A SceneSpace is the place: walls, a box in `entities` for every piece of furniture someone sits, lies or works at (`support: true` on what a person can sit or lie on, a bed, chair, step or crate used as a seat, and nothing else), and a named `character_mark` wherever the script has someone start, walk to or come in by. Two marks never share a point. It holds no cameras.
- Never infer kinship, ownership or object contents from a gesture or ambiguous pronoun. Keep unresolved identity and motive in open_questions. Cross-check the logline against identity_baseline and explicit script lines.
- For direct handoffs stage both actors within arm reach on the same beat. Put approach before contact, departure after it. Give important listener reactions time before the next reveal.
- `staging.json` says who is where: the mark each character starts on and, by beat, each walk, sit, rise, entrance and exit the script writes. Every shot's positions follow from it, so a move left out leaves that person where they were.
  - Good: 他起身走到门口 → `{"beat_id":"S001_B003","character_id":"chr_zhou","anchor_id":"mark_door","posture":"stand"}`.
  - Bad: a move for a gesture that does not take the character anywhere.
- Reuse a catalog entity or look by writing it under its catalog id; a new one gets a new id.
- Each scene's `analysis.json` also carries the director's plan for it, drawn against the set: `axis`, `blocking`, `emotional_arc`, `size_rhythm`. Every shot of the scene is filmed to this plan.
- Exactly one protagonist. Keep stable identity, stable appearance, per-look changes, scene state and production proposals in their own fields.
- Each scene's `breakdown.json` carries its state sheet: `story_time`, `weather`, `light`, `atmosphere`, `set_dressing` and `cast_state` (one row per present character: `character_id`, `look_id`, `hand_props`). Decide them for the whole episode at once so time of day, weather, looks and carried props follow on from the scene before.
- A location look is reused by several scenes, so it holds only what is true at any time. Anything that depends on the hour or the event (light, sound, mist, crowds, posted notices, things left lying about) goes in that scene's state sheet. A place that is rebuilt or redecorated gets a second look.
- Anything the script has someone pick up, put down, take off, put on or hand over is a prop, never part of `visual_identity`, a look's `wardrobe` or `accessories`.
- Write only scenes in the turn's writable list; other scenes are read-only during incremental reparse.
