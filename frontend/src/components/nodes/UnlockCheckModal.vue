<script setup lang="ts">
import { Sparkles, RefreshCw, X } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import type { UnlockCheckResponse, UnlockProbeItem } from '../../types/api'

defineProps<{
  visible: boolean
  loading: boolean
  result: UnlockCheckResponse | null
}>()

defineEmits<{
  (e: 'close'): void
  (e: 'recheck'): void
}>()

function unlockStatusLabel(status: UnlockProbeItem['status']): string {
  switch (status) {
    case 'full': return t('nodes.unlock_status_full')
    case 'originals': return t('nodes.unlock_status_originals')
    case 'unlocked': return t('nodes.unlock_status_unlocked')
    case 'blocked': return t('nodes.unlock_status_blocked')
    default: return t('nodes.unlock_status_error')
  }
}

function unlockStatusClass(status: UnlockProbeItem['status']): string {
  if (status === 'full' || status === 'unlocked') return 'ok'
  if (status === 'originals') return 'warn'
  return 'err'
}
</script>

<template>
  <div v-if="visible" class="modal-backdrop" @click.self="$emit('close')">
    <div class="simulator-modal unlock-modal">
      <div class="modal-header">
        <div class="modal-title">
          <Sparkles :size="18" class="sim-icon" />
          <h3>{{ t('nodes.unlock_modal_title') }}</h3>
        </div>
        <div class="unlock-head-actions">
          <button class="ui-btn sm primary" :disabled="loading" @click="$emit('recheck')">
            <RefreshCw :size="12" :class="{ spin: loading }" />
            <span>{{ loading ? t('nodes.unlock_probing') : t('nodes.unlock_recheck') }}</span>
          </button>
          <button class="close-btn" @click="$emit('close')">
            <X :size="18" />
          </button>
        </div>
      </div>

      <div class="modal-body">
        <div v-if="loading && !result" class="unlock-loading">
          <RefreshCw :size="20" class="spin" />
          <span>{{ t('nodes.unlock_probing') }}</span>
        </div>

        <template v-else-if="result">
          <div class="unlock-egress-bar">
            <div>
              <span class="t-muted">{{ t('nodes.unlock_egress_ip') }}: </span>
              <strong class="mono">{{ result.egressIp || '—' }}</strong>
              <span v-if="result.country" class="t-muted"> · {{ result.country }}</span>
              <span v-if="result.isp" class="t-muted"> ({{ result.isp }})</span>
            </div>
            <span class="t-caption mono">{{ result.checkedAt }}</span>
          </div>

          <div class="unlock-grid">
            <div v-for="item in result.items" :key="item.service" class="unlock-item-card">
              <div class="unlock-item-top">
                <strong class="unlock-svc-name">{{ item.name }}</strong>
                <span class="ui-badge" :class="unlockStatusClass(item.status)">
                  {{ unlockStatusLabel(item.status) }}
                </span>
              </div>
              <div class="unlock-item-meta mono">
                <span v-if="item.region" class="unlock-region-pill">{{ item.region }}</span>
                <span class="t-caption">{{ item.latencyMs > 0 ? `${item.latencyMs} ms` : '-' }}</span>
                <span v-if="item.detail" class="t-caption truncate" :title="item.detail">{{ item.detail }}</span>
              </div>
            </div>
          </div>

          <p class="unlock-note t-caption t-muted">{{ t('nodes.unlock_honest_note') }}</p>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  background: var(--bg-overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 120;
  padding: 16px;
}
.simulator-modal {
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  width: 100%;
  max-width: 640px;
  max-height: 90vh;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  box-shadow: var(--shadow-lg);
}
.modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 16px;
  border-bottom: 1px solid var(--border);
  gap: 10px;
}
.modal-title {
  display: flex;
  align-items: center;
  gap: 8px;
}
.modal-title h3 {
  margin: 0;
  font-size: var(--fs-md);
  font-weight: var(--fw-semibold);
}
.sim-icon { color: var(--accent); }
.close-btn {
  background: transparent;
  border: none;
  color: var(--text-3);
  cursor: pointer;
  display: inline-flex;
  padding: 4px;
}
.close-btn:hover { color: var(--text-1); }
.modal-body {
  padding: 16px;
  overflow-y: auto;
}
.unlock-head-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.unlock-loading {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 36px 16px;
  color: var(--text-2);
}
.unlock-egress-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding: 10px 12px;
  background: var(--bg-inset);
  border: 1px solid var(--border);
  border-radius: var(--r-md);
  margin-bottom: 12px;
  font-size: var(--fs-sm);
}
.unlock-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 10px;
}
.unlock-item-card {
  padding: 12px;
  background: var(--bg-inset);
  border: 1px solid var(--border);
  border-radius: var(--r-md);
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.unlock-item-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.unlock-svc-name {
  font-size: var(--fs-md);
  color: var(--text-1);
}
.unlock-item-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.unlock-region-pill {
  padding: 1px 6px;
  border-radius: var(--r-xs);
  background: var(--accent-soft);
  color: var(--accent);
  font-size: var(--fs-xs);
}
.unlock-note {
  margin: 12px 0 0 0;
  line-height: 1.5;
}
</style>
