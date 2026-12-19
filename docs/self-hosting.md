# autobot 自助部署与长期运维

> 面向希望把 autobot 长期跑在自己服务器上的用户。读完你可以完成：环境变量配置 → systemd 托管 → Nginx HTTPS 反代（含 WebSocket）→ 备份/升级/回滚 → 上线自检。
> 相关文档：[5 分钟上手](quickstart.md)、[发布与部署清单](release-checklist.md)、[常见问题](faq.md)、[模型配置](llm-config.md)、[密钥加密设计](llm-providers-secrets.md)。

## 1. 组件与目录建议

| 组件 | 说明 | 建议路径 |
|---|---|---|
| Go 网关 `agent-go` | HTTP API + 静态前端 + `/ws` 实时通道 | `/opt/autobot/dist/server/agent-go` |
| 前端静态文件 | `bun run build:web` 产物 | `/opt/autobot/dist/web` |
| 数据目录 | 工作区、插件、会话工作目录 | `/var/lib/autobot/agents` |
| 下载目录 | 上传/下载临时文件 | `/var/lib/autobot/download` |
| env 文件 | 仅 root / 运行用户可读 | `/etc/autobot/gateway.env`（`chmod 600`，`chown autobot:autobot`） |
| 日志 | 由 systemd/journald 或启动重定向收集 | `journalctl -u autobot-gateway` |
| PostgreSQL | 独立服务，仅监听本机 | `127.0.0.1:5432` 或 `15432` |

> 原则：**网关与数据库尽量同机、数据库只监听 `127.0.0.1`**；对外只暴露 Nginx 的 443。
> Linux 宿主最低建议 **Ubuntu 22.04 / glibc ≥ 2.35**：官方 CI 预编译 runtime 在 ubuntu-22.04 构建；24.04 构建的 binary 需要 GLIBC_2.38/2.39，无法在 22.04 运行。

## 2. 环境变量参考

> 下表只列变量名、用途与占位示例，**不要把真实密钥写进仓库、Issue 或聊天**。示例中的 `<...>` 都需替换为你自己的值。
> 实际变量以 `apps/server` 代码为准；未列出的可选变量可按需查阅源码。env 文件建议 `chmod 600`。

### 基础与网络

| 变量 | 用途 | 默认/示例占位 |
|---|---|---|
| `WS_LISTEN` | 网关监听地址 | `127.0.0.1`（由 Nginx 反代时保持本机） |
| `WS_PORT` | 网关监听端口 | `18080` |
| `WS_STATIC_DIR` | 前端静态目录 | `/opt/autobot/dist/web` |
| `WS_AGENTS_ROOT` | 助手工作区根目录 | `/var/lib/autobot/agents` |
| `WS_DOWNLOAD_DIR` | 下载/临时文件目录 | `/var/lib/autobot/download` |
| `AUTOAI_RUNTIME_ARTIFACTS` | runtime 制品目录（覆盖默认相对路径） | `/opt/autobot/runtime-artifacts` |
| `AUTH_PUBLIC_URL` | 对外访问地址（登录回跳、绝对链接） | `https://autobot.example.com` |
| `AUTOAI_HTTP_ORIGIN` | 允许的 Web 来源（CORS/Origin） | `https://autobot.example.com` |
| `WS_TLS` / `WS_TLS_CERT` / `WS_TLS_KEY` | 网关自身终止 TLS（通常交给 Nginx，置 `0`） | `0` / `<cert-path>` / `<key-path>` |
| `LOG_LEVEL` | 日志级别 | `info` |
| `DATABASE_URL` | PostgreSQL 连接串 | `postgres://<user>:<password>@127.0.0.1:15432/<db>?sslmode=disable` |

### 安全与登录

| 变量 | 用途 | 默认/示例占位 |
|---|---|---|
| `WS_LOCAL_LOGIN` | 开启零配置本地登录（`/api/auth/local/login`）；**仅本机开发/体验，生产必须关闭** | `0`（生产建议不设或 `0`） |
| `AUTOBOT_SECRET_KEY` | 模型服务商密钥的静态加密主密钥（AES-256-GCM）；**务必与数据库分开备份** | `<32 字节随机主密钥>`（建议用 `openssl rand -base64 32` 生成） |
| `AUTOBOT_SECRET_KEY_VERSION` | 主密钥版本号，用于轮换 | `1` |
| `AUTOBOT_SECRET_KEYS` | 旧版主密钥列表（轮换过渡期解密用） | `<旧版本=旧密钥,...>`（按实现格式填写） |
| `GOOGLE_*` / `OIDC_*` | Google / OIDC 登录配置（详见 `docs/google-login.md`、`docs/sso-oidc.md`） | `<client-id>` / `<client-secret>` 等 |

### 模型（LLM_*，可选；数据库默认模型优先）

| 变量 | 用途 | 默认/示例占位 |
|---|---|---|
| `LLM_PROVIDER` | 协议类型 | `openai`（兼容 OpenAI 的接口） |
| `LLM_BASE_URL` | 模型服务 Base URL | `https://llm.example.com/v1` |
| `LLM_MODEL` | 默认模型名 | `<model-name>` |
| `LLM_API_KEY` | 模型服务 API Key | `<api-key>` |
| `LLM_AUTH_TOKEN` | 以 Bearer Token 方式鉴权时的 token（与 `LLM_API_KEY` 二选一） | `<auth-token>` |

> 也可以在页面「模型设置」/`/settings/models` 里配置服务商（写入数据库并加密）；数据库默认服务商优先于 `LLM_*`，切换后热生效、无需重启。环境变量里的密钥只放在 env 文件，**不要写进命令行参数或日志**。

## 3. systemd unit 示例

把下面保存为 `/etc/systemd/system/autobot-gateway.service`（按需调整路径与用户）：

```ini
[Unit]
Description=autobot gateway
After=network-online.target postgresql.service
Wants=network-online.target

[Service]
Type=simple
User=autobot
Group=autobot
WorkingDirectory=/opt/autobot
EnvironmentFile=/etc/autobot/gateway.env
ExecStart=/opt/autobot/dist/server/agent-go
Restart=on-failure
RestartSec=5
TimeoutStopSec=20

# 最小权限建议
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/autobot
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictSUIDSGID=true
LockPersonality=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
UMask=0077

[Install]
WantedBy=multi-user.target
```

启用与查看日志：

```bash
sudo useradd --system --home /var/lib/autobot --shell /usr/sbin/nologin autobot
sudo install -d -o autobot -g autobot -m 750 /opt/autobot /var/lib/autobot
sudo install -m 600 -o root -g root /dev/null /etc/autobot/gateway.env   # 填入环境变量后保持 600
sudo chown autobot:autobot /etc/autobot/gateway.env
sudo systemctl daemon-reload
sudo systemctl enable --now autobot-gateway
journalctl -u autobot-gateway -f
```

说明：若 gateway 需要把日志写文件、或 runtime 需要访问其它目录，请把对应路径加入 `ReadWritePaths`；不要为了省事直接 `ProtectSystem=false`。

## 4. Nginx 反向代理 + WebSocket + HTTPS 示例

```nginx
# /etc/nginx/conf.d/autobot.conf
map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen 80;
    server_name autobot.example.com;
    return 301 https://$host$request_uri;
}

server {
    listen 443 ssl http2;
    server_name autobot.example.com;

    ssl_certificate     /etc/letsencrypt/live/autobot.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/autobot.example.com/privkey.pem;
    # 其它 TLS 参数按你的 Nginx 基线配置

    client_max_body_size 64m;

    location / {
        proxy_pass http://127.0.0.1:18080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # WebSocket（/ws 与 runtime 设备通道）
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
        proxy_buffering off;
    }
}
```

检查并重载：`sudo nginx -t && sudo systemctl reload nginx`。
若使用 Cloudflare 等 CDN，请确认其 WebSocket 超时设置足够长；登录 Cookie 需保持 `Secure`/同源，不要把 `AUTOAI_HTTP_ORIGIN` 配成与对外域名不一致的值。

## 4.5 从 GitHub Release 下载预编译产物（可选）

不想在本机编译时，可直接从 [GitHub Releases](https://github.com/songzhang-coder/autobot/releases) 下载对应版本：

```bash
VER=0.2.14
BASE="https://github.com/songzhang-coder/autobot/releases/download/v${VER}"

mkdir -p /opt/autobot/dist/server /opt/autobot/dist/web /opt/autobot/.ws-agents/runtime-artifacts
curl -fL -o /opt/autobot/dist/server/agent-go              "${BASE}/autobot-server-linux-x64"
curl -fL -o /opt/autobot/.ws-agents/runtime-artifacts/autoai-runtime-linux-x64 "${BASE}/autoai-runtime-linux-x64"
curl -fL -o /opt/autobot/.ws-agents/runtime-artifacts/autoai-runtime-linux-x64.json "${BASE}/autoai-runtime-linux-x64.json"
curl -fL -o /tmp/autobot-web.tar.gz                        "${BASE}/autobot-web-${VER}.tar.gz"
curl -fL -o /tmp/SHA256SUMS.txt                            "${BASE}/SHA256SUMS.txt"

# 校验（在下载目录执行）
sha256sum -c /tmp/SHA256SUMS.txt

chmod +x /opt/autobot/dist/server/agent-go
tar -xzf /tmp/autobot-web.tar.gz -C /opt/autobot/dist/web
```

- **放哪里**：`autobot-server-linux-x64` → `dist/server/agent-go`（重命名并 `chmod +x`）；`autobot-web-<version>.tar.gz` 解包到 `dist/web/`（tar 根目录即 `index.html`/`assets/`）；`autoai-runtime-linux-x64` → `.ws-agents/runtime-artifacts/autoai-runtime-linux-x64`；同名 `.json` 是版本/哈希清单，放在二进制旁边，**建议保留**（`/api/runtime/version`、`scripts/smoke.sh` 依赖它；缺失时可用 `bun run build:runtime` 重新生成）。
- 运行时制品目录也可由 `AUTOAI_RUNTIME_ARTIFACTS` 指向其它路径，保持文件名不变即可。
- 维护者发布说明：tag push/手动触发的 CI `release-assets` 工作流会以固定工具链（Go 1.26.12 / Bun 1.4.5 / Rust 1.96.0）构建并上传 server、web、Linux runtime(+`.json`，runtime 在 ubuntu-22.04 上构建以保持 glibc 2.35 兼容) 与 SHA256SUMS；发布标准即 CI 构建产物，部署后执行 `scripts/verify-release-assets.sh --tag vX.Y.Z` 硬校验 Release 资产 sha 与部署文件一致（不一致即失败）。
- 启动后执行 `scripts/smoke.sh`（参数见上一节）确认 `/healthz`、`/` 哈希与 runtime 版本；`SHA256SUMS.txt` 由 Release 正文/资产提供，下载后务必先校验。

## 5. 备份、升级与回滚

### 5.1 备份（建议每日定时）

```bash
# 1) 数据库（把 <...> 换成你的连接串）
pg_dump --format=custom --file="/var/backups/autobot/autobot-$(date +%F).dump" \
  "postgres://<user>:<password>@127.0.0.1:15432/<db>?sslmode=disable"

# 2) 工作区/数据目录（建议停写或做快照；至少包含 agents 与必要上传）
tar -czf "/var/backups/autobot/data-$(date +%F).tar.gz" -C /var/lib/autobot agents

# 3) 部署工件与配置
tar -czf "/var/backups/autobot/dist-$(date +%F).tar.gz" -C /opt/autobot dist
# gateway.env 建议离线加密保存，不要与数据库备份放在同一台机器
```

要点：**`AUTOBOT_SECRET_KEY` / 旧密钥必须与数据库备份分开妥善保管**；丢失主密钥将无法解密已保存的服务商 Key。

### 5.2 升级

1. 先看 [docs/release-checklist.md](release-checklist.md)，记录当前版本与哈希（`scripts/smoke.sh` 会核对）。
2. 备份（见 5.1），尤其是数据库与 `gateway.env`。
3. 拉取/下载新版本并构建（或从 GitHub Releases 获取制品）：
   ```bash
   git fetch --tags && git checkout vX.Y.Z
   bun install --frozen-lockfile
   bun run build:web && bun run build:server
   # 需要时可重建 runtime：bun run build:runtime
   ```
4. 按备份→停止服务→替换 `dist/web`、`dist/server/agent-go`、runtime 制品→启动的顺序切换：
   ```bash
   sudo systemctl stop autobot-gateway
   # 替换 /opt/autobot/dist/... 与 runtime 制品（保持目录内临时文件+mv 原子替换）
   sudo systemctl start autobot-gateway
   ```
5. 线上只读自检（不写库、不登录、不重启）：
   ```bash
   scripts/smoke.sh --base-url https://autobot.example.com \
     --static-dir /opt/autobot/dist/web \
     --server-file /opt/autobot/dist/server/agent-go \
     --runtime-file /opt/autobot/runtime-artifacts/autoai-runtime-linux-x64 \
     --log /var/log/autobot/gateway.log --pidfile /run/autobot/gateway.pid
   ```
   若用 systemd 且未写 pidfile/日志文件，可省略 `--log`/`--pidfile`（对应项会显示 SKIP），其余检查仍会执行。
6. 浏览器核对 `/settings/models` 深链、登录/登出周期与模型状态。

### 5.3 回滚

1. `sudo systemctl stop autobot-gateway`。
2. 用升级前的备份恢复数据库（`pg_restore`）、`dist/` 与 runtime 制品；恢复 `gateway.env`（若变更过）。
3. `sudo systemctl start autobot-gateway`，再跑一次 `scripts/smoke.sh` 确认 `/healthz`、`/` 哈希与 runtime 版本回到旧版本。
4. 需要回退源码时切回旧 tag 或 `git revert` 后按 [release-checklist.md](release-checklist.md) 重新发布。

## 6. 安全提示

- **`WS_LOCAL_LOGIN=1` 只用于本机体验**：任何能访问端口的人都能以本地用户进入；生产请关闭并使用 Google/OIDC 或反代认证。
- **密钥只放 env 文件**：`chmod 600`，不要进入仓库、命令行参数、日志或 Issue；`AUTOBOT_SECRET_KEY(_VERSION)` 与数据库分开备份。
- **日志不落密钥**：网关默认不回显模型 Key（接口只返回 `hasApiKey` 等布尔值）；排查时也不要 `cat` 或分享 `gateway.env`。
- **设备票据保密**：添加本机生成的一次性安装命令包含设备令牌，泄露后请重新生成；在已运行 AutoAI runtime 的机器上安装时保留 `--no-restart`，避免停掉自身 runtime。
- **网络暴露面最小化**：PostgreSQL 仅监听 `127.0.0.1`；网关监听 `127.0.0.1` 由 Nginx 终止 TLS；只开放 80/443。
- **定期巡检**：`scripts/smoke.sh` + 查看 `journalctl -u autobot-gateway` 的 ERROR 行 + 检查备份可恢复性。

## 7. 故障排查

- `/healthz` 非 200：看 `journalctl -u autobot-gateway` 启动日志（数据库连接、端口占用、静态目录）。
- 页面 401：检查 Nginx 是否转发 Cookie、`AUTH_PUBLIC_URL`/`AUTOAI_HTTP_ORIGIN` 是否与对外域名一致。
- WebSocket 断连：确认 `Upgrade`/`Connection` 头与 `proxy_read_timeout`。
- 模型未配置：`/api/llm/status` 看 `source`；或在 `/settings/models` 添加服务商。
- 更多问题见 [docs/faq.md](faq.md)。
