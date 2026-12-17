/**
 * 打开远控：Host 应用注册，插件 RPC（terminals.openRemote）转发到此。
 */

type OpenRemoteFn = (terminalId: string, displayName: string) => void

let openRemoteFn: OpenRemoteFn | null = null

/** AutoAIHostApp 挂载时注册；卸载时清空。 */
export function registerWorkspaceHostBridge(api: { openRemote: OpenRemoteFn }): () => void {
  openRemoteFn = api.openRemote
  return () => {
    if (openRemoteFn === api.openRemote) openRemoteFn = null
  }
}

export function bridgeOpenRemote(terminalId: string, displayName: string): void {
  if (!openRemoteFn) throw new Error('打开远控未就绪')
  openRemoteFn(terminalId, displayName)
}

/** 空态「去远控设置」：打开插件中心并定位到 desktop 分区。 */
export const PLUGIN_SETTINGS_FOCUS_KEY = 'autoai.pluginSettingsFocus'

export function requestPluginSettingsFocus(plugin: string): void {
  const name = String(plugin || '').trim()
  if (!name) return
  try {
    localStorage.setItem(PLUGIN_SETTINGS_FOCUS_KEY, name)
  } catch {
    // ignore
  }
}

export function consumePluginSettingsFocus(): string {
  try {
    const name = String(localStorage.getItem(PLUGIN_SETTINGS_FOCUS_KEY) || '').trim()
    if (name) localStorage.removeItem(PLUGIN_SETTINGS_FOCUS_KEY)
    return name
  } catch {
    return ''
  }
}
