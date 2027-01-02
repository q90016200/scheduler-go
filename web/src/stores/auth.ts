import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { acceptInvite as apiAcceptInvite, getMe, passkeyLoginBegin, passkeyLoginFinish, login as apiLogin, logout as apiLogout, verifyMfa as apiVerifyMfa } from '../api/auth'
import type { Me } from '../types'
import { getPasskey } from '../utils/passkey'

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
      // 401 時攔截器已經清掉 user；網路斷一下或 5xx 不代表登出，保留現況
    } finally {
      checked.value = true
    }
  }

  async function login(payload: { user_name: string; password: string }) {
    user.value = await apiLogin(payload)
    checked.value = true
  }

  // 用邀請建立帳號後直接是登入狀態（還要綁 2FA）
  async function acceptInvite(payload: { token: string; password: string }) {
    user.value = await apiAcceptInvite(payload)
    checked.value = true
  }

  // passkey 本身就要解鎖裝置，成功就是完整登入
  async function loginWithPasskey() {
    const cred = await getPasskey(await passkeyLoginBegin())
    user.value = await passkeyLoginFinish(cred)
    checked.value = true
  }

  async function verifyMfa(code: string) {
    user.value = await apiVerifyMfa(code)
  }

  async function logout() {
    await apiLogout() // 失敗就維持登入中：cookie 還有效，畫面不能假裝已登出
    user.value = null
  }

  return { user, checked, mfaState, isLoggedIn, isAdmin, fetchMe, login, loginWithPasskey, acceptInvite, verifyMfa, logout }
})
