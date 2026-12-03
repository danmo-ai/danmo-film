<template>
  <section class="lv-cast-workshop lv-section" :style="projectAspectStyle">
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
              {{ $tt('video.longVideoCastLookCount', { n: ch.looks.length }) }}
              ·
              {{ $tt('video.longVideoCastCharReady', { n: portraitCountForCharacter(ch) }) }}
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

      <div v-if="selectedCharacter" class="lv-cast-workshop__detail">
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
            <DqButton size="sm" type="default" @click="addLook(selectedIndex)">
              <DqIcon :size="12"><Plus /></DqIcon>
              {{ $tt('video.longVideoCastAddLook') }}
            </DqButton>
            <DqButton
              type="primary"
              size="sm"
              :loading="saving"
              @click="emit('save')"
            >
              {{ $tt('video.longVideoSaveStepCast') }}
            </DqButton>
            <DqIconButton
              type="text"
              size="sm"
              class="lv-cast-workshop__detail-delete"
              :label="$tt('video.longVideoCastRemove')"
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
          v-if="projectId && selectedCharacter"
          class="lv-cast-workshop__voice"
          :aria-label="$tt('video.longVideoCastVoiceBindTitle')"
        >
          <div class="lv-cast-workshop__identity-head">
            <h3 class="lv-cast-workshop__identity-title">{{ $tt('video.longVideoCastVoiceBindTitle') }}</h3>
            <p class="lv-cast-workshop__identity-hint">{{ $tt('video.longVideoCastVoiceBindHint') }}</p>
          </div>
          <p class="lv-cast-workshop__voice-current">
            {{ $tt('video.longVideoCastVoiceCurrent') }}:
            <code v-if="registryVoiceId">{{ registryVoiceId }}</code>
            <span v-else>{{ $tt('video.longVideoCastVoiceUnbound') }}</span>
          </p>
          <p v-if="!registryEntry" class="lv-cast-workshop__identity-hint">{{ $tt('video.longVideoCastVoiceNoRegistry') }}</p>
          <template v-else>
            <p v-if="!audioProfiles.length" class="lv-cast-workshop__identity-hint">{{ $tt('video.longVideoCastVoiceNoProfiles') }}</p>
            <div v-else class="lv-cast-workshop__identity-form">
              <label class="lv-cast-workshop__field">
                <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastVoiceProfileLabel') }}</span>
                <DqSelect :model-value="audioProfileId" @update:model-value="onAudioProfile(String($event))">
                  <DqOption v-for="p in audioProfiles" :key="p.id" :label="p.label || p.id" :value="p.id" />
                </DqSelect>
              </label>
              <label class="lv-cast-workshop__field">
                <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastVoiceModelLabel') }}</span>
                <DqSelect
                  :model-value="audioModelId"
                  :disabled="!audioProfileModels.length"
                  @update:model-value="audioModelId = String($event)"
                >
                  <DqOption v-for="m in audioProfileModels" :key="m.id" :label="m.label || m.id" :value="m.id" />
                </DqSelect>
              </label>
              <label class="lv-cast-workshop__field">
                <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastVoiceVendorLabel') }}</span>
                <DqSelect
                  :model-value="vendorVoiceId"
                  :disabled="voicesLoading || !voices.length"
                  @update:model-value="vendorVoiceId = String($event)"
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
                <span class="lv-cast-workshop__field-label">{{ $tt('video.longVideoCastVoiceTimbreLabel') }}</span>
                <DqInput
                  :model-value="timbre"
                  :placeholder="selectedCharacter.voice_manner || ''"
                  @update:model-value="timbre = $event"
                />
              </label>
            </div>
            <div class="lv-cast-workshop__voice-actions">
              <DqButton
                size="sm"
                type="primary"
                :loading="voiceBinding"
                :disabled="!canBindVoice"
                @click="bindCharacterVoice"
              >{{ $tt('video.longVideoCastVoiceBindAction') }}</DqButton>
              <DqButton size="sm" :loading="dialogueGenerating" @click="generateDialogueAudio">
                {{ $tt('video.longVideoCastDialogueGenerate') }}
              </DqButton>
              <span v-if="dialogueResult" class="lv-cast-workshop__voice-result">
                {{ $tt('video.longVideoCastDialogueResult', { generated: dialogueResult.generated, pending: dialogueResult.pending }) }}
              </span>
            </div>
          </template>
          <p v-if="voiceError" class="lv-cast-workshop__voice-error">{{ voiceError }}</p>
        </section>

        <section class="lv-cast-workshop__identity-sheet" :aria-label="$tt('video.longVideoCastIdentitySheetSection')">
          <div class="lv-cast-workshop__looks-head">
            <h3 class="lv-cast-workshop__looks-title">{{ $tt('video.longVideoCastIdentitySheetSection') }}</h3>
            <p class="lv-cast-workshop__looks-hint">{{ $tt('video.longVideoCastIdentitySheetHint') }}</p>
          </div>
          <div class="lv-cast-workshop__identity-views">
            <article
              v-for="angle in identityAngles"
              :key="angle"
              class="lv-cast-workshop__identity-card"
              :class="{
                'is-ready': Boolean(identityAssetId(selectedCharacter, angle)),
                'is-master': angle === 'front',
              }"
            >
              <div
                class="lv-cast-workshop__look-portrait"
                :class="{
                  'is-empty': !identityAssetId(selectedCharacter, angle),
                  'is-loading': portraitGeneratingKey === identityKey(selectedIndex, angle),
                }"
              >
                <img
                  v-if="identityAssetId(selectedCharacter, angle)"
                  :src="portraitUrl(identityAssetId(selectedCharacter, angle)!)"
                  alt=""
                />
                <div v-else class="lv-cast-workshop__look-portrait-empty">
                  <DqIcon :size="22"><PictureFilled /></DqIcon>
                </div>
                <div
                  v-if="portraitGeneratingKey === identityKey(selectedIndex, angle)"
                  class="lv-cast-workshop__look-loading"
                  aria-live="polite"
                >
                  <DqIcon :size="20"><Loading /></DqIcon>
                </div>
                <div
                  v-if="!identityReadOnly"
                  class="lv-cast-workshop__look-portrait-overlay"
                >
                  <button
                    type="button"
                    class="lv-cast-workshop__look-overlay-btn"
                    :disabled="batchGenerating || portraitGeneratingKey != null"
                    @click="emit('pick-identity-gallery', selectedIndex, angle)"
                  >
                    {{ $tt('video.longVideoCastPortraitImport') }}
                  </button>
                  <button
                    v-if="identityAssetId(selectedCharacter, angle)"
                    type="button"
                    class="lv-cast-workshop__look-overlay-btn lv-cast-workshop__look-overlay-btn--danger"
                    :disabled="batchGenerating || portraitGeneratingKey != null"
                    @click="emit('clear-identity-view', selectedIndex, angle)"
                  >
                    {{ $tt('video.longVideoClearShort') }}
                  </button>
                </div>
              </div>
              <div class="lv-cast-workshop__identity-meta">
                <span class="lv-cast-workshop__identity-angle">
                  {{
                    angle === 'front'
                      ? $tt('video.longVideoCastIdentityMaster')
                      : identityAngleLabel(angle)
                  }}
                </span>
                <div class="lv-cast-workshop__look-foot">
                  <DqButton
                    size="sm"
                    type="primary"
                    :loading="portraitGeneratingKey === identityKey(selectedIndex, angle)"
                    :disabled="identityReadOnly || batchGenerating || portraitGeneratingKey != null || (angle !== 'front' && !identityAssetId(selectedCharacter, 'front'))"
                    @click="emit('generate-identity-angle', selectedIndex, angle)"
                  >
                    {{
                      angle === 'front'
                        ? $tt('video.longVideoCastIdentityGenerateFront')
                        : $tt('video.longVideoCastIdentityGenerateFromFront')
                    }}
                  </DqButton>
                </div>
              </div>
            </article>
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
              class="lv-cast-workshop__look-portrait"
              :class="{ 'is-empty': !wardrobeRefId(lk), 'is-loading': portraitGeneratingKey === portraitKey(selectedIndex, li) }"
            >
              <img v-if="wardrobeRefId(lk)" :src="portraitUrl(wardrobeRefId(lk)!)" alt="" />
              <div v-else class="lv-cast-workshop__look-portrait-empty">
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
                class="lv-cast-workshop__look-portrait-overlay"
              >
                <button
                  type="button"
                  class="lv-cast-workshop__look-overlay-btn"
                  :disabled="batchGenerating || portraitGeneratingKey != null"
                  @click="emit('pick-portrait-gallery', selectedIndex, li)"
                >
                  {{ $tt('video.longVideoCastPortraitImport') }}
                </button>
                <button
                  v-if="wardrobeRefId(lk)"
                  type="button"
                  class="lv-cast-workshop__look-overlay-btn lv-cast-workshop__look-overlay-btn--danger"
                  :disabled="batchGenerating || portraitGeneratingKey != null"
                  @click="emit('clear-portrait', selectedIndex, li)"
                >
                  {{ $tt('video.longVideoClearShort') }}
                </button>
              </div>
            </div>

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
                  class="lv-cast-workshop__look-remove"
                  :label="$tt('common.delete')"
                  @click="removeLook(selectedIndex, li)"
                >
                  <DqIcon :size="12"><Close /></DqIcon>
                </DqIconButton>
              </template>
            </footer>
            <LongVideoEntityRelatedTasks
              v-if="projectId"
              :project-id="projectId"
              phase="cast_portrait"
              :match="{ cast_character_id: selectedCharacter.id, cast_look_id: lk.id }"
              :label="$tt('video.longVideoRelatedTasksPortrait')"
              :refresh-token="portraitGeneratingKey"
              @retry="emit('generate-portrait', selectedIndex, li)"
            />
          </article>
        </div>
      <section v-if="selectedCharacter && selectedCharacterDesigns.length" class="lv-director-designs">
        <h3>{{ locale.startsWith('zh') ? '导演视觉设计 · 只读' : 'Director visual design · read-only' }}</h3>
        <details v-for="design in selectedCharacterDesigns" :key="design.design_id"><summary>{{ design.design_id }}</summary>
          <p v-if="design.visual_identity">{{ design.visual_identity }}</p><p v-if="design.hair">{{ design.hair }}</p>
          <p v-if="design.wardrobe">{{ design.wardrobe }}</p><p v-if="design.accessories">{{ design.accessories }}</p>
        </details>
      </section>
      </div>
    </div>

  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import { Close, Delete, Loading, PictureFilled, Plus } from '@danqing/dq-shell';
import LongVideoEntityRelatedTasks from './LongVideoEntityRelatedTasks.vue';
import { api, type FilmGenProfile } from '@/utils/api';
import { toast } from '@/utils/feedback';
import type {
  CharacterIdentityAngle,
  DialogueAudioResult,
  EpisodeCastSource,
  LongVideoCastRole,
  LongVideoCharacter,
  LongVideoCharacterLook,
  ScriptEntityRegistry,
  VoiceItem,
} from '@/types';
import {
  CHARACTER_IDENTITY_ANGLES,
  characterVisualIdentity,
  createCharacterEntry,
  createLookEntry,
  identityViewAssetId,
  lookWardrobeRefId,
  looksMissingPortrait,
  projectReferencePixels,
} from '@/utils/longVideoProject';
type CastPanelCharacter = LongVideoCharacter & {
  source?: EpisodeCastSource;
  series_look_ids?: string[];
};

const props = defineProps<{
  characters: CastPanelCharacter[];
  visualDesigns?: Array<Extract<NonNullable<import('@/types').ScriptPipeline['visual_designs']>, unknown[]>[number]>;
  /** Episode registry characters — voice_id bindings live on the registry. */
  registryCharacters?: NonNullable<ScriptEntityRegistry['characters']>;
  projectId?: string;
  compatibleLoras?: Record<string, unknown>[];
  portraitGeneratingKey?: string | null;
  visionBackfillKey?: string | null;
  batchGenerating?: boolean;
  saving?: boolean;
  seriesLinked?: boolean;
  /** Project output_size — portrait / wardrobe previews match storyboard ratio. */
  outputSize?: string;
}>();

const projectAspectStyle = computed(() => {
  const { width, height } = projectReferencePixels(props.outputSize);
  return {
    '--lv-project-aspect': `${width} / ${height}`,
    '--lv-project-aspect-number': (width / height).toFixed(6),
  };
});

const emit = defineEmits<{
  (e: 'update:characters', value: LongVideoCharacter[]): void;
  (e: 'save'): void;
  (e: 'restore-series-master', characterId?: string): void;
  (e: 'promote-to-series', characterId: string): void;
  (e: 'promote-look-to-series', characterId: string, lookId: string): void;
  (e: 'generate-identity-front', characterIndex: number): void;
  (e: 'generate-identity-angle', characterIndex: number, angle: CharacterIdentityAngle): void;
  (e: 'pick-identity-gallery', characterIndex: number, angle: CharacterIdentityAngle): void;
  (e: 'clear-identity-view', characterIndex: number, angle: CharacterIdentityAngle): void;
  (e: 'generate-portrait', characterIndex: number, lookIndex: number): void;
  (e: 'pick-portrait-gallery', characterIndex: number, lookIndex: number): void;
  (e: 'clear-portrait', characterIndex: number, lookIndex: number): void;
  (e: 'vision-backfill', characterIndex: number, lookIndex: number): void;
  (e: 'voice-bound'): void;
}>();

const seriesLinked = computed(() => Boolean(props.seriesLinked));

const { t: $tt, locale } = useI18n();

const selectedIndex = ref(0);

const compatibleLoras = computed(() => props.compatibleLoras ?? []);
const identityAngles = CHARACTER_IDENTITY_ANGLES;

function wardrobeRefId(lk: LongVideoCharacterLook): string | undefined {
  return lookWardrobeRefId(lk);
}

function identityAssetId(ch: LongVideoCharacter, angle: CharacterIdentityAngle): string | undefined {
  return identityViewAssetId(ch, angle);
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
const selectedCharacterDesigns = computed(() => (props.visualDesigns ?? []).filter((design) => design.entity_id === selectedCharacter.value?.id || selectedCharacter.value?.looks.some((look) => look.id === design.look_id)));

// ---- Production voice binding: audio profile → live vendor voices → bind ----

const audioProfiles = ref<FilmGenProfile[]>([]);
const audioProfileId = ref('');
const audioModelId = ref('');
const voices = ref<VoiceItem[]>([]);
const vendorVoiceId = ref('');
const timbre = ref('');
const voicesLoading = ref(false);
const voiceBinding = ref(false);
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
const registryVoiceId = computed(() => registryEntry.value?.voice_id ?? '');
const audioProfileModels = computed(() =>
  (audioProfiles.value.find((p) => p.id === audioProfileId.value)?.models ?? []).filter((m) => m.enabled !== false),
);
const canBindVoice = computed(() => Boolean(
  props.projectId && registryEntry.value && audioProfileId.value && audioModelId.value && vendorVoiceId.value && !voicesLoading.value,
));

function errorMessage(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

async function loadAudioProfiles() {
  if (!props.projectId) return;
  try {
    const settings = await api.settings.getFilmSettings();
    audioProfiles.value = (settings.providers.audio_profiles ?? []).filter((p) => p.enabled !== false);
    if (!audioProfileId.value && audioProfiles.value.length) onAudioProfile(audioProfiles.value[0]!.id);
  } catch (e: unknown) {
    voiceError.value = errorMessage(e);
  }
}

function onAudioProfile(id: string) {
  audioProfileId.value = id;
  vendorVoiceId.value = '';
  voices.value = [];
  audioModelId.value = audioProfileModels.value[0]?.id ?? '';
  void loadVoices();
}

async function loadVoices() {
  if (!audioProfileId.value) return;
  voicesLoading.value = true;
  voiceError.value = '';
  try {
    const { items } = await api.production.listVoices(audioProfileId.value);
    voices.value = items ?? [];
    vendorVoiceId.value = voices.value[0]?.voice_id ?? '';
  } catch (e: unknown) {
    voiceError.value = `${$tt('video.longVideoCastVoiceLoadFailed')}: ${errorMessage(e)}`;
  } finally {
    voicesLoading.value = false;
  }
}

async function bindCharacterVoice() {
  if (!canBindVoice.value || voiceBinding.value) return;
  voiceBinding.value = true;
  voiceError.value = '';
  try {
    await api.production.bindVoice(props.projectId!, {
      character_id: registryEntry.value!.character_id,
      model_ref: `${audioProfileId.value}/${audioModelId.value}`,
      vendor_voice_id: vendorVoiceId.value,
      timbre: timbre.value.trim() || selectedCharacter.value?.voice_manner || '',
    });
    toast.success($tt('video.longVideoCastVoiceBindOk'));
    emit('voice-bound');
  } catch (e: unknown) {
    voiceError.value = errorMessage(e);
  } finally {
    voiceBinding.value = false;
  }
}

async function generateDialogueAudio() {
  if (!props.projectId || dialogueGenerating.value) return;
  dialogueGenerating.value = true;
  voiceError.value = '';
  try {
    dialogueResult.value = await api.production.generateDialogueAudio(props.projectId);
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

onMounted(() => { void loadAudioProfiles(); });
watch(() => props.projectId, (id) => { if (id) void loadAudioProfiles(); });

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

function removeCharacter(index: number) {
  const next = props.characters.filter((_, i) => i !== index);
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

function removeLook(ci: number, li: number) {
  const ch = props.characters[ci];
  if (!ch || !canRemoveLook(ch, li)) return;
  emitCharacters(
    props.characters.map((c, i) => {
      if (i !== ci) return c;
      const looks = c.looks.filter((_, j) => j !== li);
      const default_look_id =
        c.default_look_id === c.looks[li]?.id ? looks[0]?.id ?? '' : c.default_look_id;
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
  border-radius: 14px;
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
  grid-template-columns: 220px minmax(0, 1fr);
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
  gap: 10px;
  width: 100%;
  padding: 10px;
  border: 0;
  border-radius: 10px;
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
  width: 42px;
  height: 52px;
  flex-shrink: 0;
  border-radius: 8px;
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
  font-size: var(--dq-font-size-body);
  font-weight: 650;
  color: var(--dq-label-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.lv-cast-workshop__char-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  color: var(--dq-label-tertiary);
}

.lv-cast-workshop__source-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 11px;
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
  border-radius: 10px;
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
  font-size: 24px;
  font-weight: 600;
  line-height: 1.35;
  color: var(--dq-label-primary);
  background: transparent;
  border: none;
  box-shadow: none;
  border-radius: 8px;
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
  border-radius: 999px;
  font-size: 12px;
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
  border-radius: 10px;
  color: var(--dq-label-tertiary);
  background: color-mix(in srgb, var(--dq-fill-control) 40%, transparent);
  border: 0.5px solid var(--dq-border-subtle);
}

.lv-cast-workshop__detail-delete:hover {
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

.lv-cast-workshop__identity-views {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 14px;
  margin-bottom: 8px;
}

.lv-cast-workshop__identity-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}

.lv-cast-workshop__identity-card .lv-cast-workshop__look-portrait {
  max-height: none;
  border-radius: 12px;
  overflow: hidden;
  background: var(--film-inset);
}

.lv-cast-workshop__identity-card .lv-cast-workshop__look-portrait img {
  object-fit: cover;
}

.lv-cast-workshop__identity-meta {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.lv-cast-workshop__identity-angle {
  color: var(--dq-label-secondary);
  line-height: 1.35;
}

.lv-cast-workshop__identity-card .lv-cast-workshop__look-foot {
  flex-wrap: nowrap;
  gap: 4px;
  padding: 0;
  margin: 0;
  border: 0;
}

.lv-cast-workshop__identity-card .lv-cast-workshop__look-foot :deep(.dq-btn) {
  flex: 0 1 auto;
  min-width: 0;
  white-space: nowrap;
}

.lv-cast-workshop__looks {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 14px;
  align-content: start;
  width: 100%;
  max-width: 100%;
  min-width: 0;
}

.lv-cast-workshop__look-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
  overflow: visible;
  border: 0;
  border-radius: 0;
  background: transparent;
}

.lv-cast-workshop__look-card:hover,
.lv-cast-workshop__look-card--ready {
  border-color: transparent;
}

.lv-cast-workshop__look-card .lv-cast-workshop__look-portrait {
  border-radius: 12px;
}

.lv-cast-workshop__look-portrait {
  position: relative;
  aspect-ratio: var(--lv-project-aspect, 16 / 9);
  width: min(100%, calc(48vh * var(--lv-project-aspect-number, 1.777778)));
  max-width: calc(480px * var(--lv-project-aspect-number, 1.777778));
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
  border-radius: 999px;
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
}

.lv-cast-workshop__look-badge.is-pending {
  color: var(--dq-warning);
  background: #fff8e9;
}

.lv-cast-workshop__look-badge.is-ready {
  color: var(--dq-success);
  background: #edf7ef;
}

.lv-cast-workshop__look-badge.is-lora {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--accent);
  background: #eef7f4;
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
  color: white;
}

.lv-cast-workshop__look-portrait-overlay {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: row;
  flex-wrap: nowrap;
  align-items: center;
  justify-content: center;
  gap: 8px;
  opacity: 0;
  background: color-mix(in srgb, black 58%, transparent);
  transition: opacity 0.18s;
}

.lv-cast-workshop__look-portrait:hover .lv-cast-workshop__look-portrait-overlay {
  opacity: 1;
}

.lv-cast-workshop__look-overlay-btn {
  padding: 6px 12px;
  border-radius: 8px;
  border: 0.5px solid rgba(255, 255, 255, 0.22);
  background: rgba(255, 255, 255, 0.1);
  color: white;
  font-size: var(--dq-font-size-caption);
  font-weight: 500;
  cursor: pointer;
  transition: background 0.15s;
}

.lv-cast-workshop__look-overlay-btn:hover {
  background: rgba(255, 255, 255, 0.18);
}

.lv-cast-workshop__look-overlay-btn--danger {
  border-color: color-mix(in srgb, var(--dq-danger) 50%, transparent);
  color: #ffc9c9;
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
  color: var(--dq-label-tertiary);
}

@media (max-width: 1200px) {
  .lv-cast-workshop__identity-views {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .lv-cast-workshop__looks {
    grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
  }
}

@media (max-width: 900px) {
  .lv-cast-workshop__body {
    grid-template-columns: 1fr;
  }

  .lv-cast-workshop__sidebar {
    flex-direction: row;
    overflow-x: auto;
    overflow-y: hidden;
  }

  .lv-cast-workshop__char {
    width: auto;
    min-width: 168px;
  }

  .lv-cast-workshop__char::before {
    display: none;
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
.lv-director-designs { margin-top: 18px; padding: 16px; border: 1px solid var(--dq-border); border-radius: 10px; background: var(--dq-bg-container); }
.lv-director-designs h3 { margin: 0 0 10px; font-size: 14px; }
.lv-director-designs details + details { margin-top: 8px; }
.lv-director-designs p { margin: 8px 0 0; white-space: pre-wrap; color: var(--dq-text-secondary); }
.lv-cast-workshop__voice { margin-top: 18px; padding: 16px; border: 1px solid var(--dq-border); border-radius: 10px; background: var(--dq-bg-container); display: grid; gap: 10px; }
.lv-cast-workshop__voice-current { margin: 0; font-size: 12px; color: var(--dq-label-secondary); }
.lv-cast-workshop__voice-current code { padding: 1px 6px; border-radius: 6px; background: var(--dq-fill-secondary); font-size: 11px; }
.lv-cast-workshop__voice-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; }
.lv-cast-workshop__voice-result { font-size: 12px; color: var(--dq-label-secondary); }
.lv-cast-workshop__voice-error { margin: 0; font-size: 12px; color: var(--dq-danger); word-break: break-word; }
</style>
