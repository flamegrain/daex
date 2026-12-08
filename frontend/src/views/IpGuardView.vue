<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch, nextTick } from 'vue'
import {
  ShieldCheck,
  ShieldAlert,
  RefreshCw,
  Search,
  Sparkles,
  Wrench,
  CheckCircle2,
  AlertTriangle,
  XCircle,
  Radio,
  Globe2,
  Gauge,
  Lock,
  Cpu,
  Bell,
  ShieldOff,
  RotateCcw,
  KeyRound,
  TrendingUp,
  Download,
  Layers
} from 'lucide-vue-next'
import { t } from '../composables/useSettings'
import { toast, askConfirm } from '../composables/useToast'
import { apiFetch, getCachedJson, setCachedJson, invalidateApiCache } from '../utils/apiClient'

type GuardTab = 'ai-risk' | 'ip-purity' | 'leak' | 'benchmark' | 'patrol' | 'history'

interface IPPurityFactor {
  key: string
  label: string
  category: string
  severity: 'ok' | 'info' | 'warn' | 'danger'
  delta: number
  detail: string
}

interface DNSBLCheckItem {
  list: string
  zone: string
  category: string
  listed: boolean
  response?: string
  latencyMs: number
}

interface ScenarioFit {
  scenario: string
  label: string
  level: 'recommended' | 'caution' | 'not_recommended'
  reason: string
}

interface IPPurityReport {
  ip: string
  ipVersion: number
  score: number
  grade: string
  riskLevel: string
  country?: string
  countryCode?: string
  flag?: string
  region?: string
  city?: string
  timezone?: string
  isp?: string
  org?: string
  asn?: string
  asName?: string
  regCountry?: string
  originType: 'native' | 'broadcast' | 'unknown'
  geoConflict: boolean
  geoSources?: Record<string, string>
  networkType: string
  isHosting: boolean
  isProxy: boolean
  isMobile: boolean
  ptr?: string
  rpkiStatus: string
  rpkiPrefix?: string
  dnsblChecked: number
  dnsblListed: number
  dnsblResults: DNSBLCheckItem[]
  fraudScore?: number
  intelSignals?: Array<{
    provider: string
    label: string
    status: string
    fraudScore: number
    reports?: number
    usageType?: string
    latencyMs: number
    detail: string
  }>
  factors: IPPurityFactor[]
  scenarios: ScenarioFit[]
  cached?: boolean
  checkedAt: string
  error?: string
}

interface DNSResolverProbeItem {
  probe: string
  resolverIp?: string
  country?: string
  countryCode?: string
  isp?: string
  ecsSubnet?: string
  status: string
  detail?: string
}

interface AIDomainDNSAudit {
  domain: string
  platform: string
  dnsUpstream: string
  dnsMatchedRule?: string
  routeTarget: string
  resolvedIp?: string
  resolvedCc?: string
  status: 'ok' | 'warn' | 'leak' | 'error'
  detail?: string
}

interface DNSLeakResult {
  verdict: string
  score: number
  summary: string
  directEgressIp?: string
  directCountry?: string
  proxyEgressIp?: string
  proxyCountry?: string
  proxyCountryCode?: string
  resolverIp?: string
  resolverIsp?: string
  resolverGeo?: string
  resolvers?: DNSResolverProbeItem[]
  ecsExposed: boolean
  ecsSubnet?: string
  ipv6LeakStatus: string
  proxyIpv6?: string
  proxyIpv6Country?: string
  ipv6Summary?: string
  aiDomainChecks?: AIDomainDNSAudit[]
  leakIssues?: string[]
  domesticTestIp?: string
  foreignTestIp?: string
  checkedAt: string
}

interface ClaudeDomainAudit {
  domain: string
  role: string
  routeTarget: string
  matchedRule?: string
  dnsUpstream?: string
  liveIp?: string
  liveLoc?: string
  liveColo?: string
  latencyMs?: number
  consistent: boolean
  status: string
  detail?: string
}

interface ClaudeRiskDimension {
  key: string
  label: string
  score: number
  maxScore: number
  status: 'ok' | 'warn' | 'danger'
  detail: string
  fixAction?: string
}

interface AIRiskFixOption {
  id: string
  title: string
  description: string
  targetGroup?: string
  applied: boolean
  recommended: boolean
}

interface AIPlatformCheckItem {
  platform: string
  name: string
  status: 'ok' | 'warn' | 'blocked' | 'error'
  score: number
  region?: string
  egressIp?: string
  latencyMs: number
  detail: string
}

interface AIRiskAuditResponse {
  ok: boolean
  checkedAt: string
  purity: IPPurityReport
  leak: DNSLeakResult
  claude: {
    score: number
    grade: string
    riskLevel: string
    vetoed: boolean
    vetoReason?: string
    summary: string
    targetGroup?: string
    targetGroupPolicy?: string
    targetGroupNodes: number
    quicBlocked: boolean
    domainAudits: ClaudeDomainAudit[]
    dimensions: ClaudeRiskDimension[]
    availableFixes: AIRiskFixOption[]
  }
  platforms: AIPlatformCheckItem[]
  availableGroups: string[]
}

interface NodeBenchmarkItem {
  key: string
  name: string
  protocol: string
  country?: string
  countryCc?: string
  flag?: string
  address: string
  port: string
  samples: number
  success: number
  avgMs: number
  minMs: number
  maxMs: number
  jitterMs: number
  lossPct: number
  tlsMs: number
  tlsVersion?: string
  dailyScore: number
  dailyGrade: string
  aiScore: number
  aiGrade: string
  aiEligible: boolean
  status: string
  reason: string
  checkedAt: string
  isChain?: boolean
  hopsCount?: number
  landingIp?: string
  landingOrigin?: string
  landingNetwork?: string
  landingPurityScore?: number
  landingPurityGrade?: string
  landingTtfbMs?: number
  landingProbeMode?: string
}

interface WebRTCState {
  checking: boolean
  supported: boolean
  publicIPs: string[]
  localIPs: string[]
  status: 'idle' | 'safe' | 'leak' | 'unsupported'
  summary: string
}

interface GuardMonitorConfig {
  enabled: boolean
  intervalMin: number
  targetGroup: string
  minPurityScore: number
  requireClaudeOk: boolean
  alertOnIpChange: boolean
  killSwitchMode: 'alert_only' | 'strict_block'
  blockAiDomainsOnTrip: boolean
  protectedDeviceKeys: string[]
}

interface GuardMonitorStatus {
  lastCheckAt?: string
  lastEgressIp?: string
  lastCountryCode?: string
  lastPurityScore?: number
  lastPurityGrade?: string
  lastClaudeScore?: number
  lastClaudeGrade?: string
  killSwitchTripped: boolean
  trippedReason?: string
  trippedAt?: string
  savedBlockedKeys?: string[]
}

interface GuardMonitorEvent {
  time: string
  kind: string
  severity: string
  egressIp?: string
  countryCode?: string
  purityScore?: number
  claudeScore?: number
  message: string
}

interface GuardDeviceLite {
  key: string
  ip: string
  mac?: string
  alias?: string
  online: boolean
  policy: string
}

const activeTab = ref<GuardTab>('ai-risk')
const cachedAudit = getCachedJson<AIRiskAuditResponse>('/api/diagnostics/ai-risk-audit', 5 * 60_000)
const auditData = ref<AIRiskAuditResponse | null>(cachedAudit)
const purityData = ref<IPPurityReport | null>(cachedAudit?.purity || getCachedJson<IPPurityReport>('/api/diagnostics/ip-purity', 5 * 60_000))
const leakData = ref<DNSLeakResult | null>(cachedAudit?.leak || null)
const benchmarkList = ref<NodeBenchmarkItem[]>(getCachedJson<NodeBenchmarkItem[]>('/api/nodes/benchmark', 10 * 60_000) || [])
const benchmarkCheckedAt = ref('')

const monitorConfig = ref<GuardMonitorConfig>({
  enabled: false,
  intervalMin: 15,
  targetGroup: '',
  minPurityScore: 50,
  requireClaudeOk: true,
  alertOnIpChange: true,
  killSwitchMode: 'alert_only',
  blockAiDomainsOnTrip: true,
  protectedDeviceKeys: []
})
const monitorStatus = ref<GuardMonitorStatus>({ killSwitchTripped: false })
const monitorEvents = ref<GuardMonitorEvent[]>([])
const lanDevicesList = ref<GuardDeviceLite[]>([])

const scanningAll = ref(false)
const scanningPurity = ref(false)
const scanningLeak = ref(false)
const scanningBenchmark = ref(false)
const applyingFix = ref(false)
const lockingNodeKey = ref('')
const savingMonitor = ref(false)
const runningPatrol = ref(false)
const killSwitchBusy = ref(false)
const scanningDeepBench = ref(false)
const buildingAIGroup = ref(false)

// Smooth slowly-scrolling progress (0 -> ~92% while scanning, snaps to 100% on finish)
const scanProgress = ref(0)
let scanProgressTimer: ReturnType<typeof setInterval> | null = null

function startScanProgress() {
  if (scanProgressTimer) clearInterval(scanProgressTimer)
  scanProgress.value = 10
  scanProgressTimer = setInterval(() => {
    if (scanProgress.value < 92) {
      const step = Math.max(0.7, (92 - scanProgress.value) * 0.065)
      scanProgress.value = Math.min(92, Number((scanProgress.value + step).toFixed(1)))
    }
  }, 180)
}

function finishScanProgress() {
  if (scanProgressTimer) {
    clearInterval(scanProgressTimer)
    scanProgressTimer = null
  }
  scanProgress.value = 100
}

function rollingPct(seedIdx: number): number {
  const factor = 0.85 + (seedIdx % 4) * 0.05
  return Math.min(95, Math.max(10, Math.round(scanProgress.value * factor)))
}

const isPurityBusy = computed(() => scanningAll.value || scanningPurity.value)
const isLeakBusy = computed(() => scanningAll.value || scanningLeak.value)

const DEFAULT_PLATFORMS: AIPlatformCheckItem[] = [
  { platform: 'claude', name: 'Claude / Anthropic', status: 'ok', score: 0, latencyMs: 0, detail: '' },
  { platform: 'openai', name: 'ChatGPT / OpenAI', status: 'ok', score: 0, latencyMs: 0, detail: '' },
  { platform: 'gemini', name: 'Google Gemini / AI Studio', status: 'ok', score: 0, latencyMs: 0, detail: '' },
  { platform: 'cursor', name: 'Cursor / GitHub Copilot', status: 'ok', score: 0, latencyMs: 0, detail: '' }
]

const DEFAULT_DIMENSIONS: ClaudeRiskDimension[] = [
  { key: 'jurisdiction', label: '司法管辖区合规性（红线）', score: 0, maxScore: 0, status: 'ok', detail: '' },
  { key: 'domain_consistency', label: '全域名出口一致性 (Claude Code)', score: 0, maxScore: 25, status: 'ok', detail: '' },
  { key: 'ip_purity', label: '出口 IP 纯净度与原生血统', score: 0, maxScore: 30, status: 'ok', detail: '' },
  { key: 'group_stability', label: '策略组防 IP 漂移审计', score: 0, maxScore: 15, status: 'ok', detail: '' },
  { key: 'transport_cf', label: '传输健康、CF 质询与 QUIC 防断流', score: 0, maxScore: 15, status: 'ok', detail: '' },
  { key: 'leak_safety', label: 'DNS 与 IPv6 防泄漏评估', score: 0, maxScore: 15, status: 'ok', detail: '' }
]

const DEFAULT_FIXES: AIRiskFixOption[] = [
  { id: 'fix_claude_domains', title: '补全 Claude / Claude Code 全域名防分叉规则', description: '', applied: false, recommended: false },
  { id: 'fix_group_fixed', title: '锁定 AI 策略组为固定单节点 (fixed)', description: '', applied: false, recommended: false },
  { id: 'fix_block_quic', title: '禁用 Anthropic UDP 443 (QUIC)', description: '', applied: false, recommended: false },
  { id: 'fix_ai_dns', title: '强制 AI 核心域名走境外加密 DNS', description: '', applied: false, recommended: false }
]

const DEFAULT_DOMAIN_AUDITS: ClaudeDomainAudit[] = [
  { domain: 'claude.ai', role: 'Web 主站与会话入口', routeTarget: '', consistent: true, status: 'ok' },
  { domain: 'api.anthropic.com', role: 'Claude API / Claude Code 推理接口', routeTarget: '', consistent: true, status: 'ok' },
  { domain: 'platform.claude.com', role: 'Claude Code OAuth 令牌刷新（关键防分叉）', routeTarget: '', consistent: true, status: 'ok' },
  { domain: 'claude.com', role: '官方认证与文档域', routeTarget: '', consistent: true, status: 'ok' },
  { domain: 'console.anthropic.com', role: '开发者控制台', routeTarget: '', consistent: true, status: 'ok' },
  { domain: 'statsig.anthropic.com', role: '功能开关与遥测接口', routeTarget: '', consistent: true, status: 'ok' }
]

const DEFAULT_SCENARIOS: ScenarioFit[] = [
  { scenario: 'claude', label: 'Claude / Claude Code', level: 'recommended', reason: '' },
  { scenario: 'openai', label: 'ChatGPT / OpenAI', level: 'recommended', reason: '' },
  { scenario: 'gemini', label: 'Google Gemini / AI Studio', level: 'recommended', reason: '' },
  { scenario: 'cursor', label: 'Cursor / GitHub Copilot', level: 'recommended', reason: '' },
  { scenario: 'streaming', label: '流媒体 (Netflix / YouTube)', level: 'recommended', reason: '' },
  { scenario: 'ecommerce', label: '跨境电商 / 支付账号', level: 'recommended', reason: '' }
]

const DEFAULT_DNSBLS: DNSBLCheckItem[] = [
  { list: 'Spamhaus ZEN', zone: 'zen.spamhaus.org', category: 'abuse', listed: false, latencyMs: 0 },
  { list: 'Barracuda', zone: 'b.barracudacentral.org', category: 'abuse', listed: false, latencyMs: 0 },
  { list: 'SpamCop', zone: 'bl.spamcop.net', category: 'spam', listed: false, latencyMs: 0 },
  { list: 'DroneBL', zone: 'dnsbl.dronebl.org', category: 'proxy', listed: false, latencyMs: 0 },
  { list: 'S5H Blocklist', zone: 'all.s5h.net', category: 'proxy', listed: false, latencyMs: 0 },
  { list: 'UCEPROTECT L1', zone: 'dnsbl-1.uceprotect.net', category: 'blocklist', listed: false, latencyMs: 0 }
]

const displayPlatforms = computed(() =>
  auditData.value?.platforms?.length ? auditData.value.platforms : DEFAULT_PLATFORMS
)
const displayDimensions = computed(() =>
  auditData.value?.claude?.dimensions?.length ? auditData.value.claude.dimensions : DEFAULT_DIMENSIONS
)
const displayFixes = computed(() =>
  auditData.value?.claude?.availableFixes?.length ? auditData.value.claude.availableFixes : DEFAULT_FIXES
)
const displayDomainAudits = computed(() =>
  auditData.value?.claude?.domainAudits?.length ? auditData.value.claude.domainAudits : DEFAULT_DOMAIN_AUDITS
)
const displayScenarios = computed(() =>
  purityData.value?.scenarios?.length ? purityData.value.scenarios : DEFAULT_SCENARIOS
)
const displayDnsblResults = computed(() =>
  purityData.value?.dnsblResults?.length ? purityData.value.dnsblResults : DEFAULT_DNSBLS
)

// BYOK Commercial Threat Intelligence state
const showIntelPanel = ref(false)
const intelPublic = ref<{
  abuseipdbEnabled: boolean
  abuseipdbHasKey: boolean
  abuseipdbMasked?: string
  ipinfoEnabled: boolean
  ipinfoHasKey: boolean
  ipinfoMasked?: string
  ipqsEnabled: boolean
  ipqsHasKey: boolean
  ipqsMasked?: string
  activeCount: number
}>({
  abuseipdbEnabled: false,
  abuseipdbHasKey: false,
  ipinfoEnabled: false,
  ipinfoHasKey: false,
  ipqsEnabled: false,
  ipqsHasKey: false,
  activeCount: 0
})
const intelKeyDraft = ref({ abuseipdb: '', ipinfo: '', ipqs: '' })
const savingIntel = ref(false)
const testingIntel = ref('')

// 30-Day History & Node SLA state
const historyDays = ref<7 | 30>(30)
const loadingHistory = ref(false)
const historyData = ref<{
  summary: { totalSnapshots: number; uniqueIps: number; ipChanges: number; avgPurity: number; avgClaude: number; cleanPct: number }
  dailyTrend: Array<{ date: string; samples: number; avgPurity: number; minPurity: number; avgClaude: number; ipChanges: number }>
  egressHistory: Array<{ ip: string; countryCode?: string; originType?: string; networkType?: string; appearances: number; avgPurity: number; avgClaude: number; firstSeen: string; lastSeen: string }>
  nodeSla: Array<{ key: string; name: string; protocol: string; flag?: string; countryCc?: string; runs: number; uptimePct: number; avgMs: number; p95Ms: number; peakAvgMs: number; avgJitterMs: number; avgLossPct: number; avgAiScore: number; bestAiScore: number; lastLandingIp?: string; lastPurityScore: number; lastPurityGrade?: string; lastSeen: string }>
} | null>(null)
const trendWrapEl = ref<HTMLDivElement | null>(null)
const trendW = ref(640)
const trendH = 148
let trendRO: ResizeObserver | null = null

const customIPInput = ref('')
const selectedFixGroup = ref(cachedAudit?.claude?.targetGroup || cachedAudit?.availableGroups?.[0] || '')
const selectedFixIds = ref<string[]>([])
const benchSamples = ref(3)
const benchSortBy = ref<'ai' | 'daily' | 'latency'>('ai')
const benchSearch = ref('')

// Browser environment & WebRTC leak probe (pure client-side)
const browserTimezone = typeof Intl !== 'undefined' ? Intl.DateTimeFormat().resolvedOptions().timeZone || '' : ''
const browserLanguage = typeof navigator !== 'undefined' ? navigator.language || '' : ''
const webrtc = ref<WebRTCState>({
  checking: false,
  supported: typeof window !== 'undefined' && 'RTCPeerConnection' in window,
  publicIPs: [],
  localIPs: [],
  status: 'idle',
  summary: ''
})

const tzMatchesProxy = computed(() => {
  const proxyTZ = purityData.value?.timezone || ''
  if (!proxyTZ || !browserTimezone) return null
  if (proxyTZ === browserTimezone) return true
  // Same region prefix check (e.g. America/ vs Asia/)
  const pPrefix = proxyTZ.split('/')[0]
  const bPrefix = browserTimezone.split('/')[0]
  return pPrefix === bPrefix
})

const sortedBenchmarks = computed(() => {
  const q = benchSearch.value.trim().toLowerCase()
  const list = benchmarkList.value.filter((item) => {
    if (!q) return true
    return (
      item.name.toLowerCase().includes(q) ||
      item.protocol.toLowerCase().includes(q) ||
      (item.countryCc || '').toLowerCase().includes(q) ||
      item.address.toLowerCase().includes(q)
    )
  })
  return [...list].sort((a, b) => {
    if (benchSortBy.value === 'daily') {
      return b.dailyScore - a.dailyScore || a.avgMs - b.avgMs
    }
    if (benchSortBy.value === 'latency') {
      const aMs = a.avgMs > 0 ? a.avgMs : 99999
      const bMs = b.avgMs > 0 ? b.avgMs : 99999
      return aMs - bMs
    }
    return b.aiScore - a.aiScore || b.dailyScore - a.dailyScore
  })
})

const recommendedFixCount = computed(() =>
  (auditData.value?.claude?.availableFixes || []).filter((f) => f.recommended && !f.applied).length
)

function syncRecommendedFixes(data: AIRiskAuditResponse | null) {
  if (!data) return
  if (!selectedFixGroup.value) {
    selectedFixGroup.value = data.claude?.targetGroup || data.availableGroups?.[0] || ''
  }
  selectedFixIds.value = (data.claude?.availableFixes || [])
    .filter((f) => f.recommended && !f.applied)
    .map((f) => f.id)
}

function gradeBadgeClass(grade?: string): string {
  if (!grade) return 'neutral'
  if (grade === 'A+' || grade === 'A' || grade === 'S') return 'ok'
  if (grade === 'B') return 'info'
  if (grade === 'C') return 'warn'
  return 'err'
}

function scoreColorClass(score?: number): string {
  const s = score ?? 0
  if (s >= 80) return 't-ok'
  if (s >= 60) return 't-warn'
  return 't-err'
}

function statusPillClass(status?: string): string {
  switch (status) {
    case 'ok':
    case 'recommended':
    case 'safe':
    case 'clean':
    case 'no_leak':
    case 'ipv6_disabled':
    case 'consistent':
    case 'valid':
      return 'ok'
    case 'info':
    case 'low':
    case 'split_dns_ok':
    case 'not_found':
      return 'info'
    case 'warn':
    case 'caution':
    case 'medium':
    case 'degraded':
    case 'mismatch':
      return 'warn'
    default:
      return 'err'
  }
}

function networkTypeLabel(nt?: string): string {
  switch (nt) {
    case 'residential': return t('guard.net_residential')
    case 'mobile': return t('guard.net_mobile')
    case 'isp': return t('guard.net_isp')
    case 'datacenter': return t('guard.net_datacenter')
    case 'vpn_proxy': return t('guard.net_vpn_proxy')
    default: return t('guard.net_unknown')
  }
}

function originTypeLabel(ot?: string): string {
  if (ot === 'native') return t('guard.origin_native')
  if (ot === 'broadcast') return t('guard.origin_broadcast')
  return t('guard.origin_unknown')
}

function scenarioLevelLabel(level: string): string {
  if (level === 'recommended') return t('guard.fit_recommended')
  if (level === 'caution') return t('guard.fit_caution')
  return t('guard.fit_not_recommended')
}

async function runFullAudit(force = false) {
  scanningAll.value = true
  startScanProgress()
  try {
    const res = await apiFetch('/api/diagnostics/ai-risk-audit', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ force })
    })
    const data = (await res.json()) as AIRiskAuditResponse
    if (res.ok && data.ok) {
      auditData.value = data
      purityData.value = data.purity
      leakData.value = data.leak
      setCachedJson('/api/diagnostics/ai-risk-audit', data)
      if (data.purity?.ip) {
        setCachedJson('/api/diagnostics/ip-purity', data.purity)
      }
      syncRecommendedFixes(data)
    } else {
      toast.error(t('guard.audit_failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || t('guard.audit_failed'))
  } finally {
    finishScanProgress()
    scanningAll.value = false
  }
  void runWebRTCCheck()
}

async function inspectCustomIP(ip = '', force = true) {
  scanningPurity.value = true
  startScanProgress()
  try {
    const res = await apiFetch('/api/diagnostics/ip-purity', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ip: ip.trim(), force })
    })
    const data = await res.json()
    if (data?.report) {
      purityData.value = data.report
      if (!ip.trim()) {
        setCachedJson('/api/diagnostics/ip-purity', data.report)
      }
      if (data.report.error) {
        toast.warn(data.report.error)
      }
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    finishScanProgress()
    scanningPurity.value = false
  }
}

async function runLeakOnly() {
  scanningLeak.value = true
  startScanProgress()
  try {
    const res = await apiFetch('/api/diagnostics/dns-leak', { method: 'POST' })
    const data = await res.json()
    if (res.ok && data?.result) {
      leakData.value = data.result
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    finishScanProgress()
    scanningLeak.value = false
  }
  void runWebRTCCheck()
}

async function runWebRTCCheck() {
  if (typeof window === 'undefined' || !('RTCPeerConnection' in window)) {
    webrtc.value = {
      checking: false,
      supported: false,
      publicIPs: [],
      localIPs: [],
      status: 'unsupported',
      summary: t('guard.webrtc_unsupported')
    }
    return
  }
  webrtc.value.checking = true
  const pubSet = new Set<string>()
  const locSet = new Set<string>()
  const ipv4Re = /\b((?:\d{1,3}\.){3}\d{1,3})\b/g

  const isPrivate = (ip: string) =>
    ip.startsWith('10.') ||
    ip.startsWith('192.168.') ||
    ip.startsWith('127.') ||
    ip.startsWith('169.254.') ||
    /^172\.(1[6-9]|2\d|3[01])\./.test(ip)

  try {
    const pc = new RTCPeerConnection({
      iceServers: [
        { urls: 'stun:stun.cloudflare.com:3478' },
        { urls: 'stun:stun.l.google.com:19302' }
      ]
    })
    pc.createDataChannel('daex-webrtc-probe')
    pc.onicecandidate = (ev) => {
      const cand = ev.candidate?.candidate || ''
      if (!cand) return
      let m: RegExpExecArray | null
      while ((m = ipv4Re.exec(cand)) !== null) {
        const ip = m[1]
        if (ip === '0.0.0.0') continue
        if (isPrivate(ip)) locSet.add(ip)
        else pubSet.add(ip)
      }
    }
    const offer = await pc.createOffer()
    await pc.setLocalDescription(offer)
    await new Promise((resolve) => setTimeout(resolve, 2200))
    pc.close()

    const publicIPs = Array.from(pubSet)
    const localIPs = Array.from(locSet)
    const proxyIP = purityData.value?.ip || leakData.value?.proxyEgressIp || ''
    const directIP = leakData.value?.directEgressIp || ''

    let status: WebRTCState['status'] = 'safe'
    let summary = t('guard.webrtc_safe')
    if (publicIPs.length > 0 && directIP && publicIPs.includes(directIP) && directIP !== proxyIP) {
      status = 'leak'
      summary = t('guard.webrtc_leak_direct', { ip: directIP })
    } else if (publicIPs.length > 0 && proxyIP && !publicIPs.includes(proxyIP)) {
      status = 'leak'
      summary = t('guard.webrtc_leak_mismatch', { ip: publicIPs.join(', ') })
    } else if (publicIPs.length === 0) {
      status = 'safe'
      summary = t('guard.webrtc_no_public')
    }

    webrtc.value = {
      checking: false,
      supported: true,
      publicIPs,
      localIPs,
      status,
      summary
    }
  } catch {
    webrtc.value = {
      checking: false,
      supported: true,
      publicIPs: [],
      localIPs: [],
      status: 'safe',
      summary: t('guard.webrtc_blocked_by_browser')
    }
  }
}

async function applyHardening(actionIds: string[]) {
  if (!actionIds.length) {
    toast.warn(t('guard.fix_select_one'))
    return
  }
  applyingFix.value = true
  try {
    const res = await apiFetch('/api/diagnostics/ai-risk-fix', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        actions: actionIds,
        targetGroup: selectedFixGroup.value
      })
    })
    const data = await res.json()
    if (!res.ok) {
      toast.error(data.error || `HTTP ${res.status}`)
      return
    }
    if ((data.applied || []).length === 0) {
      toast.info(t('guard.fix_already_applied'))
    } else {
      toast.success(t('guard.fix_success', { count: data.applied.length }))
      invalidateApiCache('/api/diagnostics/ai-risk-audit')
      invalidateApiCache('/api/diagnostics/egress')
      await runFullAudit(true)
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    applyingFix.value = false
  }
}

async function loadCachedBenchmarks() {
  try {
    const res = await apiFetch('/api/nodes/benchmark')
    const data = await res.json()
    if (res.ok && Array.isArray(data.results) && data.results.length > 0) {
      benchmarkList.value = data.results
      benchmarkCheckedAt.value = data.checkedAt || ''
      setCachedJson('/api/nodes/benchmark', data.results)
    }
  } catch {
    // ignore
  }
}

async function runBenchmarkNow() {
  scanningBenchmark.value = true
  try {
    const res = await apiFetch('/api/nodes/benchmark', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ samples: benchSamples.value })
    })
    const data = await res.json()
    if (res.ok && Array.isArray(data.results)) {
      benchmarkList.value = data.results
      benchmarkCheckedAt.value = data.checkedAt || ''
      setCachedJson('/api/nodes/benchmark', data.results)
      toast.success(t('guard.bench_done', { count: data.results.length }))
    } else {
      toast.error(data.error || t('guard.bench_failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || t('guard.bench_failed'))
  } finally {
    scanningBenchmark.value = false
  }
}

function toggleFixSelection(id: string) {
  if (selectedFixIds.value.includes(id)) {
    selectedFixIds.value = selectedFixIds.value.filter((x) => x !== id)
  } else {
    selectedFixIds.value = [...selectedFixIds.value, id]
  }
}

async function lockNodeToGroup(node: NodeBenchmarkItem) {
  const grp = selectedFixGroup.value || auditData.value?.claude?.targetGroup || auditData.value?.availableGroups?.[0] || ''
  if (!grp) {
    toast.warn(t('guard.lock_no_group'))
    return
  }
  lockingNodeKey.value = node.key
  try {
    const res = await apiFetch('/api/nodes/benchmark/lock', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        groupName: grp,
        nodeKey: node.key,
        nodeName: node.name
      })
    })
    const data = await res.json()
    if (!res.ok) {
      toast.error(data.error || `HTTP ${res.status}`)
      return
    }
    toast.success(t('guard.lock_success', { node: node.name, group: data.targetGroup }))
    invalidateApiCache('/api/diagnostics/egress')
    invalidateApiCache('/api/diagnostics/ai-risk-audit')
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    lockingNodeKey.value = ''
  }
}

async function lockBestAINode() {
  const best = sortedBenchmarks.value.find((n) => n.aiEligible && n.avgMs > 0) || sortedBenchmarks.value.find((n) => n.avgMs > 0)
  if (!best) {
    toast.warn(t('guard.bench_empty_short'))
    return
  }
  await lockNodeToGroup(best)
}

async function loadMonitorState() {
  try {
    const [mRes, dRes] = await Promise.all([
      apiFetch('/api/guard/monitor'),
      apiFetch('/api/devices/policies')
    ])
    if (mRes.ok) {
      const data = await mRes.json()
      if (data.config) monitorConfig.value = data.config
      if (data.status) monitorStatus.value = data.status
      if (Array.isArray(data.events)) monitorEvents.value = data.events
    }
    if (dRes.ok) {
      const dd = await dRes.json()
      if (Array.isArray(dd.devices)) lanDevicesList.value = dd.devices
    }
  } catch {
    // ignore
  }
}

function toggleProtectedDevice(key: string) {
  const list = monitorConfig.value.protectedDeviceKeys || []
  if (list.includes(key)) {
    monitorConfig.value.protectedDeviceKeys = list.filter((k) => k !== key)
  } else {
    monitorConfig.value.protectedDeviceKeys = [...list, key]
  }
}

async function saveMonitorConfig() {
  savingMonitor.value = true
  try {
    const res = await apiFetch('/api/guard/monitor', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(monitorConfig.value)
    })
    const data = await res.json()
    if (!res.ok) {
      toast.error(data.error || `HTTP ${res.status}`)
      return
    }
    if (data.config) monitorConfig.value = data.config
    if (data.status) monitorStatus.value = data.status
    toast.success(t('guard.patrol_saved'))
    window.dispatchEvent(new Event('daex-devices-updated'))
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    savingMonitor.value = false
  }
}

async function runPatrolNow() {
  runningPatrol.value = true
  try {
    const res = await apiFetch('/api/guard/monitor/run', { method: 'POST' })
    const data = await res.json()
    if (!res.ok) {
      toast.error(data.error || `HTTP ${res.status}`)
      return
    }
    if (data.status) monitorStatus.value = data.status
    if (Array.isArray(data.events)) monitorEvents.value = data.events
    if (data.riskTriggered) {
      toast.warn(data.triggerReason || t('guard.patrol_risk_triggered'))
    } else {
      toast.success(t('guard.patrol_ok_toast'))
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    runningPatrol.value = false
  }
}

async function manualTripKillSwitch() {
  const ok = await askConfirm(t('guard.ks_trip_confirm'), t('guard.ks_trip_title'))
  if (!ok) return
  killSwitchBusy.value = true
  try {
    const res = await apiFetch('/api/guard/monitor/trip', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ reason: t('guard.ks_manual_reason') })
    })
    const data = await res.json()
    if (!res.ok) {
      toast.error(data.error || `HTTP ${res.status}`)
      return
    }
    if (data.status) monitorStatus.value = data.status
    if (Array.isArray(data.events)) monitorEvents.value = data.events
    toast.warn(t('guard.ks_tripped_toast'))
    window.dispatchEvent(new Event('daex-devices-updated'))
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    killSwitchBusy.value = false
  }
}

async function restoreKillSwitch() {
  killSwitchBusy.value = true
  try {
    const res = await apiFetch('/api/guard/monitor/restore', { method: 'POST' })
    const data = await res.json()
    if (!res.ok) {
      toast.error(data.error || `HTTP ${res.status}`)
      return
    }
    if (data.status) monitorStatus.value = data.status
    if (Array.isArray(data.events)) monitorEvents.value = data.events
    toast.success(t('guard.ks_restored_toast'))
    window.dispatchEvent(new Event('daex-devices-updated'))
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    killSwitchBusy.value = false
  }
}

async function runDeepBenchmarkNow() {
  scanningDeepBench.value = true
  try {
    const res = await apiFetch('/api/nodes/benchmark/deep', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ samples: benchSamples.value })
    })
    const data = await res.json()
    if (res.ok && Array.isArray(data.results)) {
      benchmarkList.value = data.results
      benchmarkCheckedAt.value = data.checkedAt || ''
      setCachedJson('/api/nodes/benchmark', data.results)
      toast.success(t('guard.deep_bench_done', { count: data.results.length }))
      void loadGuardHistory()
    } else {
      toast.error(data.error || t('guard.bench_failed'))
    }
  } catch (e: any) {
    toast.error(e?.message || t('guard.bench_failed'))
  } finally {
    scanningDeepBench.value = false
  }
}

async function buildTopCleanAIGroup() {
  const grp = selectedFixGroup.value || 'ai_clean'
  const ok = await askConfirm(t('guard.build_ai_group_confirm', { group: grp }), t('guard.btn_build_ai_group'))
  if (!ok) return
  buildingAIGroup.value = true
  try {
    const res = await apiFetch('/api/nodes/benchmark/build-ai-group', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ groupName: grp, topN: 3 })
    })
    const data = await res.json()
    if (!res.ok) {
      toast.error(data.error || `HTTP ${res.status}`)
      return
    }
    toast.success(t('guard.build_ai_group_ok', { group: data.targetGroup, count: data.count }))
    invalidateApiCache('/api/diagnostics/egress')
    invalidateApiCache('/api/diagnostics/ai-risk-audit')
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    buildingAIGroup.value = false
  }
}

async function loadIntelProviders() {
  try {
    const res = await apiFetch('/api/guard/intel')
    const data = await res.json()
    if (res.ok && data?.providers) {
      intelPublic.value = data.providers
    }
  } catch {
    // ignore
  }
}

async function saveIntelProviders(clearProvider = '') {
  savingIntel.value = true
  try {
    const body: Record<string, any> = {
      abuseipdbEnabled: intelPublic.value.abuseipdbEnabled,
      ipinfoEnabled: intelPublic.value.ipinfoEnabled,
      ipqsEnabled: intelPublic.value.ipqsEnabled
    }
    if (intelKeyDraft.value.abuseipdb.trim()) body.abuseipdbKey = intelKeyDraft.value.abuseipdb.trim()
    if (intelKeyDraft.value.ipinfo.trim()) body.ipinfoToken = intelKeyDraft.value.ipinfo.trim()
    if (intelKeyDraft.value.ipqs.trim()) body.ipqsKey = intelKeyDraft.value.ipqs.trim()
    if (clearProvider === 'abuseipdb') body.clearAbuseipdb = true
    if (clearProvider === 'ipinfo') body.clearIpinfo = true
    if (clearProvider === 'ipqs') body.clearIpqs = true

    const res = await apiFetch('/api/guard/intel', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body)
    })
    const data = await res.json()
    if (!res.ok) {
      toast.error(data.error || `HTTP ${res.status}`)
      return
    }
    if (data.providers) intelPublic.value = data.providers
    intelKeyDraft.value = { abuseipdb: '', ipinfo: '', ipqs: '' }
    toast.success(t('guard.intel_saved'))
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    savingIntel.value = false
  }
}

async function testIntelProvider(provider: 'abuseipdb' | 'ipinfo' | 'ipqs') {
  testingIntel.value = provider
  try {
    const res = await apiFetch('/api/guard/intel/test', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ provider, ip: purityData.value?.ip || '8.8.8.8' })
    })
    const data = await res.json()
    if (res.ok && data?.ok && data?.signal) {
      toast.success(`${data.signal.label}: ${data.signal.detail} (${data.signal.latencyMs} ms)`)
    } else {
      toast.error(data?.signal?.detail || data?.error || `HTTP ${res.status}`)
    }
  } catch (e: any) {
    toast.error(e?.message || String(e))
  } finally {
    testingIntel.value = ''
  }
}

async function loadGuardHistory(days = historyDays.value) {
  historyDays.value = days
  loadingHistory.value = true
  try {
    const res = await apiFetch(`/api/guard/history?days=${days}`)
    const data = await res.json()
    if (res.ok && data?.ok) {
      historyData.value = data
    }
  } catch {
    // ignore
  } finally {
    loadingHistory.value = false
  }
}

function exportHistoryCSV() {
  window.open(`/api/guard/history/export?days=${historyDays.value}`, '_blank')
}

const trendPlotPoints = computed(() => {
  const list = historyData.value?.dailyTrend || []
  const padL = 36
  const padR = 14
  const padT = 14
  const padB = 26
  const w = Math.max(240, trendW.value)
  const plotW = Math.max(60, w - padL - padR)
  const plotH = trendH - padT - padB
  const xAt = (idx: number) => (list.length <= 1 ? padL + plotW / 2 : padL + (idx / (list.length - 1)) * plotW)
  const yAt = (score: number) => padT + (1 - Math.max(0, Math.min(100, score)) / 100) * plotH
  return {
    padL,
    padR,
    padT,
    padB,
    w,
    plotH,
    purityPath: list.map((d, i) => `${i === 0 ? 'M' : 'L'}${xAt(i).toFixed(1)},${yAt(d.avgPurity).toFixed(1)}`).join(' '),
    claudePath: list.map((d, i) => `${i === 0 ? 'M' : 'L'}${xAt(i).toFixed(1)},${yAt(d.avgClaude).toFixed(1)}`).join(' '),
    dots: list.map((d, i) => ({
      date: d.date.slice(5),
      x: xAt(i),
      yP: yAt(d.avgPurity),
      yC: yAt(d.avgClaude),
      avgPurity: d.avgPurity,
      avgClaude: d.avgClaude
    }))
  }
})

function bindTrendResizeObserver() {
  trendRO?.disconnect()
  trendRO = null
  if (!trendWrapEl.value) return
  const rect = trendWrapEl.value.getBoundingClientRect()
  if (rect.width > 0) trendW.value = Math.round(rect.width)
  trendRO = new ResizeObserver((entries) => {
    for (const e of entries) {
      if (e.contentRect.width > 0) trendW.value = Math.round(e.contentRect.width)
    }
  })
  trendRO.observe(trendWrapEl.value)
}

watch(activeTab, async (tab) => {
  if (tab === 'history') {
    await loadGuardHistory(historyDays.value)
    await nextTick()
    bindTrendResizeObserver()
  }
})

onMounted(() => {
  if (auditData.value) {
    syncRecommendedFixes(auditData.value)
    void runWebRTCCheck()
  } else {
    void runFullAudit(false)
  }
  void loadCachedBenchmarks()
  void loadMonitorState()
  void loadIntelProviders()
})

onUnmounted(() => {
  if (scanProgressTimer) clearInterval(scanProgressTimer)
  trendRO?.disconnect()
})
</script>

<template>
  <div class="ui-page">
    <header class="ui-header guard-header">
      <div class="ui-header-title">
        <h1>{{ t('guard.title') }}</h1>
        <span class="ui-header-meta">{{ t('guard.subtitle') }}</span>
      </div>
      <div class="ui-header-actions">
        <span v-if="auditData?.checkedAt" class="mono t-caption guard-ts">{{ auditData.checkedAt }}</span>
        <button class="ui-btn primary sm" :disabled="scanningAll" @click="runFullAudit(true)">
          <RefreshCw :size="13" :class="{ spin: scanningAll }" />
          <span>{{ scanningAll ? t('guard.scanning') : t('guard.btn_full_scan') }}</span>
        </button>
      </div>
    </header>

    <div class="ui-body guard-body">
      <!-- Active Strict Kill-Switch Alert Banner -->
      <div v-if="monitorStatus.killSwitchTripped" class="ui-alert err ks-banner">
        <ShieldOff :size="16" />
        <div class="ks-banner-text">
          <strong>{{ t('guard.ks_active_title') }}</strong>
          <div class="t-small">{{ monitorStatus.trippedReason }} <span v-if="monitorStatus.trippedAt" class="mono">({{ monitorStatus.trippedAt }})</span></div>
        </div>
        <button class="ui-btn primary sm" :disabled="killSwitchBusy" @click="restoreKillSwitch">
          <RotateCcw :size="13" />
          <span>{{ t('guard.btn_ks_restore') }}</span>
        </button>
      </div>

      <!-- 4 Compact KPI Hero Cards -->
      <section class="guard-kpi-grid">
        <div class="ui-panel kpi-card" @click="activeTab = 'ip-purity'">
          <div class="kpi-top">
            <span class="kpi-label">{{ t('guard.kpi_purity') }}</span>
            <span v-if="isPurityBusy" class="ui-badge info">{{ t('guard.checking') }}</span>
            <span v-else-if="purityData" class="ui-badge" :class="gradeBadgeClass(purityData.grade)">
              {{ purityData.grade }} · {{ purityData.score }}
            </span>
            <span v-else class="ui-badge neutral">—</span>
          </div>
          <div class="kpi-main mono" :class="isPurityBusy ? 't-muted' : scoreColorClass(purityData?.score)">
            <template v-if="isPurityBusy">{{ t('guard.checking') }}</template>
            <template v-else-if="purityData?.ip">{{ purityData.flag }} {{ purityData.ip }}</template>
            <template v-else>—</template>
          </div>
          <div class="kpi-sub">
            <template v-if="isPurityBusy">{{ t('guard.kpi_purity_hint') }}</template>
            <template v-else-if="purityData?.ip">
              {{ originTypeLabel(purityData.originType) }} · {{ networkTypeLabel(purityData.networkType) }}
              <span v-if="purityData.dnsblListed > 0" class="t-err"> · DNSBL {{ purityData.dnsblListed }}</span>
            </template>
            <template v-else>{{ t('guard.kpi_purity_hint') }}</template>
          </div>
          <div class="dim-bar-track kpi-bar-track">
            <div
              class="dim-bar-fill"
              :class="isPurityBusy ? 'scanning' : statusPillClass(purityData && purityData.score >= 80 ? 'ok' : purityData && purityData.score >= 60 ? 'warn' : 'err')"
              :style="{ width: `${isPurityBusy ? rollingPct(0) : (purityData?.score ?? 0)}%` }"
            />
          </div>
        </div>

        <div class="ui-panel kpi-card" @click="activeTab = 'ai-risk'">
          <div class="kpi-top">
            <span class="kpi-label">{{ t('guard.kpi_claude') }}</span>
            <span v-if="scanningAll" class="ui-badge info">{{ t('guard.checking') }}</span>
            <span v-else-if="auditData?.claude" class="ui-badge" :class="gradeBadgeClass(auditData.claude.grade)">
              {{ auditData.claude.grade }} · {{ auditData.claude.score }}
            </span>
            <span v-else class="ui-badge neutral">—</span>
          </div>
          <div class="kpi-main" :class="scanningAll ? 't-muted' : scoreColorClass(auditData?.claude?.score)">
            <template v-if="scanningAll">{{ t('guard.checking') }}</template>
            <template v-else-if="auditData?.claude">
              {{ auditData.claude.vetoed ? t('guard.risk_critical') : `${auditData.claude.score} / 100` }}
            </template>
            <template v-else>—</template>
          </div>
          <div class="kpi-sub">
            <template v-if="scanningAll">{{ t('guard.kpi_claude_hint') }}</template>
            <template v-else-if="auditData?.claude">
              <span class="mono">{{ auditData.claude.targetGroup || '—' }}</span>
              <span> · {{ auditData.claude.targetGroupPolicy || 'default' }}</span>
              <span v-if="recommendedFixCount > 0" class="t-warn"> · {{ t('guard.fix_pending_count', { n: recommendedFixCount }) }}</span>
            </template>
            <template v-else>{{ t('guard.kpi_claude_hint') }}</template>
          </div>
          <div class="dim-bar-track kpi-bar-track">
            <div
              class="dim-bar-fill"
              :class="scanningAll ? 'scanning' : statusPillClass(auditData?.claude && !auditData.claude.vetoed && auditData.claude.score >= 80 ? 'ok' : auditData?.claude && auditData.claude.score >= 60 ? 'warn' : 'err')"
              :style="{ width: `${scanningAll ? rollingPct(1) : (auditData?.claude?.score ?? 0)}%` }"
            />
          </div>
        </div>

        <div class="ui-panel kpi-card" @click="activeTab = 'leak'">
          <div class="kpi-top">
            <span class="kpi-label">{{ t('guard.kpi_leak') }}</span>
            <span v-if="isLeakBusy" class="ui-badge info">{{ t('guard.checking') }}</span>
            <span v-else-if="leakData" class="ui-badge" :class="statusPillClass(leakData.verdict)">
              {{ leakData.score }} / 100
            </span>
            <span v-else class="ui-badge neutral">—</span>
          </div>
          <div class="kpi-main" :class="isLeakBusy ? 't-muted' : scoreColorClass(leakData?.score)">
            <template v-if="isLeakBusy">{{ t('guard.checking') }}</template>
            <template v-else-if="leakData">
              {{ leakData.verdict === 'possible_leak' ? t('guard.leak_found') : t('guard.leak_clean') }}
            </template>
            <template v-else>—</template>
          </div>
          <div class="kpi-sub">
            <template v-if="isLeakBusy">DNS: {{ t('guard.checking') }} · IPv6: {{ t('guard.checking') }}</template>
            <template v-else>DNS: {{ leakData?.resolverGeo || '—' }} · IPv6: {{ leakData?.ipv6LeakStatus || '—' }}</template>
          </div>
          <div class="dim-bar-track kpi-bar-track">
            <div
              class="dim-bar-fill"
              :class="isLeakBusy ? 'scanning' : statusPillClass(leakData?.verdict)"
              :style="{ width: `${isLeakBusy ? rollingPct(2) : (leakData?.score ?? 0)}%` }"
            />
          </div>
        </div>

        <div class="ui-panel kpi-card" @click="activeTab = 'benchmark'">
          <div class="kpi-top">
            <span class="kpi-label">{{ t('guard.kpi_bench') }}</span>
            <span v-if="benchmarkList.length > 0" class="ui-badge info">{{ benchmarkList.length }}</span>
          </div>
          <div class="kpi-main mono">
            <template v-if="benchmarkList.length > 0">
              {{ benchmarkList[0].flag }} {{ benchmarkList[0].name }}
            </template>
            <template v-else>{{ t('guard.bench_empty_short') }}</template>
          </div>
          <div class="kpi-sub">
            <template v-if="benchmarkList.length > 0">
              AI {{ benchmarkList[0].aiGrade }} ({{ benchmarkList[0].aiScore }}) · {{ benchmarkList[0].avgMs }} ms
            </template>
            <template v-else>{{ t('guard.kpi_bench_hint') }}</template>
          </div>
          <div class="dim-bar-track kpi-bar-track">
            <div
              class="dim-bar-fill"
              :class="scanningBenchmark || scanningDeepBench ? 'scanning' : (benchmarkList.length > 0 ? 'ok' : '')"
              :style="{ width: `${scanningBenchmark || scanningDeepBench ? rollingPct(3) : (benchmarkList[0]?.aiScore ?? 0)}%` }"
            />
          </div>
        </div>
      </section>

      <!-- Sub-navigation Tabs -->
      <div class="guard-tabs">
        <button class="guard-tab" :class="{ active: activeTab === 'ai-risk' }" @click="activeTab = 'ai-risk'">
          <Cpu :size="14" />
          <span>{{ t('guard.tab_ai_risk') }}</span>
          <span v-if="recommendedFixCount > 0" class="tab-pill warn">{{ recommendedFixCount }}</span>
        </button>
        <button class="guard-tab" :class="{ active: activeTab === 'ip-purity' }" @click="activeTab = 'ip-purity'">
          <ShieldCheck :size="14" />
          <span>{{ t('guard.tab_ip_purity') }}</span>
        </button>
        <button class="guard-tab" :class="{ active: activeTab === 'leak' }" @click="activeTab = 'leak'">
          <Radio :size="14" />
          <span>{{ t('guard.tab_leak') }}</span>
        </button>
        <button class="guard-tab" :class="{ active: activeTab === 'benchmark' }" @click="activeTab = 'benchmark'">
          <Gauge :size="14" />
          <span>{{ t('guard.tab_benchmark') }}</span>
        </button>
        <button class="guard-tab" :class="{ active: activeTab === 'patrol' }" @click="activeTab = 'patrol'">
          <Bell :size="14" />
          <span>{{ t('guard.tab_patrol') }}</span>
          <span v-if="monitorStatus.killSwitchTripped" class="tab-pill err">!</span>
          <span v-else-if="monitorConfig.enabled" class="tab-pill ok">ON</span>
        </button>
        <button class="guard-tab" :class="{ active: activeTab === 'history' }" @click="activeTab = 'history'">
          <TrendingUp :size="14" />
          <span>{{ t('guard.tab_history') }}</span>
        </button>
      </div>

      <!-- TAB 1: AI & CLAUDE RISK GUARD -->
      <div v-if="activeTab === 'ai-risk'" class="guard-section-stack">
        <div v-if="auditData?.claude?.vetoed" class="ui-alert err">
          <ShieldAlert :size="16" />
          <div>
            <strong>{{ t('guard.veto_banner_title') }}</strong>
            <div class="t-small">{{ auditData.claude.vetoReason }}</div>
          </div>
        </div>

        <!-- 4 AI Platform Cards -->
        <div class="platform-grid">
          <div v-for="(p, idx) in displayPlatforms" :key="p.platform" class="ui-panel plat-card">
            <div class="plat-head">
              <strong class="plat-name">{{ p.name }}</strong>
              <span v-if="scanningAll || !auditData" class="ui-badge info">{{ t('guard.checking') }}</span>
              <span v-else class="ui-badge" :class="statusPillClass(p.status)">{{ p.score }}</span>
            </div>
            <div class="dim-bar-track">
              <div
                class="dim-bar-fill"
                :class="scanningAll || !auditData ? 'scanning' : statusPillClass(p.status)"
                :style="{ width: `${scanningAll || !auditData ? rollingPct(idx) : Math.min(100, p.score)}%` }"
              />
            </div>
            <div class="plat-meta mono">
              <span>{{ scanningAll || !auditData ? t('guard.checking') : (p.region || '—') }}</span>
              <span v-if="!scanningAll && auditData && p.latencyMs > 0">{{ p.latencyMs }} ms</span>
            </div>
            <div class="plat-detail t-muted">{{ scanningAll || !auditData ? t('guard.checking') : p.detail }}</div>
          </div>
        </div>

        <!-- Two Column: 6-Dim Claude Risk Breakdown + One-Click Hardening -->
        <div class="guard-split">
          <div class="ui-panel">
            <div class="ui-panel-head">
              <h3>{{ t('guard.claude_dims_title') }}</h3>
              <span v-if="scanningAll || !auditData?.claude" class="ui-badge info">{{ t('guard.checking') }}</span>
              <span v-else class="ui-badge" :class="gradeBadgeClass(auditData.claude.grade)">
                {{ auditData.claude.grade }} · {{ auditData.claude.score }}/100
              </span>
            </div>
            <div class="ui-panel-body dim-list">
              <div v-for="(dim, idx) in displayDimensions" :key="dim.key" class="dim-row">
                <div class="dim-head">
                  <div class="dim-title-wrap">
                    <RefreshCw v-if="scanningAll || !auditData" :size="13" class="spin t-muted" />
                    <CheckCircle2 v-else-if="dim.status === 'ok'" :size="14" class="t-ok" />
                    <AlertTriangle v-else-if="dim.status === 'warn'" :size="14" class="t-warn" />
                    <XCircle v-else :size="14" class="t-err" />
                    <span class="dim-label">{{ dim.label }}</span>
                  </div>
                  <div class="dim-right">
                    <span v-if="scanningAll || !auditData" class="ui-badge info">{{ t('guard.checking') }}</span>
                    <template v-else>
                      <span v-if="dim.maxScore > 0" class="mono dim-score">{{ dim.score }} / {{ dim.maxScore }}</span>
                      <span v-else class="ui-badge" :class="statusPillClass(dim.status)">
                        {{ dim.status === 'ok' ? t('guard.pass') : t('guard.veto') }}
                      </span>
                      <button
                        v-if="dim.fixAction"
                        class="ui-btn sm ghost"
                        :disabled="applyingFix"
                        @click="applyHardening([dim.fixAction])"
                      >
                        <Wrench :size="12" />
                        <span>{{ t('guard.btn_quick_fix') }}</span>
                      </button>
                    </template>
                  </div>
                </div>
                <div v-if="dim.maxScore > 0 || scanningAll || !auditData" class="dim-bar-track">
                  <div
                    class="dim-bar-fill"
                    :class="scanningAll || !auditData ? 'scanning' : statusPillClass(dim.status)"
                    :style="{
                      width: `${scanningAll || !auditData ? rollingPct(idx) : (dim.maxScore > 0 ? Math.min(100, Math.round((dim.score / dim.maxScore) * 100)) : 100)}%`
                    }"
                  />
                </div>
                <div class="dim-detail t-muted">{{ scanningAll || !auditData ? t('guard.checking') : dim.detail }}</div>
              </div>
            </div>
          </div>

          <!-- One-Click Hardening Panel -->
          <div class="ui-panel">
            <div class="ui-panel-head">
              <h3>{{ t('guard.hardening_title') }}</h3>
              <div class="ui-panel-tools">
                <select
                  v-if="(auditData?.availableGroups || []).length > 0"
                  v-model="selectedFixGroup"
                  class="ui-select mono fix-group-select"
                >
                  <option v-for="g in auditData!.availableGroups" :key="g" :value="g">{{ g }}</option>
                </select>
              </div>
            </div>
            <div class="ui-panel-body fix-list">
              <div
                v-for="fx in displayFixes"
                :key="fx.id"
                class="fix-card"
                :class="{ applied: !scanningAll && auditData && fx.applied, selected: !scanningAll && auditData && selectedFixIds.includes(fx.id) }"
                @click="!scanningAll && auditData && !fx.applied && toggleFixSelection(fx.id)"
              >
                <div class="fix-head">
                  <label class="fix-check-label" @click.stop>
                    <input
                      type="checkbox"
                      :checked="!scanningAll && !!auditData && (fx.applied || selectedFixIds.includes(fx.id))"
                      :disabled="scanningAll || !auditData || fx.applied"
                      @change="toggleFixSelection(fx.id)"
                    />
                    <span class="fix-title">{{ fx.title }}</span>
                  </label>
                  <span v-if="scanningAll || !auditData" class="ui-badge info">{{ t('guard.checking') }}</span>
                  <span v-else class="ui-badge" :class="fx.applied ? 'ok' : 'warn'">
                    {{ fx.applied ? t('guard.fix_applied') : t('guard.fix_needed') }}
                  </span>
                </div>
                <div class="fix-desc t-muted">{{ scanningAll || !auditData ? t('guard.checking') : fx.description }}</div>
              </div>

              <div class="fix-footer">
                <button
                  class="ui-btn primary sm"
                  :disabled="scanningAll || !auditData || applyingFix || selectedFixIds.length === 0"
                  @click="applyHardening(selectedFixIds)"
                >
                  <Sparkles :size="13" />
                  <span>{{ applyingFix ? t('guard.applying_fix') : t('guard.btn_apply_fixes', { n: selectedFixIds.length }) }}</span>
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Claude 6-Domain Exit Consistency Table -->
        <div class="ui-panel">
          <div class="ui-panel-head">
            <h3>{{ t('guard.claude_domains_title') }}</h3>
            <span class="t-caption t-muted">{{ t('guard.claude_domains_hint') }}</span>
          </div>
          <div class="ui-table-wrap">
            <table class="ui-table">
              <thead>
                <tr>
                  <th>{{ t('guard.col_domain') }}</th>
                  <th>{{ t('guard.col_role') }}</th>
                  <th>{{ t('guard.col_route') }}</th>
                  <th>{{ t('guard.col_dns') }}</th>
                  <th>{{ t('guard.col_live_exit') }}</th>
                  <th>{{ t('guard.col_status') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="d in displayDomainAudits" :key="d.domain">
                  <td class="mono t-1">{{ d.domain }}</td>
                  <td class="t-muted">{{ d.role }}</td>
                  <td class="mono">{{ scanningAll || !auditData ? t('guard.checking') : (d.routeTarget || '—') }}</td>
                  <td class="mono">{{ scanningAll || !auditData ? t('guard.checking') : (d.dnsUpstream || '—') }}</td>
                  <td class="mono">
                    <template v-if="scanningAll || !auditData">{{ t('guard.checking') }}</template>
                    <template v-else-if="d.liveIp">{{ d.liveIp }} <span v-if="d.liveLoc" class="t-muted">({{ d.liveLoc }}/{{ d.liveColo }})</span></template>
                    <template v-else-if="d.latencyMs">{{ d.latencyMs }} ms</template>
                    <template v-else>—</template>
                  </td>
                  <td>
                    <span v-if="scanningAll || !auditData" class="ui-badge info">{{ t('guard.checking') }}</span>
                    <span v-else class="ui-badge" :class="statusPillClass(d.status)" :title="d.detail">
                      {{ d.consistent && d.status === 'ok' ? t('guard.consistent_ok') : (d.detail || d.status) }}
                    </span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <!-- TAB 2: IP PURITY INSPECTOR -->
      <div v-if="activeTab === 'ip-purity'" class="guard-section-stack">
        <!-- Lookup Bar -->
        <div class="ui-panel">
          <div class="ui-panel-body lookup-bar">
            <div class="lookup-input-wrap">
              <Search :size="14" class="t-muted" />
              <input
                v-model="customIPInput"
                class="ui-input lookup-input mono"
                :placeholder="t('guard.ip_input_ph')"
                @keydown.enter="inspectCustomIP(customIPInput, true)"
              />
            </div>
            <button class="ui-btn primary sm" :disabled="scanningPurity" @click="inspectCustomIP(customIPInput, true)">
              <Search :size="13" />
              <span>{{ scanningPurity ? t('guard.scanning') : t('guard.btn_check_ip') }}</span>
            </button>
            <button class="ui-btn sm" :disabled="scanningPurity" @click="customIPInput = ''; inspectCustomIP('', true)">
              <Globe2 :size="13" />
              <span>{{ t('guard.btn_check_current') }}</span>
            </button>
            <button class="ui-btn sm ghost" @click="showIntelPanel = !showIntelPanel">
              <KeyRound :size="13" />
              <span>{{ t('guard.intel_btn', { n: intelPublic.activeCount }) }}</span>
            </button>
          </div>
          <!-- Collapsible BYOK Threat Intelligence Config -->
          <div v-if="showIntelPanel" class="intel-config-drawer">
            <div class="intel-drawer-head">
              <strong>{{ t('guard.intel_title') }}</strong>
              <span class="t-caption t-muted">{{ t('guard.intel_desc') }}</span>
            </div>
            <div class="intel-grid">
              <div class="intel-card">
                <div class="intel-card-top">
                  <label class="patrol-check-row"><input v-model="intelPublic.abuseipdbEnabled" type="checkbox" /><strong>AbuseIPDB</strong></label>
                  <span v-if="intelPublic.abuseipdbHasKey" class="ui-badge ok mono">{{ intelPublic.abuseipdbMasked }}</span>
                </div>
                <input v-model="intelKeyDraft.abuseipdb" type="password" class="ui-input mono" :placeholder="intelPublic.abuseipdbHasKey ? t('guard.intel_key_keep_ph') : 'AbuseIPDB API Key'" />
                <div class="intel-card-btns">
                  <button class="ui-btn sm ghost" :disabled="!intelPublic.abuseipdbHasKey || testingIntel === 'abuseipdb'" @click="testIntelProvider('abuseipdb')">{{ testingIntel === 'abuseipdb' ? '...' : t('guard.intel_test') }}</button>
                  <button v-if="intelPublic.abuseipdbHasKey" class="ui-btn sm ghost danger" :disabled="savingIntel" @click="saveIntelProviders('abuseipdb')">{{ t('common.clear') }}</button>
                </div>
              </div>
              <div class="intel-card">
                <div class="intel-card-top">
                  <label class="patrol-check-row"><input v-model="intelPublic.ipinfoEnabled" type="checkbox" /><strong>IPInfo</strong></label>
                  <span v-if="intelPublic.ipinfoHasKey" class="ui-badge ok mono">{{ intelPublic.ipinfoMasked }}</span>
                </div>
                <input v-model="intelKeyDraft.ipinfo" type="password" class="ui-input mono" :placeholder="intelPublic.ipinfoHasKey ? t('guard.intel_key_keep_ph') : 'IPInfo Token'" />
                <div class="intel-card-btns">
                  <button class="ui-btn sm ghost" :disabled="!intelPublic.ipinfoHasKey || testingIntel === 'ipinfo'" @click="testIntelProvider('ipinfo')">{{ testingIntel === 'ipinfo' ? '...' : t('guard.intel_test') }}</button>
                  <button v-if="intelPublic.ipinfoHasKey" class="ui-btn sm ghost danger" :disabled="savingIntel" @click="saveIntelProviders('ipinfo')">{{ t('common.clear') }}</button>
                </div>
              </div>
              <div class="intel-card">
                <div class="intel-card-top">
                  <label class="patrol-check-row"><input v-model="intelPublic.ipqsEnabled" type="checkbox" /><strong>IPQualityScore</strong></label>
                  <span v-if="intelPublic.ipqsHasKey" class="ui-badge ok mono">{{ intelPublic.ipqsMasked }}</span>
                </div>
                <input v-model="intelKeyDraft.ipqs" type="password" class="ui-input mono" :placeholder="intelPublic.ipqsHasKey ? t('guard.intel_key_keep_ph') : 'IPQS API Key'" />
                <div class="intel-card-btns">
                  <button class="ui-btn sm ghost" :disabled="!intelPublic.ipqsHasKey || testingIntel === 'ipqs'" @click="testIntelProvider('ipqs')">{{ testingIntel === 'ipqs' ? '...' : t('guard.intel_test') }}</button>
                  <button v-if="intelPublic.ipqsHasKey" class="ui-btn sm ghost danger" :disabled="savingIntel" @click="saveIntelProviders('ipqs')">{{ t('common.clear') }}</button>
                </div>
              </div>
            </div>
            <div class="intel-drawer-foot">
              <button class="ui-btn primary sm" :disabled="savingIntel" @click="saveIntelProviders()">
                <span>{{ savingIntel ? '...' : t('guard.intel_save_btn') }}</span>
              </button>
            </div>
          </div>
        </div>

        <div class="guard-split">
          <!-- Identity & Score Profile -->
          <div class="ui-panel">
            <div class="ui-panel-head">
              <h3>{{ t('guard.ip_profile_title') }}</h3>
              <span v-if="isPurityBusy || !purityData" class="ui-badge info">{{ t('guard.checking') }}</span>
              <span v-else class="ui-badge" :class="gradeBadgeClass(purityData.grade)">
                {{ purityData.grade }} · {{ purityData.score }} / 100
              </span>
            </div>
            <div class="ui-panel-body">
              <div class="dim-bar-track purity-scan-track">
                <div
                  class="dim-bar-fill"
                  :class="isPurityBusy || !purityData ? 'scanning' : statusPillClass(purityData.score >= 80 ? 'ok' : purityData.score >= 60 ? 'warn' : 'err')"
                  :style="{ width: `${isPurityBusy || !purityData ? rollingPct(0) : purityData.score}%` }"
                />
              </div>
              <div class="purity-hero">
                <div class="purity-ring-box" :class="isPurityBusy || !purityData ? 'info' : gradeBadgeClass(purityData.grade)">
                  <div class="ring-grade">{{ isPurityBusy || !purityData ? '…' : purityData.grade }}</div>
                  <div class="ring-score mono">{{ isPurityBusy || !purityData ? t('guard.checking') : purityData.score }}</div>
                </div>
                <div class="purity-meta-col">
                  <div class="purity-ip-line mono">
                    <template v-if="isPurityBusy || !purityData">
                      {{ t('guard.checking') }}
                    </template>
                    <template v-else>
                      {{ purityData.flag }} {{ purityData.ip }}
                      <span class="ui-badge neutral">IPv{{ purityData.ipVersion }}</span>
                      <span class="ui-badge" :class="purityData.originType === 'native' ? 'ok' : purityData.originType === 'broadcast' ? 'warn' : 'neutral'">
                        {{ originTypeLabel(purityData.originType) }}
                      </span>
                      <span v-if="purityData.fraudScore !== undefined && purityData.fraudScore >= 0" class="ui-badge" :class="purityData.fraudScore >= 60 ? 'err' : purityData.fraudScore >= 25 ? 'warn' : 'ok'">
                        Fraud {{ purityData.fraudScore }}
                      </span>
                    </template>
                  </div>
                  <div class="purity-kv-grid">
                    <div><span class="t-muted">{{ t('guard.field_geo') }}:</span> {{ isPurityBusy || !purityData ? t('guard.checking') : `${purityData.country || '—'} ${purityData.region || ''} ${purityData.city || ''}` }}</div>
                    <div><span class="t-muted">{{ t('guard.field_reg_country') }}:</span> <span class="mono">{{ isPurityBusy || !purityData ? t('guard.checking') : (purityData.regCountry || '—') }}</span></div>
                    <div><span class="t-muted">{{ t('guard.field_network') }}:</span> {{ isPurityBusy || !purityData ? t('guard.checking') : networkTypeLabel(purityData.networkType) }}</div>
                    <div><span class="t-muted">{{ t('guard.field_asn') }}:</span> <span class="mono">{{ isPurityBusy || !purityData ? t('guard.checking') : `${purityData.asn || '—'} ${purityData.isp || ''}` }}</span></div>
                    <div>
                      <span class="t-muted">{{ t('guard.field_rpki') }}:</span>
                      <span v-if="isPurityBusy || !purityData" class="ui-badge info">{{ t('guard.checking') }}</span>
                      <template v-else>
                        <span class="ui-badge" :class="statusPillClass(purityData.rpkiStatus)">{{ purityData.rpkiStatus }}</span>
                        <span class="mono t-muted">{{ purityData.rpkiPrefix }}</span>
                      </template>
                    </div>
                    <div><span class="t-muted">{{ t('guard.field_tz') }}:</span> <span class="mono">{{ isPurityBusy || !purityData ? t('guard.checking') : (purityData.timezone || '—') }}</span></div>
                    <div v-if="!isPurityBusy && purityData?.ptr" class="kv-full"><span class="t-muted">PTR:</span> <span class="mono">{{ purityData.ptr }}</span></div>
                  </div>
                </div>
              </div>

              <!-- Scoring Factors -->
              <div class="factor-list">
                <div v-if="isPurityBusy || !purityData" class="factor-row">
                  <div class="factor-main">
                    <span class="ui-badge info">{{ t('guard.checking') }}</span>
                    <span class="factor-label t-muted">{{ t('guard.kpi_purity_hint') }}</span>
                  </div>
                </div>
                <div v-else v-for="f in (purityData.factors || [])" :key="f.key" class="factor-row">
                  <div class="factor-main">
                    <span class="ui-badge" :class="statusPillClass(f.severity)">{{ f.delta === 0 ? '+0' : f.delta }}</span>
                    <span class="factor-label">{{ f.label }}</span>
                  </div>
                  <span class="factor-detail t-muted">{{ f.detail }}</span>
                </div>
              </div>
            </div>
          </div>

          <!-- Scenario Suitability Matrix + DNSBL -->
          <div class="guard-section-stack">
            <div class="ui-panel">
              <div class="ui-panel-head">
                <h3>{{ t('guard.scenarios_title') }}</h3>
              </div>
              <div class="ui-panel-body scenario-grid">
                <div v-for="sc in displayScenarios" :key="sc.scenario" class="scenario-card">
                  <div class="scenario-head">
                    <strong>{{ sc.label }}</strong>
                    <span v-if="isPurityBusy || !purityData" class="ui-badge info">{{ t('guard.checking') }}</span>
                    <span v-else class="ui-badge" :class="statusPillClass(sc.level)">{{ scenarioLevelLabel(sc.level) }}</span>
                  </div>
                  <div class="scenario-reason t-muted">{{ isPurityBusy || !purityData ? t('guard.checking') : sc.reason }}</div>
                </div>
              </div>
            </div>

            <div class="ui-panel">
              <div class="ui-panel-head">
                <h3>{{ t('guard.dnsbl_title') }}</h3>
                <span v-if="isPurityBusy || !purityData" class="ui-badge info">{{ t('guard.checking') }}</span>
                <span v-else class="ui-badge" :class="purityData.dnsblListed === 0 ? 'ok' : 'err'">
                  {{ purityData.dnsblListed === 0 ? t('guard.dnsbl_all_clean', { n: purityData.dnsblChecked }) : t('guard.dnsbl_hits', { hits: purityData.dnsblListed, total: purityData.dnsblChecked }) }}
                </span>
              </div>
              <div class="ui-table-wrap">
                <table class="ui-table">
                  <thead>
                    <tr>
                      <th>{{ t('guard.col_list') }}</th>
                      <th>{{ t('guard.col_category') }}</th>
                      <th>{{ t('guard.col_status') }}</th>
                      <th>{{ t('guard.col_latency') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="bl in displayDnsblResults" :key="bl.zone">
                      <td class="t-1">{{ bl.list }}</td>
                      <td class="mono t-muted">{{ bl.category }}</td>
                      <td>
                        <span v-if="isPurityBusy || !purityData" class="ui-badge info">{{ t('guard.checking') }}</span>
                        <span v-else class="ui-badge" :class="bl.listed ? 'err' : 'ok'">
                          {{ bl.listed ? `${t('guard.dnsbl_listed')} (${bl.response})` : t('guard.dnsbl_clean') }}
                        </span>
                      </td>
                      <td class="mono t-muted">{{ isPurityBusy || !purityData ? t('guard.checking') : `${bl.latencyMs} ms` }}</td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- TAB 3: FULL-STACK LEAK DIAGNOSTICS -->
      <div v-if="activeTab === 'leak'" class="guard-section-stack">
        <div class="ui-panel">
          <div class="ui-panel-head">
            <h3>{{ t('guard.leak_overview_title') }}</h3>
            <button class="ui-btn sm" :disabled="scanningLeak" @click="runLeakOnly">
              <RefreshCw :size="12" :class="{ spin: scanningLeak }" />
              <span>{{ scanningLeak ? t('guard.scanning') : t('guard.btn_recheck_leak') }}</span>
            </button>
          </div>
          <div class="ui-panel-body">
            <div v-if="isLeakBusy || !leakData" class="leak-scan-banner">
              <div class="leak-scan-row">
                <RefreshCw :size="14" class="spin t-accent" />
                <span>{{ t('guard.checking') }}</span>
              </div>
              <div class="dim-bar-track">
                <div class="dim-bar-fill scanning" :style="{ width: `${rollingPct(2)}%` }" />
              </div>
            </div>
            <div v-else class="ui-alert" :class="leakData.verdict === 'possible_leak' ? 'err' : 'ok'">
              <ShieldAlert v-if="leakData.verdict === 'possible_leak'" :size="15" />
              <ShieldCheck v-else :size="15" />
              <div>
                <strong>{{ leakData.summary }}</strong>
                <div v-if="leakData.ecsExposed" class="t-small t-warn">
                  ECS (EDNS Client Subnet): {{ leakData.ecsSubnet }}
                </div>
              </div>
            </div>

            <div class="leak-cards-grid">
              <div class="leak-box">
                <div class="leak-box-title">{{ t('guard.leak_ipv4_title') }}</div>
                <div class="mono t-1">{{ t('dashboard.egress_proxy') }}: {{ isLeakBusy || !leakData ? t('guard.checking') : `${leakData.proxyEgressIp || '—'} (${leakData.proxyCountry || '—'})` }}</div>
                <div class="mono t-muted">{{ t('dashboard.egress_direct') }}: {{ isLeakBusy || !leakData ? t('guard.checking') : `${leakData.directEgressIp || '—'} (${leakData.directCountry || '—'})` }}</div>
              </div>
              <div class="leak-box">
                <div class="leak-box-title">
                  <span>{{ t('guard.leak_ipv6_title') }}</span>
                  <span class="ui-badge" :class="isLeakBusy || !leakData ? 'info' : statusPillClass(leakData?.ipv6LeakStatus)">{{ isLeakBusy || !leakData ? t('guard.checking') : (leakData?.ipv6LeakStatus || '—') }}</span>
                </div>
                <div class="mono t-1">{{ isLeakBusy || !leakData ? t('guard.checking') : (leakData?.proxyIpv6 || t('guard.ipv6_none')) }}</div>
                <div class="t-muted t-small">{{ isLeakBusy || !leakData ? t('guard.checking') : (leakData?.ipv6Summary || '—') }}</div>
              </div>
              <div class="leak-box">
                <div class="leak-box-title">
                  <span>{{ t('guard.leak_webrtc_title') }}</span>
                  <span class="ui-badge" :class="webrtc.status === 'leak' ? 'err' : 'ok'">
                    {{ webrtc.checking ? '...' : (webrtc.status === 'leak' ? t('guard.leak_found') : t('guard.leak_clean')) }}
                  </span>
                </div>
                <div class="t-small t-muted">{{ webrtc.summary || t('guard.webrtc_idle') }}</div>
                <div v-if="webrtc.publicIPs.length" class="mono t-small">STUN Public: {{ webrtc.publicIPs.join(', ') }}</div>
                <div v-if="webrtc.localIPs.length" class="mono t-small t-muted">LAN ICE: {{ webrtc.localIPs.join(', ') }}</div>
              </div>
              <div class="leak-box">
                <div class="leak-box-title">
                  <span>{{ t('guard.leak_env_title') }}</span>
                  <span v-if="tzMatchesProxy !== null" class="ui-badge" :class="tzMatchesProxy ? 'ok' : 'warn'">
                    {{ tzMatchesProxy ? t('guard.tz_match') : t('guard.tz_mismatch') }}
                  </span>
                </div>
                <div class="mono t-small">{{ t('guard.browser_tz') }}: {{ browserTimezone || '—' }} ({{ browserLanguage }})</div>
                <div class="mono t-small t-muted">{{ t('guard.proxy_tz') }}: {{ purityData?.timezone || '—' }}</div>
              </div>
            </div>
          </div>
        </div>

        <div class="guard-split">
          <!-- Multi-Probe Resolvers -->
          <div class="ui-panel">
            <div class="ui-panel-head">
              <h3>{{ t('guard.resolvers_title') }}</h3>
            </div>
            <div class="ui-table-wrap">
              <table class="ui-table">
                <thead>
                  <tr>
                    <th>{{ t('guard.col_probe') }}</th>
                    <th>{{ t('guard.col_resolver_ip') }}</th>
                    <th>{{ t('guard.col_geo') }}</th>
                    <th>ECS</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="rp in (leakData?.resolvers || [])" :key="rp.probe">
                    <td class="mono t-1">{{ rp.probe }}</td>
                    <td class="mono">{{ rp.resolverIp || '—' }}</td>
                    <td>{{ rp.country || rp.countryCode || '—' }} <span v-if="rp.isp" class="t-muted">({{ rp.isp }})</span></td>
                    <td class="mono">{{ rp.ecsSubnet || '—' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>

          <!-- AI Domain DNS Resolution Audit -->
          <div class="ui-panel">
            <div class="ui-panel-head">
              <h3>{{ t('guard.ai_dns_title') }}</h3>
            </div>
            <div class="ui-table-wrap">
              <table class="ui-table">
                <thead>
                  <tr>
                    <th>{{ t('guard.col_domain') }}</th>
                    <th>{{ t('guard.col_dns') }}</th>
                    <th>{{ t('guard.col_resolved_ip') }}</th>
                    <th>{{ t('guard.col_status') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="ac in (leakData?.aiDomainChecks || [])" :key="ac.domain">
                    <td class="mono t-1">{{ ac.domain }}</td>
                    <td class="mono">{{ ac.dnsUpstream || '—' }}</td>
                    <td class="mono">{{ ac.resolvedIp || '—' }} <span v-if="ac.resolvedCc" class="t-muted">({{ ac.resolvedCc }})</span></td>
                    <td>
                      <span class="ui-badge" :class="statusPillClass(ac.status)" :title="ac.detail">
                        {{ ac.status }}
                      </span>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>
      </div>

      <!-- TAB 4: NODE MULTI-SAMPLE BENCHMARK & SCORING -->
      <div v-if="activeTab === 'benchmark'" class="guard-section-stack">
        <div class="ui-panel">
          <div class="ui-panel-head bench-head">
            <h3>{{ t('guard.bench_title') }}</h3>
            <div class="ui-panel-tools bench-tools">
              <input v-model="benchSearch" class="ui-input bench-search" :placeholder="t('guard.bench_search_ph')" />
              <select v-model.number="benchSamples" class="ui-select mono">
                <option :value="3">{{ t('guard.bench_samples', { n: 3 }) }}</option>
                <option :value="5">{{ t('guard.bench_samples', { n: 5 }) }}</option>
              </select>
              <div class="ui-seg">
                <button :class="{ active: benchSortBy === 'ai' }" @click="benchSortBy = 'ai'">{{ t('guard.sort_ai') }}</button>
                <button :class="{ active: benchSortBy === 'daily' }" @click="benchSortBy = 'daily'">{{ t('guard.sort_daily') }}</button>
                <button :class="{ active: benchSortBy === 'latency' }" @click="benchSortBy = 'latency'">{{ t('guard.sort_latency') }}</button>
              </div>
              <select
                v-if="(auditData?.availableGroups || []).length > 0"
                v-model="selectedFixGroup"
                class="ui-select mono fix-group-select"
              >
                <option v-for="g in auditData!.availableGroups" :key="g" :value="g">{{ g }}</option>
              </select>
              <button
                v-if="sortedBenchmarks.length > 0"
                class="ui-btn sm"
                :disabled="Boolean(lockingNodeKey)"
                @click="lockBestAINode"
              >
                <Lock :size="12" />
                <span>{{ t('guard.btn_lock_best_ai') }}</span>
              </button>
              <button
                v-if="sortedBenchmarks.length > 0"
                class="ui-btn sm"
                :disabled="buildingAIGroup"
                @click="buildTopCleanAIGroup"
              >
                <Layers :size="12" />
                <span>{{ buildingAIGroup ? '...' : t('guard.btn_build_ai_group') }}</span>
              </button>
              <button class="ui-btn sm" :disabled="scanningDeepBench || scanningBenchmark" @click="runDeepBenchmarkNow">
                <Sparkles :size="13" :class="{ spin: scanningDeepBench }" />
                <span>{{ scanningDeepBench ? t('guard.deep_bench_running') : t('guard.btn_deep_bench') }}</span>
              </button>
              <button class="ui-btn primary sm" :disabled="scanningBenchmark || scanningDeepBench" @click="runBenchmarkNow">
                <Gauge :size="13" :class="{ spin: scanningBenchmark }" />
                <span>{{ scanningBenchmark ? t('guard.bench_running') : t('guard.btn_run_bench') }}</span>
              </button>
            </div>
          </div>

          <div v-if="sortedBenchmarks.length === 0" class="ui-panel-body guard-empty t-muted">
            {{ scanningBenchmark ? t('guard.bench_running') : t('guard.bench_empty') }}
          </div>
          <div v-else class="ui-table-wrap">
            <table class="ui-table">
              <thead>
                <tr>
                  <th>#</th>
                  <th>{{ t('guard.col_node') }}</th>
                  <th>{{ t('guard.col_proto') }}</th>
                  <th>{{ t('guard.col_rtt_jitter') }}</th>
                  <th>{{ t('guard.col_loss') }}</th>
                  <th>{{ t('guard.col_daily_score') }}</th>
                  <th>{{ t('guard.col_ai_score') }}</th>
                  <th>{{ t('guard.col_landing') }}</th>
                  <th>{{ t('guard.col_verdict') }}</th>
                  <th>{{ t('common.actions') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(n, idx) in sortedBenchmarks" :key="n.key">
                  <td class="mono t-muted">{{ idx + 1 }}</td>
                  <td class="t-1">
                    <span v-if="n.flag">{{ n.flag }} </span>{{ n.name }}
                    <span v-if="n.countryCc" class="ui-badge neutral">{{ n.countryCc }}</span>
                    <span v-if="n.isChain" class="ui-badge info">{{ n.hopsCount }}H</span>
                  </td>
                  <td class="mono t-muted">
                    {{ n.protocol }}
                    <span v-if="n.tlsVersion" class="t-caption">· {{ n.tlsVersion }}</span>
                  </td>
                  <td class="mono">
                    <template v-if="n.avgMs > 0">
                      {{ n.avgMs }} ms <span class="t-muted">±{{ n.jitterMs }}</span>
                    </template>
                    <template v-else>—</template>
                  </td>
                  <td class="mono" :class="n.lossPct > 0 ? 't-err' : 't-ok'">{{ n.lossPct }}%</td>
                  <td>
                    <span class="ui-badge" :class="gradeBadgeClass(n.dailyGrade)">{{ n.dailyGrade }} · {{ n.dailyScore }}</span>
                  </td>
                  <td>
                    <span class="ui-badge" :class="gradeBadgeClass(n.aiGrade)">{{ n.aiGrade }} · {{ n.aiScore }}</span>
                  </td>
                  <td class="mono">
                    <template v-if="n.landingIp">
                      <span class="t-1">{{ n.landingIp }}</span>
                      <span v-if="n.landingPurityGrade" class="ui-badge" :class="gradeBadgeClass(n.landingPurityGrade)" style="margin-left: 4px;">
                        {{ n.landingPurityGrade }} {{ n.landingPurityScore }}
                      </span>
                    </template>
                    <template v-else><span class="t-muted">—</span></template>
                  </td>
                  <td class="t-muted bench-reason">
                    <Lock v-if="n.aiEligible" :size="12" class="inline-ico t-ok" />
                    {{ n.reason }}
                  </td>
                  <td style="white-space: nowrap;">
                    <button
                      class="ui-btn sm ghost"
                      :disabled="lockingNodeKey === n.key || n.avgMs <= 0"
                      :title="t('guard.btn_lock_node_tip')"
                      @click="lockNodeToGroup(n)"
                    >
                      <Lock :size="12" />
                      <span>{{ lockingNodeKey === n.key ? '...' : t('guard.btn_lock_node') }}</span>
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <!-- TAB 5: SCHEDULED PATROL & STRICT KILL-SWITCH -->
      <div v-if="activeTab === 'patrol'" class="guard-section-stack">
        <div class="guard-split">
          <div class="ui-panel">
            <div class="ui-panel-head">
              <h3>{{ t('guard.patrol_cfg_title') }}</h3>
              <span class="ui-badge" :class="monitorConfig.enabled ? 'ok' : 'neutral'">
                {{ monitorConfig.enabled ? t('guard.patrol_on') : t('guard.patrol_off') }}
              </span>
            </div>
            <div class="ui-panel-body patrol-form">
              <label class="patrol-check-row">
                <input v-model="monitorConfig.enabled" type="checkbox" />
                <span>{{ t('guard.patrol_enable_label') }}</span>
              </label>

              <div class="patrol-grid">
                <div class="patrol-field">
                  <label class="t-muted t-small">{{ t('guard.patrol_interval') }}</label>
                  <select v-model.number="monitorConfig.intervalMin" class="ui-select mono">
                    <option :value="5">5 min</option>
                    <option :value="10">10 min</option>
                    <option :value="15">15 min</option>
                    <option :value="30">30 min</option>
                    <option :value="60">60 min</option>
                  </select>
                </div>
                <div class="patrol-field">
                  <label class="t-muted t-small">{{ t('guard.patrol_min_purity') }}</label>
                  <select v-model.number="monitorConfig.minPurityScore" class="ui-select mono">
                    <option :value="40">40 (D)</option>
                    <option :value="50">50 (C)</option>
                    <option :value="60">60 (C+)</option>
                    <option :value="70">70 (B)</option>
                    <option :value="80">80 (A)</option>
                  </select>
                </div>
                <div class="patrol-field">
                  <label class="t-muted t-small">{{ t('guard.patrol_mode') }}</label>
                  <select v-model="monitorConfig.killSwitchMode" class="ui-select">
                    <option value="alert_only">{{ t('guard.mode_alert_only') }}</option>
                    <option value="strict_block">{{ t('guard.mode_strict_block') }}</option>
                  </select>
                </div>
              </div>

              <div class="patrol-toggles">
                <label class="patrol-check-row">
                  <input v-model="monitorConfig.alertOnIpChange" type="checkbox" />
                  <span>{{ t('guard.patrol_alert_ip_change') }}</span>
                </label>
                <label class="patrol-check-row">
                  <input v-model="monitorConfig.requireClaudeOk" type="checkbox" />
                  <span>{{ t('guard.patrol_require_claude') }}</span>
                </label>
                <label class="patrol-check-row">
                  <input v-model="monitorConfig.blockAiDomainsOnTrip" type="checkbox" />
                  <span>{{ t('guard.patrol_block_ai_domains') }}</span>
                </label>
              </div>

              <!-- Protected LAN Devices Picker -->
              <div class="patrol-devices-box">
                <div class="patrol-dev-head">
                  <strong>{{ t('guard.patrol_devices_title') }}</strong>
                  <span class="t-caption t-muted">{{ t('guard.patrol_devices_hint') }}</span>
                </div>
                <div v-if="lanDevicesList.length === 0" class="t-muted t-small">—</div>
                <div v-else class="patrol-dev-grid">
                  <label
                    v-for="dev in lanDevicesList"
                    :key="dev.key"
                    class="patrol-dev-chip"
                    :class="{ active: monitorConfig.protectedDeviceKeys.includes(dev.key) }"
                  >
                    <input
                      type="checkbox"
                      :checked="monitorConfig.protectedDeviceKeys.includes(dev.key)"
                      @change="toggleProtectedDevice(dev.key)"
                    />
                    <span class="t-1">{{ dev.alias || dev.ip || dev.key }}</span>
                    <span class="mono t-caption t-muted">{{ dev.ip || dev.mac }}</span>
                  </label>
                </div>
              </div>

              <div class="patrol-actions">
                <button class="ui-btn primary sm" :disabled="savingMonitor" @click="saveMonitorConfig">
                  <ShieldCheck :size="13" />
                  <span>{{ savingMonitor ? '...' : t('guard.btn_save_patrol') }}</span>
                </button>
                <button class="ui-btn sm" :disabled="runningPatrol" @click="runPatrolNow">
                  <RefreshCw :size="13" :class="{ spin: runningPatrol }" />
                  <span>{{ runningPatrol ? t('guard.scanning') : t('guard.btn_run_patrol') }}</span>
                </button>
                <button
                  v-if="!monitorStatus.killSwitchTripped"
                  class="ui-btn sm danger"
                  :disabled="killSwitchBusy"
                  @click="manualTripKillSwitch"
                >
                  <ShieldOff :size="13" />
                  <span>{{ t('guard.btn_ks_trip') }}</span>
                </button>
                <button
                  v-else
                  class="ui-btn sm primary"
                  :disabled="killSwitchBusy"
                  @click="restoreKillSwitch"
                >
                  <RotateCcw :size="13" />
                  <span>{{ t('guard.btn_ks_restore') }}</span>
                </button>
              </div>
            </div>
          </div>

          <!-- Patrol Events Timeline -->
          <div class="ui-panel">
            <div class="ui-panel-head">
              <h3>{{ t('guard.patrol_events_title') }}</h3>
              <span v-if="monitorStatus.lastCheckAt" class="mono t-caption t-muted">{{ monitorStatus.lastCheckAt }}</span>
            </div>
            <div v-if="monitorEvents.length === 0" class="ui-panel-body guard-empty t-muted">
              {{ t('guard.patrol_events_empty') }}
            </div>
            <div v-else class="ui-table-wrap">
              <table class="ui-table">
                <thead>
                  <tr>
                    <th>{{ t('guard.col_time') }}</th>
                    <th>{{ t('guard.col_event') }}</th>
                    <th>{{ t('guard.col_detail') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(ev, idx) in monitorEvents" :key="idx">
                    <td class="mono t-muted nowrap">{{ ev.time }}</td>
                    <td>
                      <span class="ui-badge" :class="statusPillClass(ev.severity)">{{ ev.kind }}</span>
                    </td>
                    <td class="t-small">{{ ev.message }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>
      </div>

      <!-- TAB 6: 30-DAY HISTORY, TRENDS & NODE SLA LEADERBOARD -->
      <div v-if="activeTab === 'history'" class="guard-section-stack">
        <div class="ui-panel">
          <div class="ui-panel-head bench-head">
            <h3>{{ t('guard.history_title', { days: historyDays }) }}</h3>
            <div class="ui-panel-tools">
              <div class="ui-seg">
                <button :class="{ active: historyDays === 7 }" @click="loadGuardHistory(7)">7D</button>
                <button :class="{ active: historyDays === 30 }" @click="loadGuardHistory(30)">30D</button>
              </div>
              <button class="ui-btn sm" @click="exportHistoryCSV">
                <Download :size="12" />
                <span>{{ t('guard.btn_export_csv') }}</span>
              </button>
              <button class="ui-btn sm ghost" :disabled="loadingHistory" @click="loadGuardHistory(historyDays)">
                <RefreshCw :size="12" :class="{ spin: loadingHistory }" />
              </button>
            </div>
          </div>

          <div class="ui-panel-body">
            <div v-if="historyData?.summary" class="history-stat-strip">
              <div class="hstat"><span class="t-muted t-xs">{{ t('guard.hstat_samples') }}</span><strong class="mono">{{ historyData.summary.totalSnapshots }}</strong></div>
              <div class="hstat"><span class="t-muted t-xs">{{ t('guard.hstat_unique_ips') }}</span><strong class="mono">{{ historyData.summary.uniqueIps }}</strong></div>
              <div class="hstat"><span class="t-muted t-xs">{{ t('guard.hstat_ip_changes') }}</span><strong class="mono" :class="historyData.summary.ipChanges > 0 ? 't-warn' : 't-ok'">{{ historyData.summary.ipChanges }}</strong></div>
              <div class="hstat"><span class="t-muted t-xs">{{ t('guard.hstat_avg_scores') }}</span><strong class="mono">{{ historyData.summary.avgPurity }} / {{ historyData.summary.avgClaude }}</strong></div>
            </div>

            <!-- 1:1 Responsive SVG Daily Trend Chart -->
            <div ref="trendWrapEl" class="trend-chart-wrap">
              <div v-if="!historyData || historyData.dailyTrend.length === 0" class="guard-empty t-muted">
                {{ t('guard.history_empty') }}
              </div>
              <svg v-else :viewBox="`0 0 ${trendPlotPoints.w} ${trendH}`" class="trend-svg">
                <line :x1="trendPlotPoints.padL" :x2="trendPlotPoints.w - trendPlotPoints.padR" :y1="trendPlotPoints.padT" :y2="trendPlotPoints.padT" class="trend-grid" />
                <line :x1="trendPlotPoints.padL" :x2="trendPlotPoints.w - trendPlotPoints.padR" :y1="trendPlotPoints.padT + trendPlotPoints.plotH / 2" :y2="trendPlotPoints.padT + trendPlotPoints.plotH / 2" class="trend-grid" />
                <line :x1="trendPlotPoints.padL" :x2="trendPlotPoints.w - trendPlotPoints.padR" :y1="trendPlotPoints.padT + trendPlotPoints.plotH" :y2="trendPlotPoints.padT + trendPlotPoints.plotH" class="trend-grid" />
                <text :x="trendPlotPoints.padL - 6" :y="trendPlotPoints.padT + 4" text-anchor="end" class="trend-axis">100</text>
                <text :x="trendPlotPoints.padL - 6" :y="trendPlotPoints.padT + trendPlotPoints.plotH / 2 + 4" text-anchor="end" class="trend-axis">50</text>
                <text :x="trendPlotPoints.padL - 6" :y="trendPlotPoints.padT + trendPlotPoints.plotH + 4" text-anchor="end" class="trend-axis">0</text>
                <path v-if="trendPlotPoints.dots.length > 1" :d="trendPlotPoints.purityPath" class="trend-line-purity" />
                <path v-if="trendPlotPoints.dots.length > 1" :d="trendPlotPoints.claudePath" class="trend-line-claude" />
                <g v-for="(pt, idx) in trendPlotPoints.dots" :key="pt.date">
                  <circle :cx="pt.x" :cy="pt.yP" r="3" class="trend-dot-purity"><title>{{ pt.date }} Purity {{ pt.avgPurity }}</title></circle>
                  <circle :cx="pt.x" :cy="pt.yC" r="3" class="trend-dot-claude"><title>{{ pt.date }} Claude {{ pt.avgClaude }}</title></circle>
                  <text v-if="trendPlotPoints.dots.length <= 10 || idx === 0 || idx === trendPlotPoints.dots.length - 1 || idx % Math.ceil(trendPlotPoints.dots.length / 6) === 0" :x="pt.x" :y="trendH - 6" text-anchor="middle" class="trend-axis">{{ pt.date }}</text>
                </g>
              </svg>
              <div v-if="historyData && historyData.dailyTrend.length > 0" class="trend-legend">
                <span class="leg-item"><i class="leg-dot purity" /> {{ t('guard.kpi_purity') }}</span>
                <span class="leg-item"><i class="leg-dot claude" /> {{ t('guard.kpi_claude') }}</span>
              </div>
            </div>
          </div>
        </div>

        <div class="guard-split">
          <!-- 30-Day Egress IP Archive -->
          <div class="ui-panel">
            <div class="ui-panel-head">
              <h3>{{ t('guard.egress_archive_title') }}</h3>
            </div>
            <div v-if="!historyData || historyData.egressHistory.length === 0" class="ui-panel-body guard-empty t-muted">
              {{ t('guard.history_empty') }}
            </div>
            <div v-else class="ui-table-wrap">
              <table class="ui-table">
                <thead>
                  <tr>
                    <th>IP</th>
                    <th>{{ t('guard.field_network') }}</th>
                    <th>{{ t('guard.hstat_avg_scores') }}</th>
                    <th>{{ t('guard.col_seen') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="eh in historyData.egressHistory" :key="eh.ip">
                    <td class="mono t-1">{{ eh.ip }} <span v-if="eh.countryCode" class="ui-badge neutral">{{ eh.countryCode }}</span></td>
                    <td class="t-small">{{ originTypeLabel(eh.originType) }} · {{ networkTypeLabel(eh.networkType) }}</td>
                    <td class="mono">{{ eh.avgPurity }} / {{ eh.avgClaude }} <span class="t-muted">({{ eh.appearances }}x)</span></td>
                    <td class="mono t-caption t-muted">{{ eh.lastSeen }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>

          <!-- 30-Day Node SLA Leaderboard -->
          <div class="ui-panel">
            <div class="ui-panel-head">
              <h3>{{ t('guard.sla_title') }}</h3>
            </div>
            <div v-if="!historyData || historyData.nodeSla.length === 0" class="ui-panel-body guard-empty t-muted">
              {{ t('guard.sla_empty') }}
            </div>
            <div v-else class="ui-table-wrap">
              <table class="ui-table">
                <thead>
                  <tr>
                    <th>{{ t('guard.col_node') }}</th>
                    <th>SLA</th>
                    <th>Avg / P95</th>
                    <th>{{ t('guard.col_peak_rtt') }}</th>
                    <th>AI</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="ns in historyData.nodeSla" :key="ns.key">
                    <td class="t-1">
                      <span v-if="ns.flag">{{ ns.flag }} </span>{{ ns.name }}
                      <div v-if="ns.lastLandingIp" class="mono t-caption t-muted">{{ ns.lastLandingIp }} <span v-if="ns.lastPurityGrade">({{ ns.lastPurityGrade }})</span></div>
                    </td>
                    <td class="mono" :class="ns.uptimePct >= 95 ? 't-ok' : ns.uptimePct >= 80 ? 't-warn' : 't-err'">{{ ns.uptimePct }}% <span class="t-muted">({{ ns.runs }})</span></td>
                    <td class="mono">{{ ns.avgMs > 0 ? `${ns.avgMs} / ${ns.p95Ms} ms` : '—' }}</td>
                    <td class="mono t-muted">{{ ns.peakAvgMs > 0 ? `${ns.peakAvgMs} ms` : '—' }}</td>
                    <td><span class="ui-badge" :class="ns.avgAiScore >= 80 ? 'ok' : ns.avgAiScore >= 60 ? 'warn' : 'err'">{{ ns.avgAiScore }}</span></td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.guard-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.guard-ts {
  color: var(--text-3);
}

.guard-kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}

.kpi-card {
  padding: 12px 14px;
  cursor: pointer;
  transition: border-color var(--dur) var(--ease);
}

.kpi-card:hover {
  border-color: var(--border-strong);
}

.kpi-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 6px;
}

.kpi-label {
  font-size: var(--fs-sm);
  color: var(--text-2);
  font-weight: var(--fw-medium);
}

.kpi-main {
  font-size: var(--fs-xl);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.kpi-sub {
  margin-top: 4px;
  font-size: var(--fs-xs);
  color: var(--text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.guard-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  border-bottom: 1px solid var(--border);
  padding-bottom: 8px;
}

.guard-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: var(--ctrl-h);
  padding: 0 12px;
  border-radius: var(--radius-md);
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-2);
  font-size: var(--fs-md);
  font-weight: var(--fw-medium);
  cursor: pointer;
}

.guard-tab:hover {
  background: var(--bg-hover);
  color: var(--text-1);
}

.guard-tab.active {
  background: var(--accent-soft);
  border-color: var(--accent);
  color: var(--accent);
}

.tab-pill {
  padding: 0 5px;
  border-radius: 99px;
  font-size: var(--fs-xs);
  font-weight: var(--fw-semibold);
}

.tab-pill.warn {
  background: var(--warn-soft);
  color: var(--warn);
}

.tab-pill.ok {
  background: var(--ok-soft);
  color: var(--ok);
}

.tab-pill.err {
  background: var(--err-soft);
  color: var(--err);
}

.ks-banner {
  display: flex;
  align-items: center;
  gap: 10px;
  justify-content: space-between;
  flex-wrap: wrap;
}

.ks-banner-text {
  flex: 1;
  min-width: 200px;
}

.patrol-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.patrol-check-row {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: var(--fs-md);
  color: var(--text-1);
  cursor: pointer;
}

.patrol-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.patrol-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.patrol-toggles {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-top: 4px;
}

.patrol-devices-box {
  border-top: 1px solid var(--border);
  padding-top: 10px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.patrol-dev-head {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: var(--fs-sm);
}

.patrol-dev-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.patrol-dev-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 10px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  font-size: var(--fs-sm);
  cursor: pointer;
}

.patrol-dev-chip.active {
  border-color: var(--accent);
  background: var(--accent-soft);
}

.patrol-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding-top: 4px;
}

.nowrap {
  white-space: nowrap;
}

.intel-config-drawer {
  border-top: 1px solid var(--border);
  padding: 12px 14px;
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.intel-drawer-head {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: var(--fs-sm);
}

.intel-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.intel-card {
  padding: 10px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-panel);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.intel-card-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.intel-card-btns {
  display: flex;
  justify-content: flex-end;
  gap: 6px;
}

.intel-drawer-foot {
  display: flex;
  justify-content: flex-end;
}

.history-stat-strip {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 8px;
  margin-bottom: 12px;
}

.hstat {
  padding: 8px 10px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: var(--fs-md);
}

.trend-chart-wrap {
  width: 100%;
}

.trend-svg {
  width: 100%;
  height: 148px;
  display: block;
}

.trend-grid {
  stroke: var(--border);
  stroke-dasharray: 3 3;
}

.trend-axis {
  fill: var(--text-3);
  font-size: var(--fs-xs);
  font-family: var(--font-mono);
}

.trend-line-purity {
  fill: none;
  stroke: var(--accent);
  stroke-width: 2;
}

.trend-line-claude {
  fill: none;
  stroke: var(--ok);
  stroke-width: 2;
}

.trend-dot-purity {
  fill: var(--accent);
}

.trend-dot-claude {
  fill: var(--ok);
}

.trend-legend {
  display: flex;
  gap: 16px;
  justify-content: flex-end;
  margin-top: 4px;
  font-size: var(--fs-xs);
  color: var(--text-2);
}

.leg-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.leg-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  display: inline-block;
}

.leg-dot.purity { background: var(--accent); }
.leg-dot.claude { background: var(--ok); }

.guard-section-stack {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.platform-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}

.plat-card {
  padding: 12px 14px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.plat-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.plat-name {
  font-size: var(--fs-md);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.plat-meta {
  display: flex;
  gap: 10px;
  font-size: var(--fs-xs);
  color: var(--text-2);
}

.plat-detail {
  font-size: var(--fs-xs);
  line-height: 1.4;
}

.guard-split {
  display: grid;
  grid-template-columns: minmax(0, 1.25fr) minmax(0, 1fr);
  gap: 12px;
  align-items: start;
}

.dim-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.dim-row {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding-bottom: 10px;
  border-bottom: 1px solid var(--border);
}

.dim-row:last-child {
  border-bottom: none;
  padding-bottom: 0;
}

.dim-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}

.dim-title-wrap {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.dim-label {
  font-size: var(--fs-md);
  font-weight: var(--fw-medium);
  color: var(--text-1);
}

.dim-right {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.dim-score {
  font-size: var(--fs-sm);
  color: var(--text-2);
}

.dim-bar-track {
  height: 5px;
  border-radius: 99px;
  background: var(--bg-inset);
  overflow: hidden;
}

.dim-bar-fill {
  height: 100%;
  border-radius: 99px;
  background: var(--accent);
  transition: width 0.5s cubic-bezier(0.22, 1, 0.36, 1), background-color 0.3s ease;
}

.dim-bar-fill.ok { background: var(--ok); }
.dim-bar-fill.warn { background: var(--warn); }
.dim-bar-fill.err { background: var(--err); }

.dim-bar-fill.scanning {
  background: linear-gradient(
    90deg,
    color-mix(in srgb, var(--accent) 55%, transparent) 0%,
    var(--accent) 45%,
    color-mix(in srgb, var(--ok) 75%, var(--accent)) 70%,
    color-mix(in srgb, var(--accent) 55%, transparent) 100%
  );
  background-size: 200% 100%;
  animation: guardBarRoll 1.8s linear infinite;
}

@keyframes guardBarRoll {
  0% { background-position: 200% 0; }
  100% { background-position: -200% 0; }
}

.kpi-bar-track {
  margin-top: 8px;
}

.purity-scan-track {
  margin-bottom: 12px;
}

.leak-scan-banner {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  margin-bottom: 12px;
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  border: 1px solid var(--border);
}

.leak-scan-row {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: var(--fs-sm);
  color: var(--text-2);
  font-weight: var(--fw-medium);
}

.dim-detail {
  font-size: var(--fs-xs);
  line-height: 1.45;
}

.fix-group-select {
  height: var(--ctrl-h-sm);
  font-size: var(--fs-xs);
}

.fix-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.fix-card {
  padding: 10px 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.fix-card.selected {
  border-color: var(--accent);
  background: var(--accent-soft);
}

.fix-card.applied {
  opacity: 0.72;
  cursor: default;
}

.fix-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.fix-check-label {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
}

.fix-title {
  font-size: var(--fs-md);
  font-weight: var(--fw-medium);
  color: var(--text-1);
}

.fix-desc {
  font-size: var(--fs-xs);
  line-height: 1.45;
  padding-left: 20px;
}

.fix-footer {
  display: flex;
  justify-content: flex-end;
  padding-top: 4px;
}

.lookup-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.lookup-input-wrap {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1;
  min-width: 220px;
}

.lookup-input {
  flex: 1;
}

.purity-hero {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  margin-bottom: 14px;
}

.purity-ring-box {
  width: 76px;
  height: 76px;
  flex-shrink: 0;
  border-radius: 50%;
  border: 3px solid var(--border-strong);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  background: var(--bg-inset);
}

.purity-ring-box.ok { border-color: var(--ok); color: var(--ok); }
.purity-ring-box.info { border-color: var(--accent); color: var(--accent); }
.purity-ring-box.warn { border-color: var(--warn); color: var(--warn); }
.purity-ring-box.err { border-color: var(--err); color: var(--err); }

.ring-grade {
  font-size: var(--fs-xl);
  font-weight: var(--fw-semibold);
  line-height: 1.1;
}

.ring-score {
  font-size: var(--fs-xs);
  color: var(--text-2);
}

.purity-meta-col {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.purity-ip-line {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: var(--fs-lg);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.purity-kv-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px 12px;
  font-size: var(--fs-sm);
  color: var(--text-1);
}

.kv-full {
  grid-column: 1 / -1;
}

.factor-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  border-top: 1px solid var(--border);
  padding-top: 12px;
}

.factor-row {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 6px 8px;
  border-radius: var(--radius-md);
  background: var(--bg-inset);
}

.factor-main {
  display: flex;
  align-items: center;
  gap: 8px;
}

.factor-label {
  font-size: var(--fs-sm);
  font-weight: var(--fw-medium);
  color: var(--text-1);
}

.factor-detail {
  font-size: var(--fs-xs);
}

.scenario-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.scenario-card {
  padding: 10px 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.scenario-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  font-size: var(--fs-sm);
}

.scenario-reason {
  font-size: var(--fs-xs);
  line-height: 1.4;
}

.leak-cards-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
  margin-top: 10px;
}

.leak-box {
  padding: 10px 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.leak-box-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: var(--fs-sm);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.bench-head {
  flex-wrap: wrap;
  gap: 8px;
}

.bench-tools {
  flex-wrap: wrap;
}

.bench-search {
  width: 180px;
}

.bench-reason {
  font-size: var(--fs-xs);
  max-width: 280px;
}

.guard-empty {
  padding: 24px 12px;
  text-align: center;
  font-size: var(--fs-sm);
}

.inline-ico {
  vertical-align: -2px;
  margin-right: 3px;
}

@media (max-width: 1024px) {
  .guard-kpi-grid,
  .platform-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .guard-split {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 640px) {
  .guard-kpi-grid,
  .platform-grid,
  .scenario-grid,
  .leak-cards-grid,
  .purity-kv-grid,
  .patrol-grid,
  .intel-grid,
  .history-stat-strip {
    grid-template-columns: 1fr;
  }
  .purity-hero {
    flex-direction: column;
  }
  .bench-search {
    width: 100%;
  }
}
</style>
