import { ElMessage, ElMessageBox } from 'element-plus'

// 確認後再執行：按取消不做事；執行失敗顯示後端訊息（沒有就用 failMsg）。成功提示與重新載入寫在 fn 裡
export async function confirmRun(
  message: string,
  title: string,
  fn: () => unknown,
  failMsg: string,
  opts: { confirmButtonText?: string } = {},
) {
  try {
    await ElMessageBox.confirm(message, title, { type: 'warning', ...opts })
  } catch {
    return
  }
  try {
    await fn()
  } catch (err) {
    ElMessage.error((err as Error).message || failMsg)
  }
}

export async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success('已複製')
  } catch {
    ElMessage.error('無法複製，請手動選取')
  }
}
