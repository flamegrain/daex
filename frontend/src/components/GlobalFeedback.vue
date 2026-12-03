<script setup lang="ts">
import { onMounted, onUnmounted } from 'vue'
import { CheckCircle2, AlertCircle, AlertTriangle, Info, X } from 'lucide-vue-next'
import { toasts, removeToast, confirmState, resolveConfirm } from '../composables/useToast'

function onGlobalKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && confirmState.value.visible) {
    resolveConfirm(false)
  }
}

onMounted(() => window.addEventListener('keydown', onGlobalKeydown))
onUnmounted(() => window.removeEventListener('keydown', onGlobalKeydown))
</script>

<template>
  <!-- Floating Non-Blocking Toast Stack -->
  <div class="global-toast-stack" aria-live="polite">
    <TransitionGroup name="toast-fade">
      <div
        v-for="item in toasts"
        :key="item.id"
        class="global-toast-item"
        :class="item.type"
      >
        <CheckCircle2 v-if="item.type === 'success'" :size="16" class="toast-icon" />
        <AlertCircle v-else-if="item.type === 'error'" :size="16" class="toast-icon" />
        <AlertTriangle v-else-if="item.type === 'warn'" :size="16" class="toast-icon" />
        <Info v-else :size="16" class="toast-icon" />
        <span class="toast-text">{{ item.message }}</span>
        <button class="toast-close" @click="removeToast(item.id)">
          <X :size="14" />
        </button>
      </div>
    </TransitionGroup>
  </div>

  <!-- Unified Non-Blocking Confirm Dialog -->
  <div v-if="confirmState.visible" class="global-confirm-backdrop" @click.self="resolveConfirm(false)">
    <div class="global-confirm-card">
      <div class="confirm-head">
        <AlertTriangle :size="18" class="confirm-icon" />
        <h3>{{ confirmState.title }}</h3>
      </div>
      <p class="confirm-body">{{ confirmState.message }}</p>
      <div class="confirm-actions">
        <button class="confirm-btn secondary" @click="resolveConfirm(false)">{{ confirmState.cancelText }}</button>
        <button class="confirm-btn primary" @click="resolveConfirm(true)">{{ confirmState.confirmText }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.global-toast-stack {
  position: fixed;
  top: 18px;
  right: 18px;
  z-index: 9999;
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-width: 380px;
  pointer-events: none;
}
.global-toast-item {
  pointer-events: auto;
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 11px 14px;
  border-radius: 10px;
  font-size: 13px;
  line-height: 1.45;
  background: var(--bg-card, #0f172a);
  color: var(--text-main, #f8fafc);
  border: 1px solid var(--border-color, #1e293b);
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.38);
  white-space: pre-line;
}
.global-toast-item.success {
  border-color: rgba(16, 185, 129, 0.45);
}
.global-toast-item.success .toast-icon {
  color: #34d399;
}
.global-toast-item.error {
  border-color: rgba(239, 68, 68, 0.5);
}
.global-toast-item.error .toast-icon {
  color: #f87171;
}
.global-toast-item.warn {
  border-color: rgba(245, 158, 11, 0.5);
}
.global-toast-item.warn .toast-icon {
  color: #fbbf24;
}
.global-toast-item.info {
  border-color: rgba(56, 189, 248, 0.45);
}
.global-toast-item.info .toast-icon {
  color: #38bdf8;
}
.toast-icon {
  flex-shrink: 0;
  margin-top: 2px;
}
.toast-text {
  flex: 1;
  word-break: break-word;
}
.toast-close {
  background: transparent;
  border: none;
  color: var(--text-muted, #94a3b8);
  cursor: pointer;
  padding: 2px;
  display: inline-flex;
}
.toast-fade-enter-active,
.toast-fade-leave-active {
  transition: all 0.2s ease;
}
.toast-fade-enter-from,
.toast-fade-leave-to {
  opacity: 0;
  transform: translateX(18px);
}

.global-confirm-backdrop {
  position: fixed;
  inset: 0;
  z-index: 9998;
  background: rgba(2, 6, 23, 0.68);
  backdrop-filter: blur(4px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}
.global-confirm-card {
  width: 100%;
  max-width: 420px;
  background: var(--bg-card, #0f172a);
  border: 1px solid var(--border-color, #1e293b);
  border-radius: 14px;
  padding: 20px;
  box-shadow: 0 24px 64px rgba(0, 0, 0, 0.48);
}
.confirm-head {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 10px;
}
.confirm-head h3 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--text-main, #f8fafc);
}
.confirm-icon {
  color: #fbbf24;
}
.confirm-body {
  margin: 0 0 18px;
  font-size: 13.5px;
  line-height: 1.55;
  color: var(--text-muted, #cbd5e1);
  white-space: pre-line;
}
.confirm-actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
}
.confirm-btn {
  padding: 7px 15px;
  border-radius: 8px;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
  border: 1px solid transparent;
}
.confirm-btn.secondary {
  background: transparent;
  border-color: var(--border-color, #334155);
  color: var(--text-main, #e2e8f0);
}
.confirm-btn.primary {
  background: linear-gradient(135deg, #0ea5e9, #2563eb);
  color: #fff;
}
</style>
