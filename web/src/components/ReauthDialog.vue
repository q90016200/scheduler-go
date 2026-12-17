<script setup lang="ts">
import { reactive } from 'vue'
import type { ReauthDTO } from '../types'

// 敏感操作前再確認一次身分：密碼 + 目前的驗證碼（或備用碼）
defineProps<{ title: string; loading?: boolean }>()
const visible = defineModel<boolean>({ required: true })
const emit = defineEmits<{ submit: [dto: ReauthDTO] }>()

const form = reactive<ReauthDTO>({ password: '', code: '' })

function submit() {
  if (!form.password || !form.code) return
  emit('submit', { ...form })
}

function reset() {
  form.password = ''
  form.code = ''
}
</script>

<template>
  <el-dialog v-model="visible" :title="title" width="400px" append-to-body @closed="reset">
    <p class="hint">為了安全，請再確認一次身分。</p>
    <el-form label-position="top" @submit.prevent="submit">
      <el-form-item label="密碼">
        <el-input v-model="form.password" type="password" show-password autocomplete="current-password" />
      </el-form-item>
      <el-form-item label="驗證碼（或備用碼）">
        <el-input v-model="form.code" autocomplete="one-time-code" />
      </el-form-item>
      <el-button type="primary" native-type="submit" :loading="loading" :disabled="!form.password || !form.code">確認</el-button>
    </el-form>
  </el-dialog>
</template>

<style scoped>
.hint {
  margin-top: 0;
}
</style>
