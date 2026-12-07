import { onUnmounted, ref, watch, type Ref } from 'vue';
import type { LongVideoEpisodeState } from '@/types';

export type LongVideoAutoSaveStatus = 'idle' | 'pending' | 'saving' | 'saved' | 'error';

const DEBOUNCE_MS = 2000;

export function useLongVideoAutoSave(options: {
  episode: Ref<LongVideoEpisodeState | null>;
  suppress: Ref<number>;
  hasPersistableContent: (lv: LongVideoEpisodeState) => boolean;
  save: (opts: { silent: boolean }) => Promise<boolean>;
}) {
  const status = ref<LongVideoAutoSaveStatus>('idle');
  let timer: ReturnType<typeof setTimeout> | null = null;
  let chain: Promise<void> = Promise.resolve();

  function canAutoSave(lv: LongVideoEpisodeState | null): lv is LongVideoEpisodeState {
    if (!lv || options.suppress.value > 0) return false;
    return Boolean(lv.episode_id) || options.hasPersistableContent(lv);
  }

  function cancelPending() {
    if (timer) {
      clearTimeout(timer);
      timer = null;
    }
    if (status.value === 'pending') {
      status.value = 'idle';
    }
  }

  function scheduleSave() {
    cancelPending();
    if (!canAutoSave(options.episode.value)) {
      return;
    }
    status.value = 'pending';
    timer = setTimeout(() => {
      timer = null;
      chain = chain.then(async () => {
        const lv = options.episode.value;
        if (!canAutoSave(lv)) return;
        status.value = 'saving';
        let ok = await options.save({ silent: true });
        // One quiet retry for transient API blips (e.g. backend restart).
        if (!ok) {
          await new Promise((r) => setTimeout(r, 600));
          if (!canAutoSave(options.episode.value)) return;
          ok = await options.save({ silent: true });
        }
        status.value = ok ? 'saved' : 'error';
      });
    }, DEBOUNCE_MS);
  }

  /** Cancel debounce and await in-flight / immediate save for the current episode. */
  async function flush(): Promise<boolean> {
    cancelPending();
    if (!canAutoSave(options.episode.value)) {
      await chain;
      return true;
    }
    status.value = 'saving';
    const run = chain.then(async () => {
      const lv = options.episode.value;
      if (!canAutoSave(lv)) return true;
      const ok = await options.save({ silent: true });
      status.value = ok ? 'saved' : 'error';
      return ok;
    });
    chain = run.then(() => undefined);
    return run;
  }

  watch(
    () => options.episode.value,
    () => scheduleSave(),
    { deep: true },
  );

  onUnmounted(() => cancelPending());

  return { status, cancelPending, flush };
}
