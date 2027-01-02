import axios from 'axios'
import type { ApiEnvelope, ValidationFieldError } from '../types'
import router from '../router'
import { useAuthStore } from '../stores/auth'

const http = axios.create({
  baseURL: '/api',
})

// 後端驗證錯誤的 field 是 json 欄位名，對應表單上的中文標籤；沒列到的原樣顯示
const FIELD_LABELS: Record<string, string> = {
  name: '名稱',
  description: '描述',
  schedule: '排程',
  type: '類型',
  endpoint: 'Endpoint',
  method: 'Method',
  payload: 'Payload',
  status: '狀態',
  headers: '自訂 Headers',
  retry_count: '重試次數',
  retry_delay_ms: '重試間隔',
  timeout_seconds: '逾時秒數',
  success_status_codes: '成功狀態碼',
  notify_fail_threshold: '失敗通知門檻',
  user_name: '使用者名稱',
  password: '密碼',
  old_password: '舊密碼',
  new_password: '新密碼',
  code: '驗證碼',
  repeat: '重複次數',
  interval_ms: '呼叫間隔',
  group_id: '群組',
}

// 這些是數值欄位；其他欄位的 min/max 指的是字串長度
const NUMERIC_FIELDS = new Set(['retry_count', 'retry_delay_ms', 'timeout_seconds', 'notify_fail_threshold', 'repeat', 'interval_ms'])

const TAG_MESSAGES: Record<string, (param: string) => string> = {
  required: () => '為必填',
  min: (p) => `下限為 ${p}`,
  max: (p) => `上限為 ${p}`,
  oneof: (p) => `必須是 ${p.split(' ').join('/')} 其中之一`,
  json: () => '必須是合法的 JSON',
  cron: () => '不是合法的 cron 表達式',
  cron_runs: () => '永遠不會執行（例如 2 月 30 日）',
  status_codes: () => '格式須如 200,201,2xx',
  rpc_method_format: () => '格式須為 package.Service/MethodName',
}

function formatFieldError(e: ValidationFieldError): string {
  if (!e.field) return `請求格式錯誤：${e.error ?? ''}`
  const label = FIELD_LABELS[e.field] ?? e.field
  const tag = e.tag ?? ''
  let msg = TAG_MESSAGES[tag]?.(e.param ?? '') ?? [tag, e.param].filter(Boolean).join(' ')
  if ((tag === 'min' || tag === 'max') && !NUMERIC_FIELDS.has(e.field)) msg = `長度${msg} 個字`
  return `${label} ${msg}`
}

function formatEnvelopeError(env?: ApiEnvelope<unknown>): string | undefined {
  const error = env?.error
  if (Array.isArray(error)) return (error as ValidationFieldError[]).map(formatFieldError).join('；')
  if (typeof error === 'string' && error) return error
  return env?.message
}

http.interceptors.response.use(
  ((res: { data: ApiEnvelope<unknown> }) => res.data.data) as any,
  (err) => {
    if (err.response?.status === 401) {
      useAuthStore().user = null
      // /auth/me 的 401 由路由守衛處理；這裡也導走的話，冷啟動時 /invite 之類的公開頁會被踢去登入
      if (err.config?.url !== '/auth/me' && router.currentRoute.value.name !== 'login') {
        router.push({ name: 'login', query: { redirect: router.currentRoute.value.fullPath } })
      }
    }
    const env = err.response?.data as ApiEnvelope<unknown> | undefined
    let message = formatEnvelopeError(env) || err.message
    // 5xx 後端刻意不回傳內部錯誤細節，附上 trace 讓使用者回報時可對應伺服器日誌
    if (err.response?.status >= 500 && env?.trace) message += `（trace: ${env.trace}）`
    return Promise.reject(new Error(message))
  },
)

export default http
