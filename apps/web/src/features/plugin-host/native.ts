/**
 * autoai Native bridge：WKWebView messageHandlers.autoai。
 * 浏览器无 handler 时转发到 WebHostRuntime。
 */

export type NativePayload = Record<string, unknown>

type WebkitAutoAI = {
  webkit?: { messageHandlers?: { autoai?: { postMessage: (value: unknown) => void } } }
}

function nativeHandler(): { postMessage: (value: unknown) => void } | undefined {
  return (window as Window & WebkitAutoAI).webkit?.messageHandlers?.autoai
}

/** 是否跑在 autoai WKWebView（有 messageHandlers.autoai）。 */
export function isNativeHost(): boolean {
  return !!nativeHandler()
}

type WebNativeHandler = (payload: NativePayload) => void

let webNativeHandler: WebNativeHandler | null = null

/** 网页宿主注册 postNative 回落处理（Native 存在时不会走到这里）。 */
export function registerWebNativeHandler(handler: WebNativeHandler): void {
  webNativeHandler = handler
}

/**
 * 原生桥 type 必须盖住 payload 里的 WS 事件名。
 * `{ type: 'permissionResponse', ...payload }` 会被 payload.type='permission.response' 盖掉，
 * 桌面端只认 permissionResponse，回包会静默丢弃。
 */
export function nativeBridgeMessage(bridgeType: string, payload: NativePayload): NativePayload {
  return { ...payload, type: bridgeType }
}

export function postNative(payload: NativePayload): void {
  const handler = nativeHandler()
  if (handler) {
    handler.postMessage(payload)
    return
  }
  webNativeHandler?.(payload)
}

/** API 根地址只认 shared/api 的解析，避免桌面页和网页各算一套 origin。 */

