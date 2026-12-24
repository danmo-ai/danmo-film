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
  handPropsText: 'prp_pencil',
  entry: { character_id: 'chr_he', anchor_id: 'mark_piano', hand_props: ['prp_pencil'], worn_props: ['prp_glasses'] },
  exit: { character_id: 'chr_he', anchor_id: 'mark_piano', hand_props: [] },
};

const untouched = marksFromDrafts([saved]);
assert(untouched.entry_marks[0].worn_props?.join() === 'prp_glasses', 'a save keeps worn props');
assert(untouched.exit_marks[0].hand_props?.length === 0, 'a save keeps a put-down written on the exit');
assert(untouched.exit_marks[0].worn_props === undefined, 'an unwritten exit still inherits');

const taken = marksFromDrafts([{ ...saved, handPropsText: 'prp_glasses:right' }]);
assert(taken.entry_marks[0].worn_props?.length === 0, 'a prop moved to the hand is no longer worn');
assert(taken.exit_marks[0].hand_props?.join() === 'prp_glasses:right', 'an edited hand applies to the whole shot');

console.log('longVideoMarks ok');
