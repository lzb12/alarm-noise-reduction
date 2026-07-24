import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { TOKEN_KEY } from '@/api/http'

const routes = [
  {
    path: '/login',
    name: 'login',
    component: () => import('@/views/LoginView.vue'),
    meta: { public: true },
  },
  {
    path: '/',
    component: () => import('@/layouts/MainLayout.vue'),
    redirect: '/alerts',
    children: [
      { path: 'alerts', name: 'alerts', component: () => import('@/views/AlertsView.vue'), meta: { perm: 'page.alerts', title: '活跃告警' } },
      { path: 'mutes', name: 'mutes', component: () => import('@/views/MutesView.vue'), meta: { perm: 'page.mutes', title: '屏蔽规则' } },
      { path: 'channels', name: 'channels', component: () => import('@/views/ChannelsView.vue'), meta: { perm: 'page.channels', title: '通知方式' } },
      { path: 'history', name: 'history', component: () => import('@/views/HistoryView.vue'), meta: { perm: 'page.history', title: '通知历史' } },
      { path: 'datasources', name: 'datasources', component: () => import('@/views/DatasourcesView.vue'), meta: { perm: 'page.datasources', title: '数据源' } },
      { path: 'query', name: 'query', component: () => import('@/views/QueryView.vue'), meta: { perm: 'page.query', title: '即时查询' } },
      { path: 'rules', name: 'rules', component: () => import('@/views/RulesView.vue'), meta: { perm: 'page.rules', title: '告警规则' } },
      { path: 'groups', name: 'groups', component: () => import('@/views/GroupsView.vue'), meta: { perm: 'page.groups', title: '业务分组' } },
      { path: 'tags', name: 'tags', component: () => import('@/views/TagsView.vue'), meta: { perm: 'page.tags', title: '标签分组' } },
      { path: 'users', name: 'users', component: () => import('@/views/UsersView.vue'), meta: { perm: 'page.users', title: '用户' } },
      { path: 'roles', name: 'roles', component: () => import('@/views/RolesView.vue'), meta: { perm: 'page.roles', title: '角色' } },
    ],
  },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
})

function firstAllowedRoute(auth) {
  return routes[1].children.find((r) => auth.hasPerm(r.meta.perm))
}

router.beforeEach(async (to) => {
  const auth = useAuthStore()
  const token = localStorage.getItem(TOKEN_KEY) || auth.token

  if (to.meta.public) {
    if (token && to.name === 'login') {
      if (!auth.loaded && token) {
        try {
          auth.token = token
          await auth.fetchMe()
        } catch {
          await auth.logout()
          return true
        }
      }
      const first = firstAllowedRoute(auth)
      return first ? { name: first.name } : { name: 'alerts' }
    }
    return true
  }

  if (!token) {
    return { path: '/login', query: { redirect: to.fullPath } }
  }

  if (!auth.token) auth.token = token

  if (!auth.loaded) {
    try {
      await auth.fetchMe()
    } catch {
      await auth.logout()
      return { path: '/login', query: { redirect: to.fullPath } }
    }
  }

  const need = to.meta.perm
  if (need && !auth.hasPerm(need)) {
    const first = firstAllowedRoute(auth)
    return first ? { name: first.name } : { path: '/login' }
  }
  return true
})

export default router
