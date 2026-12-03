import type {
  EdlClip,
  EdlCue,
  EdlTimeline,
  EdlTrack,
  EdlTrackKind,
} from './omniRequestCompile';

/** Editing fields already present in the server EDL but not in its older TS mirror. */
export type EditableClip = EdlClip & {
  muted?: boolean;
  fade_in_sec?: number;
  fade_out_sec?: number;
};

export type EditableCue = EdlCue & {
  take_ref?: string;
  lineage_refs?: string[];
};

export type EditableTrack = Omit<EdlTrack, 'clips' | 'cues'> & {
  clips?: EditableClip[];
  cues?: EditableCue[];
};

export type EditableTimeline = Omit<EdlTimeline, 'tracks'> & {
  tracks: EditableTrack[];
};

export interface ClipTrim {
  source_in_sec?: number;
  source_out_sec?: number;
  /** Omit to retain the current source-to-timeline rate. */
  duration_sec?: number;
}

export interface ClipAudioPatch {
  gain?: number;
  fade_in_sec?: number;
  fade_out_sec?: number;
  muted?: boolean;
  native_audio?: boolean;
}

export type CuePatch = Partial<Pick<EditableCue, 'start_sec' | 'end_sec' | 'text' | 'speaker_ref'>>;

export interface ReorderVideoOptions {
  /** Reuse the old timeline slots instead of packing clips from zero. */
  preserveGaps?: boolean;
}

export const EDL_TRACK_ORDER: readonly EdlTrackKind[] = [
  'video',
  'dialogue',
  'voiceover',
  'ambience',
  'music',
  'subtitle',
];

const EPSILON = 1e-6;
const ID_PAD = 2;

export function cloneTimeline<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

function finite(value: number, label: string): number {
  if (!Number.isFinite(value)) throw new Error(`${label} must be finite`);
  return value;
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

function trackIndex(kind: EdlTrackKind): number {
  return EDL_TRACK_ORDER.indexOf(kind);
}

function requireTrack(timeline: EditableTimeline, kind: EdlTrackKind): EditableTrack {
  const track = timeline.tracks.find((item) => item.kind === kind);
  if (!track) throw new Error(`${kind} track not found`);
  return track;
}

function requireClip(track: EditableTrack, clipId: string): EditableClip {
  const clip = (track.clips ?? []).find((item) => item.clip_id === clipId);
  if (!clip) throw new Error(`${track.kind} clip ${clipId} not found`);
  return clip;
}

function requireCue(timeline: EditableTimeline, cueId: string): EditableCue {
  const cue = (requireTrack(timeline, 'subtitle').cues ?? []).find((item) => item.cue_id === cueId);
  if (!cue) throw new Error(`subtitle cue ${cueId} not found`);
  return cue;
}

function assertMutable(track: EditableTrack): void {
  if (track.locked) throw new Error(`${track.kind} track is locked`);
}

function allIds(timeline: EditableTimeline): Set<string> {
  const ids = new Set<string>();
  for (const track of timeline.tracks) {
    for (const clip of track.clips ?? []) ids.add(clip.clip_id);
    for (const cue of track.cues ?? []) ids.add(cue.cue_id);
  }
  return ids;
}

function safePrefix(prefix: string, fallback: string): string {
  const cleaned = prefix.trim().replace(/[^A-Za-z0-9_-]+/g, '_').replace(/^_+|_+$/g, '');
  return cleaned || fallback;
}

/** Allocate the first free, zero-padded counter ID; no clock or randomness. */
export function nextTimelineId(timeline: EdlTimeline, prefix: string): string {
  const ids = allIds(timeline as EditableTimeline);
  const base = safePrefix(prefix, 'edit');
  for (let counter = 1; ; counter += 1) {
    const candidate = `${base}_${String(counter).padStart(ID_PAD, '0')}`;
    if (!ids.has(candidate)) return candidate;
  }
}

function normalizeFades(clip: EditableClip): void {
  const duration = clip.duration_sec;
  const fadeIn = clamp(finite(clip.fade_in_sec ?? 0, `${clip.clip_id} fade_in_sec`), 0, duration);
  const fadeOut = clamp(finite(clip.fade_out_sec ?? 0, `${clip.clip_id} fade_out_sec`), 0, duration - fadeIn);
  clip.fade_in_sec = fadeIn;
  clip.fade_out_sec = fadeOut;
}

function fitClipToDuration(clip: EditableClip, duration: number): void {
  const oldDuration = clip.duration_sec;
  const oldSourceSpan = clip.source_out_sec - clip.source_in_sec;
  clip.timeline_start_sec = clamp(clip.timeline_start_sec, 0, duration);
  const fittedDuration = Math.min(oldDuration, duration - clip.timeline_start_sec);
  if (!(fittedDuration > EPSILON)) {
    throw new Error(`${clip.clip_id} no longer fits inside the video timeline`);
  }
  if (fittedDuration + EPSILON < oldDuration) {
    const ratio = fittedDuration / oldDuration;
    clip.duration_sec = fittedDuration;
    clip.source_out_sec = clip.source_in_sec + oldSourceSpan * ratio;
  }
  normalizeFades(clip);
}

function fitCuesToDuration(cues: EditableCue[], duration: number): void {
  for (const cue of cues) {
    cue.start_sec = clamp(cue.start_sec, 0, duration);
    cue.end_sec = clamp(cue.end_sec, 0, duration);
    if (!(cue.end_sec > cue.start_sec + EPSILON)) {
      throw new Error(`subtitle cue ${cue.cue_id} no longer fits inside the video timeline`);
    }
  }
}

/**
 * Clone, canonically order all six tracks, sort their contents, clamp fades,
 * and recalculate duration from video clips only. No upstream refs are changed.
 */
export function normalizeTimeline(timeline: EdlTimeline): EditableTimeline {
  if (!timeline || typeof timeline !== 'object') throw new Error('timeline is required');
  const next = cloneTimeline(timeline) as EditableTimeline;
  finite(next.fps, 'timeline fps');
  if (!(next.fps > 0) || !(next.width > 0) || !(next.height > 0)) {
    throw new Error('timeline requires positive fps, width and height');
  }
  if (!next.sample_rate || !(next.sample_rate > 0)) next.sample_rate = 48000;
  if (!next.loudness_target) next.loudness_target = -14;

  const byKind = new Map<EdlTrackKind, EditableTrack>();
  for (const track of next.tracks ?? []) {
    if (trackIndex(track.kind) < 0) throw new Error(`unknown EDL track ${String(track.kind)}`);
    if (byKind.has(track.kind)) throw new Error(`duplicate EDL track ${track.kind}`);
    byKind.set(track.kind, track);
  }
  next.tracks = EDL_TRACK_ORDER.map((kind, order) => {
    const track: EditableTrack = byKind.get(kind) ?? { kind, order };
    track.order = order;
    if (kind === 'subtitle') {
      if ((track.clips ?? []).length) throw new Error('subtitle track must contain cues, not clips');
      track.clips = undefined;
      track.cues = track.cues ?? [];
    } else {
      if ((track.cues ?? []).length) throw new Error(`${kind} track must contain clips, not cues`);
      track.cues = undefined;
      track.clips = track.clips ?? [];
    }
    return track;
  });

  const ids = new Set<string>();
  for (const track of next.tracks) {
    if (track.kind === 'subtitle') continue;
    const clips = track.clips ?? [];
    clips.sort((a, b) => a.timeline_start_sec - b.timeline_start_sec);
    let previousEnd = 0;
    for (let index = 0; index < clips.length; index += 1) {
      const clip = clips[index]!;
      if (!clip.clip_id.trim() || !clip.asset_ref.trim()) throw new Error(`${track.kind} clip requires clip_id and asset_ref`);
      if (ids.has(clip.clip_id)) throw new Error(`duplicate EDL id ${clip.clip_id}`);
      ids.add(clip.clip_id);
      finite(clip.source_in_sec, `${clip.clip_id} source_in_sec`);
      finite(clip.source_out_sec, `${clip.clip_id} source_out_sec`);
      finite(clip.timeline_start_sec, `${clip.clip_id} timeline_start_sec`);
      if (clip.source_in_sec < 0 || clip.source_out_sec <= clip.source_in_sec) {
        throw new Error(`${clip.clip_id} has an invalid source range`);
      }
      if (clip.timeline_start_sec < 0) throw new Error(`${clip.clip_id} has a negative timeline position`);
      if (!(clip.duration_sec > 0)) clip.duration_sec = clip.source_out_sec - clip.source_in_sec;
      finite(clip.duration_sec, `${clip.clip_id} duration_sec`);
      if (!(clip.duration_sec > 0)) throw new Error(`${clip.clip_id} requires positive duration`);
      if (index > 0 && clip.timeline_start_sec + EPSILON < previousEnd) {
        throw new Error(`${track.kind} clip ${clip.clip_id} overlaps the previous clip`);
      }
      previousEnd = clip.timeline_start_sec + clip.duration_sec;
      if ((clip.gain ?? 0) < 0 || !Number.isFinite(clip.gain ?? 0)) throw new Error(`${clip.clip_id} has invalid gain`);
      if (track.kind !== 'video' && clip.native_audio) throw new Error(`${track.kind} clips cannot enable native_audio`);
      normalizeFades(clip);
    }
  }

  const video = requireTrack(next, 'video');
  next.duration_sec = (video.clips ?? []).reduce(
    (end, clip) => Math.max(end, clip.timeline_start_sec + clip.duration_sec),
    0,
  );
  if (!(next.duration_sec > 0)) throw new Error('video track requires at least one clip');

  const subtitle = requireTrack(next, 'subtitle');
  const cues = subtitle.cues ?? [];
  cues.sort((a, b) => a.start_sec - b.start_sec);
  let previousCueEnd = 0;
  for (let index = 0; index < cues.length; index += 1) {
    const cue = cues[index]!;
    if (!cue.cue_id.trim() || ids.has(cue.cue_id)) throw new Error(`missing or duplicate cue_id ${cue.cue_id}`);
    ids.add(cue.cue_id);
    finite(cue.start_sec, `${cue.cue_id} start_sec`);
    finite(cue.end_sec, `${cue.cue_id} end_sec`);
    if (cue.start_sec < 0 || cue.end_sec <= cue.start_sec || !cue.text.trim()) {
      throw new Error(`subtitle cue ${cue.cue_id} has invalid range or empty text`);
    }
    if (index > 0 && cue.start_sec + EPSILON < previousCueEnd) {
      throw new Error(`subtitle cue ${cue.cue_id} overlaps the previous cue`);
    }
    previousCueEnd = cue.end_sec;
  }

  // Video trims can shorten the episode. Other content is bounded, never
  // allowed to silently extend the authoritative video duration.
  for (const track of next.tracks) {
    if (track.kind === 'video') continue;
    if (track.kind === 'subtitle') fitCuesToDuration(track.cues ?? [], next.duration_sec);
    else for (const clip of track.clips ?? []) fitClipToDuration(clip, next.duration_sec);
  }
  // Fitting may have changed cue ordering at the boundary; reject any overlap.
  cues.sort((a, b) => a.start_sec - b.start_sec);
  for (let index = 1; index < cues.length; index += 1) {
    if (cues[index]!.start_sec + EPSILON < cues[index - 1]!.end_sec) {
      throw new Error(`subtitle cue ${cues[index]!.cue_id} overlaps after fitting`);
    }
  }
  return next;
}

/** Recalculate from the video end, without retaining a stale duration field. */
export function recalculateDuration(timeline: EdlTimeline): EditableTimeline {
  return normalizeTimeline(timeline);
}

export function timelineDuration(timeline: EdlTimeline): number {
  const video = timeline.tracks.find((track) => track.kind === 'video');
  return (video?.clips ?? []).reduce(
    (end, clip) => Math.max(end, clip.timeline_start_sec + clip.duration_sec),
    0,
  );
}

/** Trim source bounds, clamped to the current range and optional known media duration. */
export function trimClip(
  timeline: EdlTimeline,
  kind: EdlTrackKind,
  clipId: string,
  trim: ClipTrim,
  sourceDurationSec?: number,
): EditableTimeline {
  if (kind === 'subtitle') throw new Error('subtitle track has no clips to trim');
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = requireTrack(next, kind);
  assertMutable(track);
  const clip = requireClip(track, clipId);
  const knownEnd = sourceDurationSec != null && Number.isFinite(sourceDurationSec) && sourceDurationSec > 0
    ? sourceDurationSec
    : Number.POSITIVE_INFINITY;
  const sourceIn = clamp(trim.source_in_sec ?? clip.source_in_sec, 0, knownEnd);
  const sourceOut = clamp(trim.source_out_sec ?? clip.source_out_sec, 0, knownEnd);
  if (!(sourceOut > sourceIn + EPSILON)) throw new Error(`trim leaves ${clipId} with an empty source range`);
  const oldSourceIn = clip.source_in_sec;
  const oldSourceSpan = clip.source_out_sec - oldSourceIn;
  const oldDuration = clip.duration_sec;
  const nextSourceSpan = sourceOut - sourceIn;
  const duration = trim.duration_sec ?? oldDuration * (nextSourceSpan / oldSourceSpan);
  finite(duration, `${clipId} duration_sec`);
  if (!(duration > EPSILON)) throw new Error(`trim leaves ${clipId} with an empty timeline range`);
  clip.source_in_sec = sourceIn;
  clip.source_out_sec = sourceOut;
  if (kind === 'video') clip.timeline_start_sec += (sourceIn - oldSourceIn) * (oldDuration / oldSourceSpan);
  clip.duration_sec = duration;
  if (kind === 'video') {
    fitLinkedItems(next, clip);
    exciseEmptyLinkedItems(next);
  }
  normalizeFades(clip);
  return normalizeTimeline(next);
}

/** Split at an episode-clock position; both halves retain source and lineage. */
export function splitClip(
  timeline: EdlTimeline,
  kind: EdlTrackKind,
  clipId: string,
  timelineSec: number,
  rightClipId?: string,
): EditableTimeline {
  if (kind === 'subtitle') throw new Error('subtitle track has no clips to split');
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = requireTrack(next, kind);
  assertMutable(track);
  const clips = track.clips ?? [];
  const index = clips.findIndex((clip) => clip.clip_id === clipId);
  if (index < 0) throw new Error(`${kind} clip ${clipId} not found`);
  const left = clips[index]!;
  finite(timelineSec, 'split position');
  const leftDuration = timelineSec - left.timeline_start_sec;
  const rightDuration = left.timeline_start_sec + left.duration_sec - timelineSec;
  if (!(leftDuration > EPSILON && rightDuration > EPSILON)) {
    throw new Error(`split position ${timelineSec} is outside clip ${clipId}`);
  }
  const id = rightClipId?.trim() || nextTimelineId(next, `${clipId}_split`);
  if (allIds(next).has(id)) throw new Error(`duplicate EDL id ${id}`);
  const right = cloneTimeline(left);
  const sourceSplit = left.source_in_sec
    + (left.source_out_sec - left.source_in_sec) * (leftDuration / left.duration_sec);
  left.source_out_sec = sourceSplit;
  left.duration_sec = leftDuration;
  left.fade_out_sec = 0;
  right.clip_id = id;
  right.source_in_sec = sourceSplit;
  right.timeline_start_sec = timelineSec;
  right.duration_sec = rightDuration;
  right.fade_in_sec = 0;
  clips.splice(index + 1, 0, right);
  if (kind === 'video') {
    fitLinkedItems(next, left);
    fitLinkedItems(next, right);
  }
  exciseEmptyLinkedItems(next);
  return normalizeTimeline(next);
}

function lineageMatches(clip: EditableClip | EditableCue, video: EditableClip): boolean {
  if (clip.take_ref && clip.take_ref === video.take_ref) return true;
  const refs = new Set(clip.lineage_refs ?? []);
  if (video.take_ref && refs.has(video.take_ref)) return true;
  return (video.lineage_refs ?? []).some((ref) => refs.has(ref));
}

function shiftClip(clip: EditableClip, delta: number): void {
  clip.timeline_start_sec += delta;
}
function shiftCue(cue: EditableCue, delta: number): void {
  cue.start_sec += delta;
  cue.end_sec += delta;
}
function fitLinkedItem(item: EditableClip | EditableCue, video: EditableClip): void {
  const start = video.timeline_start_sec;
  const end = start + video.duration_sec;
  if ('clip_id' in item) {
    if (item.timeline_start_sec + item.duration_sec <= start + EPSILON || item.timeline_start_sec >= end - EPSILON) {
      // A zero-duration item is dropped after all linked ranges are adjusted.
      item.duration_sec = 0;
      item.source_out_sec = item.source_in_sec;
      return;
    }
    const oldStart = item.timeline_start_sec;
    const oldEnd = oldStart + item.duration_sec;
    const nextStart = Math.max(start, oldStart);
    const nextEnd = Math.min(end, oldEnd);
    if (nextEnd <= nextStart + EPSILON) {
      item.timeline_start_sec = start;
      item.duration_sec = 0;
      item.source_out_sec = item.source_in_sec;
      return;
    }
    const ratio = (item.source_out_sec - item.source_in_sec) / item.duration_sec;
    item.source_in_sec += (nextStart - oldStart) * ratio;
    item.source_out_sec -= (oldEnd - nextEnd) * ratio;
    item.timeline_start_sec = nextStart;
    item.duration_sec = nextEnd - nextStart;
  } else {
    if (item.end_sec <= start + EPSILON || item.start_sec >= end - EPSILON) {
      item.end_sec = item.start_sec;
      return;
    }
    item.start_sec = Math.max(start, item.start_sec);
    item.end_sec = Math.min(end, item.end_sec);
    if (item.end_sec <= item.start_sec + EPSILON) item.end_sec = item.start_sec;
  }
}
function fitLinkedItems(timeline: EditableTimeline, video: EditableClip): void {
  const start = video.timeline_start_sec;
  const end = start + video.duration_sec;
  for (const kind of ['dialogue', 'voiceover'] as const) {
    const track = requireTrack(timeline, kind);
    track.clips = (track.clips ?? []).filter((clip) => !lineageMatches(clip, video)
      || (clip.timeline_start_sec >= start - EPSILON && clip.timeline_start_sec + clip.duration_sec <= end + EPSILON));
  }
  const subtitle = requireTrack(timeline, 'subtitle');
  subtitle.cues = (subtitle.cues ?? []).filter((cue) => !lineageMatches(cue, video)
    || (cue.start_sec >= start - EPSILON && cue.end_sec <= end + EPSILON));
}

/** Remove linked material whose source interval was completely cut away. */
function exciseEmptyLinkedItems(timeline: EditableTimeline): void {
  const videos = requireTrack(timeline, 'video').clips ?? [];
  const linkedKinds = ['dialogue', 'voiceover'] as const;
  const linkedItems: Array<EditableClip | EditableCue> = linkedKinds.flatMap((kind) => requireTrack(timeline, kind).clips ?? []);
  linkedItems.push(...(requireTrack(timeline, 'subtitle').cues ?? []));
  const removed = new Set<string>();
  for (const item of linkedItems) {
    const matching = videos.filter((video) => lineageMatches(item, video));
    if (!matching.length) continue;
    const itemStart = 'clip_id' in item ? item.timeline_start_sec : item.start_sec;
    const itemEnd = 'clip_id' in item ? itemStart + item.duration_sec : item.end_sec;
    const covered = matching.some((video) => itemStart >= video.timeline_start_sec - EPSILON
      && itemEnd <= video.timeline_start_sec + video.duration_sec + EPSILON);
    if (!covered) removed.add('clip_id' in item ? item.clip_id : item.cue_id);
  }
  for (const kind of linkedKinds) {
    const track = requireTrack(timeline, kind);
    track.clips = (track.clips ?? []).filter((clip) => !removed.has(clip.clip_id));
  }
  const subtitle = requireTrack(timeline, 'subtitle');
  subtitle.cues = (subtitle.cues ?? []).filter((cue) => !removed.has(cue.cue_id));
}

interface VideoMovement {
  clip: EditableClip;
  delta: number;
}

/** Shift linked dialogue/voiceover/cues once, without rippling unrelated audio. */
function moveLinkedItems(timeline: EditableTimeline, movements: VideoMovement[]): void {
  const moved = movements.filter((movement) => Math.abs(movement.delta) > EPSILON);
  if (!moved.length) return;
  const targets: Array<EditableClip | EditableCue> = [];
  for (const kind of ['dialogue', 'voiceover'] as const) {
    targets.push(...(requireTrack(timeline, kind).clips ?? []));
  }
  targets.push(...(requireTrack(timeline, 'subtitle').cues ?? []));
  for (const item of targets) {
    const links = moved.filter((movement) => lineageMatches(item, movement.clip));
    if (!links.length) continue;
    const delta = links[0]!.delta;
    if (links.some((link) => Math.abs(link.delta - delta) > EPSILON)) {
      const id = 'clip_id' in item ? item.clip_id : item.cue_id;
      throw new Error(`${id} links to video clips moving by different amounts`);
    }
    if ('clip_id' in item) item.timeline_start_sec += delta;
    else {
      item.start_sec += delta;
      item.end_sec += delta;
    }
  }
}

/** Reorder picture and keep lineage-linked dialogue/voiceover/subtitles attached. */
export function reorderVideo(
  timeline: EdlTimeline,
  clipId: string,
  newIndex: number,
  options: ReorderVideoOptions = {},
): EditableTimeline {
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = requireTrack(next, 'video');
  assertMutable(track);
  const clips = track.clips ?? [];
  const oldIndex = clips.findIndex((clip) => clip.clip_id === clipId);
  if (oldIndex < 0) throw new Error(`video clip ${clipId} not found`);
  if (!Number.isInteger(newIndex) || newIndex < 0 || newIndex >= clips.length) {
    throw new Error(`video clip index ${newIndex} out of range`);
  }
  const oldStarts = clips.map((clip) => clip.timeline_start_sec);
  const [moving] = clips.splice(oldIndex, 1);
  clips.splice(newIndex, 0, moving!);
  let cursor = 0;
  const movements: VideoMovement[] = clips.map((clip) => ({ clip, delta: 0 }));
  // Capture each clip's old start before assigning its new position.
  const previousStarts = new Map(
    (timeline.tracks.find((item) => item.kind === 'video')?.clips ?? []).map(
      (clip) => [clip.clip_id, clip.timeline_start_sec] as const,
    ),
  );
  for (let index = 0; index < clips.length; index += 1) {
    const clip = clips[index]!;
    const start = options.preserveGaps ? oldStarts[index]! : cursor;
    movements[index] = { clip, delta: start - (previousStarts.get(clip.clip_id) ?? start) };
    clip.timeline_start_sec = start;
    cursor = start + clip.duration_sec;
  }
  moveLinkedItems(next, movements);
  return normalizeTimeline(next);
}

function linkedTo(clip: EditableClip | EditableCue, video: EditableClip): boolean {
  return lineageMatches(clip, video);
}
function exciseVideoRange(timeline: EditableTimeline, video: EditableClip, cutStart = video.timeline_start_sec, cutEnd = video.timeline_start_sec + video.duration_sec): void {
  fitLinkedItems(timeline, video);
  exciseEmptyLinkedItems(timeline);
  for (const kind of ['dialogue', 'voiceover'] as const) {
    const track = requireTrack(timeline, kind);
    track.clips = (track.clips ?? []).filter((clip) => {
      if (!linkedTo(clip, video)) return true;
      return clip.timeline_start_sec < cutStart - EPSILON
        || clip.timeline_start_sec + clip.duration_sec > cutEnd + EPSILON;
    });
  }
  const subtitle = requireTrack(timeline, 'subtitle');
  subtitle.cues = (subtitle.cues ?? []).filter((cue) => {
    if (!linkedTo(cue, video)) return true;
    return cue.start_sec < cutStart - EPSILON || cue.end_sec > cutEnd + EPSILON;
  });
}

/** Remove one clip while preserving all other timeline positions (a real gap). */
export function removeClip(timeline: EdlTimeline, kind: EdlTrackKind, clipId: string): EditableTimeline {
  if (kind === 'subtitle') throw new Error('use removeCue for subtitle cues');
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = requireTrack(next, kind);
  assertMutable(track);
  const clips = track.clips ?? [];
  const index = clips.findIndex((clip) => clip.clip_id === clipId);
  if (index < 0) throw new Error(`${kind} clip ${clipId} not found`);
  if (kind === 'video' && clips.length === 1) throw new Error('cannot remove the last video clip');
  const [removed] = clips.splice(index, 1);
  if (kind === 'video' && removed) exciseVideoRange(next, removed);
  return normalizeTimeline(next);
}

/** Restore a detached clip at its stored position; IDs and lineage are unchanged. */
export function restoreClip(timeline: EdlTimeline, kind: EdlTrackKind, clip: EditableClip): EditableTimeline {
  if (kind === 'subtitle') throw new Error('subtitle track does not accept clips');
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = requireTrack(next, kind);
  assertMutable(track);
  if (allIds(next).has(clip.clip_id)) throw new Error(`duplicate EDL id ${clip.clip_id}`);
  (track.clips ??= []).push(cloneTimeline(clip));
  return normalizeTimeline(next);
}

/** Move only post-dubbed/audio-bed clips; source range and lineage are retained. */
export function moveAudioClip(
  timeline: EdlTimeline,
  kind: EdlTrackKind,
  clipId: string,
  timelineStartSec: number,
): EditableTimeline {
  if (kind === 'video' || kind === 'subtitle') throw new Error('moveAudioClip requires an audio track');
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = requireTrack(next, kind);
  assertMutable(track);
  const clip = requireClip(track, clipId);
  finite(timelineStartSec, 'timeline position');
  const duration = timelineDuration(next);
  if (clip.duration_sec > duration + EPSILON) throw new Error(`${clipId} is longer than the video timeline`);
  clip.timeline_start_sec = clamp(timelineStartSec, 0, Math.max(0, duration - clip.duration_sec));
  return normalizeTimeline(next);
}

/** Update gain, fades, explicit mute, and (video only) native-audio enablement. */
export function updateClipAudio(
  timeline: EdlTimeline,
  kind: EdlTrackKind,
  clipId: string,
  patch: ClipAudioPatch,
): EditableTimeline {
  if (kind === 'subtitle') throw new Error('subtitle track has no clip audio');
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = requireTrack(next, kind);
  assertMutable(track);
  const clip = requireClip(track, clipId);
  if (patch.gain != null) {
    finite(patch.gain, 'gain');
    if (patch.gain < 0) throw new Error('gain must be non-negative');
    clip.gain = patch.gain;
  }
  if (patch.native_audio != null) {
    if (kind !== 'video') throw new Error('native_audio is only valid on video clips');
    clip.native_audio = patch.native_audio;
  }
  if (patch.muted != null) clip.muted = patch.muted;
  clip.fade_in_sec = patch.fade_in_sec ?? clip.fade_in_sec ?? 0;
  clip.fade_out_sec = patch.fade_out_sec ?? clip.fade_out_sec ?? 0;
  normalizeFades(clip);
  return normalizeTimeline(next);
}

export function setTrackMuted(timeline: EdlTimeline, kind: EdlTrackKind, muted: boolean): EditableTimeline {
  if (kind === 'video') throw new Error('mute video audio per clip or disable native_audio');
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = requireTrack(next, kind);
  assertMutable(track);
  track.muted = muted;
  return normalizeTimeline(next);
}

/** Edit timing/text without permitting take or lineage forgery. */
export function updateCue(timeline: EdlTimeline, cueId: string, patch: CuePatch): EditableTimeline {
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = requireTrack(next, 'subtitle');
  assertMutable(track);
  const cue = requireCue(next, cueId);
  Object.assign(cue, patch);
  return normalizeTimeline(next);
}

/** Insert or replace a complete cue. New IDs can be allocated with nextTimelineId. */
export function upsertCue(timeline: EdlTimeline, cue: EditableCue): EditableTimeline {
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = requireTrack(next, 'subtitle');
  assertMutable(track);
  if (!cue.cue_id.trim()) throw new Error('cue_id is required');
  const cues = track.cues ?? [];
  const index = cues.findIndex((item) => item.cue_id === cue.cue_id);
  if (index < 0) cues.push(cloneTimeline(cue));
  else cues[index] = cloneTimeline(cue);
  track.cues = cues;
  return normalizeTimeline(next);
}

export function removeCue(timeline: EdlTimeline, cueId: string): EditableTimeline {
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = requireTrack(next, 'subtitle');
  assertMutable(track);
  const cues = track.cues ?? [];
  const index = cues.findIndex((cue) => cue.cue_id === cueId);
  if (index < 0) throw new Error(`subtitle cue ${cueId} not found`);
  cues.splice(index, 1);
  return normalizeTimeline(next);
}
