import { onMounted, onUnmounted } from 'vue'

export interface VisibilityPollingOptions {
  intervalMs: number
  immediate?: boolean
  shouldRun?: () => boolean
}

/**
 * Runs a periodic async task only while the browser tab is visible.
 * Automatically aborts any in-flight request via AbortController when a new tick starts,
 * when the tab is hidden, or when the component unmounts, and refreshes immediately on tab return.
 */
export function useVisibilityPolling(
  task: (signal: AbortSignal) => Promise<void> | void,
  options: VisibilityPollingOptions
) {
  let timer: ReturnType<typeof setInterval> | null = null
  let controller: AbortController | null = null

  function abortCurrent() {
    if (controller) {
      controller.abort()
      controller = null
    }
  }

  async function runOnce() {
    if (typeof document !== 'undefined' && document.visibilityState === 'hidden') {
      return
    }
    if (options.shouldRun && !options.shouldRun()) {
      return
    }
    abortCurrent()
    controller = new AbortController()
    try {
      await task(controller.signal)
    } catch (err: any) {
      if (err?.name !== 'AbortError') {
        console.error('Polling task error:', err)
      }
    }
  }

  function startTimer() {
    stopTimer()
    timer = setInterval(() => {
      void runOnce()
    }, options.intervalMs)
  }

  function stopTimer() {
    if (timer) {
      clearInterval(timer)
      timer = null
    }
  }

  function handleVisibilityChange() {
    if (document.visibilityState === 'hidden') {
      stopTimer()
      abortCurrent()
    } else {
      void runOnce()
      startTimer()
    }
  }

  onMounted(() => {
    if (options.immediate !== false) {
      void runOnce()
    }
    startTimer()
    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', handleVisibilityChange)
    }
  })

  onUnmounted(() => {
    stopTimer()
    abortCurrent()
    if (typeof document !== 'undefined') {
      document.removeEventListener('visibilitychange', handleVisibilityChange)
    }
  })

  return {
    trigger: runOnce,
    stop: () => {
      stopTimer()
      abortCurrent()
    }
  }
}
