import { describe, it, expect } from 'vitest'
import {
  buildCompositeFilterExpression,
  parseCompositeFilterExpression,
  matchNodesByFilterLines,
  INFO_NODE_EXCLUDE_KEYWORDS
} from '../groupFilterMatcher'
import type { OverviewNodeItem } from '../../components/config/types'

const sampleNodes: OverviewNodeItem[] = [
  { key: 'sub1_hk_01', name: '🇭🇰 香港 IEPL 01', protocol: 'VLESS', address: '1.1.1.1', port: '443', country: 'HK', flag: '🇭🇰', active: true, latency: 35 },
  { key: 'sub1_jp_01', name: '🇯🇵 日本 东京 01', protocol: 'VLESS', address: '1.1.1.2', port: '443', country: 'JP', flag: '🇯🇵', active: true, latency: 55 },
  { key: 'sub1_us_01', name: '🇺🇸 美国 洛杉矶', protocol: 'Trojan', address: '1.1.1.3', port: '443', country: 'US', flag: '🇺🇸', active: true, latency: 140 },
  { key: 'sub1_info', name: '剩余流量：120GB', protocol: 'SS', address: '1.1.1.4', port: '443', country: 'Unknown', flag: '🌐', active: false, latency: 0 },
  { key: 'sub2_hk_02', name: 'HK 备用节点', protocol: 'VLESS', address: '1.1.1.5', port: '443', country: 'HK', flag: '🇭🇰', active: true, latency: 42 }
]

describe('groupFilterMatcher', () => {
  it('builds and parses composite filter expressions round-trip', () => {
    const expr = buildCompositeFilterExpression({
      subTag: 'my_sub',
      includeKeywords: ['香港', 'HK'],
      excludeKeywords: ['剩余', '过期']
    })
    expect(expr).toBe("subtag(my_sub) && name(keyword: '香港', keyword: 'HK') && !name(keyword: '剩余', keyword: '过期')")

    const parsed = parseCompositeFilterExpression(expr)
    expect(parsed).toEqual({
      subTag: 'my_sub',
      includeKeywords: ['香港', 'HK'],
      excludeKeywords: ['剩余', '过期']
    })
  })

  it('matches nodes accurately with subtag + include + exclude', () => {
    const expr = buildCompositeFilterExpression({
      subTag: 'sub1',
      includeKeywords: ['香港', '日本'],
      excludeKeywords: INFO_NODE_EXCLUDE_KEYWORDS
    })
    const matched = matchNodesByFilterLines(sampleNodes, [expr])
    expect(matched.map(n => n.key)).toEqual(['sub1_hk_01', 'sub1_jp_01'])
  })

  it('excludes info nodes cleanly from a subscription', () => {
    const expr = buildCompositeFilterExpression({
      subTag: 'sub1',
      excludeKeywords: ['剩余', '过期']
    })
    const matched = matchNodesByFilterLines(sampleNodes, [expr])
    expect(matched.map(n => n.key)).toEqual(['sub1_hk_01', 'sub1_jp_01', 'sub1_us_01'])
  })

  it('supports regex and negation in custom filter lines', () => {
    const matched = matchNodesByFilterLines(sampleNodes, [
      "name(regex: 'HK|香港')",
      "!name(keyword: '备用')"
    ])
    expect(matched.map(n => n.key)).toEqual(['sub1_hk_01'])
  })
})
