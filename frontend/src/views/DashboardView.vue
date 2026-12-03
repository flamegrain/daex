<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import {
  Activity,
  ArrowUpRight,
  ArrowDownRight,
  Server,
  Globe2,
  CheckCircle2,
  Cpu,
  Clock,
  Layers,
  Zap,
  RefreshCw,
  Gauge,
  PlayCircle,
  Wand2,
  Sparkles,
  ArrowRight,
  AlertTriangle,
  ShieldCheck,
  Plus,
  X
} from 'lucide-vue-next'
import TrafficSpeedChart from '../components/TrafficSpeedChart.vue'
import { t } from '../composables/useSettings'
import { useVisibilityPolling } from '../composables/useVisibilityPolling'
import { toast, askConfirm } from '../composables/useToast'

const emit = defineEmits<{
  (e: 'navigate-tab', tab: string): void
}>()

interface NodeItem {
  key: string
  protocol: string
  name: string
  address: string
  port: string
  country: string
  flag: string
  active: boolean
  latency: number
}

interface TrafficPoint {
  timestamp: number
  uploadBps: number
  downloadBps: number
}

interface ConnectivityItem {
  id: string
  name: string
  category: string
  url: string
  expectedOut: string
  custom?: boolean
  matchedGroup?: string
  diagnosis?: string
  status: 'ok' | 'error' | 'pending'
  latency: number
  httpCode: number
  message: string
  lastTested?: string
}

interface EgressIPInfo {
  ip: string
  country: string
  flag: string
  source: string
  latency: number
  error?: string
}

interface EgressCheckData {
  proxy: EgressIPInfo
  direct: EgressIPInfo
  checkedAt: string
}

const dashboardData = ref<any>(null)
const loading = ref(true)

const connectivityList = ref<ConnectivityItem[]>([])

const readyNodesCount = computed(() => {
  const list: NodeItem[] = dashboardData.value?.nodes || []
  return list.filter(n => n.latency > 0).length
})

const activeNodesCount = computed(() => {
  const list: NodeItem[] = dashboardData.value?.nodes || []
  return list.filter(n => n.active && n.latency > 0).length
})

const testingTargets = ref<Record<string, boolean>>({})
const testingAll = ref(false)
const emergencyDirectBusy = ref(false)
const emergencyDirectMsg = ref('')

async function triggerEmergencyDirect() {
  if (!(await askConfirm(t('dashboard.emergency_confirm_msg'), t('dashboard.emergency_confirm_title')))) {
    return
  }
  emergencyDirectBusy.value = true
  emergencyDirectMsg.value = ''
  try {
    const res = await fetch('/api/config/emergency-direct', { method: 'POST' })
    const data = await res.json()
    if (res.ok && data.ok) {
      emergencyDirectMsg.value = data.message || t('dashboard.emergency_done')
      toast.success(emergencyDirectMsg.value)
      await fetchDashboard()
    } else {
      toast.error(data.error || t('dashboard.emergency_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    emergencyDirectBusy.value = false
  }
}

const isMock = computed(() => {
  if (dashboardData.value?.isMock !== undefined) {
    return Boolean(dashboardData.value.isMock)
  }
  if (dashboardData.value?.dae?.isMock !== undefined) {
    return Boolean(dashboardData.value.dae.isMock)
  }
  const cfg = dashboardData.value?.dae?.config || ''
  return cfg.toLowerCase().includes('mock')
})

function formatBps(bytesPerSec: number) {
  if (!bytesPerSec || bytesPerSec <= 0) return '0 B/s'
  const k = 1024
  const sizes = ['B/s', 'KB/s', 'MB/s', 'GB/s']
  const i = Math.floor(Math.log(bytesPerSec) / Math.log(k))
  return parseFloat((bytesPerSec / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i]
}

function formatBytes(bytes: number) {
  if (!bytes || bytes <= 0) return '0 B'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + ' ' + sizes[i]
}

async function fetchDashboard(signal?: AbortSignal) {
  try {
    const res = await fetch('/api/dashboard', { signal })
    if (res.ok) {
      dashboardData.value = await res.json()
    }
  } catch (e: any) {
    if (e?.name !== 'AbortError') {
      console.error('Fetch dashboard error:', e)
    }
  } finally {
    loading.value = false
  }
}

async function fetchConnectivity() {
  try {
    const res = await fetch('/api/diagnostics/connectivity')
    if (res.ok) {
      const data = await res.json()
      if (data.targets && data.targets.length > 0) {
        connectivityList.value = data.targets
      }
    }
  } catch (e) {
    console.error('Fetch connectivity error:', e)
  }
}

async function testTarget(targetId: string) {
  testingTargets.value[targetId] = true
  try {
    const res = await fetch('/api/diagnostics/connectivity', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ target: targetId })
    })
    if (res.ok) {
      const data = await res.json()
      if (data.results && data.results.length > 0) {
        const item = data.results[0]
        const idx = connectivityList.value.findIndex(t => t.id === item.id)
        if (idx >= 0) {
          connectivityList.value[idx] = item
        }
      }
    }
  } catch (e) {
    console.error('Test target error:', e)
  } finally {
    testingTargets.value[targetId] = false
  }
}

async function testAllTargets() {
  testingAll.value = true
  connectivityList.value.forEach(t => {
    testingTargets.value[t.id] = true
  })
  try {
    const res = await fetch('/api/diagnostics/connectivity', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ target: 'all' })
    })
    if (res.ok) {
      const data = await res.json()
      if (data.results && data.results.length > 0) {
        connectivityList.value = data.results
      }
    }
  } catch (e) {
    console.error('Test all targets error:', e)
  } finally {
    testingAll.value = false
    connectivityList.value.forEach(t => {
      testingTargets.value[t.id] = false
    })
  }
}

function getTargetName(item: ConnectivityItem) {
  const key = `dashboard.target_${item.id}`
  const val = t(key)
  if (val !== key) return val
  return item.name.replace('访问检测', '').replace('Access Test', '').trim()
}

const showAddTargetForm = ref(false)
const newTargetName = ref('')
const newTargetUrl = ref('')
const addingTarget = ref(false)
const egressData = ref<EgressCheckData | null>(null)
const checkingEgress = ref(false)

async function checkEgressIP() {
  checkingEgress.value = true
  try {
    const res = await fetch('/api/diagnostics/egress')
    if (res.ok) {
      egressData.value = await res.json()
    }
  } catch (e) {
    console.error('Check egress IP error:', e)
  } finally {
    checkingEgress.value = false
  }
}

async function addCustomTarget() {
  if (!newTargetName.value.trim() || !newTargetUrl.value.trim()) return
  addingTarget.value = true
  try {
    const res = await fetch('/api/diagnostics/connectivity/targets', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        name: newTargetName.value.trim(),
        url: newTargetUrl.value.trim()
      })
    })
    const data = await res.json()
    if (res.ok && data.ok && data.target) {
      connectivityList.value.push(data.target)
      newTargetName.value = ''
      newTargetUrl.value = ''
      showAddTargetForm.value = false
      toast.success(t('dashboard.add_target_added', { name: data.target.name }))
    } else {
      toast.error(data.error || t('dashboard.add_target_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  } finally {
    addingTarget.value = false
  }
}

async function deleteCustomTarget(id: string) {
  try {
    const res = await fetch(`/api/diagnostics/connectivity/targets/${encodeURIComponent(id)}`, {
      method: 'DELETE'
    })
    if (res.ok) {
      connectivityList.value = connectivityList.value.filter(item => item.id !== id)
      toast.success(t('dashboard.del_target_done'))
    }
  } catch (e) {
    console.error('Delete target error:', e)
  }
}

useVisibilityPolling(
  async (signal) => {
    await fetchDashboard(signal)
  },
  { intervalMs: 3000, immediate: true }
)

onMounted(() => {
  fetchConnectivity()
  checkEgressIP()
})
</script>

<template>
  <div class="home-dashboard">
    <!-- Header Summary -->
    <header class="dash-header">
      <div>
        <h2 class="title">{{ t('dashboard.title') }}</h2>
        <p class="subtitle">{{ t('dashboard.subtitle') }}</p>
      </div>
      <button class="refresh-pill" @click="() => fetchDashboard()">
        <RefreshCw :size="13" />
        <span>{{ t('dashboard.refresh') }}</span>
      </button>
    </header>

    <!-- Cold-Start Warning Banner (when 0 reachable nodes) -->
    <div v-if="!loading && dashboardData && readyNodesCount === 0" class="cold-start-banner">
      <div class="cold-start-left">
        <AlertTriangle :size="20" class="cold-icon" />
        <div>
          <h4>{{ t('dashboard.cold_title') }}</h4>
          <p>{{ t('dashboard.cold_desc') }}</p>
          <p v-if="emergencyDirectMsg" class="emergency-ok">{{ emergencyDirectMsg }}</p>
        </div>
      </div>
      <div class="cold-start-actions">
        <button class="btn-cs-primary" @click="emit('navigate-tab', 'quick-setup')">
          <Wand2 :size="14" />
          <span>{{ t('dashboard.cold_goto_quick') }}</span>
        </button>
        <button class="btn-cs-safe" :disabled="emergencyDirectBusy" @click="triggerEmergencyDirect">
          <ShieldCheck :size="14" />
          <span>{{ emergencyDirectBusy ? t('dashboard.cold_switching') : t('dashboard.cold_emergency_btn') }}</span>
        </button>
      </div>
    </div>

    <!-- Top Key Metrics Cards -->
    <section class="metrics-grid">
      <!-- 1. Download Speed -->
      <div class="metric-card">
        <div class="metric-top">
          <span class="m-label">{{ t('dashboard.down_rate') }}</span>
          <div class="icon-circle down">
            <ArrowDownRight :size="16" />
          </div>
        </div>
        <div class="metric-value">
          {{ formatBps(dashboardData?.current?.downloadBps) }}
        </div>
        <div class="metric-sub">
          {{ t('dashboard.total_rx') }}: {{ formatBytes(dashboardData?.current?.totalRx) }}
        </div>
      </div>

      <!-- 2. Upload Speed -->
      <div class="metric-card">
        <div class="metric-top">
          <span class="m-label">{{ t('dashboard.up_rate') }}</span>
          <div class="icon-circle up">
            <ArrowUpRight :size="16" />
          </div>
        </div>
        <div class="metric-value">
          {{ formatBps(dashboardData?.current?.uploadBps) }}
        </div>
        <div class="metric-sub">
          {{ t('dashboard.total_tx') }}: {{ formatBytes(dashboardData?.current?.totalTx) }}
        </div>
      </div>

      <!-- 3. Active Nodes & Gateway -->
      <div class="metric-card">
        <div class="metric-top">
          <span class="m-label">{{ t('dashboard.core_status') }}</span>
          <div class="icon-circle status">
            <Activity :size="16" />
          </div>
        </div>
        <div class="metric-value active-text">
          {{ dashboardData?.dae?.ActiveState === 'active' ? t('dashboard.status_active') : t('dashboard.status_inactive') }}
        </div>
        <div class="metric-sub">
          <span>PID: {{ dashboardData?.dae?.MainPID || '-' }}</span>
          <span class="sep">|</span>
          <span>{{ dashboardData?.dae?.runningVersion || dashboardData?.dae?.installedVersion || dashboardData?.dae?.version?.split(' ')[2] || '-' }}</span>
        </div>
      </div>

      <!-- 4. Node Counts -->
      <div class="metric-card">
        <div class="metric-top">
          <span class="m-label">{{ t('dashboard.ready_nodes') }}</span>
          <div class="icon-circle node">
            <Server :size="16" />
          </div>
        </div>
        <div class="metric-value">
          {{ readyNodesCount }} / {{ dashboardData?.nodes?.length || 0 }} <span class="unit">{{ t('dashboard.unit_nodes') }}</span>
        </div>
        <div class="metric-sub">
          {{ t('dashboard.active_outbounds', { count: activeNodesCount }) }}
        </div>
      </div>
    </section>

    <!-- Charts & Connectivity Quick Check Row -->
    <section class="charts-grid">
      <!-- Speed Trend Chart (Left) -->
      <div class="chart-card speed-card">
        <div class="card-head">
          <div class="head-title">
            <Activity class="h-icon" :size="16" />
            <span>{{ t('dashboard.speed_chart_title') }}</span>
          </div>
          <span class="tag live">{{ t('dashboard.speed_live') }}</span>
        </div>
        <div class="chart-container">
          <TrafficSpeedChart :history="dashboardData?.history || []" />
        </div>
      </div>

      <!-- Connectivity Quick Check Panel (Right, exactly aligned with 4th card above) -->
      <div class="chart-card connectivity-card">
        <div class="card-head">
          <div class="head-title">
            <Gauge class="h-icon" :size="16" />
            <span>{{ t('dashboard.conn_title') }}</span>
          </div>
          <div class="conn-head-actions">
            <button
              class="btn-add-target"
              @click="showAddTargetForm = !showAddTargetForm"
              :title="t('dashboard.add_target_tip')"
            >
              <Plus :size="13" />
            </button>
            <button
              class="btn-test-all"
              :disabled="testingAll"
              @click="testAllTargets"
              :title="t('dashboard.conn_test_all_tip')"
            >
              <Zap :size="12" :class="{ spin: testingAll }" />
              <span>{{ testingAll ? t('dashboard.conn_testing') : t('dashboard.conn_test_all') }}</span>
            </button>
          </div>
        </div>

        <!-- Egress Public IP Strip -->
        <div class="egress-strip">
          <div class="egress-item">
            <span class="egress-label">{{ t('dashboard.egress_proxy') }}</span>
            <span v-if="checkingEgress && !egressData" class="egress-val muted">{{ t('dashboard.egress_probing') }}</span>
            <span v-else-if="egressData?.proxy?.ip" class="egress-val mono" :title="egressData.proxy.source">
              {{ egressData.proxy.flag }} {{ egressData.proxy.ip }} ({{ egressData.proxy.country }})
            </span>
            <span v-else class="egress-val err">{{ egressData?.proxy?.error || t('dashboard.egress_unreachable') }}</span>
          </div>
          <div class="egress-item">
            <span class="egress-label">{{ t('dashboard.egress_direct') }}</span>
            <span v-if="checkingEgress && !egressData" class="egress-val muted">{{ t('dashboard.egress_probing') }}</span>
            <span v-else-if="egressData?.direct?.ip" class="egress-val mono" :title="egressData.direct.source">
              {{ egressData.direct.flag }} {{ egressData.direct.ip }}
            </span>
            <span v-else class="egress-val muted">-</span>
          </div>
          <button class="btn-test-icon" :disabled="checkingEgress" @click="checkEgressIP" :title="t('dashboard.egress_refresh_tip')">
            <RefreshCw :size="11" :class="{ spin: checkingEgress }" />
          </button>
        </div>

        <!-- Inline Add Custom Target Form -->
        <div v-if="showAddTargetForm" class="add-target-bar">
          <input v-model="newTargetName" :placeholder="t('dashboard.add_target_name_ph')" class="add-target-input name" />
          <input
            v-model="newTargetUrl"
            :placeholder="t('dashboard.add_target_url_ph')"
            class="add-target-input url"
            @keydown.enter="addCustomTarget"
          />
          <button class="btn-add-submit" :disabled="addingTarget" @click="addCustomTarget">
            {{ addingTarget ? '...' : t('common.add') }}
          </button>
        </div>

        <div class="connectivity-list">
          <div
            v-for="item in connectivityList"
            :key="item.id"
            class="connectivity-item"
            :class="{ testing: testingTargets[item.id] }"
          >
            <!-- Platform Brand Icon -->
            <div class="brand-icon-box" :class="item.id">
              <!-- Aliyun -->
              <svg v-if="item.id === 'aliyun'" viewBox="0 0 24 24" class="svg-icon" fill="currentColor">
                <path d="M19.35 10.04C18.67 6.59 15.64 4 12 4 9.11 4 6.6 5.64 5.35 8.04 2.34 8.36 0 10.91 0 14c0 3.31 2.69 6 6 6h13c2.76 0 5-2.24 5-5 0-2.64-2.05-4.78-4.65-4.96zM19 18H6c-2.21 0-4-1.79-4-4 0-2.05 1.53-3.76 3.56-3.97l1.07-.11.5-.95C8.08 7.14 9.94 6 12 6c2.62 0 4.88 1.86 5.39 4.43l.3 1.5 1.53.11c1.56.1 2.78 1.41 2.78 2.96 0 1.65-1.35 3-3 3z"/>
              </svg>

              <!-- Google -->
              <svg v-else-if="item.id === 'google'" viewBox="0 0 24 24" class="svg-icon">
                <path fill="#4285F4" d="M23.745 12.27c0-.7-.06-1.4-.19-2.07H12v4.51h6.6c-.29 1.52-1.14 2.82-2.4 3.68v3.05h3.88c2.27-2.09 3.66-5.17 3.66-9.17z"/>
                <path fill="#34A853" d="M12 24c3.24 0 5.95-1.08 7.93-2.91l-3.88-3.05c-1.08.72-2.45 1.16-4.05 1.16-3.12 0-5.77-2.1-6.72-4.93H1.25v3.15C3.26 21.36 7.33 24 12 24z"/>
                <path fill="#FBBC05" d="M5.28 14.27c-.25-.72-.38-1.49-.38-2.27s.13-1.55.38-2.27V6.58H1.25C.45 8.18 0 9.97 0 12s.45 3.82 1.25 5.42l4.03-3.15z"/>
                <path fill="#EA4335" d="M12 4.75c1.77 0 3.35.61 4.6 1.8l3.42-3.42C17.95 1.19 15.24 0 12 0 7.33 0 3.26 2.64 1.25 6.58l4.03 3.15c.95-2.83 3.6-4.98 6.72-4.98z"/>
              </svg>

              <!-- GitHub -->
              <svg v-else-if="item.id === 'github'" viewBox="0 0 24 24" class="svg-icon" fill="currentColor">
                <path fill-rule="evenodd" clip-rule="evenodd" d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.53 1.032 1.53 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0112 6.844c.85.004 1.705.115 2.504.337 1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.019 10.019 0 0022 12.017C22 6.484 17.522 2 12 2z"/>
              </svg>

              <!-- YouTube -->
              <svg v-else-if="item.id === 'youtube'" viewBox="0 0 24 24" class="svg-icon" fill="currentColor">
                <path d="M23.498 6.186a3.016 3.016 0 0 0-2.122-2.136C19.505 3.545 12 3.545 12 3.545s-7.505 0-9.377.505A3.017 3.017 0 0 0 .502 6.186C0 8.07 0 12 0 12s0 3.93.502 5.814a3.016 3.016 0 0 0 2.122 2.136c1.871.505 9.376.505 9.376.505s7.505 0 9.377-.505a3.015 3.015 0 0 0 2.122-2.136C24 15.93 24 12 24 12s0-3.93-.502-5.814zM9.545 15.568V8.432L15.818 12l-6.273 3.568z"/>
              </svg>

              <!-- OpenAI -->
              <svg v-else-if="item.id === 'openai'" viewBox="0 0 24 24" class="svg-icon" fill="currentColor">
                <path d="M22.282 9.821a5.985 5.985 0 0 0-.516-4.91 6.046 6.046 0 0 0-6.51-2.9A6.065 6.065 0 0 0 4.981 4.18a5.985 5.985 0 0 0-3.998 2.9 6.046 6.046 0 0 0 .743 7.097 5.98 5.98 0 0 0 .51 4.911 6.051 6.051 0 0 0 6.515 2.9A5.985 5.985 0 0 0 13.26 24a6.056 6.056 0 0 0 5.772-4.206 5.99 5.99 0 0 0 3.997-2.9 6.056 6.056 0 0 0-.747-7.073zM13.26 22.43a4.476 4.476 0 0 1-2.876-1.04l.141-.081 4.779-2.758a.795.795 0 0 0 .392-.681v-6.737l2.02 1.168a.071.071 0 0 1 .038.052v5.583a4.504 4.504 0 0 1-4.494 4.494zM3.6 18.304a4.47 4.47 0 0 1-.535-3.014l.142.085 4.783 2.759a.771.771 0 0 0 .78 0l5.843-3.369v2.332a.08.08 0 0 1-.033.064l-4.84 2.793a4.499 4.499 0 0 1-6.14-1.65zM2.34 8.653a4.47 4.47 0 0 1 2.339-1.974V12.2a.78.78 0 0 0 .392.682l5.836 3.368-2.02 1.168a.08.08 0 0 1-.071.007L3.98 14.63A4.504 4.504 0 0 1 2.34 8.653zm16.597 3.855l-5.833-3.37L15.12 7.97a.08.08 0 0 1 .071-.007l4.836 2.795a4.5 4.5 0 0 1-.61 8.103v-5.672a.79.79 0 0 0-.48-.688zm2.01-4.423l-.141-.085-4.773-2.782a.776.776 0 0 0-.785 0L9.409 8.587V6.255a.08.08 0 0 1 .03-.064l4.84-2.793a4.499 4.499 0 0 1 6.668 4.258zm-9.742 5.093l2.8-1.616 2.805 1.616v3.232l-2.805 1.616-2.8-1.616z"/>
              </svg>

              <!-- Custom Target -->
              <Globe2 v-else :size="15" class="svg-icon" />
            </div>

            <!-- Target Detail Info -->
            <div class="target-meta">
              <div class="target-title-row">
                <span class="target-name">{{ getTargetName(item) }}</span>
                <span
                  class="route-pill"
                  :class="{
                    direct: (item.matchedGroup || item.expectedOut).includes('直连') || (item.matchedGroup || item.expectedOut).toLowerCase().includes('direct'),
                    proxy: !((item.matchedGroup || item.expectedOut).includes('直连') || (item.matchedGroup || item.expectedOut).toLowerCase().includes('direct')) && !item.expectedOut.includes('解锁'),
                    ai: item.expectedOut.includes('解锁') || (item.matchedGroup || '').toLowerCase().includes('ai')
                  }"
                  :title="item.matchedGroup ? t('dashboard.conn_matched_group_tip', { group: item.matchedGroup }) : item.expectedOut"
                >
                  {{
                    item.matchedGroup
                      ? item.matchedGroup
                      : ((item.expectedOut.includes('直连') || item.expectedOut.toLowerCase().includes('direct'))
                        ? t('dashboard.conn_direct')
                        : (item.expectedOut.includes('代理') || item.expectedOut.toLowerCase().includes('proxy'))
                        ? t('dashboard.conn_proxy')
                        : t('dashboard.conn_unlock'))
                  }}
                </span>
              </div>
              <div class="target-sub-row">
                <span class="target-url mono">{{ item.url.replace('https://', '').split('/')[0] }}</span>
              </div>
              <div v-if="item.status === 'error' && item.diagnosis" class="target-diag-hint" :title="item.message">
                {{ item.diagnosis }}
              </div>
            </div>

            <!-- Status Indicator & Single Test Button -->
            <div class="target-actions">
              <!-- Latency Pill -->
              <span
                class="latency-badge"
                :title="item.message"
                :class="{
                  pending: item.status === 'pending',
                  unreachable: item.status !== 'pending' && (item.status === 'error' || item.latency <= 0),
                  fast: item.status === 'ok' && item.latency > 0 && item.latency < 80,
                  medium: item.status === 'ok' && item.latency >= 80 && item.latency < 200,
                  slow: item.status === 'ok' && item.latency >= 200
                }"
              >
                <span class="dot"></span>
                <template v-if="item.status === 'pending'">
                  {{ t('quick.quality_pending') }}
                </template>
                <template v-else-if="item.status === 'error' || item.latency <= 0">
                  {{ t('quick.quality_fail') }}
                </template>
                <template v-else>
                  {{ item.latency }} ms
                </template>
              </span>

              <!-- Test Button (Icon button) -->
              <button
                class="btn-test-icon"
                :disabled="testingTargets[item.id] || testingAll"
                @click="testTarget(item.id)"
                :title="t('dashboard.conn_retest', { name: getTargetName(item) })"
              >
                <RefreshCw
                  :size="11"
                  :class="{ spin: testingTargets[item.id] }"
                />
              </button>
              <button
                v-if="item.custom"
                class="btn-test-icon del"
                @click="deleteCustomTarget(item.id)"
                :title="t('dashboard.del_target_tip')"
              >
                <X :size="11" />
              </button>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Active Nodes Full Table -->
    <section class="nodes-section">
      <div class="section-head">
        <div class="head-title">
          <Layers class="h-icon" :size="16" />
          <span>{{ t('dashboard.nodes_table_title') }}</span>
        </div>
        <span v-if="isMock" class="badge-mock">{{ t('dashboard.mock_badge') }}</span>
        <span v-else class="badge-prod">{{ t('dashboard.prod_badge') }}</span>
      </div>

      <div class="table-wrapper">
        <table class="nodes-table">
          <thead>
            <tr>
              <th style="width: 90px">{{ t('dashboard.col_status') }}</th>
              <th style="width: 110px">{{ t('dashboard.col_region') }}</th>
              <th style="width: 25%">{{ t('dashboard.col_name') }}</th>
              <th style="width: 80px">{{ t('dashboard.col_proto') }}</th>
              <th style="width: 30%">{{ t('dashboard.col_addr') }}</th>
              <th style="width: 70px">{{ t('dashboard.col_port') }}</th>
              <th style="width: 90px">{{ t('dashboard.col_latency') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="node in dashboardData?.nodes" :key="node.key" :class="{ 'row-active': node.active && node.latency > 0 }">
              <td>
                <span v-if="node.active && node.latency > 0" class="active-pill">
                  <CheckCircle2 :size="12" /> {{ t('dashboard.active_pill') }}
                </span>
                <span v-else-if="node.latency > 0" class="standby-pill">{{ t('dashboard.standby_pill') }}</span>
                <span v-else class="unreachable-pill">{{ t('dashboard.unreachable_pill') }}</span>
              </td>
              <td class="country-cell">
                <span class="flag">{{ node.flag }}</span>
                <span class="truncate-text" :title="node.country">{{ node.country }}</span>
              </td>
              <td class="name-cell">
                <b class="truncate-text" :title="node.name">{{ node.name }}</b>
                <span class="key-tag truncate-text" :title="node.key">{{ node.key }}</span>
              </td>
              <td>
                <span class="proto-tag">{{ node.protocol }}</span>
              </td>
              <td class="addr-cell">
                <span class="truncate-text mono" :title="node.address">{{ node.address }}</span>
              </td>
              <td class="mono">{{ node.port }}</td>
              <td>
                <span v-if="node.latency > 0" class="latency" :class="{
                  fast: node.latency < 80,
                  medium: node.latency >= 80 && node.latency < 200,
                  slow: node.latency >= 200
                }">
                  {{ node.latency }} ms
                </span>
                <span v-else class="latency unreachable">
                  {{ t('dashboard.unreachable_pill') }}
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <!-- Quick Setup Guide Entry Banner (首页下方快速设置入口) -->
    <section class="quick-setup-banner">
      <div class="qs-banner-content">
        <div class="qs-banner-icon">
          <Wand2 :size="28" class="text-primary" />
        </div>
        <div class="qs-banner-text">
          <div class="qs-banner-title-row">
            <h3>{{ t('dashboard.quick_setup_title') }}</h3>
            <span class="badge-rec">{{ t('dashboard.quick_setup_badge') }}</span>
          </div>
          <p class="qs-banner-desc">{{ t('dashboard.quick_setup_desc') }}</p>
          <div class="qs-steps-preview">
            <span class="qs-step-pill">1. 基础网络检测</span>
            <span class="qs-step-arrow">&rarr;</span>
            <span class="qs-step-pill">2. 节点与订阅导入</span>
            <span class="qs-step-arrow">&rarr;</span>
            <span class="qs-step-pill">3. 分流模式选择</span>
            <span class="qs-step-arrow">&rarr;</span>
            <span class="qs-step-pill">4. 连通性测试生效</span>
          </div>
        </div>
      </div>
      <button class="btn btn-primary btn-lg btn-start-qs" @click="emit('navigate-tab', 'quick-setup')">
        <Sparkles :size="16" />
        <span>{{ t('dashboard.quick_setup_btn') }}</span>
        <ArrowRight :size="16" />
      </button>
    </section>
  </div>
</template>

<style scoped>
.home-dashboard {
  height: 100%;
  box-sizing: border-box;
  overflow-y: auto;
  padding: 20px 24px 32px;
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.home-dashboard > * {
  flex-shrink: 0;
}

.home-dashboard::after {
  content: '';
  display: block;
  height: 12px;
  flex-shrink: 0;
}

/* Header */
.dash-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.title {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
}

.subtitle {
  margin: 4px 0 0;
  font-size: 13px;
  color: var(--text-muted, #94a3b8);
}

.refresh-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 14px;
  background: var(--bg-card, #0f172a);
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 20px;
  color: var(--text-muted, #94a3b8);
  font-size: 12px;
  cursor: pointer;
  transition: all 0.15s ease;
}

.refresh-pill:hover {
  background: var(--bg-input, #1e293b);
  color: var(--text-main, #f8fafc);
  border-color: #0284c7;
}

/* Top Metrics Cards (4 columns) */
.metrics-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
}

.metric-card {
  background: var(--bg-card, #0f172a);
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 8px;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}

.metric-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.m-label {
  font-size: 12px;
  color: var(--text-muted, #94a3b8);
  font-weight: 500;
}

.icon-circle {
  width: 28px;
  height: 28px;
  border-radius: 6px;
  display: flex;
  align-items: center;
  justify-content: center;
}

.icon-circle.down {
  background: rgba(56, 189, 248, 0.12);
  color: #38bdf8;
}

.icon-circle.up {
  background: rgba(16, 185, 129, 0.12);
  color: #10b981;
}

.icon-circle.status {
  background: rgba(168, 85, 247, 0.12);
  color: #a855f7;
}

.icon-circle.node {
  background: rgba(245, 158, 11, 0.12);
  color: #f59e0b;
}

.metric-value {
  font-size: 20px;
  font-weight: 700;
  color: var(--text-main, #f8fafc);
}

.metric-value.active-text {
  color: #10b981;
}

.metric-value .unit {
  font-size: 13px;
  font-weight: 400;
  color: var(--text-muted, #94a3b8);
}

.metric-sub {
  font-size: 12px;
  color: var(--text-muted, #64748b);
  display: flex;
  align-items: center;
  gap: 6px;
}

.metric-sub .sep {
  opacity: 0.4;
}

/* Charts Grid (Balanced two-column layout: Speed Card + spacious Connectivity Card) */
.charts-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.35fr) minmax(400px, 1fr);
  gap: 16px;
  align-items: stretch;
}

.speed-card {
  min-width: 0;
}

.connectivity-card {
  min-width: 0;
}

@media (max-width: 1180px) {
  .metrics-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .charts-grid {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 640px) {
  .metrics-grid {
    grid-template-columns: 1fr;
  }
}

.chart-card {
  background: var(--bg-card, #0f172a);
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 8px;
  padding: 16px;
  display: flex;
  flex-direction: column;
}

.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}

.head-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
}

.h-icon {
  color: #0284c7;
}

.tag.live {
  font-size: 11px;
  color: #10b981;
  background: rgba(16, 185, 129, 0.1);
  padding: 2px 8px;
  border-radius: 10px;
}

.chart-container {
  min-height: 260px;
  flex: 1;
  width: 100%;
}

/* Right Side: Connectivity Quick Check Panel */
.btn-test-all {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 10px;
  font-size: 11px;
  font-weight: 500;
  border-radius: 4px;
  background: rgba(2, 132, 199, 0.12);
  color: #0284c7;
  border: 1px solid rgba(2, 132, 199, 0.25);
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
  transition: all 0.15s ease;
}

.btn-test-all:hover:not(:disabled) {
  background: #0284c7;
  color: #fff;
}

.connectivity-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-height: 250px;
  max-height: 520px;
  overflow-y: auto;
  padding: 2px 4px 4px 0;
}

.connectivity-item {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 8px 10px;
  background: var(--bg-input, #090d16);
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 6px;
  transition: all 0.15s ease;
  min-width: 0;
  flex-shrink: 0;
}

.connectivity-item:hover {
  border-color: #0284c7;
  background: var(--bg-input, #1e293b);
}

.connectivity-item.testing {
  opacity: 0.75;
}

/* Brand Icons */
.brand-icon-box {
  width: 28px;
  height: 28px;
  border-radius: 6px;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.svg-icon {
  width: 15px;
  height: 15px;
}

.brand-icon-box.aliyun {
  background: rgba(255, 106, 0, 0.12);
  color: #ff6a00;
}

.brand-icon-box.google {
  background: rgba(66, 133, 244, 0.12);
}

.brand-icon-box.github {
  background: rgba(148, 163, 184, 0.12);
  color: var(--text-main, #f8fafc);
}

.brand-icon-box.youtube {
  background: rgba(255, 0, 0, 0.12);
  color: #ff0000;
}

.brand-icon-box.openai {
  background: rgba(16, 163, 127, 0.12);
  color: #10a37f;
}

/* Target Details */
.target-meta {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.target-title-row {
  display: flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}

.target-name {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
  white-space: nowrap;
}

.route-pill {
  font-size: 9px;
  padding: 1px 5px;
  border-radius: 10px;
  font-weight: 500;
  white-space: nowrap;
}

.route-pill.direct {
  background: rgba(16, 185, 129, 0.12);
  color: #10b981;
}

.route-pill.proxy {
  background: rgba(2, 132, 199, 0.12);
  color: #0284c7;
}

.route-pill.ai {
  background: rgba(168, 85, 247, 0.12);
  color: #a855f7;
}

.target-sub-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
  font-size: 10.5px;
  color: var(--text-muted, #64748b);
  min-width: 0;
}

.target-url {
  color: var(--text-muted, #94a3b8);
  font-size: 10.5px;
  word-break: break-all;
}

.target-desc {
  word-break: break-word;
}

/* Actions & Latency */
.target-actions {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-shrink: 0;
  margin-top: 2px;
}

.latency-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  font-family: monospace;
  font-weight: 600;
  padding: 2px 6px;
  border-radius: 10px;
  background: var(--bg-card, #0f172a);
  white-space: nowrap;
}

.latency-badge .dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
}

.latency-badge.fast {
  color: #10b981;
}

.latency-badge.fast .dot {
  background: #10b981;
}

.latency-badge.medium {
  color: #f59e0b;
}

.latency-badge.medium .dot {
  background: #f59e0b;
}

.latency-badge.slow {
  color: #ef4444;
}

.latency-badge.slow .dot {
  background: #ef4444;
}

.latency-badge.unreachable {
  color: #f87171;
  background: rgba(239, 68, 68, 0.12);
  border: 1px solid rgba(239, 68, 68, 0.25);
}

.latency-badge.unreachable .dot {
  background: #ef4444;
}

.latency-badge.pending {
  color: #94a3b8;
}

.latency-badge.pending .dot {
  background: #64748b;
}

.btn-test-icon {
  width: 22px;
  height: 22px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 4px;
  background: var(--bg-card, #0f172a);
  border: 1px solid var(--border-color, #334155);
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  flex-shrink: 0;
  padding: 0;
  transition: all 0.15s ease;
}

.btn-test-icon:hover:not(:disabled) {
  background: #0284c7;
  border-color: #0284c7;
  color: #ffffff;
}

.btn-test-icon:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.btn-test-single {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 3px 7px;
  font-size: 11px;
  border-radius: 4px;
  background: var(--bg-card, #0f172a);
  border: 1px solid var(--border-color, #334155);
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  transition: all 0.15s ease;
}

.btn-test-single:hover:not(:disabled) {
  background: #0284c7;
  border-color: #0284c7;
  color: #ffffff;
}

.btn-test-single:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

/* Bottom Nodes Full Table */
.nodes-section {
  background: var(--bg-card, #0f172a);
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 8px;
  padding: 16px;
}

.section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 14px;
}

.badge-mock {
  font-size: 11px;
  color: var(--text-muted, #64748b);
  background: var(--bg-input, #090d16);
  padding: 2px 8px;
  border-radius: 4px;
}

.badge-prod {
  font-size: 11px;
  color: #10b981;
  background: rgba(16, 185, 129, 0.12);
  border: 1px solid rgba(16, 185, 129, 0.25);
  padding: 2px 8px;
  border-radius: 4px;
  font-weight: 500;
}

.table-wrapper {
  overflow-x: auto;
}

.nodes-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
}

.nodes-table th {
  text-align: left;
  padding: 10px 12px;
  color: var(--text-muted, #94a3b8);
  font-weight: 500;
  border-bottom: 1px solid var(--border-color, #1e293b);
  white-space: nowrap;
}

.nodes-table td {
  padding: 10px 12px;
  border-bottom: 1px solid var(--border-color, #1e293b);
  color: var(--text-main, #f8fafc);
  vertical-align: middle;
}

.nodes-table tr.row-active {
  background: rgba(16, 185, 129, 0.03);
}

.active-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  color: #10b981;
  background: rgba(16, 185, 129, 0.12);
  padding: 2px 8px;
  border-radius: 12px;
  font-weight: 500;
  white-space: nowrap;
}

.standby-pill {
  display: inline-flex;
  align-items: center;
  font-size: 11px;
  color: var(--text-muted, #64748b);
  background: var(--bg-input, #090d16);
  padding: 2px 8px;
  border-radius: 12px;
  white-space: nowrap;
}

.unreachable-pill {
  display: inline-flex;
  align-items: center;
  font-size: 11px;
  color: #f87171;
  background: rgba(239, 68, 68, 0.12);
  border: 1px solid rgba(239, 68, 68, 0.25);
  padding: 2px 8px;
  border-radius: 12px;
  font-weight: 500;
  white-space: nowrap;
}

.country-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
}

.flag {
  font-size: 16px;
  flex-shrink: 0;
}

.name-cell b {
  display: block;
  word-break: break-word;
}

.key-tag {
  display: block;
  font-size: 11px;
  color: var(--text-muted, #64748b);
  word-break: break-word;
}

.proto-tag {
  display: inline-block;
  padding: 1px 6px;
  border-radius: 4px;
  background: rgba(2, 132, 199, 0.12);
  color: #0284c7;
  font-size: 11px;
  font-weight: 600;
  text-transform: uppercase;
  white-space: nowrap;
}

.latency {
  font-family: monospace;
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}

.latency.fast {
  color: #10b981;
}

.latency.medium {
  color: #f59e0b;
}

.latency.slow {
  color: #ef4444;
}

.latency.unreachable {
  color: #f87171;
}

.mono {
  font-family: monospace;
}

.truncate-text {
  word-break: break-word;
  overflow-wrap: anywhere;
  white-space: normal;
  line-height: 1.4;
}

.spin {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}

/* Quick Setup Banner */
.quick-setup-banner {
  background: linear-gradient(135deg, rgba(14, 165, 233, 0.1) 0%, rgba(30, 41, 59, 0.7) 100%);
  border: 1px solid rgba(14, 165, 233, 0.3);
  border-radius: 14px;
  padding: 22px 28px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  box-shadow: 0 4px 20px rgba(0, 0, 0, 0.25);
  margin-top: 6px;
  transition: all 0.2s ease;
}

.quick-setup-banner:hover {
  border-color: rgba(14, 165, 233, 0.5);
  box-shadow: 0 6px 24px rgba(14, 165, 233, 0.15);
}

.qs-banner-content {
  display: flex;
  align-items: center;
  gap: 20px;
}

.qs-banner-icon {
  width: 56px;
  height: 56px;
  border-radius: 14px;
  background: rgba(14, 165, 233, 0.15);
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  border: 1px solid rgba(14, 165, 233, 0.3);
}

.qs-banner-title-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.qs-banner-title-row h3 {
  font-size: 18px;
  font-weight: 700;
  margin: 0;
  color: var(--text-main, #f8fafc);
}

.badge-rec {
  background: linear-gradient(135deg, #0284c7, #0ea5e9);
  color: #fff;
  font-size: 11px;
  padding: 2px 8px;
  border-radius: 12px;
  font-weight: 600;
}

.qs-banner-desc {
  font-size: 13px;
  color: var(--text-muted, #94a3b8);
  margin: 4px 0 10px 0;
}

.qs-steps-preview {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.qs-step-pill {
  background: rgba(255, 255, 255, 0.06);
  border: 1px solid rgba(255, 255, 255, 0.1);
  padding: 3px 10px;
  border-radius: 6px;
  font-size: 12px;
  color: var(--text-main, #e2e8f0);
}

.qs-step-arrow {
  color: #0284c7;
  font-size: 12px;
}

.btn-start-qs {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 12px 22px;
  font-size: 14px;
  font-weight: 600;
  border-radius: 8px;
  background: linear-gradient(135deg, #0284c7, #0369a1);
  color: #fff;
  border: none;
  cursor: pointer;
  box-shadow: 0 4px 14px rgba(2, 132, 199, 0.4);
  transition: all 0.2s ease;
}

.btn-start-qs:hover {
  background: linear-gradient(135deg, #0369a1, #075985);
  transform: translateY(-1px);
}

.cold-start-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 16px 20px;
  margin-bottom: 18px;
  border-radius: 12px;
  background: rgba(245, 158, 11, 0.1);
  border: 1px solid rgba(245, 158, 11, 0.35);
}

.cold-start-left {
  display: flex;
  align-items: flex-start;
  gap: 12px;
}

.cold-icon {
  color: #f59e0b;
  flex-shrink: 0;
  margin-top: 2px;
}

.cold-start-left h4 {
  margin: 0 0 4px;
  font-size: 14.5px;
  color: #fbbf24;
}

.cold-start-left p {
  margin: 0;
  font-size: 12.5px;
  color: var(--text-muted, #94a3b8);
  line-height: 1.5;
}

.emergency-ok {
  color: #34d399 !important;
  margin-top: 6px !important;
  font-weight: 500;
}

.cold-start-actions {
  display: flex;
  gap: 8px;
  flex-shrink: 0;
}

.btn-cs-primary,
.btn-cs-safe {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 14px;
  border-radius: 8px;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
}

.btn-cs-primary {
  border: none;
  background: #0284c7;
  color: #fff;
}

.btn-cs-safe {
  border: 1px solid rgba(16, 185, 129, 0.45);
  background: rgba(16, 185, 129, 0.15);
  color: #34d399;
}

@media (max-width: 768px) {
  .cold-start-banner {
    flex-direction: column;
    align-items: flex-start;
  }
}
.target-diag-hint {
  display: block;
  margin-top: 4px;
  font-size: 11.5px;
  color: #f87171;
  line-height: 1.45;
  white-space: normal;
  word-break: break-word;
  overflow-wrap: anywhere;
}
.conn-head-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.btn-add-target {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border-radius: 6px;
  border: 1px solid var(--border-color, #334155);
  background: transparent;
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
}
.btn-add-target:hover {
  color: #38bdf8;
  border-color: #38bdf8;
}
.egress-strip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 7px 10px;
  margin-bottom: 10px;
  border-radius: 8px;
  background: rgba(15, 23, 42, 0.45);
  border: 1px solid var(--border-color, #1e293b);
  font-size: 11.5px;
  flex-wrap: wrap;
}
.egress-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.egress-label {
  color: var(--text-muted, #94a3b8);
}
.egress-val {
  color: var(--text-main, #e2e8f0);
  font-weight: 500;
}
.egress-val.muted {
  color: var(--text-muted, #64748b);
}
.egress-val.err {
  color: #f87171;
}
.add-target-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 10px;
}
.add-target-input {
  padding: 6px 10px;
  border-radius: 6px;
  border: 1px solid var(--border-color, #334155);
  background: var(--bg-main, #090d16);
  color: var(--text-main, #f8fafc);
  font-size: 12px;
  box-sizing: border-box;
}
.add-target-input.name {
  flex: 1 1 120px;
  min-width: 120px;
}
.add-target-input.url {
  flex: 2 1 180px;
  min-width: 180px;
}
.btn-add-submit {
  padding: 6px 12px;
  border-radius: 6px;
  border: none;
  background: #0ea5e9;
  color: #fff;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
}
.btn-test-icon.del:hover {
  color: #f87171;
  border-color: #f87171;
}
</style>
