import { createCategoryEndpoint, ingestEndpoint, isHttpUrl, readErrorMessage } from './lib.js'
import { loadCategories, readAdminToken, resolveApiBase } from './session.js'

const currentUrlEl = document.querySelector('#currentUrl')
const pasteField = document.querySelector('#pasteField')
const pastedUrlInput = document.querySelector('#pastedUrl')
const categorySelect = document.querySelector('#category')
const ingestButton = document.querySelector('#ingest')
const toggleCreateButton = document.querySelector('#toggleCreate')
const createPanel = document.querySelector('#createPanel')
const newCategoryName = document.querySelector('#newCategoryName')
const newCategoryDesc = document.querySelector('#newCategoryDesc')
const createCategoryButton = document.querySelector('#createCategory')
const cancelCreateButton = document.querySelector('#cancelCreate')
const statusEl = document.querySelector('#status')
const sourceInputs = [...document.querySelectorAll('input[name="source"]')]

let currentTabUrl = ''
let apiBase = ''

function setStatus(message, kind = '') {
  statusEl.textContent = message
  statusEl.className = `status ${kind}`.trim()
}

function selectedSource() {
  return sourceInputs.find((input) => input.checked)?.value ?? 'current'
}

function selectedUrl() {
  return selectedSource() === 'paste' ? pastedUrlInput.value.trim() : currentTabUrl
}

function syncSourceView() {
  const paste = selectedSource() === 'paste'
  currentUrlEl.hidden = paste
  pasteField.hidden = !paste
}

async function fillCategories(preferred = '') {
  const stored = await chrome.storage.local.get({ category: '' })
  const rows = await loadCategories(apiBase)
  const selected = preferred || stored.category
  categorySelect.innerHTML = ''
  if (rows.length === 0) {
    const option = document.createElement('option')
    option.value = ''
    option.textContent = '暂无主题分类'
    categorySelect.append(option)
    return
  }
  for (const row of rows) {
    const option = document.createElement('option')
    option.value = row.name
    option.textContent = row.name
    categorySelect.append(option)
  }
  if (selected && rows.some((row) => row.name === selected)) {
    categorySelect.value = selected
  }
}

function setCreateOpen(open) {
  createPanel.hidden = !open
  toggleCreateButton.hidden = open
  if (open) newCategoryName.focus()
}

async function requireAdminToken() {
  const token = await readAdminToken(apiBase)
  if (!token) {
    throw new Error('请先在浏览器打开并登录博客后台，再操作。')
  }
  return token
}

async function createCategory() {
  const name = newCategoryName.value.trim()
  const description = newCategoryDesc.value.trim()
  if (!name) {
    setStatus('请填写主题名称。', 'error')
    return
  }
  if (!description) {
    setStatus('请填写主题说明。', 'error')
    return
  }

  createCategoryButton.disabled = true
  setStatus('正在创建主题…')
  try {
    const token = await requireAdminToken()
    const response = await fetch(createCategoryEndpoint(apiBase), {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        Authorization: `Bearer ${token}`,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ name, description }),
    })
    const payload = await response.json().catch(() => ({}))
    if (response.status === 401) {
      await chrome.storage.local.remove(['token'])
      throw new Error('后台登录已失效，请重新登录后再创建。')
    }
    if (!response.ok) {
      throw new Error(readErrorMessage(payload, `创建失败（${response.status}）`))
    }
    await chrome.storage.local.set({ category: payload.name || name })
    await fillCategories(payload.name || name)
    newCategoryName.value = ''
    newCategoryDesc.value = ''
    setCreateOpen(false)
    setStatus(`已创建主题：${payload.name || name}`, 'ok')
  } catch (error) {
    setStatus(error instanceof Error ? error.message : '创建失败。', 'error')
  } finally {
    createCategoryButton.disabled = false
  }
}

async function readCurrentTab() {
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true })
  currentTabUrl = tab?.url ?? ''
  currentUrlEl.textContent = currentTabUrl || '当前标签页没有可采集的地址。'
}

async function readCurrentPageHTML() {
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true })
  if (!tab?.id) return ''
  try {
    const injected = await chrome.scripting.executeScript({
      target: { tabId: tab.id },
      func: () => document.documentElement.outerHTML,
    })
    return String(injected?.[0]?.result || '')
  } catch {
    return ''
  }
}

async function ingest() {
  const url = selectedUrl()
  const category = categorySelect.value
  if (!isHttpUrl(url)) {
    setStatus('请提供有效的 http 或 https 地址。', 'error')
    return
  }
  if (!category) {
    setStatus('请选择主题分类。', 'error')
    return
  }

  ingestButton.disabled = true
  setStatus('正在采集并生成文章…')
  try {
    const token = await requireAdminToken()
    const html = selectedSource() === 'current' ? await readCurrentPageHTML() : ''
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
    await chrome.storage.local.set({ category })
    setStatus(`已生成文章：${payload.title || payload.slug}`, 'ok')
  } catch (error) {
    setStatus(error instanceof Error ? error.message : '采集失败。', 'error')
  } finally {
    ingestButton.disabled = false
  }
}

for (const input of sourceInputs) {
  input.addEventListener('change', syncSourceView)
}
ingestButton.addEventListener('click', () => {
  void ingest()
})
toggleCreateButton.addEventListener('click', () => {
  setCreateOpen(true)
})
cancelCreateButton.addEventListener('click', () => {
  setCreateOpen(false)
})
createCategoryButton.addEventListener('click', () => {
  void createCategory()
})
newCategoryDesc.addEventListener('keydown', (event) => {
  if (event.key === 'Enter') void createCategory()
})
pastedUrlInput.addEventListener('keydown', (event) => {
  if (event.key === 'Enter') void ingest()
})

if (!globalThis.chrome?.storage?.local || !globalThis.chrome?.tabs?.query) {
  currentUrlEl.textContent = '请在 Chrome 或 Edge 扩展中打开此插件。'
  setStatus('当前页面不是扩展弹窗，无法读取标签页。', 'error')
} else {
  try {
    await readCurrentTab()
    apiBase = await resolveApiBase(currentTabUrl)
    await fillCategories()
    setStatus('')
  } catch (error) {
    categorySelect.innerHTML = '<option value="">主题读取失败</option>'
    setStatus(error instanceof Error ? error.message : '无法读取主题分类。', 'error')
  }
}
