/** Functional directing preset (camera grammar, pacing, cut discipline). */
export interface DirectorProfile {
  id: string;
  label: string;
  prompt: string;
}

/** A line-referenced scene boundary produced by script normalization. */
export interface ScriptSceneHint {
  heading: string;
  int_ext?: string;
  location_text?: string;
  story_time?: string;
  synopsis?: string;
  source_start_line: number;
  source_end_line: number;
}

/** Result of the existing-script normalization entry. */
export interface ScriptNormalizeResult {
  mode: 'split' | 'rewrite' | 'none';
  script_text: string;
  title?: string;
  used_llm: boolean;
  changes?: string[];
  open_questions?: string[];
  dialogue_warnings?: string[];
  scene_hints?: ScriptSceneHint[];
  pipeline?: ScriptPipeline;
}
/** audio lanes (matches backend validAudioMode). */
export type RenderAudioMode = 'native_audio' | 'post_tts_lipsync_pending' | 'silent';

/** Legacy shot-plan media binding kept for reading legacy render plans. */
export interface MediaBinding {
  role: string;
  asset_id: string;
  purpose?: string;
}

export type RenderStrategy = 'segmented_i2v' | 'latent_extend';

export interface RenderPromptOverrides {
  keyframe_prompt?: string;
  video_prompt?: string;
  negative_prompt?: string;
}

export interface GalleryItem {
  path: string;
  name: string;
  width: number;
  height: number;
  duration_seconds: number | null;
  created_at: string;
  title: string;
  prompt: string;
  model: string;
  thumbnail: string;
  mime_type?: string;
  source_task_id?: string;
  source_action?: string | null;
  metadata: Record<string, unknown>;
}

/** A previously generated image offered for restore into a cast/scene/prop slot. */
export interface AssetHistoryPick {
  assetId: string;
  jobId: string;
  phase: string;
  target: Record<string, unknown>;
  /** Original generation prompt, when the job still carries it. */
  prompt?: string;
}

export interface GalleryGroup {
  id: string;
  title: string;
  kind: string;
  asset_count: number;
  preview_assets: GalleryItem[];
  created_at: string;
  updated_at: string;
  metadata: Record<string, unknown>;
}

export interface AssetRow {
  id: string;
  path?: string;
  mime_type?: string;
  metadata?: Record<string, unknown>;
  thumbnail_url?: string;
  duration_seconds?: number | null;
  width?: number;
  height?: number;
  created_at?: string;
  kind?: string;
  source_task_id?: string;
  source_action?: string | null;
  parent_asset_id?: string | null;
  relation_type?: string | null;
}

/** Film's single async execution record (`film_jobs`). */
/** One persisted pipeline step under a Job. */
export interface JobStep {
  name: string;
  status: 'running' | 'completed' | 'failed' | string;
  started_at?: string;
  finished_at?: string;
  llm_calls?: number;
  input_ref?: Record<string, unknown>;
  output_ref?: Record<string, unknown>;
  data?: Record<string, unknown>;
  error?: string;
}

export interface Job {
  id: string;
  /** Persisted per-stage breakdown of a long parse/blueprint run. */
  steps?: JobStep[];
  kind: 'image' | 'audio' | 'video_group' | 'parse' | 'video' | string;
  phase?: string;
  series_id?: string;
  episode_id?: string;
  group_id?: string;
  shot_id?: string;
  status: 'queued' | 'running' | 'completed' | 'failed' | 'cancelled' | string;
  progress?: number;
  attempt: number;
  provider_task_id?: string;
  model_call_id?: string;
  model_profile?: string;
  request_hash?: string;
  target?: Record<string, unknown>;
  result?: Record<string, unknown>;
  request?: Record<string, unknown>;
  error?: string;
  created_at: string;
  started_at?: string;
  finished_at?: string;
  updated_at: string;
  /** Resolved by the list endpoint so the UI never matches ids itself. */
  series_title?: string;
  episode_title?: string;
}


export interface ModelConfig {
  name: string | { zh?: string; en?: string };
  description?: string | { zh?: string; en?: string };
  name_en?: string;
  description_en?: string;
  successor?: string;
  distilled_from?: string;
  distilled_variant?: string;
  [key: string]: unknown;
}

export interface VersionConfig {
  name?: string | { zh?: string; en?: string };
  [key: string]: unknown;
}

export interface RegistryData {
  engines?: Record<string, unknown>;
  models?: Record<string, ModelConfig>;
  categories?: Record<string, unknown>;
  [key: string]: unknown;
}

export interface SystemInfo {
  env_ready: boolean;
  platform: string;
  architecture: string;
  memory_gb: number;
  memory_used_gb?: number;
  memory_available_gb?: number;
  mlx_active_gb?: number;
  mlx_peak_gb?: number;
  mlx_memory_limit: number;
  /** Host can run FLUX ControlNet / Fill (MLX today). From GET /api/settings/system. */
  controlnet_runtime_available?: boolean;
  python_version?: string;
  dependencies?: Record<string, string>;
  [key: string]: unknown;
}

export interface SettingsData {
  language?: string;
  [key: string]: unknown;
}

export type PageKey =
  | 'image_create'
  | 'avatar_create'
  | 'long_video_create'
  | 'audio_create'
  | 'lora_train'
  | 'models'
  | 'prompts'
  | 'assistant'
  | 'settings';

export interface LineageNode {
  id: string;
  kind: string;
  file_path: string;
  thumbnail_path: string | null;
  width: number | null;
  height: number | null;
  created_at: string;
  metadata: Record<string, unknown>;
  relation_type: string | null;
  parent: LineageNode | null;
  children: LineageNode[];
}

export type CanvasLayerRole = 'asset' | 'reference' | 'control';

export interface CanvasItemState {
  x: number;
  y: number;
  scale: number;
  visible: boolean;
  zIndex: number;
  /** User or AI note attached to this canvas node (MindCraft-style describe). */
  note?: string;
  /** Session-local display name (does not rename gallery asset). */
  label?: string;
  /** Layer semantics (Invoke-style); default asset nodes. */
  layerRole?: CanvasLayerRole;
}

export interface CanvasOverlayLayer {
  path: string;
  x: number;
  y: number;
  scale: number;
  opacity: number;
  visible: boolean;
}

export type CanvasOverlayKind =
  | 'reference'
  | 'control'
  | 'start_frame'
  | 'tail_frame'
  | 'video_source'
  | 'cover_source';

/** Ephemeral retouch mask preview (not persisted in canvas session). */
export interface CanvasMaskPreviewState {
  dataUrl: string;
  width: number;
  height: number;
}

export type CanvasExtendDirection = 'top' | 'bottom' | 'left' | 'right';

/** Ephemeral extend-outpaint zone preview on canvas (not persisted). */
export interface CanvasExtendPreviewState {
  directions: CanvasExtendDirection[];
  pixels: number;
}

export interface CanvasOverlaysState {
  reference?: CanvasOverlayLayer | null;
  control?: CanvasOverlayLayer | null;
  start_frame?: CanvasOverlayLayer | null;
  tail_frame?: CanvasOverlayLayer | null;
  video_source?: CanvasOverlayLayer | null;
  cover_source?: CanvasOverlayLayer | null;
}

export interface CanvasViewportState {
  zoom: number;
  panX: number;
  panY: number;
}

export interface CanvasStagingState {
  x: number;
  y: number;
  width: number;
  height: number;
  visible: boolean;
}

export interface CanvasEdge {
  from: string;
  to: string;
  relation: string;
}

export interface CanvasComposerSnapshot {
  prompt?: string;
  title?: string;
  model?: string;
  version?: string;
  negative_prompt?: string;
  seed?: string;
  mode?: string;
  /** Image: reference / control asset paths (`asset:…`). */
  reference_path?: string;
  control_path?: string;
  controlnet?: string;
  controlnet_strength?: string;
  /** Video: animate / upscale source paths. */
  start_image_path?: string;
  tail_image_path?: string;
  source_video_path?: string;
  /** Video: Bernini R2V / RV2V reference image paths. */
  reference_image_paths?: string[];
  /** Audio: cover source asset path. */
  cover_source_path?: string;
  /** Image extend drawer: JSON array of direction strings. */
  extend_directions?: string;
  /** Image extend drawer: pixel padding per side. */
  extend_pixels?: string;
  /** Image editor drawer mode when last persisted. */
  editor_mode?: string;
  /** Asset path under edit in drawer (`asset:…`). */
  edit_asset_path?: string;
  retouch_model_version?: string;
  extend_model_version?: string;
  upscale_model_version?: string;
  upscale_scale?: string;
  upscale_denoise?: string;
  /** Fill retouch/extend: steps independent from text-to-image composer. */
  fill_edit_steps?: string;
  fill_edit_guidance?: string;
}

export type LongVideoChainMode = 'keyframe_only' | 'last_frame' | 'first_last' | 'reference_r2v';

export type LongVideoSegmentRole =
  | 'establishing'
  | 'pre_anchor'
  | 'face_anchor'
  | 'post_anchor'
  | 'keyframe'
  | 'tail_continuation';

export type LongVideoFlfMode = 'none' | 'first_last' | 'continuation';

/** Identity sheet camera angles (character-level, shared across wardrobes). */
export type CharacterIdentityAngle =
  | 'front'
  | 'three_quarter'
  | 'profile'
  | 'back'
  | 'full_body';

export interface CharacterIdentityView {
  angle: CharacterIdentityAngle;
  asset_id?: string;
  /** Cached T2I prompt for this view. */
  prompt?: string;
  /** sheet = cropped from the canonical sheet; generated = standalone; imported = gallery. */
  source?: 'sheet' | 'generated' | 'imported';
  /** Pixel crop inside the sheet asset, when source=sheet. */
  crop?: { x: number; y: number; width: number; height: number };
}

/** Multi-view identity lock — face/hair/build; not episode wardrobe. */
export interface CharacterIdentitySheet {
  /** Master view used to seed other angles. */
  master_angle: 'front';
  views: CharacterIdentityView[];
  /** Canonical high-resolution turnaround sheet (three equal 2:3 panels). */
  sheet_asset_id?: string;
  /** 1:1 face / upper-body crop derived from the front panel. */
  face_asset_id?: string;
  /** Prompt used for the sheet, kept for regeneration audits. */
  sheet_prompt?: string;
}

export interface LongVideoCharacterLook {
  id: string;
  label: string;
  body: string;
  /** Manual vision backfill for keyframe outfit injection (does not replace body). */
  vision_description?: string;
  /** Explicit wardrobe / costume reference. */
  wardrobe_ref_asset_id?: string;
  lora_id?: string;
}

/** How an episode includes a character in its cast roster. */
export type EpisodeCastSource = 'series' | 'episode';

/**
 * Episode cast membership.
 * - `series`: reference a episode master (identity + series looks read-only).
 * - `episode`: owned by this episode until promoted; then becomes `series`.
 */
export interface EpisodeCastMember {
  character_id: string;
  source: EpisodeCastSource;
  /** Episode-only looks (additive for series refs; usually unused for episode-owned). */
  episode_looks?: LongVideoCharacterLook[];
  /** Preferred look for this episode (series or episode look id). */
  default_look_id?: string;
}

/** How an episode includes a scene in its scene roster. */
export type EpisodeSceneSource = 'series' | 'episode';

/**
 * Episode scene membership (parallel to EpisodeCastMember).
 * - `series`: episode master (identity + series looks read-only).
 * - `episode`: owned by this episode until promoted.
 */
export interface EpisodeSceneMember {
  scene_id: string;
  source: EpisodeSceneSource;
  /** Episode-only looks / variants (additive for series refs). */
  episode_looks?: LongVideoSceneLook[];
  default_look_id?: string;
}

export type LongVideoEditorTab =
  | 'settings'
  | 'script'
  | 'cast'
  | 'scenes'
  | 'props'
  | 'storyboard'
  | 'delivery';

export type LongVideoInspectorTab = 'frame' | 'clip';

export interface ArtifactRef { kind: string; series_id: string; artifact_id: string }
export interface EpisodeTimelineClip {
  clip_id: string; asset_ref: string; take_ref?: string; source_in_sec: number; source_out_sec: number;
  timeline_start_sec: number; duration_sec: number; gain?: number; native_audio?: boolean;
  fade_in_sec?: number; fade_out_sec?: number; lineage_refs?: ArtifactRef[];
}
export interface EpisodeTimelineTrack { track_id: 'video' | 'dialogue' | 'voiceover' | 'ambience' | 'music' | 'subtitle'; kind?: string; muted?: boolean; clips: EpisodeTimelineClip[] }
export interface EpisodeTimelineCue { cue_id: string; start_sec: number; end_sec: number; text: string; speaker_ref?: string }
export interface EpisodeTimeline {
  schema_version: string; production_id: string; series_id: string; episode_id: string;
  width: number; height: number; fps: number; duration_sec: number; audio_loudness_target?: string;
  tracks: EpisodeTimelineTrack[]; subtitle_cues: EpisodeTimelineCue[]; lineage_refs?: ArtifactRef[];
}
export interface EpisodeTimelineView {
  timeline: EpisodeTimeline | null; current_ref?: ArtifactRef | null; current_hash?: string;
  render_asset_id?: string; render_file_url?: string; render_hash?: string; approval_hash?: string;
  status?: string; render_progress?: number;
}


/** Narrative / production role in the cast (not segment_role). */
export type LongVideoCastRole = 'protagonist' | 'supporting' | 'extra';

/**
 * Stable identity across wardrobes. Outfit/hair/props live on looks[];
 * face/build baseline + multi-view sheet belong here.
 */
export interface LongVideoCharacter {
  id: string;
  name: string;
  looks: LongVideoCharacterLook[];
  default_look_id: string;
  /** Multi-view identity references (front / 3/4 / profile / …). */
  identity_sheet?: CharacterIdentitySheet;
  role?: LongVideoCastRole;
  aliases?: string[];
  /** Age for T2I, e.g. "20s" / "约28". */
  age_range?: string;
  /** Presentation for T2I (not legal sex). */
  gender_presentation?: string;
  /** One-line job / relationship baseline. */
  identity_baseline?: string;
  /** Face / build / permanent marks — no episode wardrobe. */
  visual_identity?: string;
  /** Observable speech manner (register + catchphrase). */
  voice_manner?: string;
  /** Bound vendor voice; series-authoritative character attribute. */
  voice_id?: string;
  voice_model_ref?: string;
  voice_vendor_id?: string;
  voice_timbre?: string;
  voice_label?: string;
  /** Film production voice preset id (text timbre). */
  voice_preset_id?: string;
  /** Text voice description for native-audio prompt fallback. */
  voice_description?: string;
  /** Short TTS sample used as reference audio by H3 / Wan3. */
  voice_sample_asset_id?: string;
  voice_sample_text?: string;
  voice_sample_duration_sec?: number;
  /** Optional acting notes (pressure habits, etc.). */
  performance_notes?: string;
}

export interface LongVideoSceneLook {
  id: string;
  label: string;
  body: string;
  /** Manual vision backfill for keyframe environment injection (does not replace body). */
  vision_description?: string;
  /** Scene / set-piece reference image (gallery asset). */
  reference_asset_id?: string;
  /** Structured environment facts (series entity projection). */
  atmosphere?: string;
  base_lighting?: string;
  fixed_props?: string[];
  spatial_anchors?: string[];
  /** Actual camera position and visible anchors of this environment reference. */
  camera_anchor_id?: string;
  visible_anchor_ids?: string[];
}

export interface LongVideoCharacterRelation {
  from_id: string;
  to_id: string;
  label: string;
}

export interface LongVideoProp {
  id: string;
  name: string;
  description?: string;
  category?: string;
  scope?: 'series' | 'episode' | string;
  /** Optional visual reference. Text-only props are fully supported. */
  reference_asset_id?: string;
  /** A carried prop (sword, token) can belong to a character, not a set. */
  holder_character_id?: string;
  /** Parsed scene associations; empty means the prop travels across scenes. */
  scene_ids?: string[];
}

export interface LongVideoScene {
  id: string;
  name: string;
  space?: SceneSpace;
  looks: LongVideoSceneLook[];
  default_look_id: string;
  spatial_layout_json?: Record<string, unknown>;
  grounding_panorama_asset_id?: string;
  grounding_depth_asset_id?: string;
  time_of_day?: string;
  weather?: string;
}

export interface LongVideoShotSceneLook {
  scene_id: string;
  look_id: string;
}

export interface LongVideoShotCastLook {
  character_id: string;
  look_id: string;
}

export type LongVideoStartFrameMode = 'keyframe' | 'prev_segment_tail' | 'anchor_link';

export type CharacterVisibility = 'invisible' | 'silhouette' | 'partial' | 'full_face';

export type FirstFrameStrategy =
  | 'direct_reuse_portrait'
  | 'scene_composite'
  | 'reuse_prev_tail'
  | 'img2img_light'
  | 't2i_from_grounding'
  | 'causal_generate';

export interface ShotExecutionIR {
  shot_id: string;
  composition?: string;
  camera_move?: { type: string; start_framing?: string; end_framing?: string; subject?: string };
  performance_plans?: ScriptPerformancePlan[];
  lighting?: ScriptLightingPlan;
  start_state?: string;
  end_state?: string;
  continuity_notes?: string;
  prop_ids?: string[];
  preview_frame_prompt?: string;
  start_visual?: string;
  end_visual?: string;
  preview_frame_asset_id?: string;
  start_frame_asset_ref?: string;
  end_frame_asset_ref?: string;
  source_video_asset_ref?: string;
  audio_track_asset_id?: string;
  quality_tier?: string;
  acceptance?: string[];
}

/** Structured, checkable transient state of one shot (direction layer). */
export interface ShotSubjectBlocking {
  character_id: string;
  screen_side?: 'left' | 'center' | 'right';
  depth?: 'fg' | 'mg' | 'bg';
  facing?: 'toward' | 'away' | 'camera_left' | 'camera_right' | 'profile';
  gaze_ref?: string;
  exit_screen_side?: string;
  exit_facing?: string;
}


export interface SpatialVec3 { x: number; y: number; z: number }
export interface SpaceEntity {
  entity_id: string;
  name: string;
  kind: string;
  position: SpatialVec3;
  dimensions: SpatialVec3;
  yaw_deg?: number;
  parent_id?: string;
  walkable?: boolean;
}
export interface SpaceAnchor {
  kind?: string;
  anchor_id: string;
  entity_id?: string;
  name: string;
  position?: SpatialVec3;
  local_offset?: SpatialVec3;
}
export interface SceneSpace {
  /** Set in the shared world this space was built from. */
  world_set_id?: string;
  space_id: string;
  location_id: string;
  name: string;
  units: 'm';
  up_axis: 'z';
  entities?: SpaceEntity[];
  anchors: SpaceAnchor[];
}
export interface CharacterMarkIntent {
  character_id: string;
  anchor_id: string;
  posture?: 'stand' | 'sit' | 'lie';
  gaze_ref?: string;
  worn_props?: string[];
}
export interface ShotSpatialIntent {
  /** Character ids in frame, and the side the camera takes, in staged scenes. */
  framed?: string[];
  side?: string;
  space_id: string;
  camera_station_id: string;
  camera_target_id: string;
  camera_end_station_id?: string;
  camera_end_target_id?: string;
  lens_mm?: number;
  aspect_ratio?: number;
  axis_from_ref?: string;
  axis_to_ref?: string;
  entry_marks?: CharacterMarkIntent[];
  exit_marks?: CharacterMarkIntent[];
  enters?: string[];
  exits?: string[];
}
export interface CameraPose {
  position: SpatialVec3;
  target: SpatialVec3;
  lens_mm: number;
  sensor_width_mm: number;
}
export interface CameraSetup {
  camera_id: string;
  space_id: string;
  station_anchor_id: string;
  target_anchor_id: string;
  end_station_anchor_id?: string;
  station_name?: string;
  target_name?: string;
  start: CameraPose;
  end: CameraPose;
  movement: string;
  frame_aspect?: number;
  auto_framed?: boolean;
}
export interface AxisDefinition {
  axis_id: string;
  from_ref: string;
  to_ref: string;
  from_name?: string;
  to_name?: string;
  side: 'A' | 'B' | 'on_axis';
  signed_distance: number;
  source?: string;
}
export interface CharacterSpatialState extends CharacterMarkIntent {
  position: SpatialVec3;
  gaze_point?: SpatialVec3;
}
export interface ShotSpatialPlan {
  space_id: string;
  camera: CameraSetup;
  axis?: AxisDefinition;
  entry?: CharacterSpatialState[];
  exit?: CharacterSpatialState[];
}
export interface ShotBlocking {
  subjects?: ShotSubjectBlocking[];
  axis_id?: string;
  axis_side?: 'A' | 'B' | 'on_axis';
  /** Physical definition of the axis and camera side shown to the video model. */
  axis_description?: string;
  anchors?: string[];
}

/** Seam joining a shot to the previous one in narrative order. */
export interface ShotTransition {
  kind?: 'hard_cut' | 'cut_on_action' | 'match_cut' | 'insert' | 'dissolve' | 'fade' | 'sound_bridge';
  continuity?: 'narrative' | 'pixel_frame' | 'pixel_video';
  motivation?: string;
  group_merge?: '' | 'allow' | 'forbid';
  handoff?: string;
}

/** One declared direction-layer expansion beyond the locked script. */
export interface ShotProposal {
  field_path: string;
  value?: string;
  level: 'A' | 'B';
  reason?: string;
}
export interface LongVideoShotState {
  id: string;
  order: number;
  visual_prompt: string;
  motion_prompt: string;
  /** Full clip description (video-first parse). */
  video_prompt?: string;
  /** Static storyboard/first-frame still prompt. */
  keyframe_prompt?: string;
  /** t=0 still derived from video_prompt. */
  start_visual_prompt?: string;
  end_visual_prompt?: string;
  anchor_visual_prompt?: string;
  segment_role: LongVideoSegmentRole;
  start_frame_mode: LongVideoStartFrameMode;
  segment_group_id?: string;
  segment_group_index?: number;
  face_anchor_shot_id?: string;
  flf_mode?: LongVideoFlfMode;
  end_frame_sync_anchor?: boolean;
  end_frame_asset_id?: string;
  /** Scene-only prompt from Expand (without cast reference blocks). */
  scene_prompt?: string;
  /** Per-character outfit selection for this keyframe. */
  cast_looks?: LongVideoShotCastLook[];
  /** Per-shot scene entity / variant binding. */
  scene_look?: LongVideoShotSceneLook;
  keyframe_asset_id?: string;
  /** Optional img2img reference for keyframe generation. */
  reference_asset_id?: string;
  segment_asset_id?: string;
  status?: 'draft' | 'keyframe_ready' | 'segment_ready' | 'failed';
  error?: string;
  seed?: number;
  /** Per-edge I2V chain mode; falls back to episode ``chain_mode`` when unset. */
  chain_mode?: LongVideoChainMode;
  /** Per-shot segment length (seconds); defaults to 5 when generating. */
  duration_sec?: number;
  first_frame_visibility?: CharacterVisibility;
  end_visibility?: CharacterVisibility;
  characters_on_screen?: string[];
  clip_start_state?: string;
  clip_end_state?: string;
  /** Inspector / first-frame strategy only — not merged into T2I scene prompt. */
  first_frame_requirement?: string;
  camera_zone_id?: string;
  first_frame_strategy?: FirstFrameStrategy;
  /** Parsed beat location (distinct from full scene_prompt when present). */
  location?: string;
  /** Source beat index in chapter scene_beats. */
  narrative_beat_index?: number;
  shot_size?: string;
  shot_function?: 'establishing' | 'narrative' | 'dialogue' | 'emotion' | 'action' | 'insert' | 'long_take';
  is_establishing_empty?: boolean;
  /** Extracted tail frame from previous segment (last_frame chain). */
  start_frame_asset_id?: string;
  prev_tail_frame_asset_id?: string;
  asset_revision?: Record<string, number>;
  generation_model?: string;
  generation_seed?: number;
  keyframe_takes?: LongVideoGenerationTake[];
  segment_takes?: LongVideoGenerationTake[];
  selected_keyframe_take_id?: string;
  selected_segment_take_id?: string;
  stale?: boolean;
  dialogue_lines?: ScriptDialogueLine[];
  narrative_purpose?: string;
  audio_prompt?: string;
  execution_plans?: Partial<Record<'keyframe' | 'segment', ScriptRenderPlan>>;
  prop_ids?: string[];
  negative_prompt?: string;
  camera_angle?: string;
  camera_movement?: string;
  dialogue?: string;
  continuity_notes?: string;
  performance_plans?: ScriptPerformancePlan[];
  lighting?: ScriptLightingPlan;
  audio_plan?: ScriptAudioPlan;
  artifact_version?: string;
  plan_version?: string;
  input_manifest_hash?: string;
  compiled_plan_id?: string;
  request_hash?: string;
  audio_mode?: RenderAudioMode;
  render_plan?: ScriptRenderPlan;
  visual_action?: string;
  composition?: string;
  camera_move?: string;
  performance?: ShotPerformanceNote[];
  /** Group control condition. continue_tail/extend_tail derive from transition_in. */
  control_mode?: 'reference' | 'keyframe' | 'continue_tail' | 'extend_tail';
  blocking?: ShotBlocking;
  spatial_intent?: ShotSpatialIntent;
  spatial?: ShotSpatialPlan;
  transition_in?: ShotTransition;
  proposals?: ShotProposal[];
  preview_frame_asset_id?: string;
  start_frame_asset_ref?: string;
  end_frame_asset_ref?: string;
  source_video_asset_ref?: string;
  audio_track_asset_id?: string;
  quality_tier?: string;
  execution_ir?: ShotExecutionIR;
  scene_id?: string;
  source_beat_ids?: string[];
  excerpt?: string | null;
  source_start_line?: number | null;
  source_end_line?: number | null;
  start_visual?: string;
  end_visual?: string;
  cast_bindings?: ScriptShotCastBinding[];
  review_status?: string;
  shot_file?: string;
  package_file?: string;
}

export interface LongVideoGenerationTake {
  take_id: string;
  kind: 'keyframe' | 'segment';
  asset_id: string;
  created_at: string;
  model?: string;
  seed?: number;
  prompt?: string;
  negative_prompt?: string;
  profile_id?: string;
  protocol?: string;
  chain_mode?: LongVideoChainMode;
  reference_asset_ids?: string[];
  input_revision?: Record<string, number>;
  selected?: boolean;
  note?: string;
}

export type LongVideoSelection =
  | { kind: 'segment'; index: number }
  | { kind: 'clip'; index: number }
  | { kind: 'beat_group'; groupId: string }
  | null;

export interface LongVideoBeatGroup {
  groupId: string;
  beatIndex: number;
  /** 0-based position in the rail; unique even when several groups share a beat. */
  displayIndex?: number;
  title: string;
  shotIndices: number[];
}

export interface LongVideoChapterScene {
  order: number;
  title?: string;
  beat: string;
}

export type ScriptReviewStatus =
  | 'pending'
  | 'approved'
  | 'rejected'
  | 'needs_revision'
  | 'obsolete';

export interface ScriptEvidence {
  script_version?: string;
  scene_id?: string;
  source_start_line?: number;
  source_end_line?: number;
  quote?: string;
}

export interface ScriptSceneIndexEntry {
  scene_id: string;
  source_scene_number?: string;
  heading: string;
  int_ext?: string;
  location_text?: string;
  story_time?: string;
  source_start_line: number;
  source_end_line: number;
  source_hash: string;
  synopsis?: string;
  text?: string;
}

export interface ScriptBreakdownElement {
  element_id: string;
  category: string;
  name: string;
  basis: string;
  evidence?: ScriptEvidence;
  continuity_states?: string[];
  review_status?: ScriptReviewStatus;
}

export interface ScriptDialogueOccurrence {
  occurrence_id: string;
  speaker_id?: string;
  speaker_name?: string;
  text: string;
  visibility: string;
  parenthetical?: string;
  evidence?: ScriptEvidence;
  resolution_status: string;
}

export interface ScriptSceneCastState {
  character_id: string;
  look_id?: string;
  hand_props?: string[];
}

export interface ScriptSceneBreakdown {
  space_id?: string;
  set_dressing?: string;
  artifact_id: string;
  scene_id: string;
  heading?: string;
  int_ext?: string;
  story_day?: string;
  story_time?: string;
  weather?: string;
  light?: string;
  atmosphere?: string;
  location_id?: string;
  location_look_id?: string;
  cast_present?: string[];
  cast_state?: ScriptSceneCastState[];
  mentioned_not_present?: string[];
  elements?: ScriptBreakdownElement[];
  dialogue_occurrences?: ScriptDialogueOccurrence[];
  review_questions?: string[];
  review_status?: ScriptReviewStatus;
}

export interface ScriptSceneBeat {
  beat_id: string;
  source_event: string;
  beat_type?: string;
  effect?: string;
  objective?: string;
  obstacle?: string;
  tactic?: string;
  subtext?: string;
  value_shift?: string;
  source_start_line?: number;
  source_end_line?: number;
  interpretive?: boolean;
}

export interface ScriptSceneAnalysis {
  artifact_id: string;
  scene_id: string;
  dramatic_function?: string;
  beats?: ScriptSceneBeat[];
  entry_state?: string;
  exit_state?: string;
  pov_character_id?: string;
  dramatic_question?: string;
  axis?: string;
  blocking?: string;
  emotional_arc?: string;
  size_rhythm?: string;
  deletability?: string;
  confidence?: string;
  open_questions?: string[];
  review_status?: ScriptReviewStatus;
}

export interface StagingRow {
  character_id: string;
  anchor_id?: string;
  posture?: string;
  beat_id?: string;
  exit?: boolean;
  gaze_ref?: string;
  worn_props?: string[];
}

export interface SceneStaging {
  positions: StagingRow[];
  moves: StagingRow[];
}

export interface ScriptSceneArtifact {
  staging?: SceneStaging;
  scene_id: string;
  breakdown?: ScriptSceneBreakdown;
  analysis?: ScriptSceneAnalysis;
  review_status?: ScriptReviewStatus;
}

export interface ScriptContinuityIssue {
  issue_id: string;
  severity: string;
  action?: string;
  scene_id?: string;
  field_path?: string;
  problem: string;
  evidence_quote?: string;
  repair_instruction?: string;
  status?: string;
}

export interface ScriptContinuityReport {
  artifact_id: string;
  merge_suggestions?: string[];
  issues?: ScriptContinuityIssue[];
  cast_matrix?: Record<string, string[]>;
  prop_matrix?: Record<string, string[]>;
  scene_states?: ScriptContinuityState[];
  review_status?: ScriptReviewStatus;
}

export interface ScriptShotCastBinding {
  character_id: string;
  look_id?: string;
  name?: string;
}

export interface ScriptDialogueLine {
  text: string;
  kind?: 'dialogue' | 'voiceover' | string;
  speaker_id?: string;
  visibility?: string;
}

export interface ScriptPerformancePlan {
  character_id: string;
  start_pose?: string;
  end_pose?: string;
  gaze_target?: string;
  start_expression?: string;
  end_expression?: string;
  hand_prop_action?: string;
  action_beats?: Array<{
    start_sec: number;
    end_sec: number;
    action?: string;
    micro_action?: string;
    expression?: string;
  }>;
  provenance?: Record<string, unknown>;
}

export interface ScriptLightingPlan {
  motivated_source?: string;
  direction?: string;
  quality?: string;
  color?: string;
  continuity_ref?: string;
  change?: string;
}

export interface ScriptAudioPlan {
  dialogue?: ScriptDialogueLine[];
  ambience?: string;
  /** Bound Film audio asset for the ambience bed; prose never synthesizes sound. */
  ambience_asset_ref?: string;
  /** Direction-layer BGM suggestion; the bed itself is a bound episode asset. */
  music_note?: string;
  mode: RenderAudioMode;
}

export interface ScriptRenderPlan {
  plan_version: string;
  keyframe_prompt: string;
  video_prompt: string;
  negative_prompt?: string;
  audio: ScriptAudioPlan;
  media?: MediaBinding[];
  duration_sec: number;
  strategy: RenderStrategy;
  prompt_overrides?: RenderPromptOverrides;
  input_manifest_hash: string;
  compiled_plan_id?: string;
  request_hash?: string;
}

export interface ScriptActionBeat {
  start_sec: number;
  end_sec: number;
  action: string;
  micro_action?: string;
  expression?: string;
}

export interface ScriptShotListItem {
  shot_id: string;
  artifact_version?: string;
  scene_id: string;
  source_beat_ids?: string[];
  narrative_purpose?: string;
  shot_size?: string;
  camera_angle?: string;
  camera_movement?: string;
  visual_action?: string;
  start_state?: string;
  end_state?: string;
  dialogue?: string;
  dialogue_lines?: ScriptDialogueLine[];
  duration_sec?: number;
  continuity_notes?: string;
  basis?: string;
  characters_on_screen?: string[];
  cast_bindings?: ScriptShotCastBinding[];
  location_id?: string;
  location_look_id?: string;
  prop_ids?: string[];
  gen_strategy?: string;
  plan_version?: string;
  input_manifest_hash?: string;
  lighting?: ScriptLightingPlan;
  performance_plans?: ScriptPerformancePlan[];
  audio_plan?: ScriptAudioPlan;
  render_plan?: ScriptRenderPlan;
  execution_plans?: Partial<Record<'keyframe' | 'segment', ScriptRenderPlan>>;
  review_status?: ScriptReviewStatus;
  camera_move?: string;
  composition?: string;
  performance?: ShotPerformanceNote[];
  shot_function?: 'establishing' | 'narrative' | 'dialogue' | 'emotion' | 'action' | 'insert' | 'long_take';
  spatial_intent?: ShotSpatialIntent;
  spatial?: ShotSpatialPlan;
  blocking?: ShotBlocking;
  transition_in?: ShotTransition;
  control_mode?: 'reference' | 'keyframe';
  source_start_line?: number | null;
  source_end_line?: number | null;
  excerpt?: string | null;
  start_visual?: string;
  end_visual?: string;
  video_prompt?: string;
  audio_prompt?: string;
  negative_prompt?: string;
  artifact_path?: string;
}

export interface ScriptGenerationPackage {
  package_id: string;
  artifact_version?: string;
  render_plan?: ScriptRenderPlan;
  shot_id: string;
  scene_id?: string;
  keyframe_prompt?: string;
  video_prompt?: string;
  audio_prompt?: string;
  negative_prompt?: string;
  start_visual?: string;
  end_visual?: string;
  character_ids?: string[];
  look_ids?: string[];
  location_id?: string;
  location_look_id?: string;
  prop_ids?: string[];
  review_items?: string[];
  review_status?: ScriptReviewStatus;
  input_manifest_hash?: string | null;
  artifact_path?: string;
}

export interface EpisodeExitState {
  source_episode_id?: string;
  source_version_id?: string;
  ending_summary: string;
  location_id?: string;
  location_look_id?: string;
  character_look_ids?: Record<string, string>;
  character_states?: Record<string, string>;
  prop_holder_ids?: Record<string, string>;
  prop_states?: Record<string, string>;
}

export interface EpisodeContinuityBridge {
  previous_episode_id?: string;
  previous_episode_version?: string;
  current_episode_id?: string;
  previous_ending_summary?: string;
  exit_state: EpisodeExitState;
}

export interface ScriptContinuityState {
  scene_id: string;
  story_day?: string;
  story_time?: string;
  location_id?: string;
  location_look_id?: string;
  character_look_ids?: Record<string, string>;
  character_states?: Record<string, string>;
  prop_holder_ids?: Record<string, string>;
  prop_states?: Record<string, string>;
  entry_notes?: string;
  exit_notes?: string;
}

export interface ScriptAuditIssue {
  issue_id: string;
  severity: string;
  action?: string;
  artifact_id?: string;
  field_path?: string;
  problem: string;
  evidence_quote?: string;
  repair_instruction?: string;
  status?: string;
}

export interface ScriptAuditReport {
  artifact_id: string;
  source_version_id?: string;
  issues?: ScriptAuditIssue[];
  review_status?: ScriptReviewStatus;
}

export type ScriptRepairAction =
  | 'fill_field'
  | 'fix_value'
  | 'add_element'
  | 'remove'
  | 'clamp_ref';

/** Deterministic lint finding (separate from LLM continuity/audit). */
export interface ScriptRuleFinding {
  finding_id: string;
  source: 'rule';
  severity: string;
  action: ScriptRepairAction | string;
  artifact_id?: string;
  scene_id?: string;
  field_path?: string;
  problem: string;
  repair_instruction?: string;
  evidence_quote?: string;
  source_start_line?: number;
  source_end_line?: number;
  suggested_value?: unknown;
  needs_llm: boolean;
  status?: string;
}

export interface ScriptRepairPatch {
  finding_id: string;
  artifact_id?: string;
  field_path?: string;
  action?: string;
  before?: unknown;
  after?: unknown;
  applied_locally: boolean;
  note?: string;
}

export interface ScriptStageRun {
  id: string;
  stage: string;
  status: 'running' | 'completed' | 'failed' | 'awaiting_review' | string;
  scene_ids?: string[];
  shot_ids?: string[];
  started_at: string;
  finished_at?: string;
  llm_calls?: number;
  auto_retries?: number;
  error?: string;
}

export interface ScriptWorkflowState {
  stage: string;
  status: string;
  awaiting_review?: string;
  /** Backend technical lock fields; the UI exposes only one blueprint approval. */
  facts_approved: boolean;
  shots_approved: boolean;
  error?: string;
}

export interface ScriptEntityRegistry {
  characters?: Array<{
    character_id: string;
    name: string;
    aliases?: string[];
    role?: string;
    decision?: 'reuse' | 'create' | string;
    existing_character_id?: string;
    scope?: 'series' | 'episode' | string;
    age_range?: string;
    gender_presentation?: string;
    visual_identity?: string;
    identity_baseline?: string;
    voice_manner?: string;
    voice_id?: string;
    voice_preset_id?: string;
    voice_description?: string;
    performance_notes?: string;
    looks?: Array<{
      look_id?: string;
      label?: string;
      body?: string;
      hair?: string;
      wardrobe?: string;
      accessories?: string;
      decision?: 'reuse' | 'create' | string;
      existing_look_id?: string;
      scope?: 'series' | 'episode' | string;
      reference_asset_id?: string;
      review_status?: ScriptReviewStatus;
    }>;
    review_status?: ScriptReviewStatus;
  }>;
  locations?: Array<{
    location_id: string;
    name: string;
    body?: string;
    decision?: 'reuse' | 'create' | string;
    existing_location_id?: string;
    scope?: 'series' | 'episode' | string;
    looks?: Array<{
      look_id?: string;
      label?: string;
      body?: string;
      atmosphere?: string;
      base_lighting?: string;
      fixed_props?: string[];
      spatial_anchors?: string[];
      decision?: 'reuse' | 'create' | string;
      existing_look_id?: string;
      scope?: 'series' | 'episode' | string;
      reference_asset_id?: string;
      review_status?: ScriptReviewStatus;
    }>;
    review_status?: ScriptReviewStatus;
  }>;
  props?: Array<{
    prop_id?: string;
    element_id?: string;
    name: string;
    description?: string;
    category?: string;
    scope?: 'series' | 'episode' | string;
    scene_ids?: string[];
    /** Optional reference; absent images fall back to description. */
    reference_asset_id?: string;
    holder_character_id?: string;
    review_status?: ScriptReviewStatus;
  }>;
}

/** Multi-stage script breakdown source of truth. */
export interface ScriptRunPreviewBlock {
  id: string;
  label: string;
  source: string;
  content: string;
  bytes: number;
}

export interface ScriptRunPreviewTurn {
  id: string;
  stage: string;
  label: string;
  goal: string;
  model: string;
}

export interface ScriptRunPreview {
  contractVersion: string;
  kind: 'parse_to_facts' | 'parse_to_shots' | 'blueprint' | string;
  sourceHash: string;
  model?: string;
  episodeId?: string;
  script?: { chars: number; excerpt: string };
  /** Said before any model call, e.g. the script misses the target duration. */
  warnings?: string[];
  turns?: ScriptRunPreviewTurn[];
  blocks: ScriptRunPreviewBlock[];
  systemPrompts?: ScriptRunPreviewBlock[];
  calls?: Array<{
    id: string;
    stage: string;
    label: string;
    system: string;
    user: string;
    maxCalls: number;
  }>;
  policy: {
    minCalls: number;
    maxCalls: number;
    allowRepair: boolean;
    maxRepairs: number;
    noAutoCommit: boolean;
    turns?: number;
    repairInLoop?: boolean;
  };
  lastError?: string;
  resumeStage?: string;
}

export interface ScriptPipeline {
  schema_version: string;
  contract_version?: string;
  scene_spaces?: SceneSpace[];
  script_id: string;
  version_id?: string;
  source_hash: string;
  locale?: string;
  title?: string;
  source_document?: {
    text: string;
    numbered_text: string;
    lines: string[];
    uploaded_at?: string;
  };
  scene_index?: ScriptSceneIndexEntry[];
  story_map?: {
    artifact_id?: string;
    artifact_version?: string;
    genre?: string;
    logline: string;
    mood?: string;
    director_profile_id?: string;
    style_anchor?: string;
    visual_style_id?: string;
    character_arc?: string;
    hypotheses?: string[];
    open_questions?: string[];
    review_status?: ScriptReviewStatus;
  };
  global_beats?: Array<{ beat_id: string; scene_id: string; event: string; cause_ids?: string[] }>;
  story_review?: { artifact_id: string; version_id: string; issues?: ScriptAuditIssue[]; reviewed: boolean; review_status?: ScriptReviewStatus };
  story_lock_hash?: string;
  entity_registry?: ScriptEntityRegistry;
  scene_artifacts?: Record<string, ScriptSceneArtifact>;
  continuity_report?: ScriptContinuityReport;
  continuity_bridge?: EpisodeContinuityBridge;
  episode_exit?: EpisodeExitState;
  shot_list?: ScriptShotListItem[];
  visual_designs?: Array<{ design_id: string; entity_id: string; look_id: string; kind: 'character' | 'location'; visual_identity?: string; hair?: string; wardrobe?: string; accessories?: string; layout?: string; atmosphere?: string; base_lighting?: string; proposed_fields?: Array<{ path: string }>; review_status?: string }>;
  generation_packages?: ScriptGenerationPackage[];
  audit_report?: ScriptAuditReport;
  rule_findings?: ScriptRuleFinding[];
  workflow: ScriptWorkflowState;
  scene_change_set?: Array<{ scene_id: string; status: string }>;
  parse_run_id?: string;
  llm_calls?: number;
  stage_runs?: ScriptStageRun[];
  pending_repair_impact?: 'facts' | 'shots' | string;
  repair_run_id?: string;
  artifact_root?: string;
  execution_plans?: Record<string, ScriptRenderPlan>;
  source_path?: string;
  artifact_runs?: Array<{ stage: string; run_id: string; root: string; input_path: string; output_path: string; review_path: string; manifest_path: string; input_hash: string; output_hash: string; pipeline_path: string; pipeline_hash: string }>;
}

export interface LongVideoChapterAnalysis {
  synopsis: string;
  mood?: string;
  scene_beats: LongVideoChapterScene[];
  character_anchor?: string;
  style_anchor?: string;
  characters?: LongVideoCharacter[];
  scenes?: LongVideoScene[];
  /** Input-driven parse quality notices (non-blocking). */
  quality_warnings?: string[];
  quality_issues?: Array<{
    code?: string;
    message: string;
    severity?: 'warning' | 'critical';
    shot_index?: number | null;
    beat_index?: number | null;
  }>;
  /** Latest script parse run id (prun_*), for episode activity lookup. */
  parse_run_id?: string;
  last_parse_at?: string;
  /** Expand failed (e.g. critical parse quality) — block Storyboard tab until re-run succeeds. */
  parse_blocked?: boolean;
  parse_blocked_reason?: string;
}

export type KeyframeT2iProvenanceSkipReason =
  | 'face_anchor'
  | 'close_up'
  | 'token_coverage_sufficient'
  | 'narrative_already_covered'
  | 'empty_narrative';

export type KeyframeFfrProvenanceSkipReason = 'inspector_only' | 'empty_ffr';

export interface KeyframeT2iProvenance {
  narrative_merged: boolean;
  narrative_skip_reason?: KeyframeT2iProvenanceSkipReason;
  narrative_token_coverage?: number;
  /** How shot.location was folded into sceneNarrative (token/overlap rules). */
  location_merge?: 'none' | 'prepended' | 'scene_only';
  /** Always false — FFR is not merged into T2I scene line. */
  first_frame_requirement_merged: boolean;
  ffr_skip_reason?: KeyframeFfrProvenanceSkipReason;
  scene_parts: Array<{
    source: 'beat_narrative' | 'first_frame_requirement' | 'visual_prompt' | 'location';
    text_preview: string;
  }>;
  composed_scene_line: string;
}

/** Field-level patch for a character look within an episode (undefined = inherit). */
/** Season bucket under a series episode (分季 → 分集). */
export interface LongVideoSeason {
  id: string;
  season_number: number;
  title?: string;
}

/**
 * series shell — seasons and pointers only; entities live in artifacts/production.
 * The optional legacy fields below exist solely so pre-cutover UI modules
 * keep compiling until the three-layer/omni phases replace them; the server
 * rejects any series state that is not version 3, and creation never
 * populates them.
 */
export interface LongVideoSeriesState {
  /** Ordered season list; episodes nest under a season. */
  seasons?: LongVideoSeason[];
  style_anchor?: string;
  /** Series-level default audio/TTS model ref (profile_id/model_id). */
  audio_model?: string;
  /** Shared read-only previz world bound to this series. */
  world_id?: string;
  /** Fixed visual style preset selected for the series. */
  visual_style_id?: string;
  script_parse_llm_model?: string;
  /** Delivery speed used to time dialogue; empty means 4.5 characters a second. */
  speech_chars_per_sec?: string;
  /** "off" generates shot by shot; unset groups shots when the video model can cut. */
  shot_grouping?: string;
  /** "on" or "off"; unset requires a reviewed still when the image model takes references. */
  preview_first?: string;
  max_take_attempts?: string;
  /** Lightweight asset pointer list for reference reuse (no embedded bodies). */
  reference_asset_ids?: string[];
  /** @deprecated legacy roster — removed with the old production UI. */
  characters?: LongVideoCharacter[];
  /** @deprecated legacy roster — removed with the old production UI. */
  scenes?: LongVideoScene[];
  /** @deprecated legacy fields — removed with the old production UI. */
  keyframe_model?: string;
  segment_video_model?: string;
  segment_duration_sec?: number;
  chain_mode?: LongVideoChainMode;
  output_size?: string;
  target_duration_sec?: number;
  portrait_model?: string;
  relations?: LongVideoCharacterRelation[];
  props?: LongVideoProp[];
  episode_continuity?: Record<
    string,
    {
      prev_summary?: string;
      ending_summary?: string;
      exit_state?: EpisodeExitState;
    }
  >;
}

export interface PrevizWorldSeriesBinding {
  series_id: string;
  title: string;
}

export interface PrevizWorldSummary {
  world_id: string;
  root: string;
  blend: string;
  manifest?: string;
  status: 'pending' | 'ready' | 'invalid' | 'stale';
  content_hash?: string;
  version?: string;
  compatibility?: string;
  updated_at?: string;
  bound_series?: PrevizWorldSeriesBinding[];
}

export interface WorldFixture {
  entity_id: string;
  name?: string;
  kind?: string;
}

export interface WorldSet {
  set_id: string;
  name: string;
  description?: string;
  parent_id?: string;
  fixtures: WorldFixture[];
}

export interface WorldProposalItem {
  space_id: string;
  set_id: string;
  name: string;
  location_name: string;
  new_fixtures: WorldFixture[];
}

export interface LongVideoSeriesSummary {
  id: string;
  title: string;
  episode_count: number;
  created_at: string;
  updated_at: string;
}

export interface LongVideoSeriesDetail {
  id: string;
  title: string;
  state: LongVideoSeriesState;
  created_at: string;
  updated_at: string;
}

export interface LongVideoSeriesEpisodeSummary {
  series_id: string;
  episode_id: string;
  /** 1-based season number within the series (defaults to 1). */
  season_number?: number;
  episode_number: number;
  title: string;
  /** Authored chapter title; the detail page prefers it over the container title. */
  chapter_title?: string;
  shot_count: number;
  segment_count: number;
  /** @deprecated legacy summary field, unused by series cards. */
  keyframe_count?: number;
  /** A render exists; use production_status to distinguish final approval. */
  has_final: boolean;
  production_status?: string;
  created_at: string;
  updated_at: string;
}

// ---- novel adaptation contracts ----

export interface ArtifactRef {
  kind: string;
  series_id: string;
  artifact_id: string;
}

export interface ProductionRecord {
  kind: string;
  id: string;
  series_id?: string;
  episode_id?: string;
  status: string;
  state: Record<string, unknown>;
  created_at: string;
  updated_at: string;
}

export interface NovelChapterBoundary {
  order: number;
  title: string;
  start_line: number;
  end_line: number;
  text: string;
}

export interface NovelImportResult {
  source_id: string;
  source_ref: ArtifactRef;
  chapter_refs: ArtifactRef[];
  chapters: NovelChapterBoundary[];
}

export interface NovelFinding {
  finding_id: string;
  severity: 'blocker' | 'warning';
  category: string;
  detail?: string;
  repair_instruction?: string;
  [key: string]: unknown;
}

export interface NovelBibleResult {
  bible_id: string;
  bible_ref: ArtifactRef;
  event_refs: ArtifactRef[];
  findings: NovelFinding[];
  blockers: number;
}

export interface NovelPlanConfig {
  episode_count: number;
  duration_target_sec: number;
  genre?: string;
  audience?: string;
  fidelity: 'faithful' | 'balanced' | 'strong';
  scene_budget: number;
  must_keep?: string[];
  allowed_ops?: string[];
  forbidden_ops?: string[];
  new_asset_budget?: number;
  locale?: string;
}

export interface NovelPlanResult {
  plan_id: string;
  plan_ref: ArtifactRef;
  outline_refs: ArtifactRef[];
  findings: NovelFinding[];
  blockers: number;
}

export interface NovelCandidateResult {
  candidate_id: string;
  candidate_ref: ArtifactRef;
  scene_refs: ArtifactRef[];
  script_md: string;
  preprocess_ok: boolean;
}

export interface NovelAuditResult {
  run_id: string;
  findings: NovelFinding[];
  blockers: number;
}

export interface NovelSelectionEntry {
  episode_number: number;
  candidate_id: string;
}

export interface NovelLockResult {
  locked_script_id: string;
  lock_ref: ArtifactRef;
  script_md: string;
}

export interface NovelWriteEpisode {
  locked_script_id: string;
  title?: string;
  replace_episode_id?: string;
}

// ---- three-layer production contracts ----

export type {
  ArtifactInventoryInput,
  ArtifactInventoryProjectionItem,
  ArtifactInventoryProjection,
} from '../utils/longVideoArtifacts';

/** One review finding. */
export interface ProductionReviewFinding {
  finding_id: string;
  stage?: string;
  source: string; // rule|continuity|audit
  severity?: string;
  action?: string;
  artifact_id?: string;
  scene_id?: string;
  field_path?: string;
  problem: string;
  repair_instruction?: string;
  evidence_quote?: string;
  suggested_value?: unknown;
  needs_llm: boolean;
}

export interface ProductionReviewPacket {
  packet_id: string;
  artifact_kind: string;
  artifact_id: string;
  version: string;
  content_hash?: string;
  status: string;
  reviewed: boolean;
  repair_round: number;
  technical_retries?: number;
  findings?: ProductionReviewFinding[];
  patches?: Array<{ finding_id?: string; field_path?: string; before?: unknown; after?: unknown; note?: string }>;
  warnings?: string[];
  decisions?: string[];
  affected_refs?: string[];
  allowed_actions?: string[];
  reviewed_hash?: string;
  turns?: string[];
  story?: { blocking: boolean; findings: number };
  direction?: { blocking: boolean; findings: number };
  artifacts?: {
    characters: number;
    locations: number;
    props: number;
    scenes: number;
    scene_spaces: number;
    beats: number;
    shots: number;
  };
}

export interface ProductionRunOptions {
  model?: string;
  locale?: string;
  only_scene_ids?: string[];
  target_duration_sec?: number;
  preferred_shot_sec?: number;
  max_shot_sec?: number;
  instruction?: string;
  script_text?: string;
  title?: string;
  /** Functional directing preset override for this run. */
  director_profile_id?: string;
  /** Line-referenced scene split from script normalization (dropped once the text changes). */
  scene_hints?: ScriptSceneHint[];
}

/** A blueprint/reparse run accepted as a persistent multi-step job. */
export interface ProductionJobStart {
  job_id: string;
  status: string;
  episode_id: string;
}

export interface ProductionSnapshot {
  production_id: string;
  episode_id: string;
  series_id: string;
  status: string;
  locked_script_ref?: ArtifactRef;
  story_lock_ref?: ArtifactRef;
  direction_lock_ref?: ArtifactRef;
  story_lock_hash?: string;
  workflow?: Record<string, unknown>;
  state: Record<string, unknown>;
  llm_calls: number;
  decisions?: Array<Record<string, unknown>>;
}

/** Immutable impact reports and hash-verified refs remain available in review contexts. */
export interface ShotPerformanceNote {
  character_id: string;
  action: string;
  emotion?: string;
  subtext?: string;
}

export interface ShotProductionEditPayload {
  excerpt?: string;
  shot_size?: string;
  shot_function?: string;
  camera_angle?: string;
  camera_move?: string;
  camera_movement?: string;
  composition?: string;
  performance?: ShotPerformanceNote[];
  visual_action?: string;
  duration_sec?: number;
  continuity_notes?: string;
  start_state?: string;
  end_state?: string;
  performance_plans?: unknown[];
  lighting?: unknown;
  audio_mode?: string;
  start_frame_asset_ref?: string;
  end_frame_asset_ref?: string;
  source_video_asset_ref?: string;
  dialogue_lines?: unknown[];
  keyframe_prompt?: string;
  video_prompt?: string;
  start_visual?: string;
  end_visual?: string;
  negative_prompt?: string;
  audio_prompt?: string;
  /** Seam with the previous shot; null clears it. Pixel continuity derives the control mode. */
  transition_in?: ShotTransition | null;
  /** Selectable SceneSpace anchors; the server derives blocking and camera geometry. */
  spatial_intent?: ShotSpatialIntent | null;
  proposals?: ShotProposal[];
}

export interface ProductionEntityInput {
  entity_kind: 'location' | 'prop';
  entity_id: string;
  look_id?: string;
  name?: string;
  description: string;
  asset_id?: string;
}

export interface ProductionReferenceBinding {
  entity_kind: string;
  entity_id: string;
  asset_id?: string;
  asset_kind?: string;
  role: 'entity' | 'look' | 'location' | 'style';
  note?: string;
  name?: string;
  description?: string;
}

// ---- Media QA / semantic review ----

export interface QACheck {
  kind: string;
  status: string;
  detail?: string;
}

export interface MediaQACard {
  take_id: string;
  asset_id: string;
  request_hash: string;
  technical_status: string; // passed|failed|pending
  content_status: string; // pending|passed|failed
  quality_tier: string;
  checks: QACheck[];
  acceptance_criteria?: string[];
  needs_human: boolean;
  auto_accept_eligible: boolean;
}

/** POST media/groups/:id/review result (ReviewAndSelectGroupMedia). */
export interface MediaReviewResult {
  group_id: string;
  status: string;
  repair_round: number;
  auto_accepted_take_id: string;
  findings?: ProductionReviewFinding[];
  packet: ProductionReviewPacket;
}

// ---- Voice / music production path ----

/** One live vendor voice from GET /api/productions/voices. */
export interface VoiceItem {
  voice_id: string;
  name: string;
  type: string;
  /** Supported model ids; empty means any model for the profile. */
  models?: string[];
}

export interface VisualStyle {
  id: string;
  label: string;
  prompt: string;
}

export interface VoicePreset {
  id: string;
  description: string;
  gender?: string;
  age?: string;
  tags?: string[];
}

export interface DialogueAudioResult {
  generated: number;
  pending: number;
}

/** snapshot state.music_bed — the bound episode BGM asset. */
export interface MusicBedBinding {
  asset_id: string;
  gain: number;
}

// ---- Locked script re-entry impact ----

export interface SceneChange {
  scene_id: string;
  previous_scene_id?: string;
  status: string; // unchanged|modified|added|removed|moved
}

export interface ImpactReport {
  production_id: string;
  episode_id: string;
  from_lock_ref: ArtifactRef;
  to_lock_ref: ArtifactRef;
  story_impact: string; // none|scenes|global
  scene_changes: SceneChange[] | null;
  rerun_scene_ids: string[] | null;
  reused_scene_ids: string[] | null;
  affected_shot_ids: string[] | null;
  invalidated_group_ids: string[] | null;
  reusable_group_ids: string[] | null;
  invalidated_take_ids: string[] | null;
  reusable_take_ids: string[] | null;
  stale_downstream: string[] | null;
  created_at: string;
}

export interface LongVideoEpisodeState {
  strategy: 'segmented_i2v' | 'latent_extend';
  /** Main editor tab: script source → cast roster → scene roster → storyboard timeline. */
  editor_tab?: LongVideoEditorTab;
  title?: string;
  script_text?: string;
  chapter_title?: string;
  chapter_analysis?: LongVideoChapterAnalysis;
  /** Multi-stage script parse SoR. */
  script_pipeline?: ScriptPipeline;
  /** Phase-specific execution inputs, saved before each provider request. */
  execution_plans?: Record<string, ScriptRenderPlan>;
  target_duration_sec: number;
  /** Plan-round [Anchor] cached from last storyboard expand; reference only. */
  character_anchor?: string;
  /**
   * Episode-owned characters only (source=episode).
   * Series-ref characters live on the episode shared roster.
   */
  characters?: LongVideoCharacter[];
  /** Ordered cast: series refs + episode-owned ids. */
  cast?: EpisodeCastMember[];
  /**
   * Episode-owned scenes only (source=episode).
   * Series-ref scenes live on the episode shared roster.
   */
  scenes?: LongVideoScene[];
  /** Key props. Image references are optional; descriptions are prompt inputs. */
  props?: LongVideoProp[];
  /** Ordered scene roster: series refs + episode-owned ids. */
  scene_cast?: EpisodeSceneMember[];
  style_anchor?: string;
  character_lora_id?: string;
  /** Optional model override for cast portrait generation (defaults to keyframe_model). */
  portrait_model?: string;
  keyframe_model: string;
  segment_video_model: string;
  segment_duration_sec: number;
  /** Default chain mode for new / unset segment edges. */
  chain_mode: LongVideoChainMode;
  /** Keyframe + segment output size (WxH; cloud fallback is mainstream 16:9 / 9:16). */
  output_size?: string;
  shots: LongVideoShotState[];
  final_asset_id?: string;
  /** Server-side episode row id (long_video_home table). */
  episode_id?: string;
  /** Parent series id when this episode is an episode. */
  series_id?: string;
  /** 1-based season number within the series. */
  season_number?: number;
  /** 1-based episode number within the season. */
  episode_number?: number;
  /** Notes bridging from prior episode narrative. */
  continuity_notes?: string;
  opening_from_prev?: string;
  continuity_bridge?: EpisodeContinuityBridge;
  episode_exit?: EpisodeExitState;
  /**
   * Parse-name / alias → series or episode character id.
   * Keys are normalized names, aliases, or incoming parse ids.
   */
  character_links?: Record<string, string>;
  /** Parse scene name / id → series (or episode_only) scene id. */
  scene_links?: Record<string, string>;
  generation_attempts?: LongVideoGenerationAttempt[];
  timeline?: LongVideoTimeline;
  render_manifest?: LongVideoRenderManifest;
  animatic_asset_id?: string;
  selection?: LongVideoSelection;
}

export interface LongVideoGenerationAttempt {
  attempt_id: string;
  shot_id?: string;
  kind: 'keyframe' | 'segment' | 'audio' | 'animatic';
  created_at: string;
  profile_id?: string;
  model_id?: string;
  protocol?: string;
  request?: Record<string, unknown>;
  response_task_id?: string;
  output_asset_id?: string;
  error?: string;
  cost_hint?: string;
  input_revision?: Record<string, number>;
}

export interface LongVideoTimelineClip {
  clip_id: string;
  shot_id: string;
  take_id?: string;
  asset_id?: string;
  order: number;
  trim_in_sec?: number;
  trim_out_sec?: number;
  transition?: string;
  volume?: number;
}

export interface LongVideoTimelineTrack {
  track_id: string;
  kind: 'video' | 'dialogue' | 'sfx' | 'music' | 'subtitle';
  clips: LongVideoTimelineClip[];
}

export interface LongVideoTimeline {
  tracks: LongVideoTimelineTrack[];
  fps?: number;
  revised_at?: string;
}

export interface LongVideoRenderManifest {
  manifest_id: string;
  created_at: string;
  kind: 'animatic' | 'final';
  resolution?: string;
  fps?: number;
  codec?: string;
  loudness_lufs?: number;
  include_native_audio?: boolean;
  subtitle_asset_id?: string;
  timeline_revision?: string;
  shot_take_ids?: Record<string, string>;
  parse_revision?: number;
  output_asset_id?: string;
  locked?: boolean;
}

export interface LongVideoEpisodeSummary {
  id: string;
  title: string;
  schema_version?: number;
  incompatible?: boolean;
  shot_count: number;
  segment_count: number;
  has_final: boolean;
  created_at: string;
  updated_at: string;
}

export interface LongVideoEpisodeDetail {
  id: string;
  title: string;
  schema_version?: number;
  incompatible?: boolean;
  state: Omit<LongVideoEpisodeState, 'episode_id' | 'selection'>;
  created_at: string;
  updated_at: string;
}

export interface CanvasSessionState {
  items: Record<string, CanvasItemState>;
  viewport: CanvasViewportState;
  staging: CanvasStagingState;
  active_asset_path: string;
  overlays?: CanvasOverlaysState;
  /** Cached lineage edges among session nodes (DB is authoritative). */
  edges?: CanvasEdge[];
  composer_snapshot?: CanvasComposerSnapshot | null;
}

export interface CanvasSessionSummary {
  id: string;
  media: string;
  title: string;
  item_count: number;
  created_at: string;
  updated_at: string;
}

export interface CanvasSessionDetail {
  id: string;
  media: string;
  title: string;
  state: CanvasSessionState;
  created_at: string;
  updated_at: string;
}