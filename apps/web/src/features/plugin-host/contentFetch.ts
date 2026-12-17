/**
 * 按 ui.json content 声明拉数据：
 * - content.action：服务端解析 runtime.actions 后执行
 * 返回的 JSON 按 items/value/label 等映射成 Host 控件数据。
 */

import type { PluginWidgetContent } from '@/features/plugins/contributionHost'
import { runPluginAction } from './pluginFetch'

export type HostOption = {
  value: string
  label: string
  raw: Record<string, unknown>
}

export type ContentContext = {
  plugin?: string
  userId?: string
  sessionId?: string
  env: Record<string, string>
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null
}

/** 读取点号路径，如 data.items。 */
function readPath(value: unknown, path: string): unknown {
  const key = String(path || '').trim()
  if (!key) return value
  let cur: unknown = value
  for (const part of key.split('.')) {
    const row = asRecord(cur)
    if (!row) return undefined
    cur = row[part]
  }
  return cur
}

export function asText(value: unknown): string {
  if (value == null) return ''
  if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') {
    return String(value).trim()
  }
  return ''
}

/** 描述响应形态，方便把映射错误展示给用户。 */
function describeContentPayload(data: unknown): string {
  if (data == null) return 'null'
  if (Array.isArray(data)) return `数组(长度 ${data.length})`
  const row = asRecord(data)
  if (!row) return typeof data
  const keys = Object.keys(row).slice(0, 16)
  return keys.length ? '对象键 ' + keys.join(', ') : '空对象'
}

/** 按 content.items 取列表（空路径表示响应本身是数组）；对不上时抛错。 */
export function extractContentRows(data: unknown, itemsPath: string): unknown[] {
  const path = String(itemsPath || '').trim()
  const found = path ? readPath(data, path) : data
  if (Array.isArray(found)) return found
  const where = path ? `content.items="${path}"` : '未声明 content.items 时响应'
  throw new Error(`${where} 不是数组，响应是 ${describeContentPayload(data)}`)
}

/** 按 runtime action 取数。 */
async function fetchContentBody(content: PluginWidgetContent, ctx: ContentContext): Promise<unknown> {
  const body = await runPluginAction({
    sessionId: ctx.sessionId,
    plugin: String(ctx.plugin || '').trim(),
    action: String(content.action || '').trim(),
  })
  const error = asText(asRecord(body)?.error)
  if (error) throw new Error(error)
  return body
}

/** 执行 content.action，按 items/value/label 映射成选项。 */
export async function fetchContentOptions(content: PluginWidgetContent, ctx: ContentContext): Promise<HostOption[]> {
  if (!content.action || !ctx.plugin) return []
  return mapContentOptions(content, await fetchContentBody(content, ctx))
}

/** 把响应按 items/value/label 路径映射成选项；label 未声明时显示 value。 */
function mapContentOptions(content: PluginWidgetContent, body: unknown): HostOption[] {
  const valueKey = String(content.value || 'id').trim() || 'id'
  const labelKey = String(content.label || '').trim()
  const rows = extractContentRows(body, content.items || '')
  const mapped = rows.flatMap((item) => {
    const raw = asRecord(item) || {}
    const value = asText(readPath(raw, valueKey))
    if (!value) return []
    const label = (labelKey && asText(readPath(raw, labelKey))) || value
    return [{ value, label, raw }]
  })
  if (rows.length && !mapped.length) {
    const sample = asRecord(rows[0]) || {}
    throw new Error(
      `拉到 ${rows.length} 条，但 value 都为空（value=${valueKey}）。第一条 ${describeContentPayload(sample)}`,
    )
  }
  return mapped
}

/** 选项匹配：当前值对上选项 value。 */
export function matchHostOption(options: HostOption[], value: string): HostOption | undefined {
  const v = String(value || '').trim()
  if (!v) return undefined
  return options.find((row) => row.value === v)
}
