<script setup lang="ts">
import ActiveRunsCard from '../components/ActiveRunsCard.vue'
import ExecutionLogList from '../components/ExecutionLogList.vue'
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>執行紀錄</h1></div>
    <ActiveRunsCard v-if="!$route.params.id" />
    <ExecutionLogList />
  </div>
</template>
