<script setup>
import { ref, onMounted } from 'vue'
import { api, setUnauthorizedHandler } from './api'
import LoginView from './components/LoginView.vue'
import AppsView from './components/AppsView.vue'
import DevicesView from './components/DevicesView.vue'
import SettingsView from './components/SettingsView.vue'

const ready = ref(false)
const username = ref('')
const tab = ref('apps')
const toast = ref(null)
let toastTimer = null

function showToast(msg, isError = false) {
  toast.value = { msg, isError }
  clearTimeout(toastTimer)
  toastTimer = setTimeout(() => (toast.value = null), 3200)
}

async function refreshSession() {
  try {
    const me = await api.me()
    username.value = me.username
  } catch {
    username.value = ''
  } finally {
    ready.value = true
  }
}

function onLogin(creds) {
  username.value = creds.username
  tab.value = 'apps'
}

async function onLogout() {
  await api.logout()
  username.value = ''
  tab.value = 'apps'
}

onMounted(() => {
  setUnauthorizedHandler(() => {
    if (username.value) {
      username.value = ''
      showToast('登录状态已过期，请重新登录', true)
    }
  })
  refreshSession()
})
</script>

<template>
  <div v-if="!ready" class="login-wrap">
    <div class="card login-card" style="text-align: center; color: var(--text-3)">加载中...</div>
  </div>

  <LoginView v-else-if="!username" @login="onLogin" />

  <div v-else class="app-shell">
    <header class="topbar">
      <div style="display: flex; align-items: center">
        <div class="brand">
          <div class="brand-mark">T</div>
          <div>
            <div class="brand-name">TopDist</div>
            <div class="brand-sub">Private iOS Distribution</div>
          </div>
        </div>
        <nav class="topbar-nav">
          <button class="nav-btn" :class="{ active: tab === 'apps' }" @click="tab = 'apps'">应用</button>
          <button class="nav-btn" :class="{ active: tab === 'devices' }" @click="tab = 'devices'">设备 UDID</button>
          <button class="nav-btn" :class="{ active: tab === 'settings' }" @click="tab = 'settings'">设置</button>
        </nav>
      </div>
      <div class="topbar-right">
        <span class="who">{{ username }}</span>
        <button class="btn sm" @click="onLogout">退出</button>
      </div>
    </header>

    <main class="main">
      <AppsView v-if="tab === 'apps'" @toast="showToast" />
      <DevicesView v-else-if="tab === 'devices'" @toast="showToast" />
      <SettingsView v-else @toast="showToast" />
    </main>
  </div>

  <div v-if="toast" class="toast" :class="{ error: toast.isError }">{{ toast.msg }}</div>
</template>
