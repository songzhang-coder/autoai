// 由 scripts/sync-plugin-sdk.ts 从 packages/plugin-sdk 生成；改 packages/plugin-sdk 后重新同步。
/**
 * 插件 listen 拨会话通道 /ws 的连法。
 * Cookie 登记 channel=web；Runner 带 X-AutoAI-Session-Id 与 ?channel=<插件名>。
 */

export const CHANNEL_WEB = 'web'
export const CHANNEL_LISTEN_ALL = '*'

export function channelSocketUrl(
  httpOrigin: string,
  channel: string,
  opts?: { listenAll?: boolean; sessionId?: string },
): string {
  const origin = httpOrigin.replace(/^http/i, (m) => (m.toLowerCase() === 'https' ? 'wss' : 'ws'))
  const q = new URLSearchParams()
  q.set('channel', channel.trim() || CHANNEL_WEB)
  if (opts?.listenAll) q.set('listen', CHANNEL_LISTEN_ALL)
  if (opts?.sessionId) q.set('sessionId', opts.sessionId)
  return `${origin.replace(/\/$/, '')}/ws?${q.toString()}`
}

export function channelIngressBody(
  channel: string,
  text: string,
  attrs?: Record<string, string>,
  sessionId?: string,
): { channel: string; text: string; attrs?: Record<string, string>; sessionId?: string } {
  const body: { channel: string; text: string; attrs?: Record<string, string>; sessionId?: string } = {
    channel: channel.trim(),
    text,
  }
  if (attrs && Object.keys(attrs).length > 0) body.attrs = attrs
  if (sessionId) body.sessionId = sessionId
  return body
}
