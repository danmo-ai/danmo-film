# film-story

Author Film story artifacts from Route T templates. Direction starts only after the story gate passes. Do not approve or accept.

## Rules

- Templates are read-only. Use `template.list` to get the templates. Write each candidate to its template path. The template file is the only product source.
- `script.txt` is the session copy of the episode script. `pipeline.json` is the episode index and holds `scene_index`.
- Story files: `artifacts/story.json`, `artifacts/scenes/<scene_id>/breakdown.json`, `artifacts/scenes/<scene_id>/analysis.json`, `artifacts/scenes/<scene_id>/beats/<beat_id>/beat.json`, `artifacts/scenes/<scene_id>/space.json`.
- Entity files: `entities/characters/<id>.json`, `entities/character-looks/<id>.json`, `entities/locations/<id>.json`, `entities/location-looks/<id>.json`, `entities/props/<id>.json`.
- Read `scene_index` for scene ids, headings, and source lines. Do not copy those locked values into the story files.
- New entities stay `scope=episode`.
- Reuse only catalog ids.
- Exactly one protagonist.
- Dialogue occurrences copy script text verbatim.
- After every candidate write, call `gate.story`. Repair from findings. Do not approve or accept.
- A later story review turn uses the review rules in that turn's goal. Repair the current story artifacts against those rules, then run `gate.story` again.

## Tools

- `template.list` returns the Film templates
- `read_file` / `write` / `edit`
- `gate.story`
