import http from './client'
import type { ListUsersResult, UserInvite, Status, User, UserWriteDTO } from '../types'

export const listUsers = (params?: { name?: string; limit?: number; offset?: number }) =>
  http.get<unknown, ListUsersResult>('/users/', { params })

export const createUser = (payload: UserWriteDTO) => http.post<unknown, User>('/users/', payload)

export const updateUser = (id: string, payload: Partial<Omit<UserWriteDTO, 'user_name'>>) => http.put<unknown, User>(`/users/${id}`, payload)

export const updateUserStatus = (id: string, status: Status) => http.patch<unknown, User>(`/users/${id}/status`, { status })

export const createInvite = (payload: { user_name: string; is_admin: boolean }) =>
  http.post<unknown, { token: string; user_name: string; expires_at: number }>('/users/invites', payload)

export const resetUserMfa = (id: string) => http.post<unknown, unknown>(`/users/${id}/reset-mfa`)

export const deleteUser = (id: string) => http.delete<unknown, unknown>(`/users/${id}`)

export const listInvites = () => http.get<unknown, UserInvite[]>('/users/invites')

export const revokeInvite = (id: string) => http.delete<unknown, unknown>(`/users/invites/${encodeURIComponent(id)}`)
