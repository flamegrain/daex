<script setup lang="ts">
import { AlertTriangle, HelpCircle } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import ConfigErrorBanner from './ConfigErrorBanner.vue'
import type { ErrorLineInfo } from './types'

defineProps<{
  globals: Record<string, string>
  hasError: boolean
  errorLineInfo: ErrorLineInfo | null
  errorMessage?: string
}>()

defineEmits<{
  (e: 'dirty'): void
  (e: 'locate', line?: number): void
}>()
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
          {{ t('config.section.global') }}
          <span v-if="hasError" class="section-error-pill">
            <AlertTriangle :size="13" /> {{ t('config.has_syntax_error') }}
          </span>
        </h3>
        <p>{{ t('config.global_desc') }}</p>
      </div>
    </div>

    <div class="form-grid">
      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_tproxy_port') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.tproxy_port')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <input v-model="globals['tproxy_port']" @input="$emit('dirty')" :placeholder="t('config.field.global_tproxy_port_ph')" />
        <span class="field-help-text">{{ t('config.help.tproxy_port') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_tproxy_port_protect') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.tproxy_port_protect')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <select v-model="globals['tproxy_port_protect']" @change="$emit('dirty')">
          <option value="true">true (推荐开启/防环路)</option>
          <option value="false">false</option>
        </select>
        <span class="field-help-text">{{ t('config.help.tproxy_port_protect') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_lan_iface') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.lan_interface')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <input v-model="globals['lan_interface']" @input="$emit('dirty')" :placeholder="t('config.field.global_lan_iface_ph')" />
        <span class="field-help-text">{{ t('config.help.lan_interface') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_wan_iface') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.wan_interface')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <input v-model="globals['wan_interface']" @input="$emit('dirty')" :placeholder="t('config.field.global_wan_iface_ph')" />
        <span class="field-help-text">{{ t('config.help.wan_interface') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_auto_config_kernel') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.auto_config_kernel')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <select v-model="globals['auto_config_kernel_parameter']" @change="$emit('dirty')">
          <option value="true">true (自动配置内核参数/推荐)</option>
          <option value="false">false</option>
        </select>
        <span class="field-help-text">{{ t('config.help.auto_config_kernel') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_dial_mode') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.dial_mode')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <select v-model="globals['dial_mode']" @change="$emit('dirty')">
          <option value="domain">domain (保留域名优先/推荐)</option>
          <option value="ip">ip (直连IP)</option>
          <option value="domain+">domain+ (双栈退避)</option>
          <option value="domain++">domain++ (严格域名)</option>
        </select>
        <span class="field-help-text">{{ t('config.help.dial_mode') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_tcp_check_url') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.tcp_check_url')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <input v-model="globals['tcp_check_url']" @input="$emit('dirty')" :placeholder="t('config.field.global_tcp_check_url_ph')" />
        <span class="field-help-text">{{ t('config.help.tcp_check_url') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_tcp_check_http_method') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.tcp_check_http_method')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <select v-model="globals['tcp_check_http_method']" @change="$emit('dirty')">
          <option value="HEAD">HEAD (极速低流量/推荐)</option>
          <option value="GET">GET</option>
        </select>
        <span class="field-help-text">{{ t('config.help.tcp_check_http_method') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_check_interval') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.check_interval')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <input v-model="globals['check_interval']" @input="$emit('dirty')" placeholder="30s" />
        <span class="field-help-text">{{ t('config.help.check_interval') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_check_tolerance') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.check_tolerance')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <input v-model="globals['check_tolerance']" @input="$emit('dirty')" placeholder="50ms" />
        <span class="field-help-text">{{ t('config.help.check_tolerance') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_sniffing_timeout') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.sniffing_timeout')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <input v-model="globals['sniffing_timeout']" @input="$emit('dirty')" placeholder="100ms" />
        <span class="field-help-text">{{ t('config.help.sniffing_timeout') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_tls_implementation') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.tls_implementation')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <select v-model="globals['tls_implementation']" @change="$emit('dirty')">
          <option value="tls">tls (标准 Go 协议栈)</option>
          <option value="utls">utls (指纹伪装增强)</option>
        </select>
        <span class="field-help-text">{{ t('config.help.tls_implementation') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_utls') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.utls')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <input v-model="globals['utls']" @input="$emit('dirty')" placeholder="chrome" />
        <span class="field-help-text">{{ t('config.help.utls') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_allow_insecure') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.allow_insecure')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <select v-model="globals['allow_insecure']" @change="$emit('dirty')">
          <option value="false">false (生产推荐关闭)</option>
          <option value="true">true</option>
        </select>
        <span class="field-help-text">{{ t('config.help.allow_insecure') }}</span>
      </div>

      <div class="form-group">
        <label class="form-label-with-help">
          <span>{{ t('config.field.global_log_level') }}</span>
          <span class="help-tooltip-trigger" :title="t('config.help.log_level')">
            <HelpCircle :size="13" class="help-icon" />
          </span>
        </label>
        <select v-model="globals['log_level']" @change="$emit('dirty')">
          <option value="trace">trace</option>
          <option value="debug">debug</option>
          <option value="info">info (默认)</option>
          <option value="warn">warn</option>
          <option value="error">error</option>
        </select>
        <span class="field-help-text">{{ t('config.help.log_level') }}</span>
      </div>
    </div>
  </div>
</template>
