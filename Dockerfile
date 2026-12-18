# syntax=docker/dockerfile:1
# autobot 一体化镜像：多阶段构建 Web 工作台 + Go 网关（PostgreSQL 由 compose 提供）。

FROM oven/bun:1.3.11 AS webbuild
WORKDIR /src
COPY package.json bun.lock bunfig.toml tsconfig.json ./
COPY packages packages
COPY apps/web/package.json apps/web/
RUN bun install --frozen-lockfile
COPY apps/web apps/web
RUN bun run build:web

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
