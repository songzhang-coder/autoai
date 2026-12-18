import { afterEach, describe, expect, it } from 'bun:test'
import {
  createLLMProvider,
  deleteLLMProvider,
  getLLMStatus,
  listLLMProviders,
  testLLMProvider,
  updateLLMProvider,
} from './api'
import { providerKeyLabel, providerMeta, statusView, validateProviderForm, emptyProviderForm, isModelSettingsPath } from './modelSettings'

const realFetch = globalThis.fetch
const g = globalThis as { window?: unknown }
const realWindow = g.window

afterEach(() => {
  globalThis.fetch = realFetch
  g.window = realWindow
})

function mockFetch(payload: unknown, status = 200) {
  const calls: { url: string; init?: RequestInit }[] = []
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    calls.push({ url: String(input), init })
    return new Response(JSON.stringify(payload), { status, headers: { 'content-type': 'application/json' } })
  }) as typeof fetch
  return calls
}

describe('llm config api client', () => {
  it('loads providers and status', async () => {
    g.window = { __AUTOAI_API_ORIGIN__: 'https://host.test' }
    let calls = mockFetch({
      ok: true,
      data: [{ id: 'p1', name: 'OpenAI', protocol: 'openai', model: 'm', baseUrl: 'https://api.test/v1', isDefault: true, hasApiKey: true, hasAuthToken: false }],
      total: 1,
    })
    const providers = await listLLMProviders()
    expect(providers).toHaveLength(1)
    expect(providers[0]?.id).toBe('p1')
    expect(calls[0]?.url).toBe('https://host.test/api/llm/providers')

    calls = mockFetch({
      ok: true,
      data: { configured: true, source: 'db', count: 1, provider: providers[0] },
    })
    const status = await getLLMStatus()
    expect(status.source).toBe('db')
    expect(status.configured).toBe(true)
    expect(calls[0]?.url).toBe('https://host.test/api/llm/status')
  })

  it('sends create/update/delete and test requests', async () => {
    g.window = { __AUTOAI_API_ORIGIN__: 'https://host.test' }
    let calls = mockFetch({ ok: true, data: { id: 'new', name: 'n' } }, 201)
    await createLLMProvider({ name: 'n', protocol: 'openai', baseUrl: 'https://api.test/v1', model: 'm', apiKey: 'secret' })
    expect(calls[0]?.url).toBe('https://host.test/api/llm/providers')
    expect(calls[0]?.init?.method).toBe('POST')
    expect(String(calls[0]?.init?.body)).toContain('"apiKey":"secret"')

    calls = mockFetch({ ok: true, data: { id: 'new' } })
    await updateLLMProvider('new', { name: 'n', protocol: 'openai', baseUrl: '', model: 'm' })
    expect(calls[0]?.url).toBe('https://host.test/api/llm/providers/new')
    expect(calls[0]?.init?.method).toBe('PUT')

    calls = mockFetch({ ok: true, data: { ok: false, status: 0, latencyMs: 3, message: 'connection refused' } })
    const probe = await testLLMProvider('new')
    expect(probe.ok).toBe(false)
    expect(probe.latencyMs).toBe(3)

    calls = mockFetch({ ok: true })
    await deleteLLMProvider('new')
    expect(calls[0]?.init?.method).toBe('DELETE')
  })
})

describe('model settings helpers', () => {
  it('validates required fields and base URLs', () => {
    const form = emptyProviderForm()
    expect(validateProviderForm(form)).toContain('名称')
    form.name = 'OpenAI'
    form.model = 'm'
    expect(validateProviderForm(form)).toContain('Base URL')
    form.protocol = 'cursor'
    expect(validateProviderForm(form)).toBe('')
    form.protocol = 'openai'
    form.baseUrl = 'not a url'
    expect(validateProviderForm(form)).toContain('Base URL')
    form.baseUrl = 'https://api.test/v1'
    expect(validateProviderForm(form)).toBe('')
  })

  it('renders source-dependent status text without any key', () => {
    const provider = { id: 'p', name: 'OpenAI', protocol: 'openai', baseUrl: 'https://api.test/v1', model: 'm', isDefault: true, hasApiKey: true, hasAuthToken: false }
    expect(statusView({ configured: true, source: 'db', provider, count: 1 }).title).toContain('OpenAI')
    expect(statusView({ configured: true, source: 'env', provider, count: 0 }).detail).toContain('无需重启')
    expect(statusView({ configured: false, source: 'none', count: 0 }).title).toContain('尚未配置')
    expect(providerKeyLabel(provider)).toBe('API Key 已保存 · Auth Token 未设置')
    expect(providerMeta(provider)).toContain('https://api.test/v1')
    expect(JSON.stringify(statusView({ configured: true, source: 'db', provider, count: 1 }))).not.toContain('secret')
    expect(isModelSettingsPath('/settings/models')).toBe(true)
    expect(isModelSettingsPath('/settings/models/')).toBe(true)
    expect(isModelSettingsPath('/')).toBe(false)
  })
})
