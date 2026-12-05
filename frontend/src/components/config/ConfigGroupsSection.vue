<script setup lang="ts">
import { AlertTriangle, Plus, Layers, Edit2, Trash2 } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import ConfigErrorBanner from './ConfigErrorBanner.vue'
import type { ConfigGroupItem, ErrorLineInfo } from './types'

defineProps<{
  groups: ConfigGroupItem[]
  hasError: boolean
  errorLineInfo: ErrorLineInfo | null
  errorMessage?: string
}>()

defineEmits<{
  (e: 'add'): void
  (e: 'edit', group: ConfigGroupItem): void
  (e: 'delete', name: string): void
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
          {{ t('config.section.groups') }}
          <span v-if="hasError" class="section-error-pill">
            <AlertTriangle :size="13" /> {{ t('config.has_syntax_error') }}
          </span>
        </h3>
        <p>{{ t('config.groups_desc') }}</p>
      </div>
      <button class="btn btn-primary" @click="$emit('add')">
        <Plus :size="14" /> {{ t('config.new_group') }}
      </button>
    </div>

    <div v-if="groups.length === 0" class="empty-state-box">
      <Layers class="empty-icon" :size="36" />
      <div class="empty-text">{{ t('config.groups_empty') }}</div>
      <p class="empty-subtext">{{ t('config.groups_empty_sub') }}</p>
      <button class="btn btn-primary btn-sm" @click="$emit('add')">
        <Plus :size="13" /> {{ t('config.new_group') }}
      </button>
    </div>

    <div v-else class="cards-grid groups-cards-grid">
      <div v-for="group in groups" :key="group.name" class="item-card group-card">
        <div class="card-top">
          <span class="group-badge">GROUP</span>
          <span class="card-key" :title="group.name">{{ group.name }}</span>
          <div class="card-actions">
            <button class="btn-icon" @click="$emit('edit', group)" :title="t('common.edit')">
              <Edit2 :size="13" />
            </button>
            <button class="btn-icon delete" @click="$emit('delete', group.name)" :title="t('common.delete')">
              <Trash2 :size="13" />
            </button>
          </div>
        </div>
        <div class="card-info group-card-info">
          <div class="group-meta-row">
            <span class="meta-label">{{ t('config.field.group_policy') }}</span>
            <span class="val code-tag">{{ group.policy || 'min_moving_avg' }}</span>
          </div>
          <div class="group-filter-box">
            <span class="meta-label">{{ t('nodes.group.filters') }}</span>
            <div v-if="group.filters && group.filters.length > 0" class="chips-wrap">
              <span v-for="(f, i) in group.filters" :key="i" class="filter-chip" :title="f">
                {{ f }}
              </span>
            </div>
            <div v-else class="chips-wrap">
              <span class="filter-chip empty-chip">全部可用节点 (无过滤限制)</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
