import { afterEach, describe, expect, it } from 'bun:test'
import {
  pluginRequestScopeKey,
  setContributionsBot,
  setContributionsTerminal,
  setPluginRequestScope,
  subscribePluginRequestScope,
} from '@/features/plugins/contributionHost'
import { fetchHelpPluginDocs, helpPluginDocsScopeReady } from './helpApi'

const realFetch = globalThis.fetch
const g = globalThis as { window?: unknown }
const realWindow = g.window

afterEach(() => {
  globalThis.fetch = realFetch
  g.window = realWindow
  setPluginRequestScope('', '')
  setContributionsBot('')
  setContributionsTerminal('')
})

describe('help plugin docs scope', () => {
  it('does not call /api/help/docs before the assistant and work environment are known', async () => {
    g.window = { __AUTOAI_API_ORIGIN__: 'https://host.test' }
    const calls: string[] = []
    globalThis.fetch = (async (input: RequestInfo | URL) => {
      calls.push(String(input))
      return new Response(JSON.stringify({ ok: false, error: 'terminal 必填' }), { status: 400 })
    }) as typeof fetch

    setContributionsBot('')
    setContributionsTerminal('')
    expect(helpPluginDocsScopeReady()).toBe(false)
    expect(await fetchHelpPluginDocs()).toEqual([])

    setContributionsBot('bot-help')
    expect(helpPluginDocsScopeReady()).toBe(false)
    expect(await fetchHelpPluginDocs()).toEqual([])
    expect(calls).toEqual([])
  })

  it('loads plugin docs once the assistant and work environment are known, and notifies on scope changes', async () => {
    g.window = { __AUTOAI_API_ORIGIN__: 'https://host.test' }
    const calls: string[] = []
    globalThis.fetch = (async (input: RequestInfo | URL) => {
      calls.push(String(input))
      return new Response(
        JSON.stringify({ ok: true, data: { plugins: [{ name: 'files', displayName: '文件', markdown: '# 文件' }] } }),
        { status: 200, headers: { 'content-type': 'application/json' } },
      )
    }) as typeof fetch

    let notified = 0
    const unsubscribe = subscribePluginRequestScope(() => {
      notified++
    })
    setContributionsBot('bot-help')
    const before = pluginRequestScopeKey()
    setContributionsTerminal('rt-help0000000001')
    unsubscribe()
    expect(pluginRequestScopeKey()).not.toBe(before)
    expect(notified).toBeGreaterThan(0)

    expect(helpPluginDocsScopeReady()).toBe(true)
    expect(await fetchHelpPluginDocs()).toEqual([{ name: 'files', displayName: '文件', markdown: '# 文件' }])
    // Setting the terminal also refreshes plugin contributions; only count the help request.
    const helpCalls = calls.filter((url) => url.includes('/api/help/docs'))
    expect(helpCalls).toHaveLength(1)
    expect(helpCalls[0]).toContain('/api/help/docs?')
    expect(helpCalls[0]).toContain('terminal=rt-help0000000001')
    expect(helpCalls[0]).toContain('bot=bot-help')
  })
})
