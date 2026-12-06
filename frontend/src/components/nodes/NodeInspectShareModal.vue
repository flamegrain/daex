<script setup lang="ts">
import { ref, computed } from 'vue'
import { X, QrCode, Copy, Check, ShieldCheck, RefreshCw, Server, Lock, Globe2 } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { apiFetch } from '../../utils/apiClient'
import { buildQRSvgDataUrl } from '../../utils/qrSvg'
import { pushToast } from '../../composables/useToast'

interface NodeLike {
  key: string
  name: string
  protocol: string
  address: string
  port: string
  url?: string
  flag?: string
}

interface NodeInspectResult {
  key: string
  name: string
  protocol: string
  host: string
  port: string
  resolvedIp?: string
  tcpMs: number
  tlsMs: number
  tlsVersion?: string
  tlsAlpn?: string
  tlsCertCn?: string
  tlsCertExpiry?: string
  country?: string
  countryCode?: string
  city?: string
  isp?: string
  org?: string
  asn?: string
  ipType?: string
  isHosting: boolean
  isProxy: boolean
  isMobile: boolean
  e2eSupported: boolean
  e2eEgressIp?: string
  e2eTtfbMs: number
  status: string
  error?: string
  checkedAt: string
}

const open = ref(false)
const node = ref<NodeLike | null>(null)
const inspecting = ref(false)
const inspectResult = ref<NodeInspectResult | null>(null)
const copied = ref(false)

const qrDataUrl = computed(() => {
  const uri = node.value?.url?.trim() || ''
  if (!uri || uri.includes('->')) return ''
  try {
    return buildQRSvgDataUrl(uri)
  } catch {
    return ''
  }
})

async function runInspect() {
  if (!node.value) return
  inspecting.value = true
  try {
    const res = await apiFetch('/api/nodes/inspect', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        key: node.value.key,
        name: node.value.name,
        url: node.value.url || '',
        address: node.value.address,
        port: node.value.port
      })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      inspectResult.value = data.result
    } else {
      pushToast('error', data.error || `HTTP ${res.status}`)
    }
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    inspecting.value = false
  }
}

async function copyUri() {
  const uri = node.value?.url?.trim() || ''
  if (!uri) return
  try {
    await navigator.clipboard.writeText(uri)
    copied.value = true
    pushToast('success', t('node_inspect.uri_copied'))
    setTimeout(() => { copied.value = false }, 1800)
  } catch {
    pushToast('error', t('common.copy_failed'))
  }
}

function ipTypeLabel(tp?: string) {
  if (tp === 'residential') return t('node_inspect.type_residential')
  if (tp === 'mobile') return t('node_inspect.type_mobile')
  if (tp === 'datacenter') return t('node_inspect.type_datacenter')
  return t('node_inspect.type_unknown')
}

function show(targetNode: NodeLike) {
  node.value = targetNode
  inspectResult.value = null
  copied.value = false
  open.value = true
  void runInspect()
}

function close() {
  open.value = false
}

defineExpose({ show, close })
</script>

<template>
  <Teleport to="body">
    <div v-if="open && node" class="nis-backdrop" @click.self="close">
      <div class="nis-modal" role="dialog" aria-modal="true">
        <div class="nis-head">
          <div class="nis-title">
            <ShieldCheck :size="16" class="t-accent" />
            <h3>{{ node.flag || '' }} {{ node.name || node.key }}</h3>
            <span class="ui-badge mono">{{ node.protocol }}</span>
          </div>
          <div class="nis-head-actions">
            <button class="ui-btn sm ghost" :disabled="inspecting" @click="runInspect">
              <RefreshCw :size="13" :class="{ spin: inspecting }" />
              <span>{{ t('node_inspect.recheck') }}</span>
            </button>
            <button class="ui-btn icon sm ghost" @click="close">
              <X :size="15" />
            </button>
          </div>
        </div>

        <div class="nis-body">
          <!-- Deep Inspection Panel -->
          <div class="ui-panel">
            <div class="ui-panel-head">
              <h3><Server :size="14" /> {{ t('node_inspect.section_probe') }}</h3>
              <div class="ui-panel-tools">
                <span v-if="inspectResult" class="ui-badge" :class="inspectResult.status === 'ok' ? 'ok' : inspectResult.status === 'degraded' ? 'warn' : 'err'">
                  {{ inspectResult.status.toUpperCase() }}
                </span>
              </div>
            </div>
            <div class="ui-panel-body">
              <div v-if="inspecting && !inspectResult" class="t-small t-muted">{{ t('node_inspect.probing') }}</div>
              <div v-else-if="inspectResult" class="nis-grid">
                <div class="nis-kv">
                  <span class="t-caption t-muted">{{ t('node_inspect.endpoint') }}</span>
                  <span class="mono t-1">{{ inspectResult.host }}:{{ inspectResult.port }}</span>
                </div>
                <div class="nis-kv">
                  <span class="t-caption t-muted">{{ t('node_inspect.resolved_ip') }}</span>
                  <span class="mono t-1">{{ inspectResult.resolvedIp || '—' }}</span>
                </div>
                <div class="nis-kv">
                  <span class="t-caption t-muted">TCP RTT</span>
                  <span class="mono" :class="inspectResult.tcpMs >= 0 ? 't-ok' : 't-err'">
                    {{ inspectResult.tcpMs >= 0 ? `${inspectResult.tcpMs} ms` : t('diag.failed') }}
                  </span>
                </div>
                <div class="nis-kv">
                  <span class="t-caption t-muted"><Lock :size="11" /> TLS / ALPN</span>
                  <span class="mono t-1">
                    <template v-if="inspectResult.tlsMs >= 0">
                      {{ inspectResult.tlsMs }} ms · {{ inspectResult.tlsVersion || 'TLS' }} {{ inspectResult.tlsAlpn ? `(${inspectResult.tlsAlpn})` : '' }}
                    </template>
                    <template v-else>—</template>
                  </span>
                </div>
                <div v-if="inspectResult.tlsCertCn" class="nis-kv">
                  <span class="t-caption t-muted">{{ t('node_inspect.tls_cert') }}</span>
                  <span class="mono t-1">{{ inspectResult.tlsCertCn }} ({{ inspectResult.tlsCertExpiry }})</span>
                </div>
                <div class="nis-kv">
                  <span class="t-caption t-muted"><Globe2 :size="11" /> {{ t('node_inspect.geo_asn') }}</span>
                  <span class="t-1">
                    {{ [inspectResult.country, inspectResult.city].filter(Boolean).join(' · ') || '—' }}
                    <span v-if="inspectResult.asn" class="mono t-caption t-muted"> ({{ inspectResult.asn }})</span>
                  </span>
                </div>
                <div class="nis-kv">
                  <span class="t-caption t-muted">{{ t('node_inspect.ip_purity') }}</span>
                  <span>
                    <span class="ui-badge" :class="inspectResult.ipType === 'residential' || inspectResult.ipType === 'mobile' ? 'ok' : inspectResult.ipType === 'datacenter' ? 'warn' : ''">
                      {{ ipTypeLabel(inspectResult.ipType) }}
                    </span>
                    <span v-if="inspectResult.isp" class="t-caption t-muted"> · {{ inspectResult.isp }}</span>
                  </span>
                </div>
                <div v-if="inspectResult.e2eSupported" class="nis-kv">
                  <span class="t-caption t-muted">E2E HTTP</span>
                  <span class="mono t-ok">
                    {{ inspectResult.e2eEgressIp || '—' }} ({{ inspectResult.e2eTtfbMs >= 0 ? `${inspectResult.e2eTtfbMs} ms` : '—' }})
                  </span>
                </div>
                <div v-if="inspectResult.error" class="nis-err t-small t-err">{{ inspectResult.error }}</div>
              </div>
            </div>
          </div>

          <!-- QR Code & URI Share Panel -->
          <div class="ui-panel" v-if="node.url">
            <div class="ui-panel-head">
              <h3><QrCode :size="14" /> {{ t('node_inspect.section_share') }}</h3>
              <div class="ui-panel-tools">
                <button class="ui-btn sm primary" @click="copyUri">
                  <Check v-if="copied" :size="13" />
                  <Copy v-else :size="13" />
                  <span>{{ copied ? t('common.copied') : t('node_inspect.copy_uri') }}</span>
                </button>
              </div>
            </div>
            <div class="ui-panel-body nis-share-body">
              <div v-if="qrDataUrl" class="nis-qr-frame">
                <img :src="qrDataUrl" alt="QR" class="nis-qr-img" />
              </div>
              <div class="nis-uri-box">
                <p class="t-caption t-muted">{{ t('node_inspect.share_hint') }}</p>
                <textarea class="ui-textarea mono nis-uri-text" readonly :value="node.url" rows="4"></textarea>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.nis-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--sp-4);
}
.nis-modal {
  width: min(640px, 96vw);
  max-height: 90vh;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-pop);
}
.nis-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3) var(--sp-4);
  border-bottom: 1px solid var(--border);
  gap: var(--sp-2);
}
.nis-title {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  min-width: 0;
}
.nis-title h3 {
  font-size: var(--fs-lg);
  font-weight: var(--fw-semibold);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.nis-head-actions {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  flex-shrink: 0;
}
.nis-body {
  padding: var(--sp-4);
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.nis-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--sp-3);
}
.nis-kv {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
  word-break: break-all;
}
.nis-err {
  grid-column: 1 / -1;
}
.nis-share-body {
  display: flex;
  gap: var(--sp-4);
  align-items: flex-start;
}
.nis-qr-frame {
  flex-shrink: 0;
  padding: 6px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}
.nis-qr-img {
  width: 152px;
  height: 152px;
  display: block;
}
.nis-uri-box {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.nis-uri-text {
  width: 100%;
  font-size: var(--fs-xs);
  word-break: break-all;
}
@media (max-width: 600px) {
  .nis-grid {
    grid-template-columns: 1fr;
  }
  .nis-share-body {
    flex-direction: column;
    align-items: center;
  }
  .nis-uri-box {
    width: 100%;
  }
}
</style>
