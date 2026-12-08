<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { apiFetch } from '../utils/apiClient'
import { buildQRSvgDataUrl } from '../utils/qrSvg'
import { t } from '../composables/useSettings'
import {
  Wifi,
  Globe,
  RefreshCw,
  ShieldCheck,
  ShieldAlert,
  Radio,
  QrCode,
  Network,
  Lock,
  Unlock,
  CheckCircle2,
  AlertTriangle,
  Clock
} from 'lucide-vue-next'

type NetTab = 'wan' | 'wisp' | 'ap' | 'lan'
const activeTab = ref<NetTab>('wan')

interface NetInterface {
  name: string
  mac: string
  ipv4?: string[]
  ipv6?: string[]
  state: string
  role: string
  mtu: number
}

interface NetworkOverview {
  capabilities: {
    initSystem: string
    isOpenWrt: boolean
    hasWifi: boolean
    wifiInterfaces: string[]
    canManageWan: boolean
    canManageAp: boolean
    deviceRole: string
    networkBackend: string
  }
  wan: {
    protocol: string
    interface: string
    ip: string
    netmask: string
    gateway: string
    dns: string[]
    pppoeUser?: string
    connected: boolean
  }
  lan: {
    interface: string
    ip: string
    netmask: string
    dhcpEnabled: boolean
    dhcpStart: number
    dhcpLimit: number
  }
  interfaces: NetInterface[]
  defaultRouteIface: string
  defaultGateway: string
}

interface WifiScanItem {
  ssid: string
  bssid: string
  signal: number
  dbm: number
  security: string
  channel: number
  band: string
  connected: boolean
}

interface WifiStatus {
  available: boolean
  uplinkConnected: boolean
  uplinkSsid: string
  uplinkSignal: number
  uplinkIp: string
  ap: {
    enabled: boolean
    ssid: string
    password: string
    band: string
    encryption: string
    hidden: boolean
    qrPayload: string
  }
  captiveBypass: {
    active: boolean
    remainingSec: number
    durationSec?: number
    expiresAt?: string
  }
}

const loading = ref(true)
const overview = ref<NetworkOverview | null>(null)
const wifiStatus = ref<WifiStatus | null>(null)
const scanList = ref<WifiScanItem[]>([])
const scanning = ref(false)
const saving = ref(false)
const bypassBusy = ref(false)
const toast = ref<{ type: 'ok' | 'err'; msg: string } | null>(null)
let toastTimer: any = null
let countdownTimer: any = null

// Forms
const wanForm = ref({
  protocol: 'dhcp',
  ip: '',
  netmask: '255.255.255.0',
  gateway: '',
  dnsText: '',
  pppoeUser: '',
  pppoePass: ''
})

const lanForm = ref({
  ip: '192.168.8.1',
  netmask: '255.255.255.0',
  dhcpEnabled: true,
  dhcpStart: 100,
  dhcpLimit: 150
})

const apForm = ref({
  enabled: true,
  ssid: 'daeX-Go-5G',
  password: '',
  band: 'dual',
  encryption: 'psk2',
  hidden: false
})

const selectedSsid = ref('')
const selectedSecurity = ref('WPA2')
const wispPassword = ref('')
const connectingWisp = ref(false)

function notify(type: 'ok' | 'err', msg: string) {
  if (toastTimer) clearTimeout(toastTimer)
  toast.value = { type, msg }
  toastTimer = setTimeout(() => {
    toast.value = null
  }, 4500)
}

const apQrUrl = computed(() => {
  const payload = wifiStatus.value?.ap?.qrPayload
  if (!payload) return ''
  try {
    return buildQRSvgDataUrl(payload)
  } catch {
    return ''
  }
})

async function loadAll() {
  loading.value = true
  try {
    const [netRes, wifiRes] = await Promise.all([
      apiFetch('/api/os/network'),
      apiFetch('/api/os/wifi/status')
    ])
    if (netRes.ok) {
      const d = await netRes.json()
      overview.value = d.network
      if (d.network?.wan) {
        wanForm.value.protocol = d.network.wan.protocol || 'dhcp'
        wanForm.value.ip = d.network.wan.ip || ''
        wanForm.value.netmask = d.network.wan.netmask || '255.255.255.0'
        wanForm.value.gateway = d.network.wan.gateway || ''
        wanForm.value.dnsText = (d.network.wan.dns || []).join(', ')
        wanForm.value.pppoeUser = d.network.wan.pppoeUser || ''
      }
      if (d.network?.lan) {
        lanForm.value.ip = d.network.lan.ip || '192.168.8.1'
        lanForm.value.netmask = d.network.lan.netmask || '255.255.255.0'
        lanForm.value.dhcpEnabled = Boolean(d.network.lan.dhcpEnabled)
        lanForm.value.dhcpStart = d.network.lan.dhcpStart || 100
        lanForm.value.dhcpLimit = d.network.lan.dhcpLimit || 150
      }
    }
    if (wifiRes.ok) {
      const w = await wifiRes.json()
      wifiStatus.value = w.wifi
      if (w.wifi?.ap) {
        apForm.value.enabled = Boolean(w.wifi.ap.enabled)
        apForm.value.ssid = w.wifi.ap.ssid || 'daeX-Go-5G'
        apForm.value.password = w.wifi.ap.password || ''
        apForm.value.band = w.wifi.ap.band || 'dual'
        apForm.value.encryption = w.wifi.ap.encryption || 'psk2'
        apForm.value.hidden = Boolean(w.wifi.ap.hidden)
      }
    }
  } catch (e: any) {
    notify('err', e?.message || 'Failed to load network info')
  } finally {
    loading.value = false
  }
}

async function scanWifi() {
  scanning.value = true
  try {
    const res = await apiFetch('/api/os/wifi/scan')
    if (res.ok) {
      const d = await res.json()
      scanList.value = d.networks || []
    }
  } catch (e: any) {
    notify('err', e?.message || 'Scan failed')
  } finally {
    scanning.value = false
  }
}

function pickWifi(item: WifiScanItem) {
  selectedSsid.value = item.ssid
  selectedSecurity.value = item.security
  wispPassword.value = ''
}

async function connectWisp() {
  if (!selectedSsid.value.trim()) return
  connectingWisp.value = true
  try {
    const res = await apiFetch('/api/os/wifi/connect', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        ssid: selectedSsid.value.trim(),
        password: wispPassword.value,
        security: selectedSecurity.value
      })
    })
    const d = await res.json()
    if (res.ok && d.ok) {
      notify('ok', d.message)
      await loadAll()
    } else {
      notify('err', d.error || 'Connect failed')
    }
  } catch (e: any) {
    notify('err', e?.message || 'Connect failed')
  } finally {
    connectingWisp.value = false
  }
}

async function saveWan() {
  saving.value = true
  try {
    const dns = wanForm.value.dnsText
      .split(/[\s,]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    const res = await apiFetch('/api/os/network/wan', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        protocol: wanForm.value.protocol,
        ip: wanForm.value.ip,
        netmask: wanForm.value.netmask,
        gateway: wanForm.value.gateway,
        dns,
        pppoeUser: wanForm.value.pppoeUser,
        pppoePass: wanForm.value.pppoePass
      })
    })
    const d = await res.json()
    if (res.ok && d.ok) {
      notify('ok', d.message)
      if (d.network) overview.value = d.network
    } else {
      notify('err', d.error || 'Save WAN failed')
    }
  } catch (e: any) {
    notify('err', e?.message || 'Save WAN failed')
  } finally {
    saving.value = false
  }
}

async function saveLan() {
  saving.value = true
  try {
    const res = await apiFetch('/api/os/network/lan', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(lanForm.value)
    })
    const d = await res.json()
    if (res.ok && d.ok) {
      notify('ok', d.message)
      if (d.network) overview.value = d.network
    } else {
      notify('err', d.error || 'Save LAN failed')
    }
  } catch (e: any) {
    notify('err', e?.message || 'Save LAN failed')
  } finally {
    saving.value = false
  }
}

async function saveAP() {
  saving.value = true
  try {
    const res = await apiFetch('/api/os/wifi/ap', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(apForm.value)
    })
    const d = await res.json()
    if (res.ok && d.ok) {
      notify('ok', d.message)
      if (wifiStatus.value && d.ap) {
        wifiStatus.value.ap = d.ap
      }
    } else {
      notify('err', d.error || 'Save AP failed')
    }
  } catch (e: any) {
    notify('err', e?.message || 'Save AP failed')
  } finally {
    saving.value = false
  }
}

async function toggleCaptiveBypass(enable: boolean) {
  bypassBusy.value = true
  try {
    const res = await apiFetch('/api/os/wifi/captive-bypass', {
      method: enable ? 'POST' : 'DELETE',
      headers: { 'Content-Type': 'application/json' },
      body: enable ? JSON.stringify({ durationSec: 180 }) : undefined
    })
    const d = await res.json()
    if (res.ok && d.ok) {
      notify('ok', d.message)
      if (wifiStatus.value && d.captiveBypass) {
        wifiStatus.value.captiveBypass = d.captiveBypass
      }
    } else {
      notify('err', d.error || 'Captive bypass action failed')
    }
  } catch (e: any) {
    notify('err', e?.message || 'Captive bypass failed')
  } finally {
    bypassBusy.value = false
  }
}

onMounted(() => {
  loadAll()
  countdownTimer = setInterval(() => {
    if (wifiStatus.value?.captiveBypass?.active) {
      if (wifiStatus.value.captiveBypass.remainingSec > 0) {
        wifiStatus.value.captiveBypass.remainingSec--
      } else {
        loadAll()
      }
    }
  }, 1000)
})

onUnmounted(() => {
  if (countdownTimer) clearInterval(countdownTimer)
  if (toastTimer) clearTimeout(toastTimer)
})
</script>

<template>
  <div class="net-page">
    <header class="view-header net-header">
      <div class="net-title-wrap">
        <component :is="overview?.capabilities?.hasWifi ? Wifi : Globe" :size="20" class="net-head-icon" />
        <div>
          <h2>{{ t('network.title') }}</h2>
          <p class="net-sub">{{ t('network.subtitle') }}</p>
        </div>
      </div>
      <div class="net-head-right">
        <span
          v-if="overview?.capabilities"
          class="cap-badge"
          :class="overview.capabilities.hasWifi ? 'cap-router' : 'cap-gw'"
        >
          {{ overview.capabilities.hasWifi ? t('network.role_router') : t('network.role_gateway') }}
        </span>
        <button class="ui-btn secondary btn-sm" :disabled="loading" @click="loadAll">
          <RefreshCw :size="13" :class="{ spin: loading }" />
          <span>{{ t('common.refresh') }}</span>
        </button>
      </div>
    </header>

    <div v-if="toast" class="net-toast" :class="toast.type">
      <component :is="toast.type === 'ok' ? CheckCircle2 : AlertTriangle" :size="15" />
      <span>{{ toast.msg }}</span>
    </div>

    <!-- Sub-tabs -->
    <div class="net-tabs view-tabs" role="tablist">
      <button type="button" class="net-tab" :class="{ active: activeTab === 'wan' }" @click="activeTab = 'wan'">
        <Globe :size="14" />
        <span>{{ t('network.tab_wan') }}</span>
      </button>
      <button type="button" class="net-tab" :class="{ active: activeTab === 'wisp' }" @click="activeTab = 'wisp'">
        <Wifi :size="14" />
        <span>{{ t('network.tab_wisp') }}</span>
      </button>
      <button type="button" class="net-tab" :class="{ active: activeTab === 'ap' }" @click="activeTab = 'ap'">
        <QrCode :size="14" />
        <span>{{ t('network.tab_ap') }}</span>
      </button>
      <button type="button" class="net-tab" :class="{ active: activeTab === 'lan' }" @click="activeTab = 'lan'">
        <Network :size="14" />
        <span>{{ t('network.tab_lan') }}</span>
      </button>
    </div>

    <!-- 1. WAN & Interfaces -->
    <section v-if="activeTab === 'wan'" class="net-section">
      <div class="net-cards-grid">
        <div class="net-card">
          <div class="card-head">
            <h3>{{ t('network.wan_status_title') }}</h3>
            <span class="pill" :class="overview?.wan?.connected ? 'ok' : 'warn'">
              {{ overview?.wan?.connected ? t('network.connected') : t('network.disconnected') }}
            </span>
          </div>
          <div class="kv-grid">
            <div class="kv-item">
              <span class="kv-lbl">{{ t('network.iface') }}</span>
              <span class="kv-val mono">{{ overview?.wan?.interface || '-' }}</span>
            </div>
            <div class="kv-item">
              <span class="kv-lbl">{{ t('network.ip_addr') }}</span>
              <span class="kv-val mono">{{ overview?.wan?.ip || '-' }}</span>
            </div>
            <div class="kv-item">
              <span class="kv-lbl">{{ t('network.gateway') }}</span>
              <span class="kv-val mono">{{ overview?.wan?.gateway || '-' }}</span>
            </div>
            <div class="kv-item">
              <span class="kv-lbl">DNS</span>
              <span class="kv-val mono">{{ (overview?.wan?.dns || []).join(', ') || '-' }}</span>
            </div>
          </div>
        </div>

        <div class="net-card">
          <div class="card-head">
            <h3>{{ t('network.wan_config_title') }}</h3>
            <span v-if="!overview?.capabilities?.canManageWan" class="pill neutral">{{ t('network.readonly_mode') }}</span>
          </div>
          <div class="form-grid">
            <label class="field">
              <span>{{ t('network.wan_proto') }}</span>
              <select v-model="wanForm.protocol" class="ui-input" :disabled="!overview?.capabilities?.canManageWan">
                <option value="dhcp">DHCP ({{ t('network.proto_dhcp') }})</option>
                <option value="pppoe">PPPoE ({{ t('network.proto_pppoe') }})</option>
                <option value="static">{{ t('network.proto_static') }}</option>
              </select>
            </label>
            <template v-if="wanForm.protocol === 'pppoe'">
              <label class="field">
                <span>{{ t('network.pppoe_user') }}</span>
                <input v-model="wanForm.pppoeUser" class="ui-input" :disabled="!overview?.capabilities?.canManageWan" />
              </label>
              <label class="field">
                <span>{{ t('network.pppoe_pass') }}</span>
                <input v-model="wanForm.pppoePass" type="password" class="ui-input" :disabled="!overview?.capabilities?.canManageWan" />
              </label>
            </template>
            <template v-if="wanForm.protocol === 'static'">
              <label class="field">
                <span>{{ t('network.ip_addr') }}</span>
                <input v-model="wanForm.ip" class="ui-input mono" :disabled="!overview?.capabilities?.canManageWan" />
              </label>
              <label class="field">
                <span>{{ t('network.gateway') }}</span>
                <input v-model="wanForm.gateway" class="ui-input mono" :disabled="!overview?.capabilities?.canManageWan" />
              </label>
              <label class="field">
                <span>DNS</span>
                <input v-model="wanForm.dnsText" class="ui-input mono" placeholder="223.5.5.5, 1.1.1.1" :disabled="!overview?.capabilities?.canManageWan" />
              </label>
            </template>
          </div>
          <div class="card-foot">
            <span v-if="!overview?.capabilities?.canManageWan" class="hint-text">{{ t('network.wan_readonly_hint') }}</span>
            <button
              class="ui-btn primary btn-sm"
              :disabled="saving || !overview?.capabilities?.canManageWan"
              @click="saveWan"
            >
              {{ t('common.save') }}
            </button>
          </div>
        </div>
      </div>

      <!-- Live Linux Interfaces Table -->
      <div class="net-card">
        <div class="card-head">
          <h3>{{ t('network.interfaces_title') }}</h3>
          <span class="mono hint-text">{{ overview?.interfaces?.length || 0 }}</span>
        </div>
        <div class="table-wrap">
          <table class="net-table">
            <thead>
              <tr>
                <th>{{ t('network.iface') }}</th>
                <th>{{ t('network.role') }}</th>
                <th>{{ t('network.state') }}</th>
                <th>IPv4</th>
                <th>MAC</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="it in overview?.interfaces || []" :key="it.name">
                <td class="mono bold">{{ it.name }}</td>
                <td><span class="pill neutral">{{ it.role }}</span></td>
                <td>
                  <span class="pill" :class="it.state === 'up' ? 'ok' : 'neutral'">{{ it.state }}</span>
                </td>
                <td class="mono">{{ (it.ipv4 || []).join(', ') || '-' }}</td>
                <td class="mono">{{ it.mac || '-' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- 2. Hotel Wi-Fi WISP & Captive Portal Bypass -->
    <section v-else-if="activeTab === 'wisp'" class="net-section">
      <!-- Captive Portal 3-Min Bypass Card (Works on ALL hosts) -->
      <div class="net-card captive-card" :class="{ active: wifiStatus?.captiveBypass?.active }">
        <div class="captive-left">
          <div class="captive-head">
            <component :is="wifiStatus?.captiveBypass?.active ? ShieldAlert : ShieldCheck" :size="18" class="captive-icon" />
            <h3>{{ t('network.captive_title') }}</h3>
            <span v-if="wifiStatus?.captiveBypass?.active" class="pill warn mono">
              <Clock :size="12" /> {{ wifiStatus.captiveBypass.remainingSec }}s
            </span>
          </div>
          <p class="hint-text">{{ t('network.captive_desc') }}</p>
        </div>
        <div class="captive-actions">
          <button
            v-if="!wifiStatus?.captiveBypass?.active"
            class="ui-btn primary btn-sm"
            :disabled="bypassBusy"
            @click="toggleCaptiveBypass(true)"
          >
            {{ t('network.captive_start_btn') }}
          </button>
          <button
            v-else
            class="ui-btn danger btn-sm"
            :disabled="bypassBusy"
            @click="toggleCaptiveBypass(false)"
          >
            {{ t('network.captive_stop_btn') }}
          </button>
        </div>
      </div>

      <!-- Wi-Fi Scan & Relay -->
      <div class="net-card">
        <div class="card-head">
          <div>
            <h3>{{ t('network.wisp_title') }}</h3>
            <p class="hint-text">{{ t('network.wisp_desc') }}</p>
          </div>
          <button
            class="ui-btn secondary btn-sm"
            :disabled="scanning || !wifiStatus?.available"
            @click="scanWifi"
          >
            <RefreshCw :size="13" :class="{ spin: scanning }" />
            <span>{{ scanning ? t('network.scanning') : t('network.scan_btn') }}</span>
          </button>
        </div>

        <div v-if="!wifiStatus?.available" class="empty-hw-box">
          <Radio :size="20" />
          <div>
            <strong>{{ t('network.no_wifi_title') }}</strong>
            <p>{{ t('network.no_wifi_desc') }}</p>
          </div>
        </div>

        <template v-else>
          <div v-if="selectedSsid" class="wisp-connect-box">
            <div class="wisp-selected">
              <Wifi :size="15" />
              <strong>{{ selectedSsid }}</strong>
              <span class="pill neutral">{{ selectedSecurity }}</span>
            </div>
            <div class="wisp-pwd-row">
              <input
                v-if="selectedSecurity !== 'Open'"
                v-model="wispPassword"
                type="password"
                class="ui-input"
                :placeholder="t('network.wifi_pwd_ph')"
              />
              <button class="ui-btn primary btn-sm" :disabled="connectingWisp" @click="connectWisp">
                {{ connectingWisp ? t('network.connecting') : t('network.connect_btn') }}
              </button>
            </div>
          </div>

          <div v-if="scanList.length > 0" class="wifi-list">
            <button
              v-for="item in scanList"
              :key="item.ssid + item.band"
              type="button"
              class="wifi-row"
              :class="{ selected: selectedSsid === item.ssid }"
              @click="pickWifi(item)"
            >
              <div class="wifi-row-main">
                <Wifi :size="15" />
                <span class="wifi-ssid">{{ item.ssid }}</span>
                <span class="pill neutral mono">{{ item.band }}</span>
                <span v-if="item.connected" class="pill ok">{{ t('network.connected') }}</span>
              </div>
              <div class="wifi-row-meta">
                <component :is="item.security === 'Open' ? Unlock : Lock" :size="13" />
                <span class="mono">{{ item.signal }}%</span>
              </div>
            </button>
          </div>
        </template>
      </div>
    </section>

    <!-- 3. Local AP Hotspot + QR Code -->
    <section v-else-if="activeTab === 'ap'" class="net-section">
      <div class="net-cards-grid">
        <div class="net-card">
          <div class="card-head">
            <h3>{{ t('network.ap_config_title') }}</h3>
            <span class="pill" :class="wifiStatus?.available ? 'ok' : 'neutral'">
              {{ wifiStatus?.available ? t('network.ap_hw_ready') : t('network.ap_qr_only') }}
            </span>
          </div>
          <div class="form-grid">
            <label class="field">
              <span>{{ t('network.ap_ssid') }}</span>
              <input v-model="apForm.ssid" class="ui-input" maxlength="32" />
            </label>
            <label class="field">
              <span>{{ t('network.ap_password') }}</span>
              <input v-model="apForm.password" class="ui-input mono" :placeholder="t('network.ap_pwd_ph')" />
            </label>
            <label class="field">
              <span>{{ t('network.ap_band') }}</span>
              <select v-model="apForm.band" class="ui-input">
                <option value="dual">2.4G + 5G Dual</option>
                <option value="5g">5G Only</option>
                <option value="2.4g">2.4G Only</option>
              </select>
            </label>
          </div>
          <div class="card-foot">
            <span class="hint-text">{{ t('network.ap_qr_hint') }}</span>
            <button class="ui-btn primary btn-sm" :disabled="saving" @click="saveAP">
              {{ t('common.save') }}
            </button>
          </div>
        </div>

        <div class="net-card qr-card">
          <div class="card-head">
            <h3>{{ t('network.ap_qr_title') }}</h3>
          </div>
          <div class="qr-box">
            <img v-if="apQrUrl" :src="apQrUrl" :alt="apForm.ssid" class="qr-img" />
            <div class="qr-caption">
              <strong class="mono">{{ wifiStatus?.ap?.ssid || apForm.ssid }}</strong>
              <span class="hint-text">{{ t('network.ap_scan_tip') }}</span>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- 4. LAN & DHCP -->
    <section v-else class="net-section">
      <div class="net-card">
        <div class="card-head">
          <h3>{{ t('network.lan_title') }}</h3>
          <span v-if="!overview?.capabilities?.isOpenWrt" class="pill neutral">{{ t('network.readonly_mode') }}</span>
        </div>
        <div class="form-grid">
          <label class="field">
            <span>{{ t('network.lan_ip') }}</span>
            <input v-model="lanForm.ip" class="ui-input mono" :disabled="!overview?.capabilities?.isOpenWrt" />
          </label>
          <label class="field">
            <span>{{ t('network.lan_mask') }}</span>
            <input v-model="lanForm.netmask" class="ui-input mono" :disabled="!overview?.capabilities?.isOpenWrt" />
          </label>
          <label class="field">
            <span>{{ t('network.lan_dhcp_start') }}</span>
            <input v-model.number="lanForm.dhcpStart" type="number" class="ui-input mono" :disabled="!overview?.capabilities?.isOpenWrt" />
          </label>
          <label class="field">
            <span>{{ t('network.lan_dhcp_limit') }}</span>
            <input v-model.number="lanForm.dhcpLimit" type="number" class="ui-input mono" :disabled="!overview?.capabilities?.isOpenWrt" />
          </label>
        </div>
        <div class="card-foot">
          <span v-if="!overview?.capabilities?.isOpenWrt" class="hint-text">{{ t('network.lan_readonly_hint') }}</span>
          <button
            class="ui-btn primary btn-sm"
            :disabled="saving || !overview?.capabilities?.isOpenWrt"
            @click="saveLan"
          >
            {{ t('common.save') }}
          </button>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.net-page {
  width: 100%;
  max-width: 1200px;
  min-width: 0;
  box-sizing: border-box;
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 16px;
  margin: 0 auto;
}

.net-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
}

.net-title-wrap {
  display: flex;
  align-items: center;
  gap: 12px;
}

.net-head-icon {
  color: var(--accent);
}

.net-title-wrap h2 {
  margin: 0;
  font-size: var(--fs-xl);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.net-sub {
  margin: 2px 0 0;
  font-size: var(--fs-sm);
  color: var(--text-3);
}

.net-head-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.cap-badge {
  padding: 4px 10px;
  border-radius: 999px;
  font-size: var(--fs-xs);
  font-weight: var(--fw-semibold);
}

.cap-router {
  background: var(--ok-soft);
  color: var(--ok);
}

.cap-gw {
  background: var(--accent-soft);
  color: var(--accent);
}

.net-toast {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  border-radius: var(--radius-md);
  font-size: var(--fs-sm);
  font-weight: var(--fw-medium);
}

.net-toast.ok {
  background: var(--ok-soft);
  color: var(--ok);
}

.net-toast.err {
  background: var(--err-soft);
  color: var(--err);
}

.net-tabs {
  display: flex;
  align-items: center;
  gap: 6px;
  border-bottom: 1px solid var(--border);
  padding-bottom: 10px;
  overflow-x: auto;
}

.net-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-panel);
  color: var(--text-2);
  font-size: var(--fs-sm);
  font-weight: var(--fw-medium);
  white-space: nowrap;
  cursor: pointer;
}

.net-tab.active {
  background: var(--accent-soft);
  border-color: color-mix(in srgb, var(--accent) 35%, transparent);
  color: var(--accent);
  font-weight: var(--fw-semibold);
}

.net-section {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}

.net-cards-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
  min-width: 0;
}

.net-card {
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
  max-width: 100%;
  overflow: hidden;
}

.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.card-head h3 {
  margin: 0;
  font-size: var(--fs-md);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.kv-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.kv-item {
  background: var(--bg-inset);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.kv-lbl {
  font-size: var(--fs-xs);
  color: var(--text-3);
}

.kv-val {
  font-size: var(--fs-sm);
  color: var(--text-1);
  font-weight: var(--fw-semibold);
  word-break: break-all;
}

.form-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: var(--fs-xs);
  color: var(--text-2);
}

.card-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding-top: 8px;
  border-top: 1px solid var(--border);
}

.hint-text {
  margin: 0;
  font-size: var(--fs-xs);
  color: var(--text-3);
}

.pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: 999px;
  font-size: var(--fs-xs);
  font-weight: var(--fw-semibold);
}

.pill.ok {
  background: var(--ok-soft);
  color: var(--ok);
}

.pill.warn {
  background: var(--warn-soft);
  color: var(--warn);
}

.pill.neutral {
  background: var(--bg-inset);
  color: var(--text-2);
}

.table-wrap {
  width: 100%;
  overflow-x: auto;
}

.net-table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--fs-sm);
}

.net-table th,
.net-table td {
  text-align: left;
  padding: 9px 10px;
  border-bottom: 1px solid var(--border);
  white-space: nowrap;
}

.net-table th {
  font-size: var(--fs-xs);
  color: var(--text-3);
  font-weight: var(--fw-semibold);
}

.bold {
  font-weight: var(--fw-semibold);
}

.captive-card {
  flex-direction: row;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 14px;
}

.captive-card.active {
  border-color: color-mix(in srgb, var(--warn) 45%, transparent);
  background: color-mix(in srgb, var(--warn-soft) 45%, var(--bg-panel));
}

.captive-left {
  display: flex;
  flex-direction: column;
  gap: 4px;
  flex: 1;
  min-width: 220px;
}

.captive-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.captive-head h3 {
  margin: 0;
  font-size: var(--fs-md);
  color: var(--text-1);
}

.captive-icon {
  color: var(--accent);
}

.captive-card.active .captive-icon {
  color: var(--warn);
}

.empty-hw-box {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 14px;
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  border: 1px dashed var(--border);
  color: var(--text-2);
}

.empty-hw-box p {
  margin: 4px 0 0;
  font-size: var(--fs-xs);
  color: var(--text-3);
}

.wisp-connect-box {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  border: 1px solid var(--border);
}

.wisp-selected {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--text-1);
}

.wisp-pwd-row {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}

.wifi-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wifi-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 12px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  color: var(--text-1);
  cursor: pointer;
}

.wifi-row.selected {
  border-color: var(--accent);
  background: var(--accent-soft);
}

.wifi-row-main,
.wifi-row-meta {
  display: flex;
  align-items: center;
  gap: 8px;
}

.wifi-ssid {
  font-weight: var(--fw-medium);
}

.qr-card {
  align-items: center;
}

.qr-box {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  padding: 8px;
}

.qr-img {
  width: 176px;
  height: 176px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
}

.qr-caption {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 3px;
}

@media (max-width: 768px) {
  .net-page {
    padding: 12px;
  }
  .net-cards-grid,
  .form-grid,
  .kv-grid {
    grid-template-columns: 1fr;
  }
}
</style>
