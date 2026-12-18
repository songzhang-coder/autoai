import { describe, expect, it } from 'bun:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { OnboardingCard } from './OnboardingCard'

describe('first-run onboarding entry', () => {
  it('renders the three steps and direct actions', () => {
    const html = renderToStaticMarkup(
      createElement(OnboardingCard, {
        onOpenModelSettings: () => undefined,
        onCreateAssistant: () => undefined,
        onDismiss: () => undefined,
      }),
    )
    expect(html).toContain('三步开始使用 autobot')
    expect(html).toContain('配置模型')
    expect(html).toContain('添加工作环境并新建助手')
    expect(html).toContain('发第一条消息')
    expect(html).toContain('新建助手')
    expect(html).toContain('关闭首次使用引导')
  })
})
