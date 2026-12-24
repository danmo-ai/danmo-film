/**
 * Omni request contracts for the Film API.
 * ShotGroup is the only video generation unit. The server recompiles and
 * verifies every request from the locked package; this module exists for
 * preview, cost audit and fail-loud client-side validation only.
 *
 * Legacy per-shot slot modes (t2v/i2v/flf/r2v/v2v, first/last-frame chains,
 * animatics, draft double-run models) are removed — no compatibility path.
 */

export type OmniGenerationSemantic = 'omni_multishot' | 'reference_group' | 'audio_driven' | 'keyframed_shot' | 'video_extend';

export const OMNI_SEMANTICS: OmniGenerationSemantic[] = ['omni_multishot', 'reference_group', 'audio_driven', 'keyframed_shot', 'video_extend'];

export function parseOmniSemantic(raw: string): OmniGenerationSemantic {
  const v = String(raw ?? '').trim().toLowerCase();
  if (v === 'omni_multishot' || v === 'reference_group' || v === 'audio_driven' || v === 'keyframed_shot' || v === 'video_extend') return v;
  throw new Error(`unknown generation semantic "${raw}"`);
}

/** Verified per-model capability snapshot (settings-owned; never guessed). */
export interface OmniCapability {
  model_id: string;
  omni_multishot: boolean;
  reference_group: boolean;
  audio_driven: boolean;
  native_audio?: boolean;
  reference_image?: boolean;
  reference_video?: boolean;
  reference_audio?: boolean;
  keyframed_shot?: boolean;
  first_frame?: boolean;
  last_frame?: boolean;
  video_extend?: boolean;
  max_group_duration: number;
  min_group_duration?: number;
  max_references: number;
  supported_resolutions?: string[];
  resolution_presets?: Array<{ tier: string; landscape: string; portrait: string }>;
  fps?: number[];
}

export type OmniReferenceKind = 'image' | 'video' | 'audio';
export type OmniReferenceRole = 'entity' | 'look' | 'location' | 'motion' | 'voice' | 'style' | 'start_frame' | 'end_frame' | 'source_video';

export interface OmniReference {
  asset_ref: string;
  kind: OmniReferenceKind;
  role: OmniReferenceRole;
  prompt_alias?: string;
  entity_id?: string;
  entity_name?: string;
  look_id?: string;
  look_label?: string;
}

export interface OmniDialogue {
  occurrence_id?: string;
  speaker_ref?: string;
  speaker_name?: string;
  text: string;
  start_sec?: number;
  end_sec?: number;
  delivery?: string;
}

export interface OmniShotSpec {
  shot_ref: string;
  start_sec: number;
  end_sec: number;
  framing?: string;
  action?: string;
  dialogue?: OmniDialogue[];
  camera?: string;
  composition?: string;
  /** Server-compiled, viewer-relative spatial constraints sent to the video model. */
  blocking?: string;
  lighting?: string;
  performance?: string;
  entry_state?: string;
  exit_state?: string;
  continuity?: string;
}

export interface OmniAudioTrack {
  asset_ref: string;
  duration_sec: number;
}

export interface OmniVideoRequest {
  group_manifest: string;
  generation_semantic: OmniGenerationSemantic;
  scene_prompt: string;
  negative_prompt?: string;
  shot_specs: OmniShotSpec[];
  references?: OmniReference[];
  audio_track?: OmniAudioTrack;
  generate_audio: boolean;
  duration_sec: number;
  resolution?: string;
  aspect_ratio?: string;
  fps?: number;
  model_profile: string; // profile_id/model_id
  capability_snapshot: OmniCapability;
  edit_intent?: 'refine' | 'extend';
}

export function capabilitySupports(c: OmniCapability, semantic: OmniGenerationSemantic): boolean {
  if (semantic === 'omni_multishot') return Boolean(c.omni_multishot);
  if (semantic === 'reference_group') return Boolean(c.reference_group);
  if (semantic === 'keyframed_shot') return Boolean(c.keyframed_shot);
  if (semantic === 'video_extend') return Boolean(c.video_extend);
  return Boolean(c.audio_driven);
}

export function validateOmniCapability(c: OmniCapability | null | undefined): string | null {
  if (!c || !String(c.model_id ?? '').trim()) return 'capability requires model_id';
  if (!c.omni_multishot && !c.reference_group && !c.audio_driven && !c.keyframed_shot && !c.video_extend) {
    return `model ${c.model_id} declares no generation semantic`;
  }
  if (!(c.max_group_duration > 0) || !Number.isFinite(c.max_group_duration)) {
    return `model ${c.model_id} requires a positive max_group_duration`;
  }
  if (c.max_references < 0) return `model ${c.model_id} max_references must be non-negative`;
  return null;
}

const REF_KINDS = new Set(['image', 'video', 'audio']);
const REF_ROLES = new Set(['entity', 'look', 'location', 'motion', 'voice', 'style', 'start_frame', 'end_frame', 'source_video']);

/** Mirror of port.OmniVideoRequest.Validate — returns an error message or null. */
export function validateOmniRequest(r: OmniVideoRequest): string | null {
  if (!String(r.group_manifest ?? '').trim()) return 'omni request requires group_manifest';
  let semantic: OmniGenerationSemantic;
  try {
    semantic = parseOmniSemantic(r.generation_semantic);
  } catch (e) {
    return e instanceof Error ? e.message : String(e);
  }
  if (!String(r.model_profile ?? '').trim() || !r.model_profile.includes('/')) {
    return 'model_profile must be profile_id/model_id';
  }
  if (!String(r.scene_prompt ?? '').trim() && !(r.shot_specs ?? []).length) {
    return 'omni request requires scene_prompt or shot_specs';
  }
  const capErr = validateOmniCapability(r.capability_snapshot);
  if (capErr) return capErr;
  if (!capabilitySupports(r.capability_snapshot, semantic)) {
    return `model ${r.capability_snapshot.model_id} does not declare capability ${semantic}`;
  }
  if (!(r.duration_sec > 0) || !Number.isFinite(r.duration_sec)) {
    return 'omni request duration must be a positive finite number';
  }
  if (r.duration_sec > r.capability_snapshot.max_group_duration) {
    return `group duration ${r.duration_sec}s exceeds model ${r.capability_snapshot.model_id} max ${r.capability_snapshot.max_group_duration}s`;
  }
  if ((r.capability_snapshot.min_group_duration ?? 0) > 0 && r.duration_sec < (r.capability_snapshot.min_group_duration ?? 0)) {
    return `group duration ${r.duration_sec}s is below model min ${r.capability_snapshot.min_group_duration}s`;
  }
  if ((r.shot_specs ?? []).length !== 1) {
    return 'every generation group must contain exactly one continuous editorial shot';
  }
  if (['keyframed_shot', 'video_extend'].includes(semantic) && (r.shot_specs ?? []).length !== 1) {
    return `${semantic} requires exactly one shot per ShotGroup`;
  }
  const seen = new Set<string>();
  let cursor = 0;
  for (const spec of r.shot_specs ?? []) {
    if (!String(spec.shot_ref ?? '').trim()) return 'shot spec requires shot_ref';
    if (seen.has(spec.shot_ref)) return `duplicate shot_ref ${spec.shot_ref} in group`;
    seen.add(spec.shot_ref);
    if (!(spec.end_sec > spec.start_sec) || spec.start_sec < 0) {
      return `shot ${spec.shot_ref} has invalid time range`;
    }
    if (spec.start_sec + 1e-6 < cursor) return `shot ${spec.shot_ref} overlaps the previous shot`;
    cursor = spec.end_sec;
    for (const line of spec.dialogue ?? []) {
      if (!String(line.text ?? '').trim()) return `shot ${spec.shot_ref} dialogue text is empty`;
    }
  }
  if (cursor > r.duration_sec + 1e-6) {
    return `shot specs end at ${cursor}s but group duration is ${r.duration_sec}s`;
  }
  for (const ref of r.references ?? []) {
    if (!String(ref.asset_ref ?? '').trim()) return 'reference requires asset_ref';
    if (!REF_KINDS.has(ref.kind)) return `reference kind "${ref.kind}" must be image, video or audio`;
    if (!REF_ROLES.has(ref.role)) return `reference role "${ref.role}" is is not a reference role`;
    if (ref.kind === 'image' && !r.capability_snapshot.reference_image) {
      return `model ${r.capability_snapshot.model_id} does not accept reference images`;
    }
    if (ref.kind === 'video' && !r.capability_snapshot.reference_video) {
      return `model ${r.capability_snapshot.model_id} does not accept reference videos`;
    }
    if (ref.kind === 'audio' && !r.capability_snapshot.reference_audio) {
      return `model ${r.capability_snapshot.model_id} does not accept reference audio`;
    }
    if (['start_frame', 'end_frame'].includes(ref.role) && ref.kind !== 'image') return `${ref.role} requires an image`;
    if (ref.role === 'source_video' && ref.kind !== 'video') return 'source_video requires a video';
  }
  const starts = (r.references ?? []).filter((ref) => ref.role === 'start_frame');
  const ends = (r.references ?? []).filter((ref) => ref.role === 'end_frame');
  const sources = (r.references ?? []).filter((ref) => ref.role === 'source_video');
  if (semantic === 'keyframed_shot') {
    if (!starts.length && !ends.length) return 'keyframed_shot requires an explicit start_frame or end_frame';
    if (starts.length > 1 || ends.length > 1) return 'at most one start_frame and one end_frame are allowed';
    if (starts.length && !r.capability_snapshot.first_frame) return 'model does not support first-frame conditioning';
    if (ends.length && !r.capability_snapshot.last_frame) return 'model does not support tail-frame conditioning';
  } else if (starts.length || ends.length) return 'frame conditions require keyframed_shot';
  if (semantic === 'video_extend' && sources.length !== 1) return 'video_extend requires exactly one source_video';
  if (semantic !== 'video_extend' && sources.length) return 'source_video is reserved for video_extend';
  if ((r.references ?? []).length > r.capability_snapshot.max_references) {
    return `group has ${(r.references ?? []).length} references but model max is ${r.capability_snapshot.max_references}`;
  }
  if (semantic === 'reference_group' && !(r.references ?? []).length && !r.edit_intent) {
    return 'reference_group requires at least one reference binding';
  }
  if (semantic === 'audio_driven') {
    if (!r.audio_track || !String(r.audio_track.asset_ref ?? '').trim() || !(r.audio_track.duration_sec > 0)) {
      return 'audio_driven requires a deterministic audio track (fake audio is not allowed)';
    }
  }
  if (r.edit_intent && r.edit_intent !== 'refine' && r.edit_intent !== 'extend') {
    return 'edit_intent must be refine or extend';
  }
  return null;
}

/** Deterministic grouping preview mirroring BuildShotGroups continuity rules. */
export interface OmniShotInput {
  shot_ref: string;
  scene_ref: string;
  duration_sec: number;
  continuity_key: string;
  needs_audio_track?: boolean;
  control_semantic?: OmniGenerationSemantic;
  control_mode?: 'reference' | 'keyframe' | 'continue_tail' | 'extend_tail';
  /** Structured seam with the previous shot; mirrors the backend contract. */
  transition_in?: { kind?: string; continuity?: string; group_merge?: string };
  /** Editorial metadata only; every shot is always its own generation unit. */
  has_dialogue?: boolean;
  /** Resolved speakers; a speaker hand-off is the real cut-point barrier. */
  speaker_refs?: string[];
  start_frame_asset_ref?: string;
  end_frame_asset_ref?: string;
  source_video_asset_ref?: string;
  reference_asset_refs?: string[];
}

export interface OmniGroupPlan {
  group_id: string;
  scene_id: string;
  shot_ids: string[];
  duration_sec: number;
  reference_asset_refs: string[];
  needs_audio_track: boolean;
  control_mode?: 'reference' | 'keyframe' | 'continue_tail' | 'extend_tail';
  control_semantic?: OmniGenerationSemantic;
}

export function buildOmniGroupPlans(shots: OmniShotInput[], capability: OmniCapability): OmniGroupPlan[] {
  const capErr = validateOmniCapability(capability);
  if (capErr) throw new Error(capErr);
  const ordinalByScene = new Map<string, number>();
  return shots.map((sh) => {
    if (!(sh.duration_sec > 0)) throw new Error(`shot ${sh.shot_ref} has no positive duration; confirm the production blueprint first`);
    if (sh.duration_sec > capability.max_group_duration) {
      throw new Error(`shot ${sh.shot_ref} duration ${sh.duration_sec}s exceeds model max group duration ${capability.max_group_duration}s`);
    }
    const semantic = sh.source_video_asset_ref || sh.control_mode === 'extend_tail'
      ? 'video_extend'
      : (sh.start_frame_asset_ref || sh.end_frame_asset_ref || sh.control_mode === 'keyframe' || sh.control_mode === 'continue_tail')
        ? 'keyframed_shot'
        : sh.control_semantic;
    if (semantic && !capabilitySupports(capability, semantic)) {
      throw new Error(`shot ${sh.shot_ref} requires ${semantic}, which model ${capability.model_id} does not support`);
    }
    const ordinal = (ordinalByScene.get(sh.scene_ref) ?? 0) + 1;
    ordinalByScene.set(sh.scene_ref, ordinal);
    // One group = one continuous editorial camera take, regardless of a model's
    // advertised multi-shot capability. Cost is controlled by scheduling and
    // reuse, never by hiding editorial cuts inside a generated clip.
    return {
      group_id: `SG_${sh.scene_ref}_${String(ordinal).padStart(2, '0')}`,
      scene_id: sh.scene_ref,
      shot_ids: [sh.shot_ref],
      duration_sec: sh.duration_sec,
      reference_asset_refs: Array.from(new Set(sh.reference_asset_refs ?? [])),
      needs_audio_track: Boolean(sh.needs_audio_track),
      control_mode: sh.control_mode ?? 'reference',
      control_semantic: semantic,
    };
  });
}
/** Six-track EDL projection types (server-authoritative; read-only in the UI). */
export type EdlTrackKind = 'video' | 'dialogue' | 'voiceover' | 'ambience' | 'music' | 'subtitle';

export interface EdlClip {
  clip_id: string;
  asset_ref: string;
  take_ref?: string;
  source_in_sec: number;
  source_out_sec: number;
  timeline_start_sec: number;
  duration_sec: number;
  gain?: number;
  native_audio?: boolean;
  lineage_refs?: string[];
  fade_in_sec?: number;
  fade_out_sec?: number;
}

export interface EdlCue {
  cue_id: string;
  start_sec: number;
  end_sec: number;
  text: string;
  speaker_ref?: string;
}

export interface EdlTrack {
  kind: EdlTrackKind;
  order: number;
  clips?: EdlClip[];
  cues?: EdlCue[];
  muted?: boolean;
  locked?: boolean;
}

export interface EdlTimeline {
  timeline_id: string;
  production_ref: string;
  fps: number;
  width: number;
  height: number;
  sample_rate?: number;
  loudness_target?: number;
  duration_sec: number;
  warnings?: string[];
  tracks: EdlTrack[];
}

export interface MediaGroupView {
  group_id: string;
  scene_id: string;
  shot_ids: string[];
  duration_sec: number;
  generation_semantic: OmniGenerationSemantic;
  control_mode?: 'reference' | 'keyframe' | 'continue_tail' | 'extend_tail';
  request_hash: string;
  pending_reason?: string;
  continuation_frame_asset_ref?: string;
  continuation_video_asset_ref?: string;
  group_ref?: Record<string, unknown>;
  package_ref?: Record<string, unknown>;
  status: string;
  warnings?: string[];
}

export interface GroupMediaTake {
  take_id: string;
  asset_id: string;
  asset_ref: string;
  url: string;
  file_url: string;
  duration_sec: number;
  status: string;
  selected: boolean;
  accepted: boolean;
  take_ref?: Record<string, unknown>;
  qa_card?: import('../types').MediaQACard;
  /** Defects found on ingest: short, black or frozen footage. */
  checks?: string[];
}
export interface GroupMediaBoard {
  group_id: string;
  shot_ids: string[];
  status: string;
  duration_sec: number;
  current_input_hash: string;
  accepted_take_id?: string;
  approved: boolean;
  takes: GroupMediaTake[];
}

/** Read-only server-compiled group request (no publish, no spend). */
export interface MediaGroupPreview {
  group_id: string;
  scene_id: string;
  shot_ids: string[];
  duration_sec: number;
  generation_semantic: OmniGenerationSemantic;
  control_mode?: 'reference' | 'keyframe' | 'continue_tail' | 'extend_tail';
  status?: string;
  scene_prompt: string;
  previz_prompt: string;
  previz_error?: string;
  generate_audio: boolean;
  needs_audio_track: boolean;
  shot_specs: OmniShotSpec[];
  shots?: import('@/types').ScriptShotListItem[];
  packages?: import('@/types').ScriptGenerationPackage[];
  references?: OmniReference[];
  pending_reason?: string;
  continuation_frame_asset_ref?: string;
  continuation_video_asset_ref?: string;
  depends_on_group_id?: string;
  still_asset_ref?: string | null;
  still_approved?: boolean;
  still_stale?: boolean;
  attempts?: number | null;
  max_attempts?: number | null;
  request?: { requested_duration_sec?: number | null; first_frame_asset_id?: string | null } | null;
  guide_video_asset_ref?: string;
  guide_video_stale?: boolean;
  /** Findings from the white-model render that produced the bound guide clip. */
  guide_video_warnings?: string[];
  spatial_control_level?: 'L0' | 'L1' | 'L2' | 'L3';
  /** How much white model the group is worth. */
  previz_tier?: 'none' | 'still' | 'video';
  /** White-model opening frames, one per camera setup. */
  guide_stills?: { asset_ref: string; shots: number[] }[];
  warnings?: string[];
}

export interface PrevizHandoffGroup {
  group_id: string;
  source_hash?: string;
  space_id: string;
  duration_sec: number;
  duration_frames: number;
  workdir: string;
  shot_config: string;
  output_video: string;
  start_frame: string;
  end_frame: string;
  validation: string;
  guide_video_asset_ref?: string;
  guide_video_stale?: boolean;
  warnings?: string[];
}

export interface PrevizHandoff {
  contract_version: 'previz_handoff.v1';
  episode_id: string;
  output_size?: string;
  fps: number;
  previz_dir: string;
  prepared: boolean;
  world?: {
    world_id: string;
    root: string;
    blend: string;
    manifest?: string;
    read_only: boolean;
    version: string;
    content_hash?: string;
    compatibility: string;
  };
  groups: PrevizHandoffGroup[];
  /** Groups that cannot be handed off yet, with the reason. */
  skipped?: { group_id: string; error: string }[];
}

/** Reference role buckets — frame conditions are never plain references. */
export interface ClassifiedOmniReferences {
  plain: OmniReference[];
  startFrame: OmniReference[];
  endFrame: OmniReference[];
  sourceVideo: OmniReference[];
}

/** Split compiled request references by their real contract role. */
export function classifyOmniReferences(refs: OmniReference[] | null | undefined): ClassifiedOmniReferences {
  const out: ClassifiedOmniReferences = { plain: [], startFrame: [], endFrame: [], sourceVideo: [] };
  for (const ref of refs ?? []) {
    if (ref.role === 'start_frame') out.startFrame.push(ref);
    else if (ref.role === 'end_frame') out.endFrame.push(ref);
    else if (ref.role === 'source_video') out.sourceVideo.push(ref);
    else out.plain.push(ref);
  }
  return out;
}
