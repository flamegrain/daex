/**
 * Shared TypeScript contracts matching daeX Go backend JSON schemas.
 */

export interface TrafficStats {
  timestamp: number
  uploadBps: number
  downloadBps: number
  totalRx: number
  totalTx: number
}

export interface RoutingModeState {
  mode: 'rule' | 'global' | 'direct'
  proxyGroup: string
  availableGroups: string[]
  hasSavedRuleBackup: boolean
}

export interface NodeOverviewItem {
  key: string
  protocol: string
  name: string
  address: string
  port: string
  country: string
  flag: string
  active: boolean
  latency: number
  status?: string
  isChain?: boolean
  hopsCount?: number
  e2eStatus?: 'ok' | 'degraded' | 'error'
  e2eGroup?: string
  e2eDiagnosis?: string
  url?: string
}

export interface GroupE2EHealth {
  status: 'ok' | 'degraded' | 'error'
  okCount: number
  totalCount: number
  avgLatency?: number
  sampleDiag?: string
  lastTested?: string
}

export interface GroupOverviewItem {
  name: string
  policy: string
  filters: string[]
  nodeKeys: string[] | null
  nodeCount: number
  selectedNode?: NodeOverviewItem
  e2eHealth?: GroupE2EHealth
}

export interface SubscriptionOverviewItem {
  tag: string
  url: string
  nodeCount: number
}

export interface SubscriptionMetaItem {
  tag: string
  url: string
  upload?: number
  download?: number
  total?: number
  expire?: number
  uploadBytes?: number
  downloadBytes?: number
  totalBytes?: number
  expireUnix?: number
  nodeCount: number
  lastSyncAt?: string
  lastSyncErr?: string
  lastUpdated?: string
  error?: string
}

export interface NodesOverviewResponse {
  activeProfile: string
  nodes: NodeOverviewItem[]
  groups: GroupOverviewItem[]
  subscriptions: SubscriptionOverviewItem[]
  totalNodes: number
  activeNodes: number
  lastTestedAt?: number
}

export interface SubFetchSettings {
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

export interface UnlockProbeItem {
  service: string
  name: string
  status: 'unlocked' | 'full' | 'originals' | 'blocked' | 'error'
  region?: string
  latencyMs: number
  detail?: string
}

export interface UnlockCheckResponse {
  ok: boolean
  checkedAt: string
  egressIp?: string
  country?: string
  isp?: string
  items: UnlockProbeItem[]
}

export interface RouteTraceResult {
  matched: boolean
  matchedRule: string
  target: string
  targetType: string
  selectedNode?: NodeOverviewItem
  traceSteps: string[]
}

export interface DomainDiagResult {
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

export interface LogEntry {
  timestamp: string
  level: 'INFO' | 'WARN' | 'ERROR' | 'DEBUG' | string
  tag: string
  message: string
  raw: string
}

export interface LogBackupItem {
  name: string
  size: number
  modTime: string
}

export interface ConnectionAuditEvent {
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

export interface LanDeviceItem {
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
