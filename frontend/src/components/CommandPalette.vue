<script setup lang="ts">
import { ref, computed, watch, nextTick, onMounted, onUnmounted } from 'vue'
import { Search, CornerDownLeft } from 'lucide-vue-next'
import { t } from '../composables/useSettings'

export interface PaletteItem {
  id: string
  label: string
  group: 'pages' | 'actions'
  hint?: string
  keywords?: string
  run: () => void
}

const props = defineProps<{ items: PaletteItem[] }>()

const open = ref(false)
const query = ref('')
const activeIndex = ref(0)
const inputRef = ref<HTMLInputElement | null>(null)

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return props.items
  return props.items.filter((it) =>
    `${it.label} ${it.keywords || ''} ${it.id}`.toLowerCase().includes(q)
  )
})

const grouped = computed(() => {
  const groups: { key: 'pages' | 'actions'; items: { item: PaletteItem; index: number }[] }[] = []
  filtered.value.forEach((item, index) => {
    let g = groups.find((x) => x.key === item.group)
    if (!g) {
      g = { key: item.group, items: [] }
      groups.push(g)
    }
    g.items.push({ item, index })
  })
  return groups
})

watch(query, () => {
  activeIndex.value = 0
})

function show() {
  open.value = true
  query.value = ''
  activeIndex.value = 0
  nextTick(() => inputRef.value?.focus())
}

function hide() {
  open.value = false
}

function runItem(item?: PaletteItem) {
  if (!item) return
  hide()
  item.run()
}

function onInputKey(e: KeyboardEvent) {
  const len = filtered.value.length
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    if (len) activeIndex.value = (activeIndex.value + 1) % len
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    if (len) activeIndex.value = (activeIndex.value - 1 + len) % len
  } else if (e.key === 'Enter') {
    e.preventDefault()
    runItem(filtered.value[activeIndex.value])
  } else if (e.key === 'Escape') {
    e.preventDefault()
    hide()
  }
}

function onGlobalKey(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    open.value ? hide() : show()
  }
}

onMounted(() => window.addEventListener('keydown', onGlobalKey))
onUnmounted(() => window.removeEventListener('keydown', onGlobalKey))

defineExpose({ show, hide })
</script>

<template>
  <div v-if="open" class="palette-backdrop" @click.self="hide">
    <div class="palette" role="dialog" aria-modal="true">
      <div class="palette-input">
        <Search :size="16" />
        <input
          ref="inputRef"
          v-model="query"
          :placeholder="t('palette.placeholder')"
          @keydown="onInputKey"
        />
        <kbd>Esc</kbd>
      </div>
      <div class="palette-list">
        <template v-for="g in grouped" :key="g.key">
          <div class="palette-group">{{ t(`palette.group.${g.key}`) }}</div>
          <button
            v-for="row in g.items"
            :key="row.item.id"
            class="palette-item"
            :class="{ active: row.index === activeIndex }"
            @mouseenter="activeIndex = row.index"
            @click="runItem(row.item)"
          >
            <span class="palette-label">{{ row.item.label }}</span>
            <span v-if="row.item.hint" class="palette-hint">{{ row.item.hint }}</span>
            <CornerDownLeft v-if="row.index === activeIndex" :size="14" class="palette-enter" />
          </button>
        </template>
        <div v-if="filtered.length === 0" class="palette-empty">{{ t('palette.empty') }}</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.palette-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  justify-content: center;
  align-items: flex-start;
  padding-top: 14vh;
}
.palette {
  width: min(560px, calc(100vw - 32px));
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  box-shadow: var(--shadow-pop);
  overflow: hidden;
}
.palette-input {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  height: 44px;
  padding: 0 var(--sp-3);
  border-bottom: 1px solid var(--border);
  color: var(--text-3);
}
.palette-input input {
  flex: 1;
  border: none;
  outline: none;
  background: transparent;
  color: var(--text-1);
  font-size: var(--fs-md);
}
.palette-input kbd {
  font-size: var(--fs-xs);
  color: var(--text-3);
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  padding: 0 4px;
}
.palette-list {
  max-height: 360px;
  overflow-y: auto;
  padding: var(--sp-1) 0 var(--sp-2);
}
.palette-group {
  padding: 8px var(--sp-3) 4px;
  font-size: var(--fs-xs);
  color: var(--text-3);
}
.palette-item {
  width: 100%;
  height: var(--row-h);
  display: flex;
  align-items: center;
  gap: var(--sp-2);
  padding: 0 var(--sp-3);
  border: none;
  background: transparent;
  color: var(--text-2);
  font-size: var(--fs-md);
  text-align: left;
}
.palette-item.active {
  background: var(--bg-hover);
  color: var(--text-1);
}
.palette-label {
  flex: 1;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.palette-hint {
  font-size: var(--fs-xs);
  color: var(--text-3);
}
.palette-enter {
  color: var(--text-3);
}
.palette-empty {
  padding: var(--sp-4) var(--sp-3);
  font-size: var(--fs-sm);
  color: var(--text-3);
  text-align: center;
}
</style>
