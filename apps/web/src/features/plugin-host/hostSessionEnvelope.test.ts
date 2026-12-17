import { describe, expect, test } from 'bun:test'
import {
  applySessionEnvelopeState,
  sessionEnvelopeState,
  type HostSessionHooks,
} from './hostSessionEnvelope'

function envelope(type: string, data: Record<string, unknown>, sessionId = '') {
  return { protocolVersion: 4, type, sessionId, data }
}

describe('sessionEnvelopeState', () => {
  test('session.snapshot 投影出 sessionId / env / aiTitle', () => {
    const state = sessionEnvelopeState(
      envelope('session.snapshot', {
        env: { WS_GIT_REPO: 'auto_a', WS_GIT_BRANCH: 'dev8525' },
        aiTitle: '修会话字段回显',
      }, 'sid-1'),
    )
    expect(state).toEqual({
      sessionId: 'sid-1',
      env: { WS_GIT_REPO: 'auto_a', WS_GIT_BRANCH: 'dev8525' },
      aiTitle: '修会话字段回显',
    })
  })

  test('信封无 sessionId 时回落 payload.sessionId', () => {
    const state = sessionEnvelopeState(
      envelope('session.ready', { sessionId: 'sid-2', env: { LLM_MODEL: 'gpt-5' } }),
    )
    expect(state?.sessionId).toBe('sid-2')
  })

  test('env 值统一转字符串，空串保留（清值语义）', () => {
    const state = sessionEnvelopeState(
      envelope('session.snapshot', { env: { LLM_MODEL: '', LLM_BASE_URL: null } }, 'sid-3'),
    )
    expect(state?.env).toEqual({ LLM_MODEL: '', LLM_BASE_URL: '' })
  })

  test('没带 env 时 env 为 null，不拿空对象冒充已声明', () => {
    const state = sessionEnvelopeState(envelope('session.snapshot', {}, 'sid-4'))
    expect(state?.env).toBeNull()
  })

  test('session.ready 不带标题，标题只在 session.snapshot 上取', () => {
    const state = sessionEnvelopeState(
      envelope('session.ready', { title: '不该取这里' }, 'sid-5'),
    )
    expect(state?.aiTitle).toBe('')
  })

  test('非会话信封与非法输入返回 null', () => {
    expect(sessionEnvelopeState(envelope('item.delta', {}, 'sid-6'))).toBeNull()
    expect(sessionEnvelopeState(envelope('session.snapshot', {}, ''))).toBeNull()
    expect(sessionEnvelopeState(null)).toBeNull()
    expect(sessionEnvelopeState('session.snapshot')).toBeNull()
  })
})

function recordingHooks() {
  const calls: Array<[string, string, unknown]> = []
  const hooks: HostSessionHooks = {
    attachEnv: (payload) => calls.push(['attachEnv', payload.sessionId, payload.env]),
    setTitle: (sessionId, title) => calls.push(['setTitle', sessionId, title]),
    notifyListChanged: () => calls.push(['notifyListChanged', '', '']),
  }
  return { calls, hooks }
}

describe('applySessionEnvelopeState', () => {
  test('session.snapshot 落 env 与标题，并在首次见到会话时刷新左栏', () => {
    const { calls, hooks } = recordingHooks()
    const seen = new Set<string>()
    applySessionEnvelopeState(
      envelope('session.snapshot', { env: { WS_GIT_BRANCH: 'dev8525' }, aiTitle: '标题' }, 'sid-a'),
      hooks,
      seen,
    )
    expect(calls).toEqual([
      ['notifyListChanged', '', ''],
      ['attachEnv', 'sid-a', { WS_GIT_BRANCH: 'dev8525' }],
      ['setTitle', 'sid-a', '标题'],
    ])
  })

  test('同一会话重复附着不再重复刷新左栏', () => {
    const { calls, hooks } = recordingHooks()
    const seen = new Set<string>(['sid-b'])
    applySessionEnvelopeState(
      envelope('session.snapshot', { env: { LLM_MODEL: 'gpt-5' } }, 'sid-b'),
      hooks,
      seen,
    )
    expect(calls).toEqual([['attachEnv', 'sid-b', { LLM_MODEL: 'gpt-5' }]])
  })

  test('session.ready 同样回填 env，但不取标题', () => {
    const { calls, hooks } = recordingHooks()
    const seen = new Set<string>()
    applySessionEnvelopeState(
      envelope('session.ready', { env: { WS_GIT_REPO: 'auto_a' }, title: 'x' }, 'sid-c'),
      hooks,
      seen,
    )
    expect(calls).toEqual([
      ['notifyListChanged', '', ''],
      ['attachEnv', 'sid-c', { WS_GIT_REPO: 'auto_a' }],
    ])
  })

  test('非会话信封是空操作', () => {
    const { calls, hooks } = recordingHooks()
    applySessionEnvelopeState(envelope('turn.terminal', {}, 'sid-d'), hooks, new Set<string>())
    expect(calls).toEqual([])
  })
})
