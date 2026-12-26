<script setup>
import { ref, watch } from 'vue'
import QRCode from 'qrcode'
import { formatDate, formatSize } from '../api'

const props = defineProps({ build: { type: Object, required: true }, link: { type: Object, required: true } })
const emit = defineEmits(['close'])
const qr = ref('')
const copied = ref('')

watch(
  () => props.link,
  async (link) => {
    if (!link) return
    try {
      qr.value = await QRCode.toDataURL(link.page_url, { width: 360, margin: 1, color: { dark: '#111827', light: '#ffffff' } })
    } catch {
      qr.value = ''
    }
  },
  { immediate: true }
)

async function copy(text, key) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = key
    setTimeout(() => (copied.value = ''), 1800)
  } catch {
    copied.value = ''
  }
}
</script>

<template>
  <div class="modal-mask" @click.self="emit('close')">
    <div class="modal">
      <div class="modal-head">
        <div class="modal-title">安装 {{ build.display_name }} {{ build.version }}</div>
        <button class="close-btn" @click="emit('close')">x</button>
      </div>
      <div class="modal-body">
        <div v-if="qr" class="qr-box"><img :src="qr" alt="安装二维码" /></div>
        <div style="text-align: center; font-size: 12px; color: var(--text-3); margin-bottom: 18px">
          用 iPhone 相机扫码，或直接将下方链接在 Safari 中打开
        </div>

        <a class="btn primary" style="width: 100%; padding: 11px" :href="link.itms_url">
          在 Safari 中一键安装
        </a>

        <div class="btn-group" style="margin-top: 10px">
          <button class="btn sm" style="flex: 1" @click="copy(link.page_url, 'page')">
            {{ copied === 'page' ? '已复制安装页链接' : '复制安装页链接' }}
          </button>
          <button class="btn sm" style="flex: 1" @click="copy(link.itms_url, 'itms')">
            {{ copied === 'itms' ? '已复制 itms 链接' : '复制 itms 链接' }}
          </button>
        </div>

        <div class="divider"></div>
        <dl class="kv">
          <dt>Bundle ID</dt><dd class="mono">{{ build.bundle_id }}</dd>
          <dt>版本</dt><dd>{{ build.version }} ({{ build.build_number || '-' }})</dd>
          <dt>包大小</dt><dd>{{ formatSize(build.file_size) }}</dd>
          <dt>签名类型</dt><dd>{{ build.provision_type || '-' }}</dd>
          <dt>描述文件到期</dt><dd>{{ formatDate(build.provision_expire_at) }}</dd>
          <dt>链接有效期至</dt><dd>{{ formatDate(link.expires_at) }}</dd>
        </dl>

        <div class="notice" style="margin-top: 16px">
          首次安装 Ad Hoc 应用后，需在 iPhone「设置 → 通用 → VPN 与设备管理」中信任开发者证书。
          链接过期后回到此页面重新生成即可。
        </div>
      </div>
    </div>
  </div>
</template>
