<script setup lang="ts">
// 整頁資料載入失敗（不存在、網路斷線…）：說明原因並給出路，不留空白頁
defineProps<{ message: string; back: string; backLabel: string }>()
defineEmits<{ retry: [] }>()
</script>

<template>
  <el-result icon="warning" title="無法顯示" :sub-title="message">
    <template #extra>
      <el-button @click="$emit('retry')">重試</el-button>
      <el-button type="primary" @click="$router.push(back)">{{ backLabel }}</el-button>
    </template>
  </el-result>
</template>
