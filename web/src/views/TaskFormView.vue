<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { Back, Delete, Plus } from '@element-plus/icons-vue'
import CronInput from '../components/CronInput.vue'
import IconButton from '../components/IconButton.vue'
import StatusSwitch from '../components/StatusSwitch.vue'
import SignFields from '../components/SignFields.vue'
import LoadError from '../components/LoadError.vue'
import { useDebounced } from '../composables/useDebounced'
import { useLeaveGuard } from '../composables/useLeaveGuard'
import { emptySign, headerRowsError } from '../utils/sign'
import { checkTarget } from '../api/allowedTargets'
import { listAllTaskGroups } from '../api/taskGroups'
import { createTask, getNotifyConfig, getTask, previewCron, sendTestNotify, updateTask } from '../api/tasks'
import { useAuthStore } from '../stores/auth'
import { formatTime, zoneLabel } from '../utils/time'
import { shortId } from '../utils/id'
import type { NotifyConfig, Task, TaskGroup, TaskWriteDTO } from '../types'

const props = defineProps<{ id?: string }>()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const groups = ref<TaskGroup[]>([])
const formRef = ref<FormInstance>()
const notifyConfig = ref<NotifyConfig>()
const loaded = ref(!props.id)
const saving = ref(false)
const original = ref<Task>()

const browserZone = Intl.DateTimeFormat().resolvedOptions().timeZone

const HTTP_METHODS = ['GET', 'POST', 'PUT', 'DELETE', 'PATCH']

// 從任務列表選了群組再按「新增任務」時，預設帶入該群組
const presetGroup = typeof route.query.group === 'string' && route.query.group !== 'none' ? route.query.group : null

const form = reactive<TaskWriteDTO>({
  group_id: presetGroup,
  name: '',
  description: '',
  schedule: '',
  type: 'http',
  endpoint: '',
  method: 'GET',
  payload: '',
  status: 'disabled',
  retry_count: 0,
  retry_delay_ms: 0,
  timeout_seconds: 10,
  headers: '{}',
  success_status_codes: '',
  notify_fail_threshold: 0,
  sign_mode: 'group',
})
const sign = ref(emptySign())

// headers 用 key-value 列表編輯，送出時再序列化成 JSON 字串；已存的值是 ******，不改就原樣送回，後端換回舊值
function parseHeaderRows(raw?: string) {
  if (!raw) return []
  try {
    return Object.entries(JSON.parse(raw) as Record<string, string>).map(([key, value]) => ({ key, value: String(value) }))
  } catch {
    return []
  }
}
const headerRows = ref<{ key: string; value: string }[]>([])

// 編輯時 type 的初始值不該觸發「換類型就重設 method」
let skipTypeReset = false
watch(
  () => form.type,
  (type) => {
    if (skipTypeReset) return (skipTypeReset = false)
    form.method = type === 'http' ? 'GET' : ''
  },
)

// 和剛打開時比較，內容有變才問要不要離開
const snapshot = () => JSON.stringify([form, sign.value, headerRows.value])
let saved = snapshot()
useLeaveGuard(() => snapshot() !== saved)

const loadError = ref('')
onMounted(() => {
  listAllTaskGroups().then((g) => (groups.value = g)).catch((e: Error) => ElMessage.error(e.message))
  getNotifyConfig().then((c) => (notifyConfig.value = c)).catch(() => {})
  loadTask()
})

async function loadTask() {
  if (!props.id) return
  loadError.value = ''
  try {
    const t = await getTask(props.id)
    original.value = t
    skipTypeReset = t.type !== form.type
    Object.assign(form, {
      group_id: t.group_id,
      name: t.name,
      description: t.description,
      schedule: t.schedule,
      type: t.type,
      endpoint: t.endpoint,
      method: t.method,
      payload: t.payload,
      status: t.status,
      retry_count: t.retry_count,
      retry_delay_ms: t.retry_delay_ms,
      timeout_seconds: t.timeout_seconds,
      headers: t.headers,
      success_status_codes: t.success_status_codes,
      notify_fail_threshold: t.notify_fail_threshold,
      sign_mode: t.sign_mode || 'group',
    })
    if (t.sign_mode === 'custom') sign.value = { ...t.sign }
    headerRows.value = parseHeaderRows(t.headers)
    await nextTick() // 等 type 的 watcher 跑完
    saved = snapshot()
    loaded.value = true
  } catch (e) {
    loadError.value = (e as Error).message || '載入失敗'
  }
}

// 停止輸入 500ms 後的即時檢查：endpoint 是否在允許清單、cron 的下 5 次
const target = reactive<{ state: 'idle' | 'checking' | 'ok' | 'bad'; error: string }>({ state: 'idle', error: '' })
async function runCheck() {
  const type = form.type
  const endpoint = form.endpoint.trim()
  if (!endpoint) return (target.state = 'idle')
  target.state = 'checking'
  try {
    const r = await checkTarget({ type, endpoint })
    if (type !== form.type || endpoint !== form.endpoint.trim()) return // 回來時輸入已經變了
    target.state = r.allowed ? 'ok' : 'bad'
    target.error = r.error
  } catch {
    target.state = 'idle'
  }
}
useDebounced(() => [form.type, form.endpoint.trim()], runCheck, 500)
// 去別的分頁加好允許目標再回來時重查
const recheck = () => document.hidden || target.state !== 'bad' || runCheck()
window.addEventListener('focus', recheck)
document.addEventListener('visibilitychange', recheck)
onBeforeUnmount(() => {
  window.removeEventListener('focus', recheck)
  document.removeEventListener('visibilitychange', recheck)
})
watch(() => form.endpoint, () => form.endpoint.trim() && (target.state = 'checking'))

// schedule = 這個結果是哪一段輸入的；和目前輸入不同代表還在算
const preview = reactive<{ schedule: string; next: number[]; error: string }>({ schedule: '', next: [], error: '' })
const previewReady = computed(() => preview.schedule === form.schedule.trim())
useDebounced(
  () => form.schedule.trim(),
  async (schedule) => {
    if (!schedule) return Object.assign(preview, { schedule, next: [], error: '' })
    try {
      const { next } = await previewCron(schedule)
      if (schedule === form.schedule.trim()) Object.assign(preview, { schedule, next, error: next.length ? '' : '這個排程永遠不會執行（例如 2 月 30 日）' })
    } catch (e) {
      if (schedule === form.schedule.trim()) Object.assign(preview, { schedule, next: [], error: (e as Error).message })
    }
  },
  500,
)
const testing = ref(false)
async function handleTestNotify() {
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

const rules: FormRules<TaskWriteDTO> = {
  name: [{ required: true, message: '請輸入名稱', trigger: 'blur' }],
  schedule: [{ required: true, message: '請輸入排程 (cron)', trigger: 'blur' }],
  endpoint: [{ required: true, message: '請輸入 Endpoint', trigger: 'blur' }],
  method: [
    {
      required: true,
      validator: (_rule, value: string, callback) => {
        if (!value) return callback(new Error('請輸入 Method'))
        if (form.type === 'http' && !HTTP_METHODS.includes(value)) return callback(new Error(`Method 必須是 ${HTTP_METHODS.join('/')} 其中之一`))
        if (form.type === 'rpc' && !/^[\w.]+\/\w+$/.test(value)) return callback(new Error('Method 格式須為 package.Service/MethodName'))
        callback()
      },
      trigger: ['blur', 'change'],
    },
  ],
  payload: [
    {
      validator: (_rule, value: string, callback) => {
        if (!value.trim()) return callback()
        try {
          JSON.parse(value)
          callback()
        } catch {
          callback(new Error('Payload 必須是合法的 JSON 字串'))
        }
      },
      trigger: 'blur',
    },
  ],
}

const headerError = computed(() => headerRowsError(headerRows.value, form.type === 'http'))
const signRef = ref<InstanceType<typeof SignFields>>()

async function handleSubmit() {
  if (!(await formRef.value?.validate().catch(() => false))) return
  const customSign = form.type === 'http' && form.sign_mode === 'custom'
  const invalid = headerError.value || (customSign && signRef.value?.error)
  if (invalid) return ElMessage.error(invalid)
  const headers = Object.fromEntries(headerRows.value.filter((r) => r.key.trim()).map((r) => [r.key.trim(), r.value]))
  const payload: TaskWriteDTO = { ...form, headers: JSON.stringify(headers), sign: customSign ? sign.value : undefined }
  if (original.value) {
    payload.updated_at = original.value.updated_at
    if (form.status === original.value.status) payload.status = undefined // 沒動狀態就不送，維持現況
  }
  // rpc 不簽名
  if (form.type !== 'http') payload.sign_mode = 'none'
  saving.value = true
  try {
    const t = props.id ? await updateTask(props.id, payload) : await createTask(payload)
    ElMessage.success(props.id ? '任務已更新' : '任務已建立')
    saved = snapshot()
    router.replace(`/tasks/${t.id ?? props.id}`) // 取代表單那一頁，詳情按「返回」才不會又回到表單
  } catch (err) {
    ElMessage.error((err as Error).message || '儲存失敗')
  } finally {
    saving.value = false
  }
}

const groupSignHint = computed(() => {
  const g = groups.value.find((x) => x.id === form.group_id)
  if (!g) return '這個任務沒有群組，所以不會簽名。'
  return g.sign?.secret ? `使用群組「${g.name}」的簽名設定。` : `群組「${g.name}」還沒設定簽名（由管理員設定），所以不會簽名。`
})

const title = computed(() => (original.value ? `編輯任務：${original.value.name} ${shortId(original.value.id)}` : '新增任務'))
</script>

<template>
  <div class="page">
    <div class="page-head">
      <div class="title">
        <IconButton :icon="Back" label="返回" @click="router.back()" />
        <h1>{{ title }}</h1>
      </div>
      <div class="toolbar">
        <el-button @click="router.back()">取消</el-button>
        <el-button type="primary" :loading="saving" :disabled="!loaded" @click="handleSubmit">儲存</el-button>
      </div>
    </div>

    <LoadError v-if="loadError" :message="loadError" back="/tasks" back-label="回任務列表" @retry="loadTask" />
    <el-form v-if="loaded" ref="formRef" :model="form" :rules="rules" label-width="110px" class="form" @submit.prevent="handleSubmit">
      <el-card header="基本">
        <el-form-item label="名稱" prop="name"><el-input v-model="form.name" maxlength="100" /></el-form-item>
        <el-form-item label="描述"><el-input v-model="form.description" type="textarea" /></el-form-item>
        <el-form-item label="群組">
          <el-select v-model="form.group_id" clearable placeholder="不選擇群組">
            <el-option v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="狀態"><StatusSwitch v-model="form.status" /></el-form-item>
      </el-card>

      <el-card header="目標">
        <el-form-item label="類型" required>
          <el-radio-group v-model="form.type">
            <el-radio value="http">HTTP</el-radio>
            <el-radio value="rpc">RPC</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="Endpoint" prop="endpoint">
          <el-input v-model="form.endpoint" :placeholder="form.type === 'http' ? 'https://example.com/api/...' : 'host:port'" />
          <div class="field-hint" aria-live="polite">
            <span v-if="target.state === 'checking'">檢查中…</span>
            <span v-else-if="target.state === 'ok'" class="chip ok">✓ 在允許清單上</span>
            <span v-else-if="target.state === 'bad'" class="chip bad">✕ 不允許：{{ target.error || '不在允許清單上' }}</span>
            <template v-if="target.state === 'bad' && target.error.includes('允許')">
              <router-link v-if="auth.isAdmin" to="/settings/targets" target="_blank">去加入允許目標</router-link>
              <span v-else>請管理員到「設定 → 允許目標」加入</span>（加好後回到這頁會自動重新檢查）
            </template>
            <span v-if="target.state === 'idle'">只能填 <router-link to="/settings/targets" target="_blank">允許目標</router-link> 清單上的主機。</span>
          </div>
        </el-form-item>
        <el-form-item label="Method" prop="method">
          <el-select v-if="form.type === 'http'" v-model="form.method">
            <el-option v-for="m in HTTP_METHODS" :key="m" :label="m" :value="m" />
          </el-select>
          <el-input v-else v-model="form.method" placeholder="package.Service/MethodName" />
        </el-form-item>
        <el-form-item label="Payload" prop="payload">
          <el-input v-model="form.payload" type="textarea" :rows="4" placeholder='{"key":"value"}' class="mono" />
        </el-form-item>
        <el-form-item label="自訂 Headers">
          <div v-for="(row, index) in headerRows" :key="index" class="header-row">
            <el-input v-model="row.key" placeholder="Key，如 Authorization" aria-label="Header 名稱" />
            <el-input v-model="row.value" placeholder="Value" aria-label="Header 值" />
            <IconButton :icon="Delete" label="移除這個 Header" @click="headerRows.splice(index, 1)" />
          </div>
          <el-button :icon="Plus" @click="headerRows.push({ key: '', value: '' })">新增 Header</el-button>
          <div v-if="headerError" class="field-hint" style="width: 100%" role="alert"><span class="chip bad">{{ headerError }}</span></div>
          <div v-if="id" class="field-hint">已存的值會顯示成 ******（不會傳到瀏覽器），不改就沿用原本的值；目標換了主機、埠號或協定時要重新填。</div>
        </el-form-item>
      </el-card>

      <el-card v-if="form.type === 'http'" header="簽名">
        <el-form-item label="簽名">
          <el-radio-group v-model="form.sign_mode">
            <el-radio value="group">跟群組</el-radio>
            <el-radio value="custom">自己設</el-radio>
            <el-radio value="none">不簽名</el-radio>
          </el-radio-group>
          <div v-if="form.sign_mode === 'group'" class="field-hint" style="width: 100%">{{ groupSignHint }}</div>
        </el-form-item>
        <SignFields v-if="form.sign_mode === 'custom'" ref="signRef" v-model="sign" :method="form.method" :endpoint="form.endpoint" :payload="form.payload" />
      </el-card>

      <el-card header="排程">
        <el-form-item label="排程 (cron)" prop="schedule"><CronInput v-model="form.schedule" :valid="previewReady && preview.next.length > 0" />
          <div v-if="auth.user?.timezone" class="field-hint" style="width: 100%">
            排程以 {{ zoneLabel(auth.user.timezone) }} 時間計算；要用別的時區，在前面加 <code>CRON_TZ=Asia/Tokyo </code>
            <template v-if="browserZone !== auth.user.timezone">。畫面上的時間是你電腦的時區（{{ browserZone }}）</template>
          </div>
        </el-form-item>
        <el-form-item label="接下來 5 次">
          <span v-if="!previewReady" class="muted">計算中…</span>
          <ol v-else-if="preview.next.length" class="next">
            <li v-for="t in preview.next" :key="t" class="mono num">{{ formatTime(t) }}</li>
          </ol>
          <span v-else-if="preview.error" class="chip bad">{{ preview.error }}</span>
          <span v-else class="muted">輸入 cron 後顯示</span>
        </el-form-item>
      </el-card>

      <el-card header="重試與逾時">
        <el-form-item label="失敗重試">
          <el-input-number v-model="form.retry_count" :min="0" :max="5" />
          <span class="hint">次，間隔</span>
          <el-input-number v-model="form.retry_delay_ms" :min="0" :max="30000" :step="500" />
          <span class="hint">毫秒</span>
        </el-form-item>
        <el-form-item label="逾時秒數"><el-input-number v-model="form.timeout_seconds" :min="1" :max="120" /></el-form-item>
      </el-card>

      <el-card header="通知與成功條件">
        <el-form-item label="失敗通知">
          <div>
            <el-input-number v-model="form.notify_fail_threshold" :min="0" :max="20" />
            <span class="hint">連續失敗達此次數發 Telegram 通知（恢復時再通知一次），0 表示不通知</span>
            <el-button v-if="auth.isAdmin" link type="primary" :loading="testing" @click="handleTestNotify">發送測試訊息</el-button>
          </div>
          <div v-if="notifyConfig && form.notify_fail_threshold > 0 && !notifyConfig.telegram_configured" style="width: 100%">
            <span class="chip bad">Telegram 尚未設定，通知不會送出</span>
          </div>
        </el-form-item>
        <el-form-item v-if="form.type === 'http'" label="成功狀態碼" prop="success_status_codes">
          <el-input v-model="form.success_status_codes" placeholder="如 200,201,2xx" style="max-width: 260px" class="mono" />
          <span class="hint">留空則 HTTP 400 以下皆視為成功</span>
        </el-form-item>
      </el-card>
    </el-form>
  </div>
</template>

<style scoped>
.form {
  display: grid;
  gap: 16px;
  max-width: 860px;
}
.header-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr) auto;
  gap: 8px;
  width: 100%;
  margin-bottom: 8px;
}
.hint {
  margin: 0 8px;
  color: var(--mute);
  font-size: 13px;
}
.next {
  margin: 0;
  padding-left: 20px;
}
</style>
