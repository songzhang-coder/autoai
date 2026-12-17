/**
 * ui.json overlay 贡献 → 可挂 PluginEmbedHost 的 view。
 * 宿主只认输入框上方的 form 槽位（HostFormSlot 挂载）。
 */
import type { PluginOverlayContribution, PluginViewContribution } from '@/features/plugins/contributionHost'

/** overlay 的宿主上下文 tabKey：保证与内容页签 key 不冲突。 */
export function overlayTabKey(plugin: string, overlayId: string): string {
  return 'overlay:' + plugin + ':' + overlayId
}

/** 把 overlay 贡献合成 view：content / grants 来自 overlay，标题缺省取绑定 view 的标题。 */
export function viewForOverlay(
  overlay: PluginOverlayContribution,
  views: PluginViewContribution[],
): PluginViewContribution {
  const viewId = String(overlay.view || '').trim()
  const matched = viewId
    ? views.find((row) => row.plugin === overlay.plugin && String(row.id || '').trim() === viewId)
    : undefined
  return {
    id: overlay.id,
    plugin: overlay.plugin,
    pluginId: overlay.pluginId,
    title: overlay.title || matched?.title || overlay.id,
    order: overlay.order || 0,
    content: overlay.content,
    grants: overlay.grants,
  }
}
