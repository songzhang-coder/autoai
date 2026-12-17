# Google 登录（推荐验收）

不配企业 SSO 时，用 Google OAuth 即可完成登录验收。

## Google Cloud

1. 打开 [Google Cloud Console → Credentials](https://console.cloud.google.com/apis/credentials)
2. 创建 OAuth 客户端 ID，类型选 **Web application**
3. **Authorized redirect URIs** 增加一条，与部署完全一致，例如：
   - 生产：`https://autoai.example.com/api/auth/google/callback`
   - 本机：`http://127.0.0.1:8765/api/auth/google/callback`
4. 记下 Client ID / Client Secret

## 网关 `.env`

```env
AUTH_PUBLIC_URL=https://autoai.example.com
GOOGLE_CLIENT_ID=….apps.googleusercontent.com
GOOGLE_CLIENT_SECRET=…
GOOGLE_REDIRECT_URL=https://autoai.example.com/api/auth/google/callback
```

本机联调可把 `AUTH_PUBLIC_URL` / 回调改成 `http://127.0.0.1:8765`；若省略 `GOOGLE_REDIRECT_URL`，网关用当前请求的 `PublicOrigin` + `/api/auth/google/callback`。

**不要**设置 `SSO_OIDC_*`，登录页只会显示 Google。

## 验收

1. 重启网关加载环境变量
2. `GET /api/auth/providers` → 含 `{"id":"google",…}`，无 `sso`
3. 浏览器打开站点 → 点 Google → 选账号 → 回到工作台且会话有效
4. （可选）还没有助手时，在「新建助手」弹窗点「添加本机」；已有助手时，打开该助手的设置 →「插件设置」→「远控」→「添加环境」→「添加本机」→ 安装 runtime → 设备上线
