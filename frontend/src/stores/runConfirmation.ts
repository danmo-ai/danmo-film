import { ref } from 'vue';
import { defineStore } from 'pinia';
import type { ScriptRunPreview } from '@/types';

export interface EpisodeRunConfirmation {
  title: string;
  confirmLabel?: string;
  modelLabel?: string;
  lastError?: string;
  warning?: string;
  resumeStage?: string;
  showInstruction?: boolean;
  running?: () => boolean;
  previewRequest: (instruction: string) => Promise<ScriptRunPreview>;
  buildRequest: (instruction: string) => Record<string, unknown>;
  confirm: (instruction: string) => Promise<void> | void;
}

export const useRunConfirmationStore = defineStore('runConfirmation', () => {
  const pending = ref<EpisodeRunConfirmation | null>(null);

  function open(request: EpisodeRunConfirmation) {
    pending.value = request;
  }

  function close() {
    pending.value = null;
  }

  return { pending, open, close };
});
