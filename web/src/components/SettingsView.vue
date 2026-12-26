<script setup>
import { ref, computed, onMounted } from 'vue'
import { api, formatDate } from '../api'

const emit = defineEmits(['toast'])
const oldPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const saving = ref(false)

const settings = ref({ retain_builds: 0, upload_token: '', env_upload_token_set: false })
const retainInput = ref(0)
const savingRetain = ref(false)
const tokenCopied = ref(false)

const checkBundle = ref('')
const checkVersion = ref('')
const checkBuild = ref('')
const checkResult = ref(null)
const checkError = ref('')

const curlExample = computed(() => {
  const token = settings.value.upload_token || '<TOPDIST_UPLOAD_TOKEN>'
  return `curl -X POST "${window.location.origin}/api/apps" \\\n  -H "Authorization: Bearer ${token}" \\\n  -F "ipa=@app.ipa" \\\n  -F "changelog=CI build"`
})

async function loadSettings() {
  try {
    const s = await api.settings()
    settings.value = s
    retainInput.value = s.retain_builds || 0
  } catch (e) {
    emit('toast', e.message, true)
  }
}

async function saveRetain() {
  const n = parseInt(retainInput.value, 10)
  if (!Number.isFinite(n) || n < 0) {
    emit('toast', '请输入大于等于 0 的整数', true)
    return
  }
  savingRetain.value = true
  try {
    const s = await api.updateSettings({ retain_builds: n })
    settings.value = s
    retainInput.value = s.retain_builds || 0
    emit('toast', '已保存留存策略')
  } catch (e) {
    emit('toast', e.message, true)
  } finally {
    savingRetain.value = false
  }
}

async function rotateUploadToken() {
  if (settings.value.upload_token && !confirm('轮换后旧 CI/CD 上传令牌立即失效，继续？')) return
  try {
    const res = await api.rotateUploadToken()
    settings.value.upload_token = res.upload_token
    emit('toast', '已生成上传令牌')
  } catch (e) {
    emit('toast', e.message, true)
  }
}

async function clearUploadToken() {
  if (!confirm('清除数据库中的 CI/CD 上传令牌？')) return
  try {
    await api.deleteUploadToken()
    settings.value.upload_token = ''
    emit('toast', '已清除上传令牌')
  } catch (e) {
    emit('toast', e.message, true)
  }
}

async function copyUploadToken() {
  if (!settings.value.upload_token) return
  try {
    await navigator.clipboard.writeText(settings.value.upload_token)
    tokenCopied.value = true
    setTimeout(() => (tokenCopied.value = false), 1800)
  } catch {
    emit('toast', '复制失败', true)
  }
}

async function savePassword() {
  if (newPassword.value !== confirmPassword.value) {
    emit('toast', '两次输入的新密码不一致', true)
    return
  }
  saving.value = true
  try {
    await api.changePassword(oldPassword.value, newPassword.value)
    emit('toast', '密码已更新，其他设备旧会话已失效')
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
    if (checkBuild.value.trim()) q.set('build', checkBuild.value.trim())
    const res = await fetch(`/api/check-update?${q}`)
    const data = await res.json()
    if (!res.ok) throw new Error(data.error || '请求失败')
    checkResult.value = data
  } catch (e) {
    checkError.value = e.message
  }
}

onMounted(loadSettings)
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

    <div class="card" style="padding: 22px; margin-bottom: 20px">
      <div style="font-size: 15px; font-weight: 600; margin-bottom: 6px">CI/CD 上传令牌</div>
      <p style="color: var(--text-2); font-size: 13px; margin: 0 0 14px">
        使用 <code>Authorization: Bearer &lt;token&gt;</code> 调用 <code>POST /api/apps</code>，无需登录 Cookie 即可在 GitHub Actions / Fastlane 中自动上传 IPA。
      </p>
      <div v-if="settings.env_upload_token_set" class="notice" style="margin-bottom: 12px">
        检测到环境变量 <code>TOPDIST_UPLOAD_TOKEN</code> 已配置，该令牌同样有效。
      </div>
      <div v-if="settings.upload_token" style="display: flex; align-items: center; gap: 8px; margin-bottom: 12px">
        <code class="mono" style="flex: 1; padding: 9px 12px; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 8px; word-break: break-all">
          {{ settings.upload_token }}
        </code>
        <button class="btn sm" @click="copyUploadToken">{{ tokenCopied ? '已复制' : '复制' }}</button>
      </div>
      <div class="btn-group" style="margin-bottom: 14px">
        <button class="btn sm primary" @click="rotateUploadToken">
          {{ settings.upload_token ? '轮换令牌' : '生成令牌' }}
        </button>
        <button v-if="settings.upload_token" class="btn sm danger" @click="clearUploadToken">清除令牌</button>
      </div>
      <pre class="mono" style="margin: 0; padding: 14px; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 9px; white-space: pre-wrap; word-break: break-all; line-height: 1.6">{{ curlExample }}</pre>
    </div>

    <div class="card" style="padding: 22px; margin-bottom: 20px; max-width: 520px">
      <div style="font-size: 15px; font-weight: 600; margin-bottom: 6px">构建留存策略</div>
      <p style="color: var(--text-2); font-size: 13px; margin: 0 0 14px">
        每次上传新构建后，自动清理超出数量的旧构建及对应 IPA / 图标文件。设置为 <code>0</code> 表示不限制。
      </p>
      <div style="display: flex; gap: 10px; align-items: flex-end">
        <div class="field" style="width: 180px; margin: 0">
          <label>每个应用保留数量</label>
          <input v-model.number="retainInput" type="number" min="0" class="input mono" />
        </div>
        <button class="btn primary" :disabled="savingRetain" @click="saveRetain">
          {{ savingRetain ? '保存中...' : '保存' }}
        </button>
      </div>
    </div>

    <div class="card" style="padding: 22px">
      <div style="font-size: 15px; font-weight: 600; margin-bottom: 6px">版本检测接口</div>
      <p style="color: var(--text-2); font-size: 13px; margin: 0 0 14px">
        在自有 App 内调用此公开接口即可实现更新提示。出于安全考虑，接口只返回版本信息，不返回 IPA 直链；
        安装链接由管理员在平台生成。
      </p>
      <div class="notice" style="margin-bottom: 16px">
        <code>GET /api/check-update?bundle_id=com.example.app&amp;version=1.2.0&amp;build=42</code>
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
        <div class="field" style="width: 160px; margin: 0">
          <label>当前 Build 号（可选）</label>
          <input v-model="checkBuild" class="input mono" placeholder="42" />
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
