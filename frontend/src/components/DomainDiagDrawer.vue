<script setup lang="ts">
import { ref, nextTick, onMounted, onUnmounted } from 'vue'
import { X, Search, Globe2, GitFork, Zap, CheckCircle2, AlertCircle, RefreshCw } from 'lucide-vue-next'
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

const open = ref(false)
const targetInput = ref('')
const loading = ref(false)
const errorMsg = ref('')
const result = ref<DomainDiagResult | null>(null)
const inputEl = ref<HTMLInputElement | null>(null)

const presets = ['www.google.com', 'github.com', 'api.openai.com', 'www.aliyun.com']

function show(initialTarget?: string) {
  open.value = true
  errorMsg.value = ''
  if (initialTarget) {
    targetInput.value = initialTarget
  }
  nextTick(() => {
    inputEl.value?.focus()
    if (initialTarget) {
      void runDiag()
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

        <div class="diag-body">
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

            <!-- Step 1: DNS -->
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

            <!-- Step 2: Routing Match -->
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

            <!-- Step 3: HTTP / TLS Probe -->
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
  width: 480px;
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
}
</style>
