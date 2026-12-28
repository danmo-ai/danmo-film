<template>
  <div class="lv-shot-edit">
    <label>
      <span>{{ zh ? '原文摘录' : 'Excerpt' }}</span>
      <textarea v-model="draft.excerpt" rows="3"></textarea>
    </label>
    <div class="lv-shot-edit__row">
      <label>
        <span>{{ zh ? '镜头功能' : 'Shot function' }}</span>
        <DqSelect v-model="draft.shot_function" size="sm">
          <DqOption label="建立 / establishing" value="establishing" />
          <DqOption label="叙事 / narrative" value="narrative" />
          <DqOption label="对话 / dialogue" value="dialogue" />
          <DqOption label="情绪 / emotion" value="emotion" />
          <DqOption label="动作 / action" value="action" />
          <DqOption label="插入 / insert" value="insert" />
          <DqOption label="长镜头 / long take" value="long_take" />
        </DqSelect>
      </label>
      <label>
        <span>{{ zh ? '时长（秒）' : 'Duration (sec)' }}</span>
        <input v-model.number="draft.duration_sec" type="number" min="0.5" step="0.5" />
      </label>
    </div>
    <div class="lv-shot-edit__row">
      <label>
        <span>{{ zh ? '景别' : 'Shot size' }}</span>
        <DqSelect v-model="draft.shot_size" size="sm">
          <DqOption label="—" value="" />
          <DqOption label="大远景 / extreme wide" value="extreme_wide" />
          <DqOption label="全景 / wide" value="wide" />
          <DqOption label="中景 / medium" value="medium" />
          <DqOption label="中近景 / medium close" value="medium_close" />
          <DqOption label="近景特写 / close" value="close" />
          <DqOption label="大特写 / extreme close" value="extreme_close" />
          <DqOption label="插入特写 / insert" value="insert" />
          <DqOption label="空镜 / empty" value="empty" />
        </DqSelect>
      </label>
      <label>
        <span>{{ zh ? '机位角度' : 'Camera angle' }}</span>
        <DqSelect v-model="draft.camera_angle" size="sm">
          <DqOption label="—" value="" />
          <DqOption label="平视 / eye level" value="eye" />
          <DqOption label="俯拍 / high" value="high" />
          <DqOption label="仰拍 / low" value="low" />
          <DqOption label="顶拍 / overhead" value="overhead" />
        </DqSelect>
      </label>
      <label>
        <span>{{ zh ? '运镜' : 'Camera move' }}</span>
        <DqSelect v-model="draft.camera_move" size="sm">
          <DqOption label="—" value="" />
          <DqOption label="固定 / static" value="static" />
          <DqOption label="推 / push in" value="push_in" />
          <DqOption label="拉 / pull out" value="pull_out" />
          <DqOption label="摇 / pan" value="pan" />
          <DqOption label="移 / track" value="track" />
          <DqOption label="手持 / handheld" value="handheld" />
        </DqSelect>
      </label>
    </div>
    <label>
      <span>{{ zh ? '构图' : 'Composition' }}</span>
      <input v-model="draft.composition" :placeholder="zh ? '例如：前景门框遮挡，人物落在右三分线，左侧留白' : 'e.g. door frame in the foreground, subject on the right third'" />
    </label>
    <fieldset class="lv-shot-edit__seam">
      <legend>{{ zh ? '画面描述' : 'Picture' }}</legend>
      <label>
        <span>{{ zh ? '视觉重点' : 'Visual focus' }}</span>
        <input v-model="picture.visual_focus" :disabled="!loaded" :placeholder="zh ? '观众必须看清的动作或细节' : 'Action or detail the viewer must see'" />
      </label>
      <label>
        <span>{{ zh ? '道具上必须读清的原文' : 'Exact text on the prop' }}</span>
        <input v-model="picture.readable_text" :disabled="!loaded" />
      </label>
      <label v-if="shotProps.length">
        <span>{{ zh ? '交接道具' : 'Prop handoff' }}</span>
        <DqSelect v-model="transfer.prop_id" size="sm">
          <DqOption value="" :label="zh ? '无交接' : 'None'" />
          <DqOption v-for="item in shotProps" :key="item.id" :value="item.id" :label="item.name" />
        </DqSelect>
      </label>
      <div v-if="transfer.prop_id" class="lv-shot-edit__row">
        <label v-for="key in transferRoles" :key="key">
          <span>{{ key === 'from' ? (zh ? '交出者' : 'Giver') : (zh ? '接收者' : 'Receiver') }}</span>
          <DqSelect v-model="transfer[key]" size="sm">
            <DqOption v-for="person in people" :key="person.id" :value="person.id" :label="person.name" />
          </DqSelect>
        </label>
      </div>
      <label>
        <span>{{ zh ? '视频提示词' : 'Video prompt' }}</span>
        <textarea v-model="picture.video_prompt" :disabled="!loaded" rows="4"></textarea>
      </label>
      <div class="lv-shot-edit__row">
        <label><span>{{ zh ? '起始画面' : 'Opening frame' }}</span><textarea v-model="picture.start_visual" :disabled="!loaded" rows="2"></textarea></label>
        <label><span>{{ zh ? '结束画面' : 'Closing frame' }}</span><textarea v-model="picture.end_visual" :disabled="!loaded" rows="2"></textarea></label>
      </div>
      <div class="lv-shot-edit__row">
        <label><span>{{ zh ? '声音' : 'Audio' }}</span><textarea v-model="picture.audio_prompt" :disabled="!loaded" rows="2"></textarea></label>
        <label><span>{{ zh ? '避免出现' : 'Avoid' }}</span><textarea v-model="picture.negative_prompt" :disabled="!loaded" rows="2"></textarea></label>
      </div>
      <div v-for="row in performance" :key="row.character_id" class="lv-shot-edit__row">
        <label><span>{{ personName(row.character_id) }} · {{ zh ? '动作' : 'Action' }}</span><input v-model="row.action" /></label>
        <label><span>{{ zh ? '情绪' : 'Emotion' }}</span><input v-model="row.emotion" /></label>
        <label><span>{{ zh ? '潜台词' : 'Subtext' }}</span><input v-model="row.subtext" /></label>
      </div>
    </fieldset>

    <fieldset class="lv-shot-edit__seam">
      <legend>{{ zh ? '与上一镜的接缝' : 'Seam with the previous shot' }}</legend>
      <div class="lv-shot-edit__row">
        <label>
          <span>{{ zh ? '接法' : 'Cut kind' }}</span>
          <DqSelect v-model="seam.kind" size="sm">
            <DqOption label="硬切 / hard cut" value="hard_cut" />
            <DqOption label="动作接续 / cut on action" value="cut_on_action" />
            <DqOption label="匹配剪辑 / match cut" value="match_cut" />
            <DqOption label="插入镜 / insert" value="insert" />
            <DqOption label="叠化 / dissolve" value="dissolve" />
            <DqOption label="淡入淡出 / fade" value="fade" />
            <DqOption label="声音桥 / sound bridge" value="sound_bridge" />
          </DqSelect>
        </label>
        <label>
          <span>{{ zh ? '连续级别' : 'Continuity' }}</span>
          <DqSelect v-model="seam.continuity" size="sm">
            <DqOption :label="zh ? '叙事连续（默认，可并行生成）' : 'Narrative (default, parallel)'" value="narrative" />
            <DqOption :label="zh ? '像素接续：上一组真实尾帧' : 'Pixel: real tail frame'" value="pixel_frame" />
            <DqOption :label="zh ? '像素接续：上一组尾段视频' : 'Pixel: real tail clip'" value="pixel_video" />
          </DqSelect>
        </label>
        <label>
          <span>{{ zh ? '合组策略' : 'Group merge' }}</span>
          <DqSelect v-model="seam.group_merge" size="sm">
            <DqOption :label="zh ? '自动' : 'Auto'" value="" />
            <DqOption :label="zh ? '允许与上一镜合生' : 'Allow merge'" value="allow" />
            <DqOption :label="zh ? '禁止合生（本镜独立成组）' : 'Forbid merge'" value="forbid" />
          </DqSelect>
        </label>
      </div>
      <label v-if="isPixelSeam">
        <span>{{ zh ? '像素接续动机（必填）' : 'Pixel continuity motivation (required)' }}</span>
        <input v-model="seam.motivation" :placeholder="zh ? '例如：推门动作中途硬切，需要像素级咬合' : 'e.g. continuous action cut in half'" />
      </label>
      <label>
        <span>{{ zh ? '交接说明' : 'Hand-off' }}</span>
        <input v-model="seam.handoff" :placeholder="zh ? '上一镜留下什么，本镜接住什么（站位/持物/光/声音）' : 'What the previous shot leaves and this shot picks up'" />
      </label>
      <p class="lv-shot-edit__note">
        {{ zh
          ? '只有像素接续会等待上一镜头组并抽取真实尾帧/尾段；常规切镜只要求状态衔接，可以并行生成。对白、匹配剪辑、插入镜与叠化镜头始终独立成组。'
          : 'Only pixel seams wait for the previous group and extract real media. Dialogue, match cuts, inserts and dissolves always form their own group.' }}
      </p>
    </fieldset>

    <fieldset v-if="staged" class="lv-shot-edit__seam">
      <legend>{{ zh ? '拍谁、从哪侧' : 'Who and from which side' }}</legend>
      <div class="lv-shot-edit__cast">
        <label v-for="person in people" :key="person.id">
          <input v-model="framed" type="checkbox" :value="person.id" />
          <span>{{ person.name }}</span>
        </label>
      </div>
      <label>
        <span>{{ zh ? '从哪侧拍' : 'Side' }}</span>
        <DqSelect v-model="side" size="sm" :disabled="sideFixed">
          <DqOption :label="zh ? '正面' : 'Front'" value="front" />
          <DqOption :label="zh ? '侧面' : 'Profile'" value="profile" />
          <DqOption :label="zh ? '背后（过肩）' : 'Back (over the shoulder)'" value="back" />
        </DqSelect>
      </label>
      <p class="lv-shot-edit__note">
        {{ zh
          ? '本场站位和走位来自场面调度，机位由系统按景别、侧面和运镜计算。全景会带上场内所有人；两人以上同框时固定从轴线一侧拍。'
          : 'Positions and movement come from the scene staging; the camera is computed from the size, side and move. Wide shots include everyone, and two or more in frame are always filmed from one side of the line.' }}
      </p>
    </fieldset>

    <fieldset v-else class="lv-shot-edit__seam">
      <legend>{{ zh ? '空间与机位（SceneSpace 锚点）' : 'Space and camera (SceneSpace anchors)' }}</legend>
      <div class="lv-shot-edit__row">
        <label><span>{{ zh ? '空间 ID' : 'Space id' }}</span><input v-model="spatial.space_id" placeholder="sp_loc_xxx" /></label>
        <label><span>{{ zh ? '摄影机位锚点' : 'Camera station' }}</span><input v-model="spatial.camera_station_id" placeholder="cam_main" /></label>
        <label><span>{{ zh ? '拍摄目标锚点' : 'Camera target' }}</span><input v-model="spatial.camera_target_id" placeholder="target_main" /></label>
      </div>
      <div class="lv-shot-edit__row">
        <label><span>{{ zh ? '运镜终点锚点（可选）' : 'End camera station (optional)' }}</span><input v-model="spatial.camera_end_station_id" placeholder="cam_close" /></label>
        <label><span>{{ zh ? '摇/移终点目标（可选）' : 'End aim for pan/track (optional)' }}</span><input v-model="spatial.camera_end_target_id" placeholder="target_end" /></label>
        <label><span>{{ zh ? '焦距 mm' : 'Lens mm' }}</span><input v-model.number="spatial.lens_mm" type="number" min="1" /></label>
        <label><span>{{ zh ? '画幅比（宽/高）' : 'Frame aspect (W/H)' }}</span><input v-model.number="spatial.aspect_ratio" type="number" min="0.1" step="0.01" /></label>
      </div>
      <div class="lv-shot-edit__row">
        <label><span>{{ zh ? '有序轴起点' : 'Ordered axis from' }}</span><input v-model="spatial.axis_from_ref" placeholder="character:char_xxx 或 anchor_id" /></label>
        <label><span>{{ zh ? '有序轴终点' : 'Ordered axis to' }}</span><input v-model="spatial.axis_to_ref" placeholder="character:char_yyy 或 anchor_id" /></label>
      </div>
      <div v-for="subject in spatial.subjects" :key="subject.character_id" class="lv-shot-edit__subject">
        <span class="lv-shot-edit__subject-name">{{ subject.character_id }}</span>
        <input v-model="subject.anchor_id" :placeholder="zh ? '入场站位锚点' : 'Entry position anchor'" />
        <input v-model="subject.exit_anchor_id" :placeholder="zh ? '出场站位锚点（不动留空）' : 'Exit position anchor (empty = unchanged)'" />
        <select v-model="subject.posture" :aria-label="zh ? '入场姿态' : 'Entry posture'">
          <option v-for="option in postureOptions" :key="option.value" :value="option.value">{{ zh ? '入场' : 'Entry ' }}{{ option.label }}</option>
        </select>
        <select v-model="subject.exit_posture" :aria-label="zh ? '出场姿态' : 'Exit posture'">
          <option v-for="option in postureOptions" :key="option.value" :value="option.value">{{ zh ? '出场' : 'Exit ' }}{{ option.label }}</option>
        </select>
        <input v-model="subject.gaze_ref" :placeholder="zh ? '视线目标 character:char_yyy 或 anchor_id' : 'Gaze target character:char_yyy or anchor_id'" />
      </div>
      <div class="lv-shot-edit__row">
        <label><span>{{ zh ? '本镜入画角色 ID（逗号分隔）' : 'Entering character ids (comma separated)' }}</span><input v-model="spatial.entersText" /></label>
        <label><span>{{ zh ? '本镜离场角色 ID（逗号分隔）' : 'Exiting character ids (comma separated)' }}</span><input v-model="spatial.exitsText" /></label>
      </div>
      <p class="lv-shot-edit__note">
        {{ zh
          ? '推、拉、移需要不同的运镜终点锚点（推的终点离目标更近，拉更远）；固定和摇只用一个机位。摇、移可另选终点目标，不选则跟随走动的人物。只选择共享 SceneSpace 中已有的锚点；A/B 侧、画面左右、人物朝向和运镜路径由服务器根据坐标计算。修改空间请去场景面板的 SceneSpace 编辑器。'
          : 'Push, pull and track need a different end station (push ends closer to the target, pull farther); static and pan keep one station. Pan and track can take an end aim, otherwise they follow whoever walks. Select anchors from the shared SceneSpace. The server derives axis side, screen direction, facing and camera paths. Edit geometry in the scene panel.' }}
      </p>
    </fieldset>
    <section v-if="proposals.length" class="lv-shot-edit__seam">
      <legend class="lv-shot-edit__legend">{{ zh ? '导演扩展提案（B 级需审阅）' : 'Direction expansion proposals' }}</legend>
      <ul class="lv-shot-edit__proposals">
        <li v-for="(p, i) in proposals" :key="i">
          <strong>{{ p.level }}</strong> · {{ p.field_path }}<template v-if="p.value"> = {{ p.value }}</template>
          <span v-if="p.reason"> — {{ p.reason }}</span>
        </li>
      </ul>
    </section>
    <p class="lv-shot-edit__note">
      {{ zh
        ? '保存会重新打开制作方案确认，不会直接生成视频。视频由镜头组统一生成。'
        : 'Saving reopens blueprint confirmation. It never generates video; video belongs to the shot group.' }}
    </p>
    <p v-if="error" class="lv-shot-edit__error">{{ error }}</p>
    <div class="lv-shot-edit__actions">
      <DqButton size="sm" :disabled="saving" @click="$emit('cancel')">{{ zh ? '取消' : 'Cancel' }}</DqButton>
      <DqButton size="sm" type="primary" :loading="saving" @click="save">{{ zh ? '保存镜头' : 'Save shot' }}</DqButton>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue';
import { useI18n } from 'vue-i18n';
import { api } from '@/utils/api';
import { toast } from '@/utils/feedback';
import { marksFromDrafts, splitList, type Posture, type SubjectDraft } from '@/utils/longVideoMarks';
import type {
  LongVideoShotState,
  ShotPerformanceNote,
  ShotProductionEditPayload,
  ShotSpatialIntent,
  ShotTransition,
} from '@/types';

const props = defineProps<{ shot: LongVideoShotState; episodeId: string }>();
const emit = defineEmits<{ (e: 'saved'): void; (e: 'cancel'): void }>();
const { locale } = useI18n();
const zh = locale.value.startsWith('zh');

type ShotEditDraft = Required<Pick<ShotProductionEditPayload,
  'excerpt' | 'shot_size' | 'shot_function' | 'camera_angle' | 'camera_move' | 'composition' | 'duration_sec'
>>;

const draft = reactive<ShotEditDraft>({
  excerpt: props.shot.excerpt ?? '',
  shot_size: props.shot.shot_size ?? '',
  shot_function: props.shot.shot_function ?? 'narrative',
  camera_angle: props.shot.camera_angle ?? '',
  camera_move: props.shot.camera_move ?? '',
  composition: props.shot.composition ?? '',
  duration_sec: props.shot.duration_sec ?? 0,
});
// The written picture is read from the pipeline; only edited fields are sent back.
const transferRoles = ['from', 'to'] as const;
const transfer = reactive({ prop_id: '', from: '', to: '' });
const shotProps = ref<{ id: string; name: string }[]>([]);
const PICTURE = ['visual_focus', 'readable_text', 'video_prompt', 'start_visual', 'end_visual', 'audio_prompt', 'negative_prompt'] as const;
type Picture = Record<(typeof PICTURE)[number], string>;
const picture = reactive<Picture>({ visual_focus: '', readable_text: '', video_prompt: '', start_visual: '', end_visual: '', audio_prompt: '', negative_prompt: '' });
const performance = reactive<ShotPerformanceNote[]>([]);
const loaded = ref(false);
let original = '';
const snapshot = () => JSON.stringify([picture, performance, transfer]);
const saving = ref(false);
const error = ref('');

type SeamDraft = { kind: string; continuity: string; motivation: string; group_merge: string; handoff: string };
const seam = reactive<SeamDraft>({
  kind: props.shot.transition_in?.kind ?? 'hard_cut',
  continuity: props.shot.transition_in?.continuity ?? 'narrative',
  motivation: props.shot.transition_in?.motivation ?? '',
  group_merge: props.shot.transition_in?.group_merge ?? '',
  handoff: props.shot.transition_in?.handoff ?? '',
});
const isPixelSeam = computed(() => seam.continuity === 'pixel_frame' || seam.continuity === 'pixel_video');
const proposals = props.shot.proposals ?? [];

const postureOptions: { value: Posture; label: string }[] = [
  { value: 'stand', label: zh ? '站' : 'stand' },
  { value: 'sit', label: zh ? '坐' : 'sit' },
  { value: 'lie', label: zh ? '躺' : 'lie' },
];
const spatial = reactive({
  space_id: props.shot.spatial_intent?.space_id ?? props.shot.spatial?.space_id ?? '',
  camera_station_id: props.shot.spatial_intent?.camera_station_id ?? '',
  camera_target_id: props.shot.spatial_intent?.camera_target_id ?? '',
  camera_end_station_id: props.shot.spatial_intent?.camera_end_station_id ?? '',
  camera_end_target_id: props.shot.spatial_intent?.camera_end_target_id ?? '',
  lens_mm: props.shot.spatial_intent?.lens_mm ?? 35,
  aspect_ratio: props.shot.spatial_intent?.aspect_ratio ?? 0.5625,
  axis_from_ref: props.shot.spatial_intent?.axis_from_ref ?? '',
  axis_to_ref: props.shot.spatial_intent?.axis_to_ref ?? '',
  entersText: (props.shot.spatial_intent?.enters ?? []).join(', '),
  exitsText: (props.shot.spatial_intent?.exits ?? []).join(', '),
  subjects: [] as SubjectDraft[],
});
const entryMarks = new Map((props.shot.spatial_intent?.entry_marks ?? []).map((s) => [s.character_id, s]));
const exitMarks = new Map((props.shot.spatial_intent?.exit_marks ?? []).map((s) => [s.character_id, s]));
for (const cast of props.shot.cast_looks ?? []) {
  const entry = entryMarks.get(cast.character_id);
  const exit = exitMarks.get(cast.character_id);
  spatial.subjects.push({
    character_id: cast.character_id,
    anchor_id: entry?.anchor_id ?? '',
    exit_anchor_id: exit?.anchor_id ?? '',
    posture: entry?.posture ?? 'stand',
    exit_posture: exit?.posture ?? entry?.posture ?? 'stand',
    gaze_ref: entry?.gaze_ref ?? '',
    entry,
    exit,
  });
}

// Derived camera anchors mark a shot whose scene has staging.
const staged = (props.shot.spatial_intent?.camera_station_id ?? '').startsWith('V_');
const framed = ref<string[]>([...(props.shot.spatial_intent?.framed ?? [])]);
const side = ref(props.shot.spatial_intent?.side || 'front');
const sideFixed = computed(() => framed.value.length > 1 || ['wide', 'extreme_wide'].includes(draft.shot_size));
const people = ref<{ id: string; name: string }[]>(framed.value.map((id) => ({ id, name: id })));

async function loadSource() {
  const pipe = (await api.gen.scriptParseGetPipeline(props.episodeId)).script_pipeline;
  const source = pipe?.shot_list?.find((row) => row.shot_id === props.shot.id);
  if (!source) return;
  for (const key of PICTURE) picture[key] = source[key] ?? '';
  performance.splice(0, performance.length, ...(source.performance ?? []).map((row) => ({ ...row })));
  Object.assign(transfer, source.prop_transfer ?? {});
  const propNames = new Map((pipe.entity_registry?.props ?? []).map((row) => [row.prop_id, row.name]));
  shotProps.value = (source.prop_ids ?? []).map((id) => ({ id, name: propNames.get(id) || id }));
  original = snapshot();
  loaded.value = true;
  const staging = pipe?.scene_artifacts?.[source.scene_id ?? '']?.staging;
  const ids = new Set([
    ...(staging?.positions ?? []).map((row) => row.character_id),
    ...(staging?.moves ?? []).map((row) => row.character_id),
    ...(source.cast_bindings ?? []).map((row) => row.character_id),
    ...framed.value,
  ]);
  const names = new Map((pipe?.entity_registry?.characters ?? []).map((row) => [row.character_id, row.name]));
  people.value = [...ids].map((id) => ({ id, name: names.get(id) || id }));
}
const personName = (id: string) => people.value.find((person) => person.id === id)?.name ?? id;
void loadSource().catch((e) => { error.value = e instanceof Error ? e.message : String(e); });

function pictureChanges(): Partial<ShotProductionEditPayload> {
  if (!loaded.value || snapshot() === original) return {};
  const [before, notes, previousTransfer] = JSON.parse(original) as [Picture, ShotPerformanceNote[], typeof transfer];
  const changed: Partial<ShotProductionEditPayload> = {};
  for (const key of PICTURE) if (picture[key] !== before[key]) changed[key] = picture[key];
  if (JSON.stringify(performance) !== JSON.stringify(notes)) changed.performance = [...performance];
  if (JSON.stringify(previousTransfer) !== JSON.stringify(transfer)) {
    changed.prop_transfer = transfer.prop_id ? { ...transfer } : null;
  }
  return changed;
}

function continuityPayload(): Pick<ShotProductionEditPayload, 'transition_in' | 'spatial_intent'> {
  const transition: ShotTransition = {
    kind: (seam.kind || 'hard_cut') as ShotTransition['kind'],
    continuity: (seam.continuity || 'narrative') as ShotTransition['continuity'],
    motivation: seam.motivation.trim(),
    handoff: seam.handoff.trim(),
  };
  if (seam.group_merge) transition.group_merge = seam.group_merge as ShotTransition['group_merge'];
  if (staged) {
    return {
      transition_in: transition,
      spatial_intent: { ...props.shot.spatial_intent!, framed: framed.value, side: side.value },
    };
  }
  const { entry_marks, exit_marks } = marksFromDrafts(spatial.subjects);
  const intent: ShotSpatialIntent = {
    space_id: spatial.space_id.trim(),
    camera_station_id: spatial.camera_station_id.trim(),
    camera_target_id: spatial.camera_target_id.trim(),
    camera_end_station_id: spatial.camera_end_station_id.trim() || undefined,
    camera_end_target_id: spatial.camera_end_target_id.trim() || undefined,
    lens_mm: Number(spatial.lens_mm) || 35,
    aspect_ratio: Number(spatial.aspect_ratio) || 0.5625,
    axis_from_ref: spatial.axis_from_ref.trim() || undefined,
    axis_to_ref: spatial.axis_to_ref.trim() || undefined,
    entry_marks,
    exit_marks,
    enters: splitList(spatial.entersText),
    exits: splitList(spatial.exitsText),
  };
  const hasSpatial = Boolean(intent.space_id || intent.camera_station_id || intent.camera_target_id || entry_marks.length);
  return { transition_in: transition, spatial_intent: hasSpatial ? intent : null };
}
async function save() {
  if (transfer.prop_id && (!transfer.from || !transfer.to || transfer.from === transfer.to)) {
    error.value = zh ? '请选择不同的交出者和接收者' : 'Choose a different giver and receiver';
    return;
  }
  const duration = Number(draft.duration_sec);
  if (!(duration > 0)) {
    error.value = zh ? '时长必须大于 0' : 'Duration must be greater than 0';
    return;
  }
  if (isPixelSeam.value && !seam.motivation.trim()) {
    error.value = zh ? '像素接续必须写明动机：为什么这一刀必须共用真实画面' : 'Pixel continuity needs a written motivation';
    return;
  }
  saving.value = true;
  error.value = '';
  try {
    await api.production.editShot(props.episodeId, props.shot.id, {
      ...draft,
      ...pictureChanges(),
      duration_sec: duration,
      ...continuityPayload(),
    });
    toast.success(zh
      ? '镜头已保存；制作方案需要重新确认后，镜头组才能重新生成'
      : 'Shot saved; reconfirm the production plan before the shot group can regenerate');
    emit('saved');
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    saving.value = false;
  }
}
</script>

<style scoped>
.lv-shot-edit { display: grid; gap: 10px; }
.lv-shot-edit label { display: grid; gap: 4px; color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.lv-shot-edit__row { display: grid; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); gap: 10px; }
.lv-shot-edit input,
.lv-shot-edit select,
.lv-shot-edit textarea { width: 100%; padding: 7px 9px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); background: var(--panel); color: var(--ink); font: inherit; resize: vertical; }
.lv-shot-edit__cast { display: flex; flex-wrap: wrap; gap: 12px; }
.lv-shot-edit .lv-shot-edit__cast label { display: flex; align-items: center; gap: 6px; }
.lv-shot-edit .lv-shot-edit__cast input { width: auto; }
.lv-shot-edit__note { margin: 0; color: var(--dq-label-tertiary); font-size: var(--film-text-2xs); line-height: 1.6; }
.lv-shot-edit__error { margin: 0; color: var(--dq-danger); font-size: var(--film-text-xs); }
.lv-shot-edit__actions { display: flex; justify-content: flex-end; gap: 8px; }
.lv-shot-edit__seam { display: grid; gap: 8px; margin: 0; padding: 10px; border: 1px solid var(--line); border-radius: var(--film-radius-sm); }
.lv-shot-edit__seam legend,
.lv-shot-edit__legend { padding: 0 4px; color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.lv-shot-edit__subject { display: grid; grid-template-columns: minmax(90px, 1fr) repeat(2, minmax(100px, 1.4fr)) repeat(2, max-content) repeat(2, minmax(100px, 1.4fr)); gap: 6px; align-items: center; }
.lv-shot-edit__subject-name { overflow: hidden; text-overflow: ellipsis; color: var(--ink); font-size: var(--film-text-2xs); }
.lv-shot-edit__proposals { margin: 0; padding-left: 18px; color: var(--dq-label-secondary); font-size: var(--film-text-2xs); line-height: 1.7; }
</style>
