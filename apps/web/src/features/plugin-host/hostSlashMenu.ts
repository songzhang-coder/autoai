import { parsePromptSlash } from '@/features/chat/promptEditor'
import { listSlashCommands, type SlashCommandItem } from '@/features/chat/slashCommandList'

export type HostSlashItem = SlashCommandItem

/** 按 query 聚合内置命令与插件 ui.json commands。 */
export async function buildHostSlashItems(
  query: string,
): Promise<HostSlashItem[]> {
  return listSlashCommands(query)
}

export function getHostSlashContext(
  text: string,
  cursor: number,
): { start: number; query: string } | null {
  return parsePromptSlash(text, cursor)
}

/** 用 replacement 替换 textarea 内当前 /token。 */
export function replaceTextareaSlashToken(
  text: string,
  cursor: number,
  replacement: string,
): { text: string; cursor: number } {
  const ctx = getHostSlashContext(text, cursor)
  if (!ctx) return { text, cursor }
  const before = text.slice(0, ctx.start)
  const after = text.slice(cursor)
  const nextText = before + replacement + after
  return { text: nextText, cursor: before.length + replacement.length }
}

/** 在光标插入命令；若正在输入 /token 则替换该片段。 */
export function insertTextareaCommand(
  text: string,
  cursor: number,
  insertText: string,
): { text: string; cursor: number } {
  const ctx = getHostSlashContext(text, cursor)
  if (ctx) return replaceTextareaSlashToken(text, cursor, insertText)
  const next = text.slice(0, cursor) + insertText + text.slice(cursor)
  return { text: next, cursor: cursor + insertText.length }
}
