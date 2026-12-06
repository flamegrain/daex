<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import {
  Server,
  Zap,
  Route,
  RefreshCw,
  Search,
  Filter,
  CheckCircle2,
  Clock,
  Layers,
  Radio,
  Rss,
  ArrowRight,
  ShieldAlert,
  ChevronRight,
  ExternalLink,
  SlidersHorizontal,
  Compass,
  X,
  Play,
  Sparkles,
  ShieldCheck,
  Settings2
} from 'lucide-vue-next'
import { theme, t } from '../composables/useSettings'
import { localizeCountry } from '../utils/i18nFormat'
import { toast } from '../composables/useToast'
import { fetchJsonCached, getCachedJson, invalidateApiCache } from '../utils/apiClient'

const emit = defineEmits<{
  (e: 'navigate-tab', tab: string): void
}>()

interface NodeItem {
  key: string
  protocol: string
  name: string
  address: string
  port: string
  country: string
  flag: string
  active: boolean
  latency: number
  isChain?: boolean
  hopsCount?: number
  e2eStatus?: 'ok' | 'degraded' | 'error'
  e2eGroup?: string
  e2eDiagnosis?: string
  url?: string
}

interface GroupE2EHealth {
  status: 'ok' | 'degraded' | 'error'
  okCount: number
  totalCount: number
  avgLatency?: number
  sampleDiag?: string
  lastTested?: string
}

interface GroupOverviewItem {
  name: string
  policy: string
  filters: string[]
  nodeKeys: string[] | null
  nodeCount: number
  selectedNode?: NodeItem
  e2eHealth?: GroupE2EHealth
}

interface SubscriptionOverviewItem {
  tag: string
  url: string
  nodeCount: number
}

interface SubscriptionMetaItem {
  tag: string
  url: string
  uploadBytes: number
  downloadBytes: number
  totalBytes: number
  expireUnix: number
  nodeCount: number
  lastUpdated: string
  error?: string
}

interface NodesOverviewResponse {
  activeProfile: string
  nodes: NodeItem[]
  groups: GroupOverviewItem[]
  subscriptions: SubscriptionOverviewItem[]
  totalNodes: number
  activeNodes: number
  lastTestedAt?: number
}

interface RouteTraceResult {
  matched: boolean
  matchedRule: string
  target: string
  targetType: string
  selectedNode?: NodeItem
  traceSteps: string[]
}

interface DomainDiagResult {
  input: string
  host: string
  port: string
  checkedAt: string
  route: RouteTraceResult
  dns: {
    host: string
    latencyMs: number
    ips: { ip: string; version: string; country: string; flag: string }[]
    error?: string
  }
  http: {
    url: string
    status: string
    httpCode: number
    latencyMs: number
    diagnosis?: string
    message: string
  }
}

const activeTab = ref<'nodes' | 'groups' | 'subscriptions'>('nodes')
const loading = ref(true)
const pingingAll = ref(false)
const pingingKeys = ref<Set<string>>(new Set())
const switchingGroup = ref<string | null>(null)
const diagMode = ref<'simple' | 'advanced'>('simple')
const diagTarget = ref('www.google.com')
const diagLoading = ref(false)
const diagResult = ref<DomainDiagResult | null>(null)
const diagQuickBusy = ref(false)
const subMetas = ref<Record<string, SubscriptionMetaItem>>({})
const refreshingSub = ref<string | null>(null)
const refreshingAllSubs = ref(false)

// Track 5: Subscription Fetch Policy & Safe Auto-Refresh Settings
interface SubFetchSettings {
  fetchMode: 'auto' | 'direct' | 'proxy'
  proxyUrl: string
  userAgent: string
  timeoutSeconds: number
  autoRefreshEnabled: boolean
  refreshIntervalHours: number
  lastAutoRefreshAt?: string
  lastAutoRefreshStatus?: string
  lastAutoRefreshError?: string
}
const subFetchSettings = ref<SubFetchSettings>({
  fetchMode: 'auto',
  proxyUrl: '',
  userAgent: 'clash-meta/v1.18.0',
  timeoutSeconds: 12,
  autoRefreshEnabled: false,
  refreshIntervalHours: 12
})
const savingSubSettings = ref(false)
const safeRefreshingSubs = ref(false)

async function fetchSubFetchSettings() {
  try {
    const res = await fetch('/api/settings/subscriptions')
    if (res.ok) {
      const data = await res.json()
      if (data?.settings) {
        subFetchSettings.value = { ...subFetchSettings.value, ...data.settings }
      }
    }
  } catch (_) {
    // ignore
  }
}

async function saveSubFetchSettings() {
  savingSubSettings.value = true
  try {
    const res = await fetch('/api/settings/subscriptions', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(subFetchSettings.value)
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      if (data.settings) subFetchSettings.value = { ...subFetchSettings.value, ...data.settings }
      toast.success(t('nodes.sub_policy_saved'))
    } else {
      toast.error(data.error || t('common.save_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    savingSubSettings.value = false
  }
}

async function runSafeSubAutoRefreshNow() {
  if (safeRefreshingSubs.value) return
  safeRefreshingSubs.value = true
  try {
    const res = await fetch('/api/subscriptions/auto-refresh-now', { method: 'POST' })
    const data = await res.json()
    if (data?.settings) subFetchSettings.value = { ...subFetchSettings.value, ...data.settings }
    if (data?.metas) subMetas.value = { ...subMetas.value, ...data.metas }
    if (data?.report?.ok) {
      toast.success(t('nodes.sub_safe_refresh_ok', { nodes: data.report.totalNodes }))
      invalidateApiCache('/api/nodes/overview')
      await fetchOverview(true)
    } else {
      toast.warn(data?.report?.abortReason || data?.error || t('nodes.sub_safe_refresh_aborted'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    safeRefreshingSubs.value = false
  }
}

// Track 6: AI / Streaming Exit Unlock Check
interface UnlockProbeItem {
  service: string
  name: string
  status: 'unlocked' | 'full' | 'originals' | 'blocked' | 'error'
  region?: string
  latencyMs: number
  detail?: string
}
interface UnlockCheckResponse {
  ok: boolean
  checkedAt: string
  egressIp?: string
  country?: string
  isp?: string
  items: UnlockProbeItem[]
}
const showUnlockModal = ref(false)
const unlockLoading = ref(false)
const unlockResult = ref<UnlockCheckResponse | null>(null)

async function runUnlockCheck() {
  showUnlockModal.value = true
  if (unlockLoading.value) return
  unlockLoading.value = true
  try {
    const res = await fetch('/api/diagnostics/unlock-check', { method: 'POST' })
    if (res.ok) {
      unlockResult.value = await res.json()
    } else {
      toast.error(t('nodes.unlock_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    unlockLoading.value = false
  }
}

function unlockStatusLabel(status: UnlockProbeItem['status']): string {
  switch (status) {
    case 'full': return t('nodes.unlock_status_full')
    case 'originals': return t('nodes.unlock_status_originals')
    case 'unlocked': return t('nodes.unlock_status_unlocked')
    case 'blocked': return t('nodes.unlock_status_blocked')
    default: return t('nodes.unlock_status_error')
  }
}

function unlockStatusClass(status: UnlockProbeItem['status']): string {
  if (status === 'full' || status === 'unlocked') return 'ok'
  if (status === 'originals') return 'warn'
  return 'err'
}

async function fetchSubscriptionMetas() {
  try {
    const res = await fetch('/api/subscriptions/meta')
    if (res.ok) {
      const data = await res.json()
      if (data.metas && typeof data.metas === 'object') {
        subMetas.value = data.metas
      } else if (Array.isArray(data.subscriptions)) {
        const map: Record<string, SubscriptionMetaItem> = {}
        for (const m of data.subscriptions) {
          map[m.tag] = m
        }
        subMetas.value = map
      }
    }
  } catch (e) {
    console.error('Fetch subscription meta failed:', e)
  }
}

async function refreshSubscriptions(tag = '') {
  if (tag) {
    refreshingSub.value = tag
  } else {
    refreshingAllSubs.value = true
  }
  try {
    const res = await fetch('/api/subscriptions/refresh', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ tag })
    })
    if (res.ok) {
      const data = await res.json()
      if (data.metas && typeof data.metas === 'object') {
        subMetas.value = { ...subMetas.value, ...data.metas }
      } else if (Array.isArray(data.results)) {
        const map = { ...subMetas.value }
        for (const m of data.results) {
          if (m.tag) map[m.tag] = m
        }
        subMetas.value = map
      }
      invalidateApiCache('/api/nodes/overview')
      await fetchOverview(true)
    }
  } catch (e) {
    console.error('Refresh subscriptions failed:', e)
  } finally {
    refreshingSub.value = null
    refreshingAllSubs.value = false
  }
}

function formatTrafficGB(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 GB'
  const gb = bytes / (1024 * 1024 * 1024)
  if (gb >= 1024) return (gb / 1024).toFixed(2) + ' TB'
  return gb.toFixed(2) + ' GB'
}

function formatExpireDate(unixSec: number): string {
  if (!unixSec || unixSec <= 0) return t('nodes.subs_expire_unknown')
  const d = new Date(unixSec * 1000)
  return d.toLocaleDateString('zh-CN')
}

function getSubUsagePercent(meta?: SubscriptionMetaItem): number {
  if (!meta || !meta.totalBytes || meta.totalBytes <= 0) return 0
  const used = (meta.uploadBytes || 0) + (meta.downloadBytes || 0)
  return Math.min(100, Math.round((used / meta.totalBytes) * 100))
}

const overview = ref<NodesOverviewResponse>({
  activeProfile: 'config.dae',
  nodes: [],
  groups: [],
  subscriptions: [],
  totalNodes: 0,
  activeNodes: 0
})

// Search & Filters
const searchQuery = ref('')
const protocolFilter = ref('ALL')
const countryFilter = ref('ALL')
const sortBy = ref<'default' | 'latency-asc' | 'name-asc'>('default')

// Routing Simulator Modal
const showSimulator = ref(false)
const simDomain = ref('www.google.com')
const simIP = ref('142.250.190.46')
const simPort = ref('443')
const simProto = ref('tcp')
const simProcess = ref('')
const simLoading = ref(false)
const simResult = ref<RouteTraceResult | null>(null)

// Protocols & Countries for filtering
const availableProtocols = computed(() => {
  const set = new Set<string>()
  overview.value.nodes.forEach(n => {
    if (n.protocol) set.add(n.protocol)
  })
  return Array.from(set)
})

const availableCountries = computed(() => {
  const set = new Set<string>()
  overview.value.nodes.forEach(n => {
    if (n.country) set.add(n.country)
  })
  return Array.from(set)
})

const filteredNodes = computed(() => {
  let list = overview.value.nodes.filter(n => {
    if (protocolFilter.value !== 'ALL' && n.protocol !== protocolFilter.value) return false
    if (countryFilter.value !== 'ALL' && n.country !== countryFilter.value) return false
    if (searchQuery.value.trim()) {
      const q = searchQuery.value.toLowerCase().trim()
      const matchName = n.name.toLowerCase().includes(q)
      const matchKey = n.key.toLowerCase().includes(q)
      const matchAddr = n.address.toLowerCase().includes(q)
      if (!matchName && !matchKey && !matchAddr) return false
    }
    return true
  })

  if (sortBy.value === 'latency-asc') {
    list = [...list].sort((a, b) => {
      const la = a.latency > 0 ? a.latency : 999999
      const lb = b.latency > 0 ? b.latency : 999999
      return la - lb
    })
  } else if (sortBy.value === 'name-asc') {
    list = [...list].sort((a, b) => a.name.localeCompare(b.name))
  }
  return list
})

async function fetchOverview(force: boolean | Event = false) {
  const forceRefresh = force === true || force instanceof Event
  if (!forceRefresh && overview.value.nodes.length === 0) {
    const cached = getCachedJson<any>('/api/nodes/overview', 30_000)
    if (cached) {
      overview.value = {
        activeProfile: cached.activeProfile || 'config.dae',
        nodes: Array.isArray(cached.nodes) ? cached.nodes : [],
        groups: Array.isArray(cached.groups) ? cached.groups : [],
        subscriptions: Array.isArray(cached.subscriptions) ? cached.subscriptions : [],
        totalNodes: cached.totalNodes || 0,
        activeNodes: cached.activeNodes || 0,
        lastTestedAt: cached.lastTestedAt
      }
    }
  }
  loading.value = true
  try {
    const data = await fetchJsonCached<any>('/api/nodes/overview', { ttlMs: 3_000, force: forceRefresh })
    if (data) {
      overview.value = {
        activeProfile: data.activeProfile || 'config.dae',
        nodes: Array.isArray(data.nodes) ? data.nodes : [],
        groups: Array.isArray(data.groups) ? data.groups : [],
        subscriptions: Array.isArray(data.subscriptions) ? data.subscriptions : [],
        totalNodes: data.totalNodes || 0,
        activeNodes: data.activeNodes || 0,
        lastTestedAt: data.lastTestedAt
      }
    }
  } catch (e) {
    console.error('Fetch nodes overview failed:', e)
  } finally {
    loading.value = false
  }
}

async function pingAllNodes() {
  if (pingingAll.value) return
  pingingAll.value = true
  try {
    const res = await fetch('/api/nodes/ping', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ keys: [] })
    })
    if (res.ok) {
      invalidateApiCache('/api/nodes/overview')
      await fetchOverview(true)
    }
  } catch (e) {
    console.error('Ping all nodes failed:', e)
  } finally {
    pingingAll.value = false
  }
}

async function pingSingleNode(key: string) {
  if (pingingKeys.value.has(key)) return
  pingingKeys.value.add(key)
  try {
    const res = await fetch('/api/nodes/ping', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ keys: [key] })
    })
    if (res.ok) {
      invalidateApiCache('/api/nodes/overview')
      await fetchOverview(true)
    }
  } catch (e) {
    console.error('Ping single node failed:', e)
  } finally {
    pingingKeys.value.delete(key)
  }
}

async function runRoutingSimulator() {
  simLoading.value = true
  simResult.value = null
  try {
    const res = await fetch('/api/routing/trace', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        domain: simDomain.value,
        ip: simIP.value,
        port: simPort.value,
        protocol: simProto.value,
        process: simProcess.value
      })
    })
    if (res.ok) {
      simResult.value = await res.json()
    }
  } catch (e) {
    console.error('Run trace error:', e)
  } finally {
    simLoading.value = false
  }
}

const nodeByKey = computed<Record<string, NodeItem>>(() => {
  const m: Record<string, NodeItem> = {}
  for (const n of overview.value.nodes) {
    m[n.key] = n
  }
  return m
})

function isGroupNodePinned(group: GroupOverviewItem, idx: number): boolean {
  return group.policy.trim() === `fixed(${idx})`
}

async function selectGroupPolicy(groupName: string, policy: string) {
  if (!policy || switchingGroup.value) return
  switchingGroup.value = groupName
  try {
    const res = await fetch('/api/nodes/group/select', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ group: groupName, policy })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      toast.success(t('nodes.group_switched', { group: groupName, policy }))
      invalidateApiCache('/api/nodes/overview')
      await fetchOverview(true)
    } else {
      toast.error(data.error || t('nodes.group_switch_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    switchingGroup.value = null
  }
}

async function runDomainDiagnostics() {
  if (!diagTarget.value.trim()) return
  diagLoading.value = true
  diagResult.value = null
  try {
    const res = await fetch('/api/diagnostics/domain-check', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ target: diagTarget.value.trim() })
    })
    const data = await res.json()
    if (res.ok) {
      diagResult.value = data
    } else {
      toast.error(data.error || t('common.failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    diagLoading.value = false
  }
}

async function addDiagQuickRule(action: 'direct' | 'proxy' | 'block') {
  const host = diagResult.value?.host
  if (!host || diagQuickBusy.value) return
  diagQuickBusy.value = true
  try {
    const res = await fetch('/api/connections/quick-rule', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ domain: host, target: action })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      toast.success(data.message || t('logs.quick_added', { host, action }))
      await runDomainDiagnostics()
    } else {
      toast.error(data.error || t('logs.quick_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    diagQuickBusy.value = false
  }
}

function handleNodesKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    if (showSimulator.value) showSimulator.value = false
    if (showUnlockModal.value) showUnlockModal.value = false
  }
}

function applyPreset(domain: string, ip: string, _desc: string) {
  if (diagMode.value === 'simple') {
    diagTarget.value = domain === 'router.local' ? ip : domain
    runDomainDiagnostics()
  } else {
    simDomain.value = domain
    simIP.value = ip
    runRoutingSimulator()
  }
}

function formatTime(ts?: number) {
  if (!ts) return t('nodes.not_tested')
  const d = new Date(ts * 1000)
  return d.toLocaleTimeString([], { hour12: false })
}

onMounted(() => {
  fetchOverview()
  fetchSubscriptionMetas()
  fetchSubFetchSettings()
  window.addEventListener('keydown', handleNodesKeydown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleNodesKeydown)
})
</script>

<template>
  <div class="nodes-view">
    <!-- Top Header -->
    <header class="view-header">
      <div class="header-left">
        <div class="title-row">
          <h2>{{ t('nodes.title') }}</h2>
          <span class="profile-badge">
            <Radio :size="12" class="live-dot" />
            {{ t('nodes.active_profile') }}: {{ overview.activeProfile }}
          </span>
        </div>
        <p class="subtitle">{{ t('nodes.subtitle') }}</p>
      </div>

      <div class="header-actions">
        <button
          class="action-btn primary"
          :disabled="pingingAll"
          @click="pingAllNodes"
          :title="t('nodes.ping.all')"
        >
          <Zap :size="14" :class="{ spin: pingingAll }" />
          <span>{{ pingingAll ? t('nodes.ping.running') : t('nodes.ping.all') }}</span>
        </button>

        <button
          class="action-btn secondary"
          @click="runUnlockCheck"
          :title="t('nodes.unlock_btn_tip')"
        >
          <Sparkles :size="14" :class="{ spin: unlockLoading }" />
          <span>{{ t('nodes.unlock_btn') }}</span>
        </button>

        <button
          class="action-btn secondary"
          @click="showSimulator = true"
          :title="t('nodes.trace.title')"
        >
          <Compass :size="14" />
          <span>{{ t('nodes.trace.title') }}</span>
        </button>

        <button
          class="action-btn icon-only"
          :disabled="loading"
          @click="fetchOverview"
          :title="t('common.refresh')"
        >
          <RefreshCw :size="14" :class="{ spin: loading }" />
        </button>
      </div>
    </header>

    <!-- Stat Metric Bar -->
    <section class="stat-bar">
      <div class="stat-card">
        <div class="stat-label">
          <Server :size="14" /> {{ t('nodes.stat.total') }}
        </div>
        <div class="stat-val">
          {{ overview.totalNodes }}
          <span class="stat-sub">{{ t('nodes.stat.active') }} {{ overview.activeNodes }}</span>
        </div>
      </div>

      <div class="stat-card">
        <div class="stat-label">
          <Layers :size="14" /> {{ t('nodes.stat.groups') }}
        </div>
        <div class="stat-val">
          {{ overview.groups.length }}
          <span class="stat-sub">{{ t('nodes.stat.groups_sub') }}</span>
        </div>
      </div>

      <div class="stat-card">
        <div class="stat-label">
          <Rss :size="14" /> {{ t('nodes.stat.subs') }}
        </div>
        <div class="stat-val">
          {{ overview.subscriptions.length }}
          <span class="stat-sub">{{ t('nodes.stat.subs_sub') }}</span>
        </div>
      </div>

      <div class="stat-card">
        <div class="stat-label">
          <Clock :size="14" /> {{ t('nodes.stat.tested') }}
        </div>
        <div class="stat-val">
          {{ formatTime(overview.lastTestedAt) }}
          <span class="stat-sub">{{ t('nodes.stat.tested_sub') }}</span>
        </div>
      </div>
    </section>

    <!-- Sub Navigation Tabs -->
    <div class="view-tabs">
      <button
        class="tab-btn"
        :class="{ active: activeTab === 'nodes' }"
        @click="activeTab = 'nodes'"
      >
        <Server :size="15" />
        <span>{{ t('nodes.tab.nodes') }}</span>
        <span class="pill-count">{{ overview.nodes.length }}</span>
      </button>

      <button
        class="tab-btn"
        :class="{ active: activeTab === 'groups' }"
        @click="activeTab = 'groups'"
      >
        <Layers :size="15" />
        <span>{{ t('nodes.tab.groups') }}</span>
        <span class="pill-count">{{ overview.groups.length }}</span>
      </button>

      <button
        class="tab-btn"
        :class="{ active: activeTab === 'subscriptions' }"
        @click="activeTab = 'subscriptions'"
      >
        <Rss :size="15" />
        <span>{{ t('nodes.tab.subscriptions') }}</span>
        <span class="pill-count">{{ overview.subscriptions.length }}</span>
      </button>
    </div>

    <!-- Main Content Body -->
    <main class="view-body">
      <!-- ================= Tab 1: Nodes List ================= -->
      <section v-if="activeTab === 'nodes'" class="nodes-container">
        <!-- Search & Filter Controls -->
        <div class="filter-toolbar">
          <div class="search-box">
            <Search :size="14" class="search-icon" />
            <input
              v-model="searchQuery"
              type="text"
              :placeholder="t('nodes.filter.search_placeholder')"
              class="search-input"
            />
            <button v-if="searchQuery" class="clear-btn" @click="searchQuery = ''">
              <X :size="12" />
            </button>
          </div>

          <div class="filter-group">
            <div class="select-wrap">
              <span class="sel-label">{{ t('nodes.filter.proto') }}:</span>
              <select v-model="protocolFilter" class="toolbar-select">
                <option value="ALL">{{ t('nodes.filter.proto.all') }}</option>
                <option v-for="p in availableProtocols" :key="p" :value="p">{{ p }}</option>
              </select>
            </div>

            <div class="select-wrap">
              <span class="sel-label">{{ t('nodes.filter.region') }}:</span>
              <select v-model="countryFilter" class="toolbar-select">
                <option value="ALL">{{ t('nodes.filter.region.all') }}</option>
                <option v-for="c in availableCountries" :key="c" :value="c">{{ localizeCountry(c) }}</option>
              </select>
            </div>

            <div class="select-wrap">
              <span class="sel-label">{{ t('nodes.filter.sort') }}:</span>
              <select v-model="sortBy" class="toolbar-select">
                <option value="default">{{ t('nodes.filter.sort.default') }}</option>
                <option value="latency-asc">{{ t('nodes.filter.sort.latency') }}</option>
                <option value="name-asc">{{ t('nodes.filter.sort.name') }}</option>
              </select>
            </div>
          </div>
        </div>

        <!-- Nodes Table Wrapper -->
        <div class="table-card ui-desktop-table">
          <table class="nodes-table">
            <thead>
              <tr>
                <th style="width: 80px">{{ t('nodes.table.status') }}</th>
                <th style="width: 120px">{{ t('nodes.table.region') }}</th>
                <th style="width: 25%">{{ t('nodes.table.name') }}</th>
                <th style="width: 90px">{{ t('nodes.table.proto') }}</th>
                <th style="width: 28%">{{ t('nodes.table.address') }}</th>
                <th style="width: 140px">{{ t('nodes.table.latency') }}</th>
                <th style="width: 90px; text-align: right">{{ t('nodes.table.action') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="node in filteredNodes"
                :key="node.key"
                :class="{ 'row-active': node.active && node.latency > 0 }"
              >
                <td>
                  <span v-if="node.active && node.latency > 0" class="active-pill" :title="t('nodes.active_traffic_title')">
                    <CheckCircle2 :size="12" /> {{ t('nodes.table.active') }}
                  </span>
                  <span v-else-if="node.latency > 0" class="standby-pill">{{ t('nodes.table.standby') }}</span>
                  <span v-else class="unreachable-pill">{{ t('nodes.table.unreachable') }}</span>
                </td>

                <td class="country-cell">
                  <div class="country-cell-inner">
                    <span class="flag-icon">{{ node.flag }}</span>
                    <span class="country-name">{{ localizeCountry(node.country) }}</span>
                  </div>
                </td>

                <td class="name-cell">
                  <div class="name-cell-inner">
                    <div class="node-title" :title="node.name">
                      {{ node.name }}
                      <span
                        v-if="node.isChain"
                        class="chain-badge"
                        :title="t('nodes.chain_tooltip', { hops: node.hopsCount || 2 })"
                      >
                        {{ t('nodes.chain_badge', { hops: node.hopsCount || 2 }) }}
                      </span>
                      <span
                        v-if="node.e2eStatus && (node.isChain || node.e2eStatus !== 'ok')"
                        class="e2e-badge"
                        :class="node.e2eStatus"
                        :title="`${node.e2eGroup || ''}${node.e2eDiagnosis ? ': ' + node.e2eDiagnosis : ''}`"
                      >
                        {{
                          node.e2eStatus === 'ok'
                            ? t('nodes.e2e_ok')
                            : node.e2eStatus === 'degraded'
                            ? t('nodes.e2e_degraded')
                            : t('nodes.e2e_error')
                        }}
                      </span>
                    </div>
                    <div class="node-key mono" :title="node.key">{{ node.key }}</div>
                  </div>
                </td>

                <td>
                  <span
                    class="proto-badge"
                    :class="node.protocol.toLowerCase()"
                  >
                    {{ node.protocol }}
                  </span>
                </td>

                <td class="addr-cell">
                  <div class="addr-box mono" :title="node.address + (node.port && node.port !== '-' ? ':' + node.port : '')">
                    <span>{{ node.address }}</span>
                    <span v-if="node.port && node.port !== '-'" class="port-tag">:{{ node.port }}</span>
                  </div>
                </td>

                <td>
                  <div v-if="node.latency > 0" class="latency-box">
                    <div
                      class="latency-bar"
                      :class="{
                        fast: node.latency < 80,
                        medium: node.latency >= 80 && node.latency < 200,
                        slow: node.latency >= 200
                      }"
                      :style="{ width: Math.min(100, (node.latency / 200) * 100) + '%' }"
                    ></div>
                    <span
                      class="latency-val mono"
                      :class="{
                        fast: node.latency < 80,
                        medium: node.latency >= 80 && node.latency < 200,
                        slow: node.latency >= 200
                      }"
                    >
                      {{ node.latency }} ms
                    </span>
                  </div>
                  <span v-else class="unreachable-pill mono">
                    {{ t('nodes.table.unreachable') }}
                  </span>
                </td>

                <td style="text-align: right">
                  <button
                    class="btn-ping"
                    :disabled="pingingKeys.has(node.key)"
                    @click="pingSingleNode(node.key)"
                    :title="t('nodes.ping.single')"
                  >
                    <Zap :size="12" :class="{ spin: pingingKeys.has(node.key) }" />
                    <span>{{ t('nodes.ping.single') }}</span>
                  </button>
                </td>
              </tr>

              <tr v-if="filteredNodes.length === 0">
                <td colspan="7" class="empty-row">
                  {{ t('nodes.table.empty') }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <!-- Mobile Node Cards (<= 640px) -->
        <div class="ui-mobile-cards">
          <div v-if="filteredNodes.length === 0" class="ui-mcard empty-row">
            {{ t('nodes.table.empty') }}
          </div>
          <div
            v-for="node in filteredNodes"
            :key="'mn-' + node.key"
            class="ui-mcard"
            :class="{ active: node.active && node.latency > 0 }"
          >
            <div class="ui-mcard-row">
              <div class="ui-mcard-title">
                <span class="ui-dot" :class="node.active && node.latency > 0 ? 'ok' : (node.latency > 0 ? 'off' : 'err')"></span>
                <span>{{ node.flag }}</span>
                <span class="truncate">{{ node.name }}</span>
              </div>
              <span
                v-if="node.latency > 0"
                class="latency-val mono"
                :class="{
                  fast: node.latency < 80,
                  medium: node.latency >= 80 && node.latency < 200,
                  slow: node.latency >= 200
                }"
              >{{ node.latency }} ms</span>
              <span v-else class="ui-badge err">{{ t('nodes.table.unreachable') }}</span>
            </div>
            <div class="ui-mcard-meta">
              <span class="proto-badge" :class="node.protocol.toLowerCase()">{{ node.protocol }}</span>
              <span>{{ localizeCountry(node.country) }}</span>
              <span class="mono truncate">{{ node.address }}<template v-if="node.port && node.port !== '-'">:{{ node.port }}</template></span>
            </div>
            <div class="ui-mcard-actions">
              <span v-if="node.active && node.latency > 0" class="ui-badge ok">{{ t('nodes.table.active') }}</span>
              <span v-else-if="node.latency > 0" class="ui-badge">{{ t('nodes.table.standby') }}</span>
              <button
                class="ui-btn sm"
                style="margin-left: auto;"
                :disabled="pingingKeys.has(node.key)"
                @click="pingSingleNode(node.key)"
              >
                <Zap :size="12" :class="{ spin: pingingKeys.has(node.key) }" />
                <span>{{ t('nodes.ping.single') }}</span>
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- ================= Tab 2: Policy Groups ================= -->
      <section v-else-if="activeTab === 'groups'" class="groups-container">
        <div class="groups-action-banner">
          <div class="banner-text">
            <h4 class="m-0 text-main">{{ t('nodes.groups_header', { count: overview.groups.length }) }}</h4>
            <span class="subtext">{{ t('nodes.groups_subtext') }}</span>
          </div>
          <button class="btn btn-primary btn-sm" @click="emit('navigate-tab', 'config')">
            <Layers :size="13" /> {{ t('nodes.groups_manage_btn') }}
          </button>
        </div>

        <div class="groups-grid">
          <div
            v-for="group in overview.groups"
            :key="group.name"
            class="group-card"
          >
            <div class="group-header">
              <div class="group-title-wrap">
                <Layers :size="18" class="group-icon" />
                <h3 class="group-name">{{ group.name }}</h3>
              </div>
              <div class="group-header-pills">
                <span
                  v-if="group.e2eHealth"
                  class="e2e-badge"
                  :class="group.e2eHealth.status"
                  :title="group.e2eHealth.sampleDiag || (group.e2eHealth.avgLatency ? `Avg ${group.e2eHealth.avgLatency} ms` : '')"
                >
                  {{
                    group.e2eHealth.status === 'ok'
                      ? t('nodes.group_e2e_ok', { ok: group.e2eHealth.okCount, total: group.e2eHealth.totalCount })
                      : group.e2eHealth.status === 'degraded'
                      ? t('nodes.group_e2e_degraded', { ok: group.e2eHealth.okCount, total: group.e2eHealth.totalCount })
                      : t('nodes.group_e2e_error', { ok: group.e2eHealth.okCount, total: group.e2eHealth.totalCount })
                  }}
                </span>
                <select
                  class="policy-select mono"
                  :value="group.policy"
                  :disabled="switchingGroup === group.name"
                  :title="t('nodes.group_policy_select')"
                  @change="selectGroupPolicy(group.name, ($event.target as HTMLSelectElement).value)"
                >
                  <option value="min_moving_avg">min_moving_avg</option>
                  <option value="min_avg10">min_avg10</option>
                  <option value="min">min</option>
                  <option value="random">random</option>
                  <option
                    v-if="group.policy.startsWith('fixed(')"
                    :value="group.policy"
                  >
                    {{ group.policy }}
                  </option>
                </select>
              </div>
            </div>

            <!-- Active Selected Node in this Group -->
            <div class="group-selected-box">
              <div class="box-label">🎯 {{ t('nodes.group.candidate') }}:</div>
              <div v-if="group.selectedNode" class="selected-node-item">
                <div class="sel-info">
                  <span class="flag-icon">{{ group.selectedNode.flag }}</span>
                  <strong class="sel-node-name">{{ group.selectedNode.name }}</strong>
                  <span class="proto-badge sm">{{ group.selectedNode.protocol }}</span>
                </div>
                <div class="sel-latency mono">
                  <span class="fast">{{ group.selectedNode.latency }} ms</span>
                </div>
              </div>
              <div v-else class="no-node-text">
                {{ t('nodes.group.no_node') }}
              </div>
            </div>

            <!-- Clickable Candidate Nodes (1-click fixed(N) switching) -->
            <div v-if="group.nodeKeys && group.nodeKeys.length > 0" class="group-candidates-box">
              <div class="filter-title">{{ t('nodes.group_click_pin_hint') }}</div>
              <div class="candidate-chips">
                <button
                  v-for="(nKey, idx) in group.nodeKeys"
                  :key="nKey"
                  class="cand-chip"
                  :class="{
                    pinned: isGroupNodePinned(group, idx),
                    selected: group.selectedNode?.key === nKey
                  }"
                  :disabled="switchingGroup === group.name"
                  @click="selectGroupPolicy(group.name, `fixed(${idx})`)"
                  :title="`${nKey} -> fixed(${idx})`"
                >
                  <span class="cand-flag">{{ nodeByKey[nKey]?.flag || '🌐' }}</span>
                  <span class="cand-name">{{ nodeByKey[nKey]?.name || nKey }}</span>
                  <span
                    class="cand-lat mono"
                    :class="nodeByKey[nKey]?.latency > 0 ? (nodeByKey[nKey].latency > 200 ? 'slow' : 'fast') : 'dead'"
                  >
                    {{ nodeByKey[nKey]?.latency > 0 ? `${nodeByKey[nKey].latency}ms` : '-' }}
                  </span>
                </button>
              </div>
            </div>

            <!-- Filter Rules inside Group -->
            <div class="group-filters-section">
              <div class="filter-title">{{ t('nodes.group.filters') }}:</div>
              <div class="filter-chips">
                <span
                  v-for="(f, idx) in group.filters"
                  :key="idx"
                  class="filter-chip mono"
                >
                  {{ f }}
                </span>
              </div>
            </div>

            <!-- Matched Nodes Count & List -->
            <div class="group-footer">
              <span class="node-count-label">
                {{ t('nodes.group.nodes_count') }}: <strong>{{ group.nodeCount }}</strong>
                <span v-if="switchingGroup === group.name" class="switching-tag">{{ t('nodes.group_switching') }}</span>
              </span>
              <div class="node-keys-preview mono">
                {{ (group.nodeKeys || []).join(', ') || '-' }}
              </div>
            </div>
          </div>
        </div>
      </section>

      <!-- ================= Tab 3: Subscriptions ================= -->
      <section v-else-if="activeTab === 'subscriptions'" class="subs-container">
        <div class="groups-action-banner" style="margin-bottom: 16px;">
          <div class="banner-text">
            <h4 class="m-0 text-main">{{ t('nodes.subs_header', { count: overview.subscriptions.length }) }}</h4>
            <span class="subtext">{{ t('nodes.subs_subtext') }}</span>
          </div>
          <button
            class="action-btn primary"
            :disabled="refreshingAllSubs || overview.subscriptions.length === 0"
            @click="refreshSubscriptions('')"
          >
            <RefreshCw :size="13" :class="{ spin: refreshingAllSubs }" />
            <span>{{ refreshingAllSubs ? t('nodes.subs_refreshing_all') : t('nodes.subs_refresh_all') }}</span>
          </button>
        </div>

        <!-- Track 5: Subscription Fetch Policy & Safe Auto-Refresh Card -->
        <div class="sub-policy-card">
          <div class="sub-policy-head">
            <div class="sub-policy-title">
              <Settings2 :size="15" />
              <h4>{{ t('nodes.sub_policy_title') }}</h4>
            </div>
            <div class="sub-policy-actions">
              <button
                class="ui-btn sm"
                :disabled="safeRefreshingSubs || overview.subscriptions.length === 0"
                @click="runSafeSubAutoRefreshNow"
              >
                <ShieldCheck :size="13" :class="{ spin: safeRefreshingSubs }" />
                <span>{{ safeRefreshingSubs ? t('nodes.sub_safe_refreshing') : t('nodes.sub_safe_refresh_btn') }}</span>
              </button>
              <button
                class="ui-btn primary sm"
                :disabled="savingSubSettings"
                @click="saveSubFetchSettings"
              >
                <span>{{ savingSubSettings ? t('common.saving') : t('common.save') }}</span>
              </button>
            </div>
          </div>

          <div class="sub-policy-grid">
            <div class="ui-field">
              <label>{{ t('nodes.sub_fetch_mode') }}</label>
              <select v-model="subFetchSettings.fetchMode" class="ui-select">
                <option value="auto">{{ t('nodes.sub_fetch_auto') }}</option>
                <option value="direct">{{ t('nodes.sub_fetch_direct') }}</option>
                <option value="proxy">{{ t('nodes.sub_fetch_proxy') }}</option>
              </select>
            </div>

            <div class="ui-field" v-if="subFetchSettings.fetchMode === 'proxy'">
              <label>{{ t('nodes.sub_proxy_url') }}</label>
              <input
                v-model="subFetchSettings.proxyUrl"
                class="ui-input mono"
                placeholder="http://127.0.0.1:7890"
              />
            </div>

            <div class="ui-field">
              <label>{{ t('nodes.sub_ua_label') }}</label>
              <div class="ua-input-row">
                <input v-model="subFetchSettings.userAgent" class="ui-input mono" />
                <button type="button" class="ua-chip" @click="subFetchSettings.userAgent = 'clash.meta'">Clash</button>
                <button type="button" class="ua-chip" @click="subFetchSettings.userAgent = 'v2rayN/6.40'">v2rayN</button>
              </div>
            </div>

            <div class="ui-field">
              <label>{{ t('nodes.sub_auto_refresh') }}</label>
              <div class="auto-refresh-row">
                <label class="toggle-inline">
                  <input type="checkbox" v-model="subFetchSettings.autoRefreshEnabled" />
                  <span>{{ subFetchSettings.autoRefreshEnabled ? t('common.enabled') : t('common.disabled') }}</span>
                </label>
                <select
                  v-model.number="subFetchSettings.refreshIntervalHours"
                  class="ui-select interval-sel"
                  :disabled="!subFetchSettings.autoRefreshEnabled"
                >
                  <option :value="6">{{ t('nodes.sub_every_hours', { h: 6 }) }}</option>
                  <option :value="12">{{ t('nodes.sub_every_hours', { h: 12 }) }}</option>
                  <option :value="24">{{ t('nodes.sub_every_hours', { h: 24 }) }}</option>
                  <option :value="48">{{ t('nodes.sub_every_hours', { h: 48 }) }}</option>
                  <option :value="168">{{ t('nodes.sub_every_hours', { h: 168 }) }}</option>
                </select>
              </div>
            </div>
          </div>

          <div v-if="subFetchSettings.lastAutoRefreshAt || subFetchSettings.lastAutoRefreshError" class="sub-policy-status">
            <span class="t-caption">
              {{ t('nodes.sub_last_auto_run') }}:
              <strong class="mono">{{ subFetchSettings.lastAutoRefreshAt || '-' }}</strong>
              · {{ subFetchSettings.lastAutoRefreshStatus || '-' }}
            </span>
            <span v-if="subFetchSettings.lastAutoRefreshError" class="t-err t-small">
              {{ subFetchSettings.lastAutoRefreshError }}
            </span>
          </div>
        </div>

        <div class="subs-grid">
          <div
            v-for="sub in overview.subscriptions"
            :key="sub.tag"
            class="sub-card"
          >
            <div class="sub-header">
              <div class="sub-tag-box">
                <Rss :size="18" class="sub-icon" />
                <h3 class="sub-tag">{{ sub.tag }}</h3>
              </div>
              <span class="sub-status-pill">
                {{ t('nodes.sub.imported') }} {{ subMetas[sub.tag]?.nodeCount || sub.nodeCount }}
              </span>
            </div>

            <div class="sub-url-box mono" :title="sub.url">
              {{ sub.url }}
            </div>

            <!-- Subscription-Userinfo Traffic & Expiry -->
            <div v-if="subMetas[sub.tag]" class="sub-meta-box">
              <div v-if="subMetas[sub.tag].error" class="sub-meta-err">
                ⚠️ {{ subMetas[sub.tag].error }}
              </div>
              <template v-else>
                <div v-if="subMetas[sub.tag].totalBytes > 0" class="sub-usage-wrap">
                  <div class="sub-usage-row">
                    <span>{{ t('nodes.subs_used', { used: formatTrafficGB((subMetas[sub.tag].uploadBytes || 0) + (subMetas[sub.tag].downloadBytes || 0)), total: formatTrafficGB(subMetas[sub.tag].totalBytes) }) }}</span>
                    <strong>{{ getSubUsagePercent(subMetas[sub.tag]) }}%</strong>
                  </div>
                  <div class="sub-progress-bg">
                    <div
                      class="sub-progress-fill"
                      :style="{ width: getSubUsagePercent(subMetas[sub.tag]) + '%' }"
                      :class="{ warn: getSubUsagePercent(subMetas[sub.tag]) >= 85 }"
                    ></div>
                  </div>
                </div>
                <div class="sub-meta-footer">
                  <span>{{ t('nodes.subs_expire', { date: formatExpireDate(subMetas[sub.tag].expireUnix) }) }}</span>
                  <span>{{ t('nodes.subs_updated', { time: subMetas[sub.tag].lastUpdated || '-' }) }}</span>
                </div>
              </template>
            </div>

            <div class="sub-actions" style="display: flex; justify-content: space-between; align-items: center;">
              <span class="sub-hint">{{ t('nodes.sub.ready_hint') }}</span>
              <button
                class="ui-btn sm"
                :disabled="refreshingSub === sub.tag"
                @click="refreshSubscriptions(sub.tag)"
              >
                <RefreshCw :size="12" :class="{ spin: refreshingSub === sub.tag }" />
                <span>{{ refreshingSub === sub.tag ? t('nodes.subs_refreshing') : t('nodes.subs_refresh_single') }}</span>
              </button>
            </div>
          </div>
        </div>
      </section>
    </main>

    <!-- ================= AI / Streaming Unlock Check Modal ================= -->
    <div v-if="showUnlockModal" class="modal-backdrop" @click.self="showUnlockModal = false">
      <div class="simulator-modal unlock-modal">
        <div class="modal-header">
          <div class="modal-title">
            <Sparkles :size="18" class="sim-icon" />
            <h3>{{ t('nodes.unlock_modal_title') }}</h3>
          </div>
          <div class="unlock-head-actions">
            <button class="ui-btn sm primary" :disabled="unlockLoading" @click="runUnlockCheck">
              <RefreshCw :size="12" :class="{ spin: unlockLoading }" />
              <span>{{ unlockLoading ? t('nodes.unlock_probing') : t('nodes.unlock_recheck') }}</span>
            </button>
            <button class="close-btn" @click="showUnlockModal = false">
              <X :size="18" />
            </button>
          </div>
        </div>

        <div class="modal-body">
          <div v-if="unlockLoading && !unlockResult" class="unlock-loading">
            <RefreshCw :size="20" class="spin" />
            <span>{{ t('nodes.unlock_probing') }}</span>
          </div>

          <template v-else-if="unlockResult">
            <div class="unlock-egress-bar">
              <div>
                <span class="t-muted">{{ t('nodes.unlock_egress_ip') }}: </span>
                <strong class="mono">{{ unlockResult.egressIp || '—' }}</strong>
                <span v-if="unlockResult.country" class="t-muted"> · {{ unlockResult.country }}</span>
                <span v-if="unlockResult.isp" class="t-muted"> ({{ unlockResult.isp }})</span>
              </div>
              <span class="t-caption mono">{{ unlockResult.checkedAt }}</span>
            </div>

            <div class="unlock-grid">
              <div v-for="item in unlockResult.items" :key="item.service" class="unlock-item-card">
                <div class="unlock-item-top">
                  <strong class="unlock-svc-name">{{ item.name }}</strong>
                  <span class="ui-badge" :class="unlockStatusClass(item.status)">
                    {{ unlockStatusLabel(item.status) }}
                  </span>
                </div>
                <div class="unlock-item-meta mono">
                  <span v-if="item.region" class="unlock-region-pill">{{ item.region }}</span>
                  <span class="t-caption">{{ item.latencyMs > 0 ? `${item.latencyMs} ms` : '-' }}</span>
                  <span v-if="item.detail" class="t-caption truncate" :title="item.detail">{{ item.detail }}</span>
                </div>
              </div>
            </div>

            <p class="unlock-note t-caption t-muted">{{ t('nodes.unlock_honest_note') }}</p>
          </template>
        </div>
      </div>
    </div>

    <!-- ================= Routing Simulator Modal ================= -->
    <div v-if="showSimulator" class="modal-backdrop" @click.self="showSimulator = false">
      <div class="simulator-modal">
        <div class="modal-header">
          <div class="modal-title">
            <Compass :size="18" class="sim-icon" />
            <h3>{{ diagMode === 'simple' ? t('nodes.diag.title') : t('nodes.sim.title') }}</h3>
          </div>
          <div class="diag-mode-tabs">
            <button
              class="diag-tab-btn"
              :class="{ active: diagMode === 'simple' }"
              @click="diagMode = 'simple'"
            >
              {{ t('nodes.diag.mode_simple') }}
            </button>
            <button
              class="diag-tab-btn"
              :class="{ active: diagMode === 'advanced' }"
              @click="diagMode = 'advanced'"
            >
              {{ t('nodes.diag.mode_advanced') }}
            </button>
          </div>
          <button class="close-btn" @click="showSimulator = false">
            <X :size="18" />
          </button>
        </div>

        <div class="modal-body">
          <!-- Presets -->
          <div class="presets-row">
            <span class="preset-label">{{ t('nodes.sim.presets') }}:</span>
            <button
              class="preset-btn"
              @click="applyPreset('www.google.com', '142.250.190.46', t('nodes.sim_preset_google'))"
            >
              Google
            </button>
            <button
              class="preset-btn"
              @click="applyPreset('github.com', '140.82.112.4', t('nodes.sim_preset_github'))"
            >
              GitHub
            </button>
            <button
              class="preset-btn"
              @click="applyPreset('netflix.com', '198.51.100.80', t('nodes.sim_preset_netflix'))"
            >
              Netflix
            </button>
            <button
              class="preset-btn"
              @click="applyPreset('chatgpt.com', '104.18.2.161', t('nodes.sim_preset_chatgpt'))"
            >
              OpenAI
            </button>
            <button
              class="preset-btn"
              @click="applyPreset('router.local', '192.168.1.1', t('nodes.sim_preset_lan'))"
            >
              192.168.1.1
            </button>
            <button
              class="preset-btn"
              @click="applyPreset('baidu.com', '110.242.68.66', t('nodes.sim_preset_baidu'))"
            >
              Baidu (.cn)
            </button>
          </div>

          <!-- Mode 1: All-in-One 3-in-1 Domain Diagnostics -->
          <template v-if="diagMode === 'simple'">
            <div class="diag-input-bar">
              <div class="form-field" style="flex: 1;">
                <label>{{ t('nodes.diag.input_label') }}</label>
                <input
                  v-model="diagTarget"
                  type="text"
                  :placeholder="t('nodes.diag.input_ph')"
                  class="sim-input mono"
                  @keydown.enter="runDomainDiagnostics"
                />
              </div>
              <button
                class="btn-run-sim"
                style="align-self: flex-end;"
                :disabled="diagLoading"
                @click="runDomainDiagnostics"
              >
                <Play :size="14" :class="{ spin: diagLoading }" />
                <span>{{ diagLoading ? t('nodes.diag.running') : t('nodes.diag.run') }}</span>
              </button>
            </div>

            <div v-if="diagResult" class="diag-sections">
              <!-- 1. Routing Match -->
              <div class="diag-sec-card">
                <div class="diag-sec-title">{{ t('nodes.diag.sec_route') }}</div>
                <div class="summary-top">
                  <div class="res-target-badge" :class="diagResult.route.targetType">
                    <span class="label">{{ t('nodes.sim.target') }}:</span>
                    <strong>{{ diagResult.route.target }}</strong>
                    <span class="type-tag">({{ diagResult.route.targetType }})</span>
                  </div>
                  <div class="hit-rule-box">
                    <span class="lbl">{{ t('nodes.sim.rule') }}:</span>
                    <code class="rule-code">{{ diagResult.route.matchedRule }}</code>
                  </div>
                </div>
                <div v-if="diagResult.route.selectedNode" class="result-node-card" style="margin-top: 8px;">
                  <span class="sel-tag">🚀 {{ t('nodes.sim.node') }}:</span>
                  <div class="node-chip">
                    <span class="flag">{{ diagResult.route.selectedNode.flag }}</span>
                    <strong>{{ diagResult.route.selectedNode.name }}</strong>
                    <span class="proto-tag">{{ diagResult.route.selectedNode.protocol }}</span>
                    <span class="latency-tag mono">{{ diagResult.route.selectedNode.latency }} ms</span>
                  </div>
                </div>
              </div>

              <!-- 2. Live DNS Resolution -->
              <div class="diag-sec-card">
                <div class="diag-sec-title">
                  {{ t('nodes.diag.sec_dns') }}
                  <span class="diag-meta mono">{{ diagResult.dns.latencyMs }} ms</span>
                </div>
                <div v-if="diagResult.dns.error" class="diag-err-line">{{ diagResult.dns.error }}</div>
                <div v-else-if="diagResult.dns.ips && diagResult.dns.ips.length > 0" class="dns-ip-chips">
                  <span v-for="ip in diagResult.dns.ips" :key="ip.ip" class="dns-ip-chip mono">
                    <span>{{ ip.flag }}</span>
                    <strong>{{ ip.ip }}</strong>
                    <span class="dns-ver">{{ ip.version }}</span>
                    <span class="dns-cc">{{ localizeCountry(ip.country) }}</span>
                  </span>
                </div>
                <div v-else class="diag-muted">{{ t('nodes.diag.dns_empty') }}</div>
              </div>

              <!-- 3. Real HTTP/TLS Reachability -->
              <div class="diag-sec-card">
                <div class="diag-sec-title">
                  {{ t('nodes.diag.sec_http') }}
                  <span class="diag-meta mono">{{ diagResult.http.url }}</span>
                </div>
                <div class="http-probe-row">
                  <span class="http-status-pill" :class="diagResult.http.status">
                    {{ diagResult.http.status === 'ok' ? `HTTP ${diagResult.http.httpCode} · ${diagResult.http.latencyMs} ms` : (diagResult.http.diagnosis || diagResult.http.message) }}
                  </span>
                  <span class="diag-muted" v-if="diagResult.http.status === 'ok'">{{ diagResult.http.message }}</span>
                </div>
              </div>

              <!-- Quick Action Bar -->
              <div class="diag-quick-bar">
                <span class="diag-muted">{{ t('nodes.diag.quick_actions') }} <strong class="mono">{{ diagResult.host }}</strong></span>
                <div class="diag-quick-btns">
                  <button class="dq-btn direct" :disabled="diagQuickBusy" @click="addDiagQuickRule('direct')">{{ t('logs.quick_direct') }}</button>
                  <button class="dq-btn proxy" :disabled="diagQuickBusy" @click="addDiagQuickRule('proxy')">{{ t('logs.quick_proxy') }}</button>
                  <button class="dq-btn block" :disabled="diagQuickBusy" @click="addDiagQuickRule('block')">{{ t('logs.quick_block') }}</button>
                </div>
              </div>
            </div>
          </template>

          <!-- Mode 2: Advanced Routing Simulator -->
          <template v-else>
          <!-- Input Form -->
          <div class="sim-form-grid">
            <div class="form-field">
              <label>{{ t('nodes.sim.domain') }}</label>
              <input
                v-model="simDomain"
                type="text"
                placeholder="www.google.com"
                class="sim-input"
              />
            </div>

            <div class="form-field">
              <label>{{ t('nodes.sim.ip') }}</label>
              <input
                v-model="simIP"
                type="text"
                placeholder="142.250.190.46"
                class="sim-input mono"
              />
            </div>

            <div class="form-field">
              <label>{{ t('nodes.sim.port') }}</label>
              <input
                v-model="simPort"
                type="text"
                placeholder="443"
                class="sim-input mono"
              />
            </div>

            <div class="form-field">
              <label>{{ t('nodes.sim.proto') }}</label>
              <select v-model="simProto" class="sim-input">
                <option value="tcp">TCP</option>
                <option value="udp">UDP</option>
              </select>
            </div>
          </div>

          <div class="sim-action-row">
            <button
              class="btn-run-sim"
              :disabled="simLoading"
              @click="runRoutingSimulator"
            >
              <Play :size="14" :class="{ spin: simLoading }" />
              <span>{{ simLoading ? t('nodes.sim.running') : t('nodes.sim.run') }}</span>
            </button>
          </div>

          <!-- Trace Result -->
          <div v-if="simResult" class="sim-result-box">
            <div class="result-summary-card">
              <div class="summary-top">
                <div class="res-target-badge" :class="simResult.targetType">
                  <span class="label">{{ t('nodes.sim.target') }}:</span>
                  <strong>{{ simResult.target }}</strong>
                  <span class="type-tag">({{ simResult.targetType }})</span>
                </div>

                <div class="hit-rule-box">
                  <span class="lbl">{{ t('nodes.sim.rule') }}:</span>
                  <code class="rule-code">{{ simResult.matchedRule }}</code>
                </div>
              </div>

              <!-- Selected Node Card if Group -->
              <div v-if="simResult.selectedNode" class="result-node-card">
                <span class="sel-tag">🚀 {{ t('nodes.sim.node') }}:</span>
                <div class="node-chip">
                  <span class="flag">{{ simResult.selectedNode.flag }}</span>
                  <strong>{{ simResult.selectedNode.name }}</strong>
                  <span class="proto-tag">{{ simResult.selectedNode.protocol }}</span>
                  <span class="latency-tag mono">{{ simResult.selectedNode.latency }} ms</span>
                  <span class="country-text">{{ localizeCountry(simResult.selectedNode.country) }}</span>
                </div>
              </div>
            </div>

            <!-- Trace Execution Steps -->
            <div class="trace-steps-container">
              <div class="trace-header">{{ t('nodes.sim.log') }}:</div>
              <div class="trace-console mono">
                <div
                  v-for="(step, idx) in simResult.traceSteps"
                  :key="idx"
                  class="step-line"
                  :class="{
                    hit: step.includes('命中！') || step.includes('出口路由选路') || step.includes('Hit!') || step.includes('Route selection'),
                    header: step.includes('=== 🚀')
                  }"
                >
                  {{ step }}
                </div>
              </div>
            </div>
          </div>
          </template>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.nodes-view { height: 100%; box-sizing: border-box; display: flex; flex-direction: column; background: var(--bg-canvas); color: var(--text-2); overflow-y: auto; padding: var(--sp-3) var(--sp-4) var(--sp-6); gap: var(--sp-3); }
.nodes-view > * { flex-shrink: 0; }
.nodes-view::after { content: ""; display: block; height: 8px; flex-shrink: 0; }

.view-header { display: flex; align-items: center; justify-content: space-between; gap: var(--sp-3); min-height: var(--topbar-h); padding-bottom: var(--sp-3); border-bottom: 1px solid var(--border); flex-wrap: wrap; }
.title-row, .header-actions { display: flex; align-items: center; gap: var(--sp-2); flex-wrap: wrap; }
.title-row h2 { margin: 0; font-size: var(--fs-lg); line-height: var(--lh-lg); font-weight: var(--fw-semibold); color: var(--text-1); }
.profile-badge { display: inline-flex; align-items: center; gap: 5px; height: 18px; background: var(--neutral-soft); padding: 0 6px; border-radius: var(--radius-sm); font-size: var(--fs-xs); color: var(--text-2); font-family: var(--font-mono); }
.live-dot { color: var(--ok); }
.subtitle { margin: 2px 0 0; font-size: var(--fs-sm); color: var(--text-3); }
.action-btn { height: var(--ctrl-h); display: inline-flex; align-items: center; gap: 6px; padding: 0 10px; border-radius: var(--radius-md); font-size: var(--fs-md); font-weight: var(--fw-medium); cursor: pointer; white-space: nowrap; border: 1px solid var(--border); background: var(--bg-panel); color: var(--text-1); }
.action-btn:hover { background: var(--bg-hover); border-color: var(--border-strong); }
.action-btn.primary { background: var(--accent); border-color: var(--accent); color: var(--text-on-accent); }
.action-btn.primary:hover:not(:disabled) { background: var(--accent-hover); border-color: var(--accent-hover); }
.action-btn.icon-only { width: var(--ctrl-h); padding: 0; justify-content: center; color: var(--text-3); }

.stat-bar { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); background: var(--bg-panel); border: 1px solid var(--border); border-radius: var(--radius-lg); }
.stat-card { padding: 10px var(--sp-3); display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.stat-card + .stat-card { border-left: 1px solid var(--border); }
.stat-label { display: flex; align-items: center; gap: 5px; font-size: var(--fs-xs); color: var(--text-3); }
.stat-val { font-size: var(--fs-xl); line-height: var(--lh-xl); font-weight: var(--fw-semibold); color: var(--text-1); font-variant-numeric: tabular-nums; display: flex; align-items: baseline; gap: var(--sp-2); }
.stat-sub { font-size: var(--fs-xs); font-weight: var(--fw-regular); color: var(--text-3); }

.view-tabs { display: flex; gap: var(--sp-4); border-bottom: 1px solid var(--border); overflow-x: auto; }
.tab-btn { display: inline-flex; align-items: center; gap: 6px; height: 36px; padding: 0; background: transparent; border: none; border-bottom: 2px solid transparent; color: var(--text-3); font-size: var(--fs-md); font-weight: var(--fw-medium); cursor: pointer; white-space: nowrap; }
.tab-btn:hover, .tab-btn.active { color: var(--text-1); }
.tab-btn.active { border-bottom-color: var(--accent); }
.pill-count { font-size: var(--fs-xs); background: var(--bg-inset); padding: 1px 6px; border-radius: 999px; color: var(--text-3); }
.view-body { flex: 1; }

.filter-toolbar { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; margin-bottom: var(--sp-3); gap: var(--sp-3); }
.search-box { position: relative; flex: 1 1 240px; min-width: 220px; max-width: 420px; }
.search-icon { position: absolute; left: 10px; top: 50%; transform: translateY(-50%); color: var(--text-3); }
.search-input { width: 100%; padding: 6px 30px 6px 32px; background: var(--bg-panel); border: 1px solid var(--border); border-radius: var(--radius-md); font-size: var(--fs-sm); color: var(--text-1); outline: none; box-sizing: border-box; }
.search-input:focus { border-color: var(--accent); }
.clear-btn { position: absolute; right: 8px; top: 50%; transform: translateY(-50%); background: none; border: none; color: var(--text-3); cursor: pointer; }
.filter-group { display: flex; align-items: center; flex-wrap: wrap; gap: var(--sp-3); }
.select-wrap { display: flex; align-items: center; gap: 6px; font-size: var(--fs-sm); color: var(--text-3); white-space: nowrap; }
.toolbar-select { background: var(--bg-panel); border: 1px solid var(--border); border-radius: var(--radius-md); color: var(--text-1); padding: 5px 8px; font-size: var(--fs-sm); outline: none; cursor: pointer; }

.table-card { background: var(--bg-panel); border: 1px solid var(--border); border-radius: var(--radius-lg); overflow-x: auto; -webkit-overflow-scrolling: touch; }
.nodes-table { width: 100%; border-collapse: collapse; font-size: var(--fs-sm); }
.nodes-table th { text-align: left; padding: 9px 12px; background: var(--bg-inset); color: var(--text-3); border-bottom: 1px solid var(--border); font-size: var(--fs-xs); font-weight: var(--fw-medium); white-space: nowrap; }
.nodes-table td { padding: 9px 12px; border-bottom: 1px solid var(--border); color: var(--text-1); vertical-align: middle; }
.row-active { background: var(--accent-soft); }
.active-pill, .unreachable-pill, .standby-pill, .sub-status-pill, .e2e-badge, .chain-badge { display: inline-flex; align-items: center; gap: 4px; padding: 2px 8px; border-radius: 999px; font-size: var(--fs-xs); font-weight: var(--fw-semibold); white-space: nowrap; flex-shrink: 0; }
.active-pill, .sub-status-pill, .e2e-badge.ok { background: var(--ok-soft); color: var(--ok); }
.standby-pill { color: var(--text-3); font-weight: var(--fw-medium); padding: 2px 6px; }
.unreachable-pill, .e2e-badge.error { background: var(--err-soft); color: var(--err); }
.e2e-badge.degraded { background: var(--warn-soft); color: var(--warn); }
.chain-badge { margin-left: 6px; background: var(--accent-soft); color: var(--accent); }
.country-cell { white-space: nowrap; }
.country-cell-inner { display: inline-flex; align-items: center; gap: 6px; }
.flag-icon { font-size: var(--fs-md); flex-shrink: 0; }
.name-cell-inner { display: flex; flex-direction: column; gap: 2px; }
.node-title { font-weight: var(--fw-semibold); color: var(--text-1); word-break: break-word; line-height: 1.4; }
.node-key { font-size: var(--fs-xs); color: var(--text-3); word-break: break-word; }
.proto-badge.ss { color: var(--warn); }
.addr-box { color: var(--text-2); font-size: var(--fs-sm); white-space: nowrap; }
.port-tag { color: var(--text-1); }
.latency-box { display: flex; align-items: center; gap: 8px; white-space: nowrap; }
.latency-bar { height: 4px; border-radius: 2px; min-width: 12px; }
.latency-bar.fast { background: var(--ok); }
.latency-bar.medium { background: var(--warn); }
.latency-bar.slow { background: var(--err); }
.latency-val { font-size: var(--fs-xs); font-weight: var(--fw-semibold); white-space: nowrap; }
.latency-val.fast, .cand-lat.fast, .latency-tag { color: var(--ok); }
.latency-val.medium, .cand-lat.slow { color: var(--warn); }
.latency-val.slow, .cand-lat.dead { color: var(--err); }
.btn-ping { display: inline-flex; align-items: center; gap: 4px; background: var(--bg-inset); border: 1px solid var(--border); color: var(--accent); padding: 4px 8px; border-radius: var(--radius-sm); font-size: var(--fs-xs); cursor: pointer; white-space: nowrap; }
.btn-ping:hover:not(:disabled) { background: var(--bg-hover); }
.empty-row { text-align: center; padding: 30px; color: var(--text-3); }

.groups-action-banner { display: flex; align-items: center; justify-content: space-between; padding: 12px var(--sp-4); background: var(--bg-panel); border: 1px solid var(--border); border-radius: var(--radius-lg); margin-bottom: var(--sp-4); gap: var(--sp-3); flex-wrap: wrap; }
.banner-text h4 { margin: 0; font-size: var(--fs-lg); font-weight: var(--fw-semibold); color: var(--text-1); }
.banner-text .subtext { font-size: var(--fs-xs); color: var(--text-3); }
.groups-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(380px, 1fr)); gap: var(--sp-4); }
.subs-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(360px, 1fr)); gap: var(--sp-4); }
.group-card, .sub-card { background: var(--bg-panel); border: 1px solid var(--border); border-radius: var(--radius-lg); padding: var(--sp-4); display: flex; flex-direction: column; gap: var(--sp-3); min-width: 0; }
.group-header, .sub-header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 12px; }
.group-title-wrap, .sub-tag-box { display: flex; align-items: center; gap: 8px; flex: 1 1 auto; min-width: 0; }
.group-icon, .sim-icon { color: var(--accent); flex-shrink: 0; }
.sub-icon { color: var(--ok); }
.group-name, .sub-tag { margin: 0; font-size: var(--fs-lg); font-weight: var(--fw-semibold); color: var(--text-1); word-break: break-word; }
.group-header-pills { display: inline-flex; align-items: center; flex-wrap: wrap; gap: 8px; flex-shrink: 0; }
.group-selected-box, .sub-url-box { background: var(--bg-inset); border: 1px solid var(--border); border-radius: var(--radius-md); padding: 10px 12px; min-width: 0; }
.sub-url-box { font-size: var(--fs-sm); color: var(--accent); word-break: break-all; line-height: 1.45; }
.box-label, .filter-title, .sub-actions, .preset-label, .sel-tag, .country-text, .trace-header, .diag-muted, .no-node-text { font-size: var(--fs-xs); color: var(--text-3); }
.box-label, .filter-title { margin-bottom: 6px; }
.selected-node-item { display: flex; align-items: center; justify-content: space-between; gap: 10px; min-width: 0; }
.sel-info { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 8px; font-size: var(--fs-md); flex: 1; min-width: 0; }
.sel-node-name, .cand-name { word-break: break-word; line-height: 1.35; }
.sel-latency { flex-shrink: 0; white-space: nowrap; }
.group-filters-section { min-width: 0; }
.filter-chips { display: flex; flex-wrap: wrap; gap: 6px; min-width: 0; }
.group-footer { border-top: 1px solid var(--border); padding-top: 10px; font-size: var(--fs-sm); color: var(--text-3); display: flex; flex-direction: column; gap: 4px; }
.node-keys-preview { font-size: var(--fs-sm); color: var(--text-3); word-break: break-word; line-height: 1.45; }
.sub-meta-box { padding: 10px 12px; border-radius: var(--radius-md); background: var(--bg-inset); border: 1px solid var(--border); font-size: var(--fs-sm); }
.sub-meta-err { color: var(--warn); font-size: var(--fs-sm); }
.sub-usage-row, .sub-meta-footer { display: flex; justify-content: space-between; gap: 8px; }
.sub-usage-row { margin-bottom: 6px; color: var(--text-1); }
.sub-meta-footer { color: var(--text-3); font-size: var(--fs-xs); }
.sub-progress-bg { width: 100%; height: 6px; border-radius: 999px; background: var(--neutral-soft); overflow: hidden; margin-bottom: 8px; }
.sub-progress-fill { height: 100%; background: var(--accent); border-radius: 999px; transition: width 0.3s ease; }
.sub-progress-fill.warn { background: var(--err); }

.policy-select { width: auto; min-width: 96px; max-width: 155px; padding: 4px 8px; border-radius: var(--radius-md); font-size: var(--fs-sm); font-weight: var(--fw-semibold); border: 1px solid color-mix(in srgb, var(--accent) 35%, transparent); background: var(--accent-soft); color: var(--accent); cursor: pointer; }
.policy-select:disabled { opacity: 0.6; cursor: wait; }
.group-candidates-box { margin-top: 2px; }
.candidate-chips { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; max-height: 180px; overflow-y: auto; }
.cand-chip { display: inline-flex; align-items: center; gap: 5px; max-width: 100%; padding: 4px 9px; border-radius: var(--radius-md); border: 1px solid var(--border); background: var(--bg-canvas); color: var(--text-1); font-size: var(--fs-sm); cursor: pointer; }
.cand-chip:hover:not(:disabled) { border-color: var(--accent); background: var(--accent-soft); }
.cand-chip.selected { border-color: color-mix(in srgb, var(--ok) 55%, transparent); background: var(--ok-soft); }
.cand-chip.pinned { border-color: var(--warn); background: var(--warn-soft); }
.cand-lat { font-size: var(--fs-xs); opacity: 0.85; white-space: nowrap; flex-shrink: 0; }
.switching-tag { margin-left: 8px; font-size: var(--fs-xs); color: var(--accent); }

.simulator-modal { width: 760px; max-width: 95%; max-height: 85vh; background: var(--bg-panel); border: 1px solid var(--border); border-radius: var(--radius-lg); display: flex; flex-direction: column; box-shadow: var(--shadow-pop); color: var(--text-1); overflow: hidden; }
.modal-title { display: flex; align-items: center; gap: 8px; }
.modal-title h3 { margin: 0; font-size: var(--fs-lg); color: var(--text-1); }
.simulator-modal .modal-body { display: flex; flex-direction: column; gap: 14px; }
.presets-row, .dns-ip-chips, .http-probe-row, .diag-quick-btns { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; }
.preset-btn { background: var(--bg-inset); border: 1px solid var(--border); color: var(--text-3); font-size: var(--fs-xs); padding: 3px 8px; border-radius: var(--radius-sm); cursor: pointer; }
.preset-btn:hover { background: var(--bg-hover); color: var(--text-1); }
.sim-form-grid { display: grid; grid-template-columns: repeat(2, 1fr); gap: var(--sp-3); background: var(--bg-inset); padding: 12px; border-radius: var(--radius-md); border: 1px solid var(--border); }
.form-field { display: flex; flex-direction: column; gap: 4px; }
.form-field label { font-size: var(--fs-xs); color: var(--text-3); }
.sim-input { background: var(--bg-panel); border: 1px solid var(--border); color: var(--text-1); border-radius: var(--radius-md); padding: 6px 10px; font-size: var(--fs-sm); outline: none; }
.sim-input:focus { border-color: var(--accent); }
.sim-action-row { display: flex; justify-content: flex-end; }
.btn-run-sim { display: inline-flex; align-items: center; gap: 6px; background: var(--accent); color: var(--text-on-accent); border: none; padding: 7px 14px; border-radius: var(--radius-md); font-size: var(--fs-sm); font-weight: var(--fw-medium); cursor: pointer; }
.sim-result-box, .diag-sections, .trace-steps-container { display: flex; flex-direction: column; gap: 10px; }
.result-summary-card, .diag-sec-card { background: var(--bg-inset); border: 1px solid var(--border); border-radius: var(--radius-lg); padding: 12px 14px; display: flex; flex-direction: column; gap: 8px; }
.summary-top, .diag-sec-title, .diag-quick-bar { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; }
.diag-sec-title { font-size: var(--fs-sm); font-weight: var(--fw-semibold); color: var(--text-1); }
.diag-meta { font-size: var(--fs-xs); font-weight: var(--fw-medium); color: var(--text-3); }
.res-target-badge, .http-status-pill { display: inline-flex; align-items: center; gap: 6px; padding: 4px 10px; border-radius: var(--radius-md); font-size: var(--fs-sm); font-weight: var(--fw-semibold); }
.res-target-badge.direct, .http-status-pill.ok { background: var(--ok-soft); color: var(--ok); }
.res-target-badge.block, .http-status-pill.error { background: var(--err-soft); color: var(--err); }
.res-target-badge.group { background: var(--accent-soft); color: var(--accent); }
.hit-rule-box, .node-chip { display: flex; align-items: center; gap: 6px; font-size: var(--fs-sm); }
.rule-code { background: var(--bg-panel); padding: 2px 8px; border-radius: var(--radius-sm); color: var(--warn); }
.result-node-card { border-top: 1px solid var(--border); padding-top: 8px; display: flex; align-items: center; gap: 10px; }
.proto-tag, .dns-ver { font-size: var(--fs-xs); font-family: var(--font-mono); background: var(--accent-soft); padding: 1px 5px; border-radius: var(--radius-sm); color: var(--accent); }
.trace-console { background: var(--bg-code); border: 1px solid var(--border); border-radius: var(--radius-md); padding: 10px 12px; font-size: var(--fs-xs); color: var(--text-3); max-height: 220px; overflow-y: auto; line-height: 1.6; }
.step-line.hit { color: var(--ok); font-weight: var(--fw-semibold); }
.step-line.header { color: var(--accent); font-weight: var(--fw-semibold); }
.diag-mode-tabs { display: inline-flex; background: var(--bg-canvas); border: 1px solid var(--border); border-radius: var(--radius-md); padding: 2px; gap: 2px; }
.diag-tab-btn { padding: 4px 10px; border: none; border-radius: var(--radius-sm); background: transparent; color: var(--text-3); font-size: var(--fs-sm); font-weight: var(--fw-semibold); cursor: pointer; white-space: nowrap; }
.diag-tab-btn.active { background: var(--accent); color: var(--text-on-accent); }
.diag-input-bar { display: flex; gap: 10px; align-items: flex-end; margin-bottom: var(--sp-3); }
.dns-ip-chip { display: inline-flex; align-items: center; gap: 6px; padding: 4px 8px; border-radius: var(--radius-md); background: var(--bg-panel); border: 1px solid var(--border); font-size: var(--fs-sm); }
.dns-cc { font-size: var(--fs-xs); color: var(--text-3); }
.diag-err-line { font-size: var(--fs-sm); color: var(--err); }
.diag-quick-bar { padding: 10px 12px; border-radius: var(--radius-lg); background: var(--accent-soft); border: 1px solid color-mix(in srgb, var(--accent) 20%, transparent); }
.dq-btn { padding: 4px 10px; border-radius: var(--radius-md); font-size: var(--fs-sm); font-weight: var(--fw-semibold); border: 1px solid transparent; cursor: pointer; }
.dq-btn.direct { background: var(--ok-soft); color: var(--ok); }
.dq-btn.proxy { background: var(--accent-soft); color: var(--accent); }
.dq-btn.block { background: var(--err-soft); color: var(--err); }

/* Track 5: Subscription Fetch Policy Card */
.sub-policy-card {
  background: var(--bg-surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  padding: 14px 16px;
  margin-bottom: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.sub-policy-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
}
.sub-policy-title {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--text-1);
}
.sub-policy-title h4 {
  margin: 0;
  font-size: var(--fs-md);
  font-weight: var(--fw-semibold);
}
.sub-policy-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.sub-policy-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 12px;
}
.ua-input-row, .auto-refresh-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.ua-chip {
  height: var(--ctrl-h-sm);
  padding: 0 8px;
  border-radius: var(--r-sm);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  color: var(--text-2);
  font-size: var(--fs-xs);
  cursor: pointer;
  white-space: nowrap;
}
.ua-chip:hover {
  border-color: var(--accent);
  color: var(--accent);
}
.toggle-inline {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--fs-sm);
  color: var(--text-1);
  white-space: nowrap;
  cursor: pointer;
}
.interval-sel {
  flex: 1;
  min-width: 110px;
}
.sub-policy-status {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-top: 8px;
  border-top: 1px solid var(--border);
}

/* Track 6: Unlock Probe Modal */
.unlock-modal {
  max-width: 640px;
}
.unlock-head-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.unlock-loading {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 36px 16px;
  color: var(--text-2);
}
.unlock-egress-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding: 10px 12px;
  background: var(--bg-inset);
  border: 1px solid var(--border);
  border-radius: var(--r-md);
  margin-bottom: 12px;
  font-size: var(--fs-sm);
}
.unlock-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 10px;
}
.unlock-item-card {
  padding: 12px;
  background: var(--bg-inset);
  border: 1px solid var(--border);
  border-radius: var(--r-md);
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.unlock-item-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.unlock-svc-name {
  font-size: var(--fs-md);
  color: var(--text-1);
}
.unlock-item-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.unlock-region-pill {
  padding: 1px 6px;
  border-radius: var(--r-xs);
  background: var(--accent-soft);
  color: var(--accent);
  font-size: var(--fs-xs);
}
.unlock-note {
  margin: 12px 0 0 0;
  line-height: 1.5;
}

@media (max-width: 768px) {
  .nodes-view { padding: var(--sp-3); }
  .stat-bar { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .stat-card:nth-child(odd) { border-left: none; }
  .stat-card:nth-child(even) { border-left: 1px solid var(--border); }
  .stat-card:nth-child(n + 3) { border-top: 1px solid var(--border); }
  .stat-val { flex-wrap: wrap; gap: 2px 6px; }
  .stat-sub { white-space: normal; word-break: break-word; }
  .search-box { flex: 1 1 100%; min-width: 0; max-width: 100%; }
  .filter-group { width: 100%; gap: 8px; }
  .select-wrap { flex: 1 1 calc(50% - 4px); min-width: 130px; }
  .toolbar-select { flex: 1; min-width: 0; }
  .nodes-table { min-width: 680px; }
}
@media (max-width: 480px) {
  .groups-grid, .subs-grid { grid-template-columns: 1fr; }
}
</style>
