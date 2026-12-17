<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { checkInvite } from '../api/auth'
import { useAuthStore } from '../stores/auth'

const router = useRouter()
const auth = useAuthStore()

// token 放在 # 後面：瀏覽器不會把它送給伺服器，也就不會進存取 log
const token = new URLSearchParams(location.hash.slice(1)).get('token') ?? ''
const userName = ref('')
const error = ref('')
const loading = ref(false)
const form = reactive({ password: '', confirm: '' })

onMounted(async () => {
  if (!token) {
    error.value = '連結不完整，請向管理員確認'
    return
  }
  try {
    userName.value = (await checkInvite(token)).user_name
  } catch (err) {
    error.value = (err as Error).message || '邀請連結無效或已過期'
  }
})

async function handleSubmit() {
  if (form.password.length < 10) return ElMessage.error('密碼至少 10 個字')
  if (form.password !== form.confirm) return ElMessage.error('兩次輸入的密碼不一樣')
  loading.value = true
  try {
    await auth.acceptInvite({ token, password: form.password })
    history.replaceState(null, '', location.pathname) // 用過的 token 不要留在網址列
    router.push({ name: 'mfa-setup' })
  } catch (err) {
    ElMessage.error((err as Error).message || '建立帳號失敗')
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="login-page">
    <el-card class="login-card">
      <h2>建立帳號</h2>
      <el-result v-if="error" icon="warning" :sub-title="error">
        <template #extra>
          <el-button @click="router.push('/login')">前往登入</el-button>
        </template>
      </el-result>
      <el-form v-else-if="userName" label-position="top" @submit.prevent="handleSubmit">
        <p class="hint">設定密碼後，下一步要綁定手機驗證器（兩步驟驗證）。</p>
        <el-form-item label="使用者名稱">
          <el-input :model-value="userName" disabled autocomplete="username" />
        </el-form-item>
        <el-form-item label="密碼（10-72 字）">
          <el-input v-model="form.password" type="password" show-password autocomplete="new-password" />
        </el-form-item>
        <el-form-item label="再輸入一次">
          <el-input v-model="form.confirm" type="password" show-password autocomplete="new-password" />
        </el-form-item>
        <el-button type="primary" native-type="submit" :loading="loading" style="width: 100%">建立帳號</el-button>
      </el-form>
    </el-card>
  </div>
</template>

<style scoped>
.login-page {
  display: flex;
  justify-content: center;
  align-items: center;
  min-height: 100vh;
}
.login-card {
  width: 360px;
}
.hint {
  margin-top: 0;
  color: var(--el-text-color-secondary);
}
</style>
