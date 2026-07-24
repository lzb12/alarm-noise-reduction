export function fmtTime(v) {
  if (!v) return '—'
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleString('zh-CN', { hour12: false })
}

export function toLocalInput(d) {
  const pad = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function fromLocalInput(v) {
  return v ? new Date(v).toISOString() : null
}

export function sevClass(s) {
  const x = (s || '').toLowerCase()
  if (x === 'critical' || x === 'error') return 'sev-critical'
  if (x === 'warning' || x === 'warn') return 'sev-warning'
  return 'sev-info'
}

export const statusLabel = {
  active: '生效中',
  scheduled: '待生效',
  expired: '已过期',
  idle: '周期待命',
}
export const actionLabel = {
  notified: '已通知',
  muted: '已屏蔽',
  suppressed: '重复抑制',
  recovered: '已恢复',
}

/** 规则评估状态：后台按「查询间隔」跑 PromQL 后的结果 */
export const evalStateLabel = {
  ok: '正常',
  pending: '待触发',
  firing: '告警中',
  error: '异常',
}

export function evalStateText(s) {
  return evalStateLabel[s] || s || '—'
}

export function parseKV(text) {
  const out = {}
  for (const line of String(text || '').split(/\n+/)) {
    const t = line.trim()
    if (!t) continue
    const i = t.indexOf('=')
    if (i <= 0) continue
    out[t.slice(0, i).trim()] = t.slice(i + 1).trim()
  }
  return out
}

export function labelsToText(m) {
  if (!m || typeof m !== 'object') return ''
  return Object.entries(m)
    .map(([k, v]) => `${k}=${v}`)
    .join('\n')
}
