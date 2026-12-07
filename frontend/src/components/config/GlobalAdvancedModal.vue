<script setup lang="ts">
import { ref, computed } from 'vue'
import { X, Sliders, ShieldCheck, Plus, Trash2, Save, RefreshCw, Sparkles, AlertTriangle, HelpCircle } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { apiFetch } from '../../utils/apiClient'
import { pushToast } from '../../composables/useToast'

interface DnsRule {
  condition: string
  target: string
}

const emit = defineEmits<{ (e: 'saved'): void }>()

const open = ref(false)
const loading = ref(false)
const saving = ref(false)
const modelData = ref<any>(null)

const globalsForm = ref({
  dial_mode: 'domain',
  tls_implementation: 'utls',
  utls_imitate: 'chrome_auto',
  tcp_check_url: '',
  udp_check_dns: '',
  check_interval: '30s',
  check_tolerance: '50ms',
  mptcp: 'false',
  allow_insecure: 'false',
  sniffing_timeout: '100ms',
  fallback_resolver: '',
  bandwidth_max_tx: '',
  bandwidth_max_rx: '',
  tproxy_port_protect: 'true',
  disable_waiting_network: 'false'
})

const responseRules = ref<DnsRule[]>([])
const responseFallback = ref('accept')
const newCond = ref('')
const newTarget = ref('accept')

function stripQuotes(v?: string): string {
  if (!v) return ''
  const s = String(v).trim()
  if ((s.startsWith("'") && s.endsWith("'")) || (s.startsWith('"') && s.endsWith('"'))) {
    return s.slice(1, -1).trim()
  }
  return s
}

const configuredDnsUpstreams = computed<string[]>(() => {
  const list = modelData.value?.dns?.upstreams || []
  const tags: string[] = []
  for (const u of list) {
    const tag = String(u?.tag || '').trim()
    if (tag && !tags.includes(tag)) tags.push(tag)
  }
  return tags
})

const remoteDnsTag = computed(() => {
  return (
    configuredDnsUpstreams.value.find((tag) => /google|cf|cloud|remote|foreign|overseas/i.test(tag)) ||
    configuredDnsUpstreams.value[configuredDnsUpstreams.value.length - 1] ||
    'googledns'
  )
})

const dnsTargetOptions = computed(() => [
  { value: 'accept', label: t('adv_cfg.dns_act_accept') },
  { value: 'reject', label: t('adv_cfg.dns_act_reject') },
  ...configuredDnsUpstreams.value.map((tag) => ({
    value: tag,
    label: t('adv_cfg.dns_act_upstream', { tag })
  }))
])

// Live format validation warnings (gentle non-blocking guidance)
const durationRe = /^\d+\s*(ms|s|m|h)$/i
const bandwidthRe = /^\d+(?:\.\d+)?\s*(kbps|mbps|gbps|kibps|mibps|gibps)$/i
const hostPortRe = /^[a-zA-Z0-9.\-:\[\]]+:\d{1,5}$/

const fieldWarnings = computed(() => {
  const f = globalsForm.value
  const w: Record<string, string> = {}
  if (f.check_interval.trim() && !durationRe.test(f.check_interval.trim())) {
    w.check_interval = t('adv_cfg.warn_duration')
  }
  if (f.check_tolerance.trim() && !durationRe.test(f.check_tolerance.trim())) {
    w.check_tolerance = t('adv_cfg.warn_duration_ms')
  }
  if (f.sniffing_timeout.trim() && !durationRe.test(f.sniffing_timeout.trim())) {
    w.sniffing_timeout = t('adv_cfg.warn_duration_ms')
  }
  if (f.fallback_resolver.trim() && !hostPortRe.test(f.fallback_resolver.trim())) {
    w.fallback_resolver = t('adv_cfg.warn_host_port')
  }
  if (f.bandwidth_max_tx.trim() && !bandwidthRe.test(f.bandwidth_max_tx.trim())) {
    w.bandwidth_max_tx = t('adv_cfg.warn_bandwidth')
  }
  if (f.bandwidth_max_rx.trim() && !bandwidthRe.test(f.bandwidth_max_rx.trim())) {
    w.bandwidth_max_rx = t('adv_cfg.warn_bandwidth')
  }
  return w
})

const hasValidationWarnings = computed(() => Object.keys(fieldWarnings.value).length > 0)

function explainDnsRule(rule: DnsRule): string {
  const c = rule.condition.toLowerCase().trim()
  const tgt = rule.target.trim()
  if (c.startsWith('upstream(') && tgt === 'accept') {
    const m = rule.condition.match(/upstream\(([^)]+)\)/i)
    return t('adv_cfg.explain_upstream_accept', { tag: m ? m[1] : remoteDnsTag.value })
  }
  if (c.includes('geoip:private') && c.includes('!qname(geosite:cn)')) {
    return t('adv_cfg.explain_private_retry', { tag: tgt })
  }
  if (c.includes('geoip:cn') && c.includes('!qname(geosite:cn)')) {
    return t('adv_cfg.explain_cn_retry', { tag: tgt })
  }
  if (tgt === 'accept') return t('adv_cfg.explain_generic_accept')
  if (tgt === 'reject') return t('adv_cfg.explain_generic_reject')
  return t('adv_cfg.explain_generic_recheck', { tag: tgt })
}

async function loadModel() {
  loading.value = true
  try {
    const res = await apiFetch('/api/config/model')
    const data = await res.json()
    if (res.ok) {
      modelData.value = data
      const g = data.globals || {}
      globalsForm.value = {
        dial_mode: stripQuotes(g.dial_mode) || 'domain',
        tls_implementation: stripQuotes(g.tls_implementation) || 'tls',
        utls_imitate: stripQuotes(g.utls_imitate) || 'chrome_auto',
        tcp_check_url: stripQuotes(g.tcp_check_url),
        udp_check_dns: stripQuotes(g.udp_check_dns),
        check_interval: stripQuotes(g.check_interval) || '30s',
        check_tolerance: stripQuotes(g.check_tolerance) || '50ms',
        mptcp: stripQuotes(g.mptcp) || 'false',
        allow_insecure: stripQuotes(g.allow_insecure) || 'false',
        sniffing_timeout: stripQuotes(g.sniffing_timeout) || '100ms',
        fallback_resolver: stripQuotes(g.fallback_resolver),
        bandwidth_max_tx: stripQuotes(g.bandwidth_max_tx),
        bandwidth_max_rx: stripQuotes(g.bandwidth_max_rx),
        tproxy_port_protect: stripQuotes(g.tproxy_port_protect) || 'true',
        disable_waiting_network: stripQuotes(g.disable_waiting_network) || 'false'
      }
      responseRules.value = Array.isArray(data.dns?.responseRules)
        ? data.dns.responseRules.map((r: any) => ({ condition: r.condition || '', target: r.target || '' }))
        : []
      responseFallback.value = data.dns?.responseFallback || 'accept'
    }
  } finally {
    loading.value = false
  }
}

function applyScenePreset(scene: 'balanced' | 'ai_stealth' | 'low_power') {
  if (scene === 'balanced') {
    globalsForm.value.dial_mode = 'domain'
    globalsForm.value.tls_implementation = 'utls'
    globalsForm.value.utls_imitate = 'chrome_auto'
    globalsForm.value.mptcp = 'false'
    globalsForm.value.check_interval = '30s'
    globalsForm.value.check_tolerance = '50ms'
    globalsForm.value.sniffing_timeout = '100ms'
    globalsForm.value.tcp_check_url = 'http://cp.cloudflare.com,1.1.1.1'
    globalsForm.value.udp_check_dns = 'dns.google:53,8.8.8.8'
    applyAntiPollutionPreset(true)
    pushToast('info', t('adv_cfg.scene_applied_balanced'))
  } else if (scene === 'ai_stealth') {
    globalsForm.value.dial_mode = 'domain+'
    globalsForm.value.tls_implementation = 'utls'
    globalsForm.value.utls_imitate = 'chrome_auto'
    globalsForm.value.mptcp = 'false'
    globalsForm.value.check_interval = '30s'
    globalsForm.value.check_tolerance = '80ms'
    globalsForm.value.sniffing_timeout = '100ms'
    globalsForm.value.tcp_check_url = 'http://cp.cloudflare.com,1.1.1.1'
    globalsForm.value.udp_check_dns = 'dns.google:53,8.8.8.8'
    globalsForm.value.fallback_resolver = '8.8.8.8:53'
    applyAntiPollutionPreset(true)
    pushToast('info', t('adv_cfg.scene_applied_ai'))
  } else {
    globalsForm.value.dial_mode = 'domain'
    globalsForm.value.tls_implementation = 'tls'
    globalsForm.value.mptcp = 'false'
    globalsForm.value.check_interval = '120s'
    globalsForm.value.check_tolerance = '100ms'
    globalsForm.value.sniffing_timeout = '100ms'
    pushToast('info', t('adv_cfg.scene_applied_low_power'))
  }
}

function applyAntiPollutionPreset(silent = false) {
  const remoteDns = remoteDnsTag.value
  responseRules.value = [
    { condition: `upstream(${remoteDns})`, target: 'accept' },
    { condition: 'ip(geoip:private) && !qname(geosite:cn)', target: remoteDns }
  ]
  responseFallback.value = 'accept'
  if (!silent) {
    pushToast('info', t('adv_cfg.preset_applied'))
  }
}

function fillQuickDnsRule(kind: 'private' | 'cn' | 'upstream') {
  const remote = remoteDnsTag.value
  if (kind === 'private') {
    newCond.value = 'ip(geoip:private) && !qname(geosite:cn)'
    newTarget.value = remote
  } else if (kind === 'cn') {
    newCond.value = 'ip(geoip:cn) && !qname(geosite:cn)'
    newTarget.value = remote
  } else {
    newCond.value = `upstream(${remote})`
    newTarget.value = 'accept'
  }
}

function addResponseRule() {
  if (!newCond.value.trim() || !newTarget.value.trim()) return
  responseRules.value.push({ condition: newCond.value.trim(), target: newTarget.value.trim() })
  newCond.value = ''
}

function removeResponseRule(idx: number) {
  responseRules.value.splice(idx, 1)
}

async function saveAll() {
  if (!modelData.value) return
  if (hasValidationWarnings.value) {
    pushToast('warn', t('adv_cfg.warn_fix_before_save'))
    return
  }
  saving.value = true
  try {
    const nextModel = JSON.parse(JSON.stringify(modelData.value))
    nextModel.globals = nextModel.globals || {}
    for (const [k, v] of Object.entries(globalsForm.value)) {
      const val = stripQuotes(String(v ?? ''))
      if (val) nextModel.globals[k] = val
      else delete nextModel.globals[k]
    }
    nextModel.dns = nextModel.dns || {}
    nextModel.dns.responseRules = responseRules.value.filter(r => r.condition.trim() && r.target.trim())
    nextModel.dns.responseFallback = responseFallback.value.trim() || 'accept'

    const serRes = await apiFetch('/api/config/serialize', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(nextModel)
    })
    const serData = await serRes.json()
    if (!serRes.ok || !serData.content) {
      pushToast('error', serData.error || 'serialize failed')
      return
    }

    const saveRes = await apiFetch('/api/config', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ content: serData.content, reload: true })
    })
    const saveData = await saveRes.json()
    if (!saveRes.ok) {
      pushToast('error', saveData.error || saveData.details || `HTTP ${saveRes.status}`)
      return
    }
    pushToast('success', t('adv_cfg.saved_toast'))
    emit('saved')
    open.value = false
  } finally {
    saving.value = false
  }
}

function show() {
  open.value = true
  void loadModel()
}

defineExpose({ show })
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="adv-backdrop" @click.self="open = false">
      <div class="adv-modal" role="dialog" aria-modal="true">
        <div class="adv-head">
          <div class="adv-title">
            <Sliders :size="16" class="t-accent" />
            <div>
              <h3>{{ t('adv_cfg.title') }}</h3>
              <div class="t-caption t-muted">{{ t('adv_cfg.subtitle') }}</div>
            </div>
          </div>
          <button class="ui-btn icon sm ghost" @click="open = false">
            <X :size="15" />
          </button>
        </div>

        <div class="adv-body">
          <div v-if="loading" class="t-small t-muted">{{ t('common.loading') }}</div>
          <template v-else>
            <!-- Beginner-Friendly One-Click Scene Presets -->
            <div class="scene-bar">
              <div class="scene-bar-head">
                <Sparkles :size="13" class="t-accent" />
                <span class="scene-bar-title">{{ t('adv_cfg.scene_title') }}</span>
                <span class="t-caption t-muted">{{ t('adv_cfg.scene_hint') }}</span>
              </div>
              <div class="scene-btn-row">
                <button type="button" class="scene-card" @click="applyScenePreset('balanced')">
                  <span class="scene-card-name">{{ t('adv_cfg.scene_balanced') }}</span>
                  <span class="scene-card-desc">{{ t('adv_cfg.scene_balanced_desc') }}</span>
                </button>
                <button type="button" class="scene-card" @click="applyScenePreset('ai_stealth')">
                  <span class="scene-card-name">{{ t('adv_cfg.scene_ai') }}</span>
                  <span class="scene-card-desc">{{ t('adv_cfg.scene_ai_desc') }}</span>
                </button>
                <button type="button" class="scene-card" @click="applyScenePreset('low_power')">
                  <span class="scene-card-name">{{ t('adv_cfg.scene_low_power') }}</span>
                  <span class="scene-card-desc">{{ t('adv_cfg.scene_low_power_desc') }}</span>
                </button>
              </div>
            </div>

            <!-- Section 1: Global Advanced Tuning -->
            <div class="ui-panel">
              <div class="ui-panel-head">
                <h3>{{ t('adv_cfg.global_section') }}</h3>
                <span class="t-caption t-muted">{{ t('adv_cfg.auto_quote_hint') }}</span>
              </div>
              <div class="ui-panel-body adv-grid">
                <!-- dial_mode -->
                <label class="adv-field">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.f_dial_mode') }}</span>
                    <code class="adv-key">dial_mode</code>
                  </div>
                  <select v-model="globalsForm.dial_mode" class="ui-select">
                    <option value="domain">{{ t('adv_cfg.opt_dial_domain') }}</option>
                    <option value="domain+">{{ t('adv_cfg.opt_dial_domain_plus') }}</option>
                    <option value="domain++">{{ t('adv_cfg.opt_dial_domain_pp') }}</option>
                    <option value="ip">{{ t('adv_cfg.opt_dial_ip') }}</option>
                  </select>
                  <span class="adv-hint">{{ t('adv_cfg.h_dial_mode') }}</span>
                </label>

                <!-- tls_implementation -->
                <label class="adv-field">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.f_tls_impl') }}</span>
                    <code class="adv-key">tls_implementation</code>
                  </div>
                  <select v-model="globalsForm.tls_implementation" class="ui-select">
                    <option value="utls">{{ t('adv_cfg.opt_tls_utls') }}</option>
                    <option value="tls">{{ t('adv_cfg.opt_tls_std') }}</option>
                  </select>
                  <span class="adv-hint">{{ t('adv_cfg.h_tls_impl') }}</span>
                </label>

                <!-- utls_imitate -->
                <label class="adv-field" :class="{ dimmed: globalsForm.tls_implementation !== 'utls' }">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.f_utls_imitate') }}</span>
                    <code class="adv-key">utls_imitate</code>
                  </div>
                  <select
                    v-model="globalsForm.utls_imitate"
                    class="ui-select"
                    :disabled="globalsForm.tls_implementation !== 'utls'"
                  >
                    <option value="chrome_auto">{{ t('adv_cfg.opt_utls_chrome') }}</option>
                    <option value="firefox_auto">{{ t('adv_cfg.opt_utls_firefox') }}</option>
                    <option value="safari_auto">{{ t('adv_cfg.opt_utls_safari') }}</option>
                    <option value="edge_auto">{{ t('adv_cfg.opt_utls_edge') }}</option>
                    <option value="randomized">{{ t('adv_cfg.opt_utls_random') }}</option>
                  </select>
                  <span class="adv-hint">
                    {{ globalsForm.tls_implementation === 'utls' ? t('adv_cfg.h_utls_imitate') : t('adv_cfg.h_utls_disabled') }}
                  </span>
                </label>

                <!-- mptcp -->
                <label class="adv-field">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.f_mptcp') }}</span>
                    <code class="adv-key">mptcp</code>
                  </div>
                  <select v-model="globalsForm.mptcp" class="ui-select">
                    <option value="false">{{ t('adv_cfg.opt_mptcp_off') }}</option>
                    <option value="true">{{ t('adv_cfg.opt_mptcp_on') }}</option>
                  </select>
                  <span class="adv-hint">{{ t('adv_cfg.h_mptcp') }}</span>
                </label>

                <!-- check_interval -->
                <label class="adv-field">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.f_check_interval') }}</span>
                    <code class="adv-key">check_interval</code>
                  </div>
                  <input
                    v-model="globalsForm.check_interval"
                    class="ui-input mono"
                    :class="{ 'input-warn': fieldWarnings.check_interval }"
                    :placeholder="t('adv_cfg.ph_check_interval')"
                  />
                  <div class="adv-chips">
                    <button type="button" class="adv-chip" @click="globalsForm.check_interval = '30s'">30s</button>
                    <button type="button" class="adv-chip" @click="globalsForm.check_interval = '60s'">60s</button>
                    <button type="button" class="adv-chip" @click="globalsForm.check_interval = '2m'">2m</button>
                  </div>
                  <span v-if="fieldWarnings.check_interval" class="adv-warn"><AlertTriangle :size="11" /> {{ fieldWarnings.check_interval }}</span>
                  <span v-else class="adv-hint">{{ t('adv_cfg.h_check_interval') }}</span>
                </label>

                <!-- check_tolerance -->
                <label class="adv-field">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.f_check_tolerance') }}</span>
                    <code class="adv-key">check_tolerance</code>
                  </div>
                  <input
                    v-model="globalsForm.check_tolerance"
                    class="ui-input mono"
                    :class="{ 'input-warn': fieldWarnings.check_tolerance }"
                    :placeholder="t('adv_cfg.ph_check_tolerance')"
                  />
                  <div class="adv-chips">
                    <button type="button" class="adv-chip" @click="globalsForm.check_tolerance = '50ms'">50ms</button>
                    <button type="button" class="adv-chip" @click="globalsForm.check_tolerance = '100ms'">100ms</button>
                    <button type="button" class="adv-chip" @click="globalsForm.check_tolerance = '200ms'">200ms</button>
                  </div>
                  <span v-if="fieldWarnings.check_tolerance" class="adv-warn"><AlertTriangle :size="11" /> {{ fieldWarnings.check_tolerance }}</span>
                  <span v-else class="adv-hint">{{ t('adv_cfg.h_check_tolerance') }}</span>
                </label>

                <!-- tcp_check_url -->
                <label class="adv-field">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.f_tcp_check_url') }}</span>
                    <code class="adv-key">tcp_check_url</code>
                  </div>
                  <input
                    v-model="globalsForm.tcp_check_url"
                    class="ui-input mono"
                    :placeholder="t('adv_cfg.ph_tcp_check_url')"
                  />
                  <div class="adv-chips">
                    <button type="button" class="adv-chip" @click="globalsForm.tcp_check_url = 'http://cp.cloudflare.com,1.1.1.1'">Cloudflare</button>
                    <button type="button" class="adv-chip" @click="globalsForm.tcp_check_url = 'http://www.gstatic.com/generate_204'">Google 204</button>
                    <button type="button" class="adv-chip" @click="globalsForm.tcp_check_url = ''">{{ t('adv_cfg.chip_default') }}</button>
                  </div>
                  <span class="adv-hint">{{ t('adv_cfg.h_tcp_check_url') }}</span>
                </label>

                <!-- udp_check_dns -->
                <label class="adv-field">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.f_udp_check_dns') }}</span>
                    <code class="adv-key">udp_check_dns</code>
                  </div>
                  <input
                    v-model="globalsForm.udp_check_dns"
                    class="ui-input mono"
                    :placeholder="t('adv_cfg.ph_udp_check_dns')"
                  />
                  <div class="adv-chips">
                    <button type="button" class="adv-chip" @click="globalsForm.udp_check_dns = 'dns.google:53,8.8.8.8'">Google DNS</button>
                    <button type="button" class="adv-chip" @click="globalsForm.udp_check_dns = 'one.one.one.one:53,1.1.1.1'">Cloudflare DNS</button>
                    <button type="button" class="adv-chip" @click="globalsForm.udp_check_dns = ''">{{ t('adv_cfg.chip_default') }}</button>
                  </div>
                  <span class="adv-hint">{{ t('adv_cfg.h_udp_check_dns') }}</span>
                </label>

                <!-- sniffing_timeout -->
                <label class="adv-field">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.f_sniffing_timeout') }}</span>
                    <code class="adv-key">sniffing_timeout</code>
                  </div>
                  <input
                    v-model="globalsForm.sniffing_timeout"
                    class="ui-input mono"
                    :class="{ 'input-warn': fieldWarnings.sniffing_timeout }"
                    :placeholder="t('adv_cfg.ph_sniffing_timeout')"
                  />
                  <div class="adv-chips">
                    <button type="button" class="adv-chip" @click="globalsForm.sniffing_timeout = '100ms'">100ms</button>
                    <button type="button" class="adv-chip" @click="globalsForm.sniffing_timeout = '200ms'">200ms</button>
                  </div>
                  <span v-if="fieldWarnings.sniffing_timeout" class="adv-warn"><AlertTriangle :size="11" /> {{ fieldWarnings.sniffing_timeout }}</span>
                  <span v-else class="adv-hint">{{ t('adv_cfg.h_sniffing_timeout') }}</span>
                </label>

                <!-- fallback_resolver -->
                <label class="adv-field">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.f_fallback_resolver') }}</span>
                    <code class="adv-key">fallback_resolver</code>
                  </div>
                  <input
                    v-model="globalsForm.fallback_resolver"
                    class="ui-input mono"
                    :class="{ 'input-warn': fieldWarnings.fallback_resolver }"
                    :placeholder="t('adv_cfg.ph_fallback_resolver')"
                  />
                  <div class="adv-chips">
                    <button type="button" class="adv-chip" @click="globalsForm.fallback_resolver = '8.8.8.8:53'">8.8.8.8:53</button>
                    <button type="button" class="adv-chip" @click="globalsForm.fallback_resolver = '1.1.1.1:53'">1.1.1.1:53</button>
                    <button type="button" class="adv-chip" @click="globalsForm.fallback_resolver = '223.5.5.5:53'">223.5.5.5:53</button>
                    <button type="button" class="adv-chip" @click="globalsForm.fallback_resolver = ''">{{ t('adv_cfg.chip_none') }}</button>
                  </div>
                  <span v-if="fieldWarnings.fallback_resolver" class="adv-warn"><AlertTriangle :size="11" /> {{ fieldWarnings.fallback_resolver }}</span>
                  <span v-else class="adv-hint">{{ t('adv_cfg.h_fallback_resolver') }}</span>
                </label>

                <!-- bandwidth_max_tx -->
                <label class="adv-field">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.f_bw_tx') }}</span>
                    <code class="adv-key">bandwidth_max_tx</code>
                  </div>
                  <input
                    v-model="globalsForm.bandwidth_max_tx"
                    class="ui-input mono"
                    :class="{ 'input-warn': fieldWarnings.bandwidth_max_tx }"
                    :placeholder="t('adv_cfg.ph_bw_tx')"
                  />
                  <div class="adv-chips">
                    <button type="button" class="adv-chip" @click="globalsForm.bandwidth_max_tx = ''">{{ t('adv_cfg.chip_unlimited') }}</button>
                    <button type="button" class="adv-chip" @click="globalsForm.bandwidth_max_tx = '50 mbps'">50 mbps</button>
                    <button type="button" class="adv-chip" @click="globalsForm.bandwidth_max_tx = '200 mbps'">200 mbps</button>
                    <button type="button" class="adv-chip" @click="globalsForm.bandwidth_max_tx = '500 mbps'">500 mbps</button>
                  </div>
                  <span v-if="fieldWarnings.bandwidth_max_tx" class="adv-warn"><AlertTriangle :size="11" /> {{ fieldWarnings.bandwidth_max_tx }}</span>
                  <span v-else class="adv-hint">{{ t('adv_cfg.h_bw_tx') }}</span>
                </label>

                <!-- bandwidth_max_rx -->
                <label class="adv-field">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.f_bw_rx') }}</span>
                    <code class="adv-key">bandwidth_max_rx</code>
                  </div>
                  <input
                    v-model="globalsForm.bandwidth_max_rx"
                    class="ui-input mono"
                    :class="{ 'input-warn': fieldWarnings.bandwidth_max_rx }"
                    :placeholder="t('adv_cfg.ph_bw_rx')"
                  />
                  <div class="adv-chips">
                    <button type="button" class="adv-chip" @click="globalsForm.bandwidth_max_rx = ''">{{ t('adv_cfg.chip_unlimited') }}</button>
                    <button type="button" class="adv-chip" @click="globalsForm.bandwidth_max_rx = '300 mbps'">300 mbps</button>
                    <button type="button" class="adv-chip" @click="globalsForm.bandwidth_max_rx = '500 mbps'">500 mbps</button>
                    <button type="button" class="adv-chip" @click="globalsForm.bandwidth_max_rx = '1 gbps'">1 gbps</button>
                  </div>
                  <span v-if="fieldWarnings.bandwidth_max_rx" class="adv-warn"><AlertTriangle :size="11" /> {{ fieldWarnings.bandwidth_max_rx }}</span>
                  <span v-else class="adv-hint">{{ t('adv_cfg.h_bw_rx') }}</span>
                </label>
              </div>
            </div>

            <!-- Section 2: DNS Response Anti-Pollution Routing -->
            <div class="ui-panel">
              <div class="ui-panel-head">
                <h3><ShieldCheck :size="14" /> {{ t('adv_cfg.dns_resp_title') }}</h3>
                <div class="ui-panel-tools">
                  <button type="button" class="ui-btn sm primary" @click="applyAntiPollutionPreset(false)">
                    <Sparkles :size="12" />
                    <span>{{ t('adv_cfg.preset_btn') }}</span>
                  </button>
                </div>
              </div>
              <div class="ui-panel-body adv-stack">
                <p class="t-caption t-muted">{{ t('adv_cfg.dns_resp_desc') }}</p>

                <!-- Existing Rules with Plain-Language Explanation -->
                <div v-if="responseRules.length === 0" class="dns-empty t-caption t-muted">
                  {{ t('adv_cfg.dns_resp_empty') }}
                </div>
                <div v-for="(r, idx) in responseRules" :key="idx" class="adv-rule-card">
                  <div class="adv-rule-row">
                    <input
                      v-model="r.condition"
                      class="ui-input mono"
                      style="flex: 2"
                      :placeholder="t('adv_cfg.dns_cond_ph')"
                    />
                    <span class="t-muted">→</span>
                    <select v-if="dnsTargetOptions.some((o) => o.value === r.target)" v-model="r.target" class="ui-select" style="flex: 1.15">
                      <option v-for="opt in dnsTargetOptions" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
                    </select>
                    <input v-else v-model="r.target" class="ui-input mono" style="flex: 1.15" />
                    <button class="ui-btn icon sm ghost danger" :title="t('common.delete')" @click="removeResponseRule(idx)">
                      <Trash2 :size="12" />
                    </button>
                  </div>
                  <div class="adv-rule-explain">
                    <HelpCircle :size="11" />
                    <span>{{ explainDnsRule(r) }}</span>
                  </div>
                </div>

                <!-- Guided Add New Rule Box -->
                <div class="adv-add-box">
                  <div class="adv-add-head">
                    <span class="t-caption t-muted">{{ t('adv_cfg.dns_add_label') }}</span>
                    <div class="adv-chips">
                      <button type="button" class="adv-chip" @click="fillQuickDnsRule('upstream')">+ {{ t('adv_cfg.qrule_upstream') }}</button>
                      <button type="button" class="adv-chip" @click="fillQuickDnsRule('private')">+ {{ t('adv_cfg.qrule_private') }}</button>
                      <button type="button" class="adv-chip" @click="fillQuickDnsRule('cn')">+ {{ t('adv_cfg.qrule_cn') }}</button>
                    </div>
                  </div>
                  <form class="adv-rule-row" @submit.prevent="addResponseRule">
                    <input
                      v-model="newCond"
                      class="ui-input mono"
                      style="flex: 2"
                      :placeholder="t('adv_cfg.dns_cond_ph')"
                    />
                    <span class="t-muted">→</span>
                    <select v-model="newTarget" class="ui-select" style="flex: 1.15">
                      <option v-for="opt in dnsTargetOptions" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
                    </select>
                    <button type="submit" class="ui-btn sm primary" :disabled="!newCond.trim()">
                      <Plus :size="12" />
                      <span>{{ t('common.add') }}</span>
                    </button>
                  </form>
                </div>

                <!-- Fallback Selector -->
                <div class="adv-fallback-row">
                  <div class="adv-label-row">
                    <span class="adv-label">{{ t('adv_cfg.dns_fallback_label') }}</span>
                    <code class="adv-key">fallback</code>
                  </div>
                  <select v-if="dnsTargetOptions.some((o) => o.value === responseFallback)" v-model="responseFallback" class="ui-select adv-fallback-sel">
                    <option v-for="opt in dnsTargetOptions" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
                  </select>
                  <input v-else v-model="responseFallback" class="ui-input mono adv-fallback-sel" />
                  <span class="adv-hint">{{ t('adv_cfg.dns_fallback_hint') }}</span>
                </div>
              </div>
            </div>
          </template>
        </div>

        <div class="adv-foot">
          <span v-if="hasValidationWarnings" class="adv-warn-foot">
            <AlertTriangle :size="13" /> {{ t('adv_cfg.warn_fix_before_save') }}
          </span>
          <div class="adv-foot-btns">
            <button class="ui-btn ghost" @click="open = false">{{ t('common.cancel') }}</button>
            <button class="ui-btn primary" :disabled="loading || saving || hasValidationWarnings" @click="saveAll">
              <RefreshCw v-if="saving" :size="13" class="spin" />
              <Save v-else :size="13" />
              <span>{{ t('adv_cfg.save_btn') }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.adv-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--sp-4);
}
.adv-modal {
  width: min(860px, 96vw);
  max-height: 92vh;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-pop);
}
.adv-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3) var(--sp-4);
  border-bottom: 1px solid var(--border);
}
.adv-title {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}
.adv-title h3 {
  font-size: var(--fs-lg);
  font-weight: var(--fw-semibold);
}
.adv-body {
  padding: var(--sp-4);
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.scene-bar {
  padding: var(--sp-3);
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.scene-bar-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.scene-bar-title {
  font-size: var(--fs-sm);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}
.scene-btn-row {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--sp-2);
}
.scene-card {
  text-align: left;
  padding: 8px 10px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-panel);
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 2px;
  transition: border-color var(--dur) var(--ease), background var(--dur) var(--ease);
}
.scene-card:hover {
  border-color: var(--accent);
  background: var(--accent-soft);
}
.scene-card-name {
  font-size: var(--fs-sm);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}
.scene-card-desc {
  font-size: var(--fs-xs);
  color: var(--text-3);
  line-height: 1.35;
}
.adv-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px 16px;
}
.adv-field {
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.adv-field.dimmed {
  opacity: 0.55;
}
.adv-label-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.adv-label {
  font-size: var(--fs-sm);
  font-weight: var(--fw-medium);
  color: var(--text-1);
}
.adv-key {
  font-family: var(--font-mono);
  font-size: var(--fs-xs);
  color: var(--text-3);
  background: var(--bg-inset);
  padding: 1px 5px;
  border-radius: var(--radius-sm);
}
.adv-hint {
  font-size: var(--fs-xs);
  color: var(--text-3);
  line-height: 1.4;
}
.adv-warn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: var(--fs-xs);
  color: var(--warn);
}
.input-warn {
  border-color: var(--warn);
}
.adv-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}
.adv-chip {
  font-size: var(--fs-xs);
  font-family: var(--font-mono);
  color: var(--text-2);
  background: var(--bg-inset);
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  padding: 1px 6px;
  cursor: pointer;
}
.adv-chip:hover {
  border-color: var(--accent);
  color: var(--accent);
  background: var(--accent-soft);
}
.adv-stack {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.dns-empty {
  padding: 10px;
  text-align: center;
  border: 1px dashed var(--border);
  border-radius: var(--radius-md);
}
.adv-rule-card {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 8px;
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  border: 1px solid var(--border);
}
.adv-rule-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.adv-rule-explain {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: var(--fs-xs);
  color: var(--text-3);
}
.adv-add-box {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 10px;
  border-radius: var(--radius-md);
  border: 1px dashed var(--border-strong);
  background: var(--bg-inset);
}
.adv-add-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.adv-fallback-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  padding-top: 4px;
  border-top: 1px solid var(--border);
}
.adv-fallback-sel {
  min-width: 190px;
}
.adv-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-2);
  padding: var(--sp-3) var(--sp-4);
  border-top: 1px solid var(--border);
}
.adv-warn-foot {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: var(--fs-xs);
  color: var(--warn);
}
.adv-foot-btns {
  display: flex;
  gap: var(--sp-2);
  margin-left: auto;
}
@media (max-width: 720px) {
  .adv-grid,
  .scene-btn-row {
    grid-template-columns: 1fr;
  }
  .adv-rule-row {
    flex-wrap: wrap;
  }
}
</style>
