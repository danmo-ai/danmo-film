/** Readable labels for artifact JSON, so pages never have to show bare keys. */
const LABELS: Record<string, [string, string]> = {
  action: ['动作', 'Action'], adaptation_notes: ['改编说明', 'Adaptation notes'], age: ['年龄', 'Age'],
  anchor_id: ['锚点编号', 'Anchor id'], anchors: ['锚点', 'Anchors'], appearance: ['外貌', 'Appearance'],
  arc: ['人物弧光', 'Arc'], artifact_id: ['产物编号', 'Artifact id'], aspect_ratio: ['画幅', 'Aspect ratio'],
  asset_id: ['素材', 'Asset'], asset_ref: ['素材', 'Asset'], audio_plan: ['声音设计', 'Audio plan'],
  audio_prompt: ['声音', 'Audio'], axis: ['轴线', 'Axis'], axis_from_ref: ['轴线起点', 'Axis from'],
  axis_to_ref: ['轴线终点', 'Axis to'], clip_id: ['片段编号', 'Clip id'], group_id: ['镜头组', 'Shot group'],
  take_id: ['使用的视频版本', 'Take'], take_ref: ['使用的视频版本', 'Take'], source_in_sec: ['素材入点（秒）', 'Source in (s)'],
  source_out_sec: ['素材出点（秒）', 'Source out (s)'], timeline_start_sec: ['成片起点（秒）', 'Starts at (s)'],
  gain: ['音量', 'Gain'], muted: ['静音', 'Muted'], native_audio: ['画面原声', 'Take audio'],
  fade_in_sec: ['淡入（秒）', 'Fade in (s)'], fade_out_sec: ['淡出（秒）', 'Fade out (s)'], beat_id: ['节拍编号', 'Beat id'], beat_type: ['节拍类型', 'Beat type'],
  beats: ['节拍', 'Beats'], blocking: ['走位', 'Blocking'], camera: ['机位', 'Camera'], camera_angle: ['角度', 'Angle'],
  camera_end_station_id: ['收尾机位', 'End station'], camera_end_target_id: ['收尾对准', 'End target'],
  camera_move: ['运镜', 'Move'], camera_station_id: ['机位点', 'Station'], camera_target_id: ['对准点', 'Target'],
  cast_bindings: ['出场角色与造型', 'Cast and looks'], chapters: ['章节', 'Chapters'], character_arc: ['人物弧光', 'Character arc'],
  character_id: ['角色', 'Character'], characters: ['角色', 'Characters'], composition: ['构图', 'Composition'],
  conflict: ['冲突', 'Conflict'], content: ['内容', 'Content'], continuity: ['衔接方式', 'Continuity'],
  control_mode: ['控制方式', 'Control mode'], description: ['描述', 'Description'], dialogue: ['台词', 'Dialogue'],
  dialogue_lines: ['台词', 'Dialogue'], dimensions: ['尺寸', 'Size'], director_profile_id: ['导演预设', 'Director profile'],
  dramatic_question: ['戏剧问题', 'Dramatic question'], duration_sec: ['时长（秒）', 'Duration (s)'], emotion: ['情绪', 'Emotion'],
  end: ['结束', 'End'], end_sec: ['结束（秒）', 'End (s)'], end_visual: ['结束画面', 'Closing frame'],
  entities: ['实体', 'Entities'], entity_id: ['实体编号', 'Entity id'], episodes: ['分集', 'Episodes'],
  events: ['事件', 'Events'], excerpt: ['对应原文', 'Source text'], facing: ['朝向', 'Facing'], framed: ['拍谁', 'Framed'],
  genre: ['类型', 'Genre'], goal: ['目标', 'Goal'], handoff: ['交接', 'Handoff'], heading: ['场景标题', 'Heading'],
  hook: ['钩子', 'Hook'], id: ['编号', 'Id'], input_manifest_hash: ['输入指纹', 'Input hash'], kind: ['类别', 'Kind'],
  label: ['名称', 'Label'], lens_mm: ['焦段（mm）', 'Lens (mm)'], line: ['台词', 'Line'], lines: ['行号', 'Lines'],
  location: ['地点', 'Location'], location_id: ['地点', 'Location'], locations: ['地点', 'Locations'], logline: ['一句话梗概', 'Logline'],
  look_id: ['造型', 'Look'], looks: ['造型', 'Looks'], mood: ['情绪基调', 'Mood'], motivation: ['动机', 'Motivation'],
  name: ['名称', 'Name'], negative_prompt: ['避免出现', 'Avoid'], note: ['备注', 'Note'], notes: ['备注', 'Notes'],
  objective: ['目的', 'Objective'], obstacle: ['阻碍', 'Obstacle'], open_questions: ['待确认问题', 'Open questions'],
  parent_id: ['挂靠于', 'Parent'], performance: ['表演', 'Performance'], personality: ['性格', 'Personality'],
  position: ['位置', 'Position'], pov_character_id: ['视角人物', 'Point of view'], premise: ['故事前提', 'Premise'],
  prop_ids: ['道具', 'Props'], props: ['道具', 'Props'], relationships: ['人物关系', 'Relationships'],
  review_status: ['审核状态', 'Review status'], role: ['身份', 'Role'], rules: ['规则', 'Rules'], scene_id: ['场', 'Scene'],
  scenes: ['场次', 'Scenes'], screen_side: ['画面位置', 'Screen side'], setting: ['背景', 'Setting'], shot_function: ['镜头作用', 'Function'],
  shot_id: ['镜号', 'Shot'], shot_ids: ['镜头', 'Shots'], shot_size: ['景别', 'Shot size'], side: ['从哪侧拍', 'Side'],
  source_beat_ids: ['来自节拍', 'Source beats'], source_end_line: ['原文结束行', 'Source end line'],
  source_start_line: ['原文起始行', 'Source start line'], space_id: ['空间', 'Space'], spatial: ['空间坐标', 'Spatial'],
  spatial_intent: ['机位意图', 'Camera intent'], speaker_id: ['说话人', 'Speaker'], start: ['起始', 'Start'],
  start_sec: ['开始（秒）', 'Start (s)'], start_visual: ['起始画面', 'Opening frame'], status: ['状态', 'Status'],
  subtext: ['潜台词', 'Subtext'], summary: ['摘要', 'Summary'], synopsis: ['故事梗概', 'Synopsis'], tactic: ['手段', 'Tactic'],
  target_duration_sec: ['目标时长（秒）', 'Target duration (s)'], text: ['文本', 'Text'], themes: ['主题', 'Themes'],
  time_of_day: ['时间', 'Time of day'], title: ['标题', 'Title'], tone: ['基调', 'Tone'], transition_in: ['与上一镜衔接', 'Transition in'],
  units: ['单位', 'Units'], up_axis: ['向上轴', 'Up axis'], value_shift: ['价值变化', 'Value shift'], video_prompt: ['视频提示词', 'Video prompt'],
  visual_style_id: ['视觉风格', 'Visual style'], walkable: ['可通行', 'Walkable'], wardrobe: ['服装', 'Wardrobe'],
  import_kind: ['导入方式', 'Import kind'], locale: ['语言', 'Locale'], text_hash: ['原文指纹', 'Text hash'],
  chapter_order: ['章节顺序', 'Chapter order'], chapter_refs: ['章节引用', 'Chapter refs'], series_id: ['剧集系列', 'Series'],
  source_id: ['原著', 'Source'], source_ref: ['原著引用', 'Source ref'], bible_id: ['原著圣经', 'Bible'], bible_ref: ['原著圣经', 'Bible'],
  plan: ['大纲', 'Plan'], plan_id: ['分集大纲', 'Plan'], plan_ref: ['分集大纲', 'Plan'], candidate_id: ['候选剧本', 'Candidate'],
  candidate_ref: ['候选剧本', 'Candidate'], episode_id: ['分集', 'Episode'], episode_number: ['集数', 'Episode number'],
  updated_at: ['更新时间', 'Updated'], created_at: ['创建时间', 'Created'], approval_ref: ['验收记录', 'Approval'], approved: ['已验收', 'Approved'],
  blockers: ['待处理疑点', 'Blockers'], findings: ['审校发现', 'Findings'], script_md: ['剧本正文', 'Script'], script_text: ['剧本正文', 'Script'],
  script_hash: ['剧本指纹', 'Script hash'], scene_refs: ['场次引用', 'Scene refs'], event_refs: ['事件引用', 'Event refs'],
  outline_refs: ['大纲引用', 'Outline refs'], paragraph_refs: ['段落引用', 'Paragraph refs'], outline: ['大纲', 'Outline'],
  start_line: ['起始行', 'Start line'], end_line: ['结束行', 'End line'], char_count: ['字数', 'Characters'], config: ['生成配置', 'Settings'],
  order: ['顺序', 'Order'], index: ['序号', 'Index'], run_id: ['运行编号', 'Run'], producer: ['生成来源', 'Producer'],
  lock_ref: ['锁本', 'Lock'], locks: ['锁本', 'Locks'], revision_note: ['修订说明', 'Revision note'], revised_by: ['修订人', 'Revised by'],
  artifact_path: ['文件位置', 'File'], axis_id: ['轴线编号', 'Axis id'], entry: ['开始时的站位', 'Start marks'],
  exit: ['结束时的站位', 'End marks'], entry_marks: ['起始走位点', 'Entry marks'], exit_marks: ['结束走位点', 'Exit marks'],
  subjects: ['画面人物', 'Subjects'], posture: ['姿态', 'Posture'], gaze_ref: ['视线', 'Gaze'], faces_id: ['面向', 'Faces'],
  hand_props: ['手持道具', 'Hand props'], enters: ['入画', 'Enters'], exits: ['出画', 'Exits'], space: ['空间', 'Space'],
  visibility: ['是否在画面内', 'Visibility'], delivery: ['语气', 'Delivery'], speaker_name: ['说话人', 'Speaker'],
  group_merge: ['并组', 'Merge group'], world_set_id: ['片场', 'Set'], worn_props: ['佩戴道具', 'Worn props'], yaw_deg: ['朝向角', 'Yaw'],
};

const VALUES: Record<string, Record<string, [string, string]>> = {
  shot_size: {
    extreme_wide: ['大远景', 'Extreme wide'], wide: ['远景', 'Wide'], medium: ['中景', 'Medium'],
    medium_close: ['中近景', 'Medium close'], close: ['近景', 'Close'], extreme_close: ['特写', 'Extreme close'],
    insert: ['插入', 'Insert'], empty: ['空镜', 'Empty'],
  },
  camera_angle: { eye: ['平视', 'Eye level'], high: ['俯拍', 'High'], low: ['仰拍', 'Low'], overhead: ['顶拍', 'Overhead'] },
  camera_move: {
    static: ['固定', 'Static'], push_in: ['推', 'Push in'], pull_out: ['拉', 'Pull out'],
    pan: ['摇', 'Pan'], track: ['移', 'Track'], handheld: ['手持', 'Handheld'],
  },
  side: { front: ['正面', 'Front'], profile: ['侧面', 'Profile'], back: ['背面', 'Back'] },
  shot_function: {
    establishing: ['建立', 'Establishing'], narrative: ['叙事', 'Narrative'], dialogue: ['对话', 'Dialogue'],
    emotion: ['情绪', 'Emotion'], action: ['动作', 'Action'], insert: ['插入', 'Insert'], long_take: ['长镜头', 'Long take'],
  },
  continuity: {
    narrative: ['叙事衔接', 'Narrative'], pixel_frame: ['接上一镜尾帧', 'Previous last frame'],
    pixel_video: ['延续上一镜视频', 'Extends previous clip'],
  },
  control_mode: { reference: ['参考图', 'Reference'], keyframe: ['首帧静帧', 'Keyframe'] },
  kind: {
    hard_cut: ['硬切', 'Hard cut'], cut_on_action: ['动作切', 'Cut on action'], match_cut: ['匹配剪辑', 'Match cut'],
    insert: ['插入', 'Insert'], dissolve: ['叠化', 'Dissolve'], fade: ['淡入淡出', 'Fade'], sound_bridge: ['声音过桥', 'Sound bridge'],
    wall: ['墙', 'Wall'], prop: ['道具', 'Prop'], camera_station: ['机位点', 'Camera station'],
    camera_target: ['对准点', 'Camera target'], character_mark: ['走位点', 'Character mark'],
  },
  posture: { stand: ['站', 'Standing'], sit: ['坐', 'Sitting'], lie: ['躺', 'Lying'] },
  import_kind: { paste: ['粘贴', 'Pasted'], txt: ['TXT 文件', 'TXT file'], md: ['Markdown 文件', 'Markdown file'] },
  locale: { zh: ['中文', 'Chinese'], en: ['英文', 'English'] },
};

export function fieldLabel(key: string, zh: boolean): string {
  return LABELS[key]?.[zh ? 0 : 1] ?? key.replace(/_/g, ' ');
}

export function fieldValue(key: string, value: unknown, zh: boolean, names?: Map<string, string>): string {
  if (typeof value === 'boolean') return value ? (zh ? '是' : 'Yes') : (zh ? '否' : 'No');
  if (typeof value === 'number') return String(Math.round(value * 1000) / 1000);
  const text = String(value ?? '');
  return VALUES[key]?.[text]?.[zh ? 0 : 1] ?? names?.get(text) ?? text;
}

export function isEmptyValue(value: unknown): boolean {
  if (value == null || value === '') return true;
  if (Array.isArray(value)) return value.length === 0;
  return typeof value === 'object' && Object.keys(value as object).length === 0;
}
