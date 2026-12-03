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
  <div v-if="visible" class="backup-modal-backdrop" @click.self="emit('close')">
    <div class="backup-modal-card">
      <div class="backup-modal-header">
        <h3><Archive :size="18" /> {{ t('config.backup_modal_title') }}</h3>
        <button class="close-btn" @click="emit('close')">&times;</button>
      </div>
      <div class="backup-modal-body">
        <div class="create-backup-bar">
          <input
            type="text"
            v-model="label"
            :placeholder="t('config.backup_label_ph')"
            @keydown.enter="handleCreate"
          />
          <button class="btn-create" @click="handleCreate">{{ t('config.create_backup_btn') }}</button>
        </div>

        <div class="backup-list-box">
          <div v-if="backups.length === 0" class="empty-state">{{ t('config.no_backups') }}</div>
          <table v-else class="backup-table">
            <thead>
              <tr>
                <th>{{ t('config.backup_col_name') }}</th>
                <th>{{ t('config.backup_col_time') }}</th>
                <th>{{ t('config.backup_col_size') }}</th>
                <th style="text-align: right">{{ t('common.action') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="b in backups" :key="b.name">
                <td class="name-cell">{{ b.name }}</td>
                <td>{{ formatDate(b.modTime) }}</td>
                <td>{{ formatBytes(b.size) }}</td>
                <td class="action-cell">
                  <button class="btn-icon" :title="t('backup.diff_btn')" @click="emit('diff', b.name)">
                    <Eye :size="14" />
                  </button>
                  <a :href="`/api/backups/${encodeURIComponent(b.name)}/download`" target="_blank" class="btn-icon" :title="t('common.download')">
                    <Download :size="14" />
                  </a>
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
.backup-modal-backdrop {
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
.backup-modal-card {
  width: 92%;
  max-width: 680px;
  background: var(--bg-card, #0f172a);
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 14px;
  overflow: hidden;
  box-shadow: 0 24px 64px rgba(0, 0, 0, 0.45);
}
.backup-modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 18px;
  border-bottom: 1px solid var(--border-color, #1e293b);
}
.backup-modal-header h3 {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
}
.close-btn {
  background: transparent;
  border: none;
  color: var(--text-muted, #94a3b8);
  font-size: 22px;
  line-height: 1;
  cursor: pointer;
}
.backup-modal-body {
  padding: 16px 18px 20px;
}
.create-backup-bar {
  display: flex;
  gap: 8px;
}
.create-backup-bar input {
  flex: 1;
  padding: 8px 12px;
  border-radius: 8px;
  border: 1px solid var(--border-color, #334155);
  background: var(--bg-main, #090d16);
  color: var(--text-main, #f8fafc);
  font-size: 13px;
}
.btn-create {
  padding: 8px 14px;
  border-radius: 8px;
  border: none;
  background: linear-gradient(135deg, #0ea5e9, #2563eb);
  color: #fff;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}
.backup-list-box {
  max-height: 400px;
  overflow-y: auto;
  margin-top: 12px;
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 8px;
}
.empty-state {
  padding: 28px;
  text-align: center;
  color: var(--text-muted, #94a3b8);
  font-size: 13px;
}
.backup-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12.5px;
}
.backup-table th,
.backup-table td {
  padding: 9px 12px;
  text-align: left;
  border-bottom: 1px solid var(--border-color, #1e293b);
}
.backup-table th {
  font-weight: 600;
  color: var(--text-muted, #94a3b8);
  background: rgba(15, 23, 42, 0.5);
}
.name-cell {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  color: var(--text-main, #e2e8f0);
}
.action-cell {
  display: flex;
  justify-content: flex-end;
  gap: 6px;
}
.btn-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border-radius: 6px;
  border: 1px solid var(--border-color, #334155);
  background: transparent;
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  text-decoration: none;
}
.btn-icon:hover {
  color: #38bdf8;
  border-color: #38bdf8;
}
.btn-icon.restore:hover {
  color: #34d399;
  border-color: #34d399;
}
.btn-icon.delete:hover {
  color: #f87171;
  border-color: #f87171;
}
</style>
