# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Third-party license inventory summary (`docs/licenses/third-party-inventory.md`)
  with regeneration steps and a non-legal-advice notice; CC-BY-4.0 attribution
  added to `NOTICE`.
- MIT `LICENSE` file for `packages/agent` (the file was already listed in the
  package `files` field but missing from the tree).
- `license`, `repository` metadata in `apps/runtime/Cargo.toml`.
- Flutter client CI workflow (`.github/workflows/flutter.yml`).

### Documentation

- Added this `CHANGELOG.md`.

## [0.1.0] - 2026-12-18

First public open-source release.

### Added

- **Go WebSocket gateway (`agent-go`)**: `/ws` realtime channels, assistant/bot
  and session management, PostgreSQL persistence (`agent` and `taskindex`
  schemas with automatic migrations), and HTTP APIs for auth, sessions,
  plugins, and runtime devices.
- **Agent runtimes**: in-process AgentLoop for OpenAI/Anthropic-compatible
  model providers, plus a Cursor ACP backend that connects to a user-installed
  Cursor CLI.
- **Web workbench** (React + Vite): chat and assistant settings, plugin store
  and plugin settings, file tabs, remote-control workspace, and built-in help.
- **Headless runtime (`autoai-runtime`, Rust)**: `exec` / `fs` / `pty` / `proc`
  / `search` / `rc` / `computer` data plane, outbound `/ws/device` connection,
  remote-control v2, WebRTC media path, audio capture, and X11/CDP input on
  supported targets.
- **Remote MCP and plugin platform**: plugin contract and SDK packages, plugin
  kernel, skill support, and an optional GitLab-backed plugin store.
- **Authentication**: Google OAuth, enterprise OIDC SSO, and a local
  development login (`WS_LOCAL_LOGIN=1`).
- **Execution environments**: local-machine and SSH runtime installation,
  plus optional build scripts for Ubuntu cloud-desktop and Kylin V10 desktop
  images.
- **Flutter mobile client** (`apps/mobile`): Android-first bot main-session
  chat and a local remote-control foreground service (iOS target present with
  a stubbed runtime channel).
- **Build and CI tooling**: `build:web` / `build:server` / `build:runtime`
  scripts, RPM-layout launcher packages, install scripts for Linux/Windows,
  GitHub Actions CI (gitleaks, Go, Web, Rust) and Dependabot updates.
- **Open-source project files**: MIT `LICENSE`, `NOTICE`, bilingual READMEs,
  `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `SECURITY.md`, issue/PR templates.

### Security

- Outbound telemetry integrations (OpenTelemetry, GrowthBook, Sentry) are
  removed or stubbed; the default deployment does not report usage data.

[Unreleased]: https://github.com/songzhang-coder/autoai/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/songzhang-coder/autoai/releases/tag/v0.1.0
