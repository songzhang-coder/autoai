# 第三方许可证

> **非法律意见声明**：本目录中的清单与分类是工程侧的依赖许可信息汇总，**不构成法律意见**。尤其涉及 H.264/OpenH264 专利、二进制再分发和署名义务时，请由法务确认后再对外发布制品。

- 汇总清单（人工阅读）：[third-party-inventory.md](third-party-inventory.md)
- 仓库根声明：[NOTICE](../../NOTICE)

运行时依赖的许可证以各清单为准：

| 清单 | 范围 |
|---|---|
| `apps/server/go.mod` / `go.sum` | Go 网关 |
| `apps/runtime/Cargo.toml` / `Cargo.lock` | 无头 runtime |
| `apps/web/package.json`、根 `package.json`、`bun.lock` | Web / 工作区 |
| `apps/mobile/pubspec.yaml` / `pubspec.lock` | Flutter 移动端（待补扫） |

## 重新扫描（维护者）

在干净检出上执行，把摘要更新进 `third-party-inventory.md`；**不要提交**自动生成的逐包全文（HTML/CSV/Markdown 全表，体积大且易产生噪音）：

```bash
# Rust：导出逐包「名称 版本 许可证表达式」，再按表达式计数
# （--all-features 覆盖 headless/x11/audio 与各目标平台依赖；需要 cargo）
(cd apps/runtime && cargo metadata --format-version 1 --locked --all-features) \
  | python3 -c 'import json,sys; [print(p["name"], p["version"], p.get("license","")) for p in json.load(sys.stdin)["packages"]]' \
  | sort -u

# 可选：需要完整文本时再用 cargo-about 生成（不提交）
# (cd apps/runtime && cargo about generate about.hbs > /tmp/runtime-third-party.html)

# Go：核对模块缓存里的 LICENSE 文件（GOMODCACHE 下）
go list -m -f '{{.Path}} {{.Version}}' all
# 可选完整报告：go install github.com/google/go-licenses@latest
# (cd apps/server && go-licenses csv ./...)

# Bun / npm：读取本地安装树的 license 字段（先 bun install）
python3 - <<'PY'
import glob, json
seen = {}
for pj in glob.glob('node_modules/.bun/*/node_modules/*/package.json') + \
          glob.glob('node_modules/.bun/*/node_modules/@*/*/package.json'):
    try:
        d = json.load(open(pj))
    except Exception:
        continue
    if 'name' in d:
        seen[(d['name'], d.get('version'))] = d.get('license')
for (n, v), l in sorted(seen.items()):
    print(n, v, l)
PY
```

本仓库**不附带** Cursor CLI 或其它专有 Agent 二进制；其许可证由用户自行安装的发行版覆盖。
