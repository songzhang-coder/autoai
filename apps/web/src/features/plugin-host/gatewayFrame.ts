/**
 * 向网关主 /ws 连接发一帧：帧由前端组装，宿主只负责投递。
 * - 浏览器：webHostRuntime 注入的发送器。
 * - 桌面：postNative('wsFrame') → 原生层原样写入它维护的 WS。
 */
import { isNativeHost, nativeBridgeMessage, postNative } from './native'

export type GatewayFrame = { type: string } & Record<string, unknown>

let webSender: ((frame: GatewayFrame) => void) | null = null

export function setGatewayFrameSender(send: ((frame: GatewayFrame) => void) | null): void {
  webSender = send
}

export function sendGatewayFrame(frame: GatewayFrame): void {
  if (isNativeHost()) {
    postNative(nativeBridgeMessage('wsFrame', { frame }))
    return
  }
  if (!webSender) throw new Error('Host WebSocket 未连接')
  webSender(frame)
}
