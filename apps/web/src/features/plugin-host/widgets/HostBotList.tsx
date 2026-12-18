import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import {
  botAvatarOf,
  botChannelSlotsOf,
  botDutyOf,
  botIdForSession,
  botIdOf,
  botListTitle,
  botModelProviderIdOf,
  botPaused,
  botSessionIdOf,
  botSubtaskModelProviderIdsOf,
  botTasksOf,
  botWakeSlotsOf,
  botWorkspaceDeviceLabelOf,
  botWorkspaceDeviceOf,
  createBot,
  deleteBot,
  fetchBot,
  fetchBotList,
  migrateBotWorkspace,
  updateBot,
  type BotListItem,
} from '../botListApi'
import { notifySessionListChanged } from '@/shared/sessionListEvents'
import { chatSessions } from '@/features/chat/session/chatSessions'
import { subscribeBotWakeChanged } from '../botWakeBus'
import { postNative } from '../native'
import { fetchHostTerminals } from '../hostTerminalsApi'
import { listLLMProviders } from '@/features/llm-config/api'
import { runPluginAction } from '../pluginFetch'
import {
  contributionsTerminal,
  fetchPluginContributions,
  getPluginContributionsSnapshot,
  refreshPluginContributions,
  type PluginContributionsSnapshot,
} from '@/features/plugins/contributionHost'
import { Codicon, Tooltip, useToast } from '@/shared/ui'
import type { HostTerminalRow } from '../hostTerminalsApi'
import { HostBotRailItem } from './HostBotRailItem'
import {
  HostBotSettingsModal,
  type HostBotChannelSlotOption,
  type HostBotModelOption,
  type HostBotWorkspaceOption,
} from './HostBotSettingsModal'

export const HOST_BOT_DRAWER_ID = 'builtin:bots'

export type HostBotEditHandle = {
  openCreate: () => void
  openDuty: () => void
  /** 打开指定助手的设置。focusPlugin 滚到该插件配置。 */
  openBot: (botId: string, focusPlugin?: string) => void
  /** 打开当前会话所属助手的设置。对不上助手时不打开。还没有助手时进入新建。 */
  openSettings: (focusPlugin?: string) => void
  /** 关闭助手设置弹窗并清空表单态。 */
  closeSettings: () => void
  /** 重新拉单个助手（含名下长任务），写回列表。 */
  refreshBot: (id: string) => Promise<BotListItem | null>
}

export type HostBotsChange = {
  count: number
  loading: boolean
  sessionIds: string[]
  bots: BotListItem[]
  /** 正在迁移工作环境的助手 id；输入与唤醒需锁定。 */
  migratingBotId: string
}

export type HostBotSettingsOpen = {
  mode: 'create' | 'edit'
  title: string
}

type UseHostBotListOptions = {
  userId?: string
  loggedIn?: boolean
  currentSessionId?: string
  onActivateBot?: (sessionId: string) => void
  onBotsChange?: (state: HostBotsChange) => void
  onSessionArchived?: (sessionId: string) => void
  /** 打开助手设置时顺带收掉旧页签（若布局里还有）。 */
  onOpenSettingsTab?: (info: HostBotSettingsOpen) => void
  /** 关闭助手设置时顺带收掉旧页签（若布局里还有）。 */
  onCloseSettingsTab?: () => void
}

async function loadProviderOptions(
  plugin: string,
  sessionId?: string,
): Promise<HostBotModelOption[]> {
  const body = await runPluginAction({
    sessionId: String(sessionId || '').trim() || undefined,
    plugin,
    action: 'listProviders',
  })
  const row = body && typeof body === 'object' ? (body as Record<string, unknown>) : null
  const error = String(row?.error || '').trim()
  if (error) throw new Error(error)
  const providers = Array.isArray(row?.providers) ? row.providers : []
  const out: HostBotModelOption[] = []
  for (const item of providers) {
    if (!item || typeof item !== 'object') continue
    const provider = item as Record<string, unknown>
    const value = String(provider.id || '').trim()
    if (!value) continue
    const label = String(provider.label || '').trim() || value
    out.push({ value, label })
  }
  return out
}

async function loadModelProviderOptions(sessionId?: string): Promise<HostBotModelOption[]> {
  const out: HostBotModelOption[] = []
  const seen = new Set<string>()
  let dbOk = false
  try {
    const rows = await listLLMProviders()
    dbOk = true
    for (const p of rows) {
      if (!p.id || seen.has(p.id)) continue
      seen.add(p.id)
      out.push({ value: p.id, label: `${p.name} · ${p.protocol} / ${p.model}${p.isDefault ? '（默认）' : ''}` })
    }
  } catch {
    /* 设置页 API 不可用时回落到旧的 llm 插件目录 */
  }
  try {
    const pluginRows = await loadProviderOptions('llm', sessionId)
    for (const row of pluginRows) {
      if (!row.value || seen.has(row.value)) continue
      seen.add(row.value)
      out.push(row)
    }
  } catch (err) {
    if (!dbOk && out.length === 0) throw err
  }
  return out
}

async function loadSlotOptions(
  contrib: { plugin?: string; action?: string }[],
  occupied: Map<string, string>,
  sessionId?: string,
): Promise<HostBotChannelSlotOption[]> {
  const out: HostBotChannelSlotOption[] = []
  const seen = new Set<string>()
  for (const row of contrib) {
    const plugin = String(row.plugin || '').trim()
    const action = String(row.action || '').trim()
    if (!plugin || !action) continue
    const body = await runPluginAction({
      sessionId: String(sessionId || '').trim() || undefined,
      plugin,
      action,
    })
    const data = body && typeof body === 'object' ? (body as Record<string, unknown>) : null
    const error = String(data?.error || '').trim()
    if (error) throw new Error(error)
    const slots = Array.isArray(data?.slots) ? data.slots : []
    for (const item of slots) {
      if (!item || typeof item !== 'object') continue
      const slot = item as Record<string, unknown>
      const slotId = String(slot.id || '').trim()
      if (!slotId) continue
      const value = `${plugin}/${slotId}`
      if (seen.has(value)) continue
      seen.add(value)
      const title = String(slot.title || '').trim() || slotId
      out.push({
        value,
        label: title,
        occupiedBy: occupied.get(value) || '',
      })
    }
  }
  return out
}

function slotAlsoBoundMap(
  bots: BotListItem[],
  currentBotId: string,
  refsOf: (bot: BotListItem) => string[],
): Map<string, string> {
  const titles = new Map<string, string[]>()
  for (const bot of bots) {
    const id = botIdOf(bot)
    if (!id || id === currentBotId) continue
    const title = botListTitle(bot)
    for (const ref of refsOf(bot)) {
      const rows = titles.get(ref) || []
      if (!rows.includes(title)) rows.push(title)
      titles.set(ref, rows)
    }
  }
  const occupied = new Map<string, string>()
  for (const [ref, rows] of titles) {
    occupied.set(ref, rows.join('、'))
  }
  return occupied
}

async function contributionsForBot(
  bots: BotListItem[],
  currentBotId: string,
): Promise<PluginContributionsSnapshot> {
  const item = bots.find((row) => botIdOf(row) === currentBotId)
  const term = (item ? botWorkspaceDeviceOf(item) : '') || contributionsTerminal()
  if (currentBotId && term) return fetchPluginContributions(currentBotId, term)
  await refreshPluginContributions()
  return getPluginContributionsSnapshot()
}

async function loadChannelSlotOptions(
  bots: BotListItem[],
  currentBotId: string,
  sessionId?: string,
): Promise<HostBotChannelSlotOption[]> {
  const snap = await contributionsForBot(bots, currentBotId)
  return loadSlotOptions(
    snap.channelSlots || [],
    slotAlsoBoundMap(bots, currentBotId, botChannelSlotsOf),
    sessionId,
  )
}

async function loadWakeSlotOptions(
  bots: BotListItem[],
  currentBotId: string,
  sessionId?: string,
): Promise<HostBotChannelSlotOption[]> {
  const snap = await contributionsForBot(bots, currentBotId)
  return loadSlotOptions(
    snap.wakeSlots || [],
    slotAlsoBoundMap(bots, currentBotId, botWakeSlotsOf),
    sessionId,
  )
}

export function useHostBotList({
  userId,
  loggedIn,
  currentSessionId,
  onActivateBot,
  onBotsChange,
  onSessionArchived,
  onOpenSettingsTab,
  onCloseSettingsTab,
}: UseHostBotListOptions) {
  const toast = useToast()
  const [bots, setBots] = useState<BotListItem[]>([])
  const [loading, setLoading] = useState(true)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [settingsFocusPlugin, setSettingsFocusPlugin] = useState('')
  const [settingsFocusSeq, setSettingsFocusSeq] = useState(0)
  const [modalMode, setModalMode] = useState<'create' | 'edit'>('create')
  const [editId, setEditId] = useState('')
  const [editTitle, setEditTitle] = useState('')
  const [editDuty, setEditDuty] = useState('')
  const [editAvatar, setEditAvatar] = useState('')
  const [editModelProviderId, setEditModelProviderId] = useState('')
  const [editSubtaskModelProviderIds, setEditSubtaskModelProviderIds] = useState<string[]>([])
  const [editFastMode, setEditFastMode] = useState(false)
  const [editChannelSlots, setEditChannelSlots] = useState<string[]>([])
  const [editWakeSlots, setEditWakeSlots] = useState<string[]>([])
  const [editWorkspaceDevice, setEditWorkspaceDevice] = useState('')
  const [currentWorkspaceDevice, setCurrentWorkspaceDevice] = useState('')
  const [currentWorkspaceLabel, setCurrentWorkspaceLabel] = useState('')
  const [workspaceOptions, setWorkspaceOptions] = useState<HostBotWorkspaceOption[]>([])
  const [workspaceOptionsError, setWorkspaceOptionsError] = useState('')
  const [workspaceOptionsLoading, setWorkspaceOptionsLoading] = useState(false)
  const [terminalsById, setTerminalsById] = useState<Record<string, HostTerminalRow>>({})
  const [modelOptions, setModelOptions] = useState<HostBotModelOption[]>([])
  const [modelOptionsError, setModelOptionsError] = useState('')
  const [modelOptionsLoading, setModelOptionsLoading] = useState(false)
  const [channelSlotOptions, setChannelSlotOptions] = useState<HostBotChannelSlotOption[]>([])
  const [channelSlotOptionsError, setChannelSlotOptionsError] = useState('')
  const [channelSlotOptionsLoading, setChannelSlotOptionsLoading] = useState(false)
  const [wakeSlotOptions, setWakeSlotOptions] = useState<HostBotChannelSlotOption[]>([])
  const [wakeSlotOptionsError, setWakeSlotOptionsError] = useState('')
  const [wakeSlotOptionsLoading, setWakeSlotOptionsLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [migrating, setMigrating] = useState(false)
  const [busyId, setBusyId] = useState('')
  const creatingRef = useRef(false)
  const user = String(userId || '').trim()
  const activeSession = String(currentSessionId || '').trim()

  const closeSettings = useCallback(() => {
    if (saving || migrating) return
    setSettingsOpen(false)
    setEditId('')
    setEditTitle('')
    setEditDuty('')
    setEditAvatar('')
    setEditModelProviderId('')
    setEditSubtaskModelProviderIds([])
    setEditFastMode(false)
    setEditChannelSlots([])
    setEditWakeSlots([])
    setEditWorkspaceDevice('')
    setCurrentWorkspaceDevice('')
    setCurrentWorkspaceLabel('')
  }, [migrating, saving])

  const revealSettingsTab = useCallback(
    (mode: 'create' | 'edit', title: string) => {
      setSettingsOpen(true)
      onOpenSettingsTab?.({ mode, title })
    },
    [onOpenSettingsTab],
  )

  const dismissSettingsTab = useCallback(() => {
    closeSettings()
    onCloseSettingsTab?.()
  }, [closeSettings, onCloseSettingsTab])

  const replaceBot = useCallback((bot: BotListItem) => {
    const id = botIdOf(bot)
    setBots((prev) => {
      if (prev.some((row) => botIdOf(row) === id)) {
        return prev.map((row) => (botIdOf(row) === id ? bot : row))
      }
      return [bot, ...prev]
    })
  }, [])

  const refreshBot = useCallback(
    async (id: string): Promise<BotListItem | null> => {
      const botId = String(id || '').trim()
      if (!botId) return null
      try {
        const fresh = await fetchBot(botId)
        replaceBot(fresh)
        return fresh
      } catch {
        return null
      }
    },
    [replaceBot],
  )

  const refresh = useCallback(async (): Promise<BotListItem[]> => {
    if (!user) {
      setBots([])
      return []
    }
    const list = await fetchBotList()
    setBots(list)
    return list
  }, [user])

  const loadWorkspaceOptions = useCallback(async (): Promise<HostBotWorkspaceOption[]> => {
    setWorkspaceOptionsLoading(true)
    setWorkspaceOptionsError('')
    try {
      const { terminals } = await fetchHostTerminals()
      const byId: Record<string, HostTerminalRow> = {}
      for (const row of terminals) {
        if (row.id) byId[row.id] = row
      }
      setTerminalsById(byId)
      const options: HostBotWorkspaceOption[] = terminals
        .filter((row) => row.workspaceOk || row.provisionedBy === 'platform')
        .map((row) => ({
          value: row.id,
          label: row.displayName || row.label || row.id,
        }))
      setWorkspaceOptions(options)
      return options
    } catch (error) {
      setTerminalsById({})
      setWorkspaceOptions([])
      setWorkspaceOptionsError(String(error instanceof Error ? error.message : error))
      return []
    } finally {
      setWorkspaceOptionsLoading(false)
    }
  }, [])

  useEffect(() => {
    if (!loggedIn || !user) {
      setBots([])
      setTerminalsById({})
      setLoading(false)
      return
    }
    let cancelled = false
    setLoading(true)
    void refresh()
      .catch((error) => {
        if (!cancelled) {
          toast.error(
            '加载助手失败: ' + String(error instanceof Error ? error.message : error),
          )
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    void loadWorkspaceOptions()
    return () => {
      cancelled = true
    }
  }, [loggedIn, user, refresh, toast, loadWorkspaceOptions])

  useEffect(() => {
    // 只报助手本尊会话：长任务走普通聊天列，不能进 assistantSessionIds。
    const listedMigrating = bots.find((row) => row.migrating)
    onBotsChange?.({
      count: bots.length,
      loading,
      sessionIds: bots.map((row) => botSessionIdOf(row)).filter(Boolean),
      bots,
      migratingBotId: listedMigrating
        ? botIdOf(listedMigrating)
        : migrating
          ? String(editId || '').trim()
          : '',
    })
  }, [bots, editId, loading, migrating, onBotsChange])

  // 插件 append 唤醒词：合并块表，闹钟入口与下次醒来面板即时刷新。
  useEffect(
    () =>
      subscribeBotWakeChanged((patch) => {
        setBots((prev) => {
          const i = prev.findIndex((row) => botIdOf(row) === patch.id)
          if (i < 0) return prev
          const cur = prev[i]
          if (!cur) return prev
          const next = prev.slice()
          next[i] = {
            ...cur,
            nextWakeAt: patch.nextWakeAt,
            wakeText: patch.wakeText,
            wakeBlocks: patch.wakeBlocks,
            wakeCron: patch.wakeCron,
          }
          return next
        })
      }),
    [],
  )

  // 长任务列表接口只给打开那一刻的回合快照；回合开始/结束时把 running 写回对应行。
  useEffect(
    () =>
      chatSessions.subscribeRunning((sid, running) => {
        setBots((prev) => {
          let touched = false
          const next = prev.map((bot) => {
            const tasks = botTasksOf(bot)
            const hit = tasks.find((task) => task.sessionId === sid)
            if (!hit || !!hit.running === running) return bot
            touched = true
            return {
              ...bot,
              tasks: tasks.map((task) =>
                task.sessionId === sid ? { ...task, running } : task,
              ),
            }
          })
          return touched ? next : prev
        })
      }),
    [],
  )

  const openSession = useCallback(
    (sid: string) => {
      if (!sid) return
      onActivateBot?.(sid)
      window.autoaiChatState?.({ sessionId: sid })
      postNative({ type: 'switchSession', sessionId: sid })
    },
    [onActivateBot],
  )

  const activate = useCallback(
    async (item: BotListItem) => {
      const id = botIdOf(item)
      if (!id) return
      void fetchBot(id).then(replaceBot).catch(() => undefined)
      const cached = botSessionIdOf(item)
      if (cached) openSession(cached)
      try {
        const fresh = await fetchBot(id)
        replaceBot(fresh)
        const sid = botSessionIdOf(fresh) || cached
        if (!sid) return
        openSession(sid)
      } catch {
        /* 列表里已有会话时仍可打开 */
      }
    },
    [openSession, replaceBot],
  )

  const refreshModelOptions = useCallback(async (sessionId?: string) => {
    setModelOptionsLoading(true)
    try {
      const rows = await loadModelProviderOptions(sessionId)
      setModelOptions(rows)
      setModelOptionsError('')
      const valid = new Set(rows.map((row) => row.value))
      // LLM Switch 重建服务商后旧 id 会失效；勾选态里看不见，保存时却会带上，这里按现网目录收口。
      setEditSubtaskModelProviderIds((prev) => prev.filter((id) => valid.has(id)))
      setEditModelProviderId((prev) => (prev && !valid.has(prev) ? '' : prev))
    } catch (error) {
      setModelOptions([])
      setModelOptionsError(String(error instanceof Error ? error.message : error))
    } finally {
      setModelOptionsLoading(false)
    }
  }, [])


  const refreshChannelSlotOptions = useCallback(
    async (sessionId?: string, currentBotId = '') => {
      setChannelSlotOptionsLoading(true)
      try {
        const rows = await loadChannelSlotOptions(bots, currentBotId, sessionId)
        setChannelSlotOptions(rows)
        setChannelSlotOptionsError('')
        const valid = new Set(rows.map((row) => row.value))
        setEditChannelSlots((prev) => prev.filter((id) => valid.has(id)))
      } catch (error) {
        setChannelSlotOptions([])
        setChannelSlotOptionsError(String(error instanceof Error ? error.message : error))
      } finally {
        setChannelSlotOptionsLoading(false)
      }
    },
    [bots],
  )

  const refreshWakeSlotOptions = useCallback(
    async (sessionId?: string, currentBotId = '') => {
      setWakeSlotOptionsLoading(true)
      try {
        const rows = await loadWakeSlotOptions(bots, currentBotId, sessionId)
        setWakeSlotOptions(rows)
        setWakeSlotOptionsError('')
        const valid = new Set(rows.map((row) => row.value))
        setEditWakeSlots((prev) => prev.filter((id) => valid.has(id)))
      } catch (error) {
        setWakeSlotOptions([])
        setWakeSlotOptionsError(String(error instanceof Error ? error.message : error))
      } finally {
        setWakeSlotOptionsLoading(false)
      }
    },
    [bots],
  )

  const openCreate = useCallback(() => {
    setModalMode('create')
    setEditId('')
    setEditTitle('')
    setEditDuty('')
    setEditAvatar('')
    setEditModelProviderId('')
    setEditSubtaskModelProviderIds([])
    setEditChannelSlots([])
    setEditWakeSlots([])
    setEditWorkspaceDevice('')
    setCurrentWorkspaceDevice('')
    setCurrentWorkspaceLabel('')
    revealSettingsTab('create', '新建助手')
    void refreshModelOptions(currentSessionId)
    void refreshChannelSlotOptions(currentSessionId)
    void refreshWakeSlotOptions(currentSessionId)
    void loadWorkspaceOptions().then((rows) => {
      if (rows.length === 1) setEditWorkspaceDevice(rows[0].value)
    })
  }, [
    currentSessionId,
    loadWorkspaceOptions,
    refreshChannelSlotOptions,
    refreshWakeSlotOptions,
    refreshModelOptions,
    revealSettingsTab,
  ])

  const openEditItem = useCallback(async (item: BotListItem) => {
    const id = botIdOf(item)
    if (!id) return
    const tabTitle = botListTitle(item) || '助手设置'
    const device = botWorkspaceDeviceOf(item)
    const label = botWorkspaceDeviceLabelOf(item) || device
    setModalMode('edit')
    setEditId(id)
    setEditTitle(botListTitle(item))
    setEditDuty(botDutyOf(item))
    setEditAvatar(botAvatarOf(item))
    setEditModelProviderId(botModelProviderIdOf(item))
    setEditSubtaskModelProviderIds(botSubtaskModelProviderIdsOf(item))
    setEditFastMode(Boolean(item.fastMode))
    setEditChannelSlots(botChannelSlotsOf(item))
    setEditWakeSlots(botWakeSlotsOf(item))
    setEditWorkspaceDevice(device)
    setCurrentWorkspaceDevice(device)
    setCurrentWorkspaceLabel(label)
    revealSettingsTab('edit', tabTitle)
    void refreshModelOptions(botSessionIdOf(item) || currentSessionId)
    void refreshChannelSlotOptions(botSessionIdOf(item) || currentSessionId, id)
    void refreshWakeSlotOptions(botSessionIdOf(item) || currentSessionId, id)
    void loadWorkspaceOptions()
    try {
      const fresh = await fetchBot(id)
      const freshDevice = botWorkspaceDeviceOf(fresh)
      const freshLabel = botWorkspaceDeviceLabelOf(fresh) || freshDevice
      setEditTitle(botListTitle(fresh))
      setEditDuty(botDutyOf(fresh))
      setEditAvatar(botAvatarOf(fresh))
      setEditModelProviderId(botModelProviderIdOf(fresh))
      setEditSubtaskModelProviderIds(botSubtaskModelProviderIdsOf(fresh))
      setEditFastMode(Boolean(fresh.fastMode))
      setEditChannelSlots(botChannelSlotsOf(fresh))
      setEditWakeSlots(botWakeSlotsOf(fresh))
      setEditWorkspaceDevice(freshDevice)
      setCurrentWorkspaceDevice(freshDevice)
      setCurrentWorkspaceLabel(freshLabel)
      replaceBot(fresh)
      revealSettingsTab('edit', botListTitle(fresh) || tabTitle)
      void refreshModelOptions(botSessionIdOf(fresh) || currentSessionId)
      void refreshChannelSlotOptions(botSessionIdOf(fresh) || currentSessionId, id)
      void refreshWakeSlotOptions(botSessionIdOf(fresh) || currentSessionId, id)
    } catch {
      /* 先用列表里的名称和职责 */
    }
  }, [
    currentSessionId,
    loadWorkspaceOptions,
    refreshChannelSlotOptions,
    refreshWakeSlotOptions,
    refreshModelOptions,
    replaceBot,
    revealSettingsTab,
  ])

  const openBot = useCallback((botId: string, focusPlugin?: string) => {
    const item = bots.find((row) => botIdOf(row) === String(botId || '').trim())
    if (!item) return
    setSettingsFocusPlugin(String(focusPlugin || '').trim())
    setSettingsFocusSeq((n) => n + 1)
    void openEditItem(item)
  }, [bots, openEditItem])

  const openDuty = useCallback(() => {
    const emptyDuty = bots.find((row) => !botDutyOf(row).trim())
    if (!bots.length) {
      openCreate()
      return
    }
    void openEditItem(emptyDuty || bots[0])
  }, [bots, openCreate, openEditItem])

  const openSettings = useCallback((focusPlugin?: string) => {
    const focus = String(focusPlugin || '').trim()
    if (!bots.length) {
      setSettingsFocusPlugin(focus)
      setSettingsFocusSeq((n) => n + 1)
      openCreate()
      return
    }
    const id = botIdForSession(bots, activeSession)
    if (!id) return
    openBot(id, focus)
  }, [activeSession, bots, openBot, openCreate])

  const togglePause = useCallback(
    async (item: BotListItem) => {
      const id = botIdOf(item)
      if (!id || busyId) return
      setBusyId(id)
      try {
        const bot = await updateBot(id, { status: botPaused(item) ? 'running' : 'paused' })
        replaceBot(bot)
      } catch (error) {
        toast.error('更新失败: ' + String(error instanceof Error ? error.message : error))
      } finally {
        setBusyId('')
      }
    },
    [busyId, replaceBot, toast],
  )

  const removeBot = useCallback(
    async (item: BotListItem) => {
      const id = botIdOf(item)
      const sid = botSessionIdOf(item)
      if (!id || busyId) return
      setBusyId(id)
      setBots((prev) => prev.filter((row) => botIdOf(row) !== id))
      try {
        await deleteBot(id)
        toast.success('已删除助手')
      } catch (error) {
        toast.error('删除失败: ' + String(error instanceof Error ? error.message : error))
        void refresh().catch(() => undefined)
        setBusyId('')
        return
      }
      if (sid) onSessionArchived?.(sid)
      notifySessionListChanged()
      setBusyId('')
    },
    [busyId, onSessionArchived, refresh, toast],
  )

  const workspaceLabelOf = useCallback(
    (device: string) => {
      const id = String(device || '').trim()
      if (!id) return ''
      return workspaceOptions.find((row) => row.value === id)?.label || id
    },
    [workspaceOptions],
  )

  const submitModal = useCallback(async () => {
    if (saving || migrating || creatingRef.current) return
    if (modalMode === 'create') {
      const target = String(editWorkspaceDevice || '').trim()
      if (!target) {
        toast.error(
          workspaceOptions.length
            ? '请选择工作环境'
            : '请先在远控设置添加可用环境，再创建助手',
        )
        return
      }
    }
    creatingRef.current = true
    setSaving(true)
    try {
      if (modalMode === 'create') {
        const target = String(editWorkspaceDevice || '').trim()
        let bot = await createBot({
          title: editTitle,
          duty: editDuty,
          avatarUrl: editAvatar,
          modelProviderId: editModelProviderId,
          subtaskModelProviderIds: editSubtaskModelProviderIds,
          channelSlots: editChannelSlots,
          wakeSlots: editWakeSlots,
          workspaceDevice: target,
          workspaceDeviceLabel: workspaceLabelOf(target),
        })
        if (editFastMode) {
          bot = await updateBot(botIdOf(bot), { fastMode: true })
        }
        replaceBot(bot)
        toast.success('已创建助手')
        setEditId(botIdOf(bot))
        setModalMode('edit')
        setCurrentWorkspaceDevice(target)
        setCurrentWorkspaceLabel(workspaceLabelOf(target))
        await activate(bot)
      } else {
        if (!editId) return
        const bot = await updateBot(editId, {
          title: editTitle,
          duty: editDuty,
          avatarUrl: editAvatar,
          modelProviderId: editModelProviderId,
          subtaskModelProviderIds: editSubtaskModelProviderIds,
          fastMode: editFastMode,
          channelSlots: editChannelSlots,
          wakeSlots: editWakeSlots,
        })
        replaceBot({
          ...bot,
          workspaceDevice: currentWorkspaceDevice || botWorkspaceDeviceOf(bot),
          workspaceDeviceLabel: currentWorkspaceLabel || botWorkspaceDeviceLabelOf(bot),
        })
        toast.success('已保存')
        dismissSettingsTab()
      }
    } catch (error) {
      toast.error(
        (modalMode === 'create' ? '创建失败: ' : '保存失败: ') +
          String(error instanceof Error ? error.message : error),
      )
    } finally {
      creatingRef.current = false
      setSaving(false)
    }
  }, [
    activate,
    currentWorkspaceDevice,
    currentWorkspaceLabel,
    dismissSettingsTab,
    editAvatar,
    editChannelSlots,
    editWakeSlots,
    editDuty,
    editId,
    editModelProviderId,
    editSubtaskModelProviderIds,
    editFastMode,
    editTitle,
    editWorkspaceDevice,
    migrating,
    modalMode,
    replaceBot,
    saving,
    toast,
    workspaceLabelOf,
    workspaceOptions.length,
  ])

  const migrateWorkspace = useCallback(async () => {
    const id = String(editId || '').trim()
    const target = String(editWorkspaceDevice || '').trim()
    if (!id || !target || migrating || saving) return
    if (target === currentWorkspaceDevice) return
    setMigrating(true)
    const existing = bots.find((row) => botIdOf(row) === id)
    if (existing) replaceBot({ ...existing, migrating: true })
    try {
      const migrated = await migrateBotWorkspace(id, target, workspaceLabelOf(target))
      setCurrentWorkspaceDevice(migrated.workspaceDevice)
      setCurrentWorkspaceLabel(migrated.workspaceDeviceLabel)
      setEditWorkspaceDevice(migrated.workspaceDevice)
      if (existing) {
        replaceBot({
          ...existing,
          migrating: false,
          workspaceDevice: migrated.workspaceDevice,
          workspaceDeviceLabel: migrated.workspaceDeviceLabel,
        })
      } else {
        const fresh = await fetchBot(id)
        replaceBot({
          ...fresh,
          migrating: false,
          workspaceDevice: migrated.workspaceDevice,
          workspaceDeviceLabel: migrated.workspaceDeviceLabel,
        })
      }
      toast.success(
        migrated.filesCopied > 0
          ? `已迁移到 ${migrated.workspaceDeviceLabel}（${migrated.filesCopied} 个文件）`
          : `已切换到 ${migrated.workspaceDeviceLabel}`,
      )
    } catch (error) {
      if (existing) replaceBot({ ...existing, migrating: false })
      toast.error('迁移失败: ' + String(error instanceof Error ? error.message : error))
    } finally {
      setMigrating(false)
    }
  }, [
    bots,
    currentWorkspaceDevice,
    editId,
    editWorkspaceDevice,
    migrating,
    replaceBot,
    saving,
    toast,
    workspaceLabelOf,
  ])

  const createBotItem =
    loggedIn && user ? (
      <Tooltip content="新建助手" placement="right">
        <button
          type="button"
          className="host-bot-rail-avatar host-bot-rail-add"
          id="btnHostBotAdd"
          aria-label="新建助手"
          onClick={openCreate}
        >
          <span className="host-bot-rail-add-face" aria-hidden>
            <Codicon name="add" size={18} />
          </span>
        </button>
      </Tooltip>
    ) : null

  const body: ReactNode = (
    <div className="host-list-body host-bot-list-body is-rail-collapsed">
      {loggedIn && user && !(loading && !bots.length) ? (
        <>
          {bots.map((item) => {
            const id = botIdOf(item)
            return (
              <HostBotRailItem
                key={id}
                item={item}
                terminal={terminalsById[botWorkspaceDeviceOf(item)]}
                activeSession={activeSession}
                busy={busyId === id}
                onActivate={() => {
                  void activate(item)
                }}
                onTogglePause={() => {
                  void togglePause(item)
                }}
                onSettings={() => {
                  void openEditItem(item)
                }}
                onRemove={() => {
                  void removeBot(item)
                }}
              />
            )
          })}
          {createBotItem}
        </>
      ) : null}
    </div>
  )

  const settingsModal: ReactNode = (
    <HostBotSettingsModal
      open={settingsOpen}
      mode={modalMode}
      botId={modalMode === 'edit' ? editId : ''}
      focusPlugin={settingsFocusPlugin}
      focusSeq={settingsFocusSeq}
      saving={saving}
      migrating={migrating}
      title={editTitle}
      duty={editDuty}
      avatarUrl={editAvatar}
      modelProviderId={editModelProviderId}
      subtaskModelProviderIds={editSubtaskModelProviderIds}
      fastMode={editFastMode}
      channelSlots={editChannelSlots}
      wakeSlots={editWakeSlots}
      workspaceDevice={editWorkspaceDevice}
      currentWorkspaceDevice={currentWorkspaceDevice}
      currentWorkspaceLabel={currentWorkspaceLabel}
      workspaceOptions={workspaceOptions}
      workspaceOptionsLoading={workspaceOptionsLoading}
      workspaceOptionsError={workspaceOptionsError}
      modelOptions={modelOptions}
      modelOptionsLoading={modelOptionsLoading}
      modelOptionsError={modelOptionsError}
      channelSlotOptions={channelSlotOptions}
      channelSlotOptionsLoading={channelSlotOptionsLoading}
      channelSlotOptionsError={channelSlotOptionsError}
      wakeSlotOptions={wakeSlotOptions}
      wakeSlotOptionsLoading={wakeSlotOptionsLoading}
      wakeSlotOptionsError={wakeSlotOptionsError}
      onClose={dismissSettingsTab}
      onSubmit={() => void submitModal()}
      onMigrateWorkspace={() => void migrateWorkspace()}
      onRefreshWorkspaces={loadWorkspaceOptions}
      onTitleChange={setEditTitle}
      onDutyChange={setEditDuty}
      onAvatarChange={setEditAvatar}
      onAvatarClear={() => setEditAvatar('')}
      onAvatarPickError={(message) => toast.error('头像处理失败: ' + message)}
      onModelProviderIdChange={setEditModelProviderId}
      onSubtaskModelProviderIdsChange={setEditSubtaskModelProviderIds}
      onFastModeChange={setEditFastMode}
      onChannelSlotsChange={setEditChannelSlots}
      onWakeSlotsChange={setEditWakeSlots}
      onWorkspaceDeviceChange={setEditWorkspaceDevice}
    />
  )

  return {
    body,
    settingsModal,
    openCreate,
    openDuty,
    openBot,
    openSettings,
    closeSettings,
    refreshBot,
  }
}
