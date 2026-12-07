/**
 * Run: npx tsx frontend/src/utils/omniRequestCompile.unit.ts
 */
import {
  buildOmniGroupPlans,
  capabilitySupports,
  classifyOmniReferences,
  parseOmniSemantic,
  validateOmniCapability,
  validateOmniRequest,
  type OmniCapability,
  type OmniShotInput,
  type OmniVideoRequest,
} from './omniRequestCompile';

function assert(cond: unknown, msg: string): asserts cond {
  if (!cond) throw new Error(msg);
}

const cap: OmniCapability = {
  model_id: 'wan3.0-omni',
  omni_multishot: true,
  reference_group: true,
  audio_driven: false,
  native_audio: true,
  reference_image: true,
  max_group_duration: 15,
  max_references: 4,
};

assert(parseOmniSemantic('omni_multishot') === 'omni_multishot', 'semantic parse');
let threw = false;
try { parseOmniSemantic('i2v'); } catch { threw = true; }
assert(threw, 'legacy i2v semantic must fail loud');

assert(capabilitySupports(cap, 'omni_multishot'), 'multishot supported');
assert(!capabilitySupports(cap, 'audio_driven'), 'audio_driven not supported');
assert(validateOmniCapability(cap) === null, 'valid capability');
assert(validateOmniCapability({ ...cap, omni_multishot: false, reference_group: false }) !== null, 'no semantic fails');

const shots: OmniShotInput[] = [
  { shot_ref: 'sh1', scene_ref: 'sc1', duration_sec: 4, continuity_key: 'sc1|a', reference_asset_refs: ['fas_a'] },
  { shot_ref: 'sh2', scene_ref: 'sc1', duration_sec: 5, continuity_key: 'sc1|a', reference_asset_refs: ['fas_a'] },
  { shot_ref: 'sh3', scene_ref: 'sc1', duration_sec: 8, continuity_key: 'sc1|a', reference_asset_refs: ['fas_a'] },
  { shot_ref: 'sh4', scene_ref: 'sc2', duration_sec: 3, continuity_key: 'sc2|b', reference_asset_refs: ['fas_b'] },
];
const groups = buildOmniGroupPlans(shots, cap);
assert(groups.length === 4, `every editorial shot stays atomic, got ${groups.length}`);
assert(groups.every((g, i) => g.shot_ids.length === 1 && g.shot_ids[0] === shots[i]!.shot_ref), 'one shot per group in source order');
assert(groups[3]!.scene_id === 'sc2', 'scene identity is preserved');

const singleCap: OmniCapability = { ...cap, omni_multishot: false };
const singleGroups = buildOmniGroupPlans(shots, singleCap);
assert(singleGroups.every((g) => g.shot_ids.length === 1), 'no multishot promise → single-shot groups');

const controlShots: OmniShotInput[] = [
  { shot_ref: 'c1', scene_ref: 'sc1', duration_sec: 4, continuity_key: 'k', control_mode: 'reference' },
  { shot_ref: 'c2', scene_ref: 'sc1', duration_sec: 4, continuity_key: 'k', control_mode: 'reference' },
  { shot_ref: 'c3', scene_ref: 'sc1', duration_sec: 4, continuity_key: 'k', control_mode: 'continue_tail' },
  { shot_ref: 'c4', scene_ref: 'sc1', duration_sec: 4, continuity_key: 'k', control_mode: 'continue_tail' },
  { shot_ref: 'c5', scene_ref: 'sc1', duration_sec: 4, continuity_key: 'k', control_mode: 'extend_tail' },
];
const controlGroups = buildOmniGroupPlans(controlShots, { ...cap, keyframed_shot: true, video_extend: true });
assert(controlGroups.length === 5, `all control shots stay atomic, got ${controlGroups.length}`);
assert(controlGroups[0]!.control_semantic === undefined, 'reference is not a controlled semantic');
assert(controlGroups[2]!.control_semantic === 'keyframed_shot', 'continue_tail maps to keyframed_shot');
assert(controlGroups[2]!.shot_ids.join(',') === 'c3', 'continue_tail shot identity');
assert(controlGroups[3]!.shot_ids.join(',') === 'c4', 'each pixel seam is its own group');
assert(controlGroups[4]!.control_semantic === 'video_extend', 'extend_tail maps to video_extend');

// Dialogue and narrative-critical cuts never share one generated take.
const seamShots: OmniShotInput[] = [
  { shot_ref: 's1', scene_ref: 'sc1', duration_sec: 4, continuity_key: 'k' },
  { shot_ref: 's2', scene_ref: 'sc1', duration_sec: 4, continuity_key: 'k', speaker_refs: ['char_a'] },
  { shot_ref: 's3', scene_ref: 'sc1', duration_sec: 4, continuity_key: 'k', speaker_refs: ['char_b'] },
  { shot_ref: 's4', scene_ref: 'sc1', duration_sec: 4, continuity_key: 'k', transition_in: { kind: 'match_cut' } },
  { shot_ref: 's5', scene_ref: 'sc1', duration_sec: 4, continuity_key: 'k' },
  { shot_ref: 's6', scene_ref: 'sc1', duration_sec: 4, continuity_key: 'k', transition_in: { kind: 'hard_cut', group_merge: 'forbid' } },
];
const seamGroups = buildOmniGroupPlans(seamShots, cap);
assert(
  seamGroups.map((g) => g.shot_ids.join('+')).join('|') === 's1|s2|s3|s4|s5|s6',
  `dialogue, match cuts and forbidden merges are all barriers, got ${seamGroups.map((g) => g.shot_ids.join('+')).join('|')}`,
);

const req: OmniVideoRequest = {
  group_manifest: 'sha256:abc',
  generation_semantic: 'omni_multishot',
  scene_prompt: '9s multi-shot scene',
  shot_specs: [{ shot_ref: 'sh1', start_sec: 0, end_sec: 9 }],
  references: [{ asset_ref: 'fas_a', kind: 'image', role: 'look' }],
  generate_audio: true,
  duration_sec: 9,
  model_profile: 'dashscope/wan3.0-omni',
  capability_snapshot: cap,
};
assert(validateOmniRequest(req) === null, 'valid omni request');
assert(validateOmniRequest({ ...req, duration_sec: 20 }) !== null, 'over max duration fails');
assert(validateOmniRequest({ ...req, generation_semantic: 'audio_driven' }) !== null, 'audio_driven needs track');
assert(validateOmniRequest({ ...req, generation_semantic: 'audio_driven', audio_track: { asset_ref: 'fas_tts', duration_sec: 9 } }) !== null, 'capability must declare audio_driven');
assert(validateOmniRequest({ ...req, model_profile: 'wan3.0-omni' }) !== null, 'bare model ref fails');
assert(validateOmniRequest({ ...req, shot_specs: [...req.shot_specs, { shot_ref: 'sh2', start_sec: 9, end_sec: 12 }] }) !== null, 'editorial multishot fails');
assert(validateOmniRequest({ ...req, generation_semantic: 'reference_group', references: [] }) !== null, 'reference_group without references fails');

const classified = classifyOmniReferences([
  { asset_ref: 'fas_look', kind: 'image', role: 'look' },
  { asset_ref: 'fas_loc', kind: 'image', role: 'location' },
  { asset_ref: 'fas_first', kind: 'image', role: 'start_frame' },
  { asset_ref: 'fas_last', kind: 'image', role: 'end_frame' },
  { asset_ref: 'fas_src', kind: 'video', role: 'source_video' },
  { asset_ref: 'fas_voice', kind: 'audio', role: 'voice' },
]);
assert(classified.plain.length === 3, 'look/location/voice stay plain references');
assert(classified.startFrame.length === 1 && classified.startFrame[0]!.asset_ref === 'fas_first', 'start_frame bucket');
assert(classified.endFrame.length === 1 && classified.endFrame[0]!.asset_ref === 'fas_last', 'end_frame bucket');
assert(classified.sourceVideo.length === 1 && classified.sourceVideo[0]!.asset_ref === 'fas_src', 'source_video bucket');
assert(classified.plain.every((r) => r.role !== 'start_frame' && r.role !== 'end_frame' && r.role !== 'source_video'), 'plain refs never impersonate frame conditions');
const emptyClassified = classifyOmniReferences(null);
assert(emptyClassified.plain.length === 0 && emptyClassified.startFrame.length === 0, 'null references → empty buckets');

console.log('omniRequestCompile.unit: ok');
