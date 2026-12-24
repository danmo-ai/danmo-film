/**
 * Run: npx tsx frontend/src/utils/longVideoMarks.unit.ts
 */
import { marksFromDrafts, type SubjectDraft } from './longVideoMarks';

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg);
}

const saved: SubjectDraft = {
  character_id: 'chr_he',
  anchor_id: 'mark_piano',
  exit_anchor_id: 'mark_piano',
  posture: 'stand',
  exit_posture: 'stand',
  gaze_ref: '',
  entry: { character_id: 'chr_he', anchor_id: 'mark_piano', worn_props: ['prp_glasses'] },
  exit: { character_id: 'chr_he', anchor_id: 'mark_piano' },
};

const untouched = marksFromDrafts([saved]);
assert(untouched.entry_marks[0].worn_props?.join() === 'prp_glasses', 'a save keeps worn props');
assert(untouched.exit_marks[0].worn_props === undefined, 'an unwritten exit still inherits');

console.log('longVideoMarks ok');
