/**
 * Run: npx tsx frontend/src/utils/longVideoEpisodeCast.unit.ts
 */
import {
  clearEpisodeLooksForSeriesRef,
  materializeEpisodeCast,
  persistEpisodeCastEdits,
  promoteCastCharacterToSeries,
  promoteCastLookToSeries,
} from './longVideoEpisodeCast';
import { defaultSeriesState } from './longVideoSeries';
import type { EpisodeCastMember, LongVideoCharacter } from '@/types';

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg);
}

const seriesChars: LongVideoCharacter[] = [
  {
    id: 'c1',
    name: '林婉',
    default_look_id: 'l1',
    looks: [{ id: 'l1', label: '日常', body: '黑发白裙', wardrobe_ref_asset_id: 'fas_base' }],
    visual_identity: '瓜子脸',
  },
];

const episodeOwned: LongVideoCharacter = {
  id: 'c_ep',
  name: '路人',
  default_look_id: 'le1',
  looks: [{ id: 'le1', label: '默认', body: '灰衣' }],
};

const cast: EpisodeCastMember[] = [
  {
    character_id: 'c1',
    source: 'series',
    episode_looks: [{ id: 'l_ep', label: '铠甲', body: '铁甲' }],
    default_look_id: 'l_ep',
  },
  { character_id: 'c_ep', source: 'episode', default_look_id: 'le1' },
];

const effective = materializeEpisodeCast(cast, [episodeOwned], seriesChars);
assert(effective.length === 2, 'two effective chars');
const seriesEff = effective.find((c) => c.id === 'c1')!;
assert(seriesEff.source === 'series', 'series source');
assert(seriesEff.series_look_ids.includes('l1'), 'series look ids');
assert(seriesEff.looks.some((lk) => lk.id === 'l_ep'), 'episode look merged');
assert(seriesEff.default_look_id === 'l_ep', 'episode default look');
assert(seriesEff.visual_identity === '瓜子脸', 'identity from series master');
assert(effective.find((c) => c.id === 'c_ep')?.source === 'episode', 'episode owned source');

const persisted = persistEpisodeCastEdits(effective, cast, seriesChars);
assert(persisted.cast.find((m) => m.character_id === 'c1')?.source === 'series', 'persist keeps series');
assert(
  (persisted.cast.find((m) => m.character_id === 'c1')?.episode_looks ?? []).some((lk) => lk.id === 'l_ep'),
  'persist keeps episode looks',
);
assert(persisted.characters.some((c) => c.id === 'c_ep'), 'persist episode body');
assert(!persisted.characters.some((c) => c.id === 'c1'), 'series body not on episode');

const series = defaultSeriesState({ characters: seriesChars });
const promoted = promoteCastCharacterToSeries(
  series,
  effective.find((c) => c.id === 'c_ep')!,
  cast,
  [episodeOwned],
);
assert(promoted.series.characters!.some((c) => c.id === 'c_ep'), 'promote writes series');
assert(promoted.cast.find((m) => m.character_id === 'c_ep')?.source === 'series', 'promote becomes series ref');
assert(!promoted.characters.some((c) => c.id === 'c_ep'), 'promote removes episode body');

const lookPromoted = promoteCastLookToSeries(
  series,
  'c1',
  { id: 'l_ep', label: '铠甲', body: '铁甲' },
  cast,
);
assert(lookPromoted.series.characters![0].looks.some((lk) => lk.id === 'l_ep'), 'look on series');
assert(
  !(lookPromoted.cast.find((m) => m.character_id === 'c1')?.episode_looks ?? []).some((lk) => lk.id === 'l_ep'),
  'look removed from episode cast',
);

const cleared = clearEpisodeLooksForSeriesRef(cast, 'c1');
assert(!(cleared.find((m) => m.character_id === 'c1')?.episode_looks?.length), 'clear episode looks');

// Stale episode_looks that collide with series look ids must not duplicate cards.
{
  const dupCast: EpisodeCastMember[] = [
    {
      character_id: 'c1',
      source: 'series',
      episode_looks: [{ id: 'l1', label: '幽灵', body: '应被丢掉' }],
    },
  ];
  const deduped = materializeEpisodeCast(dupCast, [], seriesChars);
  assert(deduped[0].looks.length === 1, 'dedupe colliding episode look');
  assert(deduped[0].looks[0].label === '日常', 'series look wins');
  assert(deduped[0].series_look_ids.length === 1, 'one series look id');
}

console.log('longVideoEpisodeCast.unit: ok');
