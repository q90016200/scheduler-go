<script setup lang="ts">
// 立即執行抽屜用的精簡表格：寬度要塞得進抽屜，失敗原因不用捲動就看得到
import { useRouter } from 'vue-router'
import { View } from '@element-plus/icons-vue'
import StatusTag from './StatusTag.vue'
import IconButton from './IconButton.vue'
import { formatTime } from '../utils/time'
import type { ExecutionLog } from '../types'

defineProps<{ logs: ExecutionLog[] }>()
const router = useRouter()
</script>

<template>
  <el-table :data="logs" style="width: 100%">
    <el-table-column type="expand" width="36">
      <template #default="{ row }">
        <div style="padding: 0 16px 16px">
          <p><strong>輸出</strong></p>
          <pre style="background: var(--el-fill-color-light); padding: 8px; border-radius: 4px">{{ row.output || '(無)' }}</pre>
          <template v-if="row.error_message">
            <p><strong>錯誤訊息</strong></p>
            <pre style="color: var(--el-color-danger)">{{ row.error_message }}</pre>
          </template>
        </div>
      </template>
    </el-table-column>
    <el-table-column label="狀態" width="92">
      <template #default="{ row }"><StatusTag :status="row.status" /></template>
    </el-table-column>
    <el-table-column label="輸出 / 錯誤" min-width="170">
      <template #default="{ row }">
        <div class="result" :class="{ err: row.error_message }">{{ row.error_message || row.output || '-' }}</div>
      </template>
    </el-table-column>
    <el-table-column label="嘗試" width="86">
      <template #default="{ row }">第 {{ row.attempt_number }} 次{{ row.is_final_attempt ? '' : '（重試中）' }}</template>
    </el-table-column>
    <el-table-column prop="started_at" label="開始時間" width="110">
      <template #default="{ row }">{{ formatTime(row.started_at) }}</template>
    </el-table-column>
    <el-table-column label="操作" width="60">
      <template #default="{ row }">
        <IconButton :icon="View" label="詳情" @click="router.push(`/executions/${row.id}`)" />
      </template>
    </el-table-column>
  </el-table>
</template>

<style scoped>
.result {
  display: -webkit-box;
  overflow: hidden;
  overflow-wrap: anywhere;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 3;
}
.err {
  color: var(--el-color-danger);
}
</style>
