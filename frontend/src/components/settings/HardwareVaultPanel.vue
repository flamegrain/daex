<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { apiFetch } from '../../utils/apiClient'
import { t } from '../../composables/useSettings'
import { askConfirm } from '../../composables/useToast'
import {
  Cpu,
  Lock,
  Unlock,
  CloudUpload,
  CloudDownload,
  ShieldAlert,
  CheckCircle2,
  AlertTriangle,
  SlidersHorizontal
} from 'lucide-vue-next'

type PanelTab = 'vault' | 'cloud' | 'hardware'
const activeTab = ref<PanelTab>('vault')

const busy = ref(false)
const feedback = ref<{ type: 'ok' | 'err'; msg: string } | null>(null)
let fbTimer: any = null

function notify(type: 'ok' | 'err', msg: string) {
  if (fbTimer) clearTimeout(fbTimer)
  feedback.value = { type, msg }
  fbTimer = setTimeout(() => {
    feedback.value = null
  }, 5000)
}

// Vault state
const vault = ref({
  enabled: false,
  lockOnBoot: false,
  locked: false,
  lockedAt: ''
})
const pinInput = ref('')
const pinLockOnBoot = ref(true)
const unlockPinInput = ref('')

// Cloud sync state
const cloud = ref({
  enabled: false,
  provider: 'webdav',
  endpointUrl: '',
  remotePath: 'daex-backup.enc',
  username: '',
  hasPassword: false,
  hasPassphrase: false,
  lastPushAt: '',
  lastPullAt: '',
  lastStatus: ''
})
const cloudPasswordDraft = ref('')
const cloudPassphraseDraft = ref('')

// Hardware state
const hardware = ref<{
  available: boolean
  switch: { available: boolean; devicePath?: string; label?: string; state: string }
  leds: Array<{ name: string; color: string; brightness: number; trigger: string }>
  config: { switchAction: string; ledEnabled: boolean }
  currentLedState: string
}>({
  available: false,
  switch: { available: false, state: 'unknown' },
  leds: [],
  config: { switchAction: 'ai_guard', ledEnabled: false },
  currentLedState: 'off'
})

async function loadState() {
  try {
    const [vRes, hRes] = await Promise.all([
      apiFetch('/api/vault/status'),
      apiFetch('/api/os/hardware')
    ])
    if (vRes.ok) {
      const d = await vRes.json()
      if (d.vault) {
        vault.value = d.vault
        pinLockOnBoot.value = Boolean(d.vault.lockOnBoot)
      }
      if (d.cloud) {
        cloud.value = d.cloud
      }
    }
    if (hRes.ok) {
      const h = await hRes.json()
      if (h.hardware) {
        hardware.value = h.hardware
      }
    }
  } catch {
    // non-fatal
  }
}

async function enableVault() {
  if (pinInput.value.trim().length < 4) {
    notify('err', t('vault.pin_min_err'))
    return
  }
  busy.value = true
  try {
    const res = await apiFetch('/api/vault/enable', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ pin: pinInput.value.trim(), lockOnBoot: pinLockOnBoot.value })
    })
    const d = await res.json()
    if (res.ok && d.ok) {
      vault.value = d.vault
      pinInput.value = ''
      notify('ok', d.message)
    } else {
      notify('err', d.error || 'Failed')
    }
  } finally {
    busy.value = false
  }
}

async function lockVault() {
  if (!(await askConfirm(t('vault.confirm_lock'), t('vault.lock_btn')))) return
  busy.value = true
  try {
    const res = await apiFetch('/api/vault/lock', { method: 'POST' })
    const d = await res.json()
    if (res.ok && d.ok) {
      vault.value = d.vault
      notify('ok', d.message)
    } else {
      notify('err', d.error || 'Failed')
    }
  } finally {
    busy.value = false
  }
}

async function unlockVault() {
  if (!unlockPinInput.value.trim()) return
  busy.value = true
  try {
    const res = await apiFetch('/api/vault/unlock', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ pin: unlockPinInput.value.trim() })
    })
    const d = await res.json()
    if (res.ok && d.ok) {
      vault.value = d.vault
      unlockPinInput.value = ''
      notify('ok', d.message)
    } else {
      notify('err', d.error || 'Unlock failed')
    }
  } finally {
    busy.value = false
  }
}

async function disableVault() {
  if (!(await askConfirm(t('vault.confirm_disable'), t('vault.disable_btn')))) return
  busy.value = true
  try {
    const res = await apiFetch('/api/vault/disable', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ pin: unlockPinInput.value.trim() })
    })
    const d = await res.json()
    if (res.ok && d.ok) {
      vault.value = d.vault
      unlockPinInput.value = ''
      notify('ok', d.message)
    } else {
      notify('err', d.error || 'Disable failed')
    }
  } finally {
    busy.value = false
  }
}

async function saveCloudConfig() {
  busy.value = true
  try {
    const res = await apiFetch('/api/vault/cloud/config', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        enabled: true,
        provider: 'webdav',
        endpointUrl: cloud.value.endpointUrl,
        remotePath: cloud.value.remotePath,
        username: cloud.value.username,
        password: cloudPasswordDraft.value,
        passphrase: cloudPassphraseDraft.value
      })
    })
    const d = await res.json()
    if (res.ok && d.ok) {
      cloud.value = d.cloud
      cloudPasswordDraft.value = ''
      cloudPassphraseDraft.value = ''
      notify('ok', d.message)
    } else {
      notify('err', d.error || 'Save failed')
    }
  } finally {
    busy.value = false
  }
}

async function pushCloud() {
  busy.value = true
  try {
    const res = await apiFetch('/api/vault/cloud/push', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ passphrase: cloudPassphraseDraft.value })
    })
    const d = await res.json()
    if (res.ok && d.ok) {
      if (d.cloud) cloud.value = d.cloud
      notify('ok', d.message)
    } else {
      notify('err', d.error || 'Push failed')
    }
  } finally {
    busy.value = false
  }
}

async function pullCloud() {
  if (!(await askConfirm(t('vault.cloud_confirm_pull'), t('vault.cloud_pull_btn')))) return
  busy.value = true
  try {
    const res = await apiFetch('/api/vault/cloud/pull', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ passphrase: cloudPassphraseDraft.value })
    })
    const d = await res.json()
    if (res.ok && d.ok) {
      if (d.cloud) cloud.value = d.cloud
      notify('ok', d.message)
    } else {
      notify('err', d.error || 'Pull failed')
    }
  } finally {
    busy.value = false
  }
}

async function saveHardware() {
  busy.value = true
  try {
    const res = await apiFetch('/api/os/hardware/config', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(hardware.value.config)
    })
    const d = await res.json()
    if (res.ok && d.ok) {
      if (d.config) hardware.value.config = d.config
      notify('ok', d.message)
    } else {
      notify('err', d.error || 'Save failed')
    }
  } finally {
    busy.value = false
  }
}

async function testLED(state: 'green_ok' | 'yellow_warn' | 'red_alert' | 'off') {
  try {
    const res = await apiFetch('/api/os/hardware/led-test', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ state })
    })
    if (res.ok) {
      hardware.value.currentLedState = state
    }
  } catch {
    // ignore
  }
}

onMounted(() => {
  void loadState()
})
</script>

<template>
  <section class="hv-card">
    <div class="hv-header">
      <div class="hv-title">
        <Lock :size="18" class="hv-icon" />
        <div>
          <h3>{{ t('vault.section_title') }}</h3>
          <p class="hv-sub">{{ t('vault.section_sub') }}</p>
        </div>
      </div>
      <div class="hv-tabs view-tabs" role="tablist">
        <button type="button" class="hv-tab" :class="{ active: activeTab === 'vault' }" @click="activeTab = 'vault'">
          <Lock :size="13" />
          <span>{{ t('vault.tab_pin') }}</span>
        </button>
        <button type="button" class="hv-tab" :class="{ active: activeTab === 'cloud' }" @click="activeTab = 'cloud'">
          <CloudUpload :size="13" />
          <span>{{ t('vault.tab_cloud') }}</span>
        </button>
        <button type="button" class="hv-tab" :class="{ active: activeTab === 'hardware' }" @click="activeTab = 'hardware'">
          <SlidersHorizontal :size="13" />
          <span>{{ t('vault.tab_hw') }}</span>
        </button>
      </div>
    </div>

    <div v-if="feedback" class="hv-feedback" :class="feedback.type">
      <component :is="feedback.type === 'ok' ? CheckCircle2 : AlertTriangle" :size="14" />
      <span>{{ feedback.msg }}</span>
    </div>

    <!-- 1. Anti-Loss PIN Vault -->
    <div v-if="activeTab === 'vault'" class="hv-body">
      <div v-if="vault.locked" class="hv-alert warn">
        <ShieldAlert :size="16" />
        <div>
          <strong>{{ t('vault.locked_banner_title') }}</strong>
          <p>{{ t('vault.locked_banner_desc') }}</p>
        </div>
      </div>

      <div class="hv-status-row">
        <span class="hv-pill" :class="vault.locked ? 'warn' : vault.enabled ? 'ok' : 'neutral'">
          {{ vault.locked ? t('vault.state_locked') : vault.enabled ? t('vault.state_armed') : t('vault.state_off') }}
        </span>
        <span class="hv-hint">{{ t('vault.pin_desc') }}</span>
      </div>

      <template v-if="vault.locked">
        <div class="hv-inline-form">
          <input
            v-model="unlockPinInput"
            type="password"
            class="ui-input mono"
            :placeholder="t('vault.unlock_pin_ph')"
            @keydown.enter="unlockVault"
          />
          <button class="ui-btn primary btn-sm" :disabled="busy || !unlockPinInput" @click="unlockVault">
            <Unlock :size="13" />
            <span>{{ t('vault.unlock_btn') }}</span>
          </button>
          <button class="ui-btn ghost btn-sm" :disabled="busy || !unlockPinInput" @click="disableVault">
            <span>{{ t('vault.disable_btn') }}</span>
          </button>
        </div>
      </template>

      <template v-else>
        <div class="hv-grid">
          <label class="hv-field">
            <span>{{ t('vault.set_pin_label') }}</span>
            <input
              v-model="pinInput"
              type="password"
              class="ui-input mono"
              :placeholder="t('vault.set_pin_ph')"
            />
          </label>
          <label class="hv-check-box">
            <input v-model="pinLockOnBoot" type="checkbox" />
            <div>
              <strong>{{ t('vault.lock_on_boot_label') }}</strong>
              <span>{{ t('vault.lock_on_boot_desc') }}</span>
            </div>
          </label>
        </div>
        <div class="hv-actions">
          <button class="ui-btn primary btn-sm" :disabled="busy || pinInput.length < 4" @click="enableVault">
            <Lock :size="13" />
            <span>{{ vault.enabled ? t('vault.update_pin_btn') : t('vault.enable_btn') }}</span>
          </button>
          <button v-if="vault.enabled" class="ui-btn secondary btn-sm" :disabled="busy" @click="lockVault">
            <span>{{ t('vault.lock_btn') }}</span>
          </button>
          <button v-if="vault.enabled" class="ui-btn ghost btn-sm" :disabled="busy" @click="disableVault">
            <span>{{ t('vault.disable_btn') }}</span>
          </button>
        </div>
      </template>
    </div>

    <!-- 2. E2E Encrypted Cloud Sync (WebDAV) -->
    <div v-else-if="activeTab === 'cloud'" class="hv-body">
      <p class="hv-hint">{{ t('vault.cloud_desc') }}</p>
      <div class="hv-grid">
        <label class="hv-field">
          <span>{{ t('vault.cloud_endpoint') }}</span>
          <input v-model="cloud.endpointUrl" class="ui-input mono" placeholder="https://dav.jianguoyun.com/dav/daex" />
        </label>
        <label class="hv-field">
          <span>{{ t('vault.cloud_remote_path') }}</span>
          <input v-model="cloud.remotePath" class="ui-input mono" placeholder="daex-backup.enc" />
        </label>
        <label class="hv-field">
          <span>{{ t('vault.cloud_user') }}</span>
          <input v-model="cloud.username" class="ui-input" />
        </label>
        <label class="hv-field">
          <span>{{ t('vault.cloud_pass') }}</span>
          <input
            v-model="cloudPasswordDraft"
            type="password"
            class="ui-input"
            :placeholder="cloud.hasPassword ? t('vault.keep_secret_ph') : ''"
          />
        </label>
        <label class="hv-field hv-span-2">
          <span>{{ t('vault.cloud_passphrase') }}</span>
          <input
            v-model="cloudPassphraseDraft"
            type="password"
            class="ui-input mono"
            :placeholder="cloud.hasPassphrase ? t('vault.keep_secret_ph') : t('vault.cloud_passphrase_ph')"
          />
        </label>
      </div>
      <div v-if="cloud.lastStatus" class="hv-meta mono">
        {{ cloud.lastStatus }}
        <span v-if="cloud.lastPushAt"> · ↑ {{ cloud.lastPushAt }}</span>
        <span v-if="cloud.lastPullAt"> · ↓ {{ cloud.lastPullAt }}</span>
      </div>
      <div class="hv-actions">
        <button class="ui-btn secondary btn-sm" :disabled="busy" @click="saveCloudConfig">
          <span>{{ t('common.save') }}</span>
        </button>
        <button class="ui-btn primary btn-sm" :disabled="busy || !cloud.endpointUrl" @click="pushCloud">
          <CloudUpload :size="13" />
          <span>{{ t('vault.cloud_push_btn') }}</span>
        </button>
        <button class="ui-btn secondary btn-sm" :disabled="busy || !cloud.endpointUrl" @click="pullCloud">
          <CloudDownload :size="13" />
          <span>{{ t('vault.cloud_pull_btn') }}</span>
        </button>
      </div>
    </div>

    <!-- 3. Physical Switch & LED Indicator -->
    <div v-else class="hv-body">
      <div class="hv-status-row">
        <span class="hv-pill" :class="hardware.available ? 'ok' : 'neutral'">
          <Cpu :size="12" />
          {{ hardware.available ? t('vault.hw_detected', { leds: hardware.leds.length }) : t('vault.hw_none') }}
        </span>
        <span class="hv-hint">{{ t('vault.hw_desc') }}</span>
      </div>

      <div class="hv-grid">
        <label class="hv-field">
          <span>{{ t('vault.switch_action_label') }}</span>
          <select v-model="hardware.config.switchAction" class="ui-input">
            <option value="ai_guard">{{ t('vault.switch_ai_guard') }}</option>
            <option value="tailscale">{{ t('vault.switch_tailscale') }}</option>
            <option value="disabled">{{ t('vault.switch_disabled') }}</option>
          </select>
        </label>

        <label class="hv-check-box">
          <input v-model="hardware.config.ledEnabled" type="checkbox" />
          <div>
            <strong>{{ t('vault.led_enable_label') }}</strong>
            <span>{{ t('vault.led_enable_desc') }}</span>
          </div>
        </label>
      </div>

      <div class="hv-actions">
        <button class="ui-btn primary btn-sm" :disabled="busy" @click="saveHardware">
          <span>{{ t('common.save') }}</span>
        </button>
        <template v-if="hardware.leds.length > 0">
          <button class="ui-btn ghost btn-sm" @click="testLED('green_ok')">{{ t('vault.led_test_green') }}</button>
          <button class="ui-btn ghost btn-sm" @click="testLED('yellow_warn')">{{ t('vault.led_test_yellow') }}</button>
          <button class="ui-btn ghost btn-sm" @click="testLED('red_alert')">{{ t('vault.led_test_red') }}</button>
        </template>
      </div>
    </div>
  </section>
</template>

<style scoped>
.hv-card {
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  padding: 18px;
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
  max-width: 100%;
  overflow: hidden;
}

.hv-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px 14px;
}

.hv-title {
  display: flex;
  align-items: center;
  gap: 10px;
}

.hv-icon {
  color: var(--accent);
  flex-shrink: 0;
}

.hv-title h3 {
  margin: 0;
  font-size: var(--fs-md);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.hv-sub {
  margin: 2px 0 0;
  font-size: var(--fs-xs);
  color: var(--text-3);
}

.hv-tabs {
  display: inline-flex;
  gap: 4px;
  flex-wrap: wrap;
}

.hv-tab {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 10px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  color: var(--text-2);
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
  cursor: pointer;
}

.hv-tab.active {
  background: var(--accent-soft);
  border-color: color-mix(in srgb, var(--accent) 35%, transparent);
  color: var(--accent);
  font-weight: var(--fw-semibold);
}

.hv-feedback {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 12px;
  border-radius: var(--radius-md);
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
}

.hv-feedback.ok {
  background: var(--ok-soft);
  color: var(--ok);
}

.hv-feedback.err {
  background: var(--err-soft);
  color: var(--err);
}

.hv-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}

.hv-alert.warn {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 12px;
  border-radius: var(--radius-md);
  background: var(--warn-soft);
  color: var(--warn);
  font-size: var(--fs-xs);
}

.hv-alert p {
  margin: 2px 0 0;
}

.hv-status-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.hv-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 9px;
  border-radius: 999px;
  font-size: var(--fs-xs);
  font-weight: var(--fw-semibold);
}

.hv-pill.ok {
  background: var(--ok-soft);
  color: var(--ok);
}

.hv-pill.warn {
  background: var(--warn-soft);
  color: var(--warn);
}

.hv-pill.neutral {
  background: var(--bg-inset);
  color: var(--text-2);
}

.hv-hint {
  margin: 0;
  font-size: var(--fs-xs);
  color: var(--text-3);
}

.hv-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.hv-span-2 {
  grid-column: span 2;
}

.hv-field {
  display: flex;
  flex-direction: column;
  gap: 5px;
  font-size: var(--fs-xs);
  color: var(--text-2);
  min-width: 0;
}

.hv-check-box {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 10px 12px;
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  border: 1px solid var(--border);
  font-size: var(--fs-xs);
  color: var(--text-2);
  cursor: pointer;
}

.hv-check-box strong {
  display: block;
  color: var(--text-1);
}

.hv-check-box span {
  color: var(--text-3);
}

.hv-inline-form {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.hv-inline-form .ui-input {
  flex: 1 1 180px;
}

.hv-meta {
  font-size: var(--fs-xs);
  color: var(--text-3);
  padding: 6px 10px;
  border-radius: var(--radius-md);
  background: var(--bg-inset);
}

.hv-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

@media (max-width: 720px) {
  .hv-grid {
    grid-template-columns: 1fr;
  }
  .hv-span-2 {
    grid-column: span 1;
  }
}
</style>
