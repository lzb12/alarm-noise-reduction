<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { groupApi, notifyApi } from '@/api'

const loading = ref(false)
const testing = ref('')
const groups = ref([])
const scope = ref('global')
const hint = ref('')
const globalDefaults = reactive({
  cooldown: '2h',
  wait_time: '60s',
  max_items: 10,
  send_resolved: true,
})
const form = reactive({
  cluster: '',
  cooldown: '2h',
  cooldownCustom: '',
  max_items: 10,
  send_resolved: true,
  wait_time: '60s',
  channels: {
    feishu: { enabled: false, webhook_url: '' },
    dingtalk: { enabled: false, webhook_url: '' },
    wechat: { enabled: false, webhook_url: '' },
  },
})

const cooldownPreset = ref('2h')
const inheritedChannels = ref(false)

function applyChannels(ch) {
  const keys = ['feishu', 'dingtalk', 'wechat']
  for (const k of keys) {
    form.channels[k] = {
      enabled: !!ch?.[k]?.enabled,
      webhook_url: ch?.[k]?.webhook_url || '',
    }
  }
}

function applyCooldown(cd) {
  const v = cd || '2h'
  if (['2h', '4h', '8h', '16h'].includes(v)) {
    cooldownPreset.value = v
    form.cooldownCustom = ''
  } else {
    cooldownPreset.value = 'custom'
    form.cooldownCustom = v
  }
}

function applyNotifyFields(src, fallback = globalDefaults) {
  applyCooldown(src.cooldown || fallback.cooldown)
  form.wait_time = src.wait_time || fallback.wait_time
  form.max_items = src.max_items > 0 ? src.max_items : fallback.max_items
  form.send_resolved =
    typeof src.send_resolved === 'boolean' ? src.send_resolved : !!fallback.send_resolved
}

function currentCooldown() {
  return cooldownPreset.value === 'custom' ? form.cooldownCustom.trim() : cooldownPreset.value
}

async function loadGroups() {
  const d = await groupApi.list()
  groups.value = d.groups || []
}

async function loadScope() {
  loading.value = true
  inheritedChannels.value = false
  try {
    const n = await notifyApi.get()
    globalDefaults.cooldown = n.cooldown || '2h'
    globalDefaults.wait_time = n.wait_time || '60s'
    globalDefaults.max_items = n.max_items ?? 10
    globalDefaults.send_resolved = !!n.send_resolved

    if (scope.value === 'global') {
      form.cluster = n.cluster || ''
      applyNotifyFields(n)
      applyChannels(n.channels)
      hint.value = `生效通道：${(n.active_notifiers || []).join(', ') || '无'} · ${n.config_path || ''}`
    } else {
      const d = await notifyApi.getGroupChannels(scope.value)
      applyNotifyFields(d, globalDefaults)
      applyChannels(d.channels)
      if (d.inherited) {
        inheritedChannels.value = true
        hint.value = `沿用全局通道：${d.name || scope.value}（保存后写入本分组）`
      } else {
        hint.value = `分组自定义通道：${d.name || scope.value}`
      }
    }
  } finally {
    loading.value = false
  }
}

async function testChannel(channel) {
  const url = (form.channels[channel]?.webhook_url || '').trim()
  if (!url) {
    ElMessage.warning('请先填写 Webhook 地址')
    return
  }
  testing.value = channel
  try {
    await notifyApi.test({
      channel,
      webhook_url: url,
      group_id: scope.value === 'global' ? '' : scope.value,
    })
    ElMessage.success('测试消息已发送，请在对应群聊中查看')
  } catch {
    // 错误已由 http 拦截器提示
  } finally {
    testing.value = ''
  }
}

async function save() {
  const channels = {
    feishu: { ...form.channels.feishu },
    dingtalk: { ...form.channels.dingtalk },
    wechat: { ...form.channels.wechat },
  }
  const cooldown = currentCooldown()
  if (scope.value === 'global') {
    const res = await notifyApi.update({
      cluster: form.cluster,
      cooldown,
      max_items: Number(form.max_items) || 10,
      send_resolved: form.send_resolved,
      wait_time: form.wait_time,
      channels,
    })
    const synced = res?.groups_synced
    if (synced > 0) {
      ElMessage.success(`已保存，并同步到 ${synced} 个业务分组`)
    } else {
      ElMessage.success('已保存')
    }
  } else {
    await notifyApi.updateGroupChannels(scope.value, {
      channels,
      cooldown,
      wait_time: form.wait_time,
      max_items: Number(form.max_items) || 10,
      send_resolved: form.send_resolved,
    })
    ElMessage.success('已保存')
  }
  loadScope()
}

watch(scope, () => loadScope())
onMounted(async () => {
  await loadGroups()
  await loadScope()
})
</script>

<template>
  <div v-loading="loading">
    <div class="page-head">
      <div>
        <h2>通知方式</h2>
        <div class="muted">{{ hint }}</div>
      </div>
      <div class="page-head-actions">
        <el-button type="primary" @click="save">保存</el-button>
      </div>
    </div>

    <el-form label-width="120px" style="max-width: 720px">
      <el-form-item label="作用范围">
        <el-select v-model="scope" style="width: 280px">
          <el-option label="全局默认" value="global" />
          <el-option v-for="g in groups" :key="g.id" :label="`分组：${g.name}`" :value="g.id" />
        </el-select>
      </el-form-item>

      <el-form-item v-if="scope === 'global'" label="集群名">
        <el-input v-model="form.cluster" />
      </el-form-item>

      <el-form-item label="重复告警时间">
        <el-select v-model="cooldownPreset" style="width: 160px">
          <el-option label="2h" value="2h" />
          <el-option label="4h" value="4h" />
          <el-option label="8h" value="8h" />
          <el-option label="16h" value="16h" />
          <el-option label="自定义" value="custom" />
        </el-select>
        <el-input
          v-if="cooldownPreset === 'custom'"
          v-model="form.cooldownCustom"
          style="width: 140px; margin-left: 8px"
          placeholder="如 90m"
        />
        <div class="field-hint">相同告警在此时间内无新增对象时不重复推送</div>
      </el-form-item>
      <el-form-item label="聚合窗口">
        <el-input v-model="form.wait_time" style="width: 160px" placeholder="如 60s" />
      </el-form-item>
      <el-form-item label="列表条数">
        <el-input-number v-model="form.max_items" :min="1" :max="50" />
      </el-form-item>
      <el-form-item label="发送恢复">
        <el-switch v-model="form.send_resolved" />
      </el-form-item>

      <el-divider>通道</el-divider>
      <el-alert
        v-if="inheritedChannels"
        type="info"
        :closable="false"
        show-icon
        class="inherit-alert"
        title="当前分组未配置独立通道，以下为全局启用状态；修改并保存后将成为本分组通道。"
      />
      <el-form-item label="飞书">
        <div class="channel-row">
          <el-switch v-model="form.channels.feishu.enabled" inline-prompt active-text="开" inactive-text="关" />
          <el-input v-model="form.channels.feishu.webhook_url" placeholder="webhook url" />
          <el-button :loading="testing === 'feishu'" @click="testChannel('feishu')">测试</el-button>
        </div>
      </el-form-item>
      <el-form-item label="钉钉">
        <div class="channel-row">
          <el-switch v-model="form.channels.dingtalk.enabled" inline-prompt active-text="开" inactive-text="关" />
          <el-input v-model="form.channels.dingtalk.webhook_url" placeholder="webhook url" />
          <el-button :loading="testing === 'dingtalk'" @click="testChannel('dingtalk')">测试</el-button>
        </div>
      </el-form-item>
      <el-form-item label="企业微信">
        <div class="channel-row">
          <el-switch v-model="form.channels.wechat.enabled" inline-prompt active-text="开" inactive-text="关" />
          <el-input v-model="form.channels.wechat.webhook_url" placeholder="webhook url" />
          <el-button :loading="testing === 'wechat'" @click="testChannel('wechat')">测试</el-button>
        </div>
      </el-form-item>
    </el-form>
  </div>
</template>

<style scoped>
.channel-row {
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
}
.channel-row .el-input {
  flex: 1;
}
.inherit-alert {
  margin: 0 0 16px;
  max-width: 720px;
}
</style>
