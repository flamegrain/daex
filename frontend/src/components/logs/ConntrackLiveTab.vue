<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { RefreshCw, Trash2, Zap, Activity, ShieldAlert, Search } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { apiFetch } from '../../utils/apiClient'
import { pushToast } from '../../composables/useToast'

interface ConntrackEntry {
  proto: string
  state: string
  ttl: number
  srcIp: string
  srcPort: number
  dstIp: string
  dstPort: number
  domain?: string
  deviceAlias?: string
  mac?: string
  txBytes: number
  rxBytes: number
  totalBytes: number
}

interface DeviceTrafficRank {
  ip: string
  mac?: string
  alias?: string
  activeConns: number
  txBytes: number
  rxBytes: number
  totalBytes: number
  topDomains?: string[]
}

const loading = ref(false)
const enablingAcct = ref(false)
const killingKey = ref('')
const filterText = ref('')
const source = ref('')
const acctEnabled = ref(true)
const canKill = ref(false)
const connections = ref<ConntrackEntry[]>([])
const devices = ref<DeviceTrafficRank[]>([])
let timer: ReturnType<typeof setInterval> | null = null

const maxDeviceBytes = computed(() => {
  let m = 1
  for (const d of devices.value) {
    if (d.totalBytes > m) m = d.totalBytes
  }
  return m
})

const filteredConnections = computed(() => {
  const q = filterText.value.trim().toLowerCase()
  if (!q) return connections.value
  return connections.value.filter(c =>
    c.srcIp.toLowerCase().includes(q) ||
    c.dstIp.toLowerCase().includes(q) ||
    (c.domain || '').toLowerCase().includes(q) ||
    (c.deviceAlias || '').toLowerCase().includes(q) ||
    c.proto.toLowerCase().includes(q) ||
    String(c.dstPort).includes(q)
  )
})

function fmtBytes(b: number): string {
  if (!b || b <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let val = b
  let i = 0
  while (val >= 1024 && i < units.length - 1) {
    val /= 1024
    i++
  }
  return `${val >= 100 ? val.toFixed(0) : val.toFixed(1)} ${units[i]}`
}

async function loadConntrack() {
  loading.value = true
  try {
    const res = await apiFetch('/api/conntrack')
    const data = await res.json()
    if (res.ok && data.ok) {
      source.value = data.source || ''
      acctEnabled.value = Boolean(data.acctEnabled)
      canKill.value = Boolean(data.canKill)
      connections.value = data.connections || []
      devices.value = data.devices || []
    }
  } catch {
    // ignore transient poll errors
  } finally {
    loading.value = false
  }
}

async function enableAcct() {
  enablingAcct.value = true
  try {
    const res = await apiFetch('/api/system/kernel-doctor/fix', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ fixId: 'enable_conntrack_acct' })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      pushToast('success', t('conntrack.acct_enabled_toast'))
      await loadConntrack()
    } else {
      pushToast('error', data.error || `HTTP ${res.status}`)
    }
  } finally {
    enablingAcct.value = false
  }
}

async function killConnection(c: ConntrackEntry) {
  const key = `${c.proto}:${c.srcIp}:${c.srcPort}->${c.dstIp}:${c.dstPort}`
  killingKey.value = key
  try {
    const res = await apiFetch('/api/conntrack/kill', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        proto: c.proto,
        srcIp: c.srcIp,
        srcPort: c.srcPort,
        dstIp: c.dstIp,
        dstPort: c.dstPort
      })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      pushToast('success', t('conntrack.killed_toast'))
      await loadConntrack()
    } else {
      pushToast('error', data.error || `HTTP ${res.status}`)
    }
  } finally {
    killingKey.value = ''
  }
}

async function killDeviceAll(ip: string) {
  killingKey.value = `dev:${ip}`
  try {
    const res = await apiFetch('/api/conntrack/kill', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ srcIp: ip, allForSrc: true })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      pushToast('success', t('conntrack.killed_dev_toast').replace('{ip}', ip))
      await loadConntrack()
    } else {
      pushToast('error', data.error || `HTTP ${res.status}`)
    }
  } finally {
    killingKey.value = ''
  }
}

onMounted(() => {
  void loadConntrack()
  timer = setInterval(() => {
    if (document.visibilityState === 'visible') void loadConntrack()
  }, 5000)
})

onUnmounted(() => {
  if (timer) clearInterval(timer)
})
</script>

<template>
  <div class="ct-wrap">
    <div v-if="!acctEnabled" class="ui-alert warn ct-acct-banner">
      <ShieldAlert :size="14" />
      <span>{{ t('conntrack.acct_disabled_hint') }}</span>
      <button class="ui-btn sm primary" :disabled="enablingAcct" @click="enableAcct">
        <Zap :size="12" />
        <span>{{ t('conntrack.enable_acct_btn') }}</span>
      </button>
    </div>

    <!-- Per-Device Real Traffic Ranking -->
    <section class="ui-panel" v-if="devices.length">
      <div class="ui-panel-head">
        <h3><Activity :size="14" /> {{ t('conntrack.device_rank_title') }}</h3>
        <div class="ui-panel-tools">
          <span class="ui-badge mono">{{ devices.length }} {{ t('conntrack.devices_unit') }}</span>
        </div>
      </div>
      <div class="ui-panel-body ct-dev-grid">
        <div v-for="dev in devices.slice(0, 12)" :key="dev.ip" class="ct-dev-card">
          <div class="ct-dev-head">
            <div class="ct-dev-ident">
              <strong class="t-1">{{ dev.alias || dev.ip }}</strong>
              <span v-if="dev.alias" class="mono t-caption t-muted">{{ dev.ip }}</span>
            </div>
            <div class="ct-dev-actions">
              <span class="ui-badge mono">{{ dev.activeConns }} {{ t('devpol.conns') }}</span>
              <button
                v-if="canKill"
                class="ui-btn icon sm ghost danger"
                :disabled="killingKey === `dev:${dev.ip}`"
                :title="t('conntrack.kill_dev_tip')"
                @click="killDeviceAll(dev.ip)"
              >
                <Trash2 :size="12" />
              </button>
            </div>
          </div>
          <div class="ct-bar-track">
            <div class="ct-bar-fill" :style="{ width: `${Math.max(4, (dev.totalBytes / maxDeviceBytes) * 100)}%` }"></div>
          </div>
          <div class="ct-dev-stats mono t-caption t-muted">
            <span>↓ {{ fmtBytes(dev.rxBytes) }}</span>
            <span>↑ {{ fmtBytes(dev.txBytes) }}</span>
            <strong class="t-1">{{ fmtBytes(dev.totalBytes) }}</strong>
          </div>
          <div v-if="dev.topDomains?.length" class="ct-dev-domains t-caption t-muted truncate">
            {{ dev.topDomains.join(' · ') }}
          </div>
        </div>
      </div>
    </section>

    <!-- Live Connections Table -->
    <section class="ui-panel">
      <div class="ui-panel-head">
        <h3>{{ t('conntrack.live_title') }} ({{ filteredConnections.length }})</h3>
        <div class="ui-panel-tools ct-tools">
          <div class="ui-search ct-search">
            <Search :size="13" />
            <input v-model="filterText" class="ui-input" :placeholder="t('conntrack.search_ph')" />
          </div>
          <button class="ui-btn sm ghost" :disabled="loading" @click="loadConntrack">
            <RefreshCw :size="13" :class="{ spin: loading }" />
            <span>{{ t('common.refresh') }}</span>
          </button>
        </div>
      </div>

      <div v-if="!filteredConnections.length" class="ct-empty t-small t-muted">
        {{ source === 'unavailable' ? t('conntrack.unavailable') : t('conntrack.empty') }}
      </div>

      <div v-else class="ui-table-wrap">
        <table class="ui-table">
          <thead>
            <tr>
              <th>{{ t('conntrack.col_proto') }}</th>
              <th>{{ t('conntrack.col_src') }}</th>
              <th>{{ t('conntrack.col_dst') }}</th>
              <th class="num">{{ t('conntrack.col_traffic') }}</th>
              <th class="num">{{ t('conntrack.col_ttl') }}</th>
              <th v-if="canKill" style="text-align: right">{{ t('routing.col_action') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(c, idx) in filteredConnections.slice(0, 120)" :key="`${c.proto}-${c.srcIp}-${c.srcPort}-${c.dstIp}-${c.dstPort}-${idx}`">
              <td class="nowrap">
                <span class="ui-badge mono" :class="c.proto === 'tcp' ? 'info' : 'warn'">{{ c.proto.toUpperCase() }}</span>
                <span class="t-caption t-muted" style="margin-left: 4px;">{{ c.state }}</span>
              </td>
              <td class="mono">
                <div class="t-1">{{ c.deviceAlias ? `${c.deviceAlias} (${c.srcIp})` : c.srcIp }}:{{ c.srcPort }}</div>
              </td>
              <td class="mono">
                <div class="t-1">{{ c.domain || c.dstIp }}:{{ c.dstPort }}</div>
                <div v-if="c.domain" class="t-caption t-muted">{{ c.dstIp }}</div>
              </td>
              <td class="num mono nowrap">
                <div>{{ fmtBytes(c.totalBytes) }}</div>
                <div class="t-caption t-muted">↓{{ fmtBytes(c.rxBytes) }} ↑{{ fmtBytes(c.txBytes) }}</div>
              </td>
              <td class="num mono nowrap">{{ c.ttl }}s</td>
              <td v-if="canKill" style="text-align: right">
                <button
                  class="ui-btn icon sm ghost danger"
                  :disabled="killingKey === `${c.proto}:${c.srcIp}:${c.srcPort}->${c.dstIp}:${c.dstPort}`"
                  :title="t('conntrack.kill_one_tip')"
                  @click="killConnection(c)"
                >
                  <Trash2 :size="12" />
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<style scoped>
.ct-wrap {
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.ct-acct-banner {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  flex-wrap: wrap;
}
.ct-dev-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(230px, 1fr));
  gap: var(--sp-2);
}
.ct-dev-card {
  padding: var(--sp-2) var(--sp-3);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.ct-dev-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}
.ct-dev-ident {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.ct-dev-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}
.ct-bar-track {
  height: 4px;
  background: var(--border);
  border-radius: 2px;
  overflow: hidden;
}
.ct-bar-fill {
  height: 100%;
  background: var(--accent);
}
.ct-dev-stats {
  display: flex;
  justify-content: space-between;
  gap: 6px;
}
.ct-tools {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  flex-wrap: wrap;
}
.ct-search {
  width: 210px;
}
.ct-empty {
  padding: var(--sp-6);
  text-align: center;
}
.truncate {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
@media (max-width: 640px) {
  .ct-search {
    width: 140px;
  }
}
</style>
