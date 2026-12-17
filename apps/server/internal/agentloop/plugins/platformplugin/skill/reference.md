# plugin — reference

插件包格式（契约 v3）、Host UI 字段、以及本插件脚本对应的平台 API。

## 工作空间约定

平台在终端就绪时为用户开通 GitLab 账号，并写入工作空间（路径相对工作区根）：

| 路径 | 内容 |
|------|------|
| `.autoai/plugins-gitlab.json` | `{gitlabUrl, group, username, token}`，脚本调 GitLab API 用 |
| `.autoai/plugins-git-credentials` | git credential store 文件；全局 git 配置 `credential.<gitlabUrl>.helper` 指向它 |
| `autoai-plugins/<name>/` | 已装插件的克隆，平台按已装版本对齐 |

已装插件由平台记录（插件名、版本、商店 `main` 的提交与该提交的清单、`ui.json`、`env.schema`、`.mcp.json`、技能入口文档、图标）。
插件中心页签与 `scripts/plugin.py` 经平台接口安装、更新、卸载（页签经宿主 `platform.api` 代发，脚本以本会话身份调用，都带 `?terminal=`）：

| 平台接口 | 作用 |
|------|----------|
| `GET /api/plugins/store?query=&page=&pageSize=` | 商店一页：插件群组下未归档的仓库按路径排序，`query` 按名称、展示名与说明过滤；条目 `name` / `displayName` / `description` / `version` / `shortDescription` / `defaultPrompt` / `projectId` / `installed` / `iconUrl` / `error`，信封带 `total` / `page` / `pageSize` |
| `GET /api/plugins/installed` | 已装插件：`name` / `displayName` / `version` / `commit` / `iconUrl` / `updateAvailable` / `error` / `syncError` |
| `POST /api/plugins/{name}/install` | 安装商店 `main` 最新提交，随后对齐该终端工作空间；返回该插件摘要 |
| `POST /api/plugins/{name}/update` | 更新到商店 `main` 最新提交 |
| `DELETE /api/plugins/{name}` | 卸载，并删除该终端的 `autoai-plugins/<name>/` |

终端就绪时平台对齐工作空间：没有克隆的插件克隆并停在已装提交，提交不同的快进到已装提交；克隆里的文件改动保持原样。

其余操作经 runtime 动作 `center`（`scripts/center.py`，`input.OP` 选操作，实现在 `scripts/plugin.py`）在工作空间执行：

| 脚本 | 实际操作 |
|------|----------|
| `local` / `status` | `git status --porcelain`、`git fetch`（60 秒内复用）、`git rev-list --left-right --count HEAD...@{u}`，各插件并行 |
| `mr` | `git add -A`、`git commit`、`git push -o merge_request.create -o merge_request.target=main origin HEAD:refs/heads/mr/<用户>-<时间>` |
| `mrs` | GitLab `GET groups/:group/merge_requests?state=opened&order_by=created_at&sort=desc`（`search` 搜索，`page` 分页） |
| `mr-merge` / `mr-close` | GitLab `PUT projects/:id/merge_requests/:iid/merge` / `PUT … {state_event: close}` |
| `archive` | GitLab `POST projects/:id/archive` |

权限全部由 GitLab 决定：网关环境变量 `PLUGIN_MAINTAINERS` 里的账号开通为群组 Maintainer（可合并、归档），其他人是 Developer（可建仓库、推 `mr/` 分支、开合并请求）。`main` 受保护，经合并请求更新。
用户第一次使用时，平台把群组里带 topic `default` 的仓库与工作空间 `autoai-plugins/` 里已有的插件克隆记为已装。
仓库路径即插件名；GitLab 保留的名字（如 `files`）仓库路径为 `<name>-plugin`，本地目录仍是 `autoai-plugins/<name>`。

## 目录结构

```text
<plugin>/
  .codex-plugin/plugin.json  # 清单（Codex 格式 + 平台扩展字段）
  ui.json                    # Host UI
  env.schema.json            # 本插件持有的环境变量（JSON Schema）
  skills/<skill>/SKILL.md
  scripts/                   # 插件脚本
  .mcp.json                  # 可选，远程
  assets/                    # 可选 logo
```

## ui.json 区块

| 区块 | 渲染位置 | 说明 |
|------|----------|------|
| `views` | 内容区「+」可新增的页签类型 | `embed` 静态页（`content.entry`）；会话选择（模型、仓库、主机等）写在页签 UI 内，经 `sdk.runAction` 调动作并用 `envPatch.session` 写入 |
| `overlays` | 输入框上方 | `slot: "form"`：输入框上方的宿主槽位；声明 `view` 时收到绑定该 view 的动作调用 |
| `commands` | `/` 斜杠菜单 | 已启用插件可见 |
| `env` | 环境变量归属 | `schema` 指向 `env.schema.json`，见「环境变量与密钥」 |
| `settings` | 插件中心「插件设置」 | `keys` 列设置表单展示的键，`action` 是保存时执行的动作，见「设置表单」 |
| `on` | 事件订阅 | 见「事件」 |

## WidgetContent 公共字段

| 字段 | 用途 |
|------|------|
| `action` | 取数动作：`plugin.json` `autoai.runtime.actions` 里的动作 id，在会话终端执行，信封 `result` 即响应 |
| `entry` | `embed` 页签的静态页路径（如 `ui/index.html`） |
| `items` | 响应数组路径 |
| `value`, `label` | 选项字段映射 |
| `refreshSec` | 列表自动刷新秒数 |

## 外部 API

取数与鉴权都写在插件动作里：动作从请求的 `env` 读配置自行拼请求头 / 签名，结果放进信封 `result`。前端只经 `content.action` / `sdk.runAction` 触发动作，外部地址由动作访问。

## 最小 views 与页内选择

**内容页签**

```json
{
  "id": "main",
  "title": "页面",
  "order": 10,
  "content": { "entry": "./ui/page.html" }
}
```

**动作与表单**

插件只有一种执行机制：`plugin.json` 的 `autoai.runtime.actions` 声明动作命令，平台在会话终端按动作协议执行（见下文「runtime actions」）。插件页按钮（含页内选择）、设置保存、事件投递（含模型经 `Emit` 发的事件）都走这同一条调用路径。页内选择经 `runAction` 调动作，动作以信封 `envPatch.session` 写入会话键。

- 提问用户：`Reply type=form` / `Emit question` → 登记待决策 + `channel.reply`，立刻返回；作答后 wake。
- 打开文件 / 展开目录：宿主本窗打开「文件」页签并投递路径；模型 Emit 不自动开页签。
- 页签由用户打开；插件页按 `onContext` / `visible` 自行刷新数据。

需要持久化的数据存在本插件的用户级环境变量里（在 `env.schema.json` 声明为数组或对象），按请求 `session.id` 分条目：动作从请求 `env` 读（JSON 文本），信封 `envPatch.user` 整体写回该键。页面加载时执行一个只读动作读取当前值（`runAction(action, input)`），可见时再拉。

**插件页 SDK**

嵌入页运行在**插件独立源**（与主站不同源，不带用户 Cookie），平台能力一律经宿主 RPC 调用，SDK 是唯一入口。手写 HTML 页把 [templates/plugin-sdk.js](templates/plugin-sdk.js) 复制到页面同目录，`<script src="plugin-sdk.js">` 后用 `window.AutoaiPluginSDK`；有构建的 UI 把 [templates/plugin-sdk/](templates/plugin-sdk/) 目录复制到 `ui/src/plugin-sdk/` 后 `import { onContext, … } from './plugin-sdk'`。模板：[templates/ui-page.html.tmpl](templates/ui-page.html.tmpl)。

- `onContext(ctx => …)`：上下文 `{ plugin, view, sessionId, tabKey, env, visible }`，`env` 含本插件可见的键（平台保留键与本插件 `env.schema.json` 里的非密钥字符串键）；`view.watchEnvKeys` 里的键变化时自动合并并再次回调。切会话推整份上下文（新 `sessionId` 与随会话变化的 `env`），同会话内 env 变更推 `env.changed` 增量。页签全局，切会话不重建：按会话取的数据在 `sessionId` 变化时重拉；`visible` 为 false 时只记下待刷新，回到可见再拉、再连流。
- `setEnv({ KEY: 'v' })`：写会话级的本插件非密钥字符串键与 `CWD`。
- `toast(msg, level)`、`setDirty(bool)`、`resize(px)`。
- `emit(event, payload, mode?)`：在本会话发事件（见「事件」），`mode` 缺省 `request`，返回订阅者的结果；如 `emit('file.open', { file, line? })`、`emit('folder.open', { dir })`、`emit('url.open', { url })`。
- `runAction(action, input, plugin?)`：执行 runtime 动作，返回动作 `result`。
- `host().can(method)`：本插件能否调用某方法；`host().call(method, params)` 是所有封装背后的通用调用，失败抛 `HostError`。

包内资源用相对路径引用。需要能力的方法按 `autoai.capabilities` 放行：

| SDK 方法 | 需要的 capability | 说明 |
|----------|-------------------|------|
| `workspace.list/read` | `workspace: ["read"]` | 路径相对会话 CWD；`cwd: "."` 以工作区根为基准 |
| `workspace.write/mkdir` | `workspace: ["write"]` | `write` 的 `encoding: "base64"` 写二进制 |
| `workspace.delete` | `workspace: ["delete"]` | 带 `recursive: true` 删非空目录 |
| `workspace.search` | `workspace: ["search"]` | 返回 `{ matches: [{ path, line, text }] }` |
| `ptyOpen` / `ptyClose` / `ptyStream(ptyId)` | `process: ["pty"]` | 平台只起 argv；`ptyStream` 返回类 WebSocket 对象，只能附着、关闭本页面创建的 PTY |
| `ensureTerminal()`、`rcStream()` | `host: ["view"]` | 远程画面：确保会话终端就绪、附着 rc/2 远控流 |
| `runAction(…, plugin)` 调其它插件 | `host: ["plugins"]` | 本插件动作无需 capability；由平台内核按调用方插件判定 |
| `api(method, path, body)`、`apiDataUrl(path)`、`pluginsChanged()` | `host: ["plugins"]` | 插件中心专用：宿主代发插件目录、图标与插件设置接口 |
| `listCalls()`、`onCall()` | 无 | 只涉及绑定到本 view 的调用 |

页签与输入框上的表单面板一律渲染插件 HTML：`content.entry` 指向包内页面。

## 事件（on）

插件之间靠事件协作：发送方发一个「我要做什么」，订阅了该事件的插件动作来处理。插件在 `ui.json` 的 `on` 里订阅：

```json
"on": [
  { "event": "file.open", "action": "open", "title": "代码编辑", "order": 10 },
  { "event": "file.open", "action": "preview", "when": { "file": ["*.docx", "*.pdf"] } }
]
```

- `action` 是本插件 `autoai.runtime.actions` 里的动作，动作 `input` 即事件参数，信封 `result` 即请求结果；动作声明 `view` 时调用推送给该页签，页签按上文「动作与页签绑定」的时机打开。
- `when` 对事件参数的字符串字段做 glob 匹配（`*` 匹配任意字符，大小写不敏感），所有字段都命中才投递。
- 投递方式由发送方决定：`request` 交给一个订阅者并返回结果，用户在界面触发且有多个订阅者时弹「打开方式」（列 `title`，按 `order` 从小到大），其余场景取 `order` 最小的；`notify` 投给全部订阅者。
- 事件名用小写点分（如 `file.open`）。约定事件：

| 事件 | 参数 | 发送方 | 无订阅者时 |
|------|------|--------|-----------|
| `file.open` | `{ file, line? }`，`file` 相对会话 CWD | 聊天里的文件链接、插件页、模型 | 提示没有可以处理它的插件 |
| `folder.open` | `{ dir }`，相对工作区根 | 插件页、模型 | 同上 |
| `url.open` | `{ url }` | 聊天里的链接、插件页 | 系统浏览器打开 |
| `view.open` | `{ plugin, view? }` | 模型 | 订阅者返回上下文；页签由用户打开 |

对用户开口（文本 / 图 / 视频 / 音频 / 文件 / 当轮表单）用 Host 工具 **`Reply`**（`channel.reply`），不是 Emit 事件。
| `turn.started` | `{}` | 平台，每轮对话开始前 | 直接开始 |

插件也可以定义自己的事件（如 `remote.exec`），在技能里写明事件名、参数与结果。

## 模型怎么用插件

模型从插件拿到三样东西：

1. **环境变量**：会话字段写的值进工具进程环境，并作为「Session environment」段进上下文。
2. **MCP**：插件 `.mcp.json` 声明的远程 server。
3. **技能**：插件 `skills/` 下的说明，告诉模型何时做什么。

模型调用插件动作统一走平台 MCP `autoai-host` 的 `Emit` 工具：`{ event, payload, mode }`，`mode` 默认 `request`（返回订阅者的 `result`），`notify` 投给全部订阅者立即返回。技能里写清楚要发的事件与 payload，例如：

```json
{ "event": "file.open", "payload": { "file": "src/main.go", "line": 42 } }
```

`turn.started` 的订阅者在每轮开始前按 `order` 依次执行，用 `envPatch.session` 写的值本轮即生效（如按用户刚改的设置刷新会话模型）；任一订阅者失败时本轮不开始，失败原因显示在会话里。动作在每轮都会执行，保持轻量。

## .codex-plugin/plugin.json 字段

```json
{
  "name": "myplugin",
  "version": "1.0.0",
  "description": "…",
  "skills": "./skills/",
  "mcpServers": "./.mcp.json",
  "interface": {
    "displayName": "展示名",
    "logo": "./assets/logo.png",
    "composerIcon": "./assets/icon.png",
    "category": "Productivity"
  },
  "autoai": {
    "autoUpdate": true
  }
}
```

`autoai.autoUpdate: true`：平台定期把本插件的已装版本更新到商店 `main` 并同步到工作空间（插件中心这类负责更新其它插件的插件使用）。

`autoai.platforms`：插件能运行的终端系统，取值 `linux`（含云桌面）、`windows`、`macos`、`android`。写了就只在这些系统的终端上加载；脚本依赖某个系统独有的命令时按实际支持的系统列出，跨平台的插件省略此字段。

`name`、`version` 和 `autoai.apiVersion: "3"` 必填；嵌入页用到宿主桥能力时按上表写 `autoai.capabilities`。要让模型知道的状态写成会话字段的环境变量（运行时把它们渲染进上下文的「Session environment」段），变量的含义与用法写在插件技能里。

## runtime actions

```json
"autoai": {
  "runtime": {
    "actions": {
      "exec": {
        "command": {
          "default": ["python3", "scripts/exec.py"],
          "windows": ["python", "scripts/exec.py"]
        },
        "timeoutMs": 120000,
        "view": "cli",
        "description": "动作说明"
      }
    }
  }
}
```

| 字段 | 说明 |
|------|------|
| `command` | 按终端系统选的 argv：`linux` / `windows` / `macos` / `android`，其余系统用 `default`。工作目录是插件克隆目录，argv 里的相对路径指向包内文件（加载时校验存在） |
| `timeoutMs` | 超时，默认 60 秒；到时平台结束进程 |
| `view` | 可选，绑定的 `views[].id`；调用推给该页签 |
| `description` | 可选，动作说明 |
| `toolType` | 可选，通道可过滤的工具类型：`"file"`（按文件交付） |

**动作协议（v1）**

- stdin：一行 JSON 请求，读完即关闭：

```json
{
  "v": 1,
  "action": "exec",
  "input": { "command": "ls" },
  "session": { "id": "<会话ID>", "cwd": "<会话目录绝对路径>", "workspace": "<工作区根绝对路径>" },
  "terminal": { "id": "docker", "os": "linux" },
  "env": { "CWD": "…", "...": "平台保留键、会话级值与本插件用户级值（密钥明文，数组 / 对象为 JSON 文本）" }
}
```

- stdout：最后一个非空行是信封，前面的输出忽略：

```json
{ "v": 1, "result": { "...": "返回给调用方" }, "envPatch": { "session": { "KEY": "字符串，空串删除" }, "user": { "KEY": "按 env.schema 的类型，null 删除" } } }
```

  失败时输出 `{ "v": 1, "error": { "code": "可选", "message": "原因" } }`。`envPatch` 以本插件身份写入：`session` 写会话级（`CWD` 与本插件非密钥字符串键，写入后广播给会话里的页面），`user` 写本插件用户级（`env.schema.json` 里的任意键，含密钥与 JSON 值）。
- stderr：`{"progress": …}` 一行一条进度（推给绑定页签与调用记录），其余行是日志，进程异常退出时作为失败原因。
- 进程环境只带 `PYTHONDONTWRITEBYTECODE=1`、`PYTHONUTF8=1`、`PYTHONIOENCODING=utf-8`；所需数据都在请求里。

Python 动作用 [templates/autoai_action.py](templates/autoai_action.py)（复制到插件 `scripts/`）：

```python
from autoai_action import ActionError, Reply, progress, run

def handle(req):
    command = req["input"].get("command") or ""
    if not command:
        raise ActionError("command 不能为空")
    progress("running")
    return {"output": "..."}          # 或 Reply(result, session_env={...}, user_env={...})

run(handle)
```

## .mcp.json（仅远程）

见 [templates/mcp.json.tmpl](templates/mcp.json.tmpl)。每个 server 写 `type`（`http` 或 `sse`）与 `url`；`url` 与 `http_headers` 的值支持 `${VAR}`（取会话环境），`env_http_headers` 把请求头映射到会话环境变量。清单写 `"mcpServers": "./.mcp.json"`。会话启动时平台把这些 server 交给模型运行时（Cursor 里名为 `autoai-<server>`）。

平台的 Computer* 工具在 `${AUTOAI_HTTP_ORIGIN}/api/mcp/computer`，插件在 `.mcp.json` 接入（`env_http_headers` 映射 `X-AutoAI-Session-Id: AUTOAI_SESSION_ID`），见 desktop 插件。

## 环境变量与密钥

环境变量是一组大写蛇形键，分两层：用户级（随用户，所有会话共用）与会话级（随会话）；会话级覆盖用户级。

**平台键**：固定清单，所有插件可读。

| 键 | 写入方 |
|----|--------|
| `CWD` | 用户与任何插件（会话字段、SDK `setEnv`、`envPatch.session`） |
| `WS_WORKSPACE_DEVICE`、`WS_WORKSPACE_DEVICE_LABEL`、`WS_PERMISSION_MODE`、`WS_AGENT_MODE` | 用户 |
| `LLM_PROVIDER`、`LLM_BASE_URL`、`LLM_MODEL`、`LLM_API_KEY`、`LLM_AUTH_TOKEN` | 声明 `capabilities.session: ["model"]` 的插件，经 `envPatch.session` 写会话级 |

**插件键**：在本插件 `env.schema.json` 的 `properties` 里声明，`ui.json` 用 `"env": { "schema": "./env.schema.json" }` 引用；只有本插件与用户能写。

```json
{
  "type": "object",
  "title": "我的插件",
  "properties": {
    "MYPLUGIN_REPO_ID": { "type": "string", "title": "会话仓库" },
    "MYPLUGIN_TOKEN": { "type": "string", "title": "Token", "x-secret": true },
    "MYPLUGIN_HOSTS": { "type": "array", "title": "主机", "items": { "type": "object", "properties": { "id": { "type": "string" }, "password": { "type": "string", "x-secret": true } } } }
  }
}
```

- 一个键只归一个插件；同名键由插件名靠前的插件持有，后者加载失败并在插件中心显示原因。
- 值类型按 schema 的 `type`：字符串、数字、布尔、数组、对象；数组与对象在动作请求的 `env` 里是 JSON 文本。
- 会话视图（浏览器、插件页、模型上下文）含平台键与插件的非密钥字符串键；会话字段写入的键选用这类键。
- 动作请求的 `env` 另含本插件用户级的全部键（密钥明文、JSON 值）。

**密钥**：schema 里写 `"x-secret": true`（数组条目里的字段同样适用）。明文只进本插件动作请求的 `env`；设置表单回显掩码，写回掩码时保留原值。

**会话模型**：清单写 `"capabilities": { "session": ["model"] }` 的插件负责会话用哪个模型，用 `envPatch.session` 写：

| 键 | 值 |
|----|----|
| `LLM_PROVIDER` | `openai` / `anthropic` / `cursor` |
| `LLM_BASE_URL` | 接口地址（`cursor` 可空） |
| `LLM_MODEL` | 模型名 |
| `LLM_API_KEY`、`LLM_AUTH_TOKEN` | 凭据，至少一个；只交给 Agent 运行时，会话视图与动作请求里看不到 |

平台每轮启动 Agent 时读取会话级的这些键；`LLM_PROVIDER` 为空时用平台默认模型。写入时机：会话字段选中服务商的动作，以及订阅 `turn.started` 的动作（每轮按用户级设置重新写一遍，改过的密钥、地址下一轮生效）。参考实现：`llm` 插件的 `scripts/sync_model.py`。

## 设置表单

`ui.json` 写 `"settings": { "keys": ["MYPLUGIN_TOKEN", "MYPLUGIN_HOSTS"], "action": "saveSettings" }`，插件中心「插件设置」按 `env.schema.json` 渲染这些键，初值取用户级环境（密钥为掩码）。

用户保存时平台执行 `action`，入参 `{ "values": { 本次改动的键: 值 } }`（清空的键为 `null`，仍是掩码的密钥已换回原值），动作用 `envPatch.user` 写回；动作报错时设置页显示错误信息、不写入。原样保存用模板 [templates/save_settings.py](templates/save_settings.py)（Android 终端用 [templates/save_settings.sh](templates/save_settings.sh) 与 [templates/json.sh](templates/json.sh)），需要校验或换算时在动作里改写 `values`：

```json
"saveSettings": {
  "command": {
    "default": ["python3", "scripts/save_settings.py"],
    "windows": ["python", "scripts/save_settings.py"],
    "android": ["bash", "scripts/save_settings.sh"]
  }
}
```

- 表单标题、说明、排序、分类取 `env.schema.json` 顶层的 `title`、`description`、`x-order`（默认 50）、`x-category`（默认「插件」）
- 密钥键按密码框显示；`x-readonly` 只读展示；`x-widget: textarea` 多行，`x-widget: qrcode` 把当前值画成二维码（空值时不显示该字段），`x-widget: status` 用徽章展示状态文案（`x-ok-prefix` 为点亮前缀，缺省 `已登录`）；`x-load-action` 为动作 id 时，打开该插件设置分区先执行该动作再读值；`x-poll-action` 为动作 id 时，字段有值就按间隔执行该动作，动作用 `envPatch.user` 刷新展示；`x-action: {id, label, confirm?, whenNotPrefix?}` 在字段旁放按钮执行本插件动作，当前值以 `whenNotPrefix` 开头时不显示按钮；动作经 `envPatch.user` 写值
- 数组键写 `x-collection: "managed-list"` 显示为列表编辑器，`x-itemId`（默认 `id`）、`x-itemLabel` 指定条目标识与显示字段
- 只由脚本写的键（如私钥）声明在 `env.schema.json`、不列进 `keys`

贡献 API：`GET /api/plugins/contributions`（聚合本地插件的 `ui.json`）。
