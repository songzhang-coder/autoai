# @auto-ai/agent

Linux RPM 分发包内的主包布局；安装后位于 `/opt/autoai/lib/node_modules/@auto-ai/agent`。

## 安装

随 RPM 分发包一起安装，安装后直接执行 `autoai`。

## 运行

```bash
cd /path/to/your/project
autoai
```

配置见 [env.example](../../env.example)。默认监听 8765 端口并绑定全部网卡；本机打开 `http://127.0.0.1:8765/`。

## 从源码仓库运行

这个启动器只用于 RPM 安装布局，不能直接从源码仓库运行。`bin/agent.js` 会导入
`../lib/launcher-env.js`，但 `lib/` 是打包时生成的目录（见根目录 `.gitignore`），源码仓库里没有它，
所以执行 `node packages/agent/bin/agent.js` 会报 `ERR_MODULE_NOT_FOUND`。

从源码构建时，请直接运行网关二进制：

```bash
bun install
bun run build:server
./dist/server/agent-go
```
