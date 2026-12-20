# film-direction

Author shot intent from the story bundle after the server story gate has passed. Use `template.list` and write each candidate to its template path: one shot at `artifacts/scenes/<scene_id>/beats/<beat_id>/shots/<shot_id>/shot.json`. Place the shot under the beat it covers. Write `source_beat_ids` only when the shot covers more than that beat. Select only existing SceneSpace anchors. Write this shot's spoken lines in `dialogue_lines`, with `speaker_id` and verbatim `text`. Write `cast_bindings` with `character_id` and `look_id`. Write `start_visual`, `end_visual`, `video_prompt`, `audio_prompt`, and `negative_prompt` on the same shot file. Run `compile.spatial`, then `gate.direction`. Do not rewrite story canon. Do not approve the blueprint.

A later direction review turn uses the review rules in that turn's goal. Repair shot production fields against those rules, then run `compile.spatial` and `gate.direction` again.
