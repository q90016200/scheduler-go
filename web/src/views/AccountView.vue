<script setup lang="ts">
import { reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import type { FormInstance, FormRules } from 'element-plus'
import { changePassword } from '../api/auth'
import { useAuthStore } from '../stores/auth'

const auth = useAuthStore()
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
    <div class="page-head">
      <h1>帳號設定</h1>
      <span v-if="auth.user" class="meta">{{ auth.user.user_name }}{{ auth.isAdmin ? ' · 管理員' : '' }}</span>
    </div>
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
  </div>
</template>
