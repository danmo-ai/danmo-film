/** Split a compiled generation prompt into the blocks it was assembled from. */
export interface PromptSection {
  /** Set for a per-shot block. */
  title: string;
  rows: Array<{ label: string; text: string }>;
}

const SHOT_TITLE = /^(镜头|Shot)\s*\d+/;
const LABELLED = /^([^：:（()，,。.]{1,16})[：:]\s*(.+)$/;

export function promptSections(prompt: string): PromptSection[] {
  return prompt.split(/\n\s*\n/).map((block) => {
    const lines = block.split('\n').map((line) => line.trim()).filter(Boolean);
    const title = lines.length > 1 && SHOT_TITLE.test(lines[0]!) ? lines.shift()! : '';
    const rows = lines.map((line) => {
      const match = LABELLED.exec(line);
      return match ? { label: match[1]!.trim(), text: match[2]! } : { label: '', text: line };
    });
    return { title, rows };
  }).filter((section) => section.rows.length);
}
