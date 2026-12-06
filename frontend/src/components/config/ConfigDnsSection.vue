<script setup lang="ts">
import { ref } from 'vue'
import {
  AlertTriangle,
  Plus,
  Sliders,
  Server,
  Trash2,
  GitFork,
  BookOpen,
  ArrowUp,
  ArrowDown,
  ShieldCheck
} from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import ConfigErrorBanner from './ConfigErrorBanner.vue'
import type { DnsConfig, ErrorLineInfo } from './types'

const props = defineProps<{
  dns: DnsConfig
  hasError: boolean
  errorLineInfo: ErrorLineInfo | null
  errorMessage?: string
}>()

const emit = defineEmits<{
  (e: 'dirty'): void
  (e: 'locate', line?: number): void
  (e: 'add-upstream'): void
  (e: 'remove-upstream', idx: number): void
  (e: 'add-rule'): void
  (e: 'remove-rule', idx: number): void
  (e: 'move-rule', idx: number, dir: 'up' | 'down'): void
  (e: 'quick-insert', condition: string): void
}>()

const showDnsSyntaxDoc = ref(false)

function ensureResponseRules() {
  if (!props.dns.responseRules) props.dns.responseRules = []
  if (!props.dns.responseFallback) props.dns.responseFallback = 'accept'
}

function addResponseRule(condition = '', target = '') {
  ensureResponseRules()
  const fallbackUpstream = props.dns.fallback || props.dns.upstreams[props.dns.upstreams.length - 1]?.tag || 'googledns'
  props.dns.responseRules!.push({
    condition: condition || '!qname(geosite:cn) && ip(geoip:private)',
    target: target || fallbackUpstream
  })
  emit('dirty')
}

function removeResponseRule(idx: number) {
  props.dns.responseRules?.splice(idx, 1)
  emit('dirty')
}

function moveResponseRule(idx: number, dir: 'up' | 'down') {
  const list = props.dns.responseRules
  if (!list) return
  const targetIdx = dir === 'up' ? idx - 1 : idx + 1
  if (targetIdx < 0 || targetIdx >= list.length) return
  const [item] = list.splice(idx, 1)
  list.splice(targetIdx, 0, item)
  emit('dirty')
}

function applyAntiPollutionPreset() {
  ensureResponseRules()
  const overseas = props.dns.fallback || props.dns.upstreams.find(u => /google|cf|cloudflare|quad|oversea/i.test(u.tag))?.tag || props.dns.upstreams[props.dns.upstreams.length - 1]?.tag || 'googledns'
  props.dns.responseRules = [
    { condition: `upstream(${overseas})`, target: 'accept' },
    { condition: 'ip(geoip:private) && !qname(geosite:cn)', target: overseas },
    { condition: '!qname(geosite:cn) && !ip(geoip:cn)', target: overseas }
  ]
  props.dns.responseFallback = 'accept'
  emit('dirty')
}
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
        <h3 :class="{ 'text-danger': hasError }">
          {{ t('dns.title') }}
          <span v-if="hasError" class="section-error-pill">
            <AlertTriangle :size="13" /> {{ t('config.has_syntax_error') }}
          </span>
        </h3>
        <p>{{ t('dns.subtitle') }}</p>
      </div>
      <button class="btn btn-primary" @click="$emit('add-upstream')">
        <Plus :size="14" /> {{ t('dns.btn_add_upstream') }}
      </button>
    </div>

    <!-- DNS Global Parameters -->
    <div class="dns-panel-box mb-4">
      <h4 class="dns-panel-title">
        <Sliders :size="14" class="text-primary mr-1" />
        {{ t('dns.options_title') }}
      </h4>
      <div class="form-grid-3">
        <div class="form-group">
          <label>{{ t('dns.ipversion_prefer') }}</label>
          <select v-model.number="dns.ipVersionPrefer" @change="$emit('dirty')">
            <option :value="4">{{ t('dns.ipversion_v4') }}</option>
            <option :value="6">{{ t('dns.ipversion_v6') }}</option>
            <option :value="0">{{ t('dns.ipversion_auto') }}</option>
          </select>
        </div>

        <div class="form-group">
          <label>{{ t('dns.fixed_ttl') }}</label>
          <input
            type="number"
            v-model.number="dns.fixedDomainTTL"
            @input="$emit('dirty')"
            :placeholder="t('dns.fixed_ttl_ph')"
            min="0"
          />
        </div>

        <div class="form-group">
          <label>{{ t('dns.bind_addr') }}</label>
          <input
            v-model="dns.bind"
            class="mono"
            @input="$emit('dirty')"
            :placeholder="t('dns.bind_addr_ph')"
          />
          <span class="field-hint">{{ t('dns.bind_addr_desc') }}</span>
        </div>

        <div class="form-group">
          <label>{{ t('dns.fallback_upstream') }}</label>
          <select v-model="dns.fallback" @change="$emit('dirty')">
            <option v-for="u in dns.upstreams" :key="u.tag" :value="u.tag">
              {{ u.tag }} ({{ u.address }})
            </option>
          </select>
          <span class="field-hint">{{ t('dns.fallback_desc') }}</span>
        </div>
      </div>

      <div class="optimistic-cache-row mt-2">
        <label class="checkbox-label" :title="t('dns.optimistic_cache_desc')">
          <input type="checkbox" v-model="dns.optimisticCache" @change="$emit('dirty')" />
          <span class="bold">{{ t('dns.optimistic_cache') }}</span>
        </label>
        <p class="text-xs text-muted mt-1">{{ t('dns.optimistic_cache_desc') }}</p>
      </div>
    </div>

    <!-- Upstream DNS Servers List -->
    <div class="dns-panel-box mb-4">
      <div class="panel-header-row mb-3">
        <h4 class="dns-panel-title">
          <Server :size="14" class="text-info mr-1" />
          {{ t('dns.upstreams_title') }} ({{ dns.upstreams.length }})
        </h4>
        <button class="btn btn-secondary btn-sm" @click="$emit('add-upstream')">
          <Plus :size="13" /> {{ t('dns.btn_add_upstream') }}
        </button>
      </div>

      <div class="table-wrap">
        <table class="dns-table">
          <thead>
            <tr>
              <th style="width: 180px">{{ t('dns.col_upstream_tag') }}</th>
              <th>{{ t('dns.col_upstream_addr') }}</th>
              <th style="width: 100px; text-align: right">{{ t('dns.col_upstream_action') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(u, uIdx) in dns.upstreams" :key="uIdx">
              <td>
                <input v-model="u.tag" class="form-control form-control-sm" placeholder="tag" @input="$emit('dirty')" />
              </td>
              <td>
                <input v-model="u.address" class="form-control form-control-sm mono" placeholder="udp://223.5.5.5:53" @input="$emit('dirty')" />
              </td>
              <td style="text-align: right">
                <button class="btn-icon danger" @click="$emit('remove-upstream', uIdx)" :title="t('common.delete')">
                  <Trash2 :size="13" />
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- DNS Request Routing Rules -->
    <div class="dns-panel-box">
      <div class="panel-header-row mb-3">
        <div>
          <h4 class="dns-panel-title">
            <GitFork :size="14" class="text-primary mr-1" />
            {{ t('dns.req_routing_title') }} ({{ dns.requestRules.length }})
          </h4>
          <p class="text-xs text-muted">{{ t('dns.req_routing_desc') }}</p>
        </div>
        <div class="flex items-center gap-2">
          <button class="btn btn-secondary btn-sm" @click="showDnsSyntaxDoc = !showDnsSyntaxDoc">
            <BookOpen :size="13" />
            <span>{{ showDnsSyntaxDoc ? t('common.collapse') : t('dns.btn_toggle_syntax') }}</span>
          </button>
          <button class="btn btn-primary btn-sm" @click="$emit('add-rule')">
            <Plus :size="13" /> {{ t('dns.btn_add_rule') }}
          </button>
        </div>
      </div>

      <!-- DNS Request Routing Syntax Guide Box -->
      <div v-if="showDnsSyntaxDoc" class="dns-syntax-guide-box mb-4">
        <div class="guide-header">
          <div class="guide-title">
            <BookOpen :size="15" class="text-primary mr-1" />
            <strong>{{ t('dns.syntax_guide_title') }}</strong>
          </div>
          <p class="text-xs text-muted mt-1">{{ t('dns.syntax_guide_desc') }}</p>
        </div>

        <div class="guide-cards-grid mt-3">
          <div class="syntax-card">
            <div class="syntax-card-header">
              <span class="syntax-tag">qname(...)</span>
              <span class="syntax-name">目标域名特征匹配</span>
            </div>
            <p class="syntax-desc">匹配 DNS 待解析域名，支持 GeoSite 规则库、域名后缀、关键字及正则：</p>
            <ul class="syntax-example-list">
              <li><code>qname(geosite:cn)</code> <span>匹配国内主流网站与服务域名</span></li>
              <li><code>qname(geosite:google, geosite:youtube)</code> <span>海外重点服务域名</span></li>
              <li><code>qname(suffix: apple.com)</code> <span>匹配以 apple.com 结尾的所有域名及子域</span></li>
              <li><code>qname(full: example.com)</code> <span>全域名精确匹配 (不含子域)</span></li>
              <li><code>qname(keyword: aliyun)</code> <span>包含特定关键字</span></li>
              <li><code>qname(regex: '^api\.')</code> <span>正则表达式匹配</span></li>
            </ul>
          </div>

          <div class="syntax-card">
            <div class="syntax-card-header">
              <span class="syntax-tag">qtype(...) & inbound(...)</span>
              <span class="syntax-name">解析类型与来源接口</span>
            </div>
            <p class="syntax-desc">匹配 DNS 请求查询的记录类型或发起客户端来源：</p>
            <ul class="syntax-example-list">
              <li><code>qtype(a, aaaa)</code> <span>匹配 IPv4 (A) 或 IPv6 (AAAA) 地址查询</span></li>
              <li><code>qtype(https)</code> <span>匹配 HTTPS SVCB 服务绑定解析记录</span></li>
              <li><code>qtype(txt)</code> <span>匹配 TXT 文本记录查询</span></li>
              <li><code>inbound(lan)</code> <span>仅对局域网入站请求生效</span></li>
            </ul>
          </div>

          <div class="syntax-card">
            <div class="syntax-card-header">
              <span class="syntax-tag">逻辑组合 & 兜底执行</span>
              <span class="syntax-name">按序命中与 Fallback</span>
            </div>
            <p class="syntax-desc">规则判定与执行流程说明：</p>
            <ul class="syntax-example-list">
              <li><code>qname(geosite:cn) && !qtype(https)</code> <span>支持 && 组合与 ! 取反</span></li>
              <li><strong>按序命中：</strong> <span>自上而下匹配，一旦首条规则命中立即交由目标上游解析并终止后续匹配</span></li>
              <li><strong>Fallback 机制：</strong> <span>未命中任何自定义规则时，统一由指定的 Fallback 上游接管</span></li>
            </ul>
          </div>
        </div>

        <div class="quick-insert-bar mt-3">
          <span class="quick-title text-xs text-muted mr-2">常用模板快速填入：</span>
          <button class="quick-chip-btn" @click="$emit('quick-insert', 'qname(geosite:cn)')">
            + 国内域名直连 (geosite:cn)
          </button>
          <button class="quick-chip-btn" @click="$emit('quick-insert', 'qname(geosite:geolocation-!cn)')">
            + 境外域名走海外DNS (geolocation-!cn)
          </button>
          <button class="quick-chip-btn" @click="$emit('quick-insert', 'qname(suffix: apple.com)')">
            + 苹果服务优化 (suffix: apple.com)
          </button>
          <button class="quick-chip-btn" @click="$emit('quick-insert', 'qtype(https)')">
            + 过滤 SVCB (qtype: https)
          </button>
        </div>
      </div>

      <div class="table-wrap">
        <table class="dns-table">
          <thead>
            <tr>
              <th style="width: 50px">#</th>
              <th>{{ t('dns.col_rule_cond') }}</th>
              <th style="width: 220px">{{ t('dns.col_rule_upstream') }}</th>
              <th style="width: 140px; text-align: right">{{ t('routing.col_order') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(dr, drIdx) in dns.requestRules" :key="drIdx">
              <td class="idx-cell">{{ drIdx + 1 }}</td>
              <td>
                <input v-model="dr.condition" class="form-control form-control-sm mono" placeholder="qname(geosite:cn)" @input="$emit('dirty')" />
              </td>
              <td>
                <select v-model="dr.target" class="form-control form-control-sm" @change="$emit('dirty')">
                  <option v-for="u in dns.upstreams" :key="u.tag" :value="u.tag">{{ u.tag }}</option>
                </select>
              </td>
            <td style="text-align: right" class="row-action-cell">
              <button class="btn-icon" :disabled="drIdx === 0" @click="$emit('move-rule', drIdx, 'up')">
                <ArrowUp :size="12" />
              </button>
              <button class="btn-icon" :disabled="drIdx === dns.requestRules.length - 1" @click="$emit('move-rule', drIdx, 'down')">
                <ArrowDown :size="12" />
              </button>
              <button class="btn-icon delete" @click="$emit('remove-rule', drIdx)">
                <Trash2 :size="12" />
              </button>
            </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- DNS Response Anti-Pollution Routing (routing.response) -->
    <div class="dns-panel-box mt-4">
      <div class="panel-header-row mb-3">
        <div>
          <h4 class="dns-panel-title">
            <ShieldCheck :size="14" class="text-ok mr-1" />
            {{ t('dns.resp_routing_title') }} ({{ dns.responseRules?.length || 0 }})
          </h4>
          <p class="text-xs text-muted">{{ t('dns.resp_routing_desc') }}</p>
        </div>
        <div class="flex items-center gap-2 flex-wrap">
          <button class="btn btn-secondary btn-sm" @click="applyAntiPollutionPreset">
            <ShieldCheck :size="13" /> {{ t('dns.resp_preset_btn') }}
          </button>
          <button class="btn btn-primary btn-sm" @click="addResponseRule()">
            <Plus :size="13" /> {{ t('dns.resp_add_rule') }}
          </button>
        </div>
      </div>

      <div v-if="(dns.responseRules?.length || 0) > 0" class="table-wrap mb-3">
        <table class="dns-table">
          <thead>
            <tr>
              <th style="width: 50px">#</th>
              <th>{{ t('dns.col_rule_cond') }}</th>
              <th style="width: 220px">{{ t('dns.resp_col_action') }}</th>
              <th style="width: 140px; text-align: right">{{ t('routing.col_order') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(rr, rrIdx) in dns.responseRules" :key="rrIdx">
              <td class="idx-cell">{{ rrIdx + 1 }}</td>
              <td>
                <input v-model="rr.condition" class="form-control form-control-sm mono" placeholder="ip(geoip:private) && !qname(geosite:cn)" @input="$emit('dirty')" />
              </td>
              <td>
                <select v-model="rr.target" class="form-control form-control-sm" @change="$emit('dirty')">
                  <option value="accept">accept ({{ t('dns.resp_accept') }})</option>
                  <option value="reject">reject ({{ t('dns.resp_reject') }})</option>
                  <option v-for="u in dns.upstreams" :key="u.tag" :value="u.tag">{{ u.tag }} ({{ t('dns.resp_requery') }})</option>
                </select>
              </td>
              <td style="text-align: right" class="row-action-cell">
                <button class="btn-icon" :disabled="rrIdx === 0" @click="moveResponseRule(rrIdx, 'up')">
                  <ArrowUp :size="12" />
                </button>
                <button class="btn-icon" :disabled="rrIdx === (dns.responseRules?.length || 1) - 1" @click="moveResponseRule(rrIdx, 'down')">
                  <ArrowDown :size="12" />
                </button>
                <button class="btn-icon delete" @click="removeResponseRule(rrIdx)">
                  <Trash2 :size="12" />
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div class="form-group" style="max-width: 320px;">
        <label>{{ t('dns.resp_fallback') }}</label>
        <select v-model="dns.responseFallback" @change="$emit('dirty')">
          <option value="">{{ t('dns.resp_disabled') }}</option>
          <option value="accept">accept ({{ t('dns.resp_accept') }})</option>
          <option value="reject">reject ({{ t('dns.resp_reject') }})</option>
          <option v-for="u in dns.upstreams" :key="u.tag" :value="u.tag">{{ u.tag }}</option>
        </select>
      </div>
    </div>
  </div>
</template>
