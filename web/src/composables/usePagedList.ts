import { ref, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import type { SortOrder } from '../types'

interface SortState<F extends string> {
  sort_field: F | ''
  sort_order: SortOrder
}

// 共用分頁清單狀態：page/total/pageSize/loading + load(silent) + reloadFromFirstPage + handleSortChange
export function usePagedList<T, F extends string = string>(
  fetchPage: (page: number, pageSize: number) => Promise<{ items: T[]; total: number }>,
) {
  const items: Ref<T[]> = ref([])
  const total = ref(0)
  const page = ref(1)
  const pageSize = 20
  const loading = ref(false)

  let lastId = 0 // 最後發出的請求
  let visibleId = 0 // 最後一個使用者觸發（非靜默）的請求
  let appliedId = 0 // 最後寫入畫面的請求

  // load 不會 throw：使用者觸發的失敗在這裡顯示，靜默刷新失敗就保留舊資料
  async function load(silent = false): Promise<void> {
    const id = ++lastId
    if (!silent) {
      visibleId = id
      loading.value = true
    }
    // 比最後一次使用者操作舊、或比畫面上的資料舊，就丟掉。靜默請求還沒成功前，被它超車的使用者請求仍可寫入
    const stale = () => id < visibleId || id < appliedId
    try {
      const result = await fetchPage(page.value, pageSize)
      if (stale()) return
      appliedId = id
      // 這一頁的資料被刪光了：退到最後一個有效頁
      const lastPage = Math.ceil(result.total / pageSize)
      if (!result.items.length && lastPage > 0 && page.value > lastPage) {
        page.value = lastPage
        return await load(silent)
      }
      items.value = result.items
      total.value = result.total
    } catch (err) {
      if (!silent && !stale()) ElMessage.error((err as Error).message || '載入失敗')
    } finally {
      if (id === visibleId) loading.value = false
    }
  }

  function reloadFromFirstPage() {
    page.value = 1
    load()
  }

  function handleSortChange(filters: SortState<F>, { prop, order }: { prop: string; order: 'ascending' | 'descending' | null }) {
    filters.sort_field = order ? (prop as F) : ''
    filters.sort_order = order === 'ascending' ? 'asc' : 'desc'
    reloadFromFirstPage()
  }

  return { items, total, page, pageSize, loading, load, reloadFromFirstPage, handleSortChange }
}
