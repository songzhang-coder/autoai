# 第三方依赖许可证汇总清单

> **非法律意见声明**：本文件是工程侧对依赖清单的自动化汇总与初步分类，**不构成法律意见**，也不能替代法务对具体分发方式（源码、二进制、镜像、移动端安装包）的合规审查。涉及编解码专利、二进制再分发与署名义务的条目已单列在「风险与需法务确认项」中，请法务确认后再对外发布二进制制品。

- 基线：`da053fc7a`（2026-12-18），扫描日期：2026-12-18。
- 范围：`apps/runtime/Cargo.lock`（Rust）、`apps/server/go.mod` / `go.sum`（Go）、`apps/web/package.json` 与根 `package.json` / `bun.lock`（Bun/JS）。
- 不在本表范围：Flutter 移动端 `apps/mobile/pubspec.lock`（另行扫描）、构建机工具链（Go/Bun/Rust 编译器本身）、用户自行安装的 Cursor CLI 等专有二进制。
- 本文件只保留汇总结论；自动生成的逐包全文（HTML/CSV）体积较大，不提交到仓库，按 [README.md](README.md) 的命令在本地重现。

## 结论摘要

| 生态 | 清单位置 | 包数 | 许可结论 |
|---|---|---:|---|
| Rust（runtime） | `apps/runtime/Cargo.lock` | 375（含本项目 `autoai-runtime` 1 个） | 其余 374 个全部为宽松许可（MIT / Apache-2.0 / BSD / ISC / Zlib / Unlicense / Unicode-3.0 / CDLA-Permissive-2.0）。无 GPL / AGPL / SSPL。`r-efi` 提供 `MIT OR Apache-2.0 OR LGPL-2.1-or-later` 三选一，可按非 LGPL 分支使用。**`openh264` / `openh264-sys2` 为 BSD-2-Clause，但 H.264 编解码专利需法务确认**；`jpeg-encoder` 含 IJG 条款需保留致谢。 |
| Go（网关） | `apps/server/go.mod` | 6 直接 + 4 间接 | 全部宽松：BSD-3-Clause / BSD-2-Clause / MIT / Apache-2.0，无 copyleft。 |
| Web / Bun | 根 `package.json`、`apps/web/package.json`、`bun.lock` | 直接依赖 14（含工作区根 devDependencies）；本地安装树 111 个包 | 全部为 MIT / ISC / Apache-2.0 / BSD-3-Clause / CC-BY-4.0；无 GPL / AGPL。`@vscode/codicons` 与 `caniuse-lite` 为 CC-BY-4.0，**需保留署名**（已写入仓库根 `NOTICE`）。 |

## Rust（`apps/runtime`）

统计命令：`cargo metadata --manifest-path apps/runtime/Cargo.toml --format-version 1 --locked --all-features`（覆盖 `Cargo.lock` 全部 375 个包；`--all-features` 包含 `headless` / `x11` / `audio` 与各目标平台可选依赖）。

### 许可证表达式分布（374 个外部包）

| 许可证表达式（SPDX） | 包数 |
|---|---:|
| `MIT OR Apache-2.0` | 210 |
| `MIT` | 35 |
| `Apache-2.0 OR MIT` | 34 |
| `Unicode-3.0` | 18 |
| `MIT/Apache-2.0` | 17 |
| `Unlicense OR MIT` | 9 |
| `Apache-2.0` | 6 |
| `Apache-2.0 WITH LLVM-exception OR Apache-2.0 OR MIT` | 5 |
| `Apache-2.0/MIT` | 4 |
| `BSD-3-Clause` | 4 |
| `Zlib OR Apache-2.0 OR MIT` | 3 |
| `ISC` | 3 |
| `MIT OR Zlib OR Apache-2.0` | 2 |
| `BSD-3-Clause OR MIT OR Apache-2.0` | 2 |
| `BSD-2-Clause` | 2 |
| `MIT OR Apache-2.0 OR LGPL-2.1-or-later` | 2 |
| `Unlicense/MIT` | 2 |
| `CDLA-Permissive-2.0` | 2 |
| `BSD-2-Clause OR Apache-2.0 OR MIT` | 2 |
| `0BSD OR MIT OR Apache-2.0` | 1 |
| `ISC AND (Apache-2.0 OR ISC)` | 1 |
| `ISC AND (Apache-2.0 OR ISC) AND Apache-2.0 AND MIT AND BSD-3-Clause AND (Apache-2.0 OR ISC OR MIT) AND (Apache-2.0 OR ISC OR MIT-0)` | 1 |
| `CC0-1.0 OR MIT-0 OR Apache-2.0` | 1 |
| `(Apache-2.0 OR MIT) AND BSD-3-Clause` | 1 |
| `MIT OR Apache-2.0 OR BSD-1-Clause` | 1 |
| `(MIT OR Apache-2.0) AND IJG` | 1 |
| `BSD-2-Clause OR MIT OR Apache-2.0` | 1 |
| `Apache-2.0 AND ISC` | 1 |
| `Apache-2.0 OR ISC OR MIT` | 1 |
| `(MIT OR Apache-2.0) AND Unicode-3.0` | 1 |
| `Zlib` | 1 |

### 直接依赖（`Cargo.toml` 声明的 25 个依赖；`windows` 在锁文件中同时存在两个版本）

| 包 | 版本 | 许可证 |
|---|---|---|
| `apple-cf` | 0.11.7 | MIT OR Apache-2.0 |
| `base64` | 0.22.1 | MIT OR Apache-2.0 |
| `bytes` | 1.12.2 | MIT |
| `cpal` | 0.15.3 | Apache-2.0 |
| `futures-util` | 0.3.34 | MIT OR Apache-2.0 |
| `globset` | 0.4.22 | Unlicense OR MIT |
| `grep-regex` | 0.1.15 | Unlicense OR MIT |
| `grep-searcher` | 0.1.18 | Unlicense OR MIT |
| `ignore` | 0.4.35 | Unlicense OR MIT |
| `jpeg-encoder` | 0.6.1 | (MIT OR Apache-2.0) AND IJG |
| `libc` | 0.2.191 | MIT OR Apache-2.0 |
| `openh264` | 0.9.10 | BSD-2-Clause |
| `png` | 0.17.16 | MIT OR Apache-2.0 |
| `portable-pty` | 0.8.1 | MIT |
| `rustls` | 0.23.46 | Apache-2.0 OR ISC OR MIT |
| `screencapturekit` | 11.1.2 | MIT OR Apache-2.0 |
| `serde_json` | 1.0.157 | MIT OR Apache-2.0 |
| `sha2` | 0.10.9 | MIT OR Apache-2.0 |
| `tokio` | 1.54.1 | MIT |
| `tokio-tungstenite` | 0.26.2 | MIT |
| `tokio-util` | 0.7.20 | MIT |
| `tungstenite` | 0.26.2 | MIT OR Apache-2.0 |
| `webrtc` | 0.12.0 | MIT OR Apache-2.0 |
| `windows` | 0.54.0 | MIT OR Apache-2.0 |
| `windows` | 0.61.3 | MIT OR Apache-2.0 |
| `x11rb` | 0.13.2 | MIT OR Apache-2.0 |

### 需关注的非典型表达式

| 包 | 版本 | 表达式 | 说明 |
|---|---|---|---|
| `openh264` / `openh264-sys2` | 0.9.10 | `BSD-2-Clause` | `Cargo.toml` 开启 `features = ["source"]`，从源码编译 Cisco OpenH264。许可证本身宽松，但 H.264 涉及专利池授权（见下节）。 |
| `webrtc` 及 `webrtc-*` 系列 | `webrtc 0.12.0` / `webrtc-dtls 0.11.0` / `webrtc-ice 0.12.0` / `webrtc-media 0.9.0` / `webrtc-sctp 0.11.0` / `webrtc-srtp 0.14.0` / `webrtc-util 0.10.0` | `MIT OR Apache-2.0` | 纯 Rust webrtc.rs 实现，无 copyleft；音视频编码仍可能依赖 openh264。 |
| `jpeg-encoder` | 0.6.1 | `(MIT OR Apache-2.0) AND IJG` | 同时受 IJG 条款约束，分发文档需保留 Independent JPEG Group 致谢。 |
| `r-efi` | 5.3.0 / 6.0.0 | `MIT OR Apache-2.0 OR LGPL-2.1-or-later` | 三选一许可；按 MIT 或 Apache-2.0 使用即可，无需承担 LGPL 义务。 |
| `webpki-roots` | 0.26.11 / 1.0.12 | `CDLA-Permissive-2.0` | 数据类宽松许可（Mozilla 根证书列表数据），允许再分发。 |
| `cpal` / `oboe` / `oboe-sys` / `clang-sys` / `gethostname` / `waitgroup` | — | `Apache-2.0` | 单一 Apache-2.0，保留 LICENSE / NOTICE 即可。 |

## Go（`apps/server`）

许可证以 Go 模块缓存中对应版本 `LICENSE` 文件核对（`$(go env GOMODCACHE)`）。

### 直接依赖

| 模块 | 版本 | 许可证 |
|---|---|---|
| `github.com/google/uuid` | v1.6.0 | BSD-3-Clause |
| `github.com/gorilla/websocket` | v1.5.3 | BSD-2-Clause |
| `github.com/jackc/pgx/v5` | v5.13.0 | MIT |
| `github.com/robfig/cron/v3` | v3.0.1 | MIT |
| `github.com/santhosh-tekuri/jsonschema/v5` | v5.3.1 | Apache-2.0 |
| `golang.org/x/sync` | v0.25.0 | BSD-3-Clause |

### 间接依赖

| 模块 | 版本 | 许可证 |
|---|---|---|
| `github.com/jackc/pgpassfile` | v1.0.0 | MIT |
| `github.com/jackc/pgservicefile` | v0.0.0-20240606120523-5a60cdf6a761 | MIT |
| `github.com/jackc/puddle/v2` | v2.2.3 | MIT |
| `golang.org/x/text` | v0.43.0 | BSD-3-Clause |

## Web / Bun

### 直接依赖

| 包 | 版本 | 范围 | 许可证 |
|---|---|---|---|

| `@vscode/codicons` | 0.0.45 | web 生产依赖 | CC-BY-4.0（图标/字体资源；代码部分 MIT） |
| `marked` | 18.4.1 | web 生产依赖 | MIT |
| `qrcode` | 1.5.4 | web 生产依赖 | MIT |
| `react` | 19.3.1 | web 生产依赖 | MIT |
| `react-dom` | 19.3.1 | web 生产依赖 | MIT |
| `react-router-dom` | 7.18.1 | web 生产依赖 | MIT |
| `@types/qrcode` | 1.5.6 | web 开发依赖 | MIT |
| `@types/react` | 19.3.4 | web 开发依赖 | MIT |
| `@types/react-dom` | 19.3.0 | web 开发依赖 | MIT |
| `@vitejs/plugin-react` | 4.7.0 | web 开发依赖 | MIT |
| `typescript` | 5.8.3 | web 开发依赖 | Apache-2.0 |
| `vite` | 6.4.3 | web 开发依赖 | MIT |
| `@types/bun` | 1.3.11 | 根开发依赖 | MIT |
| `typescript` | 6.0.2 | 根开发依赖 | Apache-2.0 |

### 传递依赖（本地安装树统计）

以 `bun install` 后的 `node_modules/.bun/*` 各包 `package.json` 的 `license` 字段统计（2026-12-18，共 111 个包/版本组合）：

| 许可证 | 数量 |
|---|---:|
| MIT | 93 |
| ISC | 12 |
| Apache-2.0 | 3 |
| BSD-3-Clause | 1 |
| CC-BY-4.0 | 2（`@vscode/codicons`、`caniuse-lite`） |

未发现 GPL / AGPL / SSPL 等强 copyleft 许可。`caniuse-lite` 仅用于构建期（browserslist），其 CC-BY-4.0 数据署名仍建议保留在 `NOTICE`。

## 风险与需法务确认项

1. **OpenH264 / H.264 专利（高优先级，需法务确认）**
   - 现状：`apps/runtime/Cargo.toml` 声明 `openh264 = { version = "0.9", features = ["source"] }`，`Cargo.lock` 锁定 `openh264 0.9.10` / `openh264-sys2 0.9.10`（`BSD-2-Clause`），构建时编译 Cisco OpenH264 源码。
   - 风险：BSD-2-Clause 只解决版权许可，**不授予 H.264 专利许可**。H.264 专利由 Via LA AVC / MPEG LA 等专利池管理；Cisco 的二进制分发项目只对从 Cisco 官方渠道下载的预编译二进制代缴专利费，自行从源码编译并随 `autoai-runtime` 制品分发不在该安排内。
   - 需确认：对外分发 `bun run build:runtime` 产物（含 Linux/Windows/Android 安装包）时，是否启用 H.264 编解码；是否需要改为可选特性、由用户自行安装/获取编解码器、或在发行说明中附加专利声明。移动端/云桌面镜像分发同样适用。
2. **WebRTC（`webrtc 0.12.0` 及 `webrtc-*`）**：代码许可为 `MIT OR Apache-2.0`，本身无 copyleft；但 WebRTC 的媒体编码会使用 openh264，专利判断与上条一致。另建议确认 DTLS/SRTP 加密实现的出口合规与加密声明。
3. **IJG 条款（`jpeg-encoder 0.6.1`）**：表达式为 `(MIT OR Apache-2.0) AND IJG`，分发文档需保留 Independent JPEG Group 的致谢文字（"this software is based in part on the work of the Independent JPEG Group"）。
4. **CC-BY-4.0 署名（`@vscode/codicons`、`caniuse-lite`）**：Web 工作台打包了 VS Code Codicons（图标资源 CC-BY-4.0，代码 MIT，© Microsoft Corporation）与 caniuse-lite 数据（© Alexis Deveria 及贡献者）。已在根 `NOTICE` 增加归属说明；发布二进制/镜像时请保留 `NOTICE`。
5. **LGPL 可选分支（`r-efi`）**：仅为三选一表达式中的可选分支，按 MIT/Apache-2.0 使用即可；若未来切换到 LGPL 分支需重新评估。
6. **Flutter 移动端**：`apps/mobile/pubspec.lock` 未纳入本次扫描，发布 APK/IPA 前建议按同样方法补扫（Dart 生态以 BSD-3-Clause 为主，另需确认 Android NDK/Flutter 引擎自身声明）。
