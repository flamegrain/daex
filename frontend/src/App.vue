<script setup lang="ts">
import { ref, watch, computed, onMounted, onUnmounted, defineAsyncComponent } from 'vue'
import { apiFetch } from './utils/apiClient'
import {
  Home,
  FileCode2,
  Activity,
  Server,
  Settings,
  RefreshCw,
  GitFork,
  Wand2,
  LogOut,
  Lock,
  ShieldAlert,
  Menu,
  X,
  RotateCcw,
  CheckCircle2,
  Sun,
  Moon,
  Languages,
  Search,
  PanelLeftOpen,
  PanelLeftClose,
  Network,
  MonitorSmartphone,
  ShieldCheck,
  Wifi,
  Globe,
  Sparkles,
  Database
} from 'lucide-vue-next'
const QuickSetupView = defineAsyncComponent(() => import('./views/QuickSetupView.vue'))
const ConfigView = defineAsyncComponent(() => import('./views/ConfigView.vue'))
const RoutingView = defineAsyncComponent(() => import('./views/RoutingView.vue'))
const DashboardView = defineAsyncComponent(() => import('./views/DashboardView.vue'))
const SimpleHomeView = defineAsyncComponent(() => import('./views/SimpleHomeView.vue'))
const NetworkView = defineAsyncComponent(() => import('./views/NetworkView.vue'))
const NodesView = defineAsyncComponent(() => import('./views/NodesView.vue'))
const DevicesView = defineAsyncComponent(() => import('./views/DevicesView.vue'))
const MosDNSView = defineAsyncComponent(() => import('./views/MosDNSView.vue'))
const IpGuardView = defineAsyncComponent(() => import('./views/IpGuardView.vue'))
const OpsView = defineAsyncComponent(() => import('./views/OpsView.vue'))
const SettingsView = defineAsyncComponent(() => import('./views/SettingsView.vue'))
import type { OpsSubTab } from './views/OpsView.vue'
import { t, theme, lang, applyTheme, toggleTheme, setLang, LOCALE_REGISTRY, isSystemUpdating, hasUnsavedChanges, type LangType } from './composables/useSettings'
import { askConfirm } from './composables/useToast'
import { useVisibilityPolling } from './composables/useVisibilityPolling'
import GlobalFeedback from './components/GlobalFeedback.vue'
import CommandPalette, { type PaletteItem } from './components/CommandPalette.vue'
import DomainDiagDrawer from './components/DomainDiagDrawer.vue'
import GatewaySwitcherModal from './components/GatewaySwitcherModal.vue'

type Tab = 'home' | 'quick-setup' | 'network' | 'devices' | 'mosdns' | 'nodes' | 'routing' | 'guard' | 'config' | 'ops' | 'settings'
type AnyTabTarget = Tab | 'logs' | 'service' | 'update'

const validTabs: Tab[] = ['home', 'quick-setup', 'network', 'devices', 'mosdns', 'nodes', 'routing', 'guard', 'config', 'ops', 'settings']
const opsSubTab = ref<OpsSubTab>('service')

function resolveHashTarget(raw: string): { tab: Tab; sub?: OpsSubTab } {
  const clean = raw.replace(/^#\/?/, '')
  if (clean === 'service' || clean === 'logs' || clean === 'update') {
    return { tab: 'ops', sub: clean }
  }
  if (validTabs.includes(clean as Tab)) {
    return { tab: clean as Tab }
  }
  return { tab: 'home' }
}

const initialTarget = resolveHashTarget(typeof window !== 'undefined' ? window.location.hash : '')
const activeTab = ref<Tab>(initialTarget.tab)
if (initialTarget.sub) opsSubTab.value = initialTarget.sub

// UI Mode: 'pro' (full sidebar console) | 'simple' (consumer 4-card travel-router home)
const UI_MODE_KEY = 'daex_ui_mode'
const uiMode = ref<'pro' | 'simple'>(
  typeof localStorage !== 'undefined' && localStorage.getItem(UI_MODE_KEY) === 'simple' ? 'simple' : 'pro'
)
function setUiMode(mode: 'pro' | 'simple') {
  uiMode.value = mode
  try {
    localStorage.setItem(UI_MODE_KEY, mode)
  } catch (_) {}
}

// Host OS capabilities for progressive Router / Wi-Fi UI
const osCaps = ref<{
  initSystem: string
  isOpenWrt: boolean
  hasWifi: boolean
  canManageWan: boolean
  deviceRole: string
}>({
  initSystem: 'systemd',
  isOpenWrt: false,
  hasWifi: false,
  canManageWan: false,
  deviceRole: 'gateway'
})

async function fetchOSCapabilities() {
  try {
    const res = await apiFetch('/api/os/capabilities')
    if (res.ok) {
      const data = await res.json()
      if (data.capabilities) {
        osCaps.value = data.capabilities
      }
    }
  } catch (_) {}
}

function syncLocationHash() {
  if (typeof window === 'undefined') return
  const desired = activeTab.value === 'ops' ? opsSubTab.value : activeTab.value
  if (window.location.hash.replace(/^#\/?/, '') !== desired) {
    window.location.hash = `#${desired}`
  }
}

if (typeof window !== 'undefined') {
  watch([activeTab, opsSubTab], () => syncLocationHash())

  window.addEventListener('hashchange', async () => {
    const next = resolveHashTarget(window.location.hash)
    const changed = activeTab.value !== next.tab || (next.sub && opsSubTab.value !== next.sub)
    if (changed) {
      if (isSystemUpdating.value && activeTab.value === 'ops' && opsSubTab.value === 'update' && !(next.tab === 'ops' && next.sub === 'update')) {
        const confirmed = await askConfirm(t('app.confirm_leave_updating'), t('app.leave_updating_title'))
        if (!confirmed) {
          window.location.hash = '#update'
          return
        }
        isSystemUpdating.value = false
      }
      if (hasUnsavedChanges.value && activeTab.value !== next.tab) {
        const confirmed = await askConfirm(t('app.confirm_leave_unsaved'), t('app.leave_unsaved_title'))
        if (!confirmed) {
          syncLocationHash()
          return
        }
        hasUnsavedChanges.value = false
      }
      activeTab.value = next.tab
      if (next.sub) opsSubTab.value = next.sub
    }
  })
}
const daeStatus = ref<Record<string, any> | null>(null)
const backendHealth = ref<Record<string, any> | null>(null)
const currentRoutingMode = ref<'rule' | 'global' | 'direct'>('rule')
const loadingStatus = ref(false)
const mobileMenuOpen = ref(false)
const langMenuOpen = ref(false)
const langMenuRef = ref<HTMLElement | null>(null)

async function pickLocale(code: LangType) {
  langMenuOpen.value = false
  await setLang(code)
}

function onDocClickCloseLangMenu(e: MouseEvent) {
  if (!langMenuOpen.value) return
  if (langMenuRef.value && !langMenuRef.value.contains(e.target as Node)) {
    langMenuOpen.value = false
  }
}

// Navigation rail: collapsed icon rail (56px) by default, expandable to 200px with labels
const RAIL_KEY = 'daex_rail_expanded'
const railExpanded = ref(typeof localStorage !== 'undefined' && localStorage.getItem(RAIL_KEY) === '1')
watch(railExpanded, (v) => {
  try {
    localStorage.setItem(RAIL_KEY, v ? '1' : '0')
  } catch (_) {
    // ignore storage errors (private mode)
  }
})

interface NavEntry {
  tab: Tab
  icon: any
  labelKey: string
}
const navGroups = computed<{ titleKey: string; items: NavEntry[] }[]>(() => [
  {
    titleKey: 'nav.section.overview',
    items: [
      { tab: 'home', icon: Home, labelKey: 'nav.home' },
      { tab: 'quick-setup', icon: Wand2, labelKey: 'nav.quick_setup' }
    ]
  },
  {
    titleKey: 'nav.section.network',
    items: [
      { tab: 'network', icon: osCaps.value.hasWifi ? Wifi : Globe, labelKey: 'nav.network' },
      { tab: 'devices', icon: MonitorSmartphone, labelKey: 'nav.devices' },
      { tab: 'mosdns', icon: Database, labelKey: 'nav.mosdns' }
    ]
  },
  {
    titleKey: 'nav.section.proxy',
    items: [
      { tab: 'nodes', icon: Server, labelKey: 'nav.nodes' },
      { tab: 'routing', icon: GitFork, labelKey: 'nav.routing' },
      { tab: 'guard', icon: ShieldCheck, labelKey: 'nav.guard' },
      { tab: 'config', icon: FileCode2, labelKey: 'nav.config' }
    ]
  },
  {
    titleKey: 'nav.section.system',
    items: [
      { tab: 'ops', icon: Activity, labelKey: 'nav.ops' },
      { tab: 'settings', icon: Settings, labelKey: 'nav.settings' }
    ]
  }
])

const paletteRef = ref<InstanceType<typeof CommandPalette> | null>(null)
const gwSwitcherRef = ref<InstanceType<typeof GatewaySwitcherModal> | null>(null)
const diagDrawerRef = ref<InstanceType<typeof DomainDiagDrawer> | null>(null)
const paletteItems = computed<PaletteItem[]>(() => [
  ...navGroups.value.flatMap((g) =>
    g.items.map((it) => ({
      id: `nav-${it.tab}`,
      label: t(it.labelKey),
      group: 'pages' as const,
      keywords: it.tab,
      run: () => selectTab(it.tab)
    }))
  ),
  { id: 'nav-ops-service', label: t('nav.service'), group: 'pages' as const, keywords: 'service systemd procd doctor', run: () => selectTab('service') },
  { id: 'nav-ops-logs', label: t('nav.logs'), group: 'pages' as const, keywords: 'logs journal logread', run: () => selectTab('logs') },
  { id: 'nav-ops-update', label: t('nav.update'), group: 'pages' as const, keywords: 'update upgrade geodata', run: () => selectTab('update') },
  {
    id: 'act-simple-mode',
    label: uiMode.value === 'simple' ? t('nav.switch_pro_mode') : t('nav.switch_simple_mode'),
    group: 'actions',
    keywords: 'simple pro mode easy router',
    run: () => setUiMode(uiMode.value === 'simple' ? 'pro' : 'simple')
  },
  { id: 'act-diag', label: t('diag.drawer_title'), group: 'actions', keywords: 'domain dns route diag diagnose test', run: () => diagDrawerRef.value?.show() },
  { id: 'act-refresh', label: t('status.refresh'), group: 'actions', keywords: 'refresh status', run: () => refreshDaeStatus() },
  { id: 'act-theme', label: t('app.toggle_theme_tip'), group: 'actions', keywords: 'theme dark light', run: () => toggleTheme() },
  ...LOCALE_REGISTRY.map((loc) => ({
    id: `act-lang-${loc.code}`,
    label: `${loc.flag} ${loc.nativeName} (${loc.englishName})`,
    group: 'actions' as const,
    keywords: `language lang ${loc.code} ${loc.nativeName} ${loc.englishName} ${loc.aliases.join(' ')}`,
    run: () => void setLang(loc.code)
  })),
  { id: 'act-rail', label: railExpanded.value ? t('rail.collapse') : t('rail.expand'), group: 'actions', keywords: 'sidebar', run: () => (railExpanded.value = !railExpanded.value) },
  { id: 'act-logout', label: t('auth.logout_tip', { user: authUsername.value }), group: 'actions', keywords: 'logout sign out', run: () => handleLogout() }
])

const serviceActive = computed(() => daeStatus.value?.ActiveState === 'active')
const daeVersionText = computed(
  () =>
    daeStatus.value?.runningVersion ||
    daeStatus.value?.installedVersion ||
    daeStatus.value?.version?.split(' ')[2] ||
    '—'
)
const daexVersionText = computed(() => backendHealth.value?.version || daeStatus.value?.daexVersion || '—')
const statusTooltip = computed(
  () =>
    `dae.service: ${daeStatus.value?.ActiveState || 'unknown'} · dae ${daeVersionText.value} · daeX ${daexVersionText.value} · ${
      isMock.value ? t('status.env.mock') : t('status.env.prod')
    }`
)

// Auth state
const authChecked = ref(false)
const authenticated = ref(false)
const authUsername = ref('admin')
const isDefaultPassword = ref(false)
const loginUsername = ref('admin')
const loginPassword = ref('')
const loginError = ref('')
const loggingIn = ref(false)

// Global Safe Apply 30s Rollback state
interface RollbackStatus {
  active: boolean
  rollbackId?: string
  remainingSec?: number
  backupFile?: string
}
const rollbackStatus = ref<RollbackStatus>({ active: false })
const rollbackActionBusy = ref(false)
let rollbackTimer: any = null

async function selectTab(target: AnyTabTarget) {
  let nextTab: Tab = target === 'service' || target === 'logs' || target === 'update' ? 'ops' : target
  let nextSub: OpsSubTab | null = target === 'service' || target === 'logs' || target === 'update' ? target : null

  if (uiMode.value === 'simple') {
    setUiMode('pro')
  }

  if (activeTab.value === nextTab && (!nextSub || opsSubTab.value === nextSub)) {
    mobileMenuOpen.value = false
    return
  }
  if (isSystemUpdating.value && activeTab.value === 'ops' && opsSubTab.value === 'update' && !(nextTab === 'ops' && nextSub === 'update')) {
    const confirmed = await askConfirm(t('app.confirm_leave_updating'), t('app.leave_updating_title'))
    if (!confirmed) {
      return
    }
    isSystemUpdating.value = false
  }
  if (hasUnsavedChanges.value && activeTab.value !== nextTab) {
    const confirmed = await askConfirm(t('app.confirm_leave_unsaved'), t('app.leave_unsaved_title'))
    if (!confirmed) {
      return
    }
    hasUnsavedChanges.value = false
  }
  activeTab.value = nextTab
  if (nextSub) {
    opsSubTab.value = nextSub
  }
  mobileMenuOpen.value = false
}

const isMock = computed(() => {
  if (daeStatus.value?.isMock !== undefined) {
    return Boolean(daeStatus.value.isMock)
  }
  const cfg = daeStatus.value?.config || ''
  return cfg.toLowerCase().includes('mock')
})

async function checkAuth() {
  try {
    const res = await apiFetch('/api/auth/me')
    if (res.ok) {
      const data = await res.json()
      authenticated.value = Boolean(data.authenticated)
      authUsername.value = data.username || 'admin'
      isDefaultPassword.value = Boolean(data.isDefaultPassword)
      if (authenticated.value) {
        refreshDaeStatus()
        pollRollbackStatus()
      }
    }
  } catch (e) {
    console.error('Auth check failed:', e)
  } finally {
    authChecked.value = true
  }
}

async function handleLogin() {
  loginError.value = ''
  if (!loginUsername.value.trim() || !loginPassword.value) {
    loginError.value = t('auth.err_empty')
    return
  }
  loggingIn.value = true
  try {
    const res = await apiFetch('/api/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        username: loginUsername.value.trim(),
        password: loginPassword.value
      })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      authenticated.value = true
      authUsername.value = data.username || loginUsername.value.trim()
      isDefaultPassword.value = Boolean(data.isDefaultPassword)
      loginPassword.value = ''
      refreshDaeStatus()
      pollRollbackStatus()
    } else {
      loginError.value = data.error || t('auth.err_failed')
    }
  } catch (e: any) {
    loginError.value = t('common.request_failed', { error: e?.message || e })
  } finally {
    loggingIn.value = false
  }
}

async function handleLogout() {
  try {
    await apiFetch('/api/auth/logout', { method: 'POST' })
  } catch (_) {
    // ignore
  }
  authenticated.value = false
  loginPassword.value = ''
}

async function pollRollbackStatus() {
  if (!authenticated.value) return
  try {
    const res = await apiFetch('/api/config/rollback-status')
    if (res.ok) {
      const data = await res.json()
      rollbackStatus.value = {
        active: Boolean(data.pending || data.active),
        rollbackId: data.rollbackId,
        remainingSec: data.remainingSeconds ?? data.remainingSec ?? 0,
        backupFile: data.backupFile
      }
    }
  } catch (_) {
    // ignore transient network glitches while reloading
  }
}

async function confirmSafeApply() {
  rollbackActionBusy.value = true
  try {
    const res = await apiFetch('/api/config/confirm-apply', { method: 'POST' })
    if (res.ok) {
      rollbackStatus.value = { active: false }
    }
  } finally {
    rollbackActionBusy.value = false
  }
}

async function cancelSafeApply() {
  rollbackActionBusy.value = true
  try {
    const res = await apiFetch('/api/config/cancel-apply', { method: 'POST' })
    if (res.ok) {
      rollbackStatus.value = { active: false }
      refreshDaeStatus()
    }
  } finally {
    rollbackActionBusy.value = false
  }
}

async function refreshDaeStatus(signal?: AbortSignal) {
  if (!authenticated.value) return
  loadingStatus.value = true
  try {
    const [statusRes, healthRes, modeRes] = await Promise.all([
      apiFetch('/api/dae/status', { signal }),
      apiFetch('/api/health', { signal }),
      apiFetch('/api/routing/mode', { signal })
    ])
    if (statusRes.status === 401) {
      authenticated.value = false
      return
    }
    if (statusRes.ok) daeStatus.value = await statusRes.json()
    if (healthRes.ok) backendHealth.value = await healthRes.json()
    if (modeRes.ok) {
      const mData = await modeRes.json()
      if (mData?.state?.mode) {
        currentRoutingMode.value = mData.state.mode
      }
    }
  } catch (e: any) {
    if (e?.name !== 'AbortError') {
      console.error('Failed to get status:', e)
    }
  } finally {
    loadingStatus.value = false
  }
}

function onOpenDomainDiagEvent(e: Event) {
  const detail = (e as CustomEvent)?.detail
  diagDrawerRef.value?.show(typeof detail === 'string' ? detail : undefined)
}

function onRoutingModeChangedEvent(e: Event) {
  const detail = (e as CustomEvent)?.detail
  if (detail?.mode) {
    currentRoutingMode.value = detail.mode
  }
}

function onRollbackStartedEvent() {
  pollRollbackStatus()
}

function onSessionExpiredEvent() {
  if (authenticated.value) {
    authenticated.value = false
    loginError.value = t('auth.session_expired')
  }
}

useVisibilityPolling(
  async (signal) => {
    await refreshDaeStatus(signal)
  },
  {
    intervalMs: 15000,
    immediate: false,
    shouldRun: () => authenticated.value
  }
)

function onBeforeUnloadGuard(e: BeforeUnloadEvent) {
  if (hasUnsavedChanges.value) {
    e.preventDefault()
    e.returnValue = t('app.confirm_leave_unsaved')
  }
}

onMounted(() => {
  applyTheme(theme.value)
  checkAuth()
  fetchOSCapabilities()
  window.addEventListener('daex-rollback-started', onRollbackStartedEvent)
  window.addEventListener('daex-session-expired', onSessionExpiredEvent)
  window.addEventListener('daex-open-domain-diag', onOpenDomainDiagEvent)
  window.addEventListener('daex-routing-mode-changed', onRoutingModeChangedEvent)
  window.addEventListener('beforeunload', onBeforeUnloadGuard)
  document.addEventListener('click', onDocClickCloseLangMenu)
  rollbackTimer = setInterval(() => {
    if (rollbackStatus.value.active) {
      pollRollbackStatus()
    }
  }, 1000)
})

onUnmounted(() => {
  window.removeEventListener('daex-rollback-started', onRollbackStartedEvent)
  window.removeEventListener('daex-session-expired', onSessionExpiredEvent)
  window.removeEventListener('daex-open-domain-diag', onOpenDomainDiagEvent)
  window.removeEventListener('daex-routing-mode-changed', onRoutingModeChangedEvent)
  window.removeEventListener('beforeunload', onBeforeUnloadGuard)
  document.removeEventListener('click', onDocClickCloseLangMenu)
  if (rollbackTimer) clearInterval(rollbackTimer)
})
</script>

<template>
  <!-- Auth Gate: Login Screen -->
  <div v-if="authChecked && !authenticated" class="login-screen">
    <div class="login-card">
      <div class="login-brand">
        <img src="/logo.svg" alt="daeX" class="login-logo" />
        <div>
          <h1>daeX</h1>
          <p>{{ t('auth.subtitle') }}</p>
        </div>
      </div>

      <form class="login-form" @submit.prevent="handleLogin">
        <div class="ui-field">
          <label>{{ t('auth.username') }}</label>
          <input
            v-model="loginUsername"
            class="ui-input"
            type="text"
            placeholder="admin"
            autocomplete="username"
            autofocus
          />
        </div>

        <div class="ui-field">
          <label>{{ t('auth.password') }}</label>
          <input
            v-model="loginPassword"
            class="ui-input"
            type="password"
            :placeholder="t('auth.password_ph')"
            autocomplete="current-password"
          />
        </div>

        <div v-if="loginError" class="ui-alert err">
          <ShieldAlert :size="14" />
          <span>{{ loginError }}</span>
        </div>

        <button type="submit" class="ui-btn primary login-submit" :disabled="loggingIn">
          <Lock :size="14" />
          <span>{{ loggingIn ? t('auth.signing_in') : t('auth.sign_in') }}</span>
        </button>
      </form>

      <div class="login-hint">
        {{ t('auth.default_hint_prefix') }} <code>admin</code> / <code>admin123</code>{{ t('auth.default_hint_suffix') }}
      </div>
    </div>
  </div>

  <!-- Main App Layout -->
  <div v-else-if="authChecked && authenticated" class="app-layout" :class="{ 'is-simple-mode': uiMode === 'simple' }">
    <!-- Simple Mode (Consumer 4-card travel-router home, hides pro sidebar) -->
    <template v-if="uiMode === 'simple'">
      <div class="simple-shell">
        <header class="simple-topbar">
          <div class="simple-brand">
            <img src="/logo.svg" alt="daeX" class="rail-logo" />
            <span class="rail-brand-name">daeX OS</span>
            <span class="simple-mode-pill">{{ t('nav.simple_mode_badge') }}</span>
          </div>
          <div class="simple-top-actions">
            <button class="ui-btn ghost btn-sm" @click="toggleTheme" :title="t('app.toggle_theme_tip')">
              <Sun v-if="theme === 'dark'" :size="15" />
              <Moon v-else :size="15" />
            </button>
            <button class="ui-btn secondary btn-sm" @click="setUiMode('pro')">
              <PanelLeftOpen :size="14" />
              <span>{{ t('nav.switch_pro_mode') }}</span>
            </button>
          </div>
        </header>
        <main class="simple-workspace">
          <SimpleHomeView
            @open-pro="(tab?: string) => { setUiMode('pro'); if (tab) selectTab(tab as AnyTabTarget) }"
          />
        </main>
      </div>
    </template>

    <!-- Pro Mode (Full Plan A 4-group 10-item Navigation Rail) -->
    <template v-else>
    <!-- Mobile Top Header (< 768px) -->
    <div class="mobile-topbar">
      <button class="ui-btn icon ghost" @click="mobileMenuOpen = !mobileMenuOpen" aria-label="Toggle menu">
        <X v-if="mobileMenuOpen" :size="16" />
        <Menu v-else :size="16" />
      </button>
      <div class="mobile-brand">
        <img src="/logo.svg" alt="daeX" />
        <span>daeX</span>
      </div>
      <div class="mobile-top-right">
        <button class="ui-btn icon ghost" @click="setUiMode('simple')" :title="t('nav.switch_simple_mode')">
          <Sparkles :size="15" />
        </button>
        <span class="ui-status t-small">
          <span class="ui-dot" :class="serviceActive ? 'ok' : 'err'"></span>
          {{ daeStatus?.ActiveState || 'unknown' }}
        </span>
      </div>
    </div>

    <div v-if="mobileMenuOpen" class="mobile-backdrop" @click="mobileMenuOpen = false"></div>

    <!-- Navigation Rail -->
    <aside class="rail" :class="{ expanded: railExpanded || mobileMenuOpen, open: mobileMenuOpen }">
      <div class="rail-brand">
        <img src="/logo.svg" alt="daeX" class="rail-logo" />
        <div class="rail-brand-text">
          <span class="rail-brand-name">daeX</span>
          <span class="rail-brand-sub">{{ t('brand.sub') }}</span>
        </div>
      </div>

      <nav class="rail-nav">
        <div v-for="(group, gi) in navGroups" :key="group.titleKey" class="rail-group">
          <div class="rail-group-title">{{ t(group.titleKey) }}</div>
          <div v-if="gi > 0" class="rail-divider"></div>
          <button
            v-for="item in group.items"
            :key="item.tab"
            class="rail-item"
            :class="{ active: activeTab === item.tab }"
            :data-tip="t(item.labelKey)"
            :aria-label="t(item.labelKey)"
            @click="selectTab(item.tab)"
          >
            <component :is="item.icon" :size="16" class="rail-icon" />
            <span class="rail-label">{{ t(item.labelKey) }}</span>
            <span v-if="item.tab === 'home' && currentRoutingMode !== 'rule'" class="rail-tag" :class="currentRoutingMode === 'direct' ? 'warn' : ''">
              {{ currentRoutingMode === 'global' ? t('dashboard.mode_global') : t('dashboard.mode_direct') }}
            </span>
            <span v-if="item.tab === 'quick-setup'" class="rail-tag">{{ t('nav.recommended') }}</span>
            <span v-if="item.tab === 'config' && isMock" class="rail-tag neutral">mock</span>
          </button>
        </div>
      </nav>

      <div class="rail-foot">
        <!-- Service status -->
        <button
          class="rail-status"
          :data-tip="statusTooltip"
          :title="t('status.refresh')"
          :disabled="loadingStatus"
          @click="() => refreshDaeStatus()"
        >
          <span class="ui-dot" :class="serviceActive ? 'ok' : 'err'"></span>
          <span class="rail-status-text">
            <span class="rail-status-name">{{ osCaps.initSystem === 'procd' ? 'dae (procd)' : 'dae.service' }}</span>
            <span class="rail-status-state" :class="serviceActive ? 't-ok' : 't-err'">
              {{ daeStatus?.ActiveState || 'unknown' }}
            </span>
          </span>
          <RefreshCw :size="14" class="rail-status-refresh" :class="{ spin: loadingStatus }" />
        </button>
        <div class="rail-meta">
          <div><span>dae</span><span class="mono">{{ daeVersionText }}</span></div>
          <div><span>daeX</span><span class="mono">{{ daexVersionText }}</span></div>
          <div>
            <span>{{ t('status.env') }}</span>
            <span :class="isMock ? 't-accent' : 't-ok'">{{ isMock ? t('status.env.mock') : t('status.env.prod') }}</span>
          </div>
        </div>

        <div class="rail-tools">
          <button class="rail-tool" :data-tip="t('nav.switch_simple_mode')" :aria-label="t('nav.switch_simple_mode')" @click="setUiMode('simple')">
            <Sparkles :size="16" />
          </button>
          <button class="rail-tool" :data-tip="t('gateways.title')" :aria-label="t('gateways.title')" @click="gwSwitcherRef?.show()">
            <Network :size="16" />
          </button>
          <button class="rail-tool" :data-tip="t('palette.open')" :aria-label="t('palette.open')" @click="paletteRef?.show()">
            <Search :size="16" />
          </button>
          <button class="rail-tool" :data-tip="t('app.toggle_theme_tip')" :aria-label="t('app.toggle_theme_tip')" @click="toggleTheme">
            <Sun v-if="theme === 'dark'" :size="16" />
            <Moon v-else :size="16" />
          </button>
          <div ref="langMenuRef" class="rail-lang-wrap">
            <button
              class="rail-tool"
              :class="{ active: langMenuOpen }"
              :data-tip="t('app.toggle_lang_tip')"
              :aria-label="t('app.toggle_lang_tip')"
              @click.stop="langMenuOpen = !langMenuOpen"
            >
              <Languages :size="16" />
            </button>
            <div v-if="langMenuOpen" class="rail-lang-popover" role="menu">
              <button
                v-for="loc in LOCALE_REGISTRY"
                :key="loc.code"
                type="button"
                class="lang-pop-item"
                :class="{ active: lang === loc.code }"
                @click="pickLocale(loc.code)"
              >
                <span class="lang-pop-flag">{{ loc.flag }}</span>
                <span class="lang-pop-name">{{ loc.nativeName }}</span>
                <span class="lang-pop-code mono">{{ loc.shortLabel }}</span>
              </button>
            </div>
          </div>
          <button
            class="rail-tool rail-toggle"
            :data-tip="railExpanded ? t('rail.collapse') : t('rail.expand')"
            :aria-label="railExpanded ? t('rail.collapse') : t('rail.expand')"
            @click="railExpanded = !railExpanded"
          >
            <PanelLeftClose v-if="railExpanded" :size="16" />
            <PanelLeftOpen v-else :size="16" />
          </button>
          <button
            class="rail-tool danger"
            :data-tip="t('auth.logout_tip', { user: authUsername })"
            :aria-label="t('auth.logout_tip', { user: authUsername })"
            @click="handleLogout"
          >
            <LogOut :size="16" />
          </button>
        </div>
      </div>
    </aside>

    <!-- Workspace -->
    <main class="workspace">
      <div v-if="isDefaultPassword" class="default-pwd-banner">
        <ShieldAlert :size="14" />
        <span class="banner-text">{{ t('auth.default_pwd_warn_prefix') }} <code>admin123</code>{{ t('auth.default_pwd_warn_suffix') }}</span>
        <button class="ui-link" @click="selectTab('settings')">{{ t('auth.goto_change_pwd') }}</button>
      </div>

      <DashboardView v-if="activeTab === 'home'" @navigate-tab="(tab: string) => selectTab(tab as AnyTabTarget)" />
      <QuickSetupView v-else-if="activeTab === 'quick-setup'" @navigate-tab="(tab: string) => selectTab(tab as AnyTabTarget)" />
      <NetworkView v-else-if="activeTab === 'network'" />
      <DevicesView v-else-if="activeTab === 'devices'" />
      <MosDNSView v-else-if="activeTab === 'mosdns'" />
      <NodesView v-else-if="activeTab === 'nodes'" @navigate-tab="(tab: string) => selectTab(tab as AnyTabTarget)" />
      <RoutingView v-else-if="activeTab === 'routing'" />
      <IpGuardView v-else-if="activeTab === 'guard'" />
      <ConfigView v-else-if="activeTab === 'config'" />
      <OpsView v-else-if="activeTab === 'ops'" v-model:sub-tab="opsSubTab" />
      <SettingsView v-else-if="activeTab === 'settings'" />
    </main>
    </template>

    <!-- Global Safe Apply 30s Rollback Countdown Modal -->
    <div v-if="rollbackStatus.active" class="ui-modal-backdrop rollback-backdrop">
      <div class="ui-modal rollback-modal">
        <div class="ui-modal-head">
          <ShieldAlert :size="16" class="t-warn" />
          <h3>{{ t('safe_apply.title') }}</h3>
        </div>
        <div class="ui-modal-body">
          <p class="rollback-desc">{{ t('safe_apply.desc') }}</p>
          <div class="rollback-countdown">
            <span class="t-stat t-warn">{{ rollbackStatus.remainingSec ?? 0 }}</span>
            <span class="t-small t-muted">{{ t('safe_apply.unit') }}</span>
          </div>
        </div>
        <div class="ui-modal-foot">
          <button class="ui-btn danger" :disabled="rollbackActionBusy" @click="cancelSafeApply">
            <RotateCcw :size="14" />
            <span>{{ t('safe_apply.btn_rollback') }}</span>
          </button>
          <button class="ui-btn primary" :disabled="rollbackActionBusy" @click="confirmSafeApply">
            <CheckCircle2 :size="14" />
            <span>{{ t('safe_apply.btn_confirm') }}</span>
          </button>
        </div>
      </div>
    </div>

    <CommandPalette ref="paletteRef" :items="paletteItems" />
    <GatewaySwitcherModal ref="gwSwitcherRef" />
    <DomainDiagDrawer ref="diagDrawerRef" />
  </div>
  <GlobalFeedback />
</template>

<style>
/* ================= App shell ================= */
.app-layout {
  display: flex;
  width: 100vw;
  height: 100dvh;
  overflow: hidden;
  background: var(--bg-canvas);
}

/* ---------- Navigation rail ---------- */
.rail {
  width: var(--rail-w);
  min-width: var(--rail-w);
  height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--bg-rail);
  border-right: 1px solid var(--border);
  transition: width var(--dur) var(--ease), min-width var(--dur) var(--ease);
  z-index: var(--z-rail);
}
.rail.expanded {
  width: var(--rail-w-expanded);
  min-width: var(--rail-w-expanded);
}

.rail-brand {
  height: var(--topbar-h);
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  padding: 0 14px;
  border-bottom: 1px solid var(--border);
  flex-shrink: 0;
  overflow: hidden;
}
.rail-logo {
  width: 28px;
  height: 28px;
  border-radius: var(--radius-lg);
  flex-shrink: 0;
}
.rail-brand-text {
  display: none;
  flex-direction: column;
  min-width: 0;
}
.rail.expanded .rail-brand-text {
  display: flex;
}
.rail-brand-name {
  font-size: var(--fs-lg);
  line-height: var(--lh-lg);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}
.rail-brand-sub {
  font-size: var(--fs-xs);
  line-height: var(--lh-xs);
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.rail-nav {
  flex: 1;
  overflow-y: auto;
  overflow-x: hidden;
  padding: var(--sp-2) 0;
}
.rail-group {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 0 var(--sp-2);
}
.rail-group + .rail-group {
  margin-top: var(--sp-2);
}
.rail-group-title {
  display: none;
  padding: 6px 8px 4px;
  font-size: var(--fs-xs);
  line-height: var(--lh-xs);
  color: var(--text-3);
  white-space: nowrap;
}
.rail.expanded .rail-group-title {
  display: block;
}
.rail-divider {
  height: 1px;
  margin: 2px 6px 6px;
  background: var(--border);
}
.rail.expanded .rail-divider {
  display: none;
}

.rail-item {
  position: relative;
  height: 32px;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 0 12px;
  border: none;
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--text-3);
  font-size: var(--fs-md);
  font-weight: var(--fw-medium);
  text-align: left;
  white-space: nowrap;
  transition: background var(--dur) var(--ease), color var(--dur) var(--ease);
}
.rail-item:hover {
  background: var(--bg-hover);
  color: var(--text-1);
}
.rail-item.active {
  background: var(--bg-active);
  color: var(--accent);
}
.rail-item.active::before {
  content: "";
  position: absolute;
  left: -8px;
  top: 6px;
  bottom: 6px;
  width: 2px;
  border-radius: 1px;
  background: var(--accent);
}
.rail-icon {
  flex-shrink: 0;
}
.rail-label,
.rail-tag {
  display: none;
}
.rail.expanded .rail-label {
  display: block;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
}
.rail.expanded .rail-item.active .rail-label {
  color: var(--text-1);
}
.rail.expanded .rail-tag {
  display: inline-flex;
}
.rail-tag {
  align-items: center;
  height: 16px;
  padding: 0 5px;
  border-radius: var(--radius-sm);
  font-size: var(--fs-xs);
  line-height: 16px;
  background: var(--warn-soft);
  color: var(--warn);
}
.rail-tag.neutral {
  background: var(--neutral-soft);
  color: var(--text-3);
}

/* Tooltip for collapsed rail */
.rail:not(.expanded) [data-tip]:hover::after {
  content: attr(data-tip);
  position: absolute;
  left: calc(100% + 10px);
  top: 50%;
  transform: translateY(-50%);
  padding: 4px 8px;
  border-radius: var(--radius-md);
  background: var(--bg-active);
  border: 1px solid var(--border);
  color: var(--text-1);
  font-size: var(--fs-sm);
  line-height: var(--lh-sm);
  font-weight: var(--fw-regular);
  white-space: nowrap;
  pointer-events: none;
  box-shadow: var(--shadow-pop);
  z-index: var(--z-dropdown);
}

/* ---------- Rail footer ---------- */
.rail-foot {
  flex-shrink: 0;
  border-top: 1px solid var(--border);
  padding: var(--sp-2);
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.rail-status {
  position: relative;
  height: 32px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--sp-2);
  padding: 0 12px;
  border: none;
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--text-2);
}
.rail.expanded .rail-status {
  justify-content: flex-start;
}
.rail-status:hover:not(:disabled) {
  background: var(--bg-hover);
}
.rail-status-text,
.rail-status-refresh {
  display: none;
}
.rail.expanded .rail-status-text {
  display: flex;
  flex: 1;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-2);
  min-width: 0;
  font-size: var(--fs-sm);
}
.rail.expanded .rail-status-refresh {
  display: block;
  color: var(--text-3);
  flex-shrink: 0;
}
.rail-status-name {
  color: var(--text-1);
  font-weight: var(--fw-medium);
}
.rail-meta {
  display: none;
  flex-direction: column;
  gap: 2px;
  padding: 0 12px 4px;
  font-size: var(--fs-xs);
  line-height: var(--lh-xs);
  color: var(--text-3);
}
.rail.expanded .rail-meta {
  display: flex;
}
.rail-meta > div {
  display: flex;
  justify-content: space-between;
  gap: var(--sp-2);
}
.rail-meta .mono {
  font-size: var(--fs-xs);
  color: var(--text-2);
}

.rail-tools {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
}
.rail.expanded .rail-tools {
  flex-direction: row;
  justify-content: space-between;
}
.rail-tool {
  position: relative;
  width: 32px;
  height: 32px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: none;
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--text-3);
  transition: background var(--dur) var(--ease), color var(--dur) var(--ease);
}
.rail-tool:hover {
  background: var(--bg-hover);
  color: var(--text-1);
}
.rail-tool.danger:hover {
  color: var(--err);
}

/* ---------- Workspace ---------- */
.workspace {
  flex: 1;
  min-width: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  position: relative;
  background: var(--bg-canvas);
}
.workspace > :not(.default-pwd-banner) {
  flex: 1;
  min-height: 0;
}

.default-pwd-banner {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px var(--sp-2);
  min-height: 32px;
  padding: 6px var(--sp-4);
  background: var(--warn-soft);
  border-bottom: 1px solid var(--border);
  color: var(--warn);
  font-size: var(--fs-sm);
  line-height: var(--lh-sm);
}
.default-pwd-banner > svg {
  flex-shrink: 0;
}
.default-pwd-banner .banner-text {
  color: var(--text-1);
  flex: 1 1 200px;
  min-width: 0;
}
.default-pwd-banner code {
  font-size: var(--fs-xs);
  padding: 0 4px;
  border-radius: var(--radius-sm);
  background: var(--neutral-soft);
}

/* ---------- Rollback modal ---------- */
.rollback-backdrop {
  z-index: var(--z-toast);
}
.rollback-modal {
  max-width: 420px;
}
.rollback-desc {
  font-size: var(--fs-md);
  color: var(--text-2);
}
.rollback-countdown {
  display: flex;
  align-items: baseline;
  justify-content: center;
  gap: 6px;
  margin-top: var(--sp-4);
  padding: var(--sp-3);
  border-radius: var(--radius-md);
  background: var(--warn-soft);
}

/* ================= Login ================= */
.login-screen {
  width: 100vw;
  height: 100dvh;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--sp-4);
  background: var(--bg-canvas);
}
.login-card {
  width: 100%;
  max-width: 360px;
  padding: var(--sp-6);
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
}
.login-brand {
  display: flex;
  align-items: center;
  gap: var(--sp-3);
  margin-bottom: var(--sp-6);
}
.login-logo {
  width: 36px;
  height: 36px;
  border-radius: var(--radius-lg);
}
.login-brand h1 {
  font-size: var(--fs-xl);
  line-height: var(--lh-xl);
}
.login-brand p {
  font-size: var(--fs-sm);
  color: var(--text-3);
}
.login-form {
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.login-form .ui-input {
  height: 32px;
}
.login-submit {
  height: 32px;
  margin-top: var(--sp-1);
}
.login-hint {
  margin-top: var(--sp-4);
  font-size: var(--fs-xs);
  line-height: var(--lh-xs);
  color: var(--text-3);
  text-align: center;
}
.login-hint code {
  font-size: var(--fs-xs);
  color: var(--text-2);
}

/* ================= Mobile (< 768px) ================= */
.mobile-topbar,
.mobile-backdrop {
  display: none;
}

@media (max-width: 768px) {
  .app-layout {
    flex-direction: column;
  }
  .mobile-topbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--sp-2);
    min-height: var(--topbar-h);
    padding: env(safe-area-inset-top, 0px) calc(var(--sp-3) + env(safe-area-inset-right, 0px)) 0 calc(var(--sp-3) + env(safe-area-inset-left, 0px));
    background: var(--bg-rail);
    border-bottom: 1px solid var(--border);
    flex-shrink: 0;
  }
  .workspace {
    padding-bottom: env(safe-area-inset-bottom, 0px);
  }
  .mobile-brand {
    display: flex;
    align-items: center;
    gap: var(--sp-2);
    font-size: var(--fs-lg);
    font-weight: var(--fw-semibold);
    color: var(--text-1);
  }
  .mobile-brand img {
    width: 22px;
    height: 22px;
    border-radius: var(--radius-md);
  }
  .mobile-backdrop {
    display: block;
    position: fixed;
    inset: 0;
    background: var(--overlay);
    z-index: var(--z-overlay);
  }
  .rail {
    position: fixed;
    top: 0;
    left: 0;
    bottom: 0;
    z-index: var(--z-modal);
    transform: translateX(-100%);
    transition: transform var(--dur) var(--ease);
  }
  .rail.open {
    transform: translateX(0);
  }
  .rail-toggle {
    display: none;
  }
  .default-pwd-banner {
    padding: 6px var(--sp-3);
  }
}

.rail-lang-wrap {
  position: relative;
  display: inline-flex;
}
.rail-tool.active {
  color: var(--accent);
  background: var(--accent-soft);
}
.rail-lang-popover {
  position: absolute;
  bottom: calc(100% + 8px);
  left: 0;
  min-width: 176px;
  padding: 4px;
  border-radius: var(--radius-lg);
  background: var(--bg-panel);
  border: 1px solid var(--border-strong);
  box-shadow: var(--shadow-lg);
  display: flex;
  flex-direction: column;
  gap: 2px;
  z-index: 200;
}
.lang-pop-item {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 6px 8px;
  border: none;
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--text-1);
  font-size: var(--fs-sm);
  cursor: pointer;
  text-align: left;
}
.lang-pop-item:hover {
  background: var(--bg-hover);
}
.lang-pop-item.active {
  background: var(--accent-soft);
  color: var(--accent);
  font-weight: var(--fw-semibold);
}
.lang-pop-flag {
  font-size: var(--fs-md);
  line-height: 1;
}
.lang-pop-name {
  flex: 1;
  min-width: 0;
}
.lang-pop-code {
  font-size: var(--fs-xs);
  color: var(--text-3);
}
.lang-pop-item.active .lang-pop-code {
  color: var(--accent);
}

.mobile-top-right {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.simple-shell {
  display: flex;
  flex-direction: column;
  width: 100%;
  height: 100%;
  min-height: 0;
  background: var(--bg-canvas);
}

.simple-topbar {
  height: var(--topbar-h);
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 20px;
  background: var(--bg-panel);
  border-bottom: 1px solid var(--border);
  flex-shrink: 0;
}

.simple-brand {
  display: inline-flex;
  align-items: center;
  gap: 10px;
}

.simple-mode-pill {
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--accent-soft);
  color: var(--accent);
  font-size: var(--fs-xs);
  font-weight: var(--fw-semibold);
}

.simple-top-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.simple-workspace {
  flex: 1;
  min-height: 0;
  overflow: auto;
}
</style>
