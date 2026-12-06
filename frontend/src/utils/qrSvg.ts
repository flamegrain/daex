// Pure TypeScript ISO/IEC 18004 QR Code (EC Level L, Byte mode, Versions 1..20) SVG generator.
// Zero external dependencies; safe for encoding arbitrary proxy URIs up to ~850 UTF-8 bytes.

// Version capacity & RS block specs for EC Level L (codewords: [totalData, ecPerBlock, g1Blocks, g1Data, g2Blocks, g2Data])
const VERSION_L_SPECS: ReadonlyArray<[number, number, number, number, number, number]> = [
  [0, 0, 0, 0, 0, 0], // dummy 0
  [19, 7, 1, 19, 0, 0],     // v1
  [34, 10, 1, 34, 0, 0],    // v2
  [55, 15, 1, 55, 0, 0],    // v3
  [80, 20, 1, 80, 0, 0],    // v4
  [108, 26, 1, 108, 0, 0],  // v5
  [136, 18, 2, 68, 0, 0],   // v6
  [156, 20, 2, 78, 0, 0],   // v7
  [194, 24, 2, 97, 0, 0],   // v8
  [232, 30, 2, 116, 0, 0],  // v9
  [274, 18, 2, 68, 2, 69],  // v10
  [324, 20, 4, 81, 0, 0],   // v11
  [370, 24, 2, 92, 2, 93],  // v12
  [428, 26, 4, 107, 0, 0],  // v13
  [461, 30, 3, 115, 1, 116],// v14
  [523, 22, 5, 87, 1, 88],  // v15
  [589, 24, 5, 98, 1, 99],  // v16
  [647, 28, 1, 107, 5, 108],// v17
  [721, 30, 5, 120, 1, 121],// v18
  [795, 28, 3, 113, 4, 114],// v19
  [861, 28, 3, 107, 5, 108],// v20
]

const ALIGNMENT_PATTERNS: ReadonlyArray<ReadonlyArray<number>> = [
  [],
  [],
  [6, 18],
  [6, 22],
  [6, 26],
  [6, 30],
  [6, 34],
  [6, 22, 38],
  [6, 24, 42],
  [6, 26, 46],
  [6, 28, 50],
  [6, 30, 54],
  [6, 32, 58],
  [6, 34, 62],
  [6, 26, 46, 66],
  [6, 26, 48, 70],
  [6, 26, 50, 74],
  [6, 30, 54, 78],
  [6, 30, 56, 82],
  [6, 30, 58, 86],
  [6, 34, 62, 90],
]

// GF(256) with primitive polynomial 0x11d
const GF_EXP = new Uint8Array(512)
const GF_LOG = new Uint8Array(256)
;(function initGF() {
  let x = 1
  for (let i = 0; i < 255; i++) {
    GF_EXP[i] = x
    GF_LOG[x] = i
    x <<= 1
    if (x & 0x100) x ^= 0x11d
  }
  for (let i = 255; i < 512; i++) GF_EXP[i] = GF_EXP[i - 255]
})()

function gfMul(a: number, b: number): number {
  if (a === 0 || b === 0) return 0
  return GF_EXP[GF_LOG[a] + GF_LOG[b]]
}

function rsGeneratorPoly(degree: number): Uint8Array {
  let poly = new Uint8Array([1])
  for (let i = 0; i < degree; i++) {
    const next = new Uint8Array(poly.length + 1)
    const root = GF_EXP[i]
    for (let j = 0; j < poly.length; j++) {
      next[j] ^= poly[j]
      next[j + 1] ^= gfMul(poly[j], root)
    }
    poly = next
  }
  return poly
}

function rsComputeEC(data: Uint8Array, ecLen: number): Uint8Array {
  const gen = rsGeneratorPoly(ecLen)
  const rem = new Uint8Array(ecLen)
  for (let i = 0; i < data.length; i++) {
    const factor = data[i] ^ rem[0]
    for (let j = 0; j < ecLen - 1; j++) rem[j] = rem[j + 1]
    rem[ecLen - 1] = 0
    if (factor !== 0) {
      for (let j = 0; j < ecLen; j++) {
        rem[j] ^= gfMul(gen[j + 1], factor)
      }
    }
  }
  return rem
}

function formatBits(mask: number): number {
  // EC Level L = 01
  const data = (0b01 << 3) | (mask & 0x7)
  let rem = data << 10
  const poly = 0b10100110111
  for (let i = 14; i >= 10; i--) {
    if ((rem >> i) & 1) rem ^= poly << (i - 10)
  }
  return ((data << 10) | rem) ^ 0b101010000010010
}

function versionBits(ver: number): number {
  let rem = ver << 12
  const poly = 0b1111100100101
  for (let i = 17; i >= 12; i--) {
    if ((rem >> i) & 1) rem ^= poly << (i - 12)
  }
  return (ver << 12) | rem
}

export function encodeQRMatrix(text: string): { size: number; modules: Uint8Array } {
  const bytes = new TextEncoder().encode(text)
  let ver = 0
  for (let v = 1; v < VERSION_L_SPECS.length; v++) {
    const lenBits = v <= 9 ? 8 : 16
    const maxBytes = Math.floor((VERSION_L_SPECS[v][0] * 8 - 4 - lenBits) / 8)
    if (bytes.length <= maxBytes) {
      ver = v
      break
    }
  }
  if (ver === 0) {
    throw new Error(`QR payload too long (${bytes.length} bytes)`)
  }

  const [totalData, ecLen, g1Blocks, g1Data, g2Blocks, g2Data] = VERSION_L_SPECS[ver]

  // Build data bit stream: Mode 0100 (byte) + length + payload + terminator + padding
  const bits: number[] = []
  const pushBits = (val: number, len: number) => {
    for (let i = len - 1; i >= 0; i--) bits.push((val >> i) & 1)
  }
  pushBits(0b0100, 4)
  pushBits(bytes.length, ver <= 9 ? 8 : 16)
  for (const b of bytes) pushBits(b, 8)
  const capBits = totalData * 8
  for (let i = 0; i < 4 && bits.length < capBits; i++) bits.push(0)
  while (bits.length % 8 !== 0) bits.push(0)

  const dataCW = new Uint8Array(totalData)
  for (let i = 0; i < bits.length / 8; i++) {
    let v = 0
    for (let b = 0; b < 8; b++) v = (v << 1) | bits[i * 8 + b]
    dataCW[i] = v
  }
  const padBytes = [0xec, 0x11]
  let pi = 0
  for (let i = bits.length / 8; i < totalData; i++) {
    dataCW[i] = padBytes[pi++ % 2]
  }

  // Split into RS blocks and interleave
  const blocks: Uint8Array[] = []
  const ecs: Uint8Array[] = []
  let offset = 0
  for (let i = 0; i < g1Blocks; i++) {
    const blk = dataCW.slice(offset, offset + g1Data)
    offset += g1Data
    blocks.push(blk)
    ecs.push(rsComputeEC(blk, ecLen))
  }
  for (let i = 0; i < g2Blocks; i++) {
    const blk = dataCW.slice(offset, offset + g2Data)
    offset += g2Data
    blocks.push(blk)
    ecs.push(rsComputeEC(blk, ecLen))
  }

  const finalCW: number[] = []
  const maxBlockLen = Math.max(g1Data, g2Data)
  for (let i = 0; i < maxBlockLen; i++) {
    for (const blk of blocks) {
      if (i < blk.length) finalCW.push(blk[i])
    }
  }
  for (let i = 0; i < ecLen; i++) {
    for (const ec of ecs) finalCW.push(ec[i])
  }

  const size = ver * 4 + 17
  const modules = new Uint8Array(size * size)
  const isFunc = new Uint8Array(size * size)
  const setMod = (x: number, y: number, dark: boolean, fn = true) => {
    if (x < 0 || y < 0 || x >= size || y >= size) return
    modules[y * size + x] = dark ? 1 : 0
    if (fn) isFunc[y * size + x] = 1
  }

  // Finder patterns + separators
  const drawFinder = (cx: number, cy: number) => {
    for (let dy = -4; dy <= 4; dy++) {
      for (let dx = -4; dx <= 4; dx++) {
        const dist = Math.max(Math.abs(dx), Math.abs(dy))
        const dark = dist !== 2 && dist !== 4
        setMod(cx + dx, cy + dy, dark, true)
      }
    }
  }
  drawFinder(3, 3)
  drawFinder(size - 4, 3)
  drawFinder(3, size - 4)

  // Timing patterns
  for (let i = 8; i < size - 8; i++) {
    setMod(i, 6, i % 2 === 0, true)
    setMod(6, i, i % 2 === 0, true)
  }

  // Alignment patterns
  const centers = ALIGNMENT_PATTERNS[ver]
  for (let i = 0; i < centers.length; i++) {
    for (let j = 0; j < centers.length; j++) {
      const cx = centers[i]
      const cy = centers[j]
      if ((i === 0 && j === 0) || (i === 0 && j === centers.length - 1) || (i === centers.length - 1 && j === 0)) {
        continue
      }
      for (let dy = -2; dy <= 2; dy++) {
        for (let dx = -2; dx <= 2; dx++) {
          const dist = Math.max(Math.abs(dx), Math.abs(dy))
          setMod(cx + dx, cy + dy, dist !== 1, true)
        }
      }
    }
  }

  // Reserve format info & dark module
  setMod(8, size - 8, true, true)
  for (let i = 0; i < 9; i++) {
    if (i !== 6) {
      setMod(8, i, false, true)
      setMod(i, 8, false, true)
    }
  }
  for (let i = 0; i < 8; i++) {
    setMod(size - 1 - i, 8, false, true)
    setMod(8, size - 1 - i, false, true)
  }

  // Version info (>= 7)
  if (ver >= 7) {
    const vb = versionBits(ver)
    for (let i = 0; i < 18; i++) {
      const bit = ((vb >> i) & 1) === 1
      const a = Math.floor(i / 3)
      const b = size - 11 + (i % 3)
      setMod(a, b, bit, true)
      setMod(b, a, bit, true)
    }
  }

  // Place data bits in zigzag columns with Mask 0 ((x + y) % 2 === 0)
  const mask = 0
  let bitIdx = 0
  const totalBits = finalCW.length * 8
  for (let right = size - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5
    const upward = ((right + 1) & 2) === 0
    for (let vert = 0; vert < size; vert++) {
      const y = upward ? size - 1 - vert : vert
      for (let j = 0; j < 2; j++) {
        const x = right - j
        if (isFunc[y * size + x]) continue
        let dark = false
        if (bitIdx < totalBits) {
          dark = ((finalCW[bitIdx >> 3] >> (7 - (bitIdx & 7))) & 1) === 1
          bitIdx++
        }
        if ((x + y) % 2 === 0) dark = !dark
        modules[y * size + x] = dark ? 1 : 0
      }
    }
  }

  // Write format info for Mask 0
  const fb = formatBits(mask)
  for (let i = 0; i <= 5; i++) setMod(8, i, ((fb >> i) & 1) === 1, true)
  setMod(8, 7, ((fb >> 6) & 1) === 1, true)
  setMod(8, 8, ((fb >> 7) & 1) === 1, true)
  setMod(7, 8, ((fb >> 8) & 1) === 1, true)
  for (let i = 9; i < 15; i++) setMod(14 - i, 8, ((fb >> i) & 1) === 1, true)
  for (let i = 0; i < 8; i++) setMod(size - 1 - i, 8, ((fb >> i) & 1) === 1, true)
  for (let i = 8; i < 15; i++) setMod(8, size - 15 + i, ((fb >> i) & 1) === 1, true)
  setMod(8, size - 8, true, true)

  return { size, modules }
}

export function buildQRSvgDataUrl(text: string): string {
  const { size, modules } = encodeQRMatrix(text)
  const quiet = 3
  const vb = size + quiet * 2
  const parts: string[] = []
  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      if (modules[y * size + x]) {
        parts.push(`M${x + quiet},${y + quiet}h1v1h-1z`)
      }
    }
  }
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${vb} ${vb}" shape-rendering="crispEdges"><rect width="100%" height="100%" fill="#ffffff"/><path d="${parts.join('')}" fill="#0f172a"/></svg>`
  return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg)
}
