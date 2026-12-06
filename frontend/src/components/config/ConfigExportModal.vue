<script setup lang="ts">
import { ref, computed } from 'vue'
import { X, Share2, Download, Copy, Check, RefreshCw, Link2 } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { apiFetch } from '../../utils/apiClient'
import { pushToast } from '../../composables/useToast'

const open = ref(false)
const format = ref<'clash' | 'singbox' | 'base64' | 'uri'>('clash')
const includeSubNodes = ref(true)
const loading = ref(false)
const copied = ref(false)
const result = ref<{
  format: string
  filename: string
  content: string
  nodesCount: number
  groupsCount: number
  rulesCount: number
  warnings?: string[]
} | null>(null)

// Opt-in tokenized pull subscription URL
const tokenCfg = ref<{ enabled: boolean; token: string }>({ enabled: false, token: '' })
const savingToken = ref(false)
const copiedPullUrl = ref(false)

const pullUrl = computed(() => {
  if (!tokenCfg.value.enabled || !tokenCfg.value.token) return ''
  return `${window.location.origin}/api/sub/export?format=${format.value}&subs=${includeSubNodes.value ? '1' : '0'}&token=${tokenCfg.value.token}`
})

async function generateExport() {
  loading.value = true
  try {
    const res = await apiFetch('/api/config/export-format', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        format: format.value,
        includeSubNodes: includeSubNodes.value
      })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      result.value = data.result
    } else {
      pushToast('error', data.error || `HTTP ${res.status}`)
    }
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    loading.value = false
  }
}

async function fetchTokenConfig() {
  try {
    const res = await apiFetch('/api/settings/export-token')
    const data = await res.json()
    if (res.ok && data.ok && data.config) {
      tokenCfg.value = data.config
    }
  } catch {
    // ignore
  }
}

async function updateToken(enabled: boolean, rotate = false) {
  savingToken.value = true
  try {
    const res = await apiFetch('/api/settings/export-token', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled, rotate })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      tokenCfg.value = data.config
      pushToast('success', t('cfg_export.token_saved'))
    }
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    savingToken.value = false
  }
}

async function copyText(text: string, isPull = false) {
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    if (isPull) {
      copiedPullUrl.value = true
      setTimeout(() => { copiedPullUrl.value = false }, 1800)
    } else {
      copied.value = true
      setTimeout(() => { copied.value = false }, 1800)
    }
    pushToast('success', t('common.copied'))
  } catch {
    pushToast('error', t('common.copy_failed'))
  }
}

function downloadFile() {
  if (!result.value) return
  const blob = new Blob([result.value.content], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = result.value.filename
  a.click()
  URL.revokeObjectURL(url)
}

function show() {
  open.value = true
  void fetchTokenConfig()
  void generateExport()
}

defineExpose({ show })
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="ce-backdrop" @click.self="open = false">
      <div class="ce-modal" role="dialog" aria-modal="true">
        <div class="ce-head">
          <div class="ce-title">
            <Share2 :size="16" class="t-accent" />
            <h3>{{ t('cfg_export.title') }}</h3>
          </div>
          <button class="ui-btn icon sm ghost" @click="open = false">
            <X :size="15" />
          </button>
        </div>

        <div class="ce-body">
          <p class="t-small t-muted">{{ t('cfg_export.desc') }}</p>

          <div class="ce-controls">
            <div class="ce-formats">
              <button
                v-for="f in ([
                  { id: 'clash', label: 'Clash / Mihomo YAML' },
                  { id: 'singbox', label: 'sing-box JSON' },
                  { id: 'base64', label: 'Base64 Sub' },
                  { id: 'uri', label: 'URI List' }
                ] as const)"
                :key="f.id"
                type="button"
                class="ui-btn sm"
                :class="format === f.id ? 'primary' : 'ghost'"
                @click="format = f.id; generateExport()"
              >{{ f.label }}</button>
            </div>
            <label class="ce-check">
              <input type="checkbox" v-model="includeSubNodes" @change="generateExport" />
              <span class="t-small">{{ t('cfg_export.include_subs') }}</span>
            </label>
          </div>

          <div v-if="result" class="ce-stats">
            <span class="ui-badge ok">{{ t('cfg_export.stat_nodes').replace('{n}', String(result.nodesCount)) }}</span>
            <span class="ui-badge info">{{ t('cfg_export.stat_groups').replace('{n}', String(result.groupsCount)) }}</span>
            <span class="ui-badge">{{ t('cfg_export.stat_rules').replace('{n}', String(result.rulesCount)) }}</span>
          </div>

          <div v-if="result?.warnings?.length" class="ui-alert warn">
            <div class="ce-warns t-caption">
              <div v-for="(w, i) in result.warnings.slice(0, 4)" :key="i">{{ w }}</div>
            </div>
          </div>

          <textarea
            class="ui-textarea mono ce-preview"
            readonly
            :value="loading ? t('common.loading') : (result?.content || '')"
            rows="12"
          ></textarea>

          <!-- Opt-in Tokenized Pull Subscription URL -->
          <div class="ui-panel">
            <div class="ui-panel-head">
              <h3><Link2 :size="14" /> {{ t('cfg_export.pull_title') }}</h3>
              <div class="ui-panel-tools">
                <label class="ce-check">
                  <input
                    type="checkbox"
                    :checked="tokenCfg.enabled"
                    :disabled="savingToken"
                    @change="updateToken(($event.target as HTMLInputElement).checked, false)"
                  />
                  <span class="t-small">{{ tokenCfg.enabled ? t('common.enabled') : t('common.disabled') }}</span>
                </label>
                <button
                  v-if="tokenCfg.enabled"
                  type="button"
                  class="ui-btn sm ghost"
                  :disabled="savingToken"
                  @click="updateToken(true, true)"
                >
                  <RefreshCw :size="12" />
                  <span>{{ t('cfg_export.rotate_token') }}</span>
                </button>
              </div>
            </div>
            <div class="ui-panel-body">
              <p class="t-caption t-muted">{{ t('cfg_export.pull_desc') }}</p>
              <div v-if="pullUrl" class="ce-pull-row">
                <input class="ui-input mono" readonly :value="pullUrl" />
                <button type="button" class="ui-btn sm primary" @click="copyText(pullUrl, true)">
                  <Check v-if="copiedPullUrl" :size="13" />
                  <Copy v-else :size="13" />
                  <span>{{ copiedPullUrl ? t('common.copied') : t('common.copy') }}</span>
                </button>
              </div>
            </div>
          </div>
        </div>

        <div class="ce-foot">
          <button class="ui-btn ghost" @click="open = false">{{ t('common.close') }}</button>
          <button class="ui-btn" :disabled="!result" @click="copyText(result?.content || '', false)">
            <Check v-if="copied" :size="13" />
            <Copy v-else :size="13" />
            <span>{{ copied ? t('common.copied') : t('common.copy') }}</span>
          </button>
          <button class="ui-btn primary" :disabled="!result" @click="downloadFile">
            <Download :size="13" />
            <span>{{ t('cfg_export.download_btn') }}</span>
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.ce-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--sp-4);
}
.ce-modal {
  width: min(760px, 96vw);
  max-height: 92vh;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-pop);
}
.ce-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3) var(--sp-4);
  border-bottom: 1px solid var(--border);
}
.ce-title {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}
.ce-title h3 {
  font-size: var(--fs-lg);
  font-weight: var(--fw-semibold);
}
.ce-body {
  padding: var(--sp-4);
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.ce-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: var(--sp-2);
}
.ce-formats {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.ce-check {
  display: flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
}
.ce-stats {
  display: flex;
  flex-wrap: wrap;
  gap: var(--sp-2);
}
.ce-warns {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.ce-preview {
  width: 100%;
  font-size: var(--fs-xs);
  min-height: 200px;
}
.ce-pull-row {
  display: flex;
  gap: var(--sp-2);
  margin-top: var(--sp-2);
}
.ce-pull-row input {
  flex: 1;
  min-width: 0;
  font-size: var(--fs-xs);
}
.ce-foot {
  display: flex;
  justify-content: flex-end;
  gap: var(--sp-2);
  padding: var(--sp-3) var(--sp-4);
  border-top: 1px solid var(--border);
}
</style>
