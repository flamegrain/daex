import { describe, it, expect } from 'vitest'
import { encodeQRMatrix, buildQRSvgDataUrl } from '../qrSvg'

describe('qrSvg pure QR encoder', () => {
  it('encodes short and long URIs into valid square QR matrices', () => {
    const m1 = encodeQRMatrix('https://daex.example.test')
    expect(m1.size).toBeGreaterThanOrEqual(21)
    expect(m1.modules.length).toBe(m1.size * m1.size)
    // Top-left finder pattern corner must be dark
    expect(m1.modules[0]).toBe(1)

    const longPayload = 'https://node.example.test:443/?' + 'a=1&'.repeat(80)
    const m2 = encodeQRMatrix(longPayload)
    expect(m2.size).toBeGreaterThan(m1.size)
    expect(m2.modules.length).toBe(m2.size * m2.size)
  })

  it('builds a valid SVG data URL', () => {
    const uri = buildQRSvgDataUrl('daex-test-node')
    expect(uri.startsWith('data:image/svg+xml;charset=utf-8,')).toBe(true)
    const decoded = decodeURIComponent(uri.slice('data:image/svg+xml;charset=utf-8,'.length))
    expect(decoded).toContain('<svg ')
    expect(decoded).toContain('<path d="M')
  })
})
