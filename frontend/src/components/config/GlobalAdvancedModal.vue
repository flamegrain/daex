<script setup lang="ts">
import { ref } from 'vue'
import { X, Sliders, ShieldCheck, Plus, Trash2, Save, RefreshCw } from 'lucide-vue-next'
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
  tls_implementation: 'tls',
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

async function loadModel() {
  loading.value = true
  try {
    const res = await apiFetch('/api/config/model')
    const data = await res.json()
    if (res.ok) {
      modelData.value = data
      const g = data.globals || {}
      globalsForm.value = {
        dial_mode: g.dial_mode || 'domain',
        tls_implementation: g.tls_implementation || 'tls',
        utls_imitate: g.utls_imitate || 'chrome_auto',
        tcp_check_url: g.tcp_check_url || '',
        udp_check_dns: g.udp_check_dns || '',
        check_interval: g.check_interval || '30s',
        check_tolerance: g.check_tolerance || '50ms',
        mptcp: g.mptcp || 'false',
        allow_insecure: g.allow_insecure || 'false',
        sniffing_timeout: g.sniffing_timeout || '100ms',
        fallback_resolver: g.fallback_resolver || '',
        bandwidth_max_tx: g.bandwidth_max_tx || '',
        bandwidth_max_rx: g.bandwidth_max_rx || '',
        tproxy_port_protect: g.tproxy_port_protect || 'true',
        disable_waiting_network: g.disable_waiting_network || 'false'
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

function applyAntiPollutionPreset() {
  const upstreams = (modelData.value?.dns?.upstreams || []).map((u: any) => u.tag)
  const remoteDns = upstreams.find((tag: string) => /google|cf|cloud|remote|foreign|overseas/i.test(tag)) || upstreams[upstreams.length - 1] || 'googledns'
  responseRules.value = [
    { condition: `upstream(${remoteDns})`, target: 'accept' },
    { condition: 'ip(geoip:private) && !qname(geosite:cn)', target: remoteDns }
  ]
  responseFallback.value = 'accept'
  pushToast('info', t('adv_cfg.preset_applied'))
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
  saving.value = true
  try {
    const nextModel = JSON.parse(JSON.stringify(modelData.value))
    nextModel.globals = nextModel.globals || {}
    for (const [k, v] of Object.entries(globalsForm.value)) {
      const val = String(v ?? '').trim()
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
            <h3>{{ t('adv_cfg.title') }}</h3>
          </div>
          <button class="ui-btn icon sm ghost" @click="open = false">
            <X :size="15" />
          </button>
        </div>

        <div class="adv-body">
          <div v-if="loading" class="t-small t-muted">{{ t('common.loading') }}</div>
          <template v-else>
            <!-- Section 1: Global Advanced Tuning -->
            <div class="ui-panel">
              <div class="ui-panel-head">
                <h3>{{ t('adv_cfg.global_section') }}</h3>
              </div>
              <div class="ui-panel-body adv-grid">
                <label class="adv-field">
                  <span class="t-caption t-muted">dial_mode</span>
                  <select v-model="globalsForm.dial_mode" class="ui-select mono">
                    <option value="ip">ip</option>
                    <option value="domain">domain</option>
                    <option value="domain+">domain+</option>
                    <option value="domain++">domain++</option>
                  </select>
                </label>
                <label class="adv-field">
                  <span class="t-caption t-muted">tls_implementation</span>
                  <select v-model="globalsForm.tls_implementation" class="ui-select mono">
                    <option value="tls">tls</option>
                    <option value="utls">utls (uTLS)</option>
                  </select>
                </label>
                <label class="adv-field">
                  <span class="t-caption t-muted">utls_imitate</span>
                  <select v-model="globalsForm.utls_imitate" class="ui-select mono">
                    <option value="chrome_auto">chrome_auto</option>
                    <option value="firefox_auto">firefox_auto</option>
                    <option value="safari_auto">safari_auto</option>
                    <option value="edge_auto">edge_auto</option>
                    <option value="randomized">randomized</option>
                  </select>
                </label>
                <label class="adv-field">
                  <span class="t-caption t-muted">mptcp</span>
                  <select v-model="globalsForm.mptcp" class="ui-select mono">
                    <option value="false">false</option>
                    <option value="true">true</option>
                  </select>
                </label>
                <label class="adv-field">
                  <span class="t-caption t-muted">check_interval</span>
                  <input v-model="globalsForm.check_interval" class="ui-input mono" placeholder="30s" />
                </label>
                <label class="adv-field">
                  <span class="t-caption t-muted">check_tolerance</span>
                  <input v-model="globalsForm.check_tolerance" class="ui-input mono" placeholder="50ms" />
                </label>
                <label class="adv-field">
                  <span class="t-caption t-muted">tcp_check_url</span>
                  <input v-model="globalsForm.tcp_check_url" class="ui-input mono" placeholder="'http://cp.cloudflare.com'" />
                </label>
                <label class="adv-field">
                  <span class="t-caption t-muted">udp_check_dns</span>
                  <input v-model="globalsForm.udp_check_dns" class="ui-input mono" placeholder="'dns.google:53'" />
                </label>
                <label class="adv-field">
                  <span class="t-caption t-muted">sniffing_timeout</span>
                  <input v-model="globalsForm.sniffing_timeout" class="ui-input mono" placeholder="100ms" />
                </label>
                <label class="adv-field">
                  <span class="t-caption t-muted">fallback_resolver</span>
                  <input v-model="globalsForm.fallback_resolver" class="ui-input mono" placeholder="'8.8.8.8:53'" />
                </label>
                <label class="adv-field">
                  <span class="t-caption t-muted">bandwidth_max_tx</span>
                  <input v-model="globalsForm.bandwidth_max_tx" class="ui-input mono" placeholder="'200 mbps'" />
                </label>
                <label class="adv-field">
                  <span class="t-caption t-muted">bandwidth_max_rx</span>
                  <input v-model="globalsForm.bandwidth_max_rx" class="ui-input mono" placeholder="'1 gbps'" />
                </label>
              </div>
            </div>

            <!-- Section 2: DNS Response Anti-Pollution Routing -->
            <div class="ui-panel">
              <div class="ui-panel-head">
                <h3><ShieldCheck :size="14" /> {{ t('adv_cfg.dns_resp_title') }}</h3>
                <div class="ui-panel-tools">
                  <button type="button" class="ui-btn sm ghost" @click="applyAntiPollutionPreset">
                    <span>{{ t('adv_cfg.preset_btn') }}</span>
                  </button>
                </div>
              </div>
              <div class="ui-panel-body adv-stack">
                <p class="t-caption t-muted">{{ t('adv_cfg.dns_resp_desc') }}</p>
                <div v-for="(r, idx) in responseRules" :key="idx" class="adv-rule-row">
                  <input v-model="r.condition" class="ui-input mono" style="flex: 2" />
                  <span class="t-muted">→</span>
                  <input v-model="r.target" class="ui-input mono" style="flex: 1" />
                  <button class="ui-btn icon sm ghost danger" @click="removeResponseRule(idx)">
                    <Trash2 :size="12" />
                  </button>
                </div>
                <form class="adv-rule-row" @submit.prevent="addResponseRule">
                  <input v-model="newCond" class="ui-input mono" style="flex: 2" placeholder="ip(geoip:private) && !qname(geosite:cn)" />
                  <span class="t-muted">→</span>
                  <input v-model="newTarget" class="ui-input mono" style="flex: 1" placeholder="googledns / accept" />
                  <button type="submit" class="ui-btn sm primary">
                    <Plus :size="12" />
                  </button>
                </form>
                <div class="adv-rule-row">
                  <span class="t-caption t-muted">fallback:</span>
                  <input v-model="responseFallback" class="ui-input mono" style="max-width: 180px" />
                </div>
              </div>
            </div>
          </template>
        </div>

        <div class="adv-foot">
          <button class="ui-btn ghost" @click="open = false">{{ t('common.cancel') }}</button>
          <button class="ui-btn primary" :disabled="loading || saving" @click="saveAll">
            <RefreshCw v-if="saving" :size="13" class="spin" />
            <Save v-else :size="13" />
            <span>{{ t('adv_cfg.save_btn') }}</span>
          </button>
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
  width: min(760px, 96vw);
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
.adv-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--sp-2);
}
.adv-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.adv-stack {
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.adv-rule-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.adv-foot {
  display: flex;
  justify-content: flex-end;
  gap: var(--sp-2);
  padding: var(--sp-3) var(--sp-4);
  border-top: 1px solid var(--border);
}
@media (max-width: 600px) {
  .adv-grid {
    grid-template-columns: 1fr;
  }
}
</style>
