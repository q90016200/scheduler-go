<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import type { FormInstance, FormRules } from 'element-plus'
import { changePassword, deletePasskey, listPasskeys, passkeyEnabled, passkeyRegisterBegin, passkeyRegisterFinish, regenerateRecoveryCodes } from '../../api/auth'
import { useAuthStore } from '../../stores/auth'
import MfaEnroll from '../../components/MfaEnroll.vue'
import RecoveryCodes from '../../components/RecoveryCodes.vue'
import ReauthDialog from '../../components/ReauthDialog.vue'
import type { Passkey, ReauthDTO } from '../../types'
import { createPasskey, passkeyErrorMessage } from '../../utils/passkey'
import { formatTime } from '../../utils/time'
import { confirmRun } from '../../utils/ui'

const auth = useAuthStore()
// 剩餘備用碼數量只在 /auth/me 有，進頁面時重新抓一次
onMounted(() => {
  auth.fetchMe()
  loadPasskeys()
})

// passkey：伺服器有設定、而且這個網址瀏覽器肯用（https 或 localhost）才顯示
const passkeySupported = !!window.PublicKeyCredential && window.isSecureContext
const passkeyOn = ref(false)
const passkeys = ref<Passkey[]>([])
const passkeyName = ref('')

async function loadPasskeys() {
  if (!passkeySupported) return
  try {
    passkeyOn.value = (await passkeyEnabled()).enabled
    if (passkeyOn.value) passkeys.value = await listPasskeys()
  } catch (err) {
    ElMessage.error((err as Error).message || '載入 passkey 失敗')
  }
}

async function addPasskey(dto: ReauthDTO) {
  reauthLoading.value = true
  try {
    const cred = await createPasskey(await passkeyRegisterBegin(dto))
    await passkeyRegisterFinish(passkeyName.value.trim(), cred)
    reauthVisible.value = false
    passkeyName.value = ''
    ElMessage.success('已新增 passkey，下次可以直接用它登入')
    await loadPasskeys()
  } catch (err) {
    ElMessage.error(passkeyErrorMessage(err, '新增 passkey 失敗'))
  } finally {
    auth.fetchMe() // 用備用碼確認身分會少一組，即使後面取消了
    reauthLoading.value = false
  }
}

// 完成、失敗、中途關掉都要重抓：備用碼可能用掉一組，也可能整批換新
function closeRebind() {
  rebindReauth.value = undefined
  auth.fetchMe()
}

const removePasskey = (p: Passkey) =>
  confirmRun(`刪除「${p.name}」後就不能再用它登入。`, '刪除 passkey', async () => {
    await deletePasskey(p.id)
    await loadPasskeys()
  }, '刪除失敗')
const formRef = ref<FormInstance>()
const saving = ref(false)
const form = reactive({ old_password: '', new_password: '', confirm: '' })

const rules: FormRules<typeof form> = {
  old_password: [{ required: true, message: '請輸入舊密碼', trigger: 'blur' }],
  new_password: [
    { required: true, message: '請輸入新密碼', trigger: 'blur' },
    { min: 10, max: 72, message: '密碼長度須為 10-72 字', trigger: 'blur' },
  ],
  confirm: [
    {
      validator: (_r, v, cb) => (v === form.new_password ? cb() : cb(new Error('兩次輸入的新密碼不一樣'))),
      trigger: 'blur',
    },
  ],
}

// 兩步驟驗證：重新產生備用碼 / 換手機重新綁定，都要先 ReauthDialog 確認身分
const reauthFor = ref<'codes' | 'rebind' | 'passkey'>()
const reauthVisible = ref(false)
const reauthLoading = ref(false)
const newCodes = ref<string[]>()
const rebindReauth = ref<ReauthDTO>()

function askReauth(kind: 'codes' | 'rebind' | 'passkey') {
  reauthFor.value = kind
  reauthVisible.value = true
}

async function handleReauth(dto: ReauthDTO) {
  if (reauthFor.value === 'passkey') return addPasskey(dto)
  if (reauthFor.value === 'rebind') {
    // MfaEnroll 會帶著這組 reauth 呼叫 enroll/start，後端在那裡驗證
    reauthVisible.value = false
    rebindReauth.value = dto
    return
  }
  reauthLoading.value = true
  try {
    newCodes.value = (await regenerateRecoveryCodes(dto)).recovery_codes
    reauthVisible.value = false
    auth.fetchMe()
  } catch (err) {
    ElMessage.error((err as Error).message || '產生備用碼失敗')
  } finally {
    reauthLoading.value = false
  }
}

function finishRebind() {
  rebindReauth.value = undefined
  ElMessage.success('已換成新的驗證器，舊手機上的設定可以刪除了')
}

async function handleSubmit() {
  if (!(await formRef.value?.validate().catch(() => false))) return
  saving.value = true
  try {
    await changePassword({ old_password: form.old_password, new_password: form.new_password })
    ElMessage.success('密碼已變更，其他裝置已登出')
    formRef.value?.resetFields()
  } catch (err) {
    ElMessage.error((err as Error).message || '變更密碼失敗')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="page">
    <p v-if="auth.user" class="muted">{{ auth.user.user_name }}{{ auth.isAdmin ? ' · 管理員' : '' }}</p>
    <el-card header="變更密碼" style="max-width: 480px">
      <el-form ref="formRef" :model="form" :rules="rules" label-width="110px" @submit.prevent="handleSubmit">
        <el-form-item label="舊密碼" prop="old_password">
          <el-input v-model="form.old_password" type="password" show-password autocomplete="current-password" />
        </el-form-item>
        <el-form-item label="新密碼" prop="new_password">
          <el-input v-model="form.new_password" type="password" show-password autocomplete="new-password" />
        </el-form-item>
        <el-form-item label="確認新密碼" prop="confirm">
          <el-input v-model="form.confirm" type="password" show-password autocomplete="new-password" />
        </el-form-item>
        <el-button type="primary" :loading="saving" native-type="submit">變更密碼</el-button>
      </el-form>
    </el-card>

    <el-card header="兩步驟驗證" style="max-width: 480px">
      <p>
        已啟用。剩餘備用碼：<b>{{ auth.user?.recovery_codes_left ?? '-' }}</b> 組
        <span v-if="(auth.user?.recovery_codes_left ?? 10) <= 2" class="chip bad">快用完了，請重新產生</span>
      </p>
      <el-button @click="askReauth('codes')">重新產生備用碼</el-button>
      <el-button @click="askReauth('rebind')">換手機重新綁定</el-button>
    </el-card>

    <el-card v-if="passkeyOn" header="Passkey" style="max-width: 480px">
      <p style="margin-top: 0; color: var(--el-text-color-secondary)">用指紋、Face ID 或裝置密碼登入，不用輸入密碼和驗證碼。</p>
      <el-table v-if="passkeys.length" :data="passkeys" size="small" style="margin-bottom: 12px">
        <el-table-column prop="name" label="名稱" />
        <el-table-column label="最後使用" width="160">
          <template #default="{ row }">{{ row.last_used_at ? formatTime(row.last_used_at) : '還沒用過' }}</template>
        </el-table-column>
        <el-table-column width="70">
          <template #default="{ row }">
            <el-button link type="danger" @click="removePasskey(row)">刪除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <div style="display: flex; gap: 8px">
        <el-input v-model="passkeyName" placeholder="名稱，如：我的 MacBook" maxlength="50" />
        <el-button type="primary" @click="askReauth('passkey')">新增 passkey</el-button>
      </div>
    </el-card>

    <ReauthDialog
      v-model="reauthVisible"
      :title="{ rebind: '換手機重新綁定', codes: '重新產生備用碼', passkey: '新增 passkey' }[reauthFor ?? 'codes']"
      :loading="reauthLoading"
      @submit="handleReauth"
    />
    <el-dialog :model-value="!!newCodes" title="新的備用碼" width="440px" append-to-body :close-on-click-modal="false" :close-on-press-escape="false" @close="newCodes = undefined">
      <RecoveryCodes v-if="newCodes" :codes="newCodes" />
      <p>舊的備用碼已經全部作廢。</p>
    </el-dialog>
    <el-dialog :model-value="!!rebindReauth" title="換手機重新綁定" width="480px" append-to-body :close-on-click-modal="false" :close-on-press-escape="false" @close="closeRebind">
      <MfaEnroll v-if="rebindReauth" :reauth="rebindReauth" @done="finishRebind" @failed="rebindReauth = undefined" />
    </el-dialog>
  </div>
</template>
