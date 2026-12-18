import { httpOriginForApi, parseApiList, parseApiResponse } from '@/shared/api'

export type LLMProvider = {
  id: string
  name: string
  protocol: string
  baseUrl: string
  model: string
  isDefault: boolean
  hasApiKey: boolean
  hasAuthToken: boolean
  createdAt?: string
  updatedAt?: string
}

export type LLMEncryptionStatus = {
  enabled: boolean
  keyVersion: number | null
  plaintextCompatible: boolean
}

export type LLMStatus = {
  configured: boolean
  source: 'db' | 'env' | 'none'
  provider?: LLMProvider
  count: number
  encryption?: LLMEncryptionStatus
}

export type ProbeResult = {
  ok: boolean
  status: number
  latencyMs: number
  message: string
}

export type ProviderPayload = {
  name: string
  protocol: string
  baseUrl: string
  model: string
  apiKey?: string
  authToken?: string
  clearApiKey?: boolean
  clearAuthToken?: boolean
}

async function request<T>(path: string, init?: { method?: string; body?: unknown }): Promise<T> {
  const opts: RequestInit = {
    method: init?.method || 'GET',
    credentials: 'include',
    cache: 'no-store',
  }
  if (init?.body !== undefined) {
    opts.headers = { 'Content-Type': 'application/json' }
    opts.body = JSON.stringify(init.body)
  }
  const res = await fetch(new URL(path, httpOriginForApi() + '/'), opts)
  return parseApiResponse<T>(res)
}

async function fetchProviders(): Promise<LLMProvider[]> {
  const res = await fetch(new URL('/api/llm/providers', httpOriginForApi() + '/'), {
    credentials: 'include',
    cache: 'no-store',
  })
  const { items } = await parseApiList<LLMProvider>(res)
  return items
}

export async function getLLMStatus(): Promise<LLMStatus> {
  return request<LLMStatus>('/api/llm/status')
}

export async function listLLMProviders(): Promise<LLMProvider[]> {
  return fetchProviders()
}

export async function createLLMProvider(payload: ProviderPayload): Promise<LLMProvider> {
  return request<LLMProvider>('/api/llm/providers', { method: 'POST', body: payload })
}

export async function updateLLMProvider(id: string, payload: ProviderPayload): Promise<LLMProvider> {
  return request<LLMProvider>(`/api/llm/providers/${encodeURIComponent(id)}`, { method: 'PUT', body: payload })
}

export async function deleteLLMProvider(id: string): Promise<void> {
  await request<unknown>(`/api/llm/providers/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

export async function setDefaultLLMProvider(id: string): Promise<LLMProvider> {
  return request<LLMProvider>(`/api/llm/providers/${encodeURIComponent(id)}/default`, { method: 'POST' })
}

export async function testLLMProvider(id: string): Promise<ProbeResult> {
  return request<ProbeResult>(`/api/llm/providers/${encodeURIComponent(id)}/test`, { method: 'POST' })
}
