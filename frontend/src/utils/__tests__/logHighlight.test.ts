import { describe, it, expect } from 'vitest'
import { escapeHtml, escapeRegExp, highlightLogText } from '../logHighlight'

describe('logHighlight (XSS safety & search highlighting)', () => {
  it('escapes HTML special characters in untrusted log text', () => {
    expect(escapeHtml('<script>alert("xss")</script>')).toBe(
      '&lt;script&gt;alert(&quot;xss&quot;)&lt;/script&gt;'
    )
    expect(escapeHtml("a & b 'single'")).toBe('a &amp; b &#39;single&#39;')
  })

  it('prevents XSS payloads when rendered with or without a search query', () => {
    const payload = '<img src=x onerror=alert(1)>'
    const noQuery = highlightLogText(payload, '')
    expect(noQuery).not.toContain('<img')
    expect(noQuery).toBe('&lt;img src=x onerror=alert(1)&gt;')

    const withQuery = highlightLogText(payload, 'onerror')
    expect(withQuery).not.toContain('<img')
    expect(withQuery).toBe('&lt;img src=x <mark class="log-mark">onerror</mark>=alert(1)&gt;')
  })

  it('escapes regex metacharacters in search queries', () => {
    expect(escapeRegExp('a.b+c*(d)?[e]')).toBe('a\\.b\\+c\\*\\(d\\)\\?\\[e\\]')
    const line = 'matched domain (example.com) [tcp]'
    expect(highlightLogText(line, '(example.com)')).toBe(
      'matched domain <mark class="log-mark">(example.com)</mark> [tcp]'
    )
  })

  it('highlights all case-insensitive occurrences and trims whitespace queries', () => {
    const out = highlightLogText('DNS lookup dns.google failed: DNS timeout', '  dns ')
    expect(out).toBe(
      '<mark class="log-mark">DNS</mark> lookup <mark class="log-mark">dns</mark>.google failed: <mark class="log-mark">DNS</mark> timeout'
    )
    expect(highlightLogText('plain text', '   ')).toBe('plain text')
  })

  it('safely matches queries containing HTML angle brackets', () => {
    const out = highlightLogText('raw <tag> value', '<tag>')
    expect(out).toBe('raw <mark class="log-mark">&lt;tag&gt;</mark> value')
  })
})
