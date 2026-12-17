import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import { fileURLToPath, URL } from 'node:url'
import { copyAutoAIIconsPlugin } from './vite.copyAutoAIIcons'

const distWeb = fileURLToPath(new URL('../../dist/web', import.meta.url))
const isWatch = process.argv.includes('--watch')

/**
 * 构建产物写入仓库 dist/web/，由网关按 WS_STATIC_DIR 外置托管（见 root `bun run build:web`）。
 * 不含独立开发端口；改代码后重新构建，浏览器访问网关端口。
 */
export default defineConfig({
  plugins: [
    react(),
    copyAutoAIIconsPlugin(distWeb, { copyDmg: true }),
  ],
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
    outDir: distWeb,
    // watch 时不清空，避免频繁删除目录影响正在打开的页面
    emptyOutDir: !isWatch,
  },
})
