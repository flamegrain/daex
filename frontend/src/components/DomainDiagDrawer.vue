<script setup lang="ts">
import { ref, nextTick, onMounted, onUnmounted } from 'vue'
import { X, Search, Globe2, GitFork, Zap, CheckCircle2, AlertCircle, RefreshCw, ShieldAlert, Radio } from 'lucide-vue-next'
import { t } from '../composables/useSettings'
import { localizeCountry } from '../utils/i18nFormat'
import { apiFetch } from '../utils/apiClient'

interface DomainDiagResult {
  input: string
  host: string
  port: string
  checkedAt: string
  route: {
    matched: boolean
    target: string
    ruleIndex: number
    ruleCond: string
    explain: string
  }
  dns: {
    host: string
    latencyMs: number
    error?: string
    ips: { ip: string; version: string; country: string; flag: string }[]
  }
  http: {
    url: string
    status: string
    httpCode: number
    latencyMs: number
    diagnosis?: string
    message: string
  }
}

interface DNSLeakResult {
  verdict: string
  summary: string
  directEgressIp?: string
  directCountry?: string
  proxyEgressIp?: string
  proxyCountry?: string
  resolverIp?: string
  resolverIsp?: string
  resolverGeo?: string
  domesticTestIp?: string
  foreignTestIp?: string
  checkedAt: string
}

interface DNSUpstreamProbe {
  name: string
  address: string
  protocol: string
  status: string
  latencyMs: number
  answers?: string[]
  error?: string
  testDomain: string
}

interface RouteSimResult {
  matched: boolean
  outbound: string
  matchedRule: string
  matchedLine: number
  reason: string
  dnsUpstream: string
  dnsMatchedRule: string
  resolvedIp?: string
}

const open = ref(false)
const activeTab = ref<'domain' | 'dns' | 'simulate'>('domain')

// Tab 1: Domain full-chain
const targetInput = ref('')
const loading = ref(false)
const errorMsg = ref('')
const result = ref<DomainDiagResult | null>(null)
const inputEl = ref<HTMLInputElement | null>(null)
const presets = ['www.google.com', 'github.com', 'api.openai.com', 'www.aliyun.com']

// Tab 2: DNS Leak + Upstreams
const dnsLeakLoading = ref(false)
const dnsLeakRes = ref<DNSLeakResult | null>(null)
const dnsUpLoading = ref(false)
const dnsUpDomain = ref('cloudflare.com')
const dnsUpstreams = ref<DNSUpstreamProbe[]>([])

// Tab 3: Multi-dim Route Simulator
const simLoading = ref(false)
const simErr = ref('')
const simDomain = ref('api.openai.com')
const simDip = ref('')
const simDport = ref('443')
const simProto = ref('tcp')
const simMac = ref('')
const simSip = ref('')
const simProcess = ref('')
const simResult = ref<RouteSimResult | null>(null)

function show(initialTarget?: string, tab: 'domain' | 'dns' | 'simulate' = 'domain') {
  open.value = true
  activeTab.value = tab
  errorMsg.value = ''
  if (initialTarget) {
    targetInput.value = initialTarget
  }
  nextTick(() => {
    if (tab === 'domain') {
      inputEl.value?.focus()
      if (initialTarget) void runDiag()
    } else if (tab === 'dns') {
      if (!dnsUpstreams.value.length) void runDNSUpstreams()
    }
  })
}

function close() {
  open.value = false
}

function handleHashChange() {
  if (open.value) open.value = false
}

onMounted(() => {
  window.addEventListener('hashchange', handleHashChange)
})

onUnmounted(() => {
  window.removeEventListener('hashchange', handleHashChange)
})

async function runDiag(preset?: string) {
  if (preset) targetInput.value = preset
  const val = targetInput.value.trim()
  if (!val) return
  loading.value = true
  errorMsg.value = ''
  try {
    const res = await apiFetch('/api/diagnostics/domain-check', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ target: val })
    })
    const data = await res.json()
    if (res.ok) {
      result.value = data
    } else {
      errorMsg.value = data.error || `HTTP ${res.status}`
    }
  } catch (e: any) {
    errorMsg.value = e?.message || String(e)
  } finally {
    loading.value = false
  }
}

async function runDNSLeak() {
  dnsLeakLoading.value = true
  try {
    const res = await apiFetch('/api/diagnostics/dns-leak', { method: 'POST' })
    const data = await res.json()
    if (res.ok && data.ok) {
      dnsLeakRes.value = data.result
    }
  } finally {
    dnsLeakLoading.value = false
  }
}

async function runDNSUpstreams() {
  dnsUpLoading.value = true
  try {
    const res = await apiFetch('/api/diagnostics/dns-upstreams', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ testDomain: dnsUpDomain.value.trim() || 'cloudflare.com' })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      dnsUpstreams.value = data.upstreams || []
    }
  } finally {
    dnsUpLoading.value = false
  }
}

async function runSimulate() {
  simLoading.value = true
  simErr.value = ''
  try {
    const res = await apiFetch('/api/diagnostics/route-simulate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        domain: simDomain.value.trim(),
        dip: simDip.value.trim(),
        dport: simDport.value.trim(),
        l4proto: simProto.value,
        mac: simMac.value.trim(),
        sip: simSip.value.trim(),
        process: simProcess.value.trim()
      })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      simResult.value = data.result
    } else {
      simErr.value = data.error || `HTTP ${res.status}`
    }
  } catch (e: any) {
    simErr.value = e?.message || String(e)
  } finally {
    simLoading.value = false
  }
}

defineExpose({ show, close })
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="diag-backdrop" @click.self="close">
      <aside class="diag-drawer" role="dialog" aria-modal="true">
        <div class="diag-head">
          <div class="diag-title">
            <Globe2 :size="16" class="t-accent" />
            <h3>{{ t('diag.drawer_title') }}</h3>
          </div>
          <button class="ui-btn icon sm ghost" @click="close" :title="t('common.close')">
            <X :size="15" />
          </button>
        </div>

        <div class="diag-tabs">
          <button
            type="button"
            class="ui-btn sm"
            :class="activeTab === 'domain' ? 'primary' : 'ghost'"
            @click="activeTab = 'domain'"
          >{{ t('diag.tab_domain') }}</button>
          <button
            type="button"
            class="ui-btn sm"
            :class="activeTab === 'dns' ? 'primary' : 'ghost'"
            @click="activeTab = 'dns'; if (!dnsUpstreams.length) runDNSUpstreams()"
          >{{ t('diag.tab_dns') }}</button>
          <button
            type="button"
            class="ui-btn sm"
            :class="activeTab === 'simulate' ? 'primary' : 'ghost'"
            @click="activeTab = 'simulate'"
          >{{ t('diag.tab_simulate') }}</button>
        </div>

        <div class="diag-body">
          <!-- TAB 1: FULL-CHAIN DOMAIN DIAGNOSTICS -->
          <template v-if="activeTab === 'domain'">
            <p class="t-small t-muted">{{ t('diag.drawer_desc') }}</p>

            <form class="diag-form" @submit.prevent="() => runDiag()">
              <div class="ui-search diag-input-wrap">
                <Search :size="14" />
                <input
                  ref="inputEl"
                  v-model="targetInput"
                  class="ui-input mono"
                  :placeholder="t('diag.input_ph')"
                />
              </div>
              <button type="submit" class="ui-btn primary" :disabled="loading || !targetInput.trim()">
                <RefreshCw v-if="loading" :size="14" class="spin" />
                <Zap v-else :size="14" />
                <span>{{ loading ? t('diag.running') : t('diag.run_btn') }}</span>
              </button>
            </form>

            <div class="diag-presets">
              <button
                v-for="p in presets"
                :key="p"
                type="button"
                class="ui-btn sm ghost mono"
                @click="runDiag(p)"
              >{{ p }}</button>
            </div>

            <div v-if="errorMsg" class="ui-alert err">
              <AlertCircle :size="14" />
              <span>{{ errorMsg }}</span>
            </div>

            <div v-if="result" class="diag-results">
              <div class="diag-meta t-caption">
                <span class="mono">{{ result.host }}:{{ result.port }}</span>
                <span>{{ t('diag.checked_at') }} {{ result.checkedAt }}</span>
              </div>

              <div class="ui-panel">
                <div class="ui-panel-head">
                  <h3>1. {{ t('diag.step_dns') }}</h3>
                  <div class="ui-panel-tools">
                    <span class="ui-badge mono" :class="result.dns.error ? 'err' : 'ok'">
                      {{ result.dns.error ? t('diag.failed') : `${result.dns.latencyMs} ms` }}
                    </span>
                  </div>
                </div>
                <div class="ui-panel-body">
                  <div v-if="result.dns.error" class="t-small t-err">{{ result.dns.error }}</div>
                  <div v-else-if="result.dns.ips?.length" class="diag-ip-list">
                    <div v-for="item in result.dns.ips" :key="item.ip" class="diag-ip-row">
                      <span class="mono t-1">{{ item.ip }}</span>
                      <span class="ui-badge mono">{{ item.version }}</span>
                      <span class="t-small t-muted">{{ item.flag }} {{ localizeCountry(item.country) }}</span>
                    </div>
                  </div>
                  <div v-else class="t-small t-muted">—</div>
                </div>
              </div>

              <div class="ui-panel">
                <div class="ui-panel-head">
                  <h3>2. {{ t('diag.step_route') }}</h3>
                  <div class="ui-panel-tools">
                    <span
                      class="ui-badge mono"
                      :class="result.route.target?.includes('direct') ? 'direct' : (result.route.target === 'block' ? 'block' : 'proxy')"
                    >
                      <GitFork :size="11" />
                      {{ result.route.target || 'fallback' }}
                    </span>
                  </div>
                </div>
                <div class="ui-panel-body diag-stack">
                  <div class="diag-kv">
                    <span class="t-caption">{{ t('diag.matched_rule') }}</span>
                    <code class="diag-code">{{ result.route.ruleCond || 'fallback' }}</code>
                    <span v-if="result.route.ruleIndex >= 0" class="ui-badge mono">#{{ result.route.ruleIndex + 1 }}</span>
                  </div>
                  <div v-if="result.route.explain" class="t-small t-muted">{{ result.route.explain }}</div>
                </div>
              </div>

              <div class="ui-panel">
                <div class="ui-panel-head">
                  <h3>3. {{ t('diag.step_http') }}</h3>
                  <div class="ui-panel-tools">
                    <span class="ui-badge mono" :class="result.http.status === 'ok' ? 'ok' : 'err'">
                      <CheckCircle2 v-if="result.http.status === 'ok'" :size="11" />
                      <AlertCircle v-else :size="11" />
                      {{ result.http.status === 'ok' ? `HTTP ${result.http.httpCode} · ${result.http.latencyMs} ms` : t('diag.failed') }}
                    </span>
                  </div>
                </div>
                <div class="ui-panel-body diag-stack">
                  <div class="t-small mono t-muted truncate">{{ result.http.url }}</div>
                  <div v-if="result.http.diagnosis" class="t-small t-err">{{ result.http.diagnosis }}</div>
                  <div class="t-small" :class="result.http.status === 'ok' ? 't-ok' : 't-muted'">{{ result.http.message }}</div>
                </div>
              </div>
            </div>
          </template>

          <!-- TAB 2: DNS LEAK & UPSTREAM LATENCY -->
          <template v-else-if="activeTab === 'dns'">
            <div class="ui-panel">
              <div class="ui-panel-head">
                <h3><ShieldAlert :size="14" /> {{ t('dns_diag.leak_title') }}</h3>
                <div class="ui-panel-tools">
                  <button class="ui-btn sm primary" :disabled="dnsLeakLoading" @click="runDNSLeak">
                    <RefreshCw v-if="dnsLeakLoading" :size="12" class="spin" />
                    <Zap v-else :size="12" />
                    <span>{{ t('dns_diag.run_leak') }}</span>
                  </button>
                </div>
              </div>
              <div class="ui-panel-body diag-stack">
                <p class="t-caption t-muted">{{ t('dns_diag.leak_desc') }}</p>
                <template v-if="dnsLeakRes">
                  <div class="ui-alert" :class="dnsLeakRes.verdict === 'no_leak' || dnsLeakRes.verdict === 'split_dns_ok' ? 'ok' : dnsLeakRes.verdict === 'possible_leak' ? 'warn' : 'err'">
                    <span>{{ dnsLeakRes.summary }}</span>
                  </div>
                  <div class="diag-sim-grid">
                    <div class="diag-sim-kv">
                      <span class="t-caption t-muted">{{ t('dns_diag.resolver_ip') }}</span>
                      <span class="mono t-1">{{ dnsLeakRes.resolverIp || '—' }}</span>
                    </div>
                    <div class="diag-sim-kv">
                      <span class="t-caption t-muted">{{ t('dns_diag.resolver_geo') }}</span>
                      <span class="t-small t-1">{{ dnsLeakRes.resolverGeo || '—' }}</span>
                    </div>
                    <div class="diag-sim-kv">
                      <span class="t-caption t-muted">{{ t('dns_diag.direct_egress') }}</span>
                      <span class="mono t-1">{{ dnsLeakRes.directEgressIp || '—' }} {{ dnsLeakRes.directCountry ? `(${dnsLeakRes.directCountry})` : '' }}</span>
                    </div>
                    <div class="diag-sim-kv">
                      <span class="t-caption t-muted">{{ t('dns_diag.proxy_egress') }}</span>
                      <span class="mono t-1">{{ dnsLeakRes.proxyEgressIp || '—' }} {{ dnsLeakRes.proxyCountry ? `(${dnsLeakRes.proxyCountry})` : '' }}</span>
                    </div>
                  </div>
                </template>
              </div>
            </div>

            <div class="ui-panel">
              <div class="ui-panel-head">
                <h3><Radio :size="14" /> {{ t('dns_diag.upstreams_title') }}</h3>
                <div class="ui-panel-tools">
                  <button class="ui-btn sm ghost" :disabled="dnsUpLoading" @click="runDNSUpstreams">
                    <RefreshCw :size="12" :class="{ spin: dnsUpLoading }" />
                    <span>{{ t('dns_diag.probe_upstreams') }}</span>
                  </button>
                </div>
              </div>
              <div class="ui-panel-body diag-stack">
                <div class="diag-form">
                  <input v-model="dnsUpDomain" class="ui-input mono" placeholder="cloudflare.com" />
                </div>
                <div v-if="!dnsUpstreams.length" class="t-small t-muted">{{ t('dns_diag.upstreams_empty') }}</div>
                <div v-else class="diag-ip-list">
                  <div v-for="up in dnsUpstreams" :key="up.name + up.address" class="diag-up-row">
                    <div class="diag-up-main">
                      <strong class="mono t-1">{{ up.name }}</strong>
                      <span class="ui-badge mono">{{ up.protocol.toUpperCase() }}</span>
                      <span class="t-caption mono t-muted truncate">{{ up.address }}</span>
                    </div>
                    <span class="ui-badge mono" :class="up.status === 'ok' ? 'ok' : 'err'">
                      {{ up.status === 'ok' ? `${up.latencyMs} ms` : t('diag.failed') }}
                    </span>
                  </div>
                </div>
              </div>
            </div>
          </template>

          <!-- TAB 3: MULTI-DIMENSIONAL ROUTE SIMULATOR -->
          <template v-else>
            <p class="t-small t-muted">{{ t('route_sim.desc') }}</p>
            <form class="diag-sim-form" @submit.prevent="runSimulate">
              <div class="diag-sim-grid">
                <label class="diag-sim-kv">
                  <span class="t-caption t-muted">{{ t('route_sim.domain') }}</span>
                  <input v-model="simDomain" class="ui-input mono" placeholder="api.openai.com" />
                </label>
                <label class="diag-sim-kv">
                  <span class="t-caption t-muted">{{ t('route_sim.dip') }}</span>
                  <input v-model="simDip" class="ui-input mono" placeholder="8.8.8.8 (auto)" />
                </label>
                <label class="diag-sim-kv">
                  <span class="t-caption t-muted">{{ t('route_sim.dport') }}</span>
                  <input v-model="simDport" class="ui-input mono" placeholder="443" />
                </label>
                <label class="diag-sim-kv">
                  <span class="t-caption t-muted">{{ t('route_sim.proto') }}</span>
                  <select v-model="simProto" class="ui-select">
                    <option value="tcp">TCP</option>
                    <option value="udp">UDP</option>
                  </select>
                </label>
                <label class="diag-sim-kv">
                  <span class="t-caption t-muted">{{ t('route_sim.mac') }}</span>
                  <input v-model="simMac" class="ui-input mono" placeholder="aa:bb:cc:dd:ee:ff" />
                </label>
                <label class="diag-sim-kv">
                  <span class="t-caption t-muted">{{ t('route_sim.sip') }}</span>
                  <input v-model="simSip" class="ui-input mono" placeholder="192.168.1.50" />
                </label>
              </div>
              <label class="diag-sim-kv">
                <span class="t-caption t-muted">{{ t('route_sim.process') }}</span>
                <input v-model="simProcess" class="ui-input mono" placeholder="curl / chrome / daex" />
              </label>
              <button type="submit" class="ui-btn primary" :disabled="simLoading">
                <RefreshCw v-if="simLoading" :size="13" class="spin" />
                <GitFork v-else :size="13" />
                <span>{{ t('route_sim.run_btn') }}</span>
              </button>
            </form>

            <div v-if="simErr" class="ui-alert err">
              <AlertCircle :size="14" />
              <span>{{ simErr }}</span>
            </div>

            <div v-if="simResult" class="ui-panel">
              <div class="ui-panel-head">
                <h3>{{ t('route_sim.result_title') }}</h3>
                <div class="ui-panel-tools">
                  <span class="ui-badge mono" :class="simResult.outbound.includes('direct') ? 'direct' : simResult.outbound === 'block' ? 'block' : 'proxy'">
                    {{ simResult.outbound }}
                  </span>
                </div>
              </div>
              <div class="ui-panel-body diag-stack">
                <div class="diag-kv">
                  <span class="t-caption t-muted">{{ t('diag.matched_rule') }}</span>
                  <code class="diag-code">{{ simResult.matchedRule || 'default' }}</code>
                  <span v-if="simResult.matchedLine > 0" class="ui-badge mono">L{{ simResult.matchedLine }}</span>
                </div>
                <div class="t-small t-muted">{{ simResult.reason }}</div>
                <div class="diag-kv">
                  <span class="t-caption t-muted">DNS Upstream:</span>
                  <span class="ui-badge mono info">{{ simResult.dnsUpstream }}</span>
                  <span v-if="simResult.dnsMatchedRule" class="mono t-caption t-muted">{{ simResult.dnsMatchedRule }}</span>
                </div>
                <div v-if="simResult.resolvedIp" class="t-caption mono t-muted">
                  Auto-Resolved DIP: {{ simResult.resolvedIp }}
                </div>
              </div>
            </div>
          </template>
        </div>
      </aside>
    </div>
  </Teleport>
</template>

<style scoped>
.diag-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  justify-content: flex-end;
}
.diag-drawer {
  width: 520px;
  max-width: 100vw;
  height: 100%;
  background: var(--bg-canvas);
  border-left: 1px solid var(--border);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-pop);
}
.diag-head {
  height: var(--topbar-h);
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 var(--sp-4);
  border-bottom: 1px solid var(--border);
  background: var(--bg-panel);
  flex-shrink: 0;
}
.diag-title {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}
.diag-tabs {
  display: flex;
  gap: 6px;
  padding: var(--sp-2) var(--sp-4);
  border-bottom: 1px solid var(--border);
  background: var(--bg-panel);
  flex-wrap: wrap;
}
.diag-body {
  flex: 1;
  overflow-y: auto;
  padding: var(--sp-4);
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.diag-form {
  display: flex;
  gap: var(--sp-2);
}
.diag-input-wrap {
  flex: 1;
  min-width: 0;
}
.diag-presets {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.diag-presets button {
  border: 1px solid var(--border);
  background: var(--bg-inset);
}
.diag-results {
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.diag-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.diag-ip-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.diag-ip-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.diag-up-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-2);
  padding: 6px 8px;
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  border: 1px solid var(--border);
}
.diag-up-main {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  flex-wrap: wrap;
}
.diag-sim-form {
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.diag-sim-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--sp-2);
}
.diag-sim-kv {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}
.diag-stack {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.diag-kv {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.diag-code {
  padding: 2px 6px;
  border-radius: var(--radius-sm);
  background: var(--bg-code);
  border: 1px solid var(--border);
  color: var(--text-1);
  word-break: break-all;
}
.t-1 {
  color: var(--text-1);
}
.truncate {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
@media (max-width: 640px) {
  .diag-form {
    flex-direction: column;
  }
  .diag-sim-grid {
    grid-template-columns: 1fr;
  }
}
</style>
