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
    staging.json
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

`story_time` 到 `set_dressing` 和 `cast_state` 是本场的状态单，整集一次定好，同一场的每个镜头都照它生成。`light` 写本场主光的方向、色温和明暗；`atmosphere` 写本场的环境声和空气感；`set_dressing` 只写本场多出来或变化了的东西，不重复地点造型。`cast_state` 列出本场在场的每个角色：`look_id` 是他本场的造型，`hand_props` 是开场时拿在手里或随身带着的道具 `prp_id`，空手写 `[]`；它是写分镜时的参考，不会自动进入镜头。相邻场次的时间、造型和手持物要前后接得上。分镜和画面描述的调用看不到 `cast_state` 里的 `hand_props`：手里拿着什么按剧本写进镜头文字。`cast_present` 由 server 从 `cast_state` 生成。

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
  axis: "{{line_of_action}}"
  blocking: "{{positions_and_movement}}"
  emotional_arc: "{{from->to}}"
  size_rhythm: "{{how_shot_sizes_build}}"
  open_questions: []
```

`pov_character_id` 是本场跟随谁的体验（观众站在谁身边），必须是本场在场角色。`dramatic_question` 用一句话写本场悬而未决的问题（例如“她会不会当场揭穿他”）。两者都只能从原文推断，不得新增剧情事实。`axis`、`blocking`、`emotional_arc`、`size_rhythm` 是本场的导演调度，本场每个镜头都照它拍：`axis` 写关系轴线在哪两个人或物之间，`blocking` 写各人在场景里的位置和走位，`emotional_arc` 写本场情绪从什么到什么，`size_rhythm` 写景别怎样推进。

### `artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json`

```yaml
template_id: film.story.scene_beat
template_version: t1
path: artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/beat.json
scaffold:
  beat_type: "{{beat_type}}"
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
  name: "{{name}}"
  aliases: []
  role: "{{role}}"
  identity_baseline: "{{identity_baseline}}"
  visual_identity: "{{optional}}"
```

复用 catalog 里的角色时沿用它的 `chr_id`，新角色用新的 id。`identity_baseline` 只写稳定身份。`visual_identity` 只写稳定外形（脸、体型、年龄感、发质），用一段叙述，不写关键词列表，不写服装、配饰和手里拿的东西。

### `entities/character-looks/{{clk_id}}.json`

```yaml
template_id: film.story.character_look
template_version: t1
path: entities/character-looks/{{clk_id}}.json
scaffold:
  character_id: "{{chr_id}}"
  label: "{{label}}"
  wardrobe: "{{optional}}"
  hair: "{{optional}}"
  accessories: "{{optional}}"
```

只写这一造型相对角色 `visual_identity` 的变化。`accessories` 只写整场都穿戴在身上的东西（眼镜、手表、首饰）。剧本里会拿起、放下、摘下、戴上或递出的东西（包括帽子、包）不写进外形和造型，建成道具：戴在或背在身上时写进镜头 mark 的 `worn_props`，拿在手里时只写进镜头文字。复用该角色在 catalog 里的造型时沿用它的 `clk_id`。

### `entities/locations/{{loc_id}}.json`

```yaml
template_id: film.story.location
template_version: t1
path: entities/locations/{{loc_id}}.json
scaffold:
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
  label: "{{label}}"
  body: "{{optional}}"
```

### `entities/props/{{prp_id}}.json`

```yaml
template_id: film.story.prop
template_version: t1
path: entities/props/{{prp_id}}.json
scaffold:
  name: "{{name}}"
  body: "{{optional}}"
  scene_ids: []
```

道具按名称匹配 catalog，复用时沿用它的 `prp_id`。`body` 只用一段叙述写可指认该道具的稳定外形，不写当前位置、临时状态或持有人，谁拿着或戴着它写在 `cast_state`、镜头文字和 `worn_props`。

### `artifacts/scenes/{{scene_id}}/space.json`

米制，Z-up。`position` 是底面中心。每场必须有 SceneSpace。`entities` 是墙和固定大件，固定道具用 `prop_id` 连接共享 registry；人能坐上或躺上的东西（床、椅、台阶、当座位的木箱等）写 `support: true`，其他实体不写。`anchors` 只写有名字的位置点（`kind: character_mark`）：剧本让人起始、走到或进门的每个地方各一个，名称说明它在哪（如“床边”“门口”）。坐或躺的位置点放在那件家具上。机位由 server 放，不写。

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
      kind: character_mark
      name: "{{name}}"
      position: {x: 0, y: 0, z: 0}
```

### `artifacts/scenes/{{scene_id}}/staging.json`

本场的场面调度：谁从哪个位置点开始，之后在哪个节拍走动、坐下、起身、进场或离场。同一件事只写在这里，每个镜头的站位由 server 按节拍顺序推出。

```yaml
template_id: film.story.scene_staging
template_version: t1
path: artifacts/scenes/{{scene_id}}/staging.json
scaffold:
  positions:
    - character_id: "{{chr_id}}"
      anchor_id: "{{anchor_id}}"
      posture: stand
      gaze_ref: "{{optional}}"
      worn_props: []
  moves:
    - beat_id: "{{beat_id}}"
      character_id: "{{chr_id}}"
      anchor_id: "{{anchor_id}}"
      posture: stand
      exit: false
```

`positions` 只写本场开头就在的人。`moves` 按发生顺序写：走到别处写 `anchor_id`；原地坐下、躺下或起身只写 `posture`；中途进场的人用一条带 `anchor_id` 的 move；离场写 `exit: true`。`worn_props` 是戴在或背在身上的道具 ID，穿脱时在 move 里写新的完整列表。手里拿着什么不记在这里。

## 分镜

### `artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/shots/{{shot_id}}/shot.json`

站位和机位由 server 按本场 `staging.json` 推出。本镜发声、出场角色和造型、本镜道具、起始画面、结束画面、视频提示、声音提示都写在这个镜头文件里。一个镜头一个连续机位。`start_visual`、`end_visual` 和 `video_prompt` 用连贯叙述写目标画面，点名出场角色。外貌以角色和造型文件为准，提示词不重复堆外形，也不写修改指令。`video_prompt` 只写起始画面之后发生的动作、表演、声画和镜头变化，不复述 `start_visual` 里已经写过的环境、站位和外形。

```yaml
template_id: film.direction.shot
template_version: t1
path: artifacts/scenes/{{scene_id}}/beats/{{beat_id}}/shots/{{shot_id}}/shot.json
scaffold:
  shot_size: "{{shot_size}}"
  visual_focus: ""
  readable_text: ""
  prop_transfer: null
  camera_angle: eye
  camera_move: static
  duration_sec: "{{duration_sec}}"
  spatial_intent:
    framed: ["{{chr_id}}"]
    side: front
  transition_in:
    kind: hard_cut
    handoff: ""
  source_start_line: "{{source_start_line}}"
  source_end_line: "{{source_end_line}}"
  dialogue_lines:
    - occurrence_id: "{{occurrence_id}}"
      kind: dialogue
  prop_ids: []
  composition: "{{optional}}"
  performance: []
  start_visual: "{{start_visual}}"
  end_visual: "{{end_visual}}"
  video_prompt: "{{video_prompt}}"
  audio_prompt: "{{audio_prompt}}"
  negative_prompt: "{{optional}}"
```

`visual_focus` 描述观众必须看清的主体和变化，物件插入镜必填。`readable_text` 只填本镜道具上必须读清的原文，不含字幕。直接交接道具的镜头填写 `prop_transfer: {prop_id, from, to}`，from 和 to 为角色 ID，双方都入画，交接点可达。其余镜头省略交接字段。

`shot_size` 只取 `extreme_wide`（大远景）、`wide`（全景）、`medium`（中景）、`medium_close`（中近景）、`close`（近景特写）、`extreme_close`（大特写）、`insert`（物件插入）、`empty`（空镜）。`extreme_wide` 和 `wide` 要求镜头两端所有在场角色都入画。`medium`、`medium_close`、`close`、`extreme_close` 由 server 按景别取景：对准本镜主体，沿机位到主体的直线推近，画面竖向分别容纳约 1.3、0.95、0.68、0.42 米；固定机位的主体会走出画面时保留原机位。景别优先于人数：画面只对准主体，其他角色可以出画，白模只在主体或画内说话人出画时告警。`pan` 停在原机位只做转动，用变焦取景。编译结果里的 `camera.start/end` 是取景后的实际机位和焦距，`authored_lens_mm` 是分镜写的焦距。`camera_angle` 取 `eye`、`high`、`low`、`overhead`。`camera_move` 取 `static`、`push_in`、`pull_out`、`pan`、`track`、`handheld`，终点机位由 server 放。景别、角度和运镜在 intent 通过后锁定。

导演可补足剧本留白中的动作衔接、视线、持物手、陈设和光向。把切入时需要承接的可见状态写进 `transition_in.handoff`，切镜动机写进 `motivation`。连续动作的上一镜尾画面与下一镜首画面应对得上。以剧本、已绑定造型和实际站位为准，禁止补写新事件、人物关系、线索或提前揭示剧情。

道具在本镜的 `prp_id` 写进 `prop_ids`，不从 `cast_state` 或上一镜延续。拿着什么、何时拿起放下，按剧本写在镜头文字里；戴在身上的道具写在 `staging.json` 的 `worn_props`。

`composition` 写画面构图（前景遮挡、三分位、留白、纵深、对称……），`performance` 每项为 `{character_id, action, emotion, subtext}`，只写本镜出场角色，`action` 必须是看得见的表演动作，`subtext` 从节拍的潜台词落到这一镜。两者由 execution 写，可以为空。`spatial_intent.framed` 列出本镜画面里看得见的角色，第一个是主体；`extreme_wide` 和 `wide` 由 server 放入所有在场的人，插入和空镜可以为空。`side` 是从哪侧拍主体：`front`（缺省，从对方那一端拍主体的脸）、`profile`（侧面，两人并排最清楚）、`back`（过主体肩看向对方）。机位、焦距、屏幕左右和轴线由 server 计算，不会越轴。`cast_bindings` 由 server 按 `framed` 生成，造型取本场 `cast_state`；只有剧本写了换装，才为换装的角色写 `cast_bindings: [{character_id, look_id}]`。

`dialogue_lines` 按说话先后列出本镜说出的对白 `occurrence_id`，台词原文、说话人和可见性由 server 从该 occurrence 带入。`kind` 取 `dialogue`（缺省）或 `voiceover`，`voiceover` 只用于没有说话人的旁白。只把画面里看得见的角色写进 `framed`；说话人不在 `framed` 里（电话里、门外、反应镜头里的画外人）时，server 把这句记为画外 `off_camera`。对应的原文行要落在 `source_start_line` 到 `source_end_line` 内。`prop_ids` 只列本镜画面或手中出现的道具。`control_mode` 缺省为 `reference`，需要先出首帧静图时写 `keyframe`。`transition_in.kind` 取 `hard_cut`、`cut_on_action`、`match_cut`、`insert`、`dissolve`、`fade`、`sound_bridge`。`continuity` 缺省为 `narrative`，只有接上一镜画面时才写 `pixel_frame` 或 `pixel_video`。
