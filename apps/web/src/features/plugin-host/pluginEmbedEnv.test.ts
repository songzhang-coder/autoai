import { describe, expect, test } from 'bun:test'
import type { HostContext } from '@auto-ai/plugin-sdk/protocol'
import { contextSync, envChangedPatch } from './pluginEmbedEnv'

describe('envChangedPatch', () => {
  test('新增、改写、清空', () => {
    expect(
      envChangedPatch({ REMOTE_HOST: 'a', CWD: 'w' }, { REMOTE_HOST: 'b', CWD: 'w' }),
    ).toEqual({ REMOTE_HOST: 'b' })
    expect(envChangedPatch({ REMOTE_HOST: 'a' }, {})).toEqual({ REMOTE_HOST: '' })
    expect(envChangedPatch({}, { REMOTE_HOST: 'a' })).toEqual({ REMOTE_HOST: 'a' })
    expect(envChangedPatch({ REMOTE_HOST: 'a' }, { REMOTE_HOST: 'a' })).toEqual({})
  })
})

function ctx(patch: Partial<HostContext>): HostContext {
  return {
    plugin: 'files',
    view: 'editor',
    sessionId: 's1',
    tabKey: 't1',
    env: {},
    visible: true,
    ...patch,
  }
}

describe('contextSync', () => {
  test('切会话推整份 context，带上新会话的 env', () => {
    const frozen = ctx({ env: { CWD: '/a' } })
    const next = ctx({ sessionId: 's2', env: { CWD: '/b' } })
    const { context, pushes } = contextSync(frozen, next)
    expect(pushes).toEqual([{ event: 'context', data: next }])
    expect(context).toEqual(next)
  })

  test('同会话 env 变更只推增量', () => {
    const frozen = ctx({ env: { CWD: '/a', REMOTE_HOST: '' } })
    const next = ctx({ env: { CWD: '/a', REMOTE_HOST: 'h1' } })
    const { context, pushes } = contextSync(frozen, next)
    expect(pushes).toEqual([{ event: 'env.changed', data: { env: { REMOTE_HOST: 'h1' } } }])
    expect(context.env).toEqual({ CWD: '/a', REMOTE_HOST: 'h1' })
    expect(context.sessionId).toBe('s1')
  })

  test('页签激活态变更推 context，与 env 增量分开', () => {
    const frozen = ctx({ env: { CWD: '/a' } })
    const next = ctx({ env: { CWD: '/b' }, visible: false })
    const { pushes } = contextSync(frozen, next)
    expect(pushes).toEqual([
      { event: 'env.changed', data: { env: { CWD: '/b' } } },
      { event: 'context', data: ctx({ env: { CWD: '/b' }, visible: false }) },
    ])
  })

  test('上下文没变不下推', () => {
    const frozen = ctx({ env: { CWD: '/a' } })
    expect(contextSync(frozen, ctx({ env: { CWD: '/a' } })).pushes).toEqual([])
  })
})
