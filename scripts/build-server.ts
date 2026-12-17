#!/usr/bin/env bun
/**
 * `bun run build:server` —— 编译 Go 网关。
 * 产物：dist/server/agent-go（Windows 为 agent-go.exe）
 *
 * 前端外置：本机需设 WS_STATIC_DIR 指向 dist/web（先 `bun run build:web`）。
 */
import { join } from 'node:path'
import { buildServer, repoRoot } from './lib/server-build'

const binName = process.platform === 'win32' ? 'agent-go.exe' : 'agent-go'
const outFile = join(repoRoot, 'dist', 'server', binName)

buildServer({ outFile })
console.log(`==> 产物：dist/server/${binName}`)
