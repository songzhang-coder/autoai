import { describe, expect, test } from 'bun:test'
import {
  INSTALL_ORDER,
  canEnableDesktop,
  canOpenRemote,
  hasUbuntuCloud,
  toTerminalRow,
  type TerminalRow,
} from './workspaceManagerModel'

function row(over: Partial<TerminalRow> = {}): TerminalRow {
  return {
    id: 'rt-1',
    label: '机器',
    displayName: '我的机器',
    os: 'linux',
    kind: 'local',
    hostname: 'h',
    provisionedBy: 'user',
    platformFlavor: '',
    online: true,
    workspaceOk: true,
    capabilities: [],
    lastSeen: '',
    version: '',
    latestVersion: '',
    updateAvailable: false,
    ...over,
  }
}

describe('workspaceManagerModel', () => {
  test('toTerminalRow trims, falls back names, and filters capabilities', () => {
    const out = toTerminalRow({
      id: '  rt-9 ',
      displayName: ' 桌面A ',
      os: ' Linux ',
      provisionedBy: ' platform ',
      platformFlavor: ' UBUNTU ',
      online: true,
      workspaceOk: 'yes',
      capabilities: [' rc2 ', '', 'desktop', null],
      version: ' 0.2.20 ',
      updateAvailable: 1,
    })
    expect(out).toEqual({
      id: 'rt-9',
      label: '桌面A',
      displayName: '桌面A',
      os: 'Linux',
      kind: '',
      hostname: '',
      provisionedBy: 'platform',
      platformFlavor: 'ubuntu',
      online: true,
      workspaceOk: false,
      capabilities: ['rc2', 'desktop'],
      lastSeen: '',
      version: '0.2.20',
      latestVersion: '',
      updateAvailable: false,
    })
    const empty = toTerminalRow({ id: 'rt-2' })
    expect(empty.label).toBe('rt-2')
    expect(empty.capabilities).toEqual([])
  })

  test('canOpenRemote requires online or platform, optionally workspaceOk/rc2', () => {
    expect(canOpenRemote(row({ online: false, workspaceOk: true }))).toBe(false)
    expect(canOpenRemote(row({ provisionedBy: 'platform', online: false, workspaceOk: false }))).toBe(true)
    expect(canOpenRemote(row({ workspaceOk: false, capabilities: [] }))).toBe(false)
    expect(canOpenRemote(row({ workspaceOk: false, capabilities: ['rc2'] }))).toBe(true)
    expect(canOpenRemote(row({ workspaceOk: true }))).toBe(true)
  })

  test('canEnableDesktop only for online Linux user runtimes with desktop capability', () => {
    expect(canEnableDesktop(row({ provisionedBy: 'platform', capabilities: ['desktop'] }))).toBe(false)
    expect(canEnableDesktop(row({ online: false, capabilities: ['desktop'] }))).toBe(false)
    expect(canEnableDesktop(row({ workspaceOk: false, capabilities: ['desktop'] }))).toBe(false)
    expect(canEnableDesktop(row({ capabilities: [] }))).toBe(false)
    expect(canEnableDesktop(row({ capabilities: ['desktop'], os: 'Linux 6.8' }))).toBe(true)
    expect(canEnableDesktop(row({ capabilities: ['desktop'], os: '' }))).toBe(true)
    expect(canEnableDesktop(row({ capabilities: ['desktop'], os: 'darwin' }))).toBe(false)
  })

  test('hasUbuntuCloud only counts platform ubuntu or unknown flavor', () => {
    expect(hasUbuntuCloud([])).toBe(false)
    expect(hasUbuntuCloud([row({ provisionedBy: 'platform', platformFlavor: 'windows' })])).toBe(false)
    expect(hasUbuntuCloud([row({ provisionedBy: 'user', platformFlavor: 'ubuntu' })])).toBe(false)
    expect(hasUbuntuCloud([row({ provisionedBy: 'platform', platformFlavor: 'ubuntu' })])).toBe(true)
    expect(hasUbuntuCloud([row({ provisionedBy: 'platform', platformFlavor: '' })])).toBe(true)
  })

  test('INSTALL_ORDER keeps four platforms in fixed order', () => {
    expect(INSTALL_ORDER.map((i) => i.key)).toEqual(['windows', 'mac', 'linux', 'android'])
  })
})
