import { onBeforeUnmount } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { ElMessageBox } from 'element-plus'
import { useAuthStore } from '../stores/auth'

// 關閉分頁或重新整理前由瀏覽器詢問（文字由瀏覽器決定）
export function useUnloadGuard(dirty: () => boolean) {
  const onUnload = (e: BeforeUnloadEvent) => {
    if (dirty()) e.preventDefault()
  }
  window.addEventListener('beforeunload', onUnload)
  onBeforeUnmount(() => window.removeEventListener('beforeunload', onUnload))
}

// 有還沒儲存的內容時，離開這一頁（含瀏覽器上一頁、關閉分頁）先問過
export function useLeaveGuard(dirty: () => boolean) {
  const auth = useAuthStore()
  useUnloadGuard(dirty)
  onBeforeRouteLeave(() => {
    if (!dirty() || !auth.isLoggedIn) return true // 登入過期要能回到登入頁
    return ElMessageBox.confirm('內容還沒儲存，離開後會消失。', '離開這一頁？', {
      type: 'warning',
      confirmButtonText: '離開',
      cancelButtonText: '繼續編輯',
    }).then(
      () => true,
      () => false,
    )
  })
}
