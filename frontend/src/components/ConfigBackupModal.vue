<script setup lang="ts">
import { ref } from 'vue'
import { Archive, Download, RotateCcw, Trash2, Eye } from 'lucide-vue-next'
import { t } from '../composables/useSettings'

export interface ConfigBackupItem {
  name: string
  size: number
  modTime: string
}

defineProps<{
  visible: boolean
  backups: ConfigBackupItem[]
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'create', label: string): void
  (e: 'diff', name: string): void
  (e: 'restore', name: string): void
  (e: 'delete', name: string): void
}>()

const label = ref('')

function handleCreate() {
  emit('create', label.value)
  label.value = ''
}

function formatDate(iso: string) {
  if (!iso) return '-'
  return new Date(iso).toLocaleString()
}

function formatBytes(bytes: number) {
  if (!bytes || bytes <= 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i]
}
</script>

<template>
  <div v-if="visible" class="modal-backdrop" @click.self="emit('close')">
    <div class="modal-card modal-lg">
      <div class="modal-header">
        <h3 class="flex items-center gap-2"><Archive :size="16" /> {{ t('config.backup_modal_title') }}</h3>
        <button class="close-btn" @click="emit('close')">&times;</button>
      </div>
      <div class="modal-body">
        <div class="create-backup-bar">
          <input
            type="text"
            class="form-control"
            v-model="label"
            :placeholder="t('config.backup_label_ph')"
            @keydown.enter="handleCreate"
          />
          <button class="btn btn-primary" @click="handleCreate">{{ t('config.create_backup_btn') }}</button>
        </div>

        <div class="backup-list-box">
          <div v-if="backups.length === 0" class="ui-empty">{{ t('config.no_backups') }}</div>
          <table v-else class="ui-table">
            <thead>
              <tr>
                <th>{{ t('config.backup_col_name') }}</th>
                <th>{{ t('config.backup_col_time') }}</th>
                <th>{{ t('config.backup_col_size') }}</th>
                <th class="actions">{{ t('common.action') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="b in backups" :key="b.name">
                <td class="mono name">{{ b.name }}</td>
                <td>{{ formatDate(b.modTime) }}</td>
                <td>{{ formatBytes(b.size) }}</td>
                <td class="action-cell">
                  <button class="btn-icon" :title="t('backup.diff_btn')" @click="emit('diff', b.name)"><Eye :size="14" /></button>
                  <a :href="`/api/backups/${encodeURIComponent(b.name)}/download`" target="_blank" class="btn-icon" :title="t('common.download')"><Download :size="14" /></a>
                  <button class="btn-icon restore" :title="t('common.restore')" @click="emit('restore', b.name)"><RotateCcw :size="14" /></button>
                  <button class="btn-icon delete" :title="t('common.delete')" @click="emit('delete', b.name)"><Trash2 :size="14" /></button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.create-backup-bar { display: flex; gap: var(--sp-2); }
.backup-list-box { max-height: 400px; overflow-y: auto; margin-top: var(--sp-3); border: 1px solid var(--border); border-radius: var(--radius-md); }
.action-cell { display: flex; justify-content: flex-end; gap: 6px; }
.btn-icon.restore:hover { color: var(--ok); border-color: var(--ok); }
</style>
