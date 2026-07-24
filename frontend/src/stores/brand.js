import { defineStore } from 'pinia'
import { brandApi } from '@/api'

const defaults = {
  name: '聚合告警',
  subtitle: 'Alert Aggregate',
  mark: '聚',
  avatar: '',
}

function applyDocumentTitle(name) {
  document.title = name || defaults.name
}

export const useBrandStore = defineStore('brand', {
  state: () => ({ ...defaults, loaded: false }),
  getters: {
    markText: (s) => (s.mark || (s.name || '聚').slice(0, 1)).slice(0, 2),
  },
  actions: {
    apply(data) {
      this.name = data?.name || defaults.name
      this.subtitle = data?.subtitle || defaults.subtitle
      this.mark = data?.mark || defaults.mark
      this.avatar = data?.avatar || ''
      applyDocumentTitle(this.name)
    },
    async load() {
      try {
        const d = await brandApi.get()
        this.apply(d)
      } catch (_) {
        this.apply(defaults)
      } finally {
        this.loaded = true
      }
    },
    async save(body) {
      const r = await brandApi.update(body)
      this.apply(r.brand || body)
      return r
    },
  },
})
