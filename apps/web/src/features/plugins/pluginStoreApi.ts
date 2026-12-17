/**
 * 插件 = GitLab 插件群组里的仓库；商店、已装插件、安装都走平台接口，平台记录已装插件并同步到各终端工作空间 autoai-plugins/。
 */
import { httpOriginForApi, parseApiList, parseApiResponse } from '@/shared/api'
import { withTerminal } from './contributionHost'

export type PluginRaw = {
  id: string
  name: string
  displayName: string
  description: string
  installed: boolean
  iconUrl?: string
  /** 首登推荐用：manifest interface.shortDescription / defaultPrompt。 */
  shortDescription?: string
  defaultPrompt?: string[]
  version: string
}

function apiUrl(path: string): string {
  return new URL(path, httpOriginForApi() + '/').toString()
}

/** 首登推荐一次取的商店条目数（平台单页上限）。 */
const STORE_PAGE_SIZE = 100

/** 商店：插件群组下未归档的仓库（附各仓库 main 上的清单），标出当前用户已装的。 */
export async function fetchPluginStore(query: string): Promise<PluginRaw[]> {
  const params = new URLSearchParams({ pageSize: String(STORE_PAGE_SIZE) })
  const q = query.trim()
  if (q) params.set('query', q)
  const { items } = await parseApiList<Record<string, unknown>>(await fetch(apiUrl(withTerminal(`/api/plugins/store?${params}`))))
  return items.map((p) => {
    const text = (key: string) => (typeof p[key] === 'string' ? (p[key] as string) : '')
    return {
      id: text('name'),
      name: text('name'),
      displayName: text('displayName') || text('name'),
      description: text('description'),
      installed: p.installed === true,
      iconUrl: text('iconUrl') || text('avatarUrl'),
      shortDescription: text('shortDescription'),
      defaultPrompt: Array.isArray(p.defaultPrompt) ? p.defaultPrompt.map(String) : [],
      version: text('version'),
    }
  })
}

/** 平台记录的已装插件。 */
export async function fetchPluginInstalled(): Promise<PluginRaw[]> {
  const { items } = await parseApiList<Record<string, unknown>>(await fetch(apiUrl(withTerminal('/api/plugins/installed'))))
  return items.map((s) => {
    const text = (key: string) => (typeof s[key] === 'string' ? (s[key] as string) : '')
    const name = text('name')
    return {
      id: name,
      name,
      displayName: text('displayName') || name,
      description: text('description'),
      installed: true,
      iconUrl: text('iconUrl'),
      version: text('version'),
    }
  })
}

/** 安装商店最新版本：平台记录后同步当前终端的工作空间。 */
export async function installPlugin(name: string): Promise<void> {
  await parseApiResponse(await fetch(apiUrl(withTerminal(`/api/plugins/${encodeURIComponent(name)}/install`)), { method: 'POST' }))
}
