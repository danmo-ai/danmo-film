import type { CharacterMarkIntent } from '@/types';

export type Posture = 'stand' | 'sit' | 'lie';

export interface SubjectDraft {
  character_id: string;
  anchor_id: string;
  exit_anchor_id: string;
  posture: Posture;
  exit_posture: Posture;
  gaze_ref: string;
  /** The saved marks: what the form does not edit is written back from them. */
  entry?: CharacterMarkIntent;
  exit?: CharacterMarkIntent;
}

export function splitList(text: string): string[] {
  return text.split(/[,，、]/).map((s) => s.trim()).filter(Boolean);
}

export function marksFromDrafts(subjects: SubjectDraft[]): {
  entry_marks: CharacterMarkIntent[];
  exit_marks: CharacterMarkIntent[];
} {
  const entry_marks = subjects
    .filter((s) => s.anchor_id || s.gaze_ref || s.entry?.worn_props?.length)
    .map((s) => ({
      character_id: s.character_id,
      anchor_id: s.anchor_id.trim(),
      posture: s.posture,
      gaze_ref: s.gaze_ref.trim() || undefined,
      worn_props: s.entry?.worn_props,
    }));
  // The server reads exit marks as the whole cast, so one change lists everyone.
  const changes = subjects.some((s) => s.exit_anchor_id.trim() || s.exit_posture !== s.posture);
  const exit_marks = subjects
    .filter((s) => changes && (s.exit_anchor_id.trim() || s.anchor_id.trim()))
    .map((s) => ({
      character_id: s.character_id,
      anchor_id: s.exit_anchor_id.trim() || s.anchor_id.trim(),
      posture: s.exit_posture,
      gaze_ref: s.gaze_ref.trim() || undefined,
      worn_props: s.exit?.worn_props,
    }));
  return { entry_marks, exit_marks };
}
