import type { AuthUser } from '@/shared/types'

export function trim(value: unknown): string {
  return String(value ?? '').trim()
}

export function asRecord(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' ? (value as Record<string, unknown>) : {}
}

export function userIdOf(user: AuthUser): string {
  return trim(user.id) || trim(user.user) || trim(user.name)
}

export function userNameOf(user: AuthUser): string {
  return trim(user.name) || trim(user.user) || userIdOf(user)
}

export function defaultWebSocketUrl(loc: { protocol?: string; hostname?: string; port?: string } = window.location): string {
  const { protocol, hostname, port } = loc
  const liveDevPorts = new Set([
    '3000',
    '3001',
    '5173',
    '5174',
    '4173',
    '5500',
    '5501',
    '8080',
    '9527',
    '9333',
  ])
  const effectivePort = port || (protocol === 'https:' ? '443' : '80')
  if (liveDevPorts.has(effectivePort)) return 'ws://127.0.0.1:8765/ws?channel=web'
  const wsProtocol = protocol === 'https:' ? 'wss:' : 'ws:'
  return `${wsProtocol}//${hostname}:${effectivePort}/ws?channel=web`
}

/** 断线重连退避：1s 起步，翻倍到 15s 封顶。 */
export const RECONNECT_MIN_MS = 1000
export const RECONNECT_MAX_MS = 15000

export function nextReconnectDelay(current: number, min = RECONNECT_MIN_MS, max = RECONNECT_MAX_MS): number {
  const base = Number.isFinite(current) && current > 0 ? current : min
  return Math.min(max, base * 2)
}
