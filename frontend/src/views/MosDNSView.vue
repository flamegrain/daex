<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import {
  Database,
  Settings2,
  ListFilter,
  RefreshCw,
  BarChart3,
  Terminal,
  Play,
  Square,
  RotateCw,
  Trash2,
  Plus,
  X,
  CheckCircle2,
  AlertTriangle,
  XCircle,
  Download,
  Search,
  Pause,
  Zap,
  ShieldCheck,
  Save,
  RotateCcw,
  Link2,
  Sparkles,
  FileCode2
} from 'lucide-vue-next'
import { apiFetch } from '../utils/apiClient'
import { t, hasUnsavedChanges } from '../composables/useSettings'
import { toast, askConfirm } from '../composables/useToast'
import { useVisibilityPolling } from '../composables/useVisibilityPolling'

type MainTab = 'settings' | 'rules' | 'geodata' | 'stats' | 'logs'
type SettingsSubTab = 'basic' | 'advanced' | 'cloudflare' | 'api'
type RuleKey = 'whitelist' | 'blocklist' | 'greylist' | 'ddnslist' | 'hosts' | 'redirect' | 'ptrlist' | 'streaming'

interface MosDNSConfig {
  enabled: boolean
  configMode: 'preset' | 'custom'
  listenAddr: string
  listenPort: number
  logLevel: 'debug' | 'info' | 'warn' | 'error'
  logFile: string
  logMaxSizeMb: number
  daeIntegrationMode: 'dae_upstream' | 'dae_frontend' | 'standalone'
  dnsForward: boolean
  dnsRedirect: boolean
  localPreferIpv4: boolean
  remotePreferIpv4: boolean
  customLocalDns: boolean
  appleOptimization: boolean
  localDns: string[]
  remoteDns: string[]
  bootstrapDns: string
  concurrent: number
  cacheSize: number
  lazyCacheTtl: number
  dumpCache: boolean
  dumpInterval: number
  minimalTtl: number
  maximumTtl: number
  rejectQtype65: boolean
  rejectAaaa: boolean
  blockDohCanary: boolean
  enableAdblock: boolean
  enableEcs: boolean
  ecsIp: string
  streamMediaDns: string[]
  fallbackDns: string[]
  cloudflareEnabled: boolean
  cloudflareIps: string[]
  cloudflareCidrs: string
  apiEnabled: boolean
  apiAddress: string
  enableQueryLog: boolean
  customYaml?: string
}

interface MosDNSStatus {
  installed: boolean
  version: string
  binPath: string
  configPath: string
  workDir: string
  serviceName: string
  initSystem: string
  activeState: string
  subState: string
  unitFileState: string
  mainPid: number
  uptime: string
  memoryFormatted: string
  listenAddr: string
  listenPort: number
  apiEnabled: boolean
  apiAddress: string
  apiReachable: boolean
  daeIntegrationMode: string
  daeLinked: boolean
  daeLinkDetail: string
  daeActive: boolean
  configMode: string
  logFile: string
}

interface MosDNSRuleMeta {
  key: RuleKey
  fileName: string
  path: string
  content: string
  lineCount: number
  entryCount: number
  sizeBytes: number
  updatedAt: string
}

interface MosDNSGeoConfig {
  autoUpdate: boolean
  updateCycle: string
  updateHour: number
  geoipType: 'lite' | 'full'
  githubProxy: string
  lastUpdatedAt?: string
  lastStatus?: string
}

interface MosDNSGeoFileStatus {
  key: string
  fileName: string
  path: string
  exists: boolean
  sizeBytes: number
  sizeLabel: string
  entryCount: number
  updatedAt: string
}

interface MosDNSQueryLogEntry {
  id: number
  time: string
  clientIp: string
  domain: string
  qtype: string
  status: string
  answer: string
  elapsedMs: number
}

interface MosDNSTopItem {
  name: string
  count: number
}

interface MosDNSSparkPoint {
  ts: number
  qps: number
  blockedRate: number
  cacheRate: number
  latencyMs: number
}

interface MosDNSStats {
  totalQueries: number
  blockedTotal: number
  blockedPercent: number
  cacheHits: number
  cacheHitPercent: number
  cacheSizeCurrent: number
  avgLatencyMs: number
  currentQps: number
  metricsSource: string
  history: MosDNSSparkPoint[]
  topDomains: MosDNSTopItem[]
  topBlocked: MosDNSTopItem[]
  topClients: MosDNSTopItem[]
  recentQueries: MosDNSQueryLogEntry[]
  updatedAt: string
}

interface IntegrationCheck {
  id: string
  name: string
  status: 'pass' | 'warn' | 'fail'
  latencyMs?: number
  detail: string
}

const activeTab = ref<MainTab>('settings')
const settingsSubTab = ref<SettingsSubTab>('basic')
const activeRuleKey = ref<RuleKey>('whitelist')

const loading = ref(true)
const saving = ref(false)
const serviceBusy = ref(false)
const installing = ref(false)
const flushingCache = ref(false)
const testingIntegration = ref(false)
const showYamlPreview = ref(false)

const status = ref<MosDNSStatus | null>(null)
const generatedYaml = ref('')
const config = ref<MosDNSConfig>({
  enabled: true,
  configMode: 'preset',
  listenAddr: '0.0.0.0',
  listenPort: 5335,
  logLevel: 'error',
  logFile: '/var/log/mosdns.log',
  logMaxSizeMb: 1,
  daeIntegrationMode: 'dae_upstream',
  dnsForward: true,
  dnsRedirect: false,
  localPreferIpv4: false,
  remotePreferIpv4: true,
  customLocalDns: true,
  appleOptimization: true,
  localDns: ['https://223.5.5.5/dns-query', 'https://1.12.12.12/dns-query'],
  remoteDns: ['https://1.1.1.1/dns-query', 'https://8.8.8.8/dns-query'],
  bootstrapDns: '223.5.5.5',
  concurrent: 2,
  cacheSize: 8192,
  lazyCacheTtl: 86400,
  dumpCache: true,
  dumpInterval: 3600,
  minimalTtl: 0,
  maximumTtl: 0,
  rejectQtype65: true,
  rejectAaaa: false,
  blockDohCanary: true,
  enableAdblock: true,
  enableEcs: false,
  ecsIp: '',
  streamMediaDns: [],
  fallbackDns: [],
  cloudflareEnabled: false,
  cloudflareIps: [],
  cloudflareCidrs: '',
  apiEnabled: true,
  apiAddress: '127.0.0.1:8338',
  enableQueryLog: true,
  customYaml: ''
})

// Dynamic list inputs
const localDnsPresetPick = ref('')
const localDnsCustomInput = ref('')
const remoteDnsPresetPick = ref('')
const remoteDnsCustomInput = ref('')
const streamDnsInput = ref('')
const cfIpInput = ref('')

// Rules state
const rulesList = ref<MosDNSRuleMeta[]>([])
const ruleDrafts = ref<Record<string, string>>({})
const savingRule = ref(false)

// GeoData state
const geoConfig = ref<MosDNSGeoConfig>({
  autoUpdate: true,
  updateCycle: 'sunday',
  updateHour: 3,
  geoipType: 'lite',
  githubProxy: ''
})
const geoFiles = ref<MosDNSGeoFileStatus[]>([])
const updatingGeo = ref(false)
const savingGeo = ref(false)
const geoUpdateLogs = ref<string[]>([])

// Stats state
const stats = ref<MosDNSStats | null>(null)
const statsSearch = ref('')
const statsStatusFilter = ref('ALL')
const statsPaused = ref(false)
const clearingStats = ref(false)

// Execution logs state
const execLogs = ref<string[]>([])
const execLogSource = ref('')
const logsPaused = ref(false)
const clearingLogs = ref(false)

// Integration test results
const integrationReport = ref<{
  ok: boolean
  mode: string
  checkedAt: string
  checks: IntegrationCheck[]
} | null>(null)

const localDnsPresets = [
  { label: '阿里公共 DNS (DNS over HTTPS)', value: 'https://223.5.5.5/dns-query' },
  { label: '腾讯公共 DNS (DNS over HTTPS)', value: 'https://1.12.12.12/dns-query' },
  { label: '阿里公共 DNS (UDP 223.5.5.5)', value: 'udp://223.5.5.5:53' },
  { label: '腾讯公共 DNS (UDP 119.29.29.29)', value: 'udp://119.29.29.29:53' },
  { label: '360 安全 DNS (DNS over HTTPS)', value: 'https://doh.360.cn/dns-query' },
  { label: '114 公共 DNS (UDP 114.114.114.114)', value: 'udp://114.114.114.114:53' }
]

const remoteDnsPresets = [
  { label: 'Cloudflare DNS (DNS over HTTPS)', value: 'https://1.1.1.1/dns-query' },
  { label: 'Google DNS (DNS over HTTPS)', value: 'https://8.8.8.8/dns-query' },
  { label: 'Quad9 DNS (DNS over HTTPS)', value: 'https://9.9.9.9/dns-query' },
  { label: 'Cloudflare DNS (DNS over TLS)', value: 'tls://1.1.1.1:853' },
  { label: 'Google DNS (DNS over TLS)', value: 'tls://8.8.8.8:853' },
  { label: 'Cloudflare (UDP 1.1.1.1)', value: 'udp://1.1.1.1:53' }
]

const githubProxyPresets = [
  { label: '未指定', value: '' },
  { label: 'ghfast.top', value: 'https://ghfast.top' },
  { label: 'gh-proxy.com', value: 'https://gh-proxy.com' },
  { label: 'mirror.ghproxy.com', value: 'https://mirror.ghproxy.com' }
]

const updateCycleOptions = computed(() => [
  { value: 'daily', label: t('mosdns.cycle_daily') },
  { value: 'sunday', label: t('mosdns.cycle_sunday') },
  { value: 'monday', label: t('mosdns.cycle_monday') },
  { value: 'tuesday', label: t('mosdns.cycle_tuesday') },
  { value: 'wednesday', label: t('mosdns.cycle_wednesday') },
  { value: 'thursday', label: t('mosdns.cycle_thursday') },
  { value: 'friday', label: t('mosdns.cycle_friday') },
  { value: 'saturday', label: t('mosdns.cycle_saturday') }
])

const updateHours = Array.from({ length: 24 }, (_, i) => i)

const ruleTabs = computed<{ key: RuleKey; label: string; hint: string }[]>(() => [
  { key: 'whitelist', label: t('mosdns.rule_whitelist'), hint: t('mosdns.rule_hint_whitelist') },
  { key: 'blocklist', label: t('mosdns.rule_blocklist'), hint: t('mosdns.rule_hint_blocklist') },
  { key: 'greylist', label: t('mosdns.rule_greylist'), hint: t('mosdns.rule_hint_greylist') },
  { key: 'ddnslist', label: t('mosdns.rule_ddnslist'), hint: t('mosdns.rule_hint_ddnslist') },
  { key: 'hosts', label: t('mosdns.rule_hosts'), hint: t('mosdns.rule_hint_hosts') },
  { key: 'redirect', label: t('mosdns.rule_redirect'), hint: t('mosdns.rule_hint_redirect') },
  { key: 'ptrlist', label: t('mosdns.rule_ptrlist'), hint: t('mosdns.rule_hint_ptrlist') },
  { key: 'streaming', label: t('mosdns.rule_streaming'), hint: t('mosdns.rule_hint_streaming') }
])

const isRunning = computed(() => status.value?.activeState === 'active')
const currentRuleTab = computed(() => ruleTabs.value.find(r => r.key === activeRuleKey.value) || ruleTabs.value[0])
const currentRuleMeta = computed(() => rulesList.value.find(r => r.key === activeRuleKey.value))

function formatDnsLabel(addr: string): string {
  const found = [...localDnsPresets, ...remoteDnsPresets].find(p => p.value === addr)
  return found ? `${found.label} (${addr})` : addr
}

function addLocalDns(val?: string) {
  const target = (val ?? localDnsCustomInput.value).trim()
  if (!target) return
  if (!config.value.localDns.includes(target)) {
    config.value.localDns.push(target)
  }
  localDnsPresetPick.value = ''
  localDnsCustomInput.value = ''
}

function removeLocalDns(idx: number) {
  config.value.localDns.splice(idx, 1)
}

function addRemoteDns(val?: string) {
  const target = (val ?? remoteDnsCustomInput.value).trim()
  if (!target) return
  if (!config.value.remoteDns.includes(target)) {
    config.value.remoteDns.push(target)
  }
  remoteDnsPresetPick.value = ''
  remoteDnsCustomInput.value = ''
}

function removeRemoteDns(idx: number) {
  config.value.remoteDns.splice(idx, 1)
}

function addStreamDns() {
  const target = streamDnsInput.value.trim()
  if (!target) return
  if (!config.value.streamMediaDns.includes(target)) {
    config.value.streamMediaDns.push(target)
  }
  streamDnsInput.value = ''
}

function removeStreamDns(idx: number) {
  config.value.streamMediaDns.splice(idx, 1)
}

function addCfIp() {
  const target = cfIpInput.value.trim()
  if (!target) return
  if (!config.value.cloudflareIps.includes(target)) {
    config.value.cloudflareIps.push(target)
  }
  cfIpInput.value = ''
}

function removeCfIp(idx: number) {
  config.value.cloudflareIps.splice(idx, 1)
}

// Sparkline SVG path builders
function buildSparkPaths(values: number[], width = 220, height = 38): { line: string; area: string } {
  if (!values || values.length === 0) {
    const y = height - 4
    return {
      line: `M 0 ${y} L ${width} ${y}`,
      area: `M 0 ${y} L ${width} ${y} L ${width} ${height} L 0 ${height} Z`
    }
  }
  const pts = values.length === 1 ? [values[0], values[0]] : values
  const maxVal = Math.max(...pts, 1)
  const step = width / Math.max(pts.length - 1, 1)
  const coords = pts.map((v, i) => {
    const x = +(i * step).toFixed(1)
    const ratio = Math.max(0, Math.min(1, v / maxVal))
    const y = +(height - 4 - ratio * (height - 10)).toFixed(1)
    return { x, y }
  })
  const line = coords.map((p, i) => `${i === 0 ? 'M' : 'L'} ${p.x} ${p.y}`).join(' ')
  const area = `${line} L ${width} ${height} L 0 ${height} Z`
  return { line, area }
}

const sparkQps = computed(() => buildSparkPaths((stats.value?.history || []).map(p => p.qps)))
const sparkBlocked = computed(() => buildSparkPaths((stats.value?.history || []).map(p => p.blockedRate)))
const sparkCache = computed(() => buildSparkPaths((stats.value?.history || []).map(p => p.cacheRate)))
const sparkLatency = computed(() => buildSparkPaths((stats.value?.history || []).map(p => p.latencyMs)))

function topBarPercent(items: MosDNSTopItem[], count: number): number {
  const max = items.reduce((acc, it) => Math.max(acc, it.count), 1)
  return Math.max(6, Math.round((count / max) * 100))
}

function statusBadgeClass(st: string): string {
  switch (st) {
    case 'BLOCKED':
      return 'err'
    case 'CACHED':
    case 'HOSTS':
      return 'ok'
    case 'LOCAL':
    case 'DAE':
      return 'accent'
    case 'REMOTE':
      return 'warn'
    case 'ERROR':
      return 'err'
    default:
      return ''
  }
}

function formatNum(n?: number): string {
  if (n === undefined || n === null) return '0'
  return n.toLocaleString()
}

// API Loaders
async function fetchStatus(signal?: AbortSignal) {
  try {
    const res = await apiFetch('/api/mosdns/status', { signal })
    if (res.ok) {
      status.value = await res.json()
    }
  } catch (e: any) {
    if (e?.name !== 'AbortError') console.error(e)
  }
}

async function fetchConfig() {
  try {
    const res = await apiFetch('/api/mosdns/config')
    if (res.ok) {
      const data = await res.json()
      if (data.config) {
        config.value = { ...config.value, ...data.config }
      }
      generatedYaml.value = data.generatedYaml || ''
    }
  } catch (e) {
    console.error(e)
  }
}

async function fetchRules() {
  try {
    const res = await apiFetch('/api/mosdns/rules')
    if (res.ok) {
      const data = await res.json()
      rulesList.value = data.rules || []
      const drafts: Record<string, string> = {}
      for (const item of rulesList.value) {
        drafts[item.key] = item.content || ''
      }
      ruleDrafts.value = drafts
    }
  } catch (e) {
    console.error(e)
  }
}

async function fetchGeoData() {
  try {
    const res = await apiFetch('/api/mosdns/geodata')
    if (res.ok) {
      const data = await res.json()
      if (data.config) geoConfig.value = data.config
      geoFiles.value = data.files || []
    }
  } catch (e) {
    console.error(e)
  }
}

async function fetchStats(signal?: AbortSignal) {
  try {
    const params = new URLSearchParams({ limit: '120' })
    if (statsSearch.value.trim()) params.set('q', statsSearch.value.trim())
    if (statsStatusFilter.value && statsStatusFilter.value !== 'ALL') params.set('status', statsStatusFilter.value)
    const res = await apiFetch(`/api/mosdns/stats?${params.toString()}`, { signal })
    if (res.ok) {
      stats.value = await res.json()
    }
  } catch (e: any) {
    if (e?.name !== 'AbortError') console.error(e)
  }
}

async function fetchExecLogs(signal?: AbortSignal) {
  try {
    const res = await apiFetch('/api/mosdns/logs?lines=300', { signal })
    if (res.ok) {
      const data = await res.json()
      execLogs.value = data.lines || []
      execLogSource.value = data.source || data.logFile || ''
    }
  } catch (e: any) {
    if (e?.name !== 'AbortError') console.error(e)
  }
}

async function loadInitial() {
  loading.value = true
  await Promise.all([fetchStatus(), fetchConfig(), fetchRules(), fetchGeoData()])
  loading.value = false
}

// Actions
async function saveConfig(saveOnly: boolean) {
  saving.value = true
  try {
    const res = await apiFetch('/api/mosdns/config', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ config: config.value, saveOnly })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      if (data.generatedYaml) generatedYaml.value = data.generatedYaml
      if (data.status) status.value = data.status
      hasUnsavedChanges.value = false
      if (data.warning) {
        toast.warn(data.message || data.warning)
      } else {
        toast.success(data.message || t('mosdns.toast_saved'))
      }
      await fetchStatus()
    } else {
      toast.error(data.error || t('mosdns.toast_save_failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    saving.value = false
  }
}

async function resetConfig() {
  const ok = await askConfirm(t('mosdns.confirm_reset'), t('mosdns.reset_btn'))
  if (!ok) return
  try {
    const res = await apiFetch('/api/mosdns/config/reset', { method: 'POST' })
    const data = await res.json()
    if (res.ok && data.ok) {
      if (data.config) config.value = data.config
      if (data.generatedYaml) generatedYaml.value = data.generatedYaml
      toast.success(data.message || t('mosdns.toast_reset_ok'))
    } else {
      toast.error(data.error || t('common.failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  }
}

async function runServiceAction(action: 'start' | 'stop' | 'restart') {
  serviceBusy.value = true
  try {
    const res = await apiFetch('/api/mosdns/service', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      if (data.status) status.value = data.status
      toast.success(data.message)
    } else {
      toast.error(data.error || t('common.failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    serviceBusy.value = false
  }
}

async function installMosDNS() {
  installing.value = true
  try {
    const res = await apiFetch('/api/mosdns/install', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ githubProxy: geoConfig.value.githubProxy })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      toast.success(data.message)
      await loadInitial()
    } else {
      toast.error(data.error || t('common.failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    installing.value = false
  }
}

async function flushCache() {
  flushingCache.value = true
  try {
    const res = await apiFetch('/api/mosdns/cache/flush', { method: 'POST' })
    const data = await res.json()
    if (res.ok && data.ok) {
      toast.success(data.message)
    } else {
      toast.error(data.error || t('common.failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    flushingCache.value = false
  }
}

async function saveActiveRule(apply: boolean) {
  savingRule.value = true
  try {
    const key = activeRuleKey.value
    const res = await apiFetch('/api/mosdns/rules', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ key, content: ruleDrafts.value[key] || '', apply })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      toast.success(data.message)
      await fetchRules()
      if (apply) await fetchStatus()
    } else {
      toast.error(data.error || t('common.failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    savingRule.value = false
  }
}

async function saveGeoSettings() {
  savingGeo.value = true
  try {
    const res = await apiFetch('/api/mosdns/geodata/config', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(geoConfig.value)
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      toast.success(data.message)
    } else {
      toast.error(data.error || t('common.failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    savingGeo.value = false
  }
}

async function triggerGeoUpdate() {
  updatingGeo.value = true
  geoUpdateLogs.value = []
  try {
    const res = await apiFetch('/api/mosdns/geodata/update', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(geoConfig.value)
    })
    const data = await res.json()
    if (data.result?.logs) geoUpdateLogs.value = data.result.logs
    if (data.config) geoConfig.value = data.config
    if (data.files) geoFiles.value = data.files
    if (res.ok && data.result?.success) {
      toast.success(data.result.message)
    } else {
      toast.warn(data.result?.message || data.error || t('common.failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    updatingGeo.value = false
  }
}

async function clearQueryStats() {
  clearingStats.value = true
  try {
    const res = await apiFetch('/api/mosdns/stats/clear', { method: 'POST' })
    const data = await res.json()
    if (res.ok && data.ok) {
      toast.success(data.message)
      await fetchStats()
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    clearingStats.value = false
  }
}

async function clearExecLogs() {
  clearingLogs.value = true
  try {
    const res = await apiFetch('/api/mosdns/logs/clear', { method: 'POST' })
    const data = await res.json()
    if (res.ok && data.ok) {
      execLogs.value = []
      toast.success(data.message)
    } else {
      toast.error(data.error || t('common.failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    clearingLogs.value = false
  }
}

async function runIntegrationTest() {
  testingIntegration.value = true
  try {
    const res = await apiFetch('/api/mosdns/test-integration', { method: 'POST' })
    const data = await res.json()
    if (res.ok) {
      integrationReport.value = data
      if (data.ok) {
        toast.success(t('mosdns.test_all_pass'))
      } else {
        toast.warn(t('mosdns.test_has_issues'))
      }
    } else {
      toast.error(data.error || t('common.failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    testingIntegration.value = false
  }
}

function resetStatsFilters() {
  statsSearch.value = ''
  statsStatusFilter.value = 'ALL'
  statsPaused.value = false
  void fetchStats()
}

watch(activeTab, (tab) => {
  if (tab === 'stats') void fetchStats()
  if (tab === 'logs') void fetchExecLogs()
  if (tab === 'rules' && rulesList.value.length === 0) void fetchRules()
  if (tab === 'geodata' && geoFiles.value.length === 0) void fetchGeoData()
})

watch([statsSearch, statsStatusFilter], () => {
  if (activeTab.value === 'stats') void fetchStats()
})

// 5-second visibility-aware polling for stats & execution logs
useVisibilityPolling(
  async (signal) => {
    if (activeTab.value === 'stats' && !statsPaused.value) {
      await fetchStats(signal)
    } else if (activeTab.value === 'logs' && !logsPaused.value) {
      await fetchExecLogs(signal)
    } else if (activeTab.value === 'settings') {
      await fetchStatus(signal)
    }
  },
  { intervalMs: 5000, immediate: false }
)

onMounted(() => {
  void loadInitial()
})

onUnmounted(() => {
  hasUnsavedChanges.value = false
})
</script>

<template>
  <div class="ui-page">
    <!-- Top Page Header -->
    <header class="ui-header">
      <div class="ui-header-title">
        <Database :size="16" class="t-accent" />
        <h1>MosDNS</h1>
        <span v-if="status?.version" class="ui-badge mono">{{ status.version }}</span>
        <span class="ui-header-meta">{{ t('mosdns.subtitle') }}</span>
      </div>

      <div class="ui-header-actions">
        <span v-if="status" class="ui-badge" :class="isRunning ? 'ok' : 'err'">
          <span class="ui-dot" :class="isRunning ? 'ok' : 'err'"></span>
          {{ isRunning ? t('mosdns.status_running') : t('mosdns.status_stopped') }}
        </span>
        <span v-if="status?.daeLinked" class="ui-badge accent" :title="status.daeLinkDetail">
          <Link2 :size="11" />
          {{ t('mosdns.dae_linked_badge') }}
        </span>

        <button
          v-if="status?.installed"
          type="button"
          class="ui-btn sm"
          :disabled="testingIntegration"
          @click="runIntegrationTest"
        >
          <ShieldCheck :size="13" :class="{ spin: testingIntegration }" />
          <span>{{ testingIntegration ? t('mosdns.testing') : t('mosdns.test_integration') }}</span>
        </button>

        <button
          v-if="status?.installed && isRunning && config.apiEnabled"
          type="button"
          class="ui-btn sm"
          :disabled="flushingCache"
          @click="flushCache"
        >
          <Zap :size="13" />
          <span>{{ t('mosdns.flush_cache') }}</span>
        </button>

        <div v-if="status?.installed" class="mos-svc-group">
          <button
            v-if="!isRunning"
            type="button"
            class="ui-btn sm primary"
            :disabled="serviceBusy"
            @click="runServiceAction('start')"
          >
            <Play :size="12" />
            <span>{{ t('mosdns.action_start') }}</span>
          </button>
          <button
            v-else
            type="button"
            class="ui-btn sm"
            :disabled="serviceBusy"
            @click="runServiceAction('restart')"
          >
            <RotateCw :size="12" :class="{ spin: serviceBusy }" />
            <span>{{ t('mosdns.action_restart') }}</span>
          </button>
          <button
            v-if="isRunning"
            type="button"
            class="ui-btn sm danger"
            :disabled="serviceBusy"
            @click="runServiceAction('stop')"
          >
            <Square :size="12" />
            <span>{{ t('mosdns.action_stop') }}</span>
          </button>
        </div>
      </div>
    </header>

    <!-- Main 5-Tab Bar -->
    <div class="ui-subbar">
      <div class="ui-tabs" role="tablist">
        <button type="button" role="tab" :class="{ active: activeTab === 'settings' }" @click="activeTab = 'settings'">
          <Settings2 :size="14" />
          <span>{{ t('mosdns.tab_settings') }}</span>
        </button>
        <button type="button" role="tab" :class="{ active: activeTab === 'rules' }" @click="activeTab = 'rules'">
          <ListFilter :size="14" />
          <span>{{ t('mosdns.tab_rules') }}</span>
        </button>
        <button type="button" role="tab" :class="{ active: activeTab === 'geodata' }" @click="activeTab = 'geodata'">
          <RefreshCw :size="14" />
          <span>{{ t('mosdns.tab_geodata') }}</span>
        </button>
        <button type="button" role="tab" :class="{ active: activeTab === 'stats' }" @click="activeTab = 'stats'">
          <BarChart3 :size="14" />
          <span>{{ t('mosdns.tab_stats') }}</span>
        </button>
        <button type="button" role="tab" :class="{ active: activeTab === 'logs' }" @click="activeTab = 'logs'">
          <Terminal :size="14" />
          <span>{{ t('mosdns.tab_logs') }}</span>
        </button>
      </div>
    </div>

    <!-- Scrollable Body -->
    <div class="ui-body">
      <!-- Not Installed Banner -->
      <div v-if="!loading && status && !status.installed" class="ui-alert warn mos-install-banner">
        <AlertTriangle :size="16" />
        <div class="mos-install-copy">
          <div class="t-title">{{ t('mosdns.not_installed_title') }}</div>
          <div class="t-small t-muted">{{ t('mosdns.not_installed_desc') }}</div>
        </div>
        <button type="button" class="ui-btn primary" :disabled="installing" @click="installMosDNS">
          <Download :size="14" :class="{ spin: installing }" />
          <span>{{ installing ? t('mosdns.installing') : t('mosdns.install_now') }}</span>
        </button>
      </div>

      <!-- Integration Test Report Drawer Card -->
      <div v-if="integrationReport" class="ui-panel">
        <div class="ui-panel-head">
          <ShieldCheck :size="15" :class="integrationReport.ok ? 't-ok' : 't-warn'" />
          <span class="ui-panel-title">{{ t('mosdns.integration_report_title') }}</span>
          <span class="ui-badge" :class="integrationReport.ok ? 'ok' : 'warn'">
            {{ integrationReport.ok ? t('mosdns.test_all_pass') : t('mosdns.test_has_issues') }}
          </span>
          <span class="ui-panel-meta mono">{{ integrationReport.checkedAt }}</span>
          <div class="ui-panel-tools">
            <button type="button" class="ui-btn icon sm ghost" @click="integrationReport = null">
              <X :size="14" />
            </button>
          </div>
        </div>
        <div class="ui-panel-body mos-checks-grid">
          <div v-for="chk in integrationReport.checks" :key="chk.id" class="mos-check-item">
            <div class="mos-check-top">
              <CheckCircle2 v-if="chk.status === 'pass'" :size="14" class="t-ok" />
              <AlertTriangle v-else-if="chk.status === 'warn'" :size="14" class="t-warn" />
              <XCircle v-else :size="14" class="t-err" />
              <span class="t-body mos-check-name">{{ chk.name }}</span>
              <span v-if="chk.latencyMs !== undefined" class="ui-badge mono">{{ chk.latencyMs }} ms</span>
            </div>
            <div class="t-caption mono mos-check-detail">{{ chk.detail }}</div>
          </div>
        </div>
      </div>

      <!-- ==================== TAB 1: 基本设置 ==================== -->
      <template v-if="activeTab === 'settings'">
        <!-- Runtime Status Strip -->
        <div v-if="status" class="ui-stats">
          <div class="ui-stat">
            <span class="ui-stat-label">{{ t('mosdns.card_service') }}</span>
            <span class="ui-stat-value">
              <span class="ui-dot" :class="isRunning ? 'ok' : 'err'"></span>
              <span :class="isRunning ? 't-ok' : 't-err'">
                {{ isRunning ? t('mosdns.status_running') : t('mosdns.status_stopped') }}
              </span>
            </span>
            <span class="ui-stat-sub mono">PID {{ status.mainPid || '—' }} · {{ status.uptime || '-' }}</span>
          </div>
          <div class="ui-stat">
            <span class="ui-stat-label">{{ t('mosdns.card_listen') }}</span>
            <span class="ui-stat-value mono">{{ status.listenAddr }}:{{ status.listenPort }}</span>
            <span class="ui-stat-sub mono">{{ status.memoryFormatted || '0 B' }} · {{ status.initSystem }}</span>
          </div>
          <div class="ui-stat">
            <span class="ui-stat-label">{{ t('mosdns.card_dae_link') }}</span>
            <span class="ui-stat-value">
              <span class="ui-dot" :class="status.daeLinked ? 'ok' : 'warn'"></span>
              <span>{{ status.daeLinked ? t('mosdns.dae_linked_badge') : t('mosdns.dae_unlinked_badge') }}</span>
            </span>
            <span class="ui-stat-sub" :title="status.daeLinkDetail">{{ status.daeLinkDetail }}</span>
          </div>
          <div class="ui-stat">
            <span class="ui-stat-label">{{ t('mosdns.card_api') }}</span>
            <span class="ui-stat-value mono">{{ status.apiEnabled ? status.apiAddress : t('mosdns.disabled') }}</span>
            <span class="ui-stat-sub" :class="status.apiReachable ? 't-ok' : 't-muted'">
              {{ status.apiReachable ? t('mosdns.api_reachable') : t('mosdns.api_unreachable') }}
            </span>
          </div>
        </div>

        <!-- Settings Form Panel -->
        <section class="ui-panel">
          <div class="ui-panel-head">
            <div class="ui-seg" role="tablist">
              <button type="button" :class="{ active: settingsSubTab === 'basic' }" @click="settingsSubTab = 'basic'">
                {{ t('mosdns.sub_basic') }}
              </button>
              <button type="button" :class="{ active: settingsSubTab === 'advanced' }" @click="settingsSubTab = 'advanced'">
                {{ t('mosdns.sub_advanced') }}
              </button>
              <button type="button" :class="{ active: settingsSubTab === 'cloudflare' }" @click="settingsSubTab = 'cloudflare'">
                {{ t('mosdns.sub_cloudflare') }}
              </button>
              <button type="button" :class="{ active: settingsSubTab === 'api' }" @click="settingsSubTab = 'api'">
                {{ t('mosdns.sub_api') }}
              </button>
            </div>
            <div class="ui-panel-tools">
              <button
                v-if="config.configMode === 'preset'"
                type="button"
                class="ui-btn sm ghost"
                @click="showYamlPreview = !showYamlPreview"
              >
                <FileCode2 :size="13" />
                <span>{{ showYamlPreview ? t('mosdns.hide_yaml') : t('mosdns.preview_yaml') }}</span>
              </button>
            </div>
          </div>

          <!-- Sub-tab 1: 基本选项 -->
          <div v-if="settingsSubTab === 'basic'" class="ui-panel-body mos-form">
            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_enabled') }}</div>
              <div class="mos-form-ctrl">
                <label class="ui-switch">
                  <input v-model="config.enabled" type="checkbox" />
                  <span class="track"></span>
                </label>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_config_mode') }}</div>
              <div class="mos-form-ctrl">
                <select v-model="config.configMode" class="ui-select mos-ctrl-md">
                  <option value="preset">{{ t('mosdns.mode_preset') }}</option>
                  <option value="custom">{{ t('mosdns.mode_custom') }}</option>
                </select>
              </div>
            </div>

            <!-- Custom YAML Editor when configMode === 'custom' -->
            <template v-if="config.configMode === 'custom'">
              <div class="mos-form-row mos-form-row-top">
                <div class="mos-form-label">config.yaml</div>
                <div class="mos-form-ctrl mos-ctrl-full">
                  <textarea
                    v-model="config.customYaml"
                    class="ui-textarea mono mos-code-area"
                    rows="18"
                    spellcheck="false"
                  ></textarea>
                  <span class="ui-hint">{{ t('mosdns.custom_yaml_hint') }}</span>
                </div>
              </div>
            </template>

            <!-- Preset Basic Fields -->
            <template v-else>
              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_dae_mode') }}</div>
                <div class="mos-form-ctrl">
                  <select v-model="config.daeIntegrationMode" class="ui-select mos-ctrl-lg">
                    <option value="dae_upstream">{{ t('mosdns.dae_mode_upstream') }}</option>
                    <option value="dae_frontend">{{ t('mosdns.dae_mode_frontend') }}</option>
                    <option value="standalone">{{ t('mosdns.dae_mode_standalone') }}</option>
                  </select>
                  <span class="ui-hint">
                    {{
                      config.daeIntegrationMode === 'dae_upstream'
                        ? t('mosdns.dae_mode_upstream_hint')
                        : config.daeIntegrationMode === 'dae_frontend'
                          ? t('mosdns.dae_mode_frontend_hint')
                          : t('mosdns.dae_mode_standalone_hint')
                    }}
                  </span>
                </div>
              </div>

              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_listen_port') }}</div>
                <div class="mos-form-ctrl">
                  <input v-model.number="config.listenPort" type="number" min="1" max="65535" class="ui-input mono mos-ctrl-md" />
                </div>
              </div>

              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_listen_addr') }}</div>
                <div class="mos-form-ctrl">
                  <input v-model="config.listenAddr" type="text" class="ui-input mono mos-ctrl-md" placeholder="0.0.0.0" />
                </div>
              </div>

              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_log_level') }}</div>
                <div class="mos-form-ctrl">
                  <select v-model="config.logLevel" class="ui-select mos-ctrl-md">
                    <option value="debug">Debug</option>
                    <option value="info">Info</option>
                    <option value="warn">Warn</option>
                    <option value="error">{{ t('mosdns.log_level_error') }}</option>
                  </select>
                </div>
              </div>

              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_log_file') }}</div>
                <div class="mos-form-ctrl">
                  <input v-model="config.logFile" type="text" class="ui-input mono mos-ctrl-md" placeholder="/var/log/mosdns.log" />
                </div>
              </div>

              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_log_size') }}</div>
                <div class="mos-form-ctrl">
                  <input v-model.number="config.logMaxSizeMb" type="number" min="1" max="50" class="ui-input mono mos-ctrl-sm" />
                  <span class="ui-hint">{{ t('mosdns.field_log_size_hint') }}</span>
                </div>
              </div>

              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_dns_forward') }}</div>
                <div class="mos-form-ctrl">
                  <label class="ui-switch">
                    <input v-model="config.dnsForward" type="checkbox" />
                    <span class="track"></span>
                  </label>
                  <span class="ui-hint">{{ t('mosdns.field_dns_forward_hint') }}</span>
                </div>
              </div>

              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_dns_redirect') }}</div>
                <div class="mos-form-ctrl">
                  <label class="ui-switch">
                    <input v-model="config.dnsRedirect" type="checkbox" />
                    <span class="track"></span>
                  </label>
                  <span class="ui-hint">{{ t('mosdns.field_dns_redirect_hint') }}</span>
                </div>
              </div>

              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_local_ipv4') }}</div>
                <div class="mos-form-ctrl">
                  <label class="ui-switch">
                    <input v-model="config.localPreferIpv4" type="checkbox" />
                    <span class="track"></span>
                  </label>
                  <span class="ui-hint">{{ t('mosdns.field_local_ipv4_hint') }}</span>
                </div>
              </div>

              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_remote_ipv4') }}</div>
                <div class="mos-form-ctrl">
                  <label class="ui-switch">
                    <input v-model="config.remotePreferIpv4" type="checkbox" />
                    <span class="track"></span>
                  </label>
                  <span class="ui-hint">{{ t('mosdns.field_remote_ipv4_hint') }}</span>
                </div>
              </div>

              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_custom_local_dns') }}</div>
                <div class="mos-form-ctrl">
                  <label class="ui-switch">
                    <input v-model="config.customLocalDns" type="checkbox" />
                    <span class="track"></span>
                  </label>
                  <span class="ui-hint">{{ t('mosdns.field_custom_local_dns_hint') }}</span>
                </div>
              </div>

              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_apple_opt') }}</div>
                <div class="mos-form-ctrl">
                  <label class="ui-switch">
                    <input v-model="config.appleOptimization" type="checkbox" />
                    <span class="track"></span>
                  </label>
                  <span class="ui-hint">{{ t('mosdns.field_apple_opt_hint') }}</span>
                </div>
              </div>

              <!-- Domestic DNS Servers Dynamic List -->
              <div v-if="config.customLocalDns" class="mos-form-row mos-form-row-top">
                <div class="mos-form-label">{{ t('mosdns.field_local_dns') }}</div>
                <div class="mos-form-ctrl mos-list-col">
                  <div v-for="(srv, idx) in config.localDns" :key="srv + idx" class="mos-dyn-item">
                    <span class="mono mos-dyn-text">{{ formatDnsLabel(srv) }}</span>
                    <button type="button" class="ui-btn icon sm ghost" @click="removeLocalDns(idx)">
                      <X :size="13" />
                    </button>
                  </div>
                  <div class="mos-dyn-add">
                    <select
                      v-model="localDnsPresetPick"
                      class="ui-select mos-ctrl-md"
                      @change="localDnsPresetPick && addLocalDns(localDnsPresetPick)"
                    >
                      <option value="">{{ t('mosdns.select_preset_ph') }}</option>
                      <option v-for="p in localDnsPresets" :key="p.value" :value="p.value">{{ p.label }}</option>
                    </select>
                    <input
                      v-model="localDnsCustomInput"
                      type="text"
                      class="ui-input mono mos-ctrl-sm"
                      :placeholder="t('mosdns.custom_dns_ph')"
                      @keyup.enter="addLocalDns()"
                    />
                    <button type="button" class="ui-btn sm" @click="addLocalDns()">
                      <Plus :size="13" />
                      <span>{{ t('common.add') }}</span>
                    </button>
                  </div>
                </div>
              </div>

              <!-- Remote DNS Servers Dynamic List -->
              <div class="mos-form-row mos-form-row-top">
                <div class="mos-form-label">{{ t('mosdns.field_remote_dns') }}</div>
                <div class="mos-form-ctrl mos-list-col">
                  <div v-for="(srv, idx) in config.remoteDns" :key="srv + idx" class="mos-dyn-item">
                    <span class="mono mos-dyn-text">{{ formatDnsLabel(srv) }}</span>
                    <button type="button" class="ui-btn icon sm ghost" @click="removeRemoteDns(idx)">
                      <X :size="13" />
                    </button>
                  </div>
                  <div class="mos-dyn-add">
                    <select
                      v-model="remoteDnsPresetPick"
                      class="ui-select mos-ctrl-md"
                      @change="remoteDnsPresetPick && addRemoteDns(remoteDnsPresetPick)"
                    >
                      <option value="">{{ t('mosdns.select_preset_ph') }}</option>
                      <option v-for="p in remoteDnsPresets" :key="p.value" :value="p.value">{{ p.label }}</option>
                    </select>
                    <input
                      v-model="remoteDnsCustomInput"
                      type="text"
                      class="ui-input mono mos-ctrl-sm"
                      :placeholder="t('mosdns.custom_dns_ph')"
                      @keyup.enter="addRemoteDns()"
                    />
                    <button type="button" class="ui-btn sm" @click="addRemoteDns()">
                      <Plus :size="13" />
                      <span>{{ t('common.add') }}</span>
                    </button>
                  </div>
                </div>
              </div>

              <div class="mos-form-row">
                <div class="mos-form-label">{{ t('mosdns.field_bootstrap_dns') }}</div>
                <div class="mos-form-ctrl">
                  <input v-model="config.bootstrapDns" type="text" class="ui-input mono mos-ctrl-md" placeholder="223.5.5.5" />
                  <span class="ui-hint">{{ t('mosdns.field_bootstrap_dns_hint') }}</span>
                </div>
              </div>
            </template>
          </div>

          <!-- Sub-tab 2: 高级选项 -->
          <div v-else-if="settingsSubTab === 'advanced'" class="ui-panel-body mos-form">
            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_concurrent') }}</div>
              <div class="mos-form-ctrl">
                <input v-model.number="config.concurrent" type="number" min="1" max="4" class="ui-input mono mos-ctrl-sm" />
                <span class="ui-hint">{{ t('mosdns.field_concurrent_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_cache_size') }}</div>
              <div class="mos-form-ctrl">
                <input v-model.number="config.cacheSize" type="number" min="0" max="200000" class="ui-input mono mos-ctrl-md" />
                <span class="ui-hint">{{ t('mosdns.field_cache_size_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_lazy_ttl') }}</div>
              <div class="mos-form-ctrl">
                <input v-model.number="config.lazyCacheTtl" type="number" min="0" max="604800" class="ui-input mono mos-ctrl-md" />
                <span class="ui-hint">{{ t('mosdns.field_lazy_ttl_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_dump_cache') }}</div>
              <div class="mos-form-ctrl">
                <label class="ui-switch">
                  <input v-model="config.dumpCache" type="checkbox" />
                  <span class="track"></span>
                </label>
                <span class="ui-hint">{{ t('mosdns.field_dump_cache_hint') }}</span>
              </div>
            </div>

            <div v-if="config.dumpCache" class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_dump_interval') }}</div>
              <div class="mos-form-ctrl">
                <input v-model.number="config.dumpInterval" type="number" min="60" max="86400" class="ui-input mono mos-ctrl-sm" />
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_ttl_clamp') }}</div>
              <div class="mos-form-ctrl mos-inline-pair">
                <input v-model.number="config.minimalTtl" type="number" min="0" class="ui-input mono mos-ctrl-sm" :placeholder="t('mosdns.min_ttl')" />
                <span class="t-muted">~</span>
                <input v-model.number="config.maximumTtl" type="number" min="0" class="ui-input mono mos-ctrl-sm" :placeholder="t('mosdns.max_ttl')" />
                <span class="ui-hint">{{ t('mosdns.field_ttl_clamp_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_reject_qtype65') }}</div>
              <div class="mos-form-ctrl">
                <label class="ui-switch">
                  <input v-model="config.rejectQtype65" type="checkbox" />
                  <span class="track"></span>
                </label>
                <span class="ui-hint">{{ t('mosdns.field_reject_qtype65_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_reject_aaaa') }}</div>
              <div class="mos-form-ctrl">
                <label class="ui-switch">
                  <input v-model="config.rejectAaaa" type="checkbox" />
                  <span class="track"></span>
                </label>
                <span class="ui-hint">{{ t('mosdns.field_reject_aaaa_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_block_doh_canary') }}</div>
              <div class="mos-form-ctrl">
                <label class="ui-switch">
                  <input v-model="config.blockDohCanary" type="checkbox" />
                  <span class="track"></span>
                </label>
                <span class="ui-hint">{{ t('mosdns.field_block_doh_canary_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_adblock') }}</div>
              <div class="mos-form-ctrl">
                <label class="ui-switch">
                  <input v-model="config.enableAdblock" type="checkbox" />
                  <span class="track"></span>
                </label>
                <span class="ui-hint">{{ t('mosdns.field_adblock_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_ecs') }}</div>
              <div class="mos-form-ctrl">
                <label class="ui-switch">
                  <input v-model="config.enableEcs" type="checkbox" />
                  <span class="track"></span>
                </label>
                <input
                  v-if="config.enableEcs"
                  v-model="config.ecsIp"
                  type="text"
                  class="ui-input mono mos-ctrl-md"
                  placeholder="1.2.4.0/24"
                />
              </div>
            </div>

            <div class="mos-form-row mos-form-row-top">
              <div class="mos-form-label">{{ t('mosdns.field_stream_dns') }}</div>
              <div class="mos-form-ctrl mos-list-col">
                <div v-for="(srv, idx) in config.streamMediaDns" :key="srv + idx" class="mos-dyn-item">
                  <span class="mono mos-dyn-text">{{ srv }}</span>
                  <button type="button" class="ui-btn icon sm ghost" @click="removeStreamDns(idx)">
                    <X :size="13" />
                  </button>
                </div>
                <div class="mos-dyn-add">
                  <input
                    v-model="streamDnsInput"
                    type="text"
                    class="ui-input mono mos-ctrl-md"
                    placeholder="https://1.1.1.1/dns-query"
                    @keyup.enter="addStreamDns"
                  />
                  <button type="button" class="ui-btn sm" @click="addStreamDns">
                    <Plus :size="13" />
                    <span>{{ t('common.add') }}</span>
                  </button>
                </div>
                <span class="ui-hint">{{ t('mosdns.field_stream_dns_hint') }}</span>
              </div>
            </div>
          </div>

          <!-- Sub-tab 3: Cloudflare 选项 -->
          <div v-else-if="settingsSubTab === 'cloudflare'" class="ui-panel-body mos-form">
            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_cf_enabled') }}</div>
              <div class="mos-form-ctrl">
                <label class="ui-switch">
                  <input v-model="config.cloudflareEnabled" type="checkbox" />
                  <span class="track"></span>
                </label>
                <span class="ui-hint">{{ t('mosdns.field_cf_enabled_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row mos-form-row-top">
              <div class="mos-form-label">{{ t('mosdns.field_cf_ips') }}</div>
              <div class="mos-form-ctrl mos-list-col">
                <div v-for="(ip, idx) in config.cloudflareIps" :key="ip + idx" class="mos-dyn-item">
                  <span class="mono mos-dyn-text">{{ ip }}</span>
                  <button type="button" class="ui-btn icon sm ghost" @click="removeCfIp(idx)">
                    <X :size="13" />
                  </button>
                </div>
                <div class="mos-dyn-add">
                  <input
                    v-model="cfIpInput"
                    type="text"
                    class="ui-input mono mos-ctrl-md"
                    placeholder="104.16.132.229"
                    @keyup.enter="addCfIp"
                  />
                  <button type="button" class="ui-btn sm" @click="addCfIp">
                    <Plus :size="13" />
                    <span>{{ t('common.add') }}</span>
                  </button>
                </div>
                <span class="ui-hint">{{ t('mosdns.field_cf_ips_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row mos-form-row-top">
              <div class="mos-form-label">{{ t('mosdns.field_cf_cidrs') }}</div>
              <div class="mos-form-ctrl mos-ctrl-full">
                <textarea v-model="config.cloudflareCidrs" class="ui-textarea mono" rows="10" spellcheck="false"></textarea>
                <span class="ui-hint">{{ t('mosdns.field_cf_cidrs_hint') }}</span>
              </div>
            </div>
          </div>

          <!-- Sub-tab 4: API 选项 -->
          <div v-else class="ui-panel-body mos-form">
            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_api_enabled') }}</div>
              <div class="mos-form-ctrl">
                <label class="ui-switch">
                  <input v-model="config.apiEnabled" type="checkbox" />
                  <span class="track"></span>
                </label>
                <span class="ui-hint">{{ t('mosdns.field_api_enabled_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_api_addr') }}</div>
              <div class="mos-form-ctrl">
                <input v-model="config.apiAddress" type="text" class="ui-input mono mos-ctrl-md" placeholder="127.0.0.1:8338" />
                <span class="ui-hint">{{ t('mosdns.field_api_addr_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_query_log') }}</div>
              <div class="mos-form-ctrl">
                <label class="ui-switch">
                  <input v-model="config.enableQueryLog" type="checkbox" />
                  <span class="track"></span>
                </label>
                <span class="ui-hint">{{ t('mosdns.field_query_log_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.field_cache_ops') }}</div>
              <div class="mos-form-ctrl">
                <button type="button" class="ui-btn" :disabled="flushingCache || !isRunning" @click="flushCache">
                  <Zap :size="14" />
                  <span>{{ t('mosdns.flush_cache') }}</span>
                </button>
                <span class="ui-hint">{{ t('mosdns.field_cache_ops_hint') }}</span>
              </div>
            </div>
          </div>

          <!-- Generated YAML Preview -->
          <div v-if="showYamlPreview && config.configMode === 'preset'" class="mos-yaml-preview">
            <div class="t-caption mono mos-yaml-head">{{ status?.configPath || '/usr/local/etc/mosdns/config.yaml' }}</div>
            <pre class="ui-code mos-yaml-code">{{ generatedYaml }}</pre>
          </div>

          <!-- Bottom Action Bar -->
          <div class="mos-action-bar">
            <button type="button" class="ui-btn" :disabled="saving" @click="resetConfig">
              <RotateCcw :size="13" />
              <span>{{ t('mosdns.reset_btn') }}</span>
            </button>
            <button type="button" class="ui-btn" :disabled="saving" @click="saveConfig(true)">
              <Save :size="13" />
              <span>{{ t('common.save') }}</span>
            </button>
            <button type="button" class="ui-btn primary" :disabled="saving" @click="saveConfig(false)">
              <Sparkles :size="13" :class="{ spin: saving }" />
              <span>{{ saving ? t('common.saving') : t('mosdns.save_apply') }}</span>
            </button>
          </div>
        </section>
      </template>

      <!-- ==================== TAB 2: 规则列表 ==================== -->
      <template v-else-if="activeTab === 'rules'">
        <section class="ui-panel">
          <div class="ui-panel-head">
            <span class="ui-panel-title">{{ t('mosdns.rules_title') }}</span>
            <span class="ui-panel-meta">{{ t('mosdns.rules_subtitle') }}</span>
          </div>

          <div class="mos-rule-tabs">
            <button
              v-for="rt in ruleTabs"
              :key="rt.key"
              type="button"
              class="mos-rule-tab-btn"
              :class="{ active: activeRuleKey === rt.key }"
              @click="activeRuleKey = rt.key"
            >
              <span>{{ rt.label }}</span>
              <span class="ui-count">{{ rulesList.find(r => r.key === rt.key)?.entryCount ?? 0 }}</span>
            </button>
          </div>

          <div class="ui-panel-body mos-rule-body">
            <textarea
              v-model="ruleDrafts[activeRuleKey]"
              class="ui-textarea mono mos-rule-editor"
              rows="18"
              spellcheck="false"
            ></textarea>

            <div class="mos-rule-foot-meta">
              <span class="t-small t-warn">{{ currentRuleTab.hint }}</span>
              <span v-if="currentRuleMeta" class="t-caption mono">{{ currentRuleMeta.path }}</span>
            </div>
          </div>

          <div class="mos-action-bar">
            <button type="button" class="ui-btn" :disabled="savingRule" @click="saveActiveRule(false)">
              <Save :size="13" />
              <span>{{ t('common.save') }}</span>
            </button>
            <button type="button" class="ui-btn primary" :disabled="savingRule" @click="saveActiveRule(true)">
              <Sparkles :size="13" :class="{ spin: savingRule }" />
              <span>{{ savingRule ? t('common.saving') : t('mosdns.save_apply') }}</span>
            </button>
          </div>
        </section>
      </template>

      <!-- ==================== TAB 3: 更新数据库 ==================== -->
      <template v-else-if="activeTab === 'geodata'">
        <section class="ui-panel">
          <div class="ui-panel-head">
            <span class="ui-panel-title">{{ t('mosdns.geo_title') }}</span>
            <span class="ui-panel-meta">{{ t('mosdns.geo_subtitle') }}</span>
          </div>

          <div class="ui-panel-body mos-form">
            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.geo_auto_update') }}</div>
              <div class="mos-form-ctrl">
                <label class="ui-switch">
                  <input v-model="geoConfig.autoUpdate" type="checkbox" />
                  <span class="track"></span>
                </label>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.geo_cycle') }}</div>
              <div class="mos-form-ctrl">
                <select v-model="geoConfig.updateCycle" class="ui-select mos-ctrl-md">
                  <option v-for="c in updateCycleOptions" :key="c.value" :value="c.value">{{ c.label }}</option>
                </select>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.geo_time') }}</div>
              <div class="mos-form-ctrl">
                <select v-model.number="geoConfig.updateHour" class="ui-select mos-ctrl-md">
                  <option v-for="h in updateHours" :key="h" :value="h">{{ h }}:00</option>
                </select>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.geo_type') }}</div>
              <div class="mos-form-ctrl">
                <select v-model="geoConfig.geoipType" class="ui-select mos-ctrl-md">
                  <option value="lite">{{ t('mosdns.geo_type_lite') }}</option>
                  <option value="full">{{ t('mosdns.geo_type_full') }}</option>
                </select>
                <span class="ui-hint">{{ t('mosdns.geo_type_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.geo_proxy') }}</div>
              <div class="mos-form-ctrl mos-inline-pair">
                <select v-model="geoConfig.githubProxy" class="ui-select mos-ctrl-md">
                  <option v-for="p in githubProxyPresets" :key="p.value" :value="p.value">{{ p.label }}</option>
                </select>
                <input
                  v-model="geoConfig.githubProxy"
                  type="text"
                  class="ui-input mono mos-ctrl-md"
                  :placeholder="t('mosdns.geo_proxy_ph')"
                />
                <span class="ui-hint">{{ t('mosdns.geo_proxy_hint') }}</span>
              </div>
            </div>

            <div class="mos-form-row">
              <div class="mos-form-label">{{ t('mosdns.geo_update_now') }}</div>
              <div class="mos-form-ctrl">
                <button type="button" class="ui-btn primary" :disabled="updatingGeo" @click="triggerGeoUpdate">
                  <RefreshCw :size="13" :class="{ spin: updatingGeo }" />
                  <span>{{ updatingGeo ? t('mosdns.geo_updating') : t('mosdns.geo_check_update') }}</span>
                </button>
                <span class="ui-hint">
                  {{ geoConfig.lastUpdatedAt ? `${t('mosdns.geo_last_run')}: ${geoConfig.lastUpdatedAt} · ${geoConfig.lastStatus || ''}` : t('mosdns.geo_update_hint') }}
                </span>
              </div>
            </div>
          </div>

          <div class="mos-action-bar">
            <button type="button" class="ui-btn primary" :disabled="savingGeo" @click="saveGeoSettings">
              <Save :size="13" />
              <span>{{ savingGeo ? t('common.saving') : t('mosdns.save_apply') }}</span>
            </button>
          </div>
        </section>

        <!-- Database Files Table -->
        <section class="ui-panel">
          <div class="ui-panel-head">
            <span class="ui-panel-title">{{ t('mosdns.geo_files_title') }}</span>
            <div class="ui-panel-tools">
              <button type="button" class="ui-btn sm ghost" @click="fetchGeoData">
                <RefreshCw :size="12" />
                <span>{{ t('common.refresh') }}</span>
              </button>
            </div>
          </div>
          <div class="ui-table-wrap">
            <table class="ui-table">
              <thead>
                <tr>
                  <th>{{ t('common.name') }}</th>
                  <th>{{ t('common.status') }}</th>
                  <th class="num">{{ t('mosdns.geo_entries') }}</th>
                  <th class="num">{{ t('common.size') }}</th>
                  <th class="num">{{ t('common.time') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="f in geoFiles" :key="f.key">
                  <td class="tech name">{{ f.fileName }}</td>
                  <td>
                    <span class="ui-badge" :class="f.exists ? 'ok' : 'warn'">
                      {{ f.exists ? t('common.ready') : t('mosdns.geo_missing') }}
                    </span>
                  </td>
                  <td class="num mono">{{ formatNum(f.entryCount) }}</td>
                  <td class="num mono">{{ f.sizeLabel }}</td>
                  <td class="num mono t-muted">{{ f.updatedAt }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>

        <section v-if="geoUpdateLogs.length > 0" class="ui-panel">
          <div class="ui-panel-head">
            <span class="ui-panel-title">{{ t('mosdns.geo_update_logs') }}</span>
          </div>
          <div class="ui-panel-body">
            <pre class="ui-code mos-log-box">{{ geoUpdateLogs.join('\n') }}</pre>
          </div>
        </section>
      </template>

      <!-- ==================== TAB 4: 统计 ==================== -->
      <template v-else-if="activeTab === 'stats'">
        <!-- 4 KPI Sparkline Cards -->
        <div class="mos-kpi-grid">
          <div class="ui-panel mos-kpi-card">
            <div class="mos-kpi-head">
              <span class="t-small t-muted">{{ t('mosdns.stat_total_queries') }}</span>
              <span class="ui-badge ok">
                <span class="ui-dot ok"></span>
                {{ t('mosdns.stat_live_qps', { qps: (stats?.currentQps ?? 0).toFixed(1) }) }}
              </span>
            </div>
            <div class="t-stat mos-kpi-val">{{ formatNum(stats?.totalQueries) }}</div>
            <div class="t-caption">{{ t('mosdns.stat_avg_proc', { ms: (stats?.avgLatencyMs ?? 0).toFixed(2) }) }}</div>
            <svg viewBox="0 0 220 38" preserveAspectRatio="none" class="mos-spark mos-spark-accent">
              <path :d="sparkQps.area" class="mos-spark-fill" />
              <path :d="sparkQps.line" class="mos-spark-stroke" />
            </svg>
          </div>

          <div class="ui-panel mos-kpi-card">
            <div class="mos-kpi-head">
              <span class="t-small t-muted">{{ t('mosdns.stat_blocked_total') }}</span>
              <span class="ui-badge err mono">{{ (stats?.blockedPercent ?? 0).toFixed(2) }}%</span>
            </div>
            <div class="t-stat mos-kpi-val t-err">{{ formatNum(stats?.blockedTotal) }}</div>
            <div class="t-caption">{{ t('mosdns.stat_blocked_desc') }}</div>
            <svg viewBox="0 0 220 38" preserveAspectRatio="none" class="mos-spark mos-spark-err">
              <path :d="sparkBlocked.area" class="mos-spark-fill" />
              <path :d="sparkBlocked.line" class="mos-spark-stroke" />
            </svg>
          </div>

          <div class="ui-panel mos-kpi-card">
            <div class="mos-kpi-head">
              <span class="t-small t-muted">{{ t('mosdns.stat_cache_hits') }}</span>
              <span class="ui-badge ok mono">{{ (stats?.cacheHitPercent ?? 0).toFixed(2) }}%</span>
            </div>
            <div class="t-stat mos-kpi-val t-ok">{{ formatNum(stats?.cacheHits) }}</div>
            <div class="t-caption">{{ t('mosdns.stat_cache_entries', { count: formatNum(stats?.cacheSizeCurrent) }) }}</div>
            <svg viewBox="0 0 220 38" preserveAspectRatio="none" class="mos-spark mos-spark-ok">
              <path :d="sparkCache.area" class="mos-spark-fill" />
              <path :d="sparkCache.line" class="mos-spark-stroke" />
            </svg>
          </div>

          <div class="ui-panel mos-kpi-card">
            <div class="mos-kpi-head">
              <span class="t-small t-muted">{{ t('mosdns.stat_avg_latency') }}</span>
              <span class="ui-badge accent">{{ t('mosdns.stat_latency_badge') }}</span>
            </div>
            <div class="t-stat mos-kpi-val t-accent">{{ (stats?.avgLatencyMs ?? 0).toFixed(2) }} ms</div>
            <div class="t-caption">{{ t('mosdns.stat_latency_desc') }}</div>
            <svg viewBox="0 0 220 38" preserveAspectRatio="none" class="mos-spark mos-spark-accent">
              <path :d="sparkLatency.area" class="mos-spark-fill" />
              <path :d="sparkLatency.line" class="mos-spark-stroke" />
            </svg>
          </div>
        </div>

        <!-- 3 Top-10 Horizontal Bar Cards -->
        <div class="mos-top-grid">
          <section class="ui-panel">
            <div class="ui-panel-head">
              <span class="ui-panel-title t-accent">{{ t('mosdns.top_domains') }}</span>
              <div class="ui-panel-tools">
                <span class="ui-badge accent mono">{{ stats?.topDomains?.length ?? 0 }}</span>
              </div>
            </div>
            <div class="ui-panel-body mos-top-list">
              <div v-if="!stats?.topDomains?.length" class="ui-empty">{{ t('mosdns.no_data') }}</div>
              <div v-for="item in stats?.topDomains || []" :key="item.name" class="mos-top-row">
                <div class="mos-top-bar accent" :style="{ width: topBarPercent(stats?.topDomains || [], item.count) + '%' }"></div>
                <span class="mono mos-top-name" :title="item.name">{{ item.name }}</span>
                <span class="ui-badge mono">{{ formatNum(item.count) }}</span>
              </div>
            </div>
          </section>

          <section class="ui-panel">
            <div class="ui-panel-head">
              <span class="ui-panel-title t-err">{{ t('mosdns.top_blocked') }}</span>
              <div class="ui-panel-tools">
                <span class="ui-badge err mono">{{ stats?.topBlocked?.length ?? 0 }}</span>
              </div>
            </div>
            <div class="ui-panel-body mos-top-list">
              <div v-if="!stats?.topBlocked?.length" class="ui-empty">{{ t('mosdns.no_data') }}</div>
              <div v-for="item in stats?.topBlocked || []" :key="item.name" class="mos-top-row">
                <div class="mos-top-bar err" :style="{ width: topBarPercent(stats?.topBlocked || [], item.count) + '%' }"></div>
                <span class="mono mos-top-name" :title="item.name">{{ item.name }}</span>
                <span class="ui-badge mono">{{ formatNum(item.count) }}</span>
              </div>
            </div>
          </section>

          <section class="ui-panel">
            <div class="ui-panel-head">
              <span class="ui-panel-title t-ok">{{ t('mosdns.top_clients') }}</span>
              <div class="ui-panel-tools">
                <span class="ui-badge ok mono">{{ stats?.topClients?.length ?? 0 }}</span>
              </div>
            </div>
            <div class="ui-panel-body mos-top-list">
              <div v-if="!stats?.topClients?.length" class="ui-empty">{{ t('mosdns.no_data') }}</div>
              <div v-for="item in stats?.topClients || []" :key="item.name" class="mos-top-row">
                <div class="mos-top-bar ok" :style="{ width: topBarPercent(stats?.topClients || [], item.count) + '%' }"></div>
                <span class="mono mos-top-name" :title="item.name">{{ item.name }}</span>
                <span class="ui-badge mono">{{ formatNum(item.count) }}</span>
              </div>
            </div>
          </section>
        </div>

        <!-- Real-time Query Log Table -->
        <section class="ui-panel">
          <div class="ui-panel-head">
            <span class="ui-panel-title">{{ t('mosdns.live_query_logs') }}</span>
            <span v-if="!statsPaused" class="ui-badge ok">
              <span class="ui-dot ok"></span>
              {{ t('mosdns.live_refresh') }}
            </span>
            <span v-else class="ui-badge warn">{{ t('mosdns.paused') }}</span>
            <div class="ui-panel-tools">
              <button type="button" class="ui-btn sm danger" :disabled="clearingStats" @click="clearQueryStats">
                <Trash2 :size="12" />
                <span>{{ t('mosdns.clear_query_logs') }}</span>
              </button>
            </div>
          </div>

          <div class="mos-query-toolbar">
            <div class="ui-search mos-query-search">
              <Search :size="14" />
              <input v-model="statsSearch" type="text" class="ui-input" :placeholder="t('mosdns.search_query_ph')" />
            </div>
            <select v-model="statsStatusFilter" class="ui-select">
              <option value="ALL">{{ t('mosdns.filter_all_queries') }}</option>
              <option value="BLOCKED">BLOCKED</option>
              <option value="CACHED">CACHED</option>
              <option value="LOCAL">LOCAL</option>
              <option value="REMOTE">REMOTE</option>
              <option value="DAE">DAE</option>
              <option value="HOSTS">HOSTS</option>
              <option value="ERROR">ERROR</option>
            </select>
            <button type="button" class="ui-btn primary sm" @click="resetStatsFilters">
              <RotateCcw :size="12" />
              <span>{{ t('mosdns.reset_resume') }}</span>
            </button>
            <button type="button" class="ui-btn sm" @click="statsPaused = !statsPaused">
              <Play v-if="statsPaused" :size="12" />
              <Pause v-else :size="12" />
              <span>{{ statsPaused ? t('mosdns.resume') : t('mosdns.pause') }}</span>
            </button>
          </div>

          <div class="ui-table-wrap mos-query-table-wrap">
            <table class="ui-table">
              <thead>
                <tr>
                  <th>{{ t('common.time') }}</th>
                  <th>{{ t('mosdns.col_client') }}</th>
                  <th>{{ t('mosdns.col_domain_type') }}</th>
                  <th>{{ t('common.status') }}</th>
                  <th>{{ t('mosdns.col_answer') }}</th>
                  <th class="num">{{ t('mosdns.col_elapsed') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-if="!stats?.recentQueries?.length">
                  <td colspan="6" class="ui-empty">{{ t('mosdns.no_query_logs') }}</td>
                </tr>
                <tr v-for="row in stats?.recentQueries || []" :key="row.id">
                  <td class="mono nowrap t-muted">{{ row.time }}</td>
                  <td class="mono nowrap">{{ row.clientIp }}</td>
                  <td class="tech name">
                    <span>{{ row.domain }}</span>
                    <span class="ui-badge mono mos-qtype-badge">{{ row.qtype }}</span>
                  </td>
                  <td>
                    <span class="ui-badge mono" :class="statusBadgeClass(row.status)">{{ row.status }}</span>
                  </td>
                  <td class="mono">{{ row.answer }}</td>
                  <td class="num mono">{{ row.elapsedMs }} ms</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </template>

      <!-- ==================== TAB 5: 执行日志 ==================== -->
      <template v-else>
        <section class="ui-panel mos-logs-panel">
          <div class="ui-panel-head">
            <span class="ui-panel-title">{{ t('mosdns.exec_logs_title') }}</span>
            <span v-if="execLogSource" class="ui-panel-meta mono">{{ execLogSource }}</span>
            <div class="ui-panel-tools">
              <button type="button" class="ui-btn sm" @click="logsPaused = !logsPaused">
                <Play v-if="logsPaused" :size="12" />
                <Pause v-else :size="12" />
                <span>{{ logsPaused ? t('mosdns.resume') : t('mosdns.pause') }}</span>
              </button>
              <button type="button" class="ui-btn sm" @click="fetchExecLogs()">
                <RefreshCw :size="12" />
                <span>{{ t('common.refresh') }}</span>
              </button>
              <button type="button" class="ui-btn sm danger" :disabled="clearingLogs" @click="clearExecLogs">
                <Trash2 :size="12" />
                <span>{{ t('mosdns.clear_logs') }}</span>
              </button>
            </div>
          </div>

          <div class="ui-panel-body">
            <div class="ui-log mos-exec-log-view">
              <div v-if="!execLogs.length" class="mos-log-empty">{{ t('mosdns.no_log_data') }}</div>
              <div v-for="(line, idx) in execLogs" :key="idx" class="mos-exec-log-line">{{ line }}</div>
            </div>
            <div class="mos-log-footer t-caption">
              {{ logsPaused ? t('mosdns.paused') : t('mosdns.refresh_5s') }}
            </div>
          </div>
        </section>
      </template>
    </div>
  </div>
</template>

<style scoped>
.mos-svc-group {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.mos-install-banner {
  align-items: center;
  justify-content: space-between;
}
.mos-install-copy {
  display: flex;
  flex-direction: column;
  gap: 2px;
  flex: 1;
}

.mos-checks-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: var(--sp-2);
}
.mos-check-item {
  padding: 8px 10px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.mos-check-top {
  display: flex;
  align-items: center;
  gap: 6px;
}
.mos-check-name {
  font-weight: var(--fw-medium);
  color: var(--text-1);
  flex: 1;
}
.mos-check-detail {
  word-break: break-all;
}

/* Form layout matching daeX clean horizontal alignment */
.mos-form {
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.mos-form-row {
  display: grid;
  grid-template-columns: 180px minmax(0, 1fr);
  align-items: center;
  gap: var(--sp-3);
}
.mos-form-row-top {
  align-items: flex-start;
}
.mos-form-label {
  font-size: var(--fs-sm);
  font-weight: var(--fw-medium);
  color: var(--text-2);
  padding-top: 2px;
}
.mos-form-ctrl {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
  min-width: 0;
}
.mos-inline-pair {
  flex-direction: row;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--sp-2);
}
.mos-ctrl-sm {
  width: 140px;
}
.mos-ctrl-md {
  width: 300px;
  max-width: 100%;
}
.mos-ctrl-lg {
  width: 420px;
  max-width: 100%;
}
.mos-ctrl-full {
  width: 100%;
}
.mos-ctrl-full .ui-textarea {
  width: 100%;
}

.mos-list-col {
  width: 100%;
  max-width: 620px;
  gap: 6px;
}
.mos-dyn-item {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-2);
  padding: 4px 8px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
}
.mos-dyn-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-1);
}
.mos-dyn-add {
  width: 100%;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.mos-code-area {
  width: 100%;
  min-height: 360px;
  line-height: 20px;
}

.mos-yaml-preview {
  border-top: 1px solid var(--border);
  padding: var(--sp-3);
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.mos-yaml-code {
  max-height: 320px;
  margin: 0;
}

.mos-action-bar {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: var(--sp-2);
  padding: var(--sp-3);
  border-top: 1px solid var(--border);
  background: var(--bg-inset);
  border-radius: 0 0 var(--radius-lg) var(--radius-lg);
}

/* Rules Tab */
.mos-rule-tabs {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding: var(--sp-2) var(--sp-3);
  border-bottom: 1px solid var(--border);
  background: var(--bg-inset);
}
.mos-rule-tab-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: var(--ctrl-h);
  padding: 0 10px;
  border-radius: var(--radius-md);
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-2);
  font-size: var(--fs-sm);
  font-weight: var(--fw-medium);
  transition: background var(--dur) var(--ease), color var(--dur) var(--ease), border-color var(--dur) var(--ease);
}
.mos-rule-tab-btn:hover {
  background: var(--bg-hover);
  color: var(--text-1);
}
.mos-rule-tab-btn.active {
  background: var(--accent-soft);
  border-color: color-mix(in srgb, var(--accent) 35%, transparent);
  color: var(--accent);
  font-weight: var(--fw-semibold);
}
.mos-rule-body {
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.mos-rule-editor {
  width: 100%;
  min-height: 360px;
  line-height: 20px;
}
.mos-rule-foot-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: var(--sp-2);
}

/* Stats Tab */
.mos-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: var(--sp-3);
}
.mos-kpi-card {
  padding: var(--sp-3);
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.mos-kpi-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-2);
}
.mos-kpi-val {
  margin-top: 2px;
}
.mos-spark {
  width: 100%;
  height: 38px;
  margin-top: 4px;
  display: block;
}
.mos-spark-stroke {
  fill: none;
  stroke-width: 1.6;
  vector-effect: non-scaling-stroke;
}
.mos-spark-accent .mos-spark-stroke {
  stroke: var(--accent);
}
.mos-spark-accent .mos-spark-fill {
  fill: var(--accent-soft);
}
.mos-spark-err .mos-spark-stroke {
  stroke: var(--err);
}
.mos-spark-err .mos-spark-fill {
  fill: var(--err-soft);
}
.mos-spark-ok .mos-spark-stroke {
  stroke: var(--ok);
}
.mos-spark-ok .mos-spark-fill {
  fill: var(--ok-soft);
}

.mos-top-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--sp-3);
}
.mos-top-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.mos-top-row {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-2);
  padding: 5px 8px;
  border-radius: var(--radius-sm);
  background: var(--bg-inset);
  overflow: hidden;
}
.mos-top-bar {
  position: absolute;
  left: 0;
  top: 0;
  bottom: 0;
  pointer-events: none;
}
.mos-top-bar.accent {
  background: var(--accent-soft);
}
.mos-top-bar.err {
  background: var(--err-soft);
}
.mos-top-bar.ok {
  background: var(--ok-soft);
}
.mos-top-name {
  position: relative;
  z-index: 1;
  color: var(--text-1);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}
.mos-top-row .ui-badge {
  position: relative;
  z-index: 1;
}

.mos-query-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--sp-2);
  padding: var(--sp-2) var(--sp-3);
  border-bottom: 1px solid var(--border);
}
.mos-query-search {
  width: 260px;
  max-width: 100%;
}
.mos-query-table-wrap {
  max-height: 440px;
}
.mos-qtype-badge {
  margin-left: 6px;
}

/* Execution Logs */
.mos-exec-log-view {
  min-height: 420px;
  max-height: 580px;
  padding: var(--sp-2) var(--sp-3);
}
.mos-exec-log-line {
  white-space: pre-wrap;
  word-break: break-all;
  line-height: 19px;
}
.mos-log-empty {
  color: var(--text-3);
  padding: var(--sp-2) 0;
}
.mos-log-footer {
  margin-top: 6px;
  text-align: right;
}
.mos-log-box {
  max-height: 240px;
  margin: 0;
}

@media (max-width: 1080px) {
  .mos-kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .mos-top-grid {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 720px) {
  .mos-form-row {
    grid-template-columns: 1fr;
    gap: 6px;
  }
  .mos-kpi-grid {
    grid-template-columns: 1fr;
  }
}
</style>
