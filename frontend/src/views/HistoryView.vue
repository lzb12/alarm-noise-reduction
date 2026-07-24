<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { alertApi } from '@/api'
import { actionLabel, fmtTime, sevClass } from '@/utils/format'

const loading = ref(false)
const rows = ref([])
const total = ref(0)
const page = reactive({ current: 1, size: 20 })

const detailVisible = ref(false)
const detailRow = ref(null)

async function load() {
  loading.value = true
  try {
    const offset = (page.current - 1) * page.size
    const d = await alertApi.history(page.size, offset)
    rows.value = d.events || []
    total.value = d.total || 0
  } finally {
    loading.value = false
  }
}

function openDetail(row) {
  detailRow.value = row
  detailVisible.value = true
}

function actionType(action) {
  switch (action) {
    case 'notified':
      return 'danger'
    case 'recovered':
      return 'success'
    case 'muted':
      return 'info'
    case 'suppressed':
      return 'warning'
    default:
      return ''
  }
}

watch(
  () => page.size,
  () => {
    page.current = 1
  },
)

watch(
  () => [page.current, page.size],
  () => {
    load()
  },
)

onMounted(load)
</script>

<template>
  <div v-loading="loading">
    <div class="page-head">
      <div>
        <h2>通知历史</h2>
        <div class="muted">共 {{ total }} 条 · 点击行查看完整告警内容</div>
      </div>
      <div class="page-head-actions">
        <el-button @click="load">刷新</el-button>
      </div>
    </div>

    <el-table
      :data="rows"
      stripe
      empty-text="暂无历史"
      class="hist-table"
      @row-click="openDetail"
    >
      <el-table-column label="时间" width="170">
        <template #default="{ row }">{{ fmtTime(row.time) }}</template>
      </el-table-column>
      <el-table-column label="动作" width="110">
        <template #default="{ row }">
          <el-tag :type="actionType(row.action)" size="small" effect="plain">
            {{ actionLabel[row.action] || row.action }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column prop="alertname" label="规则" min-width="180" show-overflow-tooltip />
      <el-table-column label="级别" width="100">
        <template #default="{ row }">
          <span :class="sevClass(row.severity)">{{ row.severity || '—' }}</span>
        </template>
      </el-table-column>
      <el-table-column prop="count" label="数量" width="80" />
      <el-table-column label="目标" min-width="200" show-overflow-tooltip>
        <template #default="{ row }">
          <span class="mono">{{ (row.targets || []).join(', ') || '—' }}</span>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="100" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click.stop="openDetail(row)">详情</el-button>
        </template>
      </el-table-column>
    </el-table>

    <div class="pager">
      <el-pagination
        v-model:current-page="page.current"
        v-model:page-size="page.size"
        background
        layout="total, sizes, prev, pager, next, jumper"
        :total="total"
        :page-sizes="[10, 20, 50, 100]"
      />
    </div>

    <el-drawer
      v-model="detailVisible"
      :title="detailRow ? (actionLabel[detailRow.action] || detailRow.action) + ' · 告警详情' : '告警详情'"
      size="520px"
      destroy-on-close
    >
      <template v-if="detailRow">
        <el-descriptions :column="1" border size="small" class="meta">
          <el-descriptions-item label="时间">{{ fmtTime(detailRow.time) }}</el-descriptions-item>
          <el-descriptions-item label="动作">
            {{ actionLabel[detailRow.action] || detailRow.action }}
          </el-descriptions-item>
          <el-descriptions-item label="规则">{{ detailRow.alertname || '—' }}</el-descriptions-item>
          <el-descriptions-item label="级别">
            <span :class="sevClass(detailRow.severity)">{{ detailRow.severity || '—' }}</span>
          </el-descriptions-item>
          <el-descriptions-item label="数量">{{ detailRow.count ?? '—' }}</el-descriptions-item>
          <el-descriptions-item label="目标">
            <span class="mono">{{ (detailRow.targets || []).join('\n') || '—' }}</span>
          </el-descriptions-item>
        </el-descriptions>

        <div class="detail-label">告警内容</div>
        <pre v-if="detailRow.detail" class="detail-body">{{ detailRow.detail }}</pre>
        <div v-else class="muted empty-detail">
          暂无正文（此条为升级前的历史记录，之后新产生的通知会保存完整内容）
        </div>
      </template>
    </el-drawer>
  </div>
</template>

<style scoped>
.hist-table {
  cursor: pointer;
}
.hist-table :deep(.el-table__row:hover) {
  cursor: pointer;
}
.meta {
  margin-bottom: 16px;
}
.detail-label {
  margin: 8px 0 10px;
  font-size: 12px;
  font-weight: 650;
  color: var(--saa-muted, #7b93a8);
  letter-spacing: 0.08em;
  text-transform: uppercase;
}
.detail-body {
  margin: 0;
  padding: 14px 16px;
  border-radius: 12px;
  border: 1px solid rgba(34, 211, 238, 0.16);
  background: rgba(4, 12, 22, 0.55);
  color: var(--saa-text, #e8f1f8);
  font-family: var(--saa-mono, ui-monospace, monospace);
  font-size: 12.5px;
  line-height: 1.65;
  white-space: pre-wrap;
  word-break: break-word;
  max-height: calc(100vh - 360px);
  overflow: auto;
}
.empty-detail {
  padding: 16px;
  border-radius: 12px;
  border: 1px dashed rgba(34, 211, 238, 0.2);
}
</style>
