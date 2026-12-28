# AGENTS.md — Danmo Film

Operational guide for contributors and coding agents.

## What this is

**Danmo Film** — long-form video workbench (script parse, storyboard, episode timeline, assemble, asset management).

**Danmo Make** (and cloud vendors) are **peer generation providers** for LLM, image, short video and speech (Make: image, video and speech only) — the same role as a cloud API. Film downloads result bytes, stores them locally, merges/edits, and owns the gallery. There is **no asset回传** to Make.

| Product | Repo | Role |
|---------|------|------|
| Make | `danmo-ai/danmo-make` | Local image / video / audio generation API |
| Film | `danmo-ai/danmo-film` | Narrative workbench + Film asset SoR |
| Work | `danmo-ai/danmo-work` | Long-horizon AI work agent |
| Inbox | `danmo-ai/danmo-inbox` | AI email stream organization |

## Quick reference

| Item | Location |
|------|----------|
| API entry | `rust-server/` (Rust REST, catalog, blueprint authoring, library SoR; :7803) |
| Blueprint rules | `rust-server/skills/` (`film-story`, `film-direction`), compiled into the stage prompts by `rust-server/src/stage_calls.rs` |
| Templates | `docs/template-schema.md` |
| Frontend | `frontend/` (Vite :5803) |
| Generation | `rust-server/src/generation.rs` via `model-client` |
| Film assets | `{workspace}/assets/` (`fas_*`) + `/api/assets` |
| Settings | `~/.danmo-film/config/settings.json` + `/api/settings` |
| Dev ports | API **7803**, UI **5803** |
| Go tree | `cmd/danmo-film/` and `core/` stay in-repo as a frozen reference; the live API does not start or read them |

## Architecture

```
Film UI / API  (rust-server :7803)
 ├─ /api/assets/*                 → Film asset store (SoR)
 ├─ /api/long-video/*             → series / episodes / assemble
 ├─ /api/script-parse/*           → story, direction intent, intent review, direction execution and optional review calls
 ├─ /api/productions/*            → blueprint, media, previz
 └─ /api/images|audios/*, /api/jobs/* → model-client peer and job log (video is submitted under /api/productions/*)
        ├─ stage fas_* inputs to provider for the job only
        ├─ submit create/edit
        └─ ingest result bytes → fas_* (never upload finals back)
```

## Local storage

Film is local-file-first. Authoritative project data lives in plain JSON files. SQLite holds the asset index.

```text
<workspace>/                     # default ./db
  library/
    series/<seriesId>/
      series.json                       # series metadata; no episode link list
      seasons/<NN>/season.json
      seasons/<NN>/episodes/<episodeId>/
        episode.json
        pipeline.json
        artifacts/                      # story and shot products
        entities/                       # episode-only entities
        records/<kind>__<id>.json       # shot groups, takes, bindings, production state
        previz/
      entities/                         # series master entities
        characters/<chr_id>.json
        character-looks/<clk_id>.json
        locations/<loc_id>.json
        location-looks/<llk_id>.json
        props/<prp_id>.json
      adaptation/                       # novel sources, bibles, plans, candidates
      artifacts/timelines/              # compiled timelines
    .history/<timestamp>/<seriesId>/
      <collection>/<entity_id>/         # deleted entity.json + manifest.json
  logs/model-calls.jsonl
  logs/activity.jsonl
  logs/jobs.jsonl
  authoring/                            # per-episode blueprint working copies
  worlds/
  renders/
  assets/                               # fas_* media bytes
  film.db                               # film_assets table only
```

Deleting a series entity (after name confirmation) moves its JSON to `library/.history/` with a `manifest.json` instead of hard-deleting. Look files, reference images and asset rows stay.

Entity JSON carries `scope` (`series` | `episode`) and `owner_episode_id`. Promotion is an explicit server operation (sequential writes, not atomic): it writes the full entity and selected looks to the series master catalog, converts the episode registry entry to a same-id `reuse` reference, and reopens affected blueprint approval. New episodes read series masters plus their own entities, never another episode's private directory. Episode-scoped entities are only reusable by their owning episode.

**No artifact versions.** Saves overwrite the current JSON file atomically. There are no `versions/`, `manifests/`, `current/`, journals, revisions, active version fields, or optimistic revision conflicts. Stored hashes only detect changed or stale inputs. Artifact refs are `kind + series_id + artifact_id`. Logs are append-only JSONL and folded on read.

Settings file `~/.danmo-film/config/settings.json` is version 2: `defaults`, a `providers` map and `model_params`. Each connection stores `catalog_provider_id`, endpoint fields (`base_url`, `media_base_url`, `protocol`, `auth_style`), `film_vendor`, credentials, and models keyed by id with `enabled`, `type` (`chat` / `image` / `video` / `speech`) and model-client `metadata` (`ProviderModelMetadata`). Saving a catalog model converts the models.dev record into model-client `ProviderModelMetadata` for chat, image, video, and speech alike. Enabled chat models are resolved with the connection protocol and auth style, and the host maps catalog provider plus canonical model onto a dialect that is saved on the model. Enabled media models save the model-client `protocol_id`. Submit reads those saved fields, deriving a missing media `protocol_id` from the vendor. An enabled chat model with an unknown protocol, or an enabled media model with no protocol mapping, fails the save. Submit reads those saved limits and fails if a chat model has no context/output. Add providers from the models.dev catalog; enable catalog or live-refreshed models. Same catalog provider may be added twice (Plan vs API) and distinguished by name. Create page uses `provider_id/model_id`. Fail loud — no silent cross-vendor fallback (known gap: an empty `defaults.chat`, or a model name without `/`, falls back to a default model). Live refresh: Make `GET /api/models?installed=true&media=`; DashScope `GET …/compatible-mode/v1/models`; Volcengine / MiniMax / OpenAI `GET …/models`. Refreshing the models.dev index cache rewrites `providers-index.json` from upstream, then appends the local `danmo-make` provider entry.

## Video providers

**Settings version 2 + `model-client`.** Submit reads the saved connection and model metadata (`protocol_id`, credentials); video limits come from the capability records below. Unknown protocol or missing chat context/output fails loud. Jobs route by `provider_id/model_id`.

```
Film UI / API  →  rust-server generation  →  model-client
                                              ├─ video → Make / Volcengine / DashScope / MiniMax
                                              ├─ image → Make / Volcengine / DashScope / MiniMax / OpenAI Images
                                              └─ speech → Make / Volcengine SeedAudio / DashScope Qwen TTS / MiniMax / OpenAI-compatible
```

**One video request planner** (`video_plan.rs`) serves both preview and submit. It picks the duration tier, resolution and aspect from the output size (series, then episode, default `720x1280`), collects references, turns native audio off when the lines are dubbed, and blocks submit when a reference-mode shot's cast look has no reference image or the model cannot take what the shot needs. Per-model facts live in `video_capabilities.json` (keyed by protocol and model id; date and `:variant` suffixes also match); a user can override or add them with `providers.<id>.models.<model>.capability`. An unlisted model gets no duration limits and a preview warning, except Make, which fails because its fps is unknown. For video, `model-client` sends every field it is given or returns an error; image and speech requests can still drop fields. A new capability entry has to pass `every_listed_model_accepts_what_the_planner_sends`.

**The video prompt is compiled, not authored** (`video_prompt.rs`), in the dialect of the model's protocol. It declares each reference image and what it controls (order scene, character, prop, with the scene last for Make; over the model cap, extras and props are dropped first and a dropped cast image blocks), then repeats identical scene, character and prop lock lines in every shot of a scene, then writes the shot itself. Entity text edited in the workbench wins over the script registry. Only Make has a negative prompt field; for other models the list is written into the text. A new field meant to reach the model needs a case in `every_prompt_field_reaches_the_model`.

Vendor calls use the native async (or sync-image) HTTP API. Model lists come from live refresh or the catalog. Film stages `fas_*` inputs for the job only, then downloads result bytes into the local asset library.

### Shot continuity, grouping and control modes

Every shot carries narrative content plus structured continuity fields:

| Field | Meaning |
|-------|---------|
| `spatial_intent` | selectable SceneSpace anchors: camera station/target, ordered axis endpoints, character entry/exit marks, hand props and presence. This is the authoring input |
| `spatial` | compiled geometry: CameraSetup, ordered AxisDefinition, real character start/end positions. `blocking` is only the derived view used by prompt rendering |
| `transition_in` | seam with the previous shot: `kind` (`hard_cut` / `cut_on_action` / `match_cut` / `insert` / `dissolve` / `fade` / `sound_bridge`), `continuity` (`narrative` / `pixel_frame` / `pixel_video`), `motivation`, `handoff` (`group_merge` is stored but unused) |
| `shot_size` / `camera_angle` / `camera_move` | intent-pass camera grammar, locked with the other structural fields. Sizes: `extreme_wide`, `wide`, `medium`, `medium_close`, `close`, `extreme_close`, `insert`, `empty`. Angles: `eye`, `high`, `low`, `overhead`. Moves: `static`, `push_in`, `pull_out`, `pan`, `track`, `handheld`; `compile_spatial` rejects a move the selected stations cannot perform (push ends closer to the target, pull farther, push/pull/track need a second station, static/pan keep one, handheld takes either) |
| `composition` / `performance` | execution-pass craft. `performance` is `[{character_id, action, emotion, subtext}]` for bound cast only; the gate rejects rows for unbound characters or without a visible action |

Story craft feeds those choices: `analysis.json` carries `pov_character_id` and `dramatic_question`, and each beat carries `objective`, `obstacle`, `tactic`, `subtext` and `value_shift` (`from->to`). They are interpretation inferred from the script, never new canon; the story gate blocks an unknown POV id and reports a malformed shift on any beat, and a missing one on hook/turn/reveal beats, as minor findings. A new character or prop whose name and aliases never appear in the script also gets a minor finding.

`control_mode` (`reference` default, or `keyframe`) is recorded but does not change generation. Pixel continuity (`transition_in.continuity`) makes a group depend on the previous one and continue from its tail frame or clip. Within a scene, `check_shot_seams` blocks an undeclared re-entry and unmotivated changes of posture, hand props, mark, or screen side from left to right, and the direction gate requires a motivation for pixel continuity; axis crossing is blocked only within a shot. `check_episode_pacing` checks the short-drama contract (hook within 3s, a `turn`/`hook` typed beat at least every 30s) using `beat_type` from the story bundle.

**Series scope is authoritative, never an LLM choice**: the parser always receives the series library as a reference catalog, plus the episode's own previous entities when the reparse checkboxes allow it. `normalize_entity_ownership` copies the catalog scope onto reused entities — reusing an episode-scoped entity never promotes it — and forces every newly created entity to `episode`; the story gate blocks a new entity that duplicates a catalog name. Promotion to the series library is only the manual 提升到全剧 action. Duplicate catalog names resolve to the series-scoped entry instead of disabling reuse, and props are matched by name too, so re-parsing stops minting duplicate entities.

**Current artifact files**: story, scene, beat, shot, and entity products are separate JSON files matching `docs/template-schema.md`. Episode story products are `artifacts/story.json` plus, under `artifacts/scenes/<scene_id>/`, `breakdown.json`, `analysis.json`, `space.json`, `beats/<beat_id>/beat.json` and `beats/<beat_id>/shots/<shot_id>/shot.json`. Shot dialogue and generation prompts live on that shot file. `pipeline.json` keeps the episode index. Loaders assemble those files for the workbench. Saves rewrite the artifact files. The Go snapshot tree under `pipelines/` is reference data only.
**Each scene is authored on its own** (`authoring.rs`, `stage_calls.rs`, `episode_plan.rs`): there is no agent and no tool loop. Each call gets the stage rules, the matching templates and everything it needs in one message, and replies with one JSON object, limited to the paths that call owns; execution and review reply with shot fields only, so locked structure cannot be changed. Story is one setup call (story map, registry, scene headers and one set per place) followed by one call per scene (analysis and beats). The server divides the target running time over scenes and beats by their script lines and asks for one story repair while that estimate leaves over 27s without a hook or turn; that estimate never blocks. Direction intent is one call per scene, and a scene running over 60s is split into parts by beats; the server numbers the shots. Execution runs in batches of six shots, review in batches of 30, and at most eight calls are in flight. The server writes the replies, runs the stage gate and, while it blocks, asks for a fix of only what the findings name (intent repairs go scene by scene, and may change a beat's type when pacing is the finding), at most three times (two more while every open finding is one it has not seen), then fails the job. Review calls run only when `defaults.blueprint_review` or the request's `review` is true. A run whose script changed before the save is discarded. The job result reports `repair_turns` (the stages that needed a repair) and what each review changed (`reviews`). Blocking findings still prevent approval.
**The server settles what needs no judgement** (`settle.rs`), before the intent gate: a shot naming a set nobody built moves to its scene's set; a missing or paraphrased `excerpt` is taken from its source lines; `cast_bindings`, `shot_function`, `control_mode`, the seam's `kind` and `continuity` and empty lists are filled when the intent call leaves them out; a shot too short for its lines is lengthened, and durations are fitted to the episode budget and hook/turn spacing; a camera that cannot frame its cast, cannot make its move or swaps screen sides across a cut takes another lens, station or target of the same set, and a move no station pair allows becomes static. Characters marked on one point are spread 0.6m apart. Each of these leaves a passing plan alone.
**Blueprint jobs are observable and replayable**: each stage advances the job phase and progress, job snapshots fold from `logs/jobs.jsonl` so restarts keep task history, and the job stores its request (without script text or pipeline payloads). Retrying a parse job starts a forced blueprint authoring job with that request and retrying a previz job reruns previz for its group; video, image and audio jobs cannot be retried and are resubmitted from the workbench. A parse retry continues from the last stage that passed its gate (story, intent, execution) while the script, contract, target, profile, scene selection and instruction are unchanged (`authoring/<episode>/checkpoint.json`); before each checkpoint pointer advances, the committed `artifacts/`, `entities/` and `pipeline.json` are saved under `authoring/<episode>/.stage-snapshots/<stage>/` and restored on resume, so partial writes from a failed later stage never leak into a resumed run (checkpoints without a snapshot restart clean, and snapshots are deleted on success). A fresh generate starts over. An unregistered prop id in shot intent is removed before the intent gate, and a quotation mark in `identity_baseline` is a minor finding.
**Scene staging**: a scene's `staging.json` states who starts on which named position and, by beat, who walks, sits, rises, enters or leaves. A shot writes only `spatial_intent.framed` and `side` (with its size, angle and move). `staging.rs` derives every shot's marks, cast and camera anchors (`V_` prefix, rebuilt each pass and hidden from prompts) before the intent gate, keeping the camera on one side of the line between characters and turning each character to the nearest other one; the stored `spatial_intent` then has the same fields as before, so compile, previz and the editor are unchanged. Scenes without `staging.positions` (earlier episodes) keep their authored marks and camera anchors.

**Shared world sets**: `worlds/<world_id>/world.json` holds `sets` (`set_id`, `name`, `description`, `parent_id`, `location_names`, `fixtures`), and only grows. After a blueprint, `GET/POST /api/long-video/episodes/:episode_id/world-proposal` lists what the episode's spaces would add; the operator picks on the worlds page and the server copies geometry from the episode's own spaces. Fixtures are space entities without `prop_id` whose name is not a registered prop; movable props stay with the episode. Named positions (`character_mark` anchors without a character) join a set too. A space on a set (its `world_set_id`, else a matching place name, else at least two and half of the set's fixtures under the same id and name) gets the set's fixtures before every gate, and the world's geometry wins; story calls of a bound series are shown the sets. A series with no sets sends the same prompts as before. Episodes already authored keep their own spaces until regenerated.
**Rollback invalidates everything after the edit**: changing a shot, SceneSpace, repaired blueprint, rewritten blueprint, or bound world reopens approval and supersedes shot groups, takes, guide bindings, and the compiled timeline. Those stages run again after the blueprint is approved. The previz packet exports `render_conventions` (metric Z-up, `sensor_fit=HORIZONTAL`, FOV rule, cut-away walls, 1.75 m proxies) because a DCC's portrait AUTO sensor fit would crop the cast.

**Blueprint approval confirms that stage's artifacts**: approve reruns the story and direction gates, sets production status to `blueprint_approved`, and records the same confirmation on the episode pipeline. The episode workbench is where those artifacts are inspected. The series confirmation dialog shows the stage summary and current gate findings. Reopening the blueprint clears that confirmation. Previz bind and media submit check that status and refuse superseded groups. A take that finishes while the blueprint is unapproved or its group superseded is stored but not attached; group ids are stable, so each group also carries the `compile_id` that published it and a take attaches only to the compile that paid for it. `fas_*` asset ids remain content-addressed.
**LLM requests and reuse**: a stage's system message (rules and templates) is byte-identical across runs, so providers that cache by prefix reuse it; the run instruction sits in the user message. Calls stream, ask for a JSON object where the dialect supports it, and turn thinking off unless `defaults.blueprint_thinking` or the request's `thinking` is true (a dialect that forces thinking keeps it). Stage replies are validated for their top-level container (`files`/`shots`/`findings`): a bare JSON array is wrapped into its container key, and broken JSON or an empty `{}` shell is retried with the specific contract error before stage gates run. Execution and review shot patches drop `performance` rows whose `character_id` is outside the locked `cast_bindings`, since structure cannot change to admit them. Intent shot file paths are canonicalized from `source_beat_ids`, beat ids in the path or source-line overlap with beats, with concrete example paths in coverage retries. **Reparse is diff-based and contract-bound**: a scene reuses content only when its ordinal and source hash match, the hand-bumped `CONTRACT_VERSION` matches and every `preserve_*` flag is on, so a prompt edit does not invalidate anything unless that constant is bumped. When an edit elsewhere shifts line numbers, an unchanged scene's artifacts are relocated; inserting or reordering scenes regenerates the displaced ones. `only_scene_ids` unset means the changed scenes, and a list must include all of them. A forced reparse with no instruction and no changed scene makes no content-generation calls. A changed target duration or director profile keeps the story and reruns direction only.

Settings `defaults.story_llm`, `defaults.direction_llm` and `defaults.review_llm` optionally pin a model per stage (otherwise the run model, otherwise `defaults.chat`). Each blueprint call is logged to `model-calls.jsonl` with `operation=blueprint` and `step=<stage>`, and each gate check as a `kind=gate` row, so model runs report tokens, time, gate checks and first-pass per stage.
**Direction is LLM → deterministic spatial compile → LLM**: pass A writes editorial intent and selects existing SceneSpace anchors. `compile_spatial` computes the camera path, screen side, entry/exit and, for character axes, the A/B side; facing is fixed to `toward`. Pass B writes execution prose against that locked table and may not override it. A scene heading is a line starting with 内景, 外景, INT or EXT, or 第N场 followed by a separator or a time or place word. Without scene headings or `scene_hints` the whole script is one scene; splitting prose needs the normalize endpoint. A non-positive target duration fails up front, the preview warns on a mismatch over 15% and the intent gate enforces the budget. Any scene without a valid SceneSpace, or naming a `space_id` no `space.json` defines, fails the story gate.

**Shot intent is reviewed before it locks**: after intent is written, the gate reads the structure while one model call per scene reads the shots against the script for what rules cannot judge (story props, sit/lie, unexplained changes between shots). Both lists go to one intent repair, and the gate confirms. Model findings are not re-checked by the model. `defaults.blueprint_intent_review` is on unless set to false.

**Screenplay facts are read without a model** (`script_scan.rs`): `角色名：台词` (with OS/VO marks), action lines and the author's camera directions. Leading document headers before the first scene heading (`第N集`/`第N章` titles, markdown headings, metadata labels such as `编剧：`) stay inside the first scene's contiguous range without forming a prelude scene and are exempt from occurrence coverage; narrative prose before a heading still forms a `场头前引文` scene. A scene with spoken `角色名：台词` lines gets complete verbatim occurrences prefilled by the scanner (action lines including ones with quoted speech become action occurrences); only pure prose without standard speech lines is authored by the model. Server prefill is restored after setup, scene and repair replies so a model patch (objects merge, arrays replaced, null removes a key) can never delete or renumber it; numeric strings in line numbers, durations, lens and coordinates are read as numbers. The run preview estimates the running time (speech at `speech_chars_per_sec`, default 4.5, plus 2.5s per action) and warns when it misses the target by more than 15%. The intent gate blocks a shot too short for its lines and a script camera direction, on a line some shot covers, that no shot honors; the execution gate blocks prose that cuts inside one take.
**Script normalization for existing scripts** (`POST /api/script-parse/normalize`): prose without scene headings is split **by line reference** — the model returns ranges, the server slices the original lines, and contiguous complete coverage is enforced, so canon cannot drift. An explicit instruction runs a rewrite with dialogue-drift reporting. The resulting `scene_hints` are accepted by the parse / blueprint / reparse entries and the workbench drops them as soon as the script text changes (the server only checks line coverage). The workbench exposes this as the "整理 / 切场剧本" tool (`LongVideoScriptTools.vue`).

**Director profiles** (`GET /api/script-parse/director-profiles`): functional presets — `default`, `hook_fast`, `emotional_close`, `action_clean`, `noir_tension`, `slice_of_life` — picked before the model runs: the request's `director_profile_id`, else the saved one, else `default`. The preset prompt is injected into both direction passes together with its measurable `DirectorGrammar` (average shot length range, minimum share of medium_close-or-tighter shots, establishing policy). `lint_craft` (`craft_lint.rs`) checks that grammar plus establishing views where the profile asks for them, emphasis on hook/turn/reveal beats, jump cuts, size variety, listener reactions, camera angle against the station's real pitch, and performance notes on close shots. Its findings are `minor` and never block: the direction review call lists what remains, and the stage gates report a `craft.score`. They are deliberately functional rather than named after real directors: a name is a weak instruction and a content-filter risk.
**Scene staging comes before shots**: each scene's story call writes `axis`, `blocking`, `emotional_arc` and `size_rhythm` into `analysis.json` against the set, so every part of the direction call reads the same plan from the story brief, which also suggests coverage per beat type. `lint_craft` also notes crossed lines of action, sub-30-degree cuts, one-sided singles and actions video models render badly. All of these are `minor` and never block.

**Models write only judgements**: a shot names its dialogue by `occurrence_id` and the server brings the words, speaker and visibility, marking a speaker the shot does not place as off camera; a catalog id means reuse, so no `decision` or `existing_*_id` is authored; a beat's `source_event` is quoted from its occurrences; and `video_prompt` covers only what happens after `start_visual`.
**Generation groups (镜头组)**: one shot is still one editorial camera take. A group is one video submission: when the model can cut (`multi_shot` in `video_capabilities.json`, overridable by the saved model's `capability.multi_shot`), `grouping::pack` joins up to 6 adjacent shots of the same scene, location look, SceneSpace and character looks, within the model's longest duration and reference-image count, and prefers not to split a beat. A time skip is a new scene. Dissolves, fades, pixel continuity and `keyframe` shots stay alone. The prompt states the shared setup once and then each shot in its time window with hard cuts; the approved still of the first shot is a composition reference, not a first frame. Series `shot_grouping: "off"` submits every shot by itself. A group that already has a still, guide clip, submission, take or acceptance keeps its shots; the others are repacked on the next preview.

**SceneSpace is the shared spatial SoR**: metric Z-up entities and anchors (`camera_station`, `camera_target`, `character_mark`); compile produces start and end camera poses. `spatial_intent` selects existing anchors only; A/B and screen projection are computed. the direction review, when enabled (`defaults.blueprint_review`, off by default), judges whether execution prose hides a cut, the direction gate rejects a shot that spans scenes, and `check_shot_seams` rejects unmotivated same-space jumps. The EDL does not rerun seam checks. The scene panel edits/imports SceneSpace JSON, which reopens the episode blueprint and supersedes all groups and takes.

**White-model previz is a deterministic server render, with no model call**: after blueprint approval, the workbench 生成白模 action starts a `previz` job that prepares only its group from the `previz_handoff.v1` data (live handoff, that group's `shot_config`, read-only shared world), so another shot's compile error cannot block it and the shared package is left alone (the full handoff lists such groups under `skipped`), runs `previz_blender.py`, rechecks blueprint approval and the live group id, and binds the result by tier (`previz_handoff::tier`). Every render keeps one opening frame per camera setup (`guide_stills`); a group where the camera or someone moves (`video`) also gets a clip, validated with ffprobe, written to `validation.json` and bound as `guide_video_asset_ref`. A fixed group with two or more people is `still`; a single person in a fixed frame is `none` and renders stills only if asked. Renders take turns, a second click joins the running job, cancel and a frame-based timeout kill the whole Blender process tree, and `blender.log` keeps the output. The render keeps metric Z-up, `sensor_fit=HORIZONTAL`, cut-away walls, 1.75 m standing stand-ins and one continuous take per shot (a group renders each shot and joins them with hard cuts), checks projection with `world_to_camera_view` at the first and last frame, and writes `####` frames (deleted after encoding). Camera and cast are keyed on every frame: the camera re-aims each frame (handheld adds a fixed small shake, and a pan stays on its station and turns with its subject's head), and a character who changes marks gets up, turns to the travel direction, swings two legs and settles. Occlusion, a path through furniture, leaving frame mid-shot, overlapping figures, walking over 2 m/s and a pan with nothing to aim at are reported as `guide_video_warnings` on the group and never fail the job. Shot size wins over coverage: a tight size frames its subject, the rest of the cast may be out of frame, and only a missing subject or on-camera speaker is warned about. Each character is a gray shade, the same one in every shot of the episode (`cast_shades`; no hues, which could leak into generated video) with a front marker for `heading`, and the mark's `posture` (`stand` / `sit` / `lie`, compiled with `support_z` and `heading` in `mark_pose.rs`; the framing gate uses the same head height). On Linux Blender runs under `xvfb-run`; without it a display is required, and a server with neither fails loud. Binding is not acceptance. One clip = one group, with one cut per shot (`previz_cut_count` must match); Manual upload remains available and replaces the stills. The control level is L2 with a guide video, L1 with stills, else L0.
**What is submitted follows the model**: the clip goes as the reference video when the model takes one; otherwise the stills go as reference images when it takes those and no first frame is used; otherwise the prompt carries only text. The prompt says the white model decides camera, left and right, facing and movement, never looks. No video model has been run against these references yet.
The renderer keeps metric Z-up geometry: entity `position` is the base centre (z is the standing elevation), `kind=wall` is a floor-plus-posts cutaway that starts at the ground, standing character proxies stay upright, and `sensor_fit=HORIZONTAL`.
**Media generation stays on deterministic APIs**: compile, submit, ingest, and EDL are server operations. There is no `film-media` skill.
**Presence is modeled, not assumed**: `blocking.enters` / `blocking.exits` record on-screen arrivals and departures. `check_shot_seams` (`continuity.presence_handoff`) flags a character who exits in one shot and is back in the next without a declared re-entry, and the compiled prompt states the exit explicitly ("本镜之后不再出现").

**Scene state sheet**: the story setup call decides, for the whole episode at once, each scene's `breakdown.json` `story_time`, `weather`, `light`, `atmosphere`, `set_dressing` and `cast_state` (`character_id`, `look_id`, `hand_props`); per-scene story calls read all sheets. A location look holds only what is true at any time, because several scenes share it, and anything a character picks up or takes off is a prop, not part of an appearance. `cast_present` follows `cast_state`, a `cast_bindings` row without `look_id` takes the scene's, and a prop is worn (`worn_props`) in a shot only where that shot's marks write it, never carried over from the sheet or the previous shot; worn props join `prop_ids`. Marks record nothing held: what is in a hand, and every pick-up and put-down, is told by the shot text from the script, and direction calls do not see the sheet's `hand_props`. Blueprints without `light` still compile from the look and `staging.key_light`.

**Code blocks only what is mechanical**: ids, coverage, timing, geometry and file shape. Judgements about wording (a hidden cut, hard-to-generate actions) belong to the model's skill and review rules, not to word lists in gates. The one word list left, script camera directions, only leaves a minor note.

**Guide video** (`guide_video_asset_ref`, `POST /api/productions/episode/:episode_id/media/groups/:id/guide-video`): a validated Film video asset binds to a group and is sent as `reference_video`. It needs a model that accepts reference video and replaces the first frame. Nothing restricts what the model takes from it; cast reference images still come from the entity registry. The guide is not hashed or compared by media review. Media review is advisory, and takes are adopted only by human acceptance.
**Preview first** (`stills.rs`): each group gets one still (`POST …/media/groups/:id/still`, generated from the group's reference images or bound from an image asset), the episode's stills are cut into an animatic (`POST …/animatic/render`), and after `POST …/media/stills/approve` the approved still is the video's first frame, unless the model takes no first frame, a guide video is bound, or the group continues from an upstream take. A frame-anchored request sends no reference images, because vendors reject mixing the two. The series setting `preview_first` is `on`, `off`, or unset; unset means on when the image protocol accepts reference images. A recompile keeps a group's still but not its approval. A generated still whose description or references changed since shows a warning. The animatic holds a still for as long as its lines need and reports overruns as warnings; the final render stays strict.
**Paid attempts are bounded and checked**: a group allows `max_take_attempts` video submissions per compile (default 3), and the confirmation shows final and billed seconds. Each ingested take records short, black and frozen footage in `state.checks` (`takes.rs`). These are warnings; acceptance stays human.
**Pixel continuity**:
- needs a previous shot and a written motivation; it is meant for a continuous action cut in half, a split oner or a match cut, which the gate does not check;
- the group depends on `depends_on_group_id`'s accepted take and cannot be submitted before it; every other group generates independently;
- accepting the upstream take extracts the tail frame at `duration - 1/12s` instead of the blurred last frame, rejects it when black or blown out, and uses it as the dependent group's first frame; `pixel_video` also sends a 2s tail clip when the model takes reference video. With that clip, a guide video, or a model without first-frame input, the frame goes as a reference image instead;
- the group records `continuation_source_take_id`; when the upstream group accepts a different take, dependent groups with takes go `stale`.

**The EDL cuts takes back to the planned length** (`timeline_build.rs`): video is generated at the model's next duration tier, and each clip's out point is the planned shot duration, extended only as far as needed to finish its dialogue and never past the measured footage. A take generated with native audio keeps its own sound and gets no TTS clips; a silent take needs dubbed audio for every dialogue line or compile fails loud (undubbed voiceover keeps a subtitle and a warning). Dialogue and subtitle cues go on their own EDL tracks in the six-track shape the workbench edits. Render (`timeline_render.rs`) trims, scales to the output size, mixes the tracks, normalizes loudness, burns subtitles (needs libass and a CJK font) and writes an `.srt` next to the video.
**Final cut editing**: the picture track is a ripple track (clips stay end to end) and dialogue, voiceover and subtitles move with the picture they play over. Saving or recompiling marks the render outdated and withdraws final approval. Final approval records `state.final_review_ref` (approver, note, time) on the current render and does not change the production status, so editing can continue. The episode music bed (`music-bed`) is looped to the picture length on compile, animatic and in the editor. Asset files are served with HTTP Range so the browser can seek.
**Artifacts are shown as structured fields**: pages use `LongVideoDataView` (labels from `utils/artifactFields.ts`) with a 查看原文 toggle, and compiled prompts use `LongVideoPromptView`.

Any blueprint reopen supersedes all shot groups and takes. A recompile carries only the still over, unapproved, to the group with the same shot id.

**Not in repo yet:** Kling / 可灵. To add: a `model-client` protocol plus catalog mapping — same settings path; no new abstraction layer. Prefer the vendor’s open-platform pay-as-you-go async API unless a subscription channel speaks that same protocol.

### Token plan vs pay-as-you-go

Vendors often sell **both** a subscription / Token Plan **and** metered API (sometimes plus prepaid video point packs). Film has no billing-type setting: a connection is a host, a key and models, and the cloud account decides which billing lane that Key+URL pair hits. The adapter always speaks the **native async video** protocol.

| Situation | Implication for Film |
|-----------|----------------------|
| Same native video API, different metering (e.g. MiniMax video pack vs balance) | Same adapter; correct Key / balance / pack on the vendor side |
| Subscription uses a **different** Base URL + Key + protocol face (e.g. 阿里 Token Plan `sk-sp-` + token-plan host; 方舟 Coding Plan URL ≠ Seedance data plane) | **Do not mix.** Supported hosts are each vendor's open platform and the DashScope Token Plan. Other plan keys/URLs usually will not work as a drop-in `base_url` swap |
| Wrong Key on right URL (or vice versa) | 401/403, or silent pay-as-you-go charges while believing you are on a plan |

**Pair each key with its own host**: the vendor's open-platform pair, or the DashScope Token Plan pair. A separate “plan adapter” is out of scope unless that plan endpoint is protocol-identical to the native async API.

## Audio providers

Audio jobs carry text plus a vendor voice id and go to a speech model on a version 2 provider connection (submit does not check the model's enabled flag). Voices come from `voices_catalog.json` or the vendor's live list, never a silent cross-vendor default.

- **Volcengine** (`volcengine`): Ark SeedAudio `POST /api/v3/contents/generations`, synchronous result URL. Voice catalog is the documented 豆包语音合成模型 2.0 static list (`rust-server/src/voices_catalog.json`); Ark has no live voice-list endpoint.
- **Qwen Token Plan** (catalog `alibaba-token-plan-cn`): DashScope `POST /api/v1/services/audio/tts/SpeechSynthesizer`, base URL `https://token-plan.cn-beijing.maas.aliyuncs.com`. The regular `dashscope` audio preset targets the open-platform host; model ids stay vendor-owned and live-refreshed.
- **OpenAI-compatible** (`openai`): `POST /audio/speech`, which replies with the audio itself; model-client returns it as a `data:` URL and Film stores it without a download. There is no voice list, so the voice id is typed in. OpenAI's own `tts-1`, `tts-1-hd` and `gpt-4o-mini-tts` shut down on 2027-01-06, and its Realtime replacement is not supported.
- Settings **Models** lists speech models on each connection; default speech model is `defaults.speech` as `provider_id/model_id`.
- Series settings pin a per-series `audio_model` (`provider_id/model_id`); the cast panel uses it for new voice bindings, and the server synthesizes with the character's `voice_vendor_id` and `voice_model_ref`: a series character's from the series, an episode character's from `episode.json`, where `POST /api/productions/episode/{episode_id}/voices/bind` writes it. Narrator voiceover has no voice yet. A synchronous speech reply without an audio URL fails with the vendor's message. If unset, the first enabled speech model is shown. A request without `provider/model` uses `defaults.speech`.

## Commands

```bash
make dev        # API :7803 + Vite :5803 (one-shot)
make stop
make backend    # API only
make health
make eval-blueprint # golden scripts through a running API; needs real LLM keys, spends tokens, not in CI
                    # EVAL_ARGS="--compare <earlier report>" prints token, gate and craft deltas
make test
```

## Hard rules

1. Fail loud — no silent provider fallbacks.
2. Do not import Make engine internals; use HTTP providers.
3. Make / cloud = clip + LLM APIs only. Film owns assemble, edit timeline, and assets.
4. Provider input staging (`stage_asset`) is ephemeral job staging — not ownership transfer.
5. Product name: **Danmo Film** / `danmo-film-*`.
6. Live API code lives in `rust-server/`; vendor protocols go through `model-client`.
