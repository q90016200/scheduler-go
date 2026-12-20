<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Histogram, List, Odometer, Setting, SwitchButton, Loading } from '@element-plus/icons-vue'
import RunDrawer from './components/RunDrawer.vue'
import { useAuthStore } from './stores/auth'
import { useRunsStore } from './stores/runs'
import { autoRefreshEnabled } from './composables/useAutoRefresh'
import { isDark } from './composables/useTheme'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const runs = useRunsStore()

const nav = [
  { to: '/dashboard', label: '總覽', icon: Odometer },
  { to: '/tasks', label: '任務', icon: List },
  { to: '/executions', label: '執行紀錄', icon: Histogram },
  { to: '/settings', label: '設定', icon: Setting },
]

async function handleLogout() {
  await auth.logout()
  router.push('/login')
}
// 詳情頁（/tasks/:id、/executions/:id、/settings/*）也要讓所屬選單亮起，所以比對第一段路徑
const section = computed(() => '/' + route.path.split('/')[1])
</script>

<template>
  <router-view v-if="route.meta.bare" />
  <div v-else class="shell">
    <aside class="sidebar">
      <div class="brand"><span class="brand-mark" aria-hidden="true"></span>schedule-go</div>
      <nav class="nav" aria-label="主選單">
        <router-link v-for="item in nav" :key="item.to" :to="item.to" class="nav-item" :class="{ active: section === item.to }">
          <el-icon><component :is="item.icon" /></el-icon>{{ item.label }}
        </router-link>
      </nav>
      <el-dropdown v-if="runs.active.length" trigger="click" class="runs-ind" @command="(id: string) => runs.openBatch(id)">
        <button type="button" class="runs-btn" :aria-label="`${runs.active.length} 批執行中，點擊查看`">
          <el-icon class="spin"><Loading /></el-icon>{{ runs.active.length }} 批執行中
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
          <span class="who-name">{{ auth.user.user_name }}</span>
        </router-link>
        <el-switch v-model="autoRefreshEnabled" size="small" active-text="自動更新" aria-label="自動更新" />
        <el-switch v-model="isDark" size="small" active-text="深色" aria-label="深色主題" />
        <el-button text :icon="SwitchButton" aria-label="登出" @click="handleLogout">登出</el-button>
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
