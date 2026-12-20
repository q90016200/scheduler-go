import { computed, ref, watch } from 'vue'

type Theme = 'light' | 'dark'
const KEY = 'theme'
const mq = window.matchMedia('(prefers-color-scheme: dark)')
const saved = localStorage.getItem(KEY)

// 預設跟系統；使用者切換後存 localStorage，之後不再跟系統
export const theme = ref<Theme>(saved === 'light' || saved === 'dark' ? saved : mq.matches ? 'dark' : 'light')

watch(theme, (t) => document.documentElement.classList.toggle('dark', t === 'dark'), { immediate: true })
mq.addEventListener('change', (e) => {
  if (!localStorage.getItem(KEY)) theme.value = e.matches ? 'dark' : 'light'
})

export const isDark = computed({
  get: () => theme.value === 'dark',
  set: (v: boolean) => {
    theme.value = v ? 'dark' : 'light'
    localStorage.setItem(KEY, theme.value)
  },
})
