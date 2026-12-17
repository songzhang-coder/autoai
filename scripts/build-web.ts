#!/usr/bin/env bun
/**
 * `bun run build:web` —— 构建 Web 工作台。
 * 产物：dist/web/（由网关按 WS_STATIC_DIR 外置托管）
 */
import { spawnSync } from 'node:child_process'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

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

run('bun', ['install'], webDir)
// apps/web build = tsc --noEmit && vite build（vite outDir = dist/web）
run('bun', ['run', 'build'], webDir)

console.log('==> 产物：dist/web/')
