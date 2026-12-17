# AutoAI Mobile（Flutter）

Android 先发、iOS 预留。安装后单一会话框挂助手 **bot 主会话**（与 IM 通道挂到 `bots.session_id` 同语义）；设置页可开启本机远控（前台服务常驻 `autoai-runtime`，上报 `rc2`）。

## 开发

```bash
# 需要本机 Flutter SDK（PATH 含 flutter）
cd apps/mobile
flutter pub get

# 同步 android-arm64 runtime 到 assets（远控用）
bash scripts/sync-runtime-android.sh

flutter run -d android
```

默认网关 Origin：`http://127.0.0.1:8765`（登录页 / 设置可改成自己的网关）。

登录走现有桌面授权码：`POST /api/auth/desktop/start` → 浏览器打开 verifyUrl → poll 取 `ws_auth` token。

会话通道：`/ws?channel=mobile`（Cookie），`listen` 主会话后 `prompt`。

## 结构

| 路径 | 职责 |
|---|---|
| `lib/chat/` | 单页聊天 + ChannelWs |
| `lib/settings/` | 助手选择、远控开关 |
| `lib/runtime/` | MethodChannel → Android 前台服务 / iOS stub |
| `android/.../RuntimeForegroundService.kt` | 抽出 assets 内 runtime 并保活 |

## iOS

工程已含 iOS target；聊天 Dart 共用。`autoai/runtime` MethodChannel 目前返回 `ios-stub`，远控宿主后续接入。
