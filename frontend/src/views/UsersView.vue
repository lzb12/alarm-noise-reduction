<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { authApi, groupApi, rbacApi } from '@/api'
import { fmtTime } from '@/utils/format'

const loading = ref(false)
const users = ref([])
const roles = ref([])
const groups = ref([])
const permCatalog = ref([])

const visible = ref(false)
const editingId = ref(null)
const form = reactive({
  username: '',
  display_name: '',
  password: '',
  role_ids: [],
  extra_perms: [],
  group_ids: [],
  disabled: false,
})

async function load() {
  loading.value = true
  try {
    const [u, r, g, p] = await Promise.all([
      rbacApi.users(),
      rbacApi.roles(),
      groupApi.list(),
      authApi.permissions(),
    ])
    users.value = u.users || []
    roles.value = r.roles || []
    groups.value = g.groups || []
    permCatalog.value = p.permissions || []
  } finally {
    loading.value = false
  }
}

function roleNames(ids) {
  return (ids || [])
    .map((id) => roles.value.find((r) => r.id === id)?.name || id)
    .join(', ') || '—'
}

function open(row = null) {
  editingId.value = row?.id || null
  Object.assign(form, {
    username: row?.username || '',
    display_name: row?.display_name || '',
    password: '',
    role_ids: [...(row?.role_ids || [])],
    extra_perms: [...(row?.extra_perms || [])],
    group_ids: [...(row?.group_ids || [])],
    disabled: !!row?.disabled,
  })
  visible.value = true
}

async function toggleEnabled(row, enabled) {
  const prev = !!row.disabled
  row.disabled = !enabled
  try {
    await rbacApi.updateUser(row.id, { disabled: !enabled })
  } catch (e) {
    row.disabled = prev
    throw e
  }
}

async function submit() {
  if (editingId.value) {
    const body = {
      display_name: form.display_name,
      role_ids: form.role_ids,
      extra_perms: form.extra_perms,
      group_ids: form.group_ids,
      disabled: form.disabled,
    }
    if (form.password) body.password = form.password
    await rbacApi.updateUser(editingId.value, body)
  } else {
    await rbacApi.createUser({
      username: form.username.trim(),
      display_name: form.display_name.trim(),
      password: form.password,
      role_ids: form.role_ids,
      extra_perms: form.extra_perms,
      group_ids: form.group_ids,
    })
  }
  ElMessage.success('已保存')
  visible.value = false
  load()
}

async function remove(row) {
  await ElMessageBox.confirm(`删除用户「${row.username}」？`, '确认')
  await rbacApi.deleteUser(row.id)
  ElMessage.success('已删除')
  load()
}

onMounted(load)
</script>

<template>
  <div v-loading="loading">
    <div class="page-head">
      <div>
        <h2>用户</h2>
        <div class="muted">管理系统登录账号与角色绑定</div>
      </div>
      <div class="page-head-actions">
        <el-button @click="load">刷新</el-button>
        <el-button type="primary" @click="open()">新建</el-button>
      </div>
    </div>
    <el-table :data="users" stripe>
      <el-table-column prop="username" label="用户名" width="140" />
      <el-table-column prop="display_name" label="显示名" width="140" />
      <el-table-column label="角色" min-width="180">
        <template #default="{ row }">{{ roleNames(row.role_ids) }}</template>
      </el-table-column>
      <el-table-column label="启用" width="80" align="center">
        <template #default="{ row }">
          <el-switch
            :model-value="!row.disabled"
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
      <el-table-column label="操作" width="140" fixed="right">
        <template #default="{ row }">
          <el-button link @click="open(row)">编辑</el-button>
          <el-button link type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="visible" :title="editingId ? '编辑用户' : '新建用户'" width="560px">
      <el-form label-width="90px">
        <el-form-item v-if="!editingId" label="用户名"><el-input v-model="form.username" /></el-form-item>
        <el-form-item label="显示名"><el-input v-model="form.display_name" /></el-form-item>
        <el-form-item :label="editingId ? '新密码' : '密码'">
          <el-input v-model="form.password" type="password" show-password :placeholder="editingId ? '留空不改' : ''" />
        </el-form-item>
        <el-form-item label="角色">
          <el-select v-model="form.role_ids" multiple style="width:100%">
            <el-option v-for="r in roles" :key="r.id" :label="r.name" :value="r.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="直授权限">
          <el-select v-model="form.extra_perms" multiple style="width:100%">
            <el-option v-for="p in permCatalog" :key="p.key" :label="p.label" :value="p.key" />
          </el-select>
        </el-form-item>
        <el-form-item label="可访问分组">
          <el-select v-model="form.group_ids" multiple clearable style="width:100%" placeholder="空=全部">
            <el-option v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="editingId" label="禁用"><el-switch v-model="form.disabled" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="visible = false">取消</el-button>
        <el-button type="primary" @click="submit">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>
