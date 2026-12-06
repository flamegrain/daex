import { isChineseLocale, lang } from '../composables/useSettings'

export interface ConfigRouteRule {
  condition: string
  target: string
  disabled?: boolean
}

export type ConflictSeverity = 'error' | 'warning' | 'info'

export interface RoutingConflict {
  id: string
  severity: ConflictSeverity
  ruleIndices: number[] // 涉及的规则索引 (0-based)
  title: string
  message: string
  suggestion: string
}

export interface RoutingHealthReport {
  totalRules: number
  hasErrors: boolean
  hasWarnings: boolean
  conflicts: RoutingConflict[]
  ruleStatusMap: Record<number, { severity: ConflictSeverity; count: number; messages: string[] }>
}

/**
 * 结构化解析 dae condition 字符串
 */
export interface ParsedConditionItem {
  negated: boolean // 是否有 !
  type: 'domain' | 'dip' | 'sip' | 'dport' | 'sport' | 'l4proto' | 'ipversion' | 'pname' | 'mac' | 'dscp' | 'other'
  rawSub: string
  values: string[] // 括号内的参数列表 (以逗号分隔清理后的值)
  isBroadDomain?: boolean // 是否属于宽泛域名如 geosite:cn 或泛域名
  isBroadDip?: boolean // 是否属于宽泛 IP 如 geoip:cn 或大网段
}

export interface ParsedRouteRule {
  index: number
  rawCondition: string
  target: string
  isFallback: boolean
  items: ParsedConditionItem[]
}

export function parseCondition(condStr: string): ParsedConditionItem[] {
  const trimmed = condStr.trim()
  if (!trimmed || trimmed === 'fallback') return []

  // 按 && 拆分各个子条件
  const parts = trimmed.split('&&').map(p => p.trim()).filter(Boolean)
  const items: ParsedConditionItem[] = []

  for (const part of parts) {
    let raw = part
    const negated = raw.startsWith('!')
    if (negated) {
      raw = raw.slice(1).trim()
    }

    // 匹配 func(args)
    const match = raw.match(/^([a-zA-Z0-9_]+)\((.*)\)$/)
    if (!match) {
      items.push({
        negated,
        type: 'other',
        rawSub: raw,
        values: [raw]
      })
      continue
    }

    const funcName = match[1].toLowerCase()
    const innerArgs = match[2].split(',').map(s => s.trim().replace(/^['"]|['"]$/g, '')).filter(Boolean)

    let type: ParsedConditionItem['type'] = 'other'
    let isBroadDomain = false
    let isBroadDip = false

    if (funcName === 'domain') {
      type = 'domain'
      // 判断是否宽泛
      for (const val of innerArgs) {
        if (val.startsWith('geosite:cn') || val === 'cn' || !val.includes('.')) {
          isBroadDomain = true
        }
      }
    } else if (funcName === 'dip') {
      type = 'dip'
      for (const val of innerArgs) {
        if (val.startsWith('geoip:cn') || val === '0.0.0.0/0') {
          isBroadDip = true
        }
      }
    } else if (funcName === 'sip') {
      type = 'sip'
    } else if (funcName === 'dport') {
      type = 'dport'
    } else if (funcName === 'sport') {
      type = 'sport'
    } else if (funcName === 'l4proto') {
      type = 'l4proto'
    } else if (funcName === 'ipversion') {
      type = 'ipversion'
    } else if (funcName === 'pname') {
      type = 'pname'
    } else if (funcName === 'mac') {
      type = 'mac'
    } else if (funcName === 'dscp') {
      type = 'dscp'
    }

    items.push({
      negated,
      type,
      rawSub: raw,
      values: innerArgs,
      isBroadDomain,
      isBroadDip
    })
  }

  return items
}

/**
 * 诊断整个分流路由列表中的冲突、阴影死规则、fallback 顺序等
 */
export function analyzeRoutingConflicts(
  rules: ConfigRouteRule[],
  availableGroups: string[] = []
): RoutingHealthReport {
  const conflicts: RoutingConflict[] = []
  const ruleStatusMap: Record<number, { severity: ConflictSeverity; count: number; messages: string[] }> = {}

  function markRule(idx: number, sev: ConflictSeverity, msg: string) {
    if (!ruleStatusMap[idx]) {
      ruleStatusMap[idx] = { severity: sev, count: 0, messages: [] }
    }
    const cur = ruleStatusMap[idx]
    if (sev === 'error') cur.severity = 'error'
    else if (sev === 'warning' && cur.severity !== 'error') cur.severity = 'warning'
    cur.count++
    cur.messages.push(msg)
  }

  // 解析所有启用的规则 (跳过已停用的规则，避免误报冲突)
  const parsedRules: ParsedRouteRule[] = rules
    .map((r, idx) => ({
      index: idx,
      rawCondition: r.condition.trim(),
      target: r.target.trim(),
      isFallback: r.condition.trim() === 'fallback',
      items: parseCondition(r.condition),
      disabled: Boolean(r.disabled)
    }))
    .filter(r => !r.disabled)

  const isEn = !isChineseLocale(lang.value)
  const groupSet = new Set(availableGroups)
  const builtinTargets = new Set(['direct', 'must_direct', 'block'])

  // 1. Fallback checks
  const fallbackIndices = parsedRules
    .filter(r => r.isFallback)
    .map(r => r.index)

  if (fallbackIndices.length > 1) {
    const lineList = fallbackIndices.map(i => i + 1).join(', ')
    conflicts.push({
      id: 'multiple-fallback',
      severity: 'error',
      ruleIndices: fallbackIndices,
      title: isEn ? 'Multiple Fallback Rules Detected' : '存在多个 Fallback 兜底规则',
      message: isEn
        ? `Lines ${lineList} are all configured as fallback rules. dae only allows a single fallback outbound.`
        : `检测到第 ${lineList} 行均为 fallback 规则。dae 只允许一个兜底出口。`,
      suggestion: isEn
        ? 'Remove duplicate fallback rules and keep only the final fallback outbound.'
        : '请删除多余的 fallback 规则，仅保留最后一条兜底出口。'
    })
    fallbackIndices.forEach(i => markRule(i, 'error', isEn ? 'Duplicate fallback rule' : '重复的 fallback 兜底规则'))
  }

  if (fallbackIndices.length >= 1) {
    const firstFallbackIdx = fallbackIndices[0]
    const deadIndices = parsedRules.filter(r => r.index > firstFallbackIdx).map(r => r.index)
    if (deadIndices.length > 0) {
      for (const di of deadIndices) {
        markRule(di, 'error', isEn ? 'Placed after fallback — unreachable (dead rule)' : '位于 fallback 兜底之后，永远无法被执行 (死规则)')
      }
      const deadList = deadIndices.map(i => i + 1).join(', ')
      conflicts.push({
        id: 'fallback-not-last',
        severity: 'error',
        ruleIndices: [firstFallbackIdx, ...deadIndices],
        title: isEn ? 'Fallback Rule Is Not Last (Creates Dead Rules)' : 'Fallback 兜底规则未置于末尾 (产生死规则)',
        message: isEn
          ? `Line ${firstFallbackIdx + 1} is a fallback rule, but ${deadIndices.length} rule(s) follow it (lines ${deadList}). Because fallback matches all remaining traffic, subsequent rules will never be evaluated.`
          : `第 ${firstFallbackIdx + 1} 行配置了 fallback 兜底出口，但其下方仍有 ${deadIndices.length} 条分流规则 (第 ${deadList} 行)。根据 dae 规范，fallback 命中后立即终止，其后的所有规则将永远不会被匹配！`,
        suggestion: isEn
          ? 'Drag the fallback rule to the bottom of the routing list.'
          : '请使用下方列表的排序按钮或直接拖动，将 fallback 规则移动到规则列表的最底端。'
      })
      markRule(firstFallbackIdx, 'error', isEn ? 'Fallback must be at the bottom' : 'Fallback 未置于列表末尾')
    }
  }

  // 2. Undefined policy groups
  parsedRules.forEach(r => {
    if (r.target && !builtinTargets.has(r.target) && groupSet.size > 0 && !groupSet.has(r.target)) {
      conflicts.push({
        id: `unknown-group-${r.index}`,
        severity: 'warning',
        ruleIndices: [r.index],
        title: isEn ? `Undefined Policy Group "${r.target}"` : `引用了未定义的策略组 "${r.target}"`,
        message: isEn
          ? `Rule #${r.index + 1} targets policy group "${r.target}", which is not defined in the current group list.`
          : `第 ${r.index + 1} 行分流规则指定了策略组 "${r.target}"，但当前配置的策略组列表中未定义该组。`,
        suggestion: isEn
          ? `Check the spelling or define an outbound policy group named "${r.target}" under Policy Groups.`
          : `请确认策略组拼写是否正确，或在「策略分组」选项卡中新增名为 "${r.target}" 的出站策略组。`
      })
      markRule(r.index, 'warning', isEn ? `Policy group "${r.target}" not defined` : `策略组 "${r.target}" 未定义`)
    }
  })

  // 3. Duplicate & Shadowed rules (First-Match-Wins)
  for (let i = 0; i < parsedRules.length; i++) {
    const ruleA = parsedRules[i]
    if (ruleA.isFallback) continue

    for (let j = i + 1; j < parsedRules.length; j++) {
      const ruleB = parsedRules[j]
      if (ruleB.isFallback) continue

      const idxA = ruleA.index
      const idxB = ruleB.index

      if (ruleA.rawCondition === ruleB.rawCondition) {
        if (ruleA.target === ruleB.target) {
          conflicts.push({
            id: `duplicate-${idxA}-${idxB}`,
            severity: 'warning',
            ruleIndices: [idxA, idxB],
            title: isEn ? `Duplicate Routing Rule (#${idxA + 1} & #${idxB + 1})` : `完全重复的分流规则 (#${idxA + 1} 与 #${idxB + 1})`,
            message: isEn
              ? `Lines ${idxA + 1} and ${idxB + 1} have identical conditions and targets ("${ruleA.rawCondition} -> ${ruleA.target}"). Line ${idxB + 1} is redundant.`
              : `第 ${idxA + 1} 行与第 ${idxB + 1} 行的匹配条件和目标出口完全一致 ("${ruleA.rawCondition} -> ${ruleA.target}")，第 ${idxB + 1} 行是冗余规则。`,
            suggestion: isEn
              ? `Remove the redundant rule on line ${idxB + 1}.`
              : `建议删除第 ${idxB + 1} 行的重复规则以精简配置。`
          })
          markRule(idxB, 'warning', isEn ? `Duplicate of line ${idxA + 1}` : `与第 ${idxA + 1} 行完全重复`)
        } else {
          conflicts.push({
            id: `contradiction-${idxA}-${idxB}`,
            severity: 'error',
            ruleIndices: [idxA, idxB],
            title: isEn ? `Conflicting Targets for Same Condition (#${idxA + 1} & #${idxB + 1})` : `条件相同但动作冲突 (#${idxA + 1} 与 #${idxB + 1})`,
            message: isEn
              ? `Lines ${idxA + 1} and ${idxB + 1} share condition "${ruleA.rawCondition}" but route to "${ruleA.target}" vs "${ruleB.target}". Under First-Match-Wins, line ${idxB + 1} will never execute.`
              : `第 ${idxA + 1} 行与第 ${idxB + 1} 行条件完全相同 ("${ruleA.rawCondition}")，但前者路由至 "${ruleA.target}"，后者路由至 "${ruleB.target}"。根据首条命中原则，第 ${idxB + 1} 行永远无法生效！`,
            suggestion: isEn
              ? `Remove line ${idxB + 1} or refine its condition to avoid a dead rule.`
              : `请删除第 ${idxB + 1} 行或修改其匹配条件以避免死规则。`
          })
          markRule(idxB, 'error', isEn ? `Shadowed by line ${idxA + 1} — never executes` : `被第 ${idxA + 1} 行遮蔽，永远无法生效`)
        }
        continue
      }

      const aRawSubs = new Set(ruleA.items.map(it => (it.negated ? '!' : '') + it.rawSub))
      const bRawSubs = new Set(ruleB.items.map(it => (it.negated ? '!' : '') + it.rawSub))

      let isASubsetOfB = true
      for (const aSub of aRawSubs) {
        if (!bRawSubs.has(aSub)) {
          isASubsetOfB = false
          break
        }
      }

      if (isASubsetOfB && ruleA.items.length < ruleB.items.length) {
        conflicts.push({
          id: `shadowed-${idxA}-${idxB}`,
          severity: 'warning',
          ruleIndices: [idxA, idxB],
          title: isEn ? `Shadowed Rule (#${idxB + 1} shadowed by #${idxA + 1})` : `阴影规则遮蔽 (#${idxB + 1} 被 #${idxA + 1} 遮蔽)`,
          message: isEn
            ? `Line ${idxA + 1} ("${ruleA.rawCondition}") is broader than line ${idxB + 1} ("${ruleB.rawCondition}"). Under top-down First-Match-Wins, matching traffic is always captured by line ${idxA + 1} ("${ruleA.target}") before reaching line ${idxB + 1}.`
            : `第 ${idxA + 1} 行条件 "${ruleA.rawCondition}" 比第 ${idxB + 1} 行条件 "${ruleB.rawCondition}" 更通用。由于 dae 遵循自上而下「首条命中即终止」原则，满足第 ${idxB + 1} 行的流量必定在第 ${idxA + 1} 行被提前拦截并路由到 "${ruleA.target}"，导致第 ${idxB + 1} 行永远不会被执行！`,
          suggestion: isEn
            ? `Move the more specific rule on line ${idxB + 1} above line ${idxA + 1}.`
            : `请调整规则顺序：将具体的第 ${idxB + 1} 行上移至第 ${idxA + 1} 行的上方，优先匹配特定流量。`
        })
        markRule(idxB, 'warning', isEn ? `Shadowed by broader rule on line ${idxA + 1}` : `被第 ${idxA + 1} 行通用规则遮蔽 (Shadowed)`)
        continue
      }

      const aDomains = ruleA.items.filter(it => it.type === 'domain' && !it.negated)
      const bDomains = ruleB.items.filter(it => it.type === 'domain' && !it.negated)
      if (aDomains.length === 1 && bDomains.length === 1 && ruleA.items.length === 1 && ruleB.items.length === 1) {
        const aVal = aDomains[0].values.join(',')
        const bVal = bDomains[0].values.join(',')
        if (aVal === 'geosite:cn' && (bVal.includes('baidu.com') || bVal.includes('qq.com') || bVal.includes('bilibili.com'))) {
          conflicts.push({
            id: `domain-shadow-${idxA}-${idxB}`,
            severity: 'info',
            ruleIndices: [idxA, idxB],
            title: isEn ? `Domain Rule Ordering (#${idxB + 1} may be covered by #${idxA + 1})` : `域名规则顺序建议 (#${idxB + 1} 可能被 #${idxA + 1} 覆盖)`,
            message: isEn
              ? `Line ${idxA + 1} matches broad "domain(geosite:cn)", which may capture "${bVal}" on line ${idxB + 1} first.`
              : `第 ${idxA + 1} 行已匹配广泛规则 "domain(geosite:cn)"，位于下方的中国大陆具体域名 "${bVal}" (第 ${idxB + 1} 行) 可能会先被上一条规则命中。`,
            suggestion: isEn
              ? `If you want special routing (${ruleB.target}) for "${bVal}", move it above "domain(geosite:cn)".`
              : `如果希望对 "${bVal}" 施加特殊路由动作 (${ruleB.target})，请将其上移到 "domain(geosite:cn)" 规则的前面。`
          })
        }
      }
    }
  }

  // 4. Best practice: LAN private IP bypass
  const hasPrivateBypass = parsedRules.some(r => {
    return r.items.some(it => {
      if (it.type === 'dip' && !it.negated) {
        return it.values.some(v => v.includes('geoip:private') || v.includes('192.168.') || v.includes('10.0.') || v.includes('172.16.'))
      }
      return false
    }) && (r.target === 'direct' || r.target === 'must_direct')
  })

  if (!hasPrivateBypass && rules.length > 0) {
    conflicts.push({
      id: 'missing-private-bypass',
      severity: 'info',
      ruleIndices: [],
      title: isEn ? 'Add LAN Private IP Direct Rule' : '建议添加局域网私有 IP 直连规则',
      message: isEn
        ? 'No direct rule for private LAN IPs (e.g. geoip:private) was detected. If fallback routes through a proxy group, local devices or gateway admin panels may become unreachable.'
        : '当前分流规则中未检测到对局域网私网 IP (如 geoip:private) 的直连规则。若兜底规则或其他宽泛规则走向代理组，可能导致局域网设备互访受阻或网关管理面板无法打开。',
      suggestion: isEn
        ? 'Add "dip(geoip:private) -> direct" at the top of your routing rules.'
        : '建议在规则列表顶部添加一条分流规则：匹配条件为 "dip(geoip:private)"，目标出口为 "direct"。'
    })
  }

  // 5. Upstream DNS loop protection
  parsedRules.forEach(r => {
    const hasDnsCondition = r.items.some(it => {
      if (it.type === 'dport' && it.values.some(p => p === '53')) return true
      if (it.type === 'dip' && it.values.some(ip => ip.includes('223.5.5.5') || ip.includes('119.29.29.29') || ip.includes('8.8.8.8') || ip.includes('1.1.1.1'))) return true
      return false
    })

    if (hasDnsCondition && r.target === 'direct') {
      conflicts.push({
        id: `dns-loop-risk-${r.index}`,
        severity: 'info',
        ruleIndices: [r.index],
        title: isEn ? `Use must_direct for Upstream DNS (#${r.index + 1})` : `上游 DNS 建议使用 must_direct (#${r.index + 1})`,
        message: isEn
          ? `Line ${r.index + 1} matches DNS traffic with target "direct". When dae DNS hijacking is active, plain "direct" may still be intercepted and cause recursion loops.`
          : `第 ${r.index + 1} 行匹配了 DNS 流量/上游服务器，当前动作为 "direct"。在 dae 开启 DNS 嗅探劫持的环境下，普通的 direct 可能会被再次捕获引发潜在递归回环。`,
        suggestion: isEn
          ? 'Change target to "must_direct" to bypass DNS interception cleanly.'
          : '建议将目标动作更改为 "must_direct"（强制直连且免除 DNS 劫持），确保 DNS 解析安全稳定。'
      })
    }
  })

  const hasErrors = conflicts.some(c => c.severity === 'error')
  const hasWarnings = conflicts.some(c => c.severity === 'warning')

  return {
    totalRules: rules.length,
    hasErrors,
    hasWarnings,
    conflicts,
    ruleStatusMap
  }
}
