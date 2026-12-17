/** 输入框文本工具：@ 引用格式与 `/` 命令解析。 */

/** 将 workspace 相对路径格式化为 Agent 可识别的 @ 引用文本。 */
export function formatWorkspaceAtMention(relPath: string): string {
  const full = 'workspace/' + String(relPath || '').replace(/^\/+/, '')
  if (/\s/.test(full)) return '@"' + full + '"'
  return '@' + full
}

const PROMPT_SLASH_RE = /(?:^|\s)\/([^\s/]*)$/

/** 解析光标前的 /query；返回 / 起始偏移与查询串（不含 /）。 */
export function parsePromptSlash(
  text: string,
  cursor: number,
): { start: number; query: string } | null {
  const before = text.slice(0, cursor)
  const m = before.match(PROMPT_SLASH_RE)
  if (!m) return null
  const query = m[1] || ''
  const slashIndex = before.lastIndexOf('/')
  if (slashIndex < 0) return null
  return { start: slashIndex, query }
}
