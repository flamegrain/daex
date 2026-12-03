<script setup lang="ts">
import { ref, watch, computed, onMounted, onUnmounted, defineAsyncComponent } from 'vue'
import {
  Home,
  FileText,
  Activity,
  Server,
  Terminal,
  Settings,
  CircleDot,
  RefreshCw,
  ArrowUpCircle,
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
  Languages
} from 'lucide-vue-next'
const QuickSetupView = defineAsyncComponent(() => import('./views/QuickSetupView.vue'))
const ConfigView = defineAsyncComponent(() => import('./views/ConfigView.vue'))
const RoutingView = defineAsyncComponent(() => import('./views/RoutingView.vue'))
const DashboardView = defineAsyncComponent(() => import('./views/DashboardView.vue'))
const NodesView = defineAsyncComponent(() => import('./views/NodesView.vue'))
const UpdateView = defineAsyncComponent(() => import('./views/UpdateView.vue'))
const SettingsView = defineAsyncComponent(() => import('./views/SettingsView.vue'))
const LogsView = defineAsyncComponent(() => import('./views/LogsView.vue'))
const ServiceView = defineAsyncComponent(() => import('./views/ServiceView.vue'))
import { t, theme, lang, applyTheme, toggleTheme, toggleLang, isSystemUpdating, hasUnsavedChanges } from './composables/useSettings'
import { askConfirm } from './composables/useToast'
import { useVisibilityPolling } from './composables/useVisibilityPolling'
import GlobalFeedback from './components/GlobalFeedback.vue'

type Tab = 'home' | 'quick-setup' | 'config' | 'routing' | 'nodes' | 'logs' | 'service' | 'update' | 'settings'

const validTabs: Tab[] = ['home', 'quick-setup', 'config', 'routing', 'nodes', 'logs', 'service', 'update', 'settings']
const initialHash = (typeof window !== 'undefined' ? window.location.hash.replace(/^#\/?/, '') : '') as Tab
const activeTab = ref<Tab>(validTabs.includes(initialHash) ? initialHash : 'home')

if (typeof window !== 'undefined') {
  watch(activeTab, (tab) => {
    if (window.location.hash.replace(/^#\/?/, '') !== tab) {
      window.location.hash = `#${tab}`
    }
  })

  window.addEventListener('hashchange', async () => {
    const h = window.location.hash.replace(/^#\/?/, '') as Tab
    if (validTabs.includes(h) && activeTab.value !== h) {
      if (isSystemUpdating.value && activeTab.value === 'update' && h !== 'update') {
        const confirmed = await askConfirm(t('app.confirm_leave_updating'), t('app.leave_updating_title'))
        if (!confirmed) {
          window.location.hash = '#update'
          return
        }
        isSystemUpdating.value = false
      }
      if (hasUnsavedChanges.value) {
        const confirmed = await askConfirm(t('app.confirm_leave_unsaved'), t('app.leave_unsaved_title'))
        if (!confirmed) {
          window.location.hash = `#${activeTab.value}`
          return
        }
        hasUnsavedChanges.value = false
      }
      activeTab.value = h
    }
  })
}
const daeStatus = ref<Record<string, any> | null>(null)
const backendHealth = ref<Record<string, any> | null>(null)
const loadingStatus = ref(false)
const mobileMenuOpen = ref(false)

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

async function selectTab(tab: Tab) {
  if (activeTab.value === tab) {
    mobileMenuOpen.value = false
    return
  }
  if (isSystemUpdating.value && activeTab.value === 'update' && tab !== 'update') {
    const confirmed = await askConfirm(t('app.confirm_leave_updating'), t('app.leave_updating_title'))
    if (!confirmed) {
      return
    }
    isSystemUpdating.value = false
  }
  if (hasUnsavedChanges.value) {
    const confirmed = await askConfirm(t('app.confirm_leave_unsaved'), t('app.leave_unsaved_title'))
    if (!confirmed) {
      return
    }
    hasUnsavedChanges.value = false
  }
  activeTab.value = tab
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
    const res = await fetch('/api/auth/me')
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
    const res = await fetch('/api/auth/login', {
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
    await fetch('/api/auth/logout', { method: 'POST' })
  } catch (_) {
    // ignore
  }
  authenticated.value = false
  loginPassword.value = ''
}

async function pollRollbackStatus() {
  if (!authenticated.value) return
  try {
    const res = await fetch('/api/config/rollback-status')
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
    const res = await fetch('/api/config/confirm-apply', { method: 'POST' })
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
    const res = await fetch('/api/config/cancel-apply', { method: 'POST' })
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
    const [statusRes, healthRes] = await Promise.all([
      fetch('/api/dae/status', { signal }),
      fetch('/api/health', { signal })
    ])
    if (statusRes.status === 401) {
      authenticated.value = false
      return
    }
    if (statusRes.ok) daeStatus.value = await statusRes.json()
    if (healthRes.ok) backendHealth.value = await healthRes.json()
  } catch (e: any) {
    if (e?.name !== 'AbortError') {
      console.error('Failed to get status:', e)
    }
  } finally {
    loadingStatus.value = false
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
  window.addEventListener('daex-rollback-started', onRollbackStartedEvent)
  window.addEventListener('daex-session-expired', onSessionExpiredEvent)
  window.addEventListener('beforeunload', onBeforeUnloadGuard)
  rollbackTimer = setInterval(() => {
    if (rollbackStatus.value.active) {
      pollRollbackStatus()
    }
  }, 1000)
})

onUnmounted(() => {
  window.removeEventListener('daex-rollback-started', onRollbackStartedEvent)
  window.removeEventListener('daex-session-expired', onSessionExpiredEvent)
  window.removeEventListener('beforeunload', onBeforeUnloadGuard)
  if (rollbackTimer) clearInterval(rollbackTimer)
})
</script>

<template>
  <!-- Auth Gate: Login Screen -->
  <div v-if="authChecked && !authenticated" class="login-screen" :data-theme="theme">
    <div class="login-card">
      <div class="login-brand">
        <div class="brand-logo lg">
          <img src="/logo.png" alt="daeX" class="brand-logo-img" />
        </div>
        <div>
          <h1>daeX</h1>
          <p>{{ t('auth.subtitle') }}</p>
        </div>
      </div>

      <form class="login-form" @submit.prevent="handleLogin">
        <div class="login-field">
          <label>{{ t('auth.username') }}</label>
          <input
            v-model="loginUsername"
            type="text"
            placeholder="admin"
            autocomplete="username"
            autofocus
          />
        </div>

        <div class="login-field">
          <label>{{ t('auth.password') }}</label>
          <input
            v-model="loginPassword"
            type="password"
            :placeholder="t('auth.password_ph')"
            autocomplete="current-password"
          />
        </div>

        <div v-if="loginError" class="login-error">
          <ShieldAlert :size="15" />
          <span>{{ loginError }}</span>
        </div>

        <button type="submit" class="login-submit" :disabled="loggingIn">
          <Lock :size="15" />
          <span>{{ loggingIn ? t('auth.signing_in') : t('auth.sign_in') }}</span>
        </button>
      </form>

      <div class="login-hint">
        {{ t('auth.default_hint_prefix') }} <code>admin</code> / <code>admin123</code>{{ t('auth.default_hint_suffix') }}
      </div>
    </div>
  </div>

  <!-- Main App Layout -->
  <div v-else-if="authChecked && authenticated" class="app-layout" :data-theme="theme">
    <!-- Mobile Top Header (< 768px) -->
    <div class="mobile-topbar">
      <button class="mobile-menu-btn" @click="mobileMenuOpen = !mobileMenuOpen" aria-label="Toggle menu">
        <X v-if="mobileMenuOpen" :size="20" />
        <Menu v-else :size="20" />
      </button>
      <div class="mobile-brand">
        <img src="/logo.png" alt="daeX" class="mobile-brand-img" />
        <span>daeX</span>
      </div>
      <span
        class="status-pill"
        :class="{
          active: daeStatus?.ActiveState === 'active',
          inactive: daeStatus?.ActiveState !== 'active'
        }"
      >
        <CircleDot class="dot" :size="9" />
        {{ daeStatus?.ActiveState || 'unknown' }}
      </span>
    </div>

    <!-- Mobile Backdrop -->
    <div v-if="mobileMenuOpen" class="mobile-backdrop" @click="mobileMenuOpen = false"></div>

    <!-- Left Sidebar -->
    <aside class="sidebar" :class="{ open: mobileMenuOpen }">
      <!-- App Brand -->
      <div class="brand">
        <div class="brand-logo">
          <img src="/logo.png" alt="daeX" class="brand-logo-img" />
        </div>
        <div class="brand-text">
          <h2>{{ t('brand.title') }}</h2>
          <span class="subtext">{{ t('brand.sub') }}</span>
        </div>
      </div>

      <!-- Navigation Menu -->
      <nav class="nav-menu">
        <div class="nav-section-title">{{ t('nav.section.overview') }}</div>
        <button
          class="nav-item"
          :class="{ active: activeTab === 'home' }"
          @click="selectTab('home')"
        >
          <Home class="nav-icon" :size="18" />
          <span>{{ t('nav.home') }}</span>
        </button>

        <button
          class="nav-item nav-item-quick"
          :class="{ active: activeTab === 'quick-setup' }"
          @click="selectTab('quick-setup')"
        >
          <Wand2 class="nav-icon text-amber" :size="18" />
          <span>{{ t('nav.quick_setup') }}</span>
          <span class="badge badge-recommend">{{ t('nav.recommended') }}</span>
        </button>

        <div class="nav-section-title">{{ t('nav.section.core') }}</div>
        <button
          class="nav-item"
          :class="{ active: activeTab === 'config' }"
          @click="selectTab('config')"
        >
          <FileText class="nav-icon" :size="18" />
          <span>{{ t('nav.config') }}</span>
          <span v-if="isMock" class="badge">mock</span>
        </button>

        <button
          class="nav-item"
          :class="{ active: activeTab === 'routing' }"
          @click="selectTab('routing')"
        >
          <GitFork class="nav-icon" :size="18" />
          <span>{{ t('nav.routing') }}</span>
        </button>

        <button
          class="nav-item"
          :class="{ active: activeTab === 'nodes' }"
          @click="selectTab('nodes')"
        >
          <Server class="nav-icon" :size="18" />
          <span>{{ t('nav.nodes') }}</span>
        </button>

        <button
          class="nav-item"
          :class="{ active: activeTab === 'logs' }"
          @click="selectTab('logs')"
        >
          <Terminal class="nav-icon" :size="18" />
          <span>{{ t('nav.logs') }}</span>
        </button>

        <div class="nav-section-title">{{ t('nav.section.system') }}</div>
        <button
          class="nav-item"
          :class="{ active: activeTab === 'service' }"
          @click="selectTab('service')"
        >
          <Activity class="nav-icon" :size="18" />
          <span>{{ t('nav.service') }}</span>
        </button>

        <button
          class="nav-item"
          :class="{ active: activeTab === 'update' }"
          @click="selectTab('update')"
        >
          <ArrowUpCircle class="nav-icon" :size="18" />
          <span>{{ t('nav.update') }}</span>
        </button>

        <button
          class="nav-item"
          :class="{ active: activeTab === 'settings' }"
          @click="selectTab('settings')"
        >
          <Settings class="nav-icon" :size="18" />
          <span>{{ t('nav.settings') }}</span>
        </button>
      </nav>

      <!-- Sidebar Footer: Daemon Status Info -->
      <div class="sidebar-footer">
        <div class="status-card">
          <div class="status-row">
            <span class="label">dae.service</span>
            <span
              class="status-pill"
              :class="{
                active: daeStatus?.ActiveState === 'active',
                inactive: daeStatus?.ActiveState !== 'active'
              }"
            >
              <CircleDot class="dot" :size="10" />
              {{ daeStatus?.ActiveState || 'unknown' }}
            </span>
          </div>

          <div class="status-meta">
            <div class="meta-row">
              <span>dae {{ t('status.version') }}:</span>
              <span class="version-tag">{{ daeStatus?.runningVersion || daeStatus?.installedVersion || daeStatus?.version?.split(' ')[2] || t('dashboard.status_inactive') }}</span>
            </div>
            <div class="meta-row">
              <span>daeX:</span>
              <span class="version-tag">{{ backendHealth?.version || daeStatus?.daexVersion || 'v1.4.0' }}</span>
            </div>
            <div class="meta-row">
              <span>{{ t('status.env') }}:</span>
              <span :class="isMock ? 'mock-tag' : 'prod-tag'">
                {{ isMock ? t('status.env.mock') : t('status.env.prod') }}
              </span>
            </div>
          </div>

          <div class="footer-actions-stack">
            <button
              class="refresh-btn"
              :disabled="loadingStatus"
              @click="() => refreshDaeStatus()"
              :title="t('status.refresh')"
            >
              <RefreshCw class="icon" :size="12" :class="{ spin: loadingStatus }" />
              <span>{{ loadingStatus ? t('status.refreshing') : t('status.refresh') }}</span>
            </button>
            <div class="footer-utility-row">
              <button
                class="quick-pref-btn"
                @click="toggleTheme"
                :title="t('app.toggle_theme_tip')"
              >
                <Sun v-if="theme === 'dark'" :size="13" />
                <Moon v-else :size="13" />
              </button>
              <button
                class="quick-pref-btn lang-btn"
                @click="toggleLang"
                :title="t('app.toggle_lang_tip')"
              >
                <Languages :size="12" />
                <span>{{ lang === 'zh-CN' ? 'EN' : '中' }}</span>
              </button>
              <button
                class="logout-btn"
                @click="handleLogout"
                :title="t('auth.logout_tip', { user: authUsername })"
              >
                <LogOut :size="13" />
              </button>
            </div>
          </div>
        </div>
      </div>
    </aside>

    <!-- Right Workspace Area -->
    <main class="workspace">
      <!-- Default Password Warning Bar -->
      <div v-if="isDefaultPassword" class="default-pwd-banner">
        <div class="banner-left">
          <ShieldAlert :size="15" />
          <span>{{ t('auth.default_pwd_warn_prefix') }} <code>admin123</code>{{ t('auth.default_pwd_warn_suffix') }}</span>
        </div>
        <button class="banner-link-btn" @click="selectTab('settings')">{{ t('auth.goto_change_pwd') }}</button>
      </div>

      <DashboardView v-if="activeTab === 'home'" @navigate-tab="(tab: string) => selectTab(tab as Tab)" />
      <QuickSetupView v-else-if="activeTab === 'quick-setup'" @navigate-tab="(tab: string) => selectTab(tab as Tab)" />
      <ConfigView v-else-if="activeTab === 'config'" />
      <RoutingView v-else-if="activeTab === 'routing'" />
      <NodesView v-else-if="activeTab === 'nodes'" @navigate-tab="(tab: string) => selectTab(tab as Tab)" />

      <LogsView v-else-if="activeTab === 'logs'" />
      <ServiceView v-else-if="activeTab === 'service'" />
      <UpdateView v-else-if="activeTab === 'update'" />
      <SettingsView v-else-if="activeTab === 'settings'" />
    </main>

    <!-- Global Safe Apply 30s Rollback Countdown Modal -->
    <div v-if="rollbackStatus.active" class="rollback-modal-backdrop">
      <div class="rollback-modal">
        <div class="rollback-header">
          <ShieldAlert :size="24" class="text-amber" />
          <div>
            <h3>{{ t('safe_apply.title') }}</h3>
            <p>{{ t('safe_apply.desc') }}</p>
          </div>
        </div>

        <div class="rollback-countdown">
          <span class="countdown-num">{{ rollbackStatus.remainingSec ?? 0 }}</span>
          <span class="countdown-unit">{{ t('safe_apply.unit') }}</span>
        </div>

        <div class="rollback-actions">
          <button
            class="btn-rb-cancel"
            :disabled="rollbackActionBusy"
            @click="cancelSafeApply"
          >
            <RotateCcw :size="15" />
            <span>{{ t('safe_apply.btn_rollback') }}</span>
          </button>
          <button
            class="btn-rb-confirm"
            :disabled="rollbackActionBusy"
            @click="confirmSafeApply"
          >
            <CheckCircle2 :size="15" />
            <span>{{ t('safe_apply.btn_confirm') }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
  <GlobalFeedback />
</template>

<style>
/* Theme CSS Variables */
:root, html[data-theme="dark"] {
  --bg-main: #090d16;
  --bg-sidebar: #0b1120;
  --bg-card: #0f172a;
  --bg-input: #1e293b;
  --border-color: #1e293b;
  --border-subtle: #334155;
  --text-main: #f8fafc;
  --text-muted: #94a3b8;
  --nav-hover: rgba(30, 41, 59, 0.6);
  --nav-active: #1e293b;
  --status-bg: rgba(15, 23, 42, 0.7);
}

html[data-theme="light"] {
  --bg-main: #f8fafc;
  --bg-sidebar: #ffffff;
  --bg-card: #ffffff;
  --bg-input: #f1f5f9;
  --border-color: #e2e8f0;
  --border-subtle: #cbd5e1;
  --text-main: #0f172a;
  --text-muted: #64748b;
  --nav-hover: rgba(241, 245, 249, 0.9);
  --nav-active: #e2e8f0;
  --status-bg: rgba(241, 245, 249, 0.9);
}

/* Reset and global layout */
* {
  box-sizing: border-box;
  scrollbar-width: thin;
  scrollbar-color: var(--border-subtle, #334155) transparent;
}

/* Custom modern scrollbars across the app */
::-webkit-scrollbar {
  width: 8px;
  height: 8px;
}

::-webkit-scrollbar-track {
  background: transparent;
}

::-webkit-scrollbar-thumb {
  background: var(--border-subtle, #334155);
  border-radius: 4px;
}

::-webkit-scrollbar-thumb:hover {
  background: var(--text-muted, #64748b);
}

[data-theme="light"] * {
  scrollbar-color: #cbd5e1 transparent;
}

[data-theme="light"] ::-webkit-scrollbar-thumb {
  background: #cbd5e1;
}

[data-theme="light"] ::-webkit-scrollbar-thumb:hover {
  background: #94a3b8;
}

html, body {
  margin: 0;
  padding: 0;
  width: 100%;
  height: 100%;
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;
  background-color: var(--bg-main);
  color: var(--text-main);
  overflow: hidden;
  transition: background-color 0.2s ease, color 0.2s ease;
}

#app {
  width: 100%;
  height: 100%;
}

.app-layout {
  display: flex;
  width: 100vw;
  height: 100vh;
  overflow: hidden;
}

/* Sidebar styling */
.sidebar {
  width: 260px;
  min-width: 260px;
  height: 100%;
  background: var(--bg-sidebar);
  border-right: 1px solid var(--border-color);
  display: flex;
  flex-direction: column;
  transition: background-color 0.2s ease, border-color 0.2s ease;
}

.brand {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 18px 20px;
  border-bottom: 1px solid var(--border-color);
}

.brand-logo {
  width: 36px;
  height: 36px;
  border-radius: 8px;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  box-shadow: 0 4px 12px rgba(10, 27, 52, 0.4);
  background: #0a1b34;
  flex-shrink: 0;
}

.brand-logo-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  border-radius: 8px;
  display: block;
}

.brand-text h2 {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  letter-spacing: -0.3px;
  color: var(--text-main);
}

.brand-text .subtext {
  font-size: 11px;
  color: var(--text-muted);
}

.nav-menu {
  flex: 1;
  padding: 16px 12px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  overflow-y: auto;
}

.nav-section-title {
  font-size: 11px;
  text-transform: uppercase;
  color: var(--text-muted);
  font-weight: 600;
  padding: 12px 10px 6px;
  letter-spacing: 0.5px;
}

.nav-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 12px;
  background: transparent;
  border: 1px solid transparent;
  border-radius: 7px;
  color: var(--text-muted);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  text-align: left;
  transition: all 0.15s ease;
}

.nav-item:hover {
  background: var(--nav-hover);
  color: var(--text-main);
}

.nav-item.active {
  background: var(--nav-active);
  color: #38bdf8;
  border-color: var(--border-subtle);
  box-shadow: 0 2px 4px rgba(0, 0, 0, 0.1);
}

.nav-icon {
  flex-shrink: 0;
}

.badge {
  margin-left: auto;
  font-size: 10px;
  background: rgba(2, 132, 199, 0.15);
  color: #38bdf8;
  border: 1px solid rgba(2, 132, 199, 0.3);
  padding: 2px 6px;
  border-radius: 4px;
}

.badge-recommend {
  background: rgba(245, 158, 11, 0.15) !important;
  color: #f59e0b !important;
  border: 1px solid rgba(245, 158, 11, 0.35) !important;
  font-weight: 600;
}

.text-amber {
  color: #f59e0b;
}

.sidebar-footer {
  padding: 14px;
  border-top: 1px solid var(--border-color);
  background: var(--bg-main);
}

.status-card {
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 8px;
  padding: 12px;
}

.status-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
}

.status-row .label {
  font-size: 12px;
  font-weight: 600;
  color: #cbd5e1;
}

.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  font-weight: 500;
  padding: 2px 8px;
  border-radius: 12px;
}

.status-pill.active {
  background: #064e3b44;
  color: #34d399;
}

.status-pill.inactive {
  background: #7f1d1d44;
  color: #f87171;
}

.status-meta {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 11px;
  color: #64748b;
  border-top: 1px solid #1e293b;
  padding-top: 8px;
  margin-bottom: 8px;
}

.meta-row {
  display: flex;
  justify-content: space-between;
}

.version-tag {
  color: #94a3b8;
  font-family: monospace;
}

.mock-tag {
  color: #38bdf8;
  font-weight: 500;
}

.prod-tag {
  color: #10b981;
  font-weight: 600;
}

.refresh-btn {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  background: #1e293b;
  border: 1px solid #334155;
  color: #94a3b8;
  font-size: 12px;
  padding: 6px 10px;
  border-radius: 6px;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.15s ease;
}

.refresh-btn:hover {
  background: #334155;
  color: #fff;
}

.refresh-btn .spin {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  100% {
    transform: rotate(360deg);
  }
}

/* Workspace styling */
.workspace {
  flex: 1;
  min-width: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--bg-main);
  overflow: hidden;
  position: relative;
  transition: background-color 0.2s ease, color 0.2s ease;
}

.workspace > :not(.default-pwd-banner) {
  flex: 1;
  min-height: 0;
}

.placeholder-view {
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  color: #64748b;
  padding: 40px;
  text-align: center;
}

.placeholder-view h3 {
  color: var(--text-main);
  margin: 16px 0 8px;
  font-size: 18px;
}

.placeholder-view p {
  max-width: 480px;
  line-height: 1.5;
  font-size: 13px;
}

.placeholder-view code {
  color: #38bdf8;
  background: var(--bg-input);
  padding: 2px 6px;
  border-radius: 4px;
}

.raw-status-box {
  margin-top: 20px;
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 8px;
  padding: 16px;
  text-align: left;
  max-width: 600px;
  width: 100%;
  max-height: 300px;
  overflow: auto;
  font-size: 12px;
  color: var(--text-muted);
}

/* ========================================================
   GLOBAL LIGHT THEME OVERRIDES FOR ALL WORKSPACE VIEWS
   ======================================================== */
[data-theme="light"] .workspace,
[data-theme="light"] .home-dashboard,
[data-theme="light"] .config-view,
[data-theme="light"] .nodes-view,
[data-theme="light"] .update-view,
[data-theme="light"] .settings-view,
[data-theme="light"] .workspace-area,
[data-theme="light"] .form-mode-container,
[data-theme="light"] .form-section-body {
  background-color: #f8fafc !important;
  color: #0f172a !important;
}

[data-theme="light"] .settings-header,
[data-theme="light"] .view-header,
[data-theme="light"] .update-header,
[data-theme="light"] .toolbar,
[data-theme="light"] .form-subnav,
[data-theme="light"] .status-bar {
  background-color: #ffffff !important;
  border-bottom-color: #e2e8f0 !important;
}

[data-theme="light"] .settings-card,
[data-theme="light"] .chart-card,
[data-theme="light"] .metric-card,
[data-theme="light"] .table-card,
[data-theme="light"] .item-card,
[data-theme="light"] .modal-card,
[data-theme="light"] .status-card,
[data-theme="light"] .nodes-section,
[data-theme="light"] .stat-card,
[data-theme="light"] .group-card,
[data-theme="light"] .sub-card,
[data-theme="light"] .simulator-modal,
[data-theme="light"] .update-card,
[data-theme="light"] .form-grid,
[data-theme="light"] .table-wrapper {
  background-color: #ffffff !important;
  border-color: #e2e8f0 !important;
  color: #0f172a !important;
  box-shadow: 0 1px 3px 0 rgba(0, 0, 0, 0.05), 0 1px 2px -1px rgba(0, 0, 0, 0.05) !important;
}

[data-theme="light"] .card-title,
[data-theme="light"] .modal-header,
[data-theme="light"] .section-title-bar {
  border-bottom-color: #e2e8f0 !important;
}

[data-theme="light"] .card-title h3,
[data-theme="light"] .modal-header h3,
[data-theme="light"] .section-title-bar h3,
[data-theme="light"] .dash-header .title,
[data-theme="light"] .settings-header h2,
[data-theme="light"] .metric-val,
[data-theme="light"] .bold {
  color: #0f172a !important;
}

[data-theme="light"] .card-info .row .lbl,
[data-theme="light"] .meta-label,
[data-theme="light"] .setting-label,
[data-theme="light"] .form-field label,
[data-theme="light"] .dash-header .subtitle,
[data-theme="light"] .subtitle,
[data-theme="light"] .section-title-bar p {
  color: #64748b !important;
}

[data-theme="light"] .card-info .row .val,
[data-theme="light"] .meta-value,
[data-theme="light"] .metric-title {
  color: #1e293b !important;
}

[data-theme="light"] .text-input,
[data-theme="light"] .select-input,
[data-theme="light"] input:not([type="checkbox"]),
[data-theme="light"] select {
  background-color: #ffffff !important;
  border-color: #cbd5e1 !important;
  color: #0f172a !important;
}

[data-theme="light"] .theme-btn {
  background-color: #f1f5f9 !important;
  border-color: #e2e8f0 !important;
  color: #64748b !important;
}
[data-theme="light"] .theme-btn:hover {
  background-color: #e2e8f0 !important;
  color: #0f172a !important;
}
[data-theme="light"] .theme-btn.active {
  background-color: #eff6ff !important;
  border-color: #3b82f6 !important;
  color: #2563eb !important;
}

[data-theme="light"] .user-meta-bar,
[data-theme="light"] .about-item,
[data-theme="light"] .raw-status-box {
  background-color: #f8fafc !important;
  border: 1px solid #e2e8f0 !important;
}

[data-theme="light"] .notice-box {
  background-color: #eff6ff !important;
  border-color: #bfdbfe !important;
}
[data-theme="light"] .notice-text {
  color: #1e40af !important;
}

[data-theme="light"] .mode-switcher,
[data-theme="light"] .form-subnav {
  background-color: #f1f5f9 !important;
  border-color: #e2e8f0 !important;
}

[data-theme="light"] .mode-btn.active,
[data-theme="light"] .subnav-item.active {
  background-color: #ffffff !important;
  color: #0284c7 !important;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.1) !important;
}

[data-theme="light"] .profile-select-wrapper {
  background-color: #ffffff !important;
  border-color: #cbd5e1 !important;
}
[data-theme="light"] .profile-select {
  color: #0284c7 !important;
}
[data-theme="light"] .profile-select option {
  background-color: #ffffff !important;
  color: #0f172a !important;
}

[data-theme="light"] .btn-secondary,
[data-theme="light"] .btn-icon-subtle,
[data-theme="light"] .refresh-pill {
  background-color: #ffffff !important;
  border-color: #cbd5e1 !important;
  color: #334155 !important;
}
[data-theme="light"] .btn-secondary:hover,
[data-theme="light"] .btn-icon-subtle:hover,
[data-theme="light"] .refresh-pill:hover {
  background-color: #f1f5f9 !important;
  color: #0f172a !important;
}

[data-theme="light"] .rule-table-wrap,
[data-theme="light"] .nodes-table-wrap,
[data-theme="light"] .sub-nodes-table-wrap,
[data-theme="light"] .table-container {
  background-color: #ffffff !important;
  border-color: #e2e8f0 !important;
}

[data-theme="light"] table th {
  background-color: #f8fafc !important;
  color: #64748b !important;
  border-bottom-color: #e2e8f0 !important;
}

[data-theme="light"] table td {
  border-bottom-color: #e2e8f0 !important;
  color: #1e293b !important;
}

[data-theme="light"] table tr:hover {
  background-color: #f8fafc !important;
}

[data-theme="light"] .empty-state-box {
  background-color: #f8fafc !important;
  border-color: #cbd5e1 !important;
}
[data-theme="light"] .empty-text {
  color: #334155 !important;
}

[data-theme="light"] .editor-host,
[data-theme="light"] .cm-editor {
  background-color: #ffffff !important;
  color: #0f172a !important;
}
[data-theme="light"] .cm-gutters {
  background-color: #f8fafc !important;
  border-right-color: #e2e8f0 !important;
  color: #94a3b8 !important;
}

[data-theme="light"] .proto-tag,
[data-theme="light"] .badge-mock,
[data-theme="light"] .proto-badge-sm,
[data-theme="light"] .code-tag,
[data-theme="light"] .filter-chip {
  background-color: #f1f5f9 !important;
  border-color: #cbd5e1 !important;
}

[data-theme="light"] .nodes-table {
  background-color: #ffffff !important;
}

[data-theme="light"] .connectivity-item {
  background-color: #f8fafc !important;
  border-color: #e2e8f0 !important;
}

[data-theme="light"] .connectivity-item:hover {
  background-color: #f1f5f9 !important;
  border-color: #0284c7 !important;
}

[data-theme="light"] .connectivity-card .latency-badge {
  background-color: #f1f5f9 !important;
}

[data-theme="light"] .btn-test-icon {
  background-color: #ffffff !important;
  border-color: #cbd5e1 !important;
  color: #64748b !important;
}

[data-theme="light"] .btn-test-icon:hover:not(:disabled) {
  background-color: #0284c7 !important;
  border-color: #0284c7 !important;
  color: #ffffff !important;
}

/* ================= Login Gate ================= */
.login-screen {
  width: 100vw;
  height: 100vh;
  background: var(--bg-main);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 20px;
}

.login-card {
  width: 100%;
  max-width: 400px;
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 16px;
  padding: 32px;
  box-shadow: 0 20px 50px rgba(0, 0, 0, 0.35);
}

.login-brand {
  display: flex;
  align-items: center;
  gap: 14px;
  margin-bottom: 24px;
}

.brand-logo.lg {
  width: 48px;
  height: 48px;
}

.login-brand h1 {
  margin: 0;
  font-size: 22px;
  color: var(--text-main);
}

.login-brand p {
  margin: 4px 0 0;
  font-size: 12px;
  color: var(--text-muted);
}

.login-form {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.login-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.login-field label {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-muted);
}

.login-field input {
  padding: 10px 12px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  color: var(--text-main);
  font-size: 14px;
  outline: none;
}

.login-field input:focus {
  border-color: #38bdf8;
}

.login-error {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  border-radius: 8px;
  background: rgba(239, 68, 68, 0.12);
  border: 1px solid rgba(239, 68, 68, 0.3);
  color: #f87171;
  font-size: 13px;
}

.login-submit {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 11px;
  border-radius: 8px;
  border: none;
  background: linear-gradient(135deg, #0284c7, #2563eb);
  color: #fff;
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
}

.login-submit:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.login-hint {
  margin-top: 18px;
  font-size: 12px;
  color: var(--text-muted);
  line-height: 1.5;
  text-align: center;
}

.login-hint code {
  background: var(--bg-input);
  padding: 2px 5px;
  border-radius: 4px;
  color: #38bdf8;
}

/* ================= Sidebar Footer Row & Default Password Banner ================= */
.footer-actions-stack {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-top: 8px;
}

.footer-utility-row {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 6px;
}

.logout-btn {
  width: 100%;
  height: 28px;
  padding: 0 8px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  white-space: nowrap;
  transition: all 0.15s ease;
}

.logout-btn:hover {
  color: #f87171;
  border-color: rgba(248, 113, 113, 0.45);
  background: rgba(239, 68, 68, 0.1);
}

.default-pwd-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 9px 18px;
  background: rgba(245, 158, 11, 0.12);
  border-bottom: 1px solid rgba(245, 158, 11, 0.3);
  color: #fbbf24;
  font-size: 12.5px;
  flex-shrink: 0;
}

.default-pwd-banner .banner-left {
  display: flex;
  align-items: center;
  gap: 8px;
}

.default-pwd-banner code {
  background: rgba(0, 0, 0, 0.25);
  padding: 1px 5px;
  border-radius: 4px;
}

.banner-link-btn {
  padding: 4px 10px;
  border-radius: 6px;
  border: 1px solid rgba(245, 158, 11, 0.5);
  background: rgba(245, 158, 11, 0.2);
  color: #fde68a;
  font-size: 12px;
  cursor: pointer;
  white-space: nowrap;
}

/* ================= Global Safe Apply 30s Rollback Modal ================= */
.rollback-modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.65);
  backdrop-filter: blur(4px);
  z-index: 9999;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 20px;
}

.rollback-modal {
  width: 100%;
  max-width: 460px;
  background: var(--bg-card);
  border: 1px solid rgba(245, 158, 11, 0.45);
  border-radius: 16px;
  padding: 24px;
  box-shadow: 0 24px 60px rgba(0, 0, 0, 0.5);
}

.rollback-header {
  display: flex;
  gap: 12px;
  align-items: flex-start;
}

.rollback-header h3 {
  margin: 0 0 4px;
  font-size: 17px;
  color: var(--text-main);
}

.rollback-header p {
  margin: 0;
  font-size: 13px;
  color: var(--text-muted);
  line-height: 1.5;
}

.rollback-countdown {
  display: flex;
  align-items: baseline;
  justify-content: center;
  gap: 8px;
  margin: 22px 0;
  padding: 16px;
  border-radius: 12px;
  background: rgba(245, 158, 11, 0.1);
}

.countdown-num {
  font-size: 42px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  color: #f59e0b;
}

.countdown-unit {
  font-size: 14px;
  color: var(--text-muted);
}

.rollback-actions {
  display: flex;
  gap: 10px;
  justify-content: flex-end;
}

.btn-rb-cancel,
.btn-rb-confirm {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 10px 14px;
  border-radius: 8px;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.btn-rb-cancel {
  border: 1px solid rgba(239, 68, 68, 0.4);
  background: rgba(239, 68, 68, 0.12);
  color: #f87171;
}

.btn-rb-confirm {
  border: none;
  background: linear-gradient(135deg, #10b981, #059669);
  color: #fff;
}

/* ================= Mobile Responsive Drawer (< 768px) ================= */
.mobile-topbar {
  display: none;
}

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
    padding: 10px 14px;
    background: var(--bg-sidebar);
    border-bottom: 1px solid var(--border-color);
    z-index: 40;
    flex-shrink: 0;
  }

  .mobile-menu-btn {
    border: 1px solid var(--border-subtle);
    background: var(--bg-input);
    color: var(--text-main);
    border-radius: 8px;
    width: 36px;
    height: 36px;
    display: flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
  }

  .mobile-brand {
    display: flex;
    align-items: center;
    gap: 8px;
    font-weight: 700;
    font-size: 15px;
    color: var(--text-main);
  }

  .mobile-brand-img {
    width: 24px;
    height: 24px;
    border-radius: 6px;
  }

  .mobile-backdrop {
    display: block;
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.5);
    z-index: 45;
  }

  .sidebar {
    position: fixed;
    top: 0;
    left: 0;
    bottom: 0;
    z-index: 50;
    transform: translateX(-100%);
    transition: transform 0.22s ease;
  }

  .sidebar.open {
    transform: translateX(0);
  }

  .default-pwd-banner {
    flex-direction: column;
    align-items: flex-start;
  }
}
.quick-pref-btn {
  width: 100%;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 0 8px;
  border-radius: 6px;
  border: 1px solid var(--border-color);
  background: var(--bg-main);
  color: var(--text-muted);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.15s ease;
}
.quick-pref-btn:hover {
  color: var(--text-main);
  border-color: var(--accent-primary);
}
</style>
