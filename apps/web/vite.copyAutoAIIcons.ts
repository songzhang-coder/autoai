import { copyFileSync, existsSync, mkdirSync, readdirSync } from 'node:fs'
import { fileURLToPath, URL } from 'node:url'
import type { Plugin } from 'vite'

/** 图标在 apps/web/public（Vite 会拷到产物根；host 构建再显式拷一次）。 */
const publicDir = fileURLToPath(new URL('./public', import.meta.url))

const ICONS = [
  'autoai-dock.png',
  'autoai-dock-look.webp',
  'autoai-dock-look.gif',
  'autoai-favicon.png',
  // 浏览器会默认请求 /favicon.ico；缺省时易缓存成「无图标」。
  'favicon.ico',
  'favicon.png',
] as const

/** 把打包好的桌面安装包（dist/client）拷到静态 /downloads，供首页下载。 */
function copyDesktopClient(outDir: string): void {
  const distDir = fileURLToPath(new URL('../../dist/client', import.meta.url))
  mkdirSync(`${outDir}/downloads`, { recursive: true })
  const copyNamed = (ext: string, destName: string) => {
    if (!existsSync(distDir)) return
    const names = readdirSync(distDir).filter((name) => name.endsWith(ext))
    const hit = names.find((name) => name.startsWith('autoai')) || names[0]
    if (!hit) return
    copyFileSync(`${distDir}/${hit}`, `${outDir}/downloads/${destName}`)
  }
  copyNamed('.dmg', 'autoai.dmg')
  copyNamed('.exe', 'autoai-setup.exe')
}

/** 构建结束时把 autoai 图标复制到产物根目录（页签 favicon + 页内引用）。 */
export function copyAutoAIIconsPlugin(
  outDir: string,
  opts: { copyDmg?: boolean } = {},
): Plugin {
  return {
    name: 'copy-autoai-icons',
    closeBundle() {
      mkdirSync(outDir, { recursive: true })
      for (const name of ICONS) {
        const src = `${publicDir}/${name}`
        if (existsSync(src)) {
          copyFileSync(src, `${outDir}/${name}`)
        }
      }
      if (opts.copyDmg) copyDesktopClient(outDir)
    },
  }
}
