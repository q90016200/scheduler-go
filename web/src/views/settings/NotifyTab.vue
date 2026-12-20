<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { getNotifyConfig, sendTestNotify } from '../../api/tasks'
import { useAuthStore } from '../../stores/auth'
import type { NotifyConfig } from '../../types'

const auth = useAuthStore()
const config = ref<NotifyConfig>()
const testing = ref(false)

onMounted(() => {
  getNotifyConfig()
    .then((c) => (config.value = c))
    .catch((e: Error) => ElMessage.error(e.message))
})

async function test() {
  testing.value = true
  try {
    await sendTestNotify()
    ElMessage.success('測試訊息已送出，請到 Telegram 確認')
  } catch (e) {
    ElMessage.error((e as Error).message)
  } finally {
    testing.value = false
  }
}
</script>

<template>
  <el-card header="Telegram 通知" style="max-width: 640px">
    <p v-if="config">
      狀態：
      <span class="chip" :class="config.telegram_configured ? 'ok' : 'bad'">
        {{ config.telegram_configured ? '已設定' : '尚未設定' }}
      </span>
    </p>
    <p class="muted" style="margin-top: 8px; line-height: 1.7">
      Bot token 與 chat id 只能在伺服器的 <code>.env</code>（<code>TELEGRAM_BOT_TOKEN</code>、<code>TELEGRAM_CHAT_ID</code>）設定，這裡不會顯示也不能修改。
      任務要在編輯頁把「失敗通知門檻」設成大於 0 才會發送：連續失敗達門檻時通知一次，恢復時再通知一次。
    </p>
    <el-button v-if="auth.isAdmin" style="margin-top: 12px" :loading="testing" :disabled="!config?.telegram_configured" @click="test">發送測試訊息</el-button>
  </el-card>
</template>
