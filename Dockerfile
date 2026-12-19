# autobot 一体化镜像：多阶段构建 Web 工作台 + Go 网关（PostgreSQL 由 compose 提供）。
# 不声明 `# syntax=` 前端指令：本文件未使用 BuildKit 专属语法，受限/内网镜像站下可避免拉取前端镜像元数据失败。
# 构建工具链版本需与 CI pin 一致（ci.yml / release-assets.yml 的 bun-version 与 package.json packageManager）。

FROM oven/bun:1.4.5 AS webbuild
WORKDIR /src
COPY package.json bun.lock bunfig.toml tsconfig.json ./
COPY packages packages
COPY apps/web/package.json apps/web/
RUN bun install --frozen-lockfile
COPY scripts scripts
COPY apps/web apps/web
# 根 workspace 已安装全部依赖，容器内跳过 build-web.ts 的 apps/web 内层 bun install。
RUN AUTOBOT_BUILD_WEB_SKIP_INSTALL=1 bun run build:web

FROM golang:1.26 AS serverbuild
WORKDIR /src/apps/server
COPY apps/server/go.mod apps/server/go.sum ./
RUN go mod download
COPY apps/server ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/agent-go ./cmd/agent

FROM debian:bookworm-slim AS runtime
RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates curl \
  && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=serverbuild /out/agent-go /app/dist/server/agent-go
COPY --from=webbuild /src/dist/web /app/dist/web
RUN mkdir -p /app/.ws-agents
ENV WS_STATIC_DIR=/app/dist/web \
    WS_AGENTS_ROOT=/app/.ws-agents \
    WS_PORT=8765 \
    WS_LISTEN=0.0.0.0
EXPOSE 8765
CMD ["/app/dist/server/agent-go"]
