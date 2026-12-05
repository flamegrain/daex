<script setup lang="ts">
import { Files, Copy, AlertTriangle, Edit2, Code } from 'lucide-vue-next'
import { t } from '../composables/useSettings'

defineProps<{
  showNew: boolean
  newName: string
  newNote: string
  showCopy: boolean
  copyName: string
  sourceConfigName: string
  showSyntaxError: boolean
  errorProfileName: string
  errorProfileMsg: string
}>()

const emit = defineEmits<{
  (e: 'update:newName', v: string): void
  (e: 'update:newNote', v: string): void
  (e: 'close-new'): void
  (e: 'create-new'): void
  (e: 'update:copyName', v: string): void
  (e: 'close-copy'): void
  (e: 'confirm-copy'): void
  (e: 'close-error'): void
  (e: 'fix-edit', name: string): void
  (e: 'fix-code', name: string): void
}>()
</script>

<template>
  <!-- New Profile Modal -->
  <div v-if="showNew" class="modal-backdrop" @click.self="emit('close-new')">
    <div class="modal-card">
      <div class="modal-header">
        <h3 class="flex items-center gap-2"><Files :size="16" /> {{ t('config.new_modal_title') }}</h3>
        <button class="close-btn" @click="emit('close-new')">&times;</button>
      </div>
      <div class="modal-body form-modal">
        <div class="field">
          <label>{{ t('config.new_modal_name') }}</label>
          <input
            :value="newName"
            @input="emit('update:newName', ($event.target as HTMLInputElement).value)"
            :placeholder="t('config.new_modal_name_ph')"
          />
          <span class="field-hint">{{ t('config.new_profile_hint') }}</span>
        </div>
        <div class="field">
          <label>{{ t('config.new_modal_note') }}</label>
          <input
            :value="newNote"
            @input="emit('update:newNote', ($event.target as HTMLInputElement).value)"
            :placeholder="t('config.new_modal_note_ph')"
            @keydown.enter="emit('create-new')"
          />
        </div>
        <div class="modal-actions">
          <button class="btn btn-secondary" @click="emit('close-new')">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" @click="emit('create-new')">{{ t('config.new_modal_save') }}</button>
        </div>
      </div>
    </div>
  </div>

  <!-- Copy Profile Modal -->
  <div v-if="showCopy" class="modal-backdrop" @click.self="emit('close-copy')">
    <div class="modal-card">
      <div class="modal-header">
        <h3 class="flex items-center gap-2"><Copy :size="16" /> {{ t('config.copy_profile_title') }}</h3>
        <button class="close-btn" @click="emit('close-copy')">&times;</button>
      </div>
      <div class="modal-body form-modal">
        <div class="field">
          <label>{{ t('config.copy_profile_label') }}</label>
          <input
            :value="copyName"
            @input="emit('update:copyName', ($event.target as HTMLInputElement).value)"
            :placeholder="t('config.copy_profile_ph')"
            @keydown.enter="emit('confirm-copy')"
          />
          <span class="field-hint">{{ t('config.copy_profile_hint', { name: sourceConfigName }) }}</span>
        </div>
        <div class="modal-actions">
          <button class="btn btn-secondary" @click="emit('close-copy')">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" @click="emit('confirm-copy')">{{ t('config.btn_copy_profile') }}</button>
        </div>
      </div>
    </div>
  </div>

  <!-- Syntax Error Details Modal -->
  <div v-if="showSyntaxError && errorProfileName" class="modal-backdrop" @click.self="emit('close-error')">
    <div class="modal-card modal-lg">
      <div class="modal-header">
        <h3 class="flex items-center gap-2"><AlertTriangle :size="16" class="text-danger" /> {{ t('config.modal_syntax_error_title') }} - {{ errorProfileName }}</h3>
        <button class="close-btn" @click="emit('close-error')">&times;</button>
      </div>
      <div class="modal-body form-modal">
        <div class="ui-alert err">
          <div><strong>{{ t('config.status_invalid') }}</strong>: {{ t('config.syntax_modal_desc') }}</div>
        </div>
        <div class="field">
          <label>{{ t('config.syntax_modal_label') }}</label>
          <pre class="ui-code pm-console">{{ errorProfileMsg || t('config.syntax_modal_empty') }}</pre>
        </div>
        <div class="modal-actions">
          <button class="btn btn-secondary" @click="emit('close-error')">{{ t('common.close') }}</button>
          <button class="btn btn-secondary" @click="emit('fix-edit', errorProfileName)">
            <Edit2 :size="14" />
            <span>{{ t('config.syntax_modal_edit_fix') }}</span>
          </button>
          <button class="btn btn-primary" @click="emit('fix-code', errorProfileName)">
            <Code :size="14" />
            <span>{{ t('config.syntax_modal_code_fix') }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pm-console { max-height: 220px; color: var(--err); margin: 0; }
</style>
