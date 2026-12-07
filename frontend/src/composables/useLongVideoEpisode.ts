import { ref, watch } from 'vue';
import type { LongVideoEpisodeState, LongVideoSelection } from '@/types';
import { DQ_STORAGE, getItem, setItem } from '@/utils/storage';
import { defaultLongVideoEpisode } from '@/utils/longVideoEpisode';

const DEBOUNCE_MS = 400;
let persistTimer: ReturnType<typeof setTimeout> | null = null;

function loadFromStorage(): LongVideoEpisodeState | null {
  try {
    const raw = getItem(DQ_STORAGE.LONG_VIDEO_EPISODE);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as LongVideoEpisodeState;
    if (parsed) {
      return defaultLongVideoEpisode(parsed);
    }
  } catch {
    /* ignore */
  }
  return null;
}

function schedulePersist(state: LongVideoEpisodeState | null) {
  if (persistTimer) clearTimeout(persistTimer);
  persistTimer = setTimeout(() => {
    persistNow(state);
  }, DEBOUNCE_MS);
}

function persistNow(state: LongVideoEpisodeState | null) {
  if (persistTimer) {
    clearTimeout(persistTimer);
    persistTimer = null;
  }
  try {
    if (state) {
      setItem(DQ_STORAGE.LONG_VIDEO_EPISODE, JSON.stringify(state));
    }
  } catch {
    /* ignore */
  }
}

export function useLongVideoEpisode() {
  const episode = ref<LongVideoEpisodeState | null>(loadFromStorage());

  function setEpisode(next: LongVideoEpisodeState | null) {
    episode.value = next;
    schedulePersist(next);
  }

  function patchEpisode(patch: Partial<LongVideoEpisodeState>) {
    if (!episode.value) {
      setEpisode(defaultLongVideoEpisode(patch));
      return;
    }
    setEpisode({ ...episode.value, ...patch });
  }

  function setSelection(selection: LongVideoSelection) {
    patchEpisode({ selection });
  }

  function initEpisode(partial: Partial<LongVideoEpisodeState> = {}) {
    if (!episode.value) {
      setEpisode(defaultLongVideoEpisode(partial));
    }
  }

  watch(
    episode,
    (v) => schedulePersist(v),
    { deep: true },
  );

  return {
    episode,
    setEpisode,
    patchEpisode,
    setSelection,
    initEpisode,
    persistNow: () => persistNow(episode.value),
  };
}
