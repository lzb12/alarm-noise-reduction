<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useAuthStore } from '@/stores/auth'
import { useBrandStore } from '@/stores/brand'
import { authApi } from '@/api'

const auth = useAuthStore()
const brand = useBrandStore()
const route = useRoute()
const router = useRouter()

const menus = [
  { path: '/alerts', title: '活跃告警', perm: 'page.alerts' },
  { path: '/mutes', title: '屏蔽规则', perm: 'page.mutes' },
  { path: '/channels', title: '通知方式', perm: 'page.channels' },
  { path: '/history', title: '通知历史', perm: 'page.history' },
  { path: '/datasources', title: '数据源', perm: 'page.datasources' },
  { path: '/query', title: '即时查询', perm: 'page.query' },
  { path: '/rules', title: '告警规则', perm: 'page.rules' },
  { path: '/groups', title: '业务分组', perm: 'page.groups' },
  { path: '/tags', title: '标签分组', perm: 'page.tags' },
  { path: '/users', title: '用户', perm: 'page.users' },
  { path: '/roles', title: '角色', perm: 'page.roles' },
]

const visibleMenus = computed(() => menus.filter((m) => auth.hasPerm(m.perm)))

const pwVisible = ref(false)
const pwForm = ref({ old_password: '', new_password: '', confirm: '' })

const brandVisible = ref(false)
const brandSaving = ref(false)
const brandForm = reactive({
  name: '',
  subtitle: '',
  mark: '',
  avatar: '',
})

onMounted(() => {
  if (!brand.loaded) brand.load()
})

async function onLogout() {
  await auth.logout()
  router.replace('/login')
}

async function submitPassword() {
  if (pwForm.value.new_password.length < 6) {
    ElMessage.warning('新密码至少 6 位')
    return
  }
  if (pwForm.value.new_password !== pwForm.value.confirm) {
    ElMessage.warning('两次输入的新密码不一致')
    return
  }
  await authApi.changePassword(pwForm.value.old_password, pwForm.value.new_password)
  ElMessage.success('密码已修改')
  pwVisible.value = false
  pwForm.value = { old_password: '', new_password: '', confirm: '' }
}

function openPassword() {
  pwForm.value = { old_password: '', new_password: '', confirm: '' }
  pwVisible.value = true
}

function openBrand() {
  brandForm.name = brand.name
  brandForm.subtitle = brand.subtitle
  brandForm.mark = brand.mark
  brandForm.avatar = brand.avatar
  brandVisible.value = true
}

function onAvatarFile(file) {
  const raw = file.raw || file
  if (!raw || !raw.type?.startsWith('image/')) {
    ElMessage.warning('请选择图片文件')
    return false
  }
  if (raw.size > 200 * 1024) {
    ElMessage.warning('图片请小于 200KB')
    return false
  }
  const reader = new FileReader()
  reader.onload = () => {
    brandForm.avatar = String(reader.result || '')
  }
  reader.readAsDataURL(raw)
  return false
}

function clearAvatar() {
  brandForm.avatar = ''
}

async function submitBrand() {
  if (!brandForm.name.trim()) {
    ElMessage.warning('名称不能为空')
    return
  }
  brandSaving.value = true
  try {
    await brand.save({
      name: brandForm.name.trim(),
      subtitle: brandForm.subtitle.trim(),
      mark: brandForm.mark.trim() || brandForm.name.trim().slice(0, 1),
      avatar: brandForm.avatar || '',
    })
    ElMessage.success('品牌信息已保存')
    brandVisible.value = false
  } finally {
    brandSaving.value = false
  }
}
</script>

<template>
  <el-container class="layout">
    <el-aside width="228px" class="aside">
      <button type="button" class="brand" title="点击修改名称与头像" @click="openBrand">
        <span class="mark">
          <img v-if="brand.avatar" :src="brand.avatar" alt="" class="avatar-img" />
          <template v-else>{{ brand.markText }}</template>
        </span>
        <div class="brand-text">
          <div class="name">{{ brand.name }}</div>
          <div class="hint">{{ brand.subtitle }}</div>
        </div>
      </button>
      <el-menu :default-active="route.path" router class="menu">
        <el-menu-item v-for="m in visibleMenus" :key="m.path" :index="m.path">
          {{ m.title }}
        </el-menu-item>
      </el-menu>
    </el-aside>
    <el-container class="layout-right">
      <el-header class="header">
        <div class="title">{{ route.meta.title || '控制台' }}</div>
        <div class="actions">
          <span class="user">{{ auth.displayName }}</span>
          <el-button text type="primary" @click="openPassword">改密</el-button>
          <el-button text type="danger" @click="onLogout">退出</el-button>
        </div>
      </el-header>
      <el-main class="main">
        <div class="main-inner">
          <router-view />
        </div>
      </el-main>
    </el-container>
  </el-container>

  <el-dialog v-model="pwVisible" title="修改密码" width="420px">
    <el-form label-width="90px" @submit.prevent>
      <el-form-item label="原密码">
        <el-input v-model="pwForm.old_password" type="password" show-password />
      </el-form-item>
      <el-form-item label="新密码">
        <el-input v-model="pwForm.new_password" type="password" show-password />
      </el-form-item>
      <el-form-item label="确认密码">
        <el-input v-model="pwForm.confirm" type="password" show-password />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="pwVisible = false">取消</el-button>
      <el-button type="primary" @click="submitPassword">保存</el-button>
    </template>
  </el-dialog>

  <el-dialog v-model="brandVisible" title="修改品牌" width="460px">
    <el-form label-width="90px">
      <el-form-item label="名称">
        <el-input v-model="brandForm.name" maxlength="32" show-word-limit placeholder="如 聚合告警" />
      </el-form-item>
      <el-form-item label="副标题">
        <el-input v-model="brandForm.subtitle" maxlength="48" placeholder="如 Alert Aggregate" />
      </el-form-item>
      <el-form-item label="角标字">
        <el-input v-model="brandForm.mark" maxlength="2" style="width: 120px" placeholder="无头像时显示" />
      </el-form-item>
      <el-form-item label="头像">
        <div class="avatar-edit">
          <span class="preview">
            <img v-if="brandForm.avatar" :src="brandForm.avatar" alt="" />
            <span v-else>{{ (brandForm.mark || brandForm.name || '聚').slice(0, 2) }}</span>
          </span>
          <div class="avatar-actions">
            <el-upload :show-file-list="false" accept="image/*" :auto-upload="false" :on-change="onAvatarFile">
              <el-button>上传图片</el-button>
            </el-upload>
            <el-button v-if="brandForm.avatar" text type="danger" @click="clearAvatar">清除</el-button>
            <div class="muted">支持 png/jpg/webp，建议小于 200KB</div>
          </div>
        </div>
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="brandVisible = false">取消</el-button>
      <el-button type="primary" :loading="brandSaving" @click="submitBrand">保存</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.layout {
  height: 100vh;
  overflow: hidden;
}
.layout-right {
  height: 100vh;
  overflow: hidden;
  min-width: 0;
}
.aside {
  position: relative;
  z-index: 20;
  height: 100vh;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  background:
    linear-gradient(180deg, rgba(4, 12, 22, 0.98) 0%, rgba(6, 14, 26, 0.98) 100%);
  color: #fff;
  border-right: 1px solid rgba(34, 211, 238, 0.12);
  overflow: hidden;
}
.aside::before {
  content: "";
  position: absolute;
  inset: 0;
  background-image:
    linear-gradient(rgba(34, 211, 238, 0.035) 1px, transparent 1px),
    linear-gradient(90deg, rgba(34, 211, 238, 0.035) 1px, transparent 1px);
  background-size: 22px 22px;
  mask-image: linear-gradient(180deg, rgba(0, 0, 0, 0.55), transparent 88%);
  pointer-events: none;
}
.brand {
  position: relative;
  z-index: 1;
  width: 100%;
  height: 58px; /* 与右侧 header 同高，底部分割线水平对齐 */
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 0 18px;
  border: 0;
  border-bottom: 1px solid rgba(34, 211, 238, 0.12);
  background: transparent;
  color: inherit;
  text-align: left;
  cursor: pointer;
  transition: background 0.2s ease;
  flex-shrink: 0;
}
.brand:hover {
  background: rgba(34, 211, 238, 0.08);
}
.brand-text {
  min-width: 0;
}
.mark {
  width: 38px;
  height: 38px;
  border-radius: 12px;
  display: grid;
  place-items: center;
  font-weight: 800;
  flex-shrink: 0;
  overflow: hidden;
  background: linear-gradient(135deg, #22d3ee, #34d399);
  box-shadow: 0 0 22px rgba(34, 211, 238, 0.45);
}
.avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.name {
  font-weight: 750;
  font-size: 15px;
  letter-spacing: 0.08em;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 150px;
}
.hint {
  font-size: 11px;
  color: #647f96;
  margin-top: 2px;
  letter-spacing: 0.06em;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 150px;
}
.menu {
  position: relative;
  z-index: 1;
  border-right: none;
  background: transparent !important;
  padding: 12px 8px;
  flex: 1;
  overflow-y: auto;
  overflow-x: hidden;
}
.menu :deep(.el-menu) {
  background: transparent !important;
  border-right: none;
}
.menu :deep(.el-menu-item) {
  color: var(--saa-aside-text);
  border-radius: 10px;
  margin: 3px 0;
  height: 42px;
  border: 1px solid transparent;
  transition: all 0.18s ease;
}
.menu :deep(.el-menu-item:hover) {
  background: rgba(34, 211, 238, 0.08);
  color: #e0f2fe;
  border-color: rgba(34, 211, 238, 0.12);
}
.menu :deep(.el-menu-item.is-active) {
  background: linear-gradient(90deg, rgba(34, 211, 238, 0.22), rgba(52, 211, 153, 0.08));
  color: #fff;
  font-weight: 650;
  border-color: rgba(34, 211, 238, 0.28);
  box-shadow: inset 3px 0 0 #22d3ee;
}
.header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 22px;
  background: rgba(7, 16, 24, 0.78);
  backdrop-filter: blur(16px);
  border-bottom: 1px solid rgba(34, 211, 238, 0.12);
  height: 58px;
  flex-shrink: 0;
}
.title {
  font-size: 13px;
  font-weight: 650;
  letter-spacing: 0.16em;
  text-transform: uppercase;
  color: #9fb4c7;
}
.actions {
  display: flex;
  align-items: center;
  gap: 4px;
}
.user {
  margin-right: 10px;
  padding: 4px 10px;
  border-radius: 999px;
  border: 1px solid rgba(34, 211, 238, 0.2);
  background: rgba(34, 211, 238, 0.08);
  color: #67e8f9;
  font-size: 12px;
  font-family: var(--saa-mono);
}
.main {
  padding: 20px 22px 24px;
  background: transparent;
  overflow: auto !important;
  height: calc(100vh - 58px);
}
.main-inner {
  position: relative;
  background: linear-gradient(165deg, rgba(12, 24, 38, 0.9), rgba(8, 16, 28, 0.94));
  border: 1px solid rgba(34, 211, 238, 0.14);
  border-radius: 18px;
  padding: 22px 22px 20px;
  min-height: calc(100% - 0px);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.04),
    0 20px 60px rgba(0, 0, 0, 0.32);
  overflow: visible;
}
.main-inner::before {
  content: "";
  position: absolute;
  top: 0;
  left: 12%;
  right: 12%;
  height: 1px;
  background: linear-gradient(90deg, transparent, rgba(34, 211, 238, 0.55), transparent);
  pointer-events: none;
}
.avatar-edit {
  display: flex;
  gap: 14px;
  align-items: center;
}
.preview {
  width: 52px;
  height: 52px;
  border-radius: 14px;
  display: grid;
  place-items: center;
  overflow: hidden;
  flex-shrink: 0;
  font-weight: 800;
  color: #fff;
  background: linear-gradient(135deg, #22d3ee, #34d399);
  box-shadow: 0 0 18px rgba(34, 211, 238, 0.35);
}
.preview img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.avatar-actions {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 6px;
}
.muted {
  color: var(--saa-muted);
  font-size: 12px;
}
</style>
