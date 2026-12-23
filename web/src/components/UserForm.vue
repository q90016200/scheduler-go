<script setup lang="ts">
import { reactive, ref } from 'vue'
import type { FormInstance, FormRules } from 'element-plus'
import StatusSwitch from './StatusSwitch.vue'
import type { User, UserWriteDTO } from '../types'

const props = defineProps<{ initial?: User }>()
const emit = defineEmits<{ submit: [payload: UserWriteDTO] }>()

const formRef = ref<FormInstance>()

const form = reactive<UserWriteDTO>({
  user_name: props.initial?.user_name ?? '',
  password: '',
  status: props.initial?.status ?? 'enabled',
  is_admin: props.initial?.is_admin ?? false,
})

const rules: FormRules<UserWriteDTO> = {
  user_name: [{ required: true, message: '請輸入使用者名稱', trigger: 'blur' }],
  password: [
    { required: true, message: '請輸入密碼', trigger: 'blur' },
    { min: 10, max: 72, message: '密碼長度須為 10-72 字', trigger: 'blur' },
  ],
}

async function handleSubmit() {
  if (!(await formRef.value?.validate().catch(() => false))) return
  const payload = { ...form }
  if (props.initial) delete payload.password // 編輯不改密碼，改密碼走列上的「重設密碼」
  emit('submit', payload)
}

defineExpose({ handleSubmit })
</script>

<template>
  <el-form ref="formRef" :model="form" :rules="rules" label-width="100px">
    <el-form-item label="使用者名稱" prop="user_name">
      <el-input v-model="form.user_name" maxlength="20" :disabled="!!initial" />
      <span v-if="initial" class="muted">這是登入帳號，建立後不能改</span>
    </el-form-item>
    <el-form-item v-if="!initial" label="密碼" prop="password">
      <el-input v-model="form.password" type="password" show-password />
    </el-form-item>
    <el-form-item label="狀態">
      <StatusSwitch v-model="form.status" />
    </el-form-item>
    <el-form-item label="管理員">
      <el-switch v-model="form.is_admin" />
    </el-form-item>
  </el-form>
</template>
