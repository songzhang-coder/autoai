import type { PluginViewContribution } from '@/features/plugins/contributionHost'
import type { AuthUser } from '@/shared/types'
import { botDutyOf, botPaused, type BotListItem } from './botListApi'

/** 每个会话的草稿与本地环境快照（宿主页签挂载用）。 */
export type SessionBucket = {
  draft: string
  env: Record<string, string>
}

export function emptyBucket(): SessionBucket {
  return { draft: '', env: {} }
}

export function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

/** 取声明了某宿主入口的唯一视图；没有或多于一个时报错。 */
export function hostEntryView(
  views: PluginViewContribution[],
  entry: NonNullable<PluginViewContribution['hostEntry']>,
): PluginViewContribution {
  const rows = views.filter((row) => row.hostEntry === entry)
  if (!rows.length) throw new Error(`没有已安装插件声明宿主入口 hostEntry=${entry}`)
  if (rows.length > 1) {
    throw new Error(`多个插件声明了宿主入口 hostEntry=${entry}：` + rows.map((row) => row.plugin + ':' + row.id).join('、'))
  }
  return rows[0]
}

export function authIdentity(user: AuthUser): { id: string; name: string } {
  const id = String(user.id || user.user || user.name || '').trim()
  const name = String(user.name || user.user || user.id || '').trim()
  return { id, name: name || id }
}

/** 当前可用的工作环境：会话绑定或本机偏好，跳过历史占位 docker。 */
export function selectedWorkspaceId(...ids: Array<string | undefined>): string {
  for (const raw of ids) {
    const id = String(raw || '').trim()
    if (id && id.toLowerCase() !== 'docker') return id
  }
  return ''
}

export function dutyBrief(item: BotListItem): string {
  if (item.migrating) return '迁移中'
  if (botPaused(item)) return '已暂停'
  return (
    botDutyOf(item)
      .split(/\r?\n/)
      .map((row) => row.trim())
      .find(Boolean) || ''
  )
}
