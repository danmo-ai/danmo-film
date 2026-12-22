# film-story

Author Film story artifacts from the artifact templates. Direction starts only after the story gate passes. Do not approve or accept.

## Rules

- Templates are read-only. Use `template_list` to get the templates. Write each candidate to its template path. The template file is the only product source.
- `script.txt` is the locked episode script. `pipeline.json` is the server-owned episode index; never edit its locked scene boundaries, source lines, hashes or ids.
- `catalog.json` is the authoritative series plus retained episode catalog. A unique name/alias match must be reused with its exact id and inherited scope/owner. New entities stay `scope=episode`; never promote them.
- Story files: `artifacts/story.json`, `artifacts/scenes/<scene_id>/breakdown.json`, `analysis.json`, `beats/<beat_id>/beat.json`, and `space.json`. Beat ids are episode-wide unique: prefix each with its scene id (e.g. `S001_B001`); never reuse `B001` in another scene because shots reference beat ids without a scene prefix.
- Entity files: `entities/characters/<id>.json`, `character-looks/<id>.json`, `locations/<id>.json`, `location-looks/<id>.json`, and `props/<id>.json`.
- A screenplay-formatted scene already has `dialogue_occurrences` and `action_occurrences` in its `breakdown.json`, parsed verbatim from the script. Keep them, reference their ids from beats, and add the other fields with `merge: true`. The server sets `speaker_id` where `speaker_name` equals a character name or alias; when it cannot, add that name to the character's `aliases`.
- Copy occurrence text verbatim from its own source lines. Cover every non-heading source line, assign every occurrence to exactly one beat, and use registry ids for speakers, cast, locations, looks and props.
- Dramatic craft feeds direction and performance: in `analysis.json` write `pov_character_id` (the present character whose experience the scene follows) and a one-line `dramatic_question`; in each beat write `objective`, `obstacle`, `tactic`, `subtext` and `value_shift` (`from->to`). `hook`, `turn` and `reveal` beats need a `value_shift`. Infer these only from the script's actions, lines and context; they are interpretation, not new canon. Leave a field empty when the script gives no evidence.
- The first story beat must use `beat_type=hook`; later `hook`/`turn` beats must support the target's at-least-every-30-seconds pacing. Direction reads these story beat types, not `shot_function`.
- Exactly one protagonist. Keep stable identity, stable appearance, per-look changes, scene state and production proposals in their own fields.
- Respect the turn's writable scene list; unchanged scenes are read-only during incremental reparse.
- Write all files of a scene (breakdown, analysis, beats, space, new entities) with one `artifacts_write_many` call instead of one `write` per file. Use `edit` only for small repairs.
- Use `story_brief` to re-read the current story as one table instead of reading artifact files one by one.
- After every candidate write, call `gate_story`. Repair from findings. Do not approve or accept.
- A later story review turn uses the review rules in that turn's goal. Repair the current story artifacts against those rules, then run `gate_story` again.

## Tools

- `template_list` returns the Film templates
- `read_file` / `write` / `edit`
- `artifacts_write_many` — `{files: [{path, content, merge?}]}` under `artifacts/` or `entities/`; `merge: true` patches top-level fields of an existing file
- `story_brief` — compact story table
- `gate_story`