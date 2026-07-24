<script setup>
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { dsApi, groupApi, ruleApi, tagApi } from '@/api'
import { evalStateText, fmtTime, labelsToText, parseKV, sevClass } from '@/utils/format'

const loading = ref(false)
const rules = ref([])
const groups = ref([])
const datasources = ref([])
const tags = ref([])
const selected = ref([])
const filter = reactive({ group_id: '', status: '', q: '' })
const page = reactive({ current: 1, size: 20 })
const tableMaxHeight = ref(520)

const visible = ref(false)
const editingId = ref(null)
const form = reactive({
  name: '',
  note: '',
  group_id: 'group-default',
  datasource_id: '',
  prom_ql: '',
  severity: 'warning',
  for: '0s',
  eval_interval: '30s',
  cooldown: '',
  labels: '',
  annotations: '',
  enabled: true,
})

const importVisible = ref(false)
const importForm = reactive({ datasource_id: '', group_id: 'group-default', enabled: false })
const importRules = ref([])
const importSelected = ref([])

const filtered = computed(() => {
  return rules.value.filter((r) => {
    if (filter.group_id && (r.group_id || 'group-default') !== filter.group_id) return false
    if (filter.status === 'enabled' && !r.enabled) return false
    if (filter.status === 'disabled' && r.enabled) return false
    if (filter.status === 'firing' && r.eval_state !== 'firing') return false
    if (filter.q) {
      const q = filter.q.toLowerCase()
      if (!(r.name || '').toLowerCase().includes(q) && !(r.prom_ql || '').toLowerCase().includes(q)) return false
    }
    return true
  })
})

const paged = computed(() => {
  const start = (page.current - 1) * page.size
  return filtered.value.slice(start, start + page.size)
})

watch(
  () => [filter.group_id, filter.status, filter.q, page.size],
  () => {
    page.current = 1
  },
)

watch(filtered, (list) => {
  const maxPage = Math.max(1, Math.ceil(list.length / page.size) || 1)
  if (page.current > maxPage) page.current = maxPage
})

function groupName(id) {
  return groups.value.find((g) => g.id === id)?.name || id || '默认'
}
function dsName(id) {
  return datasources.value.find((d) => d.id === id)?.name || id || '—'
}

/** 规则 labels 展示为 k=v 列表 */
function labelsPairs(row) {
  const m = row?.labels
  if (!m || typeof m !== 'object') return []
  return Object.entries(m)
    .filter(([k, v]) => k && v != null && String(v) !== '')
    .map(([k, v]) => `${k}=${v}`)
}

/**
 * 规则对应的标签分组：
 * 1) 同业务分组下 rule_levels 含本规则名
 * 2) 或标签名称等于本规则某个 label 值（同步 Prometheus 标签时常见）
 */
function tagsForRule(row) {
  const gid = row?.group_id || 'group-default'
  const name = row?.name || ''
  const labelVals = new Set(
    Object.values(row?.labels || {})
      .map((v) => String(v || '').trim())
      .filter(Boolean),
  )
  return tags.value.filter((t) => {
    if ((t.group_id || 'group-default') !== gid) return false
    if (name && t.rule_levels && t.rule_levels[name]) return true
    if (labelVals.has(t.name)) return true
    return false
  })
}

const formRelatedTags = computed(() => {
  if (!visible.value) return []
  return tagsForRule({
    name: form.name,
    group_id: form.group_id,
    labels: parseKV(form.labels),
  })
})

function evalTagType(state) {
  switch (state) {
    case 'firing':
      return 'danger'
    case 'pending':
      return 'warning'
    case 'error':
      return 'danger'
    case 'ok':
      return 'success'
    default:
      return 'info'
  }
}

async function load() {
  loading.value = true
  try {
    const [r, g, d, t] = await Promise.all([
      ruleApi.list(),
      groupApi.list(),
      dsApi.list(),
      tagApi.list().catch(() => ({ tags: [] })),
    ])
    rules.value = r.rules || []
    groups.value = g.groups || []
    datasources.value = d.datasources || []
    tags.value = t.tags || []
  } finally {
    loading.value = false
  }
}

function open(row = null) {
  editingId.value = row?.id || null
  Object.assign(form, {
    name: row?.name || '',
    note: row?.note || '',
    group_id: row?.group_id || 'group-default',
    datasource_id: row?.datasource_id || datasources.value[0]?.id || '',
    prom_ql: row?.prom_ql || '',
    severity: row?.severity || 'warning',
    for: row?.for || '0s',
    eval_interval: row?.eval_interval || '30s',
    cooldown: row?.cooldown || '',
    labels: labelsToText(row?.labels),
    annotations: labelsToText(row?.annotations),
    enabled: row ? !!row.enabled : true,
  })
  visible.value = true
}

async function submit() {
  const body = {
    name: form.name.trim(),
    note: form.note.trim(),
    group_id: form.group_id,
    datasource_id: form.datasource_id,
    prom_ql: form.prom_ql.trim(),
    severity: form.severity,
    for: form.for,
    eval_interval: form.eval_interval,
    cooldown: form.cooldown,
    labels: parseKV(form.labels),
    annotations: parseKV(form.annotations),
    enabled: form.enabled,
  }
  if (editingId.value) await ruleApi.update(editingId.value, body)
  else await ruleApi.create(body)
  ElMessage.success('已保存')
  visible.value = false
  load()
}

function stashTiming(row) {
  row._prevFor = row.for
  row._prevInterval = row.eval_interval
}

async function patchTiming(row, field, value) {
  const next = String(value ?? '').trim()
  const prev = field === 'for' ? (row._prevFor ?? row.for) : (row._prevInterval ?? row.eval_interval)
  if (next === String(prev ?? '').trim()) {
    row[field] = prev || (field === 'for' ? '0s' : '30s')
    return
  }
  row[field] = next
  try {
    const body = field === 'for' ? { for: next } : { eval_interval: next }
    const res = await ruleApi.update(row.id, body)
    if (res?.rule) {
      row.for = res.rule.for
      row.eval_interval = res.rule.eval_interval
    }
    stashTiming(row)
    ElMessage.success('已更新')
  } catch {
    row[field] = prev
  }
}

async function toggle(row, enabled) {
  const next = typeof enabled === 'boolean' ? enabled : !row.enabled
  const prev = row.enabled
  row.enabled = next
  try {
    await ruleApi.setEnabled(row.id, next)
  } catch (e) {
    row.enabled = prev
    throw e
  }
}

async function remove(row) {
  await ElMessageBox.confirm(`删除规则「${row.name}」？`, '确认')
  await ruleApi.remove(row.id)
  ElMessage.success('已删除')
  load()
}

async function batch(action) {
  const ids = selected.value
  if (!ids.length) {
    ElMessage.warning('请先勾选规则')
    return
  }
  await ruleApi.batch({ action, ids })
  ElMessage.success('批量操作完成')
  selected.value = []
  load()
}

async function openImport() {
  importForm.datasource_id = datasources.value[0]?.id || ''
  importForm.group_id = 'group-default'
  importForm.enabled = false
  importSelected.value = []
  importRules.value = []
  importVisible.value = true
  if (importForm.datasource_id) await loadPromRules()
}

async function loadPromRules() {
  if (!importForm.datasource_id) return
  const d = await dsApi.promRules(importForm.datasource_id)
  importRules.value = d.rules || []
}

async function doImport() {
  const names = importSelected.value
  await ruleApi.import({
    datasource_id: importForm.datasource_id,
    group_id: importForm.group_id,
    names: names.length ? names : undefined,
    enabled: importForm.enabled,
  })
  ElMessage.success('导入完成')
  importVisible.value = false
  load()
}

onMounted(() => {
  load()
  updateTableHeight()
  window.addEventListener('resize', updateTableHeight)
})

onUnmounted(() => {
  window.removeEventListener('resize', updateTableHeight)
})

function updateTableHeight() {
  // 预留页头 / 筛选 / 分页空间，表格内部滚动以便左侧固定列生效
  const h = window.innerHeight - 320
  tableMaxHeight.value = Math.max(360, h)
}
</script>

<template>
  <div v-loading="loading">
    <div class="page-head">
      <div>
        <h2>告警规则</h2>
        <div class="muted">
          评估 = 按「查询间隔」对数据源跑 PromQL；条件持续满足「for」时长后才会真正触发告警
        </div>
      </div>
      <div class="page-head-actions">
        <el-button @click="load">刷新</el-button>
        <el-button @click="openImport">从 Prometheus 导入</el-button>
        <el-button type="primary" @click="open()">新建</el-button>
      </div>
    </div>

    <div class="toolbar">
      <el-form inline class="toolbar-filters" @submit.prevent>
        <el-form-item label="分组">
          <el-select v-model="filter.group_id" clearable placeholder="全部" style="width: 160px">
            <el-option v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="filter.status" clearable placeholder="全部" style="width: 120px">
            <el-option label="启用" value="enabled" />
            <el-option label="停用" value="disabled" />
            <el-option label="告警中" value="firing" />
          </el-select>
        </el-form-item>
        <el-form-item label="搜索">
          <el-input v-model="filter.q" clearable placeholder="名称 / PromQL" style="width: 200px" />
        </el-form-item>
      </el-form>
      <div class="toolbar-actions">
        <el-button @click="batch('enable')">批量启用</el-button>
        <el-button @click="batch('disable')">批量停用</el-button>
        <el-button type="danger" plain @click="batch('delete')">批量删除</el-button>
      </div>
    </div>

    <el-table
      :data="paged"
      stripe
      class="rules-table"
      :max-height="tableMaxHeight"
      @selection-change="(rows) => (selected = rows.map((r) => r.id))"
    >
      <el-table-column type="selection" width="48" fixed="left" />
      <el-table-column prop="name" label="名称" width="180" fixed="left" show-overflow-tooltip />
      <el-table-column label="级别" width="96" fixed="left">
        <template #default="{ row }"><span :class="sevClass(row.severity)">{{ row.severity }}</span></template>
      </el-table-column>
      <el-table-column label="分组" width="120" fixed="left" show-overflow-tooltip>
        <template #default="{ row }">{{ groupName(row.group_id) }}</template>
      </el-table-column>
      <el-table-column label="数据源" width="120" show-overflow-tooltip>
        <template #default="{ row }">{{ dsName(row.datasource_id) }}</template>
      </el-table-column>
      <el-table-column label="Labels" min-width="160" show-overflow-tooltip>
        <template #default="{ row }">
          <div v-if="labelsPairs(row).length" class="label-chips">
            <el-tag v-for="p in labelsPairs(row)" :key="p" size="small" effect="plain" class="label-chip">
              {{ p }}
            </el-tag>
          </div>
          <span v-else class="muted">—</span>
        </template>
      </el-table-column>
      <el-table-column label="标签分组" min-width="140" show-overflow-tooltip>
        <template #default="{ row }">
          <div v-if="tagsForRule(row).length" class="label-chips">
            <el-tag
              v-for="t in tagsForRule(row)"
              :key="t.id"
              size="small"
              type="success"
              effect="plain"
              class="label-chip"
            >
              {{ t.name }}
            </el-tag>
          </div>
          <span v-else class="muted">—</span>
        </template>
      </el-table-column>
      <el-table-column width="110">
        <template #header>
          <el-tooltip content="条件需持续满足多久才触发（如 0s / 1m / 5m）" placement="top">
            <span>持续 for</span>
          </el-tooltip>
        </template>
        <template #default="{ row }">
          <el-input
            v-model="row.for"
            size="small"
            class="cell-input mono"
            placeholder="0s"
            @focus="stashTiming(row)"
            @change="(v) => patchTiming(row, 'for', v)"
          />
        </template>
      </el-table-column>
      <el-table-column width="120">
        <template #header>
          <el-tooltip content="多久查询一次 PromQL（最小 5s，如 15s / 30s / 1m）" placement="top">
            <span>查询间隔</span>
          </el-tooltip>
        </template>
        <template #default="{ row }">
          <el-input
            v-model="row.eval_interval"
            size="small"
            class="cell-input mono"
            placeholder="30s"
            @focus="stashTiming(row)"
            @change="(v) => patchTiming(row, 'eval_interval', v)"
          />
        </template>
      </el-table-column>
      <el-table-column width="100" align="center">
        <template #header>
          <el-tooltip
            content="上次评估结果：正常 / 待触发(未满 for) / 告警中 / 异常"
            placement="top"
          >
            <span>评估状态</span>
          </el-tooltip>
        </template>
        <template #default="{ row }">
          <el-tag v-if="row.eval_state" :type="evalTagType(row.eval_state)" size="small" effect="plain">
            {{ evalStateText(row.eval_state) }}
          </el-tag>
          <span v-else class="muted">—</span>
        </template>
      </el-table-column>
      <el-table-column label="启用" width="80" align="center">
        <template #default="{ row }">
          <el-switch
            :model-value="!!row.enabled"
            inline-prompt
            active-text="开"
            inactive-text="关"
            @change="(v) => toggle(row, v)"
          />
        </template>
      </el-table-column>
      <el-table-column label="最近评估" width="160">
        <template #default="{ row }">{{ fmtTime(row.last_eval_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="140" fixed="right">
        <template #default="{ row }">
          <el-button link @click="open(row)">编辑</el-button>
          <el-button link type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <div class="pager">
      <el-pagination
        v-model:current-page="page.current"
        v-model:page-size="page.size"
        background
        layout="total, sizes, prev, pager, next, jumper"
        :total="filtered.length"
        :page-sizes="[10, 20, 50, 100]"
      />
    </div>

    <el-dialog v-model="visible" :title="editingId ? '编辑规则' : '新建规则'" width="640px">
      <el-form label-width="110px">
        <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
        <el-form-item label="备注"><el-input v-model="form.note" /></el-form-item>
        <el-form-item label="分组">
          <el-select v-model="form.group_id" style="width:100%">
            <el-option v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="数据源">
          <el-select v-model="form.datasource_id" style="width:100%">
            <el-option v-for="d in datasources" :key="d.id" :label="d.name" :value="d.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="PromQL"><el-input v-model="form.prom_ql" type="textarea" :rows="3" class="mono" /></el-form-item>
        <el-form-item label="级别">
          <el-select v-model="form.severity">
            <el-option label="critical" value="critical" />
            <el-option label="warning" value="warning" />
            <el-option label="info" value="info" />
          </el-select>
        </el-form-item>
        <el-form-item label="持续 for">
          <el-input v-model="form.for" style="width:160px" placeholder="0s / 1m / 5m" />
          <div class="field-hint">条件持续满足该时长后才触发（同 Prometheus for）</div>
        </el-form-item>
        <el-form-item label="查询间隔">
          <el-input v-model="form.eval_interval" style="width:160px" placeholder="15s / 30s / 1m" />
          <div class="field-hint">多久对数据源查询一次 PromQL（最小 5s）</div>
        </el-form-item>
        <el-form-item label="重复告警时间"><el-input v-model="form.cooldown" style="width:160px" placeholder="空=全局" /></el-form-item>
        <el-form-item label="Labels">
          <el-input v-model="form.labels" type="textarea" :rows="3" placeholder="k=v 每行一条" />
          <div v-if="formRelatedTags.length" class="field-hint related-tags">
            对应标签分组：
            <el-tag
              v-for="t in formRelatedTags"
              :key="t.id"
              size="small"
              type="success"
              effect="plain"
              class="label-chip"
            >
              {{ t.name }}
            </el-tag>
          </div>
          <div v-else class="field-hint">与标签分组同名的 label 值，或在标签中配置了本规则级别时会自动关联</div>
        </el-form-item>
        <el-form-item label="Annotations"><el-input v-model="form.annotations" type="textarea" placeholder="k=v 每行一条" /></el-form-item>
        <el-form-item label="启用"><el-switch v-model="form.enabled" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="visible = false">取消</el-button>
        <el-button type="primary" @click="submit">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="importVisible" title="导入 Prometheus 规则" width="720px">
      <el-form inline>
        <el-form-item label="数据源">
          <el-select v-model="importForm.datasource_id" style="width:200px" @change="loadPromRules">
            <el-option v-for="d in datasources" :key="d.id" :label="d.name" :value="d.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="分组">
          <el-select v-model="importForm.group_id" style="width:160px">
            <el-option v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="导入后启用"><el-switch v-model="importForm.enabled" /></el-form-item>
      </el-form>
      <el-table :data="importRules" height="360" @selection-change="(rows) => (importSelected = rows.map((r) => r.name))">
        <el-table-column type="selection" width="42" />
        <el-table-column prop="name" label="名称" min-width="160" />
        <el-table-column prop="group" label="组" width="120" />
        <el-table-column prop="query" label="Query" min-width="220" show-overflow-tooltip />
      </el-table>
      <template #footer>
        <el-button @click="importVisible = false">取消</el-button>
        <el-button type="primary" @click="doImport">导入{{ importSelected.length ? `（${importSelected.length}）` : '全部' }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.rules-table {
  width: 100%;
}
.rules-table :deep(.el-table__fixed),
.rules-table :deep(.el-table__fixed-right) {
  height: 100% !important;
}
.cell-input {
  width: 100%;
}
.cell-input :deep(.el-input__wrapper) {
  padding-left: 8px;
  padding-right: 8px;
}
.label-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  align-items: center;
}
.label-chip {
  max-width: 100%;
}
.related-tags {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}
</style>
