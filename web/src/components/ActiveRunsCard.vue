<script setup lang="ts">
// 全站進行中的立即執行（後端記憶體內的批次，任何登入者都看得到）；沒有進行中的就整張隱藏
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import TaskName from './TaskName.vue'
import { cancelRunTask, getActiveRuns } from '../api/tasks'
import { useAutoRefresh } from '../composables/useAutoRefresh'
import { useRunsStore } from '../stores/runs'
import { confirmRun } from '../utils/ui'
import type { ActiveRun } from '../types'

const runs = useRunsStore()
const list = ref<ActiveRun[]>([])

async function load(silent = false) {
  try {
    list.value = await getActiveRuns()
  } catch (err) {
    // 背景刷新失敗就沿用舊資料
    if (!silent) ElMessage.error((err as Error).message || '載入失敗')
  }
}
onMounted(() => load())
useAutoRefresh(() => load(true), 5000)

const cancel = (r: ActiveRun) =>
  confirmRun(
    `確定取消「${r.task_name}」的立即執行？進行中的呼叫會中斷，剩下的次數不再執行。`,
    '取消批次',
    async () => {
      await cancelRunTask(r.task_id)
      ElMessage.success('已送出取消')
      load()
    },
    '取消失敗',
  )
</script>

<template>
  <el-card v-if="list.length" shadow="never" style="margin-bottom: 16px">
    <template #header>進行中的立即執行（{{ list.length }}）</template>
    <el-table :data="list" size="small">
      <el-table-column label="任務" min-width="200">
        <template #default="{ row }"><TaskName :id="row.task_id" :name="row.task_name" /></template>
      </el-table-column>
      <el-table-column label="進度" width="160">
        <template #default="{ row }"><span class="num">{{ row.completed }} / {{ row.repeat }}</span></template>
      </el-table-column>
      <el-table-column label="開始時間" width="180">
        <template #default="{ row }">{{ new Date(row.started_at).toLocaleString() }}</template>
      </el-table-column>
      <el-table-column label="操作" width="140">
        <template #default="{ row }">
          <el-button link type="primary" @click="runs.adopt(row)">查看</el-button>
          <el-button link type="danger" @click="cancel(row)">取消</el-button>
        </template>
      </el-table-column>
    </el-table>
  </el-card>
</template>
