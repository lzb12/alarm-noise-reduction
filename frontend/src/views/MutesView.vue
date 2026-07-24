<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { muteApi } from '@/api'
import { fmtTime, statusLabel } from '@/utils/format'
import MuteDialog from '@/components/MuteDialog.vue'

const loading = ref(false)
const rows = ref([])
const visible = ref(false)
const initial = reactive({
  alertname: '',
  instance: '',
  hostname: '',
  reason: '',
  tags: [],
  labels: [],
  severities: ['critical', 'warning', 'info'],
  duration: '1h',
})

const sevLabel = {
  critical: '一级',
  warning: '二级',
  info: '三级',
}

async function load() {
  loading.value = true
  try {
    const d = await muteApi.list()
    rows.value = d.mutes || []
  } finally {
    loading.value = false
  }
}

function openCreate() {
  Object.assign(initial, {
    alertname: '',
    instance: '',
    hostname: '',
    reason: '',
    tags: [],
    labels: [{ key: '', op: '==', value: '' }],
    severities: ['critical', 'warning', 'info'],
    duration: '1h',
  })
  visible.value = true
}

function labelsText(row) {
  const ms = row.label_matchers || []
  if (ms.length) {
    return ms.map((m) => `${m.key}${m.op || '=='}${m.value}`).join(' 且 ')
  }
  const parts = []
  if (row.alertname) parts.push(`rulename==${row.alertname}`)
  if (row.instance) parts.push(`instance==${row.instance}`)
  if (row.hostname) parts.push(`nodename==${row.hostname}`)
  return parts.join(' 且 ') || '—'
}

function severitiesText(row) {
  const list = row.severities || []
  if (!list.length) return '全部'
  return list.map((s) => sevLabel[s] || s).join('/')
}

async function remove(row) {
  await ElMessageBox.confirm(`解除屏蔽 ${row.id}？`, '确认')
  await muteApi.remove(row.id)
  ElMessage.success('已解除')
  load()
}

onMounted(load)
</script>

<template>
  <div v-loading="loading">
    <div class="page-head">
      <div>
        <h2>屏蔽规则</h2>
        <div class="muted">按数据源、事件等级与标签条件屏蔽；规则名与实例名必填</div>
      </div>
      <div class="page-head-actions">
        <el-button @click="load">刷新</el-button>
        <el-button type="primary" @click="openCreate">新建屏蔽</el-button>
      </div>
    </div>
    <el-table :data="rows" stripe empty-text="暂无屏蔽规则">
      <el-table-column label="状态" width="90">
        <template #default="{ row }">{{ statusLabel[row.status] || row.status }}</template>
      </el-table-column>
      <el-table-column label="规则标签" min-width="120">
        <template #default="{ row }">{{ (row.tags || []).join(', ') || '—' }}</template>
      </el-table-column>
      <el-table-column label="等级" width="110">
        <template #default="{ row }">{{ severitiesText(row) }}</template>
      </el-table-column>
      <el-table-column prop="alertname" label="规则" min-width="140" />
      <el-table-column prop="instance" label="实例" min-width="150" show-overflow-tooltip />
      <el-table-column label="事件标签" min-width="220" show-overflow-tooltip>
        <template #default="{ row }">{{ labelsText(row) }}</template>
      </el-table-column>
      <el-table-column prop="reason" label="原因" min-width="120" show-overflow-tooltip />
      <el-table-column label="开始" width="160">
        <template #default="{ row }">
          <template v-if="row.time_type === 'periodic'">周期</template>
          <template v-else>{{ fmtTime(row.starts_at) || '立即' }}</template>
        </template>
      </el-table-column>
      <el-table-column label="结束" width="160">
        <template #default="{ row }">
          <template v-if="row.time_type === 'periodic'">
            {{ (row.periodic_windows || []).length }} 段
          </template>
          <template v-else>{{ fmtTime(row.expires_at) || '永久' }}</template>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="90" fixed="right">
        <template #default="{ row }">
          <el-button link type="danger" @click="remove(row)">解除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <MuteDialog v-model="visible" title="屏蔽规则" :initial="initial" @created="load" />
  </div>
</template>
