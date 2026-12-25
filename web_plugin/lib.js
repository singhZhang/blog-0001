export function normalizeApiBase(value) {
  const trimmed = String(value ?? '').trim().replace(/\/+$/, '')
  if (!trimmed) return ''
  return trimmed.endsWith('/api') ? trimmed : `${trimmed}/api`
}

export function isHttpUrl(value) {
  try {
    const parsed = new URL(String(value ?? '').trim())
    return parsed.protocol === 'http:' || parsed.protocol === 'https:'
  } catch {
    return false
  }
}

export function originPattern(apiBase) {
  const parsed = new URL(normalizeApiBase(apiBase))
  return `${parsed.protocol}//${parsed.host}/*`
}

export function ingestEndpoint(apiBase) {
  return `${normalizeApiBase(apiBase)}/admin/ingest`
}

export function categoriesEndpoint(apiBase) {
  return `${normalizeApiBase(apiBase)}/categories`
}

export function createCategoryEndpoint(apiBase) {
  return `${normalizeApiBase(apiBase)}/admin/categories`
}

export function readErrorMessage(payload, fallback) {
  if (payload && typeof payload === 'object' && payload.error && payload.error.message) {
    return String(payload.error.message)
  }
  return fallback
}

export const DEFAULT_SITE = 'https://09494.cn'
export const LOCAL_SITES = [
  'http://127.0.0.1:5173',
  'http://localhost:5173',
  'http://127.0.0.1:18081',
  'http://localhost:18081',
]
export const ADMIN_TOKEN_KEY = 'blog-admin-token'

export function knownApiBases() {
  return [DEFAULT_SITE, ...LOCAL_SITES]
}

export function candidateApiBases(currentUrl) {
  const known = knownApiBases()
  if (isHttpUrl(currentUrl)) {
    const origin = new URL(currentUrl).origin
    if (known.includes(origin)) {
      return [origin, ...known.filter((base) => base !== origin)]
    }
    return [...known, origin]
  }
  return known
}

export function parseCategoryList(text, contentType = '') {
  if (contentType && !contentType.toLowerCase().includes('json')) {
    return null
  }
  try {
    const payload = JSON.parse(String(text ?? ''))
    return Array.isArray(payload?.data) ? payload.data : null
  } catch {
    return null
  }
}

export function isBlogOrigin(url, apiBase) {
  try {
    return new URL(url).origin === new URL(apiBase).origin
  } catch {
    return false
  }
}
