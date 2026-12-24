import assert from 'node:assert/strict';
import { promptSections } from './promptSections';

const sections = promptSections(`场景锁定：地点 病房；时间 夜

本片由 2 个镜头硬切组成，按下面的时间顺序切换：不要叠化。

镜头 1（0–1.4 秒）
镜头：中景，平视
画面：周敏抬头`);

assert.deepEqual(sections[0], { title: '', rows: [{ label: '场景锁定', text: '地点 病房；时间 夜' }] });
assert.equal(sections[1]!.rows[0]!.label, '', 'a sentence with a late colon stays a paragraph');
assert.equal(sections[2]!.title, '镜头 1（0–1.4 秒）');
assert.deepEqual(sections[2]!.rows.map((row) => row.label), ['镜头', '画面']);
console.log('promptSections.unit: ok');
