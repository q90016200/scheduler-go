import { onBeforeUnmount, watch } from 'vue'

// source 停止變動 ms 毫秒後才呼叫 fn；元件卸載時取消還沒跑的那次
export function useDebounced<T>(source: () => T, fn: (v: T) => unknown, ms: number) {
  let timer: ReturnType<typeof setTimeout> | undefined
  watch(source, (v) => {
    clearTimeout(timer)
    timer = setTimeout(() => fn(v), ms)
  })
  onBeforeUnmount(() => clearTimeout(timer))
}
