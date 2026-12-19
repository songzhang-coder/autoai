import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, test } from 'bun:test'

const repoRoot = join(import.meta.dir, '..', '..', '..', '..')

function read(rel: string): string {
  return readFileSync(join(repoRoot, rel), 'utf8')
}

describe('smoke 脚本部署发现契约', () => {
  const smoke = read('scripts/smoke.sh')
  const ci = read('.github/workflows/ci.yml')

  test('支持 --deploy-dir 与 AUTOBOT_DEPLOY_DIR，并读取 gateway.pid/logs', () => {
    expect(smoke).toContain('--deploy-dir')
    expect(smoke).toContain('AUTOBOT_DEPLOY_DIR')
    expect(smoke).toContain('gateway.pid')
    expect(smoke).toContain('logs/gateway.log')
  })

  test('无部署目录且未显式传 pidfile/log 时中文报错并以 2 退出', () => {
    expect(smoke).toContain('未发现部署目录')
    expect(smoke).toMatch(/未发现部署目录[\s\S]{0,200}exit 2/)
  })

  test('quickstart 默认 pid/log 名与部署自动发现都在脚本里', () => {
    expect(smoke).toContain('quickstart-gateway.pid')
    expect(smoke).toContain('../autoai-deploy')
  })

  test('CI 运行 check-smoke-defaults.sh', () => {
    expect(ci).toContain('scripts/check-smoke-defaults.sh')
  })

  test('部署文档写明 --deploy-dir 用法（中英）', () => {
    for (const rel of ['docs/release-checklist.md', 'docs/self-hosting.md', 'docs/self-hosting.en.md']) {
      expect(read(rel)).toContain('--deploy-dir')
    }
  })
})
