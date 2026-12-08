<script setup lang="ts">
import { defineAsyncComponent } from 'vue'
import { Activity, Terminal, ArrowUpCircle } from 'lucide-vue-next'
import { t, isSystemUpdating } from '../composables/useSettings'
import { askConfirm } from '../composables/useToast'

export type OpsSubTab = 'service' | 'logs' | 'update'

const props = defineProps<{
  subTab: OpsSubTab
}>()

const emit = defineEmits<{
  (e: 'update:subTab', val: OpsSubTab): void
}>()

const ServiceView = defineAsyncComponent(() => import('./ServiceView.vue'))
const LogsView = defineAsyncComponent(() => import('./LogsView.vue'))
const UpdateView = defineAsyncComponent(() => import('./UpdateView.vue'))

const tabs: { id: OpsSubTab; icon: any; labelKey: string }[] = [
  { id: 'service', icon: Activity, labelKey: 'nav.service' },
  { id: 'logs', icon: Terminal, labelKey: 'nav.logs' },
  { id: 'update', icon: ArrowUpCircle, labelKey: 'nav.update' }
]

async function switchSubTab(next: OpsSubTab) {
  if (next === props.subTab) return
  if (isSystemUpdating.value && props.subTab === 'update') {
    const ok = await askConfirm(t('app.confirm_leave_updating'), t('app.leave_updating_title'))
    if (!ok) return
    isSystemUpdating.value = false
  }
  emit('update:subTab', next)
}
</script>

<template>
  <div class="ops-hub">
    <div class="ops-subnav view-tabs" role="tablist">
      <button
        v-for="item in tabs"
        :key="item.id"
        type="button"
        role="tab"
        class="ops-tab-btn"
        :class="{ active: subTab === item.id }"
        :aria-selected="subTab === item.id"
        @click="switchSubTab(item.id)"
      >
        <component :is="item.icon" :size="14" />
        <span>{{ t(item.labelKey) }}</span>
      </button>
    </div>

    <div class="ops-body">
      <ServiceView v-if="subTab === 'service'" />
      <LogsView v-else-if="subTab === 'logs'" />
      <UpdateView v-else />
    </div>
  </div>
</template>

<style scoped>
.ops-hub {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
  overflow: hidden;
}

.ops-subnav {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 10px 20px;
  background: var(--bg-panel);
  border-bottom: 1px solid var(--border);
  flex-shrink: 0;
  overflow-x: auto;
}

.ops-tab-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  border-radius: var(--radius-md);
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-2);
  font-size: var(--fs-sm);
  font-weight: var(--fw-medium);
  white-space: nowrap;
  cursor: pointer;
  transition: background var(--dur) var(--ease), color var(--dur) var(--ease), border-color var(--dur) var(--ease);
}

.ops-tab-btn:hover {
  background: var(--bg-hover);
  color: var(--text-1);
}

.ops-tab-btn.active {
  background: var(--accent-soft);
  border-color: color-mix(in srgb, var(--accent) 30%, transparent);
  color: var(--accent);
  font-weight: var(--fw-semibold);
}

.ops-body {
  flex: 1;
  min-height: 0;
  overflow: auto;
}

@media (max-width: 768px) {
  .ops-subnav {
    padding: 8px 12px;
  }
}
</style>
