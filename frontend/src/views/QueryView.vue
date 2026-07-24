<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as echarts from 'echarts'
import { ElMessage } from 'element-plus'
import { Clock, Download, Plus, Search } from '@element-plus/icons-vue'
import { dsApi, ruleApi } from '@/api'

const HISTORY_KEY = 'saa_query_history'

const datasources = ref([])
const metrics = ref([])
const metricFilter = ref('')
const metricVisible = ref(false)
const historyVisible = ref(false)
const history = ref([])
const autocomplete = ref(true)
const loading = ref(false)

const panels = ref([newPanel()])

const TIME_PRESETS = [
  { label: '最近 1 分钟', value: '1m', start: 'now-1m', end: 'now' },
  { label: '最近 2 分钟', value: '2m', start: 'now-2m', end: 'now' },
  { label: '最近 3 分钟', value: '3m', start: 'now-3m', end: 'now' },
  { label: '最近 5 分钟', value: '5m', start: 'now-5m', end: 'now' },
  { label: '最近 15 分钟', value: '15m', start: 'now-15m', end: 'now' },
  { label: '最近 30 分钟', value: '30m', start: 'now-30m', end: 'now' },
  { label: '最近 1 小时', value: '1h', start: 'now-1h', end: 'now' },
  { label: '最近 3 小时', value: '3h', start: 'now-3h', end: 'now' },
  { label: '最近 6 小时', value: '6h', start: 'now-6h', end: 'now' },
  { label: '最近 12 小时', value: '12h', start: 'now-12h', end: 'now' },
  { label: '最近 24 小时', value: '24h', start: 'now-24h', end: 'now' },
  { label: '最近 7 天', value: '7d', start: 'now-7d', end: 'now' },
  { label: '最近 30 天', value: '30d', start: 'now-30d', end: 'now' },
  { label: '上个月', value: 'lastMonth', start: 'now-30d', end: 'now' },
]

const RANGE_RECENT_KEY = 'saa_query_range_recent'

function newPanel() {
  const now = new Date()
  return {
    id: `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
    datasource_id: '',
    prom_ql: '',
    tab: 'table',
    evalTime: null,
    range: '1h',
    rangeLabel: '最近 1 小时',
    startExpr: 'now-1h',
    endExpr: 'now',
    startPick: new Date(now.getTime() - 3600 * 1000),
    endPick: now,
    maxPoints: 1650,
    minStep: 15,
    chartType: 'line',
    timeOpen: false,
    presetFilter: '',
    samples: [],
    series: [],
    chartEl: null,
    chart: null,
  }
}

function loadRecentRanges() {
  try {
    return JSON.parse(localStorage.getItem(RANGE_RECENT_KEY) || '[]')
  } catch {
    return []
  }
}

const recentRanges = ref(loadRecentRanges())

function pushRecentRange(item) {
  recentRanges.value = [item, ...recentRanges.value.filter((x) => x.label !== item.label)].slice(0, 8)
  localStorage.setItem(RANGE_RECENT_KEY, JSON.stringify(recentRanges.value))
}

function parseRelTime(expr, now = new Date()) {
  const raw = String(expr || '').trim()
  if (!raw || raw === 'now') return new Date(now)
  const m = raw.match(/^now-(\d+)([smhdw])$/i)
  if (m) {
    const n = Number(m[1])
    const u = m[2].toLowerCase()
    const ms =
      u === 's' ? n * 1000 :
      u === 'm' ? n * 60 * 1000 :
      u === 'h' ? n * 3600 * 1000 :
      u === 'd' ? n * 86400 * 1000 :
      n * 7 * 86400 * 1000
    return new Date(now.getTime() - ms)
  }
  const t = Date.parse(raw)
  if (!Number.isNaN(t)) return new Date(t)
  return new Date(now)
}

function computeStep(start, end, maxPoints, minStepSec) {
  const spanSec = Math.max(1, (end.getTime() - start.getTime()) / 1000)
  const pts = Math.max(10, Number(maxPoints) || 1650)
  const minStep = Math.max(1, Number(minStepSec) || 15)
  const step = Math.max(minStep, Math.ceil(spanSec / pts))
  return `${step}s`
}

function applyPreset(panel, preset) {
  const now = new Date()
  panel.range = preset.value
  panel.rangeLabel = preset.label
  panel.startExpr = preset.start
  panel.endExpr = preset.end
  panel.startPick = parseRelTime(preset.start, now)
  panel.endPick = parseRelTime(preset.end, now)
  panel.evalTime = panel.endPick
  // 仅选中时间，不关弹窗、不自动查询；由「确定查询」确认
  pushRecentRange({ label: preset.label, value: preset.value, start: preset.start, end: preset.end })
}

function onCustomPick(panel) {
  // 手动改日期后视为自定义范围，仍等「确定查询」再关闭
  panel.range = 'custom'
}

function onTimePopVisible(panel, visible) {
  // 点选日期面板时不要关掉时间范围弹窗
  if (!visible && document.querySelector('.el-picker__popper')) {
    return
  }
  panel.timeOpen = visible
}

function confirmCustomRange(panel) {
  if (!panel.startPick || !panel.endPick) {
    ElMessage.warning('请选择开始和结束时间')
    return
  }
  const start = panel.startPick instanceof Date ? panel.startPick : new Date(panel.startPick)
  const end = panel.endPick instanceof Date ? panel.endPick : new Date(panel.endPick)
  if (!(end > start)) {
    ElMessage.warning('结束时间必须晚于开始时间')
    return
  }

  const preset = TIME_PRESETS.find((p) => p.value === panel.range)
  if (preset) {
    // 快捷相对时间：保持 now-1h 这类表达式
    const now = new Date()
    panel.startExpr = preset.start
    panel.endExpr = preset.end
    panel.startPick = parseRelTime(preset.start, now)
    panel.endPick = parseRelTime(preset.end, now)
    panel.evalTime = panel.endPick
    panel.rangeLabel = preset.label
    pushRecentRange({ label: preset.label, value: preset.value, start: preset.start, end: preset.end })
  } else {
    panel.startExpr = start.toISOString()
    panel.endExpr = end.toISOString()
    panel.evalTime = end
    const fmt = (d) => {
      const pad = (n) => String(n).padStart(2, '0')
      return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
    }
    panel.rangeLabel = `${fmt(start)} → ${fmt(end)}`
    panel.range = 'custom'
    pushRecentRange({
      label: panel.rangeLabel,
      value: 'custom',
      start: panel.startExpr,
      end: panel.endExpr,
    })
  }

  panel.timeOpen = false
  nextTick(() => {
    if (panel.prom_ql.trim()) runPanel(panel)
  })
}

function filteredPresets(panel) {
  const q = (panel.presetFilter || '').trim()
  if (!q) return TIME_PRESETS
  return TIME_PRESETS.filter((p) => p.label.includes(q) || p.value.includes(q))
}

const filteredMetrics = computed(() => {
  const q = metricFilter.value.trim().toLowerCase()
  const list = metrics.value || []
  if (!q) return list.slice(0, 200)
  return list.filter((m) => m.toLowerCase().includes(q)).slice(0, 200)
})

const suggestions = computed(() => {
  if (!autocomplete.value) return []
  return filteredMetrics.value.slice(0, 12)
})

function formatMetric(metric) {
  if (!metric || !Object.keys(metric).length) return '{}'
  return Object.entries(metric)
    .map(([k, v]) => `${k}="${v}"`)
    .join(', ')
}

function formatValue(raw) {
  const n = Number(raw)
  if (!Number.isFinite(n)) return raw
  return String(raw)
}

async function loadDs() {
  const d = await dsApi.list()
  datasources.value = (d.datasources || []).filter((x) => x.enabled !== false)
  const first = datasources.value[0]?.id || ''
  for (const p of panels.value) {
    if (!p.datasource_id) p.datasource_id = first
  }
  if (first) await loadMetrics(first)
}

async function loadMetrics(dsId) {
  if (!dsId) {
    metrics.value = []
    return
  }
  try {
    const d = await dsApi.metrics(dsId)
    metrics.value = d.values || []
  } catch {
    metrics.value = []
  }
}

function loadHistory() {
  try {
    history.value = JSON.parse(localStorage.getItem(HISTORY_KEY) || '[]')
  } catch {
    history.value = []
  }
}

function pushHistory(ql, dsId) {
  const item = { ql, dsId, at: Date.now() }
  history.value = [item, ...history.value.filter((h) => h.ql !== ql)].slice(0, 30)
  localStorage.setItem(HISTORY_KEY, JSON.stringify(history.value))
}

function applyHistory(item, panel) {
  panel.prom_ql = item.ql
  if (item.dsId) panel.datasource_id = item.dsId
  historyVisible.value = false
}

function pickMetric(name, panel) {
  panel.prom_ql = name
  metricVisible.value = false
}

function setTab(panel, tab) {
  panel.tab = tab
  nextTick(() => {
    if (panel.prom_ql.trim()) runPanel(panel)
  })
}

function onChartRef(panel, el) {
  // Ignore transient unmounts (e.g. loading mask) so the chart is not disposed/recreated.
  if (!el) return
  if (panel.chartEl === el && panel.chart) {
    panel.chart.resize()
    if (panel.series?.length) renderChart(panel)
    return
  }
  panel.chartEl = el
  if (panel.chart) {
    try {
      panel.chart.dispose()
    } catch (_) {}
  }
  panel.chart = echarts.init(el)
  if (panel.series?.length) renderChart(panel)
}

function disposePanelChart(panel) {
  panel.chart?.dispose()
  panel.chart = null
  panel.chartEl = null
}

function renderChart(panel) {
  if (!panel.chart || !panel.chartEl) return
  panel.chart.setOption(
    {
      color: ['#22d3ee', '#34d399', '#fbbf24', '#fb7185', '#a78bfa', '#38bdf8'],
      backgroundColor: 'transparent',
      tooltip: { trigger: 'axis' },
      legend: { type: 'scroll', top: 0, textStyle: { fontSize: 11, color: '#9fb4c7' } },
      grid: { left: 56, right: 24, top: 40, bottom: 36 },
      xAxis: {
        type: 'time',
        axisLabel: { color: '#7b93a8' },
        axisLine: { lineStyle: { color: 'rgba(34,211,238,0.25)' } },
        splitLine: { show: false },
      },
      yAxis: {
        type: 'value',
        scale: true,
        axisLabel: {
          color: '#7b93a8',
          formatter: (v) => formatValue(v),
        },
        splitLine: { lineStyle: { color: 'rgba(34,211,238,0.08)' } },
      },
      series: (panel.series || []).slice(0, 24).map((s, i) => ({
        name: formatMetric(s.metric) || `series-${i}`,
        type: panel.chartType === 'bar' ? 'bar' : 'line',
        showSymbol: false,
        smooth: panel.chartType === 'line' ? 0.15 : 0,
        barMaxWidth: 8,
        data: (s.values || []).map((p) => [p.ts * 1000, Number(p.value)]),
      })),
    },
    true,
  )
  nextTick(() => panel.chart?.resize())
}

async function runPanel(panel) {
  if (!panel.datasource_id) {
    ElMessage.warning('请选择数据源')
    return
  }
  if (!panel.prom_ql.trim()) {
    ElMessage.warning('请输入 PromQL')
    return
  }
  loading.value = true
  try {
    pushHistory(panel.prom_ql.trim(), panel.datasource_id)
    const now = new Date()
    if (panel.tab === 'table') {
      // Instant query at range end (same time picker as graph).
      const end = parseRelTime(panel.endExpr || 'now', now)
      const body = {
        datasource_id: panel.datasource_id,
        prom_ql: panel.prom_ql.trim(),
        mode: 'instant',
        time: end.toISOString(),
      }
      const r = await ruleApi.query(body)
      panel.samples = r.samples || []
    } else {
      const start = parseRelTime(panel.startExpr || 'now-1h', now)
      const end = parseRelTime(panel.endExpr || 'now', now)
      const step = computeStep(start, end, panel.maxPoints, panel.minStep)
      const r = await ruleApi.query({
        datasource_id: panel.datasource_id,
        prom_ql: panel.prom_ql.trim(),
        mode: 'range',
        start: start.toISOString(),
        end: end.toISOString(),
        step,
      })
      panel.series = r.series || []
      await nextTick()
      if (!panel.chart && panel.chartEl) {
        panel.chart = echarts.init(panel.chartEl)
      }
      renderChart(panel)
    }
  } finally {
    loading.value = false
    nextTick(() => panel.chart?.resize())
  }
}

function exportCSV(panel) {
  const rows = [['metric', 'value', 'ts']]
  for (const s of panel.samples || []) {
    rows.push([formatMetric(s.metric), s.value, s.ts ?? ''])
  }
  if (!panel.samples?.length) {
    ElMessage.warning('暂无表格数据可导出')
    return
  }
  const csv = rows.map((r) => r.map((c) => `"${String(c).replace(/"/g, '""')}"`).join(',')).join('\n')
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = `query-${Date.now()}.csv`
  a.click()
  URL.revokeObjectURL(a.href)
}

function addPanel() {
  const p = newPanel()
  p.datasource_id = panels.value[0]?.datasource_id || datasources.value[0]?.id || ''
  panels.value.push(p)
}

function removePanel(id) {
  if (panels.value.length <= 1) return
  const idx = panels.value.findIndex((p) => p.id === id)
  if (idx >= 0) {
    disposePanelChart(panels.value[idx])
    panels.value.splice(idx, 1)
  }
}

watch(
  () => panels.value.map((p) => p.datasource_id).join(','),
  async () => {
    const id = panels.value[0]?.datasource_id
    if (id) await loadMetrics(id)
  },
)

onMounted(async () => {
  loadHistory()
  await loadDs()
})

onBeforeUnmount(() => {
  for (const p of panels.value) disposePanelChart(p)
})
</script>

<template>
  <div class="query-page">
    <div class="topbar">
      <div class="left">
        <span class="field-label">数据源</span>
        <el-select
          :model-value="panels[0]?.datasource_id"
          class="ds-select"
          placeholder="选择 Prometheus"
          @update:model-value="(v) => panels.forEach((p) => (p.datasource_id = v))"
        >
          <el-option v-for="d in datasources" :key="d.id" :label="d.name" :value="d.id">
            <span class="ds-opt"><i class="prom-dot" />{{ d.name }}</span>
          </el-option>
        </el-select>
        <el-checkbox v-model="autocomplete" class="ac">启用自动补全</el-checkbox>
      </div>
    </div>

    <div v-for="(panel, idx) in panels" :key="panel.id" class="panel-card">
      <div class="query-row">
        <el-popover :visible="metricVisible && idx === 0" placement="bottom-start" :width="360" trigger="click">
          <template #reference>
            <button class="metrics-btn" type="button" @click="metricVisible = !metricVisible">
              内置指标 <span class="caret">›</span>
            </button>
          </template>
          <el-input v-model="metricFilter" placeholder="搜索指标名" clearable size="small" class="mb8" />
          <div class="metric-list">
            <button
              v-for="m in filteredMetrics"
              :key="m"
              type="button"
              class="metric-item"
              @click="pickMetric(m, panel)"
            >
              {{ m }}
            </button>
            <div v-if="!filteredMetrics.length" class="empty-mini">暂无指标</div>
          </div>
        </el-popover>

        <div class="ql-wrap">
          <el-input
            v-model="panel.prom_ql"
            class="ql-input"
            placeholder="请输入 PromQL 查询语句"
            clearable
            @keyup.enter="runPanel(panel)"
          />
          <div v-if="autocomplete && suggestions.length && panel.prom_ql && !panel.prom_ql.includes('(')" class="suggest">
            <button
              v-for="s in suggestions.filter((x) => x.toLowerCase().includes(panel.prom_ql.toLowerCase())).slice(0, 8)"
              :key="s"
              type="button"
              @click="panel.prom_ql = s"
            >
              {{ s }}
            </button>
          </div>
        </div>

        <el-popover :visible="historyVisible && idx === 0" placement="bottom-end" :width="420" trigger="click">
          <template #reference>
            <el-button class="hist-btn" @click="historyVisible = !historyVisible">
              <el-icon><Clock /></el-icon>
              历史记录
            </el-button>
          </template>
          <div class="hist-list">
            <button
              v-for="(h, i) in history"
              :key="i"
              type="button"
              class="hist-item"
              @click="applyHistory(h, panel)"
            >
              <code>{{ h.ql }}</code>
            </button>
            <div v-if="!history.length" class="empty-mini">暂无历史</div>
          </div>
        </el-popover>

        <el-button class="run-btn" type="primary" :loading="loading" @click="runPanel(panel)">
          <el-icon><Search /></el-icon>
          查询
        </el-button>
        <el-button v-if="panels.length > 1" text type="danger" @click="removePanel(panel.id)">移除</el-button>
      </div>

      <div class="result">
        <div class="tabs">
          <button type="button" :class="{ active: panel.tab === 'table' }" @click="setTab(panel, 'table')">表格</button>
          <button type="button" :class="{ active: panel.tab === 'graph' }" @click="setTab(panel, 'graph')">图表</button>
        </div>

        <div class="table-tools">
          <el-popover
            :visible="panel.timeOpen"
            placement="bottom-start"
            :width="560"
            :teleported="true"
            trigger="click"
            :persistent="true"
            @update:visible="(v) => onTimePopVisible(panel, v)"
          >
            <template #reference>
              <button type="button" class="range-btn">
                {{ panel.rangeLabel || '最近 1 小时' }}
              </button>
            </template>
            <div class="time-pop" @click.stop>
              <div class="time-left">
                <div class="time-field">
                  <label>开始时间</label>
                  <el-date-picker
                    v-model="panel.startPick"
                    type="datetime"
                    placeholder="选择开始时间"
                    style="width: 100%"
                    :teleported="false"
                    @change="onCustomPick(panel)"
                  />
                </div>
                <div class="time-field">
                  <label>{{ panel.tab === 'table' ? '评估时间（结束）' : '结束时间' }}</label>
                  <el-date-picker
                    v-model="panel.endPick"
                    type="datetime"
                    placeholder="选择结束时间"
                    style="width: 100%"
                    :teleported="false"
                    @change="onCustomPick(panel)"
                  />
                </div>
                <el-button class="confirm-btn" type="primary" @click.stop="confirmCustomRange(panel)">
                  确定查询
                </el-button>
                <div v-if="panel.tab === 'table'" class="recent-title">
                  表格为瞬时查询：使用结束时间作为评估点
                </div>
                <div class="recent-title">最近使用的时间范围</div>
                <button
                  v-for="(r, i) in recentRanges"
                  :key="i"
                  type="button"
                  class="preset-item"
                  @click.stop="applyPreset(panel, r)"
                >
                  {{ r.label }}
                </button>
                <div v-if="!recentRanges.length" class="empty-mini">暂无记录</div>
              </div>
              <div class="time-right">
                <el-input
                  v-model="panel.presetFilter"
                  placeholder="搜索快捷选项"
                  clearable
                  size="small"
                  class="mb8"
                >
                  <template #prefix><el-icon><Search /></el-icon></template>
                </el-input>
                <div class="preset-scroll">
                  <button
                    v-for="p in filteredPresets(panel)"
                    :key="p.value"
                    type="button"
                    class="preset-item"
                    :class="{ active: panel.range === p.value }"
                    @click.stop="applyPreset(panel, p)"
                  >
                    {{ p.label }}
                  </button>
                </div>
              </div>
            </div>
          </el-popover>

          <template v-if="panel.tab === 'table'">
            <el-button @click="exportCSV(panel)">
              <el-icon><Download /></el-icon>
              导出 CSV
            </el-button>
          </template>
          <template v-else>
            <div class="tool">
              <span>最大点数</span>
              <el-tooltip content="时间范围内最多取多少个点；点数越多曲线越细，请求也更重" placement="top">
                <el-input-number v-model="panel.maxPoints" :min="50" :max="10000" :step="50" controls-position="right" />
              </el-tooltip>
            </div>
            <div class="tool">
              <span>最小步长(秒)</span>
              <el-tooltip content="相邻两个点之间的最小间隔秒数，避免采样过密" placement="top">
                <el-input-number v-model="panel.minStep" :min="1" :max="3600" :step="1" controls-position="right" />
              </el-tooltip>
            </div>
            <div class="chart-type">
              <button
                type="button"
                :class="{ active: panel.chartType === 'line' }"
                title="折线图"
                @click="panel.chartType = 'line'; renderChart(panel)"
              >
                ╱╲
              </button>
              <button
                type="button"
                :class="{ active: panel.chartType === 'bar' }"
                title="柱状图"
                @click="panel.chartType = 'bar'; renderChart(panel)"
              >
                ▮▮
              </button>
            </div>
            <el-button size="small" @click="runPanel(panel)">刷新图表</el-button>
          </template>
        </div>

        <div v-loading="loading" class="result-body">
          <template v-if="panel.tab === 'table'">
            <el-table
              v-if="panel.samples.length"
              :data="panel.samples"
              stripe
              height="360"
              size="small"
            >
              <el-table-column label="序列" min-width="360">
                <template #default="{ row }">
                  <span class="mono">{{ formatMetric(row.metric) }}</span>
                </template>
              </el-table-column>
              <el-table-column label="数值" width="160">
                <template #default="{ row }">{{ formatValue(row.value) }}</template>
              </el-table-column>
            </el-table>
            <div v-else class="empty">
              <div class="empty-box" />
              <div>暂无数据</div>
            </div>
          </template>
          <template v-else>
            <div class="chart-wrap">
              <div
                class="chart"
                :class="{ 'is-empty': !panel.series.length }"
                :ref="(el) => onChartRef(panel, el)"
              />
              <div v-if="!panel.series.length && !loading" class="empty chart-empty">
                <div class="empty-box" />
                <div>暂无数据</div>
              </div>
            </div>
          </template>
        </div>
      </div>
    </div>

    <button type="button" class="add-panel" @click="addPanel">
      <el-icon><Plus /></el-icon>
      添加面板
    </button>
  </div>
</template>

<style scoped>
.query-page {
  margin: -20px;
  min-height: calc(100vh - 58px - 36px);
  background: transparent;
  border-radius: 18px;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}
.topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 16px;
  border-bottom: 1px solid rgba(34, 211, 238, 0.12);
  background: rgba(6, 14, 24, 0.55);
}
.left {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.ds-select { width: 220px; }
.field-label {
  color: #7b93a8;
  font-size: 12px;
  letter-spacing: 0.08em;
  text-transform: uppercase;
}
.ac { margin-left: 4px; color: #9fb4c7; }
.ds-opt { display: inline-flex; align-items: center; gap: 8px; }
.prom-dot {
  width: 10px;
  height: 10px;
  border-radius: 50%;
  background: linear-gradient(135deg, #e6522c, #f2a01c);
  box-shadow: 0 0 10px rgba(230, 82, 44, 0.55);
  display: inline-block;
}

.panel-card {
  border-bottom: 1px solid rgba(34, 211, 238, 0.1);
}
.query-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 12px 16px;
  border-bottom: 1px solid rgba(34, 211, 238, 0.08);
}
.metrics-btn {
  flex: 0 0 auto;
  height: 36px;
  padding: 0 12px;
  border: 1px solid rgba(34, 211, 238, 0.22);
  border-radius: 6px 0 0 6px;
  background: rgba(8, 20, 34, 0.85);
  color: #bae6fd;
  cursor: pointer;
  white-space: nowrap;
}
.caret { color: #67e8f9; margin-left: 2px; }
.ql-wrap {
  position: relative;
  flex: 1;
  min-width: 180px;
}
.ql-input :deep(.el-input__wrapper) {
  border-radius: 0 6px 6px 0;
  margin-left: -1px;
}
.suggest {
  position: absolute;
  z-index: 20;
  left: 0;
  right: 0;
  top: 100%;
  margin-top: 4px;
  background: #0e1a28;
  border: 1px solid rgba(34, 211, 238, 0.22);
  border-radius: 8px;
  box-shadow: 0 16px 40px rgba(0, 0, 0, 0.45);
  max-height: 220px;
  overflow: auto;
}
.suggest button {
  display: block;
  width: 100%;
  text-align: left;
  border: 0;
  background: transparent;
  padding: 8px 12px;
  font-family: var(--saa-mono);
  font-size: 12px;
  color: #dbeafe;
  cursor: pointer;
}
.suggest button:hover { background: rgba(34, 211, 238, 0.1); }
.hist-btn { color: #9fb4c7; }
.run-btn {
  font-weight: 650;
  letter-spacing: 0.04em;
}

.result { padding: 0 16px 16px; }
.tabs {
  display: flex;
  gap: 18px;
  border-bottom: 1px solid rgba(34, 211, 238, 0.12);
  margin-bottom: 12px;
}
.tabs button {
  border: 0;
  background: transparent;
  padding: 12px 2px 10px;
  color: #7b93a8;
  cursor: pointer;
  font-size: 14px;
  position: relative;
}
.tabs button.active {
  color: #67e8f9;
  font-weight: 650;
}
.tabs button.active::after {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  bottom: -1px;
  height: 2px;
  background: linear-gradient(90deg, #22d3ee, #34d399);
  border-radius: 2px;
  box-shadow: 0 0 10px rgba(34, 211, 238, 0.6);
}
.table-tools {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  margin-bottom: 12px;
}
.tool {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: #7b93a8;
  font-size: 13px;
}
.graph-tools { gap: 10px; }
.chart-wrap {
  position: relative;
  min-height: 380px;
}
.chart.is-empty {
  opacity: 0;
  pointer-events: none;
}
.chart-empty {
  position: absolute;
  inset: 0;
}
.range-btn {
  height: 32px;
  padding: 0 12px;
  border: 1px solid rgba(34, 211, 238, 0.45);
  border-radius: 6px;
  background: rgba(8, 20, 34, 0.8);
  color: #67e8f9;
  cursor: pointer;
  font-size: 13px;
  box-shadow: 0 0 14px rgba(34, 211, 238, 0.15);
}
.range-btn:hover { background: rgba(34, 211, 238, 0.12); }
.time-pop {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
  min-height: 320px;
}
.time-left, .time-right {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.time-field label {
  display: block;
  font-size: 12px;
  color: #7b93a8;
  margin-bottom: 4px;
}
.confirm-btn {
  width: 100%;
  margin-top: 4px;
}
.recent-title {
  margin-top: 8px;
  font-size: 12px;
  color: #647f96;
}
.preset-scroll {
  flex: 1;
  overflow: auto;
  max-height: 280px;
}
.preset-item {
  display: block;
  width: 100%;
  text-align: left;
  border: 0;
  background: transparent;
  padding: 8px 10px;
  border-radius: 6px;
  cursor: pointer;
  color: #c8d6e3;
  font-size: 13px;
}
.preset-item:hover { background: rgba(34, 211, 238, 0.08); }
.preset-item.active {
  background: rgba(34, 211, 238, 0.14);
  color: #67e8f9;
  font-weight: 600;
}
.chart-type {
  display: inline-flex;
  border: 1px solid rgba(34, 211, 238, 0.22);
  border-radius: 6px;
  overflow: hidden;
  margin-left: auto;
}
.chart-type button {
  width: 36px;
  height: 32px;
  border: 0;
  background: rgba(8, 20, 34, 0.85);
  color: #7b93a8;
  cursor: pointer;
}
.chart-type button.active {
  background: linear-gradient(135deg, #0891b2, #0d9488);
  color: #fff;
}
.chart-type button + button { border-left: 1px solid rgba(34, 211, 238, 0.18); }
.result-body {
  min-height: 320px;
  border: 1px solid rgba(34, 211, 238, 0.14);
  border-radius: 12px;
  overflow: hidden;
  background: rgba(6, 14, 24, 0.55);
}
.empty {
  height: 320px;
  display: grid;
  place-content: center;
  gap: 10px;
  color: #647f96;
  justify-items: center;
}
.empty-box {
  width: 56px;
  height: 56px;
  border-radius: 12px;
  border: 2px dashed rgba(34, 211, 238, 0.28);
  background:
    linear-gradient(135deg, transparent 45%, rgba(34, 211, 238, 0.2) 45%, rgba(34, 211, 238, 0.2) 55%, transparent 55%),
    linear-gradient(45deg, transparent 45%, rgba(34, 211, 238, 0.2) 45%, rgba(34, 211, 238, 0.2) 55%, transparent 55%);
  background-size: 12px 12px;
}
.chart { height: 380px; width: 100%; }

.add-panel {
  margin: 0;
  border: 0;
  border-top: 1px solid rgba(34, 211, 238, 0.12);
  background: rgba(6, 14, 24, 0.45);
  height: 44px;
  color: #7b93a8;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  width: 100%;
}
.add-panel:hover {
  color: #67e8f9;
  background: rgba(34, 211, 238, 0.08);
}

.metric-list, .hist-list {
  max-height: 280px;
  overflow: auto;
}
.metric-item, .hist-item {
  display: block;
  width: 100%;
  text-align: left;
  border: 0;
  background: transparent;
  padding: 8px 6px;
  cursor: pointer;
  border-radius: 6px;
  font-family: var(--saa-mono);
  font-size: 12px;
  color: #dbeafe;
}
.metric-item:hover, .hist-item:hover { background: rgba(34, 211, 238, 0.1); }
.empty-mini { color: #647f96; font-size: 12px; padding: 12px 4px; }
.mb8 { margin-bottom: 8px; }
.mono { font-size: 12px; }
</style>
