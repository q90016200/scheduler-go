import http from './client'
import type { EnrollInfo, Me, ReauthDTO } from '../types'

export const login = (payload: { user_name: string; password: string }) => http.post<unknown, Me>('/auth/login', payload)

export const logout = () => http.post<unknown, void>('/auth/logout')

export const getMe = () => http.get<unknown, Me>('/auth/me')

export const changePassword = (payload: { old_password: string; new_password: string }) =>
  http.put<unknown, void>('/auth/password', payload)

// 邀請連結：token 放 body，不放網址
export const checkInvite = (token: string) =>
  http.post<unknown, { user_name: string; expires_at: number }>('/auth/invite/check', { token })

export const acceptInvite = (payload: { token: string; password: string }) => http.post<unknown, Me>('/auth/invite/accept', payload)

export const verifyMfa = (code: string) => http.post<unknown, Me>('/auth/mfa/verify', { code })

// 第一次綁定不用帶 reauth；已登入的人換手機要帶密碼 + 目前的驗證碼
export const startMfaEnroll = (reauth?: ReauthDTO) => http.post<unknown, EnrollInfo>('/auth/mfa/enroll/start', reauth ?? {})

export const confirmMfaEnroll = (code: string) =>
  http.post<unknown, { recovery_codes: string[] }>('/auth/mfa/enroll/confirm', { code })

export const regenerateRecoveryCodes = (reauth: ReauthDTO) =>
  http.post<unknown, { recovery_codes: string[] }>('/auth/mfa/recovery-codes', reauth)
