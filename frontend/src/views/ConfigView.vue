<script setup lang="ts">
import { ref, onMounted, computed, watch, nextTick, onBeforeUnmount } from 'vue'
import { t, hasUnsavedChanges } from '../composables/useSettings'
import { localizeProfileNote } from '../utils/i18nFormat'
import { toast, askConfirm } from '../composables/useToast'
import ConfigDiffModal from '../components/ConfigDiffModal.vue'
import ConfigBackupModal from '../components/ConfigBackupModal.vue'
import ConfigSubNodesModal from '../components/ConfigSubNodesModal.vue'
import ConfigProfileModals from '../components/ConfigProfileModals.vue'
import ConfigProfilesList from '../components/config/ConfigProfilesList.vue'
import ConfigGlobalSection from '../components/config/ConfigGlobalSection.vue'
import ConfigSubsSection from '../components/config/ConfigSubsSection.vue'
import ConfigNodesSection from '../components/config/ConfigNodesSection.vue'
import ConfigDnsSection from '../components/config/ConfigDnsSection.vue'
import ConfigGroupsSection from '../components/config/ConfigGroupsSection.vue'
import ConfigRoutingSection from '../components/config/ConfigRoutingSection.vue'
import ConfigCodeEditor from '../components/config/ConfigCodeEditor.vue'
import ConfigEditModals from '../components/config/ConfigEditModals.vue'
import { useConfigModals } from '../components/config/useConfigModals'
import {
  findErrorLineInContent,
  formatDate,
  type BackupItem,
  type ConfigProfile,
  type ConfigSubItem,
  type DaeConfigModel,
  type Mode,
  type FormSection,
  type ErrorLineInfo,
  type SubFetchedNode
} from '../components/config/types'
import {
  Save,
  CheckCircle2,
  AlertCircle,
  Download,
  Upload,
  Archive,
  ShieldCheck,
  RefreshCw,
  Sliders,
  Server,
  Layers,
  GitFork,
  Code,
  LayoutGrid,
  Files,
  Check,
  ArrowLeft,
  AlertTriangle,
  Globe,
  Eye
} from 'lucide-vue-next'
import { analyzeRoutingConflicts, type RoutingHealthReport } from '../utils/routingAnalyzer'
import {
  getRoutingPresets,
  getRoutingSyntaxGuide,
  type RoutingPreset,
  type SyntaxDocSection
} from '../utils/routingPresets'
import { apiFetch, fetchJsonCached, getCachedJson, invalidateApiCache } from '../utils/apiClient'
import '../styles/config-editor.css'

const routingPresetsList = computed<RoutingPreset[]>(() => getRoutingPresets())
const routingSyntaxGuideList = computed<SyntaxDocSection[]>(() => getRoutingSyntaxGuide())

const viewLevel = ref<'list' | 'detail'>('list')
const currentMode = ref<Mode>('form')
const activeSection = ref<FormSection>('global')
const codeEditorRef = ref<InstanceType<typeof ConfigCodeEditor> | null>(null)

function backToProfilesList() {
  codeEditorRef.value?.destroy()
  viewLevel.value = 'list'
}

const configContent = ref('')
const originalConfigContent = ref('')
const configPath = ref('')
const lastModTime = ref('')
const isDirty = ref(false)
const loading = ref(false)
const saving = ref(false)
const validating = ref(false)

const defaultDnsModel = () => ({
  ipVersionPrefer: 4,
  fixedDomainTTL: 0,
  optimisticCache: false,
  upstreams: [
    { tag: 'alidns', address: 'udp://223.5.5.5:53' },
    { tag: 'googledns', address: 'tcp+udp://dns.google:53' }
  ],
  requestRules: [{ condition: 'qname(geosite:cn)', target: 'alidns' }],
  fallback: 'googledns'
})

const configModel = ref<DaeConfigModel>({
  globals: {},
  subscriptions: [],
  nodes: [],
  dns: defaultDnsModel(),
  groups: [],
  routingRules: [],
  rawDnsBlock: ''
})

const validationStatus = ref({ checked: false, valid: true, message: '' })
const autoBackup = ref(true)
const reloadAfterSave = ref(false)
const safeApply = ref(true)
const showDiffModal = ref(false)
const showBackupModal = ref(false)
const backups = ref<BackupItem[]>([])
const newBackupLabel = ref('')
const fileInput = ref<HTMLInputElement | null>(null)

// Profile management
const configProfiles = ref<ConfigProfile[]>([])
const currentSelectedConfig = ref<string>('config.dae')
const activeRunningConfig = ref<string>('config.dae')
const showNewProfileModal = ref(false)
const newProfileName = ref('')
const newProfileNote = ref('')
const activatingConfig = ref(false)
const importingProfile = ref(false)
const showSyntaxErrorModal = ref(false)
const currentErrorProfile = ref<ConfigProfile | null>(null)
const selectedProfileNames = ref<string[]>([])
const batchDeleting = ref(false)
const showCopyProfileModal = ref(false)
const copyProfileName = ref('')

// Syntax error tracking
const activeSyntaxError = ref<ErrorLineInfo | null>(null)

const errorLineInfo = computed<ErrorLineInfo | null>(() => {
  if (activeSyntaxError.value) return activeSyntaxError.value
  let msg = ''
  if (!validationStatus.value.valid && validationStatus.value.checked) {
    msg = validationStatus.value.message || ''
  } else {
    const prof = configProfiles.value.find(p => p.name === currentSelectedConfig.value)
    if (prof && prof.isValid === false && prof.errorMsg) msg = prof.errorMsg
  }
  if (!msg) return null
  return findErrorLineInContent(configContent.value, msg)
})

const erroneousSection = computed<FormSection | null>(() => {
  if (validationStatus.value.valid && validationStatus.value.checked && !activeSyntaxError.value) return null
  let msg = activeSyntaxError.value?.message || ''
  if (!msg) {
    if (!validationStatus.value.valid && validationStatus.value.checked) {
      msg = validationStatus.value.message || ''
    } else {
      const prof = configProfiles.value.find(p => p.name === currentSelectedConfig.value)
      if (prof && prof.isValid === false && prof.errorMsg) msg = prof.errorMsg
    }
  }
  if (!msg) return null

  const errLine = errorLineInfo.value || findErrorLineInContent(configContent.value, msg)
  if (errLine && configContent.value) {
    const lines = configContent.value.split('\n')
    let currentSec: FormSection | null = null
    let braceDepth = 0
    for (let i = 0; i < lines.length && i < errLine.line; i++) {
      const line = lines[i].trim()
      if (braceDepth === 0) {
        if (/^global\s*\{/.test(line)) currentSec = 'global'
        else if (/^subscription\s*\{/.test(line)) currentSec = 'subscriptions'
        else if (/^node\s*\{/.test(line)) currentSec = 'nodes'
        else if (/^dns\s*\{/.test(line)) currentSec = 'dns'
        else if (/^group\s*\{/.test(line)) currentSec = 'groups'
        else if (/^routing\s*\{/.test(line)) currentSec = 'routing'
      }
      for (const ch of line) {
        if (ch === '{') braceDepth++
        else if (ch === '}') braceDepth = Math.max(0, braceDepth - 1)
      }
    }
    if (currentSec) return currentSec
  }

  const lower = msg.toLowerCase()
  if (lower.includes('global') || lower.includes('tproxy') || lower.includes('dial_mode') || lower.includes('lan_interface')) return 'global'
  if (lower.includes('subscription')) return 'subscriptions'
  if (lower.includes('node') || lower.includes('link:')) return 'nodes'
  if (lower.includes('dns') || lower.includes('upstream') || lower.includes('qname') || lower.includes('qtype')) return 'dns'
  if (lower.includes('group') || lower.includes('policy')) return 'groups'
  if (lower.includes('routing') || lower.includes('route') || lower.includes('dip(') || lower.includes('sip(') || lower.includes('dport(')) return 'routing'
  return null
})

const currentProfileNote = computed(() => localizeProfileNote(configProfiles.value.find(item => item.name === currentSelectedConfig.value)?.note || ''))
const selectableProfiles = computed(() => configProfiles.value.filter(p => !p.isActive))
const isAllSelected = computed(
  () => selectableProfiles.value.length > 0 && selectableProfiles.value.every(p => selectedProfileNames.value.includes(p.name))
)
const isIndeterminate = computed(() => selectedProfileNames.value.length > 0 && !isAllSelected.value)

function toggleSelectAllProfiles() {
  selectedProfileNames.value = isAllSelected.value ? [] : selectableProfiles.value.map(p => p.name)
}

const highlightedRuleIndex = ref<number | null>(null)
const routingHealthReport = computed<RoutingHealthReport>(() =>
  analyzeRoutingConflicts(
    configModel.value.routingRules,
    configModel.value.groups.map(g => g.name)
  )
)

function highlightRule(idx: number) {
  highlightedRuleIndex.value = idx
  setTimeout(() => {
    document.getElementById(`route-row-${idx}`)?.scrollIntoView({ behavior: 'smooth', block: 'center' })
  }, 50)
  setTimeout(() => {
    if (highlightedRuleIndex.value === idx) highlightedRuleIndex.value = null
  }, 3500)
}

// Modals & CRUD composable
const modals = useConfigModals({
  configModel,
  isDirty,
  routingPresetsList,
  syncModelToCode
})

// Sub nodes fetch modal
const showSubNodesModal = ref(false)
const fetchingSubNodes = ref(false)
const currentSubTag = ref('')
const subFetchedNodes = ref<SubFetchedNode[]>([])
const selectAllSubNodes = ref(true)
const selectedSubNodesCount = computed(() => subFetchedNodes.value.filter(n => n.selected).length)

async function fetchSubNodes(sub: ConfigSubItem) {
  currentSubTag.value = sub.tag
  fetchingSubNodes.value = true
  showSubNodesModal.value = true
  subFetchedNodes.value = []
  try {
    const res = await apiFetch('/api/subscription/nodes', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ tag: sub.tag, url: sub.url })
    })
    const data = await res.json()
    if (res.ok) {
      subFetchedNodes.value = (data.nodes || []).map((n: any) => ({ ...n, selected: true }))
      selectAllSubNodes.value = true
    } else {
      toast.error(t('config.sub_read_fail', { error: data.error || '' }))
      showSubNodesModal.value = false
    }
  } catch (e: any) {
    toast.error(t('config.req_fail', { error: e.message }))
    showSubNodesModal.value = false
  } finally {
    fetchingSubNodes.value = false
  }
}

function toggleSelectAllSubNodes() {
  selectAllSubNodes.value = !selectAllSubNodes.value
  for (const n of subFetchedNodes.value) n.selected = selectAllSubNodes.value
}

function importSelectedSubNodes() {
  const selected = subFetchedNodes.value.filter(n => n.selected)
  if (selected.length === 0) {
    toast.warn(t('config.select_at_least_one_node'))
    return
  }
  let importedCount = 0
  for (const item of selected) {
    let candidateKey = item.key || `${currentSubTag.value}_${importedCount + 1}`
    let suffix = 1
    while (configModel.value.nodes.some(n => n.key === candidateKey)) {
      candidateKey = `${item.key}_${suffix++}`
    }
    configModel.value.nodes.push({
      key: candidateKey,
      url: item.url,
      protocol: item.protocol,
      name: item.name || candidateKey,
      address: item.address,
      port: String(item.port || '443')
    })
    importedCount++
  }
  isDirty.value = true
  void syncModelToCode()
  showSubNodesModal.value = false
  toast.success(t('config.import_success', { count: importedCount, name: currentSelectedConfig.value }))
  activeSection.value = 'nodes'
}

// DNS helpers
function quickInsertDnsRule(condition: string, preferredTarget?: string) {
  if (!configModel.value.dns) return
  let target = preferredTarget || configModel.value.dns.fallback || configModel.value.dns.upstreams[0]?.tag || 'alidns'
  if (!configModel.value.dns.upstreams.some(u => u.tag === target)) {
    target = configModel.value.dns.upstreams[0]?.tag || 'alidns'
  }
  configModel.value.dns.requestRules.push({ condition, target })
  isDirty.value = true
}

function addDnsUpstream(tag?: string, address?: string) {
  if (!configModel.value.dns) {
    configModel.value.dns = { ipVersionPrefer: 4, fixedDomainTTL: 0, optimisticCache: false, upstreams: [], requestRules: [], fallback: '' }
  }
  const newTag = tag || `dns_${configModel.value.dns.upstreams.length + 1}`
  let finalTag = newTag
  if (configModel.value.dns.upstreams.some(u => u.tag === finalTag)) finalTag = `${newTag}_${Date.now() % 1000}`
  configModel.value.dns.upstreams.push({ tag: finalTag, address: address || 'udp://223.5.5.5:53' })
  if (!configModel.value.dns.fallback) configModel.value.dns.fallback = finalTag
  isDirty.value = true
}

function removeDnsUpstream(index: number) {
  if (!configModel.value.dns) return
  const removed = configModel.value.dns.upstreams[index]
  configModel.value.dns.upstreams.splice(index, 1)
  if (configModel.value.dns.fallback === removed?.tag) {
    configModel.value.dns.fallback = configModel.value.dns.upstreams[0]?.tag || ''
  }
  isDirty.value = true
}

function addDnsRequestRule(condition?: string, target?: string) {
  if (!configModel.value.dns) return
  configModel.value.dns.requestRules.push({
    condition: condition || 'qname(geosite:cn)',
    target: target || configModel.value.dns.upstreams[0]?.tag || 'alidns'
  })
  isDirty.value = true
}

function removeDnsRequestRule(index: number) {
  configModel.value.dns?.requestRules.splice(index, 1)
  isDirty.value = true
}

function moveDnsRequestRule(index: number, direction: 'up' | 'down') {
  const rules = configModel.value.dns?.requestRules
  if (!rules) return
  const targetIndex = direction === 'up' ? index - 1 : index + 1
  if (targetIndex < 0 || targetIndex >= rules.length) return
  ;[rules[index], rules[targetIndex]] = [rules[targetIndex], rules[index]]
  isDirty.value = true
}

// Editor sync & mode switching
async function switchToCodeAndLocate(targetLine?: number) {
  if (validationStatus.value.valid !== false && !activeSyntaxError.value) {
    await syncModelToCode()
  }
  currentMode.value = 'code'
  await nextTick()
  codeEditorRef.value?.setEditorText(configContent.value)
  const lineToJump = targetLine || errorLineInfo.value?.line || activeSyntaxError.value?.line || 1
  await codeEditorRef.value?.highlightErrorLineInEditor(lineToJump)
}

async function switchMode(mode: Mode) {
  if (currentMode.value === mode) {
    if (mode === 'code') {
      await nextTick()
      const lineToHighlight = errorLineInfo.value?.line || activeSyntaxError.value?.line
      if (lineToHighlight) await codeEditorRef.value?.highlightErrorLineInEditor(lineToHighlight)
    }
    return
  }
  if (mode === 'code') {
    if (validationStatus.value.valid !== false && !activeSyntaxError.value) await syncModelToCode()
    currentMode.value = 'code'
    await nextTick()
    codeEditorRef.value?.setEditorText(configContent.value)
    const lineToHighlight = errorLineInfo.value?.line || activeSyntaxError.value?.line
    if (lineToHighlight) await codeEditorRef.value?.highlightErrorLineInEditor(lineToHighlight)
  } else {
    currentMode.value = 'form'
    await loadConfig(currentSelectedConfig.value)
  }
}

async function syncModelToCode() {
  try {
    const res = await apiFetch('/api/config/serialize', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(configModel.value)
    })
    const data = await res.json()
    if (res.ok) {
      configContent.value = data.raw
      codeEditorRef.value?.setEditorText(data.raw)
      isDirty.value = true
      validationStatus.value = { checked: true, valid: data.valid, message: data.message }
    }
  } catch (e) {
    console.error('Serialize model failed:', e)
  }
}

async function openSaveDiffPreview() {
  if (currentMode.value === 'form') await syncModelToCode()
  showDiffModal.value = true
}

async function validateContent(content: string, showAlert = true) {
  validating.value = true
  try {
    const res = await apiFetch('/api/config/validate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ content })
    })
    const data = await res.json()
    validationStatus.value = {
      checked: true,
      valid: data.valid,
      message: data.message || (data.valid ? t('config.val_valid') : t('config.val_invalid'))
    }
    if (!data.valid) {
      const err = findErrorLineInContent(content, data.message)
      activeSyntaxError.value = err
      if (currentMode.value === 'code' && err?.line) {
        await codeEditorRef.value?.highlightErrorLineInEditor(err.line)
      }
      if (showAlert) toast.error(t('config.val_error_alert', { message: data.message }))
    } else {
      activeSyntaxError.value = null
      await codeEditorRef.value?.highlightErrorLineInEditor(null)
    }
  } catch (e: any) {
    validationStatus.value = { checked: true, valid: false, message: t('config.req_fail', { error: e.message }) }
  } finally {
    validating.value = false
  }
}

async function saveConfig() {
  if (currentMode.value === 'form') await syncModelToCode()
  if (!validationStatus.value.valid && validationStatus.value.checked) {
    if (!(await askConfirm(t('config.confirm_force_save')))) return
  }
  saving.value = true
  showDiffModal.value = false
  try {
    const res = await apiFetch(`/api/config?name=${encodeURIComponent(currentSelectedConfig.value)}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        name: currentSelectedConfig.value,
        content: configContent.value,
        autoBackup: autoBackup.value,
        reloadConfig: reloadAfterSave.value,
        safeApply: reloadAfterSave.value && safeApply.value
      })
    })
    const data = await res.json()
    if (res.ok) {
      isDirty.value = false
      originalConfigContent.value = configContent.value
      activeSyntaxError.value = null
      if (data.rollback?.active) {
        window.dispatchEvent(new Event('daex-rollback-started'))
      } else {
        toast.success(t('config.save_success', { name: currentSelectedConfig.value }) + (data.reloaded ? t('config.reloaded_notice') : ''))
      }
      void loadConfig(currentSelectedConfig.value)
    } else {
      if (data.details) {
        const err = findErrorLineInContent(configContent.value, data.details)
        activeSyntaxError.value = err
        validationStatus.value = { checked: true, valid: false, message: data.details }
        if (currentMode.value === 'code' && err?.line) await codeEditorRef.value?.highlightErrorLineInEditor(err.line)
      }
      toast.error(t('config.save_fail', { error: data.error || '', details: data.details || '' }))
    }
  } catch (e: any) {
    toast.error(t('config.req_fail', { error: e.message }))
  } finally {
    saving.value = false
  }
}

// Profile list & loading
async function fetchConfigProfiles(force = false) {
  try {
    if (!force && configProfiles.value.length === 0) {
      const cached = getCachedJson<any>('/api/configs', 60_000)
      if (cached) {
        configProfiles.value = cached.configs || []
        activeRunningConfig.value = cached.currentActive || 'config.dae'
      }
    }
    const data = await fetchJsonCached<any>('/api/configs', { ttlMs: 3_000, force })
    if (data) {
      configProfiles.value = data.configs || []
      activeRunningConfig.value = data.currentActive || 'config.dae'
    }
  } catch (e) {
    console.error('Fetch config profiles failed:', e)
  }
}

async function quickCloneProfile(sourceName: string) {
  try {
    const resRaw = await apiFetch(`/api/config?name=${encodeURIComponent(sourceName)}`)
    if (!resRaw.ok) {
      toast.error(t('config.clone_fail', { error: `HTTP ${resRaw.status}` }))
      return
    }
    const rawData = await resRaw.json()
    const base = sourceName.replace(/\.dae$/i, '')
    const stamp = new Date().toISOString().slice(11, 19).replace(/:/g, '')
    const cloneName = `${base}-copy-${stamp}.dae`
    const resCreate = await apiFetch('/api/configs/create', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: cloneName, note: `Cloned from ${sourceName}`, content: rawData.content || '' })
    })
    const created = await resCreate.json()
    if (resCreate.ok && created.ok) {
      invalidateApiCache('/api/configs')
      await fetchConfigProfiles(true)
      toast.success(t('config.clone_success', { name: created.name || cloneName }))
    } else {
      toast.error(t('config.clone_fail', { error: created.error || created.details || '' }))
    }
  } catch (e: any) {
    toast.error(t('config.clone_fail', { error: e?.message || e }))
  }
}

async function loadConfig(profileName?: string) {
  loading.value = true
  if (profileName) currentSelectedConfig.value = profileName
  const target = currentSelectedConfig.value
  try {
    const [resRaw, resModel] = await Promise.all([
      apiFetch(`/api/config?name=${encodeURIComponent(target)}`),
      apiFetch(`/api/config/model?name=${encodeURIComponent(target)}`)
    ])
    if (resModel.ok) {
      const m = await resModel.json()
      configModel.value = {
        globals: m.globals || {},
        subscriptions: m.subscriptions || [],
        nodes: m.nodes || [],
        dns: m.dns || defaultDnsModel(),
        groups: m.groups || [],
        routingRules: m.routingRules || [],
        includeLines: m.includeLines || [],
        rawDnsBlock: m.rawDnsBlock || '',
        rawOtherLines: m.rawOtherLines || []
      }
    }
    if (resRaw.ok) {
      const data = await resRaw.json()
      configPath.value = data.path
      lastModTime.value = data.modTime
      configContent.value = data.content
      originalConfigContent.value = data.content || ''
      codeEditorRef.value?.setEditorText(data.content)
      const prof = configProfiles.value.find(p => p.name === target)
      if (prof && prof.isValid === false && prof.errorMsg) {
        activeSyntaxError.value = findErrorLineInContent(data.content, prof.errorMsg)
        validationStatus.value = { checked: true, valid: false, message: prof.errorMsg }
      }
      await validateContent(data.content, false)
    }
    await fetchConfigProfiles()
    await modals.fetchNodesOverview()
    isDirty.value = false
  } catch (err: any) {
    toast.error(t('config.load_fail', { error: err.message }))
  } finally {
    loading.value = false
  }
}

async function openEditProfile(name: string, targetTab?: FormSection, jumpToCode?: boolean) {
  currentSelectedConfig.value = name
  viewLevel.value = 'detail'
  if (jumpToCode) {
    currentMode.value = 'code'
  } else {
    currentMode.value = 'form'
    if (targetTab) activeSection.value = targetTab
  }
  await nextTick()
  await loadConfig(name)
  await nextTick()
  if (jumpToCode || currentMode.value === 'code') {
    codeEditorRef.value?.setEditorText(configContent.value)
    const lineToHighlight = errorLineInfo.value?.line || activeSyntaxError.value?.line
    if (lineToHighlight) await codeEditorRef.value?.highlightErrorLineInEditor(lineToHighlight)
  } else {
    activeSection.value = targetTab || erroneousSection.value || 'global'
  }
}

async function handleSelectProfile(name: string) {
  if (isDirty.value && !(await askConfirm(t('config.confirm_unsaved_switch')))) return
  currentSelectedConfig.value = name
  await loadConfig(name)
}

async function activateSelectedProfile(name?: string) {
  const target = name || currentSelectedConfig.value
  const targetProfile = configProfiles.value.find(p => p.name === target)
  if (targetProfile && targetProfile.isValid === false) {
    toast.error(t('config.cannot_activate_invalid', { name: target, error: targetProfile.errorMsg || t('config.val_invalid') }))
    openErrorModal(targetProfile)
    return
  }
  if (!(await askConfirm(t('config.confirm_activate', { name: target })))) return
  activatingConfig.value = true
  try {
    const res = await apiFetch('/api/configs/activate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name: target })
    })
    const data = await res.json()
    if (res.ok) {
      if (data.configs) configProfiles.value = data.configs
      activeRunningConfig.value = data.currentActive || target
      selectedProfileNames.value = selectedProfileNames.value.filter(n => n !== target)
      toast.success(t('config.activate_success', { message: data.message || '' }))
      await fetchConfigProfiles(true)
      if (viewLevel.value === 'detail') await loadConfig(target)
    } else {
      toast.error(t('config.activate_fail', { error: data.error || '', details: data.details || '' }))
    }
  } catch (e: any) {
    toast.error(t('config.req_fail', { error: e.message }))
  } finally {
    activatingConfig.value = false
  }
}

function openCreateProfileModal() {
  newProfileName.value = ''
  newProfileNote.value = ''
  showNewProfileModal.value = true
}

async function createNewProfile() {
  let name = newProfileName.value.trim()
  if (!name) {
    toast.warn(t('config.name_required'))
    return
  }
  if (!name.endsWith('.dae')) name += '.dae'
  try {
    const res = await apiFetch('/api/configs/create', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name, note: newProfileNote.value.trim(), content: '' })
    })
    const data = await res.json()
    if (res.ok) {
      showNewProfileModal.value = false
      toast.success(t('config.create_success', { name: data.name }))
      await fetchConfigProfiles(true)
      viewLevel.value = 'list'
    } else {
      toast.error(t('config.create_fail', { error: data.error || '', details: data.details || '' }))
    }
  } catch (e: any) {
    toast.error(t('config.req_fail', { error: e.message }))
  }
}

async function deleteProfile(name: string) {
  if (name === activeRunningConfig.value) {
    toast.warn(t('config.cannot_delete_active'))
    return
  }
  if (!(await askConfirm(t('config.confirm_delete_profile', { name })))) return
  try {
    const res = await apiFetch(`/api/configs/${encodeURIComponent(name)}`, { method: 'DELETE' })
    const data = await res.json()
    if (res.ok) {
      toast.success(t('config.delete_success'))
      await fetchConfigProfiles(true)
      if (currentSelectedConfig.value === name) await handleSelectProfile(activeRunningConfig.value)
    } else {
      toast.error(t('config.delete_fail', { error: data.error || '' }))
    }
  } catch (e: any) {
    toast.error(t('config.req_fail', { error: e.message }))
  }
}

async function batchDeleteProfiles() {
  const targets = selectedProfileNames.value.filter(name => name !== activeRunningConfig.value)
  if (targets.length === 0) {
    toast.warn(t('config.batch_delete_no_selection'))
    return
  }
  if (!(await askConfirm(t('config.batch_delete_confirm', { count: targets.length })))) return
  batchDeleting.value = true
  let successCount = 0
  let failCount = 0
  for (const name of targets) {
    try {
      const res = await apiFetch(`/api/configs/${encodeURIComponent(name)}`, { method: 'DELETE' })
      if (res.ok) successCount++
      else failCount++
    } catch {
      failCount++
    }
  }
  selectedProfileNames.value = []
  batchDeleting.value = false
  await fetchConfigProfiles(true)
  if (failCount > 0) toast.warn(t('config.batch_delete_partial', { success: successCount, fail: failCount }))
  else toast.success(t('config.batch_delete_success', { count: successCount }))
}

function openCopyProfileModal(name?: string) {
  if (name) currentSelectedConfig.value = name
  const base = currentSelectedConfig.value.replace(/\.dae$/, '')
  copyProfileName.value = `${base}_copy.dae`
  showCopyProfileModal.value = true
}

async function copyCurrentProfile() {
  let name = copyProfileName.value.trim()
  if (!name) {
    toast.warn(t('config.copy_name_required'))
    return
  }
  if (!name.endsWith('.dae')) name += '.dae'
  try {
    const res = await apiFetch('/api/configs/create', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name, content: configContent.value })
    })
    const data = await res.json()
    if (res.ok) {
      showCopyProfileModal.value = false
      toast.success(t('config.copy_success', { name: data.name }))
      await fetchConfigProfiles(true)
      await handleSelectProfile(data.name)
    } else {
      toast.error(t('config.copy_fail', { error: data.error || '', details: data.details || '' }))
    }
  } catch (e: any) {
    toast.error(t('config.req_fail', { error: e.message }))
  }
}

async function handleProfileFileImport(e: Event) {
  const target = e.target as HTMLInputElement
  const file = target.files?.[0]
  if (!file) return
  importingProfile.value = true
  try {
    const formData = new FormData()
    formData.append('file', file)
    const res = await apiFetch('/api/configs/import', { method: 'POST', body: formData })
    const data = await res.json()
    if (res.ok && data.ok) {
      if (data.configs) configProfiles.value = data.configs
      else await fetchConfigProfiles(true)
      if (data.valid) {
        toast.success(t('config.import_success_valid', { name: data.name }))
      } else {
        const found = configProfiles.value.find(p => p.name === data.name)
        if (found) openErrorModal(found)
        else {
          currentErrorProfile.value = {
            name: data.name,
            path: '',
            isActive: false,
            isValid: false,
            errorMsg: data.errorMsg,
            note: '',
            rulesCount: 0,
            nodesCount: 0,
            size: file.size,
            modTime: ''
          }
          showSyntaxErrorModal.value = true
        }
        toast.warn(t('config.import_warn_invalid', { name: data.name }))
      }
    } else {
      toast.error(data.error || t('config.import_failed'))
    }
  } catch (err: any) {
    toast.error(t('common.request_failed', { error: err.message }))
  } finally {
    importingProfile.value = false
    if (target) target.value = ''
  }
}

function downloadProfile(name: string) {
  window.open(`/api/configs/${encodeURIComponent(name)}/download`, '_blank')
}

function openErrorModal(profile: ConfigProfile) {
  currentErrorProfile.value = profile
  showSyntaxErrorModal.value = true
}

function exportConfig() {
  downloadProfile(currentSelectedConfig.value)
}

function triggerImport() {
  fileInput.value?.click()
}

async function handleFileSelect(e: Event) {
  const target = e.target as HTMLInputElement
  const file = target.files?.[0]
  if (!file) return
  const reader = new FileReader()
  reader.onload = async (event) => {
    const content = event.target?.result as string
    if (typeof content === 'string') {
      if (await askConfirm(t('config.confirm_import_file', { name: file.name }))) {
        configContent.value = content
        codeEditorRef.value?.setEditorText(content)
        isDirty.value = true
        void validateContent(content, true)
        const res = await apiFetch('/api/config/model')
        if (res.ok) configModel.value = await res.json()
      }
    }
    if (fileInput.value) fileInput.value.value = ''
  }
  reader.readAsText(file)
}

// Backups
async function openBackupManager() {
  showBackupModal.value = true
  await fetchBackups()
}

async function fetchBackups() {
  try {
    const res = await apiFetch('/api/backups')
    const data = await res.json()
    if (res.ok) backups.value = data.backups || []
  } catch (e) {
    console.error(e)
  }
}

async function createManualBackup() {
  try {
    const res = await apiFetch('/api/backups', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ label: newBackupLabel.value })
    })
    if (res.ok) {
      newBackupLabel.value = ''
      await fetchBackups()
    }
  } catch (e) {
    toast.error(t('config.save_fail', { error: String(e), details: '' }))
  }
}

const showBackupDiffModal = ref(false)
const backupDiffName = ref('')
const backupDiffCurrent = ref('')
const backupDiffTarget = ref('')

async function previewBackupDiff(name: string) {
  try {
    const res = await apiFetch(`/api/backups/${encodeURIComponent(name)}/content`)
    const data = await res.json()
    if (res.ok && data.ok) {
      backupDiffName.value = name
      backupDiffCurrent.value = data.currentContent || ''
      backupDiffTarget.value = data.backupContent || ''
      showBackupDiffModal.value = true
    } else {
      toast.error(data.error || t('backup.diff_load_failed'))
    }
  } catch (e: any) {
    toast.error(t('common.request_failed', { error: e?.message || e }))
  }
}

async function restoreBackup(name: string) {
  if (!(await askConfirm(t('config.confirm_rollback_backup', { name })))) return
  try {
    const res = await apiFetch('/api/backups/restore', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name })
    })
    const data = await res.json()
    if (res.ok) {
      toast.success(t('config.rollback_success'))
      showBackupModal.value = false
      void loadConfig()
    } else {
      toast.error(t('config.rollback_fail', { error: data.error || '' }))
    }
  } catch (e: any) {
    toast.error(t('config.req_fail', { error: e.message }))
  }
}

async function deleteBackup(name: string) {
  if (!(await askConfirm(t('config.confirm_delete_backup', { name })))) return
  try {
    const res = await apiFetch(`/api/backups/${encodeURIComponent(name)}`, { method: 'DELETE' })
    if (res.ok) await fetchBackups()
  } catch (e) {
    toast.error(t('config.delete_fail', { error: String(e) }))
  }
}

watch(isDirty, (val) => {
  hasUnsavedChanges.value = Boolean(val)
})

function handleConfigKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's' && viewLevel.value === 'detail') {
    e.preventDefault()
    if (!saving.value) void saveConfig()
  } else if (e.key === 'Escape') {
    if (showDiffModal.value) showDiffModal.value = false
    else if (showBackupModal.value) showBackupModal.value = false
    else if (showSubNodesModal.value) showSubNodesModal.value = false
    else if (showNewProfileModal.value) showNewProfileModal.value = false
    else if (showCopyProfileModal.value) showCopyProfileModal.value = false
    else if (showSyntaxErrorModal.value) showSyntaxErrorModal.value = false
    else if (modals.showNodeModal.value) modals.showNodeModal.value = false
    else if (modals.showGroupModal.value) modals.showGroupModal.value = false
    else if (modals.showRouteModal.value) modals.showRouteModal.value = false
    else if (modals.showSubModal.value) modals.showSubModal.value = false
  }
}

onMounted(async () => {
  window.addEventListener('keydown', handleConfigKeydown)
  await fetchConfigProfiles()
  if (configProfiles.value.length > 0) {
    const active = configProfiles.value.find(p => p.isActive)
    currentSelectedConfig.value = active ? active.name : configProfiles.value[0].name
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleConfigKeydown)
  hasUnsavedChanges.value = false
})
</script>

<template>
  <div class="config-view">
    <!-- LEVEL 1: Configuration Profiles List View -->
    <ConfigProfilesList
      v-if="viewLevel === 'list'"
      :profiles="configProfiles"
      v-model:selected-names="selectedProfileNames"
      :is-all-selected="isAllSelected"
      :is-indeterminate="isIndeterminate"
      :importing-profile="importingProfile"
      :batch-deleting="batchDeleting"
      :activating-config="activatingConfig"
      @create="openCreateProfileModal"
      @import-file="handleProfileFileImport"
      @toggle-select-all="toggleSelectAllProfiles"
      @batch-delete="batchDeleteProfiles"
      @open-backup="openBackupManager"
      @edit="(name) => openEditProfile(name)"
      @activate="(name) => activateSelectedProfile(name)"
      @download="downloadProfile"
      @copy-modal="openCopyProfileModal"
      @quick-clone="quickCloneProfile"
      @delete="deleteProfile"
      @open-error="openErrorModal"
    />

    <!-- LEVEL 2: Configuration Detail Editor View -->
    <div v-else class="profile-detail-view">
      <header class="toolbar">
        <div class="toolbar-left">
          <button class="btn btn-secondary btn-sm btn-back" @click="backToProfilesList" :title="t('config.btn_back_to_profiles')">
            <ArrowLeft :size="14" />
            <span>{{ t('config.btn_back_to_profiles') }}</span>
          </button>

          <div class="mode-switcher">
            <button class="mode-btn" :class="{ active: currentMode === 'form' }" @click="switchMode('form')">
              <LayoutGrid :size="14" />
              <span>{{ t('config.mode.form') }}</span>
            </button>
            <button
              class="mode-btn"
              :class="{ active: currentMode === 'code', 'mode-btn-error': errorLineInfo !== null }"
              @click="switchMode('code')"
              :title="errorLineInfo ? ('代码存在语法错误' + (errorLineInfo.line ? ` (第 ${errorLineInfo.line} 行)` : '')) : t('config.mode.code')"
            >
              <Code :size="14" />
              <span>{{ t('config.mode.code') }}</span>
              <span v-if="errorLineInfo" class="code-error-badge-dot">●</span>
            </button>
          </div>

          <div class="profile-current-pill">
            <Files :size="14" class="text-primary mr-1" />
            <span class="profile-current-name">{{ currentSelectedConfig }}</span>
            <span v-if="currentProfileNote" class="profile-note-pill">{{ currentProfileNote }}</span>
            <span v-if="isDirty" class="dirty-dot" :title="t('config.dirty_tip')">●</span>
          </div>

          <span v-if="currentSelectedConfig === activeRunningConfig" class="badge-active-prominent ml-2">
            <CheckCircle2 :size="13" />
            <span>{{ t('config.status_active') }}</span>
          </span>
          <button
            v-else
            class="btn btn-sm btn-activate ml-2"
            :disabled="activatingConfig"
            @click="activateSelectedProfile(currentSelectedConfig)"
            :title="t('config.activate_btn')"
          >
            <Check :size="13" />
            <span>{{ activatingConfig ? t('config.action_activating') : t('config.action_activate') }}</span>
          </button>
        </div>

        <div class="toolbar-actions">
          <button class="btn btn-secondary" :disabled="validating" @click="validateContent(configContent, true)" :title="t('config.validate_btn')">
            <ShieldCheck class="icon" :size="15" />
            <span>{{ validating ? t('config.validating') : t('config.validate_btn') }}</span>
          </button>

          <input ref="fileInput" type="file" accept=".dae,.conf,.txt" class="hidden" @change="handleFileSelect" />
          <button class="btn btn-secondary" @click="triggerImport" :title="t('common.restore')">
            <Upload class="icon" :size="15" />
            <span>{{ t('common.restore') }}</span>
          </button>
          <button class="btn btn-secondary" @click="exportConfig" :title="t('common.download')">
            <Download class="icon" :size="15" />
            <span>{{ t('common.download') }}</span>
          </button>
          <button class="btn btn-secondary" @click="openBackupManager" :title="t('config.backup_btn')">
            <Archive class="icon" :size="15" />
            <span>{{ t('config.backup_btn') }}</span>
          </button>

          <div class="divider"></div>

          <label class="checkbox-label" :title="t('config.reload_switch')">
            <input type="checkbox" v-model="reloadAfterSave" />
            <span>{{ t('config.reload_switch') }}</span>
          </label>
          <label v-if="reloadAfterSave" class="checkbox-label" :title="t('config.safe_apply_tip')">
            <input type="checkbox" v-model="safeApply" />
            <span>{{ t('config.safe_apply_label') }}</span>
          </label>

          <button class="btn btn-secondary" :disabled="saving" @click="openSaveDiffPreview" :title="t('config.diff_btn_tip')">
            <Eye class="icon" :size="15" />
            <span>{{ t('config.diff_btn') }}</span>
          </button>
          <button class="btn btn-primary" :disabled="saving" @click="saveConfig">
            <Save class="icon" :size="15" />
            <span>{{ saving ? t('config.saving') : t('config.save_btn') }}</span>
          </button>
        </div>
      </header>

      <!-- Main Workspace Area -->
      <div class="workspace-area">
        <div v-if="currentMode === 'form'" class="form-mode-container">
          <div class="form-subnav">
            <button
              class="subnav-item"
              :class="{ active: activeSection === 'global', 'subnav-has-error': erroneousSection === 'global' }"
              @click="activeSection = 'global'"
            >
              <Sliders :size="15" />
              <span :class="{ 'text-danger font-bold': erroneousSection === 'global' }">{{ t('config.tab_global') }}</span>
              <span v-if="erroneousSection === 'global'" class="subnav-error-badge"><AlertTriangle :size="11" /> {{ t('config.error_badge') }}</span>
            </button>

            <button
              class="subnav-item"
              :class="{ active: activeSection === 'subscriptions', 'subnav-has-error': erroneousSection === 'subscriptions' }"
              @click="activeSection = 'subscriptions'"
            >
              <Download :size="15" />
              <span :class="{ 'text-danger font-bold': erroneousSection === 'subscriptions' }">{{ t('config.tab_subscriptions') }}</span>
              <span v-if="erroneousSection === 'subscriptions'" class="subnav-error-badge"><AlertTriangle :size="11" /> {{ t('config.error_badge') }}</span>
              <span v-else class="count-pill">{{ configModel.subscriptions.length }}</span>
            </button>

            <button
              class="subnav-item"
              :class="{ active: activeSection === 'nodes', 'subnav-has-error': erroneousSection === 'nodes' }"
              @click="activeSection = 'nodes'"
            >
              <Server :size="15" />
              <span :class="{ 'text-danger font-bold': erroneousSection === 'nodes' }">{{ t('config.tab_nodes') }}</span>
              <span v-if="erroneousSection === 'nodes'" class="subnav-error-badge"><AlertTriangle :size="11" /> {{ t('config.error_badge') }}</span>
              <span v-else class="count-pill">{{ configModel.nodes.length }}</span>
            </button>

            <button
              class="subnav-item"
              :class="{ active: activeSection === 'dns', 'subnav-has-error': erroneousSection === 'dns' }"
              @click="activeSection = 'dns'"
            >
              <Globe :size="15" />
              <span :class="{ 'text-danger font-bold': erroneousSection === 'dns' }">{{ t('config.tab_dns') }}</span>
              <span v-if="erroneousSection === 'dns'" class="subnav-error-badge"><AlertTriangle :size="11" /> {{ t('config.error_badge') }}</span>
              <span v-else class="count-pill">{{ configModel.dns?.upstreams?.length || 0 }}</span>
            </button>

            <button
              class="subnav-item"
              :class="{ active: activeSection === 'groups', 'subnav-has-error': erroneousSection === 'groups' }"
              @click="activeSection = 'groups'"
            >
              <Layers :size="15" />
              <span :class="{ 'text-danger font-bold': erroneousSection === 'groups' }">{{ t('config.tab_groups') }}</span>
              <span v-if="erroneousSection === 'groups'" class="subnav-error-badge"><AlertTriangle :size="11" /> {{ t('config.error_badge') }}</span>
              <span v-else class="count-pill">{{ configModel.groups.length }}</span>
            </button>

            <button
              class="subnav-item"
              :class="{ active: activeSection === 'routing', 'subnav-has-error': erroneousSection === 'routing' }"
              @click="activeSection = 'routing'"
            >
              <GitFork :size="15" />
              <span :class="{ 'text-danger font-bold': erroneousSection === 'routing' }">{{ t('config.tab_routing') }}</span>
              <span v-if="erroneousSection === 'routing'" class="subnav-error-badge"><AlertTriangle :size="11" /> {{ t('config.error_badge') }}</span>
              <span v-else class="count-pill">{{ configModel.routingRules.length }}</span>
            </button>
          </div>

          <ConfigGlobalSection
            v-if="activeSection === 'global'"
            :globals="configModel.globals"
            :has-error="erroneousSection === 'global'"
            :error-line-info="errorLineInfo"
            :error-message="validationStatus.message"
            @dirty="isDirty = true"
            @locate="switchToCodeAndLocate"
          />

          <ConfigSubsSection
            v-else-if="activeSection === 'subscriptions'"
            :subscriptions="configModel.subscriptions"
            :has-error="erroneousSection === 'subscriptions'"
            :error-line-info="errorLineInfo"
            :error-message="validationStatus.message"
            @add="modals.openAddSub"
            @fetch="fetchSubNodes"
            @delete="modals.deleteSub"
            @locate="switchToCodeAndLocate"
          />

          <ConfigNodesSection
            v-else-if="activeSection === 'nodes'"
            :nodes="configModel.nodes"
            :has-error="erroneousSection === 'nodes'"
            :error-line-info="errorLineInfo"
            :error-message="validationStatus.message"
            @add="modals.openAddNode"
            @edit="modals.openEditNode"
            @delete="modals.deleteNode"
            @locate="switchToCodeAndLocate"
          />

          <ConfigDnsSection
            v-else-if="activeSection === 'dns'"
            :dns="configModel.dns"
            :has-error="erroneousSection === 'dns'"
            :error-line-info="errorLineInfo"
            :error-message="validationStatus.message"
            @dirty="isDirty = true"
            @locate="switchToCodeAndLocate"
            @add-upstream="addDnsUpstream()"
            @remove-upstream="removeDnsUpstream"
            @add-rule="addDnsRequestRule()"
            @remove-rule="removeDnsRequestRule"
            @move-rule="moveDnsRequestRule"
            @quick-insert="quickInsertDnsRule"
          />

          <ConfigGroupsSection
            v-else-if="activeSection === 'groups'"
            :groups="configModel.groups"
            :has-error="erroneousSection === 'groups'"
            :error-line-info="errorLineInfo"
            :error-message="validationStatus.message"
            @add="modals.openAddGroup"
            @edit="modals.openEditGroup"
            @delete="modals.deleteGroup"
            @locate="switchToCodeAndLocate"
          />

          <ConfigRoutingSection
            v-else-if="activeSection === 'routing'"
            :rules="configModel.routingRules"
            :health-report="routingHealthReport"
            :highlighted-rule-index="highlightedRuleIndex"
            :has-error="erroneousSection === 'routing'"
            :error-line-info="errorLineInfo"
            :error-message="validationStatus.message"
            @add="modals.openAddRoute"
            @edit="modals.openEditRoute"
            @delete="modals.deleteRoute"
            @move-up="modals.moveRouteUp"
            @move-down="modals.moveRouteDown"
            @duplicate="modals.duplicateRoute"
            @highlight="highlightRule"
            @fix-private="modals.fixMissingPrivateBypass"
            @fix-fallback="modals.fixFallbackOrder"
            @locate="switchToCodeAndLocate"
          />
        </div>

        <ConfigCodeEditor
          ref="codeEditorRef"
          :visible="currentMode === 'code'"
          v-model:content="configContent"
          :error-line-info="errorLineInfo"
          v-model:active-syntax-error="activeSyntaxError"
          @dirty="isDirty = true"
        />
      </div>

      <!-- Status Bar Footer -->
      <footer class="status-bar">
        <div class="status-left">
          <div
            v-if="validationStatus.checked"
            class="val-indicator"
            :class="{ valid: validationStatus.valid, invalid: !validationStatus.valid }"
          >
            <CheckCircle2 v-if="validationStatus.valid" class="icon" :size="14" />
            <AlertCircle v-else class="icon" :size="14" />
            <span class="val-msg">{{ validationStatus.message }}</span>
          </div>
          <div v-else class="val-indicator neutral">
            <span class="val-msg">{{ t('config.val_not_checked') }}</span>
          </div>
        </div>

        <div class="status-right">
          <span>{{ t('config.last_modified', { time: formatDate(lastModTime) }) }}</span>
          <button class="btn-text" @click="() => loadConfig()" :title="t('common.reload_disk')">
            <RefreshCw class="icon" :size="12" /> {{ t('common.reload') }}
          </button>
        </div>
      </footer>
    </div>

    <!-- Inline Editor Modals (Node / Group / Route / Sub) -->
    <ConfigEditModals
      :show-node-modal="modals.showNodeModal.value"
      :node-modal-mode="modals.nodeModalMode.value"
      :editing-node="modals.editingNode.value"
      :available-nodes="modals.availableNodes.value"
      :show-group-modal="modals.showGroupModal.value"
      :group-modal-mode="modals.groupModalMode.value"
      :editing-group="modals.editingGroup.value"
      v-model:node-search-query="modals.nodeSearchQuery.value"
      :available-subscriptions="modals.availableSubscriptions.value"
      :group-candidate-nodes="modals.groupCandidateNodes.value"
      :filtered-all-nodes="modals.filteredAllNodes.value"
      :group-dae-preview="modals.groupDaePreview.value"
      :show-route-modal="modals.showRouteModal.value"
      :route-modal-mode="modals.routeModalMode.value"
      v-model:route-modal-tab="modals.routeModalTab.value"
      v-model:route-input-mode="modals.routeInputMode.value"
      v-model:selected-preset-id="modals.selectedPresetId.value"
      :builder-items="modals.builderItems.value"
      :editing-route="modals.editingRoute.value"
      :routing-presets-list="routingPresetsList"
      :routing-syntax-guide-list="routingSyntaxGuideList"
      :groups="configModel.groups"
      :show-sub-modal="modals.showSubModal.value"
      :editing-sub="modals.editingSub.value"
      @close-node="modals.showNodeModal.value = false"
      @save-node="modals.saveNodeModal"
      @close-group="modals.showGroupModal.value = false"
      @save-group="modals.saveGroupModal"
      @toggle-node-key="modals.toggleSelectNodeKey"
      @select-all-nodes="modals.selectAllFilteredNodes"
      @clear-selected-nodes="modals.clearSelectedNodes"
      @close-route="modals.showRouteModal.value = false"
      @save-route="modals.saveRouteModal"
      @apply-preset="modals.applyPreset"
      @update-builder="modals.updateConditionFromBuilder"
      @add-builder-item="modals.addBuilderItem"
      @remove-builder-item="modals.removeBuilderItem"
      @apply-example="modals.applyExampleToRoute"
      @close-sub="modals.showSubModal.value = false"
      @save-sub="modals.saveSubModal"
    />

    <!-- Backup Modal -->
    <ConfigBackupModal
      :visible="showBackupModal"
      :backups="backups"
      @close="showBackupModal = false"
      @create="(lbl) => { newBackupLabel = lbl; createManualBackup() }"
      @diff="previewBackupDiff"
      @restore="restoreBackup"
      @delete="deleteBackup"
    />

    <!-- Backup Diff Preview Modal -->
    <ConfigDiffModal
      :visible="showBackupDiffModal"
      :config-name="backupDiffName"
      :original-content="backupDiffCurrent"
      :current-content="backupDiffTarget"
      :saving="false"
      :reload-after-save="false"
      :safe-apply="false"
      :custom-title="t('backup.diff_title', { name: backupDiffName })"
      :confirm-label="t('backup.diff_confirm_restore')"
      @close="showBackupDiffModal = false"
      @confirm-save="() => { showBackupDiffModal = false; restoreBackup(backupDiffName) }"
    />

    <!-- New Profile / Copy Profile / Syntax Error Modals -->
    <ConfigProfileModals
      :show-new="showNewProfileModal"
      v-model:new-name="newProfileName"
      v-model:new-note="newProfileNote"
      :show-copy="showCopyProfileModal"
      v-model:copy-name="copyProfileName"
      :source-config-name="currentSelectedConfig"
      :show-syntax-error="showSyntaxErrorModal"
      :error-profile-name="currentErrorProfile?.name || ''"
      :error-profile-msg="currentErrorProfile?.errorMsg || ''"
      @close-new="showNewProfileModal = false"
      @create-new="createNewProfile"
      @close-copy="showCopyProfileModal = false"
      @confirm-copy="copyCurrentProfile"
      @close-error="showSyntaxErrorModal = false"
      @fix-edit="(name) => { showSyntaxErrorModal = false; openEditProfile(name) }"
      @fix-code="(name) => { showSyntaxErrorModal = false; openEditProfile(name, undefined, true) }"
    />

    <!-- Subscription Nodes Modal -->
    <ConfigSubNodesModal
      :visible="showSubNodesModal"
      :tag="currentSubTag"
      :loading="fetchingSubNodes"
      :nodes="subFetchedNodes"
      :selected-count="selectedSubNodesCount"
      :select-all="selectAllSubNodes"
      @close="showSubNodesModal = false"
      @toggle-select-all="toggleSelectAllSubNodes"
      @import-selected="importSelectedSubNodes"
    />

    <!-- Config Diff Preview Modal -->
    <ConfigDiffModal
      :visible="showDiffModal"
      :config-name="currentSelectedConfig"
      :original-content="originalConfigContent"
      :current-content="configContent"
      :saving="saving"
      :reload-after-save="reloadAfterSave"
      :safe-apply="safeApply"
      :validate-state="validating ? 'checking' : (validationStatus.checked ? (validationStatus.valid ? 'valid' : 'invalid') : 'idle')"
      :validate-message="validationStatus.message || ''"
      @close="showDiffModal = false"
      @confirm-save="saveConfig"
    />
  </div>
</template>
