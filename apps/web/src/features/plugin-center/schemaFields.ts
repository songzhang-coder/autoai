/**
 * 把设置表单的 env.schema 拆成页签可渲染的两类字段：普通字段与 managed-list 集合。
 */
import type { FieldAction, SchemaDoc, SchemaProp } from './api'

export type ScalarField = {
  key: string
  title: string
  description: string
  type: string
  /** x-secret 的密钥字段：服务端只回掩码，原样回传表示不修改。 */
  secret: boolean
  textarea: boolean
  readOnly: boolean
  defaultValue: string
  required: boolean
  /** 打开设置分区时先执行的动作 id，用它写出只读展示值。 */
  loadAction?: string
  /** 字段有值时按间隔执行的动作 id，动作用 envPatch.user 刷新展示。 */
  pollAction?: string
  /** x-widget：textarea 多行；qrcode 二维码；status 徽章；bot 助手；workspaces 工作环境管理。 */
  widget?: string
  /** status 徽章点亮时，当前值须以此开头。 */
  okPrefix?: string
  actions: FieldAction[]
}

export type CollectionField = {
  key: string
  title: string
  description: string
  prop: SchemaProp
}

function fieldActions(prop: SchemaProp): FieldAction[] {
  const rows = prop['x-actions']
  if (Array.isArray(rows)) return rows.filter((item) => Boolean(item?.id))
  return prop['x-action']?.id ? [prop['x-action']] : []
}

/** 拆分 schema：array + x-collection: managed-list 作为集合，其余为普通字段。 */
export function splitSchema(doc: SchemaDoc | undefined): {
  scalars: ScalarField[]
  collections: CollectionField[]
} {
  const scalars: ScalarField[] = []
  const collections: CollectionField[] = []
  const required = new Set(doc?.required || [])
  for (const [key, prop] of Object.entries(doc?.properties || {})) {
    if (prop['x-hidden']) continue
    if (prop.type === 'array') {
      if (prop['x-collection'] === 'managed-list') {
        collections.push({ key, title: prop.title || key, description: prop.description || '', prop })
      }
      continue
    }
    scalars.push({
      key,
      title: prop.title || key,
      description: prop.description || '',
      type: prop.type || 'string',
      secret: prop['x-secret'] === true,
      textarea: prop['x-widget'] === 'textarea',
      widget: prop['x-widget'] || undefined,
      okPrefix: prop['x-ok-prefix'] || undefined,
      readOnly: prop['x-readonly'] === true,
      defaultValue: prop.default == null ? '' : String(prop.default),
      required: required.has(key),
      loadAction: prop['x-load-action'] || undefined,
      pollAction: prop['x-poll-action'] || undefined,
      actions: fieldActions(prop),
    })
  }
  return { scalars, collections }
}
