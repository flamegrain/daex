<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import {
  Network,
  Shield,
  ShieldAlert,
  ShieldCheck,
  RefreshCw,
  Copy,
  CheckCircle2,
  AlertTriangle,
  XCircle,
  ExternalLink,
  Power,
  LogOut,
  Wrench,
  ChevronDown,
  ChevronUp,
  Laptop,
  Wifi
} from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { toast, askConfirm } from '../../composables/useToast'
import { apiFetch } from '../../utils/apiClient'
import { buildQRSvgDataUrl } from '../../utils/qrSvg'

interface TailscaleAuditCheck {
  id: string
  title: string
  status: 'ok' | 'warn' | 'danger' | 'info'
  detail: string
  fixable?: boolean
}

interface TailscaleDaeAudit {
  status: 'idle' | 'ok' | 'warn' | 'danger'
  score: number
  summary: string
  checks: TailscaleAuditCheck[]
  canOneClickFix: boolean
  hasManagedRules: boolean
  tailscale0InDae: boolean
  tailscale0Exists: boolean
  staleIfaceDanger: boolean
}

interface TailscaleSelfInfo {
  hostName: string
  dnsName: string
  tailscaleIps: string[]
  online: boolean
  exitNodeOption: boolean
  usingExitNode: boolean
  relay?: string
}

interface TailscalePeerInfo {
  id: string
  hostName: string
  dnsName: string
  os: string
  tailscaleIp: string
  online: boolean
  active: boolean
  direct: boolean
  relay?: string
  curAddr?: string
  exitNode: boolean
  rxBytes: number
  txBytes: number
}

interface TailscaleReconcileEvent {
  time: string
  kind: string
  severity: 'ok' | 'warn' | 'danger'
  message: string
}

interface TailscalePrefs {
  autoReconcile: boolean
  exitNodeProxyViaDae: boolean
  advertiseExitNode: boolean
  advertiseRoutes: string
  acceptDns: boolean
  acceptRoutes: boolean
  loginServer: string
  hostname: string
}

interface TailscaleStatus {
  ok: boolean
  installed: boolean
  binPath?: string
  serviceActive: boolean
  socketReady: boolean
  version?: string
  backendState: string
  authUrl?: string
  tailnetName?: string
  magicDnsSuffix?: string
  healthWarnings?: string[]
  self?: TailscaleSelfInfo
  peers: TailscalePeerInfo[]
  detectedLanCidrs: string[]
  lanOnlyEnabled: boolean
  allowTailscaleLanOnly: boolean
  prefs: TailscalePrefs
  daeAudit: TailscaleDaeAudit
  reconcileEvents: TailscaleReconcileEvent[]
  installCommand: string
}

const emit = defineEmits<{
  (e: 'security-sync', allowTailscale: boolean): void
}>()

const status = ref<TailscaleStatus | null>(null)
const loading = ref(false)
const acting = ref(false)
const fixingGuard = ref(false)
const showAdvanced = ref(false)

// Form state synced from status.prefs
const form = ref({
  advertiseExitNode: false,
  exitNodeProxyViaDae: false,
  advertiseRoutes: '',
  allowTailscalePanel: true,
  loginServer: '',
  authKey: '',
  hostname: '',
  acceptDns: false,
  acceptRoutes: false
})

let pollTimer: ReturnType<typeof setInterval> | null = null

const authQrDataUrl = computed(() => {
  const url = status.value?.authUrl
  if (!url) return ''
  try {
    return buildQRSvgDataUrl(url)
  } catch {
    return ''
  }
})

const stateBadgeClass = computed(() => {
  const st = status.value?.backendState || 'NotInstalled'
  if (st === 'Running') return 'ts-badge-ok'
  if (st === 'NeedsLogin' || st === 'Starting') return 'ts-badge-warn'
  if (st === 'Stopped') return 'ts-badge-muted'
  return 'ts-badge-muted'
})

const auditBadgeClass = computed(() => {
  const s = status.value?.daeAudit?.status || 'idle'
  if (s === 'danger') return 'ts-badge-danger'
  if (s === 'warn') return 'ts-badge-warn'
  if (s === 'ok') return 'ts-badge-ok'
  return 'ts-badge-muted'
})

function syncFormFromStatus(data: TailscaleStatus) {
  form.value.advertiseExitNode = !!data.prefs?.advertiseExitNode
  form.value.exitNodeProxyViaDae = !!data.prefs?.exitNodeProxyViaDae
  form.value.advertiseRoutes = data.prefs?.advertiseRoutes || ''
  form.value.allowTailscalePanel = !!data.allowTailscaleLanOnly
  form.value.loginServer = data.prefs?.loginServer || ''
  form.value.hostname = data.prefs?.hostname || ''
  form.value.acceptDns = !!data.prefs?.acceptDns
  form.value.acceptRoutes = !!data.prefs?.acceptRoutes
}

async function fetchStatus(syncForm = false) {
  loading.value = true
  try {
    const res = await apiFetch('/api/tailscale/status')
    const data = await res.json()
    if (res.ok && data.ok) {
      status.value = data
      if (syncForm) syncFormFromStatus(data)
      manageLoginPolling(data.backendState === 'NeedsLogin')
    }
  } catch (e: any) {
    console.error('Failed to fetch tailscale status:', e)
  } finally {
    loading.value = false
  }
}

function manageLoginPolling(shouldPoll: boolean) {
  if (shouldPoll && !pollTimer) {
    pollTimer = setInterval(() => {
      void fetchStatus(false)
    }, 4000)
  } else if (!shouldPoll && pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast.success(t('ts.copied'))
  } catch {
    toast.error(t('ts.copy_fail'))
  }
}

function addDetectedCidr(cidr: string) {
  const existing = form.value.advertiseRoutes
    .split(',')
    .map(s => s.trim())
    .filter(Boolean)
  if (!existing.includes(cidr)) {
    existing.push(cidr)
    form.value.advertiseRoutes = existing.join(',')
  }
}

async function handleUp() {
  acting.value = true
  try {
    const res = await apiFetch('/api/tailscale/up', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        loginServer: form.value.loginServer.trim(),
        authKey: form.value.authKey.trim(),
        hostname: form.value.hostname.trim(),
        advertiseExitNode: form.value.advertiseExitNode,
        advertiseRoutes: form.value.advertiseRoutes.trim(),
        acceptDns: form.value.acceptDns,
        acceptRoutes: form.value.acceptRoutes,
        exitNodeProxyViaDae: form.value.advertiseExitNode && form.value.exitNodeProxyViaDae,
        applyDaeGuard: true,
        allowTailscalePanel: form.value.allowTailscalePanel
      })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      form.value.authKey = ''
      if (data.status) {
        status.value = data.status
        syncFormFromStatus(data.status)
        emit('security-sync', !!data.status.allowTailscaleLanOnly)
        manageLoginPolling(data.status.backendState === 'NeedsLogin')
      }
      if (data.warning) {
        toast.warn(data.warning)
      } else if (data.status?.backendState === 'NeedsLogin') {
        toast.info(t('ts.toast_needs_login'))
      } else {
        toast.success(t('ts.toast_up_ok'))
      }
    } else {
      toast.error(data.error || `HTTP ${res.status}`)
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    acting.value = false
  }
}

async function handleDown(logout = false) {
  const confirmKey = logout ? 'ts.confirm_logout' : 'ts.confirm_down'
  if (!(await askConfirm(t(confirmKey)))) return
  acting.value = true
  try {
    const res = await apiFetch('/api/tailscale/down', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ logout, stopService: false })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      if (data.status) {
        status.value = data.status
        syncFormFromStatus(data.status)
      }
      toast.success(logout ? t('ts.toast_logout_ok') : t('ts.toast_down_ok'))
    } else {
      toast.error(data.error || `HTTP ${res.status}`)
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    acting.value = false
  }
}

async function handleDaeGuard(action: 'apply' | 'remove' | 'clean_stale') {
  fixingGuard.value = true
  try {
    const res = await apiFetch('/api/tailscale/dae-guard', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      if (data.status) {
        status.value = data.status
        syncFormFromStatus(data.status)
      }
      toast.success(action === 'remove' ? t('ts.toast_guard_removed') : t('ts.toast_guard_applied'))
    } else {
      toast.error(data.error || `HTTP ${res.status}`)
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    fixingGuard.value = false
  }
}

async function handleToggleAutoReconcile() {
  if (!status.value) return
  const next = !status.value.prefs.autoReconcile
  try {
    const res = await apiFetch('/api/tailscale/prefs', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ autoReconcile: next })
    })
    const data = await res.json()
    if (res.ok && data.ok && data.status) {
      status.value = data.status
      toast.success(t('ts.toast_prefs_saved'))
    } else {
      toast.error(data.error || `HTTP ${res.status}`)
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  }
}

async function handleToggleAllowPanel() {
  try {
    const res = await apiFetch('/api/tailscale/prefs', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ allowTailscalePanel: form.value.allowTailscalePanel })
    })
    const data = await res.json()
    if (res.ok && data.ok && data.status) {
      status.value = data.status
      emit('security-sync', !!data.status.allowTailscaleLanOnly)
      toast.success(t('ts.toast_prefs_saved'))
    } else {
      form.value.allowTailscalePanel = !form.value.allowTailscalePanel
      toast.error(data.error || `HTTP ${res.status}`)
    }
  } catch (e: any) {
    form.value.allowTailscalePanel = !form.value.allowTailscalePanel
    toast.error(e?.message || String(e))
  }
}

onMounted(() => {
  void fetchStatus(true)
})

onUnmounted(() => {
  manageLoginPolling(false)
})
</script>

<template>
  <section class="settings-card ts-card">
    <div class="ts-header-row">
      <div class="ts-card-title">
        <Network class="ts-title-icon" :size="18" />
        <div>
          <h3>{{ t('ts.title') }}</h3>
          <p class="ts-subtitle">{{ t('ts.subtitle') }}</p>
        </div>
      </div>
      <div class="ts-header-actions">
        <span v-if="status" class="ts-pill" :class="stateBadgeClass">
          {{ status.backendState }}
        </span>
        <span v-if="status && (status.installed || status.daeAudit.tailscale0InDae)" class="ts-pill" :class="auditBadgeClass">
          {{ t('ts.audit_score', { score: status.daeAudit.score }) }}
        </span>
        <button class="ts-icon-btn" :disabled="loading" @click="fetchStatus(false)" :title="t('common.refresh')">
          <RefreshCw :size="14" :class="{ spinning: loading }" />
        </button>
      </div>
    </div>

    <!-- Emergency Stale Interface Alert (always shown even if Tailscale is uninstalled!) -->
    <div v-if="status?.daeAudit?.staleIfaceDanger" class="ts-alert ts-alert-danger">
      <ShieldAlert :size="18" class="ts-alert-icon" />
      <div class="ts-alert-body">
        <strong>{{ t('ts.stale_danger_title') }}</strong>
        <p>{{ status.daeAudit.summary }}</p>
      </div>
      <button class="ts-btn-danger" :disabled="fixingGuard" @click="handleDaeGuard('clean_stale')">
        <Wrench :size="14" />
        <span>{{ t('ts.btn_clean_stale') }}</span>
      </button>
    </div>

    <!-- Not Installed Guided Box -->
    <div v-if="status && !status.installed" class="ts-empty-box">
      <div class="ts-empty-head">
        <Shield :size="18" class="ts-accent-icon" />
        <div>
          <div class="ts-empty-title">{{ t('ts.not_installed_title') }}</div>
          <p class="ts-empty-desc">{{ t('ts.not_installed_desc') }}</p>
        </div>
      </div>
      <div class="ts-cmd-row">
        <code class="ts-cmd-code">{{ status.installCommand }}</code>
        <button class="ts-btn-secondary" @click="copyText(status.installCommand)">
          <Copy :size="14" />
          <span>{{ t('common.copy') }}</span>
        </button>
        <button class="ts-btn-primary" :disabled="loading" @click="fetchStatus(true)">
          <RefreshCw :size="14" :class="{ spinning: loading }" />
          <span>{{ t('ts.btn_redetect') }}</span>
        </button>
      </div>
      <div class="ts-benefits-grid">
        <div class="ts-benefit">
          <strong>{{ t('ts.benefit_remote_t') }}</strong>
          <span>{{ t('ts.benefit_remote_d') }}</span>
        </div>
        <div class="ts-benefit">
          <strong>{{ t('ts.benefit_exit_t') }}</strong>
          <span>{{ t('ts.benefit_exit_d') }}</span>
        </div>
        <div class="ts-benefit">
          <strong>{{ t('ts.benefit_guard_t') }}</strong>
          <span>{{ t('ts.benefit_guard_d') }}</span>
        </div>
      </div>
    </div>

    <!-- Installed & Active Management Area -->
    <template v-else-if="status && status.installed">
      <!-- Self Node Info Bar -->
      <div v-if="status.self" class="ts-self-bar">
        <div class="ts-meta-item">
          <span class="ts-meta-label">{{ t('ts.node_name') }}</span>
          <span class="ts-meta-val mono">{{ status.self.dnsName || status.self.hostName }}</span>
        </div>
        <div class="ts-meta-item">
          <span class="ts-meta-label">{{ t('ts.node_ip') }}</span>
          <span class="ts-meta-val mono">{{ (status.self.tailscaleIps || []).join(', ') || '-' }}</span>
        </div>
        <div v-if="status.tailnetName" class="ts-meta-item">
          <span class="ts-meta-label">{{ t('ts.tailnet') }}</span>
          <span class="ts-meta-val">{{ status.tailnetName }}</span>
        </div>
        <div class="ts-meta-item">
          <span class="ts-meta-label">{{ t('ts.dae_iface') }}</span>
          <span class="ts-meta-val">
            {{ status.daeAudit.tailscale0InDae ? t('ts.iface_attached') : t('ts.iface_detached') }}
          </span>
        </div>
      </div>

      <!-- NeedsLogin QR Code Box -->
      <div v-if="status.backendState === 'NeedsLogin' && status.authUrl" class="ts-login-box">
        <img v-if="authQrDataUrl" :src="authQrDataUrl" alt="Tailscale Login QR" class="ts-qr-img" />
        <div class="ts-login-info">
          <div class="ts-login-title">{{ t('ts.login_qr_title') }}</div>
          <p class="ts-login-desc">{{ t('ts.login_qr_desc') }}</p>
          <div class="ts-login-actions">
            <a :href="status.authUrl" target="_blank" rel="noopener noreferrer" class="ts-btn-primary">
              <ExternalLink :size="14" />
              <span>{{ t('ts.open_login_url') }}</span>
            </a>
            <button class="ts-btn-secondary" @click="copyText(status.authUrl!)">
              <Copy :size="14" />
              <span>{{ t('common.copy') }}</span>
            </button>
          </div>
        </div>
      </div>

      <!-- dae × Tailscale Smart Coexistence Audit Card -->
      <div class="ts-audit-box" :class="`ts-audit-${status.daeAudit.status}`">
        <div class="ts-audit-head">
          <div class="ts-audit-title-wrap">
            <ShieldCheck v-if="status.daeAudit.status === 'ok'" :size="16" class="ts-c-ok" />
            <AlertTriangle v-else-if="status.daeAudit.status === 'warn'" :size="16" class="ts-c-warn" />
            <ShieldAlert v-else :size="16" class="ts-c-danger" />
            <div>
              <div class="ts-audit-title">{{ t('ts.guard_title') }}</div>
              <div class="ts-audit-summary">{{ status.daeAudit.summary }}</div>
            </div>
          </div>
          <div class="ts-audit-btns">
            <button
              v-if="status.daeAudit.canOneClickFix"
              class="ts-btn-primary"
              :disabled="fixingGuard"
              @click="handleDaeGuard('apply')"
            >
              <Wrench :size="14" />
              <span>{{ t('ts.btn_apply_guard') }}</span>
            </button>
            <button
              v-if="status.daeAudit.hasManagedRules || status.daeAudit.tailscale0InDae"
              class="ts-btn-ghost"
              :disabled="fixingGuard"
              @click="handleDaeGuard('remove')"
            >
              <span>{{ t('ts.btn_remove_guard') }}</span>
            </button>
          </div>
        </div>

        <div v-if="status.daeAudit.checks.length > 0" class="ts-checks-grid">
          <div v-for="chk in status.daeAudit.checks" :key="chk.id" class="ts-check-item">
            <CheckCircle2 v-if="chk.status === 'ok'" :size="14" class="ts-c-ok ts-chk-ico" />
            <AlertTriangle v-else-if="chk.status === 'warn'" :size="14" class="ts-c-warn ts-chk-ico" />
            <XCircle v-else :size="14" class="ts-c-danger ts-chk-ico" />
            <div class="ts-chk-body">
              <div class="ts-chk-title">{{ chk.title }}</div>
              <div class="ts-chk-detail">{{ chk.detail }}</div>
            </div>
          </div>
        </div>

        <!-- Auto-Reconcile Anti-Outage Toggle -->
        <div class="ts-reconcile-row">
          <div>
            <div class="ts-switch-t">{{ t('ts.auto_reconcile_t') }}</div>
            <div class="ts-switch-d">{{ t('ts.auto_reconcile_d') }}</div>
          </div>
          <label class="ts-toggle">
            <input
              type="checkbox"
              :checked="status.prefs.autoReconcile"
              @change="handleToggleAutoReconcile"
            />
            <span class="ts-slider"></span>
          </label>
        </div>
      </div>

      <!-- 3 Plain-Language Switches -->
      <div class="ts-controls">
        <!-- 1. Allow Tailscale in LAN-Only -->
        <div class="ts-switch-row">
          <div>
            <div class="ts-switch-t">{{ t('ts.allow_panel_t') }}</div>
            <div class="ts-switch-d">{{ t('ts.allow_panel_d') }}</div>
          </div>
          <label class="ts-toggle">
            <input type="checkbox" v-model="form.allowTailscalePanel" @change="handleToggleAllowPanel" />
            <span class="ts-slider"></span>
          </label>
        </div>

        <!-- 2. Home Subnet Router -->
        <div class="ts-field-block">
          <div class="ts-field-head">
            <div>
              <div class="ts-switch-t">{{ t('ts.subnet_t') }}</div>
              <div class="ts-switch-d">{{ t('ts.subnet_d') }}</div>
            </div>
          </div>
          <div class="ts-input-row">
            <input
              v-model="form.advertiseRoutes"
              type="text"
              class="ts-input mono"
              :placeholder="t('ts.subnet_ph')"
            />
          </div>
          <div v-if="status.detectedLanCidrs.length > 0" class="ts-chips">
            <span class="ts-chip-label">{{ t('ts.detected_lan') }}:</span>
            <button
              v-for="cidr in status.detectedLanCidrs"
              :key="cidr"
              type="button"
              class="ts-chip mono"
              @click="addDetectedCidr(cidr)"
            >
              + {{ cidr }}
            </button>
          </div>
        </div>

        <!-- 3. AI Exit Node + Route via dae eBPF -->
        <div class="ts-switch-row">
          <div>
            <div class="ts-switch-t">{{ t('ts.exit_node_t') }}</div>
            <div class="ts-switch-d">{{ t('ts.exit_node_d') }}</div>
          </div>
          <label class="ts-toggle">
            <input type="checkbox" v-model="form.advertiseExitNode" />
            <span class="ts-slider"></span>
          </label>
        </div>

        <div v-if="form.advertiseExitNode" class="ts-sub-switch">
          <div>
            <div class="ts-switch-t">{{ t('ts.exit_via_dae_t') }}</div>
            <div class="ts-switch-d">{{ t('ts.exit_via_dae_d') }}</div>
          </div>
          <label class="ts-toggle">
            <input type="checkbox" v-model="form.exitNodeProxyViaDae" />
            <span class="ts-slider"></span>
          </label>
        </div>

        <!-- Advanced (Headscale / AuthKey / DNS isolation) -->
        <button type="button" class="ts-adv-toggle" @click="showAdvanced = !showAdvanced">
          <component :is="showAdvanced ? ChevronUp : ChevronDown" :size="14" />
          <span>{{ t('ts.advanced_toggle') }}</span>
        </button>

        <div v-if="showAdvanced" class="ts-adv-panel">
          <div class="ts-adv-grid">
            <div class="ts-adv-field">
              <label>{{ t('ts.login_server_l') }}</label>
              <input v-model="form.loginServer" type="text" class="ts-input mono" placeholder="https://headscale.example.com" />
              <span class="ts-hint">{{ t('ts.login_server_h') }}</span>
            </div>
            <div class="ts-adv-field">
              <label>{{ t('ts.hostname_l') }}</label>
              <input v-model="form.hostname" type="text" class="ts-input mono" placeholder="daex-gateway" />
              <span class="ts-hint">{{ t('ts.hostname_h') }}</span>
            </div>
            <div class="ts-adv-field">
              <label>{{ t('ts.auth_key_l') }}</label>
              <input v-model="form.authKey" type="password" class="ts-input mono" placeholder="tskey-auth-..." />
              <span class="ts-hint">{{ t('ts.auth_key_h') }}</span>
            </div>
          </div>

          <div class="ts-switch-row" style="margin-top: 10px;">
            <div>
              <div class="ts-switch-t">{{ t('ts.accept_dns_t') }}</div>
              <div class="ts-switch-d ts-c-warn">{{ t('ts.accept_dns_d') }}</div>
            </div>
            <label class="ts-toggle">
              <input type="checkbox" v-model="form.acceptDns" />
              <span class="ts-slider"></span>
            </label>
          </div>
        </div>

        <!-- Action Bar -->
        <div class="ts-actions-bar">
          <button class="ts-btn-primary" :disabled="acting" @click="handleUp">
            <Power :size="14" />
            <span>{{ acting ? t('ts.btn_applying') : (status.backendState === 'Running' ? t('ts.btn_apply_up') : t('ts.btn_connect')) }}</span>
          </button>
          <button
            v-if="status.backendState === 'Running' || status.backendState === 'NeedsLogin'"
            class="ts-btn-secondary"
            :disabled="acting"
            @click="handleDown(false)"
          >
            <Power :size="14" />
            <span>{{ t('ts.btn_safe_down') }}</span>
          </button>
          <button
            v-if="status.backendState === 'Running'"
            class="ts-btn-ghost"
            :disabled="acting"
            @click="handleDown(true)"
          >
            <LogOut :size="14" />
            <span>{{ t('ts.btn_logout') }}</span>
          </button>
        </div>
      </div>

      <!-- Peers Table -->
      <div v-if="status.peers.length > 0" class="ts-peers-section">
        <div class="ts-section-title">
          <Laptop :size="14" />
          <span>{{ t('ts.peers_title', { count: status.peers.length }) }}</span>
        </div>
        <div class="ts-peers-list">
          <div v-for="p in status.peers" :key="p.id" class="ts-peer-row">
            <span class="ts-dot" :class="p.online ? 'ts-dot-on' : 'ts-dot-off'"></span>
            <div class="ts-peer-main">
              <span class="ts-peer-name">{{ p.hostName }}</span>
              <span class="ts-peer-os">{{ p.os }}</span>
            </div>
            <span class="ts-peer-ip mono">{{ p.tailscaleIp }}</span>
            <span class="ts-pill" :class="p.direct ? 'ts-badge-ok' : 'ts-badge-warn'">
              <Wifi :size="11" />
              {{ p.direct ? t('ts.link_direct') : `${t('ts.link_relay')}${p.relay ? ' · ' + p.relay : ''}` }}
            </span>
          </div>
        </div>
      </div>

      <!-- Reconcile Safety Events -->
      <div v-if="status.reconcileEvents.length > 0" class="ts-events-section">
        <div class="ts-section-title">{{ t('ts.events_title') }}</div>
        <div v-for="(ev, idx) in status.reconcileEvents.slice(0, 5)" :key="idx" class="ts-ev-row">
          <span class="ts-ev-time mono">{{ ev.time }}</span>
          <span class="ts-ev-msg" :class="`ts-c-${ev.severity}`">{{ ev.message }}</span>
        </div>
      </div>
    </template>
  </section>
</template>

<style scoped>
.ts-card {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 18px 20px;
  border-radius: var(--radius-lg);
  background: var(--bg-panel);
  border: 1px solid var(--border);
}

.ts-header-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.ts-card-title {
  display: flex;
  align-items: flex-start;
  gap: 10px;
}

.ts-card-title h3 {
  margin: 0;
  font-size: var(--fs-lg);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.ts-title-icon {
  color: var(--accent);
  flex-shrink: 0;
  margin-top: 2px;
}

.ts-subtitle {
  margin: 3px 0 0;
  font-size: var(--fs-xs);
  color: var(--text-3);
}

.ts-header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ts-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 9px;
  border-radius: 999px;
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
  border: 1px solid var(--border);
}

.ts-badge-ok {
  background: var(--ok-soft);
  color: var(--ok);
  border-color: var(--ok);
}

.ts-badge-warn {
  background: var(--warn-soft);
  color: var(--warn);
  border-color: var(--warn);
}

.ts-badge-danger {
  background: var(--err-soft);
  color: var(--err);
  border-color: var(--err);
}

.ts-badge-muted {
  background: var(--bg-hover);
  color: var(--text-2);
}

.ts-icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  border-radius: 6px;
  border: 1px solid var(--border);
  background: var(--bg-hover);
  color: var(--text-2);
  cursor: pointer;
}

.ts-icon-btn:hover {
  color: var(--text-1);
  border-color: var(--accent);
}

.ts-alert {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 14px;
  border-radius: 8px;
  border: 1px solid var(--err);
  background: var(--err-soft);
}

.ts-alert-icon {
  color: var(--err);
  flex-shrink: 0;
}

.ts-alert-body {
  flex: 1;
  font-size: var(--fs-sm);
}

.ts-alert-body strong {
  display: block;
  color: var(--err);
  margin-bottom: 2px;
}

.ts-alert-body p {
  margin: 0;
  color: var(--text-1);
  font-size: var(--fs-xs);
}

.ts-empty-box {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 14px;
  border-radius: 8px;
  background: var(--bg-inset);
  border: 1px solid var(--border);
}

.ts-empty-head {
  display: flex;
  align-items: flex-start;
  gap: 10px;
}

.ts-accent-icon {
  color: var(--accent);
  flex-shrink: 0;
  margin-top: 2px;
}

.ts-empty-title {
  font-size: var(--fs-sm);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.ts-empty-desc {
  margin: 3px 0 0;
  font-size: var(--fs-xs);
  color: var(--text-2);
  line-height: 1.5;
}

.ts-cmd-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.ts-cmd-code {
  flex: 1;
  min-width: 240px;
  padding: 8px 12px;
  border-radius: 6px;
  background: var(--bg-code);
  border: 1px solid var(--border);
  font-family: var(--font-mono);
  font-size: var(--fs-xs);
  color: var(--text-1);
  overflow-x: auto;
}

.ts-benefits-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
}

.ts-benefit {
  padding: 10px;
  border-radius: 6px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.ts-benefit strong {
  font-size: var(--fs-xs);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.ts-benefit span {
  font-size: var(--fs-xs);
  color: var(--text-3);
  line-height: 1.45;
}

.ts-self-bar {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
  gap: 10px;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--bg-inset);
  border: 1px solid var(--border);
}

.ts-meta-item {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.ts-meta-label {
  font-size: var(--fs-xs);
  color: var(--text-3);
}

.ts-meta-val {
  font-size: var(--fs-sm);
  font-weight: var(--fw-medium);
  color: var(--text-1);
  word-break: break-all;
}

.ts-login-box {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 14px;
  border-radius: 8px;
  background: var(--accent-soft);
  border: 1px solid var(--accent);
  flex-wrap: wrap;
}

.ts-qr-img {
  width: 136px;
  height: 136px;
  border-radius: 8px;
  border: 1px solid var(--border);
  flex-shrink: 0;
}

.ts-login-info {
  flex: 1;
  min-width: 220px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ts-login-title {
  font-size: var(--fs-md);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.ts-login-desc {
  margin: 0;
  font-size: var(--fs-xs);
  color: var(--text-2);
}

.ts-login-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.ts-audit-box {
  padding: 12px 14px;
  border-radius: 8px;
  border: 1px solid var(--border);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.ts-audit-danger {
  border-color: var(--err);
}

.ts-audit-warn {
  border-color: var(--warn);
}

.ts-audit-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.ts-audit-title-wrap {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  flex: 1;
}

.ts-audit-title {
  font-size: var(--fs-sm);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.ts-audit-summary {
  font-size: var(--fs-xs);
  color: var(--text-2);
  margin-top: 2px;
}

.ts-audit-btns {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.ts-checks-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 8px;
}

.ts-check-item {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 8px 10px;
  border-radius: 6px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
}

.ts-chk-ico {
  flex-shrink: 0;
  margin-top: 2px;
}

.ts-chk-title {
  font-size: var(--fs-xs);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.ts-chk-detail {
  font-size: var(--fs-xs);
  color: var(--text-3);
  margin-top: 2px;
  line-height: 1.4;
}

.ts-reconcile-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-top: 10px;
  border-top: 1px solid var(--border);
}

.ts-controls {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.ts-switch-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.ts-sub-switch {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--accent-soft);
  border: 1px solid var(--accent);
}

.ts-switch-t {
  font-size: var(--fs-sm);
  font-weight: var(--fw-medium);
  color: var(--text-1);
}

.ts-switch-d {
  font-size: var(--fs-xs);
  color: var(--text-3);
  margin-top: 2px;
}

.ts-toggle {
  position: relative;
  display: inline-block;
  width: 38px;
  height: 20px;
  flex-shrink: 0;
  cursor: pointer;
}

.ts-toggle input {
  opacity: 0;
  width: 0;
  height: 0;
}

.ts-slider {
  position: absolute;
  inset: 0;
  background: var(--border-strong);
  border-radius: 999px;
  transition: background var(--dur) var(--ease);
}

.ts-slider::before {
  content: '';
  position: absolute;
  width: 14px;
  height: 14px;
  left: 3px;
  top: 3px;
  border-radius: 999px;
  background: var(--text-on-accent);
  transition: transform var(--dur) var(--ease);
}

.ts-toggle input:checked + .ts-slider {
  background: var(--accent);
}

.ts-toggle input:checked + .ts-slider::before {
  transform: translateX(18px);
}

.ts-field-block {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ts-input-row {
  display: flex;
  gap: 8px;
}

.ts-input {
  width: 100%;
  max-width: 440px;
  height: 32px;
  padding: 0 10px;
  border-radius: 6px;
  border: 1px solid var(--border);
  background: var(--bg-inset);
  color: var(--text-1);
  font-size: var(--fs-sm);
  outline: none;
}

.ts-input:focus {
  border-color: var(--accent);
}

.ts-chips {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.ts-chip-label {
  font-size: var(--fs-xs);
  color: var(--text-3);
}

.ts-chip {
  padding: 2px 8px;
  border-radius: 999px;
  border: 1px solid var(--border);
  background: var(--bg-hover);
  color: var(--accent);
  font-size: var(--fs-xs);
  cursor: pointer;
}

.ts-chip:hover {
  border-color: var(--accent);
}

.ts-adv-toggle {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  align-self: flex-start;
  background: transparent;
  border: none;
  color: var(--text-2);
  font-size: var(--fs-xs);
  cursor: pointer;
  padding: 4px 0;
}

.ts-adv-toggle:hover {
  color: var(--text-1);
}

.ts-adv-panel {
  padding: 12px;
  border-radius: 8px;
  background: var(--bg-inset);
  border: 1px solid var(--border);
}

.ts-adv-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
}

.ts-adv-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.ts-adv-field label {
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
  color: var(--text-2);
}

.ts-hint {
  font-size: var(--fs-xs);
  color: var(--text-3);
}

.ts-actions-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding-top: 4px;
}

.ts-btn-primary,
.ts-btn-secondary,
.ts-btn-danger,
.ts-btn-ghost {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 7px 12px;
  border-radius: 6px;
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
  cursor: pointer;
  text-decoration: none;
  border: 1px solid transparent;
}

.ts-btn-primary {
  background: var(--accent);
  color: var(--text-on-accent);
}

.ts-btn-secondary {
  background: var(--bg-hover);
  color: var(--text-1);
  border-color: var(--border);
}

.ts-btn-danger {
  background: var(--err);
  color: var(--text-on-accent);
}

.ts-btn-ghost {
  background: transparent;
  color: var(--text-2);
  border-color: var(--border);
}

.ts-btn-primary:disabled,
.ts-btn-secondary:disabled,
.ts-btn-danger:disabled,
.ts-btn-ghost:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}

.ts-peers-section,
.ts-events-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-top: 10px;
  border-top: 1px solid var(--border);
}

.ts-section-title {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--fs-xs);
  font-weight: var(--fw-semibold);
  color: var(--text-2);
}

.ts-peers-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ts-peer-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 7px 10px;
  border-radius: 6px;
  background: var(--bg-inset);
  border: 1px solid var(--border);
  font-size: var(--fs-xs);
}

.ts-dot {
  width: 7px;
  height: 7px;
  border-radius: 999px;
  flex-shrink: 0;
}

.ts-dot-on {
  background: var(--ok);
}

.ts-dot-off {
  background: var(--text-3);
}

.ts-peer-main {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.ts-peer-name {
  font-weight: var(--fw-medium);
  color: var(--text-1);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ts-peer-os {
  color: var(--text-3);
}

.ts-peer-ip {
  color: var(--text-2);
}

.ts-ev-row {
  display: flex;
  align-items: baseline;
  gap: 10px;
  font-size: var(--fs-xs);
}

.ts-ev-time {
  color: var(--text-3);
  flex-shrink: 0;
}

.ts-c-ok {
  color: var(--ok);
}

.ts-c-warn {
  color: var(--warn);
}

.ts-c-danger {
  color: var(--err);
}

.mono {
  font-family: var(--font-mono);
}

.spinning {
  animation: ts-spin 0.9s linear infinite;
}

@keyframes ts-spin {
  to {
    transform: rotate(360deg);
  }
}

@media (max-width: 768px) {
  .ts-benefits-grid,
  .ts-checks-grid,
  .ts-adv-grid {
    grid-template-columns: 1fr;
  }
}
</style>
