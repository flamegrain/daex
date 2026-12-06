<script setup lang="ts">
import { ref, watch } from 'vue'
import {
  Upload,
  FileText,
  Sparkles,
  CheckCircle2,
  AlertTriangle,
  RefreshCw,
  X,
  ArrowRightLeft,
  Save
} from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { toast } from '../../composables/useToast'
import { apiFetch } from '../../utils/apiClient'

interface ConvertStats {
  nodes: number
  subscriptions: number
  groups: number
  routingRules: number
  dnsUpstreams: number
  skippedNodes: number
  skippedRules: number
}

interface ConvertPreview {
  ok: boolean
  detectedFormat: string
  formatLabel: string
  converted: boolean
  suggestedName: string
  suggestedNote: string
  content: string
  stats: ConvertStats
  warnings: string[]
  valid: boolean
  validateMsg?: string
}

const props = defineProps<{
  visible: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'saved', payload: { name: string; openAfter: boolean; configs?: unknown[] }): void
}>()

const inputTab = ref<'file' | 'paste'>('file')
const sourceFormat = ref('auto')
const pastedContent = ref('')
const selectedFilename = ref('')
const dragging = ref(false)
const converting = ref(false)
const saving = ref(false)
const convertError = ref('')

const preview = ref<ConvertPreview | null>(null)
const targetName = ref('')
const targetNote = ref('')
const editableContent = ref('')

const fileInputRef = ref<HTMLInputElement | null>(null)

const formatOptions = [
  { value: 'auto', labelKey: 'config.import_fmt_auto' },
  { value: 'clash', label: 'Clash / Mihomo (YAML)' },
  { value: 'singbox', label: 'sing-box (JSON)' },
  { value: 'v2ray', label: 'V2Ray / Xray / v2rayN (JSON)' },
  { value: 'surge', label: 'Surge / Shadowrocket / Loon (INI)' },
  { value: 'quantumultx', label: 'Quantumult X (CONF)' },
  { value: 'uri_list', labelKey: 'config.import_fmt_uri' },
  { value: 'dae', labelKey: 'config.import_fmt_dae' }
]

watch(
  () => props.visible,
  (open) => {
    if (open) {
      resetState()
    }
  }
)

function resetState() {
  convertError.value = ''
  preview.value = null
  targetName.value = ''
  targetNote.value = ''
  editableContent.value = ''
  selectedFilename.value = ''
  pastedContent.value = ''
  sourceFormat.value = 'auto'
  dragging.value = false
}

function triggerFileSelect() {
  fileInputRef.value?.click()
}

async function handleFilePicked(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  await convertUploadedFile(file)
  input.value = ''
}

async function handleDrop(e: DragEvent) {
  dragging.value = false
  const file = e.dataTransfer?.files?.[0]
  if (!file) return
  await convertUploadedFile(file)
}

async function convertUploadedFile(file: File) {
  converting.value = true
  convertError.value = ''
  selectedFilename.value = file.name
  try {
    const formData = new FormData()
    formData.append('file', file)
    formData.append('format', sourceFormat.value)
    const res = await apiFetch('/api/configs/import/convert', {
      method: 'POST',
      body: formData
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      applyPreview(data)
    } else {
      convertError.value = data.error || t('config.import_convert_failed')
      preview.value = null
    }
  } catch (err: unknown) {
    convertError.value = err instanceof Error ? err.message : String(err)
  } finally {
    converting.value = false
  }
}

async function convertPastedText() {
  if (!pastedContent.value.trim()) {
    toast.warn(t('config.import_paste_empty'))
    return
  }
  converting.value = true
  convertError.value = ''
  try {
    const res = await apiFetch('/api/configs/import/convert', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        content: pastedContent.value,
        filename: selectedFilename.value || '',
        format: sourceFormat.value
      })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      applyPreview(data)
    } else {
      convertError.value = data.error || t('config.import_convert_failed')
      preview.value = null
    }
  } catch (err: unknown) {
    convertError.value = err instanceof Error ? err.message : String(err)
  } finally {
    converting.value = false
  }
}

function applyPreview(data: ConvertPreview) {
  preview.value = data
  targetName.value = data.suggestedName || 'imported.dae'
  targetNote.value = data.suggestedNote || ''
  editableContent.value = data.content || ''
}

async function saveConvertedProfile(openAfter: boolean) {
  const name = targetName.value.trim()
  if (!name || !editableContent.value.trim()) {
    toast.warn(t('config.import_name_content_req'))
    return
  }
  saving.value = true
  try {
    const res = await apiFetch('/api/configs/import/save', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        name,
        note: targetNote.value.trim(),
        content: editableContent.value
      })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      if (data.valid) {
        toast.success(t('config.import_success_valid', { name: data.name }))
      } else {
        toast.warn(t('config.import_warn_invalid', { name: data.name }))
      }
      emit('saved', { name: data.name, openAfter, configs: data.configs })
      emit('close')
    } else {
      toast.error(data.error || t('config.import_failed'))
    }
  } catch (err: unknown) {
    const msg = err instanceof Error ? err.message : String(err)
    toast.error(t('common.request_failed', { error: msg }))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div v-if="visible" class="ui-modal-mask" @click.self="$emit('close')">
    <div class="ui-modal lg import-modal">
      <div class="ui-modal-head">
        <div class="import-head-title">
          <ArrowRightLeft :size="16" class="t-accent" />
          <h3>{{ t('config.import_modal_title') }}</h3>
        </div>
        <button class="ui-btn icon sm ghost" @click="$emit('close')">
          <X :size="15" />
        </button>
      </div>

      <div class="ui-modal-body import-body">
        <!-- Supported clients hint bar -->
        <div class="import-clients-bar">
          <span class="t-caption t-muted">{{ t('config.import_supported_label') }}</span>
          <div class="client-chips">
            <span class="client-chip">Clash / Mihomo</span>
            <span class="client-chip">sing-box</span>
            <span class="client-chip">V2Ray / Xray</span>
            <span class="client-chip">Surge / Shadowrocket</span>
            <span class="client-chip">Quantumult X</span>
            <span class="client-chip">URI / Base64</span>
            <span class="client-chip">.dae</span>
          </div>
        </div>

        <!-- Stage 1: Upload or Paste -->
        <template v-if="!preview">
          <div class="import-controls-row">
            <div class="ui-seg">
              <button type="button" :class="{ active: inputTab === 'file' }" @click="inputTab = 'file'">
                <Upload :size="13" /> {{ t('config.import_tab_file') }}
              </button>
              <button type="button" :class="{ active: inputTab === 'paste' }" @click="inputTab = 'paste'">
                <FileText :size="13" /> {{ t('config.import_tab_paste') }}
              </button>
            </div>

            <div class="format-picker">
              <label class="t-caption t-muted">{{ t('config.import_source_format') }}</label>
              <select v-model="sourceFormat" class="ui-select format-sel">
                <option v-for="opt in formatOptions" :key="opt.value" :value="opt.value">
                  {{ opt.labelKey ? t(opt.labelKey) : opt.label }}
                </option>
              </select>
            </div>
          </div>

          <div
            v-if="inputTab === 'file'"
            class="drop-zone"
            :class="{ dragging, busy: converting }"
            @click="triggerFileSelect"
            @dragover.prevent="dragging = true"
            @dragleave.prevent="dragging = false"
            @drop.prevent="handleDrop"
          >
            <RefreshCw v-if="converting" :size="26" class="spin t-accent" />
            <Upload v-else :size="26" class="t-accent" />
            <div class="drop-title">
              {{ converting ? t('config.import_converting') : t('config.import_drop_title') }}
            </div>
            <div class="drop-sub t-caption t-muted">
              {{ t('config.import_drop_sub') }}
            </div>
            <input
              ref="fileInputRef"
              type="file"
              accept=".dae,.yaml,.yml,.json,.conf,.txt,.sub"
              class="hidden"
              @change="handleFilePicked"
            />
          </div>

          <div v-else class="paste-box">
            <textarea
              v-model="pastedContent"
              rows="10"
              class="ui-input mono paste-textarea"
              :placeholder="t('config.import_paste_ph')"
            ></textarea>
            <div class="paste-actions">
              <button
                type="button"
                class="ui-btn primary"
                :disabled="converting || !pastedContent.trim()"
                @click="convertPastedText"
              >
                <Sparkles :size="14" :class="{ spin: converting }" />
                <span>{{ converting ? t('config.import_converting') : t('config.import_btn_convert') }}</span>
              </button>
            </div>
          </div>

          <div v-if="convertError" class="ui-alert err">
            <AlertTriangle :size="15" />
            <span>{{ convertError }}</span>
          </div>
        </template>

        <!-- Stage 2: Converted Preview + Validation + Save -->
        <template v-else>
          <div class="preview-summary-bar">
            <div class="preview-badges">
              <span class="ui-badge accent">{{ preview.formatLabel }}</span>
              <span v-if="preview.converted" class="ui-badge">{{ t('config.import_converted_badge') }}</span>
              <span class="ui-badge" :class="preview.valid ? 'ok' : 'warn'">
                <CheckCircle2 v-if="preview.valid" :size="12" />
                <AlertTriangle v-else :size="12" />
                {{ preview.valid ? t('config.import_valid_ok') : t('config.import_valid_warn') }}
              </span>
            </div>
            <button type="button" class="ui-btn sm ghost" @click="preview = null">
              {{ t('config.import_reselect') }}
            </button>
          </div>

          <!-- Stats Grid -->
          <div class="preview-stats">
            <div class="pstat">
              <span class="pstat-lbl">{{ t('config.import_stat_nodes') }}</span>
              <strong class="pstat-val mono">{{ preview.stats.nodes }}</strong>
            </div>
            <div class="pstat">
              <span class="pstat-lbl">{{ t('config.import_stat_subs') }}</span>
              <strong class="pstat-val mono">{{ preview.stats.subscriptions }}</strong>
            </div>
            <div class="pstat">
              <span class="pstat-lbl">{{ t('config.import_stat_groups') }}</span>
              <strong class="pstat-val mono">{{ preview.stats.groups }}</strong>
            </div>
            <div class="pstat">
              <span class="pstat-lbl">{{ t('config.import_stat_rules') }}</span>
              <strong class="pstat-val mono">{{ preview.stats.routingRules }}</strong>
            </div>
          </div>

          <!-- Warnings / Validate message -->
          <div v-if="!preview.valid && preview.validateMsg" class="ui-alert warn">
            <AlertTriangle :size="14" />
            <span class="mono t-small">{{ preview.validateMsg }}</span>
          </div>
          <div v-if="preview.warnings.length > 0" class="import-warnings">
            <div v-for="(w, i) in preview.warnings" :key="i" class="warn-line">
              <AlertTriangle :size="13" class="t-warn" />
              <span>{{ w }}</span>
            </div>
          </div>

          <!-- Target File Name & Note -->
          <div class="target-fields-grid">
            <div class="ui-field">
              <label>{{ t('config.import_target_name') }}</label>
              <input v-model="targetName" class="ui-input mono" placeholder="imported.dae" />
            </div>
            <div class="ui-field">
              <label>{{ t('config.import_target_note') }}</label>
              <input v-model="targetNote" class="ui-input" />
            </div>
          </div>

          <!-- Editable Generated .dae Preview -->
          <div class="ui-field">
            <label>{{ t('config.import_dae_preview') }}</label>
            <textarea
              v-model="editableContent"
              rows="11"
              class="ui-input mono dae-preview-area"
              spellcheck="false"
            ></textarea>
          </div>
        </template>
      </div>

      <div class="ui-modal-foot">
        <button type="button" class="ui-btn" @click="$emit('close')">{{ t('common.cancel') }}</button>
        <template v-if="preview">
          <button
            type="button"
            class="ui-btn"
            :disabled="saving"
            @click="saveConvertedProfile(false)"
          >
            <Save :size="14" />
            <span>{{ saving ? t('common.saving') : t('config.import_btn_save') }}</span>
          </button>
          <button
            type="button"
            class="ui-btn primary"
            :disabled="saving"
            @click="saveConvertedProfile(true)"
          >
            <Sparkles :size="14" />
            <span>{{ saving ? t('common.saving') : t('config.import_btn_save_edit') }}</span>
          </button>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.import-modal {
  max-width: 760px;
}
.import-head-title {
  display: flex;
  align-items: center;
  gap: 8px;
}
.import-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
  max-height: 75vh;
  overflow-y: auto;
}
.import-clients-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 10px;
  padding: 8px 12px;
  border-radius: var(--r-md);
  background: var(--bg-inset);
  border: 1px solid var(--border);
}
.client-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}
.client-chip {
  padding: 1px 7px;
  border-radius: var(--r-sm);
  background: var(--bg-surface);
  border: 1px solid var(--border);
  font-size: var(--fs-xs);
  color: var(--text-2);
}
.import-controls-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
}
.format-picker {
  display: flex;
  align-items: center;
  gap: 8px;
}
.format-sel {
  min-width: 190px;
  height: var(--ctrl-h-sm);
  font-size: var(--fs-xs);
}
.drop-zone {
  border: 1.5px dashed var(--border-strong);
  border-radius: var(--r-lg);
  background: var(--bg-inset);
  padding: 36px 20px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  cursor: pointer;
  text-align: center;
  transition: border-color 0.15s ease, background 0.15s ease;
}
.drop-zone:hover,
.drop-zone.dragging {
  border-color: var(--accent);
  background: var(--accent-soft);
}
.drop-zone.busy {
  pointer-events: none;
  opacity: 0.7;
}
.drop-title {
  font-size: var(--fs-md);
  font-weight: var(--fw-semibold);
  color: var(--text-1);
}
.drop-sub {
  max-width: 460px;
  line-height: 1.5;
}
.hidden {
  display: none;
}
.paste-box {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.paste-textarea,
.dae-preview-area {
  width: 100%;
  resize: vertical;
  font-size: var(--fs-xs);
  line-height: 1.5;
  padding: 10px 12px;
  min-height: 190px;
}
.paste-actions {
  display: flex;
  justify-content: flex-end;
}
.preview-summary-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}
.preview-badges {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}
.preview-stats {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 8px;
}
@media (max-width: 600px) {
  .preview-stats {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
.pstat {
  background: var(--bg-inset);
  border: 1px solid var(--border);
  border-radius: var(--r-md);
  padding: 8px 12px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.pstat-lbl {
  font-size: var(--fs-xs);
  color: var(--text-3);
}
.pstat-val {
  font-size: var(--fs-lg);
  color: var(--text-1);
}
.import-warnings {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 8px 12px;
  border-radius: var(--r-md);
  background: var(--warn-soft);
  border: 1px solid color-mix(in srgb, var(--warn) 30%, transparent);
  font-size: var(--fs-xs);
  color: var(--text-1);
}
.warn-line {
  display: flex;
  align-items: flex-start;
  gap: 6px;
}
.target-fields-grid {
  display: grid;
  grid-template-columns: minmax(180px, 1fr) minmax(220px, 1.4fr);
  gap: 10px;
}
@media (max-width: 600px) {
  .target-fields-grid {
    grid-template-columns: 1fr;
  }
}
</style>
