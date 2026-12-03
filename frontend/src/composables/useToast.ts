import { ref } from 'vue'
import { t } from './useSettings'

export type ToastType = 'success' | 'error' | 'warn' | 'info'

export interface ToastItem {
  id: number
  type: ToastType
  message: string
}

export interface ConfirmState {
  visible: boolean
  title: string
  message: string
  confirmText: string
  cancelText: string
}

let nextId = 1
export const toasts = ref<ToastItem[]>([])

export function removeToast(id: number) {
  toasts.value = toasts.value.filter(t => t.id !== id)
}

export function pushToast(type: ToastType, message: string, durationMs = 4200) {
  const text = String(message || '').trim()
  if (!text) return
  const id = nextId++
  toasts.value.push({ id, type, message: text })
  if (toasts.value.length > 5) {
    toasts.value.shift()
  }
  if (durationMs > 0) {
    setTimeout(() => removeToast(id), durationMs)
  }
}

export const toast = {
  success: (msg: string, ms?: number) => pushToast('success', msg, ms),
  error: (msg: string, ms?: number) => pushToast('error', msg, ms ?? 5500),
  warn: (msg: string, ms?: number) => pushToast('warn', msg, ms),
  info: (msg: string, ms?: number) => pushToast('info', msg, ms)
}

export const confirmState = ref<ConfirmState>({
  visible: false,
  title: '',
  message: '',
  confirmText: '',
  cancelText: ''
})

let confirmResolver: ((ok: boolean) => void) | null = null

export function askConfirm(message: string, title?: string): Promise<boolean> {
  if (confirmResolver) {
    confirmResolver(false)
    confirmResolver = null
  }
  confirmState.value = {
    visible: true,
    title: title || t('common.confirm_action'),
    message,
    confirmText: t('common.confirm'),
    cancelText: t('common.cancel')
  }
  return new Promise<boolean>((resolve) => {
    confirmResolver = resolve
  })
}

export function resolveConfirm(ok: boolean) {
  confirmState.value.visible = false
  if (confirmResolver) {
    const fn = confirmResolver
    confirmResolver = null
    fn(ok)
  }
}
