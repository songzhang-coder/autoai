/**
 * Composer `/` 命令列表：内置命令与插件 ui.json commands 按 id 去重。
 */

import {
  getPluginContributionsSnapshot,
  refreshPluginContributions,
  type PluginCommandContribution,
} from '@/features/plugins/contributionHost'

export type SlashCommandItem = {
  id: string
  label: string
  description: string
  insertText: string
}

/** + 号下拉默认展示条数；more 展开其余。 */
const ATTACH_COMMAND_PREVIEW = 5

const BUILTIN_SLASH_COMMANDS: Array<{ id: string; description: string }> = [
  { id: 'compact', description: '压缩上下文' },
  { id: 'clear', description: '清空会话上下文' },
  { id: 'help', description: '显示可用命令' },
  { id: 'diff', description: '查看当前变更' },
]

function matchQuery(query: string, label: string, description: string): boolean {
  const q = query.trim().toLowerCase()
  if (!q) return true
  return (
    label.toLowerCase().includes(q) || description.toLowerCase().includes(q)
  )
}

/** 折叠预览：未展开时截前 limit 条，并给出剩余条数。 */
export function sliceCommandsForPreview<T>(
  items: T[],
  expanded: boolean,
  limit = ATTACH_COMMAND_PREVIEW,
): { visible: T[]; moreCount: number } {
  if (expanded || items.length <= limit) {
    return { visible: items, moreCount: 0 }
  }
  return {
    visible: items.slice(0, limit),
    moreCount: items.length - limit,
  }
}

/** 合并内置与插件 commands，按 label 排序。 */
export function mergeSlashCommands(
  pluginCommands: PluginCommandContribution[],
  query = '',
): SlashCommandItem[] {
  const byId = new Map<string, SlashCommandItem>()
  for (const cmd of BUILTIN_SLASH_COMMANDS) {
    if (!matchQuery(query, cmd.id, cmd.description)) continue
    byId.set(cmd.id, {
      id: cmd.id,
      label: cmd.id,
      description: cmd.description,
      insertText: '/' + cmd.id + ' ',
    })
  }
  for (const cmd of pluginCommands) {
    const id = String(cmd.id || '').trim()
    if (!id || !matchQuery(query, id, cmd.description || '')) continue
    if (byId.has(id)) continue
    byId.set(id, {
      id,
      label: id,
      description: cmd.description || '',
      insertText: cmd.insertText || '/' + id + ' ',
    })
  }
  return Array.from(byId.values()).sort((a, b) => a.label.localeCompare(b.label))
}

/** 拉取插件贡献后的完整斜杠命令列表。 */
export async function listSlashCommands(query = ''): Promise<SlashCommandItem[]> {
  await refreshPluginContributions()
  return mergeSlashCommands(getPluginContributionsSnapshot().commands, query)
}
