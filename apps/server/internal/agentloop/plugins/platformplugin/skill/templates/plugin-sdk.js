// 由 scripts/sync-plugin-sdk.ts 从 packages/plugin-sdk 生成；改 packages/plugin-sdk 后重新同步。
(() => {
  var __defProp = Object.defineProperty;
  var __returnValue = (v) => v;
  function __exportSetter(name, newValue) {
    this[name] = __returnValue.bind(null, newValue);
  }
  var __export = (target, all) => {
    for (var name in all)
      __defProp(target, name, {
        get: all[name],
        enumerable: true,
        configurable: true,
        set: __exportSetter.bind(all, name)
      });
  };

  // packages/plugin-sdk/src/index.ts
  var exports_src = {};
  __export(exports_src, {
    workspace: () => workspace,
    unbindTerminal: () => unbindTerminal,
    toast: () => toast,
    setEnv: () => setEnv,
    setDirty: () => setDirty,
    runAction: () => runAction,
    resize: () => resize,
    renameTerminal: () => renameTerminal,
    rcStream: () => rcStream,
    rcIce: () => rcIce,
    putSessionBlob: () => putSessionBlob,
    ptyStream: () => ptyStream,
    ptyOpen: () => ptyOpen,
    ptyClose: () => ptyClose,
    pluginsChanged: () => pluginsChanged,
    parentTransport: () => parentTransport,
    openRemoteTerminal: () => openRemoteTerminal,
    onContext: () => onContext,
    onCall: () => onCall,
    methodAllowed: () => methodAllowed,
    listTerminals: () => listTerminals,
    listCalls: () => listCalls,
    isRpcResponse: () => isRpcResponse,
    isRpcRequest: () => isRpcRequest,
    isRpcPush: () => isRpcPush,
    isHostMethod: () => isHostMethod,
    host: () => host,
    ensureTerminal: () => ensureTerminal,
    ensureDesktop: () => ensureDesktop,
    emit: () => emit,
    createLocalTerminal: () => createLocalTerminal,
    createCloudTerminal: () => createCloudTerminal,
    channelSocketUrl: () => channelSocketUrl,
    channelIngressBody: () => channelIngressBody,
    apiDataUrl: () => apiDataUrl,
    api: () => api,
    PROTOCOL_VERSION: () => PROTOCOL_VERSION,
    METHOD_CAPABILITY: () => METHOD_CAPABILITY,
    HostSocket: () => HostSocket,
    HostError: () => HostError,
    HostClient: () => HostClient,
    CHANNEL_WEB: () => CHANNEL_WEB,
    CHANNEL_LISTEN_ALL: () => CHANNEL_LISTEN_ALL
  });

  // packages/plugin-sdk/src/protocol.ts
  var PROTOCOL_VERSION = 3;
  var METHOD_CAPABILITY = {
    "host.hello": "",
    "ui.toast": "",
    "ui.dirty": "",
    "ui.resize": "",
    "env.set": "",
    "event.emit": "",
    "action.run": "",
    "session.blob.put": "",
    "workspace.list": "workspace.read",
    "workspace.read": "workspace.read",
    "workspace.readBlob": "workspace.read",
    "workspace.write": "workspace.write",
    "workspace.mkdir": "workspace.write",
    "workspace.delete": "workspace.delete",
    "workspace.search": "workspace.search",
    "workspace.pickDir": "workspace.read",
    "calls.list": "",
    "terminals.list": "",
    "terminals.createLocal": "",
    "terminals.createCloud": "",
    "terminals.rename": "",
    "terminals.unbind": "",
    "terminals.openRemote": "",
    "terminal.ensure": "host.view",
    "desktop.ensure": "",
    "pty.open": "process.pty",
    "pty.close": "process.pty",
    "pty.attach": "process.pty",
    "rc.attach": "host.view",
    "rc.ice": "host.view",
    "stream.send": "",
    "stream.close": "",
    "platform.api": "host.plugins",
    "plugins.changed": "host.plugins"
  };
  function isRpcRequest(raw) {
    const m = raw;
    return !!m && typeof m === "object" && m.v === PROTOCOL_VERSION && typeof m.method === "string";
  }
  function isRpcResponse(raw) {
    const m = raw;
    return !!m && typeof m === "object" && m.v === PROTOCOL_VERSION && typeof m.id === "string" && !("method" in m);
  }
  function isRpcPush(raw) {
    const m = raw;
    return !!m && typeof m === "object" && m.v === PROTOCOL_VERSION && typeof m.event === "string";
  }
  function isHostMethod(name) {
    return Object.prototype.hasOwnProperty.call(METHOD_CAPABILITY, name);
  }
  function methodAllowed(method, grants) {
    const cap = METHOD_CAPABILITY[method];
    return cap === "" || grants.includes(cap);
  }

  // packages/plugin-sdk/src/client.ts
  class HostError extends Error {
    method;
    code;
    constructor(message, method, code) {
      super(message);
      this.method = method;
      this.code = code;
      this.name = "HostError";
    }
  }
  var DEFAULT_TIMEOUT_MS = 90000;
  var LONG_TIMEOUT_MS = 11 * 60000;
  var HELLO_RETRY_MS = 250;
  var METHOD_TIMEOUT = {
    "action.run": LONG_TIMEOUT_MS,
    "desktop.ensure": 15 * 60000,
    "session.blob.put": 30 * 60000,
    "workspace.readBlob": 10 * 60000,
    "workspace.pickDir": LONG_TIMEOUT_MS
  };
  var seq = 0;
  function nextId(prefix) {
    seq += 1;
    const rand = typeof crypto !== "undefined" && typeof crypto.randomUUID === "function" ? crypto.randomUUID() : Math.random().toString(36).slice(2) + Date.now().toString(36);
    return `${prefix}-${seq}-${rand}`;
  }

  class HostClient {
    transport;
    pending = new Map;
    listeners = new Map;
    streams = new Map;
    hello = null;
    helloPromise = null;
    ctx = null;
    stop;
    constructor(transport) {
      this.transport = transport;
      this.stop = transport.listen((msg) => this.receive(msg));
    }
    ready() {
      if (this.helloPromise)
        return this.helloPromise;
      this.helloPromise = new Promise((resolve) => {
        const id = nextId("hello");
        const send = () => this.transport.send({ v: PROTOCOL_VERSION, id, method: "host.hello", params: {} });
        const retry = setInterval(send, HELLO_RETRY_MS);
        this.pending.set(id, {
          method: "host.hello",
          resolve: (v) => {
            clearInterval(retry);
            const res = v;
            this.hello = res;
            this.setContext(res.context);
            resolve(res);
          },
          reject: () => clearInterval(retry)
        });
        send();
      });
      return this.helloPromise;
    }
    context() {
      return this.ctx;
    }
    can(method) {
      return !!this.hello && this.hello.methods.includes(method);
    }
    async call(method, params, opts) {
      await this.ready();
      const id = nextId("rpc");
      const timeoutMs = opts?.timeoutMs ?? METHOD_TIMEOUT[method] ?? DEFAULT_TIMEOUT_MS;
      return new Promise((resolve, reject) => {
        const timer = setTimeout(() => {
          this.pending.delete(id);
          reject(new HostError(`宿主请求超时：${method}`, method, "timeout"));
        }, timeoutMs);
        this.pending.set(id, { method, resolve, reject, timer });
        this.transport.send({ v: PROTOCOL_VERSION, id, method, params });
      });
    }
    notify(method, params) {
      this.ready().then(() => this.transport.send({ v: PROTOCOL_VERSION, method, params }));
    }
    on(event, fn) {
      let set = this.listeners.get(event);
      if (!set) {
        set = new Set;
        this.listeners.set(event, set);
      }
      const cb = fn;
      set.add(cb);
      return () => set.delete(cb);
    }
    onContext(fn) {
      const off = this.on("context", fn);
      if (this.ctx)
        fn(this.ctx);
      else
        this.ready();
      return off;
    }
    openStream(method, params) {
      const streamId = nextId("stream");
      const sock = new HostSocket(this, streamId);
      this.streams.set(streamId, sock);
      this.call(method, { ...params, streamId }).catch((err) => {
        sock.fail(err instanceof Error ? err.message : String(err));
      });
      return sock;
    }
    dispose() {
      this.stop();
      for (const [id, p] of this.pending) {
        clearTimeout(p.timer);
        p.reject(new HostError("客户端已关闭", p.method, "disposed"));
        this.pending.delete(id);
      }
      for (const sock of this.streams.values())
        sock.fail("客户端已关闭");
    }
    forgetStream(streamId) {
      this.streams.delete(streamId);
    }
    setContext(ctx) {
      this.ctx = { ...ctx, env: { ...ctx.env } };
      this.emit("context", this.ctx);
    }
    emit(event, data) {
      for (const fn of this.listeners.get(event) || [])
        fn(data);
    }
    receive(msg) {
      if (isRpcResponse(msg)) {
        const p = this.pending.get(msg.id);
        if (!p)
          return;
        this.pending.delete(msg.id);
        clearTimeout(p.timer);
        if (msg.error)
          p.reject(new HostError(msg.error.message, p.method, msg.error.code));
        else
          p.resolve(msg.result ?? null);
        return;
      }
      if (!isRpcPush(msg))
        return;
      const event = msg.event;
      if (event === "context") {
        this.setContext(msg.data);
        return;
      }
      if (event === "env.changed") {
        const patch = msg.data.env;
        if (this.ctx) {
          const env = { ...this.ctx.env };
          for (const [k, v] of Object.entries(patch)) {
            if (v)
              env[k] = v;
            else
              delete env[k];
          }
          this.ctx = { ...this.ctx, env };
        }
        this.emit("env.changed", msg.data);
        if (this.ctx)
          this.emit("context", this.ctx);
        return;
      }
      if (event === "stream") {
        const ev = msg.data;
        this.streams.get(ev.streamId)?.dispatch(ev);
        this.emit("stream", ev);
        return;
      }
      this.emit(event, msg.data);
    }
  }

  class HostSocket {
    client;
    streamId;
    static CONNECTING = 0;
    static OPEN = 1;
    static CLOSED = 3;
    readyState = HostSocket.CONNECTING;
    onopen = null;
    onmessage = null;
    onerror = null;
    onclose = null;
    constructor(client, streamId) {
      this.client = client;
      this.streamId = streamId;
    }
    dispatch(ev) {
      if (ev.event === "open") {
        this.readyState = HostSocket.OPEN;
        this.onopen?.();
      } else if (ev.event === "message" && ev.data !== undefined) {
        this.onmessage?.({ data: ev.data });
      } else if (ev.event === "error") {
        this.onerror?.({ reason: ev.reason });
        if (this.readyState === HostSocket.CONNECTING)
          this.finish({ reason: ev.reason });
      } else if (ev.event === "close") {
        this.finish({ code: ev.code, reason: ev.reason });
      }
    }
    fail(reason) {
      if (this.readyState === HostSocket.CLOSED)
        return;
      this.onerror?.({ reason });
      this.finish({ reason });
    }
    send(data) {
      if (this.readyState !== HostSocket.OPEN)
        return;
      const payload = data instanceof Uint8Array ? data.slice().buffer : data;
      this.client.notify("stream.send", { streamId: this.streamId, data: payload });
    }
    close() {
      if (this.readyState === HostSocket.CLOSED)
        return;
      this.client.notify("stream.close", { streamId: this.streamId });
      this.finish({});
    }
    finish(ev) {
      if (this.readyState === HostSocket.CLOSED)
        return;
      this.readyState = HostSocket.CLOSED;
      this.client.forgetStream(this.streamId);
      this.onclose?.(ev);
    }
  }
  // packages/plugin-sdk/src/channel.ts
  var CHANNEL_WEB = "web";
  var CHANNEL_LISTEN_ALL = "*";
  function channelSocketUrl(httpOrigin, channel, opts) {
    const origin = httpOrigin.replace(/^http/i, (m) => m.toLowerCase() === "https" ? "wss" : "ws");
    const q = new URLSearchParams;
    q.set("channel", channel.trim() || CHANNEL_WEB);
    if (opts?.listenAll)
      q.set("listen", CHANNEL_LISTEN_ALL);
    if (opts?.sessionId)
      q.set("sessionId", opts.sessionId);
    return `${origin.replace(/\/$/, "")}/ws?${q.toString()}`;
  }
  function channelIngressBody(channel, text, attrs, sessionId) {
    const body = {
      channel: channel.trim(),
      text
    };
    if (attrs && Object.keys(attrs).length > 0)
      body.attrs = attrs;
    if (sessionId)
      body.sessionId = sessionId;
    return body;
  }

  // packages/plugin-sdk/src/index.ts
  function parentTransport() {
    let origin = "";
    return {
      send(msg) {
        window.parent.postMessage(msg, origin || "*");
      },
      listen(fn) {
        const onMessage = (ev) => {
          if (ev.source !== window.parent)
            return;
          if (!origin)
            origin = ev.origin;
          else if (ev.origin !== origin)
            return;
          fn(ev.data);
        };
        window.addEventListener("message", onMessage);
        return () => window.removeEventListener("message", onMessage);
      }
    };
  }
  var client = null;
  function host() {
    if (!client) {
      client = new HostClient(parentTransport());
      client.ready();
    }
    return client;
  }
  function onContext(fn) {
    return host().onContext(fn);
  }
  function toast(message, level = "info") {
    host().notify("ui.toast", { message, level });
  }
  function setDirty(dirty) {
    host().notify("ui.dirty", { dirty });
  }
  function resize(height) {
    host().notify("ui.resize", { height });
  }
  function setEnv(env) {
    return host().call("env.set", { env });
  }
  function emit(event, payload, mode = "request") {
    return host().call("event.emit", { event, payload, mode });
  }
  function runAction(action, input, plugin) {
    return host().call("action.run", { action, input, plugin });
  }
  function putSessionBlob(file, name) {
    return host().call("session.blob.put", { file, name });
  }
  var workspace = {
    list: (p) => host().call("workspace.list", p),
    read: (p) => host().call("workspace.read", p),
    readBlob: (p) => host().call("workspace.readBlob", p),
    write: (p) => host().call("workspace.write", p),
    mkdir: (p) => host().call("workspace.mkdir", p),
    delete: (p) => host().call("workspace.delete", p),
    search: (p) => host().call("workspace.search", p),
    pickDir: (p = {}) => host().call("workspace.pickDir", p)
  };
  function listCalls() {
    return host().call("calls.list", {});
  }
  function onCall(fn) {
    return host().on("call", fn);
  }
  function listTerminals() {
    return host().call("terminals.list", {});
  }
  function createLocalTerminal() {
    return host().call("terminals.createLocal", {});
  }
  function createCloudTerminal(flavor) {
    return host().call("terminals.createCloud", flavor ? { flavor } : {});
  }
  function renameTerminal(deviceId, displayName) {
    return host().call("terminals.rename", { deviceId, displayName });
  }
  function unbindTerminal(deviceId) {
    return host().call("terminals.unbind", { deviceId });
  }
  function openRemoteTerminal(deviceId, label) {
    return host().call("terminals.openRemote", { deviceId, label });
  }
  function ensureTerminal() {
    return host().call("terminal.ensure", {});
  }
  function ensureDesktop(deviceId, opts) {
    return host().call("desktop.ensure", {
      ...deviceId ? { deviceId } : {},
      ...opts?.force ? { force: true } : {}
    });
  }
  function ptyOpen(p) {
    return host().call("pty.open", p);
  }
  function ptyClose(ptyId) {
    return host().call("pty.close", { ptyId });
  }
  function ptyStream(ptyId) {
    return host().openStream("pty.attach", { ptyId });
  }
  function rcStream() {
    return host().openStream("rc.attach", {});
  }
  function rcIce() {
    return host().call("rc.ice", {});
  }
  async function api(method, path, body) {
    const res = await host().call("platform.api", { method, path, body });
    return { status: res.status, body: res.body };
  }
  async function apiDataUrl(path) {
    const res = await host().call("platform.api", { method: "GET", path, as: "dataUrl" });
    return res.dataUrl || "";
  }
  function pluginsChanged() {
    host().notify("plugins.changed", {});
  }

  // packages/plugin-sdk/src/browser.ts
  globalThis.AutoaiPluginSDK = exports_src;
})();
