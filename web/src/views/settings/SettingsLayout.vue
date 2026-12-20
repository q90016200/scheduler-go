<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '../../stores/auth'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const tabs = computed(() => [
  ...(auth.isAdmin ? [{ to: 'users', label: '使用者' }] : []),
  { to: 'targets', label: '允許目標' },
  { to: 'notify', label: '通知' },
  { to: 'account', label: '帳號' },
])
const active = computed(() => String(route.path.split('/')[2] ?? 'account'))
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>設定</h1></div>
    <el-tabs :model-value="active" @tab-change="(n: string | number) => router.push(`/settings/${n}`)">
      <el-tab-pane v-for="t in tabs" :key="t.to" :name="t.to" :label="t.label" />
    </el-tabs>
    <router-view />
  </div>
</template>
