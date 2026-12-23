import { onBeforeUnmount, ref, watch } from 'vue'

const STORAGE_KEY = 'auto-refresh-enabled'

export const autoRefreshEnabled = ref(localStorage.getItem(STORAGE_KEY) !== 'false')

watch(autoRefreshEnabled, (enabled) => {
  localStorage.setItem(STORAGE_KEY, String(enabled))
})

// 靜默刷新：呼叫傳入的 loadFn，不動呼叫端自己的 loading ref，避免自動刷新時整頁閃爍
export function useAutoRefresh(loadFn: () => unknown, intervalMs: number) {
  let timer: ReturnType<typeof setInterval> | undefined

  // 分頁在背景時不刷新，切回來時立刻補一次
  function start() {
    clearInterval(timer)
    if (autoRefreshEnabled.value) timer = setInterval(() => document.hidden || loadFn(), intervalMs)
  }

  function onVisibilityChange() {
    if (!document.hidden && autoRefreshEnabled.value) loadFn()
  }

  start()
  watch(autoRefreshEnabled, start)
  document.addEventListener('visibilitychange', onVisibilityChange)
  onBeforeUnmount(() => {
    clearInterval(timer)
    document.removeEventListener('visibilitychange', onVisibilityChange)
  })
}
