import type { SignConfig } from '../types'

export const emptySign = (): SignConfig => ({ secret: '', template: '', algorithm: 'sha256', encoding: 'hex', headers: '{}' })

// 後端不收 Host header（會改變實際送達的網站）；這裡只是讓使用者早點看到，真正的檢查在後端
export const HOST_HEADER_ERROR = '不能自訂 Host header，請把主機名稱直接寫在 Endpoint'
export const hasHostHeader = (keys: string[]) => keys.some((k) => k.trim().toLowerCase() === 'host')
export function signHasHostHeader(sign: SignConfig) {
  try {
    return !!sign.secret && hasHostHeader(Object.keys(JSON.parse(sign.headers || '{}')))
  } catch {
    return false
  }
}
