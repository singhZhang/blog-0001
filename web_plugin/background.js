import { ingestEndpoint, isHttpUrl, readErrorMessage } from './lib.js'
import { loadCategories, readAdminToken, resolveApiBase } from './session.js'

const MENU_ID = 'ingest-current-page'

chrome.runtime.onInstalled.addListener(() => {
  chrome.contextMenus.removeAll(() => {
    chrome.contextMenus.create({
      id: MENU_ID,
      title: '采集此页到博客',
      contexts: ['page'],
    })
  })
})

chrome.contextMenus.onClicked.addListener((info, tab) => {
  if (info.menuItemId !== MENU_ID) return
  const url = info.pageUrl || tab?.url || ''
  void ingestFromBackground(url)
})

async function ingestFromBackground(url) {
  if (!isHttpUrl(url)) {
    await notify('采集失败', '当前页面不是可采集的网址。')
    return
  }

  await chrome.action.setBadgeBackgroundColor({ color: '#1458e8' })
  await chrome.action.setBadgeText({ text: '…' })

  try {
    const apiBase = await resolveApiBase(url)
    const token = await readAdminToken(apiBase)
    if (!token) {
      throw new Error('请先在浏览器打开并登录博客后台，再采集。')
    }
    const stored = await chrome.storage.local.get({ category: '' })
    const categories = await loadCategories(apiBase)
    const category = categories.some((row) => row.name === stored.category)
      ? stored.category
      : categories[0]?.name
    if (!category) {
      throw new Error('博客还没有主题分类。')
    }

    const html = await readTabHTML(tab?.id)
    const response = await fetch(ingestEndpoint(apiBase), {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        Authorization: `Bearer ${token}`,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ url, category, html }),
    })
    const payload = await response.json().catch(() => ({}))
    if (response.status === 401) {
      await chrome.storage.local.remove(['token'])
      throw new Error('后台登录已失效，请重新登录后再采集。')
    }
    if (!response.ok) {
      throw new Error(readErrorMessage(payload, `采集失败（${response.status}）`))
    }
    await chrome.action.setBadgeBackgroundColor({ color: '#067647' })
    await chrome.action.setBadgeText({ text: 'OK' })
    await notify('已生成文章', payload.title || payload.slug || url)
  } catch (error) {
    await chrome.action.setBadgeBackgroundColor({ color: '#b42318' })
    await chrome.action.setBadgeText({ text: '!' })
    await notify('采集失败', error instanceof Error ? error.message : '请稍后重试。')
  }

  setTimeout(() => {
    void chrome.action.setBadgeText({ text: '' })
  }, 4000)
}

async function readTabHTML(tabId) {
  if (!tabId) return ''
  try {
    const injected = await chrome.scripting.executeScript({
      target: { tabId },
      func: () => document.documentElement.outerHTML,
    })
    return String(injected?.[0]?.result || '')
  } catch {
    return ''
  }
}

async function notify(title, message) {
  await chrome.notifications.create({
    type: 'basic',
    iconUrl: 'icons/icon128.png',
    title,
    message,
  })
}
