import { describe, expect, it } from 'bun:test'
import type { LLMProvider } from './api'
import { defaultProviderHint, providerDeleteView } from './modelSettings'

function provider(overrides: Partial<LLMProvider> = {}): LLMProvider {
  return {
    id: 'p1',
    name: '主模型',
    protocol: 'openai',
    baseUrl: 'https://api.openai.com/v1',
    model: 'gpt-4o-mini',
    hasApiKey: true,
    hasAuthToken: false,
    isDefault: false,
    createdAt: '2026-12-19T00:00:00Z',
    updatedAt: '2026-12-19T00:00:00Z',
    ...overrides,
  }
}

describe('providerDeleteView', () => {
  it('blocks deleting the default provider while others exist and tells how to proceed', () => {
    const view = providerDeleteView(provider({ isDefault: true }), 2)
    expect(view.blocked).toBe(true)
    expect(view.title).toContain('不能直接删除')
    // 可操作文案：先设为默认，而不是裸 400
    expect(view.message).toContain('设为默认')
    expect(view.message).toContain('主模型')
  })

  it('allows deleting the only default provider but warns that no default remains', () => {
    const view = providerDeleteView(provider({ isDefault: true }), 1)
    expect(view.blocked).toBe(false)
    expect(view.title).toBe('删除唯一默认模型')
    expect(view.message).toContain('没有默认模型')
    expect(view.message).toContain('LLM_*')
  })

  it('keeps the plain confirmation for non-default providers', () => {
    const view = providerDeleteView(provider(), 3)
    expect(view.blocked).toBe(false)
    expect(view.title).toBe('删除模型服务商')
    expect(view.message).toContain('不可撤销')
  })

  it('falls back to the model name when the provider has no display name', () => {
    const view = providerDeleteView(provider({ name: '', model: 'qwen-plus' }), 1)
    expect(view.message).toContain('qwen-plus')
  })
})

describe('defaultProviderHint', () => {
  it('is empty for non-default providers', () => {
    expect(defaultProviderHint(provider(), 2)).toBe('')
  })

  it('points at switching the default first when several providers exist', () => {
    const hint = defaultProviderHint(provider({ isDefault: true }), 2)
    expect(hint).toContain('当前默认')
    expect(hint).toContain('设为默认')
  })

  it('warns about ending up with no default for the only provider', () => {
    const hint = defaultProviderHint(provider({ isDefault: true }), 1)
    expect(hint).toContain('唯一')
    expect(hint).toContain('没有默认模型')
  })
})
