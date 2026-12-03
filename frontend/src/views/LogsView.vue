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
  Laptop
} from 'lucide-vue-next'
import { t } from '../composables/useSettings'
import { toast, askConfirm } from '../composables/useToast'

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
const devicesLoading = ref(false)
const quickRuleMsg = ref('')
const quickRuleBusy = ref('')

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
    }
  } catch (e) {
    console.error('Fetch LAN devices error:', e)
  } finally {
    devicesLoading.value = false
  }
}

async function addDeviceQuickRule(ip: string, action: 'direct' | 'proxy') {
  if (!ip) return
  quickRuleBusy.value = `sip-${ip}-${action}`
  try {
    const res = await fetch('/api/connections/quick-rule', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ domain: ip, target: action, matchType: 'sip' })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      toast.success(data.message || t('logs.devices_sip_added', { ip, action }))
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
const consoleRef = ref<HTMLDivElement | null>(null)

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
  if (consoleRef.value) {
    consoleRef.value.scrollTop = consoleRef.value.scrollHeight
  }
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

// Highlight matching words in message
function highlightText(text: string, query: string) {
  if (!query.trim()) return text
  const escaped = query.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  return text.replace(new RegExp(`(${escaped})`, 'gi'), '<mark class="log-mark">$1</mark>')
}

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

      <div class="audit-table-wrap">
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
              <td class="mono">
                <div><strong>{{ dev.ip }}</strong></div>
                <div v-if="dev.mac" class="text-muted" style="font-size: 11px;">{{ dev.mac }} <span v-if="dev.iface">({{ dev.iface }})</span></div>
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
              <td class="mono" style="font-size: 11.5px; color: var(--text-muted);">
                {{ (dev.recentDomains || []).slice(0, 5).join(', ') || '-' }}
              </td>
              <td style="text-align: right;">
                <div class="quick-rule-btns">
                  <button
                    class="qr-btn direct"
                    :disabled="!!quickRuleBusy"
                    @click="addDeviceQuickRule(dev.ip, 'direct')"
                  >{{ t('logs.devices_sip_direct') }}</button>
                  <button
                    class="qr-btn proxy"
                    :disabled="!!quickRuleBusy"
                    @click="addDeviceQuickRule(dev.ip, 'proxy')"
                  >{{ t('logs.devices_sip_proxy') }}</button>
                </div>
              </td>
            </tr>
            <tr v-if="lanDevices.length === 0">
              <td colspan="5" style="text-align: center; padding: 36px; color: var(--text-muted);">
                {{ devicesLoading ? t('common.loading') : t('logs.devices_empty') }}
              </td>
            </tr>
          </tbody>
        </table>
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

      <div class="audit-table-wrap">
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
            <tr v-if="filteredConnections.length === 0">
              <td colspan="6" style="text-align: center; padding: 36px; color: var(--text-muted);">
                {{ connLoading ? t('logs.conn_loading') : t('logs.conn_empty') }}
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
      <div ref="consoleRef" class="console-body mono">
        <div v-if="filteredLogs.length === 0" class="console-empty">
          <Terminal :size="36" class="empty-icon" />
          <p v-if="searchQuery || selectedLevel !== 'ALL' || selectedTag !== 'all'">
            {{ t('logs.no_matching_logs', { query: searchQuery }) }}
          </p>
          <p v-else>{{ t('logs.waiting_for_events') }}</p>
        </div>

        <div
          v-for="(log, idx) in filteredLogs"
          :key="idx"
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
      </div>
    </main>
  </div>
</template>

<style scoped>
.logs-page {
  display: flex;
  flex-direction: column;
  height: 100%;
  background: var(--bg-main, #090d16);
  color: var(--text-main, #f8fafc);
  overflow: hidden;
}

/* Toolbar Header */
.logs-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 20px;
  background: var(--bg-card, #0f172a);
  border-bottom: 1px solid var(--border-color, #1e293b);
  gap: 16px;
  flex-wrap: wrap;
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
  font-size: 16px;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
}

.page-title-badge .subtext {
  font-size: 11px;
  color: var(--text-muted, #94a3b8);
}

.title-icon {
  color: #0284c7;
}

.source-tag {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 8px;
  border-radius: 6px;
  background: var(--bg-input, #1e293b);
  border: 1px solid var(--border-color, #334155);
  font-size: 11px;
  color: var(--text-muted, #94a3b8);
}

.source-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #10b981;
}

.time-hint {
  font-size: 10px;
  opacity: 0.8;
}

.toolbar-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.divider {
  width: 1px;
  height: 18px;
  background: var(--border-color, #334155);
  margin: 0 4px;
}

/* Filter Bar */
.logs-filter-bar {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 20px;
  background: var(--bg-card, #0f172a);
  border-bottom: 1px solid var(--border-color, #1e293b);
  flex-wrap: wrap;
}

.search-box {
  display: flex;
  align-items: center;
  gap: 6px;
  background: var(--bg-input, #090d16);
  border: 1px solid var(--border-color, #1e293b);
  padding: 4px 10px;
  border-radius: 6px;
  flex: 1;
  max-width: 360px;
  position: relative;
}

.search-input {
  background: transparent;
  border: none;
  color: var(--text-main, #f8fafc);
  font-size: 12px;
  outline: none;
  width: 100%;
}

.btn-clear {
  background: transparent;
  border: none;
  color: var(--text-muted, #94a3b8);
  font-size: 14px;
  cursor: pointer;
}

.filter-pill-group {
  display: flex;
  align-items: center;
  gap: 5px;
}

.pill-label {
  font-size: 11px;
  color: var(--text-muted, #94a3b8);
  font-weight: 500;
}

.level-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  background: var(--bg-input, #1e293b);
  border: 1px solid var(--border-color, #334155);
  border-radius: 4px;
  font-size: 11px;
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  transition: all 0.15s;
}

.level-pill:hover {
  color: var(--text-main, #f8fafc);
}

.level-pill.active {
  background: #0284c7;
  color: #fff;
  border-color: #0284c7;
  font-weight: 600;
}

.level-pill.error.active {
  background: #ef4444;
  border-color: #ef4444;
}

.level-pill.warn.active {
  background: #f59e0b;
  border-color: #f59e0b;
}

.level-pill.info.active {
  background: #0ea5e9;
  border-color: #0ea5e9;
}

.level-pill.debug.active {
  background: #8b5cf6;
  border-color: #8b5cf6;
}

.tag-select {
  padding: 4px 8px;
  background: var(--bg-input, #090d16);
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 4px;
  color: var(--text-main, #f8fafc);
  font-size: 11px;
  outline: none;
}

.filter-right-tools {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 12px;
}

.matched-count {
  font-size: 11px;
  color: var(--text-muted, #94a3b8);
}

.matched-count strong {
  color: #0284c7;
}

.btn-text-sm {
  background: transparent;
  border: none;
  font-size: 11px;
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  padding: 0;
}

.btn-text-sm:hover {
  color: #ef4444;
}

/* Console Wrapper */
.console-wrapper {
  flex: 1;
  background: var(--bg-input, #050811);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.console-body {
  flex: 1;
  overflow-y: auto;
  padding: 10px 14px;
  font-size: 12px;
  line-height: 1.6;
}

.console-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  height: 60%;
  color: var(--text-muted, #64748b);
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
  background: rgba(255, 255, 255, 0.04);
}

.log-row:hover .btn-copy-line {
  opacity: 1;
}

.log-num {
  font-size: 10px;
  color: var(--text-muted, #475569);
  width: 34px;
  text-align: right;
  user-select: none;
  flex-shrink: 0;
}

.log-ts {
  font-size: 11px;
  color: var(--text-muted, #64748b);
  flex-shrink: 0;
  user-select: none;
}

.log-level-badge {
  font-size: 10px;
  font-weight: 700;
  padding: 1px 5px;
  border-radius: 3px;
  text-transform: uppercase;
  flex-shrink: 0;
}

.log-level-badge.info {
  background: rgba(14, 165, 233, 0.15);
  color: #38bdf8;
}

.log-level-badge.warn {
  background: rgba(245, 158, 11, 0.15);
  color: #fbbf24;
}

.log-level-badge.error {
  background: rgba(239, 68, 68, 0.18);
  color: #f87171;
}

.log-level-badge.debug {
  background: rgba(139, 92, 246, 0.15);
  color: #c084fc;
}

.log-tag-badge {
  font-size: 11px;
  font-weight: 600;
  flex-shrink: 0;
}

.log-tag-badge.routing {
  color: #34d399;
}

.log-tag-badge.dns {
  color: #60a5fa;
}

.log-tag-badge.ebpf {
  color: #f472b6;
}

.log-tag-badge.proxy {
  color: #fb923c;
}

.log-tag-badge.system {
  color: #94a3b8;
}

.log-msg {
  flex: 1;
  word-break: break-all;
  color: var(--text-main, #e2e8f0);
}

.log-row.error .log-msg {
  color: #fca5a5;
}

.log-row.warn .log-msg {
  color: #fde68a;
}

.log-row.debug .log-msg {
  color: #94a3b8;
}

.log-mark {
  background: rgba(234, 179, 8, 0.35);
  color: #fef08a;
  padding: 0 2px;
  border-radius: 2px;
}

.btn-copy-line {
  background: transparent;
  border: none;
  color: var(--text-muted, #64748b);
  cursor: pointer;
  opacity: 0;
  transition: opacity 0.15s;
  padding: 2px 4px;
}

.btn-copy-line:hover {
  color: #0284c7;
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
  background: var(--bg-card, #0f172a);
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 10px;
  box-shadow: 0 16px 36px -4px rgba(0, 0, 0, 0.5), 0 6px 16px -2px rgba(0, 0, 0, 0.3);
  z-index: 1050;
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
  background: rgba(255, 255, 255, 0.02);
  border-bottom: 1px solid var(--border-color, #1e293b);
}

.menu-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.menu-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
}

.count-badge {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 10px;
  background: rgba(2, 132, 199, 0.15);
  color: #38bdf8;
  border: 1px solid rgba(2, 132, 199, 0.3);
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
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  transition: all 0.15s;
}

.tool-btn:hover:not(:disabled) {
  background: var(--bg-input, #1e293b);
  color: var(--text-main, #f8fafc);
  border-color: var(--border-color, #334155);
}

.tool-btn.close-tool-btn:hover {
  background: rgba(239, 68, 68, 0.15);
  color: #ef4444;
  border-color: rgba(239, 68, 68, 0.3);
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
  font-size: 11px;
  font-weight: 600;
  color: var(--text-muted, #94a3b8);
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
  font-size: 12px;
  background: var(--bg-input, #090d16);
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 6px;
  color: var(--text-main, #f8fafc);
  outline: none;
  transition: border-color 0.15s, box-shadow 0.15s;
}

.menu-input:focus {
  border-color: #0284c7;
  box-shadow: 0 0 0 2px rgba(2, 132, 199, 0.2);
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
  color: var(--text-muted, #64748b);
}

.menu-empty {
  padding: 24px 16px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  color: var(--text-muted, #64748b);
  font-size: 12px;
  border: 1px dashed var(--border-color, #1e293b);
  border-radius: 8px;
  background: rgba(0, 0, 0, 0.05);
}

.menu-empty .empty-icon {
  opacity: 0.5;
  color: var(--text-muted, #64748b);
}

.menu-list-wrapper {
  max-height: 220px;
  overflow-y: auto;
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 8px;
  background: var(--bg-input, #090d16);
}

.backup-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 10px;
  border-bottom: 1px solid var(--border-color, #1e293b);
  transition: background 0.12s ease;
}

.backup-item:last-child {
  border-bottom: none;
}

.backup-item:hover {
  background: rgba(255, 255, 255, 0.03);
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
  color: #0284c7;
  flex-shrink: 0;
}

.item-name {
  font-size: 12px;
  color: var(--text-main, #f8fafc);
  font-weight: 500;
  white-space: normal;
  word-break: break-word;
  line-height: 1.4;
}

.item-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  color: var(--text-muted, #94a3b8);
  margin-top: 2px;
}

.meta-tag {
  color: #38bdf8;
}

.meta-sep {
  opacity: 0.5;
}

.meta-time {
  color: var(--text-muted, #64748b);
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
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  transition: all 0.15s;
}

.item-act-btn.download:hover {
  background: rgba(2, 132, 199, 0.15);
  color: #38bdf8;
  border-color: rgba(2, 132, 199, 0.3);
}

.item-act-btn.delete:hover {
  background: rgba(239, 68, 68, 0.15);
  color: #ef4444;
  border-color: rgba(239, 68, 68, 0.3);
}

/* Menu Footer */
.menu-footer {
  padding: 8px 14px;
  background: rgba(0, 0, 0, 0.12);
  border-top: 1px solid var(--border-color, #1e293b);
}

.footer-hint {
  font-size: 11px;
  color: var(--text-muted, #64748b);
  display: block;
  line-height: 1.4;
}

/* Light Theme Overrides */
[data-theme="light"] .backup-dropdown-menu {
  background: #ffffff !important;
  border-color: #e2e8f0 !important;
  box-shadow: 0 16px 36px -4px rgba(0, 0, 0, 0.15), 0 6px 16px -2px rgba(0, 0, 0, 0.08) !important;
}

[data-theme="light"] .menu-header {
  background: #f8fafc !important;
  border-bottom-color: #e2e8f0 !important;
}

[data-theme="light"] .menu-title {
  color: #0f172a !important;
}

[data-theme="light"] .menu-input {
  background: #f8fafc !important;
  border-color: #cbd5e1 !important;
  color: #0f172a !important;
}

[data-theme="light"] .menu-empty {
  background: #f8fafc !important;
  border-color: #e2e8f0 !important;
}

[data-theme="light"] .menu-list-wrapper {
  background: #f8fafc !important;
  border-color: #e2e8f0 !important;
}

[data-theme="light"] .backup-item {
  border-bottom-color: #e2e8f0 !important;
}

[data-theme="light"] .backup-item:hover {
  background: #f1f5f9 !important;
}

[data-theme="light"] .item-name {
  color: #0f172a !important;
}

[data-theme="light"] .menu-footer {
  background: #f8fafc !important;
  border-top-color: #e2e8f0 !important;
}

/* Helpers */
.mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 12px;
  border-radius: 5px;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  border: 1px solid transparent;
  transition: all 0.15s;
}

.btn.active {
  background: rgba(2, 132, 199, 0.2);
  color: #0284c7;
  border-color: rgba(2, 132, 199, 0.4);
}

.btn-sm {
  padding: 4px 10px;
  font-size: 11px;
}

.btn-primary {
  background: #0284c7;
  color: #ffffff;
}

.btn-primary:hover {
  background: #0369a1;
}

.btn-secondary {
  background: var(--bg-input, #1e293b);
  border-color: var(--border-color, #334155);
  color: var(--text-main, #f8fafc);
}

.btn-secondary:hover {
  background: var(--border-color, #334155);
}

.btn-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border-radius: 4px;
  background: transparent;
  border: none;
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
}

.btn-icon:hover {
  background: var(--bg-input, #1e293b);
  color: var(--text-main, #f8fafc);
}

.btn-icon.delete:hover {
  background: rgba(239, 68, 68, 0.15);
  color: #ef4444;
}

.spin {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}
.logs-subtabs {
  display: flex;
  gap: 8px;
  padding: 8px 16px 0;
  border-bottom: 1px solid var(--border-color, #1e293b);
  background: var(--bg-card, #0f172a);
}

.subtab-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 14px;
  border: none;
  border-bottom: 2px solid transparent;
  background: transparent;
  color: var(--text-muted, #94a3b8);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}

.subtab-btn.active {
  color: #38bdf8;
  border-bottom-color: #38bdf8;
}

.subtab-count {
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 999px;
  background: rgba(56, 189, 248, 0.16);
  color: #38bdf8;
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
  background: rgba(16, 185, 129, 0.12);
  border: 1px solid rgba(16, 185, 129, 0.35);
  color: #34d399;
  font-size: 13px;
}

.audit-table-wrap {
  flex: 1;
  overflow: auto;
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 10px;
  background: var(--bg-card, #0f172a);
}

.audit-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12.5px;
}

.audit-table th,
.audit-table td {
  padding: 10px 12px;
  border-bottom: 1px solid var(--border-color, #1e293b);
  text-align: left;
  vertical-align: middle;
}

.audit-table th {
  white-space: nowrap;
}

.audit-target {
  color: var(--text-main, #f8fafc);
  font-weight: 500;
  word-break: break-word;
  overflow-wrap: anywhere;
}

.audit-out-badge {
  display: inline-block;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: 11.5px;
  background: rgba(56, 189, 248, 0.15);
  color: #38bdf8;
  white-space: nowrap;
}

.audit-out-badge.direct,
.audit-out-badge.must_direct {
  background: rgba(16, 185, 129, 0.15);
  color: #34d399;
}

.audit-out-badge.block {
  background: rgba(239, 68, 68, 0.15);
  color: #f87171;
}

.quick-rule-btns {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
}

.qr-btn {
  padding: 3px 8px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle, #334155);
  background: transparent;
  font-size: 11.5px;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
}

.qr-btn.direct {
  color: #34d399;
  border-color: rgba(16, 185, 129, 0.4);
}

.qr-btn.proxy {
  color: #38bdf8;
  border-color: rgba(56, 189, 248, 0.4);
}

.qr-btn.block {
  color: #f87171;
  border-color: rgba(239, 68, 68, 0.4);
}
</style>
