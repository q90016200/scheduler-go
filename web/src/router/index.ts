import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '../stores/auth'

const routes = [
  { path: '/login', name: 'login', component: () => import('../views/LoginView.vue'), meta: { public: true, bare: true } },
  { path: '/invite', name: 'invite', component: () => import('../views/InviteView.vue'), meta: { public: true, bare: true } },
  { path: '/mfa/setup', name: 'mfa-setup', component: () => import('../views/MfaSetupView.vue'), meta: { bare: true } },
  { path: '/', redirect: '/dashboard' },
  { path: '/dashboard', name: 'dashboard', component: () => import('../views/DashboardView.vue') },
  { path: '/tasks', name: 'tasks', component: () => import('../views/TaskListView.vue') },
  {
    path: '/tasks/:id/executions',
    name: 'task-executions',
    component: () => import('../views/AllExecutionsView.vue'),
    props: true,
  },
  { path: '/tasks/:id', name: 'task-detail', component: () => import('../views/TaskDetailView.vue'), props: true },
  { path: '/executions', name: 'all-executions', component: () => import('../views/AllExecutionsView.vue') },
  {
    path: '/executions/:id',
    name: 'execution-detail',
    component: () => import('../views/ExecutionLogDetailView.vue'),
    props: true,
  },
  { path: '/groups', name: 'groups', component: () => import('../views/TaskGroupListView.vue') },
  { path: '/groups/new', name: 'group-new', component: () => import('../views/TaskGroupFormView.vue') },
  {
    path: '/groups/:id/edit',
    name: 'group-edit',
    component: () => import('../views/TaskGroupFormView.vue'),
    props: true,
  },
  { path: '/users', name: 'users', component: () => import('../views/UserListView.vue'), meta: { admin: true } },
  { path: '/allowed-targets', name: 'allowed-targets', component: () => import('../views/AllowedTargetsView.vue') },
  { path: '/account', name: 'account', component: () => import('../views/AccountView.vue') },
  { path: '/:pathMatch(.*)*', name: 'not-found', component: () => import('../views/NotFoundView.vue'), meta: { public: true } },
]

const router = createRouter({
  history: createWebHistory(),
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
