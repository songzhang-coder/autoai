// 由 scripts/sync-plugin-sdk.ts 从 packages/plugin-sdk 生成；改 packages/plugin-sdk 后重新同步。
/**
 * @auto-ai/plugin-sdk：插件页（独立源 iframe）访问宿主能力的唯一入口。
 * 用法：import { host, toast, onContext } from './plugin-sdk'；首次调用时自动与宿主握手。
 */
import { HostClient, HostSocket, type Transport } from './client'
import type { EventMode, KnownEvent, KnownEvents } from './events'
import type { CallEvent, CallRecord, HostContext, MethodParams, MethodResult, RpcRequest, ToastLevel } from './protocol'

export * from './protocol'
export * from './events'
export * from './channel'
export { HostClient, HostError, HostSocket, type Transport } from './client'

/**
 * 接到 window.parent 的传输：握手请求不带数据，以 "*" 投递；
 * 收到父窗口第一条回包后锁定其源，此后收发都只认这个源。
 */
export function parentTransport(): Transport {
  let origin = ''
  return {
    send(msg: RpcRequest) {
      window.parent.postMessage(msg, origin || '*')
    },
    listen(fn) {
      const onMessage = (ev: MessageEvent) => {
        if (ev.source !== window.parent) return
        if (!origin) origin = ev.origin
        else if (ev.origin !== origin) return
        fn(ev.data)
      }
      window.addEventListener('message', onMessage)
      return () => window.removeEventListener('message', onMessage)
    },
  }
}

let client: HostClient | null = null

/** 本页面的宿主客户端（单例）。 */
export function host(): HostClient {
  if (!client) {
    client = new HostClient(parentTransport())
    void client.ready()
  }
  return client
}

export function onContext(fn: (ctx: HostContext) => void): () => void {
  return host().onContext(fn)
}

export function toast(message: string, level: ToastLevel = 'info'): void {
  host().notify('ui.toast', { message, level })
}

export function setDirty(dirty: boolean): void {
  host().notify('ui.dirty', { dirty })
}

export function resize(height: number): void {
  host().notify('ui.resize', { height })
}

export function setEnv(env: Record<string, string>): Promise<null> {
  return host().call('env.set', { env })
}

/** 在本会话发事件：约定事件按 KnownEvents 带类型，其余事件名由插件之间自行约定。 */
export function emit<E extends KnownEvent>(event: E, payload: KnownEvents[E]['payload'], mode?: EventMode): Promise<KnownEvents[E]['result'] | null>
export function emit(event: string, payload?: Record<string, unknown>, mode?: EventMode): Promise<Record<string, unknown> | null>
export function emit(event: string, payload?: Record<string, unknown>, mode: EventMode = 'request'): Promise<Record<string, unknown> | null> {
  return host().call('event.emit', { event, payload, mode })
}

/** 执行插件 runtime 动作；plugin 缺省为本插件。 */
export function runAction(action: string, input?: Record<string, unknown>, plugin?: string): Promise<Record<string, unknown>> {
  return host().call('action.run', { action, input, plugin })
}

/** 父页面把文件交到网关暂存，返回 id；随后动作用这个 id 在工作环境拉取。 */
export function putSessionBlob(file: Blob, name?: string): Promise<MethodResult<'session.blob.put'>> {
  return host().call('session.blob.put', { file, name })
}

export const workspace = {
  list: (p: MethodParams<'workspace.list'>): Promise<MethodResult<'workspace.list'>> => host().call('workspace.list', p),
  read: (p: MethodParams<'workspace.read'>): Promise<MethodResult<'workspace.read'>> => host().call('workspace.read', p),
  readBlob: (p: MethodParams<'workspace.readBlob'>): Promise<MethodResult<'workspace.readBlob'>> =>
    host().call('workspace.readBlob', p),
  write: (p: MethodParams<'workspace.write'>): Promise<MethodResult<'workspace.write'>> => host().call('workspace.write', p),
  mkdir: (p: MethodParams<'workspace.mkdir'>): Promise<MethodResult<'workspace.mkdir'>> => host().call('workspace.mkdir', p),
  delete: (p: MethodParams<'workspace.delete'>): Promise<MethodResult<'workspace.delete'>> => host().call('workspace.delete', p),
  search: (p: MethodParams<'workspace.search'>): Promise<MethodResult<'workspace.search'>> => host().call('workspace.search', p),
  pickDir: (p: MethodParams<'workspace.pickDir'> = {}): Promise<MethodResult<'workspace.pickDir'>> =>
    host().call('workspace.pickDir', p),
}

export function listCalls(): Promise<CallRecord[]> {
  return host().call('calls.list', {})
}

export function onCall(fn: (ev: CallEvent) => void): () => void {
  return host().on('call', fn)
}

export function listTerminals(): Promise<MethodResult<'terminals.list'>> {
  return host().call('terminals.list', {})
}

export function createLocalTerminal(): Promise<MethodResult<'terminals.createLocal'>> {
  return host().call('terminals.createLocal', {})
}

export function createCloudTerminal(
  flavor?: 'ubuntu',
): Promise<MethodResult<'terminals.createCloud'>> {
  return host().call('terminals.createCloud', flavor ? { flavor } : {})
}

export function renameTerminal(
  deviceId: string,
  displayName: string,
): Promise<MethodResult<'terminals.rename'>> {
  return host().call('terminals.rename', { deviceId, displayName })
}

export function unbindTerminal(deviceId: string): Promise<MethodResult<'terminals.unbind'>> {
  return host().call('terminals.unbind', { deviceId })
}

export function openRemoteTerminal(
  deviceId: string,
  label?: string,
): Promise<MethodResult<'terminals.openRemote'>> {
  return host().call('terminals.openRemote', { deviceId, label })
}

export function ensureTerminal(): Promise<MethodResult<'terminal.ensure'>> {
  return host().call('terminal.ensure', {})
}

/** 按需拉起/复用虚拟桌面；deviceId 缺省用会话绑定；force 强制重同步装配载荷。 */
export function ensureDesktop(
  deviceId?: string,
  opts?: { force?: boolean },
): Promise<MethodResult<'desktop.ensure'>> {
  return host().call('desktop.ensure', {
    ...(deviceId ? { deviceId } : {}),
    ...(opts?.force ? { force: true } : {}),
  })
}

export function ptyOpen(p: MethodParams<'pty.open'>): Promise<MethodResult<'pty.open'>> {
  return host().call('pty.open', p)
}

export function ptyClose(ptyId: string): Promise<null> {
  return host().call('pty.close', { ptyId })
}

/** 附着本页面经 ptyOpen 创建的 PTY：二进制帧为终端输出，文本帧为 JSON 控制消息。 */
export function ptyStream(ptyId: string): HostSocket {
  return host().openStream('pty.attach', { ptyId })
}

/** 附着会话终端的远控流（rc/2）。 */
export function rcStream(): HostSocket {
  return host().openStream('rc.attach', {})
}

/** 远控 ICE/TURN（host.view）。 */
export function rcIce(): Promise<{ status: number; body?: unknown }> {
  return host().call('rc.ice', {})
}

/** 宿主代发白名单平台接口，返回 HTTP 状态与 JSON 响应体。 */
export async function api(method: string, path: string, body?: unknown): Promise<{ status: number; body: unknown }> {
  const res = await host().call('platform.api', { method, path, body })
  return { status: res.status, body: res.body }
}

/** 宿主代取图片接口，返回 data URL；非 2xx 返回空串。 */
export async function apiDataUrl(path: string): Promise<string> {
  const res = await host().call('platform.api', { method: 'GET', path, as: 'dataUrl' })
  return res.dataUrl || ''
}

export function pluginsChanged(): void {
  host().notify('plugins.changed', {})
}
