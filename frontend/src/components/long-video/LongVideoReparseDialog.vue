<template>
  <DqDialog :open="open" :title="zh ? '重新解析剧本' : 'Re-parse script'" width="520px" @update:open="$emit('update:open', $event)">
    <div class="lv-reparse">
      <p class="lv-reparse__lead">
        {{ zh
          ? '以编辑器里的当前正文重新生成制作方案与镜头（正文改过就用改后的）。镜头组、Take 会重新生成；资产库文件不会删除。'
          : 'Re-generates the plan and shots from the current editor text, including any edits. Shot groups and takes are rebuilt; library assets are kept.' }}
      </p>
      <label class="lv-reparse__check">
        <input v-model="preserveCharacters" type="checkbox" />
        <span>{{ zh ? '同时复用本集已有角色' : 'Also reuse this episode’s characters' }}</span>
      </label>
      <label class="lv-reparse__check">
        <input v-model="preserveScenes" type="checkbox" />
        <span>{{ zh ? '同时复用本集已有场景' : 'Also reuse this episode’s scenes' }}</span>
      </label>
      <label class="lv-reparse__check">
        <input v-model="preserveProps" type="checkbox" />
        <span>{{ zh ? '同时复用本集已有道具' : 'Also reuse this episode’s props' }}</span>
      </label>
      <p class="lv-reparse__note">
        {{ zh
          ? '全剧库中的角色/场景/道具始终参与引用。勾选 = 本集已有实体也作为候选；取消 = 本集实体全部重新生成。库文件不会删除，提升到全剧需在角色/场景面板手动操作。'
          : 'Checked: reference existing entities instead of duplicating them. Unchecked: treat everything as new. Nothing is deleted, and series promotion stays a manual action.' }}
      </p>      <p v-if="error" class="lv-reparse__error">{{ error }}</p>
      <div class="lv-reparse__actions">
        <DqButton size="sm" :disabled="busy" @click="$emit('update:open', false)">{{ zh ? '取消' : 'Cancel' }}</DqButton>
        <DqButton size="sm" type="primary" :loading="busy" @click="confirm">{{ zh ? '开始重新解析' : 'Start re-parse' }}</DqButton>
      </div>
    </div>
  </DqDialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';

const props = defineProps<{ open: boolean; busy?: boolean; error?: string }>();
const emit = defineEmits<{
  (e: 'update:open', value: boolean): void;
  (e: 'confirm', value: { preserveCharacters: boolean; preserveScenes: boolean; preserveProps: boolean }): void;
}>();
const { locale } = useI18n();
const zh = locale.value.startsWith('zh');
const preserveCharacters = ref(true);
const preserveScenes = ref(true);
const preserveProps = ref(true);

watch(() => props.open, (open) => {
  if (!open) return;
  preserveCharacters.value = true;
  preserveScenes.value = true;
  preserveProps.value = true;
});

function confirm() {
  emit('confirm', {
    preserveCharacters: preserveCharacters.value,
    preserveScenes: preserveScenes.value,
    preserveProps: preserveProps.value,
  });
}
</script>

<style scoped>
.lv-reparse { display: grid; gap: 10px; }
.lv-reparse__lead, .lv-reparse__hint, .lv-reparse__note { margin: 0; color: var(--dq-label-secondary); font-size: var(--film-text-sm); line-height: 1.6; }
.lv-reparse__check { display: flex; align-items: center; gap: 8px; font-size: var(--film-text-sm); cursor: pointer; }
.lv-reparse__check input { width: 16px; height: 16px; }
.lv-reparse__hint, .lv-reparse__note { color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
.lv-reparse__error { margin: 0; color: var(--dq-danger); font-size: var(--film-text-xs); }
.lv-reparse__actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 6px; }
</style>
