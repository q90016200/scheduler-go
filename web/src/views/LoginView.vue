<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useAuthStore } from '../stores/auth'
import { passkeyEnabled } from '../api/auth'
import { passkeyErrorMessage } from '../utils/passkey'

const router = useRouter()
const route = useRoute()
const auth = useAuthStore()
const loading = ref(false)

const form = reactive({
  user_name: '',
  password: '',
})
const code = ref('')
// 有設定 WEBAUTHN_* 且瀏覽器支援才顯示 passkey 按鈕（http 的非 localhost 網址瀏覽器不給用）
const showPasskey = ref(false)
onMounted(async () => {
  if (!window.PublicKeyCredential || !window.isSecureContext) return
  showPasskey.value = await passkeyEnabled().then((r) => r.enabled).catch(() => false)
})

async function handlePasskey() {
  loading.value = true
  try {
    await auth.loginWithPasskey()
    goNext()
  } catch (err) {
    ElMessage.error(passkeyErrorMessage(err, 'passkey 登入失敗'))
  } finally {
    loading.value = false
  }
}

// 只接受站內路徑，避免 ?redirect=https://evil 這種開放式轉址
function goNext() {
  const redirect = route.query.redirect
  router.push(typeof redirect === 'string' && redirect.startsWith('/') && !redirect.startsWith('//') ? redirect : '/')
}

async function run(fn: () => Promise<void>, fallback: string) {
  loading.value = true
  try {
    await fn()
  } catch (err) {
    ElMessage.error((err as Error).message || fallback)
  } finally {
    loading.value = false
  }
}

function handleLogin() {
  return run(async () => {
    await auth.login(form)
    form.password = ''
    if (auth.mfaState === 'need_enroll') router.push({ name: 'mfa-setup' })
    else if (auth.isLoggedIn) goNext()
    // need_mfa：留在這頁，畫面切到輸入驗證碼
  }, '登入失敗')
}

function handleVerify() {
  return run(async () => {
    await auth.verifyMfa(code.value.trim())
    goNext()
  }, '驗證失敗')
}

function backToPassword() {
  code.value = ''
  return run(() => auth.logout(), '登出失敗')
}
</script>

<template>
  <div class="login-page">
    <el-card class="login-card">
      <h2>排程管理系統登入</h2>
      <el-form v-if="auth.mfaState === 'need_mfa'" label-position="top" @submit.prevent="handleVerify">
        <p class="hint">請輸入驗證器 App 上的 6 位數驗證碼。手機不在身邊時，可以輸入備用碼。</p>
        <el-form-item label="驗證碼">
          <el-input v-model="code" autocomplete="one-time-code" placeholder="123456 或 xxxxx-xxxxx" autofocus />
        </el-form-item>
        <el-button type="primary" native-type="submit" :loading="loading" :disabled="!code.trim()" style="width: 100%">驗證</el-button>
        <el-button text style="width: 100%; margin: 8px 0 0" @click="backToPassword">用其他帳號登入</el-button>
      </el-form>
      <el-form v-else :model="form" label-position="top" @submit.prevent="handleLogin">
        <el-form-item label="使用者名稱">
          <el-input v-model="form.user_name" autocomplete="username" />
        </el-form-item>
        <el-form-item label="密碼">
          <el-input v-model="form.password" type="password" show-password autocomplete="current-password" />
        </el-form-item>
        <el-button type="primary" native-type="submit" :loading="loading" style="width: 100%">登入</el-button>
        <template v-if="showPasskey">
          <el-divider>或</el-divider>
          <el-button :loading="loading" style="width: 100%" @click="handlePasskey">用 passkey 登入</el-button>
        </template>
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
