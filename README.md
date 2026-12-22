# Danmo Film

Long-form video workbench for the Danmo suite: script → storyboard → timeline → segment generation → assemble.

The API is **Rust**. The UI is Vue. **Providers are peers.** Danmo Make and cloud vendors (火山引擎 / 阿里云 / MiniMax) supply LLM / image / short-clip APIs. Video jobs route by `provider_id/model_id` like LLM. Film downloads results, stores them in its own asset library (`fas_*`), then merges and manages media locally. Finals are **not** uploaded back to Make.

## Dev ports

| | Backend | Frontend |
|--|---------|----------|
| Make | 7800 | 5800 |
| Film | **7803** | **5803** |

## Quick start

```bash
make dev    # Rust API :7803 + Vite :5803
make stop
```

Or split:

```bash
make backend          # API only
make frontend-dev     # Vite only (after npm install)
```

White-model rendering (生成白模) needs `blender` (or `BLENDER_BIN`) and `ffmpeg`; Linux servers also need `xvfb-run`.

Settings file: `~/.danmo-film/config/settings.json` (also editable in UI **Settings**). Workspace defaults to `./db`; override with `DANMO_FILM_WORKSPACE`.

```json
{
  "version": 2,
  "defaults": {
    "chat": "deepseek/deepseek-flash",
    "video": "volcengine/doubao-seedance-1-0-pro-250528"
  },
  "providers": {
    "volcengine": {
      "name": "火山引擎",
      "catalog_provider_id": "volcengine",
      "media_base_url": "https://ark.cn-beijing.volces.com",
      "api_key": "",
      "film_vendor": "volcengine",
      "enabled": true,
      "models": {
        "doubao-seedance-1-0-pro-250528": {
          "enabled": true,
          "type": "video",
          "metadata": { "provider": { "id": "volcengine" }, "model": { "id": "doubao-seedance-1-0-pro-250528" } }
        }
      }
    }
  }
}
```

Settings version 2 stores one `providers` map. Add connections from the models.dev catalog, refresh models, and enable chat / image / video / speech models. The same catalog provider can be added twice (Plan vs API) and distinguished by name. Create / keyframe / voice pickers use `provider_id/model_id`. Saving in the UI applies immediately (no restart). The loader accepts only this version 2 shape.

Use each vendor’s **open-platform** API Key + native Base URL (Settings defaults). Subscription / Token Plan keys often need a second connection. See **Video providers** in [`AGENTS.md`](AGENTS.md).

## Layout

- `rust-server/` — API process (REST, catalog, blueprint authoring, library SoR)
- `rust-server/skills/` — `film-story`, `film-direction`
- `docs/template-schema.md` — story, direction, and entity artifact templates
- `frontend/` — Film UI (long-video studio)
- `cmd/danmo-film/` and `core/` — frozen Go reference; the live API reads episode artifact files and the `pipeline.json` index
