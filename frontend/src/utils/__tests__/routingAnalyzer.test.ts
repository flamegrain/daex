import { describe, it, expect } from 'vitest'
import { parseCondition, analyzeRoutingConflicts } from '../routingAnalyzer'

describe('routingAnalyzer', () => {
  describe('parseCondition', () => {
    it('parses compound conditions with negation and quoted arguments', () => {
      const items = parseCondition('!domain(geosite:cn) && dport(443, 80) && dip("geoip:private")')
      expect(items).toHaveLength(3)
      expect(items[0]).toMatchObject({
        negated: true,
        type: 'domain',
        values: ['geosite:cn'],
        isBroadDomain: true,
      })
      expect(items[1]).toMatchObject({
        negated: false,
        type: 'dport',
        values: ['443', '80'],
      })
      expect(items[2]).toMatchObject({
        negated: false,
        type: 'dip',
        values: ['geoip:private'],
      })
    })

    it('returns empty array for fallback or empty condition', () => {
      expect(parseCondition('fallback')).toEqual([])
      expect(parseCondition('   ')).toEqual([])
    })
  })

  describe('analyzeRoutingConflicts', () => {
    it('reports healthy routing list without errors or warnings', () => {
      const report = analyzeRoutingConflicts(
        [
          { condition: 'pname(NetworkManager, daex)', target: 'must_direct' },
          { condition: 'dip(geoip:private)', target: 'direct' },
          { condition: 'domain(geosite:cn)', target: 'direct' },
          { condition: 'fallback', target: 'proxy' },
        ],
        ['proxy']
      )
      expect(report.hasErrors).toBe(false)
      expect(report.hasWarnings).toBe(false)
      expect(report.conflicts).toHaveLength(0)
    })

    it('detects dead rules placed after fallback and multiple fallbacks', () => {
      const report = analyzeRoutingConflicts(
        [
          { condition: 'dip(geoip:private)', target: 'direct' },
          { condition: 'fallback', target: 'proxy' },
          { condition: 'domain(geosite:cn)', target: 'direct' },
          { condition: 'fallback', target: 'direct' },
        ],
        ['proxy']
      )
      expect(report.hasErrors).toBe(true)
      const ids = report.conflicts.map(c => c.id)
      expect(ids).toContain('multiple-fallback')
      expect(ids).toContain('fallback-not-last')
      expect(report.ruleStatusMap[2]?.severity).toBe('error')
    })

    it('detects exact duplicates, contradicting targets, shadowed rules, and undefined groups', () => {
      const report = analyzeRoutingConflicts(
        [
          { condition: 'dip(geoip:private)', target: 'direct' },
          { condition: 'domain(google.com)', target: 'proxy' },
          { condition: 'domain(google.com)', target: 'proxy' }, // duplicate
          { condition: 'domain(google.com)', target: 'direct' }, // contradiction
          { condition: 'domain(google.com) && dport(443)', target: 'missing_grp' }, // shadowed + undefined group
          { condition: 'fallback', target: 'proxy' },
        ],
        ['proxy']
      )
      expect(report.hasErrors).toBe(true)
      expect(report.hasWarnings).toBe(true)
      const ids = report.conflicts.map(c => c.id)
      expect(ids.some(id => id.startsWith('duplicate-'))).toBe(true)
      expect(ids.some(id => id.startsWith('contradiction-'))).toBe(true)
      expect(ids.some(id => id.startsWith('shadowed-'))).toBe(true)
      expect(ids.some(id => id.startsWith('unknown-group-'))).toBe(true)
    })

    it('ignores disabled rules when evaluating conflicts', () => {
      const report = analyzeRoutingConflicts(
        [
          { condition: 'dip(geoip:private)', target: 'direct' },
          { condition: 'fallback', target: 'proxy', disabled: true },
          { condition: 'domain(geosite:cn)', target: 'direct' },
          { condition: 'fallback', target: 'proxy' },
        ],
        ['proxy']
      )
      expect(report.hasErrors).toBe(false)
      expect(report.hasWarnings).toBe(false)
    })

    it('suggests private IP bypass and must_direct for DNS port 53 rules', () => {
      const report = analyzeRoutingConflicts(
        [
          { condition: 'dport(53)', target: 'direct' },
          { condition: 'fallback', target: 'proxy' },
        ],
        ['proxy']
      )
      const ids = report.conflicts.map(c => c.id)
      expect(ids).toContain('missing-private-bypass')
      expect(ids).toContain('dns-loop-risk-0')
    })
  })
})
