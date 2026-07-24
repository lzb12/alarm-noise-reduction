import http from './http'

export const authApi = {
  login: (username, password) => http.post('/api/v1/auth/login', { username, password }),
  logout: () => http.post('/api/v1/auth/logout'),
  me: () => http.get('/api/v1/auth/me'),
  changePassword: (old_password, new_password) =>
    http.post('/api/v1/auth/password', { old_password, new_password }),
  permissions: () => http.get('/api/v1/permissions'),
}

export const brandApi = {
  get: () => http.get('/api/v1/brand'),
  update: (body) => http.put('/api/v1/brand', body),
}

export const alertApi = {
  dashboard: () => http.get('/api/v1/dashboard'),
  history: (limit = 200, offset = 0) =>
    http.get('/api/v1/alerts/history', { params: { limit, offset } }),
  flush: () => http.post('/api/v1/aggregator/flush'),
}

export const muteApi = {
  list: () => http.get('/api/v1/mutes'),
  create: (body) => http.post('/api/v1/mutes', body),
  remove: (id) => http.delete(`/api/v1/mutes/${encodeURIComponent(id)}`),
}

export const notifyApi = {
  get: () => http.get('/api/v1/settings/notification'),
  update: (body) => http.put('/api/v1/settings/notification', body),
  test: (body) => http.post('/api/v1/settings/notification/test', body),
  getGroupChannels: (id) => http.get(`/api/v1/groups/${encodeURIComponent(id)}/channels`),
  updateGroupChannels: (id, body) =>
    http.put(`/api/v1/groups/${encodeURIComponent(id)}/channels`, body),
}

export const dsApi = {
  list: () => http.get('/api/v1/datasources'),
  create: (body) => http.post('/api/v1/datasources', body),
  update: (id, body) => http.put(`/api/v1/datasources/${encodeURIComponent(id)}`, body),
  remove: (id) => http.delete(`/api/v1/datasources/${encodeURIComponent(id)}`),
  test: (id) => http.post(`/api/v1/datasources/${encodeURIComponent(id)}/test`),
  probe: (body) => http.post('/api/v1/datasources/test', body),
  promRules: (id) => http.get(`/api/v1/datasources/${encodeURIComponent(id)}/rules`),
  metrics: (id, label = '__name__') =>
    http.get(`/api/v1/datasources/${encodeURIComponent(id)}/metrics`, { params: { label } }),
  sync: (id, body = {}) => http.post(`/api/v1/datasources/${encodeURIComponent(id)}/sync`, body),
}

export const ruleApi = {
  list: () => http.get('/api/v1/alert-rules'),
  create: (body) => http.post('/api/v1/alert-rules', body),
  update: (id, body) => http.put(`/api/v1/alert-rules/${encodeURIComponent(id)}`, body),
  remove: (id) => http.delete(`/api/v1/alert-rules/${encodeURIComponent(id)}`),
  setEnabled: (id, enabled) =>
    http.post(`/api/v1/alert-rules/${encodeURIComponent(id)}/enabled`, { enabled }),
  batch: (body) => http.post('/api/v1/alert-rules/batch', body),
  import: (body) => http.post('/api/v1/alert-rules/import', body),
  query: (body) => http.post('/api/v1/query', body),
}

export const groupApi = {
  list: () => http.get('/api/v1/groups'),
  create: (body) => http.post('/api/v1/groups', body),
  update: (id, body) => http.put(`/api/v1/groups/${encodeURIComponent(id)}`, body),
  remove: (id) => http.delete(`/api/v1/groups/${encodeURIComponent(id)}`),
}

export const tagApi = {
  list: (group_id) => http.get('/api/v1/tags', { params: group_id ? { group_id } : {} }),
  create: (body) => http.post('/api/v1/tags', body),
  update: (id, body) => http.put(`/api/v1/tags/${encodeURIComponent(id)}`, body),
  remove: (id) => http.delete(`/api/v1/tags/${encodeURIComponent(id)}`),
  rules: (group_id) => http.get('/api/v1/tag-rules', { params: { group_id } }),
  targets: (group_id) => http.get('/api/v1/targets', { params: { group_id } }),
}

export const rbacApi = {
  users: () => http.get('/api/v1/users'),
  createUser: (body) => http.post('/api/v1/users', body),
  updateUser: (id, body) => http.put(`/api/v1/users/${encodeURIComponent(id)}`, body),
  deleteUser: (id) => http.delete(`/api/v1/users/${encodeURIComponent(id)}`),
  roles: () => http.get('/api/v1/roles'),
  createRole: (body) => http.post('/api/v1/roles', body),
  updateRole: (id, body) => http.put(`/api/v1/roles/${encodeURIComponent(id)}`, body),
  deleteRole: (id) => http.delete(`/api/v1/roles/${encodeURIComponent(id)}`),
}
