import type { LongVideoProp, LongVideoSeriesState } from '@/types';

/** Props owned by the episode (not yet promoted to the series registry). */
export function episodeOwnedProps(props: LongVideoProp[] | undefined): LongVideoProp[] {
  return (props ?? []).filter((prop) => prop.scope !== 'series');
}

/** Props promoted to the episode, usable by every episode in the series. */
export function seriesOwnedProps(props: LongVideoProp[] | undefined): LongVideoProp[] {
  return (props ?? []).filter((prop) => prop.scope === 'series');
}

/**
 * Merge parsed registry props with stored episode and series props.
 * Stored props win over the immutable parse result, and a series prop wins over
 * an episode copy of the same id, so promoting never leaves two versions.
 */
export function resolveEffectiveProps(
  registryProps: LongVideoProp[] | undefined,
  episodeProps: LongVideoProp[] | undefined,
  seriesProps: LongVideoProp[] | undefined,
): LongVideoProp[] {
  const parsed = (registryProps ?? []).map((row) => ({
    ...row,
    scope: row.scope === 'series' ? 'series' : 'episode',
  } as LongVideoProp));
  const stored = [
    ...episodeOwnedProps(episodeProps),
    ...seriesOwnedProps(seriesProps),
  ];
  const byId = new Map<string, LongVideoProp>();
  for (const prop of parsed) byId.set(prop.id, prop);
  for (const prop of stored) {
    const base = byId.get(prop.id);
    if (!base) {
      byId.set(prop.id, prop);
      continue;
    }
    // Keep parsed facts the stored copy does not own (scene ids from the script)
    // while the stored description / image / scope win.
    if (prop.scope === 'series' || base.scope !== 'series') byId.set(prop.id, { ...base, ...prop });
  }
  return [...byId.values()];
}

/**
 * Upgrade an episode prop to a episode prop. The series copy keeps appearance,
 * optional image, holder and parsed scene usage; the episode copy is dropped so
 * the asset is owned in exactly one place.
 */
export function promotePropToSeries(
  series: LongVideoSeriesState,
  prop: LongVideoProp,
): LongVideoSeriesState {
  const promoted: LongVideoProp = { ...prop, scope: 'series' };
  const list = [...(series.props ?? [])];
  const index = list.findIndex((row) => row.id === prop.id);
  if (index >= 0) list[index] = { ...list[index], ...promoted };
  else list.push(promoted);
  return { ...series, props: list };
}

/**
 * Drop a prop back to episode ownership. Episodes keep their own copies; the
 * episode registry loses the asset so later edits cannot silently diverge.
 */
export function demotePropFromSeries(
  series: LongVideoSeriesState,
  propId: string,
): LongVideoSeriesState {
  return {
    ...series,
    props: (series.props ?? []).filter((row) => row.id !== propId),
  };
}
