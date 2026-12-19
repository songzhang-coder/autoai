/**
 * 远控设置「工作环境」列表的纯模型：行数据归一化与按钮可用性判断。
 * 从 WorkspaceManager.tsx 拆出，行为保持不变，便于单测。
 */
export type TerminalRow = {
  id: string
  label: string
  displayName: string
  os: string
  kind: string
  hostname: string
  provisionedBy: string
  platformFlavor: string
  online: boolean
  workspaceOk: boolean
  capabilities: string[]
  lastSeen: string
  version: string
  latestVersion: string
  updateAvailable: boolean
}

export type InstallCmds = { windows: string; mac: string; linux: string; android: string }

export const INSTALL_ORDER: Array<{ key: keyof InstallCmds; label: string }> = [
  { key: 'windows', label: 'Windows' },
  { key: 'mac', label: 'macOS' },
  { key: 'linux', label: 'Linux' },
  { key: 'android', label: 'Android（App）' },
]

/** 把 /api/terminals 返回的一行归一化为前端行模型（缺失字段用空串/false）。 */
export function toTerminalRow(row: Record<string, unknown>): TerminalRow {
  return {
    id: String(row.id || '').trim(),
    label: String(row.label || row.displayName || row.id || '').trim(),
    displayName: String(row.displayName || row.label || row.id || '').trim(),
    os: String(row.os || '').trim(),
    kind: String(row.kind || '').trim(),
    hostname: String(row.hostname || '').trim(),
    provisionedBy: String(row.provisionedBy || '').trim(),
    platformFlavor: String((row as { platformFlavor?: string }).platformFlavor || '')
      .trim()
      .toLowerCase(),
    online: row.online === true,
    workspaceOk: row.workspaceOk === true,
    capabilities: Array.isArray(row.capabilities)
      ? row.capabilities.map((c) => String(c || '').trim()).filter(Boolean)
      : [],
    lastSeen: String(row.lastSeen || '').trim(),
    version: String(row.version || '').trim(),
    latestVersion: String(row.latestVersion || '').trim(),
    updateAvailable: row.updateAvailable === true,
  }
}

export function canOpenRemote(row: TerminalRow): boolean {
  if (!row.online && row.provisionedBy !== 'platform') return false
  if (row.workspaceOk) return true
  return row.capabilities.includes('rc2') || row.provisionedBy === 'platform'
}

export function canEnableDesktop(row: TerminalRow): boolean {
  // 平台云桌面已是基准镜像；「启用/更新桌面」只给用户侧 Linux runtime。
  if (row.provisionedBy === 'platform') return false
  if (!row.online || !row.workspaceOk) return false
  if (!row.capabilities.includes('desktop')) return false
  const os = row.os.toLowerCase()
  return os.includes('linux') || os === ''
}

export function hasUbuntuCloud(rows: TerminalRow[]): boolean {
  return rows.some(
    (row) =>
      row.provisionedBy === 'platform' &&
      (row.platformFlavor === 'ubuntu' || row.platformFlavor === ''),
  )
}
