import { describe, expect, it } from 'bun:test'
import {
  RECONNECT_MAX_MS,
  RECONNECT_MIN_MS,
  asRecord,
  defaultWebSocketUrl,
  nextReconnectDelay,
  trim,
  userIdOf,
  userNameOf,
} from './webHostRuntimeModel'
import type { AuthUser } from '@/shared/types'

describe('webHostRuntimeModel', () => {
  it('normalizes strings and records', () => {
    expect(trim('  x ')).toBe('x')
    expect(trim(null)).toBe('')
    expect(asRecord({ a: 1 })).toEqual({ a: 1 })
    expect(asRecord(null)).toEqual({})
    expect(asRecord('x')).toEqual({})
  })

  it('resolves user id and name with fallbacks', () => {
    const user = { id: ' id ', user: 'u', name: ' name ' } as AuthUser
    expect(userIdOf(user)).toBe('id')
    expect(userNameOf(user)).toBe('name')
    expect(userIdOf({ user: 'u', name: 'n' } as AuthUser)).toBe('u')
    expect(userIdOf({ name: 'n' } as AuthUser)).toBe('n')
    expect(userNameOf({ user: 'u' } as AuthUser)).toBe('u')
    expect(userNameOf({} as AuthUser)).toBe('')
  })

  it('derives websocket url for dev ports, https and plain http', () => {
    expect(defaultWebSocketUrl({ protocol: 'http:', hostname: '127.0.0.1', port: '5173' })).toBe('ws://127.0.0.1:8765/ws?channel=web')
    expect(defaultWebSocketUrl({ protocol: 'https:', hostname: 'autobot.example.com', port: '' })).toBe('wss://autobot.example.com:443/ws?channel=web')
    expect(defaultWebSocketUrl({ protocol: 'http:', hostname: '127.0.0.1', port: '18080' })).toBe('ws://127.0.0.1:18080/ws?channel=web')
  })

  it('backs off reconnect delay up to the max', () => {
    expect(nextReconnectDelay(RECONNECT_MIN_MS)).toBe(2000)
    expect(nextReconnectDelay(8000)).toBe(15000)
    expect(nextReconnectDelay(0)).toBe(2000)
    expect(nextReconnectDelay(Number.NaN)).toBe(2000)
    expect(nextReconnectDelay(RECONNECT_MAX_MS)).toBe(RECONNECT_MAX_MS)
  })
})
