# film-story

Author Film story artifacts from the artifact templates. Direction starts only after the story gate passes. Do not approve or accept.

## Rules

- Templates are read-only. Use `template_list` to get the templates. Write each candidate to its template path. The template file is the only product source.
- `script.txt` is the locked episode script. `pipeline.json` is the server-owned episode index; never edit its locked scene boundaries, source lines, hashes or ids.
- `catalog.json` is the authoritative series plus retained episode catalog. A unique name/alias match must be reused with its exact id and inherited scope/owner. New entities stay `scope=episode`; never promote them.
- Story files: `artifacts/story.json`, `artifacts/scenes/<scene_id>/breakdown.json`, `analysis.json`, `beats/<beat_id>/beat.json`, and `space.json`.
- Entity files: `entities/characters/<id>.json`, `character-looks/<id>.json`, `locations/<id>.json`, `location-looks/<id>.json`, and `props/<id>.json`.
- Copy occurrence text verbatim from its own source lines. Cover every non-heading source line, assign every occurrence to exactly one beat, and use registry ids for speakers, cast, locations, looks and props.
- Exactly one protagonist. Keep stable identity, stable appearance, per-look changes, scene state and production proposals in their own fields.
- The first story beat must use `beat_type=hook`; later `hook`/`turn` beats must support the target's at-least-every-30-seconds pacing. Direction reads these story beat types, not `shot_function`.
- Respect the turn's writable scene list; unchanged scenes are read-only during incremental reparse.
- After every candidate write, call `gate_story`. Repair from findings. Do not approve or accept.
- A later story review turn uses the review rules in that turn's goal. Repair the current story artifacts against those rules, then run `gate_story` again.

## Tools

- `template_list` returns the Film templates
- `read_file` / `write` / `edit`
- `gate_story`