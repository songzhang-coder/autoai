// 由 scripts/sync-plugin-sdk.ts 从 packages/plugin-sdk 生成；改 packages/plugin-sdk 后重新同步。
/**
 * 插件页 RPC 客户端：握手、请求/响应关联、超时、推送分发与流。
 * 传输层可注入：浏览器里由 connect() 接到 window.parent，测试里接到内存宿主。
 */
import {
  PROTOCOL_VERSION,
  type HelloResult,
  type HostContext,
  type HostEvent,
  type HostEvents,
  type HostMethod,
  type MethodParams,
  type MethodResult,
  type RpcRequest,
  type StreamEvent,
  isRpcPush,
  isRpcResponse,
} from './protocol'

export type Transport = {
  send(msg: RpcRequest): void
  /** 注册入站消息监听，返回取消函数。 */
  listen(fn: (msg: unknown) => void): () => void
}

export class HostError extends Error {
  constructor(
    message: string,
    readonly method: string,
    readonly code?: string,
  ) {
    super(message)
    this.name = 'HostError'
  }
}

type Pending = { method: string; resolve: (v: unknown) => void; reject: (e: Error) => void; timer?: ReturnType<typeof setTimeout> }

const DEFAULT_TIMEOUT_MS = 90_000
/** 插件动作可能等用户作答或跑长任务，与网关动作超时对齐。 */
const LONG_TIMEOUT_MS = 11 * 60_000
const HELLO_RETRY_MS = 250

const METHOD_TIMEOUT: Partial<Record<HostMethod, number>> = {
  'action.run': LONG_TIMEOUT_MS,
  // 对齐网关 desktopPkgInstallTO(12m) + desktopEnsureTO(2m)。
  'desktop.ensure': 15 * 60_000,
  'session.blob.put': 30 * 60_000,
  'workspace.readBlob': 10 * 60_000,
  // 对话框等用户作答。
  'workspace.pickDir': LONG_TIMEOUT_MS,
}

let seq = 0
function nextId(prefix: string): string {
  seq += 1
  const rand =
    typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
      ? crypto.randomUUID()
      : Math.random().toString(36).slice(2) + Date.now().toString(36)
  return `${prefix}-${seq}-${rand}`
}

type Listener<E extends HostEvent> = (data: HostEvents[E]) => void

export class HostClient {
  private pending = new Map<string, Pending>()
  private listeners = new Map<HostEvent, Set<(data: unknown) => void>>()
  private streams = new Map<string, HostSocket>()
  private hello: HelloResult | null = null
  private helloPromise: Promise<HelloResult> | null = null
  private ctx: HostContext | null = null
  private stop: () => void

  constructor(private transport: Transport) {
    this.stop = transport.listen((msg) => this.receive(msg))
  }

  /** 握手完成后的结果；握手前的调用都排在它之后。 */
  ready(): Promise<HelloResult> {
    if (this.helloPromise) return this.helloPromise
    this.helloPromise = new Promise<HelloResult>((resolve) => {
      const id = nextId('hello')
      const send = () => this.transport.send({ v: PROTOCOL_VERSION, id, method: 'host.hello', params: {} })
      const retry = setInterval(send, HELLO_RETRY_MS)
      this.pending.set(id, {
        method: 'host.hello',
        resolve: (v) => {
          clearInterval(retry)
          const res = v as HelloResult
          this.hello = res
          this.setContext(res.context)
          resolve(res)
        },
        reject: () => clearInterval(retry),
      })
      send()
    })
    return this.helloPromise
  }

  /** 当前上下文；握手前为 null。 */
  context(): HostContext | null {
    return this.ctx
  }

  /** 本插件能否调用 method（握手后可用）。 */
  can(method: HostMethod): boolean {
    return !!this.hello && this.hello.methods.includes(method)
  }

  async call<M extends HostMethod>(method: M, params: MethodParams<M>, opts?: { timeoutMs?: number }): Promise<MethodResult<M>> {
    await this.ready()
    const id = nextId('rpc')
    const timeoutMs = opts?.timeoutMs ?? METHOD_TIMEOUT[method] ?? DEFAULT_TIMEOUT_MS
    return new Promise<MethodResult<M>>((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id)
        reject(new HostError(`宿主请求超时：${method}`, method, 'timeout'))
      }, timeoutMs)
      this.pending.set(id, { method, resolve: resolve as (v: unknown) => void, reject, timer })
      this.transport.send({ v: PROTOCOL_VERSION, id, method, params })
    })
  }

  /** 不等回包的通知（toast、dirty、resize 等）。 */
  notify<M extends HostMethod>(method: M, params: MethodParams<M>): void {
    void this.ready().then(() => this.transport.send({ v: PROTOCOL_VERSION, method, params }))
  }

  on<E extends HostEvent>(event: E, fn: Listener<E>): () => void {
    let set = this.listeners.get(event)
    if (!set) {
      set = new Set()
      this.listeners.set(event, set)
    }
    const cb = fn as (data: unknown) => void
    set.add(cb)
    return () => set!.delete(cb)
  }

  /** 订阅上下文（握手结果、整体更新与 env 变更合并后的结果）；已有上下文时立即回调一次。 */
  onContext(fn: (ctx: HostContext) => void): () => void {
    const off = this.on('context', fn)
    if (this.ctx) fn(this.ctx)
    else void this.ready()
    return off
  }

  /** 附着宿主代开的流：method 为 pty.attach / rc.attach。 */
  openStream(method: 'pty.attach', params: { ptyId: string }): HostSocket
  openStream(method: 'rc.attach', params: Record<string, never>): HostSocket
  openStream(method: 'pty.attach' | 'rc.attach', params: Record<string, string>): HostSocket {
    const streamId = nextId('stream')
    const sock = new HostSocket(this, streamId)
    this.streams.set(streamId, sock)
    this.call(method, { ...params, streamId } as never).catch((err: unknown) => {
      sock.fail(err instanceof Error ? err.message : String(err))
    })
    return sock
  }

  /** 释放监听与未决请求。 */
  dispose(): void {
    this.stop()
    for (const [id, p] of this.pending) {
      clearTimeout(p.timer)
      p.reject(new HostError('客户端已关闭', p.method, 'disposed'))
      this.pending.delete(id)
    }
    for (const sock of this.streams.values()) sock.fail('客户端已关闭')
  }

  /** @internal HostSocket 关闭时移除登记。 */
  forgetStream(streamId: string): void {
    this.streams.delete(streamId)
  }

  private setContext(ctx: HostContext): void {
    this.ctx = { ...ctx, env: { ...ctx.env } }
    this.emit('context', this.ctx)
  }

  private emit(event: HostEvent, data: unknown): void {
    for (const fn of this.listeners.get(event) || []) fn(data)
  }

  private receive(msg: unknown): void {
    if (isRpcResponse(msg)) {
      const p = this.pending.get(msg.id)
      if (!p) return
      this.pending.delete(msg.id)
      clearTimeout(p.timer)
      if (msg.error) p.reject(new HostError(msg.error.message, p.method, msg.error.code))
      else p.resolve(msg.result ?? null)
      return
    }
    if (!isRpcPush(msg)) return
    const event = msg.event as HostEvent
    if (event === 'context') {
      this.setContext(msg.data as HostContext)
      return
    }
    if (event === 'env.changed') {
      const patch = (msg.data as HostEvents['env.changed']).env
      if (this.ctx) {
        const env = { ...this.ctx.env }
        for (const [k, v] of Object.entries(patch)) {
          if (v) env[k] = v
          else delete env[k]
        }
        this.ctx = { ...this.ctx, env }
      }
      this.emit('env.changed', msg.data)
      if (this.ctx) this.emit('context', this.ctx)
      return
    }
    if (event === 'stream') {
      const ev = msg.data as StreamEvent
      this.streams.get(ev.streamId)?.dispatch(ev)
      this.emit('stream', ev)
      return
    }
    this.emit(event, msg.data)
  }
}

/** 宿主代开的平台 WebSocket（插件页在独立源，不能直连平台）；接口对齐 WebSocket 的常用子集。 */
export class HostSocket {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 3
  readyState = HostSocket.CONNECTING
  onopen: (() => void) | null = null
  onmessage: ((ev: { data: string | ArrayBuffer }) => void) | null = null
  onerror: ((ev: { reason?: string }) => void) | null = null
  onclose: ((ev: { code?: number; reason?: string }) => void) | null = null

  constructor(
    private client: HostClient,
    readonly streamId: string,
  ) {}

  /** @internal */
  dispatch(ev: StreamEvent): void {
    if (ev.event === 'open') {
      this.readyState = HostSocket.OPEN
      this.onopen?.()
    } else if (ev.event === 'message' && ev.data !== undefined) {
      this.onmessage?.({ data: ev.data })
    } else if (ev.event === 'error') {
      this.onerror?.({ reason: ev.reason })
      if (this.readyState === HostSocket.CONNECTING) this.finish({ reason: ev.reason })
    } else if (ev.event === 'close') {
      this.finish({ code: ev.code, reason: ev.reason })
    }
  }

  /** @internal 附着失败或客户端关闭。 */
  fail(reason: string): void {
    if (this.readyState === HostSocket.CLOSED) return
    this.onerror?.({ reason })
    this.finish({ reason })
  }

  send(data: string | ArrayBuffer | Uint8Array): void {
    if (this.readyState !== HostSocket.OPEN) return
    const payload = data instanceof Uint8Array ? (data.slice().buffer as ArrayBuffer) : data
    this.client.notify('stream.send', { streamId: this.streamId, data: payload })
  }

  close(): void {
    if (this.readyState === HostSocket.CLOSED) return
    this.client.notify('stream.close', { streamId: this.streamId })
    this.finish({})
  }

  private finish(ev: { code?: number; reason?: string }): void {
    if (this.readyState === HostSocket.CLOSED) return
    this.readyState = HostSocket.CLOSED
    this.client.forgetStream(this.streamId)
    this.onclose?.(ev)
  }
}
