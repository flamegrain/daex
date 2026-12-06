<script setup lang="ts">
import { ref } from 'vue'
import { X, ShieldCheck, CloudDownload, RefreshCw, Trash2, Plus, Wrench, AlertTriangle, CheckCircle2 } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { apiFetch } from '../../utils/apiClient'
import { pushToast } from '../../composables/useToast'

interface LintIssue {
  severity: 'error' | 'warn' | 'info'
  code: string
  line: number
  rule: string
  message: string
  autoFixable: boolean
}

interface LintReport {
  totalRules: number
  enabledRules: number
  issues: LintIssue[]
  autoFixCount: number
}

interface RuleProvider {
  id: string
  name: string
  url: string
  format: string
  target: string
  enabled: boolean
  maxEntries?: number
  ruleCount: number
  lastSyncAt?: string
  lastSyncErr?: string
}

interface ProviderPreset {
  name: string
  url: string
  format: string
  target: string
}

const emit = defineEmits<{ (e: 'changed'): void }>()

const open = ref(false)
const activeTab = ref<'lint' | 'providers'>('lint')

// Linter state
const linting = ref(false)
const fixing = ref(false)
const lintReport = ref<LintReport | null>(null)

// Providers state
const loadingProviders = ref(false)
const syncingProviders = ref(false)
const providers = ref<RuleProvider[]>([])
const presets = ref<ProviderPreset[]>([])
const newName = ref('')
const newUrl = ref('')
const newTarget = ref('block')
const newFormat = ref('auto')

async function runLint() {
  linting.value = true
  try {
    const res = await apiFetch('/api/routing/lint', { method: 'POST' })
    const data = await res.json()
    if (res.ok && data.ok) {
      lintReport.value = data.report
    }
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    linting.value = false
  }
}

async function runAutoFix() {
  fixing.value = true
  try {
    const res = await apiFetch('/api/routing/lint/fix', { method: 'POST' })
    const data = await res.json()
    if (!res.ok) {
      pushToast('error', data.error || `HTTP ${res.status}`)
      return
    }
    lintReport.value = data.report
    pushToast('success', t('rule_tools.fixed_toast').replace('{n}', String(data.removed || 0)))
    emit('changed')
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    fixing.value = false
  }
}

async function fetchProviders() {
  loadingProviders.value = true
  try {
    const res = await apiFetch('/api/routing/providers')
    const data = await res.json()
    if (res.ok && data.ok) {
      providers.value = data.providers || []
      presets.value = data.presets || []
    }
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    loadingProviders.value = false
  }
}

async function saveProvider(p: Partial<RuleProvider>) {
  try {
    const res = await apiFetch('/api/routing/providers', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        id: p.id || '',
        name: p.name,
        url: p.url,
        format: p.format || 'auto',
        target: p.target || 'block',
        enabled: p.enabled ?? true,
        maxEntries: p.maxEntries || 500
      })
    })
    const data = await res.json()
    if (!res.ok) {
      pushToast('error', data.error || `HTTP ${res.status}`)
      return
    }
    providers.value = data.providers || []
    pushToast('success', t('rule_tools.provider_saved'))
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  }
}

async function addCustomProvider() {
  if (!newName.value.trim() || !newUrl.value.trim()) return
  await saveProvider({
    name: newName.value.trim(),
    url: newUrl.value.trim(),
    format: newFormat.value,
    target: newTarget.value.trim() || 'block',
    enabled: true
  })
  newName.value = ''
  newUrl.value = ''
}

async function deleteProvider(id: string) {
  try {
    const res = await apiFetch(`/api/routing/providers/${encodeURIComponent(id)}`, { method: 'DELETE' })
    const data = await res.json()
    if (res.ok && data.ok) {
      providers.value = data.providers || []
      pushToast('success', t('rule_tools.provider_deleted'))
      emit('changed')
    }
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  }
}

async function syncProviders() {
  syncingProviders.value = true
  try {
    const res = await apiFetch('/api/routing/providers/sync', { method: 'POST' })
    const data = await res.json()
    if (!res.ok) {
      pushToast('error', data.error || `HTTP ${res.status}`)
      return
    }
    providers.value = data.providers || []
    pushToast('success', t('rule_tools.provider_synced'))
    emit('changed')
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    syncingProviders.value = false
  }
}

function show(tab: 'lint' | 'providers' = 'lint') {
  activeTab.value = tab
  open.value = true
  void runLint()
  void fetchProviders()
}

defineExpose({ show })
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="rt-backdrop" @click.self="open = false">
      <div class="rt-modal" role="dialog" aria-modal="true">
        <div class="rt-head">
          <div class="rt-tabs">
            <button
              type="button"
              class="ui-btn sm"
              :class="activeTab === 'lint' ? 'primary' : 'ghost'"
              @click="activeTab = 'lint'"
            >
              <ShieldCheck :size="14" />
              <span>{{ t('rule_tools.tab_lint') }}</span>
            </button>
            <button
              type="button"
              class="ui-btn sm"
              :class="activeTab === 'providers' ? 'primary' : 'ghost'"
              @click="activeTab = 'providers'"
            >
              <CloudDownload :size="14" />
              <span>{{ t('rule_tools.tab_providers') }}</span>
            </button>
          </div>
          <button class="ui-btn icon sm ghost" @click="open = false">
            <X :size="15" />
          </button>
        </div>

        <div class="rt-body">
          <!-- TAB 1: RULE LINTER -->
          <template v-if="activeTab === 'lint'">
            <div class="rt-bar">
              <span class="t-small t-muted">{{ t('rule_tools.lint_desc') }}</span>
              <div class="rt-bar-actions">
                <button class="ui-btn sm ghost" :disabled="linting" @click="runLint">
                  <RefreshCw :size="13" :class="{ spin: linting }" />
                  <span>{{ t('rule_tools.rescan') }}</span>
                </button>
                <button
                  v-if="lintReport && lintReport.autoFixCount > 0"
                  class="ui-btn sm primary"
                  :disabled="fixing"
                  @click="runAutoFix"
                >
                  <Wrench :size="13" />
                  <span>{{ t('rule_tools.fix_btn').replace('{n}', String(lintReport.autoFixCount)) }}</span>
                </button>
              </div>
            </div>

            <div v-if="lintReport" class="rt-summary">
              <span class="ui-badge">{{ t('rule_tools.total_rules').replace('{n}', String(lintReport.totalRules)) }}</span>
              <span class="ui-badge" :class="lintReport.issues.length === 0 ? 'ok' : 'warn'">
                {{ t('rule_tools.issues_count').replace('{n}', String(lintReport.issues.length)) }}
              </span>
            </div>

            <div v-if="lintReport && lintReport.issues.length === 0" class="rt-clean">
              <CheckCircle2 :size="20" class="t-ok" />
              <span class="t-small">{{ t('rule_tools.all_clean') }}</span>
            </div>

            <div v-else-if="lintReport" class="rt-issue-list">
              <div v-for="(is, idx) in lintReport.issues" :key="idx" class="rt-issue-row">
                <div class="rt-issue-head">
                  <span class="ui-badge" :class="is.severity === 'error' ? 'err' : 'warn'">
                    <AlertTriangle :size="11" /> L{{ is.line }} · {{ is.code }}
                  </span>
                  <span class="mono t-caption t-1">{{ is.rule }}</span>
                </div>
                <div class="t-small t-muted">{{ is.message }}</div>
              </div>
            </div>
          </template>

          <!-- TAB 2: REMOTE RULE PROVIDERS -->
          <template v-else>
            <div class="rt-bar">
              <span class="t-small t-muted">{{ t('rule_tools.providers_desc') }}</span>
              <button class="ui-btn sm primary" :disabled="syncingProviders || !providers.length" @click="syncProviders">
                <RefreshCw :size="13" :class="{ spin: syncingProviders }" />
                <span>{{ t('rule_tools.sync_now') }}</span>
              </button>
            </div>

            <!-- Built-in quick presets -->
            <div v-if="presets.length" class="rt-presets">
              <span class="t-caption t-muted">{{ t('rule_tools.quick_presets') }}:</span>
              <button
                v-for="pr in presets"
                :key="pr.url"
                type="button"
                class="ui-btn sm ghost"
                @click="saveProvider({ name: pr.name, url: pr.url, format: pr.format, target: pr.target, enabled: true })"
              >
                <Plus :size="12" />
                <span>{{ pr.name }}</span>
              </button>
            </div>

            <!-- Add custom provider form -->
            <form class="rt-add-grid" @submit.prevent="addCustomProvider">
              <input v-model="newName" class="ui-input" :placeholder="t('rule_tools.name_ph')" />
              <input v-model="newUrl" class="ui-input mono" :placeholder="t('rule_tools.url_ph')" />
              <input v-model="newTarget" class="ui-input mono" :placeholder="t('rule_tools.target_ph')" />
              <button type="submit" class="ui-btn sm primary" :disabled="!newName.trim() || !newUrl.trim()">
                <Plus :size="13" />
                <span>{{ t('common.add') }}</span>
              </button>
            </form>

            <div v-if="loadingProviders && !providers.length" class="t-small t-muted">{{ t('common.loading') }}</div>
            <div v-else-if="!providers.length" class="rt-clean t-muted t-small">{{ t('rule_tools.providers_empty') }}</div>
            <div v-else class="rt-issue-list">
              <div v-for="p in providers" :key="p.id" class="rt-provider-row">
                <div class="rt-provider-info">
                  <div class="rt-issue-head">
                    <strong class="t-1">{{ p.name }}</strong>
                    <span class="ui-badge mono">→ {{ p.target }}</span>
                    <span class="ui-badge" :class="p.lastSyncErr ? 'err' : 'ok'">
                      {{ p.ruleCount }} {{ t('rule_tools.entries') }}
                    </span>
                  </div>
                  <div class="mono t-caption t-muted rt-url">{{ p.url }}</div>
                  <div v-if="p.lastSyncAt || p.lastSyncErr" class="t-caption" :class="p.lastSyncErr ? 't-err' : 't-muted'">
                    {{ p.lastSyncErr || `${t('rule_tools.last_sync')}: ${p.lastSyncAt}` }}
                  </div>
                </div>
                <div class="rt-provider-actions">
                  <label class="rt-toggle">
                    <input type="checkbox" :checked="p.enabled" @change="saveProvider({ ...p, enabled: ($event.target as HTMLInputElement).checked })" />
                  </label>
                  <button class="ui-btn icon sm ghost" @click="deleteProvider(p.id)" :title="t('common.delete')">
                    <Trash2 :size="13" />
                  </button>
                </div>
              </div>
            </div>
          </template>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.rt-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--sp-4);
}
.rt-modal {
  width: min(740px, 96vw);
  max-height: 90vh;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-pop);
}
.rt-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3) var(--sp-4);
  border-bottom: 1px solid var(--border);
}
.rt-tabs {
  display: flex;
  gap: var(--sp-2);
}
.rt-body {
  padding: var(--sp-4);
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.rt-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-2);
  flex-wrap: wrap;
}
.rt-bar-actions {
  display: flex;
  gap: var(--sp-2);
}
.rt-summary {
  display: flex;
  gap: var(--sp-2);
}
.rt-clean {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: var(--sp-2);
  padding: var(--sp-6);
  border: 1px dashed var(--border);
  border-radius: var(--radius-md);
}
.rt-issue-list {
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.rt-issue-row,
.rt-provider-row {
  padding: var(--sp-3);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.rt-provider-row {
  flex-direction: row;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-3);
}
.rt-provider-info {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.rt-url {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.rt-provider-actions {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  flex-shrink: 0;
}
.rt-issue-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.rt-presets {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}
.rt-add-grid {
  display: grid;
  grid-template-columns: 1fr 1.6fr 0.7fr auto;
  gap: var(--sp-2);
}
@media (max-width: 640px) {
  .rt-add-grid {
    grid-template-columns: 1fr;
  }
}
</style>
