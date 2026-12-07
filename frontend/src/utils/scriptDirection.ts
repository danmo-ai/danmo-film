import { reactive } from 'vue';
import type { ScriptNormalizeResult } from '@/types';

// Per-episode direction choices shared between the script panel and the run
// request builders, without threading props through the whole workbench.
const state = reactive({
  profiles: {} as Record<string, string>,
  normalized: {} as Record<string, ScriptNormalizeResult>,
});

export function directorProfileFor(episodeId: string): string {
  return state.profiles[episodeId] ?? '';
}

export function setDirectorProfile(episodeId: string, profileId: string): void {
  if (!episodeId) return;
  state.profiles[episodeId] = profileId;
}

export function setNormalizedSource(episodeId: string, result: ScriptNormalizeResult): void {
  if (!episodeId) return;
  state.normalized[episodeId] = result;
}

export function normalizedSourceFor(episodeId: string): ScriptNormalizeResult | undefined {
  return state.normalized[episodeId];
}

// Scene hints are only valid while the script text still matches the normalized
// source. A manual edit drops them instead of silently mis-slicing the script.
export function sceneHintsFor(episodeId: string, currentScriptText: string) {
  const result = state.normalized[episodeId];
  if (!result?.scene_hints?.length) return undefined;
  if (result.script_text.trim() !== currentScriptText.trim()) return undefined;
  return result.scene_hints;
}