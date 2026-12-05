<script setup lang="ts">
import { Download, Plus, ListFilter, Trash2 } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import ConfigErrorBanner from './ConfigErrorBanner.vue'
import type { ConfigSubItem, ErrorLineInfo } from './types'

defineProps<{
  subscriptions: ConfigSubItem[]
  hasError: boolean
  errorLineInfo: ErrorLineInfo | null
  errorMessage?: string
}>()

defineEmits<{
  (e: 'add'): void
  (e: 'fetch', sub: ConfigSubItem): void
  (e: 'delete', tag: string): void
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
        <h3>{{ t('config.section.subscriptions') }}</h3>
        <p>{{ t('config.sub_desc') }}</p>
      </div>
      <button class="btn btn-primary" @click="$emit('add')">
        <Plus :size="14" /> {{ t('config.new_sub') }}
      </button>
    </div>

    <div v-if="subscriptions.length === 0" class="empty-state-box">
      <Download class="empty-icon" :size="36" />
      <div class="empty-text">{{ t('config.sub_empty') }}</div>
      <p class="empty-subtext">{{ t('config.sub_empty_desc') }}</p>
      <button class="btn btn-primary btn-sm" @click="$emit('add')">
        <Plus :size="13" /> {{ t('config.new_sub') }}
      </button>
    </div>

    <div v-else class="cards-grid">
      <div v-for="sub in subscriptions" :key="sub.tag" class="item-card">
        <div class="card-top">
          <span class="sub-badge">Sub</span>
          <span class="card-key">{{ sub.tag }}</span>
          <div class="card-actions">
            <button class="btn-sub-fetch" @click="$emit('fetch', sub)" :title="t('config.btn_fetch_nodes_tip')">
              <ListFilter :size="13" /> {{ t('config.btn_fetch_nodes') }}
            </button>
            <button class="btn-icon delete" @click="$emit('delete', sub.tag)" :title="t('common.delete')">
              <Trash2 :size="13" />
            </button>
          </div>
        </div>
        <div class="card-info">
          <div class="row">
            <span class="lbl">URL:</span>
            <span class="val mono truncate" :title="sub.url">{{ sub.url }}</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
