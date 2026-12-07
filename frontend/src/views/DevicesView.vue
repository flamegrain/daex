<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import {
  Monitor,
  RefreshCw,
  Plus,
  Search,
  Clock,
  Trash2,
  Edit3,
  Check,
  X,
  Zap,
  ShieldAlert,
  ShieldCheck,
  ShieldOff,
  RotateCcw,
  Scissors
} from 'lucide-vue-next'
import { t } from '../composables/useSettings'
import { apiFetch } from '../utils/apiClient'
import { pushToast, askConfirm } from '../composables/useToast'

interface DevicePolicyView {
  key: string
  keyType: 'mac' | 'ip'
  ip: string
  mac?: string
  iface?: string
  alias?: string
  icon?: string
  policy: string
  managed: boolean
  expiresAt?: number
  remainingSec?: number
  conns: number
  activeConns: number
  txBytes: number
  rxBytes: number
  totalBytes: number
  topDomains?: string[]
  lastSeen?: string
  online: boolean
  killSwitchProtected?: boolean
  killSwitchTripped?: boolean
}

const iconChoices = [
  { id: 'laptop', glyph: '💻' },
  { id: 'phone', glyph: '📱' },
  { id: 'tv', glyph: '📺' },
  { id: 'server', glyph: '🖥️' },
  { id: 'gamepad', glyph: '🎮' },
  { id: 'iot', glyph: '🔌' }
]

function iconGlyph(id?: string): string {
  return iconChoices.find(c => c.id === id)?.glyph || '💻'
}

function fmtBytes(b: number): string {
  if (!b || b <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let val = b
  let i = 0
  while (val >= 1024 && i < units.length - 1) {
    val /= 1024
    i++
  }
  return `${val >= 100 ? val.toFixed(0) : val.toFixed(1)} ${units[i]}`
}

function formatRemaining(sec?: number): string {
  if (!sec || sec <= 0) return ''
  return `${Math.ceil(sec / 60)}m`
}

const loading = ref(false)
const savingKey = ref('')
const killingKey = ref('')
const enablingAcct = ref(false)
const devices = ref<DevicePolicyView[]>([])
const groups = ref<string[]>([])
const canKill = ref(false)
const acctEnabled = ref(true)
const summary = ref({ total: 0, online: 0, customPolicy: 0, tempDirect: 0, blocked: 0 })
const killSwitchInfo = ref<{ tripped: boolean; reason: string; trippedAt: string; mode: string; protectedCount: number }>({
  tripped: false,
  reason: '',
  trippedAt: '',
  mode: 'alert_only',
  protectedCount: 0
})
const restoringKS = ref(false)

const filterTab = ref<'all' | 'custom' | 'online' | 'blocked'>('all')
const searchText = ref('')
const showAddForm = ref(false)

// Manual add device form
const addKey = ref('')
const addAlias = ref('')
const addIcon = ref('laptop')
const addPolicy = ref('must_direct')

// Inline alias/icon editing
const editingKey = ref('')
const editAliasVal = ref('')
const editIconVal = ref('laptop')

const policyOptions = computed(() => [
  { value: 'default', label: t('devpol.policy_default') },
  { value: 'must_direct', label: t('devpol.policy_must_direct') },
  { value: 'direct', label: t('devpol.policy_direct') },
  { value: 'block', label: t('devpol.policy_block') },
  ...groups.value.map(g => ({ value: g, label: `${t('devpol.policy_group')}: ${g}` }))
])

const filteredDevices = computed(() => {
  let list = devices.value
  if (filterTab.value === 'custom') list = list.filter(d => d.policy !== 'default')
  else if (filterTab.value === 'online') list = list.filter(d => d.online)
  else if (filterTab.value === 'blocked') list = list.filter(d => d.policy === 'block')

  const q = searchText.value.trim().toLowerCase()
  if (!q) return list
  return list.filter(d =>
    d.key.toLowerCase().includes(q) ||
    (d.ip || '').toLowerCase().includes(q) ||
    (d.mac || '').toLowerCase().includes(q) ||
    (d.alias || '').toLowerCase().includes(q) ||
    (d.policy || '').toLowerCase().includes(q) ||
    (d.topDomains || []).some(dom => dom.toLowerCase().includes(q))
  )
})

function notifyDevicesSync() {
  window.dispatchEvent(new Event('daex-devices-updated'))
}

async function fetchDevices() {
  loading.value = true
  try {
    const res = await apiFetch('/api/devices/policies')
    const data = await res.json()
    if (res.ok && data.ok) {
      devices.value = data.devices || []
      groups.value = data.groups || []
      canKill.value = Boolean(data.canKill)
      acctEnabled.value = Boolean(data.acctEnabled)
      if (data.summary) summary.value = data.summary
      if (data.killSwitch) killSwitchInfo.value = data.killSwitch
    }
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    loading.value = false
  }
}

async function applyPolicy(
  dev: { key: string; alias?: string; icon?: string },
  policy: string,
  ttlMinutes = 0
) {
  savingKey.value = dev.key
  try {
    const res = await apiFetch('/api/devices/policies', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        key: dev.key,
        policy,
        alias: dev.alias || '',
        icon: dev.icon || '',
        ttlMinutes
      })
    })
    const data = await res.json()
    if (!res.ok) {
      pushToast('error', data.error || `HTTP ${res.status}`)
      return
    }
    pushToast('success', t('devpol.saved_toast'))
    notifyDevicesSync()
    await fetchDevices()
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    savingKey.value = ''
  }
}

async function addManualDevice() {
  const k = addKey.value.trim()
  if (!k) return
  await applyPolicy(
    { key: k, alias: addAlias.value.trim(), icon: addIcon.value },
    addPolicy.value,
    0
  )
  addKey.value = ''
  addAlias.value = ''
  showAddForm.value = false
}

function startEditMeta(dev: DevicePolicyView) {
  editingKey.value = dev.key
  editAliasVal.value = dev.alias || ''
  editIconVal.value = dev.icon || 'laptop'
}

async function saveEditMeta(dev: DevicePolicyView) {
  savingKey.value = dev.key
  try {
    const res = await apiFetch('/api/devices/aliases', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        key: dev.key,
        alias: editAliasVal.value.trim(),
        icon: editIconVal.value
      })
    })
    if (!res.ok) {
      const data = await res.json().catch(() => ({}))
      pushToast('error', data.error || `HTTP ${res.status}`)
      return
    }
    editingKey.value = ''
    pushToast('success', t('devices.meta_saved'))
    notifyDevicesSync()
    await fetchDevices()
  } finally {
    savingKey.value = ''
  }
}

async function killDeviceConns(dev: DevicePolicyView) {
  if (!dev.ip) return
  killingKey.value = dev.key
  try {
    const res = await apiFetch('/api/conntrack/kill', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ srcIp: dev.ip, allForSrc: true })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      pushToast('success', t('conntrack.killed_dev_toast').replace('{ip}', dev.ip))
      await fetchDevices()
    } else {
      pushToast('error', data.error || `HTTP ${res.status}`)
    }
  } finally {
    killingKey.value = ''
  }
}

async function deleteSavedDevice(dev: DevicePolicyView) {
  const confirmed = await askConfirm(
    t('devices.delete_confirm').replace('{name}', dev.alias || dev.ip || dev.key)
  )
  if (!confirmed) return
  savingKey.value = dev.key
  try {
    const res = await apiFetch(`/api/devices/${encodeURIComponent(dev.key)}`, { method: 'DELETE' })
    const data = await res.json()
    if (res.ok && data.ok) {
      pushToast('success', t('devices.deleted_toast'))
      notifyDevicesSync()
      await fetchDevices()
    } else {
      pushToast('error', data.error || `HTTP ${res.status}`)
    }
  } finally {
    savingKey.value = ''
  }
}

async function toggleKillSwitchProtect(dev: DevicePolicyView) {
  savingKey.value = dev.key
  try {
    const next = !dev.killSwitchProtected
    const res = await apiFetch('/api/devices/policies', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ key: dev.key, killSwitchProtected: next })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      dev.killSwitchProtected = next
      pushToast('success', next ? t('devices.ks_protect_on') : t('devices.ks_protect_off'))
      notifyDevicesSync()
    } else {
      pushToast('error', data.error || `HTTP ${res.status}`)
    }
  } finally {
    savingKey.value = ''
  }
}

async function restoreKillSwitchFromDevices() {
  restoringKS.value = true
  try {
    const res = await apiFetch('/api/guard/monitor/restore', { method: 'POST' })
    const data = await res.json()
    if (res.ok && data.ok) {
      pushToast('success', t('guard.ks_restored_toast'))
      notifyDevicesSync()
      await fetchDevices()
    } else {
      pushToast('error', data.error || `HTTP ${res.status}`)
    }
  } finally {
    restoringKS.value = false
  }
}

async function enableAcct() {
  enablingAcct.value = true
  try {
    const res = await apiFetch('/api/system/kernel-doctor/fix', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ fixId: 'enable_conntrack_acct' })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      pushToast('success', t('conntrack.acct_enabled_toast'))
      await fetchDevices()
    } else {
      pushToast('error', data.error || `HTTP ${res.status}`)
    }
  } finally {
    enablingAcct.value = false
  }
}

function onExternalSync() {
  void fetchDevices()
}

let timer: ReturnType<typeof setInterval> | null = null

onMounted(() => {
  void fetchDevices()
  window.addEventListener('daex-devices-updated', onExternalSync)
  timer = setInterval(() => {
    if (document.visibilityState === 'visible' && !editingKey.value) {
      void fetchDevices()
    }
  }, 15000)
})

onUnmounted(() => {
  window.removeEventListener('daex-devices-updated', onExternalSync)
  if (timer) clearInterval(timer)
})
</script>

<template>
  <div class="ui-page">
    <!-- Compact Top Bar -->
    <header class="ui-header dev-header">
      <div class="ui-header-title">
        <h1>{{ t('devices.page_title') }}</h1>
        <span class="ui-header-meta">{{ t('devices.page_subtitle') }}</span>
      </div>
      <div class="ui-header-actions">
        <button class="ui-btn primary sm" @click="showAddForm = !showAddForm">
          <Plus :size="13" />
          <span>{{ t('devices.btn_add_device') }}</span>
        </button>
        <button class="ui-btn sm" :disabled="loading" @click="fetchDevices">
          <RefreshCw :size="13" :class="{ spin: loading }" />
          <span>{{ t('common.refresh') }}</span>
        </button>
      </div>
    </header>

    <div class="ui-body">
      <!-- Active Strict Kill-Switch Alert Banner -->
      <div v-if="killSwitchInfo.tripped" class="ui-alert err dev-ks-banner">
        <ShieldOff :size="15" />
        <div style="flex: 1;">
          <strong>{{ t('guard.ks_active_title') }}</strong>
          <div class="t-small">{{ killSwitchInfo.reason }}</div>
        </div>
        <button class="ui-btn primary sm" :disabled="restoringKS" @click="restoreKillSwitchFromDevices">
          <RotateCcw :size="13" />
          <span>{{ t('guard.btn_ks_restore') }}</span>
        </button>
      </div>

      <!-- 4-Column V4 Stat Strip -->
      <section class="ui-stats dev-stats">
        <div class="ui-stat">
          <div class="ui-stat-label">{{ t('devices.stat_online') }}</div>
          <div class="ui-stat-value">
            <span class="t-ok">{{ summary.online }}</span>
            <span class="t-muted">/ {{ summary.total }}</span>
          </div>
          <div class="ui-stat-sub">{{ t('devices.stat_online_sub') }}</div>
        </div>
        <div class="ui-stat">
          <div class="ui-stat-label">{{ t('devices.stat_custom') }}</div>
          <div class="ui-stat-value">{{ summary.customPolicy }}</div>
          <div class="ui-stat-sub">{{ t('devices.stat_custom_sub') }}</div>
        </div>
        <div class="ui-stat">
          <div class="ui-stat-label">{{ t('devices.stat_temp') }}</div>
          <div class="ui-stat-value" :class="{ 't-warn': summary.tempDirect > 0 }">{{ summary.tempDirect }}</div>
          <div class="ui-stat-sub">{{ t('devices.stat_temp_sub') }}</div>
        </div>
        <div class="ui-stat">
          <div class="ui-stat-label">{{ t('devices.stat_blocked') }}</div>
          <div class="ui-stat-value" :class="{ 't-err': summary.blocked > 0 }">{{ summary.blocked }}</div>
          <div class="ui-stat-sub">{{ t('devices.stat_blocked_sub') }}</div>
        </div>
      </section>

      <!-- Optional Conntrack Byte Accounting Hint -->
      <div v-if="!acctEnabled" class="ui-alert warn dev-banner">
        <ShieldAlert :size="14" />
        <span>{{ t('conntrack.acct_disabled_hint') }}</span>
        <button class="ui-btn sm primary" :disabled="enablingAcct" @click="enableAcct">
          <Zap :size="12" />
          <span>{{ t('conntrack.enable_acct_btn') }}</span>
        </button>
      </div>

      <!-- Manual Add Device Form -->
      <section v-if="showAddForm" class="ui-panel">
        <div class="ui-panel-head">
          <h3><Plus :size="14" /> {{ t('devices.add_panel_title') }}</h3>
          <div class="ui-panel-tools">
            <button class="ui-btn icon sm ghost" @click="showAddForm = false">
              <X :size="13" />
            </button>
          </div>
        </div>
        <div class="ui-panel-body">
          <form class="dev-add-grid" @submit.prevent="addManualDevice">
            <input v-model="addKey" class="ui-input mono" :placeholder="t('devpol.manual_key_ph')" />
            <input v-model="addAlias" class="ui-input" :placeholder="t('devpol.manual_alias_ph')" />
            <select v-model="addIcon" class="ui-select">
              <option v-for="ic in iconChoices" :key="ic.id" :value="ic.id">
                {{ ic.glyph }} {{ ic.id }}
              </option>
            </select>
            <select v-model="addPolicy" class="ui-select">
              <option v-for="opt in policyOptions" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </option>
            </select>
            <button type="submit" class="ui-btn primary" :disabled="!addKey.trim() || !!savingKey">
              <Check :size="13" />
              <span>{{ t('devpol.add_btn') }}</span>
            </button>
          </form>
        </div>
      </section>

      <!-- Main Device List Panel -->
      <section class="ui-panel">
        <div class="ui-panel-head dev-list-head">
          <div class="ui-seg">
            <button :class="{ active: filterTab === 'all' }" @click="filterTab = 'all'">
              {{ t('devices.filter_all') }}
              <span class="ui-count">{{ summary.total }}</span>
            </button>
            <button :class="{ active: filterTab === 'custom' }" @click="filterTab = 'custom'">
              {{ t('devices.filter_custom') }}
              <span class="ui-count">{{ summary.customPolicy }}</span>
            </button>
            <button :class="{ active: filterTab === 'online' }" @click="filterTab = 'online'">
              {{ t('devices.filter_online') }}
              <span class="ui-count">{{ summary.online }}</span>
            </button>
            <button :class="{ active: filterTab === 'blocked' }" @click="filterTab = 'blocked'">
              {{ t('devices.filter_blocked') }}
              <span class="ui-count">{{ summary.blocked }}</span>
            </button>
          </div>
          <div class="ui-panel-tools">
            <div class="ui-search dev-search">
              <Search :size="13" />
              <input v-model="searchText" class="ui-input" :placeholder="t('devpol.filter_ph')" />
            </div>
          </div>
        </div>

        <div v-if="loading && !devices.length" class="dev-empty t-small t-muted">
          {{ t('common.loading') }}
        </div>
        <div v-else-if="!filteredDevices.length" class="dev-empty t-small t-muted">
          <Monitor :size="20" class="t-muted" />
          <span>{{ t('devpol.empty') }}</span>
        </div>

        <template v-else>
          <!-- Desktop Table -->
          <div class="ui-table-wrap ui-desktop-table">
            <table class="ui-table">
              <thead>
                <tr>
                  <th>{{ t('devices.col_device') }}</th>
                  <th>{{ t('devices.col_network') }}</th>
                  <th class="num">{{ t('devices.col_traffic') }}</th>
                  <th>{{ t('devices.col_policy') }}</th>
                  <th style="text-align: right">{{ t('routing.col_action') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="dev in filteredDevices" :key="dev.key">
                  <td>
                    <div v-if="editingKey === dev.key" class="dev-edit-inline">
                      <select v-model="editIconVal" class="ui-select dev-icon-sel">
                        <option v-for="ic in iconChoices" :key="ic.id" :value="ic.id">{{ ic.glyph }}</option>
                      </select>
                      <input
                        v-model="editAliasVal"
                        class="ui-input"
                        :placeholder="t('devpol.manual_alias_ph')"
                        @keyup.enter="saveEditMeta(dev)"
                      />
                      <button class="ui-btn icon sm primary" @click="saveEditMeta(dev)" :title="t('common.save')">
                        <Check :size="12" />
                      </button>
                      <button class="ui-btn icon sm ghost" @click="editingKey = ''" :title="t('common.cancel')">
                        <X :size="12" />
                      </button>
                    </div>
                    <div v-else class="dev-ident-cell">
                      <span class="ui-dot" :class="dev.online ? 'ok' : ''"></span>
                      <span class="dev-glyph">{{ iconGlyph(dev.icon) }}</span>
                      <div class="dev-ident-text">
                        <div class="dev-name-line">
                          <strong class="t-1">{{ dev.alias || dev.ip || dev.key }}</strong>
                          <button
                            class="ui-btn icon sm ghost"
                            @click="startEditMeta(dev)"
                            :title="t('devices.edit_meta_tip')"
                          >
                            <Edit3 :size="11" />
                          </button>
                        </div>
                        <div v-if="dev.topDomains?.length" class="t-caption t-muted truncate dev-domains">
                          {{ dev.topDomains.join(' · ') }}
                        </div>
                      </div>
                    </div>
                  </td>
                  <td class="mono">
                    <div class="t-1">{{ dev.ip || '—' }}</div>
                    <div class="t-caption t-muted">
                      {{ dev.mac || dev.key }}
                      <span v-if="dev.iface" class="ui-badge" style="margin-left: 4px;">{{ dev.iface }}</span>
                    </div>
                  </td>
                  <td class="num mono nowrap">
                    <div class="t-1">{{ fmtBytes(dev.totalBytes) }}</div>
                    <div class="t-caption t-muted">
                      <template v-if="dev.activeConns > 0">{{ dev.activeConns }} {{ t('devices.active_unit') }}</template>
                      <template v-else-if="dev.conns > 0">{{ dev.conns }} {{ t('devpol.conns') }}</template>
                      <template v-else>—</template>
                    </div>
                  </td>
                  <td>
                    <div class="dev-policy-cell">
                      <select
                        class="ui-select dev-policy-sel"
                        :value="dev.policy"
                        :disabled="savingKey === dev.key"
                        @change="applyPolicy(dev, ($event.target as HTMLSelectElement).value, 0)"
                      >
                        <option v-for="opt in policyOptions" :key="opt.value" :value="opt.value">
                          {{ opt.label }}
                        </option>
                      </select>
                      <span v-if="dev.remainingSec && dev.remainingSec > 0" class="ui-badge info mono">
                        <Clock :size="11" /> {{ formatRemaining(dev.remainingSec) }}
                      </span>
                    </div>
                  </td>
                  <td style="text-align: right; white-space: nowrap;">
                    <div class="dev-row-actions">
                      <button
                        class="ui-btn sm"
                        :class="dev.killSwitchProtected ? 'primary' : 'ghost'"
                        :disabled="savingKey === dev.key"
                        :title="t('devices.ks_protect_tip')"
                        @click="toggleKillSwitchProtect(dev)"
                      >
                        <ShieldCheck :size="12" />
                        <span>{{ dev.killSwitchProtected ? t('devices.ks_protected') : t('devices.ks_protect') }}</span>
                      </button>
                      <button
                        class="ui-btn sm ghost"
                        :disabled="savingKey === dev.key"
                        :title="t('devpol.temp_direct_tip')"
                        @click="applyPolicy(dev, 'must_direct', 30)"
                      >
                        <Clock :size="12" />
                        <span>{{ t('devpol.temp_direct_btn') }}</span>
                      </button>
                      <button
                        v-if="canKill && dev.ip"
                        class="ui-btn icon sm ghost"
                        :disabled="killingKey === dev.key"
                        :title="t('conntrack.kill_dev_tip')"
                        @click="killDeviceConns(dev)"
                      >
                        <Scissors :size="12" />
                      </button>
                      <button
                        v-if="!dev.online || dev.managed || dev.alias"
                        class="ui-btn icon sm ghost danger"
                        :disabled="savingKey === dev.key"
                        :title="t('devices.delete_tip')"
                        @click="deleteSavedDevice(dev)"
                      >
                        <Trash2 :size="12" />
                      </button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>

          <!-- Mobile Cards -->
          <div class="ui-mobile-cards dev-mcards">
            <div v-for="dev in filteredDevices" :key="dev.key" class="ui-mcard">
              <div class="ui-mcard-head">
                <div class="dev-ident-cell">
                  <span class="ui-dot" :class="dev.online ? 'ok' : ''"></span>
                  <span>{{ iconGlyph(dev.icon) }}</span>
                  <strong class="t-1">{{ dev.alias || dev.ip || dev.key }}</strong>
                </div>
                <span class="ui-badge" :class="dev.policy === 'block' ? 'err' : dev.policy === 'default' ? '' : dev.policy.includes('direct') ? 'warn' : 'ok'">
                  {{ dev.policy }}
                </span>
              </div>
              <div class="ui-mcard-meta mono">
                <span v-if="dev.ip">{{ dev.ip }}</span>
                <span v-if="dev.mac">{{ dev.mac }}</span>
                <span>{{ fmtBytes(dev.totalBytes) }}</span>
                <span v-if="dev.remainingSec && dev.remainingSec > 0" class="t-accent">⏱ {{ formatRemaining(dev.remainingSec) }}</span>
              </div>
              <div class="ui-mcard-actions">
                <select
                  class="ui-select"
                  style="flex: 1; min-width: 120px;"
                  :value="dev.policy"
                  :disabled="savingKey === dev.key"
                  @change="applyPolicy(dev, ($event.target as HTMLSelectElement).value, 0)"
                >
                  <option v-for="opt in policyOptions" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </option>
                </select>
                <button
                  class="ui-btn sm ghost"
                  :disabled="savingKey === dev.key"
                  @click="applyPolicy(dev, 'must_direct', 30)"
                >
                  <Clock :size="12" />
                  <span>30m</span>
                </button>
                <button class="ui-btn icon sm ghost" @click="startEditMeta(dev)">
                  <Edit3 :size="12" />
                </button>
              </div>
              <div v-if="editingKey === dev.key" class="dev-edit-inline" style="margin-top: 6px;">
                <select v-model="editIconVal" class="ui-select dev-icon-sel">
                  <option v-for="ic in iconChoices" :key="ic.id" :value="ic.id">{{ ic.glyph }}</option>
                </select>
                <input v-model="editAliasVal" class="ui-input" style="flex: 1;" :placeholder="t('devpol.manual_alias_ph')" />
                <button class="ui-btn icon sm primary" @click="saveEditMeta(dev)"><Check :size="12" /></button>
                <button class="ui-btn icon sm ghost" @click="editingKey = ''"><X :size="12" /></button>
              </div>
            </div>
          </div>
        </template>
      </section>

      <div class="dev-sync-hint t-caption t-muted">
        <ShieldAlert :size="13" />
        <span>{{ t('devices.sync_hint') }}</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dev-header {
  flex-wrap: wrap;
}
.dev-stats {
  grid-template-columns: repeat(4, minmax(0, 1fr));
}
.dev-ks-banner {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
@media (max-width: 768px) {
  .dev-stats {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    grid-auto-flow: row;
  }
  .dev-stats .ui-stat:nth-child(n + 3) {
    border-top: 1px solid var(--border);
  }
  .dev-stats .ui-stat:nth-child(odd) {
    border-left: none;
  }
  .dev-stats .ui-stat:nth-child(even) {
    border-left: 1px solid var(--border);
  }
}
.dev-banner {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  flex-wrap: wrap;
}
.dev-add-grid {
  display: grid;
  grid-template-columns: 1.2fr 1fr 0.7fr 1.1fr auto;
  gap: var(--sp-2);
}
@media (max-width: 820px) {
  .dev-add-grid {
    grid-template-columns: 1fr;
  }
}
.dev-list-head {
  height: auto;
  min-height: var(--panel-head-h);
  padding: 6px var(--sp-3);
  flex-wrap: wrap;
  gap: var(--sp-2);
}
.dev-search {
  width: 220px;
}
@media (max-width: 640px) {
  .dev-search {
    width: 100%;
  }
}
.dev-empty {
  padding: var(--sp-6);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--sp-2);
}
.dev-ident-cell {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.dev-glyph {
  font-size: var(--fs-lg);
  flex-shrink: 0;
}
.dev-ident-text {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.dev-name-line {
  display: flex;
  align-items: center;
  gap: 4px;
}
.dev-domains {
  max-width: 240px;
}
.dev-edit-inline {
  display: flex;
  align-items: center;
  gap: 6px;
}
.dev-icon-sel {
  width: 58px;
  padding: 0 4px;
}
.dev-policy-cell {
  display: flex;
  align-items: center;
  gap: 6px;
}
.dev-policy-sel {
  min-width: 155px;
}
.dev-row-actions {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
.dev-mcards {
  padding: var(--sp-3);
}
.dev-sync-hint {
  display: flex;
  align-items: center;
  gap: 6px;
}
.truncate {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
</style>
