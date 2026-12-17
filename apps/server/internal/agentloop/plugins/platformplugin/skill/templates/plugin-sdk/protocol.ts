// 由 scripts/sync-plugin-sdk.ts 从 packages/plugin-sdk 生成；改 packages/plugin-sdk 后重新同步。
/**
 * 插件页与宿主之间的 RPC 协议（v3）：方法表、能力、推送事件与消息格式。
 * 宿主注册表与插件端 SDK 都从这里取类型；新增宿主能力 = 这里加一个方法 + 宿主加一个 handler。
 */

import type { EventMode } from './events'

export const PROTOCOL_VERSION = 3

export type ToastLevel = 'info' | 'success' | 'warn' | 'error'

/** 宿主下发给插件页的上下文；env 只含本插件可见的键（平台保留键与本插件 env.schema 里的非密钥字符串键）。 */
export type HostContext = {
  plugin: string
  view: string
  sessionId: string
  tabKey: string
  env: Record<string, string>
  /** 本页签是否为当前可见激活页；远控等重资源在 false 时应停流。 */
  visible: boolean
}

export type HelloResult = {
  v: number
  /** 本插件可调用的方法（已按 grants 过滤）。 */
  methods: string[]
  grants: string[]
  context: HostContext
}

/** 工作区路径参数：path 相对 cwd；cwd 为工作区根下单段目录名（"." 为工作区根），缺省用会话 CWD。 */
type WorkspacePath = { path: string; cwd?: string }

/** type 为 file / dir。 */
export type WorkspaceEntry = { type: string; name: string; path: string }

export type SearchMatch = { path: string; line: number; text: string }

export type TerminalInfo = {
  deviceId: string
  online: boolean
  message: string
  kind: string
  protocol: string
  os: string
  capabilities?: unknown
}

export type PtyOpenResult = { ptyId: string; online: boolean; message: string }

/** 绑定到本 view 的一次插件动作调用的阶段事件（事件投递或宿主 UI 触发）。 */
export type CallEvent = {
  callId: string
  toolUseId?: string
  plugin: string
  action: string
  view: string
  phase: 'start' | 'progress' | 'result'
  input?: Record<string, unknown>
  chunk?: string
  output?: Record<string, unknown>
  error?: string
  /** 通道可过滤的工具类型；file 按文件交付。 */
  toolType?: 'file'
}

/** 一次调用的当前状态：服务端落库的 start/result 合并宿主页面收到的实时进度。 */
export type CallRecord = {
  callId: string
  toolUseId?: string
  plugin: string
  action: string
  view: string
  status: 'running' | 'done' | 'error'
  toolType?: 'file'
  input?: Record<string, unknown>
  output?: Record<string, unknown>
  error?: string
  progress?: string
  startedAt: string
  endedAt?: string
}

export type StreamEvent = {
  streamId: string
  event: 'open' | 'message' | 'close' | 'error'
  data?: string | ArrayBuffer
  code?: number
  reason?: string
}

/** 宿主方法表：方法名 → 入参与结果。 */
export interface HostMethods {
  /** 握手：返回协议版本、可用方法、授权与上下文。 */
  'host.hello': { params: Record<string, never>; result: HelloResult }
  'ui.toast': { params: { message: string; level?: ToastLevel }; result: null }
  /** 兼容保留；宿主页签不展示未保存态，由插件页自己画。 */
  'ui.dirty': { params: { dirty: boolean }; result: null }
  /** 页面内容高度（像素），悬浮面板按它调整高度。 */
  'ui.resize': { params: { height: number }; result: null }
  /** 写会话级环境：只能写本插件 env.schema 里的非密钥字符串键与 CWD，由服务端按归属校验。 */
  'env.set': { params: { env: Record<string, string> }; result: null }
  /**
   * 在本会话发事件，内核按订阅投递。request 返回订阅者的结果（界面发起、多个订阅者时宿主让用户选），
   * 无订阅者时为 null；notify 返回 null。
   */
  'event.emit': {
    params: { event: string; payload?: Record<string, unknown>; mode?: EventMode }
    result: Record<string, unknown> | null
  }
  /** 执行插件 runtime 动作；plugin 缺省为本插件，调用其它插件由服务端内核判定。 */
  'action.run': {
    params: { action: string; plugin?: string; input?: Record<string, unknown> }
    result: Record<string, unknown>
  }
  /** 父页面把 File 以 multipart POST 到网关暂存，返回 id；工作环境再按 id 拉取。 */
  'session.blob.put': { params: { file: Blob; name?: string }; result: { id: string; bytes: number; name: string } }
  'workspace.list': { params: { path?: string; cwd?: string }; result: { entries: WorkspaceEntry[] } }
  'workspace.read': { params: WorkspacePath; result: { content: string; encoding: 'utf8' } }
  /** 读二进制：宿主取文件后把 ArrayBuffer 交给插件页（可 transfer），供页内媒体/PDF 预览。 */
  'workspace.readBlob': {
    params: WorkspacePath
    result: { data: ArrayBuffer; mime: string; name: string; bytes: number }
  }
  'workspace.write': { params: WorkspacePath & { content: string; encoding?: 'utf8' | 'base64' }; result: { path: string } }
  'workspace.mkdir': { params: WorkspacePath; result: { path: string } }
  /** recursive 为 true 时连同目录内容一起删。 */
  'workspace.delete': { params: WorkspacePath & { recursive?: boolean }; result: { path: string } }
  /** mode=name（默认）按文件名子串；mode=content 按文件内容字面量。match.line 为 0，text 为文件名。 */
  'workspace.search': {
    params: { q: string; path?: string; cwd?: string; mode?: 'name' | 'content' }
    result: { matches: SearchMatch[] }
  }
  /**
   * 宿主弹出系统风格的「选择目录」对话框（目录树、路径栏、新建文件夹）。
   * current 为初始目录（工作区相对路径，. 为根）；确认返回所选目录，取消返回 null。
   */
  'workspace.pickDir': {
    params: { current?: string; cwd?: string; title?: string }
    result: { dir: string | null }
  }
  /** 本会话绑定到当前 view 的调用记录。 */
  'calls.list': { params: Record<string, never>; result: CallRecord[] }
  /** 当前用户的工作环境列表；current 为当前会话绑定设备（无会话则为空）。 */
  'terminals.list': {
    params: Record<string, never>
    result: {
      current: string
      seeding: boolean
      terminals: {
        id: string
        label: string
        displayName: string
        os: string
        kind: string
        hostname: string
        provisionedBy: string
        online: boolean
        workspaceOk: boolean
        capabilities: string[]
        lastSeen: string
      }[]
    }
  }
  /** 签发本机安装票，返回各系统安装命令。 */
  'terminals.createLocal': {
    params: Record<string, never>
    result: {
      installCmd: string
      installCmds: { windows: string; mac: string; linux: string; android: string }
    }
  }
  /** 新建平台云桌面；当前仅 ubuntu。 */
  'terminals.createCloud': {
    params: { flavor?: 'ubuntu' }
    result: { deviceId: string }
  }
  /** 改名工作环境。 */
  'terminals.rename': {
    params: { deviceId: string; displayName: string }
    result: null
  }
  /** 解绑工作环境。 */
  'terminals.unbind': {
    params: { deviceId: string }
    result: null
  }
  /** 为指定设备打开远控页签（页签级覆盖，不改会话绑定）。 */
  'terminals.openRemote': {
    params: { deviceId: string; label?: string }
    result: null
  }
  /** 确保会话绑定的终端就绪。 */
  'terminal.ensure': { params: Record<string, never>; result: TerminalInfo }
  /** 按需拉起/复用虚拟桌面；deviceId 缺省用会话绑定。 */
  'desktop.ensure': {
    params: { deviceId?: string; force?: boolean }
    result: { deviceId: string; display: string; rc2: boolean; owned: boolean; message: string }
  }
  /** 在会话终端起交互 PTY；平台只起 argv。 */
  'pty.open': {
    params: { argv: string[]; env?: Record<string, string>; cwd?: string; cols?: number; rows?: number }
    result: PtyOpenResult
  }
  /** 关闭本页面创建的 PTY。 */
  'pty.close': { params: { ptyId: string }; result: null }
  /** 附着本页面创建的 PTY：二进制帧为终端输出，文本帧为 JSON 控制消息；事件经 stream 推送。 */
  'pty.attach': { params: { streamId: string; ptyId: string }; result: null }
  /** 附着会话终端的远控流（rc/2：文本 JSON + 二进制帧）；事件经 stream 推送。 */
  'rc.attach': { params: { streamId: string }; result: null }
  /** 远控 WebRTC ICE/TURN 配置（与 rc.attach 同属 host.view）。 */
  'rc.ice': { params: Record<string, never>; result: { status: number; body?: unknown } }
  'stream.send': { params: { streamId: string; data: string | ArrayBuffer }; result: null }
  'stream.close': { params: { streamId: string }; result: null }
  /** 插件中心：宿主以当前用户身份代发白名单平台接口；as=dataUrl 返回 data URL。 */
  'platform.api': {
    params: { method?: string; path: string; body?: unknown; as?: 'json' | 'dataUrl' }
    result: { status: number; body?: unknown; dataUrl?: string }
  }
  /** 插件中心：安装、卸载、更新后让宿主重新拉取插件贡献。 */
  'plugins.changed': { params: Record<string, never>; result: null }
}

export type HostMethod = keyof HostMethods
export type MethodParams<M extends HostMethod> = HostMethods[M]['params']
export type MethodResult<M extends HostMethod> = HostMethods[M]['result']

/** 每个方法需要的能力；空串表示任何插件页可调用。 */
export const METHOD_CAPABILITY: { readonly [M in HostMethod]: string } = {
  'host.hello': '',
  'ui.toast': '',
  'ui.dirty': '',
  'ui.resize': '',
  'env.set': '',
  'event.emit': '',
  'action.run': '',
  'session.blob.put': '',
  'workspace.list': 'workspace.read',
  'workspace.read': 'workspace.read',
  'workspace.readBlob': 'workspace.read',
  'workspace.write': 'workspace.write',
  'workspace.mkdir': 'workspace.write',
  'workspace.delete': 'workspace.delete',
  'workspace.search': 'workspace.search',
  'workspace.pickDir': 'workspace.read',
  'calls.list': '',
  'terminals.list': '',
  'terminals.createLocal': '',
  'terminals.createCloud': '',
  'terminals.rename': '',
  'terminals.unbind': '',
  'terminals.openRemote': '',
  'terminal.ensure': 'host.view',
  /** 设置页「启用桌面」与远控页共用；空串以便插件中心可调。 */
  'desktop.ensure': '',
  'pty.open': 'process.pty',
  'pty.close': 'process.pty',
  'pty.attach': 'process.pty',
  'rc.attach': 'host.view',
  'rc.ice': 'host.view',
  'stream.send': '',
  'stream.close': '',
  'platform.api': 'host.plugins',
  'plugins.changed': 'host.plugins',
}

/** 宿主推送事件：事件名 → 数据。 */
export interface HostEvents {
  /** 上下文整体更新（页签切换会话、插件页重载）。 */
  context: HostContext
  /** 可见 env 变更；值为空串表示键被清除。 */
  'env.changed': { env: Record<string, string> }
  /** 绑定到本 view 的调用阶段（start/progress/result）；与 HostContext 打开快照分开。 */
  call: CallEvent
  /** 本窗口宿主投递：打开文件或展开目录（不经会话 plugin.call）。 */
  'files.navigate': { file?: string; line?: number; dir?: string }
  stream: StreamEvent

  /** 宿主代传 session.blob.put 时的 HTTP 上传字节。 */
  'session.blob.progress': { done: number; total: number }
  /** 插件动作 stderr 进度行（action.run 执行中）。 */
  'action.progress': { action: string; chunk: string }
  /** 启用虚拟桌面过程中的可读进度。 */
  'desktop.progress': { detail: string }
}

export type HostEvent = keyof HostEvents

/** 插件页 → 宿主：带 id 为请求（宿主必回响应），不带 id 为通知。 */
export type RpcRequest = { v: number; id?: string; method: string; params?: unknown }
export type RpcError = { message: string; code?: string }
export type RpcResponse = { v: number; id: string; result?: unknown; error?: RpcError }
export type RpcPush = { v: number; event: string; data: unknown }

export function isRpcRequest(raw: unknown): raw is RpcRequest {
  const m = raw as RpcRequest | null
  return !!m && typeof m === 'object' && m.v === PROTOCOL_VERSION && typeof m.method === 'string'
}

export function isRpcResponse(raw: unknown): raw is RpcResponse {
  const m = raw as RpcResponse | null
  return !!m && typeof m === 'object' && m.v === PROTOCOL_VERSION && typeof m.id === 'string' && !('method' in m)
}

export function isRpcPush(raw: unknown): raw is RpcPush {
  const m = raw as RpcPush | null
  return !!m && typeof m === 'object' && m.v === PROTOCOL_VERSION && typeof m.event === 'string'
}

export function isHostMethod(name: string): name is HostMethod {
  return Object.prototype.hasOwnProperty.call(METHOD_CAPABILITY, name)
}

/** grants 是否允许调用 method。 */
export function methodAllowed(method: HostMethod, grants: readonly string[]): boolean {
  const cap = METHOD_CAPABILITY[method]
  return cap === '' || grants.includes(cap)
}
