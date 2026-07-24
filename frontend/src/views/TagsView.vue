<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { groupApi, tagApi } from '@/api'

const loading = ref(false)
const saving = ref(false)
const groups = ref([])
const tags = ref([])
const targets = ref([])
const groupId = ref('group-default')
const nameKeyword = ref('')
const page = reactive({ current: 1, size: 20 })
const filterKind = ref('all')
const targetKeyword = ref('')

const dialogVisible = ref(false)
const editingId = ref('')
const dialogCheckAll = ref(false)
const dialogTokens = ref([])
const dialogTargets = ref([])
const dialogTags = ref([])
const dialogLoading = ref(false)
const form = reactive({ name: '', group_id: 'group-default', description: '' })

function groupName(id) {
  return groups.value.find((g) => g.id === id)?.name || id
}

/** token -> tag names already owning this target (within current dialog group). */
const tokenTagNames = computed(() => {
  const map = {}
  for (const t of dialogTags.value) {
    for (const tok of t.targets || []) {
      if (!map[tok]) map[tok] = []
      map[tok].push(t.name)
    }
  }
  return map
})

function tagsForToken(token) {
  const names = tokenTagNames.value[token]
  if (!names?.length) return '—'
  return names.join('、')
}

async function loadDialogTags(gid) {
  const d = await tagApi.list(gid)
  dialogTags.value = d.tags || []
}

const filteredDialogTargets = computed(() => {
  let list = dialogTargets.value || []
  if (filterKind.value === 'host') list = list.filter((t) => t.kind !== 'domain')
  if (filterKind.value === 'domain') list = list.filter((t) => t.kind === 'domain')
  const q = targetKeyword.value.trim().toLowerCase()
  if (q) {
    list = list.filter((t) =>
      [t.display, t.instance, t.job, t.datasource, t.token].some((x) =>
        String(x || '').toLowerCase().includes(q),
      ),
    )
  }
  return list
})

async function loadBase() {
  const g = await groupApi.list()
  groups.value = g.groups || []
  if (!groups.value.find((x) => x.id === groupId.value) && groups.value.length) {
    groupId.value = groups.value[0].id
  }
}

async function loadTags() {
  loading.value = true
  try {
    const [d, tgts] = await Promise.all([
      tagApi.list(groupId.value),
      loadTargetsFor(groupId.value),
    ])
    tags.value = d.tags || []
    groupTargets.value = tgts
  } finally {
    loading.value = false
  }
}

async function loadTargetsFor(gid) {
  const d = await tagApi.targets(gid)
  return d.targets || []
}

const groupTargets = ref([])

const filteredTags = computed(() => {
  const q = nameKeyword.value.trim().toLowerCase()
  if (!q) return tags.value
  return tags.value.filter((t) => (t.name || '').toLowerCase().includes(q))
})

const pagedTags = computed(() => {
  const start = (page.current - 1) * page.size
  return filteredTags.value.slice(start, start + page.size)
})

watch(
  () => [nameKeyword.value, page.size, groupId.value],
  () => {
    page.current = 1
  },
)

watch(filteredTags, (list) => {
  const maxPage = Math.max(1, Math.ceil(list.length / page.size) || 1)
  if (page.current > maxPage) page.current = maxPage
})

const targetByToken = computed(() => {
  const m = {}
  for (const t of groupTargets.value) m[t.token] = t
  return m
})

function resolveTargetMeta(token) {
  const t = targetByToken.value[token]
  if (!t) return { kind: '—', label: token, job: '', ds: '' }
  return {
    kind: t.kind === 'domain' ? '域名' : '主机',
    label: t.display || t.instance || token,
    job: t.job || '',
    ds: t.datasource || '',
  }
}

async function openCreate() {
  editingId.value = ''
  form.name = ''
  form.description = ''
  form.group_id = groupId.value
  dialogTokens.value = []
  dialogCheckAll.value = false
  filterKind.value = 'all'
  targetKeyword.value = ''
  dialogVisible.value = true
  dialogLoading.value = true
  try {
    const [tgts] = await Promise.all([
      loadTargetsFor(form.group_id),
      loadDialogTags(form.group_id),
    ])
    dialogTargets.value = tgts
  } finally {
    dialogLoading.value = false
  }
}

async function openEdit(tag) {
  editingId.value = tag.id
  form.name = tag.name || ''
  form.description = tag.description || ''
  form.group_id = tag.group_id || groupId.value
  dialogTokens.value = [...(tag.targets || [])]
  dialogCheckAll.value = false
  filterKind.value = 'all'
  targetKeyword.value = ''
  dialogVisible.value = true
  dialogLoading.value = true
  try {
    const [tgts] = await Promise.all([
      loadTargetsFor(form.group_id),
      loadDialogTags(form.group_id),
    ])
    dialogTargets.value = tgts
  } finally {
    dialogLoading.value = false
  }
}

watch(
  () => form.group_id,
  async (gid, old) => {
    if (!dialogVisible.value || !gid || gid === old) return
    dialogLoading.value = true
    try {
      const [tgts] = await Promise.all([loadTargetsFor(gid), loadDialogTags(gid)])
      dialogTargets.value = tgts
      // keep selections that still exist
      const set = new Set(dialogTargets.value.map((t) => t.token))
      dialogTokens.value = dialogTokens.value.filter((t) => set.has(t))
      dialogCheckAll.value = false
    } finally {
      dialogLoading.value = false
    }
  },
)

function onDialogCheckAll(v) {
  const tokens = filteredDialogTargets.value.map((t) => t.token)
  if (v) {
    dialogTokens.value = [...new Set([...dialogTokens.value, ...tokens])]
  } else {
    const drop = new Set(tokens)
    dialogTokens.value = dialogTokens.value.filter((t) => !drop.has(t))
  }
}

function toggleToken(token, checked) {
  if (checked) {
    dialogTokens.value = [...new Set([...dialogTokens.value, token])]
  } else {
    dialogTokens.value = dialogTokens.value.filter((x) => x !== token)
  }
}

async function saveTag() {
  const name = form.name.trim()
  if (!name) {
    ElMessage.warning('请填写标签名称')
    return
  }
  saving.value = true
  try {
    const body = {
      name,
      group_id: form.group_id,
      description: form.description.trim(),
      targets: dialogTokens.value,
    }
    if (editingId.value) {
      await tagApi.update(editingId.value, body)
      ElMessage.success('标签分组已更新')
    } else {
      const res = await tagApi.create(body)
      ElMessage.success(`标签分组已创建（已勾选 ${dialogTokens.value.length} 个目标）`)
      if (res.tag?.id) {
        // keep list in sync
      }
    }
    dialogVisible.value = false
    groupId.value = form.group_id
    await loadTags()
  } finally {
    saving.value = false
  }
}

async function deleteTag(tag) {
  await ElMessageBox.confirm(`确认删除标签分组「${tag.name}」？`, '确认')
  await tagApi.remove(tag.id)
  ElMessage.success('已删除')
  loadTags()
}

watch(groupId, () => loadTags())

onMounted(async () => {
  await loadBase()
  await loadTags()
})
</script>

<template>
  <div v-loading="loading">
    <div class="page-head">
      <div>
        <h2>标签分组</h2>
        <div class="muted">点击左侧箭头可展开查看已勾选实例；需要改勾选时再点编辑</div>
      </div>
      <div class="page-head-actions">
        <el-button @click="loadTags">刷新</el-button>
        <el-button type="primary" @click="openCreate">新建标签</el-button>
      </div>
    </div>

    <el-form inline class="filters">
      <el-form-item label="业务分组">
        <el-select v-model="groupId" style="width: 200px">
          <el-option v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
        </el-select>
      </el-form-item>
      <el-form-item label="标签名称">
        <el-input
          v-model="nameKeyword"
          clearable
          placeholder="搜索标签名称"
          style="width: 220px"
        />
      </el-form-item>
      <el-form-item>
        <span class="muted">共 {{ filteredTags.length }} 条</span>
      </el-form-item>
    </el-form>

    <el-table :data="pagedTags" stripe row-key="id" empty-text="暂无标签分组，点击右上角「新建标签」">
      <el-table-column type="expand">
        <template #default="{ row }">
          <div class="expand-box">
            <div v-if="!(row.targets || []).length" class="muted">暂无勾选实例</div>
            <el-table
              v-else
              :data="(row.targets || []).map((tok) => ({ token: tok, ...resolveTargetMeta(tok) }))"
              size="small"
              stripe
              class="expand-table"
            >
              <el-table-column prop="kind" label="类型" width="80" />
              <el-table-column label="实例" min-width="220">
                <template #default="{ row: t }">
                  <span class="mono">{{ t.label }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="job" label="Job" width="140" />
              <el-table-column prop="ds" label="数据源" width="140" />
            </el-table>
          </div>
        </template>
      </el-table-column>
      <el-table-column prop="name" label="标签名称" min-width="160" />
      <el-table-column label="业务分组" width="140">
        <template #default="{ row }">{{ groupName(row.group_id) }}</template>
      </el-table-column>
      <el-table-column label="已选目标" width="110">
        <template #default="{ row }">{{ (row.targets || []).length }}</template>
      </el-table-column>
      <el-table-column prop="description" label="描述" min-width="200" show-overflow-tooltip />
      <el-table-column label="操作" width="160" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
          <el-button link type="danger" @click="deleteTag(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <div class="pager">
      <el-pagination
        v-model:current-page="page.current"
        v-model:page-size="page.size"
        background
        layout="total, sizes, prev, pager, next, jumper"
        :total="filteredTags.length"
        :page-sizes="[10, 20, 50, 100]"
      />
    </div>

    <el-dialog
      v-model="dialogVisible"
      :title="editingId ? '编辑标签分组' : '新建标签分组'"
      width="820px"
      destroy-on-close
    >
      <el-form label-width="88px">
        <el-form-item label="标签名称" required>
          <el-input v-model="form.name" placeholder="例如：核心业务机、公网域名" />
        </el-form-item>
        <el-form-item label="业务分组">
          <el-select v-model="form.group_id" style="width: 100%">
            <el-option v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="描述">
          <el-input v-model="form.description" type="textarea" :rows="2" placeholder="可选" />
        </el-form-item>
      </el-form>

      <div class="pick-head">
        <div class="pick-title">
          勾选主机 / 域名
          <span class="muted">已选 {{ dialogTokens.length }} 个</span>
        </div>
        <div class="pick-filters">
          <el-radio-group v-model="filterKind" size="small">
            <el-radio-button value="all">全部</el-radio-button>
            <el-radio-button value="host">主机</el-radio-button>
            <el-radio-button value="domain">域名</el-radio-button>
          </el-radio-group>
          <el-input
            v-model="targetKeyword"
            clearable
            size="small"
            placeholder="搜索目标"
            style="width: 180px"
          />
        </div>
      </div>

      <el-table
        v-loading="dialogLoading"
        :data="filteredDialogTargets"
        stripe
        height="360"
        size="small"
        empty-text="未发现目标，请确认该业务分组下有启用的数据源"
      >
        <el-table-column width="48">
          <template #header>
            <el-checkbox v-model="dialogCheckAll" @change="onDialogCheckAll" />
          </template>
          <template #default="{ row }">
            <el-checkbox
              :model-value="dialogTokens.includes(row.token)"
              @change="(v) => toggleToken(row.token, v)"
            />
          </template>
        </el-table-column>
        <el-table-column label="类型" width="80">
          <template #default="{ row }">{{ row.kind === 'domain' ? '域名' : '主机' }}</template>
        </el-table-column>
        <el-table-column label="目标" min-width="200">
          <template #default="{ row }">
            <span class="mono">{{ row.display || row.instance }}</span>
          </template>
        </el-table-column>
        <el-table-column label="所属标签" min-width="140" show-overflow-tooltip>
          <template #default="{ row }">
            <span :class="tagsForToken(row.token) === '—' ? 'muted' : 'tag-names'">
              {{ tagsForToken(row.token) }}
            </span>
          </template>
        </el-table-column>
        <el-table-column prop="job" label="Job" width="110" />
        <el-table-column prop="datasource" label="数据源" width="110" />
      </el-table>

      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveTag">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.pick-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin: 8px 0 10px;
  flex-wrap: wrap;
}
.pick-title {
  font-weight: 600;
  display: flex;
  align-items: center;
  gap: 10px;
}
.pick-filters {
  display: flex;
  align-items: center;
  gap: 10px;
}
.tag-names {
  color: #67e8f9;
  font-size: 12px;
}
.expand-box {
  padding: 8px 12px 12px 48px;
}
.expand-table {
  max-width: 900px;
  border: 1px solid rgba(34, 211, 238, 0.12);
  border-radius: 10px;
  overflow: hidden;
}
</style>
