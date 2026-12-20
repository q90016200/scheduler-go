<script setup lang="ts">
// 最近 N 次結果條：成功＝矮條、失敗＝高條（不只靠顏色），由舊到新；不足 10 筆左邊補空位
import { computed } from 'vue'
import type { ExecutionStatus } from '../types'

const props = withDefaults(defineProps<{ results?: ExecutionStatus[]; size?: 'sm' | 'lg'; slots?: number }>(), { size: 'sm', slots: 10 })

const cells = computed(() => {
  const r = (props.results ?? []).slice(-props.slots)
  return [...Array<ExecutionStatus | ''>(props.slots - r.length).fill(''), ...r]
})
const label = computed(() => {
  const r = props.results ?? []
  if (!r.length) return '尚無排程執行紀錄'
  return `最近 ${r.length} 次：${r.filter((x) => x === 'failed').length} 次失敗，${r.filter((x) => x === 'success').length} 次成功（由舊到新）`
})
</script>

<template>
  <span class="rbar" :class="size" role="img" :aria-label="label" :title="label">
    <i v-for="(c, i) in cells" :key="i" :class="c || 'empty'"></i>
  </span>
</template>

<style scoped>
.rbar {
  --h: 16px;
  display: inline-flex;
  align-items: flex-end;
  gap: 3px;
  height: var(--h);
}
.rbar.lg {
  --h: 40px;
  gap: 5px;
}
i {
  display: block;
  width: 5px;
  border-radius: 1px;
}
.lg i {
  width: 12px;
  border-radius: 2px;
}
.success {
  height: 40%;
  background: var(--ok);
}
.failed {
  height: 100%;
  background: var(--bad);
}
.empty {
  height: 2px;
  background: var(--line);
}
</style>
