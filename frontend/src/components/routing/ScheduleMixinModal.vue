<script setup lang="ts">
import { ref } from 'vue'
import { X, CalendarClock, Layers, Plus, Trash2, Save, RefreshCw, Play } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { apiFetch } from '../../utils/apiClient'
import { pushToast } from '../../composables/useToast'

interface RoutingSchedule {
  id: string
  name: string
  enabled: boolean
  days: number[]
  time: string
  action: string
  target?: string
  deviceKey?: string
  lastRunAt?: string
}

interface MixinRule {
  condition: string
  target: string
}

const emit = defineEmits<{ (e: 'changed'): void }>()

const open = ref(false)
const activeTab = ref<'schedule' | 'mixin'>('schedule')

// Schedule state
const schedules = ref<RoutingSchedule[]>([])
const schName = ref('')
const schTime = ref('23:00')
const schAction = ref('mode_direct')
const schTarget = ref('')
const schDeviceKey = ref('')
const schDays = ref<number[]>([])

// Global Mixin state
const mixinEnabled = ref(false)
const mixinAutoApply = ref(true)
const mixinRules = ref<MixinRule[]>([])
const newMixinCond = ref('')
const newMixinTarget = ref('direct')
const savingMixin = ref(false)
const applyingMixin = ref(false)

const dayLabels = [
  { v: 1, l: 'Mon' },
  { v: 2, l: 'Tue' },
  { v: 3, l: 'Wed' },
  { v: 4, l: 'Thu' },
  { v: 5, l: 'Fri' },
  { v: 6, l: 'Sat' },
  { v: 0, l: 'Sun' }
]

async function fetchSchedules() {
  const res = await apiFetch('/api/routing/schedules')
  const data = await res.json()
  if (res.ok && data.ok) {
    schedules.value = data.schedules || []
  }
}

function toggleDay(d: number) {
  const idx = schDays.value.indexOf(d)
  if (idx >= 0) schDays.value.splice(idx, 1)
  else schDays.value.push(d)
}

async function addSchedule() {
  if (!schName.value.trim() || !schTime.value.trim()) return
  const res = await apiFetch('/api/routing/schedules', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      name: schName.value.trim(),
      enabled: true,
      days: [...schDays.value],
      time: schTime.value.trim(),
      action: schAction.value,
      target: schTarget.value.trim(),
      deviceKey: schDeviceKey.value.trim()
    })
  })
  const data = await res.json()
  if (res.ok && data.ok) {
    schedules.value = data.schedules || []
    schName.value = ''
    schTarget.value = ''
    schDeviceKey.value = ''
    pushToast('success', t('sch_mixin.sch_saved'))
  } else {
    pushToast('error', data.error || `HTTP ${res.status}`)
  }
}

async function toggleSchedule(s: RoutingSchedule) {
  const res = await apiFetch('/api/routing/schedules', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ...s, enabled: !s.enabled })
  })
  const data = await res.json()
  if (res.ok && data.ok) schedules.value = data.schedules || []
}

async function deleteSchedule(id: string) {
  const res = await apiFetch(`/api/routing/schedules/${encodeURIComponent(id)}`, { method: 'DELETE' })
  const data = await res.json()
  if (res.ok && data.ok) {
    schedules.value = data.schedules || []
    pushToast('success', t('sch_mixin.sch_deleted'))
  }
}

async function fetchMixin() {
  const res = await apiFetch('/api/config/mixin')
  const data = await res.json()
  if (res.ok && data.ok && data.mixin) {
    mixinEnabled.value = Boolean(data.mixin.enabled)
    mixinAutoApply.value = Boolean(data.mixin.autoApplyOnActivate)
    mixinRules.value = Array.isArray(data.mixin.extraRoutingRules)
      ? data.mixin.extraRoutingRules.map((r: any) => ({ condition: r.condition || '', target: r.target || '' }))
      : []
  }
}

function addMixinRule() {
  if (!newMixinCond.value.trim() || !newMixinTarget.value.trim()) return
  mixinRules.value.push({ condition: newMixinCond.value.trim(), target: newMixinTarget.value.trim() })
  newMixinCond.value = ''
}

async function saveMixin(alsoApply = false) {
  savingMixin.value = true
  try {
    const res = await apiFetch('/api/config/mixin', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        enabled: mixinEnabled.value,
        autoApplyOnActivate: mixinAutoApply.value,
        extraGlobals: {},
        extraRoutingRules: mixinRules.value.filter(r => r.condition.trim() && r.target.trim())
      })
    })
    const data = await res.json()
    if (!res.ok) {
      pushToast('error', data.error || `HTTP ${res.status}`)
      return
    }
    if (!alsoApply) {
      pushToast('success', t('sch_mixin.mixin_saved'))
      return
    }
    applyingMixin.value = true
    const appRes = await apiFetch('/api/config/mixin/apply', { method: 'POST' })
    const appData = await appRes.json()
    if (appRes.ok && appData.ok) {
      pushToast('success', t('sch_mixin.mixin_applied'))
      emit('changed')
    } else {
      pushToast('error', appData.error || `HTTP ${appRes.status}`)
    }
  } finally {
    savingMixin.value = false
    applyingMixin.value = false
  }
}

function show(tab: 'schedule' | 'mixin' = 'schedule') {
  activeTab.value = tab
  open.value = true
  void fetchSchedules()
  void fetchMixin()
}

defineExpose({ show })
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="sm-backdrop" @click.self="open = false">
      <div class="sm-modal" role="dialog" aria-modal="true">
        <div class="sm-head">
          <div class="sm-tabs">
            <button type="button" class="ui-btn sm" :class="activeTab === 'schedule' ? 'primary' : 'ghost'" @click="activeTab = 'schedule'">
              <CalendarClock :size="14" />
              <span>{{ t('sch_mixin.tab_schedule') }}</span>
            </button>
            <button type="button" class="ui-btn sm" :class="activeTab === 'mixin' ? 'primary' : 'ghost'" @click="activeTab = 'mixin'">
              <Layers :size="14" />
              <span>{{ t('sch_mixin.tab_mixin') }}</span>
            </button>
          </div>
          <button class="ui-btn icon sm ghost" @click="open = false">
            <X :size="15" />
          </button>
        </div>

        <div class="sm-body">
          <!-- TAB 1: SCHEDULES -->
          <template v-if="activeTab === 'schedule'">
            <p class="t-small t-muted">{{ t('sch_mixin.sch_desc') }}</p>
            <form class="sm-form" @submit.prevent="addSchedule">
              <div class="sm-grid">
                <input v-model="schName" class="ui-input" :placeholder="t('sch_mixin.sch_name_ph')" />
                <input v-model="schTime" type="time" class="ui-input mono" />
                <select v-model="schAction" class="ui-select">
                  <option value="mode_rule">{{ t('sch_mixin.act_rule') }}</option>
                  <option value="mode_global">{{ t('sch_mixin.act_global') }}</option>
                  <option value="mode_direct">{{ t('sch_mixin.act_direct') }}</option>
                  <option value="device_policy">{{ t('sch_mixin.act_device') }}</option>
                </select>
                <input v-model="schTarget" class="ui-input mono" :placeholder="t('sch_mixin.target_ph')" />
              </div>
              <input v-if="schAction === 'device_policy'" v-model="schDeviceKey" class="ui-input mono" :placeholder="t('devpol.manual_key_ph')" />
              <div class="sm-days-row">
                <button
                  v-for="d in dayLabels"
                  :key="d.v"
                  type="button"
                  class="ui-btn sm"
                  :class="schDays.includes(d.v) ? 'primary' : 'ghost'"
                  @click="toggleDay(d.v)"
                >{{ d.l }}</button>
                <button type="submit" class="ui-btn sm primary" style="margin-left: auto;" :disabled="!schName.trim()">
                  <Plus :size="13" />
                  <span>{{ t('common.add') }}</span>
                </button>
              </div>
            </form>

            <div v-if="!schedules.length" class="sm-empty t-small t-muted">{{ t('sch_mixin.sch_empty') }}</div>
            <div v-else class="sm-list">
              <div v-for="s in schedules" :key="s.id" class="sm-row">
                <div class="sm-row-main">
                  <div class="sm-row-head">
                    <strong class="t-1">{{ s.name }}</strong>
                    <span class="ui-badge mono info">{{ s.time }}</span>
                    <span class="ui-badge mono">{{ s.action }}{{ s.target ? ` → ${s.target}` : '' }}</span>
                  </div>
                  <div class="t-caption t-muted">
                    {{ s.days?.length ? s.days.map(d => dayLabels.find(x => x.v === d)?.l).join(', ') : t('sch_mixin.every_day') }}
                    <span v-if="s.deviceKey"> · {{ s.deviceKey }}</span>
                    <span v-if="s.lastRunAt"> · {{ t('sch_mixin.last_run') }}: {{ s.lastRunAt }}</span>
                  </div>
                </div>
                <div class="sm-row-actions">
                  <input type="checkbox" :checked="s.enabled" @change="toggleSchedule(s)" />
                  <button class="ui-btn icon sm ghost danger" @click="deleteSchedule(s.id)">
                    <Trash2 :size="12" />
                  </button>
                </div>
              </div>
            </div>
          </template>

          <!-- TAB 2: GLOBAL MIXIN -->
          <template v-else>
            <p class="t-small t-muted">{{ t('sch_mixin.mixin_desc') }}</p>
            <div class="sm-toggles">
              <label class="sm-check">
                <input type="checkbox" v-model="mixinEnabled" />
                <span class="t-small">{{ t('sch_mixin.mixin_enable') }}</span>
              </label>
              <label class="sm-check">
                <input type="checkbox" v-model="mixinAutoApply" />
                <span class="t-small">{{ t('sch_mixin.mixin_auto_apply') }}</span>
              </label>
            </div>

            <div class="sm-list">
              <div v-for="(r, idx) in mixinRules" :key="idx" class="sm-rule-row">
                <input v-model="r.condition" class="ui-input mono" style="flex: 2" />
                <span class="t-muted">→</span>
                <input v-model="r.target" class="ui-input mono" style="flex: 1" />
                <button class="ui-btn icon sm ghost danger" @click="mixinRules.splice(idx, 1)">
                  <Trash2 :size="12" />
                </button>
              </div>
              <form class="sm-rule-row" @submit.prevent="addMixinRule">
                <input v-model="newMixinCond" class="ui-input mono" style="flex: 2" placeholder="domain(suffix:corp.internal)" />
                <span class="t-muted">→</span>
                <input v-model="newMixinTarget" class="ui-input mono" style="flex: 1" placeholder="direct / proxy / block" />
                <button type="submit" class="ui-btn sm primary"><Plus :size="12" /></button>
              </form>
            </div>

            <div class="sm-mixin-actions">
              <button class="ui-btn ghost" :disabled="savingMixin" @click="saveMixin(false)">
                <Save :size="13" />
                <span>{{ t('common.save') }}</span>
              </button>
              <button class="ui-btn primary" :disabled="savingMixin || applyingMixin" @click="saveMixin(true)">
                <RefreshCw v-if="applyingMixin" :size="13" class="spin" />
                <Play v-else :size="13" />
                <span>{{ t('sch_mixin.save_apply_btn') }}</span>
              </button>
            </div>
          </template>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.sm-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--sp-4);
}
.sm-modal {
  width: min(740px, 96vw);
  max-height: 90vh;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-pop);
}
.sm-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3) var(--sp-4);
  border-bottom: 1px solid var(--border);
}
.sm-tabs {
  display: flex;
  gap: var(--sp-2);
}
.sm-body {
  padding: var(--sp-4);
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.sm-form {
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.sm-grid {
  display: grid;
  grid-template-columns: 1.3fr 0.7fr 1fr 1fr;
  gap: var(--sp-2);
}
.sm-days-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}
.sm-list {
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.sm-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  gap: var(--sp-2);
}
.sm-row-main {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.sm-row-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.sm-row-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.sm-toggles {
  display: flex;
  flex-wrap: wrap;
  gap: var(--sp-4);
}
.sm-check {
  display: flex;
  align-items: center;
  gap: 6px;
  cursor: pointer;
}
.sm-rule-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.sm-mixin-actions {
  display: flex;
  justify-content: flex-end;
  gap: var(--sp-2);
}
.sm-empty {
  padding: var(--sp-6);
  text-align: center;
  border: 1px dashed var(--border);
  border-radius: var(--radius-md);
}
@media (max-width: 640px) {
  .sm-grid {
    grid-template-columns: 1fr;
  }
}
</style>
