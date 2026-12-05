<script setup lang="ts">
import { AlertTriangle, Code } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import type { ErrorLineInfo } from './types'

defineProps<{
  show: boolean
  errorLineInfo: ErrorLineInfo | null
  message?: string
}>()

defineEmits<{
  (e: 'locate', line?: number): void
}>()
</script>

<template>
  <div v-if="show" class="module-syntax-error-banner mb-4">
    <div class="banner-icon-col">
      <AlertTriangle :size="20" class="text-danger flex-shrink-0" />
    </div>
    <div class="banner-body">
      <div class="banner-title text-danger">
        <strong>{{ t('config.module_error_title') }}</strong>
        <span v-if="errorLineInfo?.line" class="error-line-badge">{{ t('config.error_line_badge', { line: errorLineInfo.line }) }}</span>
      </div>
      <div class="banner-msg mono">{{ message || errorLineInfo?.message }}</div>
    </div>
    <button class="btn btn-sm btn-outline-danger btn-jump-code" @click="$emit('locate', errorLineInfo?.line)">
      <Code :size="13" />
      <span>{{ t('config.btn_locate_in_code') }}</span>
    </button>
  </div>
</template>
