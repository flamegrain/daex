#!/usr/bin/env node
/**
 * Multi-Language Pack Scaffolder & Sync CLI
 *
 * Usage:
 *   node frontend/scripts/i18n-scaffold.mjs fr-FR      # Create or sync French locale pack from en-US template
 *   node frontend/scripts/i18n-scaffold.mjs --sync-all # Append any newly added keys to all existing locale packs
 */
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const localesDir = path.resolve(__dirname, '../src/locales')

function parseLocale(filePath) {
  const src = fs.readFileSync(filePath, 'utf8')
  const objMatch = src.match(/=\s*(\{[\s\S]*\})\s*export default/)
  if (!objMatch) throw new Error(`Cannot parse locale object in ${filePath}`)
  return new Function(`return (${objMatch[1]})`)()
}

function toVarName(code) {
  return code.replace(/[^a-zA-Z0-9]/g, '')
}

function escapeSingle(val) {
  return String(val).replace(/\\/g, '\\\\').replace(/'/g, "\\'").replace(/\r?\n/g, '\\n')
}

function writeLocaleFile(filePath, code, dict, keyOrder) {
  const varName = toVarName(code)
  const lines = [`const ${varName}: Record<string, string> = {`]
  keyOrder.forEach((k, idx) => {
    const comma = idx < keyOrder.length - 1 ? ',' : ''
    lines.push(`  '${escapeSingle(k)}': '${escapeSingle(dict[k] ?? '')}'${comma}`)
  })
  lines.push('}')
  lines.push('')
  lines.push(`export default ${varName}`)
  lines.push('')
  fs.writeFileSync(filePath, lines.join('\n'), 'utf8')
}

const arg = process.argv[2]
if (!arg) {
  console.log('Usage:')
  console.log('  node frontend/scripts/i18n-scaffold.mjs <locale-code>   # e.g. fr-FR, de-DE, es-ES')
  console.log('  node frontend/scripts/i18n-scaffold.mjs --sync-all      # sync new keys across all locales')
  process.exit(0)
}

const zh = parseLocale(path.join(localesDir, 'zh-CN.ts'))
const en = parseLocale(path.join(localesDir, 'en-US.ts'))
const canonicalKeys = Object.keys(zh)

function syncOne(code) {
  const targetPath = path.join(localesDir, `${code}.ts`)
  const existing = fs.existsSync(targetPath) ? parseLocale(targetPath) : {}
  let added = 0
  const merged = {}
  for (const k of canonicalKeys) {
    if (k in existing) {
      merged[k] = existing[k]
    } else {
      merged[k] = en[k] ?? zh[k]
      added++
    }
  }
  writeLocaleFile(targetPath, code, merged, canonicalKeys)
  console.log(`[i18n-scaffold] ${code}.ts ready (${canonicalKeys.length} keys, +${added} new)`)
}

if (arg === '--sync-all') {
  const files = fs
    .readdirSync(localesDir)
    .filter((f) => f.endsWith('.ts') && f !== 'registry.ts' && f !== 'zh-CN.ts' && f !== 'en-US.ts')
  for (const f of files) {
    syncOne(f.replace(/\.ts$/, ''))
  }
} else {
  if (!/^[a-z]{2,3}(-[A-Z]{2,4})?$/.test(arg)) {
    console.error(`Invalid locale code "${arg}". Expected BCP-47 format like fr-FR, de-DE, es-ES.`)
    process.exit(1)
  }
  syncOne(arg)
  console.log(`Next: translate frontend/src/locales/${arg}.ts and register "${arg}" in frontend/src/locales/registry.ts`)
}
