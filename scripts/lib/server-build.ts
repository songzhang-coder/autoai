/**
 * 编译 Go 网关：`build:server` 产出 dist/server/agent-go。
 * 前端静态资源外置，本脚本不打包、不同步 dist/web。
 */
import { spawnSync } from 'node:child_process'
import { mkdirSync, rmSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

export const repoRoot = join(dirname(fileURLToPath(import.meta.url)), '..', '..')
export const serverDir = join(repoRoot, 'apps', 'server')

export interface BuildServerOptions {
  /** 产物路径。 */
  outFile: string
  /** 版本号，写入 main.version（缺省 dev）。 */
  version?: string
  /** 目标平台，缺省本机（开发用）。 */
  goos?: string
  goarch?: string
}

function fail(message: string): never {
  console.error(`build:server 失败：${message}`)
  process.exit(1)
}

/** 编译 Go 网关二进制。 */
export function buildServer(options: BuildServerOptions): void {
  const { outFile, version = 'dev', goos, goarch } = options

  rmSync(outFile, { force: true })
  mkdirSync(dirname(outFile), { recursive: true })
  const result = spawnSync(
    'go',
    [
      'build',
      '-trimpath',
      '-ldflags',
      `-s -w -X main.version=${version}`,
      '-o',
      outFile,
      './cmd/agent',
    ],
    {
      cwd: serverDir,
      stdio: 'inherit',
      env: {
        ...process.env,
        ...(goos ? { GOOS: goos } : {}),
        ...(goarch ? { GOARCH: goarch } : {}),
        ...(goos ? { CGO_ENABLED: '0' } : {}),
      },
    },
  )
  if (result.error) fail(result.error.message)
  if (result.status !== 0) fail(`go build 退出码 ${result.status}`)
}
