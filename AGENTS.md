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
| API entry | `cmd/danmo-film/main.go` (Go, Gin :7803) |
| Frontend | `frontend/` (Vite :5803) |
| Ports | `core/port/` (`LLMProvider`, `GenerationProvider`) |
| LLM adapters | `core/adapter/llm/` (OpenAI / Responses / Anthropic / mock) |
| Video adapters | `core/adapter/gen/` (Make, Volcengine Seedance, DashScope 万相, MiniMax Hailuo) |
| Film assets | `core/store/sqlite/` + `/api/assets` |
| Script-parse | `core/service/scriptparse/` |
| Settings | `~/.danmo-film/config/settings.json` + `/api/settings` |
| Workspace assets | `{workspace}/assets/` (`fas_*`) |
| Dev ports | API **7803**, UI **5803** |

## Architecture

```
Film UI / API
 ├─ /api/assets/*              → FilmAssetStore (SoR)
 ├─ /api/long-video/*          → episodes + assemble (Film ffmpeg)
 ├─ /api/script-parse/*        → port.LLMProvider (OpenAI-compatible or Anthropic)
 └─ /api/images|videos|tasks/* → port.GenerationProvider peer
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

Entity JSON carries `scope` (`series` | `episode`) and `owner_episode_id`. Promotion to the series library is a metadata change; entity files do not move between directories. Episode-scoped entities are only reusable by their owning episode.

**No artifact versions.** Saves overwrite the current JSON file atomically. There are no `versions/`, `manifests/`, `current/`, journals, revisions, active version/hash fields, or optimistic revision conflicts. Artifact refs are `kind + series_id + artifact_id`. Logs are append-only JSONL and folded on read.

**Video** presets: `danmo-make` | `volcengine` | `dashscope` | `minimax` → `providers.generation_profiles`.  
**Image** presets: `danmo-make` | `volcengine` | `dashscope` | `minimax` | `openai` → `providers.image_profiles`.  
**Audio** presets: `volcengine` (Ark SeedAudio) | `dashscope-token-plan` (Qwen Token Plan) | `dashscope` | `minimax` | `danmo-make` → `providers.audio_profiles`.  
All three are **multi-instance profiles** (same shape as LLM): `id` / `label` / `vendor` / credentials / models. Same vendor may be added twice (Plan vs API) and distinguished by label. Create page uses `profile_id/model_id`; `gen.Router` routes `CreateVideo` via video profiles, `CreateImage` via image profiles and `CreateAudio` via audio profiles. Fail loud — no silent cross-vendor fallback. **Model lists are live refresh only** (no local curated catalogs): Make `GET /api/models?installed=true&media=`; DashScope Token Plan `GET …/compatible-mode/v1/models` (full subscription set; no type filter unless rows carry media); open-platform may use `GET /api/v1/models`; Volcengine / MiniMax / OpenAI `GET …/models`. Untyped rows are shown as-is — user enables what they need.

## Video providers

**Unified port + per-vendor adapters.** Domain code depends only on `port.GenerationProvider` ([`core/port/generation.go`](core/port/generation.go)). Each cloud vendor implements that interface under [`core/adapter/gen/`](core/adapter/gen/); [`gen.Resolve`](core/adapter/gen/resolve.go) returns a **Router** that dispatches by `profile_id/model_id` (same shape as LLM).

```
Film UI / API  →  port.GenerationProvider  →  gen.Resolve → Router
                                              ├─ video profiles → Make / Volcengine / DashScope / MiniMax
                                              ├─ image profiles → Make / Volcengine / DashScope / MiniMax / OpenAI Images
                                              └─ audio profiles → Make / Volcengine SeedAudio / DashScope Qwen TTS / MiniMax
```

| Layer | Role |
|-------|------|
| Port | `ID`, `Health`, `ListModels`, `CreateImage` / `CreateOmniVideo` / `CreateAudio`, `GetTask`, `IterTaskSSE`, `StageInput`, `DownloadResult` |
| Factory | `Resolve(settings)` → `gen.Router` (or single vendor if `FILM_GENERATION_PROVIDER` set); unknown → error |
| Router | Video / image / audio profile maps; `profile_id/model_id`; task ids `profile_id:native_id` (multi-account safe) |
| Adapter | Vendor native async (or sync-image) HTTP API; `ListModels` from vendor refresh (no curated catalogs); stage inputs; poll / download |

### Shot continuity, grouping and control modes

Every shot carries narrative content plus structured continuity fields:

| Field | Meaning |
|-------|---------|
| `spatial_intent` | selectable SceneSpace anchors: camera station/target, ordered axis endpoints, character entry/exit marks, hand props and presence. This is the authoring input |
| `spatial` | compiled geometry: CameraSetup, ordered AxisDefinition, real character start/end positions. `blocking` is only the derived view used by seam checks and prompt rendering |
| `transition_in` | seam with the previous shot: `kind` (`hard_cut` / `cut_on_action` / `match_cut` / `insert` / `dissolve` / `fade` / `sound_bridge`), `continuity` (`narrative` / `pixel_frame` / `pixel_video`), `motivation`, `handoff`, `group_merge` |
| `proposals` | declared direction-layer expansions. Level A = production craft (camera, light, performance, sound — free). Level B = visible detail the script does not state (needs a reason, reviewable per field, max 8/shot). Story canon is never a proposal; missing canon becomes an open question |

`control_mode` is only `reference` (default) or `keyframe` (an authored first-frame still). `continue_tail` / `extend_tail` are **derived** from `transition_in.continuity` and are always single-shot. `lintShotSeams` enforces the hand-off: previous exit = next entry for screen side, facing and hand props, no unmotivated axis crossing, no unmotivated pixel seam. `lintEpisodePacing` checks the short-drama contract (hook within 3s, a `turn`/`hook` typed beat at least every 30s) using `beat_type` from the story bundle.

**Series scope is authoritative, never an LLM choice** (`roster.go`): the parser always receives the series library as a reference catalog, plus the episode's own previous entities when the reparse checkboxes allow it. `RematchRegistryToExistingRoster` inherits the catalog entry's scope — reusing an episode-scoped entity never promotes it — and `forceEpisodeScopeForNewEntities` forces every newly created entity to `episode`. Promotion to the series library is only the manual 提升到全剧 action. Duplicate catalog names resolve to the series-scoped entry instead of disabling reuse, and props are matched by name too, so re-parsing stops minting duplicate entities.

**Approval binds stable content, not workflow status** (`loadRunForReview`, `stableReviewContent`, `verifyBlueprintApproval`): bound assets are excluded, review/approval status fields are excluded from the fingerprint, and every media/previz entry rechecks the exact approved hash. A changed blueprint cannot be authorized by stale workflow booleans. Parse jobs carry process owners and resume the persisted pipeline after restart instead of remaining forever running.
**Every blueprint goes through the internal draft → review → repair loop** (`auto_repair.go`): open blocker/major findings with a field path are repaired through the existing field-scoped repair preview + story-invariant guard, then re-linted, for at most 2 rounds and only while the finding count shrinks. `needs_human` is the outcome when the loop stops making progress, not the default reaction to any finding. A failed auto-repair never fails the run and never touches story canon.
**LLM prefix-cache policy** (mirrors danmo-novel): variable content (run instruction, validation feedback) is appended at the END of the prompt so the base payload stays a byte-identical prefix across retries. The Anthropic adapter marks the static system brief and the base user payload with explicit `cache_control: ephemeral` breakpoints (`anthropicCacheBreakpoints`); OpenAI/DeepSeek-style providers cache automatically by prefix. The direction execution pass omits the numbered scene source because the locked shot table plus scene facts already carry the dialogue verbatim — less duplicated input beats any cache. Cache read/creation tokens are recorded on every model call for observability.
**Model log runs aggregate internal rounds** (`GET /api/model-logs/runs`): every LLM call carries `run_id` / `step` / `attempt` read from the request context (`port.WithLLMRunScope`, `WithLLMStep`, `WithLLMAttempt`). `RunProcess` stamps the parse run id, `newStoryRunner` stamps the stage, and `invokeChat`/`invokeWithReview` stamp the pass and retry. The model-log page shows one row per run and expands it into these rounds. Calls without a run id (legacy rows, non-parse operations) are folded by scope + operation inside a 2-minute silence window and flagged `inferred`.
**Reparse is diff-based and contract-bound** (`reuse_diff.go`): scenes reuse content only when source bytes AND `contract_version` match (pipeline + spatial schema + prompt contract). A spatial/prompt change cannot revive old shots. Same-contract unchanged scenes produce **zero content-generation calls**; changed scenes are regenerated. `OnlySceneIDs = nil` means every scene.
**Direction is LLM → deterministic spatial compile → LLM** (`bundles.go`, `spatial.go`): pass A writes editorial intent and selects existing SceneSpace anchors. `CompileShotSpatial` computes the actual camera path, ordered-axis A/B side, screen side, facing and handoff geometry. Pass B writes execution prose against that locked table and may not override it. Unstructured prose is automatically split by source-line reference before story generation. Impossible runtime targets fail before direction. Complex scenes without valid SceneSpace fail before direction.

**Script normalization for existing scripts** (`rewrite.go`, `POST /api/script-parse/normalize`): prose without scene headings is split **by line reference** — the model returns ranges, the server slices the original lines, and contiguous complete coverage is enforced, so canon cannot drift. An explicit instruction runs a rewrite with dialogue-drift reporting. The resulting `scene_hints` are accepted by the parse / blueprint / reparse entries and are dropped as soon as the script text changes. The workbench exposes this as the "整理 / 切场剧本" tool (`LongVideoScriptTools.vue`).

**Director profiles** (`director_profiles.go`, `GET /api/script-parse/director-profiles`): functional presets — `default`, `hook_fast`, `emotional_close`, `action_clean`, `noir_tension`, `slice_of_life` — chosen by the story layer as `director_profile_id` and overridable per run (`ProcessOpts.DirectorProfileID`). The preset prompt is injected into both direction passes. They are deliberately functional rather than named after real directors: a name is a weak instruction and a content-filter risk.
**Generation groups are atomic** (`shot_group_blocks.go`, `core/port/omni_compile.go`): one group = one continuous editorial camera take. Internal cuts, alternating close-ups and shot/reverse-shot are separate shots and separate paid attempts. Provider multi-shot capability never enables editorial prompt packing. Costs are controlled by asset reuse, independent scheduling and reducing rework, not by hiding cuts in a generated clip.

**SceneSpace is the shared spatial SoR** (`spatial.go`, `spatial_lint.go`, `core/service/previz`): metric Z-up geometry, fixed entities/anchors, moving parent frames, character spatial states, ordered axes and camera keyframes. `spatial_intent` selects existing anchors only; A/B and screen projection are computed. `lintShotAtomicity` rejects internal cuts and scene/location jumps, `lintSpatialHandoff` rejects unmotivated same-space teleports, and `validateAcceptedSpatialSequence` reruns the seam checks at the EDL boundary. The scene panel edits/imports SceneSpace JSON and reopens affected approvals/media.

**Previz is a real hand-off** (`core/service/previz`, `core/service/productionpreviz`, `core/adapter/previz/blender`, `scripts/spatial_previz.py`): `POST /media/previz/manifest` exports approved spatial shots, and `POST /media/previz/render` runs a recoverable local Blender job that renders per-shot blockouts, floor plans, verifies clips with ffprobe, ingests Film assets and binds guide videos. One clip = one shot, baseline + complete per-shot state, independently re-renderable. Spatial control levels are explicit: L0 text, L1 image/frames, L2 guide video, L3 native 3D/camera trajectory. L2 is guidance, not a guarantee.
**Blender project layout** (`scripts/spatial_previz.py`): one series-level library (`<workspace>/spatial/series_<id>/library.blend`) owns `SET_<space_id>` collections; every shot file links them and adds only local cameras, marks and character proxies; each episode gets `episode_<id>.blend` whose scenes link the per-shot files. SceneSpace entity `position` is the base centre (z is the standing elevation), `kind=wall` defaults to `shape=room_shell` (floor + corner posts) so a camera outside the room still sees the cast, and gaze only yaws an upright proxy. Library signatures include a builder version and force an explicit rebuild when geometry semantics change.
**Presence is modeled, not assumed**: `blocking.enters` / `blocking.exits` record on-screen arrivals and departures. `lintPresenceHandoff` flags a character who exits in one shot and is back in the next without a declared re-entry, and the compiled prompt states the exit explicitly ("本镜之后不再出现").

**Guide video** (`guide_video_asset_ref`, `POST /media/groups/:id/guide-video`): a validated Film video asset binds as a typed `motion` reference. It guides motion, blocking and pacing while appearance stays governed by the entity registry, participates in the locked manifest hash, and is compared with generated frames during spatial QA. A spatial QA pass is required for automatic adoption; human acceptance remains authoritative.
**Pixel continuity** (`continuation.go`):
- only for a continuous action cut in half, a split oner, or a match cut, with a written motivation;
- the group depends on `depends_on_group_id`'s accepted take; every other group generates independently;
- the tail frame is taken at `duration - 1/12s` instead of the blurred last frame, and is rejected when black or blown out (`assemble.CheckFrameUsable`); the tail clip defaults to 2s;
- the group records `continuation_source_take_id`; when the upstream group accepts a different take, dependent groups go `stale` and recompiling re-extracts and re-locks them.

**The EDL runs on measured take durations** (`edl/compiler.go`), never on planned shot sums. Ingest probes real durations with ffprobe; missing metadata is probed on demand and fails loud when unmeasurable. Planned shot durations are relative shares inside a group, and dialogue/subtitle/ambience timings scale into the measured window, so a longer or shorter take can no longer desync picture and sound or silently lose its ending.

Media reuse after a locked revision compares **scene-ordinal-free per-shot content hashes** (`ShotReuseManifestHash`, stored per group as `shot_reuse_hashes`), not re-derived group hashes: repacking for a different model or renumbering scenes on a pure reorder no longer invalidates unchanged shots. Groups published before this field existed are conservatively invalidated once and recompiled.

**Not in repo yet:** Kling / 可灵. To add: new `kling.go` implementing `GenerationProvider`, a `Resolve` case, settings block + UI — same pattern; no new abstraction layer. Prefer the vendor’s open-platform pay-as-you-go async API unless a subscription channel speaks that same protocol.

### Token plan vs pay-as-you-go

Vendors often sell **both** a subscription / Token Plan **and** metered API (sometimes plus prepaid video point packs). Film does **not** branch on billing type: each vendor config is only `base_url` + `api_key` + `model`. The adapter always speaks the **native async video** protocol; the cloud account decides which billing lane that Key+URL pair hits.

| Situation | Implication for Film |
|-----------|----------------------|
| Same native video API, different metering (e.g. MiniMax video pack vs balance) | Same adapter; correct Key / balance / pack on the vendor side |
| Subscription uses a **different** Base URL + Key + protocol face (e.g. 阿里 Token Plan `sk-sp-` + token-plan host; 方舟 Coding Plan URL ≠ Seedance data plane) | **Do not mix.** Current adapters target open-platform async endpoints (`dashscope.aliyuncs.com`, `ark.cn-beijing.volces.com`, `api.minimax.chat`). Plan keys/URLs usually will not work as a drop-in `base_url` swap |
| Wrong Key on right URL (or vice versa) | 401/403, or silent pay-as-you-go charges while believing you are on a plan |

**Configure Film with the open-platform (pay-as-you-go) Key and the Base URL that matches that vendor’s native video task API** (Settings defaults). A separate “plan adapter” is out of scope unless that plan endpoint is protocol-identical to the native async API.

## Audio providers

Audio jobs are typed `port.AudioRequest` (text + vendor voice id) routed through `providers.audio_profiles` exactly like video/image. Voices come from the versioned voice registry, never a silent cross-vendor default.

- **Volcengine** (`volcengine`): Ark SeedAudio `POST /api/v3/contents/generations` (model `doubao-seed-audio-1-5-261128`), synchronous result URL. TTS sends the line as the text prompt and the vendor voice as `speaker://<id>` / `file://<id>` `reference_audio`. Voice catalog is the documented 豆包语音合成模型 2.0 static list (`volcengine_voices.go`); Ark has no live voice-list endpoint.
- **Qwen Token Plan** (`dashscope-token-plan`): DashScope `POST /api/v1/services/audio/tts/SpeechSynthesizer`, base URL `https://token-plan.cn-beijing.maas.aliyuncs.com`. The regular `dashscope` audio preset targets the open-platform host; model ids stay vendor-owned and live-refreshed.
- Settings has a dedicated **Audio generation** section (profiles, default model, live model refresh) mirroring video/image; `audio_default_model` is `profile_id/model_id`.
- Series settings pin a per-series `audio_model` (`profile_id/model_id`); the series value is authoritative for its episodes and the cast panel uses it for new voice bindings. If unset, the first enabled audio model is shown/used. The app-level `audio_default_model` remains the fallback only for standalone (non-series) contexts.

## Commands

```bash
make dev        # API :7803 + Vite :5803 (one-shot)
make stop
make backend    # API only
make health
make test
```

## Hard rules

1. Fail loud — no silent provider fallbacks.
2. Do not import Make engine internals; use HTTP providers.
3. Make / cloud = clip + LLM APIs only. Film owns assemble, edit timeline, and assets.
4. Provider `StageInput` is ephemeral job staging — not ownership transfer.
5. Product name: **Danmo Film** / `danmo-film-*`.
6. Domain/service code talks only to `core/port`; adapters live under `core/adapter`.
