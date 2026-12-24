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

本集新建实体写在本集 `entities/`，`scope` 为 `episode`，`owner_episode_id` 由 server 注入。复用 catalog 时继承原 scope 和原 owner；只有人工“提升到全剧”能通过 server 事务写入 series 主档和造型；本集 registry 同步为同 ID 的 `reuse` 引用。新集只读取 series 主档和本集实体，不扫描其他集的私有目录。解析保存不得把 episode 实体复制成 series 实体。

`pipeline.json` 是本集索引，不是模型产物。server 写入 `schema_version`、`contract_version`、`script_id`、`source_hash`、`target_duration_sec`、`scene_index` 和 `shot_order`。`scene_index` 每项包含 `scene_id`、`heading`、`source_start_line`、`source_end_line`、`source_hash`；场界和原文行号锁定，故事 turn 不得改写。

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
  weather: "{{optional}}"
  light: "{{scene_light}}"
  atmosphere: "{{optional}}"
  set_dressing: "{{optional}}"
  location_id: "{{location_id}}"
  location_look_id: "{{optional}}"
  space_id: "{{optional}}"
  cast_state:
    - character_id: "{{chr_id}}"
      look_id: "{{clk_id}}"
      hand_props: []
  dialogue_occurrences:
    - occurrence_id: "{{occurrence_id}}"
      speaker_name: "{{optional}}"
      speaker_id: "{{chr_id}}"
      text: "{{verbatim_dialogue}}"
      source_start_line: "{{source_start_line}}"
      source_end_line: "{{source_end_line}}"
      visibility: on_camera
  action_occurrences:
    - occurrence_id: "{{occurrence_id}}"
      character_id: "{{optional}}"
      text: "{{verbatim_action}}"
      source_start_line: "{{source_start_line}}"
      source_end_line: "{{source_end_line}}"
```

`story_time` 到 `set_dressing` 和 `cast_state` 是本场的状态单，整集一次定好，同一场的每个镜头都照它生成。`light` 写本场主光的方向、色温和明暗；`atmosphere` 写本场的环境声和空气感；`set_dressing` 只写本场多出来或变化了的东西，不重复地点造型。`cast_state` 列出本场在场的每个角色：`look_id` 是他本场的造型，`hand_props` 是开场时拿在手里或随身带着的道具 `prp_id`，空手写 `[]`。相邻场次的时间、造型和手持物要前后接得上。`cast_present` 由 server 从 `cast_state` 生成。

对白和动作 `text` 逐字来自对应 occurrence 行。除由 `scene_index` 持有的场头行外，本场其余非空原文行必须被 occurrence 行区间完整覆盖。`speaker_id` / `character_id` 必须命中本集可见 registry。`visibility` 取 `on_camera` 或 `off_camera`。

### `artifacts/scenes/{{scene_id}}/analysis.json`

```yaml
template_id: film.story.scene_analysis
template_version: t1
path: artifacts/scenes/{{scene_id}}/analysis.json
scaffold:
  dramatic_function: "{{dramatic_function}}"
  entry_state: "{{entry_state}}"
  exit_state: "{{exit_state}}"
  pov_character_id: "{{optional}}"
  dramatic_question: "{{optional}}"
  confidence: high
  open_questions: []
```

`pov_character_id` 是本场跟随谁的体验（观众站在谁身边），必须是本场在场角色。`dramatic_question` 用一句话写本场悬而未决的问题（例如“她会不会当场揭穿他”）。两者都只能从原文推断，不得新增剧情事实。

### `artifacts/scenes/{{scene_id}}/staging.json`

导演在写镜头之前给每场定的调度卡，由分镜意图回合撰写。光线以本场 `breakdown.json` 的 `light` 为准。

```yaml
template_id: film.direction.staging
template_version: t1
path: artifacts/scenes/{{scene_id}}/staging.json
scaffold:
  axis: "{{line_of_action}}"
  blocking: "{{positions_and_movement}}"
  emotional_arc: "{{from->to}}"
  size_rhythm: "{{how_shot_sizes_build}}"
```

### `artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json`

```yaml
template_id: film.story.scene_beat
template_version: t1
path: artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json
scaffold:
  beat_type: "{{beat_type}}"
  source_event: "{{source_event}}"
  objective: "{{optional}}"
  obstacle: "{{optional}}"
  tactic: "{{optional}}"
  subtext: "{{optional}}"
  value_shift: "{{optional}}"
  occurrence_ids: []
  source_start_line: "{{source_start_line}}"
  source_end_line: "{{source_end_line}}"
```

`beat_id` 在本集内全局唯一，必须带场前缀（例如 `S001_B001`、`S002_B001`），不同场不能复用同一个 `B001`，因为镜头 `source_beat_ids` 不带场前缀。`beat_type` 只取 `setup`、`hook`、`turn`、`reveal`、`reaction`、`action`、`resolution`。

表演依据字段服务导演和演员，不是剧情事实：`objective` 写本节拍主导角色想要什么，`obstacle` 写挡在面前的人或事，`tactic` 写他用什么方式去争取（逼问、示弱、回避……），`subtext` 写台词下面没说出口的意思，`value_shift` 写本节拍造成的情绪或权力变化，格式为 `from->to`（例如 `信任->怀疑`）。`hook`、`turn`、`reveal` 节拍应写 `value_shift`。所有字段只能从原文的动作、台词和上下文推断；原文看不出来就留空。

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

`decision` 取 `create` 或 `reuse`。`reuse` 时 `existing_character_id` 必须命中 catalog。`identity_baseline` 只写稳定身份。`visual_identity` 只写稳定外形（脸、体型、年龄感、发质），用一段叙述，不写关键词列表，不写服装、配饰和手里拿的东西。

### `entities/character-looks/{{clk_id}}.json`

```yaml
template_id: film.story.character_look
template_version: t1
path: entities/character-looks/{{clk_id}}.json
scaffold:
  character_id: "{{chr_id}}"
  decision: "{{decision}}"
  existing_look_id: "{{optional}}"
  scope: episode
  label: "{{label}}"
  wardrobe: "{{optional}}"
  hair: "{{optional}}"
  accessories: "{{optional}}"
```

只写这一造型相对角色 `visual_identity` 的变化。`accessories` 只写整场都穿戴在身上的东西（眼镜、手表、首饰）。剧本里会拿起、放下、摘下、戴上或递出的东西（包括帽子、包）不写进外形和造型，建成道具，写进 `cast_state.hand_props` 和镜头的 `hand_props`。`decision` 取 `create` 或 `reuse`；复用时 `existing_look_id` 必须命中该角色的 catalog 造型，并继承其 scope。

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

`body` 用一段叙述写这个地点在任何时间都成立的样子：结构、固定陈设、材质，不写关键词列表。时间、天气、光线、声音、气氛、人物、会更换的告示和临时物件写在各场 `breakdown.json`，同一个造型会被多个场次复用。

```yaml
template_id: film.story.location_look
template_version: t1
path: entities/location-looks/{{llk_id}}.json
scaffold:
  location_id: "{{loc_id}}"
  decision: "{{decision}}"
  existing_look_id: "{{optional}}"
  scope: episode
  label: "{{label}}"
  body: "{{optional}}"
```

### `entities/props/{{prp_id}}.json`

```yaml
template_id: film.story.prop
template_version: t1
path: entities/props/{{prp_id}}.json
scaffold:
  decision: "{{decision}}"
  existing_prop_id: "{{optional}}"
  scope: episode
  name: "{{name}}"
  body: "{{optional}}"
  scene_ids: []
  holder_character_id: "{{optional}}"
```

`decision` 取 `create` 或 `reuse`。道具按名称匹配 catalog；复用时 `existing_prop_id` 必须命中 catalog 并继承原 scope。`body` 只用一段叙述写可指认该道具的稳定外形，不写当前位置、临时状态或持有人。持有人属于场/镜头状态；`holder_character_id` 仅用于全剧稳定的专属持有关系。

### `artifacts/scenes/{{scene_id}}/space.json`

米制，Z-up。`position` 是底面中心。每场必须有 SceneSpace、至少一个 `camera_station` 和 `camera_target`；`cast_present` 中每个角色必须有显式绑定 `character_id` 的 `character_mark`。固定道具用 `prop_id` 连接共享 registry。人能坐上或躺上的东西（床、椅、台阶、当座位的木箱等）写 `support: true`，其他实体不写。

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
      support: "{{optional}}"
  anchors:
    - anchor_id: "{{anchor_id}}"
      kind: "{{camera_station|camera_target|character_mark}}"
      character_id: "{{optional}}"
      prop_id: "{{optional}}"
      position: {x: 0, y: 0, z: 0}
```

## 分镜

### `artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/shots/{{shot_id}}/shot.json`

只选择已有 SceneSpace 锚点。本镜发声、出场角色和造型、本镜道具、起始画面、结束画面、视频提示、声音提示都写在这个镜头文件里。一个镜头一个连续机位。`start_visual`、`end_visual` 和 `video_prompt` 用连贯叙述写目标画面，点名 `cast_bindings` 里的角色和造型。外貌以角色和造型文件为准，提示词不重复堆外形，也不写修改指令。

```yaml
template_id: film.direction.shot
template_version: t1
path: artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/shots/{{shot_id}}/shot.json
scaffold:
  shot_size: "{{shot_size}}"
  shot_function: "{{shot_function}}"
  camera_angle: eye
  camera_move: static
  duration_sec: "{{duration_sec}}"
  spatial_intent:
    space_id: "{{space_id}}"
    camera_station_id: "{{anchor_id}}"
    camera_target_id: "{{anchor_id}}"
    camera_end_station_id: "{{optional}}"
    camera_end_target_id: "{{optional}}"
    lens_mm: 35
    aspect_ratio: 0.5625
    axis_from_ref: "{{optional}}"
    axis_to_ref: "{{optional}}"
    entry_marks:
      - character_id: "{{chr_id}}"
        anchor_id: "{{anchor_id}}"
        posture: stand
        gaze_ref: "{{optional}}"
    exit_marks:
      - character_id: "{{chr_id}}"
        anchor_id: "{{anchor_id}}"
        posture: stand
        gaze_ref: "{{optional}}"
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
    - kind: dialogue
      speaker_id: "{{chr_id}}"
      text: "{{verbatim_dialogue}}"
      visibility: on_camera
  cast_bindings:
    - character_id: "{{chr_id}}"
      look_id: "{{clk_id}}"
  prop_ids: []
  composition: "{{optional}}"
  performance: []
  start_visual: "{{start_visual}}"
  end_visual: "{{end_visual}}"
  video_prompt: "{{video_prompt}}"
  audio_prompt: "{{audio_prompt}}"
  negative_prompt: "{{optional}}"
```

`shot_size` 只取 `extreme_wide`（大远景）、`wide`（全景）、`medium`（中景）、`medium_close`（中近景）、`close`（近景特写）、`extreme_close`（大特写）、`insert`（物件插入）、`empty`（空镜）。`extreme_wide` 和 `wide` 要求镜头两端所有在场角色都入画。`medium`、`medium_close`、`close`、`extreme_close` 由 server 按景别取景：对准本镜主体（目标锚点指向的角色，否则画内说话人），沿机位到主体的直线推近，画面竖向分别容纳约 1.3、0.95、0.68、0.42 米；固定机位的主体会走出画面时保留原机位。编译结果里的 `camera.start/end` 是取景后的实际机位和焦距，`authored_lens_mm` 是分镜写的焦距。`camera_angle` 取 `eye`、`high`、`low`、`overhead`。`camera_move` 取 `static`、`push_in`、`pull_out`、`pan`、`track`、`handheld`：`static` 和 `pan` 不得设置不同的 `camera_end_station_id`；`push_in`、`pull_out`、`track` 必须设置不同的终点机位，`push_in` 的终点离拍摄目标更近，`pull_out` 更远。景别、角度和运镜在 intent 通过后锁定。

`composition` 写画面构图（前景遮挡、三分位、留白、纵深、对称……），`performance` 每项为 `{character_id, action, emotion, subtext}`，只写 `cast_bindings` 里的角色，`action` 必须是看得见的表演动作，`subtext` 从节拍的潜台词落到这一镜。两者由 execution 写，可以为空。`entry_marks` / `exit_marks` 分别描述镜头两端的真实位置；未写 `exit_marks` 时由 server 继承入口。`posture` 只取 `stand`（缺省）、`sit`、`lie`；`sit` 和 `lie` 的支撑物是锚点正下方标了 `support: true` 的实体，高度取它的顶面；没有时坐按椅高、躺按地面算。`hand_props` 缺省时由 server 沿用同场上一镜结束时手里的东西，第一镜沿用 `cast_state`；本镜里拿起、放下、摘下或递出时，才在对应的 mark 上写此刻手里的全部道具，空手写 `[]`。`cast_bindings` 的 `look_id` 缺省时取本场 `cast_state` 的造型，剧本写了换装才另写。`enters` / `exits` 的元素为出场或离场角色的 `character_id` 字符串。`camera_end_station_id` 缺省时机位不移动。`camera_end_target_id` 是镜头末尾对准的另一个 `camera_target`，`static` 不可设置；`pan` 和 `track` 未设置时，末尾转向本镜走动距离最远角色的终点（仅当尾帧构图仍满足景别时）。

`excerpt` 只作原文追溯，不进入配音和口型。`dialogue_lines` 按说话先后排列。`kind` 取 `dialogue` 或 `voiceover`。`dialogue` 必须写 `speaker_id`。`voiceover` 不写 `speaker_id`。`text` 必须能在 `source_start_line` 到 `source_end_line` 的原文里对上。`visibility` 取 `on_camera` 或 `off_camera`。`prop_ids` 只列本镜画面或手中出现的道具。`control_mode` 取 `reference` 或 `keyframe`。`transition_in.kind` 取 `hard_cut`、`cut_on_action`、`match_cut`、`insert`、`dissolve`、`fade`、`sound_bridge`。`continuity` 取 `narrative`、`pixel_frame`、`pixel_video`。
