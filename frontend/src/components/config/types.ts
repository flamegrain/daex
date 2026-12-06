export interface BackupItem {
  name: string
  size: number
  modTime: string
}

export interface ConfigProfile {
  name: string
  path: string
  isActive: boolean
  isValid?: boolean
  errorMsg?: string
  note: string
  rulesCount: number
  nodesCount: number
  size: number
  modTime: string
}

export interface ConfigSubItem {
  tag: string
  url: string
}

export interface ConfigNodeItem {
  key: string
  url: string
  protocol: string
  name: string
  address: string
  port: string
}

export interface ConfigGroupItem {
  name: string
  policy: string
  filters: string[]
  extraSettings?: Record<string, string>
}

export interface ConfigRouteRule {
  condition: string
  target: string
  disabled?: boolean
  comment?: string
}

export interface DnsUpstreamItem {
  tag: string
  address: string
}

export interface DnsRequestRule {
  condition: string
  target: string
}

export interface DnsConfig {
  bind?: string
  ipVersionPrefer: number
  fixedDomainTTL: number
  optimisticCache: boolean
  upstreams: DnsUpstreamItem[]
  requestRules: DnsRequestRule[]
  fallback: string
  responseRules?: DnsRequestRule[]
  responseFallback?: string
  rawExtraLines?: string[]
}

export interface DaeConfigModel {
  globals: Record<string, string>
  subscriptions: ConfigSubItem[]
  nodes: ConfigNodeItem[]
  dns: DnsConfig
  groups: ConfigGroupItem[]
  routingRules: ConfigRouteRule[]
  includeLines?: string[]
  rawDnsBlock: string
  rawOtherLines?: string[]
}

export type Mode = 'form' | 'code'
export type FormSection = 'global' | 'subscriptions' | 'nodes' | 'dns' | 'groups' | 'routing'

export interface ErrorLineInfo {
  line: number
  col?: number
  message: string
}

export interface OverviewNodeItem {
  key: string
  protocol: string
  name: string
  address: string
  port: string
  country: string
  flag: string
  active?: boolean
  latency?: number
  source?: string
}

export interface OverviewSubItem {
  tag: string
  url: string
  nodeCount: number
}

export interface EditingGroupState {
  name: string
  sourceType: 'sub' | 'nodes' | 'custom'
  selectedSubTag: string
  includeKeywordsText: string
  excludeKeywordsText: string
  selectedNodeKeys: string[]
  customFilterText: string
  policyMode: 'min_moving_avg' | 'min_avg10' | 'min' | 'random' | 'fixed'
  fixedNodeIndex: number
}

export interface ConditionBuilderItem {
  not: boolean
  type: 'domain' | 'dip' | 'dport' | 'sip' | 'sport' | 'l4proto' | 'ipversion' | 'pname' | 'mac'
  modifier: string
  value: string
}

export interface SubFetchedNode {
  key: string
  name: string
  protocol: string
  address: string
  port: string
  country: string
  flag: string
  url: string
  selected: boolean
}

export function findErrorLineInContent(content: string, msg: string): ErrorLineInfo | null {
  if (!msg) return null
  const lines = (content || '').split('\n')

  // 1. ANTLR syntax error: "line X:Y" or "line X"
  const lineMatch = msg.match(/(?:line|第)\s*(\d+)(?::(\d+))?/i)
  if (lineMatch && lineMatch[1]) {
    let line = parseInt(lineMatch[1], 10)
    const col = lineMatch[2] ? parseInt(lineMatch[2], 10) : undefined
    if (!isNaN(line) && line > 0) {
      if (lines.length > 0) {
        if (line > lines.length) line = lines.length
        const curLineText = (lines[line - 1] || '').trim()
        if (curLineText === '}' || curLineText.startsWith('}')) {
          for (let i = line - 2; i >= 0; i--) {
            const prev = (lines[i] || '').trim()
            if (prev && !prev.startsWith('#')) {
              if (
                prev.endsWith('->') ||
                prev.endsWith('&&') ||
                prev.endsWith(',') ||
                prev.endsWith('(') ||
                prev.endsWith(':') ||
                msg.includes("mismatched input '}'")
              ) {
                line = i + 1
              }
              break
            }
          }
        }
      }
      return { line, col, message: msg }
    }
  }

  // 2. unexpected key: <key>
  const keyMatch = msg.match(/unexpected key:\s*([a-zA-Z0-9_\-]+)/i)
  if (keyMatch && keyMatch[1] && lines.length > 0) {
    const key = keyMatch[1]
    for (let i = 0; i < lines.length; i++) {
      const lineStr = lines[i]
      if (new RegExp('^\\s*' + key + '\\s*:').test(lineStr) || lineStr.includes(key)) {
        return { line: i + 1, message: msg }
      }
    }
  }

  // 3. Quoted tokens
  if (lines.length > 0) {
    const quotedMatches: string[] = []
    const regex = /["']([^"'\s]{2,})["']/g
    let qm: RegExpExecArray | null
    while ((qm = regex.exec(msg)) !== null) {
      const token = qm[1]
      if (
        !['global', 'subscription', 'node', 'dns', 'group', 'routing', 'true', 'false', 'info', 'warn', 'error', 'debug'].includes(
          token.toLowerCase()
        )
      ) {
        quotedMatches.push(token)
      }
    }
    for (const token of quotedMatches) {
      for (let i = 0; i < lines.length; i++) {
        if (lines[i].includes(token)) {
          return { line: i + 1, message: msg }
        }
      }
    }
  }

  // 4. Section fallback
  if (lines.length > 0) {
    const secMatch = msg.match(/(?:failed to parse|section)\s*["']?([a-zA-Z]+)["']?/i)
    if (secMatch && secMatch[1]) {
      const sec = secMatch[1].toLowerCase()
      for (let i = 0; i < lines.length; i++) {
        if (new RegExp('^\\s*' + sec + '\\s*\\{').test(lines[i])) {
          return { line: i + 1, message: msg }
        }
      }
    }
  }

  return { line: 1, message: msg }
}

export function formatBytes(bytes: number): string {
  if (bytes === 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i]
}

export function formatDate(iso: string): string {
  if (!iso) return '-'
  return new Date(iso).toLocaleString('zh-CN', { hour12: false })
}
