let onUnauthorized = null

export function setUnauthorizedHandler(fn) {
  onUnauthorized = fn
}

async function request(path, options = {}) {
  const res = await fetch(path, {
    credentials: 'same-origin',
    ...options,
    headers: {
      ...(options.body && !(options.body instanceof FormData)
        ? { 'Content-Type': 'application/json' }
        : {}),
      ...(options.headers || {}),
    },
  })
  if (res.status === 401) {
    if (onUnauthorized && path !== '/api/login' && path !== '/api/me') {
      onUnauthorized()
    }
    const err = new Error('登录状态已过期')
    err.status = 401
    throw err
  }
  const type = res.headers.get('content-type') || ''
  const data = type.includes('application/json') ? await res.json() : await res.text()
  if (!res.ok) {
    throw new Error((data && data.error) || `请求失败 (${res.status})`)
  }
  return data
}

export const api = {
  me: () => request('/api/me'),
  login: (username, password) =>
    request('/api/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),
  logout: () => request('/api/logout', { method: 'POST' }),
  changePassword: (old_password, new_password) =>
    request('/api/auth/password', {
      method: 'POST',
      body: JSON.stringify({ old_password, new_password }),
    }),

  apps: () => request('/api/apps'),
  builds: (appId) => request(`/api/apps/${appId}/builds`),
  installLink: (buildId) => request(`/api/builds/${buildId}/install-link`),
  getInstallToken: (appId) => request(`/api/apps/${appId}/install-token`),
  rotateInstallToken: (appId) =>
    request(`/api/apps/${appId}/install-token/rotate`, { method: 'POST' }),
  setInstallTokenEnabled: (appId, enabled) =>
    request(`/api/apps/${appId}/install-token`, {
      method: 'PATCH',
      body: JSON.stringify({ enabled }),
    }),
  deleteApp: (appId) => request(`/api/apps/${appId}`, { method: 'DELETE' }),
  pruneBuilds: (appId, keep) =>
    request(`/api/apps/${appId}/prune`, {
      method: 'POST',
      body: JSON.stringify({ keep }),
    }),
  deleteBuild: (buildId) => request(`/api/builds/${buildId}`, { method: 'DELETE' }),
  updateBuild: (buildId, changelog) =>
    request(`/api/builds/${buildId}`, {
      method: 'PATCH',
      body: JSON.stringify({ changelog }),
    }),

  settings: () => request('/api/settings'),
  updateSettings: (payload) =>
    request('/api/settings', {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  rotateUploadToken: () =>
    request('/api/settings/upload-token/rotate', { method: 'POST' }),
  deleteUploadToken: () =>
    request('/api/settings/upload-token', { method: 'DELETE' }),

  devices: () => request('/api/devices'),
  udidShareLink: () => request('/api/udid/share-link'),
  createDevice: (udid, name, note) =>
    request('/api/devices', {
      method: 'POST',
      body: JSON.stringify({ udid, name, note }),
    }),
  updateDevice: (id, payload) =>
    request(`/api/devices/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(payload),
    }),
  deleteDevice: (id) => request(`/api/devices/${id}`, { method: 'DELETE' }),

  uploadIPA: (file, changelog, onProgress) =>
    new Promise((resolve, reject) => {
      const form = new FormData()
      form.append('ipa', file)
      form.append('changelog', changelog || '')
      const xhr = new XMLHttpRequest()
      xhr.open('POST', '/api/apps')
      xhr.withCredentials = true
      xhr.upload.onprogress = (e) => {
        if (e.lengthComputable && onProgress) {
          onProgress(Math.round((e.loaded / e.total) * 100))
        }
      }
      xhr.onload = () => {
        if (xhr.status === 401 && onUnauthorized) {
          onUnauthorized()
        }
        let data
        try {
          data = JSON.parse(xhr.responseText)
        } catch {
          data = { error: xhr.responseText || '上传失败' }
        }
        if (xhr.status >= 200 && xhr.status < 300) resolve(data)
        else reject(new Error(data.error || `上传失败 (${xhr.status})`))
      }
      xhr.onerror = () => reject(new Error('网络错误，上传中断'))
      xhr.send(form)
    }),
}

export function iconURL(iconFile) {
  return iconFile ? `/api/asset/icon/${encodeURIComponent(iconFile)}` : ''
}

export function formatSize(bytes) {
  if (!bytes) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let i = 0
  let n = bytes
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024
    i++
  }
  return `${n.toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}

export function formatDate(iso) {
  if (!iso) return '-'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}
