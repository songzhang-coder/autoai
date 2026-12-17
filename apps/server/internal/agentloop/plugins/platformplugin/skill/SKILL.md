---
name: plugin
description: >-
  插件生命周期（GitLab 群组，每个插件一个仓库）：搜索商店、安装、更新、卸载、
  新建并上架自己的插件、改别人的插件时提交合并请求、审批合并请求、下架（归档）。用于搜插件、装插件、删插件、改插件、发布插件、合并请求、/plugin。
---

# Plugin（插件生命周期）

插件生命周期已并入平台。点开某个助手，在它的**设置**里管理这个助手的插件；Agent 用平台 REST 与工作空间 `git`。

- **商店** = GitLab 群组（默认 `autoai-plugins`），每个插件一个仓库，`main` 即商店版本。
- **已装插件** = 平台记录；工作空间克隆在 `autoai-plugins/<name>/`。
- 凭据：`.autoai/plugins-git-credentials`（git）、`.autoai/plugins-gitlab.json`（GitLab API）。
- 模板目录：`$AUTOAI_SKILL_DIR_PLUGIN/templates/`。

## Activation

- **命中词**：搜索插件 / 找插件 / 安装插件 / 删除插件 / 改插件 / 发布插件 / 插件市场 / 合并请求 / ui.json / /plugin。
- 激活首行：`[SKILL:plugin]`。

## 平台接口

会话环境带 `AUTOAI_HTTP_ORIGIN`、`AUTOAI_SESSION_ID`、`WS_WORKSPACE_DEVICE`。示例（`curl` 带 Cookie 或会话头；Runner 用 `X-AutoAI-Session-Id`）：

| 操作 | 方法与路径 |
|------|------------|
| 我的账号 | `GET /api/plugins/me` |
| 商店一页 | `GET /api/plugins/store?terminal=&query=&page=` |
| 已装 | `GET /api/plugins/installed?terminal=` |
| 安装 | `POST /api/plugins/<name>/install?terminal=` |
| 更新 | `POST /api/plugins/<name>/update?terminal=` |
| 卸载 | `DELETE /api/plugins/<name>?terminal=` |
| 本地 git 状态 | `GET /api/plugins/local?terminal=&fetch=` |
| 创建上架 | `POST /api/plugins/<name>/create?terminal=` |
| 提交 MR | `POST /api/plugins/<name>/merge-request?terminal=` body `{"title":"…"}` |
| MR 列表 | `GET /api/plugins/merge-requests?query=&page=` |
| 合并 / 关闭 | `POST /api/plugins/merge-requests/merge` 或 `/close` body `{"projectId":n,"iid":n}` |
| 下架 | `POST /api/plugins/archive` body `{"name":"…"}` 或 `{"projectId":n}` |
| 是否维护者 | `GET /api/plugins/is-maintainer` |

工作空间里改文件后用 `git -C autoai-plugins/<name> …`；推 `main` 或建 MR 优先调「提交 MR」接口。

## 流程

### 搜索与安装

1. 商店接口按关键词分页；用户确认后安装；新会话加载。
2. `updateAvailable` 为真时更新；卸载前若 `dirty`/`ahead` 先与用户确认。

### 修改与上架

1. 目录 `autoai-plugins/<name>/`；未装先安装。
2. 直接改文件；需要页签/设置/动作时从 `$AUTOAI_SKILL_DIR_PLUGIN/templates/` 取模板，替换 `{{NAME}}` / `{{PREFIX}}` / `{{DISPLAY_NAME}}` / `{{DESCRIPTION}}` / `{{VERSION}}`。
3. 升 `.codex-plugin/plugin.json` 的 `version`。
4. 调 merge-request 接口上架；维护者在设置弹窗「合并请求」或 MR 接口合并。
5. 再 update，把克隆快进到新 `main`。

### 新建插件

```text
POST /api/plugins/<name>/create?terminal=
```

创建后改 `autoai-plugins/<name>/`，再提交 MR。完整脚手架可从 `$AUTOAI_SKILL_DIR_PLUGIN/templates/` 复制。

细则：[reference.md](reference.md)。
