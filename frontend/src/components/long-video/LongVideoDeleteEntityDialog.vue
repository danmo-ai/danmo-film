<template>
  <DqDialog :open="open" :title="title" width="min(460px, 92vw)" variant="solid" @update:open="onOpenChange">
    <div class="lv-delete-entity">
      <p>{{ copy('此条目会从当前剧移除，并移到历史备份目录；不会硬删除文件。', 'This item leaves the series and is moved to the history backup folder; files are not hard-deleted.') }}</p>
      <p class="lv-delete-entity__target"><span>{{ kindLabel }}</span><strong>{{ name }}</strong></p>
      <p class="lv-delete-entity__hint">{{ copy('请输入名称以确认删除：', 'Type the name to confirm deletion:') }}</p>
      <DqInput
        :model-value="typed"
        :placeholder="name"
        :disabled="busy"
        autofocus
        @update:model-value="typed = $event"
        @keydown.enter="confirm"
      />
      <p class="lv-delete-entity__error" v-if="typed && !matched">{{ copy('名称不一致', 'Name does not match') }}</p>
    </div>
    <footer class="lv-delete-entity__actions">
      <DqButton :disabled="busy" @click="emit('cancel')">{{ copy('取消', 'Cancel') }}</DqButton>
      <DqButton type="primary" :loading="busy" :disabled="!matched" @click="confirm">{{ copy('删除并备份', 'Delete and back up') }}</DqButton>
    </footer>
  </DqDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';

const props = withDefaults(defineProps<{
  open: boolean;
  title?: string;
  name: string;
  kindLabel: string;
  busy?: boolean;
}>(), { title: '', busy: false });

const emit = defineEmits<{
  (e: 'confirm', name: string): void;
  (e: 'cancel'): void;
}>();

const { locale } = useI18n();
const copy = (zh: string, en: string) => locale.value.startsWith('zh') ? zh : en;
const typed = ref('');
const matched = computed(() => Boolean(props.name.trim()) && typed.value.trim() === props.name.trim());

watch(() => props.open, (open) => {
  if (open) typed.value = '';
});

function onOpenChange(value: boolean) {
  if (!value) emit('cancel');
}
function confirm() {
  if (!matched.value || props.busy) return;
  emit('confirm', typed.value.trim());
}
</script>

<style scoped>
.lv-delete-entity { display: flex; flex-direction: column; gap: 12px; color: var(--dq-label-primary); font-size: var(--film-text-sm); line-height: 1.6; }
.lv-delete-entity p { margin: 0; color: var(--dq-label-secondary); }
.lv-delete-entity__target { display: flex; align-items: center; gap: 8px; padding: 10px 12px; border: 1px solid var(--line); border-radius: var(--film-radius-md); background: var(--dq-fill-muted-surface); }
.lv-delete-entity__target span { color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
.lv-delete-entity__target strong { color: var(--ink); font-weight: 600; }
.lv-delete-entity__hint { color: var(--dq-label-tertiary) !important; font-size: var(--film-text-xs); }
.lv-delete-entity__error { color: var(--dq-danger) !important; font-size: var(--film-text-xs); }
.lv-delete-entity__actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 18px; }
</style>
