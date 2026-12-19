import { describe, expect, it } from 'bun:test'
import { humanizeSessionError } from './sessionErrorText'

describe('humanizeSessionError', () => {
  it('maps turn.terminal reason codes to actionable Chinese copy', () => {
    expect(humanizeSessionError('model_error')).toBe(
      '模型调用失败，请检查模型服务商配置与网络连通性后重试',
    )
    expect(humanizeSessionError('empty_output')).toBe('模型没有返回内容，请重试或换一个模型')
    expect(humanizeSessionError('prompt_too_long')).toBe(
      '上下文过长，请压缩会话或缩短输入后再试',
    )
    expect(humanizeSessionError('rate_limited')).toBe('模型请求过于频繁，请稍后再试')
  })

  it('keeps a plain resultText untouched', () => {
    const result =
      'Post "http://127.0.0.1:9/v1/chat/completions": dial tcp 127.0.0.1:9: connect: connection refused'
    expect(humanizeSessionError(result)).toBe(result)
  })

  it('only humanizes the first line when firstLineOnly is set', () => {
    expect(humanizeSessionError('model_error\nsecond line', true)).toBe(
      '模型调用失败，请检查模型服务商配置与网络连通性后重试',
    )
    expect(humanizeSessionError('model_error\nsecond line')).toBe(
      '模型调用失败，请检查模型服务商配置与网络连通性后重试\nsecond line',
    )
  })
})
