import http from './client'
import type { AllowedTarget } from '../types'

export const listAllowedTargets = () => http.get<unknown, AllowedTarget[]>('/allowed-targets/')

export const createAllowedTarget = (payload: { pattern: string; note: string }) =>
  http.post<unknown, AllowedTarget>('/allowed-targets/', payload)

export const deleteAllowedTarget = (id: number) => http.delete<unknown, unknown>(`/allowed-targets/${id}`)
