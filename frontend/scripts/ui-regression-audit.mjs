#!/usr/bin/env node
/**
 * Dual-viewport (Mobile 390x844 + Desktop 1440x900) headless Chromium regression gate.
 * Usage:
 *   TARGET_URL=http://127.0.0.1:19091 node frontend/scripts/ui-regression-audit.mjs
 * Optional:
 *   CHROME_BIN=/usr/bin/chromium OUT_DIR=/tmp/ui-audit
 */
import { spawn } from 'node:child_process'
import { writeFileSync, mkdirSync, existsSync, mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const TARGET = process.env.TARGET_URL || 'http://127.0.0.1:19091'
const OUT_DIR = process.env.OUT_DIR || ''
const PORT = Number(process.env.CDP_PORT || 9240)

function resolveChromeBin() {
  if (process.env.CHROME_BIN && existsSync(process.env.CHROME_BIN)) return process.env.CHROME_BIN
  for (const candidate of ['/usr/bin/chromium', '/usr/bin/chromium-browser', '/usr/bin/google-chrome', '/usr/bin/google-chrome-stable']) {
    if (existsSync(candidate)) return candidate
  }
  throw new Error('No Chromium/Chrome binary found. Set CHROME_BIN.')
}

const chromeBin = resolveChromeBin()
const THEMES = (process.env.THEMES || 'dark,light').split(',').map((s) => s.trim()).filter(Boolean)
const userDataDir = mkdtempSync(join(tmpdir(), 'daex-cdp-'))

if (OUT_DIR) {
  for (const themeName of THEMES) {
    const suffix = themeName === 'dark' ? '' : `-${themeName}`
    mkdirSync(join(OUT_DIR, `mobile${suffix}`), { recursive: true })
    mkdirSync(join(OUT_DIR, `desktop${suffix}`), { recursive: true })
  }
}

const chromeEnv = { ...process.env }
delete chromeEnv.DBUS_SESSION_BUS_ADDRESS
delete chromeEnv.DBUS_SYSTEM_BUS_ADDRESS

const chrome = spawn(
  chromeBin,
  [
    '--headless=new',
    '--no-sandbox',
    '--disable-setuid-sandbox',
    '--disable-gpu',
    '--disable-dev-shm-usage',
    '--no-first-run',
    '--no-default-browser-check',
    '--disable-background-networking',
    '--disable-component-update',
    '--disable-default-apps',
    '--disable-extensions',
    '--disable-sync',
    '--disable-features=MediaRouter,Translate,OptimizationHints',
    '--metrics-recording-only',
    '--mute-audio',
    '--password-store=basic',
    '--use-mock-keychain',
    `--user-data-dir=${userDataDir}`,
    '--remote-debugging-address=127.0.0.1',
    `--remote-debugging-port=${PORT}`,
    '--window-size=1440,900',
    'about:blank'
  ],
  { stdio: ['ignore', 'ignore', 'pipe'], env: chromeEnv }
)

let chromeStderr = ''
let chromeExited = null
chrome.stderr?.on('data', (chunk) => {
  chromeStderr += chunk.toString()
  if (chromeStderr.length > 4000) chromeStderr = chromeStderr.slice(-4000)
})
chrome.on('exit', (code, signal) => {
  chromeExited = { code, signal }
})

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

async function waitForCDP() {
  const timeoutMs = Number(process.env.CDP_TIMEOUT_MS || 45000)
  const deadline = Date.now() + timeoutMs
  let cdpHttpReady = false
  while (Date.now() < deadline) {
    if (chromeExited) {
      throw new Error(`Chromium (${chromeBin}) exited prematurely (${JSON.stringify(chromeExited)}):\n${chromeStderr.trim()}`)
    }
    for (const endpoint of ['/json/list', '/json']) {
      try {
        const res = await fetch(`http://127.0.0.1:${PORT}${endpoint}`, { signal: AbortSignal.timeout(1500) })
        if (!res.ok) continue
        cdpHttpReady = true
        const pages = await res.json()
        const page = pages.find((p) => p.type === 'page')
        if (page?.webSocketDebuggerUrl) return page.webSocketDebuggerUrl
      } catch (_) {}
    }
    // In newer --headless=new builds, CDP HTTP may be ready before a blank page target exists
    if (cdpHttpReady) {
      try {
        const res = await fetch(`http://127.0.0.1:${PORT}/json/new?about:blank`, {
          method: 'PUT',
          signal: AbortSignal.timeout(1500)
        })
        if (res.ok) {
          const page = await res.json()
          if (page?.webSocketDebuggerUrl) return page.webSocketDebuggerUrl
        }
      } catch (_) {}
    }
    await sleep(250)
  }
  throw new Error(`Chromium CDP failed to start after ${timeoutMs}ms (${chromeBin} on port ${PORT}):\n${chromeStderr.trim()}`)
}

class CDP {
  constructor(wsUrl) {
    this.ws = new WebSocket(wsUrl)
    this.id = 0
    this.pending = new Map()
    this.ready = new Promise((resolve, reject) => {
      this.ws.addEventListener('open', resolve)
      this.ws.addEventListener('error', reject)
    })
    this.ws.addEventListener('message', (ev) => {
      const msg = JSON.parse(ev.data)
      if (msg.id && this.pending.has(msg.id)) {
        const { resolve, reject } = this.pending.get(msg.id)
        this.pending.delete(msg.id)
        if (msg.error) reject(new Error(msg.error.message))
        else resolve(msg.result)
      }
    })
  }
  send(method, params = {}) {
    const id = ++this.id
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject })
      this.ws.send(JSON.stringify({ id, method, params }))
    })
  }
  async eval(expr) {
    const r = await this.send('Runtime.evaluate', {
      expression: expr,
      awaitPromise: true,
      returnByValue: true
    })
    if (r.exceptionDetails) {
      throw new Error('JS eval error: ' + JSON.stringify(r.exceptionDetails))
    }
    return r.result?.value
  }
  async screenshot(path) {
    const r = await this.send('Page.captureScreenshot', { format: 'png' })
    writeFileSync(path, Buffer.from(r.data, 'base64'))
  }
  close() {
    try { this.ws.close() } catch (_) {}
  }
}

const PAGES = ['home', 'quick-setup', 'network', 'devices', 'nodes', 'routing', 'guard', 'config', 'service', 'logs', 'update', 'settings']

const AUDIT_EXPR = `
(() => {
  const vw = window.innerWidth;
  const docOverflow = document.documentElement.scrollWidth - vw;
  const banner = document.querySelector('.default-pwd-banner');
  const bannerClipped = banner ? (banner.scrollHeight > banner.clientHeight + 2) : false;

  const offscreenControls = [];
  for (const el of document.querySelectorAll('button, select, input')) {
    const st = getComputedStyle(el);
    if (st.display === 'none' || st.visibility === 'hidden') continue;
    const r = el.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) continue;
    if (r.right > vw + 4 && !el.closest('.ui-table-wrap, .table-card, .profiles-table-container, .table-wrap, .rules-table-box, .table-responsive, .audit-table-wrap, .logs-subtabs, .view-tabs, .stepper-bar, .rail')) {
      offscreenControls.push({
        tag: el.tagName,
        text: (el.textContent || el.placeholder || '').trim().slice(0, 24),
        right: Math.round(r.right),
        vw
      });
    }
  }

  const wideBlocks = [];
  for (const el of document.querySelectorAll('header, .ui-header, .toolbar, .logs-toolbar, .view-header, .service-header, .update-header, .settings-header, .wizard-header, .stat-bar, .ui-stats, .profiles-header, .table-card-header')) {
    const st = getComputedStyle(el);
    if (st.display === 'none') continue;
    const r = el.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) continue;
    if (el.scrollWidth > el.clientWidth + 4 || r.right > vw + 4) {
      wideBlocks.push({
        cls: el.className.toString().slice(0, 40),
        scrollW: Math.round(el.scrollWidth),
        clientW: Math.round(el.clientWidth),
        right: Math.round(r.right)
      });
    }
  }

  return {
    docOverflow: Math.round(docOverflow),
    bannerClipped,
    offscreenControls: offscreenControls.slice(0, 4),
    wideBlocks: wideBlocks.slice(0, 4)
  };
})()
`

async function auditViewport(cdp, label, metrics, themeName = 'dark') {
  await cdp.eval(`localStorage.setItem('dae_webui_theme', ${JSON.stringify(themeName)}); document.documentElement.setAttribute('data-theme', ${JSON.stringify(themeName)});`)
  await cdp.send('Emulation.setDeviceMetricsOverride', metrics)
  await cdp.send('Page.reload', { ignoreCache: true })
  await sleep(1000)

  const results = []
  for (let i = 0; i < PAGES.length; i++) {
    const hash = PAGES[i]
    await cdp.eval(`window.location.hash = '#${hash}'`)
    await sleep(650)
    const m = await cdp.eval(AUDIT_EXPR)
    results.push({ page: hash, ...m })
    if (OUT_DIR) {
      await cdp.screenshot(join(OUT_DIR, label, `${String(i + 1).padStart(2, '0')}_${hash}.png`))
    }
  }
  return results
}

async function main() {
  const wsUrl = await waitForCDP()
  const cdp = new CDP(wsUrl)
  await cdp.ready
  await cdp.send('Page.enable')
  await cdp.send('Runtime.enable')

  const errors = []
  cdp.ws.addEventListener('message', (ev) => {
    const m = JSON.parse(ev.data)
    if (m.method === 'Runtime.exceptionThrown') {
      errors.push('Exception: ' + JSON.stringify(m.params?.exceptionDetails?.text || m.params))
    }
    if (m.method === 'Runtime.consoleAPICalled' && m.params?.type === 'error') {
      const txt = (m.params.args || []).map((a) => a.value || a.description || '').join(' ')
      errors.push('ConsoleError: ' + txt)
    }
  })

  await cdp.send('Page.navigate', { url: TARGET })
  await sleep(900)
  await cdp.eval(`
    (async () => {
      localStorage.setItem('dae_webui_theme', 'dark');
      localStorage.setItem('dae_webui_lang', 'zh-CN');
      await fetch('/api/auth/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username: 'admin', password: 'admin123' })
      });
    })()
  `)

  const batches = []
  for (const themeName of THEMES) {
    const suffix = themeName === 'dark' ? '' : `-${themeName}`
    const mob = await auditViewport(cdp, `mobile${suffix}`, { width: 390, height: 844, deviceScaleFactor: 2, mobile: true }, themeName)
    const desk = await auditViewport(cdp, `desktop${suffix}`, { width: 1440, height: 900, deviceScaleFactor: 2, mobile: false }, themeName)
    batches.push([`mobile${suffix}`, mob], [`desktop${suffix}`, desk])
  }

  cdp.close()

  const failures = []
  for (const [vp, list] of batches) {
    for (const r of list) {
      if (r.docOverflow > 2) failures.push(`${vp}/${r.page}: docOverflow=${r.docOverflow}`)
      if (r.bannerClipped) failures.push(`${vp}/${r.page}: default-pwd-banner clipped`)
      if (r.offscreenControls.length) failures.push(`${vp}/${r.page}: offscreenControls=${JSON.stringify(r.offscreenControls)}`)
      if (r.wideBlocks.length) failures.push(`${vp}/${r.page}: wideBlocks=${JSON.stringify(r.wideBlocks)}`)
    }
  }
  if (errors.length) {
    failures.push(`Runtime/console errors (${errors.length}): ${errors.join(' | ')}`)
  }

  const summary = batches.map(([vp, list]) => `${vp}=${list.length}`).join(', ')
  console.log(`[ui-regression-audit] ${summary} pages, errors=${errors.length}`)
  if (failures.length) {
    console.error('[ui-regression-audit] FAILURES:\n - ' + failures.join('\n - '))
    process.exitCode = 1
  } else {
    console.log('[ui-regression-audit] OK — 0 overflow, 0 clipped banners, 0 offscreen controls, 0 runtime errors')
  }
}

try {
  await main()
} finally {
  chrome.kill('SIGTERM')
  try { rmSync(userDataDir, { recursive: true, force: true }) } catch (_) {}
}
