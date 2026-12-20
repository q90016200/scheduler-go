import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { cancelRunTask, getRunBatch, runTask } from '../api/tasks'
import type { ExecutionLog, RunTaskParams, Task } from '../types'

export interface RunEntry {
  batchId: string
  taskId: string
  taskName: string
  repeat: number
  logs: ExecutionLog[]
  finished: boolean
  lostContact: boolean
  cancelling: boolean
}

// 連續輪詢失敗達上限就放棄：後端連得上時 running 一定會轉 false，
// 會無限輪詢的只有「後端一直連不上」，所以上限加在連續失敗次數，而不是總等待時間
export const MAX_POLL_FAILURES = 30

// 進行中的立即執行批次放這裡，關掉抽屜或換頁都繼續輪詢；重新整理頁面會遺失（可接受）
export const useRunsStore = defineStore('runs', () => {
  const entries = ref<Record<string, RunEntry>>({})
  // 抽屜目前看的：一個任務（顯示表單，或該任務最近的批次）或指定批次
  const drawerTask = ref<Task | null>(null)
  const drawerBatchId = ref('')
  const drawerOpen = ref(false)

  const timers = new Map<string, ReturnType<typeof setInterval>>()
  const failures = new Map<string, number>()
  const inFlight = new Set<string>()

  const active = computed(() => Object.values(entries.value).filter((e) => !e.finished && !e.lostContact))
  const current = computed(() => entries.value[drawerBatchId.value])

  function stop(batchId: string) {
    clearInterval(timers.get(batchId))
    timers.delete(batchId)
  }

  // running=false 即代表整批結束且 logs 已完整（順序保證見後端 GetRunBatch）
  async function poll(batchId: string) {
    const e = entries.value[batchId]
    if (!e || inFlight.has(batchId)) return
    inFlight.add(batchId)
    try {
      const b = await getRunBatch(e.taskId, batchId)
      failures.set(batchId, 0)
      e.logs = b.logs
      if (!b.running) {
        e.finished = true
        stop(batchId)
      }
    } catch {
      const n = (failures.get(batchId) ?? 0) + 1
      failures.set(batchId, n)
      if (n >= MAX_POLL_FAILURES) {
        e.lostContact = true
        stop(batchId)
      }
    } finally {
      inFlight.delete(batchId)
    }
  }

  async function start(task: Task, params: RunTaskParams) {
    const r = await runTask(task.id, params)
    entries.value[r.batch_id] = {
      batchId: r.batch_id,
      taskId: task.id,
      taskName: task.name,
      repeat: params.repeat,
      logs: [],
      finished: false,
      lostContact: false,
      cancelling: false,
    }
    drawerBatchId.value = r.batch_id
    await poll(r.batch_id)
    if (!entries.value[r.batch_id]?.finished) timers.set(r.batch_id, setInterval(() => poll(r.batch_id), 1000))
  }

  // 取消後不立刻標記完成：繼續輪詢到 running=false，被取消那次嘗試的紀錄才會出現
  async function cancel(batchId: string) {
    const e = entries.value[batchId]
    if (!e) return
    e.cancelling = true
    try {
      await cancelRunTask(e.taskId)
    } finally {
      e.cancelling = false
    }
  }

  // 新的立即執行：同一個任務還有進行中的批次就直接顯示它（後端也只允許一批）
  function openFor(task: Task) {
    drawerTask.value = task
    drawerBatchId.value = active.value.find((e) => e.taskId === task.id)?.batchId ?? ''
    drawerOpen.value = true
  }

  function openBatch(batchId: string) {
    const e = entries.value[batchId]
    if (!e) return
    drawerTask.value = { id: e.taskId, name: e.taskName } as Task
    drawerBatchId.value = batchId
    drawerOpen.value = true
  }

  function closeDrawer() {
    drawerOpen.value = false
    // 已結束的批次看過就丟掉，避免越積越多
    for (const [id, e] of Object.entries(entries.value)) if (e.finished || e.lostContact) delete entries.value[id]
  }

  return { entries, active, current, drawerTask, drawerBatchId, drawerOpen, start, cancel, openFor, openBatch, closeDrawer }
})
