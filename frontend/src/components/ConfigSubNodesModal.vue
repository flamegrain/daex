<script setup lang="ts">
import { ListFilter, RefreshCw, CheckSquare, Plus } from 'lucide-vue-next'
import { t } from '../composables/useSettings'
import { localizeCountry } from '../utils/i18nFormat'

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
  <div v-if="visible" class="modal-backdrop" @click.self="emit('close')">
    <div class="modal-card modal-lg">
      <div class="modal-header">
        <h3 class="flex items-center gap-2"><ListFilter :size="16" /> {{ t('config.sub_nodes_modal_title', { tag }) }}</h3>
        <button class="close-btn" @click="emit('close')">&times;</button>
      </div>
      <div class="modal-body">
        <div v-if="loading" class="ui-empty">
          <RefreshCw class="spin" :size="20" />
          <span>{{ t('config.sub_nodes_loading') }}</span>
        </div>
        <div v-else-if="nodes.length === 0" class="ui-empty">
          {{ t('config.sub_nodes_empty') }}
        </div>
        <div v-else>
          <div class="sub-nodes-toolbar">
            <span class="text-muted text-xs">{{ t('config.sub_nodes_stats', { total: nodes.length, selected: selectedCount }) }}</span>
            <button class="btn-text" @click="emit('toggle-select-all')">
              <CheckSquare :size="14" /> {{ selectAll ? t('common.deselect_all') : t('common.select_all') }}
            </button>
          </div>

          <div class="sub-nodes-table-wrap">
            <table class="ui-table">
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
                  <td @click.stop><input type="checkbox" v-model="node.selected" /></td>
                  <td><span class="proto-badge">{{ node.protocol || 'NODE' }}</span></td>
                  <td class="name">{{ node.name }}</td>
                  <td class="tech">{{ node.address }}:{{ node.port }}</td>
                  <td>{{ node.flag }} {{ localizeCountry(node.country) }}</td>
                </tr>
              </tbody>
            </table>
          </div>

          <div class="modal-actions">
            <button class="btn btn-secondary" @click="emit('close')">{{ t('common.cancel') }}</button>
            <button class="btn btn-primary" :disabled="selectedCount === 0" @click="emit('import-selected')">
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
.sub-nodes-toolbar { display: flex; align-items: center; justify-content: space-between; margin-bottom: var(--sp-2); }
.sub-nodes-table-wrap { max-height: 400px; overflow-y: auto; border: 1px solid var(--border); border-radius: var(--radius-md); }
.sub-nodes-table-wrap tbody tr { cursor: pointer; }
.sub-nodes-table-wrap tbody tr.row-selected td { background: var(--accent-soft); }
</style>
