<script setup lang="ts">
import { ref } from 'vue'
import { X, GripVertical, Layers, Plus, Trash2, Save, RefreshCw, Rss, Server } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { apiFetch } from '../../utils/apiClient'
import { pushToast } from '../../composables/useToast'

interface BoardGroup {
  name: string
  policy: string
  filters: string[]
}

const emit = defineEmits<{ (e: 'saved'): void }>()

const open = ref(false)
const loading = ref(false)
const saving = ref(false)
const subscriptions = ref<string[]>([])
const standaloneNodes = ref<{ key: string; name: string }[]>([])
const groups = ref<BoardGroup[]>([])
const newGroupName = ref('')
const dragOverGroup = ref('')
const selectedAssignGroup = ref('')

async function loadModel() {
  loading.value = true
  try {
    const res = await apiFetch('/api/config/model')
    const data = await res.json()
    if (res.ok) {
      subscriptions.value = (data.subscriptions || []).map((s: any) => s.tag).filter(Boolean)
      standaloneNodes.value = (data.nodes || []).map((n: any) => ({ key: n.key, name: n.name || n.key }))
      groups.value = (data.groups || []).map((g: any) => ({
        name: g.name,
        policy: g.policy || 'min_moving_avg',
        filters: Array.isArray(g.filters) ? [...g.filters] : []
      }))
      if (groups.value.length && !selectedAssignGroup.value) {
        selectedAssignGroup.value = groups.value[0].name
      }
    }
  } finally {
    loading.value = false
  }
}

function addFilterToGroup(groupName: string, expr: string) {
  const g = groups.value.find(item => item.name === groupName)
  if (!g) return
  if (!g.filters.includes(expr)) {
    g.filters.push(expr)
  }
}

function removeFilter(group: BoardGroup, idx: number) {
  group.filters.splice(idx, 1)
}

function onDragStart(e: DragEvent, expr: string) {
  e.dataTransfer?.setData('text/plain', expr)
}

function onDropGroup(e: DragEvent, groupName: string) {
  e.preventDefault()
  dragOverGroup.value = ''
  const expr = e.dataTransfer?.getData('text/plain') || ''
  if (expr) addFilterToGroup(groupName, expr)
}

function addNewGroup() {
  const name = newGroupName.value.trim().replace(/[^a-zA-Z0-9_-]/g, '_')
  if (!name || groups.value.some(g => g.name === name)) return
  groups.value.push({ name, policy: 'min_moving_avg', filters: [] })
  selectedAssignGroup.value = name
  newGroupName.value = ''
}

function deleteGroup(idx: number) {
  groups.value.splice(idx, 1)
}

async function saveBoard() {
  saving.value = true
  try {
    const res = await apiFetch('/api/groups/board', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ groups: groups.value })
    })
    const data = await res.json()
    if (!res.ok) {
      pushToast('error', data.error || `HTTP ${res.status}`)
      return
    }
    pushToast('success', t('drag_board.saved_toast'))
    emit('saved')
    open.value = false
  } finally {
    saving.value = false
  }
}

function show() {
  open.value = true
  void loadModel()
}

defineExpose({ show })
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="gdb-backdrop" @click.self="open = false">
      <div class="gdb-modal" role="dialog" aria-modal="true">
        <div class="gdb-head">
          <div class="gdb-title">
            <Layers :size="16" class="t-accent" />
            <h3>{{ t('drag_board.title') }}</h3>
          </div>
          <button class="ui-btn icon sm ghost" @click="open = false">
            <X :size="15" />
          </button>
        </div>

        <div class="gdb-body">
          <p class="t-small t-muted">{{ t('drag_board.desc') }}</p>

          <div v-if="loading" class="t-small t-muted">{{ t('common.loading') }}</div>
          <div v-else class="gdb-split">
            <!-- Left Palette: Draggable Subscriptions & Nodes -->
            <div class="gdb-palette">
              <div class="gdb-mobile-target">
                <span class="t-caption t-muted">{{ t('drag_board.click_target') }}:</span>
                <select v-model="selectedAssignGroup" class="ui-select">
                  <option v-for="g in groups" :key="g.name" :value="g.name">{{ g.name }}</option>
                </select>
              </div>

              <div class="gdb-section-label"><Rss :size="12" /> {{ t('drag_board.subs_pool') }}</div>
              <div class="gdb-chips">
                <div
                  v-for="tag in subscriptions"
                  :key="tag"
                  class="gdb-chip"
                  draggable="true"
                  @dragstart="onDragStart($event, `subtag(${tag})`)"
                  @click="selectedAssignGroup && addFilterToGroup(selectedAssignGroup, `subtag(${tag})`)"
                >
                  <GripVertical :size="12" class="t-muted" />
                  <span class="mono">subtag({{ tag }})</span>
                </div>
                <span v-if="!subscriptions.length" class="t-caption t-muted">—</span>
              </div>

              <div class="gdb-section-label"><Server :size="12" /> {{ t('drag_board.nodes_pool') }}</div>
              <div class="gdb-chips">
                <div
                  v-for="n in standaloneNodes"
                  :key="n.key"
                  class="gdb-chip"
                  draggable="true"
                  @dragstart="onDragStart($event, `name(${n.key})`)"
                  @click="selectedAssignGroup && addFilterToGroup(selectedAssignGroup, `name(${n.key})`)"
                >
                  <GripVertical :size="12" class="t-muted" />
                  <span class="mono">{{ n.key }}</span>
                </div>
                <span v-if="!standaloneNodes.length" class="t-caption t-muted">—</span>
              </div>
            </div>

            <!-- Right Board: Group Drop Zones -->
            <div class="gdb-groups">
              <form class="gdb-new-grp" @submit.prevent="addNewGroup">
                <input v-model="newGroupName" class="ui-input mono" :placeholder="t('drag_board.new_group_ph')" />
                <button type="submit" class="ui-btn sm primary" :disabled="!newGroupName.trim()">
                  <Plus :size="13" />
                  <span>{{ t('drag_board.add_group') }}</span>
                </button>
              </form>

              <div
                v-for="(g, gIdx) in groups"
                :key="g.name"
                class="gdb-dropzone"
                :class="{ over: dragOverGroup === g.name }"
                @dragover.prevent="dragOverGroup = g.name"
                @dragleave="dragOverGroup = ''"
                @drop="onDropGroup($event, g.name)"
              >
                <div class="gdb-dz-head">
                  <strong class="mono t-1">{{ g.name }}</strong>
                  <div class="gdb-dz-tools">
                    <select v-model="g.policy" class="ui-select">
                      <option value="min_moving_avg">min_moving_avg</option>
                      <option value="min_avg10">min_avg10</option>
                      <option value="min">min</option>
                      <option value="fixed(0)">fixed(0)</option>
                      <option value="random">random</option>
                    </select>
                    <button class="ui-btn icon sm ghost danger" @click="deleteGroup(gIdx)" :title="t('common.delete')">
                      <Trash2 :size="12" />
                    </button>
                  </div>
                </div>

                <div class="gdb-dz-items">
                  <span v-if="!g.filters.length" class="t-caption t-muted">{{ t('drag_board.drop_hint') }}</span>
                  <span v-for="(f, fIdx) in g.filters" :key="fIdx" class="gdb-member-tag mono">
                    <span>{{ f }}</span>
                    <button type="button" class="gdb-tag-x" @click="removeFilter(g, fIdx)">×</button>
                  </span>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div class="gdb-foot">
          <button class="ui-btn ghost" @click="open = false">{{ t('common.cancel') }}</button>
          <button class="ui-btn primary" :disabled="loading || saving" @click="saveBoard">
            <RefreshCw v-if="saving" :size="13" class="spin" />
            <Save v-else :size="13" />
            <span>{{ t('drag_board.save_btn') }}</span>
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.gdb-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--sp-4);
}
.gdb-modal {
  width: min(860px, 96vw);
  max-height: 92vh;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-pop);
}
.gdb-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3) var(--sp-4);
  border-bottom: 1px solid var(--border);
}
.gdb-title {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}
.gdb-title h3 {
  font-size: var(--fs-lg);
  font-weight: var(--fw-semibold);
}
.gdb-body {
  padding: var(--sp-4);
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.gdb-split {
  display: grid;
  grid-template-columns: 260px 1fr;
  gap: var(--sp-4);
  min-height: 360px;
}
.gdb-palette {
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  padding: var(--sp-3);
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
  max-height: 460px;
  overflow-y: auto;
}
.gdb-mobile-target {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-bottom: var(--sp-2);
  border-bottom: 1px solid var(--border);
}
.gdb-section-label {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: var(--fs-xs);
  font-weight: var(--fw-semibold);
  color: var(--text-2);
  margin-top: 4px;
}
.gdb-chips {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.gdb-chip {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 5px 8px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: var(--bg-panel);
  cursor: grab;
  font-size: var(--fs-xs);
}
.gdb-chip:hover {
  border-color: var(--accent);
}
.gdb-groups {
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.gdb-new-grp {
  display: flex;
  gap: var(--sp-2);
}
.gdb-new-grp input {
  flex: 1;
}
.gdb-dropzone {
  border: 1px dashed var(--border-strong);
  border-radius: var(--radius-md);
  background: var(--bg-inset);
  padding: var(--sp-3);
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
  transition: border-color 0.15s ease, background 0.15s ease;
}
.gdb-dropzone.over {
  border-color: var(--accent);
  background: var(--accent-soft);
}
.gdb-dz-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-2);
}
.gdb-dz-tools {
  display: flex;
  align-items: center;
  gap: 6px;
}
.gdb-dz-items {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  min-height: 28px;
  align-items: center;
}
.gdb-member-tag {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 8px;
  border-radius: var(--radius-md);
  background: var(--bg-panel);
  border: 1px solid var(--border);
  font-size: var(--fs-xs);
}
.gdb-tag-x {
  border: none;
  background: transparent;
  color: var(--text-3);
  cursor: pointer;
  padding: 0 2px;
}
.gdb-tag-x:hover {
  color: var(--err);
}
.gdb-foot {
  display: flex;
  justify-content: flex-end;
  gap: var(--sp-2);
  padding: var(--sp-3) var(--sp-4);
  border-top: 1px solid var(--border);
}
@media (max-width: 720px) {
  .gdb-split {
    grid-template-columns: 1fr;
  }
}
</style>
