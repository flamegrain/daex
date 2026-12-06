<script setup lang="ts">
import { Search, RefreshCw, CheckCircle2 } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import type { ConnectionAuditEvent } from '../../types/api'

defineProps<{
  events: ConnectionAuditEvent[]
  loading: boolean
  search: string
  quickRuleMsg: string
  quickRuleBusy: string
}>()

defineEmits<{
  (e: 'update:search', val: string): void
  (e: 'refresh'): void
  (e: 'quick-rule', target: string, action: 'direct' | 'proxy' | 'block'): void
}>()
</script>

<template>
  <section class="connections-audit-panel">
    <div class="audit-toolbar">
      <div class="search-box" style="flex: 1; max-width: 420px;">
        <Search :size="14" class="search-icon text-muted" />
        <input
          :value="search"
          type="text"
          :placeholder="t('logs.conn_search_ph')"
          class="search-input"
          @input="$emit('update:search', ($event.target as HTMLInputElement).value)"
        />
      </div>
      <button class="btn btn-secondary btn-sm" :disabled="loading" @click="$emit('refresh')">
        <RefreshCw :size="13" :class="{ spin: loading }" />
        <span>{{ t('logs.conn_refresh') }}</span>
      </button>
    </div>

    <div v-if="quickRuleMsg" class="audit-toast">
      <CheckCircle2 :size="15" />
      <span>{{ quickRuleMsg }}</span>
    </div>

    <div v-if="events.length === 0" class="audit-empty-state">
      {{ loading ? t('logs.conn_loading') : t('logs.conn_empty') }}
    </div>
    <div v-else class="audit-table-wrap">
      <table class="audit-table">
        <thead>
          <tr>
            <th style="width: 110px;">{{ t('logs.conn_col_time') }}</th>
            <th style="width: 130px;">{{ t('logs.conn_col_src') }}</th>
            <th>{{ t('logs.conn_col_dst') }}</th>
            <th style="width: 80px;">{{ t('logs.conn_col_proto') }}</th>
            <th style="width: 110px;">{{ t('logs.conn_col_outbound') }}</th>
            <th style="width: 210px; text-align: right;">{{ t('logs.conn_col_quick') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(ev, idx) in events" :key="idx">
            <td class="mono text-muted">{{ ev.timestamp || '-' }}</td>
            <td class="mono">{{ ev.srcIp || '-' }}</td>
            <td class="mono audit-target" :title="ev.raw">{{ ev.domain || ev.destination || '-' }}</td>
            <td class="mono">{{ ev.network || '-' }}</td>
            <td>
              <span class="audit-out-badge" :class="ev.outbound">{{ ev.outbound || 'unknown' }}</span>
            </td>
            <td style="text-align: right;">
              <div class="quick-rule-btns">
                <button
                  class="qr-btn direct"
                  :disabled="!!quickRuleBusy || !(ev.domain || ev.destination)"
                  @click="$emit('quick-rule', ev.domain || ev.destination || '', 'direct')"
                >{{ t('logs.quick_direct') }}</button>
                <button
                  class="qr-btn proxy"
                  :disabled="!!quickRuleBusy || !(ev.domain || ev.destination)"
                  @click="$emit('quick-rule', ev.domain || ev.destination || '', 'proxy')"
                >{{ t('logs.quick_proxy') }}</button>
                <button
                  class="qr-btn block"
                  :disabled="!!quickRuleBusy || !(ev.domain || ev.destination)"
                  @click="$emit('quick-rule', ev.domain || ev.destination || '', 'block')"
                >{{ t('logs.quick_block') }}</button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<style scoped>
.connections-audit-panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  padding: 16px;
  overflow: hidden;
  gap: 12px;
}
.audit-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.search-box {
  position: relative;
  display: flex;
  align-items: center;
  background: var(--bg-inset);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  height: var(--ctrl-h);
}
.search-icon {
  position: absolute;
  left: 10px;
  pointer-events: none;
}
.search-input {
  width: 100%;
  height: 100%;
  background: transparent;
  border: none;
  color: var(--text-1);
  padding: 0 10px 0 30px;
  font-size: var(--fs-sm);
  outline: none;
}
.audit-toast {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  border-radius: 8px;
  background: var(--ok-soft);
  border: 1px solid color-mix(in srgb, var(--ok) 35%, transparent);
  color: var(--ok);
  font-size: var(--fs-md);
}
.audit-table-wrap {
  flex: 1;
  overflow: auto;
  border: 1px solid var(--border-color);
  border-radius: 10px;
  background: var(--bg-card);
}
.audit-table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--fs-sm);
}
.audit-table th,
.audit-table td {
  padding: 6px 12px;
  height: var(--row-h);
  border-bottom: 1px solid var(--border);
  text-align: left;
  vertical-align: middle;
}
.audit-table th {
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
  color: var(--text-3);
  white-space: nowrap;
}
.audit-target {
  color: var(--text-1);
  font-weight: var(--fw-medium);
  font-family: var(--font-mono);
  font-size: var(--fs-sm);
  word-break: break-word;
  overflow-wrap: anywhere;
}
.audit-out-badge {
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 6px;
  border-radius: var(--radius-sm);
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
  background: var(--accent-soft);
  color: var(--accent);
  white-space: nowrap;
}
.audit-out-badge.direct,
.audit-out-badge.must_direct {
  background: var(--ok-soft);
  color: var(--ok);
}
.audit-out-badge.block {
  background: var(--err-soft);
  color: var(--err);
}
.quick-rule-btns {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  white-space: nowrap;
}
.qr-btn {
  height: var(--ctrl-h-sm);
  padding: 0 8px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  background: transparent;
  font-size: var(--fs-xs);
  font-weight: var(--fw-medium);
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
}
.qr-btn.direct {
  color: var(--ok);
  border-color: color-mix(in srgb, var(--ok) 40%, transparent);
}
.qr-btn.proxy {
  color: var(--accent);
  border-color: color-mix(in srgb, var(--accent) 40%, transparent);
}
.qr-btn.block {
  color: var(--err);
  border-color: color-mix(in srgb, var(--err) 40%, transparent);
}
.audit-empty-state {
  padding: 40px 18px;
  text-align: center;
  color: var(--text-muted);
  font-size: var(--fs-sm);
  line-height: 1.6;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
}
</style>
