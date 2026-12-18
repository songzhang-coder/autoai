import { afterEach, describe, expect, test } from 'bun:test'
import { workspaceOps } from './workspaceBridge'

describe('workspaceOps.delete', () => {
  const realFetch = globalThis.fetch
  const g = globalThis as { window?: unknown }
  const realWindow = g.window
  afterEach(() => {
    globalThis.fetch = realFetch
    g.window = realWindow
  })

  async function deleteUrl(recursive?: boolean): Promise<URL> {
    g.window = { __AUTOAI_API_ORIGIN__: 'https://host.test' }
    let url = ''
    globalThis.fetch = ((u: string) => {
      url = u
      return Promise.resolve(new Response('{}'))
    }) as typeof fetch
    const res = await workspaceOps.delete({ path: 'a/b', recursive }, { sessionId: 's1', cwd: 'repo' })
    expect(res).toEqual({ path: 'a/b' })
    return new URL(url)
  }

  test('recursive 透传为 recursive=1', async () => {
    const u = await deleteUrl(true)
    expect(u.searchParams.get('path')).toBe('a/b')
    expect(u.searchParams.get('cwd')).toBe('repo')
    expect(u.searchParams.get('recursive')).toBe('1')
  })

  test('未声明 recursive 时不带该参数', async () => {
    expect((await deleteUrl()).searchParams.has('recursive')).toBe(false)
  })

  test('网关错误信封的 message 作为错误', async () => {
    g.window = { __AUTOAI_API_ORIGIN__: 'https://host.test' }
    globalThis.fetch = (() =>
      Promise.resolve(new Response(JSON.stringify({ error: true, message: '目录非空' }), { status: 409 }))) as unknown as typeof fetch
    await expect(workspaceOps.delete({ path: 'd' }, { sessionId: 's1', cwd: '' })).rejects.toThrow('目录非空')
  })
})

describe('workspaceOps.list', () => {
  const realFetch = globalThis.fetch
  const g = globalThis as { window?: unknown }
  const realWindow = g.window
  afterEach(() => {
    globalThis.fetch = realFetch
    g.window = realWindow
  })

  test('无会话时用 device 列目录', async () => {
    g.window = { __AUTOAI_API_ORIGIN__: 'https://host.test' }
    let url = ''
    globalThis.fetch = ((u: string) => {
      url = u
      return Promise.resolve(new Response(JSON.stringify({ data: { entries: [] } })))
    }) as typeof fetch
    await workspaceOps.list({ path: '.auto/cases', cwd: '.' }, { sessionId: '', cwd: '.', device: 'rt-1' })
    const u = new URL(url)
    expect(u.searchParams.get('sessionId')).toBeNull()
    expect(u.searchParams.get('device')).toBe('rt-1')
    expect(u.searchParams.get('cwd')).toBe('.')
    expect(u.searchParams.get('path')).toBe('.auto/cases')
  })

  test('会话与设备都空时不能列目录', async () => {
    await expect(workspaceOps.list({ path: '.auto/cases' }, { sessionId: '', cwd: '.' })).rejects.toThrow('会话未就绪')
  })
})
