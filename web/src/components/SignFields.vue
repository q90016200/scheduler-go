<script setup lang="ts">
// 簽名設定欄位（任務「自己設」與群組共用）。model.headers 是 JSON 字串，這裡用列表編輯
import { computed, ref, watch } from 'vue'
import { Delete, Plus } from '@element-plus/icons-vue'
import IconButton from './IconButton.vue'
import { headerRowsError } from '../utils/sign'
import type { SignConfig } from '../types'

const model = defineModel<SignConfig>({ required: true })
const props = defineProps<{ method?: string; endpoint?: string; payload?: string }>()

function parse(raw: string) {
  try {
    return Object.entries(JSON.parse(raw || '{}') as Record<string, string>).map(([key, value]) => ({ key, value }))
  } catch {
    return []
  }
}
const rows = ref(parse(model.value.headers))
watch(
  rows,
  () => (model.value.headers = JSON.stringify(Object.fromEntries(rows.value.filter((r) => r.key.trim()).map((r) => [r.key.trim(), r.value])))),
  { deep: true },
)

// 沒填密鑰 = 不簽名，header 有問題也沒關係。父層儲存前要看 error
const error = computed(() => (model.value.secret ? headerRowsError(rows.value) : ''))
defineExpose({ error })

const presets = [
  { label: '時間+內容', template: '{{timestamp}}.{{body}}' },
  { label: '方法+路徑+時間+內容', template: '{{method}}{{path}}{{timestamp}}{{body}}' },
  { label: '只簽內容', template: '{{body}}' },
]
function apply(template: string) {
  model.value.template = template
  model.value.algorithm ||= 'sha256'
  model.value.encoding ||= 'hex'
  rows.value = [
    ...(template.includes('{{timestamp}}') ? [{ key: 'X-Timestamp', value: '{{timestamp}}' }] : []),
    { key: 'X-Signature', value: '{{signature}}' },
  ]
}

// 範例：用現在時間代入，讓使用者對照對方文件（不含密鑰、不算簽名）
const example = computed(() => {
  let path = '/path'
  try {
    const u = new URL(props.endpoint ?? '')
    path = u.pathname + u.search
  } catch {
    /* 群組沒有 endpoint，用示意值 */
  }
  const method = props.method ?? 'POST'
  const body = method === 'GET' ? '' : (props.payload ?? '{"a":1}')
  const values: Record<string, string> = { timestamp: String(Math.floor(Date.now() / 1000)), method, path, body }
  return model.value.template.replace(/\{\{(timestamp|method|path|body)\}\}/g, (_, k: string) => values[k] ?? '')
})
</script>

<template>
  <div class="sign">
    <el-form-item label="快速套用">
      <el-button v-for="p in presets" :key="p.label" size="small" @click="apply(p.template)">{{ p.label }}</el-button>
    </el-form-item>
    <el-form-item label="密鑰">
      <el-input v-model="model.secret" maxlength="200" autocomplete="off" />
    </el-form-item>
    <el-form-item label="簽名內容">
      <el-input v-model="model.template" maxlength="500" class="mono" placeholder="{{timestamp}}.{{body}}" />
      <div class="field-hint">可用代號：<span v-pre>{{timestamp}} {{method}} {{path}} {{body}}</span></div>
      <div v-if="model.template" class="field-hint">實際會簽的字串（範例）：<code>{{ example }}</code></div>
    </el-form-item>
    <el-form-item label="算法">
      <el-select v-model="model.algorithm" placeholder="HMAC-SHA256" style="width: 180px">
        <el-option label="HMAC-SHA256" value="sha256" />
        <el-option label="HMAC-SHA512" value="sha512" />
      </el-select>
      <el-select v-model="model.encoding" placeholder="hex" style="width: 110px; margin-left: 8px">
        <el-option label="hex" value="hex" />
        <el-option label="base64" value="base64" />
      </el-select>
    </el-form-item>
    <el-form-item label="簽名 Headers">
      <div v-for="(row, i) in rows" :key="i" class="row">
        <el-input v-model="row.key" placeholder="X-Signature" aria-label="簽名 Header 名稱" />
        <el-input v-model="row.value" placeholder="{{signature}}" aria-label="簽名 Header 值" />
        <IconButton :icon="Delete" label="移除這個簽名 Header" @click="rows.splice(i, 1)" />
      </div>
      <el-button :icon="Plus" @click="rows.push({ key: '', value: '' })">新增</el-button>
      <div v-if="error" class="field-hint" style="width: 100%" role="alert"><span class="chip bad">{{ error }}</span></div>
      <div class="field-hint">值裡用 <span v-pre>{{signature}}</span> 代表算出來的簽名。</div>
    </el-form-item>
  </div>
</template>

<style scoped>
.sign {
  width: 100%;
}
.row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr) auto;
  gap: 8px;
  width: 100%;
  margin-bottom: 8px;
}
code {
  overflow-wrap: anywhere;
}
</style>
