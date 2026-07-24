<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { CirclePlus, Delete } from '@element-plus/icons-vue'
import { dsApi, muteApi } from '@/api'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  title: { type: String, default: '屏蔽规则' },
  initial: { type: Object, default: () => ({}) },
  /** 从活跃告警打开：条件已自动识别，用户只需选时长 */
  lockTarget: { type: Boolean, default: false },
})

const emit = defineEmits(['update:modelValue', 'created'])

const visible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v),
})

const datasources = ref([])
const submitting = ref(false)

const OPS = [
  { label: '==', value: '==' },
  { label: '=~', value: '=~' },
  { label: 'in', value: 'in' },
  { label: 'not in', value: 'not in' },
  { label: '!=', value: '!=' },
  { label: '!~', value: '!~' },
]

const WEEKDAYS = [
  { label: '周一', value: 1 },
  { label: '周二', value: 2 },
  { label: '周三', value: 3 },
  { label: '周四', value: 4 },
  { label: '周五', value: 5 },
  { label: '周六', value: 6 },
  { label: '周日', value: 7 },
]

const form = reactive({
  tags: [],
  tagInput: '',
  datasource_type: 'prometheus',
  datasource_ids: [],
  severities: ['critical', 'warning', 'info'],
  labels: [{ key: '', op: '==', value: '' }],
  reason: '',
  time_type: 'fixed',
  starts_at: null,
  expires_at: null,
  periodic_windows: [
    { weekdays: [1, 2, 3, 4, 5, 6, 7], start_time: '00:00', end_time: '23:59' },
  ],
})

const locked = computed(() => !!props.lockTarget)

const fixedDurationText = computed(() => {
  const s = toDate(form.starts_at)
  const e = toDate(form.expires_at)
  if (!s || !e || !(e > s)) return '—'
  const ms = e.getTime() - s.getTime()
  const totalMin = Math.round(ms / 60000)
  const days = Math.floor(totalMin / (24 * 60))
  const hours = Math.floor((totalMin % (24 * 60)) / 60)
  const mins = totalMin % 60
  const parts = []
  if (days) parts.push(`${days} 天`)
  if (hours) parts.push(`${hours} 小时`)
  if (mins || !parts.length) parts.push(`${mins} 分钟`)
  return parts.join(' ')
})

const dsNames = computed(() => {
  if (!form.datasource_ids?.length) return '全部数据源'
  return form.datasource_ids
    .map((id) => datasources.value.find((d) => d.id === id)?.name || id)
    .join(', ')
})

const sevText = computed(() => {
  const map = { critical: '一级报警', warning: '二级报警', info: '三级报警' }
  return (form.severities || []).map((s) => map[s] || s).join('、') || '—'
})

function toDate(v) {
  if (!v) return null
  const d = v instanceof Date ? v : new Date(v)
  return Number.isNaN(d.getTime()) ? null : d
}

function emptyPeriodic() {
  return { weekdays: [1, 2, 3, 4, 5], start_time: '00:00', end_time: '23:59' }
}

function addPeriodic() {
  form.periodic_windows.push(emptyPeriodic())
}

function removePeriodic(idx) {
  form.periodic_windows.splice(idx, 1)
  if (!form.periodic_windows.length) form.periodic_windows.push(emptyPeriodic())
}

async function loadDatasources() {
  try {
    const d = await dsApi.list()
    datasources.value = (d.datasources || []).filter((x) => x.enabled !== false)
  } catch {
    datasources.value = []
  }
}

function upsertLabel(labels, key, value) {
  const hit = labels.find((l) => l.key === key || (key === 'rulename' && l.key === 'alertname'))
  if (hit) {
    hit.key = key
    hit.value = value
    hit.op = hit.op || '=='
    return
  }
  const empty = labels.find((l) => !l.key && !l.value)
  if (empty) {
    empty.key = key
    empty.value = value
    empty.op = '=='
  } else {
    labels.push({ key, op: '==', value })
  }
}

function normalizeSev(s) {
  const v = String(s || '').toLowerCase()
  if (['critical', 'disaster', 'fatal', 's1', 'p0'].includes(v)) return 'critical'
  if (['warning', 'warn', 's2', 'p1'].includes(v)) return 'warning'
  if (['info', 'information', 's3', 'p2'].includes(v)) return 'info'
  return 'warning'
}

function resetFromInitial() {
  const init = props.initial || {}
  const now = new Date()
  let labels = Array.isArray(init.labels) && init.labels.length
    ? init.labels.map((l) => ({ key: l.key || '', op: l.op || '==', value: l.value ?? '' }))
    : [{ key: '', op: '==', value: '' }]

  if (init.alertname || init.rulename) upsertLabel(labels, 'rulename', init.alertname || init.rulename)
  if (init.instance) upsertLabel(labels, 'instance', init.instance)
  if (init.hostname || init.nodename) upsertLabel(labels, 'nodename', init.hostname || init.nodename)

  labels = labels.filter((l) => l.key || l.value)
  if (!labels.length) labels = [{ key: '', op: '==', value: '' }]

  const rulename =
    labels.find((l) => l.key === 'rulename' || l.key === 'alertname')?.value ||
    init.alertname ||
    init.rulename ||
    ''

  let tags = [...(init.tags || [])]
  if (!tags.length && rulename) tags = [rulename]

  Object.assign(form, {
    tags,
    tagInput: '',
    datasource_type: init.datasource_type || 'prometheus',
    datasource_ids: [...(init.datasource_ids || [])],
    severities: init.severities?.length
      ? [...init.severities]
      : init.severity
        ? [normalizeSev(init.severity)]
        : ['critical', 'warning', 'info'],
    labels,
    reason: init.reason || (props.lockTarget ? '一键屏蔽' : ''),
    time_type: init.time_type || 'fixed',
    starts_at: init.starts_at ? toDate(init.starts_at) || now : now,
    expires_at: init.expires_at
      ? toDate(init.expires_at)
      : new Date(now.getTime() + 3600 * 1000),
    periodic_windows: Array.isArray(init.periodic_windows) && init.periodic_windows.length
      ? init.periodic_windows.map((w) => ({
          weekdays: [...(w.weekdays || [])],
          start_time: w.start_time || '00:00',
          end_time: w.end_time || '23:59',
        }))
      : [emptyPeriodic()],
  })

  // 仅手动新建时，单数据源可预填；一键屏蔽不要瞎填，否则可能匹配失败
  if (!props.value && !form.datasource_ids.length && datasources.value.length === 1) {
    form.datasource_ids = [datasources.value[0].id]
  }
  if (!form.datasource_ids.length && init.datasource_id) {
    form.datasource_ids = [init.datasource_id]
  }
}

function addLabel() {
  form.labels.push({ key: '', op: '==', value: '' })
}

function removeLabel(idx) {
  form.labels.splice(idx, 1)
  if (!form.labels.length) form.labels.push({ key: '', op: '==', value: '' })
}

function addTag() {
  const t = form.tagInput.trim()
  if (!t) return
  if (!form.tags.includes(t)) form.tags.push(t)
  form.tagInput = ''
}

function removeTag(t) {
  form.tags = form.tags.filter((x) => x !== t)
}

function labelValue(key) {
  const keys = key === 'rulename' ? ['rulename', 'alertname'] : [key]
  const hit = form.labels.find((l) => keys.includes(l.key))
  return (hit?.value || '').trim()
}

function ensureDefaults() {
  const rulename = labelValue('rulename')
  if (!form.tags.length && rulename) form.tags = [rulename]
  if (!form.reason.trim()) form.reason = locked.value ? '一键屏蔽' : '手动屏蔽'
}

function validate() {
  ensureDefaults()
  if (!form.tags.length) {
    ElMessage.warning('请填写规则标签')
    return false
  }
  const rulename = labelValue('rulename')
  const instance = labelValue('instance')
  if (!rulename) {
    ElMessage.warning('事件标签须包含 rulename（规则名）')
    return false
  }
  if (!instance) {
    ElMessage.warning('事件标签须包含 instance（实例名）')
    return false
  }
  if (!form.severities.length) {
    ElMessage.warning('请至少选择一个事件等级')
    return false
  }
  if (form.time_type === 'periodic') {
    if (!form.periodic_windows.length) {
      ElMessage.warning('请至少添加一条周期时段')
      return false
    }
    for (const w of form.periodic_windows) {
      if (!w.weekdays?.length) {
        ElMessage.warning('周期时段请选择星期')
        return false
      }
      if (!w.start_time || !w.end_time) {
        ElMessage.warning('周期时段请选择开始与结束时间')
        return false
      }
    }
  } else {
    if (!form.starts_at || !form.expires_at) {
      ElMessage.warning('请选择屏蔽开始与结束时间')
      return false
    }
    const s = toDate(form.starts_at)
    const e = toDate(form.expires_at)
    if (!s || !e || !(e > s)) {
      ElMessage.warning('结束时间必须晚于开始时间')
      return false
    }
  }
  return true
}

function buildBody() {
  ensureDefaults()
  const rulename = labelValue('rulename')
  const instance = labelValue('instance')
  const body = {
    tags: form.tags,
    datasource_type: form.datasource_type,
    datasource_ids: form.datasource_ids,
    severities: form.severities,
    label_matchers: form.labels
      .filter((l) => l.key.trim())
      .map((l) => ({ key: l.key.trim(), op: l.op || '==', value: l.value })),
    alertname: rulename,
    instance,
    hostname: labelValue('nodename') || labelValue('hostname'),
    reason: form.reason.trim() || '手动屏蔽',
    time_type: form.time_type,
  }
  if (form.time_type === 'periodic') {
    body.periodic_windows = form.periodic_windows.map((w) => ({
      weekdays: [...w.weekdays],
      start_time: w.start_time,
      end_time: w.end_time,
    }))
  } else {
    body.starts_at = toDate(form.starts_at).toISOString()
    body.expires_at = toDate(form.expires_at).toISOString()
    body.duration = fixedDurationText.value
  }
  return body
}

function testMute() {
  if (!validate()) return
  const n = form.labels.filter((l) => l.key.trim()).length
  const timeHint =
    form.time_type === 'periodic'
      ? `${form.periodic_windows.length} 条周期时段`
      : `时长 ${fixedDurationText.value}`
  ElMessage.success(`条件校验通过：${n} 条标签 · 等级 ${form.severities.length} · ${timeHint}`)
}

async function submit() {
  if (!validate()) return
  submitting.value = true
  try {
    await muteApi.create(buildBody())
    ElMessage.success('屏蔽规则已创建')
    visible.value = false
    emit('created')
  } finally {
    submitting.value = false
  }
}

watch(
  () => props.modelValue,
  async (v) => {
    if (v) {
      if (!datasources.value.length) await loadDatasources()
      resetFromInitial()
    }
  },
)

onMounted(loadDatasources)
</script>

<template>
  <el-dialog v-model="visible" :title="title" width="760px" destroy-on-close class="mute-dialog">
    <el-alert
      v-if="locked"
      type="success"
      :closable="false"
      show-icon
      class="auto-tip"
      title="已从活跃告警自动识别规则名、实例、主机及标签条件，请选择屏蔽时长后保存即可。"
    />

    <el-form label-width="110px" class="mute-form">
      <el-form-item label="规则标签" required>
        <div class="tags-row">
          <el-tag
            v-for="t in form.tags"
            :key="t"
            :closable="!locked"
            class="tag-item"
            @close="removeTag(t)"
          >{{ t }}</el-tag>
          <template v-if="!locked">
            <el-input
              v-model="form.tagInput"
              placeholder="输入后回车添加"
              style="width: 180px"
              @keyup.enter="addTag"
            />
            <el-button @click="addTag">添加</el-button>
          </template>
        </div>
      </el-form-item>

      <el-form-item label="屏蔽原因">
        <el-input
          v-model="form.reason"
          type="textarea"
          :rows="2"
          placeholder="说明屏蔽原因"
          :readonly="locked"
        />
      </el-form-item>

      <div class="section">筛选条件</div>

      <template v-if="locked">
        <el-form-item label="数据源">
          <span class="readonly-text">{{ form.datasource_type }} · {{ dsNames }}</span>
        </el-form-item>
        <el-form-item label="事件等级">
          <span class="readonly-text">{{ sevText }}</span>
        </el-form-item>
        <el-form-item label="事件标签">
          <div class="locked-labels">
            <div v-for="(row, idx) in form.labels" :key="idx" class="locked-label">
              <span v-if="idx > 0" class="and-inline">且</span>
              <code>{{ row.key }}</code>
              <span class="op">{{ row.op }}</span>
              <code>{{ row.value }}</code>
            </div>
          </div>
        </el-form-item>
      </template>

      <template v-else>
        <el-form-item label="数据源类型">
          <el-select v-model="form.datasource_type" style="width: 100%">
            <el-option label="Prometheus" value="prometheus" />
          </el-select>
        </el-form-item>
        <el-form-item label="数据源">
          <el-select
            v-model="form.datasource_ids"
            multiple
            filterable
            clearable
            collapse-tags
            collapse-tags-tooltip
            placeholder="选择数据源（可多选，空=全部）"
            style="width: 100%"
          >
            <el-option v-for="d in datasources" :key="d.id" :label="d.name" :value="d.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="事件等级" required>
          <el-checkbox-group v-model="form.severities">
            <el-checkbox label="critical">一级报警</el-checkbox>
            <el-checkbox label="warning">二级报警</el-checkbox>
            <el-checkbox label="info">三级报警</el-checkbox>
          </el-checkbox-group>
        </el-form-item>
        <el-form-item label="事件标签" required>
          <div class="labels-box">
            <div class="labels-tools">
              <el-button type="primary" link :icon="CirclePlus" @click="addLabel">添加条件</el-button>
            </div>
            <div v-for="(row, idx) in form.labels" :key="idx" class="label-row">
              <span v-if="idx > 0" class="and">且</span>
              <span v-else class="and ghost" />
              <el-input v-model="row.key" placeholder="标签名，如 rulename" class="lab-key" />
              <el-select v-model="row.op" class="lab-op">
                <el-option v-for="o in OPS" :key="o.value" :label="o.label" :value="o.value" />
              </el-select>
              <el-input
                v-model="row.value"
                :placeholder="row.op === 'in' || row.op === 'not in' ? '多个值用逗号分隔' : '标签值'"
                class="lab-val"
              />
              <el-button :icon="Delete" circle size="small" plain type="danger" @click="removeLabel(idx)" />
            </div>
            <div class="labels-hint">可自行添加多条；须包含 rulename 与 instance</div>
          </div>
        </el-form-item>
      </template>

      <div class="section">{{ locked ? '选择屏蔽时长' : '屏蔽时长' }}</div>

      <el-form-item label="屏蔽时间类型">
        <el-radio-group v-model="form.time_type">
          <el-radio value="fixed">固定时间</el-radio>
          <el-radio value="periodic">周期时间</el-radio>
        </el-radio-group>
      </el-form-item>

      <template v-if="form.time_type === 'fixed'">
        <el-form-item label="开始时间" required>
          <el-date-picker
            v-model="form.starts_at"
            type="datetime"
            placeholder="屏蔽开始时间"
            style="width: 100%"
          />
        </el-form-item>
        <el-form-item label="结束时间" required>
          <el-date-picker
            v-model="form.expires_at"
            type="datetime"
            placeholder="屏蔽结束时间"
            style="width: 100%"
          />
        </el-form-item>
        <el-form-item label="屏蔽时长">
          <el-input :model-value="fixedDurationText" readonly />
        </el-form-item>
      </template>

      <template v-else>
        <el-form-item label="屏蔽时间" required>
          <div class="periodic-box">
            <div class="periodic-tools">
              <el-button type="primary" link :icon="CirclePlus" @click="addPeriodic">添加时段</el-button>
            </div>
            <div v-for="(w, idx) in form.periodic_windows" :key="idx" class="periodic-row">
              <el-select
                v-model="w.weekdays"
                multiple
                collapse-tags
                collapse-tags-tooltip
                placeholder="选择星期"
                class="weekday-select"
              >
                <el-option v-for="d in WEEKDAYS" :key="d.value" :label="d.label" :value="d.value" />
              </el-select>
              <el-time-picker
                v-model="w.start_time"
                format="HH:mm"
                value-format="HH:mm"
                placeholder="开始时间"
                class="tod-select"
              />
              <span class="tod-sep">至</span>
              <el-time-picker
                v-model="w.end_time"
                format="HH:mm"
                value-format="HH:mm"
                placeholder="结束时间"
                class="tod-select"
              />
              <el-button :icon="Delete" circle size="small" plain type="danger" @click="removePeriodic(idx)" />
            </div>
            <div class="labels-hint">可添加多条周期；跨天时段请设结束时间早于开始时间（如 22:00–06:00）</div>
          </div>
        </el-form-item>
      </template>
    </el-form>

    <template #footer>
      <el-button type="primary" :loading="submitting" @click="submit">
        {{ locked ? '确认屏蔽' : '保存' }}
      </el-button>
      <el-button v-if="!locked" @click="testMute">测试</el-button>
      <el-button @click="visible = false">取消</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.auto-tip {
  margin-bottom: 16px;
}
.section {
  margin: 8px 0 14px;
  padding-bottom: 8px;
  border-bottom: 1px solid rgba(94, 234, 212, 0.12);
  color: #e2eef8;
  font-size: 14px;
  font-weight: 600;
}
.tags-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  width: 100%;
}
.tag-item { margin: 0; }
.readonly-text {
  color: #c8d9e8;
  line-height: 1.6;
}
.locked-labels {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.locked-label {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 13px;
}
.locked-label code {
  padding: 2px 8px;
  border-radius: 6px;
  background: rgba(15, 23, 42, 0.65);
  color: #7dd3fc;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}
.locked-label .op {
  color: var(--saa-muted, #7b93a8);
}
.and-inline {
  color: var(--saa-muted, #7b93a8);
  margin-right: 2px;
}
.labels-box {
  width: 100%;
  position: relative;
  padding-top: 2px;
}
.labels-tools {
  position: absolute;
  right: 0;
  top: -34px;
}
.label-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
  width: 100%;
}
.and {
  flex: 0 0 28px;
  text-align: center;
  color: var(--saa-muted, #7b93a8);
  font-size: 13px;
}
.and.ghost { visibility: hidden; }
.lab-key { width: 150px; flex: 0 0 150px; }
.lab-op { width: 100px; flex: 0 0 100px; }
.lab-val { flex: 1; min-width: 0; }
.labels-hint {
  margin-top: 2px;
  color: var(--saa-muted, #7b93a8);
  font-size: 12px;
}
.time-row {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
}
.periodic-box {
  width: 100%;
  position: relative;
  padding-top: 2px;
}
.periodic-tools {
  position: absolute;
  right: 0;
  top: -34px;
}
.periodic-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 10px;
  width: 100%;
  flex-wrap: wrap;
}
.weekday-select {
  flex: 1.4;
  min-width: 200px;
}
.tod-select {
  width: 120px;
}
.tod-sep {
  color: var(--saa-muted, #7b93a8);
  font-size: 13px;
}
</style>
