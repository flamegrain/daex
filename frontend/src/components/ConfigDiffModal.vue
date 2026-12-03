<script setup lang="ts">
import { computed } from 'vue'
import { Eye, Save, X } from 'lucide-vue-next'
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
        <button class="diff-btn secondary" @click="emit('close')">{{ t('common.cancel') }}</button>
        <button class="diff-btn primary" :disabled="saving" @click="emit('confirm-save')">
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
  z-index: 1200;
  background: rgba(2, 6, 23, 0.72);
  backdrop-filter: blur(4px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}
.diff-modal-card {
  width: 90%;
  max-width: 820px;
  max-height: 82vh;
  display: flex;
  flex-direction: column;
  background: var(--bg-card, #0f172a);
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 14px;
  overflow: hidden;
  box-shadow: 0 24px 64px rgba(0, 0, 0, 0.48);
}
.diff-modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 18px;
  border-bottom: 1px solid var(--border-color, #1e293b);
}
.diff-header-title {
  display: flex;
  align-items: center;
  gap: 8px;
}
.diff-header-title h3 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
}
.text-sky {
  color: #38bdf8;
}
.diff-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border-radius: 7px;
  border: 1px solid var(--border-color, #334155);
  background: transparent;
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
}
.diff-icon-btn:hover {
  color: var(--text-main, #f8fafc);
  border-color: #475569;
}
.diff-summary-bar {
  padding: 10px 18px;
  font-size: 13px;
  color: var(--text-muted, #94a3b8);
  border-bottom: 1px solid var(--border-color, #1e293b);
}
.diff-body {
  flex: 1;
  overflow: auto;
  padding: 10px 0;
  font-size: 12px;
  line-height: 1.55;
  background: var(--bg-main, #090d16);
}
.diff-line {
  display: flex;
  padding: 0 14px;
  white-space: pre-wrap;
  word-break: break-all;
}
.diff-line.diff-add {
  background: rgba(16, 185, 129, 0.16);
  color: #6ee7b7;
}
.diff-line.diff-del {
  background: rgba(239, 68, 68, 0.16);
  color: #fca5a5;
}
.diff-line.diff-same {
  color: var(--text-muted, #94a3b8);
}
.diff-gutter {
  width: 20px;
  flex-shrink: 0;
  user-select: none;
  font-weight: 700;
}
.diff-modal-footer {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  padding: 12px 18px;
  border-top: 1px solid var(--border-color, #1e293b);
}
.diff-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 7px 14px;
  border-radius: 8px;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  border: 1px solid transparent;
}
.diff-btn.secondary {
  background: transparent;
  border-color: var(--border-color, #334155);
  color: var(--text-main, #e2e8f0);
}
.diff-btn.primary {
  background: linear-gradient(135deg, #0ea5e9, #2563eb);
  color: #ffffff;
}
.diff-btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
.mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}
</style>
