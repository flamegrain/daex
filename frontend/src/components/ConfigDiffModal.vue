<script setup lang="ts">
import { computed } from 'vue'
import { Eye, Save, X, CheckCircle2, AlertCircle, RefreshCw } from 'lucide-vue-next'
import { t } from '../composables/useSettings'

interface DiffLine {
  type: 'same' | 'add' | 'del'
  text: string
  oldNum?: number
  newNum?: number
}

const props = defineProps<{
  visible: boolean
  configName: string
  originalContent: string
  currentContent: string
  saving: boolean
  reloadAfterSave: boolean
  safeApply: boolean
  customTitle?: string
  confirmLabel?: string
  validateState?: 'idle' | 'checking' | 'valid' | 'invalid'
  validateMessage?: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'confirm-save'): void
}>()

const diffLines = computed<DiffLine[]>(() => {
  const oldLines = (props.originalContent || '').split('\n')
  const newLines = (props.currentContent || '').split('\n')
  const res: DiffLine[] = []
  const maxLen = Math.max(oldLines.length, newLines.length)
  for (let i = 0; i < maxLen; i++) {
    const o = oldLines[i]
    const n = newLines[i]
    if (o === n) {
      if (o !== undefined) {
        res.push({ type: 'same', text: o, oldNum: i + 1, newNum: i + 1 })
      }
    } else {
      if (o !== undefined) {
        res.push({ type: 'del', text: o, oldNum: i + 1 })
      }
      if (n !== undefined) {
        res.push({ type: 'add', text: n, newNum: i + 1 })
      }
    }
  }
  return res
})

const changedCount = computed(() =>
  diffLines.value.filter(l => l.type !== 'same').length
)
</script>

<template>
  <div v-if="visible" class="diff-modal-backdrop" @click.self="emit('close')">
    <div class="diff-modal-card">
      <div class="diff-modal-header">
        <div class="diff-header-title">
          <Eye :size="18" class="text-sky" />
          <h3>{{ customTitle || t('config.diff_title', { name: configName }) }}</h3>
        </div>
        <button class="diff-icon-btn" @click="emit('close')"><X :size="16" /></button>
      </div>
      <div class="diff-summary-bar">
        <span v-if="changedCount === 0">{{ t('config.diff_no_change') }}</span>
        <span v-else>{{ t('config.diff_changed_prefix') }} <strong>{{ changedCount }}</strong> {{ t('config.diff_changed_suffix') }}</span>
        <span v-if="validateState === 'checking'" class="ui-badge accent">
          <RefreshCw :size="11" class="spin" />
          {{ t('config.diff_validating') }}
        </span>
        <span v-else-if="validateState === 'valid'" class="ui-badge ok">
          <CheckCircle2 :size="11" />
          {{ t('config.diff_valid_ok') }}
        </span>
        <span v-else-if="validateState === 'invalid'" class="ui-badge err" :title="validateMessage">
          <AlertCircle :size="11" />
          {{ t('config.diff_valid_err', { error: (validateMessage || '').slice(0, 60) }) }}
        </span>
      </div>
      <div class="diff-body mono">
        <div
          v-for="(line, idx) in diffLines"
          :key="idx"
          class="diff-line"
          :class="'diff-' + line.type"
        >
          <span class="diff-gutter">{{ line.type === 'add' ? '+' : (line.type === 'del' ? '-' : ' ') }}</span>
          <span class="diff-text">{{ line.text || ' ' }}</span>
        </div>
      </div>
      <div class="diff-modal-footer">
        <button class="ui-btn" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button class="ui-btn primary" :disabled="saving || validateState === 'checking' || validateState === 'invalid'" @click="emit('confirm-save')">
          <Save :size="14" />
          <span>{{ confirmLabel || (reloadAfterSave && safeApply ? t('config.diff_confirm_safe') : t('config.diff_confirm_save')) }}</span>
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.diff-modal-backdrop {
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
.diff-modal-card {
  width: 92%;
  max-width: 820px;
  max-height: 84vh;
  display: flex;
  flex-direction: column;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  overflow: hidden;
  box-shadow: var(--shadow-pop);
}
.diff-modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px var(--sp-4);
  border-bottom: 1px solid var(--border);
}
.diff-header-title {
  display: flex;
  align-items: center;
  gap: 8px;
}
.diff-header-title h3 {
  margin: 0;
  font-size: var(--fs-lg);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}
.text-sky {
  color: var(--accent);
}
.diff-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: var(--ctrl-h);
  height: var(--ctrl-h);
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: transparent;
  color: var(--text-3);
  cursor: pointer;
}
.diff-icon-btn:hover {
  color: var(--text-1);
  border-color: var(--border-strong);
}
.diff-summary-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: var(--sp-2);
  padding: 8px var(--sp-4);
  font-size: var(--fs-sm);
  color: var(--text-3);
  border-bottom: 1px solid var(--border);
  background: var(--bg-inset);
}
.diff-body {
  flex: 1;
  overflow: auto;
  padding: 8px 0;
  font-size: var(--fs-sm);
  line-height: 1.55;
  background: var(--bg-code);
}
.diff-line {
  display: flex;
  padding: 0 14px;
  white-space: pre-wrap;
  word-break: break-all;
}
.diff-line.diff-add {
  background: var(--ok-soft);
  color: var(--ok);
}
.diff-line.diff-del {
  background: var(--err-soft);
  color: var(--err);
}
.diff-line.diff-same {
  color: var(--text-3);
}
.diff-gutter {
  width: 20px;
  flex-shrink: 0;
  user-select: none;
  font-weight: var(--fw-semibold);
}
.diff-modal-footer {
  display: flex;
  justify-content: flex-end;
  gap: var(--sp-2);
  padding: 10px var(--sp-4);
  border-top: 1px solid var(--border);
}
.mono {
  font-family: var(--font-mono);
}
</style>
