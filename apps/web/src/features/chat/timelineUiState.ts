/**
 * 会话时间线 UI 展开态（跨消息增量刷新保活）。
 * 工具组 / 工具详情用 toolUseId 记住用户展开，避免新消息 remount 后被折回。
 */

const expandedToolGroups = new Set<string>()
const openToolRows = new Set<string>()

/** 工具组稳定键：取组内最早一次调用，追加新工具时键不变。 */
export function toolGroupStableKey(group: {
  hidden: Array<{ toolUseId?: string }>
  last: { toolUseId?: string }
}): string {
  const first = group.hidden[0] || group.last
  return String(first.toolUseId || '').trim()
}

export function isToolGroupExpanded(key: string): boolean {
  const id = String(key || '').trim()
  return !!id && expandedToolGroups.has(id)
}

export function setToolGroupExpanded(key: string, open: boolean): void {
  const id = String(key || '').trim()
  if (!id) return
  if (open) expandedToolGroups.add(id)
  else expandedToolGroups.delete(id)
}

export function isToolRowOpen(toolUseId: string): boolean {
  const id = String(toolUseId || '').trim()
  return !!id && openToolRows.has(id)
}

export function setToolRowOpen(toolUseId: string, open: boolean): void {
  const id = String(toolUseId || '').trim()
  if (!id) return
  if (open) openToolRows.add(id)
  else openToolRows.delete(id)
}

/** 组内任一行曾展开详情时，整组应保持展开。 */
export function toolGroupHasOpenRow(group: {
  hidden: Array<{ toolUseId?: string }>
  last: { toolUseId?: string }
}): boolean {
  for (const item of group.hidden) {
    if (isToolRowOpen(String(item.toolUseId || ''))) return true
  }
  return isToolRowOpen(String(group.last.toolUseId || ''))
}
