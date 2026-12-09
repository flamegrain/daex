<script setup lang="ts">
import { ref, onMounted } from 'vue'
import {
  Settings,
  Moon,
  Sun,
  Globe,
  User,
  Key,
  Shield,
  CheckCircle2,
  AlertCircle,
  Save,
  Info,
  Server,
  Archive,
  Download,
  Trash2,
  RotateCcw,
  Clock,
  Calendar,
  FolderArchive,
  Plus,
  RefreshCw,
  Eye,
  Bell,
  Upload,
  History,
  Zap,
  Copy
} from 'lucide-vue-next'
import { theme, lang, applyTheme, setLang, t, LOCALE_REGISTRY, type ThemeMode, type LangType } from '../composables/useSettings'
import { toast, askConfirm } from '../composables/useToast'
import ConfigDiffModal from '../components/ConfigDiffModal.vue'
import TailscalePanel from '../components/settings/TailscalePanel.vue'
import HardwareVaultPanel from '../components/settings/HardwareVaultPanel.vue'
import { apiFetch } from '../utils/apiClient'

interface WebUIUserInfo {
  username: string
  role: string
  lanOnly?: boolean
  updatedAt: string
}

interface AutoBackupSettings {
  enabled: boolean
  frequency: 'daily' | 'weekly' | 'monthly'
  time: string
  dayOfWeek: number
  dayOfMonth: number
  keepCount: number
  lastRunAt?: string
  lastStatus?: string
  updatedAt?: string
}

interface SystemBackupItem {
  name: string
  size: number
  modTime: string
  type: string
}

const userInfo = ref<WebUIUserInfo>({
  username: 'admin',
  role: 'admin',
  updatedAt: ''
})

const loadingUser = ref(false)
const savingUser = ref(false)
const savingSecurity = ref(false)
const lanOnly = ref(false)
const allowTailscale = ref(false)
const securityMessage = ref<{ type: 'success' | 'error'; text: string } | null>(null)
const userMessage = ref<{ type: 'success' | 'error'; text: string } | null>(null)

// User Form fields
const editUsername = ref('')
const oldPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')

// Auto Backup Settings State
const autoBackup = ref<AutoBackupSettings>({
  enabled: true,
  frequency: 'daily',
  time: '03:00',
  dayOfWeek: 1,
  dayOfMonth: 1,
  keepCount: 30
})
const loadingBackupSettings = ref(false)
const savingBackupSettings = ref(false)
const backupSettingsMsg = ref<{ type: 'success' | 'error'; text: string } | null>(null)

// System Backups Management State
const systemBackups = ref<SystemBackupItem[]>([])
const loadingBackups = ref(false)
const creatingBackup = ref(false)
const newBackupLabel = ref('')
const backupActionMsg = ref<{ type: 'success' | 'error'; text: string } | null>(null)

// Automation Scheduler (Subscriptions Auto-Refresh & Rules Auto-Update)
const automationCfg = ref({
  subAutoRefresh: false,
  subIntervalHours: 12,
  subLastRunAt: '',
  subLastStatus: '',
  rulesAutoUpdate: false,
  rulesFrequency: 'weekly',
  rulesTime: '04:00',
  rulesDayOfWeek: 1,
  rulesLastRunAt: '',
  rulesLastStatus: ''
})
const savingAutomation = ref(false)
const automationMsg = ref<{ type: 'success' | 'error'; text: string } | null>(null)

// Alert Notifications
const notifyCfg = ref({
  enabled: false,
  channel: 'webhook',
  webhookUrl: '',
  telegramBotToken: '',
  telegramChatId: '',
  events: {
    onServiceDown: true,
    onRollback: true,
    onSubExpiring: true,
    onUpdateFail: true
  },
  subLowTrafficPercent: 10,
  subExpireDays: 3,
  cooldownMinutes: 15
})
const savingNotify = ref(false)
const testingNotify = ref(false)
const notifyMsg = ref<{ type: 'success' | 'error'; text: string } | null>(null)

// Whole-System Snapshot
const snapshotInputRef = ref<HTMLInputElement | null>(null)
const importingSnapshot = ref(false)
const snapshotMsg = ref<{ type: 'success' | 'error'; text: string } | null>(null)

// Admin Operation Audit Log
interface AuditLogItem {
  timestamp: string
  actor: string
  clientIp: string
  action: string
  detail: string
  result: string
}
const auditEntries = ref<AuditLogItem[]>([])
const loadingAudit = ref(false)

async function fetchNotifyConfig() {
  try {
    const res = await apiFetch('/api/settings/notify')
    if (res.ok) {
      const data = await res.json()
      if (data.config) {
        notifyCfg.value = {
          ...notifyCfg.value,
          ...data.config,
          events: { ...notifyCfg.value.events, ...(data.config.events || {}) }
        }
      }
    }
  } catch (e) {
    console.error('Failed to fetch notify config:', e)
  }
}

async function handleSaveNotify() {
  savingNotify.value = true
  notifyMsg.value = null
  try {
    const res = await apiFetch('/api/settings/notify', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(notifyCfg.value)
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      if (data.config) notifyCfg.value = { ...notifyCfg.value, ...data.config }
      notifyMsg.value = { type: 'success', text: t('settings.notify_saved') }
      void fetchAuditLogs()
    } else {
      notifyMsg.value = { type: 'error', text: data.error || `HTTP ${res.status}` }
    }
  } catch (e: any) {
    notifyMsg.value = { type: 'error', text: e?.message || String(e) }
  } finally {
    savingNotify.value = false
  }
}

async function handleTestNotify() {
  testingNotify.value = true
  notifyMsg.value = null
  try {
    const res = await apiFetch('/api/settings/notify/test', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(notifyCfg.value)
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      notifyMsg.value = { type: 'success', text: data.message || 'OK' }
      toast.success(data.message || 'OK')
    } else {
      notifyMsg.value = { type: 'error', text: data.error || `HTTP ${res.status}` }
    }
  } catch (e: any) {
    notifyMsg.value = { type: 'error', text: e?.message || String(e) }
  } finally {
    testingNotify.value = false
  }
}

function handleExportSnapshot() {
  window.open('/api/system/snapshot/export', '_blank')
  setTimeout(() => void fetchAuditLogs(), 1000)
}

function triggerSnapshotImport() {
  snapshotInputRef.value?.click()
}

async function handleSnapshotFileSelected(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (!(await askConfirm(t('settings.snapshot_confirm')))) return

  importingSnapshot.value = true
  snapshotMsg.value = null
  try {
    const fd = new FormData()
    fd.append('file', file)
    const res = await apiFetch('/api/system/snapshot/import', { method: 'POST', body: fd })
    const data = await res.json()
    if (res.ok && data.ok) {
      snapshotMsg.value = { type: 'success', text: data.message || 'Restored' }
      toast.success(data.message || 'Restored')
      await Promise.all([fetchBackupSettings(), fetchAutomationConfig(), fetchNotifyConfig(), fetchSystemBackups(), fetchAuditLogs()])
    } else {
      snapshotMsg.value = { type: 'error', text: data.details ? `${data.error}: ${data.details}` : (data.error || `HTTP ${res.status}`) }
    }
  } catch (err: any) {
    snapshotMsg.value = { type: 'error', text: err?.message || String(err) }
  } finally {
    importingSnapshot.value = false
  }
}

async function fetchAuditLogs() {
  loadingAudit.value = true
  try {
    const res = await apiFetch('/api/settings/audit?limit=80')
    if (res.ok) {
      const data = await res.json()
      auditEntries.value = data.entries || []
    }
  } catch (e) {
    console.error('Failed to fetch audit logs:', e)
  } finally {
    loadingAudit.value = false
  }
}

async function handleClearAuditLogs() {
  if (!(await askConfirm(t('settings.audit_clear_confirm')))) return
  try {
    const res = await apiFetch('/api/settings/audit', { method: 'DELETE' })
    if (res.ok) {
      await fetchAuditLogs()
    }
  } catch (e) {
    console.error('Failed to clear audit logs:', e)
  }
}

async function fetchAutomationConfig() {
  try {
    const res = await apiFetch('/api/settings/automation')
    if (res.ok) {
      automationCfg.value = { ...automationCfg.value, ...(await res.json()) }
    }
  } catch (e) {
    console.error('Failed to fetch automation config:', e)
  }
}

async function handleSaveAutomation() {
  savingAutomation.value = true
  automationMsg.value = null
  try {
    const res = await apiFetch('/api/settings/automation', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(automationCfg.value)
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      if (data.config) automationCfg.value = { ...automationCfg.value, ...data.config }
      automationMsg.value = { type: 'success', text: data.message || t('settings.automation_saved') }
    } else {
      automationMsg.value = { type: 'error', text: data.error || t('settings.save_failed') }
    }
  } catch (e: any) {
    automationMsg.value = { type: 'error', text: t('settings.network_req_fail', { error: e.message }) }
  } finally {
    savingAutomation.value = false
  }
}

async function fetchUserInfo() {
  loadingUser.value = true
  try {
    const res = await apiFetch('/api/settings/user')
    if (res.ok) {
      const data = await res.json()
      userInfo.value = data
      editUsername.value = data.username
      lanOnly.value = Boolean(data.lanOnly)
      allowTailscale.value = Boolean(data.allowTailscale)
    }
  } catch (e) {
    console.error('Failed to fetch user info:', e)
  } finally {
    loadingUser.value = false
  }
}

async function handleSaveUser() {
  userMessage.value = null

  if (!oldPassword.value) {
    userMessage.value = { type: 'error', text: t('settings.pwd_old_required') }
    return
  }

  if (newPassword.value && newPassword.value !== confirmPassword.value) {
    userMessage.value = { type: 'error', text: t('settings.pwd_mismatch') }
    return
  }

  if (newPassword.value && newPassword.value.length < 6) {
    userMessage.value = { type: 'error', text: t('settings.pwd_min_len') }
    return
  }

  savingUser.value = true
  try {
    const res = await apiFetch('/api/settings/user', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        oldPassword: oldPassword.value,
        newUsername: editUsername.value.trim() || undefined,
        newPassword: newPassword.value || undefined
      })
    })
    const data = await res.json()
    if (res.ok) {
      userMessage.value = { type: 'success', text: data.message || t('settings.user_update_success') }
      oldPassword.value = ''
      newPassword.value = ''
      confirmPassword.value = ''
      await fetchUserInfo()
    } else {
      userMessage.value = { type: 'error', text: data.error || t('settings.user_update_fail') }
    }
  } catch (e: any) {
    userMessage.value = { type: 'error', text: t('settings.network_req_fail', { error: e.message }) }
  } finally {
    savingUser.value = false
  }
}

async function handleToggleLanOnly() {
  savingSecurity.value = true
  securityMessage.value = null
  try {
    const res = await apiFetch('/api/settings/security', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ lanOnly: lanOnly.value, allowTailscale: allowTailscale.value })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      securityMessage.value = { type: 'success', text: data.message || t('settings.security_updated') }
    } else {
      lanOnly.value = !lanOnly.value
      securityMessage.value = { type: 'error', text: data.error || t('settings.user_update_fail') }
    }
  } catch (e: any) {
    lanOnly.value = !lanOnly.value
    securityMessage.value = { type: 'error', text: t('settings.network_req_fail', { error: e.message }) }
  } finally {
    savingSecurity.value = false
  }
}

// Auto Backup Settings Methods
async function fetchBackupSettings() {
  loadingBackupSettings.value = true
  try {
    const res = await apiFetch('/api/settings/backup')
    if (res.ok) {
      autoBackup.value = await res.json()
    }
  } catch (e) {
    console.error('Fetch backup settings failed:', e)
  } finally {
    loadingBackupSettings.value = false
  }
}

async function handleSaveBackupSettings() {
  savingBackupSettings.value = true
  backupSettingsMsg.value = null
  try {
    const res = await apiFetch('/api/settings/backup', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(autoBackup.value)
    })
    const data = await res.json()
    if (res.ok) {
      backupSettingsMsg.value = { type: 'success', text: data.message || t('settings.backup_policy_saved') }
    } else {
      backupSettingsMsg.value = { type: 'error', text: data.error || t('settings.save_failed') }
    }
  } catch (e: any) {
    backupSettingsMsg.value = { type: 'error', text: t('settings.network_req_fail', { error: e.message }) }
  } finally {
    savingBackupSettings.value = false
  }
}

// System Backups Management Methods
async function fetchSystemBackups() {
  loadingBackups.value = true
  try {
    const res = await apiFetch('/api/backups')
    if (res.ok) {
      const data = await res.json()
      systemBackups.value = data.backups || []
    }
  } catch (e) {
    console.error('Fetch backups failed:', e)
  } finally {
    loadingBackups.value = false
  }
}

async function handleCreateSystemBackup() {
  creatingBackup.value = true
  backupActionMsg.value = null
  try {
    const res = await apiFetch('/api/backups', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ label: newBackupLabel.value.trim() || 'manual' })
    })
    const data = await res.json()
    if (res.ok) {
      backupActionMsg.value = { type: 'success', text: t('settings.backup_create_success', { file: data.file }) }
      newBackupLabel.value = ''
      await fetchSystemBackups()
    } else {
      backupActionMsg.value = { type: 'error', text: data.error || t('settings.backup_create_fail') }
    }
  } catch (e: any) {
    backupActionMsg.value = { type: 'error', text: t('settings.backup_create_fail') + ': ' + e.message }
  } finally {
    creatingBackup.value = false
  }
}

const showBackupDiffModal = ref(false)
const backupDiffName = ref('')
const backupDiffCurrent = ref('')
const backupDiffTarget = ref('')

async function handlePreviewBackupDiff(name: string) {
  try {
    const res = await apiFetch(`/api/backups/${encodeURIComponent(name)}/content`)
    const data = await res.json()
    if (res.ok && data.ok) {
      backupDiffName.value = name
      backupDiffCurrent.value = data.currentContent || ''
      backupDiffTarget.value = data.backupContent || ''
      showBackupDiffModal.value = true
    } else {
      toast.error(data.error || t('backup.diff_load_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  }
}

async function handleRestoreBackup(name: string) {
  if (!(await askConfirm(t('settings.confirm_restore_backup', { name }), t('settings.confirm_restore_title')))) {
    return
  }
  try {
    const res = await apiFetch('/api/backups/restore', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name })
    })
    const data = await res.json()
    if (res.ok) {
      toast.success(t('settings.restore_success', { message: data.message || '' }))
      await fetchSystemBackups()
    } else {
      toast.error(t('settings.restore_failed', { error: (data.error || '') + ' ' + (data.details || '') }))
    }
  } catch (e: any) {
    toast.error(t('settings.restore_failed', { error: e.message }))
  }
}

async function handleDeleteBackup(name: string) {
  if (!(await askConfirm(t('settings.confirm_delete_backup', { name }), t('settings.confirm_delete_title')))) return
  try {
    const res = await apiFetch(`/api/backups/${encodeURIComponent(name)}`, { method: 'DELETE' })
    if (res.ok) {
      toast.success(t('settings.backup_deleted'))
      await fetchSystemBackups()
    } else {
      const data = await res.json()
      toast.error(t('settings.delete_failed', { error: data.error || '' }))
    }
  } catch (e: any) {
    toast.error(t('settings.delete_failed', { error: e.message }))
  }
}

function handleDownloadBackup(name: string) {
  window.open(`/api/backups/${encodeURIComponent(name)}/download`, '_blank')
}

function formatBytes(bytes: number) {
  if (!bytes || bytes <= 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i]
}

function handleThemeChange(newTheme: ThemeMode) {
  applyTheme(newTheme)
}

function handleLangChange(newLang: LangType) {
  setLang(newLang)
}

function formatDate(iso: string) {
  if (!iso) return '-'
  return new Date(iso).toLocaleString(lang.value, { hour12: false })
}

// Quick Control API Token (iOS Shortcuts / Webhook)
const quickTokenCfg = ref<{ enabled: boolean; token: string; updatedAt?: string }>({
  enabled: false,
  token: ''
})
const savingQuickToken = ref(false)

async function fetchQuickTokenConfig() {
  try {
    const res = await apiFetch('/api/settings/quick-token')
    const data = await res.json()
    if (res.ok && data.ok && data.config) {
      quickTokenCfg.value = data.config
    }
  } catch {
    // ignore
  }
}

async function saveQuickToken(enabled: boolean, rotate = false) {
  savingQuickToken.value = true
  try {
    const res = await apiFetch('/api/settings/quick-token', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled, rotate })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      quickTokenCfg.value = data.config
      toast.success(t('quick_api.saved_toast'))
    } else {
      toast.error(data.error || `HTTP ${res.status}`)
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    savingQuickToken.value = false
  }
}

async function copyQuickExample(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast.success(t('common.copied'))
  } catch {
    toast.error(t('common.copy_failed'))
  }
}

function quickBaseOrigin() {
  return typeof window !== 'undefined' ? window.location.origin : ''
}

// RBAC Sub-Accounts (viewer / operator)
const rbacUsers = ref<{ username: string; role: string; createdAt?: string }[]>([])
const newRbacUser = ref('')
const newRbacPass = ref('')
const newRbacRole = ref<'viewer' | 'operator'>('viewer')
const savingRbac = ref(false)

async function fetchRbacUsers() {
  try {
    const res = await apiFetch('/api/settings/rbac')
    const data = await res.json()
    if (res.ok && data.ok) rbacUsers.value = data.users || []
  } catch {
    // non-admin or unavailable
  }
}

async function addRbacUser() {
  if (!newRbacUser.value.trim() || !newRbacPass.value) return
  savingRbac.value = true
  try {
    const res = await apiFetch('/api/settings/rbac', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        username: newRbacUser.value.trim(),
        password: newRbacPass.value,
        role: newRbacRole.value
      })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      rbacUsers.value = data.users || []
      newRbacUser.value = ''
      newRbacPass.value = ''
      toast.success(t('rbac.saved_toast'))
    } else {
      toast.error(data.error || `HTTP ${res.status}`)
    }
  } finally {
    savingRbac.value = false
  }
}

async function deleteRbacUser(username: string) {
  const res = await apiFetch(`/api/settings/rbac/${encodeURIComponent(username)}`, { method: 'DELETE' })
  const data = await res.json()
  if (res.ok && data.ok) {
    rbacUsers.value = data.users || []
    toast.success(t('rbac.deleted_toast'))
  }
}

onMounted(() => {
  fetchUserInfo()
  fetchBackupSettings()
  fetchAutomationConfig()
  fetchSystemBackups()
  fetchNotifyConfig()
  fetchAuditLogs()
  fetchQuickTokenConfig()
  fetchRbacUsers()
})
</script>

<template>
  <div class="settings-view">
    <!-- Header -->
    <header class="settings-header">
      <div class="header-left">
        <h2>{{ t('settings.title') }}</h2>
        <p class="subtitle">{{ t('settings.subtitle') }}</p>
      </div>
    </header>

    <!-- Main Content Container -->
    <div class="settings-content">
      <!-- Section 1: Appearance & Language -->
      <section class="settings-card">
        <div class="card-title">
          <Globe class="card-icon" :size="18" />
          <h3>{{ t('settings.pref_title') }}</h3>
        </div>

        <div class="form-grid">
          <!-- Theme Setting -->
          <div class="setting-item">
            <label class="setting-label">{{ t('settings.theme') }}</label>
            <div class="theme-options">
              <button
                class="theme-btn"
                :class="{ active: theme === 'dark' }"
                @click="handleThemeChange('dark')"
              >
                <Moon :size="16" />
                <span>{{ t('settings.theme.dark') }}</span>
              </button>
              <button
                class="theme-btn"
                :class="{ active: theme === 'light' }"
                @click="handleThemeChange('light')"
              >
                <Sun :size="16" />
                <span>{{ t('settings.theme.light') }}</span>
              </button>
            </div>
            <span class="setting-desc">{{ t('settings.theme_desc') }}</span>
          </div>

          <!-- Language Setting -->
          <div class="setting-item">
            <label class="setting-label">{{ t('settings.lang') }}</label>
            <div class="lang-selector">
              <select
                :value="lang"
                @change="handleLangChange(($event.target as HTMLSelectElement).value as LangType)"
                class="select-input"
              >
                <option v-for="loc in LOCALE_REGISTRY" :key="loc.code" :value="loc.code">
                  {{ loc.flag }} {{ loc.nativeName }} ({{ loc.englishName }})
                </option>
              </select>
            </div>
            <span class="setting-desc">{{ t('settings.lang_desc') }}</span>
          </div>
        </div>
      </section>

      <!-- Section 2: WebUI User Account -->
      <section class="settings-card">
        <div class="card-title">
          <User class="card-icon" :size="18" />
          <h3>{{ t('settings.user.title') }}</h3>
        </div>

        <!-- Security Disclaimer Notice -->
        <div class="notice-box">
          <Shield class="notice-icon" :size="18" />
          <div class="notice-text">
            <strong>{{ t('common.notice') }}</strong>: {{ t('settings.user.notice') }}
          </div>
        </div>

        <!-- Current User Info Badges -->
        <div class="user-meta-bar">
          <div class="meta-badge">
            <span class="meta-label">{{ t('settings.user.username') }}</span>
            <span class="meta-value bold">{{ userInfo.username }}</span>
          </div>
          <div class="meta-badge">
            <span class="meta-label">{{ t('settings.user.role') }}</span>
            <span class="meta-value role">{{ t('settings.user.role.admin') }}</span>
          </div>
          <div class="meta-badge">
            <span class="meta-label">{{ t('common.time') }}</span>
            <span class="meta-value">{{ formatDate(userInfo.updatedAt) }}</span>
          </div>
        </div>

        <!-- Edit Form -->
        <div class="user-form">
          <div class="form-row">
            <div class="form-field">
              <label>{{ t('settings.edit_username') }}</label>
              <input
                v-model="editUsername"
                type="text"
                :placeholder="t('settings.edit_username_ph')"
                class="text-input"
              />
            </div>
            <div class="form-field">
              <label>{{ t('settings.user.old_pwd') }} <span class="required">*</span></label>
              <input
                v-model="oldPassword"
                type="password"
                :placeholder="t('settings.old_pwd_ph')"
                class="text-input"
              />
            </div>
          </div>

          <div class="form-row">
            <div class="form-field">
              <label>{{ t('settings.user.new_pwd') }} {{ t('settings.new_pwd_note') }}</label>
              <input
                v-model="newPassword"
                type="password"
                :placeholder="t('settings.new_pwd_ph')"
                class="text-input"
              />
            </div>
            <div class="form-field">
              <label>{{ t('settings.user.confirm_pwd') }}</label>
              <input
                v-model="confirmPassword"
                type="password"
                :placeholder="t('settings.confirm_pwd_ph')"
                class="text-input"
              />
            </div>
          </div>

          <!-- Status Message -->
          <div
            v-if="userMessage"
            class="feedback-msg"
            :class="userMessage.type"
          >
            <CheckCircle2 v-if="userMessage.type === 'success'" :size="15" />
            <AlertCircle v-else :size="15" />
            <span>{{ userMessage.text }}</span>
          </div>

          <!-- Submit Button -->
          <div class="form-actions">
            <button
              class="btn-save"
              :disabled="savingUser"
              @click="handleSaveUser"
            >
              <Save :size="15" />
              <span>{{ savingUser ? t('settings.saving_user') : t('settings.save_user_btn') }}</span>
            </button>
          </div>

          <!-- LAN-Only Security Toggle -->
          <div class="backup-switch-row" style="margin-top: 20px; padding-top: 16px; border-top: 1px solid var(--border-color);">
            <div class="switch-info">
              <span class="switch-title">{{ t('settings.lan_only_title') }}</span>
              <span class="switch-desc">{{ t('settings.lan_only_desc') }}</span>
            </div>
            <label class="toggle-switch">
              <input type="checkbox" v-model="lanOnly" :disabled="savingSecurity" @change="handleToggleLanOnly" />
              <span class="slider"></span>
            </label>
          </div>
          <div v-if="securityMessage" class="feedback-msg" :class="securityMessage.type" style="margin-top: 10px;">
            <CheckCircle2 v-if="securityMessage.type === 'success'" :size="15" />
            <AlertCircle v-else :size="15" />
            <span>{{ securityMessage.text }}</span>
          </div>
        </div>
      </section>

      <!-- Section 2.5: Tailscale / Headscale Remote Mesh & Safe dae Coexistence -->
      <TailscalePanel @security-sync="(v) => { allowTailscale = v }" />

      <!-- Section 2.6: Phase 3 Anti-Loss PIN Vault, E2E Cloud Sync & Hardware Switch/LED -->
      <HardwareVaultPanel />

      <!-- Section 3: Configuration Auto Backup Strategy -->
      <section class="settings-card">
        <div class="card-title">
          <Calendar class="card-icon" :size="18" />
          <h3>{{ t('settings.auto_backup_title') }}</h3>
        </div>

        <div class="auto-backup-form">
          <!-- Switch Item -->
          <div class="backup-switch-row">
            <div class="switch-info">
              <span class="switch-title">{{ t('settings.auto_backup_switch') }}</span>
              <span class="switch-desc">{{ t('settings.auto_backup_desc') }}</span>
            </div>
            <label class="toggle-switch">
              <input type="checkbox" v-model="autoBackup.enabled" />
              <span class="slider"></span>
            </label>
          </div>

          <div v-if="autoBackup.enabled" class="backup-controls-grid">
            <div class="setting-item">
              <label class="setting-label">{{ t('settings.backup_frequency') }}</label>
              <select v-model="autoBackup.frequency" class="select-input">
                <option value="daily">{{ t('settings.freq_daily') }}</option>
                <option value="weekly">{{ t('settings.freq_weekly') }}</option>
                <option value="monthly">{{ t('settings.freq_monthly') }}</option>
              </select>
            </div>

            <!-- If weekly -->
            <div v-if="autoBackup.frequency === 'weekly'" class="setting-item">
              <label class="setting-label">{{ t('settings.day_of_week') }}</label>
              <select v-model="autoBackup.dayOfWeek" class="select-input">
                <option :value="1">{{ t('settings.day_mon') }}</option>
                <option :value="2">{{ t('settings.day_tue') }}</option>
                <option :value="3">{{ t('settings.day_wed') }}</option>
                <option :value="4">{{ t('settings.day_thu') }}</option>
                <option :value="5">{{ t('settings.day_fri') }}</option>
                <option :value="6">{{ t('settings.day_sat') }}</option>
                <option :value="7">{{ t('settings.day_sun') }}</option>
              </select>
            </div>

            <!-- If monthly -->
            <div v-if="autoBackup.frequency === 'monthly'" class="setting-item">
              <label class="setting-label">{{ t('settings.day_of_month') }}</label>
              <select v-model="autoBackup.dayOfMonth" class="select-input">
                <option v-for="d in 28" :key="d" :value="d">{{ d }} {{ t('settings.day_suffix') }}</option>
              </select>
            </div>

            <div class="setting-item">
              <label class="setting-label">{{ t('settings.backup_time') }}</label>
              <input
                v-model="autoBackup.time"
                type="time"
                class="text-input"
              />
            </div>

            <div class="setting-item">
              <label class="setting-label">{{ t('settings.keep_count') }}</label>
              <select v-model="autoBackup.keepCount" class="select-input">
                <option :value="7">{{ t('settings.keep_format', { count: 7 }) }}</option>
                <option :value="15">{{ t('settings.keep_format', { count: 15 }) }}</option>
                <option :value="30">{{ t('settings.keep_format', { count: 30 }) }}</option>
                <option :value="60">{{ t('settings.keep_format', { count: 60 }) }}</option>
              </select>
            </div>
          </div>

          <!-- Status Message -->
          <div v-if="autoBackup.lastRunAt" class="feedback-msg success" style="margin-bottom: 10px;">
            <Clock :size="15" />
            <span>{{ t('settings.auto_backup_last_run', { time: autoBackup.lastRunAt, status: autoBackup.lastStatus || t('settings.auto_backup_executed') }) }}</span>
          </div>
          <div
            v-if="backupSettingsMsg"
            class="feedback-msg"
            :class="backupSettingsMsg.type"
          >
            <CheckCircle2 v-if="backupSettingsMsg.type === 'success'" :size="15" />
            <AlertCircle v-else :size="15" />
            <span>{{ backupSettingsMsg.text }}</span>
          </div>

          <!-- Submit Button -->
          <div class="form-actions">
            <button
              class="btn-save"
              :disabled="savingBackupSettings"
              @click="handleSaveBackupSettings"
            >
              <Save :size="15" />
              <span>{{ savingBackupSettings ? t('settings.saving_backup') : t('settings.save_auto_backup') }}</span>
            </button>
          </div>
        </div>
      </section>

      <!-- Section 4: dae System Backups Management -->
      <section class="settings-card">
        <div class="card-title justify-between">
          <div class="title-left">
            <FolderArchive class="card-icon" :size="18" />
            <h3>{{ t('settings.system_backups_title') }}</h3>
          </div>
          <span class="count-badge">{{ t('settings.backups_count', { count: systemBackups.length }) }}</span>
        </div>

        <!-- Quick Instant Backup Bar -->
        <div class="create-backup-bar">
          <input
            v-model="newBackupLabel"
            type="text"
            :placeholder="t('settings.backup_ph')"
            class="text-input flex-1"
          />
          <button
            class="btn-action primary"
            :disabled="creatingBackup"
            @click="handleCreateSystemBackup"
          >
            <Plus :size="14" />
            <span>{{ creatingBackup ? t('settings.creating_backup') : t('settings.create_backup_btn') }}</span>
          </button>
        </div>

        <div
          v-if="backupActionMsg"
          class="feedback-msg"
          :class="backupActionMsg.type"
        >
          <CheckCircle2 v-if="backupActionMsg.type === 'success'" :size="15" />
          <AlertCircle v-else :size="15" />
          <span>{{ backupActionMsg.text }}</span>
        </div>

        <!-- Backup List Table -->
        <div class="backup-table-wrapper table-wrap">
          <div v-if="systemBackups.length === 0" class="empty-backups">
            <Archive class="empty-icon" :size="36" />
            <p>{{ t('settings.empty_backups') }}</p>
          </div>

          <table v-else class="backup-table">
            <thead>
              <tr>
                <th>{{ t('settings.col_backup_name') }}</th>
                <th style="width: 110px">{{ t('settings.col_backup_size') }}</th>
                <th style="width: 170px">{{ t('settings.col_backup_time') }}</th>
                <th style="width: 170px; text-align: right">{{ t('settings.col_backup_actions') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="b in systemBackups" :key="b.name">
                <td class="name-cell">
                  <div class="name-box">
                    <span class="file-name">{{ b.name }}</span>
                    <span v-if="b.type" class="type-pill">{{ b.type }}</span>
                  </div>
                </td>
                <td class="mono-text">{{ formatBytes(b.size) }}</td>
                <td class="time-cell">{{ formatDate(b.modTime) }}</td>
                <td class="actions-cell">
                  <button
                    class="btn-cell-action download"
                    @click="handlePreviewBackupDiff(b.name)"
                    :title="t('backup.diff_btn')"
                  >
                    <Eye :size="13" />
                  </button>
                  <button
                    class="btn-cell-action restore"
                    @click="handleRestoreBackup(b.name)"
                    :title="t('settings.btn_restore')"
                  >
                    <RotateCcw :size="13" /> {{ t('settings.btn_restore') }}
                  </button>
                  <button
                    class="btn-cell-action download"
                    @click="handleDownloadBackup(b.name)"
                    :title="t('settings.btn_download')"
                  >
                    <Download :size="13" />
                  </button>
                  <button
                    class="btn-cell-action delete"
                    @click="handleDeleteBackup(b.name)"
                    :title="t('settings.btn_delete')"
                  >
                    <Trash2 :size="13" />
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <!-- Section 4.5: Subscription & Rules Auto-Update Scheduler -->
      <section class="settings-card">
        <div class="card-title">
          <RefreshCw class="card-icon" :size="18" />
          <h3>{{ t('settings.automation_title') }}</h3>
        </div>

        <div class="backup-switch-row">
          <div class="switch-info">
            <span class="switch-title">{{ t('settings.automation_sub_title') }}</span>
            <span class="switch-desc">
              {{ t('settings.automation_sub_desc') }}
              <template v-if="automationCfg.subLastRunAt"> · {{ t('settings.automation_last_run', { time: automationCfg.subLastRunAt, status: automationCfg.subLastStatus || '-' }) }}</template>
            </span>
          </div>
          <label class="toggle-switch">
            <input type="checkbox" v-model="automationCfg.subAutoRefresh" />
            <span class="slider"></span>
          </label>
        </div>

        <div v-if="automationCfg.subAutoRefresh" class="form-row" style="margin-top: 10px;">
          <div class="form-field">
            <label>{{ t('settings.automation_sub_interval') }}</label>
            <select v-model.number="automationCfg.subIntervalHours" class="text-input">
              <option :value="6">{{ t('settings.automation_every_hours', { hours: 6 }) }}</option>
              <option :value="12">{{ t('settings.automation_every_hours', { hours: 12 }) }}</option>
              <option :value="24">{{ t('settings.automation_every_hours', { hours: 24 }) }}</option>
              <option :value="48">{{ t('settings.automation_every_hours', { hours: 48 }) }}</option>
            </select>
          </div>
        </div>

        <div class="backup-switch-row" style="margin-top: 16px; padding-top: 14px; border-top: 1px solid var(--border-color);">
          <div class="switch-info">
            <span class="switch-title">{{ t('settings.automation_rules_title') }}</span>
            <span class="switch-desc">
              {{ t('settings.automation_rules_desc') }}
              <template v-if="automationCfg.rulesLastRunAt"> · {{ t('settings.automation_last_run', { time: automationCfg.rulesLastRunAt, status: automationCfg.rulesLastStatus || '-' }) }}</template>
            </span>
          </div>
          <label class="toggle-switch">
            <input type="checkbox" v-model="automationCfg.rulesAutoUpdate" />
            <span class="slider"></span>
          </label>
        </div>

        <div v-if="automationCfg.rulesAutoUpdate" class="form-row" style="margin-top: 10px;">
          <div class="form-field">
            <label>{{ t('settings.automation_rules_freq') }}</label>
            <select v-model="automationCfg.rulesFrequency" class="text-input">
              <option value="weekly">{{ t('settings.automation_freq_weekly') }}</option>
              <option value="daily">{{ t('settings.automation_freq_daily') }}</option>
            </select>
          </div>
          <div v-if="automationCfg.rulesFrequency === 'weekly'" class="form-field">
            <label>{{ t('settings.automation_day_of_week') }}</label>
            <select v-model.number="automationCfg.rulesDayOfWeek" class="text-input">
              <option :value="1">{{ t('settings.day_mon') }}</option>
              <option :value="2">{{ t('settings.day_tue') }}</option>
              <option :value="3">{{ t('settings.day_wed') }}</option>
              <option :value="4">{{ t('settings.day_thu') }}</option>
              <option :value="5">{{ t('settings.day_fri') }}</option>
              <option :value="6">{{ t('settings.day_sat') }}</option>
              <option :value="7">{{ t('settings.day_sun') }}</option>
            </select>
          </div>
          <div class="form-field">
            <label>{{ t('settings.automation_exec_time') }}</label>
            <input v-model="automationCfg.rulesTime" type="time" class="text-input" />
          </div>
        </div>

        <div v-if="automationMsg" class="feedback-msg" :class="automationMsg.type" style="margin-top: 12px;">
          <CheckCircle2 v-if="automationMsg.type === 'success'" :size="15" />
          <AlertCircle v-else :size="15" />
          <span>{{ automationMsg.text }}</span>
        </div>

        <div class="form-actions" style="margin-top: 14px;">
          <button class="btn-save" :disabled="savingAutomation" @click="handleSaveAutomation">
            <Save :size="15" />
            <span>{{ savingAutomation ? t('common.saving') : t('settings.automation_save_btn') }}</span>
          </button>
        </div>
      </section>

      <!-- Section 4.6: Alert Notifications -->
      <section class="settings-card">
        <div class="card-title">
          <Bell class="card-icon" :size="18" />
          <h3>{{ t('settings.notify_title') }}</h3>
        </div>

        <div class="backup-switch-row">
          <div class="switch-info">
            <span class="switch-title">{{ t('settings.notify_enable') }}</span>
            <span class="switch-desc">{{ t('settings.notify_enable_desc') }}</span>
          </div>
          <label class="toggle-switch">
            <input type="checkbox" v-model="notifyCfg.enabled" />
            <span class="slider"></span>
          </label>
        </div>

        <div class="form-row" style="margin-top: 12px;">
          <div class="form-field">
            <label>{{ t('settings.notify_channel') }}</label>
            <select v-model="notifyCfg.channel" class="text-input">
              <option value="webhook">Webhook (JSON)</option>
              <option value="telegram">Telegram Bot</option>
              <option value="bark">Bark (iOS)</option>
              <option value="feishu">Feishu / Lark Bot</option>
            </select>
          </div>
          <div class="form-field">
            <label>{{ t('settings.notify_cooldown') }}</label>
            <input v-model.number="notifyCfg.cooldownMinutes" type="number" min="1" max="1440" class="text-input" />
          </div>
        </div>

        <div v-if="notifyCfg.channel !== 'telegram'" class="form-field" style="margin-top: 10px;">
          <label>{{ t('settings.notify_webhook_url') }}</label>
          <input v-model="notifyCfg.webhookUrl" type="url" class="text-input mono" placeholder="https://..." />
        </div>
        <div v-else class="form-row" style="margin-top: 10px;">
          <div class="form-field">
            <label>{{ t('settings.notify_tg_token') }}</label>
            <input v-model="notifyCfg.telegramBotToken" type="password" class="text-input mono" placeholder="123456:ABC-DEF..." />
          </div>
          <div class="form-field">
            <label>{{ t('settings.notify_tg_chat') }}</label>
            <input v-model="notifyCfg.telegramChatId" type="text" class="text-input mono" placeholder="-1001234567890" />
          </div>
        </div>

        <div class="notify-events-row">
          <label class="notify-check"><input type="checkbox" v-model="notifyCfg.events.onServiceDown" /><span>{{ t('settings.notify_ev_down') }}</span></label>
          <label class="notify-check"><input type="checkbox" v-model="notifyCfg.events.onRollback" /><span>{{ t('settings.notify_ev_rollback') }}</span></label>
          <label class="notify-check"><input type="checkbox" v-model="notifyCfg.events.onSubExpiring" /><span>{{ t('settings.notify_ev_sub') }}</span></label>
        </div>

        <div v-if="notifyMsg" class="feedback-msg" :class="notifyMsg.type" style="margin-top: 12px;">
          <CheckCircle2 v-if="notifyMsg.type === 'success'" :size="15" />
          <AlertCircle v-else :size="15" />
          <span>{{ notifyMsg.text }}</span>
        </div>

        <div class="form-actions notify-actions" style="margin-top: 14px;">
          <button class="ui-btn" :disabled="testingNotify" @click="handleTestNotify">
            <Bell :size="14" />
            <span>{{ t('settings.notify_test_btn') }}</span>
          </button>
          <button class="btn-save" :disabled="savingNotify" @click="handleSaveNotify">
            <Save :size="15" />
            <span>{{ savingNotify ? t('common.saving') : t('settings.notify_save_btn') }}</span>
          </button>
        </div>
      </section>

      <!-- Section 4.65: Quick Control API Token (iOS Shortcuts / Webhook) -->
      <section class="settings-card">
        <div class="card-title">
          <Zap class="card-icon" :size="18" />
          <h3>{{ t('quick_api.title') }}</h3>
        </div>
        <div class="backup-switch-row">
          <div class="switch-info">
            <span class="switch-title">{{ t('quick_api.enable_label') }}</span>
            <span class="switch-desc">{{ t('quick_api.enable_desc') }}</span>
          </div>
          <label class="toggle-switch">
            <input
              type="checkbox"
              :checked="quickTokenCfg.enabled"
              :disabled="savingQuickToken"
              @change="saveQuickToken(($event.target as HTMLInputElement).checked, false)"
            />
            <span class="slider"></span>
          </label>
        </div>

        <div v-if="quickTokenCfg.enabled && quickTokenCfg.token" style="margin-top: 12px; display: flex; flex-direction: column; gap: 10px;">
          <div class="form-field">
            <label>{{ t('quick_api.token_label') }}</label>
            <div style="display: flex; gap: 8px; flex-wrap: wrap;">
              <input class="text-input mono" readonly :value="quickTokenCfg.token" style="flex: 1; min-width: 180px;" />
              <button class="ui-btn" @click="copyQuickExample(quickTokenCfg.token)">
                <Copy :size="13" />
                <span>{{ t('common.copy') }}</span>
              </button>
              <button class="ui-btn" :disabled="savingQuickToken" @click="saveQuickToken(true, true)">
                <RefreshCw :size="13" />
                <span>{{ t('quick_api.rotate_btn') }}</span>
              </button>
            </div>
          </div>

          <div class="form-field">
            <label>{{ t('quick_api.shortcuts_label') }}</label>
            <div style="display: flex; flex-wrap: wrap; gap: 6px;">
              <button
                class="ui-btn sm"
                @click="copyQuickExample(`curl -s '${quickBaseOrigin()}/api/quick/status?token=${quickTokenCfg.token}'`)"
              >
                <Copy :size="12" /> {{ t('quick_api.copy_status') }}
              </button>
              <button
                class="ui-btn sm"
                @click="copyQuickExample(`curl -s -X POST '${quickBaseOrigin()}/api/quick/mode?mode=rule&token=${quickTokenCfg.token}'`)"
              >
                <Copy :size="12" /> {{ t('quick_api.copy_rule') }}
              </button>
              <button
                class="ui-btn sm"
                @click="copyQuickExample(`curl -s -X POST '${quickBaseOrigin()}/api/quick/mode?mode=global&token=${quickTokenCfg.token}'`)"
              >
                <Copy :size="12" /> {{ t('quick_api.copy_global') }}
              </button>
              <button
                class="ui-btn sm"
                @click="copyQuickExample(`curl -s -X POST '${quickBaseOrigin()}/api/quick/mode?mode=direct&token=${quickTokenCfg.token}'`)"
              >
                <Copy :size="12" /> {{ t('quick_api.copy_direct') }}
              </button>
              <button
                class="ui-btn sm"
                @click="copyQuickExample(`curl -s -X POST '${quickBaseOrigin()}/api/quick/sub-refresh?token=${quickTokenCfg.token}'`)"
              >
                <Copy :size="12" /> {{ t('quick_api.copy_sub') }}
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- Section 4.66: Multi-Role Sub-Accounts (RBAC) -->
      <section class="settings-card">
        <div class="card-title">
          <User class="card-icon" :size="18" />
          <h3>{{ t('rbac.title') }}</h3>
        </div>
        <p class="setting-desc" style="margin-bottom: 12px;">{{ t('rbac.desc') }}</p>

        <form @submit.prevent="addRbacUser" class="rbac-add-form">
          <input v-model="newRbacUser" class="text-input" :placeholder="t('rbac.username_ph')" />
          <input v-model="newRbacPass" type="password" class="text-input" :placeholder="t('rbac.password_ph')" />
          <select v-model="newRbacRole" class="text-input">
            <option value="viewer">{{ t('rbac.role_viewer') }}</option>
            <option value="operator">{{ t('rbac.role_operator') }}</option>
          </select>
          <button type="submit" class="ui-btn primary" :disabled="savingRbac || !newRbacUser.trim() || newRbacPass.length < 6">
            <Plus :size="13" />
            <span>{{ t('common.add') }}</span>
          </button>
        </form>

        <div v-if="!rbacUsers.length" class="setting-desc">{{ t('rbac.empty') }}</div>
        <div v-else style="display: flex; flex-direction: column; gap: 6px;">
          <div
            v-for="u in rbacUsers"
            :key="u.username"
            style="display: flex; align-items: center; justify-content: space-between; padding: 8px 10px; border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--bg-inset);"
          >
            <div style="display: flex; align-items: center; gap: 8px;">
              <strong class="mono">{{ u.username }}</strong>
              <span class="ui-badge" :class="u.role === 'operator' ? 'info' : ''">{{ u.role }}</span>
            </div>
            <button class="ui-btn icon sm ghost danger" @click="deleteRbacUser(u.username)" :title="t('common.delete')">
              <Trash2 :size="13" />
            </button>
          </div>
        </div>
      </section>

      <!-- Section 4.7: Whole-System Snapshot Export / Import -->
      <section class="settings-card">
        <div class="card-title">
          <FolderArchive class="card-icon" :size="18" />
          <h3>{{ t('settings.snapshot_title') }}</h3>
        </div>
        <p class="setting-desc" style="margin-bottom: 12px;">{{ t('settings.snapshot_desc') }}</p>
        <div class="snapshot-actions">
          <button class="ui-btn primary" @click="handleExportSnapshot">
            <Download :size="14" />
            <span>{{ t('settings.snapshot_export') }}</span>
          </button>
          <button class="ui-btn" :disabled="importingSnapshot" @click="triggerSnapshotImport">
            <Upload :size="14" />
            <span>{{ importingSnapshot ? t('settings.snapshot_importing') : t('settings.snapshot_import') }}</span>
          </button>
          <input ref="snapshotInputRef" type="file" accept=".tar.gz,.tgz,application/gzip" style="display: none;" @change="handleSnapshotFileSelected" />
        </div>
        <div v-if="snapshotMsg" class="feedback-msg" :class="snapshotMsg.type" style="margin-top: 12px;">
          <CheckCircle2 v-if="snapshotMsg.type === 'success'" :size="15" />
          <AlertCircle v-else :size="15" />
          <span>{{ snapshotMsg.text }}</span>
        </div>
      </section>

      <!-- Section 4.8: Admin Operation Audit Log -->
      <section class="settings-card">
        <div class="card-title justify-between">
          <div class="title-left">
            <History class="card-icon" :size="18" />
            <h3>{{ t('settings.audit_title') }}</h3>
            <span class="count-badge">{{ auditEntries.length }}</span>
          </div>
          <div class="audit-head-tools">
            <button class="ui-btn sm" :disabled="loadingAudit" @click="fetchAuditLogs">
              <RefreshCw :size="12" :class="{ spin: loadingAudit }" />
            </button>
            <button v-if="auditEntries.length > 0" class="ui-btn sm danger" @click="handleClearAuditLogs">
              <Trash2 :size="12" />
              <span>{{ t('settings.audit_clear') }}</span>
            </button>
          </div>
        </div>
        <div v-if="auditEntries.length === 0" class="setting-desc">{{ t('settings.audit_empty') }}</div>
        <div v-else class="audit-list">
          <div v-for="(entry, idx) in auditEntries" :key="idx" class="audit-row">
            <span class="mono t-caption audit-ts">{{ entry.timestamp }}</span>
            <span class="ui-badge mono" :class="entry.result === 'ok' ? 'ok' : 'err'">{{ entry.action }}</span>
            <span class="mono t-caption">{{ entry.actor }}@{{ entry.clientIp }}</span>
            <span class="t-small audit-detail">{{ entry.detail }}</span>
          </div>
        </div>
      </section>

      <!-- Section 5: About & Gateway Info -->
      <section class="settings-card">
        <div class="card-title">
          <Info class="card-icon" :size="18" />
          <h3>{{ t('settings.about.title') }}</h3>
        </div>

        <div class="about-grid">
          <div class="about-item">
            <span class="about-label">{{ t('settings.about.comp_label') }}</span>
            <span class="about-value">{{ t('settings.about.comp_value') }}</span>
          </div>
          <div class="about-item">
            <span class="about-label">{{ t('settings.about.kernel_label') }}</span>
            <span class="about-value">{{ t('settings.about.kernel_value') }}</span>
          </div>
          <div class="about-item">
            <span class="about-label">{{ t('settings.about.arch_label') }}</span>
            <span class="about-value">{{ t('settings.about.arch_value') }}</span>
          </div>
          <div class="about-item">
            <span class="about-label">{{ t('settings.about.rules_label') }}</span>
            <span class="about-value">{{ t('settings.about.rules_value') }}</span>
          </div>
        </div>
      </section>
    </div>

    <!-- Backup Diff Preview Modal -->
    <ConfigDiffModal
      :visible="showBackupDiffModal"
      :config-name="backupDiffName"
      :original-content="backupDiffCurrent"
      :current-content="backupDiffTarget"
      :saving="false"
      :reload-after-save="false"
      :safe-apply="false"
      :custom-title="t('backup.diff_title', { name: backupDiffName })"
      :confirm-label="t('backup.diff_confirm_restore')"
      @close="showBackupDiffModal = false"
      @confirm-save="() => { showBackupDiffModal = false; handleRestoreBackup(backupDiffName) }"
    />
  </div>
</template>

<style scoped>
.settings-view {
  display: flex;
  flex-direction: column;
  height: 100%;
  width: 100%;
  background: var(--bg-canvas);
  color: var(--text-2);
  overflow-y: auto;
  overflow-x: hidden;
  box-sizing: border-box;
}

.settings-header {
  min-height: var(--topbar-h);
  display: flex;
  flex-direction: column;
  justify-content: center;
  padding: 8px var(--sp-4);
  background: var(--bg-canvas);
  border-bottom: 1px solid var(--border);
  width: 100%;
  box-sizing: border-box;
  flex-shrink: 0;
}

.settings-header h2 {
  margin: 0;
  font-size: var(--fs-lg);
  line-height: var(--lh-lg);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.subtitle {
  margin: 2px 0 0;
  font-size: var(--fs-sm);
  color: var(--text-3);
}

.settings-content {
  padding: var(--sp-3) var(--sp-4) var(--sp-6);
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
  width: 100%;
  box-sizing: border-box;
}

.settings-card {
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  padding: var(--sp-3);
  width: 100%;
  box-sizing: border-box;
}

.card-title {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  margin-bottom: var(--sp-3);
  padding-bottom: var(--sp-2);
  border-bottom: 1px solid var(--border);
}

.card-title.justify-between {
  justify-content: space-between;
}

.title-left {
  display: flex;
  align-items: center;
  gap: 8px;
}

.card-title h3 {
  margin: 0;
  font-size: var(--fs-lg);
  font-weight: 600;
  color: var(--text-main);
}

.card-icon {
  color: var(--accent);
}

.count-badge {
  font-size: var(--fs-sm);
  color: var(--text-muted);
  background: var(--bg-input);
  padding: 3px 8px;
  border-radius: 12px;
  border: 1px solid var(--border-color);
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
  gap: 20px;
}

.setting-item {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.setting-label {
  font-size: var(--fs-md);
  font-weight: 500;
  color: var(--text-main);
}

.setting-desc {
  font-size: var(--fs-sm);
  color: var(--text-muted);
}

.theme-options {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}

.theme-btn {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 8px 16px;
  background: var(--bg-input);
  border: 1px solid var(--border-color);
  border-radius: 6px;
  color: var(--text-muted);
  font-size: var(--fs-md);
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.15s ease;
}

.theme-btn:hover {
  background: var(--border-color);
  color: var(--text-main);
}

.theme-btn.active {
  background: var(--accent-soft);
  border-color: var(--accent);
  color: var(--accent);
  box-shadow: 0 0 10px color-mix(in srgb, var(--accent) 20%, transparent);
}

.select-input, .text-input {
  width: 100%;
  padding: 8px 12px;
  background: var(--bg-input);
  border: 1px solid var(--border-color);
  border-radius: 6px;
  color: var(--text-main);
  font-size: var(--fs-md);
  outline: none;
  transition: border-color 0.15s, box-shadow 0.15s;
  box-sizing: border-box;
}

.select-input:focus, .text-input:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--accent) 20%, transparent);
}

.notice-box {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 12px 16px;
  background: var(--accent-soft);
  border: 1px solid color-mix(in srgb, var(--accent) 20%, transparent);
  border-radius: 6px;
  margin-bottom: 20px;
}

.notice-icon {
  color: var(--accent);
  margin-top: 2px;
  flex-shrink: 0;
}

.notice-text {
  font-size: var(--fs-md);
  color: var(--text-main);
  line-height: 1.5;
}

.user-meta-bar {
  display: flex;
  gap: 16px;
  padding: 12px 16px;
  background: var(--bg-input);
  border-radius: 6px;
  border: 1px solid var(--border-color);
  margin-bottom: 20px;
  flex-wrap: wrap;
}

.meta-badge {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.meta-label {
  font-size: var(--fs-xs);
  color: var(--text-muted);
  text-transform: uppercase;
}

.meta-value {
  font-size: var(--fs-md);
  color: var(--text-main);
}

.meta-value.bold {
  font-weight: 600;
}

.meta-value.role {
  color: var(--accent);
  font-weight: 500;
}

.user-form, .auto-backup-form {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.form-row {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  gap: 16px;
}

.form-field {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.form-field label {
  font-size: var(--fs-md);
  color: var(--text-muted);
}

.required {
  color: var(--err);
}

.feedback-msg {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  border-radius: 6px;
  font-size: var(--fs-md);
}

.feedback-msg.success {
  background: var(--ok-soft);
  border: 1px solid color-mix(in srgb, var(--ok) 30%, transparent);
  color: var(--ok);
}

.feedback-msg.error {
  background: var(--err-soft);
  border: 1px solid color-mix(in srgb, var(--err) 30%, transparent);
  color: var(--err);
}

.form-actions {
  display: flex;
  justify-content: flex-end;
  margin-top: 8px;
}

.btn-save {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 8px 20px;
  background: var(--accent);
  border: none;
  border-radius: 6px;
  color: var(--text-on-accent);
  font-size: var(--fs-md);
  font-weight: 500;
  cursor: pointer;
  transition: all 0.15s;
}

.btn-save:hover:not(:disabled) {
  background: var(--accent);
}

.btn-save:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

/* Auto Backup Styles */
.backup-switch-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 16px;
  background: var(--bg-input);
  border: 1px solid var(--border-color);
  border-radius: 8px;
}

.switch-info {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.switch-title {
  font-size: var(--fs-lg);
  font-weight: 600;
  color: var(--text-main);
}

.switch-desc {
  font-size: var(--fs-sm);
  color: var(--text-muted);
}

.toggle-switch {
  position: relative;
  display: inline-block;
  width: 44px;
  height: 24px;
}

.toggle-switch input {
  opacity: 0;
  width: 0;
  height: 0;
}

.slider {
  position: absolute;
  cursor: pointer;
  top: 0; left: 0; right: 0; bottom: 0;
  background-color: var(--border-color);
  transition: .3s;
  border-radius: 24px;
}

.slider:before {
  position: absolute;
  content: "";
  height: 18px;
  width: 18px;
  left: 3px;
  bottom: 3px;
  background-color: white;
  transition: .3s;
  border-radius: 50%;
}

input:checked + .slider {
  background-color: var(--ok);
}

input:checked + .slider:before {
  transform: translateX(20px);
}

.backup-controls-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 16px;
  padding: 16px;
  background: var(--accent-soft);
  border: 1px dashed color-mix(in srgb, var(--accent) 25%, transparent);
  border-radius: 8px;
}

/* System Backups Styles */
.create-backup-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 16px;
}

.flex-1 {
  flex: 1 1 240px;
  min-width: 220px;
}

.btn-action.primary {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 16px;
  background: var(--accent);
  color: var(--text-on-accent);
  border: none;
  border-radius: 6px;
  font-size: var(--fs-md);
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  transition: background 0.15s;
}

.btn-action.primary:hover:not(:disabled) {
  background: var(--accent);
}

.backup-table-wrapper {
  border: 1px solid var(--border-color);
  border-radius: 8px;
  overflow-x: auto;
  overflow-y: hidden;
  width: 100%;
  background: var(--bg-card);
}

.empty-backups {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 36px 20px;
  color: var(--text-muted);
  gap: 10px;
}

.empty-icon {
  color: var(--text-muted);
  opacity: 0.6;
}

.backup-table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--fs-md);
}

.backup-table th {
  background: var(--bg-input);
  color: var(--text-muted);
  padding: 10px 14px;
  font-weight: 500;
  text-align: left;
  border-bottom: 1px solid var(--border-color);
}

.backup-table td {
  padding: 10px 14px;
  border-bottom: 1px solid var(--border-color);
  color: var(--text-main);
}

.name-cell .name-box {
  display: flex;
  align-items: center;
  gap: 8px;
}

.file-name {
  font-family: var(--font-mono);
  font-size: var(--fs-sm);
}

.type-pill {
  font-size: var(--fs-xs);
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--accent-soft);
  color: var(--accent);
}

.mono-text {
  font-family: var(--font-mono);
  color: var(--text-muted);
  font-size: var(--fs-sm);
}

.time-cell {
  font-size: var(--fs-sm);
  color: var(--text-muted);
}

.rbac-add-form {
  display: grid;
  grid-template-columns: 1fr 1fr 0.9fr auto;
  gap: 8px;
  margin-bottom: 12px;
}
@media (max-width: 680px) {
  .rbac-add-form {
    grid-template-columns: 1fr;
  }
}

.actions-cell {
  text-align: right;
  white-space: nowrap;
}

.btn-cell-action {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 8px;
  border-radius: 4px;
  border: 1px solid transparent;
  font-size: var(--fs-xs);
  cursor: pointer;
  margin-left: 6px;
  transition: all 0.15s;
}

.btn-cell-action.restore {
  background: var(--ok-soft);
  color: var(--ok);
  border-color: color-mix(in srgb, var(--ok) 25%, transparent);
}

.btn-cell-action.restore:hover {
  background: var(--ok);
  color: var(--text-on-accent);
}

.btn-cell-action.download {
  background: var(--bg-input);
  color: var(--text-muted);
  border-color: var(--border-color);
}

.btn-cell-action.download:hover {
  color: var(--text-main);
  border-color: var(--accent);
}

.btn-cell-action.delete {
  background: var(--err-soft);
  color: var(--err);
  border-color: color-mix(in srgb, var(--err) 20%, transparent);
}

.btn-cell-action.delete:hover {
  background: var(--err);
  color: var(--text-on-accent);
}

.about-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
  gap: 16px;
}

.about-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 12px;
  background: var(--bg-input);
  border-radius: 6px;
  border: 1px solid var(--border-color);
}

.about-label {
  font-size: var(--fs-sm);
  color: var(--text-muted);
}

.about-value {
  font-size: var(--fs-md);
  font-weight: 500;
  color: var(--text-main);
}
.notify-events-row {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 18px;
  margin-top: 12px;
}
.notify-check {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--fs-sm);
  color: var(--text-2);
  cursor: pointer;
}
.notify-actions,
.snapshot-actions,
.audit-head-tools {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--sp-2);
}
.audit-list {
  max-height: 280px;
  overflow-y: auto;
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--bg-inset);
}
.audit-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 10px;
  padding: 6px 10px;
  border-bottom: 1px solid var(--border);
}
.audit-row:last-child {
  border-bottom: none;
}
.audit-ts {
  white-space: nowrap;
}
.audit-detail {
  color: var(--text-2);
  word-break: break-word;
  flex: 1 1 180px;
}
</style>
