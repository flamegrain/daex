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
  <div v-if="showNew" class="pm-backdrop" @click.self="emit('close-new')">
    <div class="pm-card">
      <div class="pm-header">
        <h3><Files :size="18" /> {{ t('config.new_modal_title') }}</h3>
        <button class="pm-close" @click="emit('close-new')">&times;</button>
      </div>
      <div class="pm-body">
        <div class="pm-field">
          <label>{{ t('config.new_modal_name') }}</label>
          <input
            :value="newName"
            @input="emit('update:newName', ($event.target as HTMLInputElement).value)"
            :placeholder="t('config.new_modal_name_ph')"
            class="pm-input"
          />
          <span class="pm-hint">{{ t('config.new_profile_hint') }}</span>
        </div>
        <div class="pm-field" style="margin-top: 12px;">
          <label>{{ t('config.new_modal_note') }}</label>
          <input
            :value="newNote"
            @input="emit('update:newNote', ($event.target as HTMLInputElement).value)"
            :placeholder="t('config.new_modal_note_ph')"
            class="pm-input"
            @keydown.enter="emit('create-new')"
          />
        </div>
        <div class="pm-actions">
          <button class="pm-btn secondary" @click="emit('close-new')">{{ t('common.cancel') }}</button>
          <button class="pm-btn primary" @click="emit('create-new')">{{ t('config.new_modal_save') }}</button>
        </div>
      </div>
    </div>
  </div>

  <!-- Copy Profile Modal -->
  <div v-if="showCopy" class="pm-backdrop" @click.self="emit('close-copy')">
    <div class="pm-card">
      <div class="pm-header">
        <h3><Copy :size="18" /> {{ t('config.copy_profile_title') }}</h3>
        <button class="pm-close" @click="emit('close-copy')">&times;</button>
      </div>
      <div class="pm-body">
        <div class="pm-field">
          <label>{{ t('config.copy_profile_label') }}</label>
          <input
            :value="copyName"
            @input="emit('update:copyName', ($event.target as HTMLInputElement).value)"
            :placeholder="t('config.copy_profile_ph')"
            class="pm-input"
            @keydown.enter="emit('confirm-copy')"
          />
          <span class="pm-hint">{{ t('config.copy_profile_hint', { name: sourceConfigName }) }}</span>
        </div>
        <div class="pm-actions">
          <button class="pm-btn secondary" @click="emit('close-copy')">{{ t('common.cancel') }}</button>
          <button class="pm-btn primary" @click="emit('confirm-copy')">{{ t('config.btn_copy_profile') }}</button>
        </div>
      </div>
    </div>
  </div>

  <!-- Syntax Error Details Modal -->
  <div v-if="showSyntaxError && errorProfileName" class="pm-backdrop" @click.self="emit('close-error')">
    <div class="pm-card pm-md">
      <div class="pm-header">
        <h3><AlertTriangle :size="18" class="text-danger" /> {{ t('config.modal_syntax_error_title') }} - {{ errorProfileName }}</h3>
        <button class="pm-close" @click="emit('close-error')">&times;</button>
      </div>
      <div class="pm-body">
        <div class="pm-danger-box">
          <strong>{{ t('config.status_invalid') }}</strong>: {{ t('config.syntax_modal_desc') }}
        </div>
        <label class="pm-label">{{ t('config.syntax_modal_label') }}</label>
        <div class="pm-console mono">
          <pre>{{ errorProfileMsg || t('config.syntax_modal_empty') }}</pre>
        </div>
        <div class="pm-actions">
          <button class="pm-btn secondary" @click="emit('close-error')">{{ t('common.close') }}</button>
          <button class="pm-btn secondary" @click="emit('fix-edit', errorProfileName)">
            <Edit2 :size="14" />
            <span>{{ t('config.syntax_modal_edit_fix') }}</span>
          </button>
          <button class="pm-btn primary" @click="emit('fix-code', errorProfileName)">
            <Code :size="14" />
            <span>{{ t('config.syntax_modal_code_fix') }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pm-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: color-mix(in srgb, var(--bg-panel) 72%, transparent);
  backdrop-filter: blur(4px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}
.pm-card {
  width: 92%;
  max-width: 500px;
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 14px;
  overflow: hidden;
  box-shadow: 0 24px 64px rgba(0, 0, 0, 0.45);
}
.pm-card.pm-md {
  max-width: 640px;
}
.pm-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 18px;
  border-bottom: 1px solid var(--border-color);
}
.pm-header h3 {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  font-size: var(--fs-lg);
  color: var(--text-main);
}
.text-danger {
  color: var(--err);
}
.pm-close {
  background: transparent;
  border: none;
  color: var(--text-muted);
  font-size: var(--fs-lg);
  cursor: pointer;
}
.pm-body {
  padding: 16px 18px 20px;
}
.pm-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.pm-field label,
.pm-label {
  display: block;
  font-size: var(--fs-sm);
  font-weight: 600;
  color: var(--text-main);
  margin-bottom: 4px;
}
.pm-input {
  width: 100%;
  box-sizing: border-box;
  padding: 8px 12px;
  border-radius: 8px;
  border: 1px solid var(--border-color);
  background: var(--bg-main);
  color: var(--text-main);
  font-size: var(--fs-md);
}
.pm-hint {
  font-size: var(--fs-sm);
  color: var(--text-muted);
}
.pm-danger-box {
  padding: 10px 12px;
  border-radius: 8px;
  margin-bottom: 12px;
  font-size: var(--fs-sm);
  background: color-mix(in srgb, var(--err) 14%, transparent);
  border: 1px solid color-mix(in srgb, var(--err) 35%, transparent);
  color: var(--err);
}
.pm-console {
  max-height: 220px;
  overflow: auto;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--bg-main);
  border: 1px solid var(--border-color);
  font-size: var(--fs-sm);
  color: var(--err);
}
.pm-console pre {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-word;
}
.pm-actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  margin-top: 16px;
}
.pm-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 7px 14px;
  border-radius: 8px;
  font-size: var(--fs-md);
  font-weight: 600;
  cursor: pointer;
  border: 1px solid transparent;
}
.pm-btn.secondary {
  background: transparent;
  border-color: var(--border-color);
  color: var(--text-main);
}
.pm-btn.primary {
  background: linear-gradient(135deg, var(--accent), var(--accent));
  color: var(--text-on-accent);
}
.mono {
  font-family: var(--font-mono);
}
</style>
