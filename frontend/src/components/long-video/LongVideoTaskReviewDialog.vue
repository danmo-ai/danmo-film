<template>
  <DqDialog
    :open="open"
    class="lv-task-review-dialog"
    :title="locale.startsWith('zh') ? '剧本制作方案确认' : 'Production blueprint review'"
    width="min(680px, 96vw)"
    destroy-on-close
    @update:open="onOpenChange"
  >
    <div class="lv-review">
      <header class="lv-review__head">
        <div>
          <h3>{{ item.episodeTitle }}</h3>
          <p class="muted">{{ $tl('reviewLead') }}</p>
        </div>
        <button
          v-if="showOpenEpisode"
          type="button"
          class="lv-review__episode"
          @click="emit('open-episode', item.episodeId)"
        >
          {{ $tl('openEpisode') }}
        </button>
      </header>

      <div class="lv-review__top-actions">
        <DqButton type="text" class="dq-btn--danger-text" :disabled="busy" @click="emit('reject', item)">
          {{ $tt('video.filmTaskRejectAction') }}
        </DqButton>
        <DqButton
          v-if="failed"
          type="primary"
          :disabled="busy"
          @click="emit('resume', item)"
        >{{ $tt('video.filmTaskRerunBlueprint') }}</DqButton>
        <span class="lv-review__spacer" />
        <DqButton
          type="primary"
          :loading="approving"
          :disabled="busy || Boolean(blockedReason)"
          :title="blockedReason || undefined"
          @click="approve"
        >{{ $tl('startReview') }}</DqButton>
      </div>

      <p v-if="item.error" class="lv-review__error">{{ item.error }}</p>

      <ol class="lv-review__turns">
        <li v-for="turn in turns" :key="turn">{{ turnLabel(turn) }}</li>
      </ol>

      <section class="lv-review__story">
        <small>{{ locale.startsWith('zh') ? '本阶段产物' : 'Stage artifacts' }}</small>
        <h4>{{ pipe?.story_map?.logline || pipe?.title || item.episodeTitle }}</h4>
        <p>{{ pipe?.story_map?.core_conflict || $tl('noConflict') }}</p>
      </section>

      <div class="lv-review__stats">
        <span><strong>{{ counts.characters }}</strong>{{ $tt('video.filmTaskStatCharacters') }}</span>
        <span><strong>{{ counts.locations }}</strong>{{ $tt('video.filmTaskStatLocations') }}</span>
        <span><strong>{{ counts.props }}</strong>{{ locale.startsWith('zh') ? '道具' : 'props' }}</span>
        <span><strong>{{ counts.scenes }}</strong>{{ $tt('video.filmTaskStatScenes') }}</span>
        <span><strong>{{ counts.sceneSpaces }}</strong>SceneSpace</span>
        <span><strong>{{ counts.beats }}</strong>{{ locale.startsWith('zh') ? '节拍' : 'beats' }}</span>
        <span><strong>{{ counts.shots }}</strong>{{ $tt('video.filmTaskStatShots') }}</span>
      </div>

      <section class="lv-review__section">
        <h4>{{ locale.startsWith('zh') ? '当前门禁' : 'Current gates' }}</h4>
        <div class="lv-review__gates">
          <span :data-blocking="storyGate.blocking">{{ gateLabel('story', storyGate) }}</span>
          <span :data-blocking="directionGate.blocking">{{ gateLabel('direction', directionGate) }}</span>
        </div>
        <div
          v-for="finding in gateFindings"
          :key="finding.finding_id"
          class="lv-review__finding"
          :class="finding.severity"
        >
          <strong>[{{ finding.stage || 'gate' }} · {{ finding.severity || 'info' }}] {{ finding.problem }}</strong>
          <p v-if="finding.field_path" class="muted"><code>{{ finding.field_path }}</code></p>
        </div>
        <p v-if="item.reviewPacket && !gateFindings.length" class="muted">{{ $tl('noIssues') }}</p>
      </section>

      <p class="lv-review__edit-hint">{{ $tl('editInEpisode') }}</p>
      <p v-if="blockedReason" class="lv-review__warn">{{ blockedReason }}</p>
    </div>
  </DqDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { filmTaskReviewCounts, type FilmTaskItem } from '@/utils/longVideoTaskCenter';
import { taskReviewLabel, type TaskReviewLabelKey } from './taskReviewLabels';

const props = withDefaults(defineProps<{
  open: boolean;
  item: FilmTaskItem;
  busy?: boolean;
  approving?: boolean;
  showOpenEpisode?: boolean;
}>(), { busy: false, approving: false, showOpenEpisode: true });

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'resume', item: FilmTaskItem): void;
  (e: 'reject', item: FilmTaskItem): void;
  (e: 'open-episode', episodeId: string): void;
  (e: 'approve-blueprint', item: FilmTaskItem): void;
}>();

const { t: $tt, locale } = useI18n();

function $tl(key: TaskReviewLabelKey, params?: Record<string, string | number>): string {
  return taskReviewLabel(locale.value, key, params);
}

const pipe = computed(() => props.item.pipeline);
const failed = computed(() => pipe.value?.workflow.status === 'failed');
const counts = computed(() => {
  const local = filmTaskReviewCounts(pipe.value);
  const artifacts = props.item.reviewPacket?.artifacts;
  return {
    characters: artifacts?.characters ?? local.characters,
    locations: artifacts?.locations ?? local.locations,
    props: artifacts?.props ?? local.props,
    scenes: artifacts?.scenes ?? local.scenes,
    sceneSpaces: artifacts?.scene_spaces ?? local.sceneSpaces,
    beats: artifacts?.beats ?? local.beats,
    shots: artifacts?.shots ?? local.shots,
  };
});
const turns = computed(() => props.item.reviewPacket?.turns ?? ['story', 'story_review', 'direction_intent', 'direction_intent_review', 'direction_execution', 'direction_review']);
const gateFindings = computed(() => props.item.reviewPacket?.findings ?? []);
const storyGate = computed(() => props.item.reviewPacket?.story ?? gateFromFindings('story'));
const directionGate = computed(() => props.item.reviewPacket?.direction ?? gateFromFindings('direction'));

function gateFromFindings(stage: string) {
  const rows = gateFindings.value.filter((finding) => !finding.stage || finding.stage === stage);
  return {
    blocking: rows.some((finding) => finding.severity === 'blocker'),
    findings: props.item.reviewPacket ? rows.length : 0,
  };
}

function turnLabel(turn: string): string {
  return $tl(`turn_${turn}` as TaskReviewLabelKey);
}

function gateLabel(stage: 'story' | 'direction', gate: { blocking: boolean; findings: number }): string {
  if (!props.item.reviewPacket) {
    return locale.value.startsWith('zh') ? '正在读取当前门禁' : 'Loading the current gates';
  }
  const name = stage === 'story'
    ? (locale.value.startsWith('zh') ? '故事门禁' : 'Story gate')
    : (locale.value.startsWith('zh') ? '导演门禁' : 'Direction gate');
  if (!gate.findings) {
    return locale.value.startsWith('zh') ? `${name}通过` : `${name} passed`;
  }
  return locale.value.startsWith('zh')
    ? `${name} · ${gate.findings} 条${gate.blocking ? ' · 阻断' : ''}`
    : `${name} · ${gate.findings}${gate.blocking ? ' · blocking' : ''}`;
}

const blockedReason = computed(() => {
  const packet = props.item.reviewPacket;
  if (!packet) {
    return locale.value.startsWith('zh') ? '正在读取当前门禁' : 'Loading the current gates';
  }
  if (failed.value) {
    return locale.value.startsWith('zh') ? '上次蓝图会话未完成，不能确认' : 'The last blueprint session did not finish';
  }
  if (packet.status !== 'ready_for_review') {
    return locale.value.startsWith('zh')
      ? '制作方案仍有未通过的门禁问题，不能确认'
      : 'The plan still has open gate findings and cannot be confirmed';
  }
  if (gateFindings.value.some((finding) => finding.severity === 'blocker')) {
    return $tt('video.filmTaskHasBlockers');
  }
  return '';
});

function approve() {
  if (blockedReason.value || props.busy) return;
  emit('approve-blueprint', props.item);
}

function onOpenChange(value: boolean) {
  if (!value && !props.busy) emit('close');
}
</script>

<style scoped>
.lv-review { display: grid; gap: 18px; max-height: min(82vh, 860px); overflow-y: auto; padding: 2px; }
.lv-review__head { display: flex; align-items: flex-start; gap: 16px; }
.lv-review__top-actions { position: sticky; top: 0; z-index: 3; display: flex; align-items: center; gap: 8px; padding: 8px 0; border-bottom: 1px solid var(--film-line); background: var(--film-panel); }
.lv-review__spacer { flex: 1; }
.lv-review__head h3 { margin: 0 0 6px; color: var(--dq-label-primary); font-size: var(--film-text-xl); }
.lv-review__head p { margin: 0; }
.lv-review__episode { margin-left: auto; padding: 0; border: 0; background: none; color: var(--film-accent); cursor: pointer; white-space: nowrap; }
.lv-review__turns { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; margin: 0; padding: 0; list-style: none; }
.lv-review__turns li { padding: 8px 10px; border-radius: var(--film-radius-sm); background: var(--dq-fill-muted-control); color: var(--dq-label-secondary); font-size: var(--film-text-2xs); }
.lv-review__story { padding: 16px; border-radius: var(--film-radius-md); background: color-mix(in srgb, var(--film-accent) 6%, transparent); }
.lv-review__story small { color: var(--film-accent); font-weight: 650; }
.lv-review__story h4 { margin: 8px 0; font-size: var(--film-text-lg); }
.lv-review__story p { margin: 0; line-height: 1.65; }
.lv-review__stats { display: flex; flex-wrap: wrap; gap: 14px 24px; color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
.lv-review__stats strong { margin-right: 5px; color: var(--dq-label-primary); font-size: var(--film-text-xl); }
.lv-review__section > h4 { margin: 0 0 10px; font-size: var(--film-text); }
.lv-review__gates { display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 10px; }
.lv-review__gates span { padding: 4px 8px; border-radius: 999px; background: var(--dq-success-bg); color: var(--dq-success); font-size: var(--film-text-2xs); }
.lv-review__gates span[data-blocking="true"] { background: color-mix(in srgb, var(--dq-danger) 10%, transparent); color: var(--dq-danger); }
.lv-review__finding { margin-top: 7px; padding: 10px 12px; border-radius: var(--film-radius-sm); background: color-mix(in srgb, var(--dq-warning) 8%, transparent); font-size: var(--film-text-xs); }
.lv-review__finding.blocker { background: color-mix(in srgb, var(--dq-danger) 10%, transparent); }
.lv-review__finding p { margin: 5px 0 0; }
.lv-review__edit-hint { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
.lv-review__warn { margin: 0; color: var(--dq-warning, var(--dq-warning)); font-size: var(--film-text-xs); }
.lv-review__error { margin: 0; color: var(--dq-danger); font-size: var(--film-text-xs); }
.muted { color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
@media (max-width: 620px) {
  .lv-review__turns { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>
