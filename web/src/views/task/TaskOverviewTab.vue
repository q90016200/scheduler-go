<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import ResultBar from '../../components/ResultBar.vue'
import { previewCron } from '../../api/tasks'
import { describeCron } from '../../utils/cron'
import { formatMs, formatTime } from '../../utils/time'
import type { Task, TaskStats } from '../../types'

const props = defineProps<{ task: Task; stats?: TaskStats }>()
const next = ref<number[]>([])
const recentCount = computed(() => props.task.recent_results?.length ?? 0) // 0 = 排程還沒跑過，成功率不能顯示 0%

watch(
  // next_run_at 變了代表剛跑過一次，清單也要往後移
  () => [props.task.schedule, props.task.next_run_at] as const,
  ([s]) =>
    previewCron(s)
      .then((r) => (next.value = r.next))
      .catch(() => (next.value = [])),
  { immediate: true },
)
</script>

<template>
  <div class="page">
    <div v-if="stats" class="kpis">
      <div class="kpi">
        <span class="label">近 30 天成功率</span>
        <span class="value">{{ recentCount ? `${stats.success_rate_30d.toFixed(1)}%` : '-' }}</span>
      </div>
      <div class="kpi">
        <span class="label">近 30 天平均耗時</span>
        <span class="value">{{ stats.avg_duration_ms_30d == null ? '-' : formatMs(stats.avg_duration_ms_30d) }}</span>
      </div>
      <div class="kpi" :class="{ alert: stats.recent_fail_count > 0 }">
        <span class="label">最近 10 次排程失敗</span>
        <span class="value">{{ stats.recent_fail_count }} / {{ recentCount }}</span>
      </div>
      <div class="kpi" :class="{ alert: task.consecutive_failures > 0 }">
        <span class="label">目前連續失敗</span>
        <span class="value">{{ task.consecutive_failures }}</span>
      </div>
    </div>

    <div class="two">
      <el-card header="最近 10 次結果">
        <ResultBar :results="task.recent_results" size="lg" />
        <p class="muted" style="margin-top: 8px">由舊到新；矮條成功、高條失敗。只計排程觸發的最終結果。</p>
      </el-card>
      <el-card header="接下來 5 次執行">
        <ol v-if="task.status === 'enabled' && next.length" class="next">
          <li v-for="t in next" :key="t" class="mono num">{{ formatTime(t) }}</li>
        </ol>
        <p v-else class="muted">{{ task.status === 'enabled' ? '無法計算' : '任務已停用，不會排程' }}</p>
      </el-card>
    </div>

    <el-card header="設定摘要">
      <el-descriptions :column="2" border>
        <el-descriptions-item label="群組">{{ task.group?.name ?? '-' }}</el-descriptions-item>
        <el-descriptions-item label="下次執行"><span class="mono num">{{ formatTime(task.next_run_at) }}</span></el-descriptions-item>
        <el-descriptions-item label="排程 (cron)" :span="2">
          <span class="mono">{{ task.schedule }}</span>
          <span class="muted">　{{ describeCron(task.schedule) }}</span>
        </el-descriptions-item>
        <el-descriptions-item label="重試">{{ task.retry_count }} 次，間隔 <span class="mono">{{ task.retry_delay_ms }}</span> ms</el-descriptions-item>
        <el-descriptions-item label="逾時"><span class="mono">{{ task.timeout_seconds }}</span> 秒</el-descriptions-item>
        <el-descriptions-item label="失敗通知門檻">{{ task.notify_fail_threshold || '不通知' }}</el-descriptions-item>
        <el-descriptions-item label="成功狀態碼"><span class="mono">{{ task.success_status_codes || '預設（400 以下）' }}</span></el-descriptions-item>
        <el-descriptions-item label="描述" :span="2">{{ task.description || '-' }}</el-descriptions-item>
        <el-descriptions-item label="Payload" :span="2"><pre>{{ task.payload || '-' }}</pre></el-descriptions-item>
        <el-descriptions-item label="建立">{{ task.created_by || '-' }} · {{ formatTime(task.created_at) }}</el-descriptions-item>
        <el-descriptions-item label="更新">{{ task.updated_by || '-' }} · {{ formatTime(task.updated_at) }}</el-descriptions-item>
      </el-descriptions>
    </el-card>
  </div>
</template>

<style scoped>
.two {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
  gap: 12px;
}
.next {
  margin: 0;
  padding-left: 20px;
  display: grid;
  gap: 2px;
}
</style>
