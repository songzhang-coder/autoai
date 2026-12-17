import { DefaultToolRenderer } from './DefaultToolRenderer'
import { McpToolRenderer } from './McpToolRenderer'
import { extractCommand, parseToolInputObject } from './parseToolPayload'
import type { ToolRenderer } from './types'

/** 按工具名注册的专用渲染器；未命中时回退 DefaultToolRenderer。 */
const toolRenderers = new Map<string, ToolRenderer>()

/** 注册（或覆盖）指定工具名的渲染器。 */
export function registerToolRenderer(
  name: string,
  renderer: ToolRenderer,
): void {
  const key = name.trim()
  if (!key) {
    throw new Error('registerToolRenderer requires a non-empty tool name')
  }
  toolRenderers.set(key, renderer)
}

/**
 * 按工具名取渲染器；精确命中优先，其次 mcp__* 与 autoai-host 裸名插件动作工具 plugin__*。
 * 入参含 command 时走 Bash（兼容 ACP 历史把 command 当 name 的数据）。
 */
export function getToolRenderer(
  name: string,
  input?: string | null,
): ToolRenderer {
  const key = typeof name === 'string' ? name.trim() : ''
  if (key) {
    const custom = toolRenderers.get(key)
    if (custom) return custom
    if (key.startsWith('mcp__') || key.startsWith('plugin__')) return McpToolRenderer
  }
  if (extractCommand(parseToolInputObject(input))) {
    const bash = toolRenderers.get('Bash')
    if (bash) return bash
  }
  return DefaultToolRenderer
}
