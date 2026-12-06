<script setup lang="ts">
import { ref, computed } from 'vue'
import { X, Monitor, RefreshCw, ShieldAlert, Clock, Plus } from 'lucide-vue-next'
import { t } from '../composables/useSettings'
import { apiFetch } from '../utils/apiClient'
import { pushToast } from '../composables/useToast'

interface DevicePolicyView {
  key: string
  keyType: 'mac' | 'ip'
  ip: string
  mac?: string
  alias?: string
  icon?: string
  policy: string
  managed: boolean
  expiresAt?: number
  remainingSec?: number
  conns: number
  lastSeen?: string
  online: boolean
}

const open = ref(false)
const loading = ref(false)
const savingKey = ref('')
const devices = ref<DevicePolicyView[]>([])
const groups = ref<string[]>([])
const filterText = ref('')

// Manual add form
const manualKey = ref('')
const manualAlias = ref('')
const manualPolicy = ref('must_direct')

const filteredDevices = computed(() => {
  const q = filterText.value.trim().toLowerCase()
  if (!q) return devices.value
  return devices.value.filter(d =>
    d.key.toLowerCase().includes(q) ||
    (d.ip || '').toLowerCase().includes(q) ||
    (d.mac || '').toLowerCase().includes(q) ||
    (d.alias || '').toLowerCase().includes(q) ||
    (d.policy || '').toLowerCase().includes(q)
  )
})

const policyOptions = computed(() => [
  { value: 'default', label: t('devpol.policy_default') },
  { value: 'must_direct', label: t('devpol.policy_must_direct') },
  { value: 'direct', label: t('devpol.policy_direct') },
  { value: 'block', label: t('devpol.policy_block') },
  ...groups.value.map(g => ({ value: g, label: `${t('devpol.policy_group')}: ${g}` }))
])

async function fetchPolicies() {
  loading.value = true
  try {
    const res = await apiFetch('/api/devices/policies')
    const data = await res.json()
    if (res.ok && data.ok) {
      devices.value = data.devices || []
      groups.value = data.groups || []
    }
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    loading.value = false
  }
}

async function applyPolicy(dev: { key: string; alias?: string }, policy: string, ttlMinutes = 0) {
  savingKey.value = dev.key
  try {
    const res = await apiFetch('/api/devices/policies', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        key: dev.key,
        policy,
        alias: dev.alias || '',
        ttlMinutes
      })
    })
    const data = await res.json()
    if (!res.ok) {
      pushToast('error', data.error || `HTTP ${res.status}`)
      return
    }
    pushToast('success', t('devpol.saved_toast'))
    window.dispatchEvent(new Event('daex-devices-updated'))
    await fetchPolicies()
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    savingKey.value = ''
  }
}

async function addManualPolicy() {
  const k = manualKey.value.trim()
  if (!k) return
  await applyPolicy({ key: k, alias: manualAlias.value.trim() }, manualPolicy.value, 0)
  manualKey.value = ''
  manualAlias.value = ''
}

function formatRemaining(sec?: number): string {
  if (!sec || sec <= 0) return ''
  const mins = Math.ceil(sec / 60)
  return `${mins}m`
}

function show() {
  open.value = true
  void fetchPolicies()
}

function close() {
  open.value = false
}

defineExpose({ show, close })
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="devpol-backdrop" @click.self="close">
      <aside class="devpol-drawer" role="dialog" aria-modal="true">
        <div class="devpol-head">
          <div class="devpol-title">
            <Monitor :size="16" class="t-accent" />
            <h3>{{ t('devpol.title') }}</h3>
          </div>
          <div class="devpol-head-actions">
            <button class="ui-btn sm ghost" :disabled="loading" @click="fetchPolicies">
              <RefreshCw :size="13" :class="{ spin: loading }" />
              <span>{{ t('common.refresh') }}</span>
            </button>
            <button class="ui-btn icon sm ghost" @click="close" :title="t('common.close')">
              <X :size="15" />
            </button>
          </div>
        </div>

        <div class="devpol-body">
          <p class="t-small t-muted">{{ t('devpol.desc') }}</p>

          <!-- Manual add bar -->
          <form class="devpol-add-row" @submit.prevent="addManualPolicy">
            <input
              v-model="manualKey"
              class="ui-input mono"
              :placeholder="t('devpol.manual_key_ph')"
            />
            <input
              v-model="manualAlias"
              class="ui-input"
              :placeholder="t('devpol.manual_alias_ph')"
            />
            <select v-model="manualPolicy" class="ui-select">
              <option v-for="opt in policyOptions.filter(o => o.value !== 'default')" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </option>
            </select>
            <button type="submit" class="ui-btn primary sm" :disabled="!manualKey.trim() || !!savingKey">
              <Plus :size="13" />
              <span>{{ t('devpol.add_btn') }}</span>
            </button>
          </form>

          <input
            v-model="filterText"
            class="ui-input"
            :placeholder="t('devpol.filter_ph')"
          />

          <div v-if="loading && !devices.length" class="devpol-empty t-muted t-small">
            {{ t('common.loading') }}
          </div>
          <div v-else-if="!filteredDevices.length" class="devpol-empty t-muted t-small">
            {{ t('devpol.empty') }}
          </div>
          <div v-else class="devpol-list">
            <div v-for="dev in filteredDevices" :key="dev.key" class="devpol-card">
              <div class="devpol-card-main">
                <div class="devpol-card-title">
                  <span class="ui-dot" :class="dev.online ? 'ok' : ''"></span>
                  <strong class="t-1">{{ dev.alias || dev.ip || dev.key }}</strong>
                  <span v-if="dev.policy !== 'default'" class="ui-badge" :class="dev.policy === 'block' ? 'err' : dev.policy === 'must_direct' || dev.policy === 'direct' ? 'warn' : 'ok'">
                    {{ dev.policy }}
                  </span>
                  <span v-if="dev.remainingSec && dev.remainingSec > 0" class="ui-badge info mono">
                    <Clock :size="11" /> {{ formatRemaining(dev.remainingSec) }}
                  </span>
                </div>
                <div class="devpol-card-meta mono t-caption t-muted">
                  <span v-if="dev.ip">IP: {{ dev.ip }}</span>
                  <span v-if="dev.mac">MAC: {{ dev.mac }}</span>
                  <span v-if="dev.conns > 0">{{ dev.conns }} {{ t('devpol.conns') }}</span>
                </div>
              </div>

              <div class="devpol-card-controls">
                <select
                  class="ui-select devpol-select"
                  :value="dev.policy"
                  :disabled="savingKey === dev.key"
                  @change="applyPolicy(dev, ($event.target as HTMLSelectElement).value, 0)"
                >
                  <option v-for="opt in policyOptions" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </option>
                </select>
                <button
                  type="button"
                  class="ui-btn sm ghost"
                  :disabled="savingKey === dev.key"
                  :title="t('devpol.temp_direct_tip')"
                  @click="applyPolicy(dev, 'must_direct', 30)"
                >
                  <Clock :size="12" />
                  <span>{{ t('devpol.temp_direct_btn') }}</span>
                </button>
              </div>
            </div>
          </div>

          <div class="devpol-hint t-caption t-muted">
            <ShieldAlert :size="13" />
            <span>{{ t('devpol.hint') }}</span>
          </div>
        </div>
      </aside>
    </div>
  </Teleport>
</template>

<style scoped>
.devpol-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  justify-content: flex-end;
}
.devpol-drawer {
  width: min(640px, 96vw);
  height: 100%;
  background: var(--bg-panel);
  border-left: 1px solid var(--border);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-pop);
}
.devpol-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3) var(--sp-4);
  border-bottom: 1px solid var(--border);
}
.devpol-title {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}
.devpol-title h3 {
  font-size: var(--fs-lg);
  font-weight: var(--fw-semibold);
}
.devpol-head-actions {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}
.devpol-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: var(--sp-4);
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.devpol-add-row {
  display: grid;
  grid-template-columns: 1.2fr 1fr 1fr auto;
  gap: var(--sp-2);
}
.devpol-list {
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.devpol-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-3);
  padding: var(--sp-3);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--bg-inset);
}
.devpol-card-main {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.devpol-card-title {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.devpol-card-meta {
  display: flex;
  flex-wrap: wrap;
  gap: var(--sp-2);
}
.devpol-card-controls {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  flex-shrink: 0;
}
.devpol-select {
  min-width: 140px;
}
.devpol-empty {
  padding: var(--sp-6);
  text-align: center;
  border: 1px dashed var(--border);
  border-radius: var(--radius-md);
}
.devpol-hint {
  display: flex;
  align-items: center;
  gap: 6px;
  padding-top: var(--sp-2);
}
@media (max-width: 640px) {
  .devpol-add-row {
    grid-template-columns: 1fr;
  }
  .devpol-card {
    flex-direction: column;
    align-items: stretch;
  }
  .devpol-card-controls {
    justify-content: space-between;
  }
}
</style>
