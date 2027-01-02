<script setup lang="ts">
import { computed } from 'vue'
import { describeCron } from '../utils/cron'

const model = defineModel<string>({ required: true })
// valid：後端確認過目前的內容可以用。沒確認前不顯示說明，否則會替不能用的排程寫出看似正確的解釋
const props = defineProps<{ valid: boolean }>()

const presets = [
  { label: '每分鐘', value: '* * * * *' },
  { label: '每小時整點', value: '0 * * * *' },
  { label: '每天 00:00', value: '0 0 * * *' },
  { label: '每週一 00:00', value: '0 0 * * 1' },
  { label: '每月1號 00:00', value: '0 0 1 * *' },
]

const readable = computed(() => (props.valid ? describeCron(model.value) : ''))
</script>

<template>
  <div class="cron-input">
    <div class="cron-presets">
      <el-button
        v-for="preset in presets"
        :key="preset.value"
        size="small"
        @click="model = preset.value"
      >
        {{ preset.label }}
      </el-button>
    </div>
    <el-input v-model="model" placeholder="分 時 日 月 週，例如 0 0 * * *" />
    <div class="cron-readable">{{ readable }}</div>
  </div>
</template>

<style scoped>
.cron-input {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.cron-presets {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.cron-readable {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
</style>
