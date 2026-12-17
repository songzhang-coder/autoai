# 企业 SSO（OIDC）

网关用标准 **OAuth 2.0 Authorization Code + PKCE** 对接任意兼容 OIDC 的 IdP（Keycloak、Okta、Azure AD、Auth0、自建等）。不绑定某一家厂商。

## 配置

在 `.env` 中设置（完整注释见仓库根 [env.example](../env.example)）：

```env
SSO_OIDC_CLIENT_ID=…
SSO_OIDC_CLIENT_SECRET=…
SSO_OIDC_ISSUER=https://login.example.com
# 或显式三个端点：
# SSO_OIDC_AUTH_URL=
# SSO_OIDC_TOKEN_URL=
# SSO_OIDC_USERINFO_URL=
SSO_OIDC_REDIRECT_URL=https://autoai.example.com/api/auth/sso/callback
# SSO_OIDC_SCOPES=openid email profile
# SSO_MAIL_DOMAIN=example.com
```

配置齐全后，登录页出现「企业 SSO」。未配置则不显示该按钮。

可与 Google（`GOOGLE_CLIENT_*`）并存；本机联调另可用 `WS_LOCAL_LOGIN=1`。

## 验收

1. IdP 登记回调 URL 与 `SSO_OIDC_REDIRECT_URL` 一致。
2. 打开站点 →「企业 SSO」→ IdP 登录 → 回到工作台且会话有效。
3. `GET /api/auth/me`（或等价会话接口）返回当前用户。

## IdP 侧注意

- 开启 Authorization Code；客户端类型按机密客户端发 `CLIENT_SECRET`。
- UserInfo / ID Token 中需有可用于建账号的邮箱或 `sub`（网关按现有 OIDC 解析逻辑取身份）。
- 若现有门户只有非 OIDC 登录，需在门户开 OIDC 应用，或前面加一层 OIDC 网关。
