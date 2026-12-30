<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, type TableInstance } from 'element-plus'
import { ArrowDown, Delete, Plus, Refresh, VideoPlay } from '@element-plus/icons-vue'
import IconButton from '../components/IconButton.vue'
import ResultBar from '../components/ResultBar.vue'
import TaskGroupPanel from '../components/TaskGroupPanel.vue'
import TaskName from '../components/TaskName.vue'
import TaskKind from '../components/TaskKind.vue'
import StatusSwitch from '../components/StatusSwitch.vue'
import { describeCron } from '../utils/cron'
import { formatTime } from '../utils/time'
import { confirmRun } from '../utils/ui'
import { deleteTask, listTasks, updateTaskStatus } from '../api/tasks'
import { useRunsStore } from '../stores/runs'
import { useAutoRefresh } from '../composables/useAutoRefresh'
import { usePagedList } from '../composables/usePagedList'
import type { SortField, SortOrder, Status, Task } from '../types'

const router = useRouter()
const route = useRoute()
const runs = useRunsStore()
const panel = ref<InstanceType<typeof TaskGroupPanel>>()
const statusUpdatingIds = ref(new Set<string>())

// 篩選條件以 URL query 為單一來源：group（id 或 none）、status、type、name
const q = (k: string) => (typeof route.query[k] === 'string' ? (route.query[k] as string) : '')
const filters = computed(() => ({ group: q('group'), status: q('status'), type: q('type'), name: q('name') }))
function setFilter(key: 'group' | 'status' | 'type' | 'name', value: string | null | undefined) {
  const query = { ...route.query }
  if (value) query[key] = value
  else delete query[key]
  router.replace({ query })
}
const group = computed({ get: () => filters.value.group, set: (v: string) => setFilter('group', v) })
// 名稱用本地輸入、按 Enter / 失焦再寫進 URL，避免每打一個字就查一次
const nameInput = ref(q('name'))
watch(() => q('name'), (v) => (nameInput.value = v))

const sort = reactive<{ sort_field: SortField | ''; sort_order: SortOrder }>({ sort_field: '', sort_order: 'asc' })

const { items: tasks, total, page, pageSize, loading, load, reloadFromFirstPage, handleSortChange: handleSort } = usePagedList<Task, SortField>((p, ps) =>
  listTasks({
    status: filters.value.status || undefined,
    group_id: filters.value.group || undefined,
    type: filters.value.type || undefined,
    name: filters.value.name || undefined,
    sort_field: sort.sort_field || undefined,
    sort_order: sort.sort_order,
    limit: ps,
    offset: (p - 1) * ps,
  }).then((r) => ({ items: r.tasks, total: r.total })),
)

function handleSortChange(e: { prop: string; order: 'ascending' | 'descending' | null }) {
  handleSort(sort, e)
}

onMounted(load)
// 離開本頁時 query 會一起變，只在還停留在任務列表時才重新載入
watch(() => route.query, () => route.name === 'tasks' && reloadFromFirstPage())

useAutoRefresh(() => load(true), 120000)

// 同一頁出現重複名稱時標上「同名」；跨頁的重複靠每列都帶的短 ID 分辨
const duplicateNames = computed(() => {
  const counts = new Map<string, number>()
  for (const t of tasks.value) counts.set(t.name, (counts.get(t.name) ?? 0) + 1)
  return new Set([...counts].filter(([, n]) => n > 1).map(([name]) => name))
})
const rowClassName = ({ row }: { row: Task }) => (row.consecutive_failures > 0 ? 'row-alert' : '')

function afterGroupChange() {
  load(true)
}

const handleDelete = (task: Task) =>
  confirmRun(`確定刪除任務「${task.name}」？`, '刪除任務', async () => {
    await deleteTask(task.id)
    ElMessage.success('已刪除')
    load()
    panel.value?.reload()
  }, '刪除任務失敗')

// 批量刪除只限目前這一頁勾到的；reserve-selection 讓背景刷新不清掉勾選，換頁或改篩選才清
const table = ref<TableInstance>()
const selectedTasks = ref<Task[]>([])
const deleting = ref(false)
const clearSelection = () => table.value?.clearSelection()
watch([() => route.query, page], clearSelection)

function handleBulkDelete() {
  const targets = [...selectedTasks.value]
  const names = targets.slice(0, 10).map((t) => t.name).join('、') + (targets.length > 10 ? '…' : '')
  const enabled = targets.filter((t) => t.status === 'enabled').length
  return confirmRun(`確定刪除 ${targets.length} 個任務（其中 ${enabled} 個啟用中）：${names}？執行紀錄也會一起刪除。`, '刪除任務', async () => {
    deleting.value = true
    // 逐筆呼叫既有的刪除 API：每筆照樣發通知，單筆失敗不影響其他筆
    const failed: string[] = []
    for (const t of targets) {
      await deleteTask(t.id).catch((e: Error) => failed.push(`${t.name}（${e.message}）`))
    }
    deleting.value = false
    clearSelection()
    if (failed.length) ElMessage.error(`已刪除 ${targets.length - failed.length} 個，失敗：${failed.join('、')}`)
    else ElMessage.success(`已刪除 ${targets.length} 個任務`)
    load()
    panel.value?.reload()
  }, '刪除任務失敗')
}

async function handleStatusChange(task: Task, status: Status) {
  statusUpdatingIds.value.add(task.id)
  try {
    await updateTaskStatus(task.id, status)
    ElMessage.success('狀態已更新')
    await load()
  } catch (err) {
    ElMessage.error((err as Error).message || '狀態更新失敗')
  } finally {
    statusUpdatingIds.value.delete(task.id)
  }
}

function newTask() {
  router.push({ path: '/tasks/new', query: group.value ? { group: group.value } : {} })
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <div class="title">
        <h1>任務</h1>
        <span class="meta num">共 {{ total }} 筆</span>
      </div>
      <div class="toolbar">
        <IconButton :icon="Refresh" label="重新整理" :loading="loading" @click="() => load()" />
        <el-button v-if="selectedTasks.length" type="danger" plain :icon="Delete" :loading="deleting" @click="handleBulkDelete">刪除所選（{{ selectedTasks.length }}）</el-button>
        <el-button type="primary" :icon="Plus" @click="newTask">新增任務</el-button>
      </div>
    </div>

    <div class="layout">
      <TaskGroupPanel ref="panel" v-model="group" @changed="afterGroupChange" />

      <el-card class="main">
        <div class="toolbar filters">
          <el-input
            v-model="nameInput"
            placeholder="名稱篩選"
            aria-label="名稱篩選"
            clearable
            style="width: 170px"
            @change="setFilter('name', nameInput.trim())"
            @clear="setFilter('name', '')"
          />
          <el-select :model-value="filters.status" placeholder="狀態" aria-label="狀態篩選" clearable style="width: 110px" @change="(v: string) => setFilter('status', v)">
            <el-option label="啟用" value="enabled" />
            <el-option label="停用" value="disabled" />
          </el-select>
          <el-select :model-value="filters.type" placeholder="類型" aria-label="類型篩選" clearable style="width: 110px" @change="(v: string) => setFilter('type', v)">
            <el-option label="HTTP" value="http" />
            <el-option label="RPC" value="rpc" />
          </el-select>
        </div>

        <div class="scroll-x">
          <el-table ref="table" v-loading="loading" :data="tasks" row-key="id" style="width: 100%" :row-class-name="rowClassName" @sort-change="handleSortChange" @selection-change="(v: Task[]) => (selectedTasks = v)">
            <el-table-column type="selection" width="42" reserve-selection />
            <el-table-column prop="name" label="名稱" sortable="custom" min-width="170">
              <template #default="{ row }">
                <TaskName :id="row.id" :name="row.name" :group="row.group?.name" :duplicate="duplicateNames.has(row.name)" />
                <div class="tags">
                  <span v-if="row.consecutive_failures > 0" class="chip bad">連續失敗 <b class="mono">{{ row.consecutive_failures }}</b></span>
                  <span v-if="row.target_allowed === false" class="chip bad" title="Endpoint 不在允許目標清單上，執行會失敗">目標不在允許清單</span>
                </div>
              </template>
            </el-table-column>
            <el-table-column label="類型 / 方法" min-width="110">
              <template #default="{ row }"><TaskKind :type="row.type" :method="row.method" /></template>
            </el-table-column>
            <el-table-column prop="schedule" label="排程" sortable="custom" min-width="130">
              <template #default="{ row }">
                <div class="mono">{{ row.schedule }}</div>
                <div class="muted">{{ describeCron(row.schedule) }}</div>
              </template>
            </el-table-column>
            <el-table-column label="最近 10 次" width="125">
              <template #default="{ row }"><ResultBar :results="row.recent_results" /></template>
            </el-table-column>
            <el-table-column label="下次執行" width="120">
              <template #default="{ row }"><span class="mono num">{{ formatTime(row.next_run_at) }}</span></template>
            </el-table-column>
            <el-table-column label="狀態" prop="status" width="150" sortable="custom">
              <template #default="{ row }">
                <StatusSwitch :model-value="row.status" :loading="statusUpdatingIds.has(row.id)" @change="(val: Status) => handleStatusChange(row, val)" />
              </template>
            </el-table-column>
            <el-table-column label="操作" width="90">
              <template #default="{ row }">
                <div class="toolbar">
                  <IconButton :icon="VideoPlay" :label="`立即執行 ${row.name}`" @click="runs.openFor(row)" />
                  <el-dropdown trigger="click" @command="(c: string) => (c === 'edit' ? router.push(`/tasks/${row.id}/edit`) : handleDelete(row))">
                    <el-button size="small" circle :icon="ArrowDown" :aria-label="`更多操作 ${row.name}`" />
                    <template #dropdown>
                      <el-dropdown-menu>
                        <el-dropdown-item command="edit">編輯</el-dropdown-item>
                        <el-dropdown-item command="delete">刪除</el-dropdown-item>
                      </el-dropdown-menu>
                    </template>
                  </el-dropdown>
                </div>
              </template>
            </el-table-column>
          </el-table>
        </div>

        <el-pagination v-model:current-page="page" :page-size="pageSize" :total="total" layout="prev, pager, next" @current-change="() => load()" />
      </el-card>
    </div>
  </div>
</template>

<style scoped>
.layout {
  display: grid;
  grid-template-columns: 200px minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}
.main {
  min-width: 0;
}
.tags {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  margin-top: 2px;
}
@media (max-width: 860px) {
  .layout {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
