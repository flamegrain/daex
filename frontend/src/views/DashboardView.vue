<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import {
  Globe2,
  Zap,
  RefreshCw,
  Wand2,
  AlertTriangle,
  ShieldCheck,
  Plus,
  X,
  Monitor
} from 'lucide-vue-next'
import TrafficSpeedChart from '../components/TrafficSpeedChart.vue'
import LatencyHistoryChart from '../components/LatencyHistoryChart.vue'
import DevicePolicyDrawer from '../components/DevicePolicyDrawer.vue'
import { t } from '../composables/useSettings'
import { localizeCountry } from '../utils/i18nFormat'
import { useVisibilityPolling } from '../composables/useVisibilityPolling'
import { toast, askConfirm } from '../composables/useToast'
import { apiFetch, fetchJsonCached, getCachedJson, setCachedJson, invalidateApiCache } from '../utils/apiClient'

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
}

interface ConnectivityItem {
  id: string
  name: string
  category: string
  url: string
  expectedOut: string
  custom?: boolean
  matchedGroup?: string
  diagnosis?: string
  status: 'ok' | 'error' | 'pending'
  latency: number
  httpCode: number
  message: string
  lastTested?: string
}

interface EgressIPInfo {
  ip: string
  country: string
  flag: string
  source: string
  latency: number
  error?: string
}

interface EgressCheckData {
  proxy: EgressIPInfo
  direct: EgressIPInfo
  checkedAt: string
}

const dashboardData = ref<any>(getCachedJson<any>('/api/dashboard', 30_000))
const history24hData = ref<any[]>(dashboardData.value?.history24h || [])
const loading = ref(!dashboardData.value)
const connectivityList = ref<ConnectivityItem[]>(
  getCachedJson<{ targets?: ConnectivityItem[] }>('/api/diagnostics/connectivity', 5 * 60_000)?.targets || []
)
const speedWindowSec = ref<60 | 300 | 900 | 86400>(300)
const selectedTrafficNic = ref('auto')

const activeChartHistory = computed(() => {
  if (speedWindowSec.value === 86400) {
    const h24 = history24hData.value.length > 0 ? history24hData.value : dashboardData.value?.history24h
    if (Array.isArray(h24) && h24.length > 0) return h24
  }
  return dashboardData.value?.history || []
})

async function fetchHistory24h() {
  try {
    const res = await apiFetch('/api/dashboard/history24h')
    if (res.ok) {
      const data = await res.json()
      if (Array.isArray(data.history24h)) {
        history24hData.value = data.history24h
      }
    }
  } catch (_) {
    // non-critical
  }
}

function selectSpeedWindow(sec: 60 | 300 | 900 | 86400) {
  speedWindowSec.value = sec
  if (sec === 86400) {
    void fetchHistory24h()
  }
}

async function handleTrafficNicChange() {
  try {
    const res = await apiFetch('/api/settings/traffic', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ interface: selectedTrafficNic.value })
    })
    if (res.ok) {
      await fetchDashboard()
    }
  } catch (e) {
    console.error('Switch traffic NIC failed:', e)
  }
}

function openDomainDiagnostics(target?: string) {
  window.dispatchEvent(new CustomEvent('daex-open-domain-diag', { detail: target }))
}

interface LanDeviceSummary {
  key?: string
  ip: string
  mac?: string
  iface?: string
  alias?: string
  icon?: string
  online?: boolean
  boundAction?: string
  boundBy?: string
  connCount: number
  activeConns?: number
  totalBytes?: number
  outbounds: Record<string, number>
  recentDomains: string[]
  lastSeen: string
}

// Track 2: 3-state Runtime Routing Mode Switcher (Rule / Global / Direct)
interface RoutingModeState {
  mode: 'rule' | 'global' | 'direct'
  globalGroup: string
  availableGroups: string[]
  hasRuleSnapshot: boolean
}
const routingMode = ref<RoutingModeState>({
  mode: 'rule',
  globalGroup: 'proxy',
  availableGroups: ['proxy'],
  hasRuleSnapshot: false
})
const routingModeBusy = ref(false)

async function fetchRoutingMode() {
  try {
    const res = await apiFetch('/api/routing/mode')
    if (res.ok) {
      const data = await res.json()
      const st = data?.state || data
      if (st && st.mode) {
        routingMode.value = {
          mode: st.mode || 'rule',
          globalGroup: st.proxyGroup || st.globalGroup || 'proxy',
          availableGroups: Array.isArray(st.availableGroups) && st.availableGroups.length > 0
            ? st.availableGroups
            : ['proxy'],
          hasRuleSnapshot: Boolean(st.hasSavedRuleBackup ?? st.hasRuleSnapshot)
        }
      }
    }
  } catch (_) {
    // non-critical
  }
}

async function switchRoutingMode(nextMode: 'rule' | 'global' | 'direct', groupOverride?: string) {
  if (routingModeBusy.value) return
  const targetGroup = groupOverride || routingMode.value.globalGroup || routingMode.value.availableGroups[0] || 'proxy'
  if (nextMode === routingMode.value.mode && (nextMode !== 'global' || targetGroup === routingMode.value.globalGroup)) {
    return
  }
  routingModeBusy.value = true
  try {
    const res = await apiFetch('/api/routing/mode', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode: nextMode, proxyGroup: targetGroup })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      const st = data.state || data
      routingMode.value = {
        mode: st.mode || nextMode,
        globalGroup: st.proxyGroup || st.globalGroup || targetGroup,
        availableGroups: Array.isArray(st.availableGroups) && st.availableGroups.length > 0
          ? st.availableGroups
          : routingMode.value.availableGroups,
        hasRuleSnapshot: Boolean(st.hasSavedRuleBackup ?? st.hasRuleSnapshot)
      }
      window.dispatchEvent(new CustomEvent('daex-routing-mode-changed', { detail: routingMode.value }))
      toast.success(
        nextMode === 'rule'
          ? t('dashboard.mode_switched_rule')
          : nextMode === 'global'
            ? t('dashboard.mode_switched_global', { group: targetGroup })
            : t('dashboard.mode_switched_direct')
      )
      fetchDashboard()
      invalidateApiCache('/api/diagnostics/egress')
      invalidateApiCache('/api/diagnostics/connectivity')
      void checkEgressIP(true)
    } else {
      toast.error(data.error || t('dashboard.mode_switch_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    routingModeBusy.value = false
  }
}

function deviceIconGlyph(icon?: string): string {
  switch (icon) {
    case 'phone': return '📱'
    case 'tv': return '📺'
    case 'server': return '🖥️'
    case 'gamepad': return '🎮'
    case 'iot': return '📡'
    case 'laptop': return '💻'
    default: return ''
  }
}

const lanActivityTab = ref<'devices' | 'domains'>('devices')
const logLanDevices = ref<LanDeviceSummary[]>(getCachedJson<any>('/api/connections/devices', 30_000)?.devices || [])
const policyLanDevices = ref<any[]>(getCachedJson<any>('/api/devices/policies', 30_000)?.devices || [])
const topDomains = ref<{ domain: string; count: number; outbound: string }[]>([])

const lanDevices = computed<LanDeviceSummary[]>(() => {
  const logByKey = new Map<string, LanDeviceSummary>()
  for (const d of logLanDevices.value) {
    if (d.mac) logByKey.set(d.mac.toLowerCase(), d)
    if (d.ip) logByKey.set(d.ip.toLowerCase(), d)
  }

  const seen = new Set<string>()
  const merged: LanDeviceSummary[] = []

  for (const pd of policyLanDevices.value) {
    const key = String(pd.key || pd.mac || pd.ip || '').toLowerCase()
    if (!key || seen.has(key)) continue
    seen.add(key)
    const logMatch = (pd.mac && logByKey.get(String(pd.mac).toLowerCase())) || (pd.ip && logByKey.get(String(pd.ip).toLowerCase()))
    merged.push({
      key: pd.key || pd.mac || pd.ip,
      ip: pd.ip || logMatch?.ip || pd.key || '',
      mac: pd.mac || logMatch?.mac || '',
      iface: pd.iface || logMatch?.iface || '',
      alias: pd.alias || logMatch?.alias || '',
      icon: pd.icon || logMatch?.icon || '',
      online: Boolean(pd.online),
      boundAction: pd.policy || logMatch?.boundAction || 'default',
      connCount: Math.max(Number(pd.conns || 0), Number(logMatch?.connCount || 0)),
      activeConns: Number(pd.activeConns || 0),
      totalBytes: Number(pd.totalBytes || 0),
      outbounds: logMatch?.outbounds || {},
      recentDomains: pd.topDomains || logMatch?.recentDomains || [],
      lastSeen: logMatch?.lastSeen || ''
    })
  }

  for (const ld of logLanDevices.value) {
    const kMac = (ld.mac || '').toLowerCase()
    const kIP = (ld.ip || '').toLowerCase()
    if ((kMac && seen.has(kMac)) || (kIP && seen.has(kIP))) continue
    if (kMac) seen.add(kMac)
    if (kIP) seen.add(kIP)
    merged.push({ ...ld, online: true })
  }

  merged.sort((a, b) => {
    const aAct = (a.totalBytes || 0) > 0 || (a.activeConns || 0) > 0 || a.connCount > 0 ? 1 : 0
    const bAct = (b.totalBytes || 0) > 0 || (b.activeConns || 0) > 0 || b.connCount > 0 ? 1 : 0
    if (aAct !== bAct) return bAct - aAct
    if ((a.totalBytes || 0) !== (b.totalBytes || 0)) return (b.totalBytes || 0) - (a.totalBytes || 0)
    const aConns = (a.activeConns || 0) + a.connCount
    const bConns = (b.activeConns || 0) + b.connCount
    if (aConns !== bConns) return bConns - aConns
    const aPol = a.boundAction && a.boundAction !== 'default' ? 1 : 0
    const bPol = b.boundAction && b.boundAction !== 'default' ? 1 : 0
    if (aPol !== bPol) return bPol - aPol
    if (Boolean(a.online) !== Boolean(b.online)) return a.online ? -1 : 1
    return (a.ip || '').localeCompare(b.ip || '')
  })

  return merged.slice(0, 8)
})

async function fetchLanActivity() {
  try {
    const [devData, connData] = await Promise.all([
      fetchJsonCached<any>('/api/connections/devices', { ttlMs: 10_000 }),
      fetchJsonCached<any>('/api/connections/recent?limit=200', { ttlMs: 10_000 })
    ])
    if (devData?.devices) {
      logLanDevices.value = devData.devices
    }
    const connEvents = Array.isArray(connData?.connections)
      ? connData.connections
      : (Array.isArray(connData?.events) ? connData.events : [])
    if (connEvents.length > 0) {
      const counts = new Map<string, { count: number; outbound: string }>()
      for (const ev of connEvents) {
        const dom = (ev.domain || ev.destination || '').trim()
        if (!dom) continue
        const prev = counts.get(dom)
        if (prev) {
          prev.count++
        } else {
          counts.set(dom, { count: 1, outbound: ev.outbound || 'proxy' })
        }
      }
      topDomains.value = Array.from(counts.entries())
        .map(([domain, info]) => ({ domain, count: info.count, outbound: info.outbound }))
        .sort((a, b) => b.count - a.count)
        .slice(0, 6)
    }
  } catch (_) {
    // non-critical dashboard widget
  }
}

const readyNodesCount = computed(() => {
  const list: NodeItem[] = dashboardData.value?.nodes || []
  return list.filter((n) => n.latency > 0).length
})

const activeNodesCount = computed(() => {
  const list: NodeItem[] = dashboardData.value?.nodes || []
  return list.filter((n) => n.active && n.latency > 0).length
})

const totalTrafficBytes = computed(() => {
  const cur = dashboardData.value?.current
  return (cur?.totalRx || 0) + (cur?.totalTx || 0)
})

const daeVersion = computed(() => {
  const d = dashboardData.value?.dae
  return d?.runningVersion || d?.installedVersion || d?.version?.split(' ')[2] || '—'
})

const isActive = computed(() => dashboardData.value?.dae?.ActiveState === 'active')

const testingTargets = ref<Record<string, boolean>>({})
const testingAll = ref(false)
const emergencyDirectBusy = ref(false)
const emergencyDirectMsg = ref('')

async function triggerEmergencyDirect() {
  if (!(await askConfirm(t('dashboard.emergency_confirm_msg'), t('dashboard.emergency_confirm_title')))) {
    return
  }
  emergencyDirectBusy.value = true
  emergencyDirectMsg.value = ''
  try {
    const res = await apiFetch('/api/config/emergency-direct', { method: 'POST' })
    const data = await res.json()
    if (res.ok && data.ok) {
      emergencyDirectMsg.value = data.message || t('dashboard.emergency_done')
      toast.success(emergencyDirectMsg.value)
      invalidateApiCache('/api/diagnostics/egress')
      invalidateApiCache('/api/diagnostics/connectivity')
      await fetchDashboard()
      void checkEgressIP(true)
    } else {
      toast.error(data.error || t('dashboard.emergency_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    emergencyDirectBusy.value = false
  }
}

const isMock = computed(() => {
  if (dashboardData.value?.isMock !== undefined) {
    return Boolean(dashboardData.value.isMock)
  }
  if (dashboardData.value?.dae?.isMock !== undefined) {
    return Boolean(dashboardData.value.dae.isMock)
  }
  const cfg = dashboardData.value?.dae?.config || ''
  return cfg.toLowerCase().includes('mock')
})

function formatBps(bytesPerSec: number) {
  if (!bytesPerSec || bytesPerSec <= 0) return '0 B/s'
  const k = 1024
  const sizes = ['B/s', 'KB/s', 'MB/s', 'GB/s']
  const i = Math.floor(Math.log(bytesPerSec) / Math.log(k))
  return parseFloat((bytesPerSec / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i]
}

function formatBytes(bytes: number) {
  if (!bytes || bytes <= 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i]
}

async function fetchDashboard(signal?: AbortSignal) {
  try {
    const res = await apiFetch('/api/dashboard?include24h=0', { signal })
    if (res.ok) {
      const data = await res.json()
      dashboardData.value = data
      if (data.trafficInterface) {
        selectedTrafficNic.value = data.trafficInterface
      }
    }
  } catch (e: any) {
    if (e?.name !== 'AbortError') {
      console.error('Fetch dashboard error:', e)
    }
  } finally {
    loading.value = false
  }
}

async function fetchConnectivity(force = false) {
  try {
    const data = await fetchJsonCached<{ targets?: ConnectivityItem[] }>('/api/diagnostics/connectivity', {
      ttlMs: 30_000,
      force
    })
    if (data?.targets && data.targets.length > 0) {
      connectivityList.value = data.targets
    }
  } catch (e) {
    console.error('Fetch connectivity error:', e)
  }
}

async function testTarget(targetId: string) {
  testingTargets.value[targetId] = true
  try {
    const res = await apiFetch('/api/diagnostics/connectivity', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ target: targetId })
    })
    if (res.ok) {
      const data = await res.json()
      if (data.results && data.results.length > 0) {
        const item = data.results[0]
        const idx = connectivityList.value.findIndex((x) => x.id === item.id)
        if (idx >= 0) {
          connectivityList.value[idx] = item
          setCachedJson('/api/diagnostics/connectivity', { targets: connectivityList.value })
        }
      }
    }
  } catch (e) {
    console.error('Test target error:', e)
  } finally {
    testingTargets.value[targetId] = false
  }
}

async function testAllTargets() {
  testingAll.value = true
  connectivityList.value.forEach((x) => {
    testingTargets.value[x.id] = true
  })
  try {
    const res = await apiFetch('/api/diagnostics/connectivity', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ target: 'all' })
    })
    if (res.ok) {
      const data = await res.json()
      if (data.results && data.results.length > 0) {
        connectivityList.value = data.results
        setCachedJson('/api/diagnostics/connectivity', { targets: connectivityList.value })
      }
    }
  } catch (e) {
    console.error('Test all targets error:', e)
  } finally {
    testingAll.value = false
    connectivityList.value.forEach((x) => {
      testingTargets.value[x.id] = false
    })
  }
}

function getTargetName(item: ConnectivityItem) {
  const key = `dashboard.target_${item.id}`
  const val = t(key)
  if (val !== key) return val
  return item.name.replace('访问检测', '').replace('Access Test', '').trim()
}

function isDirectRoute(item: ConnectivityItem) {
  const label = (item.matchedGroup || item.expectedOut || '').toLowerCase()
  return label.includes('直连') || label.includes('direct')
}

function routeLabel(item: ConnectivityItem) {
  if (item.matchedGroup) return item.matchedGroup
  if (isDirectRoute(item)) return t('dashboard.conn_direct')
  if (item.expectedOut.includes('代理') || item.expectedOut.toLowerCase().includes('proxy')) {
    return t('dashboard.conn_proxy')
  }
  return t('dashboard.conn_unlock')
}

const showAddTargetForm = ref(false)
const newTargetName = ref('')
const newTargetUrl = ref('')
const addingTarget = ref(false)
const egressData = ref<EgressCheckData | null>(getCachedJson<EgressCheckData>('/api/diagnostics/egress', 5 * 60_000))
const checkingEgress = ref(false)
const egressPurity = ref<{ ip?: string; score?: number; grade?: string; originType?: string } | null>(
  getCachedJson<any>('/api/diagnostics/ip-purity', 10 * 60_000)
)

async function fetchEgressPurityBadge(force = false) {
  if (!force) {
    const cached = getCachedJson<any>('/api/diagnostics/ip-purity', 10 * 60_000)
    if (cached?.grade) {
      egressPurity.value = cached
      return
    }
  }
  try {
    const res = await apiFetch(`/api/diagnostics/ip-purity${force ? '?force=1' : ''}`)
    const data = await res.json()
    if (res.ok && data?.report?.grade) {
      egressPurity.value = data.report
      setCachedJson('/api/diagnostics/ip-purity', data.report)
    }
  } catch {
    // non-critical badge
  }
}

async function checkEgressIP(force = false) {
  // SWR: if fresh cache (<60s) exists and not forced, reuse instantly with zero spinner
  if (!force) {
    const fresh = getCachedJson<EgressCheckData>('/api/diagnostics/egress', 60_000)
    if (fresh) {
      egressData.value = fresh
      void fetchEgressPurityBadge(false)
      return
    }
  }
  const showSpinner = force || !egressData.value
  if (showSpinner) checkingEgress.value = true
  try {
    const res = await apiFetch(`/api/diagnostics/egress${force ? '?force=1' : ''}`)
    if (res.ok) {
      const data: EgressCheckData = await res.json()
      egressData.value = data
      setCachedJson('/api/diagnostics/egress', data)
      void fetchEgressPurityBadge(force)
    }
  } catch (e) {
    console.error('Check egress IP error:', e)
  } finally {
    if (showSpinner) checkingEgress.value = false
  }
}

async function addCustomTarget() {
  if (!newTargetName.value.trim() || !newTargetUrl.value.trim()) return
  addingTarget.value = true
  try {
    const res = await apiFetch('/api/diagnostics/connectivity/targets', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        name: newTargetName.value.trim(),
        url: newTargetUrl.value.trim()
      })
    })
    const data = await res.json()
    if (res.ok && data.ok && data.target) {
      connectivityList.value.push(data.target)
      setCachedJson('/api/diagnostics/connectivity', { targets: connectivityList.value })
      newTargetName.value = ''
      newTargetUrl.value = ''
      showAddTargetForm.value = false
      toast.success(t('dashboard.add_target_added', { name: data.target.name }))
    } else {
      toast.error(data.error || t('dashboard.add_target_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    addingTarget.value = false
  }
}

async function deleteCustomTarget(id: string) {
  try {
    const res = await apiFetch(`/api/diagnostics/connectivity/targets/${encodeURIComponent(id)}`, {
      method: 'DELETE'
    })
    if (res.ok) {
      connectivityList.value = connectivityList.value.filter((item) => item.id !== id)
      setCachedJson('/api/diagnostics/connectivity', { targets: connectivityList.value })
      toast.success(t('dashboard.del_target_done'))
    }
  } catch (e) {
    console.error('Delete target error:', e)
  }
}

useVisibilityPolling(
  async (signal) => {
    await fetchDashboard(signal)
  },
  { intervalMs: 3000, immediate: true }
)

const devicePolicyRef = ref<InstanceType<typeof DevicePolicyDrawer> | null>(null)
const quickPolicyGroups = ref<string[]>([])
const quickPolicyByKey = ref<Record<string, { policy: string; remainingSec?: number }>>({})
const quickPolicyBusyKey = ref('')

const quickPolicyOptions = computed(() => [
  { value: 'default', label: t('devpol.policy_default') },
  { value: 'must_direct', label: t('devpol.policy_must_direct') },
  { value: 'direct', label: t('devpol.policy_direct') },
  { value: 'block', label: t('devpol.policy_block') },
  ...quickPolicyGroups.value.map(g => ({ value: g, label: `${t('devpol.policy_group')}: ${g}` }))
])

function resolveLanDevKey(dev: { mac?: string; ip: string }): string {
  return (dev.mac || dev.ip || '').trim().toLowerCase()
}

function getLanDevPolicy(dev: { mac?: string; ip: string; boundAction?: string }): string {
  const k = resolveLanDevKey(dev)
  if (quickPolicyByKey.value[k]?.policy) return quickPolicyByKey.value[k].policy
  if (dev.ip && quickPolicyByKey.value[dev.ip.toLowerCase()]?.policy) return quickPolicyByKey.value[dev.ip.toLowerCase()].policy
  return dev.boundAction || 'default'
}

async function fetchQuickDevicePolicies() {
  try {
    const res = await apiFetch('/api/devices/policies')
    const data = await res.json()
    if (res.ok && data.ok) {
      quickPolicyGroups.value = data.groups || []
      policyLanDevices.value = data.devices || []
      const map: Record<string, { policy: string; remainingSec?: number }> = {}
      for (const d of (data.devices || [])) {
        if (d.key) map[String(d.key).toLowerCase()] = { policy: d.policy || 'default', remainingSec: d.remainingSec }
        if (d.ip) map[String(d.ip).toLowerCase()] = { policy: d.policy || 'default', remainingSec: d.remainingSec }
      }
      quickPolicyByKey.value = map
    }
  } catch {
    // ignore
  }
}

async function setLanDevQuickPolicy(dev: { mac?: string; ip: string; alias?: string }, policy: string) {
  const k = resolveLanDevKey(dev)
  if (!k) return
  quickPolicyBusyKey.value = k
  try {
    const res = await apiFetch('/api/devices/policies', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ key: k, policy, alias: dev.alias || '' })
    })
    const data = await res.json()
    if (!res.ok) {
      toast.error(data.error || `HTTP ${res.status}`)
      return
    }
    toast.success(t('devpol.saved_toast'))
    window.dispatchEvent(new Event('daex-devices-updated'))
    await Promise.all([fetchQuickDevicePolicies(), fetchLanActivity()])
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    quickPolicyBusyKey.value = ''
  }
}

function onDevicesUpdatedSync() {
  void fetchQuickDevicePolicies()
  void fetchLanActivity()
}

onMounted(() => {
  fetchRoutingMode()
  fetchHistory24h()
  fetchConnectivity()
  checkEgressIP()
  fetchLanActivity()
  fetchQuickDevicePolicies()
  window.addEventListener('daex-devices-updated', onDevicesUpdatedSync)
})

onUnmounted(() => {
  window.removeEventListener('daex-devices-updated', onDevicesUpdatedSync)
})
</script>

<template>
  <div class="ui-page">
    <!-- Compact Top Bar (48px) -->
    <header class="ui-header dash-header">
      <div class="ui-header-title">
        <h1>{{ t('dashboard.title') }}</h1>
        <span class="ui-header-meta">
          dae {{ daeVersion }} · {{ isMock ? t('dashboard.mock_badge') : t('dashboard.prod_badge') }} · {{ t('dashboard.subtitle') }}
        </span>
      </div>
      <div class="ui-header-actions dash-header-actions">
        <!-- 3-State Runtime Routing Mode Switcher -->
        <div class="mode-switcher-wrap" :title="t('dashboard.mode_switcher_tip')">
          <div class="ui-seg mode-seg" :class="{ busy: routingModeBusy }">
            <button
              :class="{ active: routingMode.mode === 'rule' }"
              :disabled="routingModeBusy"
              @click="switchRoutingMode('rule')"
            >
              {{ t('dashboard.mode_rule') }}
            </button>
            <button
              :class="{ active: routingMode.mode === 'global', 'mode-global': routingMode.mode === 'global' }"
              :disabled="routingModeBusy"
              @click="switchRoutingMode('global')"
            >
              {{ t('dashboard.mode_global') }}
            </button>
            <button
              :class="{ active: routingMode.mode === 'direct', 'mode-direct': routingMode.mode === 'direct' }"
              :disabled="routingModeBusy"
              @click="switchRoutingMode('direct')"
            >
              {{ t('dashboard.mode_direct') }}
            </button>
          </div>
          <select
            v-if="routingMode.mode === 'global' && routingMode.availableGroups.length > 1"
            :value="routingMode.globalGroup"
            class="ui-select mode-group-select mono"
            :disabled="routingModeBusy"
            @change="(e) => switchRoutingMode('global', (e.target as HTMLSelectElement).value)"
          >
            <option v-for="g in routingMode.availableGroups" :key="g" :value="g">{{ g }}</option>
          </select>
        </div>
        <button class="ui-btn" @click="() => fetchDashboard()" :title="t('dashboard.refresh')">
          <RefreshCw :size="14" />
          <span>{{ t('dashboard.refresh') }}</span>
        </button>
      </div>
    </header>

    <div class="ui-body">
      <!-- Non-default Routing Mode Banner -->
      <div v-if="routingMode.mode !== 'rule'" class="mode-active-banner ui-alert" :class="routingMode.mode === 'global' ? 'info' : 'warn'">
        <Globe2 :size="15" />
        <div class="mode-banner-text">
          <strong v-if="routingMode.mode === 'global'">
            {{ t('dashboard.mode_banner_global', { group: routingMode.globalGroup }) }}
          </strong>
          <strong v-else>
            {{ t('dashboard.mode_banner_direct') }}
          </strong>
          <span class="t-muted t-small">{{ t('dashboard.mode_banner_restore_hint') }}</span>
        </div>
        <button class="ui-btn sm primary" :disabled="routingModeBusy" @click="switchRoutingMode('rule')">
          {{ t('dashboard.mode_restore_rule') }}
        </button>
      </div>

      <!-- Cold-Start Warning Banner (only when 0 reachable nodes) -->
      <div v-if="!loading && dashboardData && readyNodesCount === 0" class="cold-bar ui-alert warn">
        <AlertTriangle :size="16" class="t-warn" />
        <div class="cold-text">
          <div class="cold-title">{{ t('dashboard.cold_title') }}</div>
          <div class="cold-desc">{{ t('dashboard.cold_desc') }}</div>
          <div v-if="emergencyDirectMsg" class="t-ok t-small">{{ emergencyDirectMsg }}</div>
        </div>
        <div class="cold-actions">
          <button class="ui-btn primary sm" @click="emit('navigate-tab', 'quick-setup')">
            <Wand2 :size="14" />
            <span>{{ t('dashboard.cold_goto_quick') }}</span>
          </button>
          <button class="ui-btn sm" :disabled="emergencyDirectBusy" @click="triggerEmergencyDirect">
            <ShieldCheck :size="14" />
            <span>{{ emergencyDirectBusy ? t('dashboard.cold_switching') : t('dashboard.cold_emergency_btn') }}</span>
          </button>
        </div>
      </div>

      <!-- Compact Single-Row Stats Strip (6 cells, ~64px) -->
      <section class="ui-stats dash-stats">
        <div class="ui-stat">
          <span class="ui-stat-label">{{ t('dashboard.down_rate') }}</span>
          <span class="ui-stat-value">{{ formatBps(dashboardData?.current?.downloadBps) }}</span>
          <span class="ui-stat-sub">{{ t('dashboard.total_rx') }} {{ formatBytes(dashboardData?.current?.totalRx) }}</span>
        </div>
        <div class="ui-stat">
          <span class="ui-stat-label">{{ t('dashboard.up_rate') }}</span>
          <span class="ui-stat-value">{{ formatBps(dashboardData?.current?.uploadBps) }}</span>
          <span class="ui-stat-sub">{{ t('dashboard.total_tx') }} {{ formatBytes(dashboardData?.current?.totalTx) }}</span>
        </div>
        <div class="ui-stat">
          <span class="ui-stat-label">{{ t('dashboard.total_rx') }} / {{ t('dashboard.total_tx') }}</span>
          <span class="ui-stat-value">{{ formatBytes(totalTrafficBytes) }}</span>
          <span class="ui-stat-sub">RX {{ formatBytes(dashboardData?.current?.totalRx) }} · TX {{ formatBytes(dashboardData?.current?.totalTx) }}</span>
        </div>
        <div class="ui-stat">
          <span class="ui-stat-label">{{ t('dashboard.core_status') }}</span>
          <span class="ui-stat-value" :class="isActive ? 't-ok' : 't-err'">
            <span class="ui-dot" :class="isActive ? 'ok' : 'err'"></span>
            {{ isActive ? t('dashboard.status_active') : t('dashboard.status_inactive') }}
          </span>
          <span class="ui-stat-sub mono">PID {{ dashboardData?.dae?.MainPID || '—' }}</span>
        </div>
        <div class="ui-stat">
          <span class="ui-stat-label">{{ t('dashboard.ready_nodes') }}</span>
          <span class="ui-stat-value">{{ readyNodesCount }} / {{ dashboardData?.nodes?.length || 0 }}</span>
          <span class="ui-stat-sub">{{ t('dashboard.active_outbounds', { count: activeNodesCount }) }}</span>
        </div>
        <div class="ui-stat">
          <span class="ui-stat-label">dae</span>
          <span class="ui-stat-value mono">{{ daeVersion }}</span>
          <span class="ui-stat-sub">{{ isMock ? t('dashboard.mock_badge') : t('dashboard.prod_badge') }}</span>
        </div>
      </section>

      <!-- Main 2-Column Row: Throughput Chart + Connectivity -->
      <section class="dash-main-grid">
        <!-- Left: Throughput -->
        <div class="ui-panel speed-panel">
          <div class="ui-panel-head">
            <h3>{{ t('dashboard.speed_chart_title') }}</h3>
            <div class="ui-panel-tools speed-tools">
              <select
                v-if="(dashboardData?.physicalInterfaces || []).length > 0"
                v-model="selectedTrafficNic"
                class="ui-select nic-select mono"
                @change="handleTrafficNicChange"
              >
                <option value="auto">{{ t('dashboard.nic_auto') }}</option>
                <option v-for="nic in dashboardData.physicalInterfaces" :key="nic" :value="nic">{{ nic }}</option>
              </select>
              <div class="ui-seg">
                <button :class="{ active: speedWindowSec === 60 }" @click="selectSpeedWindow(60)">{{ t('dashboard.window_1m') }}</button>
                <button :class="{ active: speedWindowSec === 300 }" @click="selectSpeedWindow(300)">{{ t('dashboard.window_5m') }}</button>
                <button :class="{ active: speedWindowSec === 900 }" @click="selectSpeedWindow(900)">{{ t('dashboard.window_15m') }}</button>
                <button :class="{ active: speedWindowSec === 86400 }" @click="selectSpeedWindow(86400)">{{ t('dashboard.window_24h') }}</button>
              </div>
              <span class="ui-badge ok">{{ t('dashboard.speed_live') }}</span>
            </div>
          </div>
          <div class="ui-panel-body chart-body">
            <TrafficSpeedChart :history="activeChartHistory" :window-sec="speedWindowSec" />
          </div>
        </div>

        <!-- Right: Connectivity Probe -->
        <div class="ui-panel conn-panel">
          <div class="ui-panel-head">
            <h3>{{ t('dashboard.conn_title') }}</h3>
            <div class="ui-panel-tools">
              <button
                class="ui-link"
                @click="openDomainDiagnostics()"
                :title="t('diag.drawer_title')"
              >
                <Globe2 :size="12" class="inline-ico" />
                {{ t('dashboard.btn_diag') }}
              </button>
              <button
                class="ui-btn icon sm ghost"
                @click="showAddTargetForm = !showAddTargetForm"
                :title="t('dashboard.add_target_tip')"
              >
                <Plus :size="14" />
              </button>
              <button
                class="ui-link"
                :disabled="testingAll"
                @click="testAllTargets"
                :title="t('dashboard.conn_test_all_tip')"
              >
                <Zap :size="12" class="inline-ico" :class="{ spin: testingAll }" />
                {{ testingAll ? t('dashboard.conn_testing') : t('dashboard.conn_test_all') }}
              </button>
            </div>
          </div>

          <!-- Compact Egress IP Line -->
          <div class="egress-bar">
            <div class="egress-info">
              <span class="egress-pair">
                <span class="t-muted">{{ t('dashboard.egress_proxy') }}</span>
                <span v-if="checkingEgress && !egressData" class="t-muted">{{ t('dashboard.egress_probing') }}</span>
                <span v-else-if="egressData?.proxy?.ip" class="mono t-1" :title="egressData.proxy.source">
                  {{ egressData.proxy.flag }} {{ egressData.proxy.ip }} {{ localizeCountry(egressData.proxy.country) }}
                </span>
                <span v-else class="t-err">{{ egressData?.proxy?.error || t('dashboard.egress_unreachable') }}</span>
                <button
                  v-if="egressPurity?.grade"
                  type="button"
                  class="ui-badge purity-pill-btn"
                  :class="egressPurity.grade === 'A+' || egressPurity.grade === 'A' ? 'ok' : egressPurity.grade === 'B' ? 'info' : egressPurity.grade === 'C' ? 'warn' : 'err'"
                  :title="t('guard.open_purity_tip')"
                  @click="emit('navigate-tab', 'guard')"
                >
                  {{ egressPurity.grade }} {{ egressPurity.score }}
                </button>
              </span>
              <span class="egress-sep">·</span>
              <span class="egress-pair">
                <span class="t-muted">{{ t('dashboard.egress_direct') }}</span>
                <span v-if="checkingEgress && !egressData" class="t-muted">{{ t('dashboard.egress_probing') }}</span>
                <span v-else-if="egressData?.direct?.ip" class="mono t-1" :title="egressData.direct.source">
                  {{ egressData.direct.flag }} {{ egressData.direct.ip }}
                </span>
                <span v-else class="t-muted">—</span>
              </span>
            </div>
            <div class="egress-actions">
              <span v-if="egressData?.checkedAt" class="egress-time mono t-caption">{{ egressData.checkedAt }}</span>
              <button
                class="ui-btn icon sm ghost"
                :disabled="checkingEgress"
                @click="checkEgressIP(true)"
                :title="t('dashboard.egress_refresh_tip')"
              >
                <RefreshCw :size="12" :class="{ spin: checkingEgress }" />
              </button>
            </div>
          </div>

          <!-- Inline Add Custom Target -->
          <div v-if="showAddTargetForm" class="add-target-bar">
            <input v-model="newTargetName" :placeholder="t('dashboard.add_target_name_ph')" class="ui-input add-name" />
            <input
              v-model="newTargetUrl"
              :placeholder="t('dashboard.add_target_url_ph')"
              class="ui-input add-url"
              @keydown.enter="addCustomTarget"
            />
            <button class="ui-btn primary sm" :disabled="addingTarget" @click="addCustomTarget">
              {{ addingTarget ? '...' : t('common.add') }}
            </button>
          </div>

          <!-- Compact Connectivity Rows -->
          <div class="conn-list">
            <div
              v-for="item in connectivityList"
              :key="item.id"
              class="conn-row"
              :class="{ testing: testingTargets[item.id] }"
            >
              <div class="conn-row-main">
                <span class="brand-ico" :class="item.id">
                  <svg v-if="item.id === 'aliyun'" viewBox="0 0 24 24" class="svg-ico" fill="currentColor">
                    <path d="M19.35 10.04C18.67 6.59 15.64 4 12 4 9.11 4 6.6 5.64 5.35 8.04 2.34 8.36 0 10.91 0 14c0 3.31 2.69 6 6 6h13c2.76 0 5-2.24 5-5 0-2.64-2.05-4.78-4.65-4.96zM19 18H6c-2.21 0-4-1.79-4-4 0-2.05 1.53-3.76 3.56-3.97l1.07-.11.5-.95C8.08 7.14 9.94 6 12 6c2.62 0 4.88 1.86 5.39 4.43l.3 1.5 1.53.11c1.56.1 2.78 1.41 2.78 2.96 0 1.65-1.35 3-3 3z"/>
                  </svg>
                  <svg v-else-if="item.id === 'google'" viewBox="0 0 24 24" class="svg-ico">
                    <path fill="#4285F4" d="M23.745 12.27c0-.7-.06-1.4-.19-2.07H12v4.51h6.6c-.29 1.52-1.14 2.82-2.4 3.68v3.05h3.88c2.27-2.09 3.66-5.17 3.66-9.17z"/>
                    <path fill="#34A853" d="M12 24c3.24 0 5.95-1.08 7.93-2.91l-3.88-3.05c-1.08.72-2.45 1.16-4.05 1.16-3.12 0-5.77-2.1-6.72-4.93H1.25v3.15C3.26 21.36 7.33 24 12 24z"/>
                    <path fill="#FBBC05" d="M5.28 14.27c-.25-.72-.38-1.49-.38-2.27s.13-1.55.38-2.27V6.58H1.25C.45 8.18 0 9.97 0 12s.45 3.82 1.25 5.42l4.03-3.15z"/>
                    <path fill="#EA4335" d="M12 4.75c1.77 0 3.35.61 4.6 1.8l3.42-3.42C17.95 1.19 15.24 0 12 0 7.33 0 3.26 2.64 1.25 6.58l4.03 3.15c.95-2.83 3.6-4.98 6.72-4.98z"/>
                  </svg>
                  <svg v-else-if="item.id === 'github'" viewBox="0 0 24 24" class="svg-ico" fill="currentColor">
                    <path fill-rule="evenodd" clip-rule="evenodd" d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.53 1.032 1.53 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0112 6.844c.85.004 1.705.115 2.504.337 1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.019 10.019 0 0022 12.017C22 6.484 17.522 2 12 2z"/>
                  </svg>
                  <svg v-else-if="item.id === 'youtube'" viewBox="0 0 24 24" class="svg-ico" fill="currentColor">
                    <path d="M23.498 6.186a3.016 3.016 0 0 0-2.122-2.136C19.505 3.545 12 3.545 12 3.545s-7.505 0-9.377.505A3.017 3.017 0 0 0 .502 6.186C0 8.07 0 12 0 12s0 3.93.502 5.814a3.016 3.016 0 0 0 2.122 2.136c1.871.505 9.376.505 9.376.505s7.505 0 9.377-.505a3.015 3.015 0 0 0 2.122-2.136C24 15.93 24 12 24 12s0-3.93-.502-5.814zM9.545 15.568V8.432L15.818 12l-6.273 3.568z"/>
                  </svg>
                  <svg v-else-if="item.id === 'openai'" viewBox="0 0 24 24" class="svg-ico" fill="currentColor">
                    <path d="M22.282 9.821a5.985 5.985 0 0 0-.516-4.91 6.046 6.046 0 0 0-6.51-2.9A6.065 6.065 0 0 0 4.981 4.18a5.985 5.985 0 0 0-3.998 2.9 6.046 6.046 0 0 0 .743 7.097 5.98 5.98 0 0 0 .51 4.911 6.051 6.051 0 0 0 6.515 2.9A5.985 5.985 0 0 0 13.26 24a6.056 6.056 0 0 0 5.772-4.206 5.99 5.99 0 0 0 3.997-2.9 6.056 6.056 0 0 0-.747-7.073zM13.26 22.43a4.476 4.476 0 0 1-2.876-1.04l.141-.081 4.779-2.758a.795.795 0 0 0 .392-.681v-6.737l2.02 1.168a.071.071 0 0 1 .038.052v5.583a4.504 4.504 0 0 1-4.494 4.494zM3.6 18.304a4.47 4.47 0 0 1-.535-3.014l.142.085 4.783 2.759a.771.771 0 0 0 .78 0l5.843-3.369v2.332a.08.08 0 0 1-.033.064l-4.84 2.793a4.499 4.499 0 0 1-6.14-1.65zM2.34 8.653a4.47 4.47 0 0 1 2.339-1.974V12.2a.78.78 0 0 0 .392.682l5.836 3.368-2.02 1.168a.08.08 0 0 1-.071.007L3.98 14.63A4.504 4.504 0 0 1 2.34 8.653zm16.597 3.855l-5.833-3.37L15.12 7.97a.08.08 0 0 1 .071-.007l4.836 2.795a4.5 4.5 0 0 1-.61 8.103v-5.672a.79.79 0 0 0-.48-.688zm2.01-4.423l-.141-.085-4.773-2.782a.776.776 0 0 0-.785 0L9.409 8.587V6.255a.08.08 0 0 1 .03-.064l4.84-2.793a4.499 4.499 0 0 1 6.668 4.258zm-9.742 5.093l2.8-1.616 2.805 1.616v3.232l-2.805 1.616-2.8-1.616z"/>
                  </svg>
                  <svg v-else-if="item.id === 'claude'" viewBox="0 0 24 24" class="svg-ico" fill="currentColor">
                    <path d="M12 2l2.1 6.9L21 11l-6.9 2.1L12 20l-2.1-6.9L3 11l6.9-2.1L12 2z"/>
                  </svg>
                  <Globe2 v-else :size="15" />
                </span>

                <span class="conn-name">{{ getTargetName(item) }}</span>

                <span
                  class="ui-badge"
                  :class="isDirectRoute(item) ? 'direct' : 'proxy'"
                  :title="item.matchedGroup ? t('dashboard.conn_matched_group_tip', { group: item.matchedGroup }) : item.expectedOut"
                >
                  {{ routeLabel(item) }}
                </span>

                <span class="conn-host mono">{{ item.url.replace(/^https?:\/\//, '').split('/')[0] }}</span>

                <span
                  class="conn-latency t-num"
                  :title="item.message"
                  :class="{
                    't-muted': item.status === 'pending',
                    't-err': item.status !== 'pending' && (item.status === 'error' || item.latency <= 0),
                    't-ok': item.status === 'ok' && item.latency > 0 && item.latency < 80,
                    't-warn': item.status === 'ok' && item.latency >= 200
                  }"
                >
                  <template v-if="item.status === 'pending'">{{ t('quick.quality_pending') }}</template>
                  <template v-else-if="item.status === 'error' || item.latency <= 0">{{ t('quick.quality_fail') }}</template>
                  <template v-else>{{ item.latency }} ms</template>
                </span>

                <div class="conn-btns">
                  <button
                    class="ui-btn icon sm ghost"
                    :disabled="testingTargets[item.id] || testingAll"
                    @click="testTarget(item.id)"
                    :title="t('dashboard.conn_retest', { name: getTargetName(item) })"
                  >
                    <RefreshCw :size="12" :class="{ spin: testingTargets[item.id] }" />
                  </button>
                  <button
                    v-if="item.custom"
                    class="ui-btn icon sm ghost danger"
                    @click="deleteCustomTarget(item.id)"
                    :title="t('dashboard.del_target_tip')"
                  >
                    <X :size="12" />
                  </button>
                </div>
              </div>

              <div v-if="item.status === 'error' && item.diagnosis" class="conn-diag" :title="item.message">
                {{ item.diagnosis }}
              </div>
            </div>
          </div>
          <LatencyHistoryChart />
        </div>
      </section>

      <!-- LAN Activity & Top Domains Overview -->
      <section class="ui-panel">
        <div class="ui-panel-head lan-panel-head">
          <h3>{{ t('dashboard.lan_activity_title') }}</h3>
          <div class="ui-panel-tools lan-panel-tools">
            <button class="ui-btn sm ghost" @click="devicePolicyRef?.show()" :title="t('devpol.title')">
              <Monitor :size="13" />
              <span>{{ t('devpol.btn_open') }}</span>
            </button>
            <div class="ui-seg">
              <button :class="{ active: lanActivityTab === 'devices' }" @click="lanActivityTab = 'devices'">
                {{ t('dashboard.lan_devices_tab') }}
                <span class="ui-count">{{ lanDevices.length }}</span>
              </button>
              <button :class="{ active: lanActivityTab === 'domains' }" @click="lanActivityTab = 'domains'">
                {{ t('dashboard.top_domains_tab') }}
                <span class="ui-count">{{ topDomains.length }}</span>
              </button>
            </div>
            <button class="ui-link" @click="emit('navigate-tab', 'devices')">{{ t('devices.manage_all_link') }}</button>
            <button class="ui-link" @click="emit('navigate-tab', 'logs')">{{ t('dashboard.lan_view_audit') }}</button>
          </div>
        </div>
        <div v-if="lanActivityTab === 'devices'" class="lan-activity-list">
          <div v-if="lanDevices.length === 0" class="lan-empty t-muted">{{ t('dashboard.lan_no_activity') }}</div>
          <div v-for="dev in lanDevices" :key="dev.key || dev.mac || dev.ip" class="ui-list-row lan-row">
            <span class="lan-dev-ident">
              <span class="lan-dot" :class="dev.online ? 'on' : 'off'"></span>
              <strong v-if="dev.alias" class="t-1">
                <span v-if="dev.icon" class="lan-ico">{{ deviceIconGlyph(dev.icon) }}</span>
                {{ dev.alias }}
              </strong>
              <span class="mono" :class="dev.alias ? 't-caption' : 't-1'">{{ dev.ip || dev.mac }}</span>
            </span>
            <span v-if="dev.mac && dev.ip" class="mono t-caption lan-mac">{{ dev.mac }}</span>
            <div class="lan-outbounds">
              <span
                v-for="(cnt, out) in dev.outbounds"
                :key="out"
                class="ui-badge"
                :class="String(out).includes('direct') ? 'direct' : (String(out) === 'block' ? 'block' : 'proxy')"
              >{{ out }}: {{ cnt }}</span>
              <span v-if="(dev.totalBytes || 0) > 0" class="ui-badge info mono">{{ formatBytes(dev.totalBytes || 0) }}</span>
              <span v-else-if="Object.keys(dev.outbounds || {}).length === 0 && dev.iface" class="ui-badge">{{ dev.iface }}</span>
            </div>
            <select
              class="ui-select lan-quick-policy"
              :value="getLanDevPolicy(dev)"
              :disabled="quickPolicyBusyKey === resolveLanDevKey(dev)"
              :title="t('devices.quick_policy_tip')"
              @change="setLanDevQuickPolicy(dev, ($event.target as HTMLSelectElement).value)"
            >
              <option v-for="opt in quickPolicyOptions" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </option>
            </select>
            <span class="t-caption t-num lan-count">{{ t('dashboard.lan_conns_count', { count: dev.activeConns || dev.connCount || 0 }) }}</span>
          </div>
        </div>
        <div v-else class="lan-activity-list">
          <div v-if="topDomains.length === 0" class="lan-empty t-muted">{{ t('dashboard.lan_no_activity') }}</div>
          <div v-for="dom in topDomains" :key="dom.domain" class="ui-list-row lan-row">
            <span class="mono t-1 truncate">{{ dom.domain }}</span>
            <span
              class="ui-badge"
              :class="dom.outbound.includes('direct') ? 'direct' : (dom.outbound === 'block' ? 'block' : 'proxy')"
            >{{ dom.outbound }}</span>
            <span class="t-caption t-num lan-count">{{ t('dashboard.lan_conns_count', { count: dom.count }) }}</span>
          </div>
        </div>
      </section>

      <!-- Active Nodes Table -->
      <section class="ui-panel">
        <div class="ui-panel-head">
          <h3>{{ t('dashboard.nodes_table_title') }}</h3>
          <span class="ui-panel-meta t-num">{{ activeNodesCount }} / {{ dashboardData?.nodes?.length || 0 }}</span>
          <div class="ui-panel-tools">
            <span class="ui-badge" :class="isMock ? 'accent' : 'ok'">
              {{ isMock ? t('dashboard.mock_badge') : t('dashboard.prod_badge') }}
            </span>
          </div>
        </div>

        <div class="ui-table-wrap">
          <table class="ui-table">
            <thead>
              <tr>
                <th>{{ t('dashboard.col_status') }}</th>
                <th>{{ t('dashboard.col_name') }}</th>
                <th>{{ t('dashboard.col_region') }}</th>
                <th>{{ t('dashboard.col_proto') }}</th>
                <th>{{ t('dashboard.col_addr') }}</th>
                <th class="num">{{ t('dashboard.col_port') }}</th>
                <th class="num">{{ t('dashboard.col_latency') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="node in dashboardData?.nodes"
                :key="node.key"
                :class="{ muted: node.latency <= 0 }"
              >
                <td class="nowrap">
                  <span class="ui-status">
                    <span
                      class="ui-dot"
                      :class="node.active && node.latency > 0 ? 'ok' : (node.latency > 0 ? 'off' : 'err')"
                    ></span>
                    <span :class="node.active && node.latency > 0 ? 't-ok' : (node.latency > 0 ? 't-muted' : 't-err')">
                      {{ node.active && node.latency > 0 ? t('dashboard.active_pill') : (node.latency > 0 ? t('dashboard.standby_pill') : t('dashboard.unreachable_pill')) }}
                    </span>
                  </span>
                </td>
                <td class="name">
                  <div class="node-name-val">{{ node.name }}</div>
                  <div v-if="node.key && node.key !== node.name" class="node-key-sub mono">{{ node.key }}</div>
                </td>
                <td class="nowrap">
                  <span class="flag-inline">{{ node.flag }}</span> {{ localizeCountry(node.country) }}
                </td>
                <td class="nowrap">
                  <span class="ui-badge mono">{{ node.protocol }}</span>
                </td>
                <td class="tech">{{ node.address }}</td>
                <td class="num tech">{{ node.port }}</td>
                <td class="num">
                  <span
                    v-if="node.latency > 0"
                    :class="node.latency < 80 ? 't-ok' : (node.latency >= 200 ? 't-warn' : '')"
                  >
                    {{ node.latency }} ms
                  </span>
                  <span v-else class="t-err">{{ t('dashboard.unreachable_pill') }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>
    <DevicePolicyDrawer ref="devicePolicyRef" />
  </div>
</template>

<style scoped>
.dash-header-actions {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  flex-wrap: wrap;
}
@media (max-width: 768px) {
  .dash-header {
    flex-wrap: wrap;
    height: auto;
    min-height: var(--topbar-h);
    padding-top: 8px;
    padding-bottom: 8px;
    gap: 8px;
  }
  .dash-header .ui-header-title {
    flex: 1 1 100%;
  }
  .dash-header-actions {
    width: 100%;
    justify-content: space-between;
  }
}
.mode-switcher-wrap {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.mode-seg.busy {
  opacity: 0.65;
  pointer-events: none;
}
.mode-seg button.active.mode-global {
  background: var(--accent-soft);
  color: var(--accent);
}
.mode-seg button.active.mode-direct {
  background: var(--warn-soft);
  color: var(--warn);
}
.mode-group-select {
  height: var(--ctrl-h-sm);
  font-size: var(--fs-xs);
  padding: 0 6px;
  max-width: 130px;
}
.mode-active-banner {
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: var(--sp-2);
}
.mode-banner-text {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 6px 10px;
  flex: 1 1 220px;
  min-width: 0;
}
.lan-dev-ident {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.lan-ico {
  margin-right: 2px;
}
.cold-bar {
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: var(--sp-3);
}
.cold-text {
  flex: 1 1 260px;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.cold-title {
  font-size: var(--fs-md);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}
.cold-desc {
  font-size: var(--fs-sm);
  color: var(--text-2);
}
.cold-actions {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  flex-shrink: 0;
}

.dash-stats {
  grid-auto-flow: row;
  grid-template-columns: repeat(6, minmax(0, 1fr));
}
@media (max-width: 1120px) {
  .dash-stats {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
  .dash-stats .ui-stat:nth-child(n + 4) {
    border-top: 1px solid var(--border);
  }
  .dash-stats .ui-stat:nth-child(4) {
    border-left: none;
  }
}
@media (max-width: 640px) {
  .dash-stats {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .dash-stats .ui-stat:nth-child(n + 3) {
    border-top: 1px solid var(--border);
  }
  .dash-stats .ui-stat:nth-child(odd) {
    border-left: none;
  }
  .dash-stats .ui-stat:nth-child(even) {
    border-left: 1px solid var(--border);
  }
}

.dash-main-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.35fr) minmax(380px, 1fr);
  gap: var(--sp-3);
  align-items: stretch;
}
@media (max-width: 1100px) {
  .dash-main-grid {
    grid-template-columns: 1fr;
  }
}

.speed-panel {
  display: flex;
  flex-direction: column;
}
.speed-tools {
  flex-wrap: wrap;
}
.nic-select {
  height: var(--ctrl-h-sm);
  font-size: var(--fs-xs);
  padding: 0 6px;
}
.chart-body {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-height: 236px;
}

.conn-panel {
  display: flex;
  flex-direction: column;
}
.inline-ico {
  vertical-align: -1px;
  margin-right: 3px;
}

.egress-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-2);
  padding: 6px var(--sp-3);
  border-bottom: 1px solid var(--border);
  background: var(--bg-inset);
  font-size: var(--fs-sm);
}
.egress-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}
.egress-time {
  color: var(--text-3);
  white-space: nowrap;
}
.purity-pill-btn {
  border: 1px solid transparent;
  cursor: pointer;
  margin-left: 4px;
  font-family: var(--font-mono);
}
.purity-pill-btn:hover {
  border-color: currentColor;
}
.brand-ico.claude {
  color: var(--warn);
}
.egress-info {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px var(--sp-2);
  min-width: 0;
}
.egress-pair {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.egress-sep {
  color: var(--text-3);
}
.t-1 {
  color: var(--text-1);
}

.add-target-bar {
  display: flex;
  flex-wrap: wrap;
  gap: var(--sp-2);
  padding: var(--sp-2) var(--sp-3);
  border-bottom: 1px solid var(--border);
  background: var(--bg-inset);
}
.add-name {
  flex: 1 1 110px;
}
.add-url {
  flex: 2 1 180px;
}

.conn-list {
  display: flex;
  flex-direction: column;
}
.conn-row {
  padding: 6px var(--sp-3);
  border-bottom: 1px solid var(--border);
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.conn-row:last-child {
  border-bottom: none;
}
.conn-row:hover {
  background: var(--bg-hover);
}
.conn-row.testing {
  opacity: 0.65;
}
.conn-row-main {
  min-height: 24px;
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  min-width: 0;
}
.brand-ico {
  width: 16px;
  height: 16px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  color: var(--text-2);
}
.brand-ico.aliyun {
  color: var(--warn);
}
.brand-ico.youtube {
  color: var(--err);
}
.brand-ico.openai {
  color: var(--ok);
}
.svg-ico {
  width: 15px;
  height: 15px;
}
.conn-name {
  font-size: var(--fs-md);
  font-weight: var(--fw-medium);
  color: var(--text-1);
  white-space: nowrap;
}
.conn-host {
  flex: 1;
  min-width: 0;
  color: var(--text-3);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.conn-latency {
  font-size: var(--fs-sm);
  font-weight: var(--fw-medium);
  color: var(--text-2);
  white-space: nowrap;
  flex-shrink: 0;
}
.conn-btns {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  flex-shrink: 0;
}
.conn-diag {
  padding-left: 24px;
  font-size: var(--fs-sm);
  line-height: var(--lh-sm);
  color: var(--err);
  white-space: normal;
  word-break: break-word;
}

.node-name-val {
  word-break: break-word;
}
.node-key-sub {
  font-size: var(--fs-xs);
  color: var(--text-3);
  word-break: break-word;
}
.flag-inline {
  margin-right: 4px;
}
.lan-activity-list {
  display: flex;
  flex-direction: column;
}
.lan-panel-head {
  height: auto;
  min-height: var(--panel-head-h);
  padding: 6px var(--sp-3);
  flex-wrap: wrap;
}
.lan-panel-tools {
  flex-wrap: wrap;
}
.lan-quick-policy {
  height: var(--ctrl-h-sm);
  font-size: var(--fs-xs);
  padding: 0 6px;
  min-width: 118px;
}
.lan-empty {
  padding: var(--sp-3);
  font-size: var(--fs-sm);
  text-align: center;
}
.lan-row {
  flex-wrap: wrap;
}
.lan-dev-ident {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.lan-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
  background: var(--text-3);
}
.lan-dot.on {
  background: var(--ok);
}
.lan-mac {
  flex-shrink: 0;
}
.lan-outbounds {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
  flex: 1;
  min-width: 0;
}
.lan-count {
  margin-left: auto;
  white-space: nowrap;
}
</style>
