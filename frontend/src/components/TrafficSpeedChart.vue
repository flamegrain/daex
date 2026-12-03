<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { theme, t } from '../composables/useSettings'

export interface TrafficPoint {
  timestamp: number
  uploadBps: number
  downloadBps: number
}

const props = defineProps<{
  history: TrafficPoint[]
}>()

const wrapEl = ref<HTMLDivElement | null>(null)
const width = ref(640)
const height = ref(250)
const hoverIdx = ref<number | null>(null)

let ro: ResizeObserver | null = null

onMounted(() => {
  if (wrapEl.value) {
    const rect = wrapEl.value.getBoundingClientRect()
    if (rect.width > 0) width.value = Math.round(rect.width)
    if (rect.height > 0) height.value = Math.round(rect.height)
    ro = new ResizeObserver((entries) => {
      for (const entry of entries) {
        if (entry.contentRect.width > 0) width.value = Math.round(entry.contentRect.width)
        if (entry.contentRect.height > 0) height.value = Math.round(entry.contentRect.height)
      }
    })
    ro.observe(wrapEl.value)
  }
})

onUnmounted(() => {
  ro?.disconnect()
})

const pad = { top: 34, right: 16, bottom: 26, left: 60 }

const plotW = computed(() => Math.max(100, width.value - pad.left - pad.right))
const plotH = computed(() => Math.max(80, height.value - pad.top - pad.bottom))

const points = computed(() => {
  const list = props.history || []
  return list.map((h) => ({
    time: new Date(h.timestamp * 1000).toLocaleTimeString([], { hour12: false }),
    down: Number((h.downloadBps / 1024 / 1024).toFixed(2)),
    up: Number((h.uploadBps / 1024 / 1024).toFixed(2))
  }))
})

const yMax = computed(() => {
  let maxVal = 0.5
  for (const p of points.value) {
    if (p.down > maxVal) maxVal = p.down
    if (p.up > maxVal) maxVal = p.up
  }
  const mag = Math.pow(10, Math.floor(Math.log10(maxVal)))
  const norm = maxVal / mag
  const nice = norm <= 1.2 ? 1.2 : norm <= 2 ? 2 : norm <= 5 ? 5 : 10
  return Number((nice * mag).toFixed(2))
})

const yTicks = computed(() => {
  const steps = 4
  const arr: { val: number; label: string; y: number }[] = []
  for (let i = 0; i <= steps; i++) {
    const ratio = i / steps
    const val = Number((yMax.value * (1 - ratio)).toFixed(yMax.value < 2 ? 2 : 1))
    const y = pad.top + ratio * plotH.value
    arr.push({ val, label: `${val} MB/s`, y })
  }
  return arr
})

function xFor(idx: number): number {
  const n = points.value.length
  if (n <= 1) return pad.left + plotW.value / 2
  return pad.left + (idx / (n - 1)) * plotW.value
}

function yFor(val: number): number {
  const clamped = Math.max(0, Math.min(val, yMax.value))
  return pad.top + plotH.value - (clamped / yMax.value) * plotH.value
}

function buildSmoothPath(coords: { x: number; y: number }[]): string {
  if (coords.length === 0) return ''
  if (coords.length === 1) return `M ${coords[0].x} ${coords[0].y}`
  let d = `M ${coords[0].x.toFixed(1)} ${coords[0].y.toFixed(1)}`
  for (let i = 0; i < coords.length - 1; i++) {
    const p0 = coords[Math.max(0, i - 1)]
    const p1 = coords[i]
    const p2 = coords[i + 1]
    const p3 = coords[Math.min(coords.length - 1, i + 2)]
    const cp1x = p1.x + (p2.x - p0.x) / 6
    const cp1y = Math.max(pad.top, Math.min(pad.top + plotH.value, p1.y + (p2.y - p0.y) / 6))
    const cp2x = p2.x - (p3.x - p1.x) / 6
    const cp2y = Math.max(pad.top, Math.min(pad.top + plotH.value, p2.y - (p3.y - p1.y) / 6))
    d += ` C ${cp1x.toFixed(1)} ${cp1y.toFixed(1)}, ${cp2x.toFixed(1)} ${cp2y.toFixed(1)}, ${p2.x.toFixed(1)} ${p2.y.toFixed(1)}`
  }
  return d
}

const downCoords = computed(() =>
  points.value.map((p, i) => ({ x: xFor(i), y: yFor(p.down) }))
)
const upCoords = computed(() =>
  points.value.map((p, i) => ({ x: xFor(i), y: yFor(p.up) }))
)

const downLinePath = computed(() => buildSmoothPath(downCoords.value))
const upLinePath = computed(() => buildSmoothPath(upCoords.value))

function buildAreaPath(linePath: string, coords: { x: number; y: number }[]): string {
  if (!linePath || coords.length === 0) return ''
  const baseY = (pad.top + plotH.value).toFixed(1)
  const lastX = coords[coords.length - 1].x.toFixed(1)
  const firstX = coords[0].x.toFixed(1)
  return `${linePath} L ${lastX} ${baseY} L ${firstX} ${baseY} Z`
}

const downAreaPath = computed(() => buildAreaPath(downLinePath.value, downCoords.value))
const upAreaPath = computed(() => buildAreaPath(upLinePath.value, upCoords.value))

const xLabels = computed(() => {
  const n = points.value.length
  if (n === 0) return []
  const maxLabels = Math.max(2, Math.floor(plotW.value / 95))
  const step = Math.max(1, Math.ceil((n - 1) / (maxLabels - 1)))
  const out: { x: number; label: string }[] = []
  for (let i = 0; i < n; i += step) {
    out.push({ x: xFor(i), label: points.value[i].time })
  }
  if (n > 1 && out[out.length - 1]?.label !== points.value[n - 1].time) {
    out.push({ x: xFor(n - 1), label: points.value[n - 1].time })
  }
  return out
})

const isLight = computed(() => theme.value === 'light')
const downLabel = computed(() => `${t('dashboard.chart_download')} (MB/s)`)
const upLabel = computed(() => `${t('dashboard.chart_upload')} (MB/s)`)

const hoveredPoint = computed(() => {
  if (hoverIdx.value === null) return null
  const p = points.value[hoverIdx.value]
  if (!p) return null
  const x = xFor(hoverIdx.value)
  return {
    ...p,
    x,
    downY: yFor(p.down),
    upY: yFor(p.up),
    alignRight: x > pad.left + plotW.value * 0.62
  }
})

function onMouseMove(e: MouseEvent) {
  const n = points.value.length
  if (n === 0 || !wrapEl.value) return
  const rect = wrapEl.value.getBoundingClientRect()
  const mx = e.clientX - rect.left
  if (mx < pad.left - 8 || mx > width.value - pad.right + 8) {
    hoverIdx.value = null
    return
  }
  const ratio = Math.max(0, Math.min(1, (mx - pad.left) / plotW.value))
  hoverIdx.value = n === 1 ? 0 : Math.round(ratio * (n - 1))
}

function onMouseLeave() {
  hoverIdx.value = null
}
</script>

<template>
  <div
    ref="wrapEl"
    class="svg-speed-chart"
    :class="{ light: isLight }"
    @mousemove="onMouseMove"
    @mouseleave="onMouseLeave"
  >
    <!-- Legend -->
    <div class="chart-legend">
      <span class="legend-item">
        <span class="legend-dot down"></span>
        <span>{{ downLabel }}</span>
      </span>
      <span class="legend-item">
        <span class="legend-dot up"></span>
        <span>{{ upLabel }}</span>
      </span>
    </div>

    <svg :width="width" :height="height" :viewBox="`0 0 ${width} ${height}`" class="speed-svg">
      <defs>
        <linearGradient id="daexDownGrad" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stop-color="#38bdf8" stop-opacity="0.34" />
          <stop offset="100%" stop-color="#38bdf8" stop-opacity="0.0" />
        </linearGradient>
        <linearGradient id="daexUpGrad" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stop-color="#10b981" stop-opacity="0.34" />
          <stop offset="100%" stop-color="#10b981" stop-opacity="0.0" />
        </linearGradient>
      </defs>

      <!-- Y Grid Lines & Labels -->
      <g v-for="(tk, idx) in yTicks" :key="idx">
        <line
          :x1="pad.left"
          :x2="width - pad.right"
          :y1="tk.y"
          :y2="tk.y"
          :stroke="isLight ? '#f1f5f9' : '#1e293b'"
          stroke-width="1"
        />
        <text
          :x="pad.left - 8"
          :y="tk.y + 4"
          text-anchor="end"
          font-size="11"
          fill="#64748b"
        >
          {{ tk.label }}
        </text>
      </g>

      <!-- X Axis Line & Ticks -->
      <line
        :x1="pad.left"
        :x2="width - pad.right"
        :y1="pad.top + plotH"
        :y2="pad.top + plotH"
        :stroke="isLight ? '#e2e8f0' : '#334155'"
        stroke-width="1"
      />
      <text
        v-for="(xl, idx) in xLabels"
        :key="idx"
        :x="xl.x"
        :y="height - 6"
        text-anchor="middle"
        font-size="11"
        fill="#64748b"
      >
        {{ xl.label }}
      </text>

      <!-- Area Fills -->
      <path v-if="downAreaPath" :d="downAreaPath" fill="url(#daexDownGrad)" />
      <path v-if="upAreaPath" :d="upAreaPath" fill="url(#daexUpGrad)" />

      <!-- Smooth Lines -->
      <path
        v-if="downLinePath"
        :d="downLinePath"
        fill="none"
        stroke="#38bdf8"
        stroke-width="2"
        stroke-linejoin="round"
        stroke-linecap="round"
      />
      <path
        v-if="upLinePath"
        :d="upLinePath"
        fill="none"
        stroke="#10b981"
        stroke-width="2"
        stroke-linejoin="round"
        stroke-linecap="round"
      />

      <!-- Hover Crosshair & Points -->
      <g v-if="hoveredPoint">
        <line
          :x1="hoveredPoint.x"
          :x2="hoveredPoint.x"
          :y1="pad.top"
          :y2="pad.top + plotH"
          :stroke="isLight ? '#94a3b8' : '#475569'"
          stroke-width="1"
          stroke-dasharray="3 3"
        />
        <circle :cx="hoveredPoint.x" :cy="hoveredPoint.downY" r="4" fill="#38bdf8" stroke="#0f172a" stroke-width="1.5" />
        <circle :cx="hoveredPoint.x" :cy="hoveredPoint.upY" r="4" fill="#10b981" stroke="#0f172a" stroke-width="1.5" />
      </g>
    </svg>

    <!-- Hover Tooltip -->
    <div
      v-if="hoveredPoint"
      class="chart-tooltip"
      :class="{ light: isLight }"
      :style="{
        left: hoveredPoint.alignRight ? `${Math.max(8, hoveredPoint.x - 168)}px` : `${Math.min(width - 170, hoveredPoint.x + 12)}px`,
        top: `${pad.top + 8}px`
      }"
    >
      <div class="tt-time">{{ hoveredPoint.time }}</div>
      <div class="tt-row">
        <span class="tt-dot down"></span>
        <span>{{ downLabel }}: <b>{{ hoveredPoint.down }} MB/s</b></span>
      </div>
      <div class="tt-row">
        <span class="tt-dot up"></span>
        <span>{{ upLabel }}: <b>{{ hoveredPoint.up }} MB/s</b></span>
      </div>
    </div>
  </div>
</template>

<style scoped>
.svg-speed-chart {
  position: relative;
  width: 100%;
  height: 100%;
  min-height: 230px;
  user-select: none;
}
.speed-svg {
  display: block;
  width: 100%;
  height: 100%;
}
.chart-legend {
  position: absolute;
  top: 2px;
  right: 12px;
  display: flex;
  align-items: center;
  gap: 14px;
  font-size: 12px;
  color: #94a3b8;
  pointer-events: none;
}
.svg-speed-chart.light .chart-legend {
  color: #475569;
}
.legend-item {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.legend-dot,
.tt-dot {
  display: inline-block;
  width: 8px;
  height: 8px;
  border-radius: 50%;
}
.legend-dot.down,
.tt-dot.down {
  background: #38bdf8;
}
.legend-dot.up,
.tt-dot.up {
  background: #10b981;
}
.chart-tooltip {
  position: absolute;
  z-index: 10;
  pointer-events: none;
  min-width: 156px;
  padding: 8px 10px;
  border-radius: 8px;
  background: rgba(15, 23, 42, 0.94);
  border: 1px solid #1e293b;
  color: #e2e8f0;
  font-size: 12px;
  box-shadow: 0 8px 20px rgba(0, 0, 0, 0.35);
}
.chart-tooltip.light {
  background: rgba(255, 255, 255, 0.96);
  border-color: #e2e8f0;
  color: #0f172a;
  box-shadow: 0 8px 20px rgba(15, 23, 42, 0.12);
}
.tt-time {
  font-size: 11px;
  color: #94a3b8;
  margin-bottom: 4px;
}
.chart-tooltip.light .tt-time {
  color: #64748b;
}
.tt-row {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 2px 0;
  white-space: nowrap;
}
</style>
