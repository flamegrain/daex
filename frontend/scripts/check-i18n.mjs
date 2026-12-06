#!/usr/bin/env node
/**
 * Multi-Language i18n Parity Guard
 * Automatically discovers every locale pack in frontend/src/locales/*.ts (excluding registry.ts)
 * and verifies:
 *  - 0 duplicate keys in any locale pack
 *  - 100% key symmetry against canonical base zh-CN.ts (no missing or orphaned keys)
 *  - No empty values (except explicitly allowlisted suffix keys)
 *  - Exact {placeholder} interpolation parity across ALL locales
 */
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const localesDir = path.resolve(__dirname, '../src/locales')

function parseLocaleFile(filePath) {
  const src = fs.readFileSync(filePath, 'utf8')
  const seen = new Set()
  const duplicates = []
  const keyRe = /^\s*['"]([^'"]+)['"]\s*:/gm
  let m
  while ((m = keyRe.exec(src))) {
    if (seen.has(m[1])) duplicates.push(m[1])
    seen.add(m[1])
  }

  const objMatch = src.match(/=\s*(\{[\s\S]*\})\s*export default/)
  if (!objMatch) {
    throw new Error(`Could not locate locale object literal in ${filePath}`)
  }
  const obj = new Function(`return (${objMatch[1]})`)()
  return { obj, duplicates }
}

const files = fs
  .readdirSync(localesDir)
  .filter((f) => f.endsWith('.ts') && f !== 'registry.ts')
  .sort()

if (!files.includes('zh-CN.ts')) {
  console.error('[i18n] FAILED: canonical zh-CN.ts not found')
  process.exit(1)
}

const base = parseLocaleFile(path.join(localesDir, 'zh-CN.ts'))
const baseKeys = Object.keys(base.obj)
const errors = []

if (base.duplicates.length) {
  errors.push(`Duplicate keys in zh-CN.ts: ${base.duplicates.join(', ')}`)
}

// Keys where non-Chinese locales legitimately have an empty suffix (e.g. "日")
const ALLOW_EMPTY_NON_ZH = new Set(['settings.day_suffix'])

for (const k of baseKeys) {
  const zv = String(base.obj[k] ?? '')
  if (!zv.trim()) errors.push(`Empty zh-CN value for key: ${k}`)
}

const summaries = [`zh-CN(${baseKeys.length})`]

for (const file of files) {
  if (file === 'zh-CN.ts') continue
  const code = file.replace(/\.ts$/, '')
  const loc = parseLocaleFile(path.join(localesDir, file))
  if (loc.duplicates.length) {
    errors.push(`Duplicate keys in ${file}: ${loc.duplicates.slice(0, 10).join(', ')}`)
  }
  const locKeys = Object.keys(loc.obj)
  const missing = baseKeys.filter((k) => !(k in loc.obj))
  const extra = locKeys.filter((k) => !(k in base.obj))

  if (missing.length) {
    errors.push(`Missing in ${file} (${missing.length}): ${missing.slice(0, 12).join(', ')}`)
  }
  if (extra.length) {
    errors.push(`Orphaned/extra keys in ${file} (${extra.length}): ${extra.slice(0, 12).join(', ')}`)
  }

  for (const k of baseKeys) {
    if (!(k in loc.obj)) continue
    const zv = String(base.obj[k] ?? '')
    const lv = String(loc.obj[k] ?? '')
    if (!lv.trim() && !(ALLOW_EMPTY_NON_ZH.has(k) && code !== 'zh-TW')) {
      errors.push(`Empty ${code} value for key: ${k}`)
    }
    const zp = [...zv.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map((x) => x[1]).sort().join(',')
    const lp = [...lv.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map((x) => x[1]).sort().join(',')
    if (zp !== lp) {
      errors.push(`Placeholder mismatch on "${k}" in ${file}: zh-CN={${zp}} vs ${code}={${lp}}`)
    }
  }

  summaries.push(`${code}(${locKeys.length})`)
}

if (errors.length) {
  console.error('[i18n] FAILED:')
  for (const e of errors) console.error('  -', e)
  process.exit(1)
}

console.log(`[i18n] OK — ${files.length} locales verified (${summaries.join(', ')}) with 100% key & placeholder parity`)
