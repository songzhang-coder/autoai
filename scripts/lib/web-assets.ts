/**
 * 前端静态产物校验：仓库 dist/web 由 `bun run build:web` 产出，
 * 部署时 rsync 到目标机 WS_STATIC_DIR，不进 Go 二进制。
 */
import { existsSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

export const repoRoot = join(dirname(fileURLToPath(import.meta.url)), '..', '..')

export const webDistDir = join(repoRoot, 'dist', 'web')

/** 校验 dist/web 已构建。 */
export function requireWebDist(): void {
  if (!existsSync(join(webDistDir, 'index.html'))) {
    throw new Error(
      `缺少 ${join('dist', 'web', 'index.html')}：请先执行 \`bun run build:web\``,
    )
  }
}
