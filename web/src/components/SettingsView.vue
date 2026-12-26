<script setup>
import { ref } from 'vue'
import { api, formatDate } from '../api'

const emit = defineEmits(['toast'])
const oldPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const saving = ref(false)

const checkBundle = ref('')
const checkVersion = ref('')
const checkResult = ref(null)
const checkError = ref('')

async function savePassword() {
  if (newPassword.value !== confirmPassword.value) {
    emit('toast', '两次输入的新密码不一致', true)
    return
  }
  saving.value = true
  try {
    await api.changePassword(oldPassword.value, newPassword.value)
    emit('toast', '密码已更新')
    oldPassword.value = ''
    newPassword.value = ''
    confirmPassword.value = ''
  } catch (e) {
    emit('toast', e.message, true)
  } finally {
    saving.value = false
  }
}

async function testCheck() {
  checkError.value = ''
  checkResult.value = null
  try {
    const q = new URLSearchParams({ bundle_id: checkBundle.value.trim() })
    if (checkVersion.value.trim()) q.set('version', checkVersion.value.trim())
    const res = await fetch(`/api/check-update?${q}`)
    const data = await res.json()
    if (!res.ok) throw new Error(data.error || '请求失败')
    checkResult.value = data
  } catch (e) {
    checkError.value = e.message
  }
}
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h1 class="page-title">设置</h1>
        <p class="page-desc">管理员密码与客户端版本检测接口</p>
      </div>
    </div>

    <div class="card" style="padding: 22px; margin-bottom: 20px; max-width: 520px">
      <div style="font-size: 15px; font-weight: 600; margin-bottom: 16px">修改管理员密码</div>
      <div class="field">
        <label>当前密码</label>
        <input v-model="oldPassword" type="password" class="input" autocomplete="current-password" />
      </div>
      <div class="field">
        <label>新密码（至少 8 位）</label>
        <input v-model="newPassword" type="password" class="input" autocomplete="new-password" />
      </div>
      <div class="field">
        <label>确认新密码</label>
        <input v-model="confirmPassword" type="password" class="input" autocomplete="new-password" />
      </div>
      <button class="btn primary" :disabled="saving || !oldPassword || !newPassword" @click="savePassword">
        {{ saving ? '保存中...' : '保存新密码' }}
      </button>
    </div>

    <div class="card" style="padding: 22px">
      <div style="font-size: 15px; font-weight: 600; margin-bottom: 6px">版本检测接口</div>
      <p style="color: var(--text-2); font-size: 13px; margin: 0 0 14px">
        在自有 App 内调用此公开接口即可实现更新提示。出于安全考虑，接口只返回版本信息，不返回 IPA 直链；
        安装链接由管理员在平台生成。
      </p>
      <div class="notice" style="margin-bottom: 16px">
        <code>GET /api/check-update?bundle_id=com.example.app&amp;version=1.2.0</code>
      </div>
      <div style="display: flex; gap: 10px; flex-wrap: wrap; align-items: flex-end">
        <div class="field" style="flex: 1; min-width: 220px; margin: 0">
          <label>Bundle ID</label>
          <input v-model="checkBundle" class="input mono" placeholder="com.example.app" />
        </div>
        <div class="field" style="width: 160px; margin: 0">
          <label>当前版本（可选）</label>
          <input v-model="checkVersion" class="input mono" placeholder="1.0.0" />
        </div>
        <button class="btn primary" @click="testCheck" :disabled="!checkBundle">测试</button>
      </div>
      <div v-if="checkError" class="notice error" style="margin-top: 14px">{{ checkError }}</div>
      <div v-if="checkResult" class="notice" style="margin-top: 14px">
        <div><strong>{{ checkResult.display_name }}</strong> 最新版 {{ checkResult.latest_version }}
          <span class="tag" :class="checkResult.needs_update ? 'amber' : 'green'" style="margin-left: 6px">
            {{ checkResult.needs_update ? '需要更新' : '已是最新' }}
          </span>
        </div>
        <div style="margin-top: 4px">发布时间：{{ formatDate(checkResult.released_at) }}</div>
        <div v-if="checkResult.changelog" style="margin-top: 4px">更新说明：{{ checkResult.changelog }}</div>
      </div>
    </div>
  </div>
</template>
