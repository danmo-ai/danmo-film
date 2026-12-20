<template>
  <section class="lv-cast-workshop lv-section" :style="episodeAspectStyle">
    <LongVideoDeleteEntityDialog
      :open="Boolean(deleteTarget)"
      :name="deleteTarget?.name || ''"
      :kind-label="isZh ? '角色' : 'Character'"
      :title="isZh ? '删除角色并备份' : 'Delete character and back up'"
      @cancel="deleteTarget = null"
      @confirm="confirmEntityDelete"
    />
    <div v-if="!characters.length" class="lv-cast-workshop__empty">
      <div class="lv-cast-workshop__empty-card">
        <p class="lv-cast-workshop__empty-text">{{ $tt('video.longVideoCastRosterEmpty') }}</p>
        <DqButton type="primary" @click="onAddCharacter">
          <DqIcon :size="12"><Plus /></DqIcon>
          {{ $tt('video.longVideoCastAddCharacter') }}
        </DqButton>
      </div>
    </div>

    <div v-else class="lv-cast-workshop__body">
      <nav class="lv-cast-workshop__sidebar" :aria-label="$tt('video.longVideoCastSidebarAria')">
        <button
          v-for="(ch, ci) in characters"
          :key="ch.id"
          type="button"
          class="lv-cast-workshop__char"
          :class="{ 'lv-cast-workshop__char--active': selectedIndex === ci }"
          :aria-pressed="selectedIndex === ci"
          @click="selectedIndex = ci"
        >
          <div
            class="lv-cast-workshop__char-thumb"
            :class="{ 'lv-cast-workshop__char-thumb--empty': !primaryPortraitAsset(ch) }"
          >
            <img v-if="primaryPortraitAsset(ch)" :src="portraitUrl(primaryPortraitAsset(ch)!)" alt="" />
            <span v-else class="lv-cast-workshop__char-initial">{{ characterInitial(ch.name) }}</span>
          </div>
          <div class="lv-cast-workshop__char-info">
            <span class="lv-cast-workshop__char-name">{{ ch.name.trim() || $tt('video.longVideoCastNewCharacterName') }}</span>
            <span class="lv-cast-workshop__char-meta">
              <span
                v-if="seriesLinked"
                class="lv-cast-workshop__source-badge"
                :class="characterSource(ch) === 'series' ? 'is-series' : 'is-episode'"
              >
                {{
                  characterSource(ch) === 'series'
                    ? $tt('video.longVideoCastSourceSeries')
                    : $tt('video.longVideoCastSourceEpisode')
                }}
              </span>
              <span class="lv-cast-workshop__char-status">
                {{ $tt('video.longVideoCastLookCount', { n: ch.looks.length }) }}
                ·
                {{ $tt('video.longVideoCastCharReady', { n: portraitCountForCharacter(ch) }) }}
              </span>
            </span>
          </div>
          <span
            v-if="!characterPortraitsComplete(ch)"
            class="lv-cast-workshop__char-warn"
            :title="$tt('video.longVideoCastPortraitMissing')"
          />
        </button>
        <button type="button" class="lv-cast-workshop__char lv-cast-workshop__char--add" @click="onAddCharacter">
          <span class="lv-cast-workshop__char-add-icon" aria-hidden="true">
            <DqIcon :size="14"><Plus /></DqIcon>
          </span>
          <span>{{ $tt('video.longVideoCastAddCharacter') }}</span>
        </button>
      </nav>

      <div
        v-if="selectedCharacter"
        class="lv-cast-workshop__detail"
        :aria-busy="Boolean(pendingDeletion)"
      >
        <header class="lv-cast-workshop__detail-head">
          <div class="lv-cast-workshop__detail-identity">
            <div
              class="lv-cast-workshop__detail-avatar"
              :class="{ 'lv-cast-workshop__detail-avatar--photo': Boolean(primaryPortraitAsset(selectedCharacter)) }"
            >
              <img
                v-if="primaryPortraitAsset(selectedCharacter)"
                :src="portraitUrl(primaryPortraitAsset(selectedCharacter)!)"
                alt=""
              />
              <span v-else>{{ characterInitial(selectedCharacter.name) }}</span>
            </div>
            <div class="lv-cast-workshop__detail-copy">
              <DqInput
                :model-value="selectedCharacter.name"
                size="sm"
                class="lv-cast-workshop__detail-name"
                :placeholder="$tt('video.longVideoCastNameExamplePh')"
                :disabled="identityReadOnly"
                @update:model-value="onCharacterName(selectedIndex, $event)"
              />
              <div class="lv-cast-workshop__detail-meta">
                <span
                  v-if="seriesLinked"
                  class="lv-cast-workshop__detail-chip"
                  :class="isSelectedSeriesRef ? 'is-series' : 'is-episode'"
                >
                  {{
                    isSelectedSeriesRef
                      ? $tt('video.longVideoCastSourceSeries')
                      : $tt('video.longVideoCastSourceEpisode')
                  }}
                </span>
                <span class="lv-cast-workshop__detail-chip">
                  {{ $tt('video.longVideoCastLookCount', { n: selectedCharacter.looks.length }) }}
                </span>
                <span
                  class="lv-cast-workshop__detail-chip"
                  :class="{ 'is-complete': characterPortraitsComplete(selectedCharacter) }"
                >
                  {{ $tt('video.longVideoCastCharReady', { n: portraitCountForCharacter(selectedCharacter) }) }}
                </span>
              </div>
            </div>
          </div>
          <div class="lv-cast-workshop__detail-actions">
            <DqButton
              v-if="canRestoreFromSeries"
              size="sm"
              type="text"
              @click="emit('restore-series-master', selectedCharacter?.id)"
            >
              {{ $tt('video.longVideoRestoreSeriesMaster') }}
            </DqButton>
            <DqButton
              v-if="canPromoteSelectedToSeries"
              size="sm"
              type="text"
              @click="emit('promote-to-series', selectedCharacter!.id)"
            >
              {{ $tt('video.longVideoPromoteCharacterToSeries') }}
            </DqButton>
            <DqButton size="sm" type="default" :disabled="Boolean(pendingDeletion)" @click="addLook(selectedIndex)">
              <DqIcon :size="12"><Plus /></DqIcon>
              {{ $tt('video.longVideoCastAddLook') }}
            </DqButton>
            <DqButton
              v-if="!identityReadOnly"
              size="sm"
              type="default"
              :loading="batchGenerating"
              :disabled="batchGenerating || portraitGeneratingKey != null || !missingCastRefCount"
              @click="emit('batch-generate-refs')"
            >
              {{ $tt('video.longVideoCastBatchRefs', { n: missingCastRefCount }) }}
            </DqButton>
            <DqButton
              type="primary"
              size="sm"
              :loading="saving"
              :disabled="Boolean(pendingDeletion)"
              @click="emit('save')"
            >
              {{ $tt('video.longVideoSaveStepCast') }}
            </DqButton>
            <DqIconButton
              type="text"
              size="sm"
              class="lv-cast-workshop__detail-delete"
              :class="{ 'is-pending': pendingDeletion === 'character' }"
              :label="$tt('video.longVideoCastRemove')"
              :disabled="Boolean(pendingDeletion)"
              @click="removeCharacter(selectedIndex)"
            >
              <DqIcon :size="14"><Delete /></DqIcon>
            </DqIconButton>
          </div>
        </header>

        <section class="lv-cast-workshop__identity" :aria-label="$tt('video.longVideoCastIdentitySection')">
          <div class="lv-cast-workshop__identity-head">
            <h3 class="lv-cast-workshop__identity-title">{{ $tt('video.longVideoCastIdentitySection') }}</h3>
            <p
              v-if="identityReadOnly"
              class="lv-cast-workshop__identity-hint"
            >
              {{ $tt('video.longVideoIdentityReadOnlyHint') }}
            </p>
            <p
              v-else-if="!characterVisualIdentity(selectedCharacter)"
              class="lv-cast-workshop__identity-hint"
            >
              {{ $tt('video.longVideoCastVisualIdentityHint') }}
            </p>
          </div>
          <div class="lv-cast-workshop__identity-form">
            <label class="lv-cast-workshop__field">
              <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastRoleLabel') }}</span>
              <DqSelect
                :model-value="selectedCharacter.role || 'supporting'"
                :disabled="identityReadOnly"
                @update:model-value="onCharacterRole(selectedIndex, $event)"
              >
                <DqOption :label="$tt('video.longVideoCastRoleProtagonist')" value="protagonist" />
                <DqOption :label="$tt('video.longVideoCastRoleSupporting')" value="supporting" />
                <DqOption :label="$tt('video.longVideoCastRoleExtra')" value="extra" />
              </DqSelect>
            </label>
            <label class="lv-cast-workshop__field">
              <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastAliasesLabel') }}</span>
              <DqInput
                :model-value="(selectedCharacter.aliases ?? []).join('、')"
                :placeholder="$tt('video.longVideoCastAliasesPh')"
                :disabled="identityReadOnly"
                @update:model-value="onCharacterAliases(selectedIndex, $event)"
              />
            </label>
            <label class="lv-cast-workshop__field">
              <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastAgeRangeLabel') }}</span>
              <DqInput
                :model-value="selectedCharacter.age_range || ''"
                :placeholder="$tt('video.longVideoCastAgeRangePh')"
                :disabled="identityReadOnly"
                @update:model-value="onCharacterField(selectedIndex, 'age_range', $event)"
              />
            </label>
            <label class="lv-cast-workshop__field">
              <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastGenderLabel') }}</span>
              <DqInput
                :model-value="selectedCharacter.gender_presentation || ''"
                :placeholder="$tt('video.longVideoCastGenderPh')"
                :disabled="identityReadOnly"
                @update:model-value="onCharacterField(selectedIndex, 'gender_presentation', $event)"
              />
            </label>
            <label class="lv-cast-workshop__field lv-cast-workshop__field--wide">
              <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastBaselineLabel') }}</span>
              <DqInput
                :model-value="selectedCharacter.identity_baseline || ''"
                :placeholder="$tt('video.longVideoCastBaselinePh')"
                :disabled="identityReadOnly"
                @update:model-value="onCharacterField(selectedIndex, 'identity_baseline', $event)"
              />
            </label>
            <label class="lv-cast-workshop__field lv-cast-workshop__field--wide">
              <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastVisualIdentityLabel') }}</span>
              <DqInput
                :model-value="selectedCharacter.visual_identity || ''"
                type="textarea"
                :rows="2"
                :placeholder="$tt('video.longVideoCastVisualIdentityPh')"
                :disabled="identityReadOnly"
                @update:model-value="onCharacterField(selectedIndex, 'visual_identity', $event)"
              />
            </label>
            <label class="lv-cast-workshop__field lv-cast-workshop__field--wide">
              <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastVoiceMannerLabel') }}</span>
              <DqInput
                :model-value="selectedCharacter.voice_manner || ''"
                :placeholder="$tt('video.longVideoCastVoiceMannerPh')"
                :disabled="identityReadOnly"
                @update:model-value="onCharacterField(selectedIndex, 'voice_manner', $event)"
              />
            </label>
            <label class="lv-cast-workshop__field lv-cast-workshop__field--wide">
              <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastPerformanceNotesLabel') }}</span>
              <DqInput
                :model-value="selectedCharacter.performance_notes || ''"
                type="textarea"
                :rows="2"
                :placeholder="$tt('video.longVideoCastPerformanceNotesPh')"
                :disabled="identityReadOnly"
                @update:model-value="onCharacterField(selectedIndex, 'performance_notes', $event)"
              />
            </label>
          </div>
        </section>

        <section
          v-if="episodeId && selectedCharacter"
          class="lv-cast-workshop__voice"
          :aria-label="$tt('video.longVideoCastVoiceBindTitle')"
        >
          <div class="lv-cast-workshop__identity-head">
            <h3 class="lv-cast-workshop__identity-title">{{ $tt('video.longVideoCastVoiceBindTitle') }}</h3>
            <p class="lv-cast-workshop__identity-hint">{{ $tt('video.longVideoCastVoiceBindHint') }}</p>
          </div>
          <p class="lv-cast-workshop__voice-current">
            {{ $tt('video.longVideoCastVoiceCurrent') }}:
            <code v-if="currentVoiceId" :title="currentVoiceId">{{ selectedCharacter.voice_label || selectedCharacter.voice_vendor_id || currentVoiceId }}</code>
            <span v-else>{{ $tt('video.longVideoCastVoiceUnbound') }}</span>
          </p>
          <p v-if="!audioProfiles.length" class="lv-cast-workshop__identity-hint">{{ $tt('video.longVideoCastVoiceNoProfiles') }}</p>
          <template v-else>
            <p class="lv-cast-workshop__voice-model-line">
              {{ $tt('video.longVideoCastVoiceModelLabel') }}:
              <code>{{ audioModelLabel || '—' }}</code>
            </p>
            <div class="lv-cast-workshop__identity-form">
              <label class="lv-cast-workshop__field">
                <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastVoiceVendorLabel') }}</span>
                <DqSelect
                  :model-value="vendorVoiceId"
                  :disabled="voicesLoading || !voices.length"
                  @update:model-value="onVendorVoice(String($event))"
                >
                  <DqOption
                    v-for="v in voices"
                    :key="v.voice_id"
                    :label="`${v.name || v.voice_id} (${v.type})`"
                    :value="v.voice_id"
                  />
                </DqSelect>
              </label>
              <label class="lv-cast-workshop__field">
                <span class="lv-cast-workshop__field-label">{{ isZh ? '自定义音色 ID' : 'Custom voice ID' }}</span>
                <DqInput
                  :model-value="customVoiceId"
                  :placeholder="isZh ? '基础音色 / 克隆音色 ID，留空则使用上面的供应商音色' : 'Base / cloned voice ID; blank uses the vendor voice above'"
                  @update:model-value="customVoiceId = $event"
                />
              </label>
              <label class="lv-cast-workshop__field">
                <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastVoiceTimbreLabel') }}</span>
                <DqSelect
                  :model-value="voicePresetId"
                  :disabled="!voicePresets.length"
                  @update:model-value="onVoicePreset(String($event))"
                >
                  <DqOption
                    v-for="preset in voicePresets"
                    :key="preset.id"
                    :label="preset.description"
                    :value="preset.id"
                  />
                </DqSelect>
              </label>
              <label class="lv-cast-workshop__field lv-cast-workshop__field--wide">
                <span class="lv-cast-workshop__field-label">{{ isZh ? '生成参考音色' : 'Generate reference voice' }}</span>
                <div class="lv-cast-workshop__voice-sample-line">
                  <DqSwitch v-model="generateVoiceSample" size="sm" />
                  <span class="lv-cast-workshop__voice-sample-hint">{{ isZh ? '生成参考音色文本' : 'Reference voice text' }}</span>
                  <DqInput
                    v-if="generateVoiceSample"
                    class="lv-cast-workshop__voice-sample-text"
                    :model-value="voiceSampleText"
                    :aria-label="isZh ? '参考音频文本' : 'Reference audio text'"
                    :placeholder="defaultVoiceSampleText"
                    @update:model-value="voiceSampleText = $event"
                  />
                </div>
              </label>
            </div>
            <div v-if="voiceSampleId" class="lv-cast-workshop__voice-sample">
              <span>{{ isZh ? '已有参考音频' : 'Reference audio' }}</span>
              <audio :src="voiceSampleUrl" controls preload="metadata"></audio>
            </div>
          </template>
          <div class="lv-cast-workshop__voice-actions">
            <DqButton
              size="sm"
              :loading="voicePreviewing"
              :disabled="!canBindVoice"
              @click="previewVoice"
            >{{ isZh ? '试听' : 'Preview' }}</DqButton>
            <DqButton
              size="sm"
              type="primary"
              :loading="voiceBinding"
              :disabled="!canBindVoice"
              @click="bindCharacterVoice"
            >{{ $tt('video.longVideoCastVoiceBindAction') }}</DqButton>
            <DqButton v-if="!seriesVoiceAuthority" size="sm" :loading="dialogueGenerating" @click="generateDialogueAudio">
              {{ $tt('video.longVideoCastDialogueGenerate') }}
            </DqButton>
            <span v-if="dialogueResult" class="lv-cast-workshop__voice-result">
              {{ $tt('video.longVideoCastDialogueResult', { generated: dialogueResult.generated, pending: dialogueResult.pending }) }}
            </span>
          </div>
          <div v-if="voicePreviewUrl" class="lv-cast-workshop__voice-sample">
            <span>{{ isZh ? '试听音频' : 'Preview audio' }}</span>
            <audio ref="voicePreviewAudio" :src="voicePreviewUrl" controls preload="metadata"></audio>
          </div>
          <p v-if="voiceError" class="lv-cast-workshop__voice-error">{{ voiceError }}</p>
        </section>

        <section class="lv-cast-workshop__identity-sheet" :aria-label="$tt('video.longVideoCastIdentitySheetSection')">
          <div class="lv-cast-workshop__looks-head">
            <h3 class="lv-cast-workshop__looks-title">{{ $tt('video.longVideoCastIdentitySheetSection') }}</h3>
            <p class="lv-cast-workshop__looks-hint">{{ $tt('video.longVideoCastIdentitySheetHint') }}</p>
          </div>
          <div class="lv-cast-workshop__identity-hero">
            <template v-if="identityHero">
              <div class="lv-cast-workshop__identity-sheet-frame">
                <img :src="portraitUrl(identityHero.assetId)" alt="" />
              </div>
              <div class="lv-cast-workshop__identity-hero-foot">
                <div class="lv-cast-workshop__identity-hero-copy">
                  <strong>{{ isZh ? '身份设定表' : 'Identity sheet' }}</strong>
                  <span v-if="identityHero.isSheet">{{ isZh ? '正面 · 3/4 侧面 · 正侧面' : 'Front · 3/4 · profile' }}</span>
                  <span v-else>{{ isZh ? '单图身份参考' : 'Single identity reference' }} · {{ identityAngleLabel(identityHero.angle) }}</span>
                </div>
                <div class="lv-cast-workshop__identity-hero-actions">
                  <DqButton
                    size="sm"
                    type="text"
                    :disabled="identityReadOnly || batchGenerating || portraitGeneratingKey != null"
                    @click="emit('pick-identity-gallery', selectedIndex, 'front')"
                  >
                    {{ $tt('video.longVideoRestoreFromHistory') }}
                  </DqButton>
                  <DqButton
                    size="sm"
                    type="text"
                    :loading="portraitGeneratingKey === identityKey(selectedIndex, 'front')"
                    :disabled="identityReadOnly || batchGenerating || portraitGeneratingKey != null"
                    @click="emit('generate-identity-front', selectedIndex)"
                  >
                    {{ isZh ? '重新生成设定表' : 'Regenerate sheet' }}
                  </DqButton>
                  <DqButton
                    size="sm"
                    type="text"
                    :disabled="identityReadOnly || batchGenerating || portraitGeneratingKey != null"
                    @click="emit('clear-identity-view', selectedIndex, identityHero.angle)"
                  >
                    {{ $tt('video.longVideoClearShort') }}
                  </DqButton>
                </div>
              </div>
            </template>
            <div v-else class="lv-cast-workshop__identity-empty">
              <DqIcon :size="30"><PictureFilled /></DqIcon>
              <strong>{{ isZh ? '身份设定表' : 'Identity sheet' }}</strong>
              <span>{{ isZh ? '一次生成正面、3/4 侧面、正侧面三视图，作为统一身份母版。' : 'Generate front, 3/4 and profile in one sheet as the identity master.' }}</span>
              <DqButton
                type="primary"
                :loading="portraitGeneratingKey === identityKey(selectedIndex, 'front')"
                :disabled="identityReadOnly || batchGenerating || portraitGeneratingKey != null"
                @click="emit('generate-identity-front', selectedIndex)"
              >
                {{ $tt('video.longVideoCastIdentityGenerateFront') }}
              </DqButton>
              <DqButton
                size="sm"
                type="text"
                :disabled="identityReadOnly || batchGenerating || portraitGeneratingKey != null"
                @click="emit('pick-identity-gallery', selectedIndex, 'front')"
              >
                {{ $tt('video.longVideoRestoreFromHistory') }}
              </DqButton>
            </div>
          </div>

          <div v-if="selectedCharacter.identity_sheet?.sheet_asset_id" class="lv-cast-workshop__identity-derived">
            <span class="lv-cast-workshop__identity-section-label">{{ isZh ? '派生参考图' : 'Derived references' }}</span>
            <div class="lv-cast-workshop__identity-derived-row">
              <div v-for="row in derivedIdentityViews" :key="row.key" class="lv-cast-workshop__identity-derived-item">
                <div class="lv-cast-workshop__identity-derived-thumb" :class="{ 'is-empty': !row.asset_id }">
                  <img v-if="row.asset_id" :src="portraitUrl(row.asset_id)" alt="" />
                  <DqIcon v-else :size="18"><PictureFilled /></DqIcon>
                </div>
                <span>{{ row.label }}</span>
              </div>
            </div>
          </div>

          <div v-if="selectedCharacter.identity_sheet?.sheet_asset_id" class="lv-cast-workshop__identity-supplemental">
            <span class="lv-cast-workshop__identity-section-label">{{ isZh ? '补充视图' : 'Additional views' }}</span>
            <div class="lv-cast-workshop__identity-supplemental-row">
              <article v-for="angle in supplementalIdentityAngles" :key="angle" class="lv-cast-workshop__identity-supplemental-item">
                <div
                  class="lv-cast-workshop__look-portrait lv-media-hover-host"
                  :class="{
                    'is-empty': !identityAssetId(selectedCharacter, angle),
                    'is-loading': portraitGeneratingKey === identityKey(selectedIndex, angle),
                  }"
                >
                  <img v-if="identityAssetId(selectedCharacter, angle)" :src="portraitUrl(identityAssetId(selectedCharacter, angle)!)" alt="" />
                  <div v-else class="lv-cast-workshop__look-portrait-empty lv-media-hover-empty">
                    <DqIcon :size="20"><PictureFilled /></DqIcon>
                  </div>
                  <div v-if="portraitGeneratingKey === identityKey(selectedIndex, angle)" class="lv-cast-workshop__look-loading" aria-live="polite">
                    <DqIcon :size="18"><Loading /></DqIcon>
                  </div>
                  <div v-if="!identityReadOnly" class="lv-cast-workshop__look-portrait-overlay lv-media-hover">
                    <button
                      type="button"
                      class="lv-cast-workshop__look-overlay-btn lv-media-hover-btn"
                      :disabled="batchGenerating || portraitGeneratingKey != null"
                      @click="emit('pick-identity-gallery', selectedIndex, angle)"
                    >
                      {{ $tt('video.longVideoCastPortraitImport') }}
                    </button>
                    <button
                      v-if="identityAssetId(selectedCharacter, angle)"
                      type="button"
                      class="lv-cast-workshop__look-overlay-btn lv-cast-workshop__look-overlay-btn--danger lv-media-hover-btn lv-media-hover-btn--danger"
                      :disabled="batchGenerating || portraitGeneratingKey != null"
                      @click="emit('clear-identity-view', selectedIndex, angle)"
                    >
                      {{ $tt('video.longVideoClearShort') }}
                    </button>
                  </div>
                </div>
                <div class="lv-cast-workshop__identity-supplemental-meta">
                  <span>{{ identityAngleLabel(angle) }}</span>
                  <DqButton
                    size="sm"
                    type="text"
                    :loading="portraitGeneratingKey === identityKey(selectedIndex, angle)"
                    :disabled="identityReadOnly || batchGenerating || portraitGeneratingKey != null || !identityAssetId(selectedCharacter, 'front')"
                    @click="emit('generate-identity-angle', selectedIndex, angle)"
                  >
                    {{ $tt('video.longVideoCastIdentityGenerateFromFront') }}
                  </DqButton>
                </div>
              </article>
            </div>
          </div>
        </section>

        <div class="lv-cast-workshop__looks-head">
          <h3 class="lv-cast-workshop__looks-title">{{ $tt('video.longVideoCastLooksSection') }}</h3>
          <p class="lv-cast-workshop__looks-hint">{{ $tt('video.longVideoCastLooksSectionHint') }}</p>
        </div>

        <div class="lv-cast-workshop__looks">
          <article
            v-for="(lk, li) in selectedCharacter.looks"
            :key="lk.id"
            class="lv-cast-workshop__look-card"
            :class="{
              'lv-cast-workshop__look-card--ready': Boolean(wardrobeRefId(lk)),
              'lv-cast-workshop__look-card--series': isSeriesLook(selectedCharacter, lk.id),
            }"
          >
            <div
              class="lv-cast-workshop__look-portrait lv-media-hover-host"
              :class="{ 'is-empty': !wardrobeRefId(lk), 'is-loading': portraitGeneratingKey === portraitKey(selectedIndex, li) }"
            >
              <img v-if="wardrobeRefId(lk)" :src="portraitUrl(wardrobeRefId(lk)!)" alt="" />
              <div v-else class="lv-cast-workshop__look-portrait-empty lv-media-hover-empty">
                <DqIcon :size="22"><PictureFilled /></DqIcon>
                <span>{{ $tt('video.longVideoCastWardrobeMissing') }}</span>
              </div>
              <div class="lv-cast-workshop__look-badges">
                <span
                  v-if="isSeriesLook(selectedCharacter, lk.id)"
                  class="lv-cast-workshop__look-badge is-series"
                >
                  {{ $tt('video.longVideoCastLookSourceSeries') }}
                </span>
                <span
                  v-else-if="isSelectedSeriesRef"
                  class="lv-cast-workshop__look-badge is-episode"
                >
                  {{ $tt('video.longVideoCastLookSourceEpisode') }}
                </span>
                <span
                  class="lv-cast-workshop__look-badge"
                  :class="wardrobeRefId(lk) ? 'is-ready' : 'is-pending'"
                >
                  {{ wardrobeRefId(lk) ? $tt('video.longVideoCastWardrobeReady') : $tt('video.longVideoCastWardrobeMissing') }}
                </span>
                <span v-if="lk.lora_id" class="lv-cast-workshop__look-badge is-lora" :title="loraLabel(lk.lora_id)">
                  {{ loraLabel(lk.lora_id) }}
                </span>
              </div>
              <div
                v-if="portraitGeneratingKey === portraitKey(selectedIndex, li)"
                class="lv-cast-workshop__look-loading"
                aria-live="polite"
              >
                <DqIcon :size="20"><Loading /></DqIcon>
              </div>
              <div
                v-if="!isSeriesLook(selectedCharacter, lk.id)"
                class="lv-cast-workshop__look-portrait-overlay lv-media-hover"
              >
                <button
                  type="button"
                  class="lv-cast-workshop__look-overlay-btn lv-media-hover-btn"
                  :disabled="batchGenerating || portraitGeneratingKey != null"
                  @click="emit('pick-portrait-gallery', selectedIndex, li)"
                >
                  {{ portraitImportLabel }}
                </button>
                <button
                  v-if="wardrobeRefId(lk)"
                  type="button"
                  class="lv-cast-workshop__look-overlay-btn lv-cast-workshop__look-overlay-btn--danger lv-media-hover-btn lv-media-hover-btn--danger"
                  :disabled="batchGenerating || portraitGeneratingKey != null"
                  @click="emit('clear-portrait', selectedIndex, li)"
                >
                  {{ $tt('video.longVideoClearShort') }}
                </button>
              </div>
            </div>

            <div class="lv-cast-workshop__look-main">
            <div class="lv-cast-workshop__look-body">
              <label class="lv-cast-workshop__field">
                <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastLookLabelPh') }}</span>
                <DqInput
                  :model-value="lk.label"
                  class="lv-cast-workshop__look-label"
                  :placeholder="$tt('video.longVideoCastLookLabelExamplePh')"
                  :disabled="isSeriesLook(selectedCharacter, lk.id)"
                  @update:model-value="onLookLabel(selectedIndex, li, $event)"
                />
              </label>
              <label class="lv-cast-workshop__field">
                <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastLookBodyPh') }}</span>
                <DqInput
                  :model-value="lk.body"
                  type="textarea"
                  :rows="3"
                  class="lv-cast-workshop__look-desc"
                  :placeholder="$tt('video.longVideoCastLookBodyExamplePh')"
                  :disabled="isSeriesLook(selectedCharacter, lk.id)"
                  @update:model-value="onLookBody(selectedIndex, li, $event)"
                />
              </label>
              <label v-if="wardrobeRefId(lk) || lk.vision_description" class="lv-cast-workshop__field">
                <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastVisionDescriptionPh') }}</span>
                <DqInput
                  :model-value="lk.vision_description || ''"
                  type="textarea"
                  :rows="2"
                  class="lv-cast-workshop__look-vision"
                  :placeholder="$tt('video.longVideoCastVisionDescriptionExamplePh')"
                  :disabled="isSeriesLook(selectedCharacter, lk.id)"
                  @update:model-value="onLookVisionDescription(selectedIndex, li, $event)"
                />
              </label>
              <label v-if="compatibleLoras.length" class="lv-cast-workshop__field lv-cast-workshop__lora">
                <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastLoraLabel') }}</span>
                <DqSelect
                  :model-value="lk.lora_id || ''"
                  clearable
                  class="lv-cast-workshop__lora-select"
                  :disabled="isSeriesLook(selectedCharacter, lk.id)"
                  @update:model-value="onLookLora(selectedIndex, li, $event)"
                >
                  <DqOption :label="$tt('video.longVideoCastLoraNone')" value="" />
                  <DqOption
                    v-for="row in compatibleLoras"
                    :key="String(row.id || row.name)"
                    :label="String(row.name || row.id)"
                    :value="String(row.id || row.name)"
                  />
                </DqSelect>
              </label>
            </div>

            <footer class="lv-cast-workshop__look-foot">
              <template v-if="!isSeriesLook(selectedCharacter, lk.id)">
                <DqButton
                  size="sm"
                  type="primary"
                  :loading="portraitGeneratingKey === portraitKey(selectedIndex, li)"
                  :disabled="batchGenerating || portraitGeneratingKey != null"
                  @click="emit('generate-portrait', selectedIndex, li)"
                >
                  {{ $tt('video.longVideoCastWardrobeGenerate') }}
                </DqButton>
                <DqButton
                  v-if="wardrobeRefId(lk)"
                  size="sm"
                  type="text"
                  :loading="visionBackfillKey === portraitKey(selectedIndex, li)"
                  @click="emit('vision-backfill', selectedIndex, li)"
                >
                  {{ $tt('video.longVideoCastVisionBackfill') }}
                </DqButton>
                <DqButton
                  v-if="canPromoteLook(selectedCharacter, lk.id)"
                  size="sm"
                  type="text"
                  @click="emit('promote-look-to-series', selectedCharacter.id, lk.id)"
                >
                  {{ $tt('video.longVideoPromoteLookToSeries') }}
                </DqButton>
                <DqIconButton
                  v-if="canRemoveLook(selectedCharacter, li)"
                  type="text"
                  size="sm"
                  class="lv-cast-workshop__look-remove dq-icon-btn--danger-hover"
                  :class="{ 'is-pending': pendingDeletion === `look:${selectedIndex}:${li}` }"
                  :label="$tt('common.delete')"
                  :disabled="Boolean(pendingDeletion)"
                  @click="removeLook(selectedIndex, li)"
                >
                  <DqIcon :size="12"><Close /></DqIcon>
                </DqIconButton>
              </template>
            </footer>
            <LongVideoEntityRelatedTasks
              v-if="episodeId"
              :episode-id="episodeId"
              phase="cast_portrait"
              :match="{ cast_character_id: selectedCharacter.id, cast_look_id: lk.id }"
              :label="$tt('video.longVideoRelatedTasksPortrait')"
              :refresh-token="portraitGeneratingKey"
              @retry="emit('generate-portrait', selectedIndex, li)"
            />
            </div>
          </article>
        </div>
      </div>
    </div>

  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { Close, Delete, Loading, PictureFilled, Plus } from '@danqing/dq-shell';
import LongVideoEntityRelatedTasks from './LongVideoEntityRelatedTasks.vue';
import LongVideoDeleteEntityDialog from './LongVideoDeleteEntityDialog.vue';
import { api, providerModelLabel, taskIdFromSubmitResponse } from '@/utils/api';
import { waitForJobAsset } from '@/utils/jobWait';
import { isTtsAudioModel } from '@/utils/audioModels';
import { confirm, toast } from '@/utils/feedback';
import type {
  CharacterIdentityAngle,
  DialogueAudioResult,
  EpisodeCastSource,
  LongVideoCastRole,
  LongVideoCharacter,
  LongVideoCharacterLook,
  ScriptEntityRegistry,
  VoiceItem,
  VoicePreset,
} from '@/types';
import {
  CHARACTER_IDENTITY_ANGLES,
  characterVisualIdentity,
  charactersMissingIdentityFront,
  createCharacterEntry,
  createLookEntry,
  identityFaceAssetId,
  identityViewAssetId,
  lookWardrobeRefId,
  looksMissingPortrait,
  episodeReferencePixels,
} from '@/utils/longVideoEpisode';
type CastPanelCharacter = LongVideoCharacter & {
  source?: EpisodeCastSource;
  series_look_ids?: string[];
};

const props = defineProps<{
  characters: CastPanelCharacter[];
  /** Episode registry characters — voice_id bindings live on the registry. */
  registryCharacters?: NonNullable<ScriptEntityRegistry['characters']>;
  episodeId?: string;
  compatibleLoras?: Record<string, unknown>[];
  portraitGeneratingKey?: string | null;
  visionBackfillKey?: string | null;
  batchGenerating?: boolean;
  saving?: boolean;
  seriesLinked?: boolean;
  /** True when the panel is editing a series-scoped cast (no app-wide audio default). */
  seriesScoped?: boolean;
  /** Series-level default audio/TTS model ref (profile_id/model_id). */
  defaultAudioModel?: string;
  /** Episode output_size — portrait / wardrobe previews match storyboard ratio. */
  outputSize?: string;
  /** Series page restores from generated history instead of the whole gallery. */
  historyPick?: boolean;
}>();

const episodeAspectStyle = computed(() => {
  const { width, height } = episodeReferencePixels(props.outputSize);
  return {
    '--lv-episode-aspect': `${width} / ${height}`,
    '--lv-episode-aspect-number': (width / height).toFixed(6),
  };
});

const emit = defineEmits<{
  (e: 'update:characters', value: LongVideoCharacter[]): void;
  (e: 'save'): void;
  (e: 'restore-series-master', characterId?: string): void;
  (e: 'promote-to-series', characterId: string): void;
  (e: 'promote-look-to-series', characterId: string, lookId: string): void;
  (e: 'delete-entity', payload: { kind: 'character'; id: string; confirmName: string }): void;
  (e: 'generate-identity-front', characterIndex: number): void;
  (e: 'generate-identity-angle', characterIndex: number, angle: CharacterIdentityAngle): void;
  (e: 'pick-identity-gallery', characterIndex: number, angle: CharacterIdentityAngle): void;
  (e: 'clear-identity-view', characterIndex: number, angle: CharacterIdentityAngle): void;
  (e: 'generate-portrait', characterIndex: number, lookIndex: number): void;
  (e: 'pick-portrait-gallery', characterIndex: number, lookIndex: number): void;
  (e: 'clear-portrait', characterIndex: number, lookIndex: number): void;
  (e: 'vision-backfill', characterIndex: number, lookIndex: number): void;
  (e: 'voice-preset', payload: {
    characterId: string;
    presetId: string;
    description: string;
  }): void;
  (e: 'voice-bind', payload: {
    characterId: string;
    voiceId: string;
    modelRef: string;
    vendorVoiceId: string;
    timbre: string;
    voiceLabel: string;
    voiceDescription: string;
    voicePresetId?: string;
    voiceSampleAssetId?: string;
    voiceSampleText?: string;
    voiceSampleDurationSec?: number;
  }): void;
  (e: 'voice-bound'): void;
  (e: 'batch-generate-refs'): void;
}>();

/** Identity fronts plus wardrobe refs still missing across the whole cast. */
const missingCastRefCount = computed(() => {
  const fronts = charactersMissingIdentityFront(props.characters).length;
  const looks = looksMissingPortrait(props.characters).length;
  return fronts + looks;
});

const seriesLinked = computed(() => Boolean(props.seriesLinked));

const { t: $tt, locale } = useI18n();

const selectedIndex = ref(0);
const pendingDeletion = ref('');
const deleteTarget = ref<{ id: string; name: string } | null>(null);
const isZh = computed(() => loc() === 'zh');
const portraitImportLabel = computed(() =>
  props.historyPick ? $tt('video.longVideoRestoreFromHistory') : $tt('video.longVideoCastPortraitImport'),
);

const compatibleLoras = computed(() => props.compatibleLoras ?? []);
const identityAngles = CHARACTER_IDENTITY_ANGLES;
const supplementalIdentityAngles: CharacterIdentityAngle[] = ['back', 'full_body'];

function wardrobeRefId(lk: LongVideoCharacterLook): string | undefined {
  return lookWardrobeRefId(lk);
}

function identityAssetId(ch: LongVideoCharacter, angle: CharacterIdentityAngle): string | undefined {
  return identityViewAssetId(ch, angle);
}

function identityViewSource(ch: LongVideoCharacter, angle: CharacterIdentityAngle) {
  return ch.identity_sheet?.views.find((view) => view.angle === angle)?.source;
}

function identityFaceId(ch: LongVideoCharacter): string | undefined {
  return identityFaceAssetId(ch);
}

function identityKey(ci: number, angle: CharacterIdentityAngle): string {
  return `id-${ci}-${angle}`;
}

function identityAngleLabel(angle: CharacterIdentityAngle): string {
  const key = {
    front: 'video.longVideoCastIdentityAngleFront',
    three_quarter: 'video.longVideoCastIdentityAngleThreeQuarter',
    profile: 'video.longVideoCastIdentityAngleProfile',
    back: 'video.longVideoCastIdentityAngleBack',
    full_body: 'video.longVideoCastIdentityAngleFullBody',
  }[angle];
  return $tt(key);
}

const selectedCharacter = computed(() => props.characters[selectedIndex.value] ?? null);

/** The hero shows the canonical sheet, or a single restored identity image. */
const identityHero = computed(() => {
  const ch = selectedCharacter.value;
  if (!ch) return null;
  const sheet = ch.identity_sheet?.sheet_asset_id?.trim();
  if (sheet) return { angle: 'front' as CharacterIdentityAngle, assetId: sheet, isSheet: true };
  const angles: CharacterIdentityAngle[] = ['front', 'three_quarter', 'profile', 'back', 'full_body'];
  for (const angle of angles) {
    const assetId = identityAssetId(ch, angle);
    if (assetId) return { angle, assetId, isSheet: false };
  }
  return null;
});

const derivedIdentityViews = computed(() => {
  const ch = selectedCharacter.value;
  if (!ch) return [];
  return [
    { key: 'face', label: isZh.value ? '脸部特写' : 'Face', asset_id: identityFaceId(ch) },
    { key: 'front', label: isZh.value ? '正面' : 'Front', asset_id: identityAssetId(ch, 'front') },
    { key: 'three_quarter', label: isZh.value ? '3/4 侧面' : '3/4', asset_id: identityAssetId(ch, 'three_quarter') },
    { key: 'profile', label: isZh.value ? '正侧面' : 'Profile', asset_id: identityAssetId(ch, 'profile') },
  ];
});

// ---- Production voice binding: audio profile → live vendor voices → bind ----

type AudioConnection = {
  id: string;
  label?: string;
  vendor: string;
  base_url: string;
  enabled?: boolean;
  models: Array<{ id: string; label?: string; enabled?: boolean }>;
};

const audioProfiles = ref<AudioConnection[]>([]);
const audioProfileId = ref('');
const audioModelId = ref('');
const voices = ref<VoiceItem[]>([]);
const voicePresets = ref<VoicePreset[]>([]);
const voicePresetId = ref('');
const vendorVoiceId = ref('');
const customVoiceId = ref('');
const timbre = ref('');
const voicesLoading = ref(false);
const voiceBinding = ref(false);
const voicePreviewing = ref(false);
const voicePreviewUrl = ref('');
const voicePreviewAssetId = ref('');
const voicePreviewKey = ref('');
const voicePreviewAudio = ref<HTMLAudioElement | null>(null);
const generateVoiceSample = ref(true);
const voiceSampleText = ref('');
const dialogueGenerating = ref(false);
const dialogueResult = ref<DialogueAudioResult | null>(null);
const voiceError = ref('');

const registryEntry = computed(() => {
  const ch = selectedCharacter.value;
  if (!ch) return null;
  const list = props.registryCharacters ?? [];
  return list.find((c) => c.character_id === ch.id)
    ?? list.find((c) => c.existing_character_id === ch.id)
    ?? null;
});
const effectiveVendorVoiceId = computed(() => customVoiceId.value.trim() || vendorVoiceId.value);
const currentVoiceId = computed(() =>
  selectedCharacter.value?.voice_id || registryEntry.value?.voice_id || '',
);
const defaultVoiceSampleText = computed(() => {
  const name = selectedCharacter.value?.name || '';
  return isZh.value
    ? `我是${name}。今天的情况我已经了解了。`
    : `I am ${name}. I understand the situation.`;
});
const selectedVoicePreset = computed(() =>
  voicePresets.value.find((preset) => preset.id === voicePresetId.value),
);
const voiceSampleId = computed(() => selectedCharacter.value?.voice_sample_asset_id || '');
const voiceSampleUrl = computed(() =>
  voiceSampleId.value ? `/api/assets/${encodeURIComponent(voiceSampleId.value)}/file` : '',
);
watch(
  () => selectedCharacter.value?.id,
  () => {
    const character = selectedCharacter.value;
    timbre.value = character?.voice_description || character?.voice_timbre || '';
    voicePresetId.value = character?.voice_preset_id
      || voicePresets.value.find((preset) => preset.description === character?.voice_description)?.id
      || '';
    voiceSampleText.value = '';
    const bound = character?.voice_vendor_id || '';
    customVoiceId.value = bound && !voices.value.some((voice) => voice.voice_id === bound) ? bound : '';
  },
  { immediate: true },
);

watch(voices, () => {
  const bound = selectedCharacter.value?.voice_vendor_id || '';
  if (bound && !voices.value.some((voice) => voice.voice_id === bound)) customVoiceId.value = bound;
});

watch(voicePresets, () => {
  const character = selectedCharacter.value;
  if (!voicePresetId.value) {
    voicePresetId.value = character?.voice_preset_id
      || voicePresets.value.find((preset) => preset.description === character?.voice_description)?.id
      || '';
  }
});

const audioModelLabel = computed(() => {
  const profile = audioProfiles.value.find((item) => item.id === audioProfileId.value);
  const model = profile?.models?.find((item) => item.id === audioModelId.value);
  return [profile?.label || audioProfileId.value, model?.label || audioModelId.value].filter(Boolean).join(' · ');
});
const canBindVoice = computed(() => Boolean(
  props.episodeId && audioProfileId.value && audioModelId.value && effectiveVendorVoiceId.value && !voicesLoading.value,
));
const seriesVoiceAuthority = computed(() =>
  props.seriesScoped
  && (!props.seriesLinked || characterSource(selectedCharacter.value) === 'series'),
);

function errorMessage(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

function splitAudioModelRef(raw: string): { profileId: string; modelId: string } {
  const ref = String(raw || '').trim();
  const i = ref.indexOf('/');
  if (i <= 0 || i >= ref.length - 1) return { profileId: '', modelId: ref };
  return { profileId: ref.slice(0, i), modelId: ref.slice(i + 1) };
}

/** Prefer the series-level model, then the global audio default, then the first enabled model. */
function applyPreferredAudioModel(raw: string): boolean {
  const { profileId, modelId } = splitAudioModelRef(raw);
  if (!profileId) return false;
  const p = audioProfiles.value.find((item) => item.id === profileId);
  if (!p) return false;
  onAudioProfile(p.id, modelId);
  return true;
}

async function loadVoicePresets() {
  try {
    const { items } = await api.production.listVoicePresets();
    voicePresets.value = items ?? [];
  } catch (e: unknown) {
    voiceError.value = errorMessage(e);
  }
}

async function loadAudioProfiles() {
  if (!props.episodeId) return;
  try {
    const settings = await api.settings.getFilmSettings();
    audioProfiles.value = Object.entries(settings.providers || {})
      .filter(([, provider]) => provider.enabled !== false)
      .map(([id, provider]) => ({
        id,
        label: provider.name || id,
        vendor: provider.film_vendor || '',
        base_url: provider.media_base_url || provider.base_url || '',
        enabled: true,
        models: Object.entries(provider.models || {})
          .filter(([, model]) => model.enabled && (model.type === 'speech' || model.type === 'audio'))
          .map(([modelId, model]) => ({
            id: modelId,
            label: providerModelLabel(modelId, model),
            enabled: true,
          }))
          .filter((model) => isTtsAudioModel(model.id)),
      }))
      .filter((provider) => provider.models.length > 0);
    const preferred = String(
      props.defaultAudioModel
        || (props.seriesScoped ? '' : settings.defaults?.speech || ''),
    ).trim();
    if (preferred && applyPreferredAudioModel(preferred)) return;
    if (!audioProfileId.value && audioProfiles.value.length) onAudioProfile(audioProfiles.value[0]!.id);
  } catch (e: unknown) {
    voiceError.value = errorMessage(e);
  }
}

function onVoicePreset(id: string) {
  const preset = voicePresets.value.find((row) => row.id === id);
  voicePresetId.value = id;
  if (!preset || !selectedCharacter.value) return;
  emit('voice-preset', {
    characterId: selectedCharacter.value.id,
    presetId: preset.id,
    description: preset.description,
  });
}

function onVendorVoice(id: string) {
  vendorVoiceId.value = id;
  customVoiceId.value = '';
}

function onAudioProfile(id: string, preferredModelId = '') {
  audioProfileId.value = id;
  vendorVoiceId.value = '';
  voices.value = [];
  const models = (audioProfiles.value.find((item) => item.id === id)?.models ?? [])
    .filter((m) => m.enabled !== false && m.id.trim());
  const preferred = preferredModelId.trim();
  audioModelId.value =
    preferred && models.some((m) => m.id === preferred)
      ? preferred
      : models[0]?.id ?? '';
  void loadVoices();
}

async function loadVoices() {
  if (!audioProfileId.value) return;
  voicesLoading.value = true;
  voiceError.value = '';
  try {
    const { items } = await api.production.listVoices(audioProfileId.value);
    const modelId = audioModelId.value.trim();
    voices.value = (items ?? []).filter((voice) =>
      !voice.models?.length || !modelId || voice.models.includes(modelId),
    );
    vendorVoiceId.value = voices.value[0]?.voice_id ?? '';
  } catch (e: unknown) {
    voiceError.value = `${$tt('video.longVideoCastVoiceLoadFailed')}: ${errorMessage(e)}`;
  } finally {
    voicesLoading.value = false;
  }
}

async function bindCharacterVoice() {
  const ch = selectedCharacter.value;
  if (!ch || !canBindVoice.value || voiceBinding.value) return;
  voiceBinding.value = true;
  voiceError.value = '';
  const modelRef = `${audioProfileId.value}/${audioModelId.value}`;
  const vendorVoice = effectiveVendorVoiceId.value;
  const voiceLabel = voices.value.find((voice) => voice.voice_id === vendorVoice)?.name || vendorVoice;
  const voiceDescription = selectedVoicePreset.value?.description || timbre.value.trim() || ch.voice_description || ch.voice_manner || voiceLabel;
  const voiceId = `voice_${ch.id}_${vendorVoice}`;
  const sampleText = voiceSampleText.value.trim() || defaultVoiceSampleText.value;
  const sampleKey = `${modelRef}|${vendorVoice}|${sampleText}`;
  let sampleAssetId = ch.voice_vendor_id === vendorVoice ? (ch.voice_sample_asset_id || '') : '';
  try {
    if (generateVoiceSample.value) {
      if (voicePreviewAssetId.value && voicePreviewKey.value === sampleKey) {
        sampleAssetId = voicePreviewAssetId.value;
      } else {
        const submitted = await api.audios.createGeneration({
          model: modelRef,
          text: sampleText,
          voice: vendorVoice,
          voice_id: voiceId,
          speaker_ref: ch.id,
          format: 'wav',
        });
        const jobId = taskIdFromSubmitResponse(submitted);
        if (!jobId) throw new Error('audio sample job id missing');
        const { assetId } = await waitForJobAsset(jobId);
        if (!assetId) throw new Error('audio sample asset missing');
        sampleAssetId = assetId;
      }
    }
    // Series voice is a character attribute. Episode-only bindings still write
    // the production registry so dialogue TTS can resolve the vendor voice.
    if (!seriesVoiceAuthority.value && registryEntry.value) {
      await api.production.bindVoice(props.episodeId!, {
        character_id: registryEntry.value.character_id,
        model_ref: modelRef,
        vendor_voice_id: vendorVoice,
        timbre: voiceDescription,
      });
    }
    emit('voice-bind', {
      characterId: ch.id,
      voiceId,
      modelRef,
      vendorVoiceId: vendorVoice,
      timbre: voiceDescription,
      voiceLabel,
      voiceDescription,
      voicePresetId: voicePresetId.value || undefined,
      voiceSampleAssetId: sampleAssetId || undefined,
      voiceSampleText: generateVoiceSample.value ? sampleText : undefined,
    });
    toast.success($tt('video.longVideoCastVoiceBindOk'));
    emit('voice-bound');
  } catch (e: unknown) {
    voiceError.value = errorMessage(e);
  } finally {
    voiceBinding.value = false;
  }
}

async function previewVoice() {
  const ch = selectedCharacter.value;
  if (!ch || !canBindVoice.value || voicePreviewing.value) return;
  voicePreviewing.value = true;
  voiceError.value = '';
  const modelRef = `${audioProfileId.value}/${audioModelId.value}`;
  const sampleText = voiceSampleText.value.trim() || defaultVoiceSampleText.value;
  const vendorVoice = effectiveVendorVoiceId.value;
  const key = `${modelRef}|${vendorVoice}|${sampleText}`;
  try {
    if (!voicePreviewAssetId.value || voicePreviewKey.value !== key) {
      const submitted = await api.audios.createGeneration({
        model: modelRef,
        text: sampleText,
        voice: vendorVoice,
        voice_id: `voice_preview_${ch.id}_${vendorVoice}`,
        speaker_ref: ch.id,
        format: 'wav',
      });
      const jobId = taskIdFromSubmitResponse(submitted);
      if (!jobId) throw new Error('audio preview job id missing');
      const { assetId } = await waitForJobAsset(jobId);
      if (!assetId) throw new Error('audio preview asset missing');
      voicePreviewAssetId.value = assetId;
      voicePreviewKey.value = key;
    }
    voicePreviewUrl.value = `/api/assets/${encodeURIComponent(voicePreviewAssetId.value)}/file`;
    await nextTick();
    void voicePreviewAudio.value?.play().catch(() => {});
  } catch (e: unknown) {
    voiceError.value = errorMessage(e);
  } finally {
    voicePreviewing.value = false;
  }
}

async function generateDialogueAudio() {
  if (!props.episodeId || dialogueGenerating.value) return;
  dialogueGenerating.value = true;
  voiceError.value = '';
  try {
    dialogueResult.value = await api.production.generateDialogueAudio(props.episodeId);
    toast.success($tt('video.longVideoCastDialogueResult', {
      generated: dialogueResult.value.generated,
      pending: dialogueResult.value.pending,
    }));
  } catch (e: unknown) {
    voiceError.value = errorMessage(e);
  } finally {
    dialogueGenerating.value = false;
  }
}

onMounted(() => { void loadAudioProfiles(); void loadVoicePresets(); });
watch(() => props.episodeId, (id) => { if (id) void loadAudioProfiles(); });
watch(
  () => props.defaultAudioModel,
  (ref) => {
    if (ref && audioProfiles.value.length) applyPreferredAudioModel(ref);
  },
);

function characterSource(ch: CastPanelCharacter | null | undefined): EpisodeCastSource {
  return ch?.source === 'series' ? 'series' : 'episode';
}

function seriesLookIds(ch: CastPanelCharacter | null | undefined): string[] {
  return ch?.series_look_ids ?? [];
}

function isSeriesLook(ch: CastPanelCharacter | null | undefined, lookId: string): boolean {
  return seriesLookIds(ch).includes(lookId);
}

const isSelectedSeriesRef = computed(() => characterSource(selectedCharacter.value) === 'series');
const identityReadOnly = computed(() => seriesLinked.value && isSelectedSeriesRef.value);

const canPromoteSelectedToSeries = computed(() => {
  if (!seriesLinked.value || !selectedCharacter.value) return false;
  return characterSource(selectedCharacter.value) === 'episode';
});

const canRestoreFromSeries = computed(() => {
  if (!seriesLinked.value || !isSelectedSeriesRef.value || !selectedCharacter.value) return false;
  const ch = selectedCharacter.value;
  return ch.looks.some((lk) => !isSeriesLook(ch, lk.id));
});

function canPromoteLook(ch: CastPanelCharacter, lookId: string): boolean {
  if (!seriesLinked.value || characterSource(ch) !== 'series') return false;
  return !isSeriesLook(ch, lookId);
}

function canRemoveLook(ch: CastPanelCharacter, lookIndex: number): boolean {
  const lk = ch.looks[lookIndex];
  if (!lk || isSeriesLook(ch, lk.id)) return false;
  if (characterSource(ch) === 'series') return true;
  return ch.looks.length > 1;
}

watch(
  () => props.characters.length,
  (len) => {
    if (len === 0) {
      selectedIndex.value = 0;
      return;
    }
    if (selectedIndex.value >= len) selectedIndex.value = len - 1;
  },
);

function loc(): 'zh' | 'en' {
  return String(locale.value).startsWith('zh') ? 'zh' : 'en';
}

function portraitKey(ci: number, li: number): string {
  return `${ci}-${li}`;
}

function portraitUrl(assetId: string): string {
  return api.gallery.getImageUrl(`asset:${assetId}`);
}

function characterInitial(name: string): string {
  const trimmed = name.trim();
  return trimmed ? trimmed.slice(0, 1) : '?';
}

function primaryPortraitAsset(ch: LongVideoCharacter): string | undefined {
  for (const lk of ch.looks) {
    if (lookWardrobeRefId(lk)) return lookWardrobeRefId(lk);
  }
  return undefined;
}

function portraitCountForCharacter(ch: LongVideoCharacter): number {
  return ch.looks.filter((lk) => Boolean(lookWardrobeRefId(lk))).length;
}

function characterPortraitsComplete(ch: LongVideoCharacter): boolean {
  const ci = props.characters.indexOf(ch);
  if (ci < 0) return true;
  return !looksMissingPortrait(props.characters).some((m) => m.characterIndex === ci);
}

function loraLabel(loraId: string | undefined): string {
  if (!loraId) return '';
  const row = compatibleLoras.value.find((r) => String(r.id || r.name) === loraId);
  return String(row?.name || row?.id || loraId);
}

function emitCharacters(next: LongVideoCharacter[]) {
  emit('update:characters', next);
}

function countLabel(count: number, zh: string, en: string): string {
  return isZh.value ? `${count} ${zh}` : `${count} ${en}${count === 1 ? '' : 's'}`;
}

async function requestDeletion(key: string, message: string, title: string): Promise<boolean> {
  if (pendingDeletion.value) return false;
  pendingDeletion.value = key;
  try {
    await confirm(message, title, {
      type: 'warning',
      confirmButtonText: $tt('common.delete'),
      cancelButtonText: $tt('common.cancel'),
    });
    return true;
  } catch (error: unknown) {
    // dq confirm rejects with the literal "cancel" for an intentional dismissal.
    if (error !== 'cancel') toast.error(errorMessage(error));
    return false;
  } finally {
    pendingDeletion.value = '';
  }
}

function characterRegistryMatch(ch: CastPanelCharacter): boolean {
  return (props.registryCharacters ?? []).some(
    (entry) => entry.character_id === ch.id || entry.existing_character_id === ch.id,
  );
}

function characterLookRegistryMatch(ch: CastPanelCharacter, lookId: string): boolean {
  return (props.registryCharacters ?? []).some(
    (entry) =>
      (entry.character_id === ch.id || entry.existing_character_id === ch.id)
      && (entry.looks ?? []).some((look) => look.look_id === lookId || look.existing_look_id === lookId),
  );
}

function deletionFooter(): string {
  return isZh.value ? '素材库中的图像文件不会被删除。' : 'Image files in the gallery will not be deleted.';
}

function onAddCharacter() {
  const next = [...props.characters, createCharacterEntry($tt('video.longVideoCastNewCharacterName'), loc())];
  emitCharacters(next);
  selectedIndex.value = next.length - 1;
}

function onCharacterName(index: number, name: string) {
  const ch = props.characters[index];
  if (!ch || (seriesLinked.value && characterSource(ch) === 'series')) return;
  emitCharacters(props.characters.map((c, i) => (i === index ? { ...c, name } : c)));
}

function onCharacterRole(index: number, value: string | number | boolean) {
  const ch = props.characters[index];
  if (!ch || (seriesLinked.value && characterSource(ch) === 'series')) return;
  const role = String(value || 'supporting') as LongVideoCastRole;
  const nextRole: LongVideoCastRole =
    role === 'protagonist' || role === 'supporting' || role === 'extra' ? role : 'supporting';
  emitCharacters(props.characters.map((c, i) => (i === index ? { ...c, role: nextRole } : c)));
}

function onCharacterAliases(index: number, raw: string) {
  const ch = props.characters[index];
  if (!ch || (seriesLinked.value && characterSource(ch) === 'series')) return;
  const aliases = String(raw || '')
    .split(/[,，、;/|]+/)
    .map((s) => s.trim())
    .filter(Boolean);
  emitCharacters(
    props.characters.map((c, i) =>
      i === index ? { ...c, aliases: aliases.length ? aliases : undefined } : c,
    ),
  );
}

function onCharacterField(
  index: number,
  key:
    | 'age_range'
    | 'gender_presentation'
    | 'identity_baseline'
    | 'visual_identity'
    | 'voice_manner'
    | 'performance_notes',
  raw: string,
) {
  const ch = props.characters[index];
  if (!ch || (seriesLinked.value && characterSource(ch) === 'series')) return;
  const trimmed = String(raw || '').trim();
  emitCharacters(
    props.characters.map((c, i) => {
      if (i !== index) return c;
      const next = { ...c, [key]: trimmed || undefined };
      return next;
    }),
  );
}

function confirmEntityDelete(name: string) {
  const target = deleteTarget.value;
  if (!target) return;
  emit('delete-entity', { kind: 'character', id: target.id, confirmName: name });
  deleteTarget.value = null;
}

async function removeCharacter(index: number) {
  const ch = props.characters[index];
  if (!ch || pendingDeletion.value) return;
  const name = ch.name.trim() || $tt('video.longVideoCastNewCharacterName');
  if (!seriesLinked.value) {
    deleteTarget.value = { id: ch.id, name: ch.name.trim() || ch.id };
    return;
  }
  const identityRefCount = identityAngles.filter((angle) => Boolean(identityAssetId(ch, angle))).length;
  const wardrobeRefCount = portraitCountForCharacter(ch);
  const details = [
    isZh.value
      ? `${seriesLinked.value && characterSource(ch) === 'series' ? '从本集移除' : '从名单删除'}角色“${name}”。`
      : `${seriesLinked.value && characterSource(ch) === 'series' ? 'Remove' : 'Delete'} “${name}” ${seriesLinked.value && characterSource(ch) === 'series' ? 'from this episode’s roster' : 'from the roster'}.`,
    isZh.value
      ? `当前有 ${countLabel(ch.looks.length, '套装扮', 'look')}。`
      : `Currently contains ${countLabel(ch.looks.length, '套装扮', 'look')}.`,
  ];
  const referenceCount = identityRefCount + wardrobeRefCount;
  if (referenceCount > 0) {
    details.push(
      isZh.value
        ? `其中 ${identityRefCount} 张身份参考图、${wardrobeRefCount} 张装扮参考图将随条目移除关联。`
        : `This removes the entry’s links to ${countLabel(identityRefCount, '张身份参考图', 'identity reference')} and ${countLabel(wardrobeRefCount, '张装扮参考图', 'wardrobe reference')}.`,
    );
  }
  if (characterRegistryMatch(ch)) {
    details.push(
      isZh.value
        ? '实体注册表中存在对应角色记录；本次只更新角色名单。'
        : 'A matching character exists in the entity registry; this action only updates the roster.',
    );
  }
  details.push(deletionFooter());
  if (!await requestDeletion('character', details.join(' '), $tt('video.longVideoCastRemove'))) return;

  // Re-resolve after the modal closes so edits made while it was open are not lost.
  const currentIndex = props.characters.findIndex((row) => row.id === ch.id);
  if (currentIndex < 0) return;
  const next = props.characters.filter((_, i) => i !== currentIndex);
  emitCharacters(next);
  selectedIndex.value = Math.min(selectedIndex.value, Math.max(0, next.length - 1));
}

function onLookLabel(ci: number, li: number, label: string) {
  const ch = props.characters[ci];
  const look = ch?.looks[li];
  if (!ch || !look || isSeriesLook(ch, look.id)) return;
  emitCharacters(
    props.characters.map((c, i) =>
      i !== ci ? c : { ...c, looks: c.looks.map((lk, j) => (j === li ? { ...lk, label } : lk)) },
    ),
  );
}

function onLookBody(ci: number, li: number, body: string) {
  const ch = props.characters[ci];
  const look = ch?.looks[li];
  if (!ch || !look || isSeriesLook(ch, look.id)) return;
  emitCharacters(
    props.characters.map((c, i) =>
      i !== ci ? c : { ...c, looks: c.looks.map((lk, j) => (j === li ? { ...lk, body } : lk)) },
    ),
  );
}

function onLookVisionDescription(ci: number, li: number, visionDescription: string) {
  const ch = props.characters[ci];
  const look = ch?.looks[li];
  if (!ch || !look || isSeriesLook(ch, look.id)) return;
  const trimmed = visionDescription.trim();
  emitCharacters(
    props.characters.map((c, i) =>
      i !== ci
        ? c
        : {
            ...c,
            looks: c.looks.map((lk, j) => {
              if (j !== li) return lk;
              const next = { ...lk, vision_description: trimmed || undefined };
              if (!trimmed) delete next.vision_description;
              return next;
            }),
          },
    ),
  );
}

function onLookLora(ci: number, li: number, loraId: string | number | boolean) {
  const ch = props.characters[ci];
  const look = ch?.looks[li];
  if (!ch || !look || isSeriesLook(ch, look.id)) return;
  const id = String(loraId || '').trim() || undefined;
  emitCharacters(
    props.characters.map((c, i) =>
      i !== ci
        ? c
        : { ...c, looks: c.looks.map((lk, j) => (j === li ? { ...lk, lora_id: id } : lk)) },
    ),
  );
}

function addLook(ci: number) {
  const ch = props.characters[ci];
  if (!ch) return;
  emitCharacters(
    props.characters.map((c, i) =>
      i === ci
        ? { ...c, looks: [...c.looks, createLookEntry(c.name, $tt('video.longVideoCastNewLookLabel'), loc())] }
        : c,
    ),
  );
}

async function removeLook(ci: number, li: number) {
  const ch = props.characters[ci];
  const look = ch?.looks[li];
  if (!ch || !look || !canRemoveLook(ch, li) || pendingDeletion.value) return;
  const label = look.label.trim() || $tt('video.longVideoCastLookLabelPh');
  const characterName = ch.name.trim() || $tt('video.longVideoCastNewCharacterName');
  const details = [
    isZh.value
      ? `从“${characterName}”删除装扮“${label}”。`
      : `Delete look “${label}” from “${characterName}”.`,
  ];
  if (wardrobeRefId(look)) {
    details.push(
      isZh.value ? '将移除该装扮参考图的关联。' : 'The link to its wardrobe reference image will be removed.',
    );
  }
  if (characterLookRegistryMatch(ch, look.id)) {
    details.push(
      isZh.value
        ? '实体注册表中存在对应装扮记录；本次只更新角色名单。'
        : 'A matching look exists in the entity registry; this action only updates the roster.',
    );
  }
  details.push(deletionFooter());
  if (!await requestDeletion(`look:${ci}:${li}`, details.join(' '), $tt('common.delete'))) return;

  const currentCharacterIndex = props.characters.findIndex((row) => row.id === ch.id);
  const currentCharacter = props.characters[currentCharacterIndex];
  const currentLookIndex = currentCharacter?.looks.findIndex((row) => row.id === look.id) ?? -1;
  if (
    currentCharacterIndex < 0
    || !currentCharacter
    || currentLookIndex < 0
    || !canRemoveLook(currentCharacter, currentLookIndex)
  ) return;
  emitCharacters(
    props.characters.map((c, i) => {
      if (i !== currentCharacterIndex) return c;
      const looks = c.looks.filter((_, j) => j !== currentLookIndex);
      const default_look_id =
        c.default_look_id === look.id ? looks[0]?.id ?? '' : c.default_look_id;
      return { ...c, looks, default_look_id };
    }),
  );
}
</script>

<style scoped>
.lv-cast-workshop {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  width: 100%;
  box-sizing: border-box;
}

.lv-cast-workshop__empty {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 240px;
}

.lv-cast-workshop__empty-card {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 14px;
  padding: 36px 40px;
  border-radius: var(--film-radius-md);
  border: 1px dashed color-mix(in srgb, var(--dq-accent) 25%, var(--dq-border-subtle));
  background: color-mix(in srgb, var(--dq-surface-elevated) 45%, transparent);
  box-shadow: inset 0 1px 0 color-mix(in srgb, white 4%, transparent);
}

.lv-cast-workshop__empty-text {
  margin: 0;
  font-size: var(--dq-font-size-body);
  line-height: 1.5;
  color: var(--dq-label-tertiary);
  text-align: center;
  max-width: 280px;
}

.lv-cast-workshop__body {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 240px minmax(0, 1fr);
  gap: 18px;
  overflow: hidden;
  font-family: var(--dq-font-sans);
}

.lv-cast-workshop__sidebar {
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 12px 10px;
  border: 1px solid var(--line);
  border-radius: var(--dq-radius-group);
  background: var(--panel);
}

.lv-cast-workshop__char {
  position: relative;
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  min-height: 64px;
  padding: 8px;
  border: 0;
  border-radius: var(--film-radius-sm);
  background: transparent;
  color: var(--ink);
  cursor: pointer;
  text-align: left;
  transition: background 0.15s, color 0.15s;
}

.lv-cast-workshop__char::before { display: none; }

.lv-cast-workshop__char:hover { background: var(--dq-fill-control-hover); }

.lv-cast-workshop__char--active {
  background: var(--dq-accent-tint-strong);
  color: var(--accent);
}

.lv-cast-workshop__char--active .lv-cast-workshop__char-name { color: var(--accent); }

.lv-cast-workshop__char--add {
  justify-content: center;
  padding-left: 10px;
  color: var(--dq-label-tertiary);
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  border-style: dashed;
  border-color: var(--dq-border-subtle);
  margin-top: 4px;
}

.lv-cast-workshop__char--add::before {
  display: none;
}

.lv-cast-workshop__char-thumb {
  width: 38px;
  height: 48px;
  flex-shrink: 0;
  border-radius: var(--film-radius-sm);
  overflow: hidden;
  background: var(--film-inset);
}

.lv-cast-workshop__char-thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.lv-cast-workshop__char-thumb--empty {
  display: flex;
  align-items: center;
  justify-content: center;
  background: repeating-linear-gradient(
    -45deg,
    transparent,
    transparent 5px,
    color-mix(in srgb, var(--dq-label-tertiary) 7%, transparent) 5px,
    color-mix(in srgb, var(--dq-label-tertiary) 7%, transparent) 6px
  );
}

.lv-cast-workshop__char-initial {
  font-size: var(--dq-font-size-title);
  font-weight: 700;
  color: var(--dq-label-secondary);
}

.lv-cast-workshop__char-info {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.lv-cast-workshop__char-name {
  font-size: var(--film-text-sm);
  font-weight: 650;
  color: var(--dq-label-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-cast-workshop__char-meta {
  display: flex;
  flex-wrap: nowrap;
  align-items: center;
  gap: 4px;
  min-width: 0;
  overflow: hidden;
  font-size: var(--film-text-2xs);
  font-weight: 500;
  color: var(--dq-label-tertiary);
}

.lv-cast-workshop__char-status {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-cast-workshop__source-badge {
  display: inline-flex;
  flex: none;
  align-items: center;
  padding: 1px 6px;
  border-radius: var(--film-radius-xs);
  font-size: var(--film-text-xs);
  font-weight: 600;
  letter-spacing: 0.02em;
}

.lv-cast-workshop__source-badge.is-series,
.lv-cast-workshop__detail-chip.is-series,
.lv-cast-workshop__look-badge.is-series {
  color: var(--dq-label-secondary);
  background: color-mix(in srgb, var(--dq-fill-muted-control) 80%, var(--dq-border-subtle));
}

.lv-cast-workshop__source-badge.is-episode,
.lv-cast-workshop__detail-chip.is-episode,
.lv-cast-workshop__look-badge.is-episode {
  color: var(--dq-accent);
  background: color-mix(in srgb, var(--dq-accent) 12%, transparent);
}

.lv-cast-workshop__char-warn {
  width: 8px;
  height: 8px;
  flex-shrink: 0;
  border-radius: 50%;
  background: var(--dq-warning);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--dq-warning) 28%, transparent);
}

.lv-cast-workshop__char-add-icon {
  display: flex;
}

.lv-cast-workshop__detail {
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  display: flex;
  flex-direction: column;
  gap: 20px;
  padding: 24px;
  min-width: 0;
  width: 100%;
  border: 1px solid var(--line);
  border-radius: var(--dq-radius-group);
  background: var(--panel);
  box-sizing: border-box;
}

.lv-cast-workshop__detail-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  padding: 0 0 20px;
  border-bottom: 1px solid var(--line);
  flex-shrink: 0;
}

.lv-cast-workshop__detail-identity {
  display: flex;
  align-items: center;
  gap: 14px;
  flex: 1;
  min-width: 0;
}

.lv-cast-workshop__detail-avatar {
  width: 50px;
  height: 60px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--film-radius-sm);
  overflow: hidden;
  font-size: var(--dq-font-size-body);
  font-weight: 600;
  color: var(--accent);
  background: var(--dq-accent-tint-strong);
}

.lv-cast-workshop__detail-avatar--photo {
  padding: 0;
  background: var(--film-inset);
}

.lv-cast-workshop__detail-avatar img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.lv-cast-workshop__detail-copy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.lv-cast-workshop__detail-name {
  width: 100%;
  max-width: 420px;
}

.lv-cast-workshop__detail-name :deep(.dq-input) {
  width: 100%;
  padding: 0;
  font-family: var(--font-prose);
  font-size: var(--film-text-2xl);
  font-weight: 600;
  line-height: 1.35;
  color: var(--dq-label-primary);
  background: transparent;
  border: none;
  box-shadow: none;
  border-radius: var(--film-radius-sm);
}

.lv-cast-workshop__detail-name :deep(.dq-input::placeholder) {
  color: var(--dq-label-tertiary);
  font-weight: 500;
}

.lv-cast-workshop__detail-name :deep(.dq-input:hover:not(:disabled)) {
  background: color-mix(in srgb, var(--dq-fill-control) 35%, transparent);
}

.lv-cast-workshop__detail-name :deep(.dq-input:focus) {
  outline: none;
  background: color-mix(in srgb, var(--dq-fill-control) 50%, transparent);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--dq-accent) 22%, transparent);
  padding: 4px 10px;
}

.lv-cast-workshop__detail-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.lv-cast-workshop__detail-chip {
  display: inline-flex;
  align-items: center;
  padding: 3px 9px;
  border-radius: var(--film-radius-pill);
  font-size: var(--film-text-xs);
  font-weight: 500;
  font-variant-numeric: tabular-nums;
  color: var(--dq-label-secondary);
  background: var(--dq-fill-muted-control);
}

.lv-cast-workshop__detail-chip.is-complete {
  color: var(--dq-success);
  background: var(--dq-success-surface);
}

.lv-cast-workshop__detail-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  flex-shrink: 0;
}

.lv-cast-workshop__detail-delete {
  width: 34px;
  height: 34px;
  border-radius: var(--film-radius-sm);
  color: var(--dq-label-tertiary);
  background: color-mix(in srgb, var(--dq-fill-control) 40%, transparent);
  border: 0.5px solid var(--dq-border-subtle);
}

.lv-cast-workshop__detail-delete:hover:not(:disabled) {
  color: var(--dq-danger);
  background: color-mix(in srgb, var(--dq-danger) 10%, transparent);
  border-color: color-mix(in srgb, var(--dq-danger) 35%, transparent);
}

.lv-cast-workshop__danger {
  color: var(--dq-label-tertiary);
}

.lv-cast-workshop__danger:hover {
  color: var(--dq-danger);
}

.lv-cast-workshop__identity {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.lv-cast-workshop__identity-head {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.lv-cast-workshop__identity-title,
.lv-cast-workshop__looks-title {
  margin: 0;
  font-size: var(--dq-font-size-body);
  font-weight: 650;
  color: var(--dq-label-primary);
}

.lv-cast-workshop__identity-hint {
  margin: 0;
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-tertiary);
  line-height: 1.4;
}

.lv-cast-workshop__looks-hint {
  margin: 0;
  font-size: var(--dq-font-size-caption);
  color: var(--dq-label-tertiary);
  line-height: 1.4;
}

.lv-cast-workshop__identity-form {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px 20px;
}

.lv-cast-workshop__field {
  display: grid;
  grid-template-columns: 88px minmax(0, 1fr);
  align-items: start;
  gap: 10px;
  margin: 0;
}

.lv-cast-workshop__field--wide {
  grid-column: 1 / -1;
}

.lv-cast-workshop__field-label {
  padding-top: 8px;
  line-height: 1.35;
  color: var(--dq-label-secondary);
}

.lv-cast-workshop__looks-head {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 8px 0 14px;
}

.lv-cast-workshop__identity-hero {
  display: grid;
  gap: 10px;
  margin-bottom: 18px;
}
.lv-cast-workshop__identity-sheet-frame {
  max-width: 820px;
  overflow: hidden;
  border: 1px solid var(--film-line);
  border-radius: var(--film-radius-md);
  background: var(--film-inset);
  line-height: 0;
}
.lv-cast-workshop__identity-sheet-frame img {
  display: block;
  width: 100%;
  aspect-ratio: 2 / 1;
  object-fit: cover;
}
.lv-cast-workshop__identity-hero-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  max-width: 820px;
}
.lv-cast-workshop__identity-hero-copy {
  display: grid;
  gap: 2px;
  min-width: 0;
}
.lv-cast-workshop__identity-hero-copy strong {
  color: var(--dq-label-primary);
  font-size: var(--film-text-sm);
  font-weight: 600;
}
.lv-cast-workshop__identity-hero-copy span {
  color: var(--dq-label-secondary);
  font-size: var(--film-text-2xs);
}
.lv-cast-workshop__identity-hero-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}
.lv-cast-workshop__identity-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  max-width: 820px;
  min-height: 230px;
  padding: 28px;
  border: 1px dashed var(--film-line);
  border-radius: var(--film-radius-md);
  background: var(--film-inset);
  color: var(--dq-label-tertiary);
  text-align: center;
}
.lv-cast-workshop__identity-empty strong {
  color: var(--dq-label-primary);
  font-size: var(--film-text-sm);
  font-weight: 600;
}
.lv-cast-workshop__identity-empty span {
  max-width: 440px;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
  line-height: 1.6;
}
.lv-cast-workshop__identity-section-label {
  display: block;
  margin-bottom: 8px;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
  font-weight: 600;
}
.lv-cast-workshop__identity-derived {
  margin-bottom: 18px;
}
.lv-cast-workshop__identity-derived-row {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}
.lv-cast-workshop__identity-derived-item {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 5px;
  width: 76px;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-2xs);
  text-align: center;
}
.lv-cast-workshop__identity-derived-thumb {
  display: grid;
  place-items: center;
  width: 76px;
  aspect-ratio: 2 / 3;
  overflow: hidden;
  border: 1px solid var(--film-line);
  border-radius: var(--film-radius-sm);
  background: var(--film-inset);
  color: var(--dq-label-tertiary);
}
.lv-cast-workshop__identity-derived-item:first-child .lv-cast-workshop__identity-derived-thumb {
  aspect-ratio: 1 / 1;
}
.lv-cast-workshop__identity-derived-thumb img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}
.lv-cast-workshop__identity-supplemental {
  margin-bottom: 8px;
}
.lv-cast-workshop__identity-supplemental-row {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
}
.lv-cast-workshop__identity-supplemental-item {
  display: flex;
  flex-direction: column;
  gap: 6px;
  width: 170px;
}
.lv-cast-workshop__identity-supplemental-item .lv-cast-workshop__look-portrait {
  width: 100%;
  max-width: none;
  aspect-ratio: 2 / 3;
}
.lv-cast-workshop__identity-supplemental-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  color: var(--dq-label-secondary);
  font-size: var(--film-text-xs);
}
.lv-cast-workshop__look-card .lv-cast-workshop__look-portrait {
  width: 180px;
  max-width: 180px;
  margin-inline: 0;
  aspect-ratio: 2 / 3;
}

.lv-cast-workshop__looks {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(520px, 1fr));
  gap: 16px;
  align-content: start;
  width: 100%;
  max-width: 100%;
  min-width: 0;
}

.lv-cast-workshop__look-card {
  display: grid;
  grid-template-columns: 180px minmax(0, 1fr);
  align-items: start;
  gap: 14px;
  min-width: 0;
  overflow: visible;
}
.lv-cast-workshop__look-main {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
}

.lv-cast-workshop__look-card:hover,
.lv-cast-workshop__look-card--ready {
  border-color: transparent;
}

.lv-cast-workshop__look-card .lv-cast-workshop__look-portrait {
  border-radius: var(--film-radius-md);
}

.lv-cast-workshop__look-portrait {
  position: relative;
  aspect-ratio: var(--lv-episode-aspect, 16 / 9);
  width: min(100%, calc(48vh * var(--lv-episode-aspect-number, 1.777778)));
  max-width: calc(480px * var(--lv-episode-aspect-number, 1.777778));
  height: auto;
  margin-inline: auto;
  overflow: hidden;
  background: var(--film-inset);
}

.lv-cast-workshop__look-portrait img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.lv-cast-workshop__look-badges {
  position: absolute;
  top: 10px;
  left: 10px;
  right: 10px;
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  pointer-events: none;
}

.lv-cast-workshop__look-badge {
  padding: 3px 8px;
  border-radius: var(--film-radius-pill);
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
}

.lv-cast-workshop__look-badge.is-pending {
  color: var(--dq-warning);
  background: color-mix(in srgb, var(--dq-warning) 8%, var(--film-panel));
}

.lv-cast-workshop__look-badge.is-ready {
  color: var(--dq-success);
  background: color-mix(in srgb, var(--dq-success) 10%, var(--film-panel));
}

.lv-cast-workshop__look-badge.is-lora {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--accent);
  background: color-mix(in srgb, var(--dq-success) 10%, var(--film-panel));
}

.lv-cast-workshop__look-card--series {
  opacity: 0.92;
}

.lv-cast-workshop__look-portrait-empty {
  height: 100%;
  min-height: 120px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  color: var(--dq-label-tertiary);
  font-size: var(--dq-font-size-caption);
}

.lv-cast-workshop__look-card .lv-cast-workshop__look-portrait-empty {
  min-height: 200px;
}

.lv-cast-workshop__look-loading {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  background: color-mix(in srgb, black 50%, transparent);
  color: var(--film-on-accent);
}

.lv-cast-workshop__look-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 0;
}

.lv-cast-workshop__look-body .lv-cast-workshop__field {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin: 0;
}

.lv-cast-workshop__look-body .lv-cast-workshop__field-label {
  padding-top: 0;
  font-weight: 500;
}

.lv-cast-workshop__look-desc :deep(textarea) {
  min-height: 76px;
  resize: vertical;
}

.lv-cast-workshop__lora-select {
  width: 100%;
}

.lv-cast-workshop__look-foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 8px;
  padding: 0;
  margin-top: 0;
  border-top: 0;
  min-width: 0;
}

.lv-cast-workshop__look-foot :deep(.dq-btn) {
  flex: 0 0 auto;
  min-width: max-content;
  white-space: nowrap;
}

.lv-cast-workshop__look-remove {
  margin-left: auto;
}

@media (max-width: 1200px) {
  .lv-cast-workshop__body {
    grid-template-columns: 190px minmax(0, 1fr);
    gap: 14px;
  }

  .lv-cast-workshop__detail {
    padding: 20px;
  }

  .lv-cast-workshop__identity-views {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .lv-cast-workshop__looks {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 900px) {
  .lv-cast-workshop__body {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto minmax(0, 1fr);
    gap: 12px;
  }

  .lv-cast-workshop__sidebar {
    flex-direction: row;
    overflow-x: auto;
    overflow-y: hidden;
    padding: 8px;
    scroll-padding-inline: 8px;
  }

  .lv-cast-workshop__char {
    width: 180px;
    min-width: 180px;
    flex: 0 0 180px;
  }

  .lv-cast-workshop__char::before {
    display: none;
  }

  .lv-cast-workshop__detail {
    padding: 16px;
    gap: 18px;
  }

  .lv-cast-workshop__detail-head {
    align-items: flex-start;
  }

  .lv-cast-workshop__detail-actions {
    width: 100%;
    padding-left: 0;
    border-left: none;
    padding-top: 8px;
    border-top: 0.5px solid var(--dq-border-subtle);
    justify-content: flex-end;
  }

  .lv-cast-workshop__identity-form {
    grid-template-columns: 1fr;
  }

  .lv-cast-workshop__identity-views {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .lv-cast-workshop__looks {
    grid-template-columns: minmax(0, 1fr);
  }
}
.lv-cast-workshop__voice { margin-top: 18px; padding: 16px; border: 1px solid var(--dq-border); border-radius: var(--film-radius-sm); background: var(--dq-bg-container); display: grid; gap: 10px; }
.lv-cast-workshop__voice-model-line { margin: 0; color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.lv-cast-workshop__voice-model-line code { color: var(--dq-label-primary); }
.lv-cast-workshop__voice-toggle { display: flex; align-items: center; gap: 8px; min-height: 32px; color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.lv-cast-workshop__voice-sample-line { display: flex; align-items: center; gap: 10px; min-width: 0; }
.lv-cast-workshop__voice-sample-hint { flex: 0 0 auto; color: var(--dq-label-tertiary); font-size: var(--film-text-xs); }
.lv-cast-workshop__voice-sample-text { flex: 1 1 auto; min-width: 180px; }
.lv-cast-workshop__voice-sample { display: flex; align-items: center; gap: 12px; color: var(--dq-label-secondary); font-size: var(--film-text-xs); }
.lv-cast-workshop__voice-sample audio { height: 32px; max-width: 360px; }
.lv-cast-workshop__voice-current { margin: 0; font-size: var(--film-text-xs); color: var(--dq-label-secondary); }
.lv-cast-workshop__voice-current code { padding: 1px 6px; border-radius: var(--film-radius-xs); background: var(--dq-fill-secondary); font-size: var(--film-text-2xs); }
.lv-cast-workshop__voice-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; }
.lv-cast-workshop__voice-result { font-size: var(--film-text-xs); color: var(--dq-label-secondary); }
.lv-cast-workshop__voice-error { margin: 0; font-size: var(--film-text-xs); color: var(--dq-danger); word-break: break-word; }
@media (max-width: 600px) {
  .lv-cast-workshop__detail {
    padding: 14px;
  }

  .lv-cast-workshop__detail-name :deep(.dq-input) {
    font-size: var(--film-text-xl);
  }

  .lv-cast-workshop__detail-avatar {
    width: 44px;
    height: 52px;
  }

  .lv-cast-workshop__detail-actions {
    justify-content: flex-start;
  }

  .lv-cast-workshop__identity-views {
    grid-template-columns: 1fr;
  }
}
.lv-cast-workshop__detail-delete.is-pending,
.lv-cast-workshop__look-remove.is-pending {
  color: var(--dq-warning);
}
</style>
