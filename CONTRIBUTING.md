# 贡献指南

欢迎贡献代码、文档与用例。

## 开发环境

- [Bun](https://bun.sh) >= 1.3.11
- Go 1.26+（与 `apps/server/go.mod` 一致）
- Rust 1.96+（编 `apps/runtime` / `bun run build:runtime` 时；`Cargo.lock` 锁定的依赖要求 1.96）
- Linux 上编 runtime 还需要 C 编译器、`pkg-config` 和 ALSA 开发头文件（Debian/Ubuntu：`build-essential pkg-config libasound2-dev`）
- PostgreSQL 14+

```bash
bun install
cp env.example .env   # 至少 DATABASE_URL；登录见 README「登录」
createdb autoai       # 或按 DATABASE_URL 建库；库不存在时网关启动会失败
bun run build:web
bun run build:server
set -a && source .env && set +a
./dist/server/agent-go
```

更完整的变量说明见 [env.example](env.example)。第三方组件见 [NOTICE](NOTICE)；按许可类型的速查摘要见 [docs/third-party-licenses.md](docs/third-party-licenses.md)。

## 分支与提交

1. 从默认分支开出 `feat/...`、`fix/...` 或 `docs/...`
2. 提交说明用 [Conventional Commits](https://www.conventionalcommits.org/)：`feat:` / `fix:` / `docs:` / `chore:` 等
3. 按 [.github/ISSUE_TEMPLATE](.github/ISSUE_TEMPLATE) 的模板提 Issue（Bug / Feature request），说明现象、组件与最小复现
4. 打开 Pull Request，按 [.github/PULL_REQUEST_TEMPLATE.md](.github/PULL_REQUEST_TEMPLATE.md) 说明动机、改动与验证方式

## 改动范围

| 改动 | 建议验收 |
|---|---|
| 前端 `apps/web` | `bun run build:web` |
| 网关 `apps/server` | `bun run build:server`；相关包 `go test` |
| 无头 runtime `apps/runtime` | `bun run build:runtime`；产物拷入 `AUTOAI_RUNTIME_ARTIFACTS` |
| 文档 | 链接可点、步骤可按文档复现 |

## 测试

```bash
cd apps/server && go test ./... -count=1   # 数据库相关测试需要 TEST_DATABASE_URL 或 DATABASE_URL，未设置时会跳过
go vet ./...                                      # CI 也会运行 vet
cd ../web && bun test                              # 前端单元测试（bun:test），CI 也会运行
```

插件商店与 `.plugins/` 为可选项：核心网关与工作台在未配置 `GITLAB_*` 时即可构建运行。

维护者发布与部署请按 [docs/release-checklist.md](docs/release-checklist.md) 执行，部署后可用 `scripts/smoke.sh` 做只读自检。

## 公开仓库

- 克隆地址是 `https://github.com/songzhang-coder/autobot.git`。
- 不要提交真实密钥、私钥、钉死的网关证书、内网主机、员工账号或公司域名。示例用 `example.com`、文档地址 `203.0.113.0/24` 和占位用户 `dev`。
- `scripts/deploy.ts` 不带默认主机：设置 `DEPLOY_HOST` 与 `DEPLOY_USER`。
- 移动端默认连本机 `http://127.0.0.1:8765`，TLS 走系统信任库。

## 行为准则

参与本项目即表示你同意遵守 [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)。

## 安全问题

请按 [SECURITY.md](SECURITY.md) 私下披露，先走披露渠道再公开讨论。
