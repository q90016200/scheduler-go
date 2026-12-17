<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { confirmMfaEnroll, startMfaEnroll } from '../api/auth'
import RecoveryCodes from './RecoveryCodes.vue'
import type { EnrollInfo, ReauthDTO } from '../types'

// reauth：已登入的人換手機重新綁定時帶（密碼 + 目前驗證碼）；第一次綁定不用
const props = defineProps<{ reauth?: ReauthDTO }>()
const emit = defineEmits<{ done: []; failed: [] }>()

const info = ref<EnrollInfo>()
const code = ref('')
const confirming = ref(false)
const recoveryCodes = ref<string[]>()

onMounted(async () => {
  try {
    info.value = await startMfaEnroll(props.reauth)
  } catch (err) {
    ElMessage.error((err as Error).message || '無法產生驗證器設定')
    emit('failed')
  }
})

async function confirm() {
  if (!/^\d{6}$/.test(code.value.trim())) {
    ElMessage.warning('請輸入 App 上的 6 位數驗證碼')
    return
  }
  confirming.value = true
  try {
    const res = await confirmMfaEnroll(code.value.trim())
    recoveryCodes.value = res.recovery_codes
  } catch (err) {
    ElMessage.error((err as Error).message || '綁定失敗')
  } finally {
    confirming.value = false
  }
}
</script>

<template>
  <div v-if="recoveryCodes" class="enroll">
    <p class="ok">✅ 綁定完成</p>
    <RecoveryCodes :codes="recoveryCodes" />
    <el-button type="primary" @click="emit('done')">我已經存好備用碼</el-button>
  </div>
  <div v-else-if="info" class="enroll">
    <ol class="steps">
      <li>在手機安裝驗證器 App（Google Authenticator、Microsoft Authenticator、1Password 等）。</li>
      <li>
        用 App 掃描下面的 QR code。
        <div class="qr"><img :src="info.qr_code" alt="兩步驟驗證 QR code" width="200" height="200" /></div>
        <details>
          <summary>沒辦法掃描？手動輸入金鑰</summary>
          <code class="secret">{{ info.secret }}</code>
        </details>
      </li>
      <li>
        輸入 App 上顯示的 6 位數驗證碼：
        <form class="code-row" @submit.prevent="confirm">
          <el-input v-model="code" inputmode="numeric" autocomplete="one-time-code" maxlength="6" placeholder="123456" style="width: 140px" />
          <el-button type="primary" native-type="submit" :loading="confirming">確認綁定</el-button>
        </form>
      </li>
    </ol>
  </div>
  <div v-else v-loading="true" style="min-height: 120px"></div>
</template>

<style scoped>
.enroll {
  display: grid;
  gap: 12px;
}
.steps {
  display: grid;
  gap: 14px;
  margin: 0;
  padding-left: 20px;
}
.qr {
  margin: 8px 0;
  padding: 8px;
  background: #fff;
  width: fit-content;
  border-radius: 8px;
}
.secret {
  display: block;
  margin-top: 6px;
  word-break: break-all;
  user-select: all;
}
.code-row {
  display: flex;
  gap: 8px;
  margin-top: 6px;
}
.ok {
  margin: 0;
  font-weight: 600;
}
</style>
