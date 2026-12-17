/** 工具顶栏短名与图标类别。 */

export type ToolIconKind = 'file' | 'search' | 'terminal' | 'mcp' | 'agent' | 'default'

const SHORT_NAME_BY_TOOL: Record<string, string> = {
  Read: 'file',
  Write: 'write',
  Edit: 'edit',
  Grep: 'rg',
  Glob: 'glob',
  Bash: 'bash',
  Shell: 'bash',
  PowerShell: 'ps',
  Task: 'agent',
  CreatePlan: 'plan',
  'Create Plan': 'plan',
  Delete: 'rm',
  Move: 'mv',
  Fetch: 'fetch',
  Think: 'think',
  Skill: 'skill',
}

/** 顶栏右侧弱化短名；MCP 等可走 displayName 覆盖。 */
export function toolShortName(name: string, displayName?: string): string {
  if (displayName) return displayName
  const trimmed = (name || '').trim()
  if (!trimmed) return 'tool'
  if (SHORT_NAME_BY_TOOL[trimmed]) return SHORT_NAME_BY_TOOL[trimmed]
  if (trimmed.startsWith('mcp__')) {
    const rest = trimmed.slice('mcp__'.length)
    const sep = rest.indexOf('__')
    if (sep > 0) return rest.slice(sep + 2) || rest.slice(0, sep)
    return rest || 'mcp'
  }
  // ACP 历史：曾把 title（整段 command/摘要）误写入 tool name，避免与标题区重复。
  if (trimmed.length > 32 || /\s/.test(trimmed)) return 'tool'
  return trimmed
}

/** 由修饰 class / 工具名推断图标。 */
export function toolIconKind(
  name: string,
  modifierClass?: string,
): ToolIconKind {
  if (modifierClass?.includes('chat-tool-row--bash')) return 'terminal'
  if (modifierClass?.includes('chat-tool-row--mcp')) return 'mcp'
  if (modifierClass?.includes('chat-tool-row--file')) {
    return name === 'Grep' || name === 'Glob' ? 'search' : 'file'
  }
  if (name === 'Bash' || name === 'Shell' || name === 'PowerShell') {
    return 'terminal'
  }
  if (name === 'Task') return 'agent'
  if (name === 'Grep' || name === 'Glob') return 'search'
  if (name === 'Read' || name === 'Write' || name === 'Edit') return 'file'
  if (name.startsWith('mcp__')) return 'mcp'
  return 'default'
}
