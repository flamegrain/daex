<script setup lang="ts">
import { ListFilter, RefreshCw, CheckSquare, Plus } from 'lucide-vue-next'
import { t } from '../composables/useSettings'

export interface FetchedSubNode {
  key: string
  protocol?: string
  name: string
  address: string
  port: string
  flag?: string
  country?: string
  url?: string
  selected?: boolean
}

defineProps<{
  visible: boolean
  tag: string
  loading: boolean
  nodes: FetchedSubNode[]
  selectedCount: number
  selectAll: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'toggle-select-all'): void
  (e: 'import-selected'): void
}>()
</script>

<template>
  <div v-if="visible" class="sub-modal-backdrop" @click.self="emit('close')">
    <div class="sub-modal-card">
      <div class="sub-modal-header">
        <h3><ListFilter :size="18" /> {{ t('config.sub_nodes_modal_title', { tag }) }}</h3>
        <button class="close-btn" @click="emit('close')">&times;</button>
      </div>
      <div class="sub-modal-body">
        <div v-if="loading" class="sub-loading-box">
          <RefreshCw class="spin" :size="24" />
          <span>{{ t('config.sub_nodes_loading') }}</span>
        </div>
        <div v-else-if="nodes.length === 0" class="empty-state">
          {{ t('config.sub_nodes_empty') }}
        </div>
        <div v-else class="sub-nodes-container">
          <div class="sub-nodes-toolbar">
            <div class="sub-summary">
              {{ t('config.sub_nodes_stats', { total: nodes.length, selected: selectedCount }) }}
            </div>
            <button class="btn-text" @click="emit('toggle-select-all')">
              <CheckSquare :size="14" /> {{ selectAll ? t('common.deselect_all') : t('common.select_all') }}
            </button>
          </div>

          <div class="sub-nodes-table-wrap">
            <table class="sub-nodes-table">
              <thead>
                <tr>
                  <th style="width: 38px"></th>
                  <th style="width: 80px">{{ t('common.protocol') }}</th>
                  <th>{{ t('common.node_name') }}</th>
                  <th>{{ t('common.server_address') }}</th>
                  <th style="width: 110px">{{ t('common.region') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="(node, idx) in nodes"
                  :key="idx"
                  :class="{ 'row-selected': node.selected }"
                  @click="node.selected = !node.selected"
                >
                  <td class="checkbox-col" @click.stop>
                    <input type="checkbox" v-model="node.selected" />
                  </td>
                  <td>
                    <span class="proto-badge-sm">{{ node.protocol || 'NODE' }}</span>
                  </td>
                  <td class="name-cell">
                    <span class="truncate" :title="node.name">{{ node.name }}</span>
                  </td>
                  <td class="mono address-cell">
                    {{ node.address }}:{{ node.port }}
                  </td>
                  <td>
                    <span class="country-tag">{{ node.flag }} {{ node.country }}</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>

          <div class="sub-modal-actions">
            <button class="btn secondary" @click="emit('close')">{{ t('common.cancel') }}</button>
            <button
              class="btn primary"
              :disabled="selectedCount === 0"
              @click="emit('import-selected')"
            >
              <Plus :size="14" />
              <span>{{ t('config.btn_import_selected_nodes', { count: selectedCount }) }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.sub-modal-backdrop {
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
.sub-modal-card {
  width: 94%;
  max-width: 860px;
  max-height: 85vh;
  display: flex;
  flex-direction: column;
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 14px;
  overflow: hidden;
  box-shadow: 0 24px 64px rgba(0, 0, 0, 0.45);
}
.sub-modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 18px;
  border-bottom: 1px solid var(--border-color);
}
.sub-modal-header h3 {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  font-size: var(--fs-lg);
  color: var(--text-main);
}
.close-btn {
  background: transparent;
  border: none;
  color: var(--text-muted);
  font-size: var(--fs-lg);
  cursor: pointer;
}
.sub-modal-body {
  padding: 16px 18px;
  overflow-y: auto;
}
.sub-loading-box,
.empty-state {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 36px;
  color: var(--text-muted);
  font-size: var(--fs-md);
}
.sub-nodes-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
  font-size: var(--fs-md);
  color: var(--text-muted);
}
.btn-text {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  background: transparent;
  border: none;
  color: var(--accent);
  font-size: var(--fs-sm);
  cursor: pointer;
}
.sub-nodes-table-wrap {
  max-height: 400px;
  overflow-y: auto;
  border: 1px solid var(--border-color);
  border-radius: 8px;
}
.sub-nodes-table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--fs-sm);
}
.sub-nodes-table th,
.sub-nodes-table td {
  padding: 8px 10px;
  text-align: left;
  border-bottom: 1px solid var(--border-color);
  vertical-align: middle;
}
.sub-nodes-table th {
  white-space: nowrap;
}
.sub-nodes-table tbody tr {
  cursor: pointer;
}
.sub-nodes-table tbody tr.row-selected {
  background: color-mix(in srgb, var(--accent) 10%, transparent);
}
.proto-badge-sm {
  padding: 2px 6px;
  border-radius: 5px;
  font-size: var(--fs-xs);
  font-weight: 600;
  background: color-mix(in srgb, var(--accent) 15%, transparent);
  color: var(--accent);
  white-space: nowrap;
}
.name-cell {
  font-weight: 600;
  word-break: break-word;
  white-space: normal;
  line-height: 1.4;
}
.truncate {
  display: block;
  word-break: break-word;
  white-space: normal;
  line-height: 1.4;
}
.mono {
  font-family: var(--font-mono);
}
.sub-modal-actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  margin-top: 14px;
}
.btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 7px 14px;
  border-radius: 8px;
  font-size: var(--fs-md);
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  border: 1px solid transparent;
}
.btn.secondary {
  background: transparent;
  border-color: var(--border-color);
  color: var(--text-main);
}
.btn.primary {
  background: linear-gradient(135deg, var(--accent), var(--accent));
  color: var(--text-on-accent);
}
.btn:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}
.spin {
  animation: spin 1s linear infinite;
}
@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
