<script setup lang="ts">
// 立即執行抽屜：掛在 App.vue 一份，狀態都在 stores/runs.ts，所以換頁不會中斷輪詢
import { computed, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import ExecutionLogTable from './ExecutionLogTable.vue'
import { MAX_POLL_FAILURES, useRunsStore } from '../stores/runs'
import { shortId } from '../utils/id'

const runs = useRunsStore()
const form = reactive({ repeat: 1, intervalMs: 1000 })
const submitting = ref(false)

const entry = computed(() => runs.current)
const progressStatus = computed(() => {
  const e = entry.value
  if (!e) return undefined
  if (e.lostContact) return 'warning'
  if (e.failed) return 'exception'
  return e.finished ? 'success' : undefined
})
const completed = computed(() => entry.value?.completed ?? 0)
const percent = computed(() => (entry.value ? Math.min(100, Math.round((completed.value / entry.value.repeat) * 100)) : 0))

async function submit() {
  if (!runs.drawerTask) return
  submitting.value = true
  try {
    await runs.start(runs.drawerTask, { repeat: form.repeat, interval_ms: form.intervalMs })
  } catch (err) {
    ElMessage.error((err as Error).message || '觸發執行失敗')
  } finally {
    submitting.value = false
  }
}

async function cancel() {
  if (!entry.value) return
  try {
    await runs.cancel(entry.value.batchId)
    ElMessage.success('已送出取消，進行中的呼叫會中斷、剩下的次數不再執行')
  } catch (err) {
    ElMessage.error((err as Error).message || '取消失敗')
  }
}
</script>

<template>
  <el-drawer
    :model-value="runs.drawerOpen"
    :title="runs.drawerTask ? `立即執行：${runs.drawerTask.name} ${shortId(runs.drawerTask.id)}` : '立即執行'"
    size="min(640px, 100vw)"
    :close-on-click-modal="false"
    @update:model-value="(v: boolean) => !v && runs.closeDrawer()"
  >
    <el-alert
      type="warning"
      show-icon
      :closable="false"
      style="margin-bottom: 12px"
      title="立即執行不會與排程互斥：若排程時間到會同時執行，請避免對不可重複執行的任務使用。"
    />
    <template v-if="!entry">
      <el-form label-width="100px" @submit.prevent="submit">
        <el-form-item label="重複次數">
          <el-input-number v-model="form.repeat" :min="1" :max="1000" />
        </el-form-item>
        <el-form-item label="呼叫間隔">
          <el-input-number v-model="form.intervalMs" :min="100" :max="60000" :step="100" />
          <span class="muted" style="margin-left: 8px">毫秒</span>
        </el-form-item>
      </el-form>
      <p class="muted">呼叫之間共等待約 {{ Math.round(((form.repeat - 1) * form.intervalMs) / 1000) }} 秒，另外加上每次呼叫實際花費的時間。</p>
    </template>

    <template v-else>
      <el-progress :percentage="percent" :status="progressStatus" />
      <el-alert
        v-if="entry.lostContact"
        type="warning"
        :closable="false"
        style="margin-top: 12px"
        :title="`已連續 ${MAX_POLL_FAILURES} 秒無法取得批次進度，停止更新。批次可能仍在後端執行，請稍後到執行紀錄查看。`"
      />
      <p style="margin: 12px 0" class="num">已收到 {{ completed }} / {{ entry.repeat }} 筆執行結果<span v-if="entry.failed" class="chip bad" style="margin-left: 8px">失敗 {{ entry.failed }} 筆</span></p>
      <p v-if="entry.completed > entry.logs.length" class="muted" style="margin-bottom: 8px">僅顯示最新 {{ entry.logs.length }} 筆，完整紀錄請到執行紀錄頁查看。</p>
      <ExecutionLogTable :logs="[...entry.logs].reverse()" />
      <p class="muted" style="margin-top: 12px">關閉抽屜不會停止尚未執行的次數，需按「取消批次」；進行中的批次會顯示在側欄上方。</p>
    </template>

    <template #footer>
      <template v-if="!entry">
        <el-button @click="runs.closeDrawer()">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submit">立即執行</el-button>
      </template>
      <template v-else>
        <el-button v-if="!entry.finished && !entry.lostContact" type="danger" :loading="entry.cancelling" @click="cancel">取消批次</el-button>
        <el-button type="primary" @click="runs.closeDrawer()">關閉</el-button>
      </template>
    </template>
  </el-drawer>
</template>
