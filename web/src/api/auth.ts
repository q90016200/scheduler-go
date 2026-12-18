import http from './client'
import type { EnrollInfo, Me, Passkey, ReauthDTO } from '../types'

export const login = (payload: { user_name: string; password: string }) => http.post<unknown, Me>('/auth/login', payload)

export const logout = () => http.post<unknown, void>('/auth/logout')

export const getMe = () => http.get<unknown, Me>('/auth/me')

export const changePassword = (payload: { old_password: string; new_password: string }) =>
  http.put<unknown, void>('/auth/password', payload)

// 邀請連結：token 放 body，不放網址
export const checkInvite = (token: string) =>
  http.post<unknown, { user_name: string; expires_at: number }>('/auth/invite/check', { token })

export const acceptInvite = (payload: { token: string; password: string }) => http.post<unknown, Me>('/auth/invite/accept', payload)

// passkey：begin 回瀏覽器要的參數，finish 送回 credential.toJSON()
type CreationOptions = { publicKey: PublicKeyCredentialCreationOptionsJSON }
type RequestOptions = { publicKey: PublicKeyCredentialRequestOptionsJSON }

export const passkeyEnabled = () => http.get<unknown, { enabled: boolean }>('/auth/passkey/enabled')
export const passkeyLoginBegin = () => http.post<unknown, RequestOptions>('/auth/passkey/login/begin')
export const passkeyLoginFinish = (cred: unknown) => http.post<unknown, Me>('/auth/passkey/login/finish', cred)
export const listPasskeys = () => http.get<unknown, Passkey[]>('/auth/passkeys')
export const passkeyRegisterBegin = (reauth: ReauthDTO) => http.post<unknown, CreationOptions>('/auth/passkeys/register/begin', reauth)
export const passkeyRegisterFinish = (name: string, cred: unknown) =>
  http.post<unknown, Passkey>('/auth/passkeys/register/finish', cred, { params: { name } })
export const deletePasskey = (id: string) => http.delete<unknown, unknown>(`/auth/passkeys/${encodeURIComponent(id)}`)

export const verifyMfa = (code: string) => http.post<unknown, Me>('/auth/mfa/verify', { code })

// 第一次綁定不用帶 reauth；已登入的人換手機要帶密碼 + 目前的驗證碼
export const startMfaEnroll = (reauth?: ReauthDTO) => http.post<unknown, EnrollInfo>('/auth/mfa/enroll/start', reauth ?? {})

export const confirmMfaEnroll = (code: string) =>
  http.post<unknown, { recovery_codes: string[] }>('/auth/mfa/enroll/confirm', { code })

export const regenerateRecoveryCodes = (reauth: ReauthDTO) =>
  http.post<unknown, { recovery_codes: string[] }>('/auth/mfa/recovery-codes', reauth)
