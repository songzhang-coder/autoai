import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import { fileURLToPath, URL } from 'node:url'
import { copyAutoAIIconsPlugin } from './vite.copyAutoAIIcons'

const outDir = fileURLToPath(
  new URL('../../dist/client/host-app', import.meta.url),
)

/**
 * autoai 插件宿主页：固定布局壳 + 宿主控件，产物写入 dist/client/host-app。
 */
export default defineConfig({
  plugins: [
    react(),
    {
      name: 'strip-crossorigin',
      transformIndexHtml(html) {
        return html.replace(/\s+crossorigin(?:="[^"]*")?/g, '')
      },
    },
    copyAutoAIIconsPlugin(outDir),
  ],
  // 桌面宿主文档在 host-app/ 下，资源必须相对 HTML，不能按站点根 / 取。
  base: './',
  resolve: {
    alias: [
      { find: /^@\//, replacement: fileURLToPath(new URL('./src/', import.meta.url)) },
      {
        find: /^@auto-ai\/plugin-sdk\/(.*)$/,
        replacement: fileURLToPath(new URL('../../packages/plugin-sdk/src/', import.meta.url)) + '$1',
      },
      {
        find: /^@auto-ai\/plugin-contract$/,
        replacement: fileURLToPath(new URL('../../packages/plugin-contract/src/generated.ts', import.meta.url)),
      },
    ],
  },
  build: {
    outDir,
    emptyOutDir: true,
    rollupOptions: {
      input: fileURLToPath(new URL('./autoai-host.html', import.meta.url)),
    },
  },
})
