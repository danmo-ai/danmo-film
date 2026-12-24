import type {
  EdlClip,
  EdlCue,
  EdlTimeline,
  EdlTrack,
  EdlTrackKind,
} from './omniRequestCompile';

/** Editing fields already present in the server EDL but not in its older TS mirror. */
export type EditableClip = EdlClip & {
  group_id?: string;
  muted?: boolean;
  fade_in_sec?: number;
  fade_out_sec?: number;
};

export type EditableCue = EdlCue;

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
}

export interface ClipAudioPatch {
  gain?: number;
  fade_in_sec?: number;
  fade_out_sec?: number;
  muted?: boolean;
  native_audio?: boolean;
}

export type CuePatch = Partial<Pick<EditableCue, 'start_sec' | 'end_sec' | 'text' | 'speaker_ref'>>;

export const EDL_TRACK_ORDER: readonly EdlTrackKind[] = [
  'video',
  'dialogue',
  'voiceover',
  'ambience',
  'music',
  'subtitle',
];

/** Tracks whose items belong to the picture they play over. */
const PICTURE_BOUND = ['dialogue', 'voiceover'] as const;
const BED_PREFIX = 'music_bed_';
const BED_FADE_SEC = 1.5;
const EPSILON = 1e-6;
const MIN_PIECE_SEC = 0.05;

export function cloneTimeline<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

const clamp = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value));
const round = (value: number) => Math.round(value * 1000) / 1000;

function finite(value: number, label: string): number {
  if (!Number.isFinite(value)) throw new Error(`${label} must be finite`);
  return value;
}

function requireTrack(timeline: EditableTimeline, kind: EdlTrackKind): EditableTrack {
  const track = timeline.tracks.find((item) => item.kind === kind);
  if (!track) throw new Error(`${kind} track not found`);
  return track;
}

function mutableTrack(timeline: EditableTimeline, kind: EdlTrackKind): EditableTrack {
  const track = requireTrack(timeline, kind);
  if (track.locked) throw new Error(`${kind} track is locked`);
  return track;
}

function requireClip(track: EditableTrack, clipId: string): EditableClip {
  const clip = (track.clips ?? []).find((item) => item.clip_id === clipId);
  if (!clip) throw new Error(`${track.kind} clip ${clipId} not found`);
  return clip;
}

function allIds(timeline: EditableTimeline): Set<string> {
  const ids = new Set<string>();
  for (const track of timeline.tracks) {
    for (const clip of track.clips ?? []) ids.add(clip.clip_id);
    for (const cue of track.cues ?? []) ids.add(cue.cue_id);
  }
  return ids;
}

/** Allocate the first free, zero-padded counter ID; no clock or randomness. */
export function nextTimelineId(timeline: EdlTimeline, prefix: string): string {
  const ids = allIds(timeline as EditableTimeline);
  const base = prefix.trim().replace(/[^A-Za-z0-9_-]+/g, '_').replace(/^_+|_+$/g, '') || 'edit';
  for (let counter = 1; ; counter += 1) {
    const candidate = `${base}_${String(counter).padStart(2, '0')}`;
    if (!ids.has(candidate)) return candidate;
  }
}

function normalizeFades(clip: EditableClip): void {
  const fadeIn = clamp(finite(clip.fade_in_sec ?? 0, `${clip.clip_id} fade_in_sec`), 0, clip.duration_sec);
  const fadeOut = clamp(
    finite(clip.fade_out_sec ?? 0, `${clip.clip_id} fade_out_sec`), 0, clip.duration_sec - fadeIn,
  );
  clip.fade_in_sec = fadeIn;
  clip.fade_out_sec = fadeOut;
}

/**
 * Canonical six tracks, sorted and validated. The video track sets the length;
 * anything running past it is cut off there.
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
    if (!EDL_TRACK_ORDER.includes(track.kind)) throw new Error(`unknown EDL track ${String(track.kind)}`);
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
    const clips = track.clips ?? [];
    clips.sort((a, b) => a.timeline_start_sec - b.timeline_start_sec);
    let previousEnd = 0;
    for (const clip of clips) {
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
      if (clip.timeline_start_sec + 1e-3 < previousEnd) {
        throw new Error(`${track.kind} clip ${clip.clip_id} overlaps the previous clip`);
      }
      previousEnd = clip.timeline_start_sec + clip.duration_sec;
      if ((clip.gain ?? 0) < 0 || !Number.isFinite(clip.gain ?? 0)) throw new Error(`${clip.clip_id} has invalid gain`);
      if (track.kind !== 'video' && clip.native_audio) throw new Error(`${track.kind} clips cannot enable native_audio`);
      normalizeFades(clip);
    }
  }

  next.duration_sec = timelineDuration(next);
  if (!(next.duration_sec > 0)) throw new Error('video track requires at least one clip');

  for (const track of next.tracks) {
    if (track.kind === 'video' || track.kind === 'subtitle') continue;
    track.clips = (track.clips ?? []).filter((clip) => {
      const room = next.duration_sec - clip.timeline_start_sec;
      if (room <= MIN_PIECE_SEC) return false;
      if (clip.duration_sec > room + 1e-3) {
        const rate = (clip.source_out_sec - clip.source_in_sec) / clip.duration_sec;
        clip.duration_sec = round(room);
        clip.source_out_sec = round(clip.source_in_sec + room * rate);
        normalizeFades(clip);
      }
      return true;
    });
  }

  const subtitle = requireTrack(next, 'subtitle');
  const cues = (subtitle.cues ?? []).filter((cue) => cue.start_sec < next.duration_sec - MIN_PIECE_SEC);
  cues.sort((a, b) => a.start_sec - b.start_sec);
  let previousCueEnd = 0;
  for (const cue of cues) {
    if (!cue.cue_id.trim() || ids.has(cue.cue_id)) throw new Error(`missing or duplicate cue_id ${cue.cue_id}`);
    ids.add(cue.cue_id);
    finite(cue.start_sec, `${cue.cue_id} start_sec`);
    finite(cue.end_sec, `${cue.cue_id} end_sec`);
    cue.end_sec = Math.min(cue.end_sec, next.duration_sec);
    if (cue.start_sec < 0 || cue.end_sec <= cue.start_sec || !cue.text.trim()) {
      throw new Error(`subtitle cue ${cue.cue_id} has invalid range or empty text`);
    }
    if (cue.start_sec + 1e-3 < previousCueEnd) throw new Error(`subtitle cue ${cue.cue_id} overlaps the previous cue`);
    previousCueEnd = cue.end_sec;
  }
  subtitle.cues = cues;
  return next;
}

export function timelineDuration(timeline: EdlTimeline): number {
  const video = timeline.tracks.find((track) => track.kind === 'video');
  return round((video?.clips ?? []).reduce(
    (end, clip) => Math.max(end, clip.timeline_start_sec + clip.duration_sec),
    0,
  ));
}

/** The picture clip playing at `sec`. */
export function videoClipAt(timeline: EdlTimeline, sec: number): EditableClip | null {
  const video = timeline.tracks.find((track) => track.kind === 'video');
  return (video?.clips as EditableClip[] | undefined)?.find(
    (clip) => sec >= clip.timeline_start_sec - EPSILON && sec < clip.timeline_start_sec + clip.duration_sec - EPSILON,
  ) ?? null;
}

const sourceRate = (clip: EditableClip) => (clip.source_out_sec - clip.source_in_sec) / clip.duration_sec;

/**
 * Lays `videos` end to end and carries every line and subtitle with the frames
 * it was playing over. `successors` names the clips that now hold an old clip's
 * footage; an empty list means the footage was removed.
 */
function ripple(
  before: EditableTimeline,
  next: EditableTimeline,
  videos: EditableClip[],
  successors: (oldId: string) => string[] = (id) => [id],
): EditableTimeline {
  let cursor = 0;
  for (const clip of videos) {
    clip.timeline_start_sec = round(cursor);
    cursor += clip.duration_sec;
    normalizeFades(clip);
  }
  requireTrack(next, 'video').clips = videos;
  const total = round(cursor);
  const byId = new Map(videos.map((clip) => [clip.clip_id, clip]));

  /** New [start, end] of a span, or null when its footage is gone. */
  function carry(start: number, end: number): { start: number; end: number; cut: number } | null {
    const owner = videoClipAt(before, start);
    if (!owner) return start < total ? { start, end: Math.min(end, total), cut: 0 } : null;
    const rate = sourceRate(owner);
    const from = owner.source_in_sec + (start - owner.timeline_start_sec) * rate;
    const to = owner.source_in_sec + (end - owner.timeline_start_sec) * rate;
    for (const id of successors(owner.clip_id)) {
      const clip = byId.get(id);
      if (!clip) continue;
      const head = Math.max(from, clip.source_in_sec);
      const newRate = sourceRate(clip);
      if (from >= clip.source_out_sec - EPSILON || (to - head) / newRate <= MIN_PIECE_SEC) continue;
      const newStart = clip.timeline_start_sec + (head - clip.source_in_sec) / newRate;
      const newEnd = Math.min(
        clip.timeline_start_sec + clip.duration_sec,
        clip.timeline_start_sec + (to - clip.source_in_sec) / newRate,
      );
      if (newEnd - newStart <= MIN_PIECE_SEC) continue;
      return { start: round(newStart), end: round(newEnd), cut: (head - from) / newRate };
    }
    return null;
  }

  for (const kind of PICTURE_BOUND) {
    const track = requireTrack(next, kind);
    track.clips = (track.clips ?? []).flatMap((clip) => {
      const span = carry(clip.timeline_start_sec, clip.timeline_start_sec + clip.duration_sec);
      if (!span) return [];
      const rate = sourceRate(clip);
      const sourceIn = clip.source_in_sec + span.cut * rate;
      const duration = round(span.end - span.start);
      return [{
        ...clip,
        timeline_start_sec: span.start,
        duration_sec: duration,
        source_in_sec: round(sourceIn),
        source_out_sec: round(sourceIn + duration * rate),
      }];
    });
  }
  const subtitle = requireTrack(next, 'subtitle');
  subtitle.cues = (subtitle.cues ?? []).flatMap((cue) => {
    const span = carry(cue.start_sec, cue.end_sec);
    return span ? [{ ...cue, start_sec: span.start, end_sec: span.end }] : [];
  });

  const music = requireTrack(next, 'music');
  const bed = (music.clips ?? []).filter((clip) => clip.clip_id.startsWith(BED_PREFIX));
  if (bed.length) {
    const first = bed[0]!;
    fillMusicBed(music, first.asset_ref, Math.max(...bed.map((clip) => clip.source_out_sec)), first.gain ?? 1, total);
  }
  return normalizeTimeline(next);
}

function videoEdit(timeline: EdlTimeline): { before: EditableTimeline; next: EditableTimeline; videos: EditableClip[] } {
  const before = normalizeTimeline(timeline);
  const next = cloneTimeline(before);
  return { before, next, videos: mutableTrack(next, 'video').clips! };
}

export function reorderVideo(timeline: EdlTimeline, clipId: string, newIndex: number): EditableTimeline {
  const { before, next, videos } = videoEdit(timeline);
  const oldIndex = videos.findIndex((clip) => clip.clip_id === clipId);
  if (oldIndex < 0) throw new Error(`video clip ${clipId} not found`);
  if (!Number.isInteger(newIndex) || newIndex < 0 || newIndex >= videos.length) {
    throw new Error(`video clip index ${newIndex} out of range`);
  }
  videos.splice(newIndex, 0, ...videos.splice(oldIndex, 1));
  return ripple(before, next, videos);
}

/** Change a clip's in and out points. `sourceDurationSec` caps the out point. */
export function trimClip(
  timeline: EdlTimeline,
  kind: EdlTrackKind,
  clipId: string,
  trim: ClipTrim,
  sourceDurationSec?: number,
): EditableTimeline {
  if (kind === 'subtitle') throw new Error('subtitle track has no clips to trim');
  const { before, next, videos } = videoEdit(timeline);
  const clip = requireClip(mutableTrack(next, kind), clipId);
  const knownEnd = sourceDurationSec && sourceDurationSec > 0 ? sourceDurationSec : Number.POSITIVE_INFINITY;
  const sourceIn = clamp(trim.source_in_sec ?? clip.source_in_sec, 0, knownEnd);
  const sourceOut = clamp(trim.source_out_sec ?? clip.source_out_sec, 0, knownEnd);
  if (!(sourceOut > sourceIn + MIN_PIECE_SEC)) throw new Error(`trim leaves ${clipId} empty`);
  const rate = sourceRate(clip);
  clip.source_in_sec = round(sourceIn);
  clip.source_out_sec = round(sourceOut);
  clip.duration_sec = round((sourceOut - sourceIn) / rate);
  if (kind === 'video') return ripple(before, next, videos);
  normalizeFades(clip);
  return normalizeTimeline(next);
}

/** Split at an episode-clock position. */
export function splitClip(
  timeline: EdlTimeline,
  kind: EdlTrackKind,
  clipId: string,
  timelineSec: number,
): EditableTimeline {
  if (kind === 'subtitle') throw new Error('subtitle track has no clips to split');
  const { before, next, videos } = videoEdit(timeline);
  const clips = mutableTrack(next, kind).clips!;
  const index = clips.findIndex((clip) => clip.clip_id === clipId);
  if (index < 0) throw new Error(`${kind} clip ${clipId} not found`);
  const left = clips[index]!;
  finite(timelineSec, 'split position');
  const leftDuration = timelineSec - left.timeline_start_sec;
  const rightDuration = left.duration_sec - leftDuration;
  if (!(leftDuration > MIN_PIECE_SEC && rightDuration > MIN_PIECE_SEC)) {
    throw new Error(`split position ${timelineSec} is outside clip ${clipId}`);
  }
  const right = cloneTimeline(left);
  const sourceSplit = round(left.source_in_sec + leftDuration * sourceRate(left));
  left.source_out_sec = sourceSplit;
  left.duration_sec = round(leftDuration);
  left.fade_out_sec = 0;
  right.clip_id = nextTimelineId(next, `${clipId}_split`);
  right.source_in_sec = sourceSplit;
  right.timeline_start_sec = round(timelineSec);
  right.duration_sec = round(rightDuration);
  right.fade_in_sec = 0;
  clips.splice(index + 1, 0, right);
  if (kind !== 'video') return normalizeTimeline(next);
  return ripple(before, next, videos, (id) => (id === clipId ? [clipId, right.clip_id] : [id]));
}

/** Removing picture also removes the lines and subtitles spoken over it. */
export function removeClip(timeline: EdlTimeline, kind: EdlTrackKind, clipId: string): EditableTimeline {
  if (kind === 'subtitle') throw new Error('use removeCue for subtitle cues');
  const { before, next, videos } = videoEdit(timeline);
  const clips = mutableTrack(next, kind).clips!;
  const index = clips.findIndex((clip) => clip.clip_id === clipId);
  if (index < 0) throw new Error(`${kind} clip ${clipId} not found`);
  if (kind === 'video' && clips.length === 1) throw new Error('cannot remove the last video clip');
  clips.splice(index, 1);
  return kind === 'video' ? ripple(before, next, videos) : normalizeTimeline(next);
}

export function addClip(timeline: EdlTimeline, kind: EdlTrackKind, clip: EditableClip): EditableTimeline {
  if (kind === 'subtitle' || kind === 'video') throw new Error('addClip requires an audio track');
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = mutableTrack(next, kind);
  if (allIds(next).has(clip.clip_id)) throw new Error(`duplicate EDL id ${clip.clip_id}`);
  (track.clips ??= []).push(cloneTimeline(clip));
  return normalizeTimeline(next);
}

export function moveAudioClip(
  timeline: EdlTimeline,
  kind: EdlTrackKind,
  clipId: string,
  timelineStartSec: number,
): EditableTimeline {
  if (kind === 'video' || kind === 'subtitle') throw new Error('moveAudioClip requires an audio track');
  const next = cloneTimeline(timeline) as EditableTimeline;
  const clip = requireClip(mutableTrack(next, kind), clipId);
  finite(timelineStartSec, 'timeline position');
  clip.timeline_start_sec = round(clamp(timelineStartSec, 0, Math.max(0, timelineDuration(next) - clip.duration_sec)));
  return normalizeTimeline(next);
}

export function updateClipAudio(
  timeline: EdlTimeline,
  kind: EdlTrackKind,
  clipId: string,
  patch: ClipAudioPatch,
): EditableTimeline {
  if (kind === 'subtitle') throw new Error('subtitle track has no clip audio');
  const next = cloneTimeline(timeline) as EditableTimeline;
  const clip = requireClip(mutableTrack(next, kind), clipId);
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

/** A muted subtitle track is exported as a file but not burned into the picture. */
export function setTrackMuted(timeline: EdlTimeline, kind: EdlTrackKind, muted: boolean): EditableTimeline {
  const next = cloneTimeline(timeline) as EditableTimeline;
  mutableTrack(next, kind).muted = muted;
  return normalizeTimeline(next);
}

export function updateCue(timeline: EdlTimeline, cueId: string, patch: CuePatch): EditableTimeline {
  const next = cloneTimeline(timeline) as EditableTimeline;
  const cue = mutableTrack(next, 'subtitle').cues!.find((item) => item.cue_id === cueId);
  if (!cue) throw new Error(`subtitle cue ${cueId} not found`);
  Object.assign(cue, patch);
  return normalizeTimeline(next);
}

export function upsertCue(timeline: EdlTimeline, cue: EditableCue): EditableTimeline {
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = mutableTrack(next, 'subtitle');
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
  const track = mutableTrack(next, 'subtitle');
  const index = (track.cues ?? []).findIndex((cue) => cue.cue_id === cueId);
  if (index < 0) throw new Error(`subtitle cue ${cueId} not found`);
  track.cues!.splice(index, 1);
  return normalizeTimeline(next);
}

// Mirrors `lay_music_bed` in the server's timeline builder.
function fillMusicBed(track: EditableTrack, assetId: string, assetSec: number, gain: number, total: number): void {
  const clips: EditableClip[] = [];
  for (let start = 0; assetSec > MIN_PIECE_SEC && start + MIN_PIECE_SEC < total; start += assetSec) {
    const length = round(Math.min(assetSec, total - start));
    const last = start + length + MIN_PIECE_SEC >= total;
    clips.push({
      clip_id: `${BED_PREFIX}${clips.length + 1}`,
      asset_ref: assetId,
      source_in_sec: 0,
      source_out_sec: length,
      timeline_start_sec: round(start),
      duration_sec: length,
      gain,
      fade_in_sec: 0,
      fade_out_sec: last ? Math.min(BED_FADE_SEC, length) : 0,
    });
  }
  track.clips = clips;
}

/** Loop one asset under the whole picture. An empty `assetId` clears the music. */
export function layMusicBed(timeline: EdlTimeline, assetId: string, assetSec: number, gain: number): EditableTimeline {
  const next = cloneTimeline(timeline) as EditableTimeline;
  const track = mutableTrack(next, 'music');
  if (!assetId) track.clips = [];
  else {
    if (!(assetSec > MIN_PIECE_SEC)) throw new Error('background music needs a known duration');
    fillMusicBed(track, assetId, assetSec, gain, timelineDuration(next));
  }
  return normalizeTimeline(next);
}
