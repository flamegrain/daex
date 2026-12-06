<script setup lang="ts">
import { ref } from 'vue'
import { X, Network, Plus, Trash2, ExternalLink, RefreshCw } from 'lucide-vue-next'
import { t } from '../composables/useSettings'

interface SavedGateway {
  id: string
  name: string
  url: string
  quickToken?: string
  status?: 'ok' | 'err' | 'checking'
  version?: string
  mode?: string
}

const STORAGE_KEY = 'daex_saved_gateways_v1'

const open = ref(false)
const gateways = ref<SavedGateway[]>([])
const newName = ref('')
const newUrl = ref('')
const newToken = ref('')

function loadGateways() {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    const parsed = raw ? JSON.parse(raw) : []
    gateways.value = Array.isArray(parsed) ? parsed : []
  } catch {
    gateways.value = []
  }
  const curOrigin = window.location.origin
  if (!gateways.value.some(g => g.url === curOrigin)) {
    gateways.value.unshift({
      id: 'current',
      name: t('gateways.current_label'),
      url: curOrigin
    })
  }
}

function persist() {
  const clean = gateways.value.map(({ id, name, url, quickToken }) => ({ id, name, url, quickToken }))
  localStorage.setItem(STORAGE_KEY, JSON.stringify(clean))
}

async function probeAll() {
  for (const gw of gateways.value) {
    gw.status = 'checking'
    try {
      const endpoint = gw.quickToken
        ? `${gw.url.replace(/\/$/, '')}/api/quick/status?token=${encodeURIComponent(gw.quickToken)}`
        : `${gw.url.replace(/\/$/, '')}/api/health`
      const ctrl = new AbortController()
      const tm = setTimeout(() => ctrl.abort(), 3500)
      const res = await fetch(endpoint, { signal: ctrl.signal })
      clearTimeout(tm)
      if (res.ok) {
        const data = await res.json()
        gw.status = 'ok'
        gw.version = data.version || ''
        gw.mode = data.mode || ''
      } else {
        gw.status = 'err'
      }
    } catch {
      gw.status = 'err'
    }
  }
}

function addGateway() {
  const name = newName.value.trim()
  const url = newUrl.value.trim().replace(/\/$/, '')
  if (!name || (!url.startsWith('http://') && !url.startsWith('https://'))) return
  gateways.value.push({
    id: `gw_${Date.now()}`,
    name,
    url,
    quickToken: newToken.value.trim() || undefined
  })
  persist()
  newName.value = ''
  newUrl.value = ''
  newToken.value = ''
  void probeAll()
}

function removeGateway(id: string) {
  gateways.value = gateways.value.filter(g => g.id !== id)
  persist()
}

function openGateway(url: string) {
  if (url === window.location.origin) {
    open.value = false
    return
  }
  window.open(url, '_blank', 'noopener')
}

function show() {
  open.value = true
  loadGateways()
  void probeAll()
}

defineExpose({ show })
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="gws-backdrop" @click.self="open = false">
      <div class="gws-modal" role="dialog" aria-modal="true">
        <div class="gws-head">
          <div class="gws-title">
            <Network :size="16" class="t-accent" />
            <h3>{{ t('gateways.title') }}</h3>
          </div>
          <div class="gws-head-actions">
            <button class="ui-btn sm ghost" @click="probeAll">
              <RefreshCw :size="13" />
              <span>{{ t('common.refresh') }}</span>
            </button>
            <button class="ui-btn icon sm ghost" @click="open = false">
              <X :size="15" />
            </button>
          </div>
        </div>

        <div class="gws-body">
          <p class="t-small t-muted">{{ t('gateways.desc') }}</p>

          <form class="gws-add" @submit.prevent="addGateway">
            <input v-model="newName" class="ui-input" :placeholder="t('gateways.name_ph')" />
            <input v-model="newUrl" class="ui-input mono" placeholder="http://192.168.1.2:9091" />
            <input v-model="newToken" class="ui-input mono" :placeholder="t('gateways.token_ph')" />
            <button type="submit" class="ui-btn sm primary" :disabled="!newName.trim() || !newUrl.trim()">
              <Plus :size="13" />
              <span>{{ t('common.add') }}</span>
            </button>
          </form>

          <div class="gws-list">
            <div v-for="gw in gateways" :key="gw.id" class="gws-row">
              <div class="gws-row-main">
                <div class="gws-row-head">
                  <span class="ui-dot" :class="gw.status === 'ok' ? 'ok' : gw.status === 'err' ? 'err' : ''"></span>
                  <strong class="t-1">{{ gw.name }}</strong>
                  <span v-if="gw.version" class="ui-badge mono">{{ gw.version }}</span>
                  <span v-if="gw.mode" class="ui-badge info mono">{{ gw.mode }}</span>
                </div>
                <div class="mono t-caption t-muted">{{ gw.url }}</div>
              </div>
              <div class="gws-row-actions">
                <button class="ui-btn sm primary" @click="openGateway(gw.url)">
                  <ExternalLink :size="12" />
                  <span>{{ t('gateways.open_btn') }}</span>
                </button>
                <button v-if="gw.id !== 'current'" class="ui-btn icon sm ghost danger" @click="removeGateway(gw.id)">
                  <Trash2 :size="12" />
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.gws-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--sp-4);
}
.gws-modal {
  width: min(680px, 96vw);
  max-height: 88vh;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-pop);
}
.gws-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3) var(--sp-4);
  border-bottom: 1px solid var(--border);
}
.gws-title {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}
.gws-title h3 {
  font-size: var(--fs-lg);
  font-weight: var(--fw-semibold);
}
.gws-head-actions {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}
.gws-body {
  padding: var(--sp-4);
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.gws-add {
  display: grid;
  grid-template-columns: 1fr 1.4fr 1fr auto;
  gap: var(--sp-2);
}
.gws-list {
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.gws-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  gap: var(--sp-2);
}
.gws-row-main {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}
.gws-row-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.gws-row-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}
@media (max-width: 640px) {
  .gws-add {
    grid-template-columns: 1fr;
  }
}
</style>
