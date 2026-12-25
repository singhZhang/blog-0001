import {
  ADMIN_TOKEN_KEY,
  candidateApiBases,
  categoriesEndpoint,
  isBlogOrigin,
} from './lib.js'

export async function resolveApiBase(currentUrl) {
  for (const base of candidateApiBases(currentUrl)) {
    try {
      const response = await fetch(categoriesEndpoint(base))
      if (response.ok) return base
    } catch {
      // 继续尝试下一个候选地址。
    }
  }
  throw new Error('找不到可用的博客接口，请确认站点或本地服务已启动。')
}

export async function loadCategories(apiBase) {
  const response = await fetch(categoriesEndpoint(apiBase))
  if (!response.ok) {
    throw new Error('无法读取博客主题分类。')
  }
  const payload = await response.json()
  return Array.isArray(payload?.data) ? payload.data : []
}

export async function readAdminToken(apiBase) {
  const stored = await chrome.storage.local.get({ token: '', apiBase: '' })
  if (stored.token && stored.apiBase === apiBase) {
    return stored.token
  }

  const tabs = await chrome.tabs.query({})
  for (const tab of tabs) {
    if (!tab.id || !tab.url || !isBlogOrigin(tab.url, apiBase)) continue
    try {
      const injected = await chrome.scripting.executeScript({
        target: { tabId: tab.id },
        func: (key) => sessionStorage.getItem(key) || '',
        args: [ADMIN_TOKEN_KEY],
      })
      const token = String(injected?.[0]?.result || '').trim()
      if (token) {
        await chrome.storage.local.set({ token, apiBase })
        return token
      }
    } catch {
      // 个别标签页不允许注入脚本，跳过即可。
    }
  }
  return ''
}
