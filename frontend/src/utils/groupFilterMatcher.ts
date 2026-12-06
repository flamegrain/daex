import type { OverviewNodeItem } from '../components/config/types'

export const INFO_NODE_EXCLUDE_KEYWORDS = [
  '剩余',
  '过期',
  '流量',
  '到期',
  '官网',
  '重置',
  '套餐',
  'Expire',
  'Traffic'
]

export interface RegionFilterPreset {
  id: string
  label: string
  keywords: string[]
}

export const REGION_FILTER_PRESETS: RegionFilterPreset[] = [
  { id: 'hk', label: '🇭🇰 HK', keywords: ['香港', 'HK', 'Hong Kong'] },
  { id: 'jp', label: '🇯🇵 JP', keywords: ['日本', 'JP', 'Japan', 'Tokyo'] },
  { id: 'sg', label: '🇸🇬 SG', keywords: ['新加坡', 'SG', 'Singapore'] },
  { id: 'us', label: '🇺🇸 US', keywords: ['美国', 'US', 'United States'] },
  { id: 'tw', label: '🇹🇼 TW', keywords: ['台湾', 'TW', 'Taiwan'] },
  { id: 'kr', label: '🇰🇷 KR', keywords: ['韩国', 'KR', 'Korea'] }
]

function escapeSingleQuote(s: string): string {
  return s.replace(/\\/g, '\\\\').replace(/'/g, "\\'")
}

export function normalizeKeywordList(raw: string | string[]): string[] {
  const arr = Array.isArray(raw) ? raw : raw.split(/[,，\n]/)
  const seen = new Set<string>()
  const out: string[] = []
  for (const item of arr) {
    const clean = item.trim().replace(/^['"]|['"]$/g, '')
    if (!clean) continue
    const low = clean.toLowerCase()
    if (!seen.has(low)) {
      seen.add(low)
      out.push(clean)
    }
  }
  return out
}

export function buildCompositeFilterExpression(opts: {
  subTag?: string
  includeKeywords?: string[]
  excludeKeywords?: string[]
}): string {
  const clauses: string[] = []
  const sub = (opts.subTag || '').trim()
  if (sub) {
    clauses.push(`subtag(${sub})`)
  }
  const inc = normalizeKeywordList(opts.includeKeywords || [])
  if (inc.length > 0) {
    clauses.push(`name(${inc.map(k => `keyword: '${escapeSingleQuote(k)}'`).join(', ')})`)
  }
  const exc = normalizeKeywordList(opts.excludeKeywords || [])
  if (exc.length > 0) {
    clauses.push(`!name(${exc.map(k => `keyword: '${escapeSingleQuote(k)}'`).join(', ')})`)
  }
  return clauses.join(' && ')
}

function parseNameArgs(inner: string): { isKeyword: boolean; values: string[] } {
  const parts = inner.split(',').map(s => s.trim()).filter(Boolean)
  let isKeyword = false
  const values: string[] = []
  for (const p of parts) {
    if (/^keyword\s*:/i.test(p)) {
      isKeyword = true
      const v = p.replace(/^keyword\s*:/i, '').trim().replace(/^['"]|['"]$/g, '')
      if (v) values.push(v)
    } else if (/^regex\s*:/i.test(p)) {
      isKeyword = true
      const v = p.replace(/^regex\s*:/i, '').trim().replace(/^['"]|['"]$/g, '')
      if (v) values.push(v)
    } else {
      const v = p.replace(/^['"]|['"]$/g, '')
      if (v) values.push(v)
    }
  }
  return { isKeyword, values }
}

export function parseCompositeFilterExpression(expr: string): {
  subTag: string
  includeKeywords: string[]
  excludeKeywords: string[]
} | null {
  const trimmed = expr.trim().replace(/^filter:\s*/, '')
  if (!trimmed) return null
  const parts = trimmed.split('&&').map(s => s.trim()).filter(Boolean)
  let subTag = ''
  const includeKeywords: string[] = []
  const excludeKeywords: string[] = []

  for (const part of parts) {
    const neg = part.startsWith('!')
    const body = neg ? part.slice(1).trim() : part
    if (!neg && body.startsWith('subtag(') && body.endsWith(')')) {
      subTag = body.slice(7, -1).trim().replace(/^['"]|['"]$/g, '')
    } else if (body.startsWith('name(') && body.endsWith(')')) {
      const parsed = parseNameArgs(body.slice(5, -1))
      if (!parsed.isKeyword && !neg && parts.length === 1) {
        // Pure exact node name list `name(node1, node2)` -> handled by 'nodes' mode
        return null
      }
      if (neg) excludeKeywords.push(...parsed.values)
      else includeKeywords.push(...parsed.values)
    } else {
      return null
    }
  }
  if (!subTag && includeKeywords.length === 0 && excludeKeywords.length === 0) return null
  return {
    subTag,
    includeKeywords: normalizeKeywordList(includeKeywords),
    excludeKeywords: normalizeKeywordList(excludeKeywords)
  }
}

function evalSingleClause(node: OverviewNodeItem, clause: string, singleSubFallback: boolean): boolean {
  const raw = clause.trim()
  if (!raw) return true
  const neg = raw.startsWith('!')
  const body = (neg ? raw.slice(1) : raw).trim()
  let matched = true

  if (body.startsWith('subtag(') && body.endsWith(')')) {
    const tags = body
      .slice(7, -1)
      .split(',')
      .map(s => s.trim().replace(/^['"]|['"]$/g, '').toLowerCase())
      .filter(Boolean)
    if (tags.length === 0) {
      matched = true
    } else {
      const hayKey = (node.key || '').toLowerCase()
      const hayName = (node.name || '').toLowerCase()
      matched = tags.some(tag => hayKey.includes(tag) || hayName.includes(tag))
      if (!matched && singleSubFallback) matched = true
    }
  } else if (body.startsWith('name(') && body.endsWith(')')) {
    const inner = body.slice(5, -1)
    const parts = inner.split(',').map(s => s.trim()).filter(Boolean)
    const nName = (node.name || '').toLowerCase()
    const nKey = (node.key || '').toLowerCase()

    matched = parts.some(p => {
      if (/^keyword\s*:/i.test(p)) {
        const kw = p.replace(/^keyword\s*:/i, '').trim().replace(/^['"]|['"]$/g, '').toLowerCase()
        return kw !== '' && (nName.includes(kw) || nKey.includes(kw))
      }
      if (/^regex\s*:/i.test(p)) {
        const pat = p.replace(/^regex\s*:/i, '').trim().replace(/^['"]|['"]$/g, '')
        try {
          const re = new RegExp(pat, 'i')
          return re.test(node.name || '') || re.test(node.key || '')
        } catch {
          return false
        }
      }
      const exact = p.replace(/^['"]|['"]$/g, '').toLowerCase()
      return exact !== '' && (nName === exact || nKey === exact || nName.includes(exact))
    })
  } else if (body.startsWith('dport(') || body.startsWith('tag(')) {
    matched = true
  }

  return neg ? !matched : matched
}

/**
 * Evaluates dae `filter:` lines sequentially against candidate nodes.
 * Multiple `filter:` lines in dae are evaluated as chained pipeline filters (AND across lines if multiple non-subtag,
 * or union when multiple independent `filter:` rules select disjoint sets; here each filter line's `&&` clauses
 * must all hold, and if multiple lines exist we match nodes satisfying the combined filters accurately).
 */
export function matchNodesByFilterLines(
  nodes: OverviewNodeItem[],
  filterLines: string[],
  singleSubFallback = false
): OverviewNodeItem[] {
  const cleanLines = filterLines
    .map(l => l.trim().replace(/^filter:\s*/, ''))
    .filter(l => l !== '' && !l.startsWith('#'))

  if (cleanLines.length === 0) return nodes

  // In dae, multiple `filter:` directives in a group are UNIONed unless prefixed by `&&` on a single line.
  // However, if a line is purely negation (`!name(...)`), users typically expect it to exclude from the previous set.
  const positiveLines = cleanLines.filter(l => !l.startsWith('!'))
  const negativeLines = cleanLines.filter(l => l.startsWith('!'))

  let pool: OverviewNodeItem[]
  if (positiveLines.length === 0) {
    pool = [...nodes]
  } else {
    const matchedKeys = new Set<string>()
    pool = []
    for (const node of nodes) {
      const hitsAnyLine = positiveLines.some(line => {
        const clauses = line.split('&&').map(c => c.trim()).filter(Boolean)
        return clauses.every(c => evalSingleClause(node, c, singleSubFallback))
      })
      if (hitsAnyLine && !matchedKeys.has(node.key)) {
        matchedKeys.add(node.key)
        pool.push(node)
      }
    }
  }

  if (negativeLines.length > 0) {
    pool = pool.filter(node =>
      negativeLines.every(line => {
        const clauses = line.split('&&').map(c => c.trim()).filter(Boolean)
        return clauses.every(c => evalSingleClause(node, c, false))
      })
    )
  }

  return pool
}
