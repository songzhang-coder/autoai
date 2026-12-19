#!/usr/bin/env bun
/**
 * `bun run build:web` —— 构建 Web 工作台。
 * 产物：dist/web/（由网关按 WS_STATIC_DIR 外置托管）
 *
 * 默认先在 apps/web 内跑一次 `bun install`；容器构建等已在 workspace 根完成
 * `bun install --frozen-lockfile` 的场景可用 `--skip-install` 或环境变量
 * `AUTOBOT_BUILD_WEB_SKIP_INSTALL=1` 跳过内层安装（Dockerfile 即用该方式）。
 */
import { spawnSync } from 'node:child_process'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { shouldSkipInstall } from './lib/build-web-options.ts'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const webDir = join(root, 'apps', 'web')

function run(command: string, args: string[], cwd: string): void {
  const result = spawnSync(command, args, { cwd, stdio: 'inherit' })
  if (result.error) throw result.error
  if (result.status !== 0) {
    console.error(`build:web 失败：${command} ${args.join(' ')} 退出码 ${result.status}`)
    process.exit(result.status ?? 1)
  }
}

if (shouldSkipInstall()) {
  console.log('==> 跳过 apps/web 内层 bun install（--skip-install / AUTOBOT_BUILD_WEB_SKIP_INSTALL=1）')
} else {
  run('bun', ['install'], webDir)
}
// apps/web build = tsc --noEmit && vite build（vite outDir = dist/web）
run('bun', ['run', 'build'], webDir)

console.log('==> 产物：dist/web/')
