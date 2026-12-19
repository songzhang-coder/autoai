import { describe, expect, it } from 'bun:test'
import { modelStatusBannerText } from './modelStatusBannerText'
import type { LLMStatus } from './api'

const base: LLMStatus = { configured: false, source: 'none', count: 0 }

describe('modelStatusBannerText', () => {
  it('stays hidden before status loads or when configured', () => {
    expect(modelStatusBannerText(null)).toBeNull()
    expect(modelStatusBannerText({ ...base, configured: true, source: 'db', count: 1 })).toBeNull()
  })

  it('prompts before the first failed turn when no default model is configured', () => {
    const text = modelStatusBannerText({ ...base, source: 'none' })
    expect(text).toContain('尚未配置默认模型')
    expect(text).toContain('发送会失败')
    expect(text).toContain('模型设置')
    expect(text).toContain('LLM_*')
  })

  it('mentions env source without claiming it is configured', () => {
    const text = modelStatusBannerText({ ...base, source: 'env' })
    expect(text).toContain('尚未配置默认模型')
  })
})
