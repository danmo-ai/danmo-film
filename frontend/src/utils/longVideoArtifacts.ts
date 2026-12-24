import type {
  ScriptContinuityIssue,
  ScriptContinuityState,
  ScriptPipeline,
  ScriptRuleFinding,
  ScriptSceneArtifact,
  ScriptSceneBeat,
  ScriptSceneCastState,
  ScriptSceneIndexEntry,
  ScriptShotListItem,
} from '@/types';

export interface StoryBeatProjection {
  beat: ScriptSceneBeat;
  /** Shots are related exclusively by shot.source_beat_ids. */
  shots: ScriptShotListItem[];
}

export interface StorySceneProjection {
  sceneId: string;
  scene: ScriptSceneIndexEntry | null;
  artifact: ScriptSceneArtifact | null;
  heading: string;
  beats: StoryBeatProjection[];
  /** Same-scene shots which do not reference any known beat. */
  unlinkedShots: ScriptShotListItem[];
  continuity: {
    story_time?: string;
    location_id?: string;
    location_look_id?: string;
    cast_present?: string[];
    weather?: string;
    light?: string;
    atmosphere?: string;
    cast_state?: ScriptSceneCastState[];
    set_dressing?: string;
    space_id?: string;
  } | null;
}

export interface StoryDialogueProjection {
  sceneId: string;
  sceneHeading: string;
  shotId: string;
  lineIndex: number;
  speakerId: string;
  speakerName: string;
  text: string;
  kind: string;
  visibility: string;
}

export type StoryIssueSource = 'story_review' | 'rule_findings' | 'continuity';

export interface StoryIssueProjection {
  id: string;
  source: StoryIssueSource;
  severity: string;
  status: string;
  sceneId: string;
  artifactId: string;
  fieldPath: string;
  problem: string;
  repairInstruction: string;
  evidenceQuote: string;
  sourceStartLine?: number;
  sourceEndLine?: number;
  action: string;
  needsLlm: boolean | null;
  raw: ScriptContinuityIssue | ScriptRuleFinding | import('@/types').ScriptAuditIssue;
}

export interface StoryIssueSummary {
  total: number;
  open: number;
  resolved: number;
  accepted: number;
  bySource: Record<StoryIssueSource, number>;
  bySeverity: Record<string, number>;
}

export interface StoryProjection {
  scenes: StorySceneProjection[];
  dialogues: StoryDialogueProjection[];
  issues: StoryIssueProjection[];
  issueSummary: StoryIssueSummary;
  /** Shots without a recognised source beat, retained for diagnostics rather than hidden. */
  orphanShots: ScriptShotListItem[];
  linkedShotCount: number;
  hypothesisCount: number;
  openQuestionCount: number;
}


function text(value: unknown): string {
  return typeof value === 'string' ? value.trim() : '';
}

function finiteLine(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) ? value : undefined;
}

/** Display a source range without manufacturing missing line numbers. */
export function formatSourceLines(start?: number | null, end?: number | null): string {
  const from = finiteLine(start);
  const to = finiteLine(end);
  if (from == null && to == null) return '';
  if (from != null && to != null && from !== to) return `L${from}–L${to}`;
  return `L${from ?? to}`;
}

export function dialogueVisibilityLabel(visibility?: string | null, locale = 'zh'): string {
  const value = text(visibility).toLowerCase();
  const zh = locale.toLowerCase().startsWith('zh');
  const labels: Record<string, [string, string]> = {
    on_camera: ['画内', 'On camera'],
    off_camera: ['画外', 'Off camera'],
    offscreen: ['画外', 'Offscreen'],
    voiceover: ['旁白 / 画外音', 'Voiceover'],
    unknown: ['画内外未确认', 'Visibility unknown'],
  };
  const label = labels[value];
  if (label) return label[zh ? 0 : 1];
  return value || (zh ? '未记录' : 'Not recorded');
}

export function dialogueSpeechKind(kind?: string | null): string {
  return text(kind) || 'dialogue';
}

export function dialogueSpeechKindLabel(kind?: string | null, locale = 'zh'): string {
  const value = dialogueSpeechKind(kind);
  const zh = locale.toLowerCase().startsWith('zh');
  if (value === 'voiceover') return zh ? '旁白' : 'Voiceover';
  if (value === 'dialogue') return zh ? '对白' : 'Dialogue';
  return value;
}

function emptyIssueSummary(): StoryIssueSummary {
  return {
    total: 0,
    open: 0,
    resolved: 0,
    accepted: 0,
    bySource: { story_review: 0, rule_findings: 0, continuity: 0 },
    bySeverity: {},
  };
}

export function summarizeStoryIssues(issues: StoryIssueProjection[]): StoryIssueSummary {
  const summary = emptyIssueSummary();
  for (const issue of issues) {
    summary.total += 1;
    if (issue.status === 'resolved') summary.resolved += 1;
    else if (issue.status === 'accepted') summary.accepted += 1;
    else summary.open += 1;
    summary.bySource[issue.source] += 1;
    const severity = issue.severity || 'unspecified';
    summary.bySeverity[severity] = (summary.bySeverity[severity] ?? 0) + 1;
  }
  return summary;
}

function episodeIssue(
  raw: StoryIssueProjection['raw'],
  source: StoryIssueSource,
  index: number,
): StoryIssueProjection {
  const finding = raw as ScriptRuleFinding;
  const continuity = raw as ScriptContinuityIssue;
  const baseId = 'finding_id' in raw ? raw.finding_id : raw.issue_id;
  const sourceStartLine = 'source_start_line' in raw ? finiteLine(raw.source_start_line) : undefined;
  const sourceEndLine = 'source_end_line' in raw ? finiteLine(raw.source_end_line) : undefined;
  return {
    id: text(baseId) || `${source}:${index + 1}`,
    source,
    severity: text(raw.severity),
    status: text(raw.status),
    sceneId: text(continuity.scene_id),
    artifactId: text('artifact_id' in raw ? raw.artifact_id : undefined),
    fieldPath: text(raw.field_path),
    problem: text(raw.problem),
    repairInstruction: text(raw.repair_instruction),
    evidenceQuote: text(raw.evidence_quote),
    sourceStartLine,
    sourceEndLine,
    action: text(raw.action),
    needsLlm: source === 'rule_findings' ? Boolean(finding.needs_llm) : null,
    raw,
  };
}

/** The current pipeline does not store review records. */
export function buildStoryIssueProjection(_pipeline?: ScriptPipeline | null): StoryIssueProjection[] {
  return [];
}

/**
 * Story hierarchy is Scene -> Beat -> related Shot. ShotGroups deliberately do
 * not participate. A shot can appear under multiple beats when it cites them.
 */
export function buildStoryProjection(pipeline?: ScriptPipeline | null): StoryProjection {
  if (!pipeline) {
    return {
      scenes: [],
      dialogues: [],
      issues: [],
      issueSummary: emptyIssueSummary(),
      orphanShots: [],
      linkedShotCount: 0,
      hypothesisCount: 0,
      openQuestionCount: 0,
    };
  }

  const sceneOrder: string[] = [];
  const sceneById = new Map<string, ScriptSceneIndexEntry>();
  for (const scene of pipeline.scene_index ?? []) {
    const id = text(scene.scene_id);
    if (!id || sceneById.has(id)) continue;
    sceneById.set(id, scene);
    sceneOrder.push(id);
  }
  const artifacts = pipeline.scene_artifacts ?? {};
  for (const [key, artifact] of Object.entries(artifacts)) {
    const id = text(artifact?.scene_id) || text(key);
    if (!id || sceneById.has(id) || sceneOrder.includes(id)) continue;
    sceneOrder.push(id);
  }

  const beatScene = new Map<string, string>();
  for (const sceneId of sceneOrder) {
    const artifact = artifacts[sceneId] ?? Object.values(artifacts).find((row) => row?.scene_id === sceneId) ?? null;
    for (const beat of artifact?.analysis?.beats ?? []) {
      const beatId = text(beat.beat_id);
      if (beatId && !beatScene.has(beatId)) beatScene.set(beatId, sceneId);
    }
  }

  const shotsByBeat = new Map<string, ScriptShotListItem[]>();
  const linkedShotIds = new Set<string>();
  for (const shot of pipeline.shot_list ?? []) {
    for (const rawBeatId of shot.source_beat_ids ?? []) {
      const beatId = text(rawBeatId);
      if (!beatScene.has(beatId)) continue;
      const rows = shotsByBeat.get(beatId) ?? [];
      if (!rows.some((row) => row.shot_id === shot.shot_id)) rows.push(shot);
      shotsByBeat.set(beatId, rows);
      linkedShotIds.add(shot.shot_id);
    }
  }

  const scenes: StorySceneProjection[] = sceneOrder.map((sceneId) => {
    const scene = sceneById.get(sceneId) ?? null;
    const artifact = artifacts[sceneId] ?? Object.values(artifacts).find((row) => row?.scene_id === sceneId) ?? null;
    const breakdown = artifact?.breakdown;
    const beats = (artifact?.analysis?.beats ?? []).map((beat) => ({
      beat,
      shots: shotsByBeat.get(beat.beat_id) ?? [],
    }));
    const linkedInScene = new Set(beats.flatMap((entry) => entry.shots.map((shot) => shot.shot_id)));
    const unlinkedShots = (pipeline.shot_list ?? []).filter(
      (shot) => shot.scene_id === sceneId && !linkedInScene.has(shot.shot_id),
    );
    return {
      sceneId,
      scene,
      artifact,
      heading: text(scene?.heading) || text(artifact?.breakdown?.heading) || sceneId,
      beats,
      unlinkedShots,
      continuity: breakdown
        ? {
            story_time: breakdown.story_time,
            location_id: breakdown.location_id,
            location_look_id: breakdown.location_look_id,
            cast_present: breakdown.cast_present,
            weather: breakdown.weather,
            light: breakdown.light,
            atmosphere: breakdown.atmosphere,
            cast_state: breakdown.cast_state,
            set_dressing: breakdown.set_dressing,
            space_id: breakdown.space_id,
          }
        : null,
    };
  });

  const sceneHeadings = new Map(scenes.map((scene) => [scene.sceneId, scene.heading]));
  const characterNames = new Map(
    (pipeline.entity_registry?.characters ?? []).map((row) => [text(row.character_id), text(row.name)]),
  );
  const dialogues: StoryDialogueProjection[] = [];
  for (const shot of pipeline.shot_list ?? []) {
    const sceneId = text(shot.scene_id) || beatScene.get(text(shot.source_beat_ids?.[0])) || '';
    const lines = shot.dialogue_lines ?? [];
    lines.forEach((line, lineIndex) => {
      const lineText = text(line?.text);
      if (!lineText) return;
      const kind = dialogueSpeechKind(line?.kind);
      const speakerId = kind === 'voiceover' ? '' : text(line?.speaker_id);
      dialogues.push({
        sceneId,
        sceneHeading: sceneHeadings.get(sceneId) || sceneId,
        shotId: text(shot.shot_id),
        lineIndex,
        speakerId,
        speakerName: kind === 'voiceover' ? '' : (characterNames.get(speakerId) || speakerId),
        text: lineText,
        kind,
        visibility: text(line?.visibility),
      });
    });
  }
  const issues = buildStoryIssueProjection(pipeline);
  return {
    scenes,
    dialogues,
    issues,
    issueSummary: summarizeStoryIssues(issues),
    orphanShots: (pipeline.shot_list ?? []).filter((shot) => !linkedShotIds.has(shot.shot_id)),
    linkedShotCount: linkedShotIds.size,
    hypothesisCount: 0,
    openQuestionCount: pipeline.story_map?.open_questions?.length ?? 0,
  };
}

export function buildStorySceneProjection(pipeline?: ScriptPipeline | null): StorySceneProjection[] {
  return buildStoryProjection(pipeline).scenes;
}

export function storyIssueSourceLabel(source: StoryIssueSource, locale = 'zh'): string {
  const zh = locale.toLowerCase().startsWith('zh');
  const labels: Record<StoryIssueSource, [string, string]> = {
    story_review: ['故事审校', 'Story review'],
    rule_findings: ['规则检查', 'Rule findings'],
    continuity: ['连续性问题', 'Continuity issues'],
  };
  return labels[source][zh ? 0 : 1];
}

