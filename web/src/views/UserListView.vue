<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Edit, Key, Message, Plus, Refresh } from '@element-plus/icons-vue'
import UserForm from '../components/UserForm.vue'
import IconButton from '../components/IconButton.vue'
import StatusSwitch from '../components/StatusSwitch.vue'
import { createInvite, createUser, deleteUser, listUsers, resetUserMfa, updateUser, updateUserStatus } from '../api/users'
import { usePagedList } from '../composables/usePagedList'
import type { Status, User, UserWriteDTO } from '../types'

const statusUpdatingIds = ref(new Set<string>())
const filters = reactive({ name: '' })

const dialogVisible = ref(false)
const editingUser = ref<User>()
const saving = ref(false)
const formRef = ref<InstanceType<typeof UserForm>>()

const { items: users, total, page, pageSize, loading, load, reloadFromFirstPage } = usePagedList<User>((p, ps) =>
  listUsers({
    name: filters.name || undefined,
    limit: ps,
    offset: (p - 1) * ps,
  }).then((r) => ({ items: r.users, total: r.total })),
)

onMounted(load)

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
  } catch (err) {
    ElMessage.error((err as Error).message || '建立邀請失敗')
  } finally {
    inviting.value = false
  }
}

async function copyInvite() {
  try {
    await navigator.clipboard.writeText(inviteLink.value)
    ElMessage.success('已複製')
  } catch {
    ElMessage.error('無法複製，請手動選取')
  }
}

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

async function handleResetMfa(user: User) {
  try {
    await ElMessageBox.confirm(
      `「${user.user_name}」的兩步驟驗證與所有登入會被清除，下次登入時要重新綁定。只在對方手機遺失、備用碼也用完時使用。`,
      '重設兩步驟驗證',
      { type: 'warning', confirmButtonText: '重設' },
    )
  } catch {
    return
  }
  try {
    await resetUserMfa(user.id)
    ElMessage.success('已重設')
  } catch (err) {
    ElMessage.error((err as Error).message || '重設失敗')
  }
}

async function handleDelete(user: User) {
  try {
    await ElMessageBox.confirm(`確定刪除使用者「${user.user_name}」？`, '刪除使用者', { type: 'warning' })
    await deleteUser(user.id)
    ElMessage.success('已刪除')
    load()
  } catch (err) {
    if (err === 'cancel' || err === 'close') return
    ElMessage.error((err as Error).message || '刪除使用者失敗')
  }
}
</script>

<template>
  <el-card>
    <div class="toolbar filters">
      <el-input v-model="filters.name" placeholder="名稱篩選" clearable style="width: 160px" @change="reloadFromFirstPage" @clear="reloadFromFirstPage" />
      <IconButton :icon="Message" label="邀請使用者" type="primary" @click="openInvite" />
      <IconButton :icon="Plus" label="直接建立（自訂密碼）" @click="openCreate" />
      <IconButton :icon="Refresh" label="重新整理" :loading="loading" @click="() => load()" />
    </div>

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
      <el-table-column label="操作" width="140">
        <template #default="{ row }">
          <el-button-group>
            <IconButton :icon="Edit" label="編輯" @click="openEdit(row)" />
            <IconButton :icon="Key" label="重設兩步驟驗證" @click="handleResetMfa(row)" />
            <IconButton :icon="Delete" label="刪除" type="danger" @click="handleDelete(row)" />
          </el-button-group>
        </template>
      </el-table-column>
    </el-table>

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

    <el-dialog v-model="dialogVisible" :title="editingUser ? '編輯使用者' : '新增使用者'" width="500px" append-to-body>
      <UserForm v-if="dialogVisible" ref="formRef" :initial="editingUser" @submit="handleSubmit" />
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="formRef?.handleSubmit()">儲存</el-button>
      </template>
    </el-dialog>
  </el-card>
</template>
