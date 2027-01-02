import http from './client'
import type { DeleteTaskGroupResult, ListTaskGroupsResult, SortOrder, Status, TaskGroup, TaskGroupWriteDTO } from '../types'

export const listTaskGroups = (params?: {
  status?: string
  name?: string
  sort_field?: 'name' | 'created_at' | 'status'
  sort_order?: SortOrder
  limit?: number
  offset?: number
}) => http.get<unknown, ListTaskGroupsResult>('/tasks/group/', { params })

// 下拉選單需要「全部群組」：後端 limit 上限 100（超過會退回 20），所以分頁抓到 total 為止；空頁就停，避免無限迴圈
export const listAllTaskGroups = async () => {
  const all: TaskGroup[] = []
  for (;;) {
    const { groups, total } = await listTaskGroups({ limit: 100, offset: all.length })
    all.push(...groups)
    if (!groups.length || all.length >= total) return all
  }
}

export const createTaskGroup = (payload: TaskGroupWriteDTO) => http.post<unknown, TaskGroup>('/tasks/group', payload)

export const updateTaskGroup = (id: string, payload: TaskGroupWriteDTO) =>
  http.put<unknown, TaskGroup>(`/tasks/group/${id}`, payload)

export const updateTaskGroupStatus = (id: string, status: Status) => http.patch<unknown, TaskGroup>(`/tasks/group/${id}/status`, { status })

export const deleteTaskGroup = (id: string) => http.delete<unknown, DeleteTaskGroupResult>(`/tasks/group/${id}`)
