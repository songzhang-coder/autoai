# 开发 Auto AI 插件

Agent 扩展能力以 **Codex 插件包** 为源格式，每个插件一个 GitLab 仓库分发。平台扩展字段写在清单 `autoai` 段，页面与会话控件写在 `ui.json`。契约 schema 在 `packages/plugin-contract/schemas/plugin-v3.schema.json`。

## 包格式

```text
my-plugin/
  .codex-plugin/plugin.json # Codex 清单 + autoai 扩展段
  skills/<name>/SKILL.md    # 插件指令（一个插件可带多条）
  .mcp.json                 # 可选，远程 http/sse MCP
  scripts/                  # runtime.actions 的动作脚本
  env.schema.json           # 可选，本插件持有的环境变量（JSON Schema）
  ui.json                   # 可选，会话字段 / 斜杠命令 / 页签 / 输入框上方面板 / 设置表单 / 事件订阅
```

源码在 GitLab 群组 `autoai-plugins` 的各插件仓库，`main` 即商店版本；`git clone 插件仓库到 `.plugins/<name>/`` 克隆到本仓库 `.plugins/<name>/` 开发，提交后推回 `main`。

### 清单（`.codex-plugin/plugin.json`）

| 字段 | 说明 |
|------|------|
| `name` / `version` | 必需 |
| `description` / `interface.*` | 商店展示（`displayName` / `logo` / `composerIcon` / `category`） |
| `skills` | 如 `./skills/` |
| `mcpServers` | 指向 `.mcp.json` |
| `autoai.capabilities` | 可选：`workspace` / `process` / `host` / `session`（`session: ["model"]` 写会话模型 `LLM_*`） |
| `autoai.runtime.actions` | 动作：`entry` 脚本、`inputSchema`、`agent`（暴露为 Agent 工具）、`view`（绑定页签）、`form` |
| `autoai.provides` | 扩展点（`question@1`、`computer@1`，见 `docs/plugin-kernel.md`） |
| `autoai.platforms` | 支持的终端系统：`linux` / `windows` / `macos` / `android` |

### 设置与 UI

**环境变量与设置表单**：`ui.json` 的 `env.schema` 指向 `env.schema.json`，其 `properties` 即本插件持有的环境变量（用户级与会话级两层）；`settings.keys` 列出插件中心设置表单展示的键，经 `/api/user/env/:plugin` 读取；保存时执行 `settings.action`，由动作的 `envPatch.user` 写用户级。

**`ui.json`**：

- `sessionFields`：契约字段；宿主贡献恒空，选择类交互改由插件 views 页签承担。
- `commands`：已启用插件贡献的 `/` 命令。
- `on`：事件订阅（`file.open` 等），见 `docs/plugin-kernel.md`。
- `views` / `overlays`：页签与输入框上方的表单面板（`slot: "form"`）；打开方式、提问、商店、Computer* 等由 `plugin.json` 的 `autoai.provides` 扩展点声明（见 `docs/plugin-kernel.md`）。外部 API 经 `plugin.fetch` 透明转发，插件自行鉴权。

## 平台 MCP

**`autoai-host`**（明文 HTTP `POST /api/mcp/host`，请求头 `X-AutoAI-Session-Id`）：`tools/list` 返回 `OpenUrl`、`Browser*` 与已启用插件里 `agent: true` 的动作（工具名 `plugin__<插件>__<动作>`，调用即在会话终端按动作协议执行，见 `docs/plugin-kernel.md` §3.4）。表单类动作经 `plugin.call` 推给宿主表单槽；打开文件由宿主本窗投递；页签由用户打开。

**平台实现的工具**：插件声明扩展点即获得。例如 desktop 插件声明 `{"point": "computer@1"}`，插件启用时平台给会话加 MCP server `computer`（`${AUTOAI_HTTP_ORIGIN}/api/mcp/computer`，带 Runner token 与会话 id 请求头），会话出现 `mcp__computer__*` 工具。

## 市场与安装

商店 = GitLab 插件群组（`GITLAB_PLUGIN_GROUP`，默认 `autoai-plugins`），每个插件一个仓库，`main` 即商店版本。每个用户首次使用插件中心时开通自己的 GitLab 账号。

已装插件 = `users/<用户>/autoai-plugins/<name>/` 下的 git 克隆：安装 `git clone`、更新 `git pull`、删除即删目录、改动经 `git push -o merge_request.create` 提交合并请求。会话快照记录 `{name, version, root}`，Agent、页签与设置从该目录加载。

## 技能加载：加载的是目录

一条技能是目录（`skills/<name>/`：`SKILL.md` + `reference.md` + `scripts/` + 资产）。agentloop 的加载器（斜杠命令与 `Skill` 工具）统一按目录加载：

1. `Base directory for this skill: <绝对路径>`；
2. 入口文档 `SKILL.md` 正文；
3. 目录内全部文件的清单（相对路径 + 大小）；
4. 小文本文件内联正文：单文件 ≤ 4KB、单次总计 ≤ 16KB；其余只列清单与绝对路径，由 `Read` / `Bash` 按需取。

压缩恢复用的也是这一份完整加载文本。

### 运行时目录环境变量

agentloop 会话把插件目录注入 Bash 环境（会话快照每轮重建）：

| 变量 | 含义 |
|------|------|
| `AUTOAI_SKILL_DIR_<SKILL>` | 指令目录绝对路径（如 `AUTOAI_SKILL_DIR_DEPLOY`） |
| `AUTOAI_PLUGIN_ROOT_<PLUGIN>` | 插件包根目录绝对路径 |
| `AUTOAI_PLUGIN_ROOTS` | 已启用插件根目录列表，冒号分隔，按插件名排序 |

键名规则：名字转大写，非字母数字折成 `_`（`auto-test` → `AUTO_TEST`）。SKILL.md 里引用脚本写 `"$AUTOAI_SKILL_DIR_<SKILL>/scripts/<name>.sh"`。
