<script setup lang="ts">
import { ref } from 'vue'
import { X, Stethoscope, RefreshCw, CheckCircle2, AlertTriangle, AlertCircle, Wrench } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { apiFetch } from '../../utils/apiClient'
import { pushToast } from '../../composables/useToast'

interface SysDoctorCheck {
  id: string
  title: string
  status: 'ok' | 'warn' | 'err'
  value: string
  detail: string
  fixable?: boolean
  fixId?: string
}

const open = ref(false)
const loading = ref(false)
const fixingId = ref('')
const checks = ref<SysDoctorCheck[]>([])
const checkedAt = ref('')

async function runDoctor() {
  loading.value = true
  try {
    const res = await apiFetch('/api/system/kernel-doctor')
    const data = await res.json()
    if (res.ok && data.ok) {
      checks.value = data.checks || []
      checkedAt.value = data.checkedAt || ''
    }
  } finally {
    loading.value = false
  }
}

async function runFix(fixId: string) {
  fixingId.value = fixId
  try {
    const res = await apiFetch('/api/system/kernel-doctor/fix', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ fixId })
    })
    const data = await res.json()
    if (res.ok && data.ok) {
      checks.value = data.checks || []
      pushToast('success', t('doctor.fix_success'))
    } else {
      pushToast('error', data.error || `HTTP ${res.status}`)
    }
  } finally {
    fixingId.value = ''
  }
}

function show() {
  open.value = true
  void runDoctor()
}

defineExpose({ show })
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="doc-backdrop" @click.self="open = false">
      <div class="doc-modal" role="dialog" aria-modal="true">
        <div class="doc-head">
          <div class="doc-title">
            <Stethoscope :size="16" class="t-accent" />
            <h3>{{ t('doctor.title') }}</h3>
          </div>
          <div class="doc-head-actions">
            <button class="ui-btn sm ghost" :disabled="loading" @click="runDoctor">
              <RefreshCw :size="13" :class="{ spin: loading }" />
              <span>{{ t('doctor.recheck') }}</span>
            </button>
            <button class="ui-btn icon sm ghost" @click="open = false">
              <X :size="15" />
            </button>
          </div>
        </div>

        <div class="doc-body">
          <p class="t-small t-muted">{{ t('doctor.desc') }}</p>
          <div v-if="loading && !checks.length" class="t-small t-muted">{{ t('common.loading') }}</div>
          <div v-else class="doc-list">
            <div v-for="c in checks" :key="c.id" class="doc-card">
              <div class="doc-card-main">
                <div class="doc-card-head">
                  <CheckCircle2 v-if="c.status === 'ok'" :size="15" class="t-ok" />
                  <AlertTriangle v-else-if="c.status === 'warn'" :size="15" class="t-warn" />
                  <AlertCircle v-else :size="15" class="t-err" />
                  <strong class="t-1">{{ c.title }}</strong>
                  <span class="ui-badge mono" :class="c.status">{{ c.value }}</span>
                </div>
                <div class="t-small t-muted">{{ c.detail }}</div>
              </div>
              <button
                v-if="c.fixable && c.fixId"
                class="ui-btn sm primary"
                :disabled="fixingId === c.fixId"
                @click="runFix(c.fixId)"
              >
                <Wrench :size="12" />
                <span>{{ t('doctor.fix_btn') }}</span>
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.doc-backdrop {
  position: fixed;
  inset: 0;
  z-index: var(--z-modal);
  background: var(--overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--sp-4);
}
.doc-modal {
  width: min(680px, 96vw);
  max-height: 90vh;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  display: flex;
  flex-direction: column;
  box-shadow: var(--shadow-pop);
}
.doc-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--sp-3) var(--sp-4);
  border-bottom: 1px solid var(--border);
}
.doc-title {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}
.doc-title h3 {
  font-size: var(--fs-lg);
  font-weight: var(--fw-semibold);
}
.doc-head-actions {
  display: flex;
  align-items: center;
  gap: var(--sp-2);
}
.doc-body {
  padding: var(--sp-4);
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: var(--sp-3);
}
.doc-list {
  display: flex;
  flex-direction: column;
  gap: var(--sp-2);
}
.doc-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--sp-3);
  padding: var(--sp-3);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--bg-inset);
}
.doc-card-main {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}
.doc-card-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
@media (max-width: 600px) {
  .doc-card {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
