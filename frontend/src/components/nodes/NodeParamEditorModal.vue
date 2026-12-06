<script setup lang="ts">
import { ref } from 'vue'
import { X, SlidersHorizontal, Save, RefreshCw } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { apiFetch } from '../../utils/apiClient'
import { pushToast } from '../../composables/useToast'

interface NodeParams {
  key: string
  name: string
  protocol: string
  host: string
  port: number
  uuid?: string
  password?: string
  method?: string
  security?: string
  sni?: string
  flow?: string
  fingerprint?: string
  realityPubKey?: string
  realitySid?: string
  network?: string
  path?: string
  hostHeader?: string
  allowInsecure?: boolean
}

const emit = defineEmits<{ (e: 'saved'): void }>()

const open = ref(false)
const loading = ref(false)
const saving = ref(false)
const originalKey = ref('')
const errMsg = ref('')
const form = ref<NodeParams>({
  key: '',
  name: '',
  protocol: 'vless',
  host: '',
  port: 443,
  security: 'tls',
  network: 'tcp'
})

async function show(node: { key: string; url?: string }) {
  open.value = true
  errMsg.value = ''
  originalKey.value = node.key
  if (!node.url) {
    errMsg.value = t('node_edit.no_uri')
    return
  }
  loading.value = true
  try {
    const res = await apiFetch('/api/nodes/parse-uri', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ key: node.key, url: node.url })
    })
    const data = await res.json()
    if (res.ok && data.ok && data.params) {
      form.value = data.params
    } else {
      errMsg.value = data.error || `HTTP ${res.status}`
    }
  } catch (e: any) {
    errMsg.value = e?.message || String(e)
  } finally {
    loading.value = false
  }
}

async function save() {
  saving.value = true
  errMsg.value = ''
  try {
    const res = await apiFetch('/api/nodes/update-uri', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        originalKey: originalKey.value,
        params: form.value
      })
    })
    const data = await res.json()
    if (!res.ok) {
      errMsg.value = data.error || `HTTP ${res.status}`
      return
    }
    pushToast('success', t('node_edit.saved_toast'))
    emit('saved')
    open.value = false
  } catch (e: any) {
    errMsg.value = e?.message || String(e)
  } finally {
    saving.value = false
  }
}

defineExpose({ show })
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="npe-backdrop" @click.self="open = false">
      <div class="npe-modal" role="dialog" aria-modal="true">
        <div class="npe-head">
          <div class="npe-title">
            <SlidersHorizontal :size="16" class="t-accent" />
            <h3>{{ t('node_edit.title') }}</h3>
          </div>
          <button class="ui-btn icon sm ghost" @click="open = false">
            <X :size="15" />
          </button>
        </div>

        <div class="npe-body">
          <div v-if="loading" class="t-small t-muted">{{ t('common.loading') }}</div>
          <div v-else>
            <div v-if="errMsg" class="ui-alert err" style="margin-bottom: 10px;">{{ errMsg }}</div>

            <div class="npe-grid">
              <label class="npe-field">
                <span class="t-caption t-muted">{{ t('node_edit.key') }}</span>
                <input v-model="form.key" class="ui-input mono" />
              </label>
              <label class="npe-field">
                <span class="t-caption t-muted">{{ t('node_edit.name') }}</span>
                <input v-model="form.name" class="ui-input" />
              </label>
              <label class="npe-field">
                <span class="t-caption t-muted">{{ t('node_edit.protocol') }}</span>
                <select v-model="form.protocol" class="ui-select">
                  <option value="vless">VLESS</option>
                  <option value="vmess">VMess</option>
                  <option value="trojan">Trojan</option>
                  <option value="ss">Shadowsocks</option>
                  <option value="hysteria2">Hysteria2</option>
                  <option value="tuic">TUIC</option>
                  <option value="socks5">SOCKS5</option>
                  <option value="http">HTTP</option>
                </select>
              </label>
              <label class="npe-field">
                <span class="t-caption t-muted">{{ t('node_edit.host') }}</span>
                <input v-model="form.host" class="ui-input mono" />
              </label>
              <label class="npe-field">
                <span class="t-caption t-muted">{{ t('node_edit.port') }}</span>
                <input v-model.number="form.port" type="number" min="1" max="65535" class="ui-input mono" />
              </label>
              <label v-if="['vless','vmess','tuic','socks5','http'].includes(form.protocol)" class="npe-field">
                <span class="t-caption t-muted">UUID / User</span>
                <input v-model="form.uuid" class="ui-input mono" />
              </label>
              <label v-if="['trojan','ss','hysteria2','tuic','socks5','http'].includes(form.protocol)" class="npe-field">
                <span class="t-caption t-muted">{{ t('node_edit.password') }}</span>
                <input v-model="form.password" class="ui-input mono" />
              </label>
              <label v-if="form.protocol === 'ss'" class="npe-field">
                <span class="t-caption t-muted">{{ t('node_edit.cipher') }}</span>
                <input v-model="form.method" class="ui-input mono" placeholder="aes-256-gcm / 2022-blake3-aes-128-gcm" />
              </label>
              <label v-if="['vless','vmess','trojan','hysteria2','tuic'].includes(form.protocol)" class="npe-field">
                <span class="t-caption t-muted">Security</span>
                <select v-model="form.security" class="ui-select">
                  <option value="none">none</option>
                  <option value="tls">tls</option>
                  <option value="reality">reality</option>
                </select>
              </label>
              <label v-if="form.security !== 'none'" class="npe-field">
                <span class="t-caption t-muted">SNI</span>
                <input v-model="form.sni" class="ui-input mono" />
              </label>
              <label v-if="form.protocol === 'vless'" class="npe-field">
                <span class="t-caption t-muted">Flow</span>
                <input v-model="form.flow" class="ui-input mono" placeholder="xtls-rprx-vision" />
              </label>
              <label v-if="form.security !== 'none'" class="npe-field">
                <span class="t-caption t-muted">Fingerprint (fp)</span>
                <input v-model="form.fingerprint" class="ui-input mono" placeholder="chrome / firefox / safari" />
              </label>
              <label v-if="form.security === 'reality'" class="npe-field">
                <span class="t-caption t-muted">Reality PublicKey (pbk)</span>
                <input v-model="form.realityPubKey" class="ui-input mono" />
              </label>
              <label v-if="form.security === 'reality'" class="npe-field">
                <span class="t-caption t-muted">Reality ShortID (sid)</span>
                <input v-model="form.realitySid" class="ui-input mono" />
              </label>
              <label v-if="['vless','vmess','trojan'].includes(form.protocol)" class="npe-field">
                <span class="t-caption t-muted">Network</span>
                <select v-model="form.network" class="ui-select">
                  <option value="tcp">tcp</option>
                  <option value="ws">ws</option>
                  <option value="grpc">grpc</option>
                  <option value="httpupgrade">httpupgrade</option>
                </select>
              </label>
              <label v-if="form.network && form.network !== 'tcp'" class="npe-field">
                <span class="t-caption t-muted">Path / ServiceName</span>
                <input v-model="form.path" class="ui-input mono" />
              </label>
              <label v-if="form.network === 'ws' || form.network === 'httpupgrade'" class="npe-field">
                <span class="t-caption t-muted">Host Header</span>
                <input v-model="form.hostHeader" class="ui-input mono" />
              </label>
              <label class="npe-check">
                <input type="checkbox" v-model="form.allowInsecure" />
                <span class="t-small">{{ t('node_edit.allow_insecure') }}</span>
              </label>
            </div>
          </div>
        </div>

        <div class="npe-foot">
          <button class="ui-btn ghost" @click="open = false">{{ t('common.cancel') }}</button>
          <button class="ui-btn primary" :disabled="loading || saving" @click="save">
            <RefreshCw v-if="saving" :size="13" class="spin" />
            <Save v-else :size="13" />
            <span>{{ t('node_edit.save_btn') }}</span>
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.npe-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--sp-4);
}
.npe-modal {
  width: min(680px, 96vw);
  max-height: 90vh;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-pop);
}
.npe-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3) var(--sp-4);
  border-bottom: 1px solid var(--border);
}
.npe-title {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}
.npe-title h3 {
  font-size: var(--fs-lg);
  font-weight: var(--fw-semibold);
}
.npe-body {
  padding: var(--sp-4);
  overflow-y: auto;
}
.npe-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--sp-3);
}
.npe-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.npe-check {
  display: flex;
  align-items: center;
  gap: 6px;
  align-self: end;
  padding-bottom: 6px;
  cursor: pointer;
}
.npe-foot {
  display: flex;
  justify-content: flex-end;
  gap: var(--sp-2);
  padding: var(--sp-3) var(--sp-4);
  border-top: 1px solid var(--border);
}
@media (max-width: 600px) {
  .npe-grid {
    grid-template-columns: 1fr;
  }
}
</style>
