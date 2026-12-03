/**
 * Run: npx tsx frontend/src/utils/longVideoEpisodeScenes.unit.ts
 */
import {
  clearEpisodeLooksForSeriesSceneRef,
  materializeEpisodeScenes,
  persistEpisodeSceneEdits,
  promoteSceneLookToSeries,
  promoteSceneToSeries,
} from './longVideoEpisodeScenes';
import { defaultSeriesState } from './longVideoSeries';
import type { EpisodeSceneMember, LongVideoScene } from '@/types';

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg);
}

const seriesScenes: LongVideoScene[] = [
  {
    id: 's1',
    name: '客厅',
    default_look_id: 'm1',
    looks: [{ id: 'm1', label: '主视图', body: '暖色客厅', reference_asset_id: 'fas_s' }],
  },
];

const episodeOwned: LongVideoScene = {
  id: 's_ep',
  name: '本集巷口',
  default_look_id: 'e1',
  looks: [{ id: 'e1', label: '主视图', body: '夜巷' }],
};

const sceneCast: EpisodeSceneMember[] = [
  {
    scene_id: 's1',
    source: 'series',
    episode_looks: [{ id: 'v1', label: '雨夜', body: '湿漉漉' }],
    default_look_id: 'v1',
  },
  { scene_id: 's_ep', source: 'episode', default_look_id: 'e1' },
];

const effective = materializeEpisodeScenes(sceneCast, [episodeOwned], seriesScenes);
assert(effective.length === 2, 'two scenes');
const seriesEff = effective.find((s) => s.id === 's1')!;
assert(seriesEff.source === 'series', 'series source');
assert(seriesEff.series_look_ids.includes('m1'), 'series look ids');
assert(seriesEff.looks.some((lk) => lk.id === 'v1'), 'episode variant merged');

const persisted = persistEpisodeSceneEdits(effective, sceneCast, seriesScenes);
assert(persisted.scene_cast.find((m) => m.scene_id === 's1')?.source === 'series', 'persist series');
assert(persisted.scenes.some((s) => s.id === 's_ep'), 'persist episode body');

const series = defaultSeriesState({ scenes: seriesScenes });
const promoted = promoteSceneToSeries(
  series,
  effective.find((s) => s.id === 's_ep')!,
  sceneCast,
  [episodeOwned],
);
assert(promoted.series.scenes!.some((s) => s.id === 's_ep'), 'promote writes series');
assert(promoted.scene_cast.find((m) => m.scene_id === 's_ep')?.source === 'series', 'becomes series ref');

const lookPromoted = promoteSceneLookToSeries(
  series,
  's1',
  { id: 'v1', label: '雨夜', body: '湿漉漉' },
  sceneCast,
);
assert(lookPromoted.series.scenes![0].looks.some((lk) => lk.id === 'v1'), 'look on series');
assert(
  !(lookPromoted.scene_cast.find((m) => m.scene_id === 's1')?.episode_looks ?? []).some((lk) => lk.id === 'v1'),
  'cleared from episode cast',
);

const cleared = clearEpisodeLooksForSeriesSceneRef(sceneCast, 's1');
assert(!(cleared.find((m) => m.scene_id === 's1')?.episode_looks?.length), 'clear episode looks');

console.log('longVideoEpisodeScenes.unit: ok');
