import { afterEach, describe, expect, test } from 'bun:test'
import { allowedPluginApiPath, PluginStreamRelay, wsUrlForApi } from './pluginBridge'

describe('wsUrlForApi', () => {
  const prev = globalThis.window

  afterEach(() => {
    Object.defineProperty(globalThis, 'window', { value: prev, configurable: true })
  })

  function withApiOrigin(origin: string, run: () => void) {
    Object.defineProperty(globalThis, 'window', {
      value: { __AUTOAI_API_ORIGIN__: origin, location: { origin: 'https://app.example.com', search: '' } },
      configurable: true,
    })
    run()
  }

  test('非 http(s) 注入源落到 ws://localhost', () => {
    withApiOrigin('customproxy://localhost', () => {
      expect(wsUrlForApi('/ws/rc?deviceId=docker')).toBe('ws://localhost/ws/rc?deviceId=docker')
    })
  })

  test('http 注入源写成 ws', () => {
    withApiOrigin('http://api.example.com', () => {
      expect(wsUrlForApi('/ws/rc?deviceId=docker')).toBe('ws://api.example.com/ws/rc?deviceId=docker')
    })
  })

  test('https 源写成 wss', () => {
    withApiOrigin('https://autoai.example.com', () => {
      expect(wsUrlForApi('/ws/rc?deviceId=docker')).toBe('wss://autoai.example.com/ws/rc?deviceId=docker')
    })
  })
})

describe('allowedPluginApiPath', () => {
  test('放行插件中心白名单接口', () => {
    expect(allowedPluginApiPath('GET', '/api/plugins/installed')).toBe('/api/plugins/installed')
    expect(allowedPluginApiPath('GET', '/api/plugins/store?query=a&page=2')).toBe('/api/plugins/store?query=a&page=2')
    expect(allowedPluginApiPath('PUT', '/api/user/env/llm')).toBe('/api/user/env/llm')
    expect(allowedPluginApiPath('GET', '/api/plugins/x/icon')).toBe('/api/plugins/x/icon')
    expect(allowedPluginApiPath('POST', '/api/plugins/x/install')).toBe('/api/plugins/x/install')
    expect(allowedPluginApiPath('POST', '/api/plugins/x/update')).toBe('/api/plugins/x/update')
    expect(allowedPluginApiPath('DELETE', '/api/plugins/x')).toBe('/api/plugins/x')
    expect(allowedPluginApiPath('GET', '/api/bots')).toBe('/api/bots')
    expect(allowedPluginApiPath('GET', '/api/runtime/rc/ice')).toBe('/api/runtime/rc/ice')
  })

  test('拒绝白名单外接口、方法与路径穿越', () => {
    for (const [method, path] of [
      ['GET', '/api/sessions'],
      ['GET', '/api/bots/x'],
      ['POST', '/api/bots'],
      ['PATCH', '/api/bots/x'],
      ['DELETE', '/api/bots/x'],
      ['DELETE', '/api/plugins/installed'],
      ['GET', '/api/plugins/x/../../sessions'],
      ['POST', '/api/plugins/../runtime/pty/git'],
      ['GET', '//evil.example/api/plugins/installed'],
      ['GET', 'https://evil.example/api/plugins/installed'],
      ['GET', '/api/plugins/x/file'],
      ['PUT', '/api/user/env/a/b'],
      ['DELETE', '/api/plugins/contributions'],
      ['DELETE', '/api/plugins/store'],
      ['DELETE', '/api/plugins/x/icon'],
      ['GET', '/api/plugins/x/install'],
      ['POST', '/api/plugins/x/remove'],
      ['POST', '/api/plugins/git'],
    ]) {
      expect(allowedPluginApiPath(method, path)).toBeNull()
    }
  })
})

describe('PluginStreamRelay.dispose', () => {
  const realFetch = globalThis.fetch
  afterEach(() => { globalThis.fetch = realFetch })

  test('删除本页创建的 PTY，且只删一次', () => {
    const calls: { url: string; init?: RequestInit }[] = []
    globalThis.fetch = ((url: string, init?: RequestInit) => {
      calls.push({ url, init })
      return Promise.resolve(new Response('{}'))
    }) as typeof fetch
    const relay = new PluginStreamRelay(() => {})
    relay.ownedPtys.add('p-1')
    relay.ownedPtys.add('p/2')
    relay.dispose()
    relay.dispose()
    expect(calls.map((c) => c.url)).toEqual(['/api/runtime/pty/p-1', '/api/runtime/pty/p%2F2'])
    expect(calls.every((c) => c.init?.method === 'DELETE' && c.init?.keepalive === true)).toBe(true)
  })
})
