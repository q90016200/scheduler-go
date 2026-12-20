<script setup lang="ts">
import ExecutionLogList from '../../components/ExecutionLogList.vue'
import type { Task } from '../../types'

defineProps<{ task: Task }>()
</script>

<template>
  <ExecutionLogList :task-id="task.id" />
</template>
