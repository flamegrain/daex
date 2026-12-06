<script setup lang="ts">
import {
  Files,
  Plus,
  Upload,
  CheckSquare,
  Trash2,
  Archive,
  FileCode,
  CheckCircle2,
  AlertTriangle,
  Edit2,
  Check,
  Download,
  Copy,
  Share2,
  Sliders
} from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { localizeProfileNote } from '../../utils/i18nFormat'
import { formatDate, type ConfigProfile } from './types'

const props = defineProps<{
  profiles: ConfigProfile[]
  selectedNames: string[]
  isAllSelected: boolean
  isIndeterminate: boolean
  importingProfile: boolean
  batchDeleting: boolean
  activatingConfig: boolean
}>()

const emit = defineEmits<{
  (e: 'update:selectedNames', val: string[]): void
  (e: 'create'): void
  (e: 'open-import'): void
  (e: 'open-export'): void
  (e: 'open-advanced'): void
  (e: 'toggle-select-all'): void
  (e: 'batch-delete'): void
  (e: 'open-backup'): void
  (e: 'edit', name: string): void
  (e: 'activate', name: string): void
  (e: 'download', name: string): void
  (e: 'copy-modal', name: string): void
  (e: 'quick-clone', name: string): void
  (e: 'delete', name: string): void
  (e: 'open-error', profile: ConfigProfile): void
}>()

function toggleItem(name: string, checked: boolean) {
  const next = new Set(props.selectedNames)
  if (checked) next.add(name)
  else next.delete(name)
  emit('update:selectedNames', Array.from(next))
}
</script>

<template>
  <div class="profiles-list-view">
    <header class="profiles-header">
      <div class="header-left">
        <div class="header-icon-wrap">
          <Files :size="24" class="text-primary" />
        </div>
        <div>
          <h2 class="profiles-title">{{ t('config.profiles_title') }}</h2>
          <p class="profiles-subtitle">{{ t('config.profiles_subtitle') }}</p>
        </div>
      </div>
      <div class="header-actions">
        <button class="btn btn-primary" @click="$emit('create')">
          <Plus :size="15" />
          <span>{{ t('config.btn_new_profile') }}</span>
        </button>
        <button
          class="btn btn-secondary"
          @click="$emit('open-import')"
          :disabled="importingProfile"
          :title="t('config.btn_import_convert_tip')"
        >
          <Upload :size="15" />
          <span>{{ t('config.btn_import_convert') }}</span>
        </button>
        <button
          class="btn btn-secondary"
          @click="$emit('open-export')"
          :title="t('cfg_export.title')"
        >
          <Share2 :size="15" />
          <span>{{ t('cfg_export.btn_open') }}</span>
        </button>
        <button
          class="btn btn-secondary"
          @click="$emit('open-advanced')"
          :title="t('adv_cfg.title')"
        >
          <Sliders :size="15" />
          <span>{{ t('adv_cfg.btn_open') }}</span>
        </button>
        <button
          class="btn btn-secondary"
          @click="$emit('toggle-select-all')"
          :title="isAllSelected ? t('config.btn_deselect_all') : t('config.btn_select_all')"
        >
          <CheckSquare :size="15" />
          <span>{{ isAllSelected ? t('config.btn_deselect_all') : t('config.btn_select_all') }}</span>
        </button>
        <button
          class="btn btn-secondary danger"
          :disabled="selectedNames.length === 0 || batchDeleting"
          @click="$emit('batch-delete')"
          :title="t('config.btn_batch_delete')"
        >
          <Trash2 :size="15" />
          <span>{{ selectedNames.length > 0 ? `${t('config.btn_batch_delete')} (${selectedNames.length})` : t('config.btn_batch_delete') }}</span>
        </button>
        <button class="btn btn-secondary" @click="$emit('open-backup')" :title="t('config.backup_btn')">
          <Archive :size="15" />
          <span>{{ t('config.backup_btn') }}</span>
        </button>
      </div>
    </header>

    <div class="profiles-table-container ui-desktop-table">
      <table class="profiles-table">
        <thead>
          <tr>
            <th style="width: 44px; text-align: center">
              <input
                type="checkbox"
                :checked="isAllSelected"
                :indeterminate="isIndeterminate"
                @change="$emit('toggle-select-all')"
                :title="t('config.btn_select_all')"
              />
            </th>
            <th style="width: 140px; min-width: 130px; white-space: nowrap">{{ t('config.col_profile_name') }}</th>
            <th style="min-width: 180px">{{ t('config.col_profile_note') }}</th>
            <th style="width: 120px; min-width: 110px; white-space: nowrap">{{ t('config.col_profile_rules') }}</th>
            <th style="width: 145px; min-width: 135px; white-space: nowrap">{{ t('config.col_profile_nodes') }}</th>
            <th style="width: 155px; min-width: 140px; white-space: nowrap">{{ t('config.col_profile_mod') }}</th>
            <th style="width: 125px; min-width: 115px; white-space: nowrap">{{ t('config.col_profile_status') }}</th>
            <th style="width: 290px; min-width: 290px; text-align: right; white-space: nowrap">{{ t('config.col_profile_action') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="p in profiles"
            :key="p.name"
            :class="{ 'row-active': p.isActive, 'row-selected': selectedNames.includes(p.name) }"
            @dblclick="$emit('edit', p.name)"
          >
            <td class="checkbox-col" @click.stop style="text-align: center; width: 44px">
              <input
                type="checkbox"
                :checked="selectedNames.includes(p.name)"
                :disabled="p.isActive"
                :title="p.isActive ? t('config.cannot_delete_active') : ''"
                @change="toggleItem(p.name, ($event.target as HTMLInputElement).checked)"
              />
            </td>
            <td class="profile-name-cell">
              <div class="profile-name-wrap" :title="p.name">
                <FileCode :size="15" class="text-info flex-shrink-0" />
                <span class="profile-filename font-bold">{{ p.name }}</span>
              </div>
            </td>
            <td class="profile-note-cell">
              <span class="profile-note-text text-muted">{{ localizeProfileNote(p.note) || '-' }}</span>
            </td>
            <td>
              <span class="badge-count">{{ t('config.profile_rules_count', { count: p.rulesCount || 0 }) }}</span>
            </td>
            <td>
              <span class="badge-count">{{ t('config.profile_nodes_count', { count: p.nodesCount || 0 }) }}</span>
            </td>
            <td class="text-muted text-xs mono">
              {{ formatDate(p.modTime) }}
            </td>
            <td>
              <span v-if="p.isActive" class="badge-active-prominent">
                <CheckCircle2 :size="13" />
                <span>{{ t('config.status_active') }}</span>
              </span>
              <span
                v-else-if="p.isValid === false"
                class="badge-invalid-clickable"
                @click.stop="$emit('open-error', p)"
                :title="p.errorMsg || t('config.status_invalid')"
              >
                <AlertTriangle :size="13" />
                <span>{{ t('config.status_invalid') }}</span>
              </span>
              <span v-else class="badge-inactive">
                {{ t('config.status_inactive') }}
              </span>
            </td>
            <td style="text-align: right" class="profile-action-cell">
              <button
                class="btn btn-primary btn-sm btn-edit-profile"
                @click="$emit('edit', p.name)"
                :title="t('config.action_edit')"
              >
                <Edit2 :size="13" />
                <span>{{ t('config.action_edit') }}</span>
              </button>
              <button
                v-if="!p.isActive"
                class="btn btn-secondary btn-sm btn-activate-profile"
                :disabled="activatingConfig"
                @click="$emit('activate', p.name)"
                :title="t('config.action_activate')"
              >
                <Check :size="13" />
                <span>{{ t('config.action_activate') }}</span>
              </button>
              <button
                class="btn-icon-subtle"
                @click="$emit('download', p.name)"
                :title="t('config.btn_download_profile')"
              >
                <Download :size="13" />
              </button>
              <button
                class="btn-icon-subtle"
                @click="$emit('copy-modal', p.name)"
                :title="t('common.copy')"
              >
                <Copy :size="13" />
              </button>
              <button
                v-if="!p.isActive"
                class="btn-icon-subtle danger"
                @click="$emit('delete', p.name)"
                :title="t('common.delete')"
              >
                <Trash2 :size="13" />
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Mobile Card View (<= 640px) -->
    <div class="ui-mobile-cards">
      <div
        v-for="p in profiles"
        :key="'m-' + p.name"
        class="ui-mcard"
        :class="{ active: p.isActive }"
      >
        <div class="ui-mcard-row">
          <div class="ui-mcard-title">
            <input
              type="checkbox"
              :checked="selectedNames.includes(p.name)"
              :disabled="p.isActive"
              @click.stop
              @change="toggleItem(p.name, ($event.target as HTMLInputElement).checked)"
            />
            <FileCode :size="14" class="text-info flex-shrink-0" />
            <span class="truncate">{{ p.name }}</span>
          </div>
          <span v-if="p.isActive" class="ui-badge ok">{{ t('config.status_active') }}</span>
          <span
            v-else-if="p.isValid === false"
            class="ui-badge err"
            @click.stop="$emit('open-error', p)"
          >{{ t('config.status_invalid') }}</span>
          <span v-else class="ui-badge">{{ t('config.status_inactive') }}</span>
        </div>
        <div class="ui-mcard-meta">
          <span v-if="p.note">{{ localizeProfileNote(p.note) }}</span>
          <span class="ui-badge">{{ t('config.profile_rules_count', { count: p.rulesCount || 0 }) }}</span>
          <span class="ui-badge">{{ t('config.profile_nodes_count', { count: p.nodesCount || 0 }) }}</span>
          <span class="mono">{{ formatDate(p.modTime) }}</span>
        </div>
        <div class="ui-mcard-actions">
          <button class="ui-btn primary sm" @click="$emit('edit', p.name)">
            <Edit2 :size="12" />
            <span>{{ t('config.action_edit') }}</span>
          </button>
          <button
            v-if="!p.isActive"
            class="ui-btn sm"
            :disabled="activatingConfig"
            @click="$emit('activate', p.name)"
          >
            <Check :size="12" />
            <span>{{ t('config.action_activate') }}</span>
          </button>
          <button class="ui-btn sm" @click="$emit('quick-clone', p.name)" :title="t('config.btn_clone_quick')">
            <Copy :size="12" />
            <span>{{ t('config.btn_clone_quick') }}</span>
          </button>
          <button class="ui-btn icon sm" @click="$emit('download', p.name)" :title="t('config.btn_download_profile')">
            <Download :size="12" />
          </button>
          <button
            v-if="!p.isActive"
            class="ui-btn icon sm danger"
            @click="$emit('delete', p.name)"
            :title="t('common.delete')"
          >
            <Trash2 :size="12" />
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
