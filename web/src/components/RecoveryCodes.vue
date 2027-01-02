<script setup lang="ts">
import { copyText } from '../utils/ui'
import { useUnloadGuard } from '../composables/useLeaveGuard'

const props = defineProps<{ codes: string[] }>()
useUnloadGuard(() => true) // 重新整理後就再也看不到了
const copyAll = () => copyText(props.codes.join('\n'))
</script>

<template>
  <div class="recovery">
    <el-alert type="warning" :closable="false" show-icon title="備用碼只會顯示這一次">
      手機不在身邊時，可以用其中一組代替驗證碼登入，每組只能用一次。請存在安全的地方（例如密碼管理工具）。
    </el-alert>
    <ol class="codes">
      <li v-for="c in codes" :key="c"><code>{{ c }}</code></li>
    </ol>
    <el-button @click="copyAll">複製全部</el-button>
  </div>
</template>

<style scoped>
.recovery {
  display: grid;
  gap: 12px;
}
.codes {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 6px 24px;
  margin: 0;
  padding-left: 24px;
  font-size: 15px;
}
</style>
