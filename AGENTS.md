# AGENTS.md — Danmo Film

Operational guide for contributors and coding agents.

## What this is

**Danmo Film** — long-form video workbench (script parse, storyboard, episode timeline, assemble, asset management).

**Danmo Make** (and cloud vendors) are **peer generation providers** for LLM / image / short video — the same role as a cloud API. Film downloads result bytes, stores them locally, merges/edits, and owns the gallery. There is **no asset回传** to Make.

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
| Skills | `rust-server/skills/` (`film-story`, `film-direction`, `film-previz`) |
| Templates | `docs/template-schema.md` |
| Frontend | `frontend/` (Vite :5803) |
| Generation | `rust-server/src/generation.rs` via `model-client` |
| Film assets | `{workspace}/assets/` (`fas_*`) + `/api/assets` |
| Settings | `~/.danmo-film/config/settings.json` + `/api/settings` |
| Workspace assets | `{workspace}/assets/` (`fas_*`) |
| Dev ports | API **7803**, UI **5803** |
| Go tree | `cmd/danmo-film/` and `core/` stay in-repo as a frozen reference; the live API does not start or read them |

## Architecture

```
Film UI / API  (rust-server :7803)
 ├─ /api/assets/*                 → Film asset store (SoR)
 ├─ /api/long-video/*             → series / episodes / assemble
 ├─ /api/script-parse/*           → story, story review, direction intent, direction execution, direction review turns
 ├─ /api/productions/*            → blueprint, media, previz
 └─ /api/images|videos|tasks/*    → model-client peer
        ├─ stage fas_* inputs to provider for the job only
        ├─ submit create/edit
        └─ ingest result bytes → fas_* (never upload finals back)
```

## Local storage

Film is local-file-first. Authoritative project data lives in plain JSON files; SQLite keeps only the asset index.

```text
<workspace>/                     # default ./db
  library/
    series/<seriesId>/
      series.json                       # series metadata; no episode link list
      seasons/<NN>/season.json
      seasons/<NN>/episodes/<episodeId>/
        episode.json
        pipeline.json
        artifacts/
        entities/
        scripts/ records/ reviews/
      entities/                         # series-wide + episode-only entities
        characters/<chr_id>.json
        character-looks/<clk_id>.json
        locations/<loc_id>.json
        location-looks/<llk_id>.json
        props/<prp_id>.json
      adaptation/                       # novel sources, bibles, plans, candidates
      artifacts/<collection>/<id>.json  # shots, groups, takes, timelines, ...
      runs/...                          # LLM run packets
      approvals.jsonl
      lineage.jsonl
    .history/<timestamp>/<seriesId>/
      <collection>/<artifact_id>/       # deleted entity.json + looks/ + assets/ + manifest.json
  logs/model-calls.jsonl
  logs/activity.jsonl
  logs/jobs.jsonl
  assets/                               # fas_* media bytes
  film.db                               # assets table only
```

Deleting a series entity archives it under `library/.history/` instead of hard-deleting: the entity JSON, its look files, and reference images not used by another live entity move together, and the asset index rows are removed. Images still referenced elsewhere stay in the gallery and are listed as `shared_assets` in the archive manifest.

Entity JSON carries `scope` (`series` | `episode`) and `owner_episode_id`. Promotion is an explicit server transaction: it writes the full entity and selected looks to the series master catalog, converts the episode registry entry to a same-id `reuse` reference, and reopens affected blueprint approval. New episodes read series masters plus their own entities, never another episode's private directory. Episode-scoped entities are only reusable by their owning episode.

**No artifact versions.** Saves overwrite the current JSON file atomically. There are no `versions/`, `manifests/`, `current/`, journals, revisions, active version/hash fields, or optimistic revision conflicts. Artifact refs are `kind + series_id + artifact_id`. Logs are append-only JSONL and folded on read.

Settings file `~/.danmo-film/config/settings.json` is version 2: `defaults` plus a `providers` map. Each connection stores `catalog_provider_id`, endpoint fields (`base_url`, `media_base_url`, `protocol`, `auth_style`), `film_vendor`, credentials, and models keyed by id with `enabled`, `type` (`chat` / `image` / `video` / `speech`) and model-client `metadata` (`ProviderModelMetadata`). Saving a catalog model converts the models.dev record into model-client `ProviderModelMetadata` for chat, image, video, and speech alike. Enabled chat models are resolved with the connection protocol and auth style, and the host maps catalog provider plus canonical model onto a dialect that is saved on the model. Enabled media models save the model-client `protocol_id`. Submit reads those saved fields. An unknown protocol fails the save. Submit reads those saved limits and fails if a chat model has no context/output. Add providers from the models.dev catalog; enable models after live refresh. Same catalog provider may be added twice (Plan vs API) and distinguished by name. Create page uses `provider_id/model_id`. Fail loud — no silent cross-vendor fallback. Live refresh: Make `GET /api/models?installed=true&media=`; DashScope Token Plan `GET …/compatible-mode/v1/models`; open-platform may use `GET /api/v1/models`; Volcengine / MiniMax / OpenAI `GET …/models`. Refreshing the models.dev index cache rewrites `providers-index.json` from upstream, then appends the local `danmo-make` provider entry.

## Video providers

**Settings version 2 + `model-client`.** Submit reads the saved connection and model metadata (`protocol_id`, limits, credentials). Unknown protocol or missing chat context/output fails loud. Jobs route by `provider_id/model_id`.

```
Film UI / API  →  rust-server generation  →  model-client
                                              ├─ video → Make / Volcengine / DashScope / MiniMax
                                              ├─ image → Make / Volcengine / DashScope / MiniMax / OpenAI Images
                                              └─ speech → Make / Volcengine SeedAudio / DashScope Qwen TTS / MiniMax
```

**One video request planner** (`video_plan.rs`) serves both preview and submit. It picks the duration tier, resolution and aspect from the output size (series, then episode, default `720x1280`), collects references, turns native audio off when the lines are dubbed, and blocks submit when a cast look has no reference image or the model cannot take what the shot needs. Per-model facts live in `video_capabilities.json` (keyed by protocol and exact model id); a user can override or add them with `providers.<id>.models.<model>.capability`. An unlisted model gets no duration limits and a preview warning, except Make, which fails because its fps is unknown. `model-client` sends every field it is given or returns an error; it never drops one.

**The video prompt is compiled, not authored** (`video_prompt.rs`), in the dialect of the model's protocol. It declares each reference image and what it controls (order scene, character, prop; over the model cap, extras and props are dropped first and a dropped cast image blocks), then repeats identical scene, character and prop lock lines in every shot of a scene, then writes the shot itself. Entity text edited in the workbench wins over the script registry. A new field meant to reach the model needs a case in `every_prompt_field_reaches_the_model`.

Vendor calls use the native async (or sync-image) HTTP API. Model lists come from live refresh. Film stages `fas_*` inputs for the job only, then downloads result bytes into the local asset library.

### Shot continuity, grouping and control modes

Every shot carries narrative content plus structured continuity fields:

| Field | Meaning |
|-------|---------|
| `spatial_intent` | selectable SceneSpace anchors: camera station/target, ordered axis endpoints, character entry/exit marks, hand props and presence. This is the authoring input |
| `spatial` | compiled geometry: CameraSetup, ordered AxisDefinition, real character start/end positions. `blocking` is only the derived view used by seam checks and prompt rendering |
| `transition_in` | seam with the previous shot: `kind` (`hard_cut` / `cut_on_action` / `match_cut` / `insert` / `dissolve` / `fade` / `sound_bridge`), `continuity` (`narrative` / `pixel_frame` / `pixel_video`), `motivation`, `handoff`, `group_merge` |
| `shot_size` / `camera_angle` / `camera_move` | intent-pass camera grammar, locked with the other structural fields. Sizes: `extreme_wide`, `wide`, `medium`, `medium_close`, `close`, `extreme_close`, `insert`, `empty`. Angles: `eye`, `high`, `low`, `overhead`. Moves: `static`, `push_in`, `pull_out`, `pan`, `track`, `handheld`; `compile_spatial` rejects a move the selected stations cannot perform (push ends closer to the target, pull farther, travelling moves need a second station, static/pan keep one) |
| `composition` / `performance` | execution-pass craft. `performance` is `[{character_id, action, emotion, subtext}]` for bound cast only; the gate rejects rows for unbound characters or without a visible action |

Story craft feeds those choices: `analysis.json` carries `pov_character_id` and `dramatic_question`, and each beat carries `objective`, `obstacle`, `tactic`, `subtext` and `value_shift` (`from->to`). They are interpretation inferred from the script, never new canon; the story gate blocks an unknown POV id and reports missing or malformed shifts on hook/turn/reveal beats as minor findings.

`control_mode` is only `reference` (default) or `keyframe` (an authored first-frame still). `continue_tail` / `extend_tail` are **derived** from `transition_in.continuity` and are always single-shot. `lintShotSeams` enforces the hand-off: previous exit = next entry for screen side, facing and hand props, no unmotivated axis crossing, no unmotivated pixel seam. `lintEpisodePacing` checks the short-drama contract (hook within 3s, a `turn`/`hook` typed beat at least every 30s) using `beat_type` from the story bundle.

**Series scope is authoritative, never an LLM choice**: the parser always receives the series library as a reference catalog, plus the episode's own previous entities when the reparse checkboxes allow it. `RematchRegistryToExistingRoster` inherits the catalog entry's scope — reusing an episode-scoped entity never promotes it — and `forceEpisodeScopeForNewEntities` forces every newly created entity to `episode`. Promotion to the series library is only the manual 提升到全剧 action. Duplicate catalog names resolve to the series-scoped entry instead of disabling reuse, and props are matched by name too, so re-parsing stops minting duplicate entities.

**Current artifact files**: story, scene, beat, shot, and entity products are separate JSON files matching `docs/template-schema.md`. Episode story products live under `artifacts/scenes/<scene_id>/beats/<beat_id>/shots/<shot_id>/shot.json`. Shot dialogue and generation prompts live on that shot file. `pipeline.json` keeps the episode index. Loaders assemble those files for the workbench. Saves rewrite the artifact files. The Go snapshot tree under `pipelines/` is reference data only.
**Repair stays inside the agent loop**: story and direction turns write, run the stage gate, and fix findings before the turn ends. Each stage is followed by a writable review turn that applies the review rules in that turn's goal, edits the current artifacts, and re-runs the stage gate. The confirmation surface shows remaining findings and does not offer a separate repair-and-rerun action. Blocking findings still prevent approval.
**Blueprint jobs are observable and replayable**: each stage advances the job phase and progress, job snapshots fold from `logs/jobs.jsonl` so restarts keep task history, and the job stores its request (without script text or pipeline payloads) so retry reruns the same options. Direction execution and direction review each re-check the locked structure and the direction gate before the next stage starts; a violation fails the job instead of being carried forward. Provider-facing tool names use only `[A-Za-z0-9_-]` (`gate_story`, `compile_spatial`, ...).
**Rollback invalidates everything after the edit**: changing a shot, SceneSpace, repaired blueprint, rewritten blueprint, or bound world reopens approval and supersedes shot groups, takes, guide bindings, and the compiled timeline. Those stages run again after the blueprint is approved. The previz packet exports `render_conventions` (metric Z-up, `sensor_fit=HORIZONTAL`, FOV rule, cut-away walls, 1.75 m proxies) because a DCC's portrait AUTO sensor fit would crop the cast.

**Blueprint approval confirms that stage's artifacts**: approve reruns the story and direction gates, sets production status to `blueprint_approved`, and records the same confirmation on the episode pipeline. The episode workbench is where those artifacts are inspected. The series confirmation dialog shows the stage summary and current gate findings. Reopening the blueprint clears that confirmation. Previz bind and media submit check that status and refuse superseded groups. A job that finishes after a rollback stores its bytes and does not attach them. `fas_*` asset ids remain content-addressed.
**LLM prefix-cache policy** (mirrors danmo-novel): variable content (run instruction, validation feedback) is appended at the END of the prompt so the base payload stays a byte-identical prefix across retries. The Anthropic adapter marks the static system brief and the base user payload with explicit `cache_control: ephemeral` breakpoints (`anthropicCacheBreakpoints`); OpenAI/DeepSeek-style providers cache automatically by prefix. The direction execution pass omits the numbered scene source because the locked shot table plus scene facts already carry the dialogue verbatim — less duplicated input beats any cache. **Reparse is diff-based and contract-bound**: scenes reuse content only when source bytes AND `contract_version` match (pipeline + spatial schema + prompt contract). A spatial/prompt change cannot revive old shots. Same-contract unchanged scenes produce **zero content-generation calls**; changed scenes are regenerated. `OnlySceneIDs = nil` means every scene. Scene reuse keys on the scene's content hash, not its position: when an edit elsewhere shifts line numbers, an unchanged scene's story artifacts and shots are relocated to the new lines instead of regenerated. A changed target duration or director profile keeps the story and reruns direction only.

**Every blueprint turn runs in its own agent session** (`blueprint-<episode>-<stage>-<nonce>`) and hands off through the artifact files, because the embedded agent replays the whole session on every model call. Agents write a scene's files with one `artifacts_write_many` call (`merge: true` patches top-level fields) and read the locked story with `story_brief` instead of opening files one by one. Settings `defaults.story_llm`, `defaults.direction_llm` and `defaults.review_llm` optionally pin a model per stage (otherwise the run model, otherwise `defaults.chat`). Each blueprint chat call is logged to `model-calls.jsonl` with `operation=blueprint` and `step=<stage>`, and each gate tool call as a `kind=gate` row, so model runs report tokens, time, gate checks and first-pass per stage.
**Direction is LLM → deterministic spatial compile → LLM**: pass A writes editorial intent and selects existing SceneSpace anchors. `CompileShotSpatial` computes the actual camera path, ordered-axis A/B side, screen side, facing and handoff geometry. Pass B writes execution prose against that locked table and may not override it. Unstructured prose is automatically split by source-line reference before story generation. Impossible runtime targets fail before direction. Complex scenes without valid SceneSpace fail before direction.

**Screenplay facts are read without a model** (`script_scan.rs`): `角色名：台词` (with OS/VO marks), action lines and the author's camera directions. A screenplay scene starts its story turn with verbatim occurrences already in `breakdown.json`; prose scenes are authored as before. The run preview estimates the running time (speech at `speech_chars_per_sec`, default 4.5, plus 2.5s per action) and warns when it misses the target by more than 15%. The intent gate blocks a shot too short for its lines and a script camera direction no shot honors; the execution gate blocks prose that cuts inside one take.
**Script normalization for existing scripts** (`POST /api/script-parse/normalize`): prose without scene headings is split **by line reference** — the model returns ranges, the server slices the original lines, and contiguous complete coverage is enforced, so canon cannot drift. An explicit instruction runs a rewrite with dialogue-drift reporting. The resulting `scene_hints` are accepted by the parse / blueprint / reparse entries and are dropped as soon as the script text changes. The workbench exposes this as the "整理 / 切场剧本" tool (`LongVideoScriptTools.vue`).

**Director profiles** (`GET /api/script-parse/director-profiles`): functional presets — `default`, `hook_fast`, `emotional_close`, `action_clean`, `noir_tension`, `slice_of_life` — chosen by the story layer as `director_profile_id` and overridable per run (`ProcessOpts.DirectorProfileID`). The preset prompt is injected into both direction passes together with its measurable `DirectorGrammar` (average shot length range, minimum share of medium_close-or-tighter shots, establishing policy). `lint_craft` checks that grammar plus establishing views for new spaces, emphasis on hook/turn/reveal beats, jump cuts, size variety, listener reactions, camera angle against the station's real pitch, and performance notes on close shots. Its findings are `minor` and never block: `gate_direction` returns them so intent can fix camera choices before they lock, the direction review goal lists what remains, and the stage gates report a `craft.score`. They are deliberately functional rather than named after real directors: a name is a weak instruction and a content-filter risk.
**Scene staging comes before shots**: the intent turn writes `staging.json` (line of action, blocking, key light, emotional arc, size rhythm) per scene, `story_brief` suggests coverage per beat type, and the key light joins the scene lock of every video prompt. `lint_craft` also notes crossed lines of action, sub-30-degree cuts, one-sided singles, actions video models render badly and missing staging. All of these are `minor` and never block.
**Generation groups are atomic**: one group = one continuous editorial camera take. Internal cuts, alternating close-ups and shot/reverse-shot are separate shots and separate paid attempts. Provider multi-shot capability never enables editorial prompt packing. Costs are controlled by asset reuse, independent scheduling and reducing rework, not by hiding cuts in a generated clip.

**SceneSpace is the shared spatial SoR**: metric Z-up geometry, fixed entities/anchors, moving parent frames, character spatial states, ordered axes and camera keyframes. `spatial_intent` selects existing anchors only; A/B and screen projection are computed. `lintShotAtomicity` rejects internal cuts and scene/location jumps, `lintSpatialHandoff` rejects unmotivated same-space teleports, and `validateAcceptedSpatialSequence` reruns the seam checks at the EDL boundary. The scene panel edits/imports SceneSpace JSON and reopens affected approvals/media.

**White-model previz is an embedded `film-previz` skill**: after blueprint approval, the workbench 生成白模 action submits one Embedded Agent session that grants only `film-previz`. The skill follows the `previz_handoff.v1` contract: live handoff, prepared `shot_config`, read-only shared world, metric Z-up, `sensor_fit=HORIZONTAL`, cut-away walls, 1.75 m upright proxies, one group = one continuous take. `previz_render` checks projection with `world_to_camera_view`, writes `####` frames, and the server rechecks the live group id, blueprint approval, ffprobe, and upload metadata before binding `guide_video_asset_ref`. Binding is not acceptance. One clip = one shot; the guide informs motion, blocking and pacing, never appearance. Manual upload remains available. Spatial control levels remain explicit: L0 text, L1 image/frames, L2 guide video, L3 native 3D/camera trajectory.
The renderer keeps metric Z-up geometry: entity `position` is the base centre (z is the standing elevation), `kind=wall` is a floor-plus-posts cutaway, character proxies stay upright, and `sensor_fit=HORIZONTAL`.
**Media generation stays on deterministic APIs**: compile, submit, ingest, and EDL are server operations. There is no `film-media` skill.
**Presence is modeled, not assumed**: `blocking.enters` / `blocking.exits` record on-screen arrivals and departures. `lintPresenceHandoff` flags a character who exits in one shot and is back in the next without a declared re-entry, and the compiled prompt states the exit explicitly ("本镜之后不再出现").

**Guide video** (`guide_video_asset_ref`, `POST /api/productions/episode/:episode_id/media/groups/:id/guide-video`): a validated Film video asset binds as a typed `motion` reference. It guides motion, blocking and pacing while appearance stays governed by the entity registry, participates in the locked manifest hash, and is compared with generated frames during spatial QA. A spatial QA pass is required for automatic adoption; human acceptance remains authoritative.
**Preview first** (`stills.rs`): each group gets one still (`POST …/media/groups/:id/still`, generated from the group's reference images or bound from an image asset), the episode's stills are cut into an animatic (`POST …/animatic/render`), and after `POST …/media/stills/approve` the approved still is the video's first frame. A frame-anchored request sends no reference images, because vendors reject mixing the two. The series setting `preview_first` is `on`, `off`, or unset; unset means on when the image protocol accepts reference images. Stills live on the group record, so a recompile carries them over and a changed input marks them stale. The animatic holds a still for as long as its lines need and reports overruns as warnings; the final render stays strict.
**Paid attempts are bounded and checked**: a group allows `max_take_attempts` video submissions (default 3), and the confirmation shows final and billed seconds. Each ingested take records short, black and frozen footage in `state.checks` (`takes.rs`). These are warnings; acceptance stays human.
**Pixel continuity**:
- only for a continuous action cut in half, a split oner, or a match cut, with a written motivation;
- the group depends on `depends_on_group_id`'s accepted take and cannot be submitted before it; every other group generates independently;
- accepting the upstream take extracts the tail frame at `duration - 1/12s` instead of the blurred last frame, rejects it when black or blown out, and uses it as the dependent group's first frame; `pixel_video` also sends a 2s tail clip when the model takes reference video;
- the group records `continuation_source_take_id`; when the upstream group accepts a different take, dependent groups with takes go `stale`.

**The EDL cuts takes back to the planned length** (`timeline_build.rs`): video is generated at the model's next duration tier, and each clip's out point is the planned shot duration, extended only as far as needed to finish its dialogue and never past the measured footage. A take generated with native audio keeps its own sound and gets no TTS clips; a silent take needs dubbed audio for every dialogue line or compile fails loud (undubbed voiceover keeps a subtitle and a warning). Dialogue and subtitle cues go on their own EDL tracks in the six-track shape the workbench edits. Render (`timeline_render.rs`) trims, scales to the output size, mixes the tracks, normalizes loudness, burns subtitles (needs libass and a CJK font) and writes an `.srt` next to the video.

Media reuse after a locked revision compares **scene-ordinal-free per-shot content hashes** (`ShotReuseManifestHash`, stored per group as `shot_reuse_hashes`), not re-derived group hashes: repacking for a different model or renumbering scenes on a pure reorder no longer invalidates unchanged shots. Groups published before this field existed are conservatively invalidated once and recompiled.

**Not in repo yet:** Kling / 可灵. To add: a `model-client` protocol plus catalog mapping — same settings path; no new abstraction layer. Prefer the vendor’s open-platform pay-as-you-go async API unless a subscription channel speaks that same protocol.

### Token plan vs pay-as-you-go

Vendors often sell **both** a subscription / Token Plan **and** metered API (sometimes plus prepaid video point packs). Film does **not** branch on billing type: each vendor config is only `base_url` + `api_key` + `model`. The adapter always speaks the **native async video** protocol; the cloud account decides which billing lane that Key+URL pair hits.

| Situation | Implication for Film |
|-----------|----------------------|
| Same native video API, different metering (e.g. MiniMax video pack vs balance) | Same adapter; correct Key / balance / pack on the vendor side |
| Subscription uses a **different** Base URL + Key + protocol face (e.g. 阿里 Token Plan `sk-sp-` + token-plan host; 方舟 Coding Plan URL ≠ Seedance data plane) | **Do not mix.** Current adapters target open-platform async endpoints (`dashscope.aliyuncs.com`, `ark.cn-beijing.volces.com`, `api.minimax.chat`). Plan keys/URLs usually will not work as a drop-in `base_url` swap |
| Wrong Key on right URL (or vice versa) | 401/403, or silent pay-as-you-go charges while believing you are on a plan |

**Configure Film with the open-platform (pay-as-you-go) Key and the Base URL that matches that vendor’s native video task API** (Settings defaults). A separate “plan adapter” is out of scope unless that plan endpoint is protocol-identical to the native async API.

## Audio providers

Audio jobs carry text plus a vendor voice id and route through enabled speech models on the version 2 provider connections. Voices come from the versioned voice registry, never a silent cross-vendor default.

- **Volcengine** (`volcengine`): Ark SeedAudio `POST /api/v3/contents/generations` (model `doubao-seed-audio-1-5-261128`), synchronous result URL. TTS sends the line as the text prompt and the vendor voice as `speaker://<id>` / `file://<id>` `reference_audio`. Voice catalog is the documented 豆包语音合成模型 2.0 static list (`rust-server/src/voices_catalog.json`); Ark has no live voice-list endpoint.
- **Qwen Token Plan** (`dashscope-token-plan`): DashScope `POST /api/v1/services/audio/tts/SpeechSynthesizer`, base URL `https://token-plan.cn-beijing.maas.aliyuncs.com`. The regular `dashscope` audio preset targets the open-platform host; model ids stay vendor-owned and live-refreshed.
- Settings **Models** lists speech models on each connection; default speech model is `defaults.speech` as `provider_id/model_id`.
- Series settings pin a per-series `audio_model` (`provider_id/model_id`); the series value is authoritative for its episodes and the cast panel uses it for new voice bindings. If unset, the first enabled speech model is shown/used. The app-level `defaults.speech` remains the fallback only for standalone (non-series) contexts.

## Commands

```bash
make dev        # API :7803 + Vite :5803 (one-shot)
make stop
make backend    # API only
make health
make eval-blueprint # golden scripts through a running API; needs real LLM keys, spends tokens, not in CI
make test
```

## Hard rules

1. Fail loud — no silent provider fallbacks.
2. Do not import Make engine internals; use HTTP providers.
3. Make / cloud = clip + LLM APIs only. Film owns assemble, edit timeline, and assets.
4. Provider `StageInput` is ephemeral job staging — not ownership transfer.
5. Product name: **Danmo Film** / `danmo-film-*`.
6. Live API code lives in `rust-server/`; vendor protocols go through `model-client`.
