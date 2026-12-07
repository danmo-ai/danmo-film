<template>
  <div class="lv-script-tools">
    <div class="lv-script-tools__row">
      <label class="lv-script-tools__profile">
        <span>{{ zh ? '导演风格' : 'Directing profile' }}</span>
        <DqSelect :model-value="profileId" size="sm" @update:model-value="onProfileChange">
          <DqOption v-for="p in profiles" :key="p.id" :label="`${p.label} / ${p.id}`" :value="p.id" />
        </DqSelect>
      </label>
      <input
        v-model="instruction"
        class="lv-script-tools__instruction"
        :disabled="disabled || running"
        :placeholder="zh ? '改写指令（留空则只做智能切场，绝不改动原文）' : 'Rewrite instruction (empty = scene split only, source untouched)'"
      />
      <DqButton size="sm" :loading="running" :disabled="disabled || !scriptText.trim()" @click="run">
        {{ zh ? '整理 / 切场剧本' : 'Normalize script' }}
      </DqButton>
    </div>
    <p v-if="activeProfile" class="lv-script-tools__hint">{{ activeProfile.prompt }}</p>

    <div v-if="result" class="lv-script-tools__result">
      <p class="lv-script-tools__summary">
        <template v-if="result.mode === 'none'">
          {{ zh ? '剧本已有标准场头，无需整理。' : 'The script already has scene headings; nothing to do.' }}
        </template>
        <template v-else-if="result.mode === 'split'">
          {{ zh ? `已按原文行号划分为 ${result.scene_hints?.length ?? 0} 场，原文一字未改。` : `Split into ${result.scene_hints?.length ?? 0} scenes by line reference; the source is unchanged.` }}
        </template>
        <template v-else>
          {{ zh ? '改写完成，请核对后应用。' : 'Rewrite finished; review before applying.' }}
        </template>
      </p>
      <ul v-if="result.changes?.length" class="lv-script-tools__list">
        <li v-for="(change, i) in result.changes" :key="i">{{ change }}</li>
      </ul>
      <ul v-if="result.dialogue_warnings?.length" class="lv-script-tools__list lv-script-tools__list--warn">
        <li v-for="(warning, i) in result.dialogue_warnings" :key="i">{{ warning }}</li>
      </ul>
      <ul v-if="result.open_questions?.length" class="lv-script-tools__list">
        <li v-for="(question, i) in result.open_questions" :key="i">{{ question }}</li>
      </ul>
      <div v-if="result.mode === 'rewrite'" class="lv-script-tools__actions">
        <DqButton size="sm" type="primary" @click="applyRewrite">
          {{ zh ? '应用改写结果' : 'Apply rewrite' }}
        </DqButton>
      </div>
    </div>
    <p v-if="error" class="lv-script-tools__error">{{ error }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { api } from '@/utils/api';
import { toast } from '@/utils/feedback';
import type { DirectorProfile, ScriptNormalizeResult } from '@/types';
import {
  directorProfileFor,
  setDirectorProfile,
  setNormalizedSource,
} from '@/utils/scriptDirection';

const props = defineProps<{
  episodeId?: string;
  scriptText: string;
  title?: string;
  disabled?: boolean;
}>();
const emit = defineEmits<{ (e: 'applied', scriptText: string): void }>();

const { locale } = useI18n();
const zh = locale.value.startsWith('zh');

const profiles = ref<DirectorProfile[]>([{ id: 'default', label: '短剧标准', prompt: '' }]);
const profileId = ref(props.episodeId ? directorProfileFor(props.episodeId) || 'default' : 'default');
const activeProfile = computed(() => profiles.value.find((p) => p.id === profileId.value));
const instruction = ref('');
const running = ref(false);
const error = ref('');
const result = ref<ScriptNormalizeResult | null>(null);

onMounted(async () => {
  try {
    const res = await api.gen.scriptParseDirectorProfiles();
    if (res.profiles?.length) profiles.value = res.profiles;
  } catch {
    // The fixed default preset keeps the control usable offline.
  }
});

watch(() => props.episodeId, (id) => {
  profileId.value = id ? directorProfileFor(id) || 'default' : 'default';
  result.value = null;
});

function onProfileChange(value: string | number | undefined) {
  profileId.value = String(value ?? 'default');
  if (props.episodeId) setDirectorProfile(props.episodeId, profileId.value);
}

async function run() {
  running.value = true;
  error.value = '';
  try {
    const res = await api.gen.scriptParseNormalize({
      script_text: props.scriptText,
      title: props.title,
      instruction: instruction.value.trim() || undefined,
    });
    result.value = res;
    // A split never changes the text, so its scene index applies immediately.
    if (res.mode !== 'rewrite' && props.episodeId) {
      setNormalizedSource(props.episodeId, res);
    }
    if (res.mode === 'split') {
      toast.success(zh ? `已划分为 ${res.scene_hints?.length ?? 0} 场，原文未改动` : 'Scene index applied; source unchanged');
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    running.value = false;
  }
}

function applyRewrite() {
  if (!result.value) return;
  if (props.episodeId) setNormalizedSource(props.episodeId, result.value);
  emit('applied', result.value.script_text);
  toast.success(zh ? '改写结果已应用到剧本' : 'Rewrite applied to the script');
}
</script>

<style scoped>
.lv-script-tools { display: grid; gap: 8px; margin-bottom: 10px; }
.lv-script-tools__row { display: grid; grid-template-columns: minmax(180px, 220px) 1fr auto; gap: 8px; align-items: end; }
.lv-script-tools__profile { display: grid; gap: 4px; color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.lv-script-tools__instruction { padding: 7px 9px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); background: var(--panel); color: var(--ink); font: inherit; }
.lv-script-tools__hint { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); line-height: 1.6; }
.lv-script-tools__result { padding: 8px 10px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); }
.lv-script-tools__summary { margin: 0 0 6px; font-size: var(--film-text-xs); }
.lv-script-tools__list { margin: 0 0 6px; padding-left: 18px; font-size: var(--film-text-2xs); line-height: 1.7; }
.lv-script-tools__list--warn { color: var(--dq-danger); }
.lv-script-tools__actions { display: flex; justify-content: flex-end; }
.lv-script-tools__error { margin: 0; color: var(--dq-danger); font-size: var(--film-text-xs); }
</style>