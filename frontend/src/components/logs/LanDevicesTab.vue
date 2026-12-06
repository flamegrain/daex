<script setup lang="ts">
import { ref } from 'vue'
import { RefreshCw, Pencil, X } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { toast } from '../../composables/useToast'
import { apiFetch } from '../../utils/apiClient'
import type { LanDeviceItem } from '../../types/api'

defineProps<{
  devices: LanDeviceItem[]
  availableGroups: string[]
  loading: boolean
  quickRuleBusy: string
}>()

const emit = defineEmits<{
  (e: 'refresh'): void
  (e: 'set-policy', dev: LanDeviceItem, action: string): void
}>()

const aliasEditOpen = ref(false)
const aliasEditKey = ref('')
const aliasEditValue = ref('')
const aliasEditIcon = ref('laptop')
const aliasSaving = ref(false)

const deviceIconOptions = [
  { id: 'laptop', glyph: '💻' },
  { id: 'phone', glyph: '📱' },
  { id: 'tv', glyph: '📺' },
  { id: 'server', glyph: '🖥️' },
  { id: 'gamepad', glyph: '🎮' },
  { id: 'iot', glyph: '📡' }
]

function getDeviceGlyph(icon?: string): string {
  return deviceIconOptions.find(o => o.id === icon)?.glyph || '💻'
}

function openAliasEditor(dev: LanDeviceItem) {
  aliasEditKey.value = (dev.mac || dev.ip || '').trim()
  aliasEditValue.value = dev.alias || ''
  aliasEditIcon.value = dev.icon || 'laptop'
  aliasEditOpen.value = true
}

async function saveDeviceAlias() {
  if (!aliasEditKey.value) return
  aliasSaving.value = true
  try {
    const res = await apiFetch('/api/devices/aliases', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        key: aliasEditKey.value,
        alias: aliasEditValue.value.trim(),
        icon: aliasEditIcon.value
      })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      toast.success(t('logs.devices_alias_saved'))
      aliasEditOpen.value = false
      emit('refresh')
    } else {
      toast.error(data.error || t('common.save_failed'))
    }
  } catch (e: unknown) {
    const msg = e instanceof Error ? e.message : String(e)
    toast.error(t('common.request_failed', { error: msg }))
  } finally {
    aliasSaving.value = false
  }
}
</script>

<template>
  <section class="connections-audit-panel">
    <div class="audit-toolbar">
      <div style="flex: 1;"></div>
      <button class="btn btn-secondary btn-sm" :disabled="loading" @click="$emit('refresh')">
        <RefreshCw :size="13" :class="{ spin: loading }" />
        <span>{{ t('logs.devices_refresh') }}</span>
      </button>
    </div>

    <div v-if="devices.length === 0" class="audit-empty-state">
      {{ loading ? t('common.loading') : t('logs.devices_empty') }}
    </div>
    <div v-else class="audit-table-wrap">
      <table class="audit-table">
        <thead>
          <tr>
            <th style="width: 190px;">{{ t('logs.devices_col_ip') }}</th>
            <th style="width: 90px;">{{ t('logs.devices_col_conns') }}</th>
            <th style="width: 190px;">{{ t('logs.devices_col_outbounds') }}</th>
            <th>{{ t('logs.devices_col_domains') }}</th>
            <th style="width: 190px; text-align: right;">{{ t('logs.devices_col_quick') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="dev in devices" :key="dev.ip">
            <td>
              <div class="dev-name-line">
                <span v-if="dev.alias" class="dev-alias-text">
                  <span>{{ getDeviceGlyph(dev.icon) }}</span>
                  <strong>{{ dev.alias }}</strong>
                </span>
                <strong v-else class="mono">{{ dev.ip }}</strong>
                <button
                  class="dev-edit-btn"
                  :title="t('logs.devices_edit_alias')"
                  @click="openAliasEditor(dev)"
                >
                  <Pencil :size="11" />
                </button>
              </div>
              <div class="t-caption mono">
                <span v-if="dev.alias">{{ dev.ip }} · </span>
                <span v-if="dev.mac">{{ dev.mac }}</span>
                <span v-if="dev.iface"> ({{ dev.iface }})</span>
              </div>
            </td>
            <td class="mono">{{ dev.connCount }}</td>
            <td>
              <div style="display: flex; flex-wrap: wrap; gap: 4px;">
                <span
                  v-for="(cnt, out) in dev.outbounds"
                  :key="out"
                  class="audit-out-badge"
                  :class="String(out)"
                >
                  {{ out }}: {{ cnt }}
                </span>
              </div>
            </td>
            <td class="mono t-muted">
              {{ (dev.recentDomains || []).slice(0, 5).join(', ') || '-' }}
            </td>
            <td style="text-align: right;">
              <div class="dev-policy-cell">
                <span v-if="dev.boundAction" class="dev-bound-tag mono" :title="t('logs.devices_bound_hint')">
                  {{ (dev.boundBy || 'mac').toUpperCase() }}
                </span>
                <select
                  class="ui-select dev-policy-select mono"
                  :value="dev.boundAction || '__remove__'"
                  :disabled="quickRuleBusy === `dev-${dev.ip}`"
                  @change="(e) => $emit('set-policy', dev, (e.target as HTMLSelectElement).value)"
                >
                  <option value="__remove__">{{ t('logs.devices_policy_default') }}</option>
                  <option value="direct">{{ t('logs.devices_sip_direct') }} (direct)</option>
                  <option value="block">{{ t('logs.quick_block') }} (block)</option>
                  <option
                    v-for="g in availableGroups"
                    :key="g"
                    :value="g"
                  >
                    {{ g }}
                  </option>
                </select>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Device Alias Edit Modal -->
    <div v-if="aliasEditOpen" class="ui-modal-mask" @click.self="aliasEditOpen = false">
      <div class="ui-modal sm">
        <div class="ui-modal-head">
          <h3>{{ t('logs.devices_edit_alias') }}</h3>
          <button class="ui-btn icon sm ghost" @click="aliasEditOpen = false"><X :size="14" /></button>
        </div>
        <div class="ui-modal-body">
          <div class="ui-field">
            <label>{{ t('logs.devices_alias_key') }}</label>
            <input :value="aliasEditKey" class="ui-input mono" disabled />
          </div>
          <div class="ui-field">
            <label>{{ t('logs.devices_alias_name') }}</label>
            <input
              v-model="aliasEditValue"
              class="ui-input"
              :placeholder="t('logs.devices_alias_ph')"
              @keydown.enter="saveDeviceAlias"
            />
          </div>
          <div class="ui-field">
            <label>{{ t('logs.devices_alias_icon') }}</label>
            <div class="dev-icon-picker">
              <button
                v-for="opt in deviceIconOptions"
                :key="opt.id"
                type="button"
                class="dev-icon-opt"
                :class="{ active: aliasEditIcon === opt.id }"
                @click="aliasEditIcon = opt.id"
              >
                {{ opt.glyph }}
              </button>
            </div>
          </div>
        </div>
        <div class="ui-modal-foot">
          <button class="ui-btn" @click="aliasEditOpen = false">{{ t('common.cancel') }}</button>
          <button class="ui-btn primary" :disabled="aliasSaving" @click="saveDeviceAlias">
            {{ aliasSaving ? t('common.saving') : t('common.save') }}
          </button>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.connections-audit-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  padding: 16px;
  overflow: hidden;
  gap: 12px;
}
.audit-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.audit-table-wrap {
  flex: 1;
  overflow: auto;
  border: 1px solid var(--border-color);
  border-radius: 10px;
  background: var(--bg-card);
}
.audit-table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--fs-sm);
}
.audit-table th,
.audit-table td {
  padding: 6px 12px;
  height: var(--row-h);
  border-bottom: 1px solid var(--border);
  text-align: left;
  vertical-align: middle;
}
.audit-table th {
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
  color: var(--text-3);
  white-space: nowrap;
}
.audit-out-badge {
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 6px;
  border-radius: var(--radius-sm);
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
  background: var(--accent-soft);
  color: var(--accent);
  white-space: nowrap;
}
.audit-out-badge.direct,
.audit-out-badge.must_direct {
  background: var(--ok-soft);
  color: var(--ok);
}
.audit-out-badge.block {
  background: var(--err-soft);
  color: var(--err);
}
.audit-empty-state {
  padding: 40px 18px;
  text-align: center;
  color: var(--text-muted);
  font-size: var(--fs-sm);
  line-height: 1.6;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
}
.dev-name-line {
  display: flex;
  align-items: center;
  gap: 6px;
}
.dev-alias-text {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--text-1);
}
.dev-edit-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border: 1px solid transparent;
  border-radius: var(--r-sm);
  background: transparent;
  color: var(--text-3);
  cursor: pointer;
}
.dev-edit-btn:hover {
  color: var(--text-1);
  background: var(--bg-hover);
  border-color: var(--border);
}
.dev-policy-cell {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
}
.dev-bound-tag {
  font-size: var(--fs-xs);
  padding: 1px 5px;
  border-radius: var(--r-xs);
  background: var(--accent-soft);
  color: var(--accent);
}
.dev-policy-select {
  height: var(--ctrl-h-sm);
  font-size: var(--fs-xs);
  min-width: 128px;
}
.dev-icon-picker {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.dev-icon-opt {
  width: 36px;
  height: 36px;
  border-radius: var(--r-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  cursor: pointer;
  font-size: var(--fs-lg);
}
.dev-icon-opt.active {
  border-color: var(--accent);
  background: var(--accent-soft);
}
</style>
