<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { Activity, RefreshCw } from 'lucide-vue-next'
import { t } from '../composables/useSettings'
import { apiFetch, getCachedJson, setCachedJson } from '../utils/apiClient'

interface LatencyPoint {
  ts: number
  latencies: Record<string, number>
}

interface LatencySummary {
  id: string
  name: string
  avgMs: number
  p95Ms: number
  peakAvgMs: number
  uptimePct: number
  samples: number
  latestMs: number
}

const cachedHistory = getCachedJson<{ points?: LatencyPoint[]; summaries?: LatencySummary[] }>(
  '/api/diagnostics/latency-history',
  5 * 60_000
)
const loading = ref(false)
const points = ref<LatencyPoint[]>(cachedHistory?.points || [])
const summaries = ref<LatencySummary[]>(cachedHistory?.summaries || [])
const activeTarget = ref('google')
const hoverIdx = ref<number | null>(null)

const chartWrapEl = ref<HTMLDivElement | null>(null)
const chartW = ref(560)
const chartH = ref(136)
let ro: ResizeObserver | null = null

const targetOrder = ['google', 'github', 'youtube', 'openai', 'claude', 'aliyun']
const targetLabels: Record<string, string> = {
  google: 'Google',
  github: 'GitHub',
  youtube: 'YouTube',
  openai: 'OpenAI',
  claude: 'Claude',
  aliyun: 'Aliyun'
}

const activeSummary = computed(() =>
  summaries.value.find(s => s.id === activeTarget.value) || summaries.value[0] || null
)

async function loadHistory(forceSample = false) {
  if (!forceSample) {
    const fresh = getCachedJson<{ points?: LatencyPoint[]; summaries?: LatencySummary[] }>(
      '/api/diagnostics/latency-history',
      60_000
    )
    if (fresh) {
      points.value = fresh.points || []
      summaries.value = fresh.summaries || []
      return
    }
  }
  const showSpinner = forceSample || points.value.length === 0
  if (showSpinner) loading.value = true
  try {
    const res = await apiFetch(`/api/diagnostics/latency-history${forceSample ? '?sample=1' : ''}`)
    const data = await res.json()
    if (res.ok && data.ok) {
      points.value = data.points || []
      summaries.value = data.summaries || []
      setCachedJson('/api/diagnostics/latency-history', {
        points: points.value,
        summaries: summaries.value
      })
    }
  } catch {
    // ignore transient poll errors
  } finally {
    if (showSpinner) loading.value = false
  }
}

onMounted(() => {
  void loadHistory(false)
  if (chartWrapEl.value) {
    const rect = chartWrapEl.value.getBoundingClientRect()
    if (rect.width > 0) chartW.value = Math.round(rect.width)
    ro = new ResizeObserver((entries) => {
      for (const entry of entries) {
        if (entry.contentRect.width > 0) {
          chartW.value = Math.round(entry.contentRect.width)
        }
      }
    })
    ro.observe(chartWrapEl.value)
  }
})

onUnmounted(() => {
  ro?.disconnect()
})

const pad = { top: 14, right: 12, bottom: 22, left: 56 }
const plotW = computed(() => Math.max(80, chartW.value - pad.left - pad.right))
const plotH = computed(() => Math.max(60, chartH.value - pad.top - pad.bottom))

const seriesValues = computed(() => {
  const id = activeTarget.value
  return points.value.map(pt => {
    const d = new Date(pt.ts * 1000)
    const hh = String(d.getHours()).padStart(2, '0')
    const mm = String(d.getMinutes()).padStart(2, '0')
    return {
      ts: pt.ts,
      time: `${hh}:${mm}`,
      val: pt.latencies?.[id] ?? -1,
      isPeak: d.getHours() >= 20 && d.getHours() <= 23
    }
  })
})

const maxY = computed(() => {
  let m = 200
  for (const p of seriesValues.value) {
    if (p.val > m) m = p.val
  }
  const mag = Math.pow(10, Math.floor(Math.log10(m)))
  const norm = m / mag
  const nice = norm <= 1.5 ? 1.5 : norm <= 2 ? 2 : norm <= 3 ? 3 : norm <= 5 ? 5 : 10
  return Math.round(nice * mag)
})

const yTicks = computed(() => {
  const steps = 2
  const out: { val: number; label: string; y: number }[] = []
  for (let i = 0; i <= steps; i++) {
    const ratio = i / steps
    const val = Math.round(maxY.value * (1 - ratio))
    out.push({
      val,
      label: `${val} ms`,
      y: pad.top + ratio * plotH.value
    })
  }
  return out
})

function xFor(idx: number): number {
  const n = seriesValues.value.length
  if (n <= 1) return pad.left + plotW.value / 2
  return pad.left + (idx / (n - 1)) * plotW.value
}

function yFor(val: number): number {
  const clamped = Math.max(0, Math.min(val, maxY.value))
  return pad.top + plotH.value - (clamped / maxY.value) * plotH.value
}

const xTicks = computed(() => {
  const list = seriesValues.value
  const n = list.length
  if (n < 2) return []
  const maxLabels = Math.max(2, Math.min(5, Math.floor(plotW.value / 88)))
  const step = Math.max(1, Math.ceil((n - 1) / (maxLabels - 1)))
  const out: { x: number; label: string }[] = []
  for (let i = 0; i < n; i += step) {
    out.push({ x: xFor(i), label: list[i].time })
  }
  if (out.length > 0 && xFor(n - 1) - out[out.length - 1].x >= 52) {
    out.push({ x: xFor(n - 1), label: list[n - 1].time })
  }
  return out
})

const svgPath = computed(() => {
  const list = seriesValues.value
  if (list.length < 2) return ''
  const cmds: string[] = []
  let penDown = false
  list.forEach((p, idx) => {
    const x = xFor(idx)
    if (p.val < 0) {
      penDown = false
      return
    }
    const y = yFor(p.val)
    cmds.push(`${penDown ? 'L' : 'M'}${x.toFixed(1)},${y.toFixed(1)}`)
    penDown = true
  })
  return cmds.join(' ')
})

const areaPath = computed(() => {
  const list = seriesValues.value
  if (list.length < 2) return ''
  const baseY = (pad.top + plotH.value).toFixed(1)
  const segments: string[] = []
  let segCoords: { x: number; y: number }[] = []
  const flush = () => {
    if (segCoords.length >= 2) {
      const first = segCoords[0]
      const last = segCoords[segCoords.length - 1]
      const line = segCoords.map((c, i) => `${i === 0 ? 'M' : 'L'}${c.x.toFixed(1)},${c.y.toFixed(1)}`).join(' ')
      segments.push(`${line} L${last.x.toFixed(1)},${baseY} L${first.x.toFixed(1)},${baseY} Z`)
    }
    segCoords = []
  }
  list.forEach((p, idx) => {
    if (p.val < 0) {
      flush()
      return
    }
    segCoords.push({ x: xFor(idx), y: yFor(p.val) })
  })
  flush()
  return segments.join(' ')
})

const peakBands = computed(() => {
  const list = seriesValues.value
  if (list.length < 2) return []
  const bands: { x: number; w: number }[] = []
  let startIdx = -1
  for (let i = 0; i < list.length; i++) {
    if (list[i].isPeak && startIdx === -1) startIdx = i
    if ((!list[i].isPeak || i === list.length - 1) && startIdx !== -1) {
      const endIdx = list[i].isPeak ? i : i - 1
      const x1 = xFor(startIdx)
      const x2 = xFor(endIdx)
      bands.push({ x: x1, w: Math.max(4, x2 - x1) })
      startIdx = -1
    }
  }
  return bands
})

const lossMarkers = computed(() => {
  const list = seriesValues.value
  if (list.length < 2) return []
  return list
    .map((p, idx) => ({ p, idx }))
    .filter(item => item.p.val < 0)
    .map(item => xFor(item.idx))
})

const hoveredPoint = computed(() => {
  if (hoverIdx.value === null) return null
  const p = seriesValues.value[hoverIdx.value]
  if (!p) return null
  const x = xFor(hoverIdx.value)
  return {
    ...p,
    x,
    y: p.val >= 0 ? yFor(p.val) : pad.top + plotH.value - 4,
    alignRight: x > chartW.value - 132
  }
})

function onMouseMove(e: MouseEvent) {
  const n = seriesValues.value.length
  if (n < 2 || !chartWrapEl.value) return
  const rect = chartWrapEl.value.getBoundingClientRect()
  const mx = e.clientX - rect.left
  const ratio = Math.max(0, Math.min(1, (mx - pad.left) / plotW.value))
  hoverIdx.value = Math.round(ratio * (n - 1))
}

function onMouseLeave() {
  hoverIdx.value = null
}
</script>

<template>
  <div class="lhc-wrap">
    <div class="lhc-head">
      <div class="lhc-title">
        <Activity :size="14" class="t-accent" />
        <span class="t-small t-1">{{ t('latency.title_24h') }}</span>
      </div>
      <div class="lhc-tools">
        <div class="ui-seg lhc-seg">
          <button
            v-for="id in targetOrder"
            :key="id"
            type="button"
            :class="{ active: activeTarget === id }"
            @click="activeTarget = id"
          >{{ targetLabels[id] }}</button>
        </div>
        <button
          type="button"
          class="ui-btn icon sm ghost"
          :disabled="loading"
          :title="t('latency.sample_now')"
          @click="loadHistory(true)"
        >
          <RefreshCw :size="12" :class="{ spin: loading }" />
        </button>
      </div>
    </div>

    <div v-if="activeSummary" class="lhc-metrics t-caption t-num">
      <span>{{ t('latency.uptime') }} <strong class="t-1">{{ activeSummary.uptimePct.toFixed(1) }}%</strong></span>
      <span class="lhc-sep">·</span>
      <span>{{ t('latency.avg') }} <strong class="t-1">{{ activeSummary.avgMs >= 0 ? `${activeSummary.avgMs} ms` : '—' }}</strong></span>
      <span class="lhc-sep">·</span>
      <span>P95 <strong class="t-1">{{ activeSummary.p95Ms >= 0 ? `${activeSummary.p95Ms} ms` : '—' }}</strong></span>
      <span class="lhc-sep">·</span>
      <span>{{ t('latency.peak_avg') }} <strong class="t-warn">{{ activeSummary.peakAvgMs >= 0 ? `${activeSummary.peakAvgMs} ms` : '—' }}</strong></span>
    </div>

    <div
      ref="chartWrapEl"
      class="lhc-svg-box"
      @mousemove="onMouseMove"
      @mouseleave="onMouseLeave"
    >
      <svg
        v-if="seriesValues.length >= 2"
        :viewBox="`0 0 ${chartW} ${chartH}`"
        :width="chartW"
        :height="chartH"
        class="lhc-svg"
      >
        <defs>
          <linearGradient id="lhcAreaGrad" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="var(--accent)" stop-opacity="0.18" />
            <stop offset="100%" stop-color="var(--accent)" stop-opacity="0.01" />
          </linearGradient>
        </defs>

        <!-- Peak-hour 20:00–23:59 highlight bands -->
        <rect
          v-for="(b, idx) in peakBands"
          :key="idx"
          :x="b.x"
          :y="pad.top"
          :width="b.w"
          :height="plotH"
          class="lhc-peak-band"
        />

        <!-- Horizontal grid lines + crisp 1:1 Y-axis labels -->
        <g v-for="tk in yTicks" :key="tk.val">
          <line
            :x1="pad.left"
            :x2="chartW - pad.right"
            :y1="tk.y"
            :y2="tk.y"
            :class="tk.val === 0 ? 'lhc-axis-line' : 'lhc-grid'"
          />
          <text :x="pad.left - 8" :y="tk.y + 3.5" text-anchor="end" class="lhc-axis">{{ tk.label }}</text>
        </g>

        <!-- X-axis time labels -->
        <text
          v-for="(xt, idx) in xTicks"
          :key="idx"
          :x="xt.x"
          :y="chartH - 5"
          :text-anchor="idx === 0 ? 'start' : idx === xTicks.length - 1 ? 'end' : 'middle'"
          class="lhc-axis"
        >{{ xt.label }}</text>

        <!-- Area fill & Latency curve -->
        <path v-if="areaPath" :d="areaPath" fill="url(#lhcAreaGrad)" />
        <path v-if="svgPath" :d="svgPath" fill="none" class="lhc-line" stroke-width="1.75" stroke-linejoin="round" stroke-linecap="round" />

        <!-- Packet loss / failure markers -->
        <circle v-for="(mx, idx) in lossMarkers" :key="idx" :cx="mx" :cy="pad.top + plotH - 4" r="3" class="lhc-loss-dot" />

        <!-- Hover crosshair & dot -->
        <g v-if="hoveredPoint">
          <line
            :x1="hoveredPoint.x"
            :x2="hoveredPoint.x"
            :y1="pad.top"
            :y2="pad.top + plotH"
            class="lhc-crosshair"
            stroke-dasharray="3 3"
          />
          <circle
            :cx="hoveredPoint.x"
            :cy="hoveredPoint.y"
            r="3.5"
            :class="hoveredPoint.val >= 0 ? 'lhc-point' : 'lhc-loss-dot'"
          />
        </g>
      </svg>

      <div v-else class="lhc-empty t-caption t-muted">
        {{ t('latency.collecting') }}
      </div>

      <!-- Hover tooltip -->
      <div
        v-if="hoveredPoint && seriesValues.length >= 2"
        class="lhc-tooltip"
        :style="{
          left: hoveredPoint.alignRight ? `${Math.max(8, hoveredPoint.x - 116)}px` : `${Math.min(chartW - 120, hoveredPoint.x + 10)}px`,
          top: `${pad.top + 4}px`
        }"
      >
        <div class="lhc-tt-time">{{ hoveredPoint.time }}</div>
        <div class="lhc-tt-val t-num" :class="hoveredPoint.val >= 0 ? 't-1' : 't-err'">
          {{ hoveredPoint.val >= 0 ? `${hoveredPoint.val} ms` : t('quick.quality_fail') }}
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.lhc-wrap {
  padding: var(--sp-3);
  border-top: 1px solid var(--border);
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.lhc-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-2);
  flex-wrap: wrap;
}
.lhc-title {
  display: flex;
  align-items: center;
  gap: 6px;
  font-weight: var(--fw-semibold);
}
.lhc-tools {
  display: flex;
  align-items: center;
  gap: var(--sp-1);
  flex-wrap: wrap;
}
.lhc-seg {
  flex-wrap: wrap;
}
.lhc-metrics {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px var(--sp-2);
  color: var(--text-3);
}
.lhc-sep {
  color: var(--border-strong);
}
.lhc-svg-box {
  position: relative;
  width: 100%;
  min-height: 136px;
  user-select: none;
}
.lhc-svg {
  width: 100%;
  height: 136px;
  display: block;
}
.lhc-grid {
  stroke: var(--border);
  stroke-width: 1;
}
.lhc-axis-line {
  stroke: var(--border-strong);
  stroke-width: 1;
}
.lhc-axis {
  fill: var(--text-3);
  font-size: var(--fs-xs);
  font-family: var(--font-ui);
  font-variant-numeric: tabular-nums;
}
.lhc-line {
  stroke: var(--accent);
}
.lhc-crosshair {
  stroke: var(--border-strong);
  stroke-width: 1;
}
.lhc-point {
  fill: var(--accent);
  stroke: var(--bg-panel);
  stroke-width: 1.5;
}
.lhc-peak-band {
  fill: var(--warn);
  opacity: 0.12;
}
.lhc-loss-dot {
  fill: var(--err);
}
.lhc-empty {
  height: 120px;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 0 var(--sp-3);
  text-align: center;
  border: 1px dashed var(--border);
  border-radius: var(--radius-md);
  background: var(--bg-inset);
}
.lhc-tooltip {
  position: absolute;
  pointer-events: none;
  background: var(--bg-panel);
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
  padding: 4px 8px;
  box-shadow: var(--shadow-pop);
  display: flex;
  flex-direction: column;
  gap: 2px;
  z-index: 2;
}
.lhc-tt-time {
  font-size: var(--fs-xs);
  color: var(--text-3);
  font-variant-numeric: tabular-nums;
}
.lhc-tt-val {
  font-size: var(--fs-sm);
  font-weight: var(--fw-semibold);
}
</style>
