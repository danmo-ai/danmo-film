/**
 * Run: npx tsx frontend/src/utils/longVideoSeries.unit.ts
 */
import {
  defaultSeason,
  defaultSeriesState,
  effectiveEpisodeRoster,
  groupEpisodesBySeason,
  nextSeasonNumber,
  normalizeSeasons,
  workspaceRosterRevisions,
} from './longVideoSeries';
import {
  materializeEpisodeCast,
  persistEpisodeCastEdits,
  promoteCastCharacterToSeries,
  promoteCastLookToSeries,
} from './longVideoEpisodeCast';
import type { EpisodeCastMember, LongVideoCharacter, LongVideoSeriesEpisodeSummary } from '@/types';

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg);
}

const baseChars: LongVideoCharacter[] = [
  {
    id: 'c1',
    name: '林婉',
    default_look_id: 'l1',
    looks: [
      {
        id: 'l1',
        label: '日常',
        body: '黑发白裙',
        wardrobe_ref_asset_id: 'fas_base',
      },
    ],
  },
];

const series = defaultSeriesState({ characters: baseChars, scenes: [] });

const castWithEpLook: EpisodeCastMember[] = [
  {
    character_id: 'c1',
    source: 'series',
    episode_looks: [{ id: 'l_ep', label: '受伤', body: '绷带' }],
    default_look_id: 'l_ep',
  },
];

const inherited = materializeEpisodeCast(
  [{ character_id: 'c1', source: 'series' }],
  [],
  baseChars,
);
assert(inherited[0].looks[0].wardrobe_ref_asset_id === 'fas_base', 'inherit wardrobe ref');
assert(inherited[0].name === '林婉', 'inherit name');
assert(inherited[0].source === 'series', 'series source');
assert(inherited[0].series_look_ids.includes('l1'), 'series look ids');

const withEpLook = materializeEpisodeCast(castWithEpLook, [], baseChars);
assert(withEpLook[0].looks.length === 2, 'episode look merged');
assert(withEpLook[0].looks.some((lk) => lk.id === 'l_ep' && lk.label === '受伤'), 'derived label');
assert(withEpLook[0].default_look_id === 'l_ep', 'episode default look');

const roster = effectiveEpisodeRoster(
  {
    series_id: 'lvs_1',
    characters: [],
    cast: castWithEpLook,
    scenes: [],
    scene_cast: [],
  },
  series,
);
assert(roster.characters[0].looks.length === 2, 'effective uses series+episode looks');

const standalone = effectiveEpisodeRoster(
  { characters: baseChars, scenes: [] },
  null,
);
assert(standalone.characters[0].name === '林婉', 'standalone uses local roster');

const persisted = persistEpisodeCastEdits(withEpLook, castWithEpLook, baseChars);
assert(persisted.cast[0]?.source === 'series', 'persist series ref');
assert((persisted.cast[0]?.episode_looks ?? []).some((lk) => lk.id === 'l_ep'), 'persist episode look');
assert(persisted.characters.length === 0, 'no episode-owned body for series ref');

const rev = workspaceRosterRevisions({ series_id: 'lvs_1' }, { ...series, revision: 4 });
assert(rev.c1 === 4, 'workspace revisions follow the current series revision');

const lookPromoted = promoteCastLookToSeries(
  series,
  'c1',
  { id: 'l_ep', label: 'Ep look', body: 'red coat' },
  castWithEpLook,
);
assert(lookPromoted.series.characters![0].looks.some((lk) => lk.id === 'l_ep'), 'promote adds look to series master');
assert(series.characters![0].looks.length === 1, 'promote does not mutate input array in place');
assert(
  !(lookPromoted.cast.find((m) => m.character_id === 'c1')?.episode_looks ?? []).some((lk) => lk.id === 'l_ep'),
  'promote clears episode look from cast',
);

const epOnly: LongVideoCharacter = {
  id: 'c_ep',
  name: '本集路人',
  default_look_id: 'l_ep_only',
  looks: [{ id: 'l_ep_only', label: '默认', body: '灰衣' }],
};
const epCast: EpisodeCastMember[] = [
  { character_id: 'c1', source: 'series' },
  { character_id: 'c_ep', source: 'episode', default_look_id: 'l_ep_only' },
];
const withEpOnly = materializeEpisodeCast(epCast, [epOnly], baseChars);
assert(withEpOnly.some((c) => c.id === 'c_ep' && c.name === '本集路人'), 'materialize episode-owned char');
const toSeries = promoteCastCharacterToSeries(
  series,
  withEpOnly.find((c) => c.id === 'c_ep')!,
  epCast,
  [epOnly],
);
assert(toSeries.series.characters!.some((c) => c.id === 'c_ep'), 'promote writes entity into series');
assert(toSeries.cast.find((m) => m.character_id === 'c_ep')?.source === 'series', 'promote becomes series ref');
assert(!toSeries.characters.some((c) => c.id === 'c_ep'), 'promote clears episode body');

const seasons = normalizeSeasons(undefined);
assert(seasons.length === 1 && seasons[0].season_number === 1, 'default season 1');
assert(nextSeasonNumber(seasons) === 2, 'next season');
const withS2 = normalizeSeasons([...seasons, defaultSeason(2)]);
assert(withS2.map((s) => s.season_number).join(',') === '1,2', 'season order');

const epRows: LongVideoSeriesEpisodeSummary[] = [
  {
    series_id: 's1',
    episode_project_id: 'p1',
    season_number: 1,
    episode_number: 2,
    title: 'E2',
    shot_count: 0,
    keyframe_count: 0,
    segment_count: 0,
    has_final: false,
    created_at: '',
    updated_at: '',
  },
  {
    series_id: 's1',
    episode_project_id: 'p2',
    season_number: 1,
    episode_number: 1,
    title: 'E1',
    shot_count: 0,
    keyframe_count: 0,
    segment_count: 0,
    has_final: true,
    created_at: '',
    updated_at: '',
  },
  {
    series_id: 's1',
    episode_project_id: 'p3',
    season_number: 2,
    episode_number: 1,
    title: 'S2E1',
    shot_count: 0,
    keyframe_count: 0,
    segment_count: 0,
    has_final: false,
    created_at: '',
    updated_at: '',
  },
];
const groups = groupEpisodesBySeason(withS2, epRows);
assert(groups.length === 2, 'two season groups');
assert(groups[0].episodes.map((e) => e.episode_number).join(',') === '1,2', 'season1 ep order');
assert(groups[0].readyCount === 1, 'season1 ready count');
assert(groups[1].episodes[0].title === 'S2E1', 'season2 episode');

assert(defaultSeriesState({}).seasons?.length === 1, 'series state seeds seasons');

console.log('longVideoSeries.unit: ok');
