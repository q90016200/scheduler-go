// Demo 版（vite --mode demo）的假後端：讀取回寫死的假資料，任何寫入都拒絕。正式版不會打包到這支
import type { AxiosAdapter, AxiosInstance } from 'axios'
import type { ExecutionLog, SignConfig, Task, TaskGroup } from '../types'

const now = Math.floor(Date.now() / 1000)
const noSign: SignConfig = { secret: '', template: '', algorithm: '', encoding: '', headers: '' }

const group = (id: string, name: string, sign: SignConfig = noSign): TaskGroup => ({
  id, name, sign, description: '', status: 'enabled', created_by: 'demo', updated_by: 'demo', created_at: now - 864000, updated_at: now - 3600,
})
const groups = [
  group('g-pay', '金流', {
    secret: '******', template: '{{timestamp}}.{{body}}', algorithm: 'sha256', encoding: 'hex',
    headers: '{"X-Timestamp":"{{timestamp}}","X-Signature":"{{signature}}"}',
  }),
  group('g-report', '報表'),
]

// [id, 名稱, 群組, cron, method, 間隔秒, 最近連續失敗次數]
const specs: [string, string, string | null, string, string, number, number][] = [
  ['t-reconcile', '訂單對帳', 'g-pay', '*/5 * * * *', 'POST', 300, 0],
  ['t-refund', '退款狀態同步', 'g-pay', '*/10 * * * *', 'POST', 600, 0],
  ['t-rate', '匯率更新', 'g-pay', '0 * * * *', 'GET', 3600, 3],
  ['t-revenue', '每日營收報表', 'g-report', '0 8 * * *', 'GET', 86400, 0],
  ['t-clean', '清除暫存檔', null, '30 3 * * *', 'DELETE', 86400, 0],
  ['t-health', '健康檢查', null, '* * * * *', 'GET', 60, 0],
]

const tasks: Task[] = specs.map(([id, name, gid, schedule, method, every, fails]) => ({
  id, name, schedule, method,
  group_id: gid, group: groups.find((g) => g.id === gid) ?? null,
  description: '', type: 'http', endpoint: `https://api.example.com/jobs/${id.slice(2)}`,
  payload: method === 'POST' ? '{"date":"today"}' : '', status: 'enabled',
  created_by: 'demo', updated_by: 'demo', created_at: now - 864000, updated_at: now - 3600,
  retry_count: 2, retry_delay_ms: 1000, timeout_seconds: 10, headers: '{"Authorization":"******"}',
  success_status_codes: '', notify_fail_threshold: 3, consecutive_failures: fails,
  sign_mode: 'group', sign: noSign, next_run_at: now + every, target_allowed: true,
}))

const logs: ExecutionLog[] = specs
  .flatMap(([id, , , , , every, fails]) =>
    Array.from({ length: 12 }, (_, n): ExecutionLog => {
      const at = now - n * every - 30
      const failed = n < fails || (fails > 0 && n === 6)
      return {
        id: `${id}-${n}`, task_id: id, status: failed ? 'failed' : 'success', started_at: at, finished_at: at, created_at: at,
        duration_ms: 40 + ((n * 37) % 160), output: failed ? '' : '{"ok":true}', error_message: failed ? 'http 500' : '',
        task: tasks.find((t) => t.id === id), source: 'cron', batch_id: '', run_id: `${id}-run-${n}`, attempt_number: 1, is_final_attempt: true,
      }
    }),
  )
  .sort((a, b) => b.started_at - a.started_at)

for (const t of tasks) t.recent_results = logs.filter((l) => l.task_id === t.id).slice(0, 10).map((l) => l.status).reverse()
for (const g of groups) g.task_count = tasks.filter((t) => t.group_id === g.id).length

const user = { id: 'u-demo', user_name: 'demo', status: 'enabled', is_admin: true }

type Params = Record<string, string | number | boolean | undefined>
const page = <T>(key: string, all: T[], p: Params) => {
  const limit = Number(p.limit ?? 20)
  const offset = Number(p.offset ?? 0)
  return { [key]: all.slice(offset, offset + limit), total: all.length, limit, offset }
}

// 回傳 undefined = demo 不支援
function get(url: string, p: Params): unknown {
  if (url === '/auth/me') return { ...user, mfa_state: 'ok', recovery_codes_left: 10, timezone: 'Asia/Taipei' }
  if (url === '/auth/passkey/enabled') return { enabled: false }
  if (url === '/auth/passkeys') return []
  if (url === '/notify/config') return { telegram_configured: true }
  if (url === '/users/') return page('users', [user], p)
  if (url === '/users/invites') return []
  if (url === '/allowed-targets/')
    return { targets: [{ id: 1, pattern: 'api.example.com', note: '示範', created_by: 'demo', created_at: now - 864000, task_count: tasks.length }], blocked_tasks: [] }
  if (url === '/tasks/runs/active') return []
  if (url === '/tasks/group/') return page('groups', groups, p)
  if (url === '/tasks/logs/') {
    return page('logs', logs.filter((l) =>
      (!p.task_id || l.task_id === p.task_id) &&
      (!p.task_name || l.task!.name.includes(String(p.task_name))) &&
      (!p.group_id || l.task!.group_id === p.group_id) &&
      (!p.status || l.status === p.status) &&
      (!p.source || l.source === p.source) &&
      (!p.run_id || l.run_id === p.run_id)), p)
  }
  if (url === '/tasks/') {
    return page('tasks', tasks.filter((t) =>
      (!p.group_id || (p.group_id === 'none' ? !t.group_id : t.group_id === p.group_id)) &&
      (!p.status || t.status === p.status) &&
      (!p.type || t.type === p.type) &&
      (!p.name || t.name.includes(String(p.name)))), p)
  }
  if (url === '/dashboard/stats') {
    const failing = tasks.filter((t) => t.consecutive_failures > 0)
    return {
      total_tasks_enabled: tasks.length, total_tasks_disabled: 0, executions_24h: logs.length,
      success_rate_24h: (logs.filter((l) => l.status === 'success').length / logs.length) * 100,
      top_failing_tasks_24h: failing.map((t) => ({ task_id: t.id, task_name: t.name, fail_count: logs.filter((l) => l.task_id === t.id && l.status === 'failed').length })),
      currently_failing: failing.map((t) => ({ task_id: t.id, task_name: t.name })),
    }
  }
  const [, kind, id, sub] = url.split('/') // /tasks/<id>[/stats]、/tasks/logs/<id>
  if (kind !== 'tasks') return undefined
  if (id === 'logs') return logs.find((l) => l.id === sub)
  if (sub === 'stats') {
    const own = logs.filter((l) => l.task_id === id)
    return {
      success_rate_30d: (own.filter((l) => l.status === 'success').length / (own.length || 1)) * 100,
      avg_duration_ms_30d: 90,
      recent_fail_count: own.slice(0, 10).filter((l) => l.status === 'failed').length,
    }
  }
  return tasks.find((t) => t.id === id)
}

const adapter: AxiosAdapter = async (config) => {
  const url = config.url ?? ''
  const data = url === '/allowed-targets/check' ? { allowed: true, error: '' } : config.method === 'get' ? get(url, config.params ?? {}) : undefined
  const res = { config, headers: {}, statusText: '', status: 200, data: { data } }
  if (data !== undefined) return res
  // 跟真的 API 錯誤同一個形狀，client.ts 的攔截器會把 message 顯示出來
  throw Object.assign(new Error('demo'), { config, response: { ...res, status: 403, data: { message: 'Demo 版不會真的執行或儲存' } } })
}

export function installDemo(http: AxiosInstance) {
  http.defaults.adapter = adapter
  const bar = document.createElement('div')
  bar.textContent = 'Demo：資料是假的，不會真的執行或儲存'
  bar.style.cssText =
    'position:fixed;bottom:12px;left:50%;transform:translateX(-50%);z-index:9999;padding:6px 14px;border-radius:999px;background:#b45309;color:#fff;font-size:13px;white-space:nowrap;pointer-events:none'
  document.body.appendChild(bar)
}
