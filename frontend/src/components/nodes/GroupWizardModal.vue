<script setup lang="ts">
import { ref } from 'vue'
import { X, Wand2, Filter, Globe2, RefreshCw, Check } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { apiFetch } from '../../utils/apiClient'
import { pushToast } from '../../composables/useToast'

interface RegionPreset {
  id: string
  name: string
  label: string
  flag: string
  pattern: string
  count: number
}

const emit = defineEmits<{ (e: 'applied'): void }>()

const open = ref(false)
const loading = ref(false)
const applying = ref(false)
const totalNodes = ref(0)
const junkCount = ref(0)
const junkSamples = ref<string[]>([])
const junkRegex = ref('')
const applyJunkToExisting = ref(true)
const regionPresets = ref<RegionPreset[]>([])
const selectedRegionIds = ref<string[]>([])
const selectedPolicy = ref('min_moving_avg')

async function loadPreview() {
  loading.value = true
  try {
    const res = await apiFetch('/api/groups/wizard/preview')
    const data = await res.json()
    if (res.ok && data.ok) {
      totalNodes.value = data.totalNodes || 0
      junkCount.value = data.junkCount || 0
      junkSamples.value = data.junkSamples || []
      junkRegex.value = data.junkRegex || ''
      regionPresets.value = data.regionPresets || []
      selectedRegionIds.value = regionPresets.value.filter(r => r.count > 0).map(r => r.id)
    }
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    loading.value = false
  }
}

function toggleRegion(id: string) {
  const idx = selectedRegionIds.value.indexOf(id)
  if (idx >= 0) selectedRegionIds.value.splice(idx, 1)
  else selectedRegionIds.value.push(id)
}

async function applyWizard() {
  applying.value = true
  try {
    const res = await apiFetch('/api/groups/wizard/apply', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        applyJunkFilterToExisting: applyJunkToExisting.value,
        junkRegex: junkRegex.value,
        createRegionIds: selectedRegionIds.value,
        policy: selectedPolicy.value
      })
    })
    const data = await res.json()
    if (!res.ok) {
      pushToast('error', data.error || `HTTP ${res.status}`)
      return
    }
    pushToast(
      'success',
      t('wizard_grp.applied_toast')
        .replace('{updated}', String(data.updatedGroups || 0))
        .replace('{created}', String((data.createdGroups || []).length))
    )
    emit('applied')
    open.value = false
  } catch (e: any) {
    pushToast('error', e?.message || String(e))
  } finally {
    applying.value = false
  }
}

function show() {
  open.value = true
  void loadPreview()
}

defineExpose({ show })
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="gw-backdrop" @click.self="open = false">
      <div class="gw-modal" role="dialog" aria-modal="true">
        <div class="gw-head">
          <div class="gw-title">
            <Wand2 :size="16" class="t-accent" />
            <h3>{{ t('wizard_grp.title') }}</h3>
          </div>
          <button class="ui-btn icon sm ghost" @click="open = false">
            <X :size="15" />
          </button>
        </div>

        <div class="gw-body">
          <p class="t-small t-muted">{{ t('wizard_grp.desc') }}</p>

          <div v-if="loading" class="t-small t-muted">{{ t('common.loading') }}</div>
          <template v-else>
            <!-- Section 1: Junk Node Filter -->
            <div class="ui-panel">
              <div class="ui-panel-head">
                <h3><Filter :size="14" /> {{ t('wizard_grp.junk_title') }}</h3>
                <div class="ui-panel-tools">
                  <span class="ui-badge" :class="junkCount > 0 ? 'warn' : 'ok'">
                    {{ t('wizard_grp.junk_detected').replace('{count}', String(junkCount)).replace('{total}', String(totalNodes)) }}
                  </span>
                </div>
              </div>
              <div class="ui-panel-body gw-col">
                <label class="gw-check">
                  <input type="checkbox" v-model="applyJunkToExisting" />
                  <span class="t-small">{{ t('wizard_grp.junk_apply_existing') }}</span>
                </label>
                <input v-model="junkRegex" class="ui-input mono" />
                <div v-if="junkSamples.length" class="gw-samples">
                  <span v-for="s in junkSamples.slice(0, 6)" :key="s" class="ui-badge warn">{{ s }}</span>
                </div>
              </div>
            </div>

            <!-- Section 2: Regional Groups -->
            <div class="ui-panel">
              <div class="ui-panel-head">
                <h3><Globe2 :size="14" /> {{ t('wizard_grp.regions_title') }}</h3>
                <div class="ui-panel-tools">
                  <select v-model="selectedPolicy" class="ui-select">
                    <option value="min_moving_avg">min_moving_avg</option>
                    <option value="min_avg10">min_avg10</option>
                    <option value="min">min</option>
                    <option value="random">random</option>
                  </select>
                </div>
              </div>
              <div class="ui-panel-body">
                <div class="gw-regions">
                  <button
                    v-for="reg in regionPresets"
                    :key="reg.id"
                    type="button"
                    class="gw-region-chip"
                    :class="{ active: selectedRegionIds.includes(reg.id), empty: reg.count === 0 }"
                    @click="toggleRegion(reg.id)"
                  >
                    <span>{{ reg.flag }} {{ reg.name }}</span>
                    <span class="ui-badge mono">{{ reg.count }}</span>
                  </button>
                </div>
              </div>
            </div>
          </template>
        </div>

        <div class="gw-foot">
          <button class="ui-btn ghost" @click="open = false">{{ t('common.cancel') }}</button>
          <button class="ui-btn primary" :disabled="loading || applying" @click="applyWizard">
            <RefreshCw v-if="applying" :size="13" class="spin" />
            <Check v-else :size="13" />
            <span>{{ t('wizard_grp.apply_btn') }}</span>
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.gw-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--sp-4);
}
.gw-modal {
  width: min(620px, 96vw);
  max-height: 90vh;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-pop);
}
.gw-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3) var(--sp-4);
  border-bottom: 1px solid var(--border);
}
.gw-title {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}
.gw-title h3 {
  font-size: var(--fs-lg);
  font-weight: var(--fw-semibold);
}
.gw-body {
  padding: var(--sp-4);
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.gw-col {
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.gw-check {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  cursor: pointer;
}
.gw-samples {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.gw-regions {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--sp-2);
}
.gw-region-chip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 10px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  color: var(--text-1);
  cursor: pointer;
  font-size: var(--fs-sm);
}
.gw-region-chip.active {
  border-color: var(--accent);
  background: var(--accent-soft);
}
.gw-region-chip.empty {
  opacity: 0.6;
}
.gw-foot {
  display: flex;
  justify-content: flex-end;
  gap: var(--sp-2);
  padding: var(--sp-3) var(--sp-4);
  border-top: 1px solid var(--border);
}
@media (max-width: 540px) {
  .gw-regions {
    grid-template-columns: 1fr;
  }
}
</style>
