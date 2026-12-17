import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { getMe, login as apiLogin, logout as apiLogout } from '../api/auth'
import type { User } from '../types'

export const useAuthStore = defineStore('auth', () => {
  const user = ref<User | null>(null)
  // 是否已經問過後端「我是誰」；路由守衛第一次進來時才問，之後靠 401 攔截器把 user 清掉
  const checked = ref(false)
  const isLoggedIn = computed(() => user.value !== null)
  const isAdmin = computed(() => user.value?.is_admin === true)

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

  async function logout() {
    try {
      await apiLogout()
    } finally {
      user.value = null
    }
  }

  return { user, checked, isLoggedIn, isAdmin, fetchMe, login, logout }
})
