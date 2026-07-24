<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { groupApi } from '@/api'
import { fmtTime } from '@/utils/format'

const loading = ref(false)
const rows = ref([])
const visible = ref(false)
const editingId = ref(null)
const form = reactive({ name: '', description: '' })

/** 按启用开关展示，与「通知方式」一致 */
function enabledNames(ch) {
  if (!ch) return []
  const names = []
  if (ch.feishu?.enabled) names.push('飞书')
  if (ch.dingtalk?.enabled) names.push('钉钉')
  if (ch.wechat?.enabled) names.push('企微')
  return names
}

function channelSummary(row) {
  const ch = row.effective_channels || row.channels
  const names = enabledNames(ch)
  if (!names.length) {
    return { text: '未启用', inherited: false }
  }
  return {
    text: names.join(', '),
    inherited: !!row.channels_inherited,
  }
}

async function load() {
  loading.value = true
  try {
    const d = await groupApi.list()
    rows.value = d.groups || []
  } finally {
    loading.value = false
  }
}

function open(row = null) {
  editingId.value = row?.id || null
  form.name = row?.name || ''
  form.description = row?.description || ''
  visible.value = true
}

async function submit() {
  if (editingId.value) {
    await groupApi.update(editingId.value, { name: form.name, description: form.description })
  } else {
    await groupApi.create({ name: form.name, description: form.description })
  }
  ElMessage.success('已保存')
  visible.value = false
  load()
}

async function remove(row) {
  await ElMessageBox.confirm(`删除分组「${row.name}」？`, '确认')
  await groupApi.remove(row.id)
  ElMessage.success('已删除')
  load()
}

onMounted(load)
</script>

<template>
  <div v-loading="loading">
    <div class="page-head">
      <div>
        <h2>业务分组</h2>
        <div class="muted">通道与「通知方式」全局配置同步；分组单独配置后以分组为准</div>
      </div>
      <div class="page-head-actions">
        <el-button @click="load">刷新</el-button>
        <el-button type="primary" @click="open()">新建</el-button>
      </div>
    </div>
    <el-table :data="rows" stripe>
      <el-table-column prop="name" label="名称" min-width="140" />
      <el-table-column prop="description" label="描述" min-width="200" />
      <el-table-column label="通道" min-width="220">
        <template #default="{ row }">
          <template v-if="channelSummary(row).text === '未启用'">
            <span class="muted">未启用</span>
          </template>
          <template v-else>
            <span>{{ channelSummary(row).text }}</span>
            <el-tag
              v-if="channelSummary(row).inherited"
              size="small"
              type="info"
              effect="plain"
              class="src-tag"
            >全局</el-tag>
            <el-tag
              v-else
              size="small"
              type="success"
              effect="plain"
              class="src-tag"
            >分组</el-tag>
          </template>
        </template>
      </el-table-column>
      <el-table-column label="更新" width="170">
        <template #default="{ row }">{{ fmtTime(row.updated_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="160" fixed="right">
        <template #default="{ row }">
          <el-button link @click="open(row)">编辑</el-button>
          <el-button v-if="row.id !== 'group-default'" link type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="visible" :title="editingId ? '编辑分组' : '新建分组'" width="440px">
      <el-form label-width="80px">
        <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
        <el-form-item label="描述"><el-input v-model="form.description" type="textarea" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="visible = false">取消</el-button>
        <el-button type="primary" @click="submit">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.src-tag {
  margin-left: 8px;
  vertical-align: middle;
}
</style>
