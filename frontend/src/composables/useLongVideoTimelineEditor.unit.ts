import assert from 'node:assert/strict';
import { ref } from 'vue';
import { useLongVideoTimelineEditor, type TimelineProductionClient } from './useLongVideoTimelineEditor';
import type { EdlTimeline } from '@/utils/omniRequestCompile';

const serverTimeline: EdlTimeline = {
  timeline_id: 'tl_prod_ep1', production_ref: 'prod_ep1', fps: 24,
  width: 1280, height: 720, duration_sec: 2,
  tracks: [{ kind: 'video', order: 0, clips: [{
    clip_id: 'clip_1', asset_ref: 'fas_video', take_ref: 'take_1',
    source_in_sec: 0, source_out_sec: 2, timeline_start_sec: 0, duration_sec: 2,
  }] }],
};
const calls: string[] = [];
const client: TimelineProductionClient = {
  async getEdl() {
    calls.push('get');
    return {
      timeline: serverTimeline,
      timeline_ref: { kind: 'production.episode_timeline', artifact_id: 'timeline', hash: 'sha256:server' },
      timeline_ref_hash: 'sha256:server', render_status: 'rendered', render_dirty: false,
      final_review_invalid: false, final_review_ref: { hash: 'review' },
    };
  },
  async saveEdl() { throw new Error('unused'); },
  async compileEdl() { throw new Error('unused'); },
  async renderEpisode() { throw new Error('unused'); },
  async finalReview() { throw new Error('unused'); },
};
const editor = useLongVideoTimelineEditor(ref('ep1'), ref(1280), ref(720), { client });
await editor.load();
assert.equal(editor.timeline.value?.fps, 24, 'unwrap the server EpisodeTimelineStatus timeline');
assert.equal(editor.timeline.value?.tracks[0].kind, 'video');
assert.equal(editor.currentHash.value, 'sha256:server');
assert.equal(editor.status.value, 'final_approved');
assert.deepEqual(calls, ['get'], 'inline version metadata must not require a second status request');

const reviewRef = { kind: 'production.final_review', artifact_id: 'review', version: 'v1', hash: 'sha256:review' };
const reviewEditor = useLongVideoTimelineEditor(ref('ep1'), ref(1280), ref(720), {
  client: {
    ...client,
    async finalReview() { return { state: { final_review_ref: reviewRef } }; },
  },
});
await reviewEditor.load();
await reviewEditor.finalReview({ confirmed: true, approved_by: 'editor' });
assert.deepEqual(reviewEditor.finalReviewRef.value, reviewRef, 'keep the immutable server review ref, not a placeholder');
assert.equal(reviewEditor.status.value, 'final_approved');
editor.applyEdit((current) => ({ ...current, fps: 30 }));
assert.equal(editor.renderDirty.value, true);
editor.undo();
assert.equal(editor.renderDirty.value, false, 'undoing to the saved timeline keeps its render');
assert.equal(editor.status.value, 'final_approved');
console.log('useLongVideoTimelineEditor.unit: ok');
