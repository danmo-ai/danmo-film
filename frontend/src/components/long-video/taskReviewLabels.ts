export const taskReviewLabels = {
  zh: {
    startReview: '开始审校',
    runShots: '生成分镜',
    blockers: '{n} 个阻断',
    issues: '{n} 个待处理问题',
    moreIssues: '另有 {n} 个问题',
    narrative: '故事梗概与冲突',
    entities: '角色与场景摘要',
    noConflict: '未提供核心冲突。',
    noDescription: '暂无详细描述。',
    looksCount: '{n} 套装扮',
    looks: '装扮',
    sceneLooks: '场景变体',
    issueList: '问题与修复建议',
    noIssues: '没有待处理问题。',
    shotOverview: '镜头概览',
    shotDetails: '选中镜头',
    selectShot: '选择镜头查看简要信息',
    purpose: '叙事目的',
    duration: '时长',
    missingPack: '缺少生成提示词',
    missingCast: '缺少出场角色绑定',
    shotIssue: '需要补全',
    editInEpisode: '复杂修改请前往分集编辑',
    openEpisode: '打开分集编辑',
    saveEnding: '保存结尾摘要',
    savingEnding: '正在保存…',
    saveBeforeApprove: '修改结尾摘要后，请先保存；批准会同时保存当前摘要。',
    scope: '本次范围',
    promptPreview: '高级：查看请求与提示词',
  },
  en: {
    startReview: 'Start review',
    runShots: 'Generate shots',
    blockers: '{n} blockers',
    issues: '{n} open issues',
    moreIssues: '{n} more issues',
    narrative: 'Logline and conflict',
    entities: 'Character and location summary',
    noConflict: 'No core conflict provided.',
    noDescription: 'No detailed description yet.',
    looksCount: '{n} looks',
    looks: 'Looks',
    sceneLooks: 'Location variants',
    issueList: 'Issues and repair suggestions',
    noIssues: 'No open issues.',
    shotOverview: 'Shot overview',
    shotDetails: 'Selected shot',
    selectShot: 'Select a shot for concise details',
    purpose: 'Purpose',
    duration: 'Duration',
    missingPack: 'Missing generation prompts',
    missingCast: 'Missing cast bindings',
    shotIssue: 'Needs completion',
    editInEpisode: 'Open the episode for complex edits',
    openEpisode: 'Open episode editor',
    saveEnding: 'Save ending summary',
    savingEnding: 'Saving…',
    saveBeforeApprove: 'Save ending edits, or approve to save and approve together.',
    scope: 'Run scope',
    promptPreview: 'Advanced: request and prompt preview',
  },
} as const;

export type TaskReviewLabelKey = keyof typeof taskReviewLabels.zh;

export function taskReviewLabel(
  locale: string,
  key: TaskReviewLabelKey,
  params: Record<string, string | number> = {},
): string {
  const language = locale.toLowerCase().startsWith('en') ? 'en' : 'zh';
  let text: string = taskReviewLabels[language][key] || taskReviewLabels.zh[key];
  for (const [name, value] of Object.entries(params)) {
    text = text.split(`{${name}}`).join(String(value));
  }
  return text;
}
