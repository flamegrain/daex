<script setup lang="ts">
import { RefreshCw, Rss, Settings2, ShieldCheck } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import type {
  SubscriptionOverviewItem,
  SubscriptionMetaItem,
  SubFetchSettings
} from '../../types/api'

defineProps<{
  subscriptions: SubscriptionOverviewItem[]
  subMetas: Record<string, SubscriptionMetaItem>
  refreshingSub: string | null
  refreshingAllSubs: boolean
  subFetchSettings: SubFetchSettings
  savingSubSettings: boolean
  safeRefreshingSubs: boolean
}>()

defineEmits<{
  (e: 'refresh-sub', tag: string): void
  (e: 'save-settings'): void
  (e: 'safe-refresh'): void
}>()

function formatTrafficGB(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 GB'
  return (bytes / (1024 * 1024 * 1024)).toFixed(2) + ' GB'
}

function getSubUsagePercent(meta: SubscriptionMetaItem): number {
  const total = meta.totalBytes || meta.total || 0
  if (!total) return 0
  const used = (meta.uploadBytes || meta.upload || 0) + (meta.downloadBytes || meta.download || 0)
  return Math.min(100, Math.round((used / total) * 100))
}

function formatExpireDate(unix?: number): string {
  if (!unix || unix <= 0) return t('nodes.subs_expire_unknown')
  const d = new Date(unix * 1000)
  return d.toLocaleDateString()
}
</script>

<template>
  <section class="subs-container">
    <div class="groups-action-banner" style="margin-bottom: 16px;">
      <div class="banner-text">
        <h4 class="m-0 text-main">{{ t('nodes.subs_header', { count: subscriptions.length }) }}</h4>
        <span class="subtext">{{ t('nodes.subs_subtext') }}</span>
      </div>
      <button
        class="action-btn primary"
        :disabled="refreshingAllSubs || subscriptions.length === 0"
        @click="$emit('refresh-sub', '')"
      >
        <RefreshCw :size="13" :class="{ spin: refreshingAllSubs }" />
        <span>{{ refreshingAllSubs ? t('nodes.subs_refreshing_all') : t('nodes.subs_refresh_all') }}</span>
      </button>
    </div>

    <!-- Subscription Fetch Policy & Safe Auto-Refresh Card -->
    <div class="sub-policy-card">
      <div class="sub-policy-head">
        <div class="sub-policy-title">
          <Settings2 :size="15" />
          <h4>{{ t('nodes.sub_policy_title') }}</h4>
        </div>
        <div class="sub-policy-actions">
          <button
            class="ui-btn sm"
            :disabled="safeRefreshingSubs || subscriptions.length === 0"
            @click="$emit('safe-refresh')"
          >
            <ShieldCheck :size="13" :class="{ spin: safeRefreshingSubs }" />
            <span>{{ safeRefreshingSubs ? t('nodes.sub_safe_refreshing') : t('nodes.sub_safe_refresh_btn') }}</span>
          </button>
          <button
            class="ui-btn primary sm"
            :disabled="savingSubSettings"
            @click="$emit('save-settings')"
          >
            <span>{{ savingSubSettings ? t('common.saving') : t('common.save') }}</span>
          </button>
        </div>
      </div>

      <div class="sub-policy-grid">
        <div class="ui-field">
          <label>{{ t('nodes.sub_fetch_mode') }}</label>
          <select v-model="subFetchSettings.fetchMode" class="ui-select">
            <option value="auto">{{ t('nodes.sub_fetch_auto') }}</option>
            <option value="direct">{{ t('nodes.sub_fetch_direct') }}</option>
            <option value="proxy">{{ t('nodes.sub_fetch_proxy') }}</option>
          </select>
        </div>

        <div class="ui-field" v-if="subFetchSettings.fetchMode === 'proxy'">
          <label>{{ t('nodes.sub_proxy_url') }}</label>
          <input
            v-model="subFetchSettings.proxyUrl"
            class="ui-input mono"
            placeholder="http://127.0.0.1:7890"
          />
        </div>

        <div class="ui-field">
          <label>{{ t('nodes.sub_ua_label') }}</label>
          <div class="ua-input-row">
            <input v-model="subFetchSettings.userAgent" class="ui-input mono" />
            <button type="button" class="ua-chip" @click="subFetchSettings.userAgent = 'clash.meta'">Clash</button>
            <button type="button" class="ua-chip" @click="subFetchSettings.userAgent = 'v2rayN/6.40'">v2rayN</button>
          </div>
        </div>

        <div class="ui-field">
          <label>{{ t('nodes.sub_auto_refresh') }}</label>
          <div class="auto-refresh-row">
            <label class="toggle-inline">
              <input type="checkbox" v-model="subFetchSettings.autoRefreshEnabled" />
              <span>{{ subFetchSettings.autoRefreshEnabled ? t('common.enabled') : t('common.disabled') }}</span>
            </label>
            <select
              v-model.number="subFetchSettings.refreshIntervalHours"
              class="ui-select interval-sel"
              :disabled="!subFetchSettings.autoRefreshEnabled"
            >
              <option :value="6">{{ t('nodes.sub_every_hours', { h: 6 }) }}</option>
              <option :value="12">{{ t('nodes.sub_every_hours', { h: 12 }) }}</option>
              <option :value="24">{{ t('nodes.sub_every_hours', { h: 24 }) }}</option>
              <option :value="48">{{ t('nodes.sub_every_hours', { h: 48 }) }}</option>
              <option :value="168">{{ t('nodes.sub_every_hours', { h: 168 }) }}</option>
            </select>
          </div>
        </div>
      </div>

      <div v-if="subFetchSettings.lastAutoRefreshAt || subFetchSettings.lastAutoRefreshError" class="sub-policy-status">
        <span class="t-caption">
          {{ t('nodes.sub_last_auto_run') }}:
          <strong class="mono">{{ subFetchSettings.lastAutoRefreshAt || '-' }}</strong>
          · {{ subFetchSettings.lastAutoRefreshStatus || '-' }}
        </span>
        <span v-if="subFetchSettings.lastAutoRefreshError" class="t-err t-small">
          {{ subFetchSettings.lastAutoRefreshError }}
        </span>
      </div>
    </div>

    <div class="subs-grid">
      <div v-for="sub in subscriptions" :key="sub.tag" class="sub-card">
        <div class="sub-header">
          <div class="sub-tag-box">
            <Rss :size="18" class="sub-icon" />
            <h3 class="sub-tag">{{ sub.tag }}</h3>
          </div>
          <span class="sub-status-pill">
            {{ t('nodes.sub.imported') }} {{ subMetas[sub.tag]?.nodeCount || sub.nodeCount }}
          </span>
        </div>

        <div class="sub-url-box mono" :title="sub.url">
          {{ sub.url }}
        </div>

        <div v-if="subMetas[sub.tag]" class="sub-meta-box">
          <div v-if="subMetas[sub.tag].error || subMetas[sub.tag].lastSyncErr" class="sub-meta-err">
            ⚠️ {{ subMetas[sub.tag].error || subMetas[sub.tag].lastSyncErr }}
          </div>
          <template v-else>
            <div v-if="(subMetas[sub.tag].totalBytes || subMetas[sub.tag].total || 0) > 0" class="sub-usage-wrap">
              <div class="sub-usage-row">
                <span>
                  {{
                    t('nodes.subs_used', {
                      used: formatTrafficGB(
                        (subMetas[sub.tag].uploadBytes || subMetas[sub.tag].upload || 0) +
                          (subMetas[sub.tag].downloadBytes || subMetas[sub.tag].download || 0)
                      ),
                      total: formatTrafficGB(subMetas[sub.tag].totalBytes || subMetas[sub.tag].total || 0)
                    })
                  }}
                </span>
                <strong>{{ getSubUsagePercent(subMetas[sub.tag]) }}%</strong>
              </div>
              <div class="sub-progress-bg">
                <div
                  class="sub-progress-fill"
                  :style="{ width: getSubUsagePercent(subMetas[sub.tag]) + '%' }"
                  :class="{ warn: getSubUsagePercent(subMetas[sub.tag]) >= 85 }"
                ></div>
              </div>
            </div>
            <div class="sub-meta-footer">
              <span>{{ t('nodes.subs_expire', { date: formatExpireDate(subMetas[sub.tag].expireUnix || subMetas[sub.tag].expire) }) }}</span>
              <span>{{ t('nodes.subs_updated', { time: subMetas[sub.tag].lastUpdated || subMetas[sub.tag].lastSyncAt || '-' }) }}</span>
            </div>
          </template>
        </div>

        <div class="sub-actions" style="display: flex; justify-content: space-between; align-items: center;">
          <span class="sub-hint">{{ t('nodes.sub.ready_hint') }}</span>
          <button
            class="ui-btn sm"
            :disabled="refreshingSub === sub.tag"
            @click="$emit('refresh-sub', sub.tag)"
          >
            <RefreshCw :size="12" :class="{ spin: refreshingSub === sub.tag }" />
            <span>{{ refreshingSub === sub.tag ? t('nodes.subs_refreshing') : t('nodes.subs_refresh_single') }}</span>
          </button>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.groups-action-banner {
  display: flex;
  justify-content: space-between;
  align-items: center;
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  padding: 12px 16px;
  flex-wrap: wrap;
  gap: 10px;
}
.banner-text { display: flex; flex-direction: column; gap: 2px; }
.subtext { font-size: var(--fs-xs); color: var(--text-3); }
.action-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: var(--ctrl-h);
  padding: 0 12px;
  border-radius: var(--radius-md);
  font-size: var(--fs-sm);
  font-weight: var(--fw-medium);
  cursor: pointer;
  border: 1px solid var(--border);
  background: var(--bg-panel);
  color: var(--text-1);
}
.action-btn.primary {
  background: var(--accent);
  border-color: var(--accent);
  color: var(--text-on-accent);
}
.action-btn:disabled { opacity: 0.5; cursor: not-allowed; }
.sub-policy-card {
  background: var(--bg-surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  padding: 14px 16px;
  margin-bottom: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.sub-policy-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
}
.sub-policy-title {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--text-1);
}
.sub-policy-title h4 {
  margin: 0;
  font-size: var(--fs-md);
  font-weight: var(--fw-semibold);
}
.sub-policy-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.sub-policy-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 12px;
}
.ua-input-row,
.auto-refresh-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.ua-chip {
  height: var(--ctrl-h-sm);
  padding: 0 8px;
  border-radius: var(--r-sm);
  border: 1px solid var(--border);
  background: var(--bg-inset);
  color: var(--text-2);
  font-size: var(--fs-xs);
  cursor: pointer;
  white-space: nowrap;
}
.ua-chip:hover {
  border-color: var(--accent);
  color: var(--accent);
}
.toggle-inline {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: var(--fs-sm);
  color: var(--text-1);
  white-space: nowrap;
  cursor: pointer;
}
.interval-sel {
  flex: 1;
  min-width: 110px;
}
.sub-policy-status {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-top: 8px;
  border-top: 1px solid var(--border);
}
.subs-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(360px, 1fr));
  gap: var(--sp-4);
}
@media (max-width: 480px) {
  .subs-grid {
    grid-template-columns: 1fr;
  }
}
.sub-card {
  background: var(--bg-panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.sub-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.sub-tag-box {
  display: flex;
  align-items: center;
  gap: 8px;
}
.sub-icon { color: var(--accent); }
.sub-tag {
  margin: 0;
  font-size: var(--fs-md);
  font-weight: var(--fw-semibold);
}
.sub-status-pill {
  font-size: var(--fs-xs);
  padding: 2px 8px;
  border-radius: var(--radius-sm);
  background: var(--ok-soft);
  color: var(--ok);
}
.sub-url-box {
  font-size: var(--fs-xs);
  color: var(--text-2);
  background: var(--bg-inset);
  padding: 8px 10px;
  border-radius: var(--radius-md);
  border: 1px solid var(--border);
  word-break: break-all;
}
.sub-meta-box {
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: var(--fs-xs);
  color: var(--text-2);
}
.sub-meta-err { color: var(--err); }
.sub-usage-row {
  display: flex;
  justify-content: space-between;
  margin-bottom: 4px;
}
.sub-progress-bg {
  height: 6px;
  border-radius: 999px;
  background: var(--bg-inset);
  overflow: hidden;
}
.sub-progress-fill {
  height: 100%;
  background: var(--accent);
}
.sub-progress-fill.warn { background: var(--warn); }
.sub-meta-footer {
  display: flex;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 4px;
  color: var(--text-3);
}
.sub-hint {
  font-size: var(--fs-xs);
  color: var(--text-3);
}
</style>
