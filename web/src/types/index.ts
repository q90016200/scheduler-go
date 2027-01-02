// 驗證失敗為 {field, tag, param}；JSON 本身解不開（型別不符等）時後端只帶 {error}
export interface ValidationFieldError {
  field?: string
  tag?: string
  param?: string
  error?: string
}

export interface ApiEnvelope<T> {
  code: number
  message: string
  data: T
  error: string | ValidationFieldError[] | unknown
  trace: string
}

export interface User {
  id: string
  user_name: string
  status: Status
  is_admin: boolean
}

export interface Passkey {
  id: string
  name: string
  created_at: number
  last_used_at: number
}

export interface AllowedTarget {
  id: number
  pattern: string
  note: string
  created_by: string
  created_at: number
  task_count?: number
}

export interface BlockedTask {
  id: string
  name: string
}

export interface AllowedTargetsResult {
  targets: AllowedTarget[]
  blocked_tasks: BlockedTask[]
}

export interface TargetCheck {
  allowed: boolean
  error: string
}

export interface UserInvite {
  id: string
  name: string
  is_admin: boolean
  expires_at: number
  created_by: string
  created_at: number
}

export type MfaState = 'ok' | 'need_mfa' | 'need_enroll'

// /auth/me 與登入的回應：使用者 + 這個 session 的兩步驟驗證狀態
export interface Me extends User {
  mfa_state: MfaState
  recovery_codes_left?: number
  timezone: string // 排程用的時區
}

export interface EnrollInfo {
  secret: string
  otpauth_url: string
  qr_code: string
}

// 敏感操作（重新綁定、重新產生備用碼）要再輸入一次密碼 + 驗證碼
export interface ReauthDTO {
  password: string
  code: string
}

export type TaskType = 'http' | 'rpc'
export type Status = 'enabled' | 'disabled'
export type ExecutionStatus = 'success' | 'failed'
export type SortField = 'name' | 'created_at' | 'status' | 'schedule'
export type SortOrder = 'asc' | 'desc'

export interface TaskGroup {
  sign: SignConfig
  id: string
  name: string
  description: string
  status: Status
  created_by: string
  updated_by: string
  created_at: number
  updated_at: number
  task_count?: number
}

export type SignMode = 'group' | 'custom' | 'none'

// secret 回應裡是 ******（不改就原樣送回）；空字串 = 不簽名
export type SignConfig = {
  secret: string
  template: string
  algorithm: '' | 'sha256' | 'sha512'
  encoding: '' | 'hex' | 'base64'
  headers: string
}

export interface Task {
  sign_mode: SignMode | ''
  sign: SignConfig
  id: string
  group_id: string | null
  name: string
  description: string
  schedule: string
  type: TaskType
  endpoint: string
  method: string
  payload: string
  status: Status
  created_by: string
  updated_by: string
  created_at: number
  updated_at: number
  group?: TaskGroup | null
  retry_count: number
  retry_delay_ms: number
  timeout_seconds: number
  headers: string
  success_status_codes: string
  notify_fail_threshold: number
  consecutive_failures: number
  next_run_at?: number | null
  target_allowed?: boolean
  // 最近 10 次排程最終結果，由舊到新
  recent_results?: ExecutionStatus[]
}

export type TaskWriteDTO = {
  sign_mode: SignMode
  sign?: SignConfig
  group_id: string | null
  name: string
  description: string
  schedule: string
  type: TaskType
  endpoint: string
  method: string
  payload: string
  status?: Status
  retry_count: number
  retry_delay_ms: number
  timeout_seconds: number
  headers: string
  success_status_codes: string
  notify_fail_threshold: number
  updated_at?: number // 修改時帶打開當下的值，期間被別人改過後端回 409
}

export interface TaskStats {
  success_rate_30d: number
  avg_duration_ms_30d: number | null
  recent_fail_count: number
}

export type TaskGroupWriteDTO = {
  sign?: SignConfig
  name: string
  description: string
  status?: Status
  updated_at?: number // 同 TaskWriteDTO
}

export type ExecutionSource = 'cron' | 'manual'

export interface ExecutionLog {
  id: string
  task_id: string
  status: ExecutionStatus
  started_at: number
  finished_at: number
  duration_ms: number | null // 舊紀錄為 null
  output?: string
  error_message?: string
  created_at: number
  task?: Task
  source: ExecutionSource
  batch_id: string
  run_id?: string
  attempt_number: number
  is_final_attempt: boolean
}

export type Paged<K extends string, T> = Record<K, T[]> & { total: number; limit: number; offset: number }

export type ListLogsResult = Paged<'logs', ExecutionLog>
export type ListTasksResult = Paged<'tasks', Task>
export type ListTaskGroupsResult = Paged<'groups', TaskGroup>

export interface DeleteTaskGroupResult {
  deactivated_tasks: { id: string; name: string }[]
}

export interface RunTaskParams {
  repeat: number
  interval_ms: number
}

export interface RunTaskResult {
  task_id: string
  repeat: number
  interval_ms: number
  batch_id: string
}

export interface RunBatch {
  batch_id: string
  running: boolean
  completed: number // 已結束的呼叫數（is_final_attempt）
  failed: number // 其中失敗的
  logs: ExecutionLog[] // 只含最新 100 筆
}

export interface ActiveRun {
  task_id: string
  task_name: string
  batch_id: string
  started_at: string
  repeat: number
  completed: number
}

export type UserWriteDTO = {
  user_name: string
  password?: string
  status?: Status
  is_admin: boolean
}

export type ListUsersResult = Paged<'users', User>

export interface DashboardTaskRef {
  task_id: string
  task_name: string
}

export type DashboardFailingTask = DashboardTaskRef & { fail_count: number }

export interface DashboardStats {
  total_tasks_enabled: number
  total_tasks_disabled: number
  executions_24h: number
  success_rate_24h: number
  top_failing_tasks_24h: DashboardFailingTask[]
  currently_failing: DashboardTaskRef[]
}

export interface NotifyConfig {
  telegram_configured: boolean
}

export interface CronPreview {
  next: number[]
}
