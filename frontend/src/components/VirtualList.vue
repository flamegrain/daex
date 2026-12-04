<script setup lang="ts" generic="T">
import { ref, computed, onMounted, onUnmounted } from 'vue'

const props = withDefaults(
  defineProps<{
    items: T[]
    itemHeight?: number
    overscan?: number
    threshold?: number
  }>(),
  {
    itemHeight: 28,
    overscan: 14,
    threshold: 120
  }
)

const containerRef = ref<HTMLDivElement | null>(null)
const scrollTop = ref(0)
const viewportHeight = ref(560)

let ro: ResizeObserver | null = null

const useVirtual = computed(() => props.items.length > props.threshold)

const startIndex = computed(() => {
  if (!useVirtual.value) return 0
  return Math.max(0, Math.floor(scrollTop.value / props.itemHeight) - props.overscan)
})

const endIndex = computed(() => {
  if (!useVirtual.value) return props.items.length
  const visibleCount = Math.ceil(viewportHeight.value / props.itemHeight)
  return Math.min(props.items.length, startIndex.value + visibleCount + props.overscan * 2)
})

const visibleItems = computed(() => {
  const out: { item: T; index: number }[] = []
  for (let i = startIndex.value; i < endIndex.value; i++) {
    out.push({ item: props.items[i], index: i })
  }
  return out
})

const topPad = computed(() => (useVirtual.value ? startIndex.value * props.itemHeight : 0))
const bottomPad = computed(() =>
  useVirtual.value ? Math.max(0, (props.items.length - endIndex.value) * props.itemHeight) : 0
)

function onScroll() {
  if (containerRef.value) {
    scrollTop.value = containerRef.value.scrollTop
  }
}

function scrollToBottom() {
  if (!containerRef.value) return
  containerRef.value.scrollTop = containerRef.value.scrollHeight
  scrollTop.value = containerRef.value.scrollTop
}

onMounted(() => {
  if (containerRef.value) {
    viewportHeight.value = containerRef.value.clientHeight || 560
    ro = new ResizeObserver((entries) => {
      for (const entry of entries) {
        if (entry.contentRect.height > 0) {
          viewportHeight.value = entry.contentRect.height
        }
      }
    })
    ro.observe(containerRef.value)
  }
})

onUnmounted(() => {
  ro?.disconnect()
})

defineExpose({
  scrollToBottom,
  getScrollEl: () => containerRef.value
})
</script>

<template>
  <div ref="containerRef" class="ui-vlist" @scroll.passive="onScroll">
    <slot name="empty" v-if="items.length === 0" />
    <div
      v-else-if="useVirtual"
      class="ui-vlist-flow"
      :style="{ paddingTop: `${topPad}px`, paddingBottom: `${bottomPad}px` }"
    >
      <template v-for="entry in visibleItems" :key="entry.index">
        <slot :item="entry.item" :index="entry.index" />
      </template>
    </div>
    <template v-else>
      <template v-for="(item, index) in items" :key="index">
        <slot :item="item" :index="index" />
      </template>
    </template>
  </div>
</template>

<style scoped>
.ui-vlist {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  position: relative;
}
.ui-vlist-flow {
  width: 100%;
  box-sizing: border-box;
}
</style>
