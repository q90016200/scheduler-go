<script setup lang="ts">
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import MfaEnroll from '../components/MfaEnroll.vue'
import { useAuthStore } from '../stores/auth'

const router = useRouter()
const auth = useAuthStore()

async function finish() {
  await auth.fetchMe()
  router.push('/')
}

async function backToLogin() {
  try {
    await auth.logout()
    router.push('/login')
  } catch (err) {
    ElMessage.error(`登出失敗：${(err as Error).message}`)
  }
}
</script>

<template>
  <div class="setup-page">
    <el-card class="setup-card">
      <h2>設定兩步驟驗證</h2>
      <p class="hint">這個系統要求所有帳號都使用兩步驟驗證。設定一次，之後登入時輸入手機上的 6 位數驗證碼即可。</p>
      <MfaEnroll @done="finish" @failed="backToLogin" />
      <el-button text class="back" @click="backToLogin">登出</el-button>
    </el-card>
  </div>
</template>

<style scoped>
.setup-page {
  display: flex;
  justify-content: center;
  align-items: center;
  min-height: 100vh;
  padding: 16px;
}
.setup-card {
  width: 480px;
  max-width: 100%;
}
.hint {
  color: var(--el-text-color-secondary);
}
.back {
  margin-top: 12px;
}
</style>
