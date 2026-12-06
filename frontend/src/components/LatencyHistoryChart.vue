<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { Activity, RefreshCw } from 'lucide-vue-next'
import { t } from '../composables/useSettings'
import { apiFetch } from '../utils/apiClient'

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

const loading = ref(false)
const points = ref<LatencyPoint[]>([])
const summaries = ref<LatencySummary[]>([])
const activeTarget = ref('google')

const targetOrder = ['google', 'github', 'youtube', 'openai', 'aliyun']
const targetLabels: Record<string, string> = {
  google: 'Google',
  github: 'GitHub',
  youtube: 'YouTube',
  openai: 'OpenAI',
  aliyun: 'Aliyun'
}

const activeSummary = computed(() =>
  summaries.value.find(s => s.id === activeTarget.value) || summaries.value[0] || null
)

async function loadHistory(forceSample = false) {
  loading.value = true
  try {
    const res = await apiFetch(`/api/diagnostics/latency-history${forceSample ? '?sample=1' : ''}`)
    const data = await res.json()
    if (res.ok && data.ok) {
      points.value = data.points || []
      summaries.value = data.summaries || []
    }
  } catch {
    // ignore transient poll errors
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void loadHistory(false)
})

const chartW = 560
const chartH = 128
const padL = 36
const padR = 10
const padT = 12
const padB = 20

const seriesValues = computed(() => {
  const id = activeTarget.value
  return points.value.map(pt => ({
    ts: pt.ts,
    val: pt.latencies?.[id] ?? -1,
    isPeak: (() => {
      const h = new Date(pt.ts * 1000).getHours()
      return h >= 20 && h <= 23
    })()
  }))
})

const maxY = computed(() => {
  let m = 200
  for (const p of seriesValues.value) {
    if (p.val > m) m = p.val
  }
  return Math.ceil(m / 100) * 100
})

const svgPath = computed(() => {
  const list = seriesValues.value
  if (list.length < 2) return ''
  const plotW = chartW - padL - padR
  const plotH = chartH - padT - padB
  const cmds: string[] = []
  let penDown = false
  list.forEach((p, idx) => {
    const x = padL + (idx / (list.length - 1)) * plotW
    if (p.val < 0) {
      penDown = false
      return
    }
    const y = padT + plotH - (Math.min(p.val, maxY.value) / maxY.value) * plotH
    cmds.push(`${penDown ? 'L' : 'M'}${x.toFixed(1)},${y.toFixed(1)}`)
    penDown = true
  })
  return cmds.join(' ')
})

const peakBands = computed(() => {
  const list = seriesValues.value
  if (list.length < 2) return []
  const plotW = chartW - padL - padR
  const bands: { x: number; w: number }[] = []
  let startIdx = -1
  for (let i = 0; i < list.length; i++) {
    if (list[i].isPeak && startIdx === -1) startIdx = i
    if ((!list[i].isPeak || i === list.length - 1) && startIdx !== -1) {
      const endIdx = list[i].isPeak ? i : i - 1
      const x1 = padL + (startIdx / (list.length - 1)) * plotW
      const x2 = padL + (endIdx / (list.length - 1)) * plotW
      bands.push({ x: x1, w: Math.max(4, x2 - x1) })
      startIdx = -1
    }
  }
  return bands
})

const lossMarkers = computed(() => {
  const list = seriesValues.value
  if (list.length < 2) return []
  const plotW = chartW - padL - padR
  return list
    .map((p, idx) => ({ p, idx }))
    .filter(item => item.p.val < 0)
    .map(item => padL + (item.idx / (list.length - 1)) * plotW)
})
</script>

<template>
  <div class="lhc-wrap">
    <div class="lhc-head">
      <div class="lhc-title">
        <Activity :size="14" class="t-accent" />
        <span class="t-small t-1">{{ t('latency.title_24h') }}</span>
      </div>
      <div class="lhc-tabs">
        <button
          v-for="id in targetOrder"
          :key="id"
          type="button"
          class="ui-btn sm"
          :class="activeTarget === id ? 'primary' : 'ghost'"
          @click="activeTarget = id"
        >{{ targetLabels[id] }}</button>
        <button
          type="button"
          class="ui-btn icon sm ghost"
          :disabled="loading"
          :title="t('latency.sample_now')"
          @click="loadHistory(true)"
        >
          <RefreshCw :size="13" :class="{ spin: loading }" />
        </button>
      </div>
    </div>

    <div v-if="activeSummary" class="lhc-metrics mono t-caption">
      <span>{{ t('latency.uptime') }}: <strong class="t-1">{{ activeSummary.uptimePct.toFixed(1) }}%</strong></span>
      <span>{{ t('latency.avg') }}: <strong class="t-1">{{ activeSummary.avgMs >= 0 ? `${activeSummary.avgMs} ms` : '—' }}</strong></span>
      <span>P95: <strong class="t-1">{{ activeSummary.p95Ms >= 0 ? `${activeSummary.p95Ms} ms` : '—' }}</strong></span>
      <span>{{ t('latency.peak_avg') }}: <strong class="t-warn">{{ activeSummary.peakAvgMs >= 0 ? `${activeSummary.peakAvgMs} ms` : '—' }}</strong></span>
    </div>

    <div class="lhc-svg-box">
      <svg v-if="seriesValues.length >= 2" :viewBox="`0 0 ${chartW} ${chartH}`" class="lhc-svg" preserveAspectRatio="none">
        <!-- Peak-hour 20:00–23:59 highlight bands -->
        <rect
          v-for="(b, idx) in peakBands"
          :key="idx"
          :x="b.x"
          :y="padT"
          :width="b.w"
          :height="chartH - padT - padB"
          class="lhc-peak-band"
        />
        <!-- Horizontal guides -->
        <line :x1="padL" :x2="chartW - padR" :y1="padT" :y2="padT" class="lhc-grid" />
        <line :x1="padL" :x2="chartW - padR" :y1="padT + (chartH - padT - padB) / 2" :y2="padT + (chartH - padT - padB) / 2" class="lhc-grid" />
        <line :x1="padL" :x2="chartW - padR" :y1="chartH - padB" :y2="chartH - padB" class="lhc-grid" />
        <!-- Y labels -->
        <text :x="padL - 4" :y="padT + 4" text-anchor="end" class="lhc-axis">{{ maxY }}</text>
        <text :x="padL - 4" :y="padT + (chartH - padT - padB) / 2 + 4" text-anchor="end" class="lhc-axis">{{ Math.round(maxY / 2) }}</text>
        <text :x="padL - 4" :y="chartH - padB + 4" text-anchor="end" class="lhc-axis">0</text>
        <!-- Latency curve -->
        <path v-if="svgPath" :d="svgPath" fill="none" class="lhc-line" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" />
        <!-- Packet loss / failure markers -->
        <circle v-for="(mx, idx) in lossMarkers" :key="idx" :cx="mx" :cy="chartH - padB - 4" r="3" class="lhc-loss-dot" />
      </svg>
      <div v-else class="lhc-empty t-caption t-muted">
        {{ t('latency.collecting') }}
      </div>
    </div>
  </div>
</template>

<style scoped>
.lhc-wrap {
  margin-top: var(--sp-3);
  padding-top: var(--sp-3);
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
  font-weight: var(--fw-medium);
}
.lhc-tabs {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
}
.lhc-metrics {
  display: flex;
  flex-wrap: wrap;
  gap: var(--sp-3);
  color: var(--text-3);
}
.lhc-svg-box {
  width: 100%;
  min-height: 92px;
  background: var(--bg-inset);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  padding: 4px;
}
.lhc-svg {
  width: 100%;
  height: 120px;
  display: block;
}
.lhc-grid {
  stroke: var(--border);
  stroke-dasharray: 2 3;
  stroke-width: 1;
}
.lhc-axis {
  fill: var(--text-3);
  font-size: var(--fs-xs);
  font-family: var(--font-mono);
}
.lhc-line {
  stroke: var(--accent);
}
.lhc-peak-band {
  fill: var(--warn);
  opacity: 0.12;
}
.lhc-loss-dot {
  fill: var(--err);
}
.lhc-empty {
  height: 88px;
  display: flex;
  align-items: center;
  justify-content: center;
}
</style>
