#!/usr/bin/env node
/**
 * daeX typography guard (design spec V4).
 *
 * Fails the build when a style declaration uses a font-size, font-weight or
 * font-family outside of the design tokens defined in src/styles/tokens.css.
 *
 *   node scripts/check-typography.mjs          # check, exit 1 on violations
 *   node scripts/check-typography.mjs --colors # also report raw hex colors (warning only)
 */
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const srcDir = join(root, 'src')
const reportColors = process.argv.includes('--colors')

const ALLOWED_SIZE = /^(var\(--fs-(xs|sm|md|lg|xl)\)|inherit|1em|100%)$/
const ALLOWED_WEIGHT = /^(var\(--fw-(regular|medium|semibold)\)|400|500|600|inherit)$/
const ALLOWED_FAMILY = /^(var\(--font-(ui|mono)\)|inherit)$/
const CANVAS_SIZES = new Set(['11px', '12px', '13px', '14px', '16px'])

function walk(dir, out = []) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p, out)
    else if (/\.(vue|css|ts)$/.test(name)) out.push(p)
  }
  return out
}

/** Extract CSS text from a file together with the starting line offset of each chunk. */
function cssChunks(file, text) {
  if (file.endsWith('.css')) return [{ css: text, line: 1 }]
  const chunks = []
  if (file.endsWith('.vue')) {
    const re = /<style[^>]*>([\s\S]*?)<\/style>/g
    let m
    while ((m = re.exec(text))) {
      const line = text.slice(0, m.index).split('\n').length
      chunks.push({ css: m[1], line })
    }
    // inline style="" attributes in the template
    const tpl = text.split(/<style[^>]*>/)[0]
    const inl = /style="([^"]*)"/g
    while ((m = inl.exec(tpl))) {
      const line = tpl.slice(0, m.index).split('\n').length
      chunks.push({ css: m[1], line, inline: true })
    }
  }
  return chunks
}

const violations = []
let hexCount = 0
const hexByFile = {}

for (const file of walk(srcDir)) {
  const rel = relative(root, file)
  const text = readFileSync(file, 'utf8')
  const isTokens = rel.endsWith('styles/tokens.css')

  if (file.endsWith('.ts') || file.endsWith('.vue')) {
    // Canvas font strings, e.g. ctx.font = '600 11px var(...)'
    const fontRe = /\.font\s*=\s*[`'"]([^`'"]+)[`'"]/g
    let m
    while ((m = fontRe.exec(text))) {
      const size = (m[1].match(/(\d+(?:\.\d+)?px)/) || [])[1]
      if (size && !CANVAS_SIZES.has(size)) {
        const line = text.slice(0, m.index).split('\n').length
        violations.push(`${rel}:${line}  canvas font size "${size}" is not in the type scale`)
      }
    }
  }

  if (isTokens) continue
  for (const chunk of cssChunks(file, text)) {
    const lines = chunk.css.split('\n')
    lines.forEach((ln, i) => {
      const lineNo = chunk.line + i
      const decls = ln.split(';')
      for (const d of decls) {
        const mm = d.match(/(?:^|[\s{])(font-size|font-weight|font-family|font)\s*:\s*([^;}]+)/)
        if (!mm) continue
        const prop = mm[1]
        const val = mm[2].replace(/!important/, '').trim()
        if (prop === 'font-size' && !ALLOWED_SIZE.test(val)) {
          violations.push(`${rel}:${lineNo}  font-size: ${val}`)
        } else if (prop === 'font-weight' && !ALLOWED_WEIGHT.test(val)) {
          violations.push(`${rel}:${lineNo}  font-weight: ${val}`)
        } else if (prop === 'font-family' && !ALLOWED_FAMILY.test(val)) {
          violations.push(`${rel}:${lineNo}  font-family: ${val}`)
        } else if (prop === 'font' && val !== 'inherit') {
          violations.push(`${rel}:${lineNo}  shorthand "font: ${val}" is not allowed, use tokens`)
        }
      }
      if (reportColors && !chunk.inline) {
        const hex = ln.match(/#[0-9a-fA-F]{3,8}\b/g)
        if (hex) {
          hexCount += hex.length
          hexByFile[rel] = (hexByFile[rel] || 0) + hex.length
        }
      }
    })
  }
}

if (reportColors) {
  console.log(`[typography] raw hex colors outside tokens: ${hexCount}`)
  for (const [f, n] of Object.entries(hexByFile).sort((a, b) => b[1] - a[1])) {
    console.log(`  ${String(n).padStart(4)}  ${f}`)
  }
}

if (violations.length) {
  console.error(`[typography] ${violations.length} violation(s) of design spec V4:`)
  for (const v of violations.slice(0, 200)) console.error('  ' + v)
  if (violations.length > 200) console.error(`  ... and ${violations.length - 200} more`)
  process.exit(1)
}
console.log('[typography] OK — all font sizes, weights and families use design tokens')
