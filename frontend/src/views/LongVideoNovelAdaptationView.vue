<template>
  <div class="novel-workspace">
    <header class="novel-workspace__header">
      <div class="novel-workspace__heading">
        <DqButton type="text" size="sm" class="novel-workspace__back" @click="backToSeries">← {{ $tt('common.back') }}</DqButton>
        <span class="film-eyebrow">{{ seriesTitle || $tt('video.filmSeries') }} · {{ $tt('video.novelWorkspaceTitle') }}</span>
        <h1>{{ $tt('video.novelWorkspaceTitle') }}</h1>
        <p>{{ $tt('video.novelWorkspaceLead') }}</p>
      </div>
      <div class="novel-workspace__header-tools">
        <DqButton size="sm" :loading="refreshing" :disabled="busy || Boolean(incompatible)" @click="refresh(true)">{{ $tt('gallery.refresh') }}</DqButton>
        <div class="novel-workspace__progress" :aria-label="$tt('video.filmWorkflowProgress')">
          <strong>{{ completedStageCount }}<span>/5</span></strong>
          <span>{{ copy('工作流就绪', 'Stages ready') }}</span>
        </div>
      </div>
    </header>

    <DqAlert v-if="incompatible" type="error" :closable="false" :title="$tt('video.novelLegacyIncompatible')" />
    <DqAlert v-else-if="loadError && !hasWorkspaceData" type="error" :closable="false" :title="$tt('video.longVideoSeriesLoadFailed')">
      <p class="novel-workspace__alert-detail">{{ loadError }}</p>
      <DqButton size="sm" :loading="refreshing" @click="initialize">{{ $tt('video.filmRetry') }}</DqButton>
    </DqAlert>
    <DqAlert v-else-if="error" type="error" :closable="false" :title="error" role="alert" />
    <DqAlert v-else-if="notice" type="success" closable :title="notice" @close="notice = ''" />

    <div v-if="!incompatible" class="novel-workspace__shell">
      <aside class="novel-workspace__rail" :aria-label="$tt('video.filmWorkflowProgress')">
        <div class="novel-workspace__rail-head">
          <span>{{ copy('改编流程', 'Adaptation flow') }}</span>
          <small>{{ copy('随时继续，状态来自服务端', 'Resume from server state') }}</small>
        </div>
        <nav class="novel-workspace__steps">
          <button
            v-for="(step, i) in workspace.stages"
            :key="step.id"
            type="button"
            class="novel-workspace__step"
            :class="{ 'is-active': activeStage === step.id }"
            :aria-current="activeStage === step.id ? 'step' : undefined"
            @click="navigateTo(step.id)"
          >
            <span class="novel-workspace__step-number" :data-status="step.status">{{ step.status === 'ready' ? '✓' : String(i + 1).padStart(2, '0') }}</span>
            <span class="novel-workspace__step-copy">
              <strong>{{ $tt(stageTranslationKeys[step.id]) }}</strong>
              <small>{{ stepStatusLabel(step) }}</small>
            </span>
            <span v-if="step.blockers" class="novel-workspace__step-alert" :aria-label="$tt('video.novelBibleBlockers')">{{ step.blockers }}</span>
          </button>
        </nav>
        <DqButton v-if="activeStage !== workspace.resumeStage" type="text" size="sm" class="novel-workspace__resume" @click="navigateTo(workspace.resumeStage)">
          {{ copy('继续未完成步骤', 'Continue where I left off') }} <span aria-hidden="true">→</span>
        </DqButton>
      </aside>

      <main class="novel-workspace__main" :aria-busy="busy || refreshing">
        <div v-if="refreshing && !hasWorkspaceData" class="novel-workspace__loading" role="status">
          <span class="novel-workspace__spinner" aria-hidden="true" />
          <strong>{{ $tt('common.loading') }}</strong>
          <p>{{ copy('正在恢复原著、圣经、大纲与锁本…', 'Restoring source, bible, outline and locked scripts…') }}</p>
        </div>

        <!-- 0. Source -->
        <template v-else-if="activeStage === 'source'">
          <header class="novel-workspace__stage-head">
            <div><span class="novel-workspace__stage-index">01 / {{ $tt('video.novelStepSource') }}</span><h2>{{ $tt('video.novelImportTitle') }}</h2></div>
            <DqButton v-if="selectedSource" type="text" size="sm" @click="sourceComposerOpen = !sourceComposerOpen">{{ sourceComposerOpen ? $tt('common.close') : copy('导入新原著', 'Import another source') }}</DqButton>
          </header>
          <div class="novel-workspace__stage-layout" :class="{ 'has-inspector': selectedSource }">
            <div class="novel-workspace__editor">
              <form v-if="sourceComposerOpen || !selectedSource" class="novel-workspace__form" @submit.prevent="importSource">
                <div class="novel-workspace__form-intro">
                  <span class="novel-workspace__icon" aria-hidden="true">Aa</span>
                  <div><h3>{{ copy('从正文开始', 'Start with the manuscript') }}</h3><p>{{ copy('TXT / Markdown · UTF-8 · 至少 50 字', 'TXT / Markdown · UTF-8 · at least 50 characters') }}</p></div>
                </div>
                <label class="novel-workspace__field"><span>{{ $tt('video.novelNovelTitle') }}</span><input v-model="novelTitle" class="dq-input" maxlength="100" :placeholder="copy('可选；文件名会作为默认名称', 'Optional; the filename is used by default')" /></label>
                <label class="novel-workspace__field novel-workspace__field--grow"><span>{{ copy('小说正文', 'Manuscript') }}</span><textarea v-model="novelText" rows="14" :placeholder="$tt('video.novelImportPlaceholder')" /></label>
                <div class="novel-workspace__text-meta"><span>{{ novelTextLength.toLocaleString() }} {{ copy('字符', 'characters') }}</span><span>{{ copy('按「第X章」或「Chapter N」拆章；没有标题时保留为全文', 'Splits on “第X章” or “Chapter N”; unmarked text remains one chapter') }}</span></div>
                <div class="novel-workspace__actions">
                  <DqButton type="primary" :loading="busy" :disabled="!novelText.trim()" @click="importSource">{{ $tt('video.novelImportButton') }}</DqButton>
                  <DqButton :disabled="busy" @click="fileInput?.click()">{{ $tt('video.novelImportFile') }}</DqButton>
                  <input ref="fileInput" type="file" accept=".txt,.md,text/plain,text/markdown" hidden @change="importFile" />
                </div>
              </form>

              <section v-if="selectedSource" class="novel-workspace__current">
                <div class="novel-workspace__section-title"><div><span class="film-eyebrow">{{ copy('当前原著', 'Current source') }}</span><h3>{{ sourceTitle(selectedSource) }}</h3></div><span class="novel-workspace__status" :data-tone="statusTone(selectedSource.status)">{{ statusLabel(selectedSource.status) }}</span></div>
                <div class="novel-workspace__metrics"><div><strong>{{ sourceChapterCount }}</strong><span>{{ $tt('video.novelChapters') }}</span></div></div>
                <details v-if="selectedArtifact('source')?.bodyText" class="novel-workspace__artifact-body" open><summary>{{ copy('原著索引内容', 'Source index content') }}<small>JSON</small></summary><pre>{{ selectedArtifact('source')?.bodyText }}</pre></details>
                <p v-else-if="selectedArtifact('source')?.state === 'unsupported'" class="novel-workspace__empty">{{ copy('此原著没有可读取的产物引用；仅显示服务端已有元数据。', 'This source has no readable artifact reference; only server metadata is shown.') }}</p>
                <p v-else-if="selectedArtifact('source')?.state === 'error'" class="novel-workspace__inline-error">{{ selectedArtifact('source')?.error }}</p>
              </section>

              <section v-if="sources.length" class="novel-workspace__collection">
                <div class="novel-workspace__section-title"><div><h3>{{ copy('原著记录', 'Source records') }}</h3><p>{{ copy('选择已有记录，或导入新正文。', 'Select an existing record, or import new text.') }}</p></div><span class="novel-workspace__count">{{ sources.length }}</span></div>
                <div class="novel-workspace__records">
                  <button v-for="src in sources" :key="src.id" type="button" class="novel-workspace__record" :class="{ 'is-selected': sourceId === src.id }" @click="selectSource(src)">
                    <span class="novel-workspace__record-marker" aria-hidden="true" />
                    <span class="novel-workspace__record-copy"><strong>{{ sourceTitle(src) }}</strong><small>{{ src.id }}</small><span>{{ stateNumber(src, 'chapter_count') }} {{ $tt('video.novelChapters') }} · {{ formatUpdated(src.updated_at) }}</span></span>
                    <span class="novel-workspace__status" :data-tone="statusTone(src.status)">{{ statusLabel(src.status) }}</span>
                  </button>
                </div>
              </section>
              <div v-if="selectedSource" class="novel-workspace__next"><span>{{ copy('原著已就绪，可以提取事实与人物。', 'Source ready. Extract facts and characters next.') }}</span><DqButton type="primary" :disabled="busy" @click="navigateTo('bible')">{{ $tt('video.filmNextStep') }} →</DqButton></div>
            </div>
            <aside v-if="selectedSource" class="novel-workspace__inspector">
              <span class="film-eyebrow">{{ copy('不可变产物', 'Immutable artifact') }}</span><h3>{{ $tt('video.novelStepSource') }}</h3>
              <dl class="novel-workspace__metadata"><div><dt>artifact_id</dt><dd :title="selectedSource.id">{{ selectedSource.id }}</dd></div><div><dt>status</dt><dd>{{ selectedSource.status || missing }}</dd></div><div><dt>updated_at</dt><dd>{{ formatUpdated(selectedSource.updated_at) }}</dd></div></dl>
              <p class="novel-workspace__precaution"><strong>{{ copy('拆分说明', 'Splitting note') }}</strong>{{ copy('此处预览的是结构化产物索引。原文章节正文由服务端保存；界面不会用标题或元数据冒充正文。', 'This is the structured artifact index. Chapter text stays on the server; titles and metadata are never presented as manuscript content.') }}</p>
            </aside>
          </div>
        </template>

        <!-- 1. Bible -->
        <template v-else-if="activeStage === 'bible'">
          <header class="novel-workspace__stage-head"><div><span class="novel-workspace__stage-index">02 / {{ $tt('video.novelStepBible') }}</span><h2>{{ copy('建立可验证的原著圣经', 'Build a verifiable source bible') }}</h2><p>{{ copy('事实、人物、事件与疑点会绑定到所选原著。', 'Facts, characters, events and ambiguities bind to the selected source.') }}</p></div></header>
          <div v-if="!sourceId" class="novel-workspace__empty-state"><h3>{{ copy('先选择原著', 'Choose a source first') }}</h3><p>{{ copy('圣经需要一份已经导入的原著。', 'The bible needs an imported manuscript.') }}</p><DqButton type="primary" @click="navigateTo('source')">{{ $tt('video.novelStepSource') }}</DqButton></div>
          <div v-else class="novel-workspace__stage-layout" :class="{ 'has-inspector': selectedBible }">
            <div class="novel-workspace__editor">
              <div class="novel-workspace__context"><span>{{ copy('基于', 'Based on') }}</span><strong>{{ selectedSource ? sourceTitle(selectedSource) : sourceId }}</strong><button type="button" @click="navigateTo('source')">{{ copy('更换', 'Change') }}</button></div>
              <div class="novel-workspace__model"><label class="novel-workspace__field"><span>{{ $tt('video.novelModelLabel') }}</span><select v-model="model" class="dq-input" :disabled="busy"><option v-for="option in modelOptions" :key="option.value || 'default'" :value="option.value">{{ option.label }}</option></select></label><p v-if="modelWarning" class="novel-workspace__field-note">{{ modelWarning }}</p><DqButton type="primary" :loading="busy" :disabled="!sourceId" @click="extractBible">{{ $tt('video.novelExtractBible') }}</DqButton></div>

              <section v-if="selectedBible" class="novel-workspace__current">
                <div class="novel-workspace__section-title"><div><span class="film-eyebrow">{{ copy('当前圣经', 'Current bible') }}</span><h3>{{ selectedBible.id }}</h3></div><span class="novel-workspace__status" :data-tone="statusTone(selectedBible.status)">{{ statusLabel(selectedBible.status) }}</span></div>
                <div class="novel-workspace__metrics"><div><strong>{{ bibleEventCount ?? '—' }}</strong><span>{{ $tt('video.novelBibleEvents') }}</span></div><div><strong>{{ bibleCharacterCount ?? '—' }}</strong><span>{{ copy('人物', 'Characters') }}</span></div><div :class="{ 'has-blockers': stateNumber(selectedBible, 'blockers') > 0 }"><strong>{{ stateNumber(selectedBible, 'blockers') }}</strong><span>{{ $tt('video.novelBibleBlockers') }}</span></div></div>
                <div v-if="bibleFindings.length" class="novel-workspace__findings"><div class="novel-workspace__section-title"><h3>{{ $tt('video.novelFindings') }}</h3><span class="novel-workspace__count">{{ bibleFindings.length }}</span></div><article v-for="f in bibleFindings" :key="findingKey(f)" class="novel-workspace__finding" :data-severity="f.severity"><span>{{ f.severity }}</span><div><strong>{{ f.finding_id }}<small>{{ f.category }}</small></strong><p>{{ findingText(f) }}</p><small v-if="f.repair_instruction">{{ f.repair_instruction }}</small></div></article></div>
                <details v-if="selectedArtifact('bible')?.bodyText" class="novel-workspace__artifact-body" open><summary>{{ copy('圣经产物内容', 'Bible artifact content') }}<small>JSON</small></summary><pre>{{ selectedArtifact('bible')?.bodyText }}</pre></details>
                <p v-else-if="selectedArtifact('bible')?.state === 'unsupported'" class="novel-workspace__empty">{{ artifactUnavailableText }}</p><p v-else-if="selectedArtifact('bible')?.state === 'error'" class="novel-workspace__inline-error">{{ selectedArtifact('bible')?.error }}</p><p v-else-if="selectedArtifact('bible')?.state === 'empty'" class="novel-workspace__empty">{{ copy('产物已读取，但没有可展示的对象内容。', 'The artifact loaded, but it has no displayable object body.') }}</p>
              </section>
              <p v-else class="novel-workspace__empty-state novel-workspace__empty-state--compact">{{ copy('还没有原著圣经。选择模型后开始提取；提取会消耗文本模型额度。', 'No source bible yet. Choose a model and extract; this consumes text-model usage.') }}</p>
              <section v-if="bibles.length" class="novel-workspace__collection"><div class="novel-workspace__section-title"><h3>{{ copy('历史圣经', 'Bible versions') }}</h3><span class="novel-workspace__count">{{ bibles.length }}</span></div><div class="novel-workspace__records"><button v-for="b in bibles" :key="b.id" type="button" class="novel-workspace__record" :class="{ 'is-selected': bibleId === b.id }" @click="selectBible(b)"><span class="novel-workspace__record-marker" /><span class="novel-workspace__record-copy"><strong>{{ b.id }}</strong><span>{{ formatUpdated(b.updated_at) }}</span></span><span class="novel-workspace__status" :data-tone="statusTone(b.status)">{{ statusLabel(b.status) }}</span></button></div></section>
              <div v-if="selectedBible" class="novel-workspace__next"><span>{{ stateNumber(selectedBible, 'blockers') ? copy('仍有待处理疑点；可以查看原文或继续构建大纲，由服务端校验。', 'Ambiguities remain. Review the source or continue; the server validates the operation.') : copy('圣经已就绪，接下来规划分集。', 'Bible ready. Plan the episodes next.') }}</span><DqButton type="primary" :disabled="busy" @click="navigateTo('plan')">{{ $tt('video.filmNextStep') }} →</DqButton></div>
            </div>
            <aside v-if="selectedBible" class="novel-workspace__inspector"><span class="film-eyebrow">{{ copy('溯源与验收', 'Lineage & acceptance') }}</span><h3>{{ copy('0A 原著圣经', '0A Source bible') }}</h3><dl class="novel-workspace__metadata"><div><dt>artifact_id</dt><dd>{{ selectedBible.id }}</dd></div><div><dt>source_id</dt><dd>{{ stateText(selectedBible, 'source_id') || missing }}</dd></div><div><dt>updated_at</dt><dd>{{ formatUpdated(selectedBible.updated_at) }}</dd></div></dl><p class="novel-workspace__precaution"><strong>{{ copy('注意', 'Before continuing') }}</strong>{{ copy('刷新后，聚合列表只保留疑点计数，不包含逐条审校正文。历史明细无法还原时会明确标注，不会用计数生成虚假发现。', 'After refresh, aggregates contain blocker counts, not finding text. Missing history is labelled rather than reconstructed from counts.') }}</p></aside>
          </div>
        </template>

        <!-- 2. Plan -->
        <template v-else-if="activeStage === 'plan'">
          <header class="novel-workspace__stage-head"><div><span class="novel-workspace__stage-index">03 / {{ $tt('video.novelStepPlan') }}</span><h2>{{ copy('规划分集，再做人工验收', 'Plan episodes, then approve') }}</h2><p>{{ copy('候选生成必须使用当前已验收的大纲。', 'Candidates require the current approved outline.') }}</p></div><span v-if="planApproved" class="novel-workspace__status" data-tone="success">✓ {{ $tt('video.novelPlanApproved') }}</span></header>
          <div v-if="!bibleId" class="novel-workspace__empty-state"><h3>{{ copy('先建立原著圣经', 'Create a source bible first') }}</h3><DqButton type="primary" @click="navigateTo('bible')">{{ $tt('video.novelStepBible') }}</DqButton></div>
          <div v-else class="novel-workspace__stage-layout" :class="{ 'has-inspector': selectedPlan }">
            <div class="novel-workspace__editor">
              <form class="novel-workspace__form" @submit.prevent="buildPlan"><div class="novel-workspace__section-title"><div><h3>{{ $tt('video.novelPlanConfig') }}</h3><p>{{ copy('配置用于新的大纲产物；不会修改已锁剧本。', 'Settings apply to a new outline artifact; locked scripts are not changed.') }}</p></div></div><div class="novel-workspace__grid"><label class="novel-workspace__field"><span>{{ $tt('video.novelEpisodeCount') }}</span><input v-model.number="config.episode_count" type="number" min="1" max="200" class="dq-input" /></label><label class="novel-workspace__field"><span>{{ $tt('video.novelDurationTarget') }}</span><input v-model.number="config.duration_target_sec" type="number" min="10" class="dq-input" /></label><label class="novel-workspace__field"><span>{{ $tt('video.novelFidelity') }}</span><select v-model="config.fidelity" class="dq-input"><option value="faithful">{{ $tt('video.novelFidelityFaithful') }}</option><option value="balanced">{{ $tt('video.novelFidelityBalanced') }}</option><option value="strong">{{ $tt('video.novelFidelityStrong') }}</option></select></label><label class="novel-workspace__field"><span>{{ $tt('video.novelSceneBudget') }}</span><input v-model.number="config.scene_budget" type="number" min="0" class="dq-input" /></label></div><label class="novel-workspace__field"><span>{{ $tt('video.novelMustKeep') }}</span><input v-model="mustKeepText" class="dq-input" :placeholder="copy('人物关系、核心伏笔、关键场景…', 'Relationships, essential hooks, key scenes…')" /></label><div class="novel-workspace__model"><label class="novel-workspace__field"><span>{{ $tt('video.novelModelLabel') }}</span><select v-model="model" class="dq-input" :disabled="busy"><option v-for="option in modelOptions" :key="option.value || 'default'" :value="option.value">{{ option.label }}</option></select></label><p v-if="modelWarning" class="novel-workspace__field-note">{{ modelWarning }}</p><DqButton type="primary" :loading="busy" :disabled="!bibleId" @click="buildPlan">{{ $tt('video.novelBuildPlan') }}</DqButton></div></form>

              <section v-if="selectedPlan" class="novel-workspace__current"><div class="novel-workspace__section-title"><div><span class="film-eyebrow">{{ copy('当前大纲', 'Current outline') }}</span><h3>{{ selectedPlan.id }}</h3></div><span class="novel-workspace__status" :data-tone="statusTone(selectedPlan.status)">{{ statusLabel(selectedPlan.status) }}</span></div><div class="novel-workspace__metrics"><div><strong>{{ stateNumber(selectedPlan, 'episode_count') }}</strong><span>{{ $tt('video.novelEpisodeCount') }}</span></div><div :class="{ 'has-blockers': planBlockers > 0 }"><strong>{{ planBlockers }}</strong><span>{{ $tt('video.novelBibleBlockers') }}</span></div></div>
                <DqAlert v-if="!planApproved && !planBlockers" type="info" :closable="false" :title="copy('请阅读分集安排；人工验收会绑定当前大纲内容。', 'Review the episode plan. Approval binds the current outline content.')"><DqButton size="sm" type="primary" :loading="busy" @click="approvePlan">{{ $tt('video.novelApprovePlan') }}</DqButton></DqAlert>
                <DqAlert v-else-if="!planApproved && planBlockers" type="warning" :closable="false" :title="copy('大纲仍有阻断项，需处理后再验收。', 'This outline has blockers. Resolve them before approval.')" />
                <DqAlert v-else type="success" :closable="false" :title="copy('人工验收已绑定当前大纲。重新生成大纲后需要再次验收。', 'Approval is bound to the current outline. Rebuilding the outline requires a new approval.')" />
                <div v-if="planFindings.length" class="novel-workspace__findings"><div class="novel-workspace__section-title"><h3>{{ $tt('video.novelFindings') }}</h3><span class="novel-workspace__count">{{ planFindings.length }}</span></div><article v-for="f in planFindings" :key="findingKey(f)" class="novel-workspace__finding" :data-severity="f.severity"><span>{{ f.severity }}</span><div><strong>{{ f.finding_id }}<small>{{ f.category }}</small></strong><p>{{ findingText(f) }}</p><small v-if="f.repair_instruction">{{ f.repair_instruction }}</small></div></article></div>
                <details v-if="selectedArtifact('plan')?.bodyText" class="novel-workspace__artifact-body" open><summary>{{ copy('大纲产物内容', 'Plan artifact content') }}<small>JSON</small></summary><pre>{{ selectedArtifact('plan')?.bodyText }}</pre></details><p v-else-if="selectedArtifact('plan')?.state === 'unsupported'" class="novel-workspace__empty">{{ artifactUnavailableText }}</p><p v-else-if="selectedArtifact('plan')?.state === 'error'" class="novel-workspace__inline-error">{{ selectedArtifact('plan')?.error }}</p>
              </section>
              <section v-if="plans.length" class="novel-workspace__collection"><div class="novel-workspace__section-title"><h3>{{ copy('大纲记录', 'Plan records') }}</h3><span class="novel-workspace__count">{{ plans.length }}</span></div><div class="novel-workspace__records"><button v-for="p in plans" :key="p.id" type="button" class="novel-workspace__record" :class="{ 'is-selected': planId === p.id }" @click="selectPlan(p)"><span class="novel-workspace__record-marker" /><span class="novel-workspace__record-copy"><strong>{{ p.id }}</strong><span>{{ stateNumber(p, 'episode_count') }} {{ $tt('video.novelEpisodeCount') }} · {{ formatUpdated(p.updated_at) }}</span></span><span class="novel-workspace__status" :data-tone="statusTone(p.status)">{{ statusLabel(p.status) }}</span></button></div></section>
              <div class="novel-workspace__next"><span>{{ planApproved ? copy('大纲已验收，可以生成候选剧本。', 'Outline approved. Candidate scripts can be generated.') : copy('完成大纲验收后即可进入候选阶段。', 'Approve the outline before generating candidates.') }}</span><DqButton type="primary" :disabled="busy || !planApproved" @click="navigateTo('candidates')">{{ $tt('video.filmNextStep') }} →</DqButton></div>
            </div>
            <aside v-if="selectedPlan" class="novel-workspace__inspector"><span class="film-eyebrow">{{ copy('验收检查点', 'Approval checkpoint') }}</span><h3>{{ copy('0B 分集大纲', '0B Episode outline') }}</h3><dl class="novel-workspace__metadata"><div><dt>artifact_id</dt><dd>{{ selectedPlan.id }}</dd></div><div><dt>bible_id</dt><dd>{{ stateText(selectedPlan, 'bible_id') || missing }}</dd></div><div><dt>approval ref</dt><dd>{{ stateText(selectedPlan, 'approval_ref') || missing }}</dd></div></dl><p class="novel-workspace__precaution"><strong>{{ copy('验收约束', 'Approval rule') }}</strong>{{ copy('重新生成大纲后需要重新验收；锁本只接受当前候选。', 'Rebuilding the outline requires a new approval; locking only accepts current candidates.') }}</p></aside>
          </div>
        </template>

        <!-- 3. Candidates & lock -->
        <template v-else-if="activeStage === 'candidates'">
          <header class="novel-workspace__stage-head"><div><span class="novel-workspace__stage-index">04 / {{ $tt('video.novelStepCandidates') }} · {{ $tt('video.novelStepLock') }}</span><h2>{{ copy('审校候选，锁定可制作剧本', 'Review candidates, lock scripts') }}</h2><p>{{ copy('审校发现用于定向修复；修复会更新候选内容，需要重新审校。', 'Findings guide targeted repair. Repairs change the candidate and require a fresh audit.') }}</p></div></header>
          <div v-if="!planApproved" class="novel-workspace__empty-state"><h3>{{ copy('当前大纲尚未验收', 'The current outline is not approved') }}</h3><p>{{ copy('验收只对当前大纲有效；请先回到 0B。', 'Approval applies to the current outline. Return to 0B first.') }}</p><DqButton type="primary" @click="navigateTo('plan')">{{ $tt('video.novelStepPlan') }}</DqButton></div>
          <div v-else class="novel-workspace__candidate-layout">
            <div class="novel-workspace__candidate-list"><div class="novel-workspace__generate"><label class="novel-workspace__field"><span>{{ $tt('video.novelEpisodeCount') }}</span><input v-model.number="candidateEpisode" type="number" min="1" :max="Math.max(1, stateNumber(selectedPlan, 'episode_count'))" class="dq-input" /></label><DqButton type="primary" :loading="busy" @click="generateCandidate">{{ $tt('video.novelGenerateCandidate') }}</DqButton></div><div class="novel-workspace__model novel-workspace__model--stack"><label class="novel-workspace__field"><span>{{ $tt('video.novelModelLabel') }}</span><select v-model="model" class="dq-input" :disabled="busy"><option v-for="option in modelOptions" :key="option.value || 'default'" :value="option.value">{{ option.label }}</option></select></label><p v-if="modelWarning" class="novel-workspace__field-note">{{ modelWarning }}</p></div><DqButton size="sm" :disabled="busy || planCandidates.length < 2" @click="crossAudit">{{ $tt('video.novelCrossAudit') }}<span v-if="planCandidates.length < 2"> · {{ copy('至少 2 集', 'Needs 2') }}</span></DqButton><div class="novel-workspace__collection"><div class="novel-workspace__section-title"><h3>{{ copy('本大纲的候选', 'Candidates for this plan') }}</h3><span class="novel-workspace__count">{{ planCandidates.length }}</span></div><p v-if="!planCandidates.length" class="novel-workspace__empty">{{ copy('尚未生成候选。输入集号，开始第一版。', 'No candidates yet. Choose an episode and generate the first draft.') }}</p><button v-for="c in planCandidates" :key="c.id" type="button" class="novel-workspace__candidate-row" :class="{ 'is-selected': selectedCandidate === c.id }" @click="selectCandidate(c)"><span><strong>{{ copy('第', 'Episode') }} {{ stateNumber(c, 'episode_number') }} {{ copy('集', '') }}</strong><small>{{ c.id }}</small><small></small></span><span class="novel-workspace__status" :data-tone="statusTone(c.status)">{{ statusLabel(c.status) }}</span></button></div></div>
            <div class="novel-workspace__candidate-detail">
              <template v-if="currentCandidate"><div class="novel-workspace__section-title"><div><span class="film-eyebrow">{{ copy('当前候选', 'Current candidate') }}</span><h3>{{ copy('第', 'Episode') }} {{ stateNumber(currentCandidate, 'episode_number') }} {{ copy('集', 'candidate') }}</h3></div><span class="novel-workspace__status" :data-tone="statusTone(currentCandidate.status)">{{ statusLabel(currentCandidate.status) }}</span></div><dl class="novel-workspace__inline-meta"><div><dt>candidate</dt><dd>{{ currentCandidate.id }}</dd></div><div><dt>audit run</dt><dd>{{ auditRunId || missing }}</dd></div></dl>
                <DqAlert v-if="candidateLock" type="success" :closable="false" :title="copy('此候选已锁定。为避免重复锁本，可重新生成候选或查看已有锁本。', 'This candidate is locked. Regenerate the candidate or inspect the existing lock instead of locking it again.')"><DqButton size="sm" @click="navigateTo('write')">{{ copy('查看锁本', 'View locked scripts') }} →</DqButton></DqAlert>
                <div class="novel-workspace__actions"><DqButton type="primary" :loading="busy" :disabled="Boolean(candidateLock)" @click="auditCandidate">{{ $tt('video.novelAudit') }}</DqButton><DqButton :loading="busy" :disabled="!auditRunId || Boolean(candidateLock)" @click="repairCandidate">{{ $tt('video.novelRepair') }}</DqButton><label v-if="!candidateLock" class="novel-workspace__check"><input v-model="lockChecked[selectedCandidate]" type="checkbox" :disabled="busy" /><span>{{ $tt('video.novelLockSelected') }}</span></label></div>
                <p class="novel-workspace__precaution novel-workspace__precaution--inline"><strong>{{ copy('修复约束', 'Repair constraint') }}</strong>{{ copy('修复绑定当前审校 run。其他操作改变候选后，请重新审校；服务端会拒绝过期检查点。', 'Repair binds the current audit run. Re-audit after changes; the server rejects stale checkpoints.') }}</p>
                <div v-if="candidateFindings.length" class="novel-workspace__findings"><div class="novel-workspace__section-title"><h3>{{ $tt('video.novelFindings') }}</h3><span class="novel-workspace__count">{{ candidateFindings.length }}</span></div><article v-for="f in candidateFindings" :key="findingKey(f)" class="novel-workspace__finding" :data-severity="f.severity"><span>{{ f.severity }}</span><div><strong>{{ f.finding_id }}<small>{{ f.category }}</small></strong><p>{{ findingText(f) }}</p><small v-if="f.repair_instruction">{{ f.repair_instruction }}</small></div></article></div>
                <DqAlert v-else-if="auditRunId" type="info" :closable="false" :title="copy('已恢复审校检查点，但当前接口未提供该次历史 findings 正文。可重新审校获取最新结果。', 'The audit checkpoint was restored, but historical finding text is not available from this API. Re-audit to fetch current findings.')" />
                <DqAlert v-else-if="currentCandidate.status === 'needs_revision'" type="warning" :closable="false" :title="copy('服务端标记此候选需要修复，但未返回可直接使用的当前审校检查点。请重新审校。', 'The server marks this candidate for revision, but no usable current audit checkpoint was returned. Re-audit first.')" />
                <section class="novel-workspace__script"><div class="novel-workspace__section-title"><h3>{{ $tt('video.novelScriptPreview') }}</h3><span v-if="scriptPreview">{{ scriptPreview.length.toLocaleString() }} {{ copy('字符', 'characters') }}</span></div><p v-if="scriptLoading" class="novel-workspace__empty" role="status">{{ $tt('common.loading') }}</p><pre v-else-if="scriptPreview">{{ scriptPreview }}</pre><p v-else-if="scriptError" class="novel-workspace__inline-error">{{ scriptError }}</p><p v-else class="novel-workspace__empty">{{ copy('未返回剧本正文；请刷新或重新选择候选。', 'No script body was returned. Refresh or select the candidate again.') }}</p></section>
              </template><div v-else class="novel-workspace__empty-state"><h3>{{ copy('选择一个候选', 'Select a candidate') }}</h3><p>{{ copy('从左侧选择已有候选，或生成第一版。', 'Choose an existing candidate or generate a first draft.') }}</p></div>
            </div>
          </div>
          <div class="novel-workspace__next"><span>{{ checkedCandidates.length ? copy('已勾选 [n] 个候选。锁本只创建文本产物，不触发媒体生成。', '[n] candidate(s) selected. Locking creates text artifacts only; no media generation.', { n: checkedCandidates.length }) : copy('勾选通过审校的候选；同一集只能选择一个候选。', 'Select audited candidates; each episode accepts one candidate.') }}</span><div class="novel-workspace__actions"><DqButton type="primary" :disabled="busy || !checkedCandidates.length" @click="lockSelected">{{ $tt('video.novelLockSelected') }}</DqButton><DqButton :disabled="busy || !locks.length" @click="navigateTo('write')">{{ $tt('video.filmNextStep') }} →</DqButton></div></div>
        </template>

        <!-- 4. Season writing -->
        <template v-else>
          <header class="novel-workspace__stage-head"><div><span class="novel-workspace__stage-index">05 / {{ $tt('video.novelStepWrite') }}</span><h2>{{ copy('将锁本写入剧', 'Write locked scripts into the series') }}</h2><p>{{ copy('默认追加新分集；替换仅限未制作分集，并需要明确确认。', 'Append new episodes by default. Replacement is limited to unproduced episodes and requires confirmation.') }}</p></div></header>
          <div v-if="!locks.length" class="novel-workspace__empty-state"><h3>{{ copy('还没有锁本', 'No locked scripts yet') }}</h3><p>{{ copy('先在候选阶段选择并锁定剧本，再写入季。', 'Select and lock candidates before writing them into a season.') }}</p><DqButton type="primary" :disabled="!planApproved" @click="navigateTo('candidates')">{{ $tt('video.novelStepLock') }}</DqButton></div>
          <div v-else class="novel-workspace__stage-layout has-inspector"><div class="novel-workspace__editor"><section class="novel-workspace__collection"><div class="novel-workspace__section-title"><div><h3>{{ copy('已锁定剧本', 'Locked scripts') }}</h3><p>{{ copy('恢复自当前大纲的服务端聚合；不可变引用与状态原样显示。', 'Restored from server aggregates for this plan; immutable references and status are shown verbatim.') }}</p></div><span class="novel-workspace__count">{{ locks.length }}</span></div><div class="novel-workspace__locks"><button v-for="lock in lockRows" :key="lock.id" type="button" class="novel-workspace__lock" :class="{ 'is-selected': inspectedLockId === lock.id }" @click="inspectedLockId = lock.id"><span><strong>{{ copy('第', 'Episode') }} {{ lock.episode }} {{ copy('集', 'script') }} · {{ lock.title || lock.id }}</strong><small>{{ lock.id }}</small><small>{{ lock.ref.artifact_id }}</small></span><span class="novel-workspace__status" :data-tone="statusTone(lock.status)">{{ statusLabel(lock.status) }}</span></button></div><DqAlert v-if="writtenLockCount" type="info" :closable="false" :title="copy('其中 [n] 个锁本已关联分集；再次写入由服务端状态与制作检查约束。', '[n] lock(s) are already associated with episodes. Further writes remain subject to server lifecycle and production checks.', { n: writtenLockCount })" /></section>
            <form class="novel-workspace__form" @submit.prevent="requestWriteSeason"><div class="novel-workspace__section-title"><h3>{{ copy('写入设置', 'Write settings') }}</h3></div><div class="novel-workspace__grid"><label class="novel-workspace__field"><span>{{ $tt('video.novelSeasonNumber') }}</span><input v-model.number="seasonNumber" type="number" min="1" class="dq-input" /></label><label class="novel-workspace__field"><span>{{ $tt('video.novelWriteAppend') }}</span><select v-model="writeMode" class="dq-input" @change="confirmReplace = false"><option value="append">{{ $tt('video.novelWriteAppend') }}</option><option value="replace">{{ $tt('video.novelWriteReplace') }}</option></select></label></div><label v-if="writeMode === 'replace'" class="novel-workspace__field"><span>{{ $tt('video.novelWriteReplace') }}</span><select v-model="replaceEpisodeId" class="dq-input"><option value="">{{ copy('选择未制作分集', 'Choose an unproduced episode') }}</option><option v-for="ep in episodes" :key="ep.episode_id" :value="ep.episode_id">S{{ ep.season_number ?? 1 }}E{{ ep.episode_number }} · {{ ep.title }}</option></select></label><DqAlert v-if="writeMode === 'replace'" type="warning" :closable="false" :title="copy('替换会重绑该分集的锁本。已有故事锁、镜头或媒体的分集会被服务端拒绝，应走增量修订流程。', 'Replacement rebinds the episode lock. Episodes with story locks, shots or media are rejected by the server and require incremental revision.')" /><div class="novel-workspace__actions"><DqButton type="primary" :disabled="busy || !locks.length || (writeMode === 'replace' && !replaceEpisodeId)" @click="requestWriteSeason">{{ $tt('video.novelWriteSeason') }}</DqButton><DqButton v-if="episodes.length" @click="backToSeries">{{ copy('返回分集列表', 'Back to episodes') }}</DqButton></div></form></div>
            <aside class="novel-workspace__inspector"><span class="film-eyebrow">{{ copy('锁本详情', 'Lock details') }}</span><h3>{{ inspectedLock?.title || inspectedLock?.id || $tt('video.novelStepLock') }}</h3><template v-if="inspectedLock"><dl class="novel-workspace__metadata"><div><dt>artifact_id</dt><dd>{{ inspectedLock.id }}</dd></div><div><dt>candidate_id</dt><dd>{{ stateText(inspectedLock.aggregate, 'candidate_id') || missing }}</dd></div><div><dt>episode_id</dt><dd>{{ stateText(inspectedLock.aggregate, 'episode_id') || missing }}</dd></div><div><dt>status</dt><dd>{{ inspectedLock.status }}</dd></div></dl><DqButton size="sm" :loading="selectedArtifact('lock')?.state === 'loading'" @click="loadLockArtifact">{{ copy('读取产物 JSON', 'Load artifact JSON') }}</DqButton><details v-if="selectedArtifact('lock')?.bodyText" class="novel-workspace__artifact-body" open><summary>{{ copy('锁本产物内容', 'Lock artifact content') }}<small>JSON</small></summary><pre>{{ selectedArtifact('lock')?.bodyText }}</pre></details><p v-else-if="selectedArtifact('lock')?.state === 'unsupported'" class="novel-workspace__empty">{{ artifactUnavailableText }}</p><p v-else-if="selectedArtifact('lock')?.state === 'error'" class="novel-workspace__inline-error">{{ selectedArtifact('lock')?.error }}</p><p v-else-if="selectedArtifact('lock')?.state !== 'loading'" class="novel-workspace__empty">{{ copy('按需读取锁本的结构化产物。列表接口没有返回 Markdown 正文，因此这里不会虚构预览。', 'Load the structured lock artifact on demand. The list API does not return Markdown, so no script preview is invented.') }}</p></template><p v-else class="novel-workspace__empty">{{ copy('选择一个锁本查看引用。', 'Select a lock to inspect its reference.') }}</p></aside></div>
        </template>
      </main>
    </div>

    <div v-if="busy" class="novel-workspace__busy" role="status"><span class="novel-workspace__spinner" />{{ $tt('video.novelRunning') }}</div>
    <DqDialog :open="replaceDialogOpen" :title="$tt('video.novelWriteReplace')" width="min(520px, 92vw)" @update:open="onReplaceDialogChange"><div class="novel-workspace__confirm"><p>{{ copy('即将替换目标分集的锁本绑定。此操作不会重命名已有媒体，但会改变分集后续制作入口；请核对目标分集。', 'This will replace the target episode’s lock binding. Existing media is not renamed, but subsequent production uses the new lock. Check the target carefully.') }}</p><div class="novel-workspace__confirm-target"><span>{{ copy('目标分集', 'Target episode') }}</span><strong>{{ replaceEpisodeLabel }}</strong></div><label class="novel-workspace__check"><input v-model="confirmReplace" type="checkbox" /><span>{{ $tt('video.novelConfirmReplace') }}</span></label><div class="novel-workspace__actions"><DqButton type="text" :disabled="busy" @click="replaceDialogOpen = false">{{ $tt('common.cancel') }}</DqButton><DqButton type="danger" :loading="busy" :disabled="!confirmReplace" @click="void writeSeason()">{{ $tt('video.novelWriteSeason') }}</DqButton></div></div></DqDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { useRoute, useRouter, type LocationQueryRaw } from 'vue-router';
import { api, type FilmEnabledLlmModel } from '@/utils/api';
import { $tt } from '@/utils/i18n';
import type {
  ArtifactRef,
  LongVideoSeriesEpisodeSummary,
  NovelFinding,
  NovelLockResult,
  NovelPlanConfig,
  ProductionRecord,
} from '@/types';
import {
  artifactRef,
  deriveNovelWorkspace,
  novelArtifactBody,
  novelLockForCandidate,
  novelLocksFromAggregates,
  novelPlanConfigPatch,
  novelStatusLabel,
  novelStatusTone,
  stateNumber,
  stateText,
  type NovelWorkspaceStage,
} from '@/utils/longVideoNovelWorkspace';
import { serverDate } from '@/utils/serverDate';

interface ArtifactView {
  state: 'loading' | 'loaded' | 'empty' | 'unsupported' | 'error';
  bodyText: string;
  error: string;
}

const route = useRoute();
const router = useRouter();
const { locale } = useI18n();
const seriesId = computed(() => String(route.params.seriesId || ''));
const seriesTitle = ref('');
const incompatible = ref(false);
const refreshing = ref(false);
const busy = ref(false);
const loadError = ref('');
const error = ref('');
const notice = ref('');
const fileInput = ref<HTMLInputElement | null>(null);
const sourceComposerOpen = ref(false);
const stageTranslationKeys: Record<NovelWorkspaceStage, string> = {
  source: 'video.novelStepSource', bible: 'video.novelStepBible', plan: 'video.novelStepPlan',
  candidates: 'video.novelStepCandidates', write: 'video.novelStepWrite',
};
const stageIds = Object.keys(stageTranslationKeys) as NovelWorkspaceStage[];
const activeStage = ref<NovelWorkspaceStage>(stageFromQuery(route.query.stage) ?? 'source');
const novelTitle = ref('');
const novelText = ref('');
const model = ref('');
const modelOptions = ref<Array<{ value: string; label: string }>>([{ value: '', label: $tt('video.filmRunModelDefault') }]);
const modelWarning = ref('');
const sources = ref<ProductionRecord[]>([]);
const sourceId = ref(queryText(route.query.source));
const bibles = ref<ProductionRecord[]>([]);
const bibleId = ref(queryText(route.query.bible));
const plans = ref<ProductionRecord[]>([]);
const planId = ref(queryText(route.query.plan));
const candidates = ref<ProductionRecord[]>([]);
const selectedCandidate = ref(queryText(route.query.candidate));
const lockedAggregates = ref<ProductionRecord[]>([]);
const lockChecked = reactive<Record<string, boolean>>({});
const locks = ref<NovelLockResult[]>([]);
const episodes = ref<LongVideoSeriesEpisodeSummary[]>([]);
const candidateEpisode = ref(1);
const candidateFindings = ref<NovelFinding[]>([]);
const auditRunId = ref('');
const scriptPreview = ref('');
const scriptLoading = ref(false);
const scriptError = ref('');
const bibleFindings = ref<NovelFinding[]>([]);
const planFindings = ref<NovelFinding[]>([]);
const planBlockers = ref(0);
const mustKeepText = ref('');
const seasonNumber = ref(1);
const writeMode = ref<'append' | 'replace'>('append');
const replaceEpisodeId = ref('');
const confirmReplace = ref(false);
const replaceDialogOpen = ref(false);
const inspectedLockId = ref('');
const artifactViews = reactive<Record<string, ArtifactView>>({});
const config = reactive<NovelPlanConfig>({ episode_count: 1, duration_target_sec: 90, fidelity: 'balanced', scene_budget: 6 });
let artifactGeneration = 0;
let candidateGeneration = 0;
let syncQueryTimer: ReturnType<typeof setTimeout> | undefined;

const lists = computed(() => ({ sources: sources.value, bibles: bibles.value, plans: plans.value, candidates: candidates.value, lockedScripts: lockedAggregates.value }));
const workspace = computed(() => deriveNovelWorkspace(lists.value, { sourceId: sourceId.value, bibleId: bibleId.value, planId: planId.value, candidateId: selectedCandidate.value }));
const hasWorkspaceData = computed(() => sources.value.length + bibles.value.length + plans.value.length + candidates.value.length + lockedAggregates.value.length > 0);
const selectedSource = computed(() => sources.value.find((row) => row.id === workspace.value.sourceId) ?? null);
const selectedBible = computed(() => bibles.value.find((row) => row.id === workspace.value.bibleId) ?? null);
const selectedPlan = computed(() => plans.value.find((row) => row.id === workspace.value.planId) ?? null);
const planCandidates = computed(() => workspace.value.candidates);
const currentCandidate = computed(() => planCandidates.value.find((row) => row.id === workspace.value.candidateId) ?? null);
const planApproved = computed(() => workspace.value.planApproved);
const completedStageCount = computed(() => workspace.value.stages.filter((step) => step.status === 'ready').length);
const novelTextLength = computed(() => [...novelText.value].length);
const sourceChapterCount = computed(() => {
  if (!selectedSource.value) return 0;
  const body = novelArtifactBody(rawArtifacts.source);
  return Array.isArray(body?.chapter_order) ? body.chapter_order.length : stateNumber(selectedSource.value, 'chapter_count');
});
const rawArtifacts = reactive<Record<'source' | 'bible' | 'plan' | 'lock', Record<string, unknown> | null>>({ source: null, bible: null, plan: null, lock: null });
const bibleEventCount = computed(() => {
  const body = novelArtifactBody(rawArtifacts.bible);
  return Array.isArray(body?.event_refs) ? body.event_refs.length : null;
});
const bibleCharacterCount = computed(() => {
  const body = novelArtifactBody(rawArtifacts.bible);
  return Array.isArray(body?.characters) ? body.characters.length : null;
});
const candidateLock = computed(() => currentCandidate.value ? novelLockForCandidate(lockedAggregates.value, currentCandidate.value.id) : null);
const checkedCandidates = computed(() => planCandidates.value.filter((row) => lockChecked[row.id] && !novelLockForCandidate(lockedAggregates.value, row.id)));
const lockRows = computed(() => workspace.value.locks.flatMap((aggregate) => {
  const ref = artifactRef(aggregate, 'lock_ref');
  return ref ? [{ id: aggregate.id, aggregate, ref, title: stateText(aggregate, 'title'), episode: stateNumber(aggregate, 'episode_number'), status: aggregate.status }] : [];
}));
const inspectedLock = computed(() => lockRows.value.find((row) => row.id === inspectedLockId.value) ?? lockRows.value[0] ?? null);
const writtenLockCount = computed(() => workspace.value.locks.filter((row) => Boolean(stateText(row, 'episode_id')) || row.status === 'in_production' || row.status === 'completed').length);
const replaceEpisodeLabel = computed(() => {
  const episode = episodes.value.find((row) => row.episode_id === replaceEpisodeId.value);
  return episode ? `S${episode.season_number ?? 1}E${episode.episode_number} · ${episode.title}` : replaceEpisodeId.value || missing.value;
});
const missing = computed(() => copy('未记录', 'Not recorded'));
const artifactUnavailableText = computed(() => copy('没有完整可用的产物引用，无法加载正文。现有元数据仍会显示。', 'A complete artifact reference is unavailable, so its body cannot be loaded. Available metadata remains visible.'));

function copy(zh: string, en: string, params: Record<string, string | number> = {}): string {
  let value = locale.value.toLowerCase().startsWith('zh') ? zh : en;
  for (const [key, replacement] of Object.entries(params)) value = value.split(`[${key}]`).join(String(replacement));
  return value;
}
function queryText(value: unknown): string { return typeof value === 'string' ? value.trim() : ''; }
function stageFromQuery(value: unknown): NovelWorkspaceStage | null {
  const text = queryText(value);
  if (['0', '1', '2', '3', '4'].includes(text)) return stageIds[Number(text)] ?? null;
  return stageIds.includes(text as NovelWorkspaceStage) ? text as NovelWorkspaceStage : null;
}
function statusLabel(status?: string): string { return novelStatusLabel(status, locale.value); }
function statusTone(status?: string): string { return novelStatusTone(status); }
function sourceTitle(row: ProductionRecord): string { return stateText(row, 'title') || row.id; }
function shortHash(value?: string): string {
  if (!value) return missing.value;
  return value.startsWith('sha256:') ? `sha256:${value.slice(7, 15)}…` : value;
}
function formatUpdated(value?: string): string {
  if (!value) return missing.value;
  const date = serverDate(value);
  if (Number.isNaN(date.getTime())) return value;
  return new Intl.DateTimeFormat(locale.value.startsWith('zh') ? 'zh-CN' : 'en-US', { year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }).format(date);
}
function findingText(finding: NovelFinding): string {
  return [finding.detail, typeof finding.question === 'string' ? finding.question : ''].filter(Boolean).join(' · ') || copy('服务端未提供问题描述。', 'The server did not provide a finding description.');
}
function findingKey(finding: NovelFinding): string { return `${finding.finding_id}-${finding.category}-${findingText(finding)}`; }
function stepStatusLabel(step: { status: string; count: number }): string {
  if (step.status === 'pending') return copy('待开始', 'Not started');
  if (step.status === 'blocked') return copy('需要处理', 'Needs attention');
  if (step.status === 'review') return copy('待审校 / 验收', 'Review required');
  return copy('已就绪', 'Ready');
}
function selectedArtifact(kind: 'source' | 'bible' | 'plan' | 'lock'): ArtifactView | null { return artifactViews[kind] ?? null; }
function fail(e: unknown): string { const message = e instanceof Error ? e.message : String(e); error.value = message; return message; }
async function run<T>(fn: () => Promise<T>): Promise<T | null> {
  busy.value = true; error.value = ''; notice.value = '';
  try { return await fn(); } catch (e) { fail(e); return null; } finally { busy.value = false; }
}
function syncQuery(replace = false) {
  if (syncQueryTimer) clearTimeout(syncQueryTimer);
  const query: LocationQueryRaw = { ...route.query, stage: activeStage.value };
  for (const [key, value] of Object.entries({ source: sourceId.value, bible: bibleId.value, plan: planId.value, candidate: selectedCandidate.value })) {
    if (value) query[key] = value; else delete query[key];
  }
  const operation = replace ? router.replace : router.push;
  void operation({ query }).catch(() => undefined);
}
function navigateTo(stage: NovelWorkspaceStage) { activeStage.value = stage; syncQuery(); }
function backToSeries() { void router.push({ name: 'long_video_series', params: { seriesId: seriesId.value } }); }

function applyRestoredSelections(restoreArtifacts: boolean) {
  const restored = workspace.value;
  const changed = { source: sourceId.value !== restored.sourceId, bible: bibleId.value !== restored.bibleId, plan: planId.value !== restored.planId, candidate: selectedCandidate.value !== restored.candidateId };
  sourceId.value = restored.sourceId; bibleId.value = restored.bibleId; planId.value = restored.planId;
  if (changed.candidate) { candidateFindings.value = []; scriptPreview.value = ''; }
  selectedCandidate.value = restored.candidateId;
  if (selectedCandidate.value && currentCandidate.value) {
    auditRunId.value = stateText(currentCandidate.value, 'audit_run_id');
  } else { auditRunId.value = ''; }
  locks.value = novelLocksFromAggregates(restored.locks);
  planBlockers.value = stateNumber(selectedPlan.value, 'blockers');
  if (!inspectedLockId.value || !lockRows.value.some((row) => row.id === inspectedLockId.value)) inspectedLockId.value = lockRows.value[0]?.id ?? '';
  if (restoreArtifacts && (changed.source || changed.bible || changed.plan)) void loadSelectedArtifacts();
  syncQuery(true);
}
async function loadModels() {
  try {
    const data = await api.settings.listLlmModels();
    modelOptions.value = [
      { value: '', label: $tt('video.filmRunModelDefault') },
      ...(data.items || []).map((item: FilmEnabledLlmModel) => ({
        value: item.ref || (item.provider_id ? `${item.provider_id}/${item.id}` : item.id),
        label: `${item.provider_label ? `${item.provider_label} / ` : ''}${item.label || item.id}`,
      })),
    ];
    modelWarning.value = data.items?.length ? '' : copy('尚未启用 LLM 模型；默认选项仅在服务端已配置默认模型时可用。', 'No LLM models are enabled. The default option works only when the server has a default model configured.');
  } catch {
    modelOptions.value = [{ value: '', label: $tt('video.filmRunModelDefault') }];
    modelWarning.value = copy('模型列表暂不可用；仍可使用服务端默认模型，或稍后刷新。', 'The model list is unavailable. You can still use the server default, or refresh later.');
  }
}
async function fetchLists() {
  const [src, bib, pl, cand, locked, eps] = await Promise.all([
    api.novel.listSources(seriesId.value), api.novel.listAggregates(seriesId.value, 'source_bible'),
    api.novel.listAggregates(seriesId.value, 'adaptation_plan'), api.novel.listAggregates(seriesId.value, 'script_candidate'),
    api.novel.listAggregates(seriesId.value, 'locked_script'), api.longVideo.listSeriesEpisodes(seriesId.value),
  ]);
  sources.value = src; bibles.value = bib; plans.value = pl; candidates.value = cand; lockedAggregates.value = locked; episodes.value = eps;
}
async function refresh(restoreArtifacts = false) {
  if (refreshing.value || busy.value) return;
  refreshing.value = true; loadError.value = ''; error.value = '';
  try { await fetchLists(); applyRestoredSelections(restoreArtifacts); }
  catch (e) { loadError.value = e instanceof Error ? e.message : String(e); }
  finally { refreshing.value = false; }
}
async function initialize() {
  
  try {
    const series = await api.longVideo.getSeries(seriesId.value);
    seriesTitle.value = series.title;
    await Promise.all([refresh(true), loadModels()]);
  } catch (e) { loadError.value = e instanceof Error ? e.message : String(e); }
}

function clearArtifact(kind: 'source' | 'bible' | 'plan' | 'lock', state: ArtifactView['state'] = 'loading') {
  artifactViews[kind] = { state, bodyText: '', error: '' };
  rawArtifacts[kind] = null;
}
async function loadArtifactInto(kind: 'source' | 'bible' | 'plan' | 'lock', ref: ArtifactRef | null) {
  const generation = ++artifactGeneration;
  if (!ref) { clearArtifact(kind, 'unsupported'); return; }
  clearArtifact(kind);
  try {
    const artifact = await api.production.loadArtifact(ref);
    if (generation !== artifactGeneration) return;
    rawArtifacts[kind] = artifact;
    const body = novelArtifactBody(artifact);
    artifactViews[kind] = body ? { state: 'loaded', bodyText: JSON.stringify(body, null, 2), error: '' } : { state: 'empty', bodyText: '', error: '' };
  } catch (e) {
    if (generation !== artifactGeneration) return;
    artifactViews[kind] = { state: 'error', bodyText: '', error: e instanceof Error ? e.message : String(e) };
  }
}
async function loadSelectedArtifacts() {
  const generation = ++artifactGeneration;
  const requests = (['source', 'bible', 'plan'] as const).map(async (kind) => {
    const aggregate = kind === 'source' ? selectedSource.value : kind === 'bible' ? selectedBible.value : selectedPlan.value;
    const ref = artifactRef(aggregate, kind === 'source' ? 'source_ref' : kind === 'bible' ? 'bible_ref' : 'plan_ref');
    if (!ref) { clearArtifact(kind, 'unsupported'); return; }
    clearArtifact(kind);
    try {
      const artifact = await api.production.loadArtifact(ref);
      if (generation !== artifactGeneration) return;
      rawArtifacts[kind] = artifact;
      const body = novelArtifactBody(artifact);
      artifactViews[kind] = body ? { state: 'loaded', bodyText: JSON.stringify(body, null, 2), error: '' } : { state: 'empty', bodyText: '', error: '' };
    } catch (e) {
      if (generation !== artifactGeneration) return;
      artifactViews[kind] = { state: 'error', bodyText: '', error: e instanceof Error ? e.message : String(e) };
    }
  });
  await Promise.all(requests);
}
async function loadLockArtifact() { if (inspectedLock.value) await loadArtifactInto('lock', inspectedLock.value.ref); }

function selectSource(row: ProductionRecord) {
  sourceId.value = row.id;
  const linkedBible = bibles.value.find((bible) => stateText(bible, 'source_id') === row.id);
  if (linkedBible) bibleId.value = linkedBible.id;
  sourceComposerOpen.value = false;
  applyRestoredSelections(true);
}
function selectBible(row: ProductionRecord) {
  bibleId.value = row.id; bibleFindings.value = [];
  const linkedPlan = plans.value.find((plan) => stateText(plan, 'bible_id') === row.id);
  if (linkedPlan) planId.value = linkedPlan.id;
  applyRestoredSelections(true);
}
function selectPlan(row: ProductionRecord) {
  planId.value = row.id; planFindings.value = []; candidateFindings.value = [];
  selectedCandidate.value = ''; scriptPreview.value = '';
  planBlockers.value = stateNumber(row, 'blockers');
  applyRestoredSelections(true);
}

async function importSource() {
  const result = await run(() => api.novel.importSource({ series_id: seriesId.value, title: novelTitle.value.trim() || undefined, text: novelText.value, import_kind: 'paste' }));
  if (!result) return;
  sourceId.value = result.source_id; notice.value = `${result.chapters.length} ${$tt('video.novelChapters')}`;
  novelText.value = ''; novelTitle.value = ''; sourceComposerOpen.value = false;
  await refresh(); applyRestoredSelections(true);
}
async function importFile(ev: Event) {
  const input = ev.target as HTMLInputElement;
  const file = input.files?.[0]; input.value = '';
  if (!file) return;
  error.value = '';
  try {
    const text = await file.text();
    if (!text.trim()) throw new Error(copy('文件没有可用文本。', 'The file contains no usable text.'));
    novelText.value = text;
    if (!novelTitle.value) novelTitle.value = file.name.replace(/\.(txt|md)$/i, '');
    sourceComposerOpen.value = true;
  } catch (e) { fail(e); }
}
async function extractBible() {
  const result = await run(() => api.novel.extractBible({ series_id: seriesId.value, source_id: sourceId.value, model: model.value || undefined }));
  if (!result) return;
  bibleId.value = result.bible_id; bibleFindings.value = result.findings || [];
  notice.value = result.findings?.length ? copy('提取完成，发现 {{n}} 条需要关注的内容。', 'Extraction complete with {{n}} finding(s) to review.', { n: result.findings.length }) : copy('原著圣经提取完成。', 'Source bible extracted.');
  await refresh(); applyRestoredSelections(true);
}
async function buildPlan() {
  const result = await run(() => api.novel.buildPlan({ series_id: seriesId.value, bible_id: bibleId.value, model: model.value || undefined, config: { ...config, must_keep: mustKeepText.value.split(/[,，]/).map((s) => s.trim()).filter(Boolean) } }));
  if (!result) return;
  planId.value = result.plan_id; planFindings.value = result.findings || []; planBlockers.value = result.blockers;
  selectedCandidate.value = ''; scriptPreview.value = '';
  await refresh(); applyRestoredSelections(true);
}
async function approvePlan() {
  const ok = await run(() => api.novel.approvePlan({ series_id: seriesId.value, plan_id: planId.value }));
  if (ok === null) return;
  notice.value = $tt('video.novelPlanApproved');
  await refresh(); applyRestoredSelections(true);
}
async function generateCandidate() {
  const result = await run(() => api.novel.generateCandidate({ series_id: seriesId.value, plan_id: planId.value, episode_number: candidateEpisode.value, model: model.value || undefined }));
  if (!result) return;
  scriptPreview.value = result.script_md; scriptError.value = ''; selectedCandidate.value = result.candidate_id; candidateFindings.value = [];
  await refresh(); applyRestoredSelections(false);
}
async function selectCandidate(row: ProductionRecord) {
  const generation = ++candidateGeneration;
  selectedCandidate.value = row.id; auditRunId.value = stateText(row, 'audit_run_id');
  candidateFindings.value = []; scriptPreview.value = ''; scriptError.value = ''; scriptLoading.value = true; syncQuery();
  try {
    const md = await api.novel.candidateScript(row.id);
    if (generation !== candidateGeneration) return;
    scriptPreview.value = md;
  } catch (e) {
    if (generation !== candidateGeneration) return;
    scriptError.value = e instanceof Error ? e.message : String(e);
  } finally { if (generation === candidateGeneration) scriptLoading.value = false; }
}
async function auditCandidate() {
  const result = await run(() => api.novel.auditCandidate({ series_id: seriesId.value, candidate_id: selectedCandidate.value, model: model.value || undefined }));
  if (!result) return;
  auditRunId.value = result.run_id; candidateFindings.value = result.findings || [];
  await refresh(); applyRestoredSelections(false);
}
async function crossAudit() {
  const result = await run(() => api.novel.crossAudit({ series_id: seriesId.value, plan_id: planId.value, model: model.value || undefined }));
  if (!result) return;
  candidateFindings.value = result.findings || [];
  notice.value = result.findings?.length ? copy('跨集审校返回 {{n}} 条发现；它们与当前候选审校检查点分开。', 'Cross-episode audit returned {{n}} finding(s), separate from the selected candidate’s checkpoint.', { n: result.findings.length }) : copy('跨集审校完成，未返回发现。', 'Cross-episode audit completed with no findings.');
}
async function repairCandidate() {
  const result = await run(() => api.novel.repairCandidate({ series_id: seriesId.value, candidate_id: selectedCandidate.value, model: model.value || undefined, audit_run_id: auditRunId.value }));
  if (!result) return;
  scriptPreview.value = result.script_md; auditRunId.value = ''; candidateFindings.value = [];
  lockChecked[selectedCandidate.value] = false;
  notice.value = copy('修复已更新候选，请重新审校。', 'Repair changed the candidate. Audit it again before locking.');
  await refresh(); applyRestoredSelections(false);
}
async function lockSelected() {
  const entries = checkedCandidates.value.map((row) => ({ episode_number: Number(stateNumber(row, 'episode_number') || 1), candidate_id: row.id,  }));
  if (!entries.length) return;
  const result = await run(() => api.novel.selectAndLock({ series_id: seriesId.value, plan_id: planId.value, entries }));
  if (!result) return;
  locks.value = result.locks;
  for (const entry of entries) lockChecked[entry.candidate_id] = false;
  notice.value = copy('已锁定 {{n}} 个候选；未触发媒体生成。', 'Locked {{n}} candidate(s); no media generation was started.', { n: result.locks.length });
  await refresh();
  inspectedLockId.value = result.locks[0]?.locked_script_id ?? lockRows.value[0]?.id ?? '';
  applyRestoredSelections(false);
}
function requestWriteSeason() {
  if (!locks.value.length) return;
  if (writeMode.value === 'append') { void writeSeason(); return; }
  if (!replaceEpisodeId.value) return;
  confirmReplace.value = false; replaceDialogOpen.value = true;
}
function onReplaceDialogChange(open: boolean) { replaceDialogOpen.value = open; if (!open) confirmReplace.value = false; }
async function writeSeason() {
  const writes = locks.value.map((lock) => ({ locked_script_id: lock.locked_script_id, replace_episode_id: writeMode.value === 'replace' ? replaceEpisodeId.value : undefined }));
  const result = await run(() => api.novel.writeSeason({ series_id: seriesId.value, season_number: seasonNumber.value, writes, confirm_replace: writeMode.value === 'replace' ? confirmReplace.value : false }));
  if (!result) return;
  replaceDialogOpen.value = false; confirmReplace.value = false;
  notice.value = $tt('video.novelWriteDone', { n: result.episodes.length });
  await refresh(); applyRestoredSelections(false);
}

watch(inspectedLock, (lock) => { clearArtifact('lock', lock ? 'unsupported' : 'empty'); });
watch(activeStage, (stage) => {
  if (stage === 'candidates' && currentCandidate.value && currentCandidate.value.id !== selectedCandidate.value) void selectCandidate(currentCandidate.value);
  else if (stage === 'candidates' && currentCandidate.value && !scriptPreview.value && !scriptLoading.value && !scriptError.value) void selectCandidate(currentCandidate.value);
  if (stage === 'plan' && rawArtifacts.plan) {
    Object.assign(config, novelPlanConfigPatch(novelArtifactBody(rawArtifacts.plan)));
    const keep = novelPlanConfigPatch(novelArtifactBody(rawArtifacts.plan)).must_keep;
    if (keep) mustKeepText.value = keep.join('，');
  }
});
watch(() => route.query, (query) => {
  const stage = stageFromQuery(query.stage);
  if (stage && stage !== activeStage.value) activeStage.value = stage;
  if (queryText(query.candidate) && queryText(query.candidate) !== selectedCandidate.value) selectedCandidate.value = queryText(query.candidate);
  if (queryText(query.source)) sourceId.value = queryText(query.source);
  if (queryText(query.bible)) bibleId.value = queryText(query.bible);
  if (queryText(query.plan)) planId.value = queryText(query.plan);
}, { deep: true });

onMounted(async () => {
  await initialize();
  if (!queryText(route.query.stage)) { activeStage.value = workspace.value.resumeStage; syncQuery(true); }
  if (activeStage.value === 'candidates' && currentCandidate.value) await selectCandidate(currentCandidate.value);
});
</script>

<style scoped>
.novel-workspace {
  --novel-ink: var(--dq-label-primary);
  --novel-muted: var(--dq-label-secondary);
  --novel-faint: var(--dq-label-tertiary);
  --novel-line: var(--dq-border);
  --novel-soft: var(--dq-surface-inset);
  --novel-accent: var(--dq-accent);
  --novel-accent-soft: var(--dq-accent-tint);
  --novel-green: var(--dq-success);
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 20px;
  width: 100%;
  max-width: none;
  height: 100%;
  min-height: 0;
  margin: 0 auto;
  padding: 32px 4px 48px;
  overflow-y: auto;
  box-sizing: border-box;
  color: var(--novel-ink);
  background: transparent;
  font-family: var(--dq-font-sans);
}
.novel-workspace *, .novel-workspace *::before, .novel-workspace *::after { box-sizing: border-box; }
.novel-workspace button, .novel-workspace input, .novel-workspace textarea, .novel-workspace select { font: inherit; }
.novel-workspace__header { display: flex; align-items: flex-end; justify-content: space-between; gap: 24px; }
.novel-workspace__heading { min-width: 0; }
.novel-workspace__back { margin: 0 0 20px -10px; color: var(--novel-muted) !important; }
.novel-workspace__header h1 { margin: 8px 0; font-family: var(--dq-font-serif, Georgia, serif); font-size: clamp(28px, 3.5vw, 40px); font-weight: 600; letter-spacing: -.035em; line-height: 1.1; }
.novel-workspace__header p { max-width: 790px; margin: 0; color: var(--novel-muted); font-size: var(--film-text-sm); line-height: 1.5; }
.novel-workspace__header-tools { display: flex; flex: 0 0 auto; align-items: center; gap: 22px; }
.novel-workspace__progress { display: flex; flex-direction: column; align-items: flex-end; gap: 3px; }
.novel-workspace__progress strong { font-family: var(--dq-font-serif, Georgia, serif); font-size: var(--film-text-2xl); font-weight: 500; }
.novel-workspace__progress strong span { color: var(--novel-faint); font-size: var(--film-text-md); }
.novel-workspace__progress > span { color: var(--novel-muted); font-size: var(--film-text-sm); }
.novel-workspace__shell { display: grid; grid-template-columns: 228px minmax(0, 1fr); align-items: start; gap: 18px; min-height: 0; }
.novel-workspace__rail { position: sticky; top: 0; padding: 20px 12px 12px; border: 1px solid var(--novel-line); border-radius: var(--film-radius-md); background: var(--film-inset); box-shadow: var(--dq-shadow-sm); }
.novel-workspace__rail-head { display: flex; flex-direction: column; gap: 4px; padding: 0 10px 18px; }
.novel-workspace__rail-head > span { font-size: var(--film-text-sm); font-weight: 650; }
.novel-workspace__rail-head small { color: var(--novel-faint); font-size: var(--film-text-sm); }
.novel-workspace__steps { display: flex; flex-direction: column; gap: 3px; }
.novel-workspace__step { display: flex; align-items: center; gap: 10px; width: 100%; min-width: 0; padding: 12px 10px; border: 1px solid transparent; border-radius: var(--film-radius-sm); background: transparent; color: var(--novel-muted); text-align: left; cursor: pointer; transition: background .15s, border-color .15s; }
.novel-workspace__step:hover { background: var(--novel-soft); }
.novel-workspace__step.is-active { border-color: var(--film-line); background: var(--novel-accent-soft); color: var(--novel-ink); }
.novel-workspace__step-number { display: inline-grid; flex: 0 0 auto; place-items: center; width: 26px; height: 26px; border: 1px solid var(--novel-line); border-radius: 50%; background: var(--film-panel); color: var(--novel-faint); font-family: var(--dq-font-family-mono, monospace); font-size: var(--film-text-sm); }
.novel-workspace__step-number[data-status='ready'] { border-color: color-mix(in srgb, var(--dq-success) 30%, transparent); background: color-mix(in srgb, var(--dq-success) 12%, transparent); color: var(--novel-green); }
.novel-workspace__step-copy { display: flex; flex: 1; flex-direction: column; gap: 3px; min-width: 0; }
.novel-workspace__step-copy strong { overflow: hidden; font-size: var(--film-text-sm); font-weight: 600; text-overflow: ellipsis; white-space: nowrap; }
.novel-workspace__step-copy small { color: var(--novel-faint); font-size: var(--film-text-sm); }
.novel-workspace__step-alert { display: grid; place-items: center; min-width: 18px; height: 18px; padding: 0 4px; border-radius: var(--film-radius-sm); background: color-mix(in srgb, var(--dq-danger) 10%, transparent); color: var(--dq-danger); font-size: var(--film-text-sm); }
.novel-workspace__resume { width: 100%; justify-content: space-between; margin-top: 12px; border-top: 1px solid var(--novel-line); border-radius: 0 !important; color: var(--novel-accent) !important; font-size: var(--film-text-sm) !important; }
.novel-workspace__main { position: relative; min-width: 0; min-height: 500px; padding: clamp(20px, 3vw, 34px); border: 1px solid var(--novel-line); border-radius: var(--film-radius-md); background: var(--film-panel); box-shadow: var(--dq-shadow-md); }
.novel-workspace__stage-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; margin-bottom: 26px; padding-bottom: 22px; border-bottom: 1px solid var(--novel-line); }
.novel-workspace__stage-index { display: block; margin-bottom: 8px; color: var(--novel-accent); font-size: var(--film-text-sm); font-weight: 650; letter-spacing: .09em; text-transform: uppercase; }
.novel-workspace__stage-head h2 { margin: 0; font-family: var(--dq-font-serif, Georgia, serif); font-size: var(--film-text-xl); font-weight: 500; letter-spacing: -.02em; line-height: 1.35; }
.novel-workspace__stage-head p { margin: 7px 0 0; color: var(--novel-muted); font-size: var(--film-text-sm); line-height: 1.6; }
.novel-workspace__stage-layout { display: grid; grid-template-columns: minmax(0, 1fr); gap: 26px; min-width: 0; }
.novel-workspace__stage-layout.has-inspector { grid-template-columns: minmax(0, 1fr) minmax(200px, 248px); }
.novel-workspace__editor { display: flex; flex-direction: column; gap: 24px; min-width: 0; }
.novel-workspace__form { display: flex; flex-direction: column; gap: 15px; padding: 20px; border: 1px solid var(--novel-line); border-radius: var(--film-radius-md); background: var(--film-panel); }
.novel-workspace__form-intro { display: flex; align-items: center; gap: 12px; }
.novel-workspace__form-intro h3 { margin: 0 0 4px; font-size: var(--film-text-sm); font-weight: 600; }
.novel-workspace__form-intro p { margin: 0; color: var(--novel-faint); font-family: var(--dq-font-family-mono, monospace); font-size: var(--film-text-sm); }
.novel-workspace__icon { display: grid; place-items: center; width: 36px; height: 36px; border: 1px solid var(--film-line); border-radius: var(--film-radius-sm); background: var(--novel-accent-soft); color: var(--novel-accent); font-family: Georgia, serif; font-size: var(--film-text-sm); }
.novel-workspace__field { display: flex; flex: 1; flex-direction: column; gap: 6px; min-width: 0; color: var(--novel-muted); font-size: var(--film-text-sm); }
.novel-workspace__field :is(.dq-input, textarea) { width: 100%; border-color: var(--novel-line); border-radius: var(--film-radius-sm); background: var(--film-panel); color: var(--novel-ink); font-size: var(--film-text-sm); }
.novel-workspace__field :is(.dq-input, textarea):focus { border-color: var(--dq-accent-muted); outline: 2px solid var(--dq-focus-ring); }
.novel-workspace__field textarea { min-height: 180px; padding: 12px; line-height: 1.8; resize: vertical; }
.novel-workspace__field-note { flex: 1 1 100%; margin: -3px 0 0; color: var(--novel-muted); font-size: var(--film-text-sm); line-height: 1.5; }
.novel-workspace__text-meta { display: flex; justify-content: space-between; gap: 14px; margin-top: -7px; color: var(--novel-faint); font-size: var(--film-text-sm); line-height: 1.5; }
.novel-workspace__text-meta span:last-child { text-align: right; }
.novel-workspace__grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 13px; }
.novel-workspace__model { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 10px; }
.novel-workspace__model > .dq-button { flex: 0 0 auto; }
.novel-workspace__model--stack { align-items: stretch; }
.novel-workspace__actions { display: flex; flex-wrap: wrap; align-items: center; gap: 9px; }
.novel-workspace__current { display: flex; flex-direction: column; gap: 18px; min-width: 0; padding: 20px; border: 1px solid var(--novel-line); border-radius: var(--film-radius-md); }
.novel-workspace__section-title { display: flex; align-items: center; justify-content: space-between; gap: 14px; min-width: 0; }
.novel-workspace__section-title > div { min-width: 0; }
.novel-workspace__section-title h3 { margin: 4px 0 0; overflow-wrap: anywhere; font-size: var(--film-text-sm); font-weight: 600; }
.novel-workspace__section-title p { margin: 5px 0 0; color: var(--novel-muted); font-size: var(--film-text-sm); line-height: 1.6; }
.novel-workspace__count { display: inline-grid; flex: 0 0 auto; place-items: center; min-width: 22px; height: 22px; padding: 0 6px; border-radius: var(--film-radius-md); background: var(--novel-soft); color: var(--novel-muted); font-size: var(--film-text-sm); }
.novel-workspace__status { display: inline-flex; flex: 0 0 auto; align-items: center; width: fit-content; padding: 4px 8px; border-radius: var(--film-radius-xs); background: var(--novel-soft); color: var(--novel-muted); font-size: var(--film-text-sm); white-space: nowrap; }
.novel-workspace__status[data-tone='success'] { background: color-mix(in srgb, var(--dq-success) 12%, transparent); color: var(--novel-green); }
.novel-workspace__status[data-tone='danger'] { background: color-mix(in srgb, var(--dq-danger) 10%, transparent); color: var(--dq-danger); }
.novel-workspace__status[data-tone='warning'] { background: color-mix(in srgb, var(--dq-warning) 12%, transparent); color: var(--dq-warning); }
.novel-workspace__status[data-tone='active'] { background: color-mix(in srgb, var(--dq-info) 10%, transparent); color: var(--dq-info); }
.novel-workspace__metrics { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); border-block: 1px solid var(--novel-line); }
.novel-workspace__metrics > div { display: flex; flex-direction: column; gap: 4px; min-width: 0; padding: 14px 10px; border-right: 1px solid var(--novel-line); }
.novel-workspace__metrics > div:first-child { padding-left: 0; }
.novel-workspace__metrics > div:last-child { border-right: 0; }
.novel-workspace__metrics strong { overflow: hidden; font-family: var(--dq-font-serif, Georgia, serif); font-size: var(--film-text-xl); font-weight: 500; text-overflow: ellipsis; white-space: nowrap; }
.novel-workspace__metrics span { color: var(--novel-faint); font-size: var(--film-text-sm); }
.novel-workspace__metrics .has-blockers strong { color: var(--dq-danger); }
.novel-workspace__collection { display: flex; flex-direction: column; gap: 13px; min-width: 0; }
.novel-workspace__records { display: flex; flex-direction: column; gap: 6px; }
.novel-workspace__record { display: flex; align-items: center; gap: 11px; min-width: 0; padding: 12px; border: 1px solid var(--novel-line); border-radius: var(--film-radius-sm); background: var(--film-panel); color: var(--novel-ink); text-align: left; cursor: pointer; }
.novel-workspace__record:hover { background: var(--film-panel); }
.novel-workspace__record.is-selected { border-color: var(--film-line-strong); background: var(--film-inset); }
.novel-workspace__record-marker { flex: 0 0 auto; width: 5px; height: 5px; border-radius: 50%; background: var(--film-line); }
.novel-workspace__record.is-selected .novel-workspace__record-marker { background: var(--novel-accent); }
.novel-workspace__record-copy { display: flex; flex: 1; flex-direction: column; gap: 4px; min-width: 0; }
.novel-workspace__record-copy strong { overflow: hidden; font-size: var(--film-text-sm); font-weight: 550; text-overflow: ellipsis; white-space: nowrap; }
.novel-workspace__record-copy small { overflow: hidden; color: var(--novel-faint); font-family: var(--dq-font-family-mono, monospace); font-size: var(--film-text-sm); text-overflow: ellipsis; white-space: nowrap; }
.novel-workspace__record-copy > span { color: var(--novel-muted); font-size: var(--film-text-sm); }
.novel-workspace__inspector { min-width: 0; padding-left: 22px; border-left: 1px solid var(--novel-line); }
.novel-workspace__inspector h3 { margin: 7px 0 18px; overflow-wrap: anywhere; font-family: var(--dq-font-serif, Georgia, serif); font-size: var(--film-text-md); font-weight: 500; }
.novel-workspace__metadata { display: flex; flex-direction: column; gap: 13px; margin: 0 0 20px; }
.novel-workspace__metadata > div { min-width: 0; }
.novel-workspace__metadata dt { margin-bottom: 4px; color: var(--novel-faint); font-family: var(--dq-font-family-mono, monospace); font-size: var(--film-text-sm); }
.novel-workspace__metadata dd { margin: 0; overflow-wrap: anywhere; color: var(--novel-muted); font-size: var(--film-text-sm); line-height: 1.5; }
.novel-workspace__precaution { display: flex; flex-direction: column; gap: 5px; margin: 20px 0 0; padding-top: 16px; border-top: 1px solid var(--novel-line); color: var(--novel-muted); font-size: var(--film-text-sm); line-height: 1.75; }
.novel-workspace__precaution strong { color: var(--novel-ink); font-size: var(--film-text-sm); font-weight: 600; }
.novel-workspace__precaution--inline { margin: 0; padding: 12px; border: 0; border-radius: var(--film-radius-sm); background: var(--novel-soft); }
.novel-workspace__context { display: flex; align-items: center; gap: 8px; padding: 11px 13px; border-radius: var(--film-radius-sm); background: var(--novel-soft); font-size: var(--film-text-sm); }
.novel-workspace__context > span { color: var(--novel-muted); }
.novel-workspace__context strong { flex: 1; overflow: hidden; font-weight: 550; text-overflow: ellipsis; white-space: nowrap; }
.novel-workspace__context button { padding: 0; border: 0; background: none; color: var(--novel-accent); font-size: var(--film-text-sm); cursor: pointer; }
.novel-workspace__next { display: flex; align-items: center; justify-content: space-between; gap: 16px; margin-top: 26px; padding-top: 20px; border-top: 1px solid var(--novel-line); }
.novel-workspace__next > span { max-width: 440px; color: var(--novel-muted); font-size: var(--film-text-sm); line-height: 1.6; }
.novel-workspace__artifact-body { min-width: 0; border: 1px solid var(--novel-line); border-radius: var(--film-radius-sm); background: var(--film-panel); }
.novel-workspace__artifact-body summary { display: flex; align-items: center; gap: 10px; padding: 10px 12px; color: var(--novel-muted); font-size: var(--film-text-sm); cursor: pointer; }
.novel-workspace__artifact-body summary small { margin-left: auto; color: var(--novel-faint); font-family: monospace; }
.novel-workspace__artifact-body pre { max-height: 480px; margin: 0; padding: 14px; overflow: auto; border-top: 1px solid var(--novel-line); color: #494c42; font-family: var(--dq-font-family-mono, monospace); font-size: var(--film-text-sm); line-height: 1.65; tab-size: 2; white-space: pre-wrap; overflow-wrap: anywhere; }
.novel-workspace__findings { display: flex; flex-direction: column; gap: 7px; }
.novel-workspace__finding { display: flex; align-items: flex-start; gap: 11px; padding: 11px 12px; border: 1px solid var(--novel-line); border-left: 3px solid var(--dq-warning); border-radius: var(--film-radius-xs); background: var(--film-inset); }
.novel-workspace__finding[data-severity='blocker'] { border-left-color: var(--dq-danger); background: var(--film-inset); }
.novel-workspace__finding > span { padding-top: 2px; color: var(--novel-muted); font-family: monospace; font-size: var(--film-text-2xs); text-transform: uppercase; }
.novel-workspace__finding > div { min-width: 0; }
.novel-workspace__finding strong { display: flex; flex-wrap: wrap; gap: 8px; font-family: monospace; font-size: var(--film-text-sm); font-weight: 600; }
.novel-workspace__finding strong small { color: var(--novel-muted); font-weight: 400; }
.novel-workspace__finding p { margin: 5px 0; font-size: var(--film-text-sm); line-height: 1.65; }
.novel-workspace__finding > div > small { color: var(--novel-muted); font-size: var(--film-text-sm); line-height: 1.6; }
.novel-workspace__candidate-layout { display: grid; grid-template-columns: minmax(190px, 230px) minmax(0, 1fr); gap: 24px; }
.novel-workspace__candidate-list { display: flex; flex-direction: column; gap: 12px; min-width: 0; padding-right: 22px; border-right: 1px solid var(--novel-line); }
.novel-workspace__generate { display: flex; align-items: flex-end; gap: 8px; }
.novel-workspace__generate .novel-workspace__field { max-width: 70px; }
.novel-workspace__candidate-row { display: flex; align-items: flex-start; justify-content: space-between; gap: 8px; width: 100%; padding: 11px 9px; border: 1px solid transparent; border-radius: var(--film-radius-sm); background: transparent; color: var(--novel-ink); text-align: left; cursor: pointer; }
.novel-workspace__candidate-row:hover { background: var(--novel-soft); }
.novel-workspace__candidate-row.is-selected { border-color: var(--film-line); background: var(--novel-accent-soft); }
.novel-workspace__candidate-row > span:first-child { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.novel-workspace__candidate-row strong { font-size: var(--film-text-sm); font-weight: 600; }
.novel-workspace__candidate-row small { overflow: hidden; color: var(--novel-faint); font-family: monospace; font-size: var(--film-text-2xs); text-overflow: ellipsis; white-space: nowrap; }
.novel-workspace__candidate-detail { display: flex; flex-direction: column; gap: 17px; min-width: 0; }
.novel-workspace__inline-meta { display: flex; flex-wrap: wrap; gap: 9px 16px; margin: 0; }
.novel-workspace__inline-meta > div { min-width: 0; }
.novel-workspace__inline-meta dt { color: var(--novel-faint); font-family: monospace; font-size: var(--film-text-2xs); }
.novel-workspace__inline-meta dd { max-width: 240px; margin: 3px 0 0; overflow: hidden; color: var(--novel-muted); font-size: var(--film-text-sm); text-overflow: ellipsis; white-space: nowrap; }
.novel-workspace__script { display: flex; flex-direction: column; gap: 10px; }
.novel-workspace__script > .novel-workspace__section-title > span { color: var(--novel-faint); font-size: var(--film-text-sm); }
.novel-workspace__script pre { min-height: 140px; max-height: 560px; margin: 0; padding: 20px; overflow: auto; border: 1px solid var(--novel-line); border-radius: var(--film-radius-sm); background: var(--film-panel); color: var(--dq-label-primary); font-family: var(--dq-font-sans); font-size: var(--film-text-sm); line-height: 1.85; white-space: pre-wrap; overflow-wrap: anywhere; }
.novel-workspace__check { display: inline-flex; align-items: center; gap: 8px; color: var(--novel-muted); font-size: var(--film-text-sm); cursor: pointer; }
.novel-workspace__check input { accent-color: var(--novel-accent); }
.novel-workspace__locks { display: flex; flex-direction: column; gap: 7px; }
.novel-workspace__lock { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 13px; border: 1px solid var(--novel-line); border-radius: var(--film-radius-sm); background: var(--film-panel); color: var(--novel-ink); text-align: left; cursor: pointer; }
.novel-workspace__lock.is-selected { border-color: var(--film-line-strong); background: var(--film-inset); }
.novel-workspace__lock > span:first-child { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.novel-workspace__lock strong { overflow-wrap: anywhere; font-size: var(--film-text-sm); font-weight: 550; }
.novel-workspace__lock small { overflow-wrap: anywhere; color: var(--novel-faint); font-family: monospace; font-size: var(--film-text-sm); }
.novel-workspace__empty { margin: 0; padding: 12px; border: 1px dashed var(--novel-line); border-radius: var(--film-radius-sm); color: var(--novel-muted); font-size: var(--film-text-sm); line-height: 1.7; }
.novel-workspace__empty-state { display: flex; flex-direction: column; align-items: center; gap: 10px; padding: 54px 20px; text-align: center; }
.novel-workspace__empty-state h3 { margin: 0; font-family: var(--dq-font-serif, Georgia, serif); font-size: var(--film-text-lg); font-weight: 500; }
.novel-workspace__empty-state p { max-width: 420px; margin: 0 0 8px; color: var(--novel-muted); font-size: var(--film-text-sm); line-height: 1.7; }
.novel-workspace__empty-state--compact { padding: 24px; border: 1px dashed var(--novel-line); border-radius: var(--film-radius-sm); color: var(--novel-muted); font-size: var(--film-text-sm); line-height: 1.7; }
.novel-workspace__inline-error { margin: 0; padding: 11px; border-radius: var(--film-radius-sm); background: color-mix(in srgb, var(--dq-danger) 10%, transparent); color: var(--dq-danger); font-size: var(--film-text-sm); line-height: 1.6; }
.novel-workspace__alert-detail { margin: 4px 0 12px; font-size: var(--film-text-sm); }
.novel-workspace__loading { display: flex; flex-direction: column; align-items: center; gap: 10px; padding: 100px 20px; color: var(--novel-muted); }
.novel-workspace__loading strong { color: var(--novel-ink); font-size: var(--film-text-sm); font-weight: 500; }
.novel-workspace__loading p { margin: 0; font-size: var(--film-text-sm); }
.novel-workspace__spinner { display: inline-block; width: 15px; height: 15px; border: 1.5px solid color-mix(in srgb, var(--novel-accent) 15%, transparent); border-top-color: var(--novel-accent); border-radius: 50%; animation: novel-spin .8s linear infinite; }
.novel-workspace__busy { position: fixed; z-index: 20; right: 28px; bottom: 24px; display: flex; align-items: center; gap: 9px; padding: 11px 15px; border: 1px solid var(--novel-line); border-radius: var(--film-radius-sm); background: color-mix(in srgb, var(--film-panel) 93%, transparent); box-shadow: 0 5px 24px #34372c12; color: var(--novel-muted); font-size: var(--film-text-sm); }
.novel-workspace__confirm { display: flex; flex-direction: column; gap: 18px; }
.novel-workspace__confirm > p { margin: 0; color: var(--novel-muted); font-size: var(--film-text-sm); line-height: 1.8; }
.novel-workspace__confirm-target { display: flex; flex-direction: column; gap: 6px; padding: 13px; border-radius: var(--film-radius-sm); background: var(--novel-soft); }
.novel-workspace__confirm-target span { color: var(--novel-muted); font-size: var(--film-text-sm); }
.novel-workspace__confirm-target strong { font-size: var(--film-text-sm); font-weight: 550; }
.novel-workspace__confirm .novel-workspace__actions { justify-content: flex-end; }
.novel-workspace button:focus-visible, .novel-workspace input:focus-visible, .novel-workspace select:focus-visible, .novel-workspace textarea:focus-visible, .novel-workspace summary:focus-visible { outline: 2px solid var(--dq-accent-muted); outline-offset: 2px; }
@keyframes novel-spin { to { transform: rotate(360deg); } }
@media (max-width: 1180px) {
  .novel-workspace__stage-layout.has-inspector { grid-template-columns: minmax(0, 1fr); }
  .novel-workspace__inspector { padding: 20px 0 0; border-top: 1px solid var(--novel-line); border-left: 0; }
  .novel-workspace__metadata { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
@media (max-width: 880px) {
  .novel-workspace__shell { grid-template-columns: minmax(0, 1fr); }
  .novel-workspace__rail { position: static; padding: 10px; overflow-x: auto; }
  .novel-workspace__rail-head, .novel-workspace__resume { display: none; }
  .novel-workspace__steps { flex-direction: row; min-width: 630px; }
  .novel-workspace__step { padding: 9px; }
  .novel-workspace__candidate-layout { grid-template-columns: minmax(0, 1fr); }
  .novel-workspace__candidate-list { padding: 0 0 20px; border-right: 0; border-bottom: 1px solid var(--novel-line); }
}
@media (max-width: 600px) {
  .novel-workspace { padding-inline: 16px; }
  .novel-workspace__header { align-items: flex-start; }
  .novel-workspace__header-tools { gap: 10px; }
  .novel-workspace__progress { display: none; }
  .novel-workspace__main { padding: 18px 14px; }
  .novel-workspace__grid { grid-template-columns: minmax(0, 1fr); }
  .novel-workspace__next, .novel-workspace__stage-head { align-items: flex-start; flex-direction: column; }
  .novel-workspace__text-meta { flex-direction: column; }
  .novel-workspace__text-meta span:last-child { text-align: left; }
}
@media (prefers-reduced-motion: reduce) { .novel-workspace__spinner { animation-duration: 1.8s; } }
</style>
