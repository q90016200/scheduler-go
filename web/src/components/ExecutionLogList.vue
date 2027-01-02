<script setup lang="ts">
// 共用執行紀錄列表：/executions（全站）與任務詳情的「執行紀錄」頁籤（鎖定 taskId）
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh, View } from '@element-plus/icons-vue'
import IconButton from './IconButton.vue'
import StatusTag from './StatusTag.vue'
import TaskName from './TaskName.vue'
import { listExecutionLogs } from '../api/executionLogs'
import { listAllTaskGroups } from '../api/taskGroups'
import { useAutoRefresh } from '../composables/useAutoRefresh'
import { usePagedList } from '../composables/usePagedList'
import { useDebounced } from '../composables/useDebounced'
import { formatDuration, formatTime } from '../utils/time'
import type { ExecutionLog, ExecutionStatus, TaskGroup } from '../types'

const props = defineProps<{ taskId?: string }>()

const groups = ref<TaskGroup[]>([])
const filters = reactive<{ name: string; groupId: string; source: '' | 'cron' | 'manual'; status: ExecutionStatus | ''; finalOnly: boolean }>({
  name: '',
  groupId: '',
  source: '',
  status: '',
  finalOnly: true,
})

const { items: logs, total, page, pageSize, loading, load, reloadFromFirstPage } = usePagedList<ExecutionLog>((p, ps) =>
  listExecutionLogs({
    task_id: props.taskId,
    task_name: !props.taskId ? filters.name.trim() || undefined : undefined,
    group_id: !props.taskId ? filters.groupId || undefined : undefined,
    source: filters.source || undefined,
    status: filters.status || undefined,
    final_only: filters.finalOnly || undefined,
    sort_field: 'started_at',
    sort_order: 'desc',
    limit: ps,
    offset: (p - 1) * ps,
  }).then((r) => ({ items: r.logs, total: r.total })),
)

useAutoRefresh(() => load(true), 30000)
onMounted(() => {
  load()
  if (!props.taskId) listAllTaskGroups().then((g) => (groups.value = g)).catch((e: Error) => ElMessage.error(e.message))
})
watch(() => props.taskId, reloadFromFirstPage)
useDebounced(() => filters.name.trim(), reloadFromFirstPage, 300)

// 展開同一次觸發的所有 attempt（重試歷史）。只有有 run_id 且重試過（最終列的 attempt_number > 1）才展開
const attempts = reactive<Record<string, ExecutionLog[] | 'loading' | 'error'>>({})
const expandable = (row: ExecutionLog) => !!row.run_id && row.attempt_number > 1
const rowClass = ({ row }: { row: ExecutionLog }) => (expandable(row) ? '' : 'no-expand')

async function onExpand(row: ExecutionLog, expanded: ExecutionLog[]) {
  const id = row.run_id
  if (!id || !expanded.some((r) => r.id === row.id)) return
  if (!Array.isArray(attempts[id])) attempts[id] = 'loading' // 每次展開都重抓：還在重試的會多出新的幾次
  try {
    const r = await listExecutionLogs({ run_id: id, sort_field: 'started_at', sort_order: 'asc', limit: 100 })
    attempts[id] = [...r.logs].sort((a, b) => a.attempt_number - b.attempt_number)
  } catch {
    attempts[id] = 'error'
  }
}

// 抽屜：完整 error_message / output（JSON 縮排）
const drawerOpen = ref(false)
const selected = ref<ExecutionLog>()
function openDrawer(row: ExecutionLog) {
  selected.value = row
  drawerOpen.value = true
}
function pretty(raw?: string) {
  if (!raw) return ''
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}
const attemptText = computed(() => (r: ExecutionLog) => (filters.finalOnly ? `${r.attempt_number} 次` : `第 ${r.attempt_number} 次${r.is_final_attempt ? '' : '（重試中）'}`))
const summary = (r: ExecutionLog) => (r.error_message || r.output || '').replace(/\s+/g, ' ')
</script>

<template>
  <el-card>
    <div class="toolbar filters">
      <template v-if="!taskId">
        <el-input v-model="filters.name" placeholder="任務名稱" aria-label="任務名稱篩選" clearable style="width: 160px" />
        <el-select v-model="filters.groupId" placeholder="群組" aria-label="群組篩選" clearable style="width: 150px" @change="reloadFromFirstPage">
          <el-option v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
        </el-select>
      </template>
      <el-select v-model="filters.source" placeholder="來源" aria-label="來源篩選" clearable style="width: 110px" @change="reloadFromFirstPage">
        <el-option label="排程" value="cron" />
        <el-option label="手動" value="manual" />
      </el-select>
      <el-select v-model="filters.status" placeholder="結果" aria-label="結果篩選" clearable style="width: 110px" @change="reloadFromFirstPage">
        <el-option label="成功" value="success" />
        <el-option label="失敗" value="failed" />
      </el-select>
      <el-switch v-model="filters.finalOnly" active-text="只看最終結果" @change="reloadFromFirstPage" />
      <span class="muted num">共 {{ total }} 筆</span>
      <IconButton :icon="Refresh" label="重新整理" :loading="loading" @click="() => load()" />
    </div>

    <div class="scroll-x">
      <el-table v-loading="loading" :data="logs" row-key="id" :row-class-name="rowClass" @expand-change="onExpand">
        <el-table-column type="expand" width="40">
          <template #default="{ row }">
            <div v-if="row.run_id" class="attempts">
              <span v-if="attempts[row.run_id] === 'loading'" class="muted">載入中…</span>
              <span v-else-if="attempts[row.run_id] === 'error'" class="muted">載入重試紀錄失敗</span>
              <table v-else-if="Array.isArray(attempts[row.run_id])">
                <tbody>
                  <tr v-for="a in attempts[row.run_id] as ExecutionLog[]" :key="a.id">
                    <td class="mono num">{{ a.attempt_number }} / {{ row.attempt_number }}</td>
                    <td><StatusTag :status="a.status" /></td>
                    <td class="mono num">{{ formatTime(a.started_at) }}</td>
                    <td class="err">{{ summary(a) || '-' }}</td>
                    <td><IconButton :icon="View" :label="`查看第 ${a.attempt_number} 次詳情`" @click="openDrawer(a)" /></td>
                  </tr>
                </tbody>
              </table>
            </div>
          </template>
        </el-table-column>
        <el-table-column v-if="!taskId" label="任務" min-width="180">
          <template #default="{ row }"><TaskName :id="row.task_id" :name="row.task?.name" :group="row.task?.group?.name" /></template>
        </el-table-column>
        <el-table-column label="結果" width="90">
          <template #default="{ row }"><StatusTag :status="row.status" /></template>
        </el-table-column>
        <el-table-column label="來源" width="70">
          <template #default="{ row }">{{ row.source === 'manual' ? '手動' : '排程' }}</template>
        </el-table-column>
        <el-table-column label="嘗試" width="100">
          <template #default="{ row }"><span class="mono num">{{ attemptText(row) }}</span></template>
        </el-table-column>
        <el-table-column label="開始時間" width="170">
          <template #default="{ row }"><span class="mono num">{{ formatTime(row.started_at) }}</span></template>
        </el-table-column>
        <el-table-column label="耗時" width="90" align="right">
          <template #default="{ row }"><span class="mono num">{{ formatDuration(row) }}</span></template>
        </el-table-column>
        <el-table-column label="輸出 / 錯誤" min-width="200" show-overflow-tooltip>
          <template #default="{ row }">{{ summary(row) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="70">
          <template #default="{ row }"><IconButton :icon="View" label="查看" @click="openDrawer(row)" /></template>
        </el-table-column>
      </el-table>
    </div>

    <el-pagination v-model:current-page="page" :page-size="pageSize" :total="total" layout="prev, pager, next" @current-change="() => load()" />

    <el-drawer v-model="drawerOpen" title="執行紀錄" size="min(560px, 100vw)">
      <template v-if="selected">
        <div class="toolbar" style="margin-bottom: 12px">
          <StatusTag :status="selected.status" />
          <span class="mono muted">{{ formatTime(selected.started_at) }} · {{ formatDuration(selected) }} · 第 {{ selected.attempt_number }} 次</span>
        </div>
        <h2>錯誤訊息</h2>
        <pre class="box">{{ selected.error_message || '(無)' }}</pre>
        <h2 style="margin-top: 16px">輸出</h2>
        <pre class="box">{{ pretty(selected.output) || '(無)' }}</pre>
      </template>
      <template #footer>
        <el-button v-if="selected" type="primary" tag="a" :href="$router.resolve(`/executions/${selected.id}`).href" target="_blank">開新頁</el-button>
      </template>
    </el-drawer>
  </el-card>
</template>

<style scoped>
.attempts {
  padding: 4px 16px 12px 48px;
}
.attempts table {
  border-collapse: collapse;
}
.attempts td {
  padding: 3px 14px 3px 0;
  vertical-align: middle;
}
.err {
  max-width: 420px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--mute);
}
.box {
  padding: 10px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--el-fill-color-lighter);
  max-height: 50vh;
  overflow: auto;
}
:deep(.no-expand .el-table__expand-icon) {
  display: none;
}
</style>
