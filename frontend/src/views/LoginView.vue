<script setup>
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useBrandStore } from '@/stores/brand'

const auth = useAuthStore()
const brand = useBrandStore()
const router = useRouter()
const route = useRoute()

const username = ref('admin')
const password = ref('')
const loading = ref(false)
const error = ref('')

onMounted(() => {
  brand.load()
})

async function onSubmit() {
  error.value = ''
  loading.value = true
  try {
    await auth.login(username.value.trim(), password.value)
    let redirect = route.query.redirect
    if (Array.isArray(redirect)) redirect = redirect[0]
    if (typeof redirect !== 'string' || !redirect.startsWith('/') || redirect.startsWith('//') || redirect === '/login') {
      redirect = '/alerts'
    }
    await router.replace(redirect)
  } catch (e) {
    error.value = e.message || '登录失败'
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="login-page">
    <div class="grid" aria-hidden="true" />
    <div class="glow" aria-hidden="true" />
    <div class="card">
      <div class="scan" aria-hidden="true" />
      <div class="brand-mark">
        <img v-if="brand.avatar" :src="brand.avatar" alt="" />
        <template v-else>{{ brand.markText }}</template>
      </div>
      <div class="kicker">OPS CONSOLE</div>
      <h1>{{ brand.name }}</h1>
      <p class="sub">{{ brand.subtitle || '告警聚合 · 降噪 · 通知一体控制台' }}</p>
      <el-form @submit.prevent="onSubmit">
        <el-form-item>
          <el-input v-model="username" placeholder="用户名" size="large" clearable />
        </el-form-item>
        <el-form-item>
          <el-input
            v-model="password"
            type="password"
            placeholder="密码"
            size="large"
            show-password
            @keyup.enter="onSubmit"
          />
        </el-form-item>
        <el-alert v-if="error" :title="error" type="error" show-icon :closable="false" class="err" />
        <el-button type="primary" size="large" class="submit" :loading="loading" @click="onSubmit">
          进入系统
        </el-button>
      </el-form>
    </div>
  </div>
</template>

<style scoped>
.login-page {
  min-height: 100vh;
  display: grid;
  place-items: center;
  position: relative;
  overflow: hidden;
  background:
    radial-gradient(ellipse 70% 50% at 8% 0%, rgba(34, 211, 238, 0.2), transparent 55%),
    radial-gradient(ellipse 55% 40% at 95% 100%, rgba(52, 211, 153, 0.14), transparent 50%),
    linear-gradient(165deg, #040a12 0%, #071018 50%, #050b12 100%);
}
.grid {
  position: absolute;
  inset: 0;
  background-image:
    linear-gradient(rgba(34, 211, 238, 0.04) 1px, transparent 1px),
    linear-gradient(90deg, rgba(34, 211, 238, 0.04) 1px, transparent 1px);
  background-size: 48px 48px;
  mask-image: radial-gradient(circle at 50% 40%, #000 20%, transparent 75%);
  pointer-events: none;
}
.glow {
  position: absolute;
  inset: 18% 28%;
  background: radial-gradient(circle, rgba(34, 211, 238, 0.16), transparent 70%);
  filter: blur(48px);
  pointer-events: none;
  animation: pulse 5.5s ease-in-out infinite;
}
@keyframes pulse {
  0%, 100% { opacity: 0.55; transform: scale(1); }
  50% { opacity: 1; transform: scale(1.06); }
}
.card {
  position: relative;
  width: min(400px, 92vw);
  padding: 40px 34px 32px;
  border-radius: 20px;
  background: linear-gradient(165deg, rgba(14, 28, 42, 0.92), rgba(8, 16, 28, 0.94));
  border: 1px solid rgba(34, 211, 238, 0.22);
  box-shadow:
    0 28px 80px rgba(0, 0, 0, 0.55),
    inset 0 1px 0 rgba(255, 255, 255, 0.05),
    0 0 40px rgba(34, 211, 238, 0.12);
  overflow: hidden;
}
.scan {
  position: absolute;
  left: 0;
  right: 0;
  height: 40%;
  top: -40%;
  background: linear-gradient(180deg, transparent, rgba(34, 211, 238, 0.08), transparent);
  animation: scan 4.8s linear infinite;
  pointer-events: none;
}
@keyframes scan {
  0% { top: -40%; }
  100% { top: 110%; }
}
.brand-mark {
  width: 48px;
  height: 48px;
  border-radius: 14px;
  display: grid;
  place-items: center;
  margin-bottom: 16px;
  font-weight: 800;
  font-size: 18px;
  color: #fff;
  overflow: hidden;
  background: linear-gradient(135deg, #22d3ee, #34d399);
  box-shadow: 0 0 28px rgba(34, 211, 238, 0.45);
}
.brand-mark img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.kicker {
  font-size: 11px;
  letter-spacing: 0.22em;
  color: #67e8f9;
  margin-bottom: 8px;
  font-family: var(--saa-mono);
}
h1 {
  margin: 0 0 8px;
  font-size: 28px;
  font-weight: 750;
  letter-spacing: 0.04em;
  background: linear-gradient(120deg, #f0f9ff, #67e8f9 60%, #34d399);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}
.sub {
  margin: 0 0 24px;
  color: #7b93a8;
  font-size: 13px;
  line-height: 1.5;
}
.err {
  margin-bottom: 12px;
}
.submit {
  width: 100%;
  margin-top: 4px;
  letter-spacing: 0.12em;
}
</style>
