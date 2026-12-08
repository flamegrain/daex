<script setup lang="ts">
import { ref, onMounted, onUnmounted, watchEffect, nextTick } from 'vue'
import { apiFetch } from '../utils/apiClient'
import {
  ArrowUpCircle,
  RefreshCw,
  CheckCircle2,
  AlertCircle,
  DownloadCloud,
  FileCode2,
  Database,
  Terminal,
  Cpu,
  Clock,
  Layers,
  ChevronDown,
  ChevronUp,
  ShieldCheck,
  HardDrive,
  Sparkles,
  ListFilter,
  Globe,
  ExternalLink,
  Upload,
  X
} from 'lucide-vue-next'
import { t, isSystemUpdating } from '../composables/useSettings'
import { askConfirm } from '../composables/useToast'

interface DaeInfo {
  currentVersion: string
  latestVersion: string
  hasUpdate: boolean
  releaseName: string
  publishedAt: string
  changelog: string
  downloadUrl: string
  arch: string
  source?: string
  checkError?: string
}

interface RuleItem {
  name: string
  path: string
  size: string
  sizeBytes: number
  modTime: string
  latestTag: string
  publishedAt: string
  downloadUrl: string
  hasUpdate: boolean
}

interface RuleListItem {
  id: string
  name: string
  type: string
  fileName: string
  path: string
  sourceUrl: string
  size: string
  sizeBytes: number
  entriesCount: number
  lastUpdated: string
  status: string
  description: string
}

interface UpdateOverview {
  dae: DaeInfo
  daex?: DaeInfo
  rules: Record<string, RuleItem>
  checkedAt: string
}

const loading = ref(true)
const updatingDae = ref(false)
const daeUpdatePercent = ref(0)
const daeUpdatePhase = ref('')
const daeUpdateResult = ref<{ success: boolean; message: string } | null>(null)
const consoleBoxRef = ref<HTMLDivElement | null>(null)
let daePollTimer: ReturnType<typeof setInterval> | null = null
const updatingDaex = ref(false)
const uploadingDae = ref(false)
const daeFileInput = ref<HTMLInputElement | null>(null)
const updatingRules = ref(false)
const updatingSingleRule = ref<string | null>(null)
const geoProfile = ref<'full' | 'lite'>('full')
const geoLowMemMode = ref(false)
const savingGeoProfile = ref(false)
const updatingTemplates = ref(false)
const showChangelog = ref(true)

const ruleLists = ref<RuleListItem[]>([])
const loadingRuleLists = ref(false)
const updatingAllLists = ref(false)
const updatingListId = ref<string | null>(null)
const listUpdateNotification = ref<string | null>(null)
const listUpdateError = ref<boolean>(false)

const templateMeta = ref({
  version: '2026.10.07',
  updatedAt: '-',
  count: 12
})

const overview = ref<UpdateOverview>({
  dae: {
    currentVersion: '...',
    latestVersion: '...',
    hasUpdate: false,
    releaseName: '',
    publishedAt: '',
    changelog: '',
    downloadUrl: '',
    arch: 'amd64'
  },
  daex: {
    currentVersion: '...',
    latestVersion: '...',
    hasUpdate: false,
    releaseName: '',
    publishedAt: '',
    changelog: '',
    downloadUrl: '',
    arch: 'amd64'
  },
  rules: {
    geoip: {
      name: 'geoip.dat',
      path: '/usr/local/share/dae/geoip.dat',
      size: '-',
      sizeBytes: 0,
      modTime: '-',
      latestTag: '-',
      publishedAt: '-',
      downloadUrl: '',
      hasUpdate: false
    },
    geosite: {
      name: 'geosite.dat',
      path: '/usr/local/share/dae/geosite.dat',
      size: '-',
      sizeBytes: 0,
      modTime: '-',
      latestTag: '-',
      publishedAt: '-',
      downloadUrl: '',
      hasUpdate: false
    }
  },
  checkedAt: '-'
})

const executionLogs = ref<string[]>([])

async function fetchLocalVersions() {
  try {
    const res = await apiFetch('/api/dae/status')
    if (!res.ok) return
    const st = await res.json()
    const daeVer = st.installedVersion || st.runningVersion || (st.version ? String(st.version).replace(/^dae version\s+/i, '').trim() : '')
    if (daeVer && overview.value.dae.currentVersion === '...') {
      overview.value.dae.currentVersion = daeVer
    }
    if (st.daexVersion && overview.value.daex && overview.value.daex.currentVersion === '...') {
      overview.value.daex.currentVersion = st.daexVersion
    }
  } catch {
    // non-fatal, /api/update/check will still populate full overview
  }
}

async function fetchUpdateCheck(force = false) {
  loading.value = true
  try {
    const url = force ? '/api/update/check?force=1' : '/api/update/check'
    const res = await apiFetch(url)
    if (res.ok) {
      overview.value = await res.json()
    }
  } catch (e) {
    console.error('Fetch update check failed:', e)
  } finally {
    loading.value = false
  }
}

function scrollLogsToBottom() {
  nextTick(() => {
    if (consoleBoxRef.value) {
      consoleBoxRef.value.scrollTop = consoleBoxRef.value.scrollHeight
    }
  })
}

function stopDaePolling() {
  if (daePollTimer) {
    clearInterval(daePollTimer)
    daePollTimer = null
  }
}

async function pollDaeUpdateProgress() {
  try {
    const res = await apiFetch('/api/update/dae/progress')
    if (!res.ok) return
    const job = await res.json()
    if (Array.isArray(job.logs) && job.logs.length > 0) {
      executionLogs.value = job.logs
      scrollLogsToBottom()
    }
    daeUpdatePercent.value = typeof job.percent === 'number' ? job.percent : daeUpdatePercent.value
    daeUpdatePhase.value = job.phase || daeUpdatePhase.value

    if (job.running) {
      updatingDae.value = true
    } else if (job.done) {
      stopDaePolling()
      updatingDae.value = false
      const msg = job.message || (job.success ? t('update.dae.success') : t('update.dae.failed'))
      daeUpdateResult.value = { success: Boolean(job.success), message: msg }
      listUpdateError.value = !job.success
      listUpdateNotification.value = msg
      await fetchUpdateCheck(true)
    }
  } catch (e) {
    console.error('Poll dae update progress failed:', e)
  }
}

async function triggerDaeUpdate() {
  if (updatingDae.value) return
  updatingDae.value = true
  daeUpdateResult.value = null
  daeUpdatePercent.value = 5
  daeUpdatePhase.value = t('update.dae.starting')
  executionLogs.value = [
    t('update.log_prepare_dae', { time: new Date().toLocaleTimeString(), version: overview.value.dae.latestVersion })
  ]
  scrollLogsToBottom()

  try {
    const res = await apiFetch('/api/update/dae', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        downloadUrl: overview.value.dae.downloadUrl,
        async: true
      })
    })
    if (!res.ok) {
      const errData = await res.json().catch(() => ({}))
      const msg = errData.error || `启动更新请求失败 (HTTP ${res.status})`
      updatingDae.value = false
      daeUpdatePercent.value = 0
      daeUpdatePhase.value = ''
      daeUpdateResult.value = { success: false, message: msg }
      listUpdateError.value = true
      listUpdateNotification.value = msg
      executionLogs.value.push(`[${new Date().toLocaleTimeString()}] ❌ ${msg}`)
      scrollLogsToBottom()
      return
    }
    stopDaePolling()
    await pollDaeUpdateProgress()
    daePollTimer = setInterval(pollDaeUpdateProgress, 800)
  } catch (e: any) {
    const msg = t('update.log_req_failed', { error: e?.message || e })
    updatingDae.value = false
    daeUpdatePercent.value = 0
    daeUpdatePhase.value = ''
    daeUpdateResult.value = { success: false, message: msg }
    listUpdateError.value = true
    listUpdateNotification.value = msg
    executionLogs.value.push(msg)
    scrollLogsToBottom()
  }
}

async function triggerDaexUpdate() {
  if (updatingDaex.value) return
  if (!(await askConfirm(t('update.daex.confirm_msg'), t('update.daex.confirm_title')))) return
  updatingDaex.value = true
  executionLogs.value = [
    t('update.daex.log_prepare', { time: new Date().toLocaleTimeString(), version: overview.value.daex?.latestVersion || 'latest' })
  ]
  try {
    const res = await apiFetch('/api/update/daex', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        downloadUrl: overview.value.daex?.downloadUrl || ''
      })
    })
    const result = await res.json()
    if (result.logs && Array.isArray(result.logs)) {
      executionLogs.value = result.logs
    }
    listUpdateError.value = !result.success
    listUpdateNotification.value = result.message || (result.success ? t('update.daex.success') : t('update.daex.failed'))
    if (result.success) {
      setTimeout(() => window.location.reload(), 3500)
    }
  } catch (e: any) {
    listUpdateError.value = true
    const errText = t('update.log_req_failed', { error: e?.message || e })
    listUpdateNotification.value = errText
    executionLogs.value.push(errText)
  } finally {
    updatingDaex.value = false
  }
}

function triggerDaeUploadSelect() {
  if (uploadingDae.value || updatingDae.value) return
  daeFileInput.value?.click()
}

async function handleDaeFileUpload(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  input.value = ''

  uploadingDae.value = true
  executionLogs.value = [
    `[${new Date().toLocaleTimeString()}] 🚀 正在上传本地安装包: ${file.name} (${(file.size / 1024 / 1024).toFixed(2)} MB)...`
  ]

  try {
    const formData = new FormData()
    formData.append('file', file)
    const res = await apiFetch('/api/update/dae/upload', {
      method: 'POST',
      body: formData
    })
    const result = await res.json()
    if (result.logs && Array.isArray(result.logs)) {
      executionLogs.value = result.logs
    }
    listUpdateError.value = !result.success
    listUpdateNotification.value = result.message || (result.success ? t('update.dae.upload_success') : t('update.dae.upload_failed'))
    setTimeout(() => {
      listUpdateNotification.value = null
    }, 7000)
    if (result.success) {
      await fetchUpdateCheck(true)
    }
  } catch (e: any) {
    listUpdateError.value = true
    listUpdateNotification.value = t('update.log_req_failed', { error: e?.message || e })
    executionLogs.value.push(t('update.log_req_failed', { error: e?.message || e }))
  } finally {
    uploadingDae.value = false
  }
}

async function fetchGeoDataProfile() {
  try {
    const res = await apiFetch('/api/update/geodata-profile')
    if (res.ok) {
      const data = await res.json()
      geoProfile.value = data.profile === 'lite' ? 'lite' : 'full'
      geoLowMemMode.value = Boolean(data.lowMemMode)
    }
  } catch {
    // non-fatal
  }
}

async function selectGeoDataProfile(next: 'full' | 'lite') {
  if (savingGeoProfile.value || geoProfile.value === next) return
  savingGeoProfile.value = true
  try {
    const res = await apiFetch('/api/update/geodata-profile', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ profile: next })
    })
    if (res.ok) {
      geoProfile.value = next
      listUpdateError.value = false
      listUpdateNotification.value = t('update.rules.profile_saved', {
        profile: next === 'lite' ? t('update.rules.profile_lite') : t('update.rules.profile_full')
      })
      setTimeout(() => {
        listUpdateNotification.value = null
      }, 4500)
    }
  } catch (e: any) {
    listUpdateError.value = true
    listUpdateNotification.value = t('update.log_req_failed', { error: e?.message || e })
  } finally {
    savingGeoProfile.value = false
  }
}

async function triggerRulesUpdate(types: string[] = []) {
  if (updatingRules.value) return
  updatingRules.value = true
  executionLogs.value = [
    t('update.log_prepare_rules', { time: new Date().toLocaleTimeString(), types: types.length ? types.join(', ') : 'geoip, geosite' })
  ]

  try {
    const res = await apiFetch('/api/update/rules', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ types, profile: geoProfile.value })
    })
    if (res.ok) {
      const result = await res.json()
      if (result.logs && Array.isArray(result.logs)) {
        executionLogs.value = result.logs
      }
      listUpdateError.value = !result.success
      listUpdateNotification.value = result.message || (result.success ? t('update.rules.success') : t('update.rules.failed'))
      setTimeout(() => {
        listUpdateNotification.value = null
      }, 7000)
      await fetchUpdateCheck(true)
    }
  } catch (e: any) {
    listUpdateError.value = true
    listUpdateNotification.value = t('update.log_update_failed', { error: e?.message || e })
    executionLogs.value.push(t('update.log_update_failed', { error: e?.message || e }))
  } finally {
    updatingRules.value = false
    updatingSingleRule.value = null
  }
}

function updateSingle(name: string) {
  updatingSingleRule.value = name
  triggerRulesUpdate([name])
}

async function fetchTemplateInfo() {
  try {
    const res = await apiFetch('/api/routing/templates')
    if (res.ok) {
      const data = await res.json()
      templateMeta.value = {
        version: data.version || '2026.10.07',
        updatedAt: data.updatedAt || '-',
        count: data.templates?.length || 0
      }
    }
  } catch (e) {
    console.error('Fetch template info error:', e)
  }
}

async function triggerTemplatesUpdate() {
  updatingTemplates.value = true
  executionLogs.value = [t('update.log_prepare_tmpl', { time: new Date().toLocaleTimeString() })]
  try {
    const res = await apiFetch('/api/routing/templates/update', { method: 'POST' })
    const data = await res.json()
    if (data.logs) {
      executionLogs.value = data.logs
    }
    if (res.ok && data.success) {
      await fetchTemplateInfo()
    }
  } catch (err: any) {
    executionLogs.value.push(t('update.log_tmpl_failed', { error: err.message }))
  } finally {
    updatingTemplates.value = false
  }
}

async function fetchRuleLists() {
  loadingRuleLists.value = true
  try {
    const res = await apiFetch('/api/update/rule-lists')
    if (res.ok) {
      const data = await res.json()
      ruleLists.value = data.lists || []
    }
  } catch (err) {
    console.error('Fetch rule lists error:', err)
  } finally {
    loadingRuleLists.value = false
  }
}

async function triggerRuleListUpdate(listId?: string) {
  if (listId) {
    updatingListId.value = listId
  } else {
    updatingAllLists.value = true
  }

  const targetName = listId ? (ruleLists.value.find(l => l.id === listId)?.name || listId) : '全部规则列表'
  executionLogs.value = [
    `[${new Date().toLocaleTimeString()}] 🚀 准备开始执行规则更新: ${targetName}...`
  ]

  try {
    const res = await apiFetch('/api/update/rule-lists', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ listId: listId || '' })
    })
    const data = await res.json()
    if (data.logs && Array.isArray(data.logs)) {
      executionLogs.value = data.logs
    }
    if (res.ok && data.ok) {
      listUpdateError.value = false
      listUpdateNotification.value = data.message || `更新成功！更新时间: ${data.updatedAt}，已更新 ${data.entriesCount} 条数据`
      setTimeout(() => {
        listUpdateNotification.value = null
      }, 7000)
      await fetchRuleLists()
    } else {
      listUpdateError.value = true
      listUpdateNotification.value = data.error || '更新失败'
    }
  } catch (err: any) {
    executionLogs.value.push(`[${new Date().toLocaleTimeString()}] ❌ 规则列表更新请求异常: ${err.message}`)
  } finally {
    updatingListId.value = null
    updatingAllLists.value = false
  }
}

function handleBeforeUnload(e: BeforeUnloadEvent) {
  if (isSystemUpdating.value) {
    e.preventDefault()
    e.returnValue = t('update.leave_warning')
  }
}

watchEffect(() => {
  isSystemUpdating.value = Boolean(
    updatingDae.value ||
    uploadingDae.value ||
    updatingDaex.value ||
    updatingRules.value ||
    updatingAllLists.value ||
    updatingListId.value !== null ||
    updatingTemplates.value
  )
})

onMounted(async () => {
  window.addEventListener('beforeunload', handleBeforeUnload)
  fetchLocalVersions()
  fetchUpdateCheck(false)
  fetchGeoDataProfile()
  fetchTemplateInfo()
  fetchRuleLists()
  // Resume live progress display if a dae update job is already running on backend
  try {
    const res = await apiFetch('/api/update/dae/progress')
    if (res.ok) {
      const job = await res.json()
      if (job.running) {
        updatingDae.value = true
        daeUpdatePercent.value = job.percent || 10
        daeUpdatePhase.value = job.phase || t('update.dae.running')
        if (Array.isArray(job.logs) && job.logs.length > 0) {
          executionLogs.value = job.logs
          scrollLogsToBottom()
        }
        stopDaePolling()
        daePollTimer = setInterval(pollDaeUpdateProgress, 800)
      }
    }
  } catch (_) {
    // ignore
  }
})

onUnmounted(() => {
  stopDaePolling()
  window.removeEventListener('beforeunload', handleBeforeUnload)
  isSystemUpdating.value = false
})
</script>

<template>
  <div class="update-view">
    <!-- Top Header -->
    <header class="update-header">
      <div class="header-left">
        <div class="title-row">
          <ArrowUpCircle :size="22" class="header-icon" />
          <h2>{{ t('update.title') }}</h2>
        </div>
        <p class="subtitle">{{ t('update.subtitle') }}</p>
      </div>

      <div class="header-actions">
        <button
          class="action-btn primary"
          :disabled="loading"
          @click="() => fetchUpdateCheck(true)"
        >
          <RefreshCw :size="14" :class="{ spin: loading }" />
          <span>{{ loading ? t('update.checking') : t('update.check') }}</span>
        </button>
      </div>
    </header>

    <main class="update-content">
      <!-- Notification banner for rule list update -->
      <div v-if="listUpdateNotification" class="update-notification-banner" :class="{ 'is-error': listUpdateError }">
        <div class="banner-left">
          <AlertCircle v-if="listUpdateError" :size="18" class="text-danger" />
          <CheckCircle2 v-else :size="18" class="text-success" />
          <span>{{ listUpdateNotification }}</span>
        </div>
        <button class="btn-close-sm" @click="listUpdateNotification = null">
          <X :size="14" />
        </button>
      </div>

      <!-- Section 1: dae Core Binary -->
      <section class="update-card">
        <div class="card-top">
          <div class="card-title">
            <Cpu :size="18" class="card-icon" />
            <h3>{{ t('update.dae.card_title') }}</h3>
          </div>

          <div class="status-badge-group">
            <span v-if="overview.dae.source && overview.dae.source !== 'offline' && overview.dae.source !== 'offline_cache'" class="source-pill">
              <ShieldCheck :size="12" />
              <span>{{ overview.dae.source === 'mirror' ? t('update.dae.source_mirror') : (overview.dae.source === 'web_redirect' ? t('update.dae.source_redirect') : t('update.dae.source_api')) }}</span>
            </span>

            <div
              class="status-badge"
              :class="{
                update: overview.dae.hasUpdate,
                offline: !overview.dae.hasUpdate && !!overview.dae.checkError,
                latest: !overview.dae.hasUpdate && !overview.dae.checkError
              }"
            >
              <component :is="(overview.dae.hasUpdate || overview.dae.checkError) ? AlertCircle : CheckCircle2" :size="14" />
              <span>{{ overview.dae.hasUpdate ? t('update.dae.has_update') : (overview.dae.checkError ? t('update.dae.offline') : t('update.dae.is_latest')) }}</span>
            </div>
          </div>
        </div>

        <div v-if="overview.dae.checkError" class="check-error-banner">
          <AlertCircle :size="15" />
          <span>{{ overview.dae.checkError }}</span>
        </div>

        <!-- Metric Grid -->
        <div class="meta-grid">
          <div class="meta-item">
            <span class="meta-lbl">{{ t('update.dae.curr_ver') }}</span>
            <span class="meta-val mono bold">{{ overview.dae.currentVersion }}</span>
          </div>

          <div class="meta-item">
            <span class="meta-lbl">{{ t('update.dae.latest_ver') }}</span>
            <span class="meta-val mono bold" :class="{ highlight: overview.dae.hasUpdate }">
              {{ overview.dae.latestVersion }}
            </span>
          </div>

          <div class="meta-item">
            <span class="meta-lbl">{{ t('update.dae.arch') }}</span>
            <span class="meta-val mono">{{ overview.dae.arch }}</span>
          </div>

          <div class="meta-item">
            <span class="meta-lbl">{{ t('update.dae.pub_date') }}</span>
            <span class="meta-val">{{ overview.dae.publishedAt || '-' }}</span>
          </div>
        </div>

        <!-- Action bar -->
        <div class="card-action-bar">
          <button
            class="btn-upgrade"
            :disabled="updatingDae || uploadingDae"
            @click="triggerDaeUpdate"
          >
            <DownloadCloud :size="14" :class="{ spin: updatingDae }" />
            <span>{{ updatingDae ? t('update.dae.upgrading') : t('update.dae.upgrade_btn') }}</span>
          </button>

          <button
            class="action-btn secondary"
            :disabled="updatingDae || uploadingDae"
            @click="triggerDaeUploadSelect"
          >
            <Upload :size="14" :class="{ spin: uploadingDae }" />
            <span>{{ uploadingDae ? t('update.dae.uploading') : t('update.dae.upload_btn') }}</span>
          </button>

          <input
            ref="daeFileInput"
            type="file"
            accept=".zip,application/zip,application/octet-stream"
            style="display: none"
            @change="handleDaeFileUpload"
          />
        </div>

        <!-- Inline Live Progress Bar while updating dae -->
        <div v-if="updatingDae" class="dae-progress-box">
          <div class="dae-progress-header">
            <span class="dae-progress-phase">
              <RefreshCw :size="13" class="spin" />
              {{ daeUpdatePhase || t('update.dae.running') }}
            </span>
            <span class="dae-progress-pct mono">{{ daeUpdatePercent }}%</span>
          </div>
          <div class="dae-progress-track">
            <div class="dae-progress-fill" :style="{ width: daeUpdatePercent + '%' }"></div>
          </div>
        </div>

        <!-- Inline Update Result Banner (Success / Failure) -->
        <div
          v-if="daeUpdateResult"
          class="dae-result-banner"
          :class="daeUpdateResult.success ? 'is-success' : 'is-error'"
        >
          <div class="dae-result-left">
            <CheckCircle2 v-if="daeUpdateResult.success" :size="16" />
            <AlertCircle v-else :size="16" />
            <span>{{ daeUpdateResult.message }}</span>
          </div>
          <button class="btn-close-sm" @click="daeUpdateResult = null">
            <X :size="13" />
          </button>
        </div>

        <!-- Changelog Accordion -->
        <div class="changelog-box">
          <div class="changelog-header" @click="showChangelog = !showChangelog">
            <div class="cl-title">
              <FileCode2 :size="15" />
              <span>{{ t('update.dae.changelog') }}</span>
            </div>
            <button class="toggle-btn">
              <component :is="showChangelog ? ChevronUp : ChevronDown" :size="14" />
            </button>
          </div>

          <div v-if="showChangelog" class="changelog-body mono">
            <pre v-if="overview.dae.changelog">{{ overview.dae.changelog }}</pre>
            <div v-else class="empty-cl">{{ t('update.dae.no_changelog') }}</div>
          </div>
        </div>
      </section>

      <!-- Section 1.5: daeX Console Self-Update -->
      <section v-if="overview.daex" class="update-card">
        <div class="card-top">
          <div class="card-title">
            <Sparkles :size="18" class="card-icon" />
            <h3>{{ t('update.daex.card_title') }}</h3>
          </div>
          <div class="status-badge-group">
            <div
              class="status-badge"
              :class="{
                update: overview.daex.hasUpdate,
                offline: !overview.daex.hasUpdate && !!overview.daex.checkError,
                latest: !overview.daex.hasUpdate && !overview.daex.checkError
              }"
            >
              <component :is="(overview.daex.hasUpdate || overview.daex.checkError) ? AlertCircle : CheckCircle2" :size="14" />
              <span>{{ overview.daex.hasUpdate ? t('update.dae.has_update') : (overview.daex.checkError ? t('update.dae.offline') : t('update.dae.is_latest')) }}</span>
            </div>
          </div>
        </div>

        <div class="meta-grid">
          <div class="meta-item">
            <span class="meta-lbl">{{ t('update.dae.curr_ver') }}</span>
            <span class="meta-val mono bold">{{ overview.daex.currentVersion }}</span>
          </div>
          <div class="meta-item">
            <span class="meta-lbl">{{ t('update.dae.latest_ver') }}</span>
            <span class="meta-val mono bold" :class="{ highlight: overview.daex.hasUpdate }">
              {{ overview.daex.latestVersion }}
            </span>
          </div>
          <div class="meta-item">
            <span class="meta-lbl">{{ t('update.dae.arch') }}</span>
            <span class="meta-val mono">{{ overview.daex.arch }}</span>
          </div>
          <div class="meta-item">
            <span class="meta-lbl">{{ t('update.dae.pub_date') }}</span>
            <span class="meta-val">{{ overview.daex.publishedAt || '-' }}</span>
          </div>
        </div>

        <div class="card-action-bar">
          <button
            class="btn-upgrade"
            :disabled="updatingDaex"
            @click="triggerDaexUpdate"
          >
            <DownloadCloud :size="14" :class="{ spin: updatingDaex }" />
            <span>{{ updatingDaex ? t('update.daex.upgrading') : t('update.daex.upgrade_btn') }}</span>
          </button>
        </div>
      </section>

      <!-- Section 2: geosite and geoip dat databases -->
      <section class="update-card">
        <div class="card-top">
          <div class="card-title">
            <Database :size="18" class="card-icon rules-icon" />
            <div>
              <h3>{{ t('update.rules.card_title') }}</h3>
              <p class="card-sub">{{ t('update.rules.subtitle') }}</p>
            </div>
          </div>

          <button
            class="action-btn secondary"
            :disabled="updatingRules"
            @click="triggerRulesUpdate()"
          >
            <DownloadCloud :size="14" :class="{ spin: updatingRules }" />
            <span>{{ updatingRules ? t('update.rules.updating') : t('update.rules.update_all') }}</span>
          </button>
        </div>

        <!-- GeoData Profile Switcher: Full (~28MB) vs Lite (~1.5MB for 256MB-512MB routers) -->
        <div class="geodata-profile-bar">
          <div class="geodata-profile-info">
            <span class="geodata-profile-label">{{ t('update.rules.profile_label') }}</span>
            <span class="geodata-profile-hint">
              {{ t('update.rules.profile_hint') }}
              <span v-if="geoLowMemMode" class="geodata-lowmem-tag">{{ t('update.rules.profile_low_mem_rec') }}</span>
            </span>
          </div>
          <div class="geodata-profile-seg" role="radiogroup">
            <button
              type="button"
              class="geodata-seg-btn"
              :class="{ active: geoProfile === 'full' }"
              :disabled="savingGeoProfile || updatingRules"
              @click="selectGeoDataProfile('full')"
            >
              {{ t('update.rules.profile_full') }}
            </button>
            <button
              type="button"
              class="geodata-seg-btn"
              :class="{ active: geoProfile === 'lite' }"
              :disabled="savingGeoProfile || updatingRules"
              @click="selectGeoDataProfile('lite')"
            >
              {{ t('update.rules.profile_lite') }}
            </button>
          </div>
        </div>

        <!-- Rules Table -->
        <div class="table-wrap">
          <table class="rules-table">
            <thead>
              <tr>
                <th style="width: 140px">{{ t('update.rules.file_name') }}</th>
                <th style="width: 25%">{{ t('update.rules.path') }}</th>
                <th style="width: 100px">{{ t('update.rules.size') }}</th>
                <th style="width: 160px">{{ t('update.rules.mod_time') }}</th>
                <th style="width: 130px">{{ t('update.rules.latest_tag') }}</th>
                <th style="width: 110px">{{ t('update.rules.status') }}</th>
                <th style="width: 90px; text-align: right">{{ t('update.rules.action') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(rule, key) in overview.rules" :key="key">
                <td>
                  <div class="rule-name-box">
                    <Database :size="14" class="rule-icon" />
                    <strong class="mono">{{ rule.name }}</strong>
                  </div>
                </td>

                <td class="path-cell mono" :title="rule.path">
                  {{ rule.path }}
                </td>

                <td class="mono">{{ rule.size }}</td>

                <td>{{ rule.modTime }}</td>

                <td class="mono">{{ rule.latestTag || '-' }}</td>

                <td>
                  <span v-if="rule.hasUpdate" class="pill update">
                    <AlertCircle :size="12" /> {{ t('update.rules.has_update') }}
                  </span>
                  <span v-else class="pill latest">
                    <CheckCircle2 :size="12" /> {{ t('update.rules.up_to_date') }}
                  </span>
                </td>

                <td style="text-align: right">
                  <button
                    class="btn-sm"
                    :disabled="updatingSingleRule === key || updatingRules"
                    @click="updateSingle(String(key))"
                  >
                    <RefreshCw :size="12" :class="{ spin: updatingSingleRule === key }" />
                    <span>{{ updatingSingleRule === key ? t('update.rules.updating') : t('update.rules.update_single') }}</span>
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <!-- Section: Routing & URL Rule Lists (gfwlist, chnroute, chnroute6, direct_list) -->
      <section class="update-card">
        <div class="card-top">
          <div class="card-title">
            <ListFilter :size="18" class="card-icon rule-icon" />
            <div>
              <h3>{{ t('update.rule_lists_title') }}</h3>
              <p class="card-sub">{{ t('update.rule_lists_sub') }}</p>
            </div>
          </div>

          <button
            class="action-btn secondary"
            :disabled="updatingAllLists || updatingListId !== null"
            @click="triggerRuleListUpdate()"
            :title="t('update.btn_update_all_lists')"
          >
            <DownloadCloud :size="14" :class="{ spin: updatingAllLists }" />
            <span>{{ updatingAllLists ? t('update.list_updating') : t('update.btn_update_all_lists') }}</span>
          </button>
        </div>

        <div class="rules-table-box">
          <table class="rules-table">
            <thead>
              <tr>
                <th style="width: 220px">{{ t('update.list_name') }}</th>
                <th style="width: 110px">{{ t('update.list_type') }}</th>
                <th>{{ t('update.list_url') }}</th>
                <th style="width: 130px">{{ t('update.list_entries') }}</th>
                <th style="width: 90px">{{ t('update.list_size') }}</th>
                <th style="width: 160px">{{ t('update.list_mod') }}</th>
                <th style="text-align: right; width: 100px">{{ t('update.list_action') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="item in ruleLists" :key="item.id">
                <td class="bold name-cell">
                  <div class="list-title-cell">
                    <span class="list-name">{{ item.name }}</span>
                    <span class="list-desc">{{ item.description }}</span>
                  </div>
                </td>

                <td>
                  <span class="type-pill" :class="item.type">
                    {{ item.type === 'domain' ? t('update.type_domain') : (item.type === 'ipv4_cidr' ? t('update.type_ipv4') : (item.type === 'ipv6_cidr' ? t('update.type_ipv6') : t('update.type_url'))) }}
                  </span>
                </td>

                <td class="url-cell mono" :title="item.sourceUrl">
                  <a :href="item.sourceUrl" target="_blank" class="url-link">
                    {{ item.sourceUrl }}
                    <ExternalLink :size="11" />
                  </a>
                </td>

                <td class="mono entries-cell">
                  <span v-if="item.entriesCount > 0" class="entries-pill">{{ t('update.list_entries_unit', { count: item.entriesCount.toLocaleString() }) }}</span>
                  <span v-else class="entries-pill muted">{{ t('update.list_not_downloaded') }}</span>
                </td>

                <td class="mono">{{ item.size }}</td>

                <td>{{ item.lastUpdated }}</td>

                <td style="text-align: right">
                  <button
                    class="btn-sm"
                    :disabled="updatingListId === item.id || updatingAllLists"
                    @click="triggerRuleListUpdate(item.id)"
                  >
                    <RefreshCw :size="12" :class="{ spin: updatingListId === item.id }" />
                    <span>{{ updatingListId === item.id ? t('update.list_updating') : t('update.list_update_btn') }}</span>
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <!-- Section 3: Routing Presets Templates -->
      <section class="update-card">
        <div class="card-top">
          <div class="card-title">
            <Sparkles :size="18" class="card-icon tmpl-icon" />
            <div>
              <h3>{{ t('update.tmpl_title') }}</h3>
              <p class="card-sub">{{ t('update.tmpl_sub') }}</p>
            </div>
          </div>

          <button
            class="action-btn secondary"
            :disabled="updatingTemplates"
            @click="triggerTemplatesUpdate"
            :title="t('update.tmpl_btn_update')"
          >
            <DownloadCloud :size="14" :class="{ spin: updatingTemplates }" />
            <span>{{ updatingTemplates ? t('update.tmpl_updating') : t('update.tmpl_btn_update') }}</span>
          </button>
        </div>

        <div class="meta-grid">
          <div class="meta-item">
            <span class="meta-lbl">{{ t('update.tmpl_curr_ver') }}</span>
            <span class="meta-val mono bold">v{{ templateMeta.version }}</span>
          </div>
          <div class="meta-item">
            <span class="meta-lbl">{{ t('update.tmpl_count') }}</span>
            <span class="meta-val">{{ t('update.tmpl_count_val', { count: templateMeta.count }) }}</span>
          </div>
          <div class="meta-item">
            <span class="meta-lbl">{{ t('update.tmpl_mod_time') }}</span>
            <span class="meta-val">{{ templateMeta.updatedAt }}</span>
          </div>
          <div class="meta-item">
            <span class="meta-lbl">{{ t('update.tmpl_file') }}</span>
            <span class="meta-val mono">routing_templates.json</span>
          </div>
        </div>
      </section>

      <!-- Section 4: Execution Live Log Console -->
      <section class="update-card console-card">
        <div class="card-top">
          <div class="card-title">
            <Terminal :size="18" class="card-icon log-icon" />
            <h3>{{ t('update.log.title') }}</h3>
          </div>
        </div>

        <div ref="consoleBoxRef" class="console-box mono">
          <div v-if="executionLogs.length" class="log-stream">
            <div
              v-for="(log, idx) in executionLogs"
              :key="idx"
              class="log-line"
              :class="{
                success: log.includes('✅') || log.includes('✓'),
                warn: log.includes('⚠️'),
                err: log.includes('❌'),
                start: log.includes('🚀')
              }"
            >
              {{ log }}
            </div>
          </div>
          <div v-else class="console-empty">
            {{ t('update.log.empty') }}
          </div>
        </div>
      </section>
    </main>
  </div>
</template>

<style scoped>
.update-view {
  height: 100%;
  width: 100%;
  display: flex;
  flex-direction: column;
  background: var(--bg-canvas);
  color: var(--text-2);
  overflow-y: auto;
  overflow-x: hidden;
  padding: var(--sp-3) var(--sp-4) var(--sp-6);
  gap: var(--sp-3);
  box-sizing: border-box;
}

.update-view > * {
  flex-shrink: 0;
}

/* Header */
.update-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: var(--topbar-h);
  padding-bottom: var(--sp-3);
  border-bottom: 1px solid var(--border);
  width: 100%;
  box-sizing: border-box;
  gap: var(--sp-3);
  flex-wrap: wrap;
}

.title-row {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}

.header-icon {
  color: var(--accent);
}

.title-row h2 {
  margin: 0;
  font-size: var(--fs-lg);
  line-height: var(--lh-lg);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.subtitle {
  margin: 2px 0 0;
  font-size: var(--fs-sm);
  color: var(--text-3);
}

.action-btn {
  height: var(--ctrl-h);
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 0 10px;
  border-radius: var(--radius-md);
  font-size: var(--fs-md);
  font-weight: var(--fw-medium);
  cursor: pointer;
  white-space: nowrap;
  transition: background var(--dur) var(--ease), border-color var(--dur) var(--ease);
  border: 1px solid transparent;
}

.action-btn.primary {
  background: var(--accent);
  color: var(--text-on-accent);
}
.action-btn.primary:hover:not(:disabled) {
  background: var(--accent);
}

.action-btn.secondary {
  background: var(--bg-input);
  border: 1px solid var(--border-color);
  color: var(--text-main);
}
.action-btn.secondary:hover:not(:disabled) {
  background: var(--border-color);
  color: var(--accent);
}



/* Content */
.update-content {
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
  width: 100%;
  box-sizing: border-box;
}

.update-card {
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  padding: var(--sp-3);
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
  width: 100%;
  box-sizing: border-box;
}

.card-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: var(--sp-2);
}

.card-title {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.card-icon {
  flex-shrink: 0;
}

.card-title h3 {
  margin: 0;
  font-size: var(--fs-lg);
  font-weight: 600;
  color: var(--text-main);
}

.card-sub {
  margin: 2px 0 0;
  font-size: var(--fs-sm);
  color: var(--text-muted);
}

.card-icon {
  color: var(--accent);
}
.card-icon.rules-icon {
  color: var(--ok);
}
.card-icon.tmpl-icon {
  color: var(--warn);
}
.card-icon.log-icon {
  color: var(--accent);
}

.status-badge-group {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.source-pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 9px;
  border-radius: 12px;
  font-size: var(--fs-xs);
  background: var(--accent-soft);
  color: var(--accent);
  border: 1px solid color-mix(in srgb, var(--accent) 25%, transparent);
}

.status-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 10px;
  border-radius: 12px;
  font-size: var(--fs-sm);
  font-weight: 500;
}
.status-badge.latest {
  background: var(--ok-soft);
  color: var(--ok);
}
.status-badge.update {
  background: var(--warn-soft);
  color: var(--warn);
}
.status-badge.offline {
  background: var(--err-soft);
  color: var(--err);
}

.check-error-banner {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  border-radius: 6px;
  background: var(--warn-soft);
  border: 1px solid color-mix(in srgb, var(--warn) 30%, transparent);
  color: var(--warn);
  font-size: var(--fs-sm);
}

/* Meta Grid */
.meta-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 14px;
  background: var(--bg-input);
  border: 1px solid var(--border-color);
  border-radius: 8px;
  padding: 14px 16px;
}

.meta-item {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.meta-lbl {
  font-size: var(--fs-xs);
  color: var(--text-muted);
}

.meta-val {
  font-size: var(--fs-lg);
  color: var(--text-main);
}
.meta-val.bold {
  font-weight: 600;
}
.meta-val.highlight {
  color: var(--warn);
}

.card-action-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.btn-upgrade {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: var(--accent);
  color: var(--text-on-accent);
  border: none;
  padding: 8px 18px;
  border-radius: 6px;
  font-size: var(--fs-md);
  font-weight: 500;
  cursor: pointer;
  transition: all 0.15s ease;
}
.btn-upgrade:hover:not(:disabled) {
  background: var(--accent);
}

/* Changelog Accordion */
.changelog-box {
  border: 1px solid var(--border-color);
  border-radius: 6px;
  overflow: hidden;
}

.changelog-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  background: var(--bg-input);
  cursor: pointer;
  user-select: none;
}

.cl-title {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--fs-sm);
  font-weight: 500;
  color: var(--text-muted);
}

.toggle-btn {
  background: none;
  border: none;
  color: var(--text-muted);
  cursor: pointer;
}

.changelog-body {
  padding: 14px;
  background: var(--bg-code);
  max-height: 280px;
  overflow-y: auto;
  font-size: var(--fs-sm);
  line-height: 1.6;
  color: var(--text-2);
}

.changelog-body pre {
  margin: 0;
  white-space: pre-wrap;
  word-break: break-all;
}

.empty-cl {
  color: var(--text-muted);
  font-style: italic;
}

/* Rules Table */
.table-wrap,
.rules-table-box {
  border: 1px solid var(--border-color);
  border-radius: 8px;
  overflow-x: auto;
  overflow-y: hidden;
  width: 100%;
}

.rules-table {
  width: 100%;
  min-width: 680px;
  border-collapse: collapse;
  font-size: var(--fs-sm);
}

.rules-table th {
  text-align: left;
  padding: 10px 14px;
  background: var(--bg-input);
  color: var(--text-muted);
  border-bottom: 1px solid var(--border-color);
  font-weight: 500;
  white-space: nowrap;
}

.rules-table td {
  padding: 10px 14px;
  border-bottom: 1px solid var(--border-color);
  color: var(--text-main);
  vertical-align: middle;
}

.rule-name-box {
  display: flex;
  align-items: center;
  gap: 6px;
}
.rule-icon {
  color: var(--ok);
}

.path-cell {
  color: var(--text-muted);
  font-size: var(--fs-sm);
  word-break: break-all;
  white-space: normal;
  line-height: 1.45;
}

.url-cell {
  word-break: break-all;
  white-space: normal;
  line-height: 1.45;
}

.pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: 12px;
  font-size: var(--fs-xs);
  white-space: nowrap;
}
.pill.latest {
  background: var(--ok-soft);
  color: var(--ok);
}
.pill.update {
  background: var(--warn-soft);
  color: var(--warn);
}

.btn-sm {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 4px 10px;
  background: var(--bg-input);
  border: 1px solid var(--border-color);
  color: var(--accent);
  border-radius: 4px;
  font-size: var(--fs-xs);
  cursor: pointer;
  white-space: nowrap;
}
.btn-sm:hover:not(:disabled) {
  background: var(--border-color);
  color: var(--accent);
}

/* Console Log */
.console-card {
  padding-bottom: 16px;
}

.console-box {
  background: var(--bg-code);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  padding: var(--sp-2) var(--sp-3);
  min-height: 120px;
  max-height: 260px;
  overflow-y: auto;
  font-family: var(--font-mono);
  font-size: var(--fs-sm);
  line-height: var(--lh-sm);
  font-variant-ligatures: none;
}

.log-stream {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.log-line {
  color: var(--text-3);
}
.log-line.success {
  color: var(--ok);
}
.log-line.warn {
  color: var(--warn);
}
.log-line.err {
  color: var(--err);
}
.log-line.start {
  color: var(--accent);
  font-weight: 600;
}

.console-empty {
  color: var(--text-muted);
  font-size: var(--fs-sm);
  font-style: italic;
}

/* Update Notification Banner */
.update-notification-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 16px;
  background: var(--ok-soft);
  border: 1px solid color-mix(in srgb, var(--ok) 30%, transparent);
  border-radius: 8px;
  margin-bottom: 16px;
  color: var(--text-1);
  font-size: var(--fs-md);
  font-weight: 500;
}

.update-notification-banner.is-error {
  background: var(--err-soft);
  border-color: color-mix(in srgb, var(--err) 35%, transparent);
  color: var(--err);
}

.banner-left {
  display: flex;
  align-items: center;
  gap: 10px;
}

.btn-close-sm {
  background: transparent;
  border: none;
  color: var(--text-3);
  cursor: pointer;
  padding: 4px;
  display: flex;
  align-items: center;
  border-radius: 4px;
}

.btn-close-sm:hover {
  background: color-mix(in srgb, var(--text-1) 10%, transparent);
  color: var(--text-on-accent);
}

.rule-icon {
  color: var(--accent);
}

.list-title-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.list-name {
  color: var(--text-1);
  font-size: var(--fs-md);
}

.list-desc {
  font-size: var(--fs-xs);
  color: var(--text-3);
  font-weight: 400;
}

.type-pill {
  font-size: var(--fs-xs);
  padding: 2px 7px;
  border-radius: 4px;
  font-weight: 600;
  display: inline-block;
}

.type-pill.domain {
  background: var(--accent-soft);
  color: var(--accent);
}

.type-pill.ipv4_cidr {
  background: var(--ok-soft);
  color: var(--ok);
}

.type-pill.ipv6_cidr {
  background: var(--accent-soft);
  color: var(--accent);
}

.type-pill.url_list {
  background: var(--warn-soft);
  color: var(--warn);
}

.url-link {
  color: var(--text-3);
  text-decoration: none;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
}

.url-link:hover {
  color: var(--accent);
  text-decoration: underline;
}

.entries-pill {
  background: color-mix(in srgb, var(--text-1) 6%, transparent);
  padding: 2px 6px;
  border-radius: 4px;
  font-weight: 600;
  color: var(--text-1);
}
.dae-progress-box {
  margin-top: 12px;
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--accent-soft);
  border: 1px solid color-mix(in srgb, var(--accent) 28%, transparent);
}

.dae-progress-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
  font-size: var(--fs-md);
}

.dae-progress-phase {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  color: var(--accent);
  font-weight: 500;
}

.dae-progress-pct {
  font-size: var(--fs-sm);
  font-weight: 600;
  color: var(--accent);
}

.dae-progress-track {
  width: 100%;
  height: 7px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--text-3) 20%, transparent);
  overflow: hidden;
}

.dae-progress-fill {
  height: 100%;
  background: linear-gradient(90deg, var(--accent), var(--accent), var(--ok));
  border-radius: 999px;
  transition: width 0.35s ease;
}

.dae-result-banner {
  margin-top: 12px;
  padding: 11px 14px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  font-size: var(--fs-md);
  font-weight: 500;
}

.dae-result-banner.is-success {
  background: var(--ok-soft);
  border: 1px solid color-mix(in srgb, var(--ok) 35%, transparent);
  color: var(--ok);
}

.dae-result-banner.is-error {
  background: var(--err-soft);
  border: 1px solid color-mix(in srgb, var(--err) 35%, transparent);
  color: var(--err);
}

.dae-result-left {
  display: flex;
  align-items: center;
  gap: 8px;
}

.geodata-profile-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px 16px;
  padding: 10px 12px;
  margin-bottom: 12px;
  border-radius: 8px;
  background: var(--bg-inset);
  border: 1px solid var(--border);
}

.geodata-profile-info {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.geodata-profile-label {
  font-size: var(--fs-sm);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}

.geodata-profile-hint {
  font-size: var(--fs-xs);
  color: var(--text-3);
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.geodata-lowmem-tag {
  padding: 1px 6px;
  border-radius: 999px;
  background: var(--ok-soft);
  color: var(--ok);
  font-weight: var(--fw-medium);
}

.geodata-profile-seg {
  display: inline-flex;
  padding: 2px;
  border-radius: 8px;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  gap: 2px;
}

.geodata-seg-btn {
  padding: 5px 11px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-2);
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
  cursor: pointer;
  transition: background 0.15s ease, color 0.15s ease;
  white-space: nowrap;
}

.geodata-seg-btn:hover:not(:disabled) {
  color: var(--text-1);
}

.geodata-seg-btn.active {
  background: var(--accent-soft);
  color: var(--accent);
  font-weight: var(--fw-semibold);
}

.geodata-seg-btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

@media (max-width: 768px) {
  .update-view {
    padding: var(--sp-3);
  }
  .meta-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px 12px;
    padding: 12px;
  }
  .status-badge-group {
    flex-wrap: wrap;
  }
  .card-action-bar .btn-upgrade,
  .card-action-bar .action-btn {
    flex: 1 1 auto;
    justify-content: center;
  }
}
</style>
