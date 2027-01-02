<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Back, Edit, VideoPlay } from '@element-plus/icons-vue'
import StatusTag from '../components/StatusTag.vue'
import IconButton from '../components/IconButton.vue'
import TaskKind from '../components/TaskKind.vue'
import LoadError from '../components/LoadError.vue'
import { shortId } from '../utils/id'
import { getTask, getTaskStats } from '../api/tasks'
import { useAutoRefresh } from '../composables/useAutoRefresh'
import { useRunsStore } from '../stores/runs'
import type { Task, TaskStats } from '../types'

const props = defineProps<{ id: string }>()
const route = useRoute()
const router = useRouter()
const runs = useRunsStore()
const task = ref<Task>()
const stats = ref<TaskStats>()
const error = ref('')

async function load(silent = false) {
  const id = props.id
  try {
    const [t, s] = await Promise.all([getTask(id), getTaskStats(id)])
    if (id !== props.id) return // 已經切到別的任務，丟掉晚到的回應
    task.value = t
    stats.value = s
    error.value = ''
  } catch (err) {
    if (!silent && id === props.id) error.value = (err as Error).message || '載入失敗'
  }
}

onMounted(() => load())
// 切到別的任務時（路由重用實例）先清掉舊資料再抓
watch(() => props.id, () => {
  task.value = undefined
  error.value = ''
  load()
})
useAutoRefresh(() => load(true), 30000)

const tab = computed(() => (route.name === 'task-logs' ? 'logs' : 'overview'))
function onTab(name: string | number) {
  router.push(name === 'logs' ? `/tasks/${props.id}/logs` : `/tasks/${props.id}`)
}
</script>

<template>
  <div v-if="task" class="page">
    <div class="page-head">
      <div class="title">
        <IconButton :icon="Back" label="返回" @click="router.back()" />
        <h1>{{ task.name }}</h1>
        <span class="mono muted" :title="task.id">{{ shortId(task.id) }}</span>
        <StatusTag :status="task.status" />
        <TaskKind :type="task.type" :method="task.method" />
      </div>
      <div class="toolbar">
        <el-button :icon="Edit" @click="router.push(`/tasks/${task.id}/edit`)">編輯</el-button>
        <el-button type="primary" :icon="VideoPlay" @click="runs.openFor(task)">立即執行</el-button>
      </div>
    </div>
    <div class="mono muted endpoint">
      {{ task.endpoint }}
      <span v-if="task.target_allowed === false" class="chip bad">目標不在允許清單，執行會失敗</span>
    </div>

    <el-tabs :model-value="tab" @tab-change="onTab">
      <el-tab-pane name="overview" label="概覽" />
      <el-tab-pane name="logs" label="執行紀錄" />
    </el-tabs>

    <router-view v-slot="{ Component }">
      <component :is="Component" :task="task" :stats="stats" />
    </router-view>
  </div>
  <LoadError v-else-if="error" :message="error" back="/tasks" back-label="回任務列表" @retry="load()" />
</template>

<style scoped>
.endpoint {
  margin-top: -8px;
  word-break: break-all;
}
.page :deep(.el-tabs__header) {
  margin: 0;
}
</style>
