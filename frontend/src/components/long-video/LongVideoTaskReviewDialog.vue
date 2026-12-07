<template>
  <DqDialog
    :open="open"
    class="lv-task-review-dialog"
    :title="locale.startsWith('zh') ? '剧本制作方案确认' : 'Production blueprint review'"
    width="min(880px, 96vw)"
    destroy-on-close
    @update:open="onOpenChange"
  >
    <div class="lv-review">
      <header class="lv-review__head">
        <div>
          <h3>{{ item.episodeTitle }}</h3>
          <p class="muted">{{ item.summary }}</p>
        </div>
        <button type="button" class="lv-review__episode" @click="emit('open-episode', item.episodeId)">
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
        >{{ $tt('video.filmTaskResumeParse') }}</DqButton>
        <DqButton
          v-else-if="needsFix"
          type="primary"
          :disabled="busy"
          @click="emit('repair', item)"
        >{{ $tt('video.filmTaskRepairAction') }}</DqButton>
        <span class="lv-review__spacer" />
        <DqButton
          type="primary"
          :loading="approving"
          :disabled="busy || savingEnding || Boolean(blockedReason)"
          :title="blockedReason || undefined"
          @click="approve"
        >{{ locale.startsWith('zh') ? '接受制作方案' : 'Accept plan' }}</DqButton>
      </div>

      <p v-if="item.error" class="lv-review__error">{{ item.error }}</p>

      <section class="lv-review__story">
        <small>{{ locale.startsWith('zh') ? '故事事实与资产计划' : 'Story facts and asset plan' }}</small>
        <h4>{{ pipe?.story_map?.logline || pipe?.title || item.episodeTitle }}</h4>
        <p>{{ pipe?.story_map?.core_conflict || $tl('noConflict') }}</p>
      </section>
      <div class="lv-review__stats">
        <span><strong>{{ counts.characters }}</strong>{{ $tt('video.filmTaskStatCharacters') }}</span>
        <span><strong>{{ counts.locations }}</strong>{{ $tt('video.filmTaskStatLocations') }}</span>
        <span><strong>{{ counts.scenes }}</strong>{{ $tt('video.filmTaskStatScenes') }}</span>
        <span><strong>{{ counts.shots }}</strong>{{ $tt('video.filmTaskStatShots') }}</span>
        <span><strong>{{ counts.packages }}</strong>{{ $tt('video.filmTaskStatPackages') }}</span>
        <span v-if="counts.shotIssues" class="is-warn"><strong>{{ counts.shotIssues }}</strong>{{ $tt('video.filmTaskStatShotIssues') }}</span>
      </div>
      <section v-if="item.reviewPacket" class="lv-review__section">
        <h4>{{ locale.startsWith('zh') ? '修复与完整复验' : 'Repair and full revalidation' }}</h4>
        <p class="muted">{{ item.reviewPacket.status }} · {{ locale.startsWith('zh') ? '修复轮次' : 'repair round' }} {{ item.reviewPacket.repair_round }} · hash {{ item.reviewPacket.content_hash }}</p>
        <div v-for="(patch, i) in item.reviewPacket.patches ?? []" :key="patch.finding_id || i" class="lv-review__patch">
          <code>{{ patch.field_path || patch.finding_id }}</code>
          <p><del>{{ formatPatch(patch.before) }}</del></p><p><ins>{{ formatPatch(patch.after) }}</ins></p>
        </div>
        <template v-if="item.reviewPacket.findings?.length">
          <p class="muted">{{ $tt('video.longVideoReviewPacketFindings') }}</p>
          <div
            v-for="finding in item.reviewPacket.findings"
            :key="finding.finding_id"
            class="lv-review__finding"
            :class="finding.severity"
          >
            <strong>[{{ finding.severity || 'info' }}] {{ finding.problem }}</strong>
            <p v-if="finding.field_path" class="muted"><code>{{ finding.field_path }}</code></p>
            <p v-if="finding.repair_instruction" class="muted">{{ finding.repair_instruction }}</p>
          </div>
        </template>
      </section>

      <section v-if="impact?.hasContent" class="lv-review__section">
        <h4>{{ $tt('video.longVideoImpactTitle') }}</h4>
        <p class="muted">{{ $tt('video.longVideoImpactStory') }}: {{ impact.storyImpact }}</p>
        <div v-for="row in impactRows" :key="row.label" class="lv-review__impact-row">
          <span class="lv-review__impact-label">{{ row.label }}</span>
          <button
            v-for="id in row.ids"
            :key="id"
            type="button"
            class="lv-review__impact-id"
            :title="$tt('video.longVideoImpactOpen')"
            @click="emit('open-episode', item.episodeId)"
          >{{ id }}</button>
        </div>
      </section>

      <section class="lv-review__section">
        <h4>{{ $tl('entities') }}</h4>
        <div class="lv-review__entities">
          <article v-for="entity in entitySummaries" :key="`${entity.kind}:${entity.id}`">
            <div>
              <strong>{{ entity.name }}</strong>
              <span class="lv-review__tag" :data-kind="entity.refKind">{{ entity.refLabel }}</span>
            </div>
            <p class="muted">{{ entity.description }}</p>
            <small v-if="entity.looks" class="muted">{{ entity.looks }}</small>
          </article>
        </div>
      </section>

      <section class="lv-review__section">
          <h4>{{ $tl('shotOverview') }}</h4>
          <div class="lv-review__shot-layout">
            <div class="lv-review__shots">
              <button
                v-for="row in shotRows"
                :key="row.shotId"
                type="button"
                class="lv-review__shot"
                :class="{ 'is-active': selectedShotId === row.shotId, 'is-warn': row.missingPack || row.missingCast }"
                @click="selectedShotId = row.shotId"
              >
                <strong>{{ row.shotId }}</strong>
                <span>{{ row.purpose }}</span>
                <small>{{ row.duration }} · {{ row.cast }}</small>
                <small v-if="row.missingPack || row.missingCast" class="lv-review__shot-issue">{{ $tl('shotIssue') }}</small>
              </button>
            </div>
            <article v-if="selectedShot" class="lv-review__shot-detail">
              <small>{{ $tl('shotDetails') }}</small>
              <h4>{{ selectedShot.shotId }} · {{ selectedShot.duration }}</h4>
              <dl>
                <div><dt>{{ $tl('purpose') }}</dt><dd>{{ selectedShot.purpose }}</dd></div>
                <div><dt>{{ $tt('video.filmTaskShotCast') }}</dt><dd>{{ selectedShot.cast }}</dd></div>
                <div><dt>{{ $tt('video.filmTaskShotDialogue') }}</dt><dd>{{ selectedShot.dialogue }}</dd></div>
              </dl>
              <p v-if="selectedShot.missingPack" class="lv-review__warn">{{ $tl('missingPack') }}</p>
              <p v-if="selectedShot.missingCast" class="lv-review__warn">{{ $tl('missingCast') }}</p>
              <details v-if="!selectedShot.missingPack">
                <summary>{{ $tt('video.filmTaskShotPack') }}</summary>
                <p>{{ selectedShot.prompt }}</p>
              </details>
            </article>
            <p v-else class="muted">{{ $tl('selectShot') }}</p>
          </div>
        </section>

        <label class="lv-review__ending">
          <span>{{ $tt('video.filmTaskEndingSummary') }}</span>
          <textarea
            v-model="endingSummary"
            rows="3"
            :disabled="busy || savingEnding"
            :placeholder="$tt('video.filmTaskEndingSummaryPlaceholder')"
          />
        </label>
        <div class="lv-review__ending-foot">
          <span class="muted">{{ $tl('saveBeforeApprove') }}</span>
          <DqButton size="sm" :disabled="busy || savingEnding || !endingSummary.trim() || !endingDirty" @click="saveEnding">
            {{ savingEnding ? $tl('savingEnding') : $tl('saveEnding') }}
          </DqButton>
        </div>

      <section v-if="findings.length" class="lv-review__section">
        <h4>{{ $tl('issueList') }}</h4>
        <div
          v-for="finding in findings.slice(0, 10)"
          :key="finding.id"
          class="lv-review__finding"
          :class="finding.severity"
        >
          <strong>{{ finding.problem }}</strong>
          <p v-if="finding.hint" class="muted">{{ finding.hint }}</p>
        </div>
        <p v-if="findings.length > 10" class="muted">{{ $tl('moreIssues', { n: findings.length - 10 }) }}</p>
      </section>
      <p v-else class="muted">{{ $tl('noIssues') }}</p>

      <p class="lv-review__edit-hint">{{ $tl('editInEpisode') }}</p>
      <p v-if="blockedReason" class="lv-review__warn">{{ blockedReason }}</p>

    </div>
  </DqDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import type { EpisodeExitState } from '@/types';
import { api } from '@/utils/api';
import { impactOverview, type ImpactOverview } from '@/utils/longVideoImpact';
import {
  filmTaskReviewCounts,
  filmTaskReviewFindings,
  filmTaskShotReviewRows,
  type FilmTaskItem,
} from '@/utils/longVideoTaskCenter';
import { pipelineHasBlockers } from '@/utils/scriptPipeline';
import { taskReviewLabel, type TaskReviewLabelKey } from './taskReviewLabels';

const props = withDefaults(defineProps<{
  open: boolean;
  item: FilmTaskItem;
  busy?: boolean;
  approving?: boolean;
  savingEnding?: boolean;
}>(), { busy: false, approving: false, savingEnding: false });

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'resume', item: FilmTaskItem): void;
  (e: 'repair', item: FilmTaskItem): void;
  (e: 'reject', item: FilmTaskItem): void;
  (e: 'open-episode', episodeId: string): void;
  (e: 'update-episode-exit', item: FilmTaskItem, exit: EpisodeExitState): void;
  (e: 'approve-blueprint', item: FilmTaskItem, exit: EpisodeExitState): void;
}>();

const { t: $tt, locale } = useI18n();
const selectedShotId = ref('');
const endingSummary = ref('');
const savedEnding = ref('');

/** Immutable locked-script impact report; absent until a produced episode re-enters. */
const impact = ref<ImpactOverview | null>(null);
async function loadImpact(episodeId: string) {
  impact.value = null;
  if (!episodeId) return;
  try {
    const { impact: report } = await api.production.impactReport(episodeId);
    impact.value = impactOverview(report);
  } catch {
    // 404 = no locked-vnext re-entry yet; nothing to display.
    impact.value = null;
  }
}

const impactRows = computed(() => {
  const view = impact.value;
  if (!view) return [];
  return [
    { label: $tt('video.longVideoImpactAffectedShots'), ids: view.affectedShotIds },
    { label: $tt('video.longVideoImpactInvalidGroups'), ids: view.invalidatedGroupIds },
    { label: $tt('video.longVideoImpactInvalidTakes'), ids: view.invalidatedTakeIds },
    { label: $tt('video.longVideoImpactReusableGroups'), ids: view.reusableGroupIds },
    { label: $tt('video.longVideoImpactReusableTakes'), ids: view.reusableTakeIds },
    { label: $tt('video.longVideoImpactStale'), ids: view.staleDownstream },
    { label: $tt('video.longVideoImpactRerunScenes'), ids: view.rerunSceneIds },
    { label: $tt('video.longVideoImpactReusedScenes'), ids: view.reusedSceneIds },
  ].filter((row) => row.ids.length > 0);
});

function $tl(key: TaskReviewLabelKey, params?: Record<string, string | number>): string {
  return taskReviewLabel(locale.value, key, params);
}

const pipe = computed(() => props.item.pipeline);
const failed = computed(() => pipe.value?.workflow.status === 'failed');
const counts = computed(() => filmTaskReviewCounts(pipe.value));
const findings = computed(() => filmTaskReviewFindings(pipe.value));
const shotRows = computed(() => filmTaskShotReviewRows(pipe.value));
const selectedShot = computed(() => shotRows.value.find((row) => row.shotId === selectedShotId.value) ?? null);
const hasBlockers = computed(() => pipelineHasBlockers(pipe.value));
const needsFix = computed(() => {
  if (hasBlockers.value || pipe.value?.workflow.status === 'rejected') return true;
  if (props.item.reviewPacket != null && props.item.reviewPacket.status !== 'ready_for_review') return true;
  // Info findings (for example a supporting character without a documented
  // appearance) stay visible but do not block confirmation or force a rerun.
  return findings.value.some((finding) => finding.severity === 'blocker' || finding.severity === 'major');
});
const endingDirty = computed(() => endingSummary.value.trim() !== savedEnding.value.trim());

const blockedReason = computed(() => {
  const packet = props.item.reviewPacket;
  if (packet && packet.status !== 'ready_for_review') {
    return locale.value.startsWith('zh')
      ? `制作方案尚未通过复验（${packet.status}），请先修复审校问题`
      : `The plan has not passed revalidation (${packet.status}); fix the review findings first`;
  }
  if (hasBlockers.value) return $tt('video.filmTaskHasBlockers');
  if (counts.value.shotIssues) return $tt('video.longVideoPipeShotReviewBlockers');
  if (!endingSummary.value.trim()) return $tt('video.filmTaskNeedEndingSummary');
  return '';
});

type EntitySummary = {
  id: string;
  kind: 'character' | 'location';
  name: string;
  description: string;
  looks: string;
  refKind: 'series' | 'episode' | 'create';
  refLabel: string;
};

function refSummary(decision?: string, existingId?: string, scope?: string) {
  if (decision === 'reuse' || existingId?.trim()) {
    const series = (scope || 'series') !== 'episode';
    return {
      refKind: series ? 'series' as const : 'episode' as const,
      refLabel: series ? $tt('video.filmTaskRefSeries') : $tt('video.filmTaskRefEpisode'),
    };
  }
  return { refKind: 'create' as const, refLabel: $tt('video.filmTaskRefCreate') };
}

const entitySummaries = computed<EntitySummary[]>(() => {
  const characters = (pipe.value?.entity_registry?.characters ?? []).map((character) => ({
    id: character.character_id,
    kind: 'character' as const,
    name: character.name,
    description: character.visual_identity || character.identity_baseline || character.role || $tl('noDescription'),
    looks: $tl('looksCount', { n: character.looks?.length ?? 0 }),
    ...refSummary(character.decision, character.existing_character_id, character.scope),
  }));
  const locations = (pipe.value?.entity_registry?.locations ?? []).map((location) => ({
    id: location.location_id,
    kind: 'location' as const,
    name: location.name,
    description: location.body || $tl('noDescription'),
    looks: $tl('looksCount', { n: location.looks?.length ?? 0 }),
    ...refSummary(location.decision, location.existing_location_id, location.scope),
  }));
  return [...characters, ...locations];
});

function draftEndingSummary(): string {
  const p = pipe.value;
  if (!p) return '';
  const existing = p.episode_exit?.ending_summary?.trim()
    || props.item.episodeState?.episode_exit?.ending_summary?.trim();
  if (existing) return existing;
  const states = p.continuity_report?.scene_states ?? [];
  if (states.length) {
    const last = states[states.length - 1];
    if (last?.exit_notes?.trim()) return last.exit_notes.trim();
  }
  const ends = (p.shot_list ?? []).map((shot) => shot.end_state?.trim()).filter(Boolean) as string[];
  return ends.slice(-3).join(' / ');
}

function exitState(): EpisodeExitState {
  const base = pipe.value?.episode_exit || props.item.episodeState?.episode_exit || { ending_summary: '' };
  return { ...base, ending_summary: endingSummary.value.trim() };
}

function saveEnding() {
  if (!endingSummary.value.trim() || props.savingEnding) return;
  emit('update-episode-exit', props.item, exitState());
}

function approve() {
  if (blockedReason.value || props.busy || props.savingEnding) return;
  emit('approve-blueprint', props.item, exitState());
}

function formatPatch(value: unknown): string {
  if (value == null || value === '') return '—';
  return typeof value === 'string' ? value : JSON.stringify(value);
}

function onOpenChange(value: boolean) {
  if (!value && !props.busy) emit('close');
}

watch(() => [props.item.id, props.open] as const, ([, open]) => {
  if (!open) return;
      selectedShotId.value = shotRows.value.find((row) => row.missingPack || row.missingCast)?.shotId || shotRows.value[0]?.shotId || '';
  endingSummary.value = draftEndingSummary();
  savedEnding.value = endingSummary.value;
  void loadImpact(props.item.episodeId);
}, { immediate: true });
</script>

<style scoped>
.lv-review { display: grid; gap: 18px; max-height: min(82vh, 860px); overflow-y: auto; padding: 2px; }
.lv-review__head { display: flex; align-items: flex-start; gap: 16px; }
.lv-review__top-actions { position: sticky; top: 0; z-index: 3; display: flex; align-items: center; gap: 8px; padding: 8px 0; border-bottom: 1px solid var(--film-line); background: var(--film-panel); }
.lv-review__spacer { flex: 1; }
.lv-review__head h3 { margin: 0 0 6px; color: var(--dq-label-primary); font-size: var(--film-text-xl); }
.lv-review__head p { margin: 0; }
.lv-review__episode { margin-left: auto; padding: 0; border: 0; background: none; color: var(--film-accent); cursor: pointer; white-space: nowrap; }
.lv-review__story { padding: 16px; border-radius: var(--film-radius-md); background: color-mix(in srgb, var(--film-accent) 6%, transparent); }
.lv-review__story small, .lv-review__shot-detail > small { color: var(--film-accent); font-weight: 650; }
.lv-review__story h4 { margin: 8px 0; font-size: var(--film-text-lg); }
.lv-review__story p { margin: 0; line-height: 1.65; }
.lv-review__stats { display: flex; flex-wrap: wrap; gap: 14px 24px; color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
.lv-review__stats strong { margin-right: 5px; color: var(--dq-label-primary); font-size: var(--film-text-xl); }
.lv-review__stats .is-warn strong { color: var(--dq-warning, var(--dq-warning)); }
.lv-review__section > h4 { margin: 0 0 10px; font-size: var(--film-text); }
.lv-review__entities { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.lv-review__entities article { min-width: 0; padding: 12px; border: 1px solid var(--film-line); border-radius: var(--film-radius-sm); }
.lv-review__entities article > div { display: flex; align-items: center; gap: 8px; }
.lv-review__entities p { margin: 8px 0; display: -webkit-box; overflow: hidden; -webkit-line-clamp: 3; -webkit-box-orient: vertical; line-height: 1.55; }
.lv-review__tag { margin-left: auto; padding: 1px 7px; border-radius: var(--film-radius-pill); background: var(--film-hover); font-size: var(--film-text-2xs); white-space: nowrap; }
.lv-review__tag[data-kind='series'] { color: var(--film-accent); }
.lv-review__tag[data-kind='create'] { color: var(--dq-warning, var(--dq-warning)); }
.lv-review__shot-layout { display: grid; grid-template-columns: minmax(220px, .9fr) minmax(0, 1.1fr); gap: 12px; }
.lv-review__shots { display: grid; align-content: start; gap: 6px; max-height: 330px; overflow-y: auto; }
.lv-review__shot { display: grid; gap: 4px; padding: 10px 12px; border: 1px solid var(--film-line); border-radius: var(--film-radius-sm); background: var(--film-inset); color: inherit; text-align: left; cursor: pointer; }
.lv-review__shot.is-active { border-color: var(--film-accent); }
.lv-review__shot.is-warn { border-color: color-mix(in srgb, var(--dq-warning, var(--dq-warning)) 40%, transparent); }
.lv-review__shot span, .lv-review__shot small { color: var(--dq-label-secondary); font-size: var(--film-text-2xs); line-height: 1.5; }
.lv-review__shot .lv-review__shot-issue { color: var(--dq-warning, var(--dq-warning)); }
.lv-review__shot-detail { padding: 14px; border-radius: var(--film-radius-sm); background: var(--film-inset); }
.lv-review__shot-detail h4 { margin: 7px 0 12px; }
.lv-review__shot-detail dl { margin: 0; }
.lv-review__shot-detail dl > div { margin-bottom: 10px; }
.lv-review__shot-detail dt { color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); }
.lv-review__shot-detail dd { margin: 3px 0 0; font-size: var(--film-text-xs); line-height: 1.55; }
.lv-review__shot-detail details { font-size: var(--film-text-xs); }
.lv-review__shot-detail details p { max-height: 120px; overflow: auto; white-space: pre-wrap; line-height: 1.55; }
.lv-review__ending { display: grid; gap: 7px; color: var(--dq-label-secondary); font-size: var(--film-text-xs); font-weight: 600; }
.lv-review__ending textarea { width: 100%; box-sizing: border-box; padding: 10px 12px; border: 1px solid var(--film-line); border-radius: var(--film-radius-sm); background: var(--film-panel); color: var(--dq-label-primary); font: var(--film-text-sm)/1.6 var(--dq-font-sans); resize: vertical; }
.lv-review__ending-foot { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-top: -10px; }
.lv-review__finding { margin-top: 7px; padding: 10px 12px; border-radius: var(--film-radius-sm); background: color-mix(in srgb, var(--dq-warning) 8%, transparent); font-size: var(--film-text-xs); }
.lv-review__finding.blocker { background: color-mix(in srgb, var(--dq-danger) 10%, transparent); }
.lv-review__finding p { margin: 5px 0 0; }
.lv-review__impact-row { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-top: 8px; }
.lv-review__impact-label { min-width: 110px; color: var(--dq-label-secondary); font-size: var(--film-text-xs); font-weight: 600; }
.lv-review__impact-id { padding: 2px 8px; border: 1px solid var(--film-line); border-radius: var(--film-radius-pill); background: var(--film-inset); color: var(--film-accent); font-size: var(--film-text-2xs); cursor: pointer; }
.lv-review__impact-id:hover { border-color: var(--film-accent); }
.lv-review__edit-hint { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
.lv-review__warn { margin: 0; color: var(--dq-warning, var(--dq-warning)); font-size: var(--film-text-xs); }
.lv-review__error { margin: 0; color: var(--dq-danger); font-size: var(--film-text-xs); }
.lv-review__actions { position: sticky; bottom: -2px; display: flex; gap: 8px; padding: 12px 0 2px; border-top: 1px solid var(--film-line); background: var(--film-panel); }
.lv-review__actions > span { flex: 1; }
.muted { color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
@media (max-width: 680px) {
  .lv-review__entities, .lv-review__shot-layout { grid-template-columns: 1fr; }
  .lv-review__shots { max-height: 240px; }
  .lv-review__ending-foot { align-items: flex-start; flex-direction: column; }
}
</style>
