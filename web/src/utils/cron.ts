import cronstrue from 'cronstrue'
import 'cronstrue/locales/zh_TW'

// 後端（robfig/cron）接受、cronstrue 不認得的縮寫
const DESCRIPTORS: Record<string, string> = {
  '@yearly': '0 0 1 1 *',
  '@annually': '0 0 1 1 *',
  '@monthly': '0 0 1 * *',
  '@weekly': '0 0 * * 0',
  '@daily': '0 0 * * *',
  '@midnight': '0 0 * * *',
  '@hourly': '0 * * * *',
}

// 只負責說明，不判斷合不合法（以後端的排程預覽為準）。cron 表達式轉中文說明；CRON_TZ= 前綴 cronstrue 不認得，先拆掉再附在後面
export function describeCron(expr: string): string {
  const m = expr.trim().match(/^(?:CRON_)?TZ=(\S+)\s+(.*)$/)
  const raw = (m ? m[2] : expr).trim()
  const every = raw.match(/^@every\s+(\S+)$/)
  if (every) return `每隔 ${every[1]}`
  const body = DESCRIPTORS[raw] ?? raw
  try {
    const text = cronstrue.toString(body, { locale: 'zh_TW' })
    return m ? `${text}（${m[1]}）` : text
  } catch {
    return ''
  }
}
