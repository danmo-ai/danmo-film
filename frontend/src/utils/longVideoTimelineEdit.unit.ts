/**
 * Run: npx tsx frontend/src/utils/longVideoTimelineEdit.unit.ts
 */
import assert from 'node:assert/strict';
import type { EdlTimeline, EdlTrack, EdlTrackKind } from './omniRequestCompile';
import {
  moveAudioClip,
  nextTimelineId,
  normalizeTimeline,
  recalculateDuration,
  removeClip,
  removeCue,
  reorderVideo,
  restoreClip,
  setTrackMuted,
  splitClip,
  trimClip,
  updateClipAudio,
  updateCue,
  upsertCue,
  type EditableClip,
  type EditableCue,
  type EditableTimeline,
} from './longVideoTimelineEdit';

function track(kind: EdlTrackKind, data: Partial<EdlTrack> = {}): EdlTrack {
  return { kind, order: 0, ...(kind === 'subtitle' ? { cues: [] } : { clips: [] }), ...data };
}

function timeline(): EditableTimeline {
  return normalizeTimeline({
    timeline_id: 'tl_prod_ep1',
    production_ref: 'prod_ep1',
    fps: 24,
    width: 1920,
    height: 1080,
    duration_sec: 999,
    tracks: [
      track('subtitle', {
        cues: [
          { cue_id: 'cue_a', start_sec: 0.25, end_sec: 2.5, text: 'A', lineage_refs: ['shot_a'] } as EditableCue,
          { cue_id: 'cue_b', start_sec: 5.5, end_sec: 7.5, text: 'B', lineage_refs: ['shot_b'] } as EditableCue,
        ],
      }),
      track('music', {
        clips: [{
          clip_id: 'music_01', asset_ref: 'fas_music', source_in_sec: 2,
          source_out_sec: 10, timeline_start_sec: 0, duration_sec: 8, gain: 0.6,
        }],
      }),
      track('dialogue', {
        clips: [
          {
            clip_id: 'dialogue_a', asset_ref: 'fas_tts_a', source_in_sec: 0,
            source_out_sec: 2.25, timeline_start_sec: 0.25, duration_sec: 2.25,
            lineage_refs: ['shot_a', 'line_a'],
          },
          {
            clip_id: 'dialogue_b', asset_ref: 'fas_tts_b', source_in_sec: 0,
            source_out_sec: 2, timeline_start_sec: 5.5, duration_sec: 2,
            lineage_refs: ['shot_b', 'line_b'],
          },
        ],
      }),
      track('video', {
        clips: [
          {
            clip_id: 'video_a', asset_ref: 'fas_video_a', take_ref: 'take_a',
            source_in_sec: 1, source_out_sec: 6, timeline_start_sec: 0,
            duration_sec: 5, native_audio: true, lineage_refs: ['shot_a'],
            fade_in_sec: 0.5, fade_out_sec: 0.5,
          } as EditableClip,
          {
            clip_id: 'video_b', asset_ref: 'fas_video_b', take_ref: 'take_b',
            source_in_sec: 0, source_out_sec: 5, timeline_start_sec: 5,
            duration_sec: 5, lineage_refs: ['shot_b'],
          },
        ],
      }),
      track('voiceover'),
      track('ambience'),
    ] as EditableTimeline['tracks'],
  } as EdlTimeline);
}

const base = timeline();
assert.equal(base.duration_sec, 10, 'duration comes from video end, not stale input');
assert.deepEqual(base.tracks.map((item) => item.kind), [
  'video', 'dialogue', 'voiceover', 'ambience', 'music', 'subtitle',
], 'canonical six tracks and order');
assert.ok(base.tracks.every((item, index) => item.order === index), 'track order recalculated');
assert.equal(recalculateDuration({ ...base, duration_sec: 1 }).duration_sec, 10);
assert.equal(nextTimelineId(base, 'video_a_split'), 'video_a_split_01');
assert.equal(nextTimelineId(base, 'video_a_split'), 'video_a_split_01', 'IDs deterministic');

const original = JSON.stringify(base);
const trimmed = trimClip(base, 'video', 'video_a', { source_in_sec: 3, source_out_sec: 999 }, 4);
const trimmedVideo = trimmed.tracks[0]!.clips![0]!;
assert.equal(trimmedVideo.source_in_sec, 3);
assert.equal(trimmedVideo.source_out_sec, 4, 'source out clamped to known duration');
assert.equal(trimmedVideo.duration_sec, 1, 'retains source/timeline playback rate');
assert.equal(trimmed.tracks[1]!.clips!.length, 1, 'excluded source interval loses linked dialogue');
assert.equal(trimmed.tracks[1]!.clips![0]!.clip_id, 'dialogue_b');
assert.equal(trimmed.tracks[5]!.cues!.length, 1, 'excluded source interval loses linked subtitles');
assert.equal(trimmed.tracks[5]!.cues![0]!.cue_id, 'cue_b');
assert.equal(JSON.stringify(base), original, 'all edits are immutable');

const videoSplit = splitClip(base, 'video', 'video_a', 2);
const videoHalves = videoSplit.tracks[0]!.clips!;
assert.equal(videoHalves.length, 3);
assert.equal(videoHalves[0]!.clip_id, 'video_a', 'left ID remains stable');
assert.equal(videoHalves[1]!.clip_id, 'video_a_split_01');
assert.equal(videoHalves[0]!.source_out_sec, 3);
assert.equal(videoHalves[1]!.source_in_sec, 3);
assert.equal(videoHalves[0]!.duration_sec, 2);
assert.equal(videoHalves[1]!.duration_sec, 3);
assert.deepEqual(videoHalves[0]!.lineage_refs, ['shot_a']);
assert.deepEqual(videoHalves[1]!.lineage_refs, ['shot_a']);
assert.equal(videoHalves[0]!.take_ref, 'take_a');
assert.equal(videoHalves[1]!.take_ref, 'take_a');
assert.equal((videoHalves[0] as EditableClip).fade_out_sec, 0);
assert.equal((videoHalves[1] as EditableClip).fade_in_sec, 0);

const audioSplit = splitClip(base, 'dialogue', 'dialogue_a', 1.25);
const audioHalves = audioSplit.tracks[1]!.clips!;
assert.equal(audioHalves.length, 3);
assert.equal(audioHalves[0]!.source_out_sec, 1);
assert.equal(audioHalves[1]!.source_in_sec, 1);
assert.equal(audioHalves[1]!.timeline_start_sec, 1.25);
assert.deepEqual(audioHalves[1]!.lineage_refs, ['shot_a', 'line_a']);

const reordered = reorderVideo(base, 'video_b', 0);
assert.deepEqual(reordered.tracks[0]!.clips!.map((clip) => clip.clip_id), ['video_b', 'video_a']);
assert.deepEqual(reordered.tracks[0]!.clips!.map((clip) => clip.timeline_start_sec), [0, 5]);
const movedDialogue = reordered.tracks[1]!.clips!;
assert.deepEqual(movedDialogue.map((clip) => [clip.clip_id, clip.timeline_start_sec]), [
  ['dialogue_b', 0.5], ['dialogue_a', 5.25],
], 'only linked dialogue moves with its video');
const movedCues = reordered.tracks[5]!.cues!;
assert.deepEqual(movedCues.map((cue) => [cue.cue_id, cue.start_sec, cue.end_sec]), [
  ['cue_b', 0.5, 2.5], ['cue_a', 5.25, 7.5],
], 'subtitle timing follows lineage and remains sorted');
assert.equal(reordered.tracks[4]!.clips![0]!.timeline_start_sec, 0, 'music bed is not implicitly rippled');

const removed = removeClip(base, 'video', 'video_a');
assert.equal(removed.tracks[0]!.clips!.length, 1);
assert.equal(removed.tracks[0]!.clips![0]!.timeline_start_sec, 5, 'delete preserves a timeline gap');
assert.equal(removed.tracks[1]!.clips!.length, 1);
assert.equal(removed.tracks[1]!.clips![0]!.clip_id, 'dialogue_b');
assert.equal(removed.tracks[5]!.cues!.length, 1);
assert.equal(removed.tracks[5]!.cues![0]!.cue_id, 'cue_b');
const removedOriginal = base.tracks[0]!.clips![0]!;
const restored = restoreClip(removed, 'video', removedOriginal);
assert.deepEqual(restored.tracks[0]!.clips!.map((clip) => clip.clip_id), ['video_a', 'video_b']);
assert.deepEqual(restored.tracks[0]!.clips![0]!.lineage_refs, ['shot_a']);

const movedAudio = moveAudioClip(base, 'dialogue', 'dialogue_b', 8);
assert.equal(movedAudio.tracks[1]!.clips![1]!.timeline_start_sec, 8);
assert.equal(movedAudio.tracks[1]!.clips![1]!.source_in_sec, 0);
assert.equal(movedAudio.tracks[1]!.clips![1]!.source_out_sec, 2);
assert.throws(() => moveAudioClip(base, 'video', 'video_a', 3), /audio track/);

const audioAdjusted = updateClipAudio(base, 'dialogue', 'dialogue_a', {
  gain: 0.25, fade_in_sec: 1, fade_out_sec: 2, muted: true,
});
const adjusted = audioAdjusted.tracks[1]!.clips![0] as EditableClip;
assert.equal(adjusted.gain, 0.25);
assert.equal(adjusted.fade_in_sec, 1);
assert.equal(adjusted.fade_out_sec, 1.25, 'fade sum clamped to duration');
assert.equal(adjusted.muted, true);
assert.equal(setTrackMuted(audioAdjusted, 'dialogue', true).tracks[1]!.muted, true);
assert.throws(() => setTrackMuted(base, 'video', true), /per clip/);
assert.throws(() => updateClipAudio(base, 'music', 'music_01', { native_audio: true }), /only valid on video/);

const cueEdited = updateCue(base, 'cue_a', { start_sec: 3, end_sec: 4, text: 'edited' });
const editedCue = cueEdited.tracks[5]!.cues!.find((cue) => cue.cue_id === 'cue_a')! as EditableCue;
assert.equal(editedCue.text, 'edited');
assert.equal(editedCue.start_sec, 3);
assert.deepEqual(editedCue.lineage_refs, ['shot_a']);
const cueAdded = upsertCue(cueEdited, {
  cue_id: 'cue_new', start_sec: 4, end_sec: 4.75, text: 'new',
});
assert.equal(cueAdded.tracks[5]!.cues!.length, 3);
assert.equal(removeCue(cueAdded, 'cue_new').tracks[5]!.cues!.length, 2);
assert.throws(() => updateCue(base, 'cue_a', { text: '   ' }), /empty text/);

const partial = normalizeTimeline({
  ...base,
  tracks: base.tracks.filter((item) => item.kind === 'video' || item.kind === 'subtitle'),
});
assert.equal(partial.tracks.length, 6, 'missing tracks are restored');
assert.equal(partial.sample_rate, 48000);
assert.equal(partial.loudness_target, -14);
assert.equal(JSON.stringify(base), original, 'test edits never mutate source');

console.log('longVideoTimelineEdit.unit: ok');
