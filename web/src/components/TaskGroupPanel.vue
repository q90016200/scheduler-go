<script setup lang="ts">
// 任務頁上方的群組篩選（全部／各群組／未分組）＋選中群組時的操作（改名、啟停用、刪除）＋新群組
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Edit, Plus } from '@element-plus/icons-vue'
import StatusSwitch from './StatusSwitch.vue'
import SignFields from './SignFields.vue'
import { emptySign } from '../utils/sign'
import { useAuthStore } from '../stores/auth'
import { createTaskGroup, deleteTaskGroup, listAllTaskGroups, updateTaskGroup, updateTaskGroupStatus } from '../api/taskGroups'
import { listTasks } from '../api/tasks'
import type { Status, TaskGroup } from '../types'

// '' = 全部、'none' = 未分組、其他 = 群組 id
const selected = defineModel<string>({ required: true })
const emit = defineEmits<{ changed: [] }>()

const auth = useAuthStore()
const groups = ref<TaskGroup[]>([])
const totalCount = ref(0)
const ungroupedCount = ref(0)
const busy = ref(false)

async function reload() {
  try {
    const [g, all, none] = await Promise.all([
      listAllTaskGroups(),
      listTasks({ limit: 1 }),
      listTasks({ group_id: 'none', limit: 1 }),
    ])
    groups.value = g
    totalCount.value = all.total
    ungroupedCount.value = none.total
  } catch (e) {
    ElMessage.error((e as Error).message)
  }
}
onMounted(reload)
defineExpose({ reload })

const current = () => groups.value.find((g) => g.id === selected.value)

// 新增 / 改名共用的對話框
const dlg = reactive({ visible: false, editing: undefined as TaskGroup | undefined, name: '', description: '', sign: emptySign() })
function openDialog(g?: TaskGroup) {
  Object.assign(dlg, { visible: true, editing: g, name: g?.name ?? '', description: g?.description ?? '', sign: g?.sign?.secret ? { ...g.sign } : emptySign() })
}
const signRef = ref<InstanceType<typeof SignFields>>()
async function saveDialog() {
  if (!dlg.name.trim()) return
  if (signRef.value?.error) return ElMessage.error(signRef.value.error)
  busy.value = true
  try {
    // 只有管理員送 sign；一直沒密鑰的群組不送，避免無謂的安全通知
    const touched = auth.isAdmin && (dlg.sign.secret || dlg.editing?.sign?.secret)
    const base = { name: dlg.name.trim(), description: dlg.description, sign: touched ? dlg.sign : undefined }
    if (dlg.editing) {
      // 不送 status：後端收到 disabled 會再停用一次底下的任務，改名不該動到它們
      await updateTaskGroup(dlg.editing.id, { ...base, updated_at: dlg.editing.updated_at })
      ElMessage.success('群組已更新')
    } else {
      const g = await createTaskGroup({ ...base, status: 'enabled' })
      selected.value = g.id
      ElMessage.success('群組已建立')
    }
    dlg.visible = false
    await reload()
    emit('changed')
  } catch (e) {
    ElMessage.error((e as Error).message || '儲存失敗')
  } finally {
    busy.value = false
  }
}

async function handleStatus(g: TaskGroup, status: Status) {
  busy.value = true
  try {
    if (status === 'disabled') {
      const enabled = await listTasks({ group_id: g.id, status: 'enabled', limit: 1 })
      if (enabled.total > 0) {
        await ElMessageBox.confirm(`將停用群組「${g.name}」下 ${enabled.total} 個啟用中任務，確定停用？`, '停用群組', { type: 'warning' })
      }
    }
    await updateTaskGroupStatus(g.id, status)
    const off = status === 'enabled' ? (await listTasks({ group_id: g.id, status: 'disabled', limit: 1 })).total : 0
    if (off > 0) ElMessage.warning({ message: `群組已啟用，但底下 ${off} 個任務仍是停用。要恢復請在列表勾選後按「啟用所選」`, duration: 8000 })
    else ElMessage.success('狀態已更新')
    await reload()
    emit('changed')
  } catch (err) {
    if (err === 'cancel' || err === 'close') return
    ElMessage.error((err as Error).message || '狀態更新失敗')
  } finally {
    busy.value = false
  }
}

async function handleDelete(g: TaskGroup) {
  try {
    const [all, enabled] = await Promise.all([listTasks({ group_id: g.id, limit: 5 }), listTasks({ group_id: g.id, status: 'enabled', limit: 1 })])
    let warning = `確定刪除群組「${g.name}」？`
    if (all.total > 0) {
      const names = all.tasks.map((t) => t.name).join('、') + (all.total > all.tasks.length ? '…' : '')
      warning =
        `群組「${g.name}」底下共 ${all.total} 個任務（其中 ${enabled.total} 個啟用中）：${names}。` +
        `刪除群組不會刪除這些任務，但會變成沒有群組；啟用中的任務會被停用。` +
        (g.sign?.secret ? '跟群組簽名的任務之後不會簽名。' : '') +
        '確定刪除？'
    }
    await ElMessageBox.confirm(warning, '刪除群組', { type: 'warning' })
    const result = await deleteTaskGroup(g.id)
    const n = result.deactivated_tasks?.length ?? 0
    ElMessage.success(n > 0 ? `已刪除，並停用了 ${n} 個任務` : '已刪除')
    selected.value = ''
    await reload()
    emit('changed')
  } catch (err) {
    if (err === 'cancel' || err === 'close') return
    ElMessage.error((err as Error).message || '刪除群組失敗')
  }
}
</script>

<template>
  <aside class="facet" aria-label="群組">
    <ul>
      <li>
        <button type="button" :class="{ on: selected === '' }" :aria-pressed="selected === ''" @click="selected = ''">
          全部<span class="n num">{{ totalCount }}</span>
        </button>
      </li>
      <li v-for="g in groups" :key="g.id">
        <button type="button" :class="{ on: selected === g.id }" :aria-pressed="selected === g.id" @click="selected = g.id">
          <span class="gname">{{ g.name }}</span>
          <span v-if="g.status === 'disabled'" class="chip">停用</span>
          <span class="n num">{{ g.task_count ?? 0 }}</span>
        </button>
      </li>
      <li>
        <button type="button" :class="{ on: selected === 'none' }" :aria-pressed="selected === 'none'" @click="selected = 'none'">
          未分組<span class="n num">{{ ungroupedCount }}</span>
        </button>
      </li>
    </ul>
    <el-button size="small" :icon="Plus" @click="openDialog()">新群組</el-button>

    <div v-if="current()" class="ops">
      <div class="ops-title">群組「{{ current()!.name }}」</div>
      <StatusSwitch :model-value="current()!.status" :loading="busy" @change="(v: Status) => handleStatus(current()!, v)" />
      <span v-if="current()!.status === 'disabled'" class="ops-title">停用群組只停用當時底下的任務；之後單獨啟用的任務仍會照排程執行</span>
      <div class="toolbar">
        <el-button size="small" :icon="Edit" @click="openDialog(current())">編輯</el-button>
        <el-button size="small" type="danger" plain :icon="Delete" @click="handleDelete(current()!)">刪除</el-button>
      </div>
    </div>

    <el-dialog v-model="dlg.visible" :title="dlg.editing ? '編輯群組' : '新群組'" :width="auth.isAdmin ? '640px' : '420px'" append-to-body destroy-on-close>
      <el-form label-position="top" @submit.prevent="saveDialog">
        <el-form-item label="名稱"><el-input v-model="dlg.name" maxlength="50" /></el-form-item>
        <el-form-item label="描述"><el-input v-model="dlg.description" type="textarea" /></el-form-item>
        <template v-if="auth.isAdmin">
          <p class="ops-title">簽名（群組內選「跟群組」的 HTTP 任務都用這組；密鑰留空 = 不簽名）</p>
          <SignFields ref="signRef" v-model="dlg.sign" />
        </template>
      </el-form>
      <template #footer>
        <el-button @click="dlg.visible = false">取消</el-button>
        <el-button type="primary" :loading="busy" :disabled="!dlg.name.trim()" @click="saveDialog">儲存</el-button>
      </template>
    </el-dialog>
  </aside>
</template>

<style scoped>
.facet {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
ul {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}
ul button {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 6px 10px;
  border: 0;
  border-radius: var(--radius);
  background: none;
  color: var(--ink);
  font: inherit;
  text-align: left;
  cursor: pointer;
}
ul button:hover {
  background: var(--el-fill-color-light);
}
ul button:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: -2px;
}
ul button.on {
  background: var(--accent-bg);
  color: var(--accent);
  font-weight: 500;
}
.gname {
  max-width: 160px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.n {
  font: 12px var(--mono);
  color: var(--mute);
}
.ops {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  margin-left: auto;
  padding: 4px 10px;
  border: 1px solid var(--line);
  border-radius: var(--radius);
}
.ops-title {
  font-size: 12px;
  color: var(--mute);
  overflow-wrap: anywhere;
}
</style>
