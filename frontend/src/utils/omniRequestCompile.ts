/**
 * v4 omni request contracts — TypeScript mirror of core/port/omni.go.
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
  fps?: number[];
}

export type OmniReferenceKind = 'image' | 'video' | 'audio';
export type OmniReferenceRole = 'entity' | 'look' | 'location' | 'motion' | 'voice' | 'style' | 'start_frame' | 'end_frame' | 'source_video';

export interface OmniReference {
  asset_ref: string;
  kind: OmniReferenceKind;
  role: OmniReferenceRole;
  prompt_alias?: string;
}

export interface OmniDialogue {
  occurrence_id?: string;
  speaker_ref?: string;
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
    return `model ${c.model_id} declares no v4 generation semantic`;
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
  if ((r.shot_specs ?? []).length > 1 && !['omni_multishot', 'audio_driven'].includes(semantic)) {
    return `${semantic} does not promise native multishot; keep one shot per group`;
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
    if (!REF_ROLES.has(ref.role)) return `reference role "${ref.role}" is not a v4 role`;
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
  control_semantic?: OmniGenerationSemantic;
}

export function buildOmniGroupPlans(shots: OmniShotInput[], capability: OmniCapability): OmniGroupPlan[] {
  const capErr = validateOmniCapability(capability);
  if (capErr) throw new Error(capErr);
  const maxShots = capability.omni_multishot || capability.audio_driven ? shots.length : 1;
  const groups: OmniGroupPlan[] = [];
  const ordinalByScene = new Map<string, number>();
  let current: OmniGroupPlan | null = null;
  let currentKey = '';
  const flush = () => {
    if (current) groups.push(current);
    current = null;
    currentKey = '';
  };
  for (const sh of shots) {
    if (!(sh.duration_sec > 0)) throw new Error(`shot ${sh.shot_ref} has no positive duration; confirm the production blueprint first`);
    if (sh.duration_sec > capability.max_group_duration) {
      throw new Error(`shot ${sh.shot_ref} duration ${sh.duration_sec}s exceeds model max group duration ${capability.max_group_duration}s`);
    }
    const refs = sh.reference_asset_refs ?? [];
    const needsAudio = Boolean(sh.needs_audio_track);
    const control = sh.source_video_asset_ref ? 'video_extend' : (sh.start_frame_asset_ref || sh.end_frame_asset_ref) ? 'keyframed_shot' : sh.control_semantic;
    const mergedRefs = current ? Array.from(new Set([...current.reference_asset_refs, ...refs])) : refs;
    const startNew = !current
      || Boolean(control) && current.shot_ids.length > 0
      || current.control_semantic !== control
      || current.scene_id !== sh.scene_ref
      || currentKey !== sh.continuity_key
      || current.shot_ids.length >= maxShots
      || current.duration_sec + sh.duration_sec > capability.max_group_duration
      || mergedRefs.length > capability.max_references
      || current.needs_audio_track !== needsAudio;
    if (startNew) {
      flush();
      const ordinal = (ordinalByScene.get(sh.scene_ref) ?? 0) + 1;
      ordinalByScene.set(sh.scene_ref, ordinal);
      current = {
        group_id: `SG_${sh.scene_ref}_${String(ordinal).padStart(2, '0')}`,
        scene_id: sh.scene_ref,
        shot_ids: [],
        duration_sec: 0,
        reference_asset_refs: [],
        needs_audio_track: needsAudio,
        control_semantic: control,
      };
      currentKey = sh.continuity_key;
    }
    current!.shot_ids.push(sh.shot_ref);
    current!.duration_sec += sh.duration_sec;
    current!.needs_audio_track = current!.needs_audio_track || needsAudio;
    current!.reference_asset_refs = mergedRefs;
  }
  flush();
  return groups;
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
  tracks: EdlTrack[];
}

export interface MediaGroupView {
  group_id: string;
  scene_id: string;
  shot_ids: string[];
  duration_sec: number;
  generation_semantic: OmniGenerationSemantic;
  request_hash: string;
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
  scene_prompt: string;
  generate_audio: boolean;
  needs_audio_track: boolean;
  shot_specs: OmniShotSpec[];
  references?: OmniReference[];
  warnings?: string[];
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
