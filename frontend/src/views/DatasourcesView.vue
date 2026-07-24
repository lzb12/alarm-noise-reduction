<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { dsApi, groupApi } from '@/api'
import { fmtTime } from '@/utils/format'

const loading = ref(false)
const rows = ref([])
const groups = ref([])
const visible = ref(false)
const editingId = ref(null)
const form = reactive({
  name: '',
  url: '',
  username: '',
  password: '',
  group_id: 'group-default',
  enabled: true,
})
const testHint = ref('')
const syncLabelKey = ref('')
const syncing = ref(false)
const lastSync = ref(null)
const promPreview = ref([])

const syncVisible = ref(false)
const syncForm = reactive({
  datasource_id: '',
  datasource_name: '',
  group_id: 'group-default',
  label_key: '',
})

async function load() {
  loading.value = true
  try {
    const [d, g] = await Promise.all([dsApi.list(), groupApi.list()])
    rows.value = d.datasources || []
    groups.value = g.groups || []
  } finally {
    loading.value = false
  }
}

function groupName(id) {
  return groups.value.find((g) => g.id === id)?.name || id || '默认'
}

function openDialog(row = null) {
  editingId.value = row?.id || null
  Object.assign(form, {
    name: row?.name || '',
    url: row?.url || '',
    username: row?.username || '',
    password: row?.password === '********' ? '' : (row?.password || ''),
    group_id: row?.group_id || 'group-default',
    enabled: row ? !!row.enabled : true,
  })
  testHint.value = ''
  syncLabelKey.value = ''
  lastSync.value = null
  promPreview.value = []
  visible.value = true
}

async function probe() {
  const r = await dsApi.probe({
    name: form.name,
    url: form.url,
    username: form.username,
    password: form.password,
  })
  testHint.value = r.message || (r.ok ? 'OK' : '失败')
  if (r.ok) {
    ElMessage.success(`${r.message}${r.alert_rules ? ` · 规则 ${r.alert_rules} 条` : ''}`)
  }
}

async function toggleEnabled(row, enabled) {
  const prev = row.enabled
  row.enabled = enabled
  try {
    await dsApi.update(row.id, { enabled })
  } catch (e) {
    row.enabled = prev
    throw e
  }
}

async function submit() {
  const body = {
    name: form.name.trim(),
    url: form.url.trim(),
    username: form.username.trim(),
    password: form.password,
    group_id: form.group_id,
    enabled: form.enabled,
  }
  let id = editingId.value
  if (editingId.value) {
    const upd = { ...body }
    if (!upd.password) delete upd.password
    await dsApi.update(editingId.value, upd)
  } else {
    const res = await dsApi.create(body)
    id = res.datasource?.id
  }
  ElMessage.success('已保存')
  if (id) {
    try {
      await previewRules(id)
      await doSync(id, { group_id: form.group_id, label_key: syncLabelKey.value }, false)
    } catch (e) {
      ElMessage.warning(e.message || '已保存数据源，但同步 Prometheus 规则失败')
    }
  }
  visible.value = false
  load()
}

async function previewRules(id) {
  const d = await dsApi.promRules(id)
  promPreview.value = d.rules || []
}

async function doSync(id, opts = {}, toast = true) {
  syncing.value = true
  try {
    const body = {}
    const labelKey = opts.label_key ?? syncLabelKey.value
    const groupId = opts.group_id
    if (labelKey) body.label_key = labelKey
    if (groupId) body.group_id = groupId
    const r = await dsApi.sync(id, body)
    lastSync.value = r
    if (r.suggested_keys?.length && !syncLabelKey.value) {
      syncLabelKey.value = r.label_key || r.suggested_keys[0]
    }
    if (toast) {
      ElMessage.success(
        `同步完成：导入 ${r.rules_imported} 条规则到「${groupName(r.group_id || groupId)}」，` +
          `标签分组新建 ${r.tags_created} / 更新 ${r.tags_updated}` +
          (r.label_key ? `（按 ${r.label_key}）` : ''),
      )
    }
    return r
  } finally {
    syncing.value = false
  }
}

async function test(row) {
  const r = await dsApi.test(row.id)
  ElMessage[r.ok ? 'success' : 'error'](r.message || (r.ok ? 'OK' : '失败'))
}

function openSyncDialog(row) {
  Object.assign(syncForm, {
    datasource_id: row.id,
    datasource_name: row.name,
    group_id: row.group_id || 'group-default',
    label_key: syncLabelKey.value || '',
  })
  syncVisible.value = true
}

async function confirmSync() {
  if (!syncForm.group_id) {
    ElMessage.warning('请选择业务分组')
    return
  }
  syncVisible.value = false
  try {
    await previewRules(syncForm.datasource_id)
    await doSync(
      syncForm.datasource_id,
      { group_id: syncForm.group_id, label_key: syncForm.label_key },
      true,
    )
    load()
  } catch (e) {
    ElMessage.error(e.message || '同步失败')
  }
}

async function syncFromEdit() {
  if (!editingId.value) return
  await doSync(editingId.value, { group_id: form.group_id, label_key: syncLabelKey.value }, true)
}

async function remove(row) {
  await ElMessageBox.confirm(`删除数据源「${row.name}」？`, '确认')
  await dsApi.remove(row.id)
  ElMessage.success('已删除')
  load()
}

onMounted(load)
</script>

<template>
  <div v-loading="loading">
    <div class="page-head">
      <div>
        <h2>数据源</h2>
        <div class="muted">添加后自动拉取 Prometheus 规则；若规则带标签，会按标签生成标签分组</div>
      </div>
      <div class="page-head-actions">
        <el-button @click="load">刷新</el-button>
        <el-button type="primary" @click="openDialog()">添加</el-button>
      </div>
    </div>
    <el-table :data="rows" stripe>
      <el-table-column prop="name" label="名称" min-width="140" />
      <el-table-column prop="url" label="URL" min-width="220" show-overflow-tooltip />
      <el-table-column label="分组" width="140">
        <template #default="{ row }">{{ groupName(row.group_id) }}</template>
      </el-table-column>
      <el-table-column label="启用" width="80" align="center">
        <template #default="{ row }">
          <el-switch
            :model-value="!!row.enabled"
            inline-prompt
            active-text="开"
            inactive-text="关"
            @change="(v) => toggleEnabled(row, v)"
          />
        </template>
      </el-table-column>
      <el-table-column label="更新" width="170">
        <template #default="{ row }">{{ fmtTime(row.updated_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="260" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click="test(row)">测试</el-button>
          <el-button link type="success" :loading="syncing" @click="openSyncDialog(row)">同步规则</el-button>
          <el-button link @click="openDialog(row)">编辑</el-button>
          <el-button link type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="visible" :title="editingId ? '编辑数据源' : '添加数据源'" width="560px">
      <el-form label-width="100px">
        <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
        <el-form-item label="URL"><el-input v-model="form.url" placeholder="http://prometheus:9090" /></el-form-item>
        <el-form-item label="用户名"><el-input v-model="form.username" /></el-form-item>
        <el-form-item label="密码"><el-input v-model="form.password" type="password" show-password placeholder="编辑时留空则不改" /></el-form-item>
        <el-form-item label="分组">
          <el-select v-model="form.group_id" style="width:100%">
            <el-option v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="启用"><el-switch v-model="form.enabled" /></el-form-item>
        <el-form-item v-if="editingId" label="分组标签键">
          <el-input v-model="syncLabelKey" placeholder="留空自动选择 team/service/group…" clearable />
        </el-form-item>
        <div v-if="testHint" class="muted tip">{{ testHint }}</div>
        <div v-if="lastSync" class="muted tip">
          上次同步：规则 {{ lastSync.rules_total }}（新建 {{ lastSync.rules_imported }}）·
          标签分组 +{{ lastSync.tags_created }} / ~{{ lastSync.tags_updated }}
          <span v-if="lastSync.label_key"> · 标签键 {{ lastSync.label_key }}</span>
        </div>
      </el-form>
      <template #footer>
        <el-button @click="probe">测试连接</el-button>
        <el-button v-if="editingId" :loading="syncing" @click="syncFromEdit">同步规则/标签分组</el-button>
        <el-button @click="visible = false">取消</el-button>
        <el-button type="primary" :loading="syncing" @click="submit">保存并同步</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="syncVisible" title="同步规则" width="480px">
      <el-form label-width="100px">
        <el-form-item label="数据源">
          <el-input :model-value="syncForm.datasource_name" readonly />
        </el-form-item>
        <el-form-item label="业务分组" required>
          <el-select v-model="syncForm.group_id" style="width: 100%" placeholder="选择同步到的业务分组">
            <el-option v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
          </el-select>
          <div class="field-hint">默认当前数据源所属分组，规则与标签分组将导入到所选分组</div>
        </el-form-item>
        <el-form-item label="分组标签键">
          <el-input v-model="syncForm.label_key" placeholder="留空自动选择 team/service/group…" clearable />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="syncVisible = false">取消</el-button>
        <el-button type="primary" :loading="syncing" @click="confirmSync">开始同步</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.tip { margin: 0 0 8px 100px; line-height: 1.5; }
</style>
