import test from 'node:test'
import assert from 'node:assert/strict'
import {
  candidateApiBases,
  categoriesEndpoint,
  createCategoryEndpoint,
  ingestEndpoint,
  isBlogOrigin,
  isHttpUrl,
  normalizeApiBase,
  originPattern,
  readErrorMessage,
} from '../lib.js'

test('normalizeApiBase 补上 /api 并去掉末尾斜杠', () => {
  assert.equal(normalizeApiBase('https://blog.example.com/'), 'https://blog.example.com/api')
  assert.equal(normalizeApiBase('https://blog.example.com/api/'), 'https://blog.example.com/api')
  assert.equal(normalizeApiBase(''), '')
})

test('isHttpUrl 只接受 http 与 https', () => {
  assert.equal(isHttpUrl('https://example.com/a'), true)
  assert.equal(isHttpUrl('http://127.0.0.1:18081'), true)
  assert.equal(isHttpUrl('javascript:alert(1)'), false)
  assert.equal(isHttpUrl('not a url'), false)
})

test('接口地址与来源模式', () => {
  assert.equal(ingestEndpoint('https://blog.example.com'), 'https://blog.example.com/api/admin/ingest')
  assert.equal(categoriesEndpoint('http://127.0.0.1:18081/api'), 'http://127.0.0.1:18081/api/categories')
  assert.equal(createCategoryEndpoint('https://09494.cn'), 'https://09494.cn/api/admin/categories')
  assert.equal(originPattern('https://blog.example.com/'), 'https://blog.example.com/*')
})

test('readErrorMessage 读取统一错误结构', () => {
  assert.equal(readErrorMessage({ error: { message: '管理令牌无效。' } }, '失败'), '管理令牌无效。')
  assert.equal(readErrorMessage({}, '失败'), '失败')
})

test('candidateApiBases 优先当前站点，再回落到线上和本地', () => {
  assert.deepEqual(candidateApiBases('https://09494.cn/admin/login'), [
    'https://09494.cn',
    'http://127.0.0.1:5173',
    'http://localhost:5173',
    'http://127.0.0.1:18081',
    'http://localhost:18081',
  ])
  assert.equal(candidateApiBases('https://example.com/a')[0], 'https://example.com')
  assert.equal(isBlogOrigin('https://09494.cn/admin/articles', 'https://09494.cn'), true)
  assert.equal(isBlogOrigin('https://example.com/', 'https://09494.cn'), false)
})
