<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ status: string }>()

// [樣式, 文字, 符號]；符號讓成功/失敗不只靠顏色分辨
const statusMap: Record<string, [string, string, string]> = {
  enabled: ['ok', '啟用', ''],
  disabled: ['', '停用', ''],
  success: ['ok', '成功', '✓ '],
  failed: ['bad', '失敗', '✕ '],
}
const info = computed(() => statusMap[props.status] ?? ['', props.status, ''])
</script>

<template>
  <span class="chip" :class="info[0]"><span aria-hidden="true">{{ info[2] }}</span>{{ info[1] }}</span>
</template>
