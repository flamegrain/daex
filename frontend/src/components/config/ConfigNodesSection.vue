<script setup lang="ts">
import { AlertTriangle, Plus, Server, Edit2, Trash2 } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import ConfigErrorBanner from './ConfigErrorBanner.vue'
import type { ConfigNodeItem, ErrorLineInfo } from './types'

defineProps<{
  nodes: ConfigNodeItem[]
  hasError: boolean
  errorLineInfo: ErrorLineInfo | null
  errorMessage?: string
}>()

defineEmits<{
  (e: 'add'): void
  (e: 'edit', node: ConfigNodeItem): void
  (e: 'delete', key: string): void
  (e: 'locate', line?: number): void
}>()
</script>

<template>
  <div class="form-section-body">
    <ConfigErrorBanner
      :show="hasError"
      :error-line-info="errorLineInfo"
      :message="errorMessage"
      @locate="$emit('locate', $event)"
    />

    <div class="section-title-bar">
      <div>
        <h3 :class="{ 'text-danger': hasError }">
          {{ t('config.section.nodes') }}
          <span v-if="hasError" class="section-error-pill">
            <AlertTriangle :size="13" /> {{ t('config.has_syntax_error') }}
          </span>
        </h3>
        <p>{{ t('config.nodes_desc') }}</p>
      </div>
      <button class="btn btn-primary" @click="$emit('add')">
        <Plus :size="14" /> {{ t('config.new_node') }}
      </button>
    </div>

    <div v-if="nodes.length === 0" class="empty-state-box">
      <Server class="empty-icon" :size="36" />
      <div class="empty-text">{{ t('config.nodes_empty') }}</div>
      <p class="empty-subtext">{{ t('config.nodes_empty_sub') }}</p>
      <button class="btn btn-primary btn-sm" @click="$emit('add')">
        <Plus :size="13" /> {{ t('config.new_node') }}
      </button>
    </div>

    <div v-else class="cards-grid">
      <div v-for="node in nodes" :key="node.key" class="item-card">
        <div class="card-top">
          <span class="proto-badge">{{ node.protocol || 'NODE' }}</span>
          <span class="card-key">{{ node.key }}</span>
          <div class="card-actions">
            <button class="btn-icon" @click="$emit('edit', node)" :title="t('common.edit')">
              <Edit2 :size="13" />
            </button>
            <button class="btn-icon delete" @click="$emit('delete', node.key)" :title="t('common.delete')">
              <Trash2 :size="13" />
            </button>
          </div>
        </div>
        <div class="card-info">
          <div class="row">
            <span class="lbl">{{ t('config.node_alias') }}:</span>
            <span class="val bold truncate" :title="node.name">{{ node.name || node.key }}</span>
          </div>
          <div class="row">
            <span class="lbl">{{ t('config.node_target') }}:</span>
            <span class="val mono truncate" :title="`${node.address}:${node.port}`">{{ node.address }}:{{ node.port }}</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
