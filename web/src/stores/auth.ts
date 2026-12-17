import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { getMe, login as apiLogin, logout as apiLogout, verifyMfa as apiVerifyMfa } from '../api/auth'
import type { Me } from '../types'

export const useAuthStore = defineStore('auth', () => {
  const user = ref<Me | null>(null)
  // 是否已經問過後端「我是誰」；路由守衛第一次進來時才問，之後靠 401 攔截器把 user 清掉
  const checked = ref(false)
  const mfaState = computed(() => user.value?.mfa_state)
  // 密碼 + 兩步驟驗證都過了才算登入
  const isLoggedIn = computed(() => mfaState.value === 'ok')
  const isAdmin = computed(() => isLoggedIn.value && user.value?.is_admin === true)

  async function fetchMe() {
    try {
      user.value = await getMe()
    } catch {
      user.value = null
    } finally {
      checked.value = true
    }
  }

  async function login(payload: { user_name: string; password: string }) {
    user.value = await apiLogin(payload)
    checked.value = true
  }

  async function verifyMfa(code: string) {
    user.value = await apiVerifyMfa(code)
  }

  async function logout() {
    try {
      await apiLogout()
    } finally {
      user.value = null
    }
  }

  return { user, checked, mfaState, isLoggedIn, isAdmin, fetchMe, login, verifyMfa, logout }
})
