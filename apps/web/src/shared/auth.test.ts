import { afterEach, describe, expect, it } from 'bun:test'
import { fetchAuthMeInfo, hydrateAuthUser } from './auth'
import { clearCurrentAuthUser, getCurrentAuthUserOrNull, getLocalLoginEnabled } from './authRuntime'

const realFetch = globalThis.fetch
const g = globalThis as { window?: unknown }
const realWindow = g.window

afterEach(() => {
  globalThis.fetch = realFetch
  g.window = realWindow
  clearCurrentAuthUser()
})

function mockMe(payload: unknown, status = 200) {
  const calls: string[] = []
  globalThis.fetch = (async (input: RequestInfo | URL) => {
    calls.push(String(input))
    return new Response(JSON.stringify(payload), { status, headers: { 'content-type': 'application/json' } })
  }) as typeof fetch
  return calls
}

describe('auth me localLogin flag', () => {
  it('parses localLogin and hydrates the runtime flag', async () => {
    g.window = { __AUTOAI_API_ORIGIN__: 'https://host.test' }
    const calls = mockMe({ ok: true, data: { user: { id: 'local', name: 'local' }, localLogin: true } })
    const info = await fetchAuthMeInfo()
    expect(calls[0]).toBe('https://host.test/api/auth/me')
    expect(info.localLogin).toBe(true)
    expect(info.user?.id).toBe('local')

    const user = await hydrateAuthUser()
    expect(user?.id).toBe('local')
    expect(getCurrentAuthUserOrNull()?.id).toBe('local')
    expect(getLocalLoginEnabled()).toBe(true)
  })

  it('treats 401 as signed out and keeps the flag off', async () => {
    g.window = { __AUTOAI_API_ORIGIN__: 'https://host.test' }
    mockMe({}, 401)
    const info = await fetchAuthMeInfo()
    expect(info.user).toBeNull()
    expect(info.localLogin).toBe(false)
    expect(await hydrateAuthUser()).toBeNull()
    expect(getLocalLoginEnabled()).toBe(false)
  })
})
