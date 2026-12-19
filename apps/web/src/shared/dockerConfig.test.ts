import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, test } from 'bun:test'
import { shouldSkipInstall } from '../../../../scripts/lib/build-web-options.ts'

const repoRoot = join(import.meta.dir, '..', '..', '..', '..')

function read(rel: string): string {
  return readFileSync(join(repoRoot, rel), 'utf8')
}

describe('Docker 构建配置一致性', () => {
  const dockerfile = read('Dockerfile')
  const pkg = JSON.parse(read('package.json')) as {
    packageManager?: string
    engines?: { bun?: string }
  }
  const ci = read('.github/workflows/ci.yml')
  const release = read('.github/workflows/release-assets.yml')

  test('Dockerfile 不声明 # syntax= 前端指令', () => {
    expect(dockerfile).not.toMatch(/^\s*#\s*syntax=/m)
  })

  test('webbuild 阶段 COPY scripts 且版本与 CI/packageManager 一致', () => {
    expect(dockerfile).toMatch(/^COPY\s+scripts\s+scripts\s*$/m)
    const m = dockerfile.match(/^FROM\s+oven\/bun:([0-9][\w.-]*)\s+AS\s+webbuild/m)
    expect(m).not.toBeNull()
    const ver = m![1]
    expect(pkg.packageManager).toBe(`bun@${ver}`)
    const ciVersions = [...ci.matchAll(/bun-version:\s*(\S+)/g)].map((x) => x[1])
    const relVersions = [...release.matchAll(/bun-version:\s*(\S+)/g)].map((x) => x[1])
    expect(ciVersions.length).toBeGreaterThan(0)
    expect(relVersions.length).toBeGreaterThan(0)
    for (const v of [...ciVersions, ...relVersions]) expect(v).toBe(ver)
  })

  test('Dockerfile 跳过内层 bun install', () => {
    expect(dockerfile).toMatch(/AUTOBOT_BUILD_WEB_SKIP_INSTALL=1\s+bun\s+run\s+build:web/)
  })
})

describe('shouldSkipInstall', () => {
  test('默认不跳过', () => {
    expect(shouldSkipInstall(['bun', 'scripts/build-web.ts'], {})).toBe(false)
  })

  test('--skip-install 跳过', () => {
    expect(shouldSkipInstall(['bun', 'scripts/build-web.ts', '--skip-install'], {})).toBe(true)
  })

  test('AUTOBOT_BUILD_WEB_SKIP_INSTALL=1 跳过', () => {
    expect(
      shouldSkipInstall(['bun', 'scripts/build-web.ts'], { AUTOBOT_BUILD_WEB_SKIP_INSTALL: '1' }),
    ).toBe(true)
  })

  test('环境变量非 1 不跳过', () => {
    expect(
      shouldSkipInstall(['bun', 'scripts/build-web.ts'], { AUTOBOT_BUILD_WEB_SKIP_INSTALL: '0' }),
    ).toBe(false)
  })
})
