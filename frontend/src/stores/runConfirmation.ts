import { ref } from 'vue';
import { defineStore } from 'pinia';
import type { ScriptRunPreview } from '@/types';

export interface ScriptParseRunParameters {
  targetDurationSec: number;
  segmentDurationSec: number;
  targetDurationOptions: number[];
  segmentDurationOptions: number[];
  estimatedShotCount: number;
  estimatedTotalDurationSec: number;
  onChange: (patch: { targetDurationSec?: number; segmentDurationSec?: number }) => void;
}

export interface ProjectRunConfirmation {
  title: string;
  confirmLabel?: string;
  modelLabel?: string;
  lastError?: string;
  warning?: string;
  resumeStage?: string;
  running?: () => boolean;
  parseParameters?: ScriptParseRunParameters;
  previewRequest: (instruction: string) => Promise<ScriptRunPreview>;
  buildRequest: (instruction: string) => Record<string, unknown>;
  confirm: (instruction: string) => Promise<void> | void;
}

export const useRunConfirmationStore = defineStore('runConfirmation', () => {
  const pending = ref<ProjectRunConfirmation | null>(null);

  function open(request: ProjectRunConfirmation) {
    pending.value = request;
  }

  function close() {
    pending.value = null;
  }

  return { pending, open, close };
});
