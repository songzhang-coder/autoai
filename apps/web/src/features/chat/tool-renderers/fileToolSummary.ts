import {
  extractFilePath,
  extractPattern,
  truncatePath,
  truncateSummary,
} from './parseToolPayload'

export function buildFileSummary(
  toolName: string,
  input: Record<string, unknown> | null,
  fallback: string,
): string {
  const path = extractFilePath(input)
  const pattern = extractPattern(input)
  if (toolName === 'Grep' || toolName === 'Glob') {
    if (pattern && path) {
      return truncateSummary(pattern, 48) + ' · ' + truncatePath(path, 72)
    }
    if (pattern) return truncateSummary(pattern)
    if (path) return truncatePath(path)
  }
  if (path) return truncatePath(path)
  if (pattern) return truncateSummary(pattern)
  if (fallback && !fallback.startsWith('{')) return fallback
  return fallback || '（无路径）'
}

export function editHint(input: Record<string, unknown> | null): string {
  if (!input) return ''
  const oldS =
    typeof input.old_string === 'string' ? input.old_string.trim() : ''
  const newS =
    typeof input.new_string === 'string' ? input.new_string.trim() : ''
  if (!oldS && !newS) return ''
  const oldLine = oldS.split('\n')[0] || ''
  const newLine = newS.split('\n')[0] || ''
  if (oldLine && newLine) {
    return truncateSummary(`替换：${oldLine} → ${newLine}`, 160)
  }
  if (newLine) return truncateSummary(`写入：${newLine}`, 160)
  return truncateSummary(`删除：${oldLine}`, 160)
}

export function writeHint(input: Record<string, unknown> | null): string {
  if (!input) return ''
  const contents = typeof input.contents === 'string' ? input.contents : ''
  if (!contents) return '写入文件'
  const lines = contents.split('\n').length
  return `写入 ${lines} 行`
}

export function extractReadOffset(
  input: Record<string, unknown> | null,
): number | undefined {
  if (!input) return undefined
  const raw = input.offset
  const n = typeof raw === 'number' ? raw : Number(raw)
  if (!Number.isFinite(n) || n < 1) return undefined
  return Math.floor(n)
}
