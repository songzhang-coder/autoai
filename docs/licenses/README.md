# 第三方许可证

运行时依赖的许可证以各清单为准：

| 清单 | 范围 |
|---|---|
| `apps/server/go.mod` | Go 网关 |
| `apps/runtime/Cargo.toml` | 无头 runtime |
| `apps/web/package.json` 与根 `package.json` | Web / 工作区 |

汇总说明见仓库根 [NOTICE](../../NOTICE)。

## 重新扫描（维护者）

在干净检出上执行，把摘要挂进 MR 或更新本目录产物：

```bash
# Go（需 go install github.com/google/go-licenses@latest）
go-licenses report ./... --template /dev/stdout
# 在 apps/server 下：
# (cd apps/server && go-licenses csv ./...)

# Rust（需 cargo install cargo-about）
# (cd apps/runtime && cargo about generate about.hbs > ../licenses/runtime-third-party.html)

# Bun / npm
# (cd apps/web && bun pm ls)
```

本仓库**不附带** Cursor CLI 或其它专有 Agent 二进制；其许可证由用户自行安装的发行版覆盖。
