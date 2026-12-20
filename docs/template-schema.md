# Danmo Film 产物模板

每个产物一份 JSON。`template_version` 为 `t1`。占位符未填完就是未完成。`{{optional}}` 可省略。同一事实只存一次。

## 目录

```text
artifacts/
  story.json
  scenes/{{scene_id}}/
    breakdown.json
    analysis.json
    space.json
    beats/{{beat_id}}/
      beat.json
      shots/{{shot_id}}/
        shot.json
entities/
  characters/{{chr_id}}.json
  character-looks/{{clk_id}}.json
  locations/{{loc_id}}.json
  location-looks/{{llk_id}}.json
  props/{{prp_id}}.json
```

一场一个 `scenes/{{scene_id}}/`。节拍放在该场的 `beats/` 下。镜头放在它覆盖的节拍目录下。覆盖多个节拍的镜头放在第一个节拍目录下，并写完整的 `source_beat_ids`。只覆盖一个节拍时不写 `source_beat_ids`。

本集新建实体写在本集 `entities/`，`scope` 为 `episode`。复用 catalog 时继承原 scope。

## 故事

### `artifacts/story.json`

角色和地点只记 ID。全剧恰好一个 `role=protagonist`。

```yaml
template_id: film.story.story_map
template_version: t1
path: artifacts/story.json
scaffold:
  logline: "{{logline}}"
  genre: "{{optional}}"
  mood: "{{optional}}"
  director_profile_id: default
  character_ids: []
  location_ids: []
  open_questions: []
```

`director_profile_id` 只用 `default`、`hook_fast`、`emotional_close`、`action_clean`、`noir_tension`、`slice_of_life`。

### `artifacts/scenes/{{scene_id}}/breakdown.json`

```yaml
template_id: film.story.scene_breakdown
template_version: t1
path: artifacts/scenes/{{scene_id}}/breakdown.json
scaffold:
  story_time: "{{story_time}}"
  location_id: "{{location_id}}"
  location_look_id: "{{optional}}"
  space_id: "{{optional}}"
  cast_present: []
  dialogue_occurrences:
    - occurrence_id: "{{occurrence_id}}"
      speaker_id: "{{chr_id}}"
      text: "{{verbatim_dialogue}}"
      source_start_line: "{{source_start_line}}"
      source_end_line: "{{source_end_line}}"
      visibility: on_camera
  action_occurrences:
    - occurrence_id: "{{occurrence_id}}"
      character_id: "{{chr_id}}"
      text: "{{verbatim_action}}"
      source_start_line: "{{source_start_line}}"
      source_end_line: "{{source_end_line}}"
```

对白和动作 `text` 逐字来自对应原文行。本场原文行要被拆解覆盖。`visibility` 取 `on_camera` 或 `off_camera`。

### `artifacts/scenes/{{scene_id}}/analysis.json`

```yaml
template_id: film.story.scene_analysis
template_version: t1
path: artifacts/scenes/{{scene_id}}/analysis.json
scaffold:
  dramatic_function: "{{dramatic_function}}"
  entry_state: "{{entry_state}}"
  exit_state: "{{exit_state}}"
  confidence: high
  open_questions: []
```

### `artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json`

```yaml
template_id: film.story.scene_beat
template_version: t1
path: artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json
scaffold:
  beat_type: "{{beat_type}}"
  source_event: "{{source_event}}"
  occurrence_ids: []
  source_start_line: "{{source_start_line}}"
  source_end_line: "{{source_end_line}}"
```

`beat_type` 只取 `setup`、`hook`、`turn`、`reveal`、`reaction`、`action`、`resolution`。

### `entities/characters/{{chr_id}}.json`

造型只写在 `character-looks/`。

```yaml
template_id: film.story.character
template_version: t1
path: entities/characters/{{chr_id}}.json
scaffold:
  decision: "{{decision}}"
  existing_character_id: "{{optional}}"
  scope: episode
  name: "{{name}}"
  aliases: []
  role: "{{role}}"
  identity_baseline: "{{identity_baseline}}"
  visual_identity: "{{optional}}"
```

`decision` 取 `create` 或 `reuse`。`reuse` 时 `existing_character_id` 必须命中 catalog。`identity_baseline` 只写稳定身份。`visual_identity` 只写稳定外形。

### `entities/character-looks/{{clk_id}}.json`

```yaml
template_id: film.story.character_look
template_version: t1
path: entities/character-looks/{{clk_id}}.json
scaffold:
  character_id: "{{chr_id}}"
  scope: episode
  label: "{{label}}"
  wardrobe: "{{optional}}"
  hair: "{{optional}}"
  accessories: "{{optional}}"
```

### `entities/locations/{{loc_id}}.json`

```yaml
template_id: film.story.location
template_version: t1
path: entities/locations/{{loc_id}}.json
scaffold:
  decision: "{{decision}}"
  existing_location_id: "{{optional}}"
  scope: episode
  name: "{{name}}"
```

### `entities/location-looks/{{llk_id}}.json`

地点外形、气氛和光线写在造型文件里。

```yaml
template_id: film.story.location_look
template_version: t1
path: entities/location-looks/{{llk_id}}.json
scaffold:
  location_id: "{{loc_id}}"
  scope: episode
  label: "{{label}}"
  body: "{{optional}}"
  atmosphere: "{{optional}}"
  base_lighting: "{{optional}}"
  spatial_anchors: []
```

### `entities/props/{{prp_id}}.json`

```yaml
template_id: film.story.prop
template_version: t1
path: entities/props/{{prp_id}}.json
scaffold:
  scope: episode
  name: "{{name}}"
  scene_ids: []
  holder_character_id: "{{optional}}"
```

道具按名称匹配 catalog。

### `artifacts/scenes/{{scene_id}}/space.json`

米制，Z-up。`position` 是底面中心。

```yaml
template_id: film.story.scene_space
template_version: t1
path: artifacts/scenes/{{scene_id}}/space.json
scaffold:
  space_id: "{{space_id}}"
  location_id: "{{loc_id}}"
  name: "{{name}}"
  entities:
    - entity_id: "{{entity_id}}"
      name: "{{name}}"
      kind: "{{wall|prop|mark}}"
      shape: "{{room_shell|box}}"
      position: {x: 0, y: 0, z: 0}
      dimensions: {x: 1, y: 1, z: 1}
  anchors:
    - anchor_id: "{{anchor_id}}"
      kind: "{{camera_station|camera_target|character_mark}}"
      position: {x: 0, y: 0, z: 0}
```

## 分镜

### `artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/shots/{{shot_id}}/shot.json`

只选择已有 SceneSpace 锚点。本镜对白、出场角色和造型、起始画面、结束画面、视频提示、声音提示都写在这个镜头文件里。一个镜头一个连续机位。

```yaml
template_id: film.direction.shot
template_version: t1
path: artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/shots/{{shot_id}}/shot.json
scaffold:
  shot_size: "{{shot_size}}"
  shot_function: "{{shot_function}}"
  duration_sec: "{{duration_sec}}"
  spatial_intent:
    space_id: "{{space_id}}"
    camera_station_id: "{{anchor_id}}"
    camera_target_id: "{{anchor_id}}"
    axis_from_ref: "{{optional}}"
    axis_to_ref: "{{optional}}"
    entry_marks: []
    enters: []
    exits: []
  transition_in:
    kind: hard_cut
    continuity: narrative
  control_mode: reference
  source_start_line: "{{source_start_line}}"
  source_end_line: "{{source_end_line}}"
  excerpt: "{{excerpt}}"
  dialogue_lines:
    - speaker_id: "{{chr_id}}"
      text: "{{verbatim_dialogue}}"
      visibility: on_camera
  cast_bindings:
    - character_id: "{{chr_id}}"
      look_id: "{{clk_id}}"
  start_visual: "{{start_visual}}"
  end_visual: "{{end_visual}}"
  video_prompt: "{{video_prompt}}"
  audio_prompt: "{{audio_prompt}}"
  negative_prompt: "{{optional}}"
```

`excerpt` 和 `dialogue_lines.text` 必须能在 `source_start_line` 到 `source_end_line` 的原文里对上。`control_mode` 取 `reference` 或 `keyframe`。`transition_in.kind` 取 `hard_cut`、`cut_on_action`、`match_cut`、`insert`、`dissolve`、`fade`、`sound_bridge`。`continuity` 取 `narrative`、`pixel_frame`、`pixel_video`。
