<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { apiFetch } from '../utils/apiClient'
import { buildQRSvgDataUrl } from '../utils/qrSvg'
import { t } from '../composables/useSettings'
import {
  ShieldCheck,
  ShieldAlert,
  Wifi,
  Globe,
  Server,
  QrCode,
  ArrowRight,
  Clock,
  RefreshCw
} from 'lucide-vue-next'

const emit = defineEmits<{
  (e: 'open-pro', tab?: string): void
}>()

const loading = ref(true)
const daeActive = ref(false)
const routingMode = ref<'rule' | 'global' | 'direct'>('rule')
const wanIp = ref('-')
const wanGw = ref('-')
const hasWifi = ref(false)
const uplinkSsid = ref('')
const apSsid = ref('daeX-Go-5G')
const apQrPayload = ref('')
const captiveActive = ref(false)
const captiveRem = ref(0)
const tailscaleState = ref('Stopped')
const tailscaleIp = ref('')
const switchingMode = ref(false)
const captiveBusy = ref(false)
let timer: any = null

const qrUrl = computed(() => {
  if (!apQrPayload.value) return ''
  try {
    return buildQRSvgDataUrl(apQrPayload.value)
  } catch {
    return ''
  }
})

async function refresh() {
  loading.value = true
  try {
    const [stRes, modeRes, netRes, wifiRes, tsRes] = await Promise.all([
      apiFetch('/api/dae/status'),
      apiFetch('/api/routing/modes'),
      apiFetch('/api/os/network'),
      apiFetch('/api/os/wifi/status'),
      apiFetch('/api/tailscale/status')
    ])
    if (stRes.ok) {
      const s = await stRes.json()
      daeActive.value = s.ActiveState === 'active'
    }
    if (modeRes.ok) {
      const m = await modeRes.json()
      const id = String(m.activeModeId || '')
      if (id.includes('global')) routingMode.value = 'global'
      else if (id.includes('direct')) routingMode.value = 'direct'
      else routingMode.value = 'rule'
    }
    if (netRes.ok) {
      const n = await netRes.json()
      wanIp.value = n.network?.wan?.ip || '-'
      wanGw.value = n.network?.wan?.gateway || '-'
      hasWifi.value = Boolean(n.network?.capabilities?.hasWifi)
    }
    if (wifiRes.ok) {
      const w = await wifiRes.json()
      uplinkSsid.value = w.wifi?.uplinkSsid || ''
      apSsid.value = w.wifi?.ap?.ssid || 'daeX-Go-5G'
      apQrPayload.value = w.wifi?.ap?.qrPayload || ''
      captiveActive.value = Boolean(w.wifi?.captiveBypass?.active)
      captiveRem.value = w.wifi?.captiveBypass?.remainingSec || 0
    }
    if (tsRes.ok) {
      const ts = await tsRes.json()
      tailscaleState.value = ts.backendState || 'Stopped'
      tailscaleIp.value = ts.tailscaleIPs?.[0] || ''
    }
  } catch (_) {
    // ignore partial failures
  } finally {
    loading.value = false
  }
}

async function applyQuickMode(modeId: string) {
  switchingMode.value = true
  try {
    await apiFetch('/api/routing/mode', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ modeId })
    })
    await refresh()
  } finally {
    switchingMode.value = false
  }
}

async function toggleCaptive(enable: boolean) {
  captiveBusy.value = true
  try {
    const res = await apiFetch('/api/os/wifi/captive-bypass', {
      method: enable ? 'POST' : 'DELETE',
      headers: { 'Content-Type': 'application/json' },
      body: enable ? JSON.stringify({ durationSec: 180 }) : undefined
    })
    if (res.ok) {
      const d = await res.json()
      captiveActive.value = Boolean(d.captiveBypass?.active)
      captiveRem.value = d.captiveBypass?.remainingSec || 0
    }
  } finally {
    captiveBusy.value = false
  }
}

onMounted(() => {
  refresh()
  timer = setInterval(() => {
    if (captiveActive.value && captiveRem.value > 0) {
      captiveRem.value--
    }
  }, 1000)
})

onUnmounted(() => {
  if (timer) clearInterval(timer)
})
</script>

<template>
  <div class="simple-home">
    <!-- Hero Status Light -->
    <section class="hero-card" :class="{ ok: daeActive && !captiveActive, warn: captiveActive, err: !daeActive }">
      <div class="hero-orb">
        <component :is="daeActive && !captiveActive ? ShieldCheck : ShieldAlert" :size="30" />
      </div>
      <div class="hero-copy">
        <h1>
          {{
            captiveActive
              ? t('simple.status_captive', { sec: captiveRem })
              : daeActive
                ? t('simple.status_protected')
                : t('simple.status_stopped')
          }}
        </h1>
        <p>{{ t('simple.status_sub') }}</p>
      </div>
      <button class="ui-btn secondary btn-sm" :disabled="loading" @click="refresh">
        <RefreshCw :size="13" :class="{ spin: loading }" />
        <span>{{ t('common.refresh') }}</span>
      </button>
    </section>

    <!-- 4 Big Consumer Cards -->
    <div class="simple-grid">
      <!-- 1. Internet & Hotel Captive Portal -->
      <article class="s-card">
        <div class="s-card-head">
          <component :is="hasWifi ? Wifi : Globe" :size="18" class="s-icon" />
          <h3>{{ t('simple.card_internet') }}</h3>
        </div>
        <div class="s-meta">
          <div><span>WAN IP</span><strong class="mono">{{ wanIp }}</strong></div>
          <div><span>{{ t('network.gateway') }}</span><strong class="mono">{{ wanGw }}</strong></div>
          <div v-if="uplinkSsid"><span>Wi-Fi</span><strong>{{ uplinkSsid }}</strong></div>
        </div>
        <div class="s-actions">
          <button
            v-if="!captiveActive"
            class="ui-btn primary btn-sm"
            :disabled="captiveBusy"
            @click="toggleCaptive(true)"
          >
            <Clock :size="13" />
            <span>{{ t('network.captive_start_btn') }}</span>
          </button>
          <button
            v-else
            class="ui-btn danger btn-sm"
            :disabled="captiveBusy"
            @click="toggleCaptive(false)"
          >
            <span>{{ t('network.captive_stop_btn') }}</span>
          </button>
          <button class="ui-btn ghost btn-sm" @click="emit('open-pro', 'network')">
            <span>{{ t('simple.manage') }}</span>
            <ArrowRight :size="13" />
          </button>
        </div>
      </article>

      <!-- 2. Proxy Mode & AI Guard -->
      <article class="s-card">
        <div class="s-card-head">
          <Server :size="18" class="s-icon" />
          <h3>{{ t('simple.card_proxy') }}</h3>
        </div>
        <div class="mode-pills">
          <button
            type="button"
            class="mode-btn"
            :class="{ active: routingMode === 'rule' }"
            :disabled="switchingMode"
            @click="applyQuickMode('rule')"
          >
            {{ t('dashboard.mode_rule') }}
          </button>
          <button
            type="button"
            class="mode-btn"
            :class="{ active: routingMode === 'global' }"
            :disabled="switchingMode"
            @click="applyQuickMode('global')"
          >
            {{ t('dashboard.mode_global') }}
          </button>
          <button
            type="button"
            class="mode-btn"
            :class="{ active: routingMode === 'direct' }"
            :disabled="switchingMode"
            @click="applyQuickMode('direct')"
          >
            {{ t('dashboard.mode_direct') }}
          </button>
        </div>
        <div class="s-actions">
          <button class="ui-btn secondary btn-sm" @click="emit('open-pro', 'guard')">
            <ShieldCheck :size="13" />
            <span>{{ t('nav.guard') }}</span>
          </button>
          <button class="ui-btn ghost btn-sm" @click="emit('open-pro', 'nodes')">
            <span>{{ t('nav.nodes') }}</span>
            <ArrowRight :size="13" />
          </button>
        </div>
      </article>

      <!-- 3. Scan Wi-Fi QR -->
      <article class="s-card">
        <div class="s-card-head">
          <QrCode :size="18" class="s-icon" />
          <h3>{{ t('simple.card_wifi_qr') }}</h3>
        </div>
        <div class="s-qr-wrap">
          <img v-if="qrUrl" :src="qrUrl" :alt="apSsid" class="s-qr-img" />
          <div class="s-qr-info">
            <strong class="mono">{{ apSsid }}</strong>
            <span>{{ t('network.ap_scan_tip') }}</span>
          </div>
        </div>
      </article>

      <!-- 4. Tailscale Remote Home -->
      <article class="s-card">
        <div class="s-card-head">
          <Globe :size="18" class="s-icon" />
          <h3>{{ t('simple.card_remote') }}</h3>
        </div>
        <div class="s-meta">
          <div><span>Tailscale</span><strong class="mono">{{ tailscaleState }}</strong></div>
          <div v-if="tailscaleIp"><span>Tailnet IP</span><strong class="mono">{{ tailscaleIp }}</strong></div>
        </div>
        <div class="s-actions">
          <button class="ui-btn secondary btn-sm" @click="emit('open-pro', 'settings')">
            <span>{{ t('simple.open_tailscale') }}</span>
            <ArrowRight :size="13" />
          </button>
        </div>
      </article>
    </div>
  </div>
</template>

<style scoped>
.simple-home {
  max-width: 960px;
  margin: 0 auto;
  padding: 24px 16px 36px;
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.hero-card {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 20px;
  border-radius: var(--radius-lg);
  background: var(--bg-panel);
  border: 1px solid var(--border);
  flex-wrap: wrap;
}

.hero-card.ok {
  border-color: color-mix(in srgb, var(--ok) 40%, transparent);
}

.hero-card.warn {
  border-color: color-mix(in srgb, var(--warn) 45%, transparent);
}

.hero-card.err {
  border-color: color-mix(in srgb, var(--err) 45%, transparent);
}

.hero-orb {
  width: 56px;
  height: 56px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  background: var(--ok-soft);
  color: var(--ok);
}

.hero-card.warn .hero-orb {
  background: var(--warn-soft);
  color: var(--warn);
}

.hero-card.err .hero-orb {
  background: var(--err-soft);
  color: var(--err);
}

.hero-copy {
  flex: 1;
  min-width: 200px;
}

.hero-copy h1 {
  margin: 0;
  font-size: var(--fs-xl);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.hero-copy p {
  margin: 4px 0 0;
  font-size: var(--fs-sm);
  color: var(--text-3);
}

.simple-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}

.s-card {
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  padding: 18px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.s-card-head {
  display: flex;
  align-items: center;
  gap: 8px;
}

.s-card-head h3 {
  margin: 0;
  font-size: var(--fs-md);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.s-icon {
  color: var(--accent);
}

.s-meta {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  font-size: var(--fs-sm);
}

.s-meta > div {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.s-meta span {
  color: var(--text-3);
}

.s-meta strong {
  color: var(--text-1);
}

.mode-pills {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 6px;
}

.mode-btn {
  padding: 8px 6px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  color: var(--text-2);
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
  cursor: pointer;
}

.mode-btn.active {
  background: var(--accent-soft);
  border-color: color-mix(in srgb, var(--accent) 40%, transparent);
  color: var(--accent);
  font-weight: var(--fw-semibold);
}

.s-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
  margin-top: auto;
}

.s-qr-wrap {
  display: flex;
  align-items: center;
  gap: 14px;
}

.s-qr-img {
  width: 96px;
  height: 96px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  flex-shrink: 0;
}

.s-qr-info {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: var(--fs-xs);
  color: var(--text-3);
}

.s-qr-info strong {
  font-size: var(--fs-md);
  color: var(--text-1);
}

@media (max-width: 720px) {
  .simple-grid {
    grid-template-columns: 1fr;
  }
}
</style>
