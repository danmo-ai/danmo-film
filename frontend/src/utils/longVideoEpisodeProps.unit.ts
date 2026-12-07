/**
 * Run: npx tsx frontend/src/utils/longVideoEpisodeProps.unit.ts
 */
import {
  demotePropFromSeries,
  episodeOwnedProps,
  promotePropToSeries,
  resolveEffectiveProps,
  seriesOwnedProps,
} from './longVideoEpisodeProps';
import { defaultSeriesState } from './longVideoSeries';
import type { LongVideoProp } from '@/types';

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg);
}

const registry: LongVideoProp[] = [
  { id: 'prop_sword', name: '佩剑', description: '三尺青锋', scene_ids: ['S001'] },
  { id: 'prop_token', name: '玉佩', description: '', scene_ids: ['S001', 'S002'] },
];
const episodeProps: LongVideoProp[] = [
  { id: 'prop_sword', name: '佩剑', description: '三尺青锋，剑格刻云纹', scope: 'episode' },
  { id: 'prop_added', name: '手札', description: '泛黄纸页', scope: 'episode' },
];
const seriesProps: LongVideoProp[] = [
  { id: 'prop_token', name: '玉佩', description: '青白玉，左下缺口', scope: 'series' },
];

const merged = resolveEffectiveProps(registry, episodeProps, seriesProps);
const sword = merged.find((prop) => prop.id === 'prop_sword');
const token = merged.find((prop) => prop.id === 'prop_token');
assert(sword?.description === '三尺青锋，剑格刻云纹', 'episode edit wins over the parse result');
assert(sword?.scene_ids?.[0] === 'S001', 'parsed scene usage survives an edit');
assert(token?.scope === 'series', 'the series copy owns a promoted prop');
assert(merged.filter((prop) => prop.id === 'prop_token').length === 1, 'promotion never duplicates a prop');
assert(merged.some((prop) => prop.id === 'prop_added'), 'manual episode props stay available');

assert(episodeOwnedProps(seriesProps).length === 0, 'promoted props leave the episode list');
assert(seriesOwnedProps(episodeProps).length === 0, 'episode props are not episode assets');

const series = defaultSeriesState({ props: [] });
const promoted = promotePropToSeries(series, episodeProps[0]);
assert(promoted.props?.length === 1 && promoted.props[0].scope === 'series', 'promotion marks episode ownership');
assert(series.props?.length === 0, 'promotion does not mutate the input series');
const again = promotePropToSeries(promoted, { ...episodeProps[0], description: '重铸剑格' });
assert(again.props?.length === 1 && again.props[0].description === '重铸剑格', 're-promotion updates in place');

const demoted = demotePropFromSeries(promoted, 'prop_sword');
assert((demoted.props ?? []).length === 0, 'demotion removes the episode asset');

console.log('longVideoEpisodeProps.unit: ok');
