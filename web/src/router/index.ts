import { createRouter, createWebHashHistory, createWebHistory } from 'vue-router'
import { useAuthStore } from '../stores/auth'

const routes = [
  { path: '/login', name: 'login', component: () => import('../views/LoginView.vue'), meta: { public: true, bare: true } },
  { path: '/invite', name: 'invite', component: () => import('../views/InviteView.vue'), meta: { public: true, bare: true } },
  { path: '/mfa/setup', name: 'mfa-setup', component: () => import('../views/MfaSetupView.vue'), meta: { bare: true } },
  { path: '/', redirect: '/dashboard' },
  { path: '/dashboard', name: 'dashboard', component: () => import('../views/DashboardView.vue') },
  { path: '/tasks', name: 'tasks', component: () => import('../views/TaskListView.vue') },
  { path: '/tasks/new', name: 'task-new', component: () => import('../views/TaskFormView.vue') },
  { path: '/tasks/:id/edit', name: 'task-edit', component: () => import('../views/TaskFormView.vue'), props: true },
  {
    path: '/tasks/:id',
    component: () => import('../views/TaskDetailView.vue'),
    props: true,
    children: [
      { path: '', name: 'task-detail', component: () => import('../views/task/TaskOverviewTab.vue') },
      { path: 'logs', name: 'task-logs', component: () => import('../views/task/TaskLogsTab.vue') },
    ],
  },
  { path: '/executions', name: 'all-executions', component: () => import('../views/AllExecutionsView.vue') },
  {
    path: '/executions/:id',
    name: 'execution-detail',
    component: () => import('../views/ExecutionLogDetailView.vue'),
    props: true,
  },
  {
    path: '/settings',
    component: () => import('../views/settings/SettingsLayout.vue'),
    redirect: '/settings/account',
    children: [
      { path: 'users', name: 'settings-users', component: () => import('../views/settings/UsersTab.vue'), meta: { admin: true } },
      { path: 'targets', name: 'settings-targets', component: () => import('../views/settings/TargetsTab.vue') },
      { path: 'notify', name: 'settings-notify', component: () => import('../views/settings/NotifyTab.vue') },
      { path: 'account', name: 'settings-account', component: () => import('../views/settings/AccountTab.vue') },
    ],
  },
  // 舊路徑
  { path: '/groups', redirect: '/tasks' },
  { path: '/groups/new', redirect: '/tasks' },
  { path: '/groups/:id/edit', redirect: '/tasks' },
  { path: '/users', redirect: '/settings/users' },
  { path: '/allowed-targets', redirect: '/settings/targets' },
  { path: '/account', redirect: '/settings/account' },
  { path: '/tasks/:id/executions', redirect: (to: { params: { id?: string | string[] } }) => `/tasks/${to.params.id}/logs` },
  { path: '/:pathMatch(.*)*', name: 'not-found', component: () => import('../views/NotFoundView.vue'), meta: { public: true } },
]

const router = createRouter({
  // Demo 放在 GitHub Pages：沒有 SPA fallback，用 # 路由重新整理才不會 404
  history: import.meta.env.MODE === 'demo' ? createWebHashHistory(import.meta.env.BASE_URL) : createWebHistory(),
  routes,
})

// 沒登入一律導到 /login（帶 redirect 回來）；還沒綁 2FA 只能去 /mfa/setup；管理員頁面非管理員導回首頁。
// 真正的權限檢查在後端，這裡只是讓畫面走對地方
router.beforeEach(async (to) => {
  const auth = useAuthStore()
  if (!auth.checked) await auth.fetchMe()
  if (auth.mfaState === 'need_enroll') return to.name === 'mfa-setup' ? true : { name: 'mfa-setup' }
  if (to.meta.public) {
    return to.name === 'login' && auth.isLoggedIn ? '/' : true
  }
  if (!auth.isLoggedIn) return { name: 'login', query: { redirect: to.fullPath } }
  if (to.name === 'mfa-setup') return '/'
  if (to.meta.admin && !auth.isAdmin) return '/'
  return true
})

export default router
