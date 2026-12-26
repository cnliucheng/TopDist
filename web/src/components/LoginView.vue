<script setup>
import { ref } from 'vue'
import { api } from '../api'

const emit = defineEmits(['login'])
const username = ref('admin')
const password = ref('')
const loading = ref(false)
const error = ref('')

async function submit() {
  error.value = ''
  loading.value = true
  try {
    await api.login(username.value, password.value)
    emit('login', { username: username.value })
  } catch (e) {
    error.value = e.message
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="login-wrap">
    <div class="card login-card">
      <div class="login-logo">T</div>
      <h1 class="login-title">TopDist</h1>
      <p class="login-sub">私人 iOS App 分发平台</p>
      <form @submit.prevent="submit">
        <div class="field">
          <label>用户名</label>
          <input v-model="username" class="input" autocomplete="username" required />
        </div>
        <div class="field">
          <label>密码</label>
          <input
            v-model="password"
            class="input"
            type="password"
            autocomplete="current-password"
            required
            autofocus
          />
        </div>
        <div v-if="error" class="notice error" style="margin-bottom: 14px">{{ error }}</div>
        <button class="btn primary" style="width: 100%" :disabled="loading">
          {{ loading ? '登录中...' : '登录' }}
        </button>
      </form>
    </div>
  </div>
</template>
