import { describe, expect, test } from 'bun:test'
import { HostClient, HostError } from '@auto-ai/plugin-sdk/client'
import { METHOD_CAPABILITY, PROTOCOL_VERSION, type HostEvent, type RpcResponse } from '@auto-ai/plugin-sdk/protocol'
import { HOST_HANDLERS } from './hostHandlers'
import { serveHostRequest, type HostHandlers, type HostSession } from './hostRpc'
import type { PluginStreamRelay } from './pluginBridge'

type Pushed = { event: HostEvent; data: unknown }

function harness(grants: string[], overrides: Partial<HostHandlers> = {}) {
  const toasts: string[] = []
  const pushed: Pushed[] = []
  let toClient: ((msg: unknown) => void) | null = null
  const session: HostSession = {
    plugin: 'demo',
    view: 'main',
    tabKey: 't1',
    grants: () => grants,
    sessionId: () => 's1',
    sessionEnv: () => ({ CWD: 'repo' }),
    context: () => ({ plugin: 'demo', view: 'main', sessionId: 's1', tabKey: 't1', env: { CWD: 'repo' }, visible: true }),
    relay: {} as PluginStreamRelay,
    toast: (m) => toasts.push(m),
    resize: () => {},
    patchEnv: async () => {},
    push: (event, data) => {
      pushed.push({ event, data })
      toClient?.({ v: PROTOCOL_VERSION, event, data })
    },
  }
  const handlers = { ...HOST_HANDLERS, ...overrides } as HostHandlers
  const client = new HostClient({
    send: (msg) => {
      queueMicrotask(() => serveHostRequest(msg, session, (res: RpcResponse) => toClient?.(res), handlers))
    },
    listen: (fn) => {
      toClient = fn
      return () => {
        toClient = null
      }
    },
  })
  return { client, session, toasts, pushed }
}

describe('host RPC', () => {
  test('每个协议方法都有 handler', () => {
    expect(Object.keys(HOST_HANDLERS).sort()).toEqual(Object.keys(METHOD_CAPABILITY).sort())
  })

  test('hello 返回上下文与按 grants 过滤的方法', async () => {
    const { client } = harness(['workspace.read'])
    const hello = await client.ready()
    expect(hello.v).toBe(PROTOCOL_VERSION)
    expect(hello.context.sessionId).toBe('s1')
    expect(client.can('workspace.list')).toBe(true)
    expect(client.can('workspace.write')).toBe(false)
    expect(client.can('pty.open')).toBe(false)
    expect(client.can('ui.toast')).toBe(true)
    expect(client.can('terminals.list')).toBe(true)
    expect(client.context()?.env.CWD).toBe('repo')
  })

  test('terminals.list 无需额外授权', async () => {
    const { client } = harness([], {
      'terminals.list': async () => ({
        current: 'rt-1',
        seeding: false,
        terminals: [
          {
            id: 'rt-1',
            label: '本机',
            displayName: '本机',
            os: 'macos',
            kind: 'runtime',
            hostname: '',
            provisionedBy: 'user',
            online: true,
            workspaceOk: true,
            capabilities: ['cdp'],
            lastSeen: '',
          },
        ],
      }),
    })
    await client.ready()
    expect(client.can('terminals.list')).toBe(true)
    const res = await client.call('terminals.list', {})
    expect(res.current).toBe('rt-1')
    expect(res.terminals[0].id).toBe('rt-1')
  })

  test('未授权方法被拒绝且不执行 handler', async () => {
    let ran = false
    const { client } = harness([], {
      'workspace.write': async () => {
        ran = true
        return { path: 'x' }
      },
    })
    const err = await client.call('workspace.write', { path: 'x', content: '' }).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(HostError)
    expect((err as HostError).code).toBe('forbidden')
    expect(ran).toBe(false)
  })

  test('授权后执行 handler 并回传结果', async () => {
    const { client } = harness(['workspace.read'], {
      'workspace.read': async (p) => ({ content: 'hi:' + p.path, encoding: 'utf8' }),
    })
    expect(await client.call('workspace.read', { path: 'a.txt' })).toEqual({ content: 'hi:a.txt', encoding: 'utf8' })
  })

  test('未知方法回 unknown_method', async () => {
    const replies: RpcResponse[] = []
    const { session } = harness([])
    serveHostRequest({ v: PROTOCOL_VERSION, id: 'x1', method: 'nope.nope', params: {} }, session, (r) => replies.push(r), HOST_HANDLERS)
    expect(replies).toEqual([{ v: PROTOCOL_VERSION, id: 'x1', error: { message: '未知宿主方法：nope.nope', code: 'unknown_method' } }])
  })

  test('非 v3 消息不处理', () => {
    const { session } = harness([])
    expect(serveHostRequest({ type: 'ready' }, session, () => {}, HOST_HANDLERS)).toBe(false)
    expect(serveHostRequest({ v: 2, method: 'host.hello' }, session, () => {}, HOST_HANDLERS)).toBe(false)
  })

  test('通知不回包，handler 异常转成错误响应', async () => {
    const replies: RpcResponse[] = []
    const h = harness([])
    serveHostRequest({ v: PROTOCOL_VERSION, method: 'ui.toast', params: { message: 'yo' } }, h.session, (r) => replies.push(r), HOST_HANDLERS)
    serveHostRequest({ v: PROTOCOL_VERSION, id: 'b', method: 'ui.toast', params: {} }, h.session, (r) => replies.push(r), HOST_HANDLERS)
    await new Promise((r) => setTimeout(r, 0))
    expect(h.toasts).toEqual(['yo'])
    expect(replies).toEqual([{ v: PROTOCOL_VERSION, id: 'b', error: { message: 'message 必填', code: 'bad_params' } }])
  })

  test('env.changed 推送合并进上下文', async () => {
    const { client, session } = harness([])
    await client.ready()
    const seen: string[] = []
    client.onContext((ctx) => seen.push(ctx.env.REMOTE_HOST || ''))
    session.push('env.changed', { env: { REMOTE_HOST: 'h1' } })
    session.push('env.changed', { env: { REMOTE_HOST: '' } })
    expect(seen).toEqual(['', 'h1', ''])
    expect('REMOTE_HOST' in (client.context()?.env || {})).toBe(false)
  })

  test('context 推送更新 visible', async () => {
    const { client, session } = harness([])
    await client.ready()
    const seen: boolean[] = []
    client.onContext((ctx) => seen.push(ctx.visible))
    const base = session.context()
    session.push('context', { ...base, visible: false })
    session.push('context', { ...base, visible: true })
    expect(seen).toEqual([true, false, true])
    expect(client.context()?.visible).toBe(true)
  })

  test('session.blob.put 由宿主 multipart 代传到网关', async () => {
    const g = globalThis as { window?: unknown; XMLHttpRequest?: typeof XMLHttpRequest }
    const realWindow = g.window
    const RealXHR = g.XMLHttpRequest
    try {
      g.window = { __AUTOAI_API_ORIGIN__: 'https://host.test' }
      let opened = ''
      let sent: FormData | null = null
      class FakeXHR {
        upload = { onprogress: null as ((ev: { lengthComputable: boolean; loaded: number; total: number }) => void) | null }
        status = 201
        responseText = JSON.stringify({ ok: true, data: { id: 'ab'.repeat(16), bytes: 2, name: 'a.txt' } })
        withCredentials = false
        onload: (() => void) | null = null
        onerror: (() => void) | null = null
        open(_m: string, url: string) {
          opened = url
        }
        send(body: FormData) {
          sent = body
          this.upload.onprogress?.({ lengthComputable: true, loaded: 2, total: 2 })
          this.onload?.()
        }
      }
      g.XMLHttpRequest = FakeXHR as unknown as typeof XMLHttpRequest
      const { client, pushed } = harness([])
      const out = await client.call('session.blob.put', { file: new Blob(['hi']), name: 'a.txt' })
      expect(out).toEqual({ id: 'ab'.repeat(16), bytes: 2, name: 'a.txt' })
      expect(opened).toContain('/api/session/blobs?sessionId=s1')
      expect(sent).toBeInstanceOf(FormData)
      expect(pushed.some((row) => row.event === 'session.blob.progress')).toBe(true)
    } finally {
      g.window = realWindow
      g.XMLHttpRequest = RealXHR
    }
  })

  test('session.blob.put 先看 File.size 再传', async () => {
    let sent = false
    const g = globalThis as { XMLHttpRequest?: typeof XMLHttpRequest }
    const RealXHR = g.XMLHttpRequest
    class FailXHR {
      upload = { onprogress: null }
      open() {}
      send() {
        sent = true
      }
    }
    try {
      g.XMLHttpRequest = FailXHR as unknown as typeof XMLHttpRequest
      const { client } = harness([])
      const file = new Blob(['x'])
      Object.defineProperty(file, 'size', { value: 512 * 1024 * 1024 + 1 })
      const err = await client.call('session.blob.put', { file, name: 'big.bin' }).catch((e: unknown) => e)
      expect(err).toBeInstanceOf(HostError)
      expect((err as HostError).message).toBe('文件超过 512MB')
      expect(sent).toBe(false)
    } finally {
      g.XMLHttpRequest = RealXHR
    }
  })

  test('call 推送分发给订阅者', async () => {
    const { client, session } = harness([])
    await client.ready()
    const ids: string[] = []
    client.on('call', (ev) => ids.push(ev.callId))
    session.push('call', { callId: 'c1', plugin: 'demo', action: 'a', view: 'main', phase: 'start' })
    expect(ids).toEqual(['c1'])
  })
})
