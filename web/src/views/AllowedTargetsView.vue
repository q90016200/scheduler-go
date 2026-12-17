<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete } from '@element-plus/icons-vue'
import IconButton from '../components/IconButton.vue'
import { createAllowedTarget, deleteAllowedTarget, listAllowedTargets } from '../api/allowedTargets'
import { useAuthStore } from '../stores/auth'
import { formatTime } from '../utils/time'
import type { AllowedTarget } from '../types'

const auth = useAuthStore()
const rows = ref<AllowedTarget[]>([])
const loading = ref(false)
const adding = ref(false)
const form = reactive({ pattern: '', note: '' })

async function load() {
  loading.value = true
  try {
    rows.value = await listAllowedTargets()
  } catch (err) {
    ElMessage.error((err as Error).message || '載入失敗')
  } finally {
    loading.value = false
  }
}

async function handleAdd() {
  if (!form.pattern.trim()) return
  adding.value = true
  try {
    await createAllowedTarget({ pattern: form.pattern.trim(), note: form.note.trim() })
    form.pattern = ''
    form.note = ''
    await load()
  } catch (err) {
    ElMessage.error((err as Error).message || '新增失敗')
  } finally {
    adding.value = false
  }
}

async function handleDelete(row: AllowedTarget) {
  try {
    await ElMessageBox.confirm(`刪除「${row.pattern}」後，打到這個目標的任務會開始執行失敗。`, '刪除允許目標', { type: 'warning' })
  } catch {
    return
  }
  try {
    await deleteAllowedTarget(row.id)
    await load()
  } catch (err) {
    ElMessage.error((err as Error).message || '刪除失敗')
  }
}

onMounted(load)
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>允許目標</h1>
    </div>
    <el-card>
      <p class="hint">
        排程任務只能連到這裡列出的目標，清單為空時所有任務都會被擋。雲端 metadata 位址永遠禁止；本機（127.0.0.1）要用 IP 明寫才行。
        <br />格式：<code>api.example.com</code>（只含這個網域）、<code>*.example.com</code>（所有子網域，不含 example.com 本身）、<code>10.0.5.0/24</code> 或 <code>10.0.5.3</code>（比對實際連到的 IP）。
      </p>
      <form v-if="auth.isAdmin" class="add-row" @submit.prevent="handleAdd">
        <el-input v-model="form.pattern" placeholder="api.example.com / *.example.com / 10.0.0.0/8" style="width: 300px" />
        <el-input v-model="form.note" placeholder="備註（選填）" style="width: 220px" />
        <el-button type="primary" native-type="submit" :loading="adding" :disabled="!form.pattern.trim()">新增</el-button>
      </form>
      <el-table v-loading="loading" :data="rows" style="width: 100%">
        <el-table-column label="目標" min-width="220">
          <template #default="{ row }"><code>{{ row.pattern }}</code></template>
        </el-table-column>
        <el-table-column prop="note" label="備註" min-width="200" />
        <el-table-column prop="created_by" label="新增者" width="120" />
        <el-table-column label="新增時間" width="180">
          <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column v-if="auth.isAdmin" label="操作" width="80">
          <template #default="{ row }">
            <IconButton :icon="Delete" label="刪除" type="danger" @click="handleDelete(row)" />
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<style scoped>
.hint {
  margin-top: 0;
  color: var(--el-text-color-secondary);
  line-height: 1.7;
}
.add-row {
  display: flex;
  gap: 8px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}
</style>
