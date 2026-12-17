import { describe, expect, it } from 'bun:test'
import { sanitizeSessionTitleText, sessionListTitle } from './sessionListApi'

describe('sessionListTitle', () => {
  it('prefers user title, then ai title, then firstPrompt', () => {
    expect(
      sessionListTitle({
        customTitle: '用户改名标题',
        aiTitle: 'AI 标题',
        firstPrompt: '原文',
      }),
    ).toBe('用户改名标题')
    expect(
      sessionListTitle({ aiTitle: 'AI 标题', firstPrompt: '原文' }),
    ).toBe('AI 标题')
    expect(sessionListTitle({ firstPrompt: '把左侧会话标题修好' })).toBe('把左侧会话标题修好')
  })

  it('falls back to 新会话 when nothing is available', () => {
    expect(sessionListTitle({})).toBe('新会话')
  })

  it('ignores AI titles that leaked the prompt placeholder', () => {
    expect(
      sessionListTitle({
        aiTitle: '<标题>」 这是标题',
        firstPrompt: '1. **分析请求：** 为什么左侧 session 标题展示的不对',
      }),
    ).toBe('为什么左侧 session 标题展示的不对')
  })

  it('keeps user-set titles untouched', () => {
    expect(sessionListTitle({ customTitle: '<我的标题>', aiTitle: 'AI 标题' })).toBe('<我的标题>')
  })
})

describe('sanitizeSessionTitleText', () => {
  it('cleans numbered markdown prompt drafts into a short label', () => {
    expect(
      sanitizeSessionTitleText('1. **分析请求：** ** **输入**：为什么左侧 session 标题展示的不对'),
    ).toBe('为什么左侧 session 标题展示的不对')
  })

  it('strips markdown emphasis and trailing punctuation', () => {
    expect(sanitizeSessionTitleText('**会话标题**。')).toBe('会话标题')
  })

  it('unwraps channel messages and skips injected context', () => {
    expect(sanitizeSessionTitleText('<channel channel_type="im">标题不对</channel>')).toBe('标题不对')
    expect(sanitizeSessionTitleText('<system-reminder>context</system-reminder>')).toBe('')
  })

  it('truncates over-long text', () => {
    const long = '为什么左侧会话标题展示的不对需要重新生成标题'
    expect(Array.from(sanitizeSessionTitleText(long, 10)).length).toBe(10)
  })
})
