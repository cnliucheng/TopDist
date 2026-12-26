<script setup>
import { ref, computed, onMounted } from 'vue'
import { api, iconURL, formatDate, formatSize } from '../api'
import InstallModal from './InstallModal.vue'

const emit = defineEmits(['toast'])
const apps = ref([])
const devices = ref([])
const loading = ref(false)
const showUpload = ref(false)
const showHistory = ref(false)
const selectedApp = ref(null)
const historyBuilds = ref([])
const installToken = ref(null)
const tokenCopied = ref(false)
const installTarget = ref(null)
const installLink = ref(null)

const swiftSnippet = computed(() => {
  if (!installToken.value || !selectedApp.value) return ''
  const base = window.location.origin
  return `TopDistUpdate.configure(
  TopDistUpdate.Configuration(
    baseURL: "${base}",
    bundleID: "${selectedApp.value.bundle_id}",
    installToken: "${installToken.value.install_token}"
  ),
  strings: TopDistUpdateStrings(
    title: "有新版本",
    laterButton: "稍后",
    updateButton: "立即更新"
  )
)
Task { @MainActor in try? await TopDistUpdate.checkAndPrompt() }`
})

const uploadFile = ref(null)
const changelog = ref('')
const dragover = ref(false)
const uploading = ref(false)
const progress = ref(0)
const uploadResult = ref(null)
const uploadError = ref('')
const missingTarget = ref(null)
const missingCopied = ref(false)
const editBuildTarget = ref(null)
const editBuildChangelog = ref('')

const activeDevices = computed(() => devices.value.filter((d) => d.status === 'active'))
const totalBuilds = computed(() => apps.value.reduce((n, a) => n + (a.build_count || 0), 0))
const expirySoon = (iso) => {
  if (!iso) return false
  return new Date(iso).getTime() - Date.now() < 30 * 24 * 3600 * 1000
}
const coveredCount = (build) => {
  if (!build) return 0
  const provSet = new Set((build.provisioned_udids || []).map((u) => String(u).toUpperCase()))
  return activeDevices.value.filter((d) => provSet.has(d.udid.toUpperCase())).length
}
const missingDevices = (build) => {
  if (!build) return []
  const provSet = new Set((build.provisioned_udids || []).map((u) => String(u).toUpperCase()))
  return activeDevices.value.filter((d) => !provSet.has(d.udid.toUpperCase()))
}

function openMissing(build) {
  missingTarget.value = build
  missingCopied.value = false
}

async function copyMissingUDIDs() {
  if (!missingTarget.value) return
  const list = missingDevices(missingTarget.value).map((d) => d.udid)
  if (!list.length) return
  try {
    await navigator.clipboard.writeText(list.join('\n'))
    missingCopied.value = true
    emit('toast', `已复制 ${list.length} 个未覆盖 UDID`)
    setTimeout(() => (missingCopied.value = false), 1800)
  } catch {
    emit('toast', '复制失败，请手动选择', true)
  }
}

function openEditBuild(build) {
  editBuildTarget.value = build
  editBuildChangelog.value = build.changelog || ''
}

async function submitEditBuild() {
  if (!editBuildTarget.value) return
  try {
    const updated = await api.updateBuild(editBuildTarget.value.id, editBuildChangelog.value.trim())
    const idx = historyBuilds.value.findIndex((b) => b.id === updated.id)
    if (idx >= 0) historyBuilds.value[idx] = updated
    emit('toast', '已更新说明')
    editBuildTarget.value = null
    await load()
  } catch (e) {
    emit('toast', e.message, true)
  }
}

async function pruneOldBuilds() {
  if (!selectedApp.value) return
  const raw = prompt('每个应用保留最近多少个构建？（其余旧构建与 IPA 文件会被删除）', '5')
  if (raw === null) return
  const keep = parseInt(raw.trim(), 10)
  if (!Number.isFinite(keep) || keep <= 0) {
    emit('toast', '请输入大于 0 的整数', true)
    return
  }
  try {
    const res = await api.pruneBuilds(selectedApp.value.id, keep)
    emit('toast', res.removed > 0 ? `已清理 ${res.removed} 个旧构建` : '无需清理')
    await load()
    const fresh = apps.value.find((a) => a.id === selectedApp.value?.id)
    if (fresh) openHistory(fresh)
  } catch (e) {
    emit('toast', e.message, true)
  }
}

function installFromUpload() {
  if (!uploadResult.value) return
  const b = uploadResult.value
  closeUpload()
  openInstall(b)
}

async function load() {
  loading.value = true
  try {
    const [a, d] = await Promise.all([api.apps(), api.devices()])
    apps.value = a
    devices.value = d
  } catch (e) {
    emit('toast', e.message, true)
  } finally {
    loading.value = false
  }
}

function openInstall(build) {
  installTarget.value = build
  installLink.value = null
  api
    .installLink(build.id)
    .then((link) => {
      if (installTarget.value && installTarget.value.id === build.id) installLink.value = link
    })
    .catch((e) => emit('toast', e.message, true))
}

function openHistory(app) {
  selectedApp.value = app
  historyBuilds.value = []
  installToken.value = null
  showHistory.value = true
  api
    .builds(app.id)
    .then((list) => {
      if (selectedApp.value?.id === app.id) historyBuilds.value = list
    })
    .catch((e) => emit('toast', e.message, true))
  api
    .getInstallToken(app.id)
    .then((t) => {
      if (selectedApp.value?.id === app.id) installToken.value = t
    })
    .catch((e) => emit('toast', e.message, true))
}

async function toggleToken() {
  if (!installToken.value || !selectedApp.value) return
  const next = !installToken.value.enabled
  try {
    await api.setInstallTokenEnabled(selectedApp.value.id, next)
    installToken.value.enabled = next
    emit('toast', next ? '已启用 App 内安装令牌' : '已停用 App 内安装令牌')
  } catch (e) {
    emit('toast', e.message, true)
  }
}

async function rotateToken() {
  if (!selectedApp.value) return
  if (!confirm('轮换后旧令牌立即失效，已发布 App 需更新并重新发布才能检查更新。继续？')) return
  try {
    const res = await api.rotateInstallToken(selectedApp.value.id)
    installToken.value.install_token = res.install_token
    emit('toast', '令牌已轮换')
  } catch (e) {
    emit('toast', e.message, true)
  }
}

async function copyToken() {
  if (!installToken.value) return
  try {
    await navigator.clipboard.writeText(installToken.value.install_token)
    tokenCopied.value = true
    setTimeout(() => (tokenCopied.value = ''), 1800)
  } catch {
    tokenCopied.value = false
  }
}

async function removeApp(app) {
  if (!confirm(`删除 ${app.name} 及其全部构建？此操作不可撤销。`)) return
  try {
    await api.deleteApp(app.id)
    emit('toast', '已删除应用')
    await load()
  } catch (e) {
    emit('toast', e.message, true)
  }
}

async function removeBuild(build) {
  if (!confirm(`删除构建 ${build.version} (${build.build_number || '-'})？`)) return
  try {
    await api.deleteBuild(build.id)
    emit('toast', '已删除构建')
    await load()
    const fresh = apps.value.find((a) => a.id === selectedApp.value?.id)
    if (fresh) openHistory(fresh)
    else showHistory.value = false
  } catch (e) {
    emit('toast', e.message, true)
  }
}

function pickFile(file) {
  if (!file) return
  if (!file.name.toLowerCase().endsWith('.ipa')) {
    uploadError.value = '请选择 .ipa 文件'
    return
  }
  uploadFile.value = file
  uploadError.value = ''
}

function onDrop(e) {
  dragover.value = false
  pickFile(e.dataTransfer.files[0])
}

function onFileInput(e) {
  pickFile(e.target.files[0])
}

function closeUpload() {
  if (uploading.value) return
  showUpload.value = false
  uploadFile.value = null
  changelog.value = ''
  uploadResult.value = null
  uploadError.value = ''
  progress.value = 0
}

async function submitUpload() {
  if (!uploadFile.value) return
  uploading.value = true
  uploadError.value = ''
  progress.value = 0
  try {
    uploadResult.value = await api.uploadIPA(uploadFile.value, changelog.value, (p) => (progress.value = p))
    emit('toast', `上传成功：${uploadResult.value.display_name} ${uploadResult.value.version}`)
    await load()
  } catch (e) {
    uploadError.value = e.message
  } finally {
    uploading.value = false
  }
}

async function deleteHistoryApp() {
  if (!selectedApp.value) return
  await removeApp(selectedApp.value)
  showHistory.value = false
}

onMounted(load)
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h1 class="page-title">应用管理</h1>
        <p class="page-desc">上传 Ad Hoc IPA，自动解析元数据并生成 OTA 安装链接</p>
      </div>
      <button class="btn primary" @click="showUpload = true">+ 上传 IPA</button>
    </div>

    <div class="stats">
      <div class="stat">
        <div class="stat-label">应用数</div>
        <div class="stat-value">{{ apps.length }}</div>
      </div>
      <div class="stat">
        <div class="stat-label">构建总数</div>
        <div class="stat-value">{{ totalBuilds }}</div>
      </div>
      <div class="stat">
        <div class="stat-label">活跃设备</div>
        <div class="stat-value">{{ activeDevices.length }} <span style="font-size: 13px; color: var(--text-3); font-weight: 400">/ 100</span></div>
      </div>
      <div class="stat">
        <div class="stat-label">Ad Hoc 设备额度</div>
        <div class="stat-value" style="font-size: 18px; padding-top: 5px">
          <span class="tag" :class="activeDevices.length >= 95 ? 'red' : 'green'">
            {{ activeDevices.length >= 95 ? '接近上限' : '可用' }}
          </span>
        </div>
      </div>
    </div>

    <div v-if="loading && !apps.length" class="empty">加载中...</div>
    <div v-else-if="!apps.length" class="empty">
      <div class="empty-title">还没有应用</div>
      <div>点击右上角「上传 IPA」添加第一个 Ad Hoc 构建</div>
    </div>

    <div v-else class="app-grid">
      <div v-for="app in apps" :key="app.id" class="card app-card">
        <div class="app-card-top">
          <img v-if="app.icon_file" class="app-icon" :src="iconURL(app.icon_file)" :alt="app.name" />
          <div v-else class="app-icon-placeholder">{{ app.name.slice(0, 1).toUpperCase() }}</div>
          <div class="app-meta">
            <div class="app-name">{{ app.name }}</div>
            <div class="app-bundle mono">{{ app.bundle_id }}</div>
          </div>
        </div>

        <div class="app-tags">
          <template v-if="app.latest_build">
            <span class="tag blue">v{{ app.latest_build.version }}</span>
            <span class="tag">{{ app.latest_build.build_number || '-' }}</span>
            <span class="tag green" v-if="app.latest_build.provision_type === 'ad-hoc'">Ad Hoc</span>
            <span class="tag" v-else>{{ app.latest_build.provision_type || '未知签名' }}</span>
            <span class="tag amber" v-if="expirySoon(app.latest_build.provision_expire_at)">描述文件即将到期</span>
          </template>
        </div>

        <div v-if="app.latest_build" class="app-foot-meta">
          活跃设备 {{ coveredCount(app.latest_build) }} / {{ activeDevices.length }}
          <button
            v-if="missingDevices(app.latest_build).length"
            class="tag amber"
            style="border: none; cursor: pointer; margin-left: 4px"
            @click="openMissing(app.latest_build)"
          >
            缺失 {{ missingDevices(app.latest_build).length }} 台
          </button>
          · 包内 {{ (app.latest_build.provisioned_udids || []).length }} 台
          · {{ formatSize(app.latest_build.file_size) }}
        </div>

        <div class="app-foot">
          <span class="app-foot-meta">
            {{ app.build_count }} 个构建 · {{ formatDate(app.latest_build?.created_at) }}
          </span>
          <div class="btn-group">
            <button v-if="app.latest_build" class="btn sm primary" @click="openInstall(app.latest_build)">安装</button>
            <button class="btn sm" @click="openHistory(app)">版本</button>
            <button class="btn sm danger" @click="removeApp(app)">删除</button>
          </div>
        </div>
      </div>
    </div>

    <!-- Upload modal -->
    <div v-if="showUpload" class="modal-mask" @click.self="closeUpload">
      <div class="modal">
        <div class="modal-head">
          <div class="modal-title">上传 IPA</div>
          <button class="close-btn" @click="closeUpload">x</button>
        </div>
        <div class="modal-body">
          <div
            class="dropzone"
            :class="{ dragover }"
            @dragover.prevent="dragover = true"
            @dragleave="dragover = false"
            @drop.prevent="onDrop"
            @click="$refs.fileInput.click()"
          >
            <div style="font-size: 24px; color: var(--primary)">+</div>
            <div class="dropzone-title">{{ uploadFile ? uploadFile.name : '拖拽 IPA 到此处，或点击选择文件' }}</div>
            <div class="dropzone-sub">
              {{ uploadFile ? formatSize(uploadFile.size) : '自动解析 Info.plist、描述文件与 App 图标，最大 1 GB' }}
            </div>
            <input ref="fileInput" type="file" accept=".ipa" style="display: none" @change="onFileInput" />
          </div>

          <div v-if="uploading" style="margin-top: 14px">
            <div style="display: flex; justify-content: space-between; font-size: 12px; color: var(--text-2)">
              <span>上传中...</span><span>{{ progress }}%</span>
            </div>
            <div class="progress"><div class="progress-bar" :style="{ width: progress + '%' }"></div></div>
          </div>

          <div class="field" style="margin-top: 16px">
            <label>更新说明（可选）</label>
            <textarea v-model="changelog" class="textarea" placeholder="本次构建更新了什么，会展示在版本检测接口中"></textarea>
          </div>

          <div v-if="uploadError" class="notice error">{{ uploadError }}</div>

          <div v-if="uploadResult" class="notice" style="margin-top: 12px">
            <div>
              解析成功：{{ uploadResult.display_name }} · {{ uploadResult.version }} ·
              {{ uploadResult.provision_type }} · 描述文件包含 {{ (uploadResult.provisioned_udids || []).length }} 台设备
            </div>
            <button class="btn sm primary" style="margin-top: 10px" @click="installFromUpload">
              生成安装二维码
            </button>
          </div>
        </div>
        <div class="modal-foot">
          <button class="btn" @click="closeUpload" :disabled="uploading">取消</button>
          <button class="btn primary" :disabled="!uploadFile || uploading" @click="submitUpload">
            {{ uploading ? '上传中...' : '开始上传' }}
          </button>
        </div>
      </div>
    </div>

    <!-- History modal -->
    <div v-if="showHistory && selectedApp" class="modal-mask" @click.self="showHistory = false">
      <div class="modal wide">
        <div class="modal-head">
          <div>
            <div class="modal-title">{{ selectedApp.name }}</div>
            <div class="mono" style="color: var(--text-3); margin-top: 2px">{{ selectedApp.bundle_id }}</div>
          </div>
          <div class="btn-group">
            <button v-if="historyBuilds.length > 1" class="btn sm" @click="pruneOldBuilds">清理旧构建</button>
            <button class="btn sm danger" @click="deleteHistoryApp">删除应用</button>
            <button class="close-btn" @click="showHistory = false">x</button>
          </div>
        </div>
        <div class="modal-body">
          <div class="table-wrap">
            <table class="data">
              <thead>
                <tr>
                  <th>版本</th><th>大小</th><th>签名 / 到期</th><th>覆盖活跃设备</th><th>安装次数</th><th>上传时间</th><th>操作</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="b in historyBuilds" :key="b.id">
                  <td>
                    <strong>{{ b.version }}</strong>
                    <span class="mono" style="color: var(--text-3); margin-left: 6px">{{ b.build_number }}</span>
                    <span v-if="b.is_latest" class="tag blue" style="margin-left: 6px">最新</span>
                    <div v-if="b.changelog" style="font-size: 11px; color: var(--text-3); margin-top: 2px; white-space: pre-wrap">{{ b.changelog }}</div>
                  </td>
                  <td>{{ formatSize(b.file_size) }}</td>
                  <td>
                    <div>{{ b.provision_type || '-' }}</div>
                    <div style="font-size: 11px; color: expirySoon(b.provision_expire_at) ? var(--warning) : var(--text-3)">
                      {{ formatDate(b.provision_expire_at) }}
                    </div>
                  </td>
                  <td>
                    <span>{{ coveredCount(b) }} / {{ activeDevices.length }}</span>
                    <button
                      v-if="missingDevices(b).length"
                      class="tag amber"
                      style="border: none; cursor: pointer; margin-left: 6px"
                      @click="openMissing(b)"
                    >
                      缺失 {{ missingDevices(b).length }}
                    </button>
                  </td>
                  <td>{{ b.install_count || 0 }}</td>
                  <td style="white-space: nowrap">{{ formatDate(b.created_at) }}</td>
                  <td>
                    <div class="btn-group">
                      <button class="btn sm primary" @click="openInstall(b)">安装</button>
                      <button class="btn sm" @click="openEditBuild(b)">编辑说明</button>
                      <button class="btn sm danger" @click="removeBuild(b)">删除</button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>

          <div class="divider"></div>
          <div style="display: flex; align-items: center; justify-content: space-between; margin-bottom: 8px">
            <div style="font-size: 14px; font-weight: 600">App 内更新令牌</div>
            <span class="tag" :class="installToken?.enabled ? 'green' : 'red'">
              {{ installToken?.enabled ? '已启用' : '已停用' }}
            </span>
          </div>
          <div style="font-size: 12px; color: var(--text-2); margin-bottom: 12px">
            嵌入 App 后用于换取临时安装链接，不会暴露 IPA 直链；泄露时可在后台一键轮换使其失效。
          </div>
          <div v-if="installToken" style="display: flex; align-items: center; gap: 8px; margin-bottom: 12px">
            <code class="mono" style="flex: 1; padding: 9px 12px; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 8px; word-break: break-all">
              {{ installToken.install_token }}
            </code>
            <button class="btn sm" @click="copyToken">{{ tokenCopied ? '已复制' : '复制' }}</button>
          </div>
          <div class="btn-group" style="margin-bottom: 14px">
            <button class="btn sm" @click="toggleToken">{{ installToken?.enabled ? '停用' : '启用' }}</button>
            <button class="btn sm danger" @click="rotateToken">轮换令牌</button>
          </div>
          <div v-if="swiftSnippet" style="font-size: 12px; color: var(--text-2); margin-bottom: 6px">
            将 <code>ios/TopDistUpdate.swift</code> 拖入 App Target，并粘贴以下初始化代码：
          </div>
          <pre class="mono" style="margin: 0; padding: 14px; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 9px; white-space: pre-wrap; word-break: break-all; line-height: 1.6">{{ swiftSnippet }}</pre>
        </div>
      </div>
    </div>

    <InstallModal v-if="installTarget && installLink" :build="installTarget" :link="installLink" @close="installTarget = null" />

    <!-- Missing devices modal -->
    <div v-if="missingTarget" class="modal-mask" @click.self="missingTarget = null">
      <div class="modal">
        <div class="modal-head">
          <div class="modal-title">未覆盖的活跃设备</div>
          <button class="close-btn" @click="missingTarget = null">x</button>
        </div>
        <div class="modal-body">
          <div style="font-size: 13px; color: var(--text-2); margin-bottom: 12px">
            以下活跃设备未包含在 <strong>{{ missingTarget.display_name }} {{ missingTarget.version }}</strong> 的描述文件中：
          </div>
          <div v-for="d in missingDevices(missingTarget)" :key="d.id" style="padding: 8px 0; border-bottom: 1px solid var(--border)">
            <div style="font-size: 13px; font-weight: 500">{{ d.name || '未命名设备' }} <span style="color: var(--text-3); font-weight: 400">{{ d.model }}</span></div>
            <div class="mono" style="font-size: 12px; color: var(--text-2)">{{ d.udid }}</div>
          </div>
        </div>
        <div class="modal-foot">
          <button class="btn" @click="missingTarget = null">关闭</button>
          <button class="btn primary" @click="copyMissingUDIDs">
            {{ missingCopied ? '已复制' : '一键复制缺失 UDID' }}
          </button>
        </div>
      </div>
    </div>

    <!-- Edit changelog modal -->
    <div v-if="editBuildTarget" class="modal-mask" @click.self="editBuildTarget = null">
      <div class="modal">
        <div class="modal-head">
          <div class="modal-title">编辑更新说明 · {{ editBuildTarget.version }}</div>
          <button class="close-btn" @click="editBuildTarget = null">x</button>
        </div>
        <div class="modal-body">
          <div class="field">
            <label>更新说明</label>
            <textarea v-model="editBuildChangelog" class="textarea" rows="5" placeholder="本次构建更新内容"></textarea>
          </div>
        </div>
        <div class="modal-foot">
          <button class="btn" @click="editBuildTarget = null">取消</button>
          <button class="btn primary" @click="submitEditBuild">保存</button>
        </div>
      </div>
    </div>
  </div>
</template>
