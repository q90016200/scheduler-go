<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useAuthStore } from '../../stores/auth'
import { ElMessage } from 'element-plus'
import { Delete, Edit, Key, Lock, Message, Plus, Refresh } from '@element-plus/icons-vue'
import UserForm from '../../components/UserForm.vue'
import IconButton from '../../components/IconButton.vue'
import StatusSwitch from '../../components/StatusSwitch.vue'
import { createInvite, createUser, deleteUser, listInvites, listUsers, resetUserMfa, revokeInvite, updateUser, updateUserStatus } from '../../api/users'
import { usePagedList } from '../../composables/usePagedList'
import { useDebounced } from '../../composables/useDebounced'
import { formatTime } from '../../utils/time'
import { confirmRun, copyText } from '../../utils/ui'
import type { Status, User, UserInvite, UserWriteDTO } from '../../types'

const auth = useAuthStore()
const statusUpdatingIds = ref(new Set<string>())
const filters = reactive({ name: '' })

const dialogVisible = ref(false)
const editingUser = ref<User>()
const saving = ref(false)
const formRef = ref<InstanceType<typeof UserForm>>()

const { items: users, total, page, pageSize, loading, load, reloadFromFirstPage } = usePagedList<User>((p, ps) =>
  listUsers({
    name: filters.name.trim() || undefined,
    limit: ps,
    offset: (p - 1) * ps,
  }).then((r) => ({ items: r.users, total: r.total })),
)

useDebounced(() => filters.name.trim(), reloadFromFirstPage, 300)

const invites = ref<UserInvite[]>([])
async function loadInvites() {
  try {
    invites.value = await listInvites()
  } catch (err) {
    ElMessage.error((err as Error).message || '載入邀請失敗')
  }
}
onMounted(() => {
  load()
  loadInvites()
})

const handleRevoke = (inv: UserInvite) =>
  confirmRun(`撤銷對「${inv.name}」的邀請後，連結立即失效。`, '撤銷邀請', async () => {
    await revokeInvite(inv.id)
    ElMessage.success('已撤銷')
    loadInvites()
  }, '撤銷失敗')

// 邀請：管理員只決定帳號名稱與角色，對方用連結自己設密碼（管理員不會知道別人的密碼）
const inviteVisible = ref(false)
const inviteForm = reactive({ user_name: '', is_admin: false })
const inviteLink = ref('')
const inviting = ref(false)

function openInvite() {
  inviteForm.user_name = ''
  inviteForm.is_admin = false
  inviteLink.value = ''
  inviteVisible.value = true
}

async function handleInvite() {
  inviting.value = true
  try {
    const { token } = await createInvite({ user_name: inviteForm.user_name.trim(), is_admin: inviteForm.is_admin })
    inviteLink.value = `${location.origin}/invite#token=${token}`
    loadInvites()
  } catch (err) {
    ElMessage.error((err as Error).message || '建立邀請失敗')
  } finally {
    inviting.value = false
  }
}

const copyInvite = () => copyText(inviteLink.value)

function openCreate() {
  editingUser.value = undefined
  dialogVisible.value = true
}

function openEdit(user: User) {
  editingUser.value = user
  dialogVisible.value = true
}

async function handleSubmit(payload: UserWriteDTO) {
  saving.value = true
  try {
    if (editingUser.value) {
      await updateUser(editingUser.value.id, payload)
      ElMessage.success('使用者已更新')
    } else {
      await createUser(payload)
      ElMessage.success('使用者已建立')
    }
    dialogVisible.value = false
    load()
  } catch (err) {
    ElMessage.error((err as Error).message || '儲存失敗')
  } finally {
    saving.value = false
  }
}

async function handleStatusChange(user: User, status: Status) {
  statusUpdatingIds.value.add(user.id)
  try {
    await updateUserStatus(user.id, status)
    ElMessage.success('狀態已更新')
    await load()
  } catch (err) {
    ElMessage.error((err as Error).message || '狀態更新失敗')
  } finally {
    statusUpdatingIds.value.delete(user.id)
  }
}

// 重設密碼：只送新密碼，狀態與角色不送（＝不變；列表上的可能已過時），成功後對方所有裝置登出
const pwVisible = ref(false)
const pwUser = ref<User>()
const pwForm = reactive({ password: '', confirm: '' })
const pwSaving = ref(false)
const pwError = () => (pwForm.password.length < 10 || pwForm.password.length > 72 ? '密碼長度須為 10-72 字' : pwForm.password !== pwForm.confirm ? '兩次輸入不一致' : '')

function openResetPassword(user: User) {
  pwUser.value = user
  pwForm.password = pwForm.confirm = ''
  pwVisible.value = true
}

async function handleResetPassword() {
  const u = pwUser.value
  if (!u || pwError()) return
  pwSaving.value = true
  try {
    await updateUser(u.id, { password: pwForm.password })
    ElMessage.success('已重設密碼，該使用者所有裝置已登出')
    pwVisible.value = false
  } catch (err) {
    ElMessage.error((err as Error).message || '重設密碼失敗')
  } finally {
    pwSaving.value = false
  }
}

const handleResetMfa = (user: User) =>
  confirmRun(
    `「${user.user_name}」的兩步驟驗證與所有登入會被清除，下次登入時要重新綁定。只在對方手機遺失、備用碼也用完時使用。`,
    '重設兩步驟驗證',
    async () => {
      await resetUserMfa(user.id)
      ElMessage.success('已重設')
    },
    '重設失敗',
    { confirmButtonText: '重設' },
  )

const handleDelete = (user: User) =>
  confirmRun(`確定刪除使用者「${user.user_name}」？`, '刪除使用者', async () => {
    await deleteUser(user.id)
    ElMessage.success('已刪除')
    load()
  }, '刪除使用者失敗')
</script>

<template>
  <div class="page">
  <el-card>
    <div class="toolbar filters">
      <el-input v-model="filters.name" placeholder="名稱篩選" aria-label="名稱篩選" clearable style="width: 160px" />
      <IconButton :icon="Message" label="邀請使用者" type="primary" @click="openInvite" />
      <IconButton :icon="Plus" label="直接建立（自訂密碼）" @click="openCreate" />
      <IconButton :icon="Refresh" label="重新整理" :loading="loading" @click="() => load()" />
    </div>

    <div class="scroll-x">
    <el-table :data="users" style="width: 100%">
      <el-table-column prop="user_name" label="使用者名稱" />
      <el-table-column label="角色" width="100">
        <template #default="{ row }">
          <el-tag v-if="row.is_admin" type="warning" size="small">管理員</el-tag>
          <span v-else>一般</span>
        </template>
      </el-table-column>
      <el-table-column label="狀態" width="140">
        <template #default="{ row }">
          <StatusSwitch
            :model-value="row.status"
            :loading="statusUpdatingIds.has(row.id)"
            @change="(val: Status) => handleStatusChange(row, val)"
          />
        </template>
      </el-table-column>
      <el-table-column label="操作" width="190">
        <template #default="{ row }">
          <el-button-group>
            <IconButton :icon="Edit" label="編輯" @click="openEdit(row)" />
            <IconButton v-if="row.id !== auth.user?.id" :icon="Lock" label="重設密碼" @click="openResetPassword(row)" />
            <IconButton :icon="Key" label="重設兩步驟驗證" @click="handleResetMfa(row)" />
            <IconButton :icon="Delete" label="刪除" type="danger" @click="handleDelete(row)" />
          </el-button-group>
        </template>
      </el-table-column>
    </el-table>
    </div>

    <el-pagination
      v-model:current-page="page"
      :page-size="pageSize"
      :total="total"
      layout="prev, pager, next"
      @current-change="() => load()"
    />

    <el-dialog v-model="inviteVisible" title="邀請使用者" width="520px" append-to-body>
      <template v-if="!inviteLink">
        <el-form label-position="top" @submit.prevent="handleInvite">
          <el-form-item label="使用者名稱（最多 20 字）">
            <el-input v-model="inviteForm.user_name" maxlength="20" />
          </el-form-item>
          <el-form-item>
            <el-checkbox v-model="inviteForm.is_admin">管理員</el-checkbox>
          </el-form-item>
        </el-form>
      </template>
      <template v-else>
        <p>把這個連結傳給 {{ inviteForm.user_name }}。24 小時內有效、只能用一次；重新邀請同一個名稱，舊連結就失效。</p>
        <el-input :model-value="inviteLink" readonly type="textarea" :rows="3" />
      </template>
      <template #footer>
        <el-button @click="inviteVisible = false">關閉</el-button>
        <el-button v-if="!inviteLink" type="primary" :loading="inviting" :disabled="!inviteForm.user_name.trim()" @click="handleInvite">產生連結</el-button>
        <el-button v-else type="primary" @click="copyInvite">複製連結</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="pwVisible" :title="`重設密碼：${pwUser?.user_name ?? ''}`" width="420px" append-to-body>
      <el-form label-position="top" @submit.prevent="handleResetPassword">
        <el-form-item label="新密碼（10-72 字）"><el-input v-model="pwForm.password" type="password" show-password autocomplete="new-password" /></el-form-item>
        <el-form-item label="再輸入一次"><el-input v-model="pwForm.confirm" type="password" show-password autocomplete="new-password" /></el-form-item>
        <p v-if="pwForm.password && pwError()" class="muted">{{ pwError() }}</p>
      </el-form>
      <template #footer>
        <el-button @click="pwVisible = false">取消</el-button>
        <el-button type="primary" :loading="pwSaving" :disabled="!!pwError()" @click="handleResetPassword">重設密碼</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="dialogVisible" :title="editingUser ? '編輯使用者' : '新增使用者'" width="500px" append-to-body>
      <UserForm v-if="dialogVisible" ref="formRef" :initial="editingUser" @submit="handleSubmit" />
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="formRef?.handleSubmit()">儲存</el-button>
      </template>
    </el-dialog>
  </el-card>

  <el-card header="邀請中">
    <p v-if="!invites.length" class="muted">目前沒有未使用的邀請。</p>
    <div v-else class="scroll-x">
    <el-table :data="invites" style="width: 100%">
      <el-table-column prop="name" label="帳號名稱" />
      <el-table-column label="角色" width="100">
        <template #default="{ row }">{{ row.is_admin ? '管理員' : '一般' }}</template>
      </el-table-column>
      <el-table-column prop="created_by" label="邀請者" width="120" />
      <el-table-column label="到期時間" width="180">
        <template #default="{ row }"><span class="num">{{ formatTime(row.expires_at) }}</span></template>
      </el-table-column>
      <el-table-column label="操作" width="80">
        <template #default="{ row }">
          <IconButton :icon="Delete" :label="`撤銷 ${row.name} 的邀請`" type="danger" @click="handleRevoke(row)" />
        </template>
      </el-table-column>
    </el-table>
    </div>
  </el-card>
  </div>
</template>
