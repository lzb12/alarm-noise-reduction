<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { authApi, groupApi, rbacApi } from '@/api'
import { fmtTime } from '@/utils/format'

const loading = ref(false)
const roles = ref([])
const groups = ref([])
const permCatalog = ref([])

const visible = ref(false)
const editingId = ref(null)
const form = reactive({
  name: '',
  description: '',
  permissions: [],
  group_ids: [],
})

async function load() {
  loading.value = true
  try {
    const [r, g, p] = await Promise.all([rbacApi.roles(), groupApi.list(), authApi.permissions()])
    roles.value = r.roles || []
    groups.value = g.groups || []
    permCatalog.value = p.permissions || []
  } finally {
    loading.value = false
  }
}

function open(row = null) {
  editingId.value = row?.id || null
  Object.assign(form, {
    name: row?.name || '',
    description: row?.description || '',
    permissions: [...(row?.permissions || [])],
    group_ids: [...(row?.group_ids || [])],
  })
  visible.value = true
}

async function submit() {
  if (editingId.value) {
    await rbacApi.updateRole(editingId.value, {
      name: form.name,
      description: form.description,
      permissions: form.permissions,
      group_ids: form.group_ids,
    })
  } else {
    await rbacApi.createRole({
      name: form.name.trim(),
      description: form.description.trim(),
      permissions: form.permissions,
      group_ids: form.group_ids,
    })
  }
  ElMessage.success('已保存')
  visible.value = false
  load()
}

async function remove(row) {
  await ElMessageBox.confirm(`删除角色「${row.name}」？`, '确认')
  await rbacApi.deleteRole(row.id)
  ElMessage.success('已删除')
  load()
}

onMounted(load)
</script>

<template>
  <div v-loading="loading">
    <div class="page-head">
      <div>
        <h2>角色</h2>
        <div class="muted">配置权限集合，再绑定到用户</div>
      </div>
      <div class="page-head-actions">
        <el-button @click="load">刷新</el-button>
        <el-button type="primary" @click="open()">新建</el-button>
      </div>
    </div>
    <el-table :data="roles" stripe>
      <el-table-column prop="name" label="名称" width="140" />
      <el-table-column prop="description" label="描述" min-width="180" />
      <el-table-column label="内置" width="70">
        <template #default="{ row }">{{ row.builtin ? '是' : '否' }}</template>
      </el-table-column>
      <el-table-column label="权限数" width="90">
        <template #default="{ row }">{{ (row.permissions || []).length }}</template>
      </el-table-column>
      <el-table-column label="更新" width="170">
        <template #default="{ row }">{{ fmtTime(row.updated_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="140" fixed="right">
        <template #default="{ row }">
          <el-button link @click="open(row)">编辑</el-button>
          <el-button v-if="!row.builtin" link type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="visible" :title="editingId ? '编辑角色' : '新建角色'" width="560px">
      <el-form label-width="90px">
        <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
        <el-form-item label="描述"><el-input v-model="form.description" /></el-form-item>
        <el-form-item label="权限">
          <el-select v-model="form.permissions" multiple style="width:100%">
            <el-option v-for="p in permCatalog" :key="p.key" :label="`${p.label} (${p.key})`" :value="p.key" />
          </el-select>
        </el-form-item>
        <el-form-item label="可访问分组">
          <el-select v-model="form.group_ids" multiple clearable style="width:100%" placeholder="空=不额外限制">
            <el-option v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="visible = false">取消</el-button>
        <el-button type="primary" @click="submit">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>
