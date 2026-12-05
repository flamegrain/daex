<script setup lang="ts">
import { ref } from 'vue'
import {
  AlertTriangle,
  ShieldAlert,
  ShieldCheck,
  Plus,
  ChevronDown,
  ChevronUp,
  Lightbulb,
  Wand2,
  GitFork,
  Check,
  ArrowUp,
  ArrowDown,
  Copy,
  Edit2,
  Trash2
} from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import type { RoutingHealthReport } from '../../utils/routingAnalyzer'
import ConfigErrorBanner from './ConfigErrorBanner.vue'
import type { ConfigRouteRule, ErrorLineInfo } from './types'

defineProps<{
  rules: ConfigRouteRule[]
  healthReport: RoutingHealthReport
  highlightedRuleIndex: number | null
  hasError: boolean
  errorLineInfo: ErrorLineInfo | null
  errorMessage?: string
}>()

defineEmits<{
  (e: 'add'): void
  (e: 'edit', rule: ConfigRouteRule, idx: number): void
  (e: 'delete', idx: number): void
  (e: 'move-up', idx: number): void
  (e: 'move-down', idx: number): void
  (e: 'duplicate', idx: number): void
  (e: 'highlight', idx: number): void
  (e: 'fix-private'): void
  (e: 'fix-fallback'): void
  (e: 'locate', line?: number): void
}>()

const showConflictDetails = ref(true)
</script>

<template>
  <div class="form-section-body">
    <ConfigErrorBanner
      :show="hasError"
      :error-line-info="errorLineInfo"
      :message="errorMessage"
      @locate="$emit('locate', $event)"
    />

    <div class="section-title-bar">
      <div>
        <div class="title-with-badge">
          <h3 :class="{ 'text-danger': hasError }">
            {{ t('config.section.routing') }}
            <span v-if="hasError" class="section-error-pill">
              <AlertTriangle :size="13" /> {{ t('config.has_syntax_error') }}
            </span>
          </h3>
          <span v-if="healthReport.hasErrors" class="health-badge danger">
            <ShieldAlert :size="12" /> {{ healthReport.conflicts.filter(c => c.severity === 'error').length }}
          </span>
          <span v-else-if="healthReport.hasWarnings" class="health-badge warning">
            <AlertTriangle :size="12" /> {{ healthReport.conflicts.filter(c => c.severity === 'warning').length }}
          </span>
          <span v-else-if="rules.length > 0" class="health-badge success">
            <ShieldCheck :size="12" />
          </span>
        </div>
        <p>{{ t('config.rules_desc') }}</p>
      </div>
      <div class="title-actions">
        <button class="btn btn-primary" @click="$emit('add')">
          <Plus :size="14" /> {{ t('config.new_rule') }}
        </button>
      </div>
    </div>

    <!-- Conflict & Health Diagnostic Panel -->
    <div v-if="rules.length > 0" class="conflict-panel-wrap">
      <div
        v-if="!healthReport.hasErrors && !healthReport.hasWarnings && healthReport.conflicts.length === 0"
        class="health-summary-banner success"
      >
        <ShieldCheck class="banner-icon" :size="18" />
        <div class="banner-text">
          <span class="banner-title">{{ t('routing.conflict_healthy') }}</span>
          <span class="banner-sub">{{ t('routing.health_ok_desc', { count: rules.length }) }}</span>
        </div>
      </div>

      <div v-else class="conflict-card" :class="{ 'has-error': healthReport.hasErrors }">
        <div class="conflict-card-header" @click="showConflictDetails = !showConflictDetails">
          <div class="header-left">
            <ShieldAlert v-if="healthReport.hasErrors" class="status-icon danger" :size="20" />
            <AlertTriangle v-else class="status-icon warning" :size="20" />
            <div>
              <h4 class="conflict-card-title">
                {{ t('routing.conflict_report_title') }}
                <span class="conflict-count-pill">{{ t('routing.conflict_items_count', { count: healthReport.conflicts.length }) }}</span>
              </h4>
              <p class="conflict-card-subtitle">
                {{ t('routing.conflict_report_desc') }}
              </p>
            </div>
          </div>
          <button class="btn-icon-subtle toggle-collapse-btn" :title="showConflictDetails ? t('common.collapse') : t('common.expand')">
            <ChevronUp v-if="showConflictDetails" :size="16" />
            <ChevronDown v-else :size="16" />
          </button>
        </div>

        <div v-if="showConflictDetails" class="conflict-list">
          <div
            v-for="conflict in healthReport.conflicts"
            :key="conflict.id"
            class="conflict-item"
            :class="conflict.severity"
          >
            <div class="conflict-item-header">
              <span class="sev-tag" :class="conflict.severity">
                {{ conflict.severity === 'error' ? t('routing.diag_error') : (conflict.severity === 'warning' ? t('routing.diag_warning') : t('routing.diag_suggestion')) }}
              </span>
              <span class="conflict-name">{{ conflict.title }}</span>
              <div v-if="conflict.ruleIndices.length > 0" class="involved-rules">
                <span class="lbl-involved">{{ t('routing.diag_involved_lines') }}:</span>
                <button
                  v-for="idx in conflict.ruleIndices"
                  :key="idx"
                  class="rule-link-chip"
                  @click="$emit('highlight', idx)"
                  :title="t('routing.diag_highlight_tip')"
                >
                  #{{ idx + 1 }}
                </button>
              </div>
            </div>
            <div class="conflict-desc">{{ conflict.message }}</div>
            <div class="conflict-suggestion">
              <Lightbulb class="sugg-icon" :size="14" />
              <div class="sugg-content">
                <span class="sugg-label">{{ t('routing.diag_sugg_label') }}:</span>
                <span>{{ conflict.suggestion }}</span>
              </div>
              <div class="quick-fix-actions">
                <button
                  v-if="conflict.id === 'missing-private-bypass'"
                  class="btn btn-sm btn-quick-fix"
                  @click="$emit('fix-private')"
                  :title="t('routing.diag_fix_private')"
                >
                  <Wand2 :size="12" /> {{ t('routing.diag_fix_private') }}
                </button>
                <button
                  v-if="conflict.id === 'fallback-not-last'"
                  class="btn btn-sm btn-quick-fix"
                  @click="$emit('fix-fallback')"
                  :title="t('routing.diag_fix_fallback')"
                >
                  <Wand2 :size="12" /> {{ t('routing.diag_fix_fallback') }}
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <div v-if="rules.length === 0" class="empty-state-box">
      <GitFork class="empty-icon" :size="36" />
      <div class="empty-text">{{ t('routing.empty_title') }}</div>
      <p class="empty-subtext">{{ t('routing.empty_desc') }}</p>
      <button class="btn btn-primary btn-sm" @click="$emit('add')">
        <Plus :size="13" /> {{ t('config.new_rule') }}
      </button>
    </div>

    <template v-else>
      <div class="rule-table-wrap ui-desktop-table">
        <table class="rule-table">
          <thead>
            <tr>
              <th style="width: 60px">#</th>
              <th>{{ t('routing.col_condition') }}</th>
              <th style="width: 150px">{{ t('routing.col_action') }}</th>
              <th style="width: 110px">{{ t('routing.col_status') }}</th>
              <th style="width: 160px; text-align: right">{{ t('routing.col_order') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="(rule, idx) in rules"
              :key="idx"
              :id="`route-row-${idx}`"
              :class="{
                'row-highlighted': highlightedRuleIndex === idx,
                'row-error': healthReport.ruleStatusMap[idx]?.severity === 'error',
                'row-warning': healthReport.ruleStatusMap[idx]?.severity === 'warning'
              }"
            >
              <td class="idx-cell">
                <span class="idx-num">{{ idx + 1 }}</span>
              </td>
              <td class="mono cond-cell">
                <span v-if="rule.condition === 'fallback'" class="fallback-tag">{{ t('routing.drag_tip_fallback') }}</span>
                <span v-else class="rule-condition-text">{{ rule.condition }}</span>
              </td>
              <td>
                <span class="target-tag" :class="rule.target">{{ rule.target }}</span>
              </td>
              <td>
                <span
                  v-if="healthReport.ruleStatusMap[idx]?.severity === 'error'"
                  class="rule-health-tag danger"
                  :title="healthReport.ruleStatusMap[idx]?.messages.join('\n')"
                >
                  <ShieldAlert :size="12" /> {{ t('routing.status_conflict') }}
                </span>
                <span
                  v-else-if="healthReport.ruleStatusMap[idx]?.severity === 'warning'"
                  class="rule-health-tag warning"
                  :title="healthReport.ruleStatusMap[idx]?.messages.join('\n')"
                >
                  <AlertTriangle :size="12" /> {{ t('routing.status_shadow') }}
                </span>
                <span v-else class="rule-health-tag ok" :title="t('routing.status_ok')">
                  <Check :size="12" /> {{ t('routing.status_ok') }}
                </span>
              </td>
              <td style="text-align: right" class="row-action-cell">
                <button class="btn-icon" :disabled="idx === 0" @click="$emit('move-up', idx)" :title="t('routing.table_tip_priority')">
                  <ArrowUp :size="12" />
                </button>
                <button class="btn-icon" :disabled="idx === rules.length - 1" @click="$emit('move-down', idx)" :title="t('routing.table_tip_priority')">
                  <ArrowDown :size="12" />
                </button>
                <button class="btn-icon" @click="$emit('duplicate', idx)" :title="t('common.copy')">
                  <Copy :size="12" />
                </button>
                <button class="btn-icon" @click="$emit('edit', rule, idx)" :title="t('common.edit')">
                  <Edit2 :size="12" />
                </button>
                <button class="btn-icon delete" @click="$emit('delete', idx)" :title="t('common.delete')">
                  <Trash2 :size="12" />
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Mobile Single-Hand Rule Cards -->
      <div class="ui-mobile-cards config-route-mobile-cards">
        <div
          v-for="(rule, idx) in rules"
          :key="`m-${idx}`"
          class="ui-mcard"
          :class="{
            'is-highlighted': highlightedRuleIndex === idx,
            'is-error': healthReport.ruleStatusMap[idx]?.severity === 'error',
            'is-warning': healthReport.ruleStatusMap[idx]?.severity === 'warning'
          }"
        >
          <div class="ui-mcard-row">
            <div class="ui-mcard-title">
              <span class="idx-num">#{{ idx + 1 }}</span>
              <span class="target-tag" :class="rule.target">{{ rule.target }}</span>
            </div>
            <span
              v-if="healthReport.ruleStatusMap[idx]?.severity === 'error'"
              class="rule-health-tag danger"
            >
              {{ t('routing.status_conflict') }}
            </span>
            <span
              v-else-if="healthReport.ruleStatusMap[idx]?.severity === 'warning'"
              class="rule-health-tag warning"
            >
              {{ t('routing.status_shadow') }}
            </span>
            <span v-else class="rule-health-tag ok">
              {{ t('routing.status_ok') }}
            </span>
          </div>
          <div class="ui-mcard-meta mono">
            <span v-if="rule.condition === 'fallback'" class="fallback-tag">{{ t('routing.drag_tip_fallback') }}</span>
            <span v-else class="rule-condition-text">{{ rule.condition }}</span>
          </div>
          <div class="ui-mcard-actions">
            <button class="btn-icon" :disabled="idx === 0" @click="$emit('move-up', idx)" :title="t('routing.table_tip_priority')">
              <ArrowUp :size="13" />
            </button>
            <button class="btn-icon" :disabled="idx === rules.length - 1" @click="$emit('move-down', idx)" :title="t('routing.table_tip_priority')">
              <ArrowDown :size="13" />
            </button>
            <button class="btn-icon" @click="$emit('duplicate', idx)" :title="t('common.copy')">
              <Copy :size="13" />
            </button>
            <button class="btn btn-secondary btn-sm" @click="$emit('edit', rule, idx)">
              <Edit2 :size="12" /> {{ t('common.edit') }}
            </button>
            <button class="btn-icon delete" @click="$emit('delete', idx)" :title="t('common.delete')">
              <Trash2 :size="13" />
            </button>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
