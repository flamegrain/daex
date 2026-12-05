#!/usr/bin/env node
/**
 * i18n Locale Parity Guard
 * Verifies 100% key symmetry, no duplicate keys, no empty strings,
 * and matching {placeholder} interpolation tokens between zh-CN.ts and en-US.ts.
 */
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const localesDir = path.resolve(__dirname, '../src/locales')

function parseLocaleFile(filePath) {
  const src = fs.readFileSync(filePath, 'utf8')
  // Check for duplicate keys in raw source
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

const zh = parseLocaleFile(path.join(localesDir, 'zh-CN.ts'))
const en = parseLocaleFile(path.join(localesDir, 'en-US.ts'))

const errors = []

if (zh.duplicates.length) errors.push(`Duplicate keys in zh-CN.ts: ${zh.duplicates.join(', ')}`)
if (en.duplicates.length) errors.push(`Duplicate keys in en-US.ts: ${en.duplicates.join(', ')}`)

const zhKeys = Object.keys(zh.obj)
const enKeys = Object.keys(en.obj)

const missingInEn = zhKeys.filter(k => !(k in en.obj))
const missingInZh = enKeys.filter(k => !(k in zh.obj))

if (missingInEn.length) errors.push(`Missing in en-US.ts (${missingInEn.length}): ${missingInEn.slice(0, 15).join(', ')}`)
if (missingInZh.length) errors.push(`Missing in zh-CN.ts (${missingInZh.length}): ${missingInZh.slice(0, 15).join(', ')}`)

const ALLOW_EMPTY_EN = new Set(['settings.day_suffix'])

for (const k of zhKeys) {
  if (!(k in en.obj)) continue
  const zv = String(zh.obj[k] ?? '')
  const ev = String(en.obj[k] ?? '')
  if (!zv.trim()) errors.push(`Empty zh-CN value for key: ${k}`)
  if (!ev.trim() && !ALLOW_EMPTY_EN.has(k)) errors.push(`Empty en-US value for key: ${k}`)
  const zp = [...zv.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map(x => x[1]).sort().join(',')
  const ep = [...ev.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map(x => x[1]).sort().join(',')
  if (zp !== ep) {
    errors.push(`Placeholder mismatch on "${k}": zh={${zp}} vs en={${ep}}`)
  }
}

if (errors.length) {
  console.error('[i18n] FAILED:')
  for (const e of errors) console.error('  -', e)
  process.exit(1)
}

console.log(`[i18n] OK — ${zhKeys.length} keys verified with 100% zh-CN / en-US parity & matching placeholders`)
