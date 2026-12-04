<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import {
  Activity,
  Play,
  Square,
  RotateCw,
  RefreshCw,
  Power,
  Shield,
  Server,
  Terminal,
  Copy,
  CheckCircle2,
  AlertTriangle,
  Clock,
  Cpu,
  Layers,
  ChevronDown,
  ChevronUp,
  ExternalLink,
  Pause,
  Stethoscope,
  X
} from 'lucide-vue-next'
import { t } from '../composables/useSettings'
import { askConfirm } from '../composables/useToast'
import { useVisibilityPolling } from '../composables/useVisibilityPolling'

interface ServiceDetail {
  name: string
  displayName: string
  description: string
  activeState: string
  subState: string
  unitFileState: string
  mainPid: number
  activeEnterTimestamp: string
  uptime: string
  uptimeSeconds: number
  memoryBytes: number
  memoryFormatted: string
  cpuTimeSeconds: number
  version: string
  binPath: string
  configPath: string
  listenAddr?: string
  extra?: Record<string, any>
}

interface ServicesData {
  dae: ServiceDetail
  webui: ServiceDetail
  system: Record<string, any>
}

const servicesData = ref<ServicesData | null>(null)
const loading = ref(false)
const autoPoll = ref(true)

// Action loading states
const actionLoading = ref<Record<string, boolean>>({})

// Collapsible logs
const showDaeLogs = ref(true)
const showWebuiLogs = ref(false)
const daeLogs = ref<string[]>([])
const webuiLogs = ref<string[]>([])
const loadingDaeLogs = ref(false)
const loadingWebuiLogs = ref(false)
const logsCopied = ref<string | null>(null)

// Toast message
const toast = ref<{ type: 'success' | 'error'; message: string } | null>(null)
let toastTimer: any = null

function showToast(type: 'success' | 'error', message: string) {
  if (toastTimer) clearTimeout(toastTimer)
  toast.value = { type, message }
  toastTimer = setTimeout(() => {
    toast.value = null
  }, 4000)
}

// Reconnecting overlay state for WebUI restart
const restartingWebui = ref(false)
const reconnectElapsed = ref(0)
let reconnectTimer: any = null

// Doctor Self-Check State
interface DoctorCheckItem {
  id: string
  name: string
  status: 'pass' | 'warn' | 'fail'
  message: string
  detail?: string
}

interface DoctorReport {
  timestamp: string
  status: 'healthy' | 'warning' | 'error'
  summary: {
    total: number
    passed: number
    warning: number
    failed: number
  }
  checks: DoctorCheckItem[]
}

const showDoctorModal = ref(false)
const runningDoctor = ref(false)
const doctorReport = ref<DoctorReport | null>(null)
const doctorReportCopied = ref(false)

async function runSystemDoctor() {
  runningDoctor.value = true
  showDoctorModal.value = true
  try {
    const res = await fetch('/api/system/doctor')
    if (res.ok) {
      doctorReport.value = await res.json()
    }
  } catch (err) {
    console.error('Run system doctor error:', err)
  } finally {
    runningDoctor.value = false
  }
}

function copyDoctorReport() {
  if (!doctorReport.value) return
  let text = `=== daeX 系统运行环境与健康自检报告 ===\n时间: ${doctorReport.value.timestamp}\n总体状态: ${doctorReport.value.status}\n检查统计: 共 ${doctorReport.value.summary.total} 项 (通过: ${doctorReport.value.summary.passed}, 警告: ${doctorReport.value.summary.warning}, 失败: ${doctorReport.value.summary.failed})\n\n详细检查项:\n`
  for (const c of doctorReport.value.checks) {
    text += `[${c.status.toUpperCase()}] ${c.name}: ${c.message} ${c.detail ? '(' + c.detail + ')' : ''}\n`
  }
  navigator.clipboard.writeText(text).then(() => {
    doctorReportCopied.value = true
    setTimeout(() => {
      doctorReportCopied.value = false
    }, 2000)
  })
}

async function fetchServiceStatus(showSpinner = false, signal?: AbortSignal) {
  if (showSpinner) loading.value = true
  try {
    const res = await fetch('/api/service/status', { signal })
    if (res.ok) {
      servicesData.value = await res.json()
    }
  } catch (err: any) {
    if (err?.name !== 'AbortError') {
      console.error('Fetch service status error:', err)
    }
  } finally {
    if (showSpinner) loading.value = false
  }
}

async function fetchLogs(target: 'dae' | 'webui') {
  if (target === 'dae') loadingDaeLogs.value = true
  else loadingWebuiLogs.value = true

  try {
    const res = await fetch(`/api/service/logs?target=${target}&lines=40`)
    if (res.ok) {
      const data = await res.json()
      if (target === 'dae') {
        daeLogs.value = data.logs || []
      } else {
        webuiLogs.value = data.logs || []
      }
    }
  } catch (err) {
    console.error(`Fetch ${target} logs error:`, err)
  } finally {
    if (target === 'dae') loadingDaeLogs.value = false
    else loadingWebuiLogs.value = false
  }
}

async function executeAction(target: 'dae' | 'webui', action: string) {
  const opKey = `${target}:${action}`

  // Confirmations for risky actions
  if (target === 'dae') {
    if (action === 'stop' && !(await askConfirm(t('service.confirm_stop_dae'), t('service.confirm_action_title')))) return
    if (action === 'restart' && !(await askConfirm(t('service.confirm_restart_dae'), t('service.confirm_action_title')))) return
    if (action === 'reload' && !(await askConfirm(t('service.confirm_reload_dae'), t('service.confirm_action_title')))) return
  } else if (target === 'webui' && action === 'restart') {
    if (!(await askConfirm(t('service.confirm_restart_webui'), t('service.confirm_action_title')))) return
  }

  actionLoading.value[opKey] = true

  if (target === 'webui' && action === 'restart') {
    // Special handling for restarting WebUI
    try {
      await fetch('/api/service/action', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ target, action })
      })
    } catch (_) {
      // Ignored since server will drop connection on restart
    }
    actionLoading.value[opKey] = false
    startReconnectFlow()
    return
  }

  try {
    const res = await fetch('/api/service/action', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ target, action })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      showToast('success', data.message || t('service.action_success', { target, action }))
      await fetchServiceStatus(false)
      if (target === 'dae' && showDaeLogs.value) fetchLogs('dae')
      if (target === 'webui' && showWebuiLogs.value) fetchLogs('webui')
    } else {
      showToast('error', data.error || (data.details ? `${data.error}: ${data.details}` : t('service.action_failed')))
    }
  } catch (err: any) {
    showToast('error', err.message || t('common.request_failed', { error: String(err) }))
  } finally {
    actionLoading.value[opKey] = false
  }
}

function startReconnectFlow() {
  restartingWebui.value = true
  reconnectElapsed.value = 0

  if (reconnectTimer) clearInterval(reconnectTimer)

  reconnectTimer = setInterval(async () => {
    reconnectElapsed.value++
    // Probe health endpoint after 1.5s
    if (reconnectElapsed.value >= 2) {
      try {
        const res = await fetch('/api/health')
        if (res.ok) {
          clearInterval(reconnectTimer)
          restartingWebui.value = false
          showToast('success', t('service.webui_reconnected'))
          await fetchServiceStatus(true)
          if (showWebuiLogs.value) fetchLogs('webui')
        }
      } catch (_) {
        // Still down, keep probing
      }
    }
    // Safety max timeout: 30s
    if (reconnectElapsed.value > 30) {
      clearInterval(reconnectTimer)
      restartingWebui.value = false
      showToast('error', t('service.webui_reconnect_timeout'))
    }
  }, 1000)
}

function copyLogs(target: 'dae' | 'webui') {
  const content = (target === 'dae' ? daeLogs.value : webuiLogs.value).join('\n')
  navigator.clipboard.writeText(content).then(() => {
    logsCopied.value = target
    setTimeout(() => {
      logsCopied.value = null
    }, 2000)
  })
}

function getStatusBadge(state: string) {
  if (state === 'active') return { class: 'status-active', text: t('service.status_active') }
  if (state === 'inactive') return { class: 'status-inactive', text: t('service.status_inactive') }
  if (state === 'failed') return { class: 'status-failed', text: t('service.status_failed') }
  return { class: 'status-unknown', text: state || t('service.status_unknown') }
}

useVisibilityPolling(
  async (signal) => {
    await fetchServiceStatus(false, signal)
  },
  {
    intervalMs: 3000,
    immediate: false,
    shouldRun: () => autoPoll.value && !restartingWebui.value
  }
)

onMounted(() => {
  fetchServiceStatus(true)
  fetchLogs('dae')
})

onUnmounted(() => {
  if (reconnectTimer) clearInterval(reconnectTimer)
})
</script>

<template>
  <div class="service-page">
    <!-- Top Toolbar Header -->
    <header class="service-header">
      <div class="header-left">
        <div class="page-title-badge">
          <Activity class="title-icon" :size="20" />
          <div>
            <h2>{{ t('service.title') }}</h2>
            <span class="subtext">{{ t('service.subtitle') }}</span>
          </div>
        </div>
      </div>

      <div class="header-actions">
        <!-- Auto Poll Toggle -->
        <button
          class="btn btn-secondary btn-sm"
          :class="{ active: autoPoll }"
          @click="autoPoll = !autoPoll"
          :title="autoPoll ? t('service.auto_poll_on') : t('service.auto_poll_off')"
        >
          <component :is="autoPoll ? Pause : Play" :size="13" />
          <span>{{ t('service.auto_refresh') }} ({{ autoPoll ? t('common.on') : t('common.off') }})</span>
        </button>

        <!-- Doctor Self-Check Button -->
        <button
          class="btn btn-primary btn-sm btn-doctor"
          :disabled="runningDoctor"
          @click="runSystemDoctor"
          :title="t('service.doctor_btn')"
        >
          <Stethoscope :size="13" :class="{ spin: runningDoctor }" />
          <span>{{ runningDoctor ? t('service.doctor_running') : t('service.doctor_btn') }}</span>
        </button>

        <!-- Manual Refresh Button -->
        <button
          class="btn btn-secondary btn-sm"
          :disabled="loading"
          @click="fetchServiceStatus(true)"
          :title="t('service.refresh')"
        >
          <RefreshCw :size="13" :class="{ spin: loading }" />
          <span>{{ loading ? t('service.refreshing') : t('service.refresh') }}</span>
        </button>
      </div>
    </header>

    <!-- Global Toast Banner -->
    <div v-if="toast" class="toast-banner" :class="toast.type">
      <component :is="toast.type === 'success' ? CheckCircle2 : AlertTriangle" :size="15" />
      <span>{{ toast.message }}</span>
    </div>

    <!-- Main Content Area: Cards Stack -->
    <main class="service-content">
      <!-- 1. dae Core Service Card -->
      <section class="service-card dae-card">
        <div class="card-header">
          <div class="card-identity">
            <div class="icon-avatar dae-avatar">
              <Shield :size="22" />
            </div>
            <div>
              <div class="title-row">
                <h3>{{ t('service.dae_title') }}</h3>
                <!-- Status Badge -->
                <span
                  class="badge-state"
                  :class="getStatusBadge(servicesData?.dae?.activeState || '').class"
                >
                  <span class="pulse-dot"></span>
                  {{ getStatusBadge(servicesData?.dae?.activeState || '').text }}
                </span>
                <!-- Autostart Badge -->
                <span
                  class="badge-autostart"
                  :class="servicesData?.dae?.unitFileState === 'enabled' ? 'enabled' : 'disabled'"
                >
                  {{ servicesData?.dae?.unitFileState === 'enabled' ? t('service.autostart_enabled') : t('service.autostart_disabled') }}
                </span>
              </div>
              <p class="desc">{{ t('service.dae_desc') }}</p>
            </div>
          </div>

          <!-- Actions Toolbar -->
          <div class="card-toolbar">
            <!-- Start -->
            <button
              class="btn btn-action btn-start"
              :disabled="servicesData?.dae?.activeState === 'active' || actionLoading['dae:start']"
              @click="executeAction('dae', 'start')"
              :title="t('service.btn_start')"
            >
              <Play :size="13" />
              <span>{{ t('service.btn_start') }}</span>
            </button>

            <!-- Stop -->
            <button
              class="btn btn-action btn-stop"
              :disabled="servicesData?.dae?.activeState !== 'active' || actionLoading['dae:stop']"
              @click="executeAction('dae', 'stop')"
              :title="t('service.btn_stop')"
            >
              <Square :size="13" />
              <span>{{ t('service.btn_stop') }}</span>
            </button>

            <!-- Restart -->
            <button
              class="btn btn-action btn-restart"
              :disabled="actionLoading['dae:restart']"
              @click="executeAction('dae', 'restart')"
              :title="t('service.btn_restart')"
            >
              <RotateCw :size="13" :class="{ spin: actionLoading['dae:restart'] }" />
              <span>{{ t('service.btn_restart') }}</span>
            </button>

            <!-- Reload -->
            <button
              class="btn btn-action btn-reload"
              :disabled="servicesData?.dae?.activeState !== 'active' || actionLoading['dae:reload']"
              @click="executeAction('dae', 'reload')"
              :title="t('service.btn_reload')"
            >
              <RefreshCw :size="13" :class="{ spin: actionLoading['dae:reload'] }" />
              <span>{{ t('service.btn_reload') }}</span>
            </button>

            <div class="v-divider"></div>

            <!-- Enable / Disable Autostart Toggle -->
            <button
              v-if="servicesData?.dae?.unitFileState === 'enabled'"
              class="btn btn-secondary btn-sm"
              :disabled="actionLoading['dae:disable']"
              @click="executeAction('dae', 'disable')"
              :title="t('service.btn_autostart_disable')"
            >
              <Power :size="13" />
              <span>{{ t('service.btn_autostart_disable') }}</span>
            </button>
            <button
              v-else
              class="btn btn-secondary btn-sm"
              :disabled="actionLoading['dae:enable']"
              @click="executeAction('dae', 'enable')"
              :title="t('service.btn_autostart_enable')"
            >
              <Power :size="13" />
              <span>{{ t('service.btn_autostart_enable') }}</span>
            </button>
          </div>
        </div>

        <!-- Metrics Grid -->
        <div class="metrics-grid">
          <div class="metric-item">
            <span class="m-label">{{ t('service.metric_pid') }}</span>
            <span class="m-value mono highlight">{{ servicesData?.dae?.mainPid || '-' }}</span>
          </div>

          <div class="metric-item">
            <span class="m-label">{{ t('service.metric_uptime') }}</span>
            <span class="m-value">{{ servicesData?.dae?.uptime || '-' }}</span>
          </div>

          <div class="metric-item">
            <span class="m-label">{{ t('service.metric_memory') }}</span>
            <span class="m-value mono">{{ servicesData?.dae?.memoryFormatted || '0 B' }}</span>
          </div>

          <div class="metric-item">
            <span class="m-label">{{ t('service.metric_cpu_time') }}</span>
            <span class="m-value mono">{{ (servicesData?.dae?.cpuTimeSeconds || 0).toFixed(2) }} s</span>
          </div>

          <div class="metric-item">
            <span class="m-label">{{ t('service.metric_version') }}</span>
            <span class="m-value mono version">{{ servicesData?.dae?.version || '-' }}</span>
          </div>

          <div class="metric-item">
            <span class="m-label">{{ t('service.metric_config') }}</span>
            <span class="m-value mono path" :title="servicesData?.dae?.configPath">{{ servicesData?.dae?.configPath || '-' }}</span>
          </div>
        </div>

        <!-- Collapsible Journal Logs Section -->
        <div class="logs-section">
          <div class="logs-header" @click="showDaeLogs = !showDaeLogs">
            <div class="logs-title-left">
              <Terminal :size="14" class="text-accent" />
              <span>{{ t('service.logs_title') }}</span>
              <span class="logs-tag">journalctl -u {{ servicesData?.dae?.name || 'dae' }}</span>
            </div>
            <div class="logs-header-actions" @click.stop>
              <button
                class="btn-icon-xs"
                @click="copyLogs('dae')"
                :title="t('service.logs_copy')"
              >
                <CheckCircle2 v-if="logsCopied === 'dae'" :size="13" class="text-success" />
                <Copy v-else :size="13" />
              </button>
              <button
                class="btn-icon-xs"
                :disabled="loadingDaeLogs"
                @click="fetchLogs('dae')"
                :title="t('service.logs_refresh')"
              >
                <RefreshCw :size="13" :class="{ spin: loadingDaeLogs }" />
              </button>
              <button class="btn-icon-xs" @click="showDaeLogs = !showDaeLogs">
                <component :is="showDaeLogs ? ChevronUp : ChevronDown" :size="14" />
              </button>
            </div>
          </div>

          <div v-if="showDaeLogs" class="logs-body">
            <div v-if="daeLogs.length === 0" class="logs-empty">
              <span>{{ t('service.logs_empty') }}</span>
            </div>
            <div v-else class="logs-console">
              <div v-for="(line, idx) in daeLogs" :key="idx" class="console-line">
                <span class="line-num">{{ idx + 1 }}</span>
                <span class="line-text">{{ line }}</span>
              </div>
            </div>
          </div>
        </div>
      </section>

      <!-- 2. WebUI Service Management Card -->
      <section class="service-card webui-card">
        <div class="card-header">
          <div class="card-identity">
            <div class="icon-avatar webui-avatar">
              <Server :size="22" />
            </div>
            <div>
              <div class="title-row">
                <h3>{{ t('service.webui_title') }} ({{ servicesData?.webui?.name || 'daex.service' }})</h3>
                <!-- Status Badge -->
                <span
                  class="badge-state"
                  :class="getStatusBadge(servicesData?.webui?.activeState || 'active').class"
                >
                  <span class="pulse-dot"></span>
                  {{ getStatusBadge(servicesData?.webui?.activeState || 'active').text }}
                </span>
                <!-- Autostart Badge -->
                <span
                  class="badge-autostart"
                  :class="servicesData?.webui?.unitFileState === 'enabled' ? 'enabled' : 'disabled'"
                >
                  {{ servicesData?.webui?.unitFileState === 'enabled' ? t('service.autostart_enabled') : t('service.autostart_disabled') }}
                </span>
              </div>
              <p class="desc">{{ t('service.webui_desc') }}</p>
            </div>
          </div>

          <!-- Actions Toolbar -->
          <div class="card-toolbar">
            <!-- Restart WebUI Button -->
            <button
              class="btn btn-action btn-restart"
              :disabled="actionLoading['webui:restart']"
              @click="executeAction('webui', 'restart')"
              :title="t('service.btn_restart_webui')"
            >
              <RotateCw :size="13" :class="{ spin: actionLoading['webui:restart'] }" />
              <span>{{ t('service.btn_restart_webui') }}</span>
            </button>

            <!-- Autostart Toggle -->
            <button
              v-if="servicesData?.webui?.unitFileState === 'enabled'"
              class="btn btn-secondary btn-sm"
              :disabled="actionLoading['webui:disable']"
              @click="executeAction('webui', 'disable')"
              :title="t('service.btn_autostart_disable')"
            >
              <Power :size="13" />
              <span>{{ t('service.btn_autostart_disable') }}</span>
            </button>
            <button
              v-else
              class="btn btn-secondary btn-sm"
              :disabled="actionLoading['webui:enable']"
              @click="executeAction('webui', 'enable')"
              :title="t('service.btn_autostart_enable')"
            >
              <Power :size="13" />
              <span>{{ t('service.btn_autostart_enable') }}</span>
            </button>
          </div>
        </div>

        <!-- Metrics Grid -->
        <div class="metrics-grid">
          <div class="metric-item">
            <span class="m-label">{{ t('service.metric_pid') }}</span>
            <span class="m-value mono highlight">{{ servicesData?.webui?.mainPid || '-' }}</span>
          </div>

          <div class="metric-item">
            <span class="m-label">{{ t('service.metric_listen') }}</span>
            <span class="m-value mono highlight">{{ servicesData?.webui?.listenAddr || '-' }}</span>
          </div>

          <div class="metric-item">
            <span class="m-label">{{ t('service.metric_uptime') }}</span>
            <span class="m-value">{{ servicesData?.webui?.uptime || '-' }}</span>
          </div>

          <div class="metric-item">
            <span class="m-label">{{ t('service.metric_memory') }}</span>
            <span class="m-value mono">{{ servicesData?.webui?.memoryFormatted || '-' }}</span>
          </div>

          <div class="metric-item">
            <span class="m-label">{{ t('service.metric_version') }}</span>
            <span class="m-value mono version">{{ servicesData?.webui?.version || '-' }}</span>
          </div>

          <div class="metric-item">
            <span class="m-label">{{ t('service.metric_arch') }}</span>
            <span class="m-value mono">
              {{ servicesData?.webui?.extra?.arch }}/{{ servicesData?.webui?.extra?.os }}
              <span class="tag-soft">({{ servicesData?.webui?.extra?.goVersion }})</span>
            </span>
          </div>
        </div>

        <!-- Collapsible WebUI Journal Logs Section -->
        <div class="logs-section">
          <div class="logs-header" @click="showWebuiLogs = !showWebuiLogs">
            <div class="logs-title-left">
              <Terminal :size="14" class="text-accent" />
              <span>{{ t('service.logs_title') }}</span>
              <span class="logs-tag">journalctl -u {{ servicesData?.webui?.name || 'daex' }}</span>
            </div>
            <div class="logs-header-actions" @click.stop>
              <button
                class="btn-icon-xs"
                @click="copyLogs('webui')"
                :title="t('service.logs_copy')"
              >
                <CheckCircle2 v-if="logsCopied === 'webui'" :size="13" class="text-success" />
                <Copy v-else :size="13" />
              </button>
              <button
                class="btn-icon-xs"
                :disabled="loadingWebuiLogs"
                @click="fetchLogs('webui')"
                :title="t('service.logs_refresh')"
              >
                <RefreshCw :size="13" :class="{ spin: loadingWebuiLogs }" />
              </button>
              <button class="btn-icon-xs" @click="showWebuiLogs = !showWebuiLogs">
                <component :is="showWebuiLogs ? ChevronUp : ChevronDown" :size="14" />
              </button>
            </div>
          </div>

          <div v-if="showWebuiLogs" class="logs-body">
            <div v-if="webuiLogs.length === 0" class="logs-empty">
              <span>{{ t('service.logs_empty') }}</span>
            </div>
            <div v-else class="logs-console">
              <div v-for="(line, idx) in webuiLogs" :key="idx" class="console-line">
                <span class="line-num">{{ idx + 1 }}</span>
                <span class="line-text">{{ line }}</span>
              </div>
            </div>
          </div>
        </div>
      </section>
    </main>

    <!-- Fullscreen Reconnect Overlay when Restarting WebUI -->
    <div v-if="restartingWebui" class="reconnect-overlay">
      <div class="reconnect-modal">
        <RefreshCw :size="36" class="spin reconnect-spinner" />
        <h3>{{ t('service.restarting_webui_title') }}</h3>
        <p>{{ t('service.restarting_webui_desc', { seconds: reconnectElapsed }) }}</p>
        <div class="reconnect-bar">
          <div class="bar-progress"></div>
        </div>
      </div>
    </div>

    <!-- Doctor Modal -->
    <div v-if="showDoctorModal" class="doctor-modal-backdrop" @click.self="showDoctorModal = false">
      <div class="doctor-modal-card">
        <div class="doctor-modal-header">
          <div class="modal-title-wrap">
            <Stethoscope :size="20" class="doctor-modal-icon" />
            <h3>{{ t('service.doctor_title') }}</h3>
          </div>
          <button class="btn-close" @click="showDoctorModal = false" :title="t('service.doctor_close')">
            <X :size="18" />
          </button>
        </div>

        <div class="doctor-modal-body">
          <div v-if="runningDoctor" class="doctor-loading">
            <RefreshCw :size="32" class="spin text-primary" />
            <p>{{ t('service.doctor_running') }}</p>
          </div>

          <div v-else-if="doctorReport" class="doctor-report-content">
            <!-- Summary Banner -->
            <div
              class="doctor-summary-banner"
              :class="`status-${doctorReport.status}`"
            >
              <div class="summary-left">
                <CheckCircle2 v-if="doctorReport.status === 'healthy'" :size="24" class="status-icon text-success" />
                <AlertTriangle v-else-if="doctorReport.status === 'warning'" :size="24" class="status-icon text-warning" />
                <AlertTriangle v-else :size="24" class="status-icon text-danger" />
                <div>
                  <div class="summary-status-text">
                    {{ doctorReport.status === 'healthy' ? t('service.doctor_healthy') : (doctorReport.status === 'warning' ? t('service.doctor_warning') : t('service.doctor_error')) }}
                  </div>
                  <div class="summary-subtitle">
                    {{ doctorReport.timestamp }}
                  </div>
                </div>
              </div>
              <div class="summary-counts">
                <span class="count-tag passed">✓ {{ doctorReport.summary.passed }}</span>
                <span v-if="doctorReport.summary.warning > 0" class="count-tag warning">⚠ {{ doctorReport.summary.warning }}</span>
                <span v-if="doctorReport.summary.failed > 0" class="count-tag failed">✕ {{ doctorReport.summary.failed }}</span>
              </div>
            </div>

            <!-- Checks List -->
            <div class="doctor-checks-list">
              <div
                v-for="item in doctorReport.checks"
                :key="item.id"
                class="doctor-check-item"
                :class="`item-${item.status}`"
              >
                <div class="item-status-icon">
                  <CheckCircle2 v-if="item.status === 'pass'" :size="16" class="text-success" />
                  <AlertTriangle v-else-if="item.status === 'warn'" :size="16" class="text-warning" />
                  <AlertTriangle v-else :size="16" class="text-danger" />
                </div>
                <div class="item-content">
                  <div class="item-header">
                    <span class="item-name">{{ item.name }}</span>
                    <span class="item-status-badge" :class="item.status">{{ item.status.toUpperCase() }}</span>
                  </div>
                  <div class="item-message">{{ item.message }}</div>
                  <div v-if="item.detail" class="item-detail">{{ item.detail }}</div>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div class="doctor-modal-footer">
          <div class="footer-left">
            <button
              class="btn btn-secondary btn-sm"
              :disabled="runningDoctor"
              @click="runSystemDoctor"
            >
              <RefreshCw :size="14" :class="{ spin: runningDoctor }" />
              <span>{{ t('service.doctor_refresh') }}</span>
            </button>
            <button
              v-if="doctorReport"
              class="btn btn-secondary btn-sm"
              @click="copyDoctorReport"
            >
              <CheckCircle2 v-if="doctorReportCopied" :size="14" class="text-success" />
              <Copy v-else :size="14" />
              <span>{{ doctorReportCopied ? t('service.doctor_copied') : t('service.doctor_copy') }}</span>
            </button>
          </div>
          <button class="btn btn-primary btn-sm" @click="showDoctorModal = false">
            {{ t('service.doctor_close') }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.service-page {
  display: flex;
  flex-direction: column;
  height: 100%;
  background: var(--bg-canvas);
  color: var(--text-2);
  overflow-y: auto;
}

/* Header */
.service-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: var(--topbar-h);
  padding: 8px var(--sp-4);
  background: var(--bg-canvas);
  border-bottom: 1px solid var(--border);
  flex-shrink: 0;
  gap: var(--sp-3);
  flex-wrap: wrap;
}

.header-left .page-title-badge {
  display: flex;
  align-items: center;
  gap: 12px;
}

.title-icon {
  color: var(--accent);
}

.header-left h2 {
  margin: 0;
  font-size: var(--fs-lg);
  font-weight: 600;
  color: var(--text-main);
}

.header-left .subtext {
  font-size: var(--fs-sm);
  color: var(--text-muted);
}

.header-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

/* Toast */
.toast-banner {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 24px;
  font-size: var(--fs-md);
  font-weight: 500;
  animation: slideDown 0.2s ease-out;
}

.toast-banner.success {
  background: color-mix(in srgb, var(--ok) 15%, transparent);
  color: var(--ok);
  border-bottom: 1px solid color-mix(in srgb, var(--ok) 30%, transparent);
}

.toast-banner.error {
  background: color-mix(in srgb, var(--err) 15%, transparent);
  color: var(--err);
  border-bottom: 1px solid color-mix(in srgb, var(--err) 30%, transparent);
}

@keyframes slideDown {
  from { opacity: 0; transform: translateY(-8px); }
  to { opacity: 1; transform: translateY(0); }
}

/* Content Area */
.service-content {
  padding: 20px 24px;
  display: flex;
  flex-direction: column;
  gap: 20px;
}

/* Service Card */
.service-card {
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 12px;
  overflow: hidden;
  box-shadow: 0 4px 6px -1px rgba(0, 0, 0, 0.15);
}

.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 18px 20px;
  border-bottom: 1px solid var(--border-color);
  flex-wrap: wrap;
  gap: 16px;
}

.card-identity {
  display: flex;
  align-items: center;
  gap: 14px;
}

.icon-avatar {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  border-radius: 10px;
}

.dae-avatar {
  background: color-mix(in srgb, var(--accent) 15%, transparent);
  color: var(--accent);
  border: 1px solid color-mix(in srgb, var(--accent) 30%, transparent);
}

.webui-avatar {
  background: color-mix(in srgb, var(--accent) 15%, transparent);
  color: var(--accent);
  border: 1px solid color-mix(in srgb, var(--accent) 30%, transparent);
}

.title-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.title-row h3 {
  margin: 0;
  font-size: var(--fs-lg);
  font-weight: 600;
  color: var(--text-main);
}

.desc {
  margin: 4px 0 0;
  font-size: var(--fs-sm);
  color: var(--text-muted);
}

/* Badges */
.badge-state {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 2px 8px;
  border-radius: 12px;
  font-size: var(--fs-xs);
  font-weight: 600;
}

.badge-state.status-active {
  background: color-mix(in srgb, var(--ok) 15%, transparent);
  color: var(--ok);
  border: 1px solid color-mix(in srgb, var(--ok) 30%, transparent);
}

.badge-state.status-inactive {
  background: color-mix(in srgb, var(--text-3) 15%, transparent);
  color: var(--text-3);
  border: 1px solid color-mix(in srgb, var(--text-3) 30%, transparent);
}

.badge-state.status-failed {
  background: color-mix(in srgb, var(--err) 15%, transparent);
  color: var(--err);
  border: 1px solid color-mix(in srgb, var(--err) 30%, transparent);
}

.badge-state.status-unknown {
  background: color-mix(in srgb, var(--text-3) 10%, transparent);
  color: var(--text-3);
}

.pulse-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
  animation: pulse 1.8s infinite;
}

@keyframes pulse {
  0% { opacity: 0.4; }
  50% { opacity: 1; }
  100% { opacity: 0.4; }
}

.badge-autostart {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: 12px;
  font-size: var(--fs-xs);
  font-weight: 500;
}

.badge-autostart.enabled {
  background: color-mix(in srgb, var(--accent) 12%, transparent);
  color: var(--accent);
  border: 1px solid color-mix(in srgb, var(--accent) 25%, transparent);
}

.badge-autostart.disabled {
  background: color-mix(in srgb, var(--text-3) 12%, transparent);
  color: var(--text-3);
  border: 1px solid color-mix(in srgb, var(--text-3) 25%, transparent);
}

/* Card Toolbar Actions */
.card-toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.btn-action {
  font-size: var(--fs-sm);
  font-weight: 500;
  padding: 6px 12px;
  border-radius: 6px;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
  transition: all 0.15s;
  border: 1px solid transparent;
}

.btn-start {
  background: color-mix(in srgb, var(--ok) 15%, transparent);
  color: var(--ok);
  border-color: color-mix(in srgb, var(--ok) 30%, transparent);
}

.btn-start:hover:not(:disabled) {
  background: var(--ok);
  color: var(--text-on-accent);
}

.btn-stop {
  background: color-mix(in srgb, var(--err) 12%, transparent);
  color: var(--err);
  border-color: color-mix(in srgb, var(--err) 30%, transparent);
}

.btn-stop:hover:not(:disabled) {
  background: var(--err);
  color: var(--text-on-accent);
}

.btn-restart {
  background: var(--accent);
  color: var(--text-on-accent);
}

.btn-restart:hover:not(:disabled) {
  background: var(--accent);
}

.btn-reload {
  background: var(--bg-input);
  color: var(--text-main);
  border-color: var(--border-color);
}

.btn-reload:hover:not(:disabled) {
  background: var(--border-color);
}

.v-divider {
  width: 1px;
  height: 20px;
  background: var(--border-color);
  margin: 0 4px;
}

/* Metrics Grid */
.metrics-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
  gap: 1px;
  background: var(--border-color);
  border-bottom: 1px solid var(--border-color);
}

.metric-item {
  background: var(--bg-card);
  padding: 14px 18px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.m-label {
  font-size: var(--fs-xs);
  font-weight: 500;
  color: var(--text-muted);
  text-transform: uppercase;
  letter-spacing: 0.3px;
}

.m-value {
  font-size: var(--fs-md);
  font-weight: 600;
  color: var(--text-main);
  word-break: break-word;
  white-space: normal;
  line-height: 1.4;
}

.m-value.highlight {
  color: var(--accent);
}

.m-value.version {
  color: var(--ok);
}

.m-value.path {
  font-size: var(--fs-sm);
  color: var(--text-3);
}

.tag-soft {
  font-size: var(--fs-xs);
  color: var(--text-3);
  margin-left: 4px;
}

/* Logs Section */
.logs-section {
  display: flex;
  flex-direction: column;
}

.logs-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 18px;
  background: rgba(0, 0, 0, 0.15);
  cursor: pointer;
  user-select: none;
  transition: background 0.15s;
}

.logs-header:hover {
  background: rgba(0, 0, 0, 0.25);
}

.logs-title-left {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: var(--fs-sm);
  font-weight: 600;
  color: var(--text-main);
}

.logs-tag {
  font-size: var(--fs-xs);
  font-family: var(--font-mono);
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--bg-input);
  color: var(--text-muted);
}

.logs-header-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.logs-body {
  border-top: 1px solid var(--border);
  background: var(--bg-code);
}

.logs-console {
  max-height: 240px;
  overflow-y: auto;
  padding: var(--sp-2) var(--sp-3);
  font-family: var(--font-mono);
  font-size: var(--fs-sm);
  line-height: var(--lh-sm);
  font-variant-ligatures: none;
}

.console-line {
  display: flex;
  align-items: baseline;
  gap: 10px;
  color: var(--text-2);
}

.console-line:hover {
  background: color-mix(in srgb, var(--text-1) 3%, transparent);
}

.line-num {
  font-size: var(--fs-xs);
  color: var(--text-3);
  width: 28px;
  text-align: right;
  flex-shrink: 0;
  user-select: none;
}

.line-text {
  flex: 1;
  word-break: break-all;
}

.logs-empty {
  padding: 24px;
  text-align: center;
  color: var(--text-muted);
  font-size: var(--fs-sm);
}

/* Reconnection Modal Overlay */
.reconnect-overlay {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.75);
  backdrop-filter: blur(6px);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: var(--z-modal);
}

.reconnect-modal {
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 12px;
  padding: 32px 36px;
  max-width: 440px;
  width: 90%;
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  box-shadow: 0 20px 40px rgba(0, 0, 0, 0.5);
}

.reconnect-spinner {
  color: var(--accent);
  margin-bottom: 16px;
}

.reconnect-modal h3 {
  margin: 0 0 8px;
  font-size: var(--fs-lg);
  color: var(--text-main);
}

.reconnect-modal p {
  margin: 0 0 20px;
  font-size: var(--fs-md);
  color: var(--text-muted);
  line-height: 1.5;
}

.reconnect-bar {
  width: 100%;
  height: 4px;
  background: var(--bg-input);
  border-radius: 2px;
  overflow: hidden;
}

.bar-progress {
  width: 100%;
  height: 100%;
  background: linear-gradient(90deg, var(--accent), var(--accent));
  animation: indeterminate 1.5s infinite ease-in-out;
}

@keyframes indeterminate {
  0% { transform: translateX(-100%); }
  100% { transform: translateX(100%); }
}

/* Helpers */
.mono {
  font-family: var(--font-mono);
}

.btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  border-radius: 6px;
  font-size: var(--fs-sm);
  font-weight: 500;
  cursor: pointer;
  border: 1px solid transparent;
  transition: all 0.15s;
}

.btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.btn.active {
  background: color-mix(in srgb, var(--accent) 20%, transparent);
  color: var(--accent);
  border-color: color-mix(in srgb, var(--accent) 40%, transparent);
}

.btn-sm {
  padding: 5px 10px;
  font-size: var(--fs-xs);
}

.btn-secondary {
  background: var(--bg-input);
  border-color: var(--border-color);
  color: var(--text-main);
}

.btn-secondary:hover:not(:disabled) {
  background: var(--border-color);
}

.btn-icon-xs {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border-radius: 4px;
  background: transparent;
  border: none;
  color: var(--text-muted);
  cursor: pointer;
}

.btn-icon-xs:hover:not(:disabled) {
  background: var(--bg-input);
  color: var(--text-main);
}

.text-accent {
  color: var(--accent);
}

.text-success {
  color: var(--ok);
}

.spin {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}

/* Light Theme Overrides */
[data-theme="light"] .service-page {
  background-color: var(--bg-hover) !important;
  color: var(--text-1) !important;
}

[data-theme="light"] .service-header {
  background-color: var(--bg-panel) !important;
  border-bottom-color: var(--border) !important;
}

[data-theme="light"] .header-left h2 {
  color: var(--text-1) !important;
}

[data-theme="light"] .service-card {
  background-color: var(--bg-panel) !important;
  border-color: var(--border) !important;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.05) !important;
}

[data-theme="light"] .card-header {
  border-bottom-color: var(--border) !important;
}

[data-theme="light"] .title-row h3 {
  color: var(--text-1) !important;
}

[data-theme="light"] .metrics-grid {
  background-color: var(--bg-hover) !important;
  border-bottom-color: var(--border) !important;
}

[data-theme="light"] .metric-item {
  background-color: var(--bg-panel) !important;
}

[data-theme="light"] .m-value {
  color: var(--text-1) !important;
}

[data-theme="light"] .logs-header {
  background-color: var(--bg-hover) !important;
}

[data-theme="light"] .logs-title-left {
  color: var(--text-1) !important;
}

[data-theme="light"] .logs-body {
  border-top-color: var(--border) !important;
  background-color: var(--bg-hover) !important;
}

[data-theme="light"] .console-line {
  color: var(--text-2) !important;
}

[data-theme="light"] .console-line:hover {
  background-color: var(--bg-hover) !important;
}

[data-theme="light"] .btn-reload {
  background-color: var(--bg-hover) !important;
  border-color: var(--border-strong) !important;
  color: var(--text-1) !important;
}

[data-theme="light"] .reconnect-modal {
  background-color: var(--bg-panel) !important;
  border-color: var(--border) !important;
}

[data-theme="light"] .reconnect-modal h3 {
  color: var(--text-1) !important;
}

/* Doctor Modal Styles */
.doctor-modal-backdrop {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.7);
  backdrop-filter: blur(4px);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: var(--z-modal);
  padding: 20px;
}

.doctor-modal-card {
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: 12px;
  width: 100%;
  max-width: 680px;
  max-height: 85vh;
  display: flex;
  flex-direction: column;
  box-shadow: 0 20px 25px -5px rgba(0, 0, 0, 0.5), 0 8px 10px -6px rgba(0, 0, 0, 0.5);
  overflow: hidden;
}

.doctor-modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 16px 20px;
  border-bottom: 1px solid var(--border);
}

.modal-title-wrap {
  display: flex;
  align-items: center;
  gap: 10px;
}

.doctor-modal-icon {
  color: var(--accent);
}

.doctor-modal-header h3 {
  margin: 0;
  font-size: var(--fs-lg);
  font-weight: 600;
  color: var(--text-1);
}

.btn-close {
  background: transparent;
  border: none;
  color: var(--text-3);
  cursor: pointer;
  padding: 4px;
  border-radius: 6px;
  display: flex;
  align-items: center;
  justify-content: center;
  transition: all 0.2s;
}

.btn-close:hover {
  background: color-mix(in srgb, var(--text-1) 10%, transparent);
  color: var(--text-1);
}

.doctor-modal-body {
  padding: 20px;
  overflow-y: auto;
  flex: 1;
}

.doctor-loading {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 40px 20px;
  gap: 16px;
  color: var(--text-3);
  font-size: var(--fs-lg);
}

.doctor-report-content {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.doctor-summary-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 16px;
  border-radius: 8px;
  border: 1px solid transparent;
}

.doctor-summary-banner.status-healthy {
  background: color-mix(in srgb, var(--ok) 10%, transparent);
  border-color: color-mix(in srgb, var(--ok) 30%, transparent);
}

.doctor-summary-banner.status-warning {
  background: color-mix(in srgb, var(--warn) 10%, transparent);
  border-color: color-mix(in srgb, var(--warn) 30%, transparent);
}

.doctor-summary-banner.status-error {
  background: color-mix(in srgb, var(--err) 10%, transparent);
  border-color: color-mix(in srgb, var(--err) 30%, transparent);
}

.summary-left {
  display: flex;
  align-items: center;
  gap: 12px;
}

.summary-status-text {
  font-weight: 600;
  font-size: var(--fs-lg);
  color: var(--text-1);
}

.summary-subtitle {
  font-size: var(--fs-sm);
  color: var(--text-3);
  margin-top: 2px;
}

.summary-counts {
  display: flex;
  gap: 6px;
}

.count-tag {
  font-size: var(--fs-sm);
  padding: 2px 8px;
  border-radius: 9999px;
  font-weight: 500;
}

.count-tag.passed {
  background: color-mix(in srgb, var(--ok) 20%, transparent);
  color: var(--ok);
}

.count-tag.warning {
  background: color-mix(in srgb, var(--warn) 20%, transparent);
  color: var(--warn);
}

.count-tag.failed {
  background: color-mix(in srgb, var(--err) 20%, transparent);
  color: var(--err);
}

.doctor-checks-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.doctor-check-item {
  display: flex;
  gap: 12px;
  padding: 12px 14px;
  border-radius: 8px;
  background: var(--bg-inset);
  border: 1px solid var(--border-strong);
  transition: all 0.2s;
}

.doctor-check-item.item-warn {
  border-color: color-mix(in srgb, var(--warn) 40%, transparent);
}

.doctor-check-item.item-fail {
  border-color: color-mix(in srgb, var(--err) 40%, transparent);
}

.item-status-icon {
  margin-top: 2px;
  flex-shrink: 0;
}

.item-content {
  flex: 1;
  min-width: 0;
}

.item-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 4px;
}

.item-name {
  font-weight: 600;
  font-size: var(--fs-lg);
  color: var(--text-1);
}

.item-status-badge {
  font-size: var(--fs-sm);
  padding: 1px 6px;
  border-radius: 4px;
  font-weight: 600;
  text-transform: uppercase;
}

.item-status-badge.pass,
.item-status-badge.ok {
  background: color-mix(in srgb, var(--ok) 15%, transparent);
  color: var(--ok);
}

.item-status-badge.warn {
  background: color-mix(in srgb, var(--warn) 15%, transparent);
  color: var(--warn);
}

.item-status-badge.fail {
  background: color-mix(in srgb, var(--err) 15%, transparent);
  color: var(--err);
}

.item-message {
  font-size: var(--fs-md);
  color: var(--text-2);
  line-height: 1.4;
}

.item-detail {
  font-size: var(--fs-sm);
  color: var(--text-3);
  margin-top: 4px;
  font-family: var(--font-mono);
  background: rgba(0, 0, 0, 0.2);
  padding: 4px 8px;
  border-radius: 4px;
  word-break: break-all;
}

.doctor-modal-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 20px;
  border-top: 1px solid var(--border);
  background: color-mix(in srgb, var(--bg-panel) 60%, transparent);
}

.footer-left {
  display: flex;
  gap: 8px;
}

/* Light Theme Overrides for Doctor Modal */
[data-theme="light"] .doctor-modal-card {
  background: var(--bg-panel) !important;
  border-color: var(--border) !important;
  box-shadow: 0 20px 25px -5px rgba(0, 0, 0, 0.1), 0 8px 10px -6px rgba(0, 0, 0, 0.05);
}

[data-theme="light"] .doctor-modal-header {
  border-bottom-color: var(--border) !important;
}

[data-theme="light"] .doctor-modal-header h3 {
  color: var(--text-1) !important;
}

[data-theme="light"] .btn-close {
  color: var(--text-3) !important;
}

[data-theme="light"] .btn-close:hover {
  background: var(--bg-hover) !important;
  color: var(--text-1) !important;
}

[data-theme="light"] .summary-status-text {
  color: var(--text-1) !important;
}

[data-theme="light"] .doctor-check-item {
  background: var(--bg-hover) !important;
  border-color: var(--border) !important;
}

[data-theme="light"] .item-name {
  color: var(--text-1) !important;
}

[data-theme="light"] .item-message {
  color: var(--text-2) !important;
}

[data-theme="light"] .item-detail {
  background: var(--bg-hover) !important;
  color: var(--text-3) !important;
}

[data-theme="light"] .doctor-modal-footer {
  border-top-color: var(--border) !important;
  background: var(--bg-hover) !important;
}
</style>
