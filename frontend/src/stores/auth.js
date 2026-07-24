import { defineStore } from 'pinia'
import { authApi } from '@/api'
import { TOKEN_KEY } from '@/api/http'

export const useAuthStore = defineStore('auth', {
  state: () => ({
    token: localStorage.getItem(TOKEN_KEY) || '',
    user: null,
    permissions: [],
    groupIds: [],
    allGroups: true,
    loaded: false,
  }),
  getters: {
    isLoggedIn: (s) => !!s.token,
    hasPerm: (s) => (key) => (s.permissions || []).includes(key),
    displayName: (s) => s.user?.display_name || s.user?.username || '',
  },
  actions: {
    async login(username, password) {
      const data = await authApi.login(username, password)
      if (!data?.token) {
        throw new Error('登录响应无效：未返回 token')
      }
      this.token = data.token
      localStorage.setItem(TOKEN_KEY, data.token)
      this.user = data.user || null
      this.permissions = data.permissions || []
      this.loaded = true
      try {
        await this.fetchMe()
      } catch (_) {
        // login already succeeded; keep session from login response
      }
    },
    async fetchMe() {
      if (!this.token) {
        this.loaded = true
        return
      }
      const data = await authApi.me()
      this.user = data.user
      this.permissions = data.permissions || []
      this.groupIds = data.group_ids || []
      this.allGroups = !!data.all_groups
      this.loaded = true
    },
    async logout() {
      try {
        if (this.token) await authApi.logout()
      } catch (_) {
        /* ignore */
      }
      this.token = ''
      this.user = null
      this.permissions = []
      this.groupIds = []
      this.allGroups = true
      this.loaded = false
      localStorage.removeItem(TOKEN_KEY)
    },
  },
})
