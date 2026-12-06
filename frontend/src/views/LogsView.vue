<script setup lang="ts">
import { ref, onMounted, onUnmounted, computed, nextTick, watch } from 'vue'
import {
  Terminal,
  RefreshCw,
  Download,
  Archive,
  Search,
  Filter,
  Trash2,
  CheckCircle2,
  AlertTriangle,
  ShieldAlert,
  Info,
  Bug,
  Play,
  Pause,
  ArrowDownCircle,
  Copy,
  Clock,
  HardDrive,
  FileText,
  ChevronDown,
  X,
  Plus,
  Laptop,
  Pencil
} from 'lucide-vue-next'
import { t } from '../composables/useSettings'
import { toast, askConfirm } from '../composables/useToast'
import VirtualList from '../components/VirtualList.vue'
import { highlightLogText } from '../utils/logHighlight'

interface LogEntry {
  timestamp: string
  level: 'INFO' | 'WARN' | 'ERROR' | 'DEBUG' | string
  tag: string
  message: string
  raw: string
}

interface LogBackupItem {
  name: string
  size: number
  modTime: string
}

interface ConnectionAuditEvent {
  timestamp: string
  srcIp?: string
  destination?: string
  domain?: string
  network?: string
  outbound: string
  dialer?: string
  status?: string
  raw: string
}

interface LANDeviceItem {
  ip: string
  mac?: string
  iface?: string
  alias?: string
  icon?: string
  boundAction?: string
  boundBy?: string
  connCount: number
  outbounds: Record<string, number>
  recentDomains: string[]
  lastSeen: string
}

const activeViewTab = ref<'logs' | 'connections' | 'devices'>('logs')
const connEvents = ref<ConnectionAuditEvent[]>([])
const connLoading = ref(false)
const connSearch = ref('')
const lanDevices = ref<LANDeviceItem[]>([])
const deviceAvailableGroups = ref<string[]>(['proxy'])
const devicesLoading = ref(false)
const quickRuleMsg = ref('')
const quickRuleBusy = ref('')

// Inline device alias editor modal state
const aliasEditOpen = ref(false)
const aliasEditKey = ref('')
const aliasEditIP = ref('')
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

function openAliasEditor(dev: LANDeviceItem) {
  aliasEditKey.value = (dev.mac || dev.ip || '').trim()
  aliasEditIP.value = dev.ip
  aliasEditValue.value = dev.alias || ''
  aliasEditIcon.value = dev.icon || 'laptop'
  aliasEditOpen.value = true
}

async function saveDeviceAlias() {
  if (!aliasEditKey.value) return
  aliasSaving.value = true
  try {
    const res = await fetch('/api/devices/aliases', {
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
      await fetchLANDevices()
    } else {
      toast.error(data.error || t('common.save_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    aliasSaving.value = false
  }
}

const filteredConnections = computed(() => {
  const q = connSearch.value.trim().toLowerCase()
  if (!q) return connEvents.value
  return connEvents.value.filter(c =>
    (c.domain || '').toLowerCase().includes(q) ||
    (c.destination || '').toLowerCase().includes(q) ||
    (c.srcIp || '').toLowerCase().includes(q) ||
    (c.outbound || '').toLowerCase().includes(q) ||
    (c.raw || '').toLowerCase().includes(q)
  )
})

async function fetchConnectionsAudit() {
  connLoading.value = true
  try {
    const res = await fetch('/api/connections/recent?limit=150')
    if (res.ok) {
      const data = await res.json()
      connEvents.value = data.connections || data.events || []
    }
  } catch (e) {
    console.error('Fetch connections audit error:', e)
  } finally {
    connLoading.value = false
  }
}

async function fetchLANDevices() {
  devicesLoading.value = true
  try {
    const res = await fetch('/api/connections/devices')
    if (res.ok) {
      const data = await res.json()
      lanDevices.value = data.devices || []
      if (Array.isArray(data.availableGroups) && data.availableGroups.length > 0) {
        deviceAvailableGroups.value = data.availableGroups
      }
    }
  } catch (e) {
    console.error('Fetch LAN devices error:', e)
  } finally {
    devicesLoading.value = false
  }
}

async function setDevicePolicy(dev: LANDeviceItem, action: string) {
  const useMac = Boolean(dev.mac && dev.mac.includes(':'))
  const ident = useMac ? dev.mac! : dev.ip
  if (!ident) return
  quickRuleBusy.value = `dev-${dev.ip}`
  try {
    const res = await fetch('/api/connections/quick-rule', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        domain: ident,
        target: action || '__remove__',
        matchType: useMac ? 'mac' : 'sip'
      })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      toast.success(
        action === '__remove__' || !action
          ? t('logs.devices_policy_cleared', { target: dev.alias || dev.ip })
          : t('logs.devices_policy_bound', { target: dev.alias || dev.ip, action })
      )
      await fetchLANDevices()
    } else {
      toast.error(data.error || t('logs.quick_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    quickRuleBusy.value = ''
  }
}

async function addQuickRule(target: string, action: 'direct' | 'proxy' | 'block') {
  const host = target.split(':')[0].trim()
  if (!host) return
  quickRuleBusy.value = `${host}-${action}`
  quickRuleMsg.value = ''
  try {
    const res = await fetch('/api/connections/quick-rule', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ domain: host, target: action })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      quickRuleMsg.value = data.message || t('logs.quick_added', { host, action })
      toast.success(quickRuleMsg.value)
      setTimeout(() => { quickRuleMsg.value = '' }, 6000)
    } else {
      toast.error(data.error || t('logs.quick_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    quickRuleBusy.value = ''
  }
}

const logs = ref<LogEntry[]>([])
const loading = ref(false)
const autoRefresh = ref(true)
const autoScroll = ref(true)
const logSource = ref('dae runtime')
const lastUpdateTime = ref('-')
const consoleRef = ref<{ scrollToBottom: () => void; getScrollEl: () => HTMLDivElement | null } | null>(null)

// Filters
const searchQuery = ref('')
const selectedLevel = ref('ALL')
const selectedTag = ref('all')

// Backups Dropdown Menu
const showBackupMenu = ref(false)
const backupMenuRef = ref<HTMLElement | null>(null)
const backupLabel = ref('')
const creatingBackup = ref(false)
const loadingBackups = ref(false)
const backupsList = ref<LogBackupItem[]>([])

let logStream: EventSource | null = null
let connStream: EventSource | null = null
let fallbackTimer: ReturnType<typeof setInterval> | null = null
const sseConnected = ref(false)

const levelCounts = computed(() => {
  const counts = { ALL: logs.value.length, ERROR: 0, WARN: 0, INFO: 0, DEBUG: 0 }
  for (const e of logs.value) {
    if (e.level === 'ERROR') counts.ERROR++
    else if (e.level === 'WARN') counts.WARN++
    else if (e.level === 'INFO') counts.INFO++
    else if (e.level === 'DEBUG') counts.DEBUG++
  }
  return counts
})

const filteredLogs = computed(() => {
  let list = logs.value
  if (selectedLevel.value !== 'ALL') {
    list = list.filter(e => e.level === selectedLevel.value)
  }
  if (selectedTag.value !== 'all') {
    list = list.filter(e => e.tag === selectedTag.value)
  }
  if (searchQuery.value.trim()) {
    const q = searchQuery.value.toLowerCase().trim()
    list = list.filter(e =>
      e.raw.toLowerCase().includes(q) ||
      e.message.toLowerCase().includes(q) ||
      e.tag.toLowerCase().includes(q)
    )
  }
  return list
})

async function fetchLogs(showSpinner = false) {
  if (showSpinner) loading.value = true
  try {
    const res = await fetch('/api/logs')
    if (res.ok) {
      const data = await res.json()
      logs.value = data.entries || []
      logSource.value = data.source || 'dae runtime'
      lastUpdateTime.value = data.time || new Date().toLocaleTimeString()

      if (autoScroll.value) {
        await nextTick()
        scrollToBottom()
      }
    }
  } catch (err) {
    console.error('Fetch logs error:', err)
  } finally {
    if (showSpinner) loading.value = false
  }
}

function scrollToBottom() {
  consoleRef.value?.scrollToBottom()
}

function clearConsole() {
  logs.value = []
}

function downloadCurrentLogs() {
  window.open('/api/logs/download', '_blank')
}

// Backups
async function fetchBackups(showSpinner = false) {
  if (showSpinner) loadingBackups.value = true
  try {
    const res = await fetch('/api/logs/backups')
    if (res.ok) {
      const data = await res.json()
      backupsList.value = data.backups || []
    }
  } catch (err) {
    console.error('Fetch log backups error:', err)
  } finally {
    if (showSpinner) loadingBackups.value = false
  }
}

function toggleBackupMenu() {
  showBackupMenu.value = !showBackupMenu.value
  if (showBackupMenu.value) {
    fetchBackups(true)
  }
}

function handleDocumentClick(e: MouseEvent) {
  if (showBackupMenu.value && backupMenuRef.value && !backupMenuRef.value.contains(e.target as Node)) {
    showBackupMenu.value = false
  }
}

async function createLogBackup() {
  creatingBackup.value = true
  try {
    const res = await fetch('/api/logs/backup', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ label: backupLabel.value.trim() || 'snapshot' })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      backupLabel.value = ''
      await fetchBackups()
      toast.success(t('logs.backup_success', { name: data.name }))
    } else {
      toast.error(t('logs.backup_failed', { error: data.error || '' }))
    }
  } catch (err: any) {
    toast.error(t('logs.backup_req_err', { error: err.message }))
  } finally {
    creatingBackup.value = false
  }
}

function downloadBackupItem(name: string) {
  window.open(`/api/logs/backups/${encodeURIComponent(name)}/download`, '_blank')
}

async function deleteBackupItem(name: string) {
  if (!(await askConfirm(t('logs.confirm_delete_backup', { name }), t('logs.confirm_delete_title')))) return
  try {
    const res = await fetch(`/api/logs/backups/${encodeURIComponent(name)}`, { method: 'DELETE' })
    if (res.ok) {
      toast.success(t('logs.deleted_backup'))
      await fetchBackups()
    }
  } catch (e: any) {
    toast.error(t('logs.delete_backup_failed', { error: e.message }))
  }
}

function copyLogLine(raw: string) {
  navigator.clipboard.writeText(raw)
}

function formatBytes(bytes: number): string {
  if (bytes <= 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i]
}

// Highlight matching words in message (XSS-safe pure utility)
const highlightText = highlightLogText

function closeStreams() {
  if (logStream) {
    logStream.close()
    logStream = null
  }
  if (connStream) {
    connStream.close()
    connStream = null
  }
  sseConnected.value = false
}

function stopFallbackTimer() {
  if (fallbackTimer) {
    clearInterval(fallbackTimer)
    fallbackTimer = null
  }
}

function startFallbackPolling() {
  stopFallbackTimer()
  fallbackTimer = setInterval(() => {
    if (!autoRefresh.value || document.visibilityState === 'hidden') return
    if (activeViewTab.value === 'logs') {
      fetchLogs(false)
    } else {
      fetchConnectionsAudit()
    }
  }, 4000)
}

function startLogsSSE() {
  closeStreams()
  stopFallbackTimer()
  if (!autoRefresh.value || document.visibilityState === 'hidden' || typeof EventSource === 'undefined') {
    return
  }

  let initialized = false
  const es = new EventSource('/api/logs/stream')
  logStream = es

  es.addEventListener('meta', (ev: MessageEvent) => {
    try {
      const meta = JSON.parse(ev.data)
      if (meta.source) logSource.value = meta.source
      if (meta.time) lastUpdateTime.value = meta.time
      sseConnected.value = meta.mode === 'sse'
      if (!initialized) {
        logs.value = []
        initialized = true
      }
    } catch {
      // ignore malformed meta frame
    }
  })

  es.addEventListener('log', async (ev: MessageEvent) => {
    try {
      const entry: LogEntry = JSON.parse(ev.data)
      if (!initialized) {
        logs.value = []
        initialized = true
      }
      logs.value.push(entry)
      if (logs.value.length > 800) {
        logs.value.splice(0, logs.value.length - 800)
      }
      lastUpdateTime.value = new Date().toLocaleTimeString()
      if (autoScroll.value) {
        await nextTick()
        scrollToBottom()
      }
    } catch {
      // ignore malformed log frame
    }
  })

  es.onerror = () => {
    sseConnected.value = false
    if (logStream === es) {
      es.close()
      logStream = null
      fetchLogs(false)
      startFallbackPolling()
    }
  }
}

function startConnectionsSSE() {
  closeStreams()
  stopFallbackTimer()
  if (!autoRefresh.value || document.visibilityState === 'hidden' || typeof EventSource === 'undefined') {
    return
  }

  let initialized = false
  const es = new EventSource('/api/connections/stream')
  connStream = es

  es.addEventListener('meta', (ev: MessageEvent) => {
    try {
      const meta = JSON.parse(ev.data)
      sseConnected.value = meta.mode === 'sse'
      if (!initialized) {
        connEvents.value = []
        initialized = true
      }
    } catch {
      // ignore
    }
  })

  es.addEventListener('connection', (ev: MessageEvent) => {
    try {
      const item: ConnectionAuditEvent = JSON.parse(ev.data)
      if (!initialized) {
        connEvents.value = []
        initialized = true
      }
      connEvents.value.unshift(item)
      if (connEvents.value.length > 250) {
        connEvents.value.length = 250
      }
      lastUpdateTime.value = new Date().toLocaleTimeString()
    } catch {
      // ignore
    }
  })

  es.onerror = () => {
    sseConnected.value = false
    if (connStream === es) {
      es.close()
      connStream = null
      fetchConnectionsAudit()
      startFallbackPolling()
    }
  }
}

function syncStreamState() {
  if (!autoRefresh.value || document.visibilityState === 'hidden') {
    closeStreams()
    stopFallbackTimer()
    return
  }
  if (activeViewTab.value === 'logs') {
    startLogsSSE()
  } else {
    startConnectionsSSE()
  }
}

function handleVisibilityChange() {
  syncStreamState()
}

watch([activeViewTab, autoRefresh], () => {
  if (activeViewTab.value === 'connections' && !autoRefresh.value && connEvents.value.length === 0) {
    fetchConnectionsAudit()
  }
  syncStreamState()
})

onMounted(() => {
  if (autoRefresh.value && typeof EventSource !== 'undefined') {
    syncStreamState()
  } else {
    fetchLogs(true)
  }
  document.addEventListener('click', handleDocumentClick)
  document.addEventListener('visibilitychange', handleVisibilityChange)
})

onUnmounted(() => {
  closeStreams()
  stopFallbackTimer()
  document.removeEventListener('click', handleDocumentClick)
  document.removeEventListener('visibilitychange', handleVisibilityChange)
})
</script>

<template>
  <div class="logs-page">
    <!-- Top Toolbar Header -->
    <header class="logs-toolbar">
      <div class="toolbar-left">
        <div class="page-title-badge">
          <Terminal class="title-icon" :size="20" />
          <div>
            <h2>{{ t('logs.title') }}</h2>
            <span class="subtext">{{ t('logs.subtitle') }}</span>
          </div>
        </div>

        <div class="source-tag">
          <span class="source-dot"></span>
          <span>{{ t('logs.source', { source: logSource }) }}</span>
          <span class="time-hint">{{ t('logs.updated_at', { time: lastUpdateTime }) }}</span>
        </div>
      </div>

      <div class="toolbar-actions">
        <!-- Auto Refresh Toggle -->
        <button
          class="btn btn-secondary btn-sm"
          :class="{ active: autoRefresh }"
          @click="autoRefresh = !autoRefresh"
          :title="autoRefresh ? t('logs.auto_pull_on') : t('logs.auto_pull_off')"
        >
          <component :is="autoRefresh ? Pause : Play" :size="13" />
          <span>{{ autoRefresh ? t('logs.auto_pull_on') : t('logs.auto_pull_off') }}</span>
        </button>

        <!-- Auto Scroll Toggle -->
        <button
          class="btn btn-secondary btn-sm"
          :class="{ active: autoScroll }"
          @click="autoScroll = !autoScroll"
          :title="autoScroll ? t('logs.auto_scroll_on') : t('logs.auto_scroll_off')"
        >
          <ArrowDownCircle :size="13" />
          <span>{{ autoScroll ? t('logs.auto_scroll_on') : t('logs.auto_scroll_off') }}</span>
        </button>

        <!-- Manual Refresh -->
        <button
          class="btn btn-secondary btn-sm"
          :disabled="loading"
          @click="fetchLogs(true)"
          :title="t('logs.btn_refresh')"
        >
          <RefreshCw :size="13" :class="{ spin: loading }" />
          <span>{{ t('logs.btn_refresh') }}</span>
        </button>

        <div class="divider"></div>

        <!-- Download Logs Button -->
        <button
          class="btn btn-secondary btn-sm"
          @click="downloadCurrentLogs"
          :title="t('logs.btn_download')"
        >
          <Download :size="13" />
          <span>{{ t('logs.btn_download') }}</span>
        </button>

        <!-- Backup Logs Dropdown Menu Container -->
        <div class="backup-menu-container" ref="backupMenuRef">
          <button
            class="btn btn-primary btn-sm backup-trigger-btn"
            :class="{ active: showBackupMenu }"
            @click.stop="toggleBackupMenu"
            :title="t('logs.btn_backup')"
          >
            <Archive :size="13" />
            <span>{{ t('logs.btn_backup') }}</span>
            <ChevronDown :size="12" class="chevron-icon" :class="{ open: showBackupMenu }" />
          </button>

          <!-- Dropdown Popup Menu -->
          <Transition name="dropdown-pop">
            <div v-if="showBackupMenu" class="backup-dropdown-menu" @click.stop>
              <!-- Menu Header -->
              <div class="menu-header">
                <div class="menu-title-row">
                  <Archive :size="15" class="header-icon" />
                  <span class="menu-title">{{ t('logs.modal_backup_title') }}</span>
                  <span class="count-badge" v-if="backupsList.length > 0">{{ backupsList.length }}</span>
                </div>
                <div class="header-tools">
                  <button
                    class="tool-btn"
                    @click="fetchBackups(true)"
                    :disabled="loadingBackups"
                    :title="t('logs.btn_refresh')"
                  >
                    <RefreshCw :size="12" :class="{ spin: loadingBackups }" />
                  </button>
                  <button
                    class="tool-btn close-tool-btn"
                    @click="showBackupMenu = false"
                    :title="t('common.close')"
                  >
                    <X :size="13" />
                  </button>
                </div>
              </div>

              <!-- Menu Body -->
              <div class="backup-menu-body">
                <!-- Create Snapshot Section -->
                <div class="menu-create-section">
                  <div class="create-label-row">
                    <span>{{ t('logs.menu_new_backup') }}</span>
                  </div>
                  <div class="create-row">
                    <input
                      type="text"
                      v-model="backupLabel"
                      :placeholder="t('logs.modal_backup_ph')"
                      class="menu-input"
                      @keydown.enter="createLogBackup"
                    />
                    <button
                      class="btn btn-primary btn-sm btn-create"
                      :disabled="creatingBackup"
                      @click="createLogBackup"
                    >
                      <Plus v-if="!creatingBackup" :size="12" />
                      <RefreshCw v-else :size="12" class="spin" />
                      <span>{{ creatingBackup ? t('logs.modal_backup_creating') : t('logs.modal_backup_create') }}</span>
                    </button>
                  </div>
                </div>

                <!-- History Backups Section -->
                <div class="menu-history-section">
                  <div class="history-label-row">
                    <span>{{ t('logs.backups_history_title') }}</span>
                    <span class="history-count" v-if="backupsList.length">({{ backupsList.length }})</span>
                  </div>

                  <!-- Empty State -->
                  <div v-if="backupsList.length === 0" class="menu-empty">
                    <FileText :size="24" class="empty-icon" />
                    <span>{{ t('logs.modal_backup_empty') }}</span>
                  </div>

                  <!-- Scrollable List -->
                  <div v-else class="menu-list-wrapper">
                    <div
                      v-for="b in backupsList"
                      :key="b.name"
                      class="backup-item"
                    >
                      <div class="backup-item-left">
                        <div class="item-name-row">
                          <FileText :size="13" class="item-icon" />
                          <span class="item-name mono" :title="b.name">{{ b.name }}</span>
                        </div>
                        <div class="item-meta mono">
                          <span class="meta-tag">{{ formatBytes(b.size) }}</span>
                          <span class="meta-sep">&bull;</span>
                          <span class="meta-time">{{ b.modTime }}</span>
                        </div>
                      </div>
                      <div class="backup-item-actions">
                        <button
                          class="item-act-btn download"
                          @click="downloadBackupItem(b.name)"
                          :title="t('common.download')"
                        >
                          <Download :size="13" />
                        </button>
                        <button
                          class="item-act-btn delete"
                          @click="deleteBackupItem(b.name)"
                          :title="t('common.delete')"
                        >
                          <Trash2 :size="13" />
                        </button>
                      </div>
                    </div>
                  </div>
                </div>
              </div>

              <!-- Footer Hint -->
              <div class="menu-footer">
                <span class="footer-hint">{{ t('logs.modal_backup_hint') }}</span>
              </div>
            </div>
          </Transition>
        </div>
      </div>
    </header>

    <!-- View Sub-Tabs: Logs vs Live Connections Audit -->
    <div class="logs-subtabs">
      <button
        class="subtab-btn"
        :class="{ active: activeViewTab === 'logs' }"
        @click="activeViewTab = 'logs'"
      >
        <Terminal :size="14" />
        <span>{{ t('logs.tab_runtime') }}</span>
      </button>
      <button
        class="subtab-btn"
        :class="{ active: activeViewTab === 'connections' }"
        @click="activeViewTab = 'connections'; fetchConnectionsAudit()"
      >
        <Search :size="14" />
        <span>{{ t('logs.tab_connections') }}</span>
        <span v-if="connEvents.length > 0" class="subtab-count">{{ connEvents.length }}</span>
      </button>
      <button
        class="subtab-btn"
        :class="{ active: activeViewTab === 'devices' }"
        @click="activeViewTab = 'devices'; fetchLANDevices()"
      >
        <Laptop :size="14" />
        <span>{{ t('logs.tab_devices') }}</span>
        <span v-if="lanDevices.length > 0" class="subtab-count">{{ lanDevices.length }}</span>
      </button>
    </div>

    <!-- LAN Devices Overview Tab -->
    <section v-if="activeViewTab === 'devices'" class="connections-audit-panel">
      <div class="audit-toolbar">
        <div style="flex: 1;"></div>
        <button class="btn btn-secondary btn-sm" :disabled="devicesLoading" @click="fetchLANDevices">
          <RefreshCw :size="13" :class="{ spin: devicesLoading }" />
          <span>{{ t('logs.devices_refresh') }}</span>
        </button>
      </div>

      <div v-if="lanDevices.length === 0" class="audit-empty-state">
        {{ devicesLoading ? t('common.loading') : t('logs.devices_empty') }}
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
            <tr v-for="dev in lanDevices" :key="dev.ip">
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
                    @change="(e) => setDevicePolicy(dev, (e.target as HTMLSelectElement).value)"
                  >
                    <option value="__remove__">{{ t('logs.devices_policy_default') }}</option>
                    <option value="direct">{{ t('logs.devices_sip_direct') }} (direct)</option>
                    <option value="block">{{ t('logs.quick_block') }} (block)</option>
                    <option
                      v-for="g in deviceAvailableGroups"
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

    <!-- Connections Audit Tab -->
    <section v-if="activeViewTab === 'connections'" class="connections-audit-panel">
      <div class="audit-toolbar">
        <div class="search-box" style="flex: 1; max-width: 420px;">
          <Search :size="14" class="search-icon text-muted" />
          <input
            v-model="connSearch"
            type="text"
            :placeholder="t('logs.conn_search_ph')"
            class="search-input"
          />
        </div>
        <button class="btn btn-secondary btn-sm" :disabled="connLoading" @click="fetchConnectionsAudit">
          <RefreshCw :size="13" :class="{ spin: connLoading }" />
          <span>{{ t('logs.conn_refresh') }}</span>
        </button>
      </div>

      <div v-if="quickRuleMsg" class="audit-toast">
        <CheckCircle2 :size="15" />
        <span>{{ quickRuleMsg }}</span>
      </div>

      <div v-if="filteredConnections.length === 0" class="audit-empty-state">
        {{ connLoading ? t('logs.conn_loading') : t('logs.conn_empty') }}
      </div>
      <div v-else class="audit-table-wrap">
        <table class="audit-table">
          <thead>
            <tr>
              <th style="width: 110px;">{{ t('logs.conn_col_time') }}</th>
              <th style="width: 130px;">{{ t('logs.conn_col_src') }}</th>
              <th>{{ t('logs.conn_col_dst') }}</th>
              <th style="width: 80px;">{{ t('logs.conn_col_proto') }}</th>
              <th style="width: 110px;">{{ t('logs.conn_col_outbound') }}</th>
              <th style="width: 210px; text-align: right;">{{ t('logs.conn_col_quick') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(ev, idx) in filteredConnections" :key="idx">
              <td class="mono text-muted">{{ ev.timestamp || '-' }}</td>
              <td class="mono">{{ ev.srcIp || '-' }}</td>
              <td class="mono audit-target" :title="ev.raw">{{ ev.domain || ev.destination || '-' }}</td>
              <td class="mono">{{ ev.network || ev.status || '-' }}</td>
              <td>
                <span class="audit-out-badge" :class="ev.outbound || ev.status">{{ ev.outbound || ev.dialer || ev.status || 'unknown' }}</span>
              </td>
              <td style="text-align: right;">
                <div class="quick-rule-btns">
                  <button
                    class="qr-btn direct"
                    :disabled="!!quickRuleBusy"
                    @click="addQuickRule(ev.domain || ev.destination || '', 'direct')"
                  >{{ t('logs.quick_direct') }}</button>
                  <button
                    class="qr-btn proxy"
                    :disabled="!!quickRuleBusy"
                    @click="addQuickRule(ev.domain || ev.destination || '', 'proxy')"
                  >{{ t('logs.quick_proxy') }}</button>
                  <button
                    class="qr-btn block"
                    :disabled="!!quickRuleBusy"
                    @click="addQuickRule(ev.domain || ev.destination || '', 'block')"
                  >{{ t('logs.quick_block') }}</button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <!-- Filter Control Bar -->
    <div v-if="activeViewTab === 'logs'" class="logs-filter-bar">
      <!-- Search Input -->
      <div class="search-box">
        <Search :size="14" class="search-icon text-muted" />
        <input
          type="text"
          v-model="searchQuery"
          :placeholder="t('logs.search_ph')"
          class="search-input"
        />
        <button
          v-if="searchQuery"
          class="btn-clear"
          @click="searchQuery = ''"
          :title="t('common.cancel')"
        >
          &times;
        </button>
      </div>

      <!-- Level Pills Filter -->
      <div class="filter-pill-group">
        <span class="pill-label">{{ t('logs.level_filter') }}</span>
        <button
          class="level-pill"
          :class="{ active: selectedLevel === 'ALL' }"
          @click="selectedLevel = 'ALL'"
        >
          {{ t('logs.level_all') }} ({{ levelCounts.ALL }})
        </button>
        <button
          class="level-pill error"
          :class="{ active: selectedLevel === 'ERROR' }"
          @click="selectedLevel = 'ERROR'"
        >
          <ShieldAlert :size="12" /> {{ t('logs.level_error') }} ({{ levelCounts.ERROR }})
        </button>
        <button
          class="level-pill warn"
          :class="{ active: selectedLevel === 'WARN' }"
          @click="selectedLevel = 'WARN'"
        >
          <AlertTriangle :size="12" /> {{ t('logs.level_warn') }} ({{ levelCounts.WARN }})
        </button>
        <button
          class="level-pill info"
          :class="{ active: selectedLevel === 'INFO' }"
          @click="selectedLevel = 'INFO'"
        >
          <Info :size="12" /> {{ t('logs.level_info') }} ({{ levelCounts.INFO }})
        </button>
        <button
          class="level-pill debug"
          :class="{ active: selectedLevel === 'DEBUG' }"
          @click="selectedLevel = 'DEBUG'"
        >
          <Bug :size="12" /> {{ t('logs.level_debug') }} ({{ levelCounts.DEBUG }})
        </button>
      </div>

      <!-- Module Tag Filter -->
      <div class="filter-pill-group tag-group">
        <span class="pill-label">{{ t('logs.module_filter') }}</span>
        <select v-model="selectedTag" class="tag-select">
          <option value="all">{{ t('logs.module_all') }}</option>
          <option value="routing">routing</option>
          <option value="dns">dns</option>
          <option value="ebpf">ebpf</option>
          <option value="proxy">proxy</option>
          <option value="system">system</option>
        </select>
      </div>

      <!-- Count and Clear Screen -->
      <div class="filter-right-tools">
        <span class="matched-count">
          <strong>{{ filteredLogs.length }}</strong> / {{ logs.length }}
        </span>
        <button class="btn-text-sm" @click="clearConsole" :title="t('logs.btn_clear')">
          {{ t('logs.btn_clear') }}
        </button>
      </div>
    </div>

    <!-- Main Terminal Stream Viewer -->
    <main v-if="activeViewTab === 'logs'" class="console-wrapper">
      <VirtualList
        ref="consoleRef"
        :items="filteredLogs"
        :item-height="26"
        :overscan="16"
        :threshold="120"
        class="console-body mono"
      >
        <template #empty>
          <div class="console-empty">
            <Terminal :size="36" class="empty-icon" />
            <p v-if="searchQuery || selectedLevel !== 'ALL' || selectedTag !== 'all'">
              {{ t('logs.no_matching_logs', { query: searchQuery }) }}
            </p>
            <p v-else>{{ t('logs.waiting_for_events') }}</p>
          </div>
        </template>

        <template #default="{ item: log, index: idx }">
          <div
            class="log-row"
            :class="log.level.toLowerCase()"
            @dblclick="copyLogLine(log.raw)"
            :title="t('logs.copy_row_dblclick')"
          >
            <!-- Line number -->
            <span class="log-num">{{ idx + 1 }}</span>

            <!-- Timestamp -->
            <span class="log-ts">{{ log.timestamp }}</span>

            <!-- Level Badge -->
            <span class="log-level-badge" :class="log.level.toLowerCase()">
              {{ log.level }}
            </span>

            <!-- Module Tag -->
            <span class="log-tag-badge" :class="log.tag">
              [{{ log.tag }}]
            </span>

            <!-- Message Body with Keyword Highlight -->
            <span
              class="log-msg"
              v-html="highlightText(log.message, searchQuery)"
            ></span>

            <!-- Copy Button -->
            <button
              class="btn-copy-line"
              @click.stop="copyLogLine(log.raw)"
              :title="t('logs.copy_line')"
            >
              <Copy :size="11" />
            </button>
          </div>
        </template>
      </VirtualList>
    </main>
  </div>
</template>

<style scoped>
.logs-page {
  display: flex;
  flex-direction: column;
  height: 100%;
  background: var(--bg-main);
  color: var(--text-main);
  overflow: hidden;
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

/* Toolbar Header */
.logs-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: var(--topbar-h);
  padding: 6px var(--sp-4);
  background: var(--bg-canvas);
  border-bottom: 1px solid var(--border);
  gap: var(--sp-3);
  flex-wrap: wrap;
  flex-shrink: 0;
}

.toolbar-left {
  display: flex;
  align-items: center;
  gap: 16px;
  flex-wrap: wrap;
}

.page-title-badge {
  display: flex;
  align-items: center;
  gap: 10px;
}

.page-title-badge h2 {
  margin: 0;
  font-size: var(--fs-lg);
  font-weight: 600;
  color: var(--text-main);
}

.page-title-badge .subtext {
  font-size: var(--fs-xs);
  color: var(--text-muted);
}

.title-icon {
  color: var(--accent);
}

.source-tag {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 8px;
  border-radius: 6px;
  background: var(--bg-input);
  border: 1px solid var(--border-color);
  font-size: var(--fs-xs);
  color: var(--text-muted);
}

.source-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--ok);
}

.time-hint {
  font-size: var(--fs-xs);
  opacity: 0.8;
}

.toolbar-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}

.divider {
  width: 1px;
  height: 18px;
  background: var(--border-color);
  margin: 0 4px;
}

/* Filter Bar */
.logs-filter-bar {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 20px;
  background: var(--bg-card);
  border-bottom: 1px solid var(--border-color);
  flex-wrap: wrap;
  flex-shrink: 0;
}

.search-box {
  display: flex;
  align-items: center;
  gap: 6px;
  background: var(--bg-input);
  border: 1px solid var(--border-color);
  padding: 4px 10px;
  border-radius: 6px;
  flex: 1;
  max-width: 360px;
  position: relative;
}

.search-input {
  background: transparent;
  border: none;
  color: var(--text-main);
  font-size: var(--fs-sm);
  outline: none;
  width: 100%;
}

.btn-clear {
  background: transparent;
  border: none;
  color: var(--text-muted);
  font-size: var(--fs-lg);
  cursor: pointer;
}

.filter-pill-group {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px;
}

.pill-label {
  font-size: var(--fs-xs);
  color: var(--text-muted);
  font-weight: 500;
  white-space: nowrap;
}

.level-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-color);
  border-radius: 4px;
  font-size: var(--fs-xs);
  color: var(--text-muted);
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
  transition: all 0.15s;
}

.level-pill:hover {
  color: var(--text-main);
}

.level-pill.active {
  background: var(--accent);
  color: var(--text-on-accent);
  border-color: var(--accent);
  font-weight: 600;
}

.level-pill.error.active {
  background: var(--err);
  border-color: var(--err);
}

.level-pill.warn.active {
  background: var(--warn);
  border-color: var(--warn);
}

.level-pill.info.active {
  background: var(--accent);
  border-color: var(--accent);
}

.level-pill.debug.active {
  background: var(--accent);
  border-color: var(--accent);
}

.tag-select {
  padding: 4px 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-color);
  border-radius: 4px;
  color: var(--text-main);
  font-size: var(--fs-xs);
  outline: none;
}

.filter-right-tools {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 12px;
}

.matched-count {
  font-size: var(--fs-xs);
  color: var(--text-muted);
}

.matched-count strong {
  color: var(--accent);
}

.btn-text-sm {
  background: transparent;
  border: none;
  font-size: var(--fs-xs);
  color: var(--text-muted);
  cursor: pointer;
  padding: 0;
}

.btn-text-sm:hover {
  color: var(--err);
}

/* Console Wrapper */
.console-wrapper {
  flex: 1;
  background: var(--bg-input);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.console-body {
  flex: 1;
  overflow-y: auto;
  padding: 10px 14px;
  font-size: var(--fs-sm);
  line-height: 1.6;
}

.console-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  height: 60%;
  color: var(--text-muted);
  gap: 10px;
}

.empty-icon {
  opacity: 0.4;
}

.log-row {
  display: flex;
  align-items: baseline;
  gap: 10px;
  padding: 2px 6px;
  border-radius: 3px;
  position: relative;
  transition: background 0.1s;
}

.log-row:hover {
  background: color-mix(in srgb, var(--text-1) 4%, transparent);
}

.log-row:hover .btn-copy-line {
  opacity: 1;
}

.log-num {
  font-size: var(--fs-xs);
  color: var(--text-muted);
  width: 34px;
  text-align: right;
  user-select: none;
  flex-shrink: 0;
}

.log-ts {
  font-size: var(--fs-xs);
  color: var(--text-muted);
  flex-shrink: 0;
  user-select: none;
}

.log-level-badge {
  font-size: var(--fs-xs);
  font-weight: 600;
  padding: 1px 5px;
  border-radius: 3px;
  text-transform: uppercase;
  flex-shrink: 0;
}

.log-level-badge.info {
  background: var(--accent-soft);
  color: var(--accent);
}

.log-level-badge.warn {
  background: var(--warn-soft);
  color: var(--warn);
}

.log-level-badge.error {
  background: var(--err-soft);
  color: var(--err);
}

.log-level-badge.debug {
  background: var(--accent-soft);
  color: var(--accent);
}

.log-tag-badge {
  font-size: var(--fs-xs);
  font-weight: 600;
  flex-shrink: 0;
}

.log-tag-badge.routing {
  color: var(--ok);
}

.log-tag-badge.dns {
  color: var(--accent);
}

.log-tag-badge.ebpf {
  color: var(--accent);
}

.log-tag-badge.proxy {
  color: var(--warn);
}

.log-tag-badge.system {
  color: var(--text-3);
}

.log-msg {
  flex: 1;
  word-break: break-all;
  color: var(--text-main);
}

.log-row.error .log-msg {
  color: var(--err);
}

.log-row.warn .log-msg {
  color: var(--warn);
}

.log-row.debug .log-msg {
  color: var(--text-3);
}

.log-mark {
  background: var(--warn-soft);
  color: var(--warn);
  padding: 0 2px;
  border-radius: 2px;
}

.btn-copy-line {
  background: transparent;
  border: none;
  color: var(--text-muted);
  cursor: pointer;
  opacity: 0;
  transition: opacity 0.15s;
  padding: 2px 4px;
}

.btn-copy-line:hover {
  color: var(--accent);
}

/* ========================================================
   BACKUP DROPDOWN MENU
   ======================================================== */
.backup-menu-container {
  position: relative;
  display: inline-flex;
  align-items: center;
}

.backup-trigger-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  user-select: none;
}

.chevron-icon {
  transition: transform 0.2s ease;
  opacity: 0.8;
}

.chevron-icon.open {
  transform: rotate(180deg);
}

.backup-dropdown-menu {
  position: absolute;
  top: calc(100% + 8px);
  right: 0;
  width: 440px;
  max-width: 92vw;
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 10px;
  box-shadow: 0 16px 36px -4px rgba(0, 0, 0, 0.5), 0 6px 16px -2px rgba(0, 0, 0, 0.3);
  z-index: var(--z-dropdown);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  backdrop-filter: blur(12px);
}

/* Dropdown Animation */
.dropdown-pop-enter-active,
.dropdown-pop-leave-active {
  transition: opacity 0.18s cubic-bezier(0.16, 1, 0.3, 1), transform 0.18s cubic-bezier(0.16, 1, 0.3, 1);
}

.dropdown-pop-enter-from,
.dropdown-pop-leave-to {
  opacity: 0;
  transform: translateY(-8px) scale(0.98);
}

/* Menu Header */
.menu-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 14px;
  background: color-mix(in srgb, var(--text-1) 2%, transparent);
  border-bottom: 1px solid var(--border-color);
}

.menu-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.menu-title {
  font-size: var(--fs-md);
  font-weight: 600;
  color: var(--text-main);
}

.count-badge {
  font-size: var(--fs-xs);
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 10px;
  background: var(--accent-soft);
  color: var(--accent);
  border: 1px solid color-mix(in srgb, var(--accent) 30%, transparent);
}

.header-tools {
  display: flex;
  align-items: center;
  gap: 4px;
}

.tool-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border-radius: 4px;
  background: transparent;
  border: 1px solid transparent;
  color: var(--text-muted);
  cursor: pointer;
  transition: all 0.15s;
}

.tool-btn:hover:not(:disabled) {
  background: var(--bg-input);
  color: var(--text-main);
  border-color: var(--border-color);
}

.tool-btn.close-tool-btn:hover {
  background: var(--err-soft);
  color: var(--err);
  border-color: color-mix(in srgb, var(--err) 30%, transparent);
}

/* Menu Body */
.backup-menu-body {
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

/* Create Section */
.menu-create-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.create-label-row,
.history-label-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: var(--fs-xs);
  font-weight: 600;
  color: var(--text-muted);
  text-transform: uppercase;
  letter-spacing: 0.3px;
}

.create-row {
  display: flex;
  gap: 8px;
}

.menu-input {
  flex: 1;
  min-width: 0;
  padding: 6px 10px;
  font-size: var(--fs-sm);
  background: var(--bg-input);
  border: 1px solid var(--border-color);
  border-radius: 6px;
  color: var(--text-main);
  outline: none;
  transition: border-color 0.15s, box-shadow 0.15s;
}

.menu-input:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--accent) 20%, transparent);
}

.btn-create {
  flex-shrink: 0;
  white-space: nowrap;
}

/* History List Section */
.menu-history-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.history-count {
  font-weight: 500;
  color: var(--text-muted);
}

.menu-empty {
  padding: 24px 16px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  color: var(--text-muted);
  font-size: var(--fs-sm);
  border: 1px dashed var(--border-color);
  border-radius: 8px;
  background: var(--bg-inset);
}

.menu-empty .empty-icon {
  opacity: 0.5;
  color: var(--text-muted);
}

.menu-list-wrapper {
  max-height: 220px;
  overflow-y: auto;
  border: 1px solid var(--border-color);
  border-radius: 8px;
  background: var(--bg-input);
}

.backup-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 10px;
  border-bottom: 1px solid var(--border-color);
  transition: background 0.12s ease;
}

.backup-item:last-child {
  border-bottom: none;
}

.backup-item:hover {
  background: color-mix(in srgb, var(--text-1) 3%, transparent);
}

.backup-item-left {
  flex: 1;
  min-width: 0;
  padding-right: 8px;
}

.item-name-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.item-icon {
  color: var(--accent);
  flex-shrink: 0;
}

.item-name {
  font-size: var(--fs-sm);
  color: var(--text-main);
  font-weight: 500;
  white-space: normal;
  word-break: break-word;
  line-height: 1.4;
}

.item-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--fs-xs);
  color: var(--text-muted);
  margin-top: 2px;
}

.meta-tag {
  color: var(--accent);
}

.meta-sep {
  opacity: 0.5;
}

.meta-time {
  color: var(--text-muted);
}

.backup-item-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}

.item-act-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  border-radius: 4px;
  background: transparent;
  border: 1px solid transparent;
  color: var(--text-muted);
  cursor: pointer;
  transition: all 0.15s;
}

.item-act-btn.download:hover {
  background: var(--accent-soft);
  color: var(--accent);
  border-color: color-mix(in srgb, var(--accent) 30%, transparent);
}

.item-act-btn.delete:hover {
  background: var(--err-soft);
  color: var(--err);
  border-color: color-mix(in srgb, var(--err) 30%, transparent);
}

/* Menu Footer */
.menu-footer {
  padding: 8px 14px;
  background: var(--bg-inset);
  border-top: 1px solid var(--border-color);
}

.footer-hint {
  font-size: var(--fs-xs);
  color: var(--text-muted);
  display: block;
  line-height: 1.4;
}

/* Helpers & shared buttons/spin inherited from base.css */
.logs-subtabs {
  display: flex;
  gap: 8px;
  padding: 8px 16px 0;
  border-bottom: 1px solid var(--border-color);
  background: var(--bg-card);
  flex-shrink: 0;
  overflow-x: auto;
}

.subtab-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 14px;
  border: none;
  border-bottom: 2px solid transparent;
  background: transparent;
  color: var(--text-muted);
  font-size: var(--fs-md);
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
}

.subtab-btn.active {
  color: var(--accent);
  border-bottom-color: var(--accent);
}

.subtab-count {
  font-size: var(--fs-xs);
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--accent-soft);
  color: var(--accent);
}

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

.audit-toast {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  border-radius: 8px;
  background: var(--ok-soft);
  border: 1px solid color-mix(in srgb, var(--ok) 35%, transparent);
  color: var(--ok);
  font-size: var(--fs-md);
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

.audit-target {
  color: var(--text-1);
  font-weight: var(--fw-medium);
  font-family: var(--font-mono);
  font-size: var(--fs-sm);
  word-break: break-word;
  overflow-wrap: anywhere;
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

.quick-rule-btns {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  white-space: nowrap;
}

.qr-btn {
  height: var(--ctrl-h-sm);
  padding: 0 8px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: transparent;
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
}

.qr-btn.direct {
  color: var(--ok);
  border-color: color-mix(in srgb, var(--ok) 40%, transparent);
}

.qr-btn.proxy {
  color: var(--accent);
  border-color: color-mix(in srgb, var(--accent) 40%, transparent);
}

.qr-btn.block {
  color: var(--err);
  border-color: color-mix(in srgb, var(--err) 40%, transparent);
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

@media (max-width: 768px) {
  .logs-toolbar {
    padding: 8px var(--sp-3);
    gap: var(--sp-2);
  }
  .toolbar-left {
    gap: var(--sp-2);
  }
  .toolbar-actions {
    width: 100%;
    gap: 6px;
  }
  .toolbar-actions .divider {
    display: none;
  }
  .logs-subtabs {
    padding: 6px var(--sp-3) 0;
    gap: 4px;
  }
  .subtab-btn {
    padding: 6px 10px;
    font-size: var(--fs-sm);
  }
  .logs-filter-bar {
    padding: 8px var(--sp-3);
    gap: 8px;
  }
  .search-box {
    flex: 1 1 100%;
    max-width: 100%;
  }
  .console-body {
    padding: 8px var(--sp-3);
  }
  .log-row {
    flex-wrap: wrap;
    gap: 3px 6px;
    padding: 6px 4px;
    border-bottom: 1px solid var(--border);
  }
  .log-num {
    width: auto;
    text-align: left;
  }
  .log-msg {
    flex: 1 0 100%;
    min-width: 0;
    word-break: break-word;
    overflow-wrap: anywhere;
  }
  .backup-dropdown-menu {
    position: fixed;
    left: 12px;
    right: 12px;
    top: auto;
    bottom: max(12px, env(safe-area-inset-bottom));
    max-height: 75vh;
    width: auto;
    max-width: none;
  }
}
</style>
