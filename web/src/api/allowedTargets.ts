import http from './client'
import type { AllowedTarget, AllowedTargetsResult, TargetCheck, TaskType } from '../types'

export const listAllowedTargets = () => http.get<unknown, AllowedTargetsResult>('/allowed-targets/')

export const createAllowedTarget = (payload: { pattern: string; note: string }) =>
  http.post<unknown, AllowedTarget>('/allowed-targets/', payload)

export const deleteAllowedTarget = (id: number) => http.delete<unknown, unknown>(`/allowed-targets/${id}`)

export const checkTarget = (payload: { type: TaskType; endpoint: string }) =>
  http.post<unknown, TargetCheck>('/allowed-targets/check', payload)
