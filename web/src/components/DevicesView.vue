<script setup>
import { ref, onMounted } from 'vue'
import QRCode from 'qrcode'
import { api, formatDate } from '../api'

const emit = defineEmits(['toast'])
const devices = ref([])
const loading = ref(false)
const showAdd = ref(false)
const editTarget = ref(null)
const form = ref({ udid: '', name: '', note: '', status: 'active' })
const shareLink = ref(null)
const shareQR = ref('')
const shareCopied = ref(false)

async function load() {
  loading.value = true
  try {
    devices.value = await api.devices()
  } catch (e) {
    emit('toast', e.message, true)
  } finally {
    loading.value = false
  }
}

function openAdd() {
  form.value = { udid: '', name: '', note: '', status: 'active' }
  showAdd.value = true
}

function openEdit(d) {
  editTarget.value = d
  form.value = { name: d.name, note: d.note, status: d.status }
}

async function submitAdd() {
  try {
    await api.createDevice(form.value.udid, form.value.name, form.value.note)
    emit('toast', '已添加设备')
    showAdd.value = false
    await load()
  } catch (e) {
    emit('toast', e.message, true)
  }
}

async function submitEdit() {
  try {
    await api.updateDevice(editTarget.value.id, form.value)
    emit('toast', '已保存')
    editTarget.value = null
    await load()
  } catch (e) {
    emit('toast', e.message, true)
  }
}

async function remove(d) {
  if (!confirm(`删除设备 ${d.udid}？`)) return
  try {
    await api.deleteDevice(d.id)
    emit('toast', '已删除设备')
    await load()
  } catch (e) {
    emit('toast', e.message, true)
  }
}

async function copyAll() {
  const text = devices.value.filter((d) => d.status === 'active').map((d) => d.udid).join('\n')
  if (!text) return emit('toast', '暂无可导出的 UDID', true)
  try {
    await navigator.clipboard.writeText(text)
    emit('toast', `已复制 ${text.split('\n').length} 个 UDID`)
  } catch {
    emit('toast', '复制失败，请手动选择', true)
  }
}

async function openShare() {
  try {
    const link = await api.udidShareLink()
    shareLink.value = link
    shareQR.value = await QRCode.toDataURL(link.page_url, {
      width: 360,
      margin: 1,
      color: { dark: '#111827', light: '#ffffff' },
    })
  } catch (e) {
    emit('toast', e.message, true)
  }
}

async function copyShareURL() {
  if (!shareLink.value) return
  try {
    await navigator.clipboard.writeText(shareLink.value.page_url)
    shareCopied.value = true
    setTimeout(() => (shareCopied.value = false), 1800)
  } catch {
    emit('toast', '复制失败，请手动选择', true)
  }
}

onMounted(load)
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h1 class="page-title">设备 UDID</h1>
        <p class="page-desc">Ad Hoc 签名要求每台设备的 UDID 写入描述文件，账号上限 100 台</p>
      </div>
      <div class="btn-group">
        <button class="btn" @click="openShare">分享采集二维码</button>
        <a class="btn" href="/api/udid/remove.mobileconfig">清除采集描述文件</a>
        <a class="btn primary" href="/api/udid/profile.mobileconfig">获取本机 UDID</a>
      </div>
    </div>

    <div class="notice" style="margin-bottom: 20px">
      <strong>自动采集流程：</strong>在 iPhone 的 Safari 中登录本平台并点击「获取本机 UDID」，安装弹出的描述文件后，
      设备会自动回传 UDID、机型与系统版本并出现在此列表。采集完成后可下载「清除采集描述文件」删除设置中的残留条目。
      随后把 UDID 添加到 Apple Developer Portal，重新生成 Ad Hoc 描述文件并重签 IPA。
    </div>

    <div class="stats" style="grid-template-columns: repeat(3, 1fr)">
      <div class="stat">
        <div class="stat-label">已登记设备</div>
        <div class="stat-value">{{ devices.length }}</div>
        <div class="stat-hint">每个开发者账号每年最多 100 台</div>
      </div>
      <div class="stat">
        <div class="stat-label">活跃设备</div>
        <div class="stat-value">{{ devices.filter((d) => d.status === 'active').length }}</div>
      </div>
      <div class="stat">
        <div class="stat-label">剩余额度</div>
        <div class="stat-value">{{ Math.max(0, 100 - devices.filter((d) => d.status === 'active').length) }}</div>
      </div>
    </div>

    <div class="card" style="padding: 16px 20px; margin-bottom: 20px; display: flex; align-items: center; justify-content: space-between; gap: 12px">
      <div style="font-size: 13px; color: var(--text-2)">
        需要立即补录？也可手动输入 UDID（40 位或 XXXXXXXX-XXXXXXXXXXXXXXXX），或一键复制全部 UDID 用于 Apple Developer Portal。
      </div>
      <div class="btn-group">
        <button class="btn sm" @click="copyAll" :disabled="!devices.length">复制全部 UDID</button>
        <button class="btn sm primary" @click="openAdd">+ 手动添加</button>
      </div>
    </div>

    <div v-if="loading && !devices.length" class="empty">加载中...</div>
    <div v-else-if="!devices.length" class="empty">
      <div class="empty-title">还没有设备</div>
      <div>用 iPhone 打开「获取本机 UDID」自动采集，或手动添加</div>
    </div>

    <div v-else class="card table-wrap">
      <table class="data">
        <thead>
          <tr>
            <th>UDID</th><th>名称</th><th>机型</th><th>iOS</th><th>备注</th><th>最近活跃</th><th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="d in devices" :key="d.id">
            <td class="mono">{{ d.udid }}</td>
            <td>{{ d.name || '-' }}</td>
            <td>{{ d.model || '-' }}</td>
            <td>{{ d.ios_version || '-' }}</td>
            <td>{{ d.note || '-' }}</td>
            <td style="white-space: nowrap">{{ formatDate(d.last_seen_at) }}</td>
            <td>
              <div class="btn-group">
                <button class="btn sm" @click="openEdit(d)">编辑</button>
                <button class="btn sm danger" @click="remove(d)">删除</button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-if="showAdd" class="modal-mask" @click.self="showAdd = false">
      <div class="modal">
        <div class="modal-head">
          <div class="modal-title">手动添加设备</div>
          <button class="close-btn" @click="showAdd = false">x</button>
        </div>
        <div class="modal-body">
          <div class="field">
            <label>UDID（40 位十六进制或 XXXXXXXX-XXXXXXXXXXXXXXXX）</label>
            <input v-model="form.udid" class="input mono" placeholder="例如 00008020-001C2D3E4F5A6B7C 或 40 位十六进制" />
          </div>
          <div class="field">
            <label>名称</label>
            <input v-model="form.name" class="input" placeholder="例如 我的 iPhone" />
          </div>
          <div class="field">
            <label>备注</label>
            <input v-model="form.note" class="input" placeholder="可选" />
          </div>
        </div>
        <div class="modal-foot">
          <button class="btn" @click="showAdd = false">取消</button>
          <button class="btn primary" @click="submitAdd">保存</button>
        </div>
      </div>
    </div>

    <div v-if="editTarget" class="modal-mask" @click.self="editTarget = null">
      <div class="modal">
        <div class="modal-head">
          <div class="modal-title">编辑设备</div>
          <button class="close-btn" @click="editTarget = null">x</button>
        </div>
        <div class="modal-body">
          <div class="mono" style="color: var(--text-3); margin-bottom: 16px">{{ editTarget.udid }}</div>
          <div class="field">
            <label>名称</label>
            <input v-model="form.name" class="input" />
          </div>
          <div class="field">
            <label>备注</label>
            <input v-model="form.note" class="input" />
          </div>
          <div class="field">
            <label>状态</label>
            <select v-model="form.status" class="select">
              <option value="active">活跃（占用额度）</option>
              <option value="archived">归档（不占用额度）</option>
            </select>
          </div>
        </div>
        <div class="modal-foot">
          <button class="btn" @click="editTarget = null">取消</button>
          <button class="btn primary" @click="submitEdit">保存</button>
        </div>
      </div>
    </div>
    <div v-if="shareLink" class="modal-mask" @click.self="shareLink = null">
      <div class="modal">
        <div class="modal-head">
          <div class="modal-title">临时 UDID 采集链接</div>
          <button class="close-btn" @click="shareLink = null">x</button>
        </div>
        <div class="modal-body">
          <div v-if="shareQR" class="qr-box"><img :src="shareQR" alt="UDID 采集二维码" /></div>
          <div style="text-align: center; font-size: 12px; color: var(--text-3); margin-bottom: 14px">
            外部测试机无需登录，使用 iPhone 相机扫码并在 Safari 中打开即可上报 UDID
          </div>
          <div style="display: flex; align-items: center; gap: 8px; margin-bottom: 10px">
            <code class="mono" style="flex: 1; padding: 9px 12px; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 8px; word-break: break-all">
              {{ shareLink.page_url }}
            </code>
            <button class="btn sm" @click="copyShareURL">{{ shareCopied ? '已复制' : '复制' }}</button>
          </div>
          <div style="font-size: 12px; color: var(--text-3)">
            有效期至：{{ formatDate(shareLink.expires_at) }}
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
