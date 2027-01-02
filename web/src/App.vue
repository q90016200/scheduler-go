<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Expand, Fold, Histogram, List, Odometer, Setting, SwitchButton, Loading } from '@element-plus/icons-vue'
import RunDrawer from './components/RunDrawer.vue'
import { zoneLabel } from './utils/time'
import { useAuthStore } from './stores/auth'
import { useRunsStore } from './stores/runs'
import { autoRefreshEnabled } from './composables/useAutoRefresh'
import { isDark } from './composables/useTheme'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const runs = useRunsStore()

// 收合後只剩圖示；窄螢幕本來就是頂欄，不受影響
const collapsed = ref(localStorage.getItem('sidebar-collapsed') === '1')
watch(collapsed, (v) => localStorage.setItem('sidebar-collapsed', v ? '1' : '0'))

const nav = [
  { to: '/dashboard', label: '總覽', icon: Odometer },
  { to: '/tasks', label: '任務', icon: List },
  { to: '/executions', label: '執行紀錄', icon: Histogram },
  { to: '/settings', label: '設定', icon: Setting },
]

async function handleLogout() {
  try {
    await auth.logout()
    router.push('/login')
  } catch (err) {
    ElMessage.error(`登出失敗，目前仍是登入狀態：${(err as Error).message}`)
  }
}
// 詳情頁（/tasks/:id、/executions/:id、/settings/*）也要讓所屬選單亮起，所以比對第一段路徑
const section = computed(() => '/' + route.path.split('/')[1])
</script>

<template>
  <router-view v-if="route.meta.bare" />
  <div v-else class="shell" :class="{ collapsed }">
    <aside class="sidebar">
      <div class="brand">
        <span class="brand-mark" aria-hidden="true"></span><span class="label">schedule-go</span>
        <button type="button" class="fold" :aria-label="collapsed ? '展開選單' : '收合選單'" :title="collapsed ? '展開選單' : '收合選單'" :aria-expanded="!collapsed" @click="collapsed = !collapsed">
          <el-icon><component :is="collapsed ? Expand : Fold" /></el-icon>
        </button>
      </div>
      <nav class="nav" aria-label="主選單">
        <router-link v-for="item in nav" :key="item.to" :to="item.to" class="nav-item" :class="{ active: section === item.to }" :title="item.label">
          <el-icon><component :is="item.icon" /></el-icon><span class="label">{{ item.label }}</span>
        </router-link>
      </nav>
      <el-dropdown v-if="runs.active.length" trigger="click" class="runs-ind" @command="(id: string) => runs.openBatch(id)">
        <button type="button" class="runs-btn" :aria-label="`${runs.active.length} 批執行中，點擊查看`">
          <el-icon class="spin"><Loading /></el-icon>{{ runs.active.length }}<span class="label">批執行中</span>
        </button>
        <template #dropdown>
          <el-dropdown-menu>
            <el-dropdown-item v-for="e in runs.active" :key="e.batchId" :command="e.batchId">{{ e.taskName }}</el-dropdown-item>
          </el-dropdown-menu>
        </template>
      </el-dropdown>
      <div class="side-foot">
        <router-link v-if="auth.user" to="/settings/account" class="who" :title="`${auth.user.user_name}（帳號設定）`">
          <span class="avatar" aria-hidden="true">{{ auth.user.user_name.slice(0, 1).toUpperCase() }}</span>
          <span class="who-name label">{{ auth.user.user_name }}</span>
        </router-link>
        <div v-if="auth.user?.timezone" class="tz label" title="排程用的時區">時區 {{ zoneLabel(auth.user.timezone) }}</div>
        <el-switch v-model="autoRefreshEnabled" size="small" active-text="自動更新" aria-label="自動更新" />
        <el-switch v-model="isDark" size="small" active-text="深色" aria-label="深色主題" />
        <el-button text :icon="SwitchButton" aria-label="登出" title="登出" @click="handleLogout"><span class="label">登出</span></el-button>
      </div>
    </aside>
    <main class="content">
      <router-view />
    </main>
    <RunDrawer />
  </div>
</template>

<style scoped>
.shell {
  display: grid;
  grid-template-columns: 208px minmax(0, 1fr);
  gap: 24px;
  min-height: 100svh;
  box-sizing: border-box;
}
.sidebar {
  position: sticky;
  top: 0;
  height: 100svh;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding: 18px 10px 14px;
  background: var(--panel);
  border-right: 1px solid var(--line);
}
.brand {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 10px;
  font: 600 14px var(--mono);
}
.brand-mark {
  width: 14px;
  height: 14px;
  border-radius: 4px;
  background: var(--accent);
}
.nav {
  display: grid;
  gap: 2px;
}
.nav-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 12px;
  border-radius: var(--radius);
  color: var(--mute);
  text-decoration: none;
  white-space: nowrap;
}
.nav-item:hover {
  background: var(--el-fill-color-light);
  color: var(--ink);
}
.nav-item:focus-visible,
.runs-btn:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: -2px;
}
.nav-item.active {
  background: var(--accent-bg);
  color: var(--accent);
  font-weight: 500;
}
.runs-btn {
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  margin: 0 0 0 0;
  padding: 6px 12px;
  border: 1px solid var(--accent);
  border-radius: var(--radius);
  background: var(--accent-bg);
  color: var(--accent);
  font: inherit;
  cursor: pointer;
}
.spin {
  animation: spin 1.2s linear infinite;
}
@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
@media (prefers-reduced-motion: reduce) {
  .spin {
    animation: none;
  }
}
.side-foot {
  margin-top: auto;
  display: grid;
  gap: 10px;
  padding: 0 10px;
}
.tz {
  font-size: 12px;
  color: var(--mute);
  overflow-wrap: anywhere;
}
.who {
  display: flex;
  align-items: center;
  gap: 8px;
  text-decoration: none;
  color: var(--ink);
  min-width: 0;
}
.who-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.avatar {
  flex: none;
  width: 26px;
  height: 26px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  font-size: 12px;
  font-weight: 700;
  color: var(--accent);
  background: var(--accent-bg);
}
.content {
  min-width: 0;
  padding: 20px 24px 32px 0;
}

.fold {
  margin-left: auto;
  display: grid;
  place-items: center;
  padding: 4px;
  border: 0;
  border-radius: var(--radius);
  background: none;
  color: var(--mute);
  font-size: 16px;
  cursor: pointer;
}
.fold:hover {
  background: var(--el-fill-color-light);
  color: var(--ink);
}
.fold:focus-visible {
  outline: 2px solid var(--accent);
}

/* 收合：只在寬螢幕生效 */
@media (min-width: 861px) {
  .shell.collapsed {
    grid-template-columns: 56px minmax(0, 1fr);
  }
  .collapsed .sidebar {
    padding-inline: 6px;
  }
  .collapsed .label,
  .collapsed .brand-mark,
  .collapsed .el-switch {
    display: none;
  }
  .collapsed .brand,
  .collapsed .side-foot {
    justify-content: center;
    justify-items: center;
    padding: 0;
  }
  .collapsed .fold {
    margin: 0;
  }
  .collapsed .nav-item,
  .collapsed .runs-btn {
    justify-content: center;
    padding-inline: 0;
  }
}
@media (max-width: 860px) {
  .fold {
    display: none;
  }
}

/* 窄螢幕：側邊欄收成上方頂欄 */
@media (max-width: 860px) {
  .shell {
    grid-template-columns: minmax(0, 1fr);
    gap: 0;
  }
  .sidebar {
    position: static;
    height: auto;
    flex-direction: row;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px 12px;
    padding: 8px 12px;
    border-right: 0;
    border-bottom: 1px solid var(--line);
  }
  .brand {
    display: none;
  }
  .nav {
    display: flex;
    overflow-x: auto;
  }
  .runs-btn {
    width: auto;
  }
  .side-foot {
    margin-top: 0;
    margin-left: auto;
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px 12px;
  }
  .who-name {
    display: none;
  }
  .content {
    padding: 16px 12px 24px;
  }
}
</style>
