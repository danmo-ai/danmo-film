/**
 * Run: npx tsx frontend/src/utils/longVideoContinuity.unit.ts
 */
import { continuityIssues, crossEpisodeConsistencyReport } from './longVideoContinuity';
import { defaultSeriesState } from './longVideoSeries';
import type { LongVideoEpisodeState } from '@/types';

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg);
}

const series = defaultSeriesState({
  characters: [{ id: 'c1', name: 'A', default_look_id: 'l1', looks: [{ id: 'l1', label: 'd', body: '' }] }],
  relations: [{ from_id: 'c1', to_id: 'missing', label: 'friend' }],
  props: [{ id: 'prop_sword', name: 'Sword' }],
});

const ep: Pick<
  LongVideoEpisodeState,
  'episode_id' | 'episode_number' | 'characters' | 'cast' | 'scenes' | 'scene_cast' | 'series_id' | 'shots'
> = {
  episode_id: 'prj_1',
  episode_number: 2,
  series_id: 'lvs_1',
  characters: [],
  cast: [{ character_id: 'c1', source: 'series' }],
  scenes: [],
  scene_cast: [],
  shots: [
    {
      id: 's1',
      order: 0,
      visual_prompt: 'prop_sword gleams',
      motion_prompt: 'pan',
      segment_role: 'keyframe',
      start_frame_mode: 'keyframe',
    },
  ],
};

const issues = continuityIssues(series, {}, ep);
assert(issues.some((i) => i.code === 'relation_missing_endpoint'), 'relation endpoint');
assert(issues.some((i) => i.code === 'prop_missing_description'), 'prop without any appearance input');
assert(issues.some((i) => i.code === 'episode_missing_prev_summary'), 'prev summary');
// A described prop needs no image; an unbound image is never a continuity issue.
const described = continuityIssues(
  { ...series, props: [{ id: 'prop_sword', name: 'Sword', description: 'steel blade, chipped edge' }] },
  {},
  ep,
);
assert(!described.some((i) => i.code === 'prop_missing_description'), 'prop text replaces the image');
assert(!described.some((i) => i.code === 'prop_missing_reference' as never), 'images stay optional');

const report = crossEpisodeConsistencyReport(series, [
  { episode_id: 'e1', style_anchor: 'noir', series_id: 'lvs_1' },
  { episode_id: 'e2', style_anchor: 'bright', series_id: 'lvs_1' },
]);
assert(report.styleAnchorMismatch, 'style mismatch');

// Episode-only extras are valid; they must not be reported as missing from the
// series roster.
const extrasOnly = continuityIssues(
  defaultSeriesState({
    characters: [{ id: 'c1', name: 'A', default_look_id: 'l1', looks: [{ id: 'l1', label: 'd', body: '' }] }],
  }),
  {},
  {
    episode_id: 'ep_extras',
    episode_number: 1,
    series_id: 'lvs_1',
    characters: [
      { id: 'ext_mo', name: '报案老人', default_look_id: 'l1', looks: [{ id: 'l1', label: 'd', body: '' }] },
    ],
    cast: [
      { character_id: 'c1', source: 'series' },
      { character_id: 'ext_mo', source: 'episode' },
    ],
    scenes: [],
    scene_cast: [],
    shots: [],
  },
);
assert(extrasOnly.length === 0, 'episode-only extras are allowed');

console.log('longVideoContinuity.unit: ok');
