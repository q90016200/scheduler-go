import type { SignConfig } from '../types'

export const emptySign = (): SignConfig => ({ secret: '', template: '', algorithm: 'sha256', encoding: 'hex', headers: '{}' })

// 後端不收 Host header（會改變實際送達的網站）；這裡只是讓使用者早點看到，真正的檢查在後端
export const HOST_HEADER_ERROR = '不能自訂 Host header，請把主機名稱直接寫在 Endpoint'
export const hasHostHeader = (keys: string[]) => keys.some((k) => k.trim().toLowerCase() === 'host')

// header 列表轉成 JSON 時，重複的名稱只會留一個、沒名稱的會不見，所以送出前先擋。整列空白的直接忽略
export function headerRowsError(rows: { key: string; value: string }[], http = true): string {
  const keys = rows.filter((r) => r.key.trim() || r.value.trim()).map((r) => r.key.trim())
  if (http && hasHostHeader(keys)) return HOST_HEADER_ERROR
  if (keys.includes('')) return '有 Header 只填了值、沒填名稱'
  const bad = keys.find((k) => !/^[\w!#$%&'*+.^`|~-]+$/.test(k))
  if (bad) return `Header 名稱「${bad}」不合法，只能用英文、數字和 - _ 等符號`
  const lower = keys.map((k) => k.toLowerCase())
  const dup = keys.find((_, i) => lower.indexOf(lower[i]!) !== i)
  return dup ? `Header「${dup}」重複了（大小寫視為相同），只能留一個` : ''
}
