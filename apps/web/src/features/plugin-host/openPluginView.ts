/**
 * 本窗口打开或聚焦插件页签（用户手势）。页签开合不经 plugin.call。
 */
type OpenPluginView = (plugin: string, view: string) => void

let handler: OpenPluginView | null = null

/** AutoAIHostApp 挂载时登记；卸载时清掉。 */
export function setOpenPluginViewHandler(next: OpenPluginView | null): void {
  handler = next
}

/** 打开或聚焦 plugin:view 页签并展开右侧列（仅本窗口）。 */
export function openPluginView(plugin: string, view: string): void {
  const p = String(plugin || '').trim()
  const v = String(view || '').trim()
  if (!p || !v || !handler) return
  handler(p, v)
}
