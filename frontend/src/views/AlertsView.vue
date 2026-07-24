<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { alertApi, groupApi, muteApi } from '@/api'
import { fmtTime, sevClass } from '@/utils/format'
import { useAuthStore } from '@/stores/auth'
import MuteDialog from '@/components/MuteDialog.vue'

const auth = useAuthStore()
const loading = ref(false)
const groups = ref([])
const filterGroup = ref('')
const dash = reactive({
  cluster: '',
  active_count: 0,
  mute_active: 0,
  cooldown: '',
  notifiers: [],
  stats: {},
  active_alerts: [],
})

const muteVisible = ref(false)
const muteInitial = reactive({
  alertname: '',
  instance: '',
  hostname: '',
  reason: '一键屏蔽',
  tags: [],
  duration: '1h',
  severity: '',
  datasource_id: '',
  datasource_ids: [],
  severities: [],
  labels: [],
})

const canMute = computed(() => auth.hasPerm('page.mutes'))

const groupMap = computed(() => {
  const m = {}
  for (const g of groups.value) m[g.id] = g.name
  return m
})

function groupName(id) {
  const gid = id || 'group-default'
  return groupMap.value[gid] || gid
}

function alertGroupID(row) {
  return row.group_id || row.labels?.saa_group_id || 'group-default'
}

function alertName(row) {
  return row.alertname || row.labels?.alertname || ''
}

function alertInstance(row) {
  return row.instance || row.labels?.instance || ''
}

function alertHostname(row) {
  return row.hostname || row.labels?.hostname || row.labels?.nodename || ''
}

const filteredAlerts = computed(() => {
  const list = dash.active_alerts || []
  if (!filterGroup.value) return list
  return list.filter((row) => alertGroupID(row) === filterGroup.value)
})

async function loadGroups() {
  const d = await groupApi.list()
  groups.value = d.groups || []
}

async function load() {
  loading.value = true
  try {
    const d = await alertApi.dashboard()
    Object.assign(dash, d)
    dash.active_alerts = d.active_alerts || []
    dash.stats = d.stats || {}
    dash.notifiers = d.notifiers || []
  } finally {
    loading.value = false
  }
}

async function flush() {
  await alertApi.flush()
  ElMessage.success('已触发刷新')
  load()
}

function openMute(row) {
  const name = alertName(row)
  const instance = alertInstance(row)
  const hostname = alertHostname(row)
  const job = row.job || row.labels?.job || ''
  if (!name || !instance) {
    ElMessage.warning('该告警缺少规则名或实例名，无法创建屏蔽')
    return
  }

  const labels = []
  const seen = new Set()
  const push = (key, value) => {
    if (!key || value == null || value === '') return
    let k = String(key)
    if (k === 'alertname') k = 'rulename'
    if (seen.has(k)) return
    // 内部字段不进标签条件；数据源走 datasource_ids
    if (k.startsWith('saa_')) return
    seen.add(k)
    labels.push({ key: k, op: '==', value: String(value) })
  }

  const raw = { ...(row.labels || {}) }
  // 优先保证核心匹配字段
  push('rulename', name)
  push('instance', instance)
  if (hostname) push('nodename', hostname)
  if (job) push('job', job)

  for (const [k, v] of Object.entries(raw)) {
    if (k === 'alertname' || k === 'severity') continue
    push(k, v)
  }

  const sevRaw = (row.severity || raw.severity || 'warning').toLowerCase()
  const sev = ['critical', 'warning', 'info'].includes(sevRaw) ? sevRaw : normalizeAlertSev(sevRaw)
  const dsId = raw.saa_datasource_id || row.datasource_id || ''

  Object.assign(muteInitial, {
    alertname: name,
    instance,
    hostname,
    reason: '一键屏蔽',
    tags: [name],
    time_type: 'fixed',
    severity: sev,
    severities: ['critical', 'warning', 'info'],
    datasource_id: dsId,
    datasource_ids: dsId ? [dsId] : [],
    labels,
  })
  muteVisible.value = true
}

function normalizeAlertSev(s) {
  if (['critical', 'disaster', 'fatal', 's1', 'p0'].includes(s)) return 'critical'
  if (['warning', 'warn', 's2', 'p1'].includes(s)) return 'warning'
  if (['info', 'information', 's3', 'p2'].includes(s)) return 'info'
  return 'warning'
}

async function unmute(row) {
  if (!row.mute_id) {
    ElMessage.warning('未找到对应屏蔽规则')
    return
  }
  await ElMessageBox.confirm('解除该告警的屏蔽？', '确认')
  await muteApi.remove(row.mute_id)
  ElMessage.success('已解除屏蔽')
  load()
}

onMounted(async () => {
  await loadGroups()
  await load()
})
</script>

<template>
  <div v-loading="loading">
    <div class="page-head">
      <div>
        <h2>{{ dash.cluster || '控制台' }}</h2>
        <div class="muted">
          {{ (dash.notifiers || []).join(', ') || '未启用通道' }} · 重复告警 {{ dash.cooldown || '—' }}
        </div>
      </div>
      <div class="page-head-actions">
        <el-button @click="load">刷新</el-button>
        <el-button type="warning" @click="flush">强制刷出</el-button>
      </div>
    </div>

    <el-row :gutter="12" class="stats">
      <el-col :span="6">
        <div class="stat-card">
          <div class="n">{{ dash.active_count }}</div>
          <div class="l">Active Alerts</div>
          <div class="cn">活跃告警</div>
        </div>
      </el-col>
      <el-col :span="6">
        <div class="stat-card tone-warn">
          <div class="n">{{ dash.mute_active }}</div>
          <div class="l">Muted</div>
          <div class="cn">生效屏蔽</div>
        </div>
      </el-col>
      <el-col :span="6">
        <div class="stat-card tone-ok">
          <div class="n">{{ dash.stats.notified_total ?? 0 }}</div>
          <div class="l">Notified</div>
          <div class="cn">已通知</div>
        </div>
      </el-col>
      <el-col :span="6">
        <div class="stat-card tone-hot">
          <div class="n">{{ dash.stats.suppressed_total ?? 0 }}</div>
          <div class="l">Suppressed</div>
          <div class="cn">重复抑制</div>
        </div>
      </el-col>
    </el-row>

    <el-form inline class="filters">
      <el-form-item label="分组">
        <el-select v-model="filterGroup" clearable placeholder="全部" style="width: 200px">
          <el-option v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
        </el-select>
      </el-form-item>
      <el-form-item>
        <span class="muted">当前 {{ filteredAlerts.length }} / {{ dash.active_alerts.length }} 条</span>
      </el-form-item>
    </el-form>

    <el-table :data="filteredAlerts" stripe empty-text="暂无活跃告警">
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <el-tag v-if="row.muted" type="info" size="small" effect="plain">已屏蔽</el-tag>
          <el-tag v-else type="danger" size="small" effect="plain">推送中</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="级别" width="100">
        <template #default="{ row }">
          <span :class="sevClass(row.labels?.severity || row.severity)">
            {{ row.labels?.severity || row.severity || '—' }}
          </span>
        </template>
      </el-table-column>
      <el-table-column label="分组" width="140">
        <template #default="{ row }">{{ groupName(alertGroupID(row)) }}</template>
      </el-table-column>
      <el-table-column label="规则" min-width="160">
        <template #default="{ row }">{{ alertName(row) || '—' }}</template>
      </el-table-column>
      <el-table-column label="实例" min-width="160">
        <template #default="{ row }"><span class="mono">{{ alertInstance(row) || '—' }}</span></template>
      </el-table-column>
      <el-table-column label="主机" min-width="120">
        <template #default="{ row }">{{ alertHostname(row) || '—' }}</template>
      </el-table-column>
      <el-table-column label="开始" width="170">
        <template #default="{ row }">{{ fmtTime(row.startsAt || row.starts_at) }}</template>
      </el-table-column>
      <el-table-column v-if="canMute" label="操作" width="110" fixed="right">
        <template #default="{ row }">
          <el-button v-if="row.muted" link type="danger" @click="unmute(row)">解除</el-button>
          <el-button v-else link type="primary" @click="openMute(row)">屏蔽</el-button>
        </template>
      </el-table-column>
    </el-table>

    <MuteDialog
      v-model="muteVisible"
      title="屏蔽规则"
      :initial="muteInitial"
      lock-target
      @created="load"
    />
  </div>
</template>

<style scoped>
.stats {
  margin-bottom: 16px;
}
.stat-card.tone-warn::before {
  background: linear-gradient(180deg, #fbbf24, #f59e0b);
}
.stat-card.tone-ok::before {
  background: linear-gradient(180deg, #34d399, #10b981);
}
.stat-card.tone-hot::before {
  background: linear-gradient(180deg, #fb7185, #f43f5e);
}
</style>
