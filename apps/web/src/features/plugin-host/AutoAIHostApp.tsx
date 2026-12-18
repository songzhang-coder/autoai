import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { AutoaiDockMark } from '@/shared/AutoaiDockMark'
import { Codicon, DS_ICON_MD, DS_ICON_SM, EmptyState, IconButton, useToast } from '@/shared/ui'
import {
  applyPluginContributionsBody,
  getPluginContributionsSnapshot,
  pluginContributionsHydrated,
  refreshPluginContributions,
  setContributionsBot,
  setContributionsTerminal,
  subscribePluginContributions,
  type PluginViewContribution,
} from '@/features/plugins/contributionHost'
import { chatSessions } from '@/features/chat/session/chatSessions'
import { useChatSession } from '@/features/chat/session/hooks'
import { setCurrentSessionId } from '@/features/workbench/WorkbenchRuntime'
import { applyHostEnvelope } from './hostEnvelope'
import { ModelSettingsDialog } from '@/features/llm-config/ModelSettingsDialog'
import { OnboardingCard } from '@/features/llm-config/OnboardingCard'
import { LOCAL_LOGIN_NOTICE_DISMISS_KEY, LocalLoginNotice } from './LocalLoginNotice'
import { isModelSettingsPath } from '@/features/llm-config/modelSettings'
import { setOpenPluginViewHandler } from './openPluginView'
import { hydrateAuthUser } from '@/shared/auth'
import { redirectToLogin } from '@/shared/loginRedirect'
import {
  clearCurrentAuthUser,
  getCurrentAuthUserOrNull,
  getLocalLoginEnabled,
  setCurrentAuthUser,
  subscribeCurrentAuthUser,
} from '@/shared/authRuntime'
import type { AuthUser } from '@/shared/types'
import type { ContentContext } from './contentFetch'
import { subscribeAllSessionEnv } from './sessionEnvBus'
import {
  closeHostChatSession,
  openHostChatSession,
  releaseIdleHostChatSessions,
} from './hostChatBind'
import {
  DEFAULT_PLUGIN_PANEL_WIDTH,
  EMPTY_LAYOUT,
  HOST_COLUMN_RESIZER_WIDTH,
  MIN_CHAT_COLUMN_WIDTH,
  MIN_PLUGIN_PANEL_WIDTH,
  SIDEBAR_COLLAPSED_WIDTH,
  activateTab,
  catalogFromViews,
  clampLayoutColumns,
  closeTab,
  findTabType,
  loadLayout,
  openOrFocusTab,
  pruneUnavailableTypes,
  mainChatSessionId,
  adoptBotShelf,
  bindMainChatSession,
  dropBotShelf,
  syncActiveShelf,
  tabsForMount,
  unbindMainChatSession,
  saveLayout,
  setPluginPanelWidth,
  togglePluginPanel,
  pluginCollapsedChrome,
  viewTypeId,
  type HostTabLayout,
  type HostTabType,
} from './hostContentTabs'
import { isNativeHost, postNative } from './native'
import {
  fetchSessionOverrideEnv,
  mergeFetchedSessionEnv,
  patchSessionEnv,
} from './sessionEnv'
import {
  readWorkSessionIdFromHash,
  syncWorkSessionHash,
} from './workSessionUrl'
import { HostSidebarDrawers } from './widgets/HostSidebarDrawers'
import type { HostBotEditHandle, HostBotSettingsOpen } from './widgets/HostBotList'
import { BOT_SETTINGS_TAB_TYPE_ID, HostBotAvatar } from './widgets/HostBotSettingsModal'
import {
  botAvatarOf,
  botDutyOf,
  botIdForSession,
  botIdOf,
  botListTitle,
  botPaused,
  botSessionIdOf,
  botTasksOf,
  fetchBot,
  formatBotWakeParts,
  updateBot,
  type BotListItem,
} from './botListApi'
import { HostComposer, type HostChatState } from './widgets/HostChat'
import { HostContextPanel, HostContextRingButton } from './widgets/HostContextUsage'
import { HostWakePanel, HostWakeRingButton } from './widgets/HostWakeUsage'
import { HostLongTasksButton, HostLongTasksPanel } from './widgets/HostLongTasks'
import { HostBotEventDetailButton } from './widgets/HostBotEventDetail'
import {
  HostSessionDetailPanel,
  SESSION_DETAIL_TAB_TYPE,
  SESSION_DETAIL_TAB_TYPE_ID,
  isSessionDetailTabType,
  sessionDetailTabType,
  sessionDetailTypeId,
  sessionIdFromDetailType,
} from './widgets/HostSessionDetailTab'
import {
  HostSessionChangesPanel,
  SESSION_CHANGES_TAB_TYPE,
  isSessionChangesTabType,
  sessionChangesTabType,
  sessionIdFromChangesType,
} from './widgets/HostSessionChangesTab'
import {
  getVoiceCallSnapshot,
  startVoiceCallFor,
} from './bot-timeline/voiceCallController'
import {
  HostVoiceCallButton,
  HostVoiceCallPanel,
  VOICE_CALL_TAB_TYPE,
  VOICE_CALL_TAB_TYPE_ID,
  isVoiceCallTabType,
  sessionIdFromVoiceCallType,
  voiceCallTabType,
  voiceCallTypeId,
} from './widgets/HostVoiceCall'
import {
  COMPOSER_META_TAB_TYPES,
  CONTEXT_USAGE_TAB_TYPE,
  CONTEXT_USAGE_TAB_TYPE_ID,
  LONG_TASKS_TAB_TYPE,
  LONG_TASKS_TAB_TYPE_ID,
  isComposerMetaTabType,
} from './widgets/HostMetaTabs'
import { useWorkspaceGate } from './useWorkspaceGate'
import {
  registerWorkspaceHostBridge,
  requestPluginSettingsFocus,
} from './workspaceHostBridge'
import { HostChatWorkspace } from './widgets/HostChatWorkspace'
import { HostContentTabBar } from './widgets/HostContentTabBar'
import { HostColumnResizer } from './widgets/HostColumnResizer'
import { HostLoginPage } from './widgets/HostLoginPage'
import { PluginEmbedHost } from './widgets/PluginEmbedHost'
import {
  sendPermissionResponse,
  type HostPermissionRequest,
} from './hostPermission'
import { HostPermissionDialog } from './HostPermissionDialog'
import { HostFormSlot } from './widgets/HostFormSlot'
import { DesktopWindowControls } from '@/features/desktop-chrome/DesktopWindowControls'
import {
  HELP_TAB_TYPE,
  HELP_TAB_TYPE_ID,
  HostHelpPanel,
} from '@/features/help/HostHelpPanel'
import { consumePluginSettingsFocus } from './workspaceHostBridge'

const BUILTIN_PLUGIN_TAB_TYPES = [
  HELP_TAB_TYPE,
  SESSION_DETAIL_TAB_TYPE,
  SESSION_CHANGES_TAB_TYPE,
  VOICE_CALL_TAB_TYPE,
  ...COMPOSER_META_TAB_TYPES,
]

/** 助手设置从该助手的头像进入。托盘「设置」打开当前会话所属的那一个。 */

declare global {
  interface Window {
    autoaiNeedLogin?: (opened: boolean) => void
    autoaiReady?: (user: string) => void
    autoaiLoggedOut?: () => void
    autoaiOffline?: (message: string) => void
    autoaiChatState?: (next: HostChatState) => void
    /** 带 sessionId：该会话回合失败收口；不带：登录 / 连线提示。 */
    autoaiChatError?: (msg: string, sessionId?: string) => void
    autoaiChatEnvelope?: (data: unknown) => void
    /** 会话连接断开：各会话等下一次附着快照。 */
    autoaiChatDetached?: () => void
    autoaiRefreshHost?: () => void
    /** 原生托盘「设置」：打开当前会话所属助手的设置。 */
    autoaiOpenPluginManager?: () => void
    autoaiOpenCreateBot?: () => void
    autoaiPermissionRequest?: (req: HostPermissionRequest) => void
    autoaiAuthSettled?: () => void
    /** 桌面 channel.ready / HTTP 刷新：写入 views 等贡献。 */
    autoaiApplyContributions?: (body: Record<string, unknown>) => void
    autoaiSessionMetaAttach?: (payload: {
      sessionId: string
      env: Record<string, string>
    }) => void
    autoaiSessionTitle?: (sessionId: string, title: string) => void
  }
}

type SessionBucket = {
  draft: string
  env: Record<string, string>
}

function emptyBucket(): SessionBucket {
  return { draft: '', env: {} }
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

/** 取声明了某宿主入口的唯一视图；没有或多于一个时报错。 */
function hostEntryView(
  views: PluginViewContribution[],
  entry: NonNullable<PluginViewContribution['hostEntry']>,
): PluginViewContribution {
  const rows = views.filter((row) => row.hostEntry === entry)
  if (!rows.length) throw new Error(`没有已安装插件声明宿主入口 hostEntry=${entry}`)
  if (rows.length > 1) {
    throw new Error(`多个插件声明了宿主入口 hostEntry=${entry}：` + rows.map((row) => row.plugin + ':' + row.id).join('、'))
  }
  return rows[0]
}

function authIdentity(user: AuthUser): { id: string; name: string } {
  const id = String(user.id || user.user || user.name || '').trim()
  const name = String(user.name || user.user || user.id || '').trim()
  return { id, name: name || id }
}

/** 当前可用的工作环境：会话绑定或本机偏好，跳过历史占位 docker。 */
function selectedWorkspaceId(...ids: Array<string | undefined>): string {
  for (const raw of ids) {
    const id = String(raw || '').trim()
    if (id && id.toLowerCase() !== 'docker') return id
  }
  return ''
}

function dutyBrief(item: BotListItem): string {
  if (item.migrating) return '迁移中'
  if (botPaused(item)) return '已暂停'
  return botDutyOf(item)
    .split(/\r?\n/)
    .map((row) => row.trim())
    .find(Boolean) || ''
}

/**
 * 主页：每一行就是按钮。点助手打开它，最后一行新建。
 * 还没有工作环境时，点某个助手进入它自己的远控设置。
 */
function HostHome({
  title,
  bots = [],
  onOpen,
  onCreate,
  onOpenSettings,
  onOpenModelSettings,
  onboardingDismissed,
  onDismissOnboarding,
}: {
  title: string
  bots?: BotListItem[]
  onOpen?: (sessionId: string) => void
  onCreate?: () => void
  onOpenSettings?: (botId: string) => void
  onOpenModelSettings?: () => void
  onboardingDismissed?: boolean
  onDismissOnboarding?: () => void
}) {
  return (
    <div className="host-home">
      <h1 className="host-home-title">{title}</h1>
      {bots.length === 0 && onOpenModelSettings && !onboardingDismissed ? (
        <OnboardingCard
          onOpenModelSettings={onOpenModelSettings}
          onCreateAssistant={() => onCreate?.()}
          onDismiss={() => onDismissOnboarding?.()}
        />
      ) : null}
      <ul className="host-home-list">
        {bots.map((item) => {
          const sid = botSessionIdOf(item)
          const id = botIdOf(item)
          const name = botListTitle(item)
          const detail = dutyBrief(item)
          return (
            <li key={id || name}>
              <button
                type="button"
                className="host-home-row"
                disabled={onOpenSettings ? !id || !!item.migrating : !sid || !!item.migrating}
                onClick={() => {
                  if (onOpenSettings) {
                    if (id) onOpenSettings(id)
                    return
                  }
                  if (sid) onOpen?.(sid)
                }}
              >
                <HostBotAvatar title={name} avatarUrl={botAvatarOf(item)} />
                <span className="host-home-row-copy">
                  <span className="host-home-row-title">{name}</span>
                  {detail ? <span className="host-home-row-duty">{detail}</span> : null}
                </span>
              </button>
            </li>
          )
        })}
        {onCreate ? (
          <li>
            <button type="button" className="host-home-row is-create" onClick={onCreate}>
              <span className="host-bot-rail-add-face" aria-hidden>
                <Codicon name="add" size={18} />
              </span>
              <span className="host-home-row-title">新建助手</span>
            </button>
          </li>
        ) : null}
        {onOpenModelSettings ? (
          <li>
            <button
              type="button"
              className="host-home-row is-model-settings"
              onClick={onOpenModelSettings}
              aria-label="打开模型设置"
            >
              <span className="host-bot-rail-add-face" aria-hidden>
                <Codicon name="settings-gear" size={18} />
              </span>
              <span className="host-home-row-title">模型设置</span>
              <span className="host-home-row-duty">配置默认模型与连通性测试</span>
            </button>
          </li>
        ) : null}
      </ul>
    </div>
  )
}

/** autoai 固定三区宿主：左栏抽屉、中间聊天列（绑 mainSessionId）、右侧插件页签。 */
export function AutoAIHostApp() {
  const toast = useToast()
  const contrib = useSyncExternalStore(
    subscribePluginContributions,
    getPluginContributionsSnapshot,
  )
  const [chat, setChat] = useState<HostChatState>(() =>
    isNativeHost()
      ? { loggedIn: false }
      : { loggedIn: false, restoring: true, hasToken: true },
  )
  const [layout, setLayout] = useState<HostTabLayout>(EMPTY_LAYOUT)
  const [buckets, setBuckets] = useState<Record<string, SessionBucket>>({})
  const [perm, setPerm] = useState<HostPermissionRequest | null>(null)
  /** 按会话挂起的权限请求；切走不 deny，切回再呈现。 */
  const pendingPermBySessionRef = useRef<Record<string, HostPermissionRequest>>({})
  const mainSidRef = useRef('')
  const botEditRef = useRef<HostBotEditHandle | null>(null)
  const [botsLoading, setBotsLoading] = useState(true)
  const [modelSettingsOpen, setModelSettingsOpen] = useState(() => isModelSettingsPath(window.location.pathname))
  const closeModelSettings = useCallback(() => {
    setModelSettingsOpen(false)
    if (isModelSettingsPath(window.location.pathname)) window.history.replaceState(null, '', '/')
  }, [])
  const [onboardingDismissed, setOnboardingDismissed] = useState(() => {
    try {
      return window.localStorage.getItem('autobot.onboarding.dismissed') === '1'
    } catch {
      return false
    }
  })
  const dismissOnboarding = useCallback(() => {
    setOnboardingDismissed(true)
    try {
      window.localStorage.setItem('autobot.onboarding.dismissed', '1')
    } catch {
      /* 本地存储不可用时只关闭本次引导 */
    }
  }, [])
  const [localLoginNoticeDismissed, setLocalLoginNoticeDismissed] = useState(() => {
    try {
      return window.localStorage.getItem(LOCAL_LOGIN_NOTICE_DISMISS_KEY) === '1'
    } catch {
      return false
    }
  })
  const dismissLocalLoginNotice = useCallback(() => {
    setLocalLoginNoticeDismissed(true)
    try {
      window.localStorage.setItem(LOCAL_LOGIN_NOTICE_DISMISS_KEY, '1')
    } catch {
      /* 本地存储不可用时只关闭本次提示 */
    }
  }, [])
  const [assistantSessionIds, setAssistantSessionIds] = useState<string[]>([])
  const [bots, setBots] = useState<BotListItem[]>([])
  const [migratingBotId, setMigratingBotId] = useState('')
  const inputRef = useRef<HTMLTextAreaElement | null>(null)
  const chatRef = useRef(chat)
  chatRef.current = chat
  const layoutRef = useRef(layout)
  layoutRef.current = layout
  const botsRef = useRef(bots)
  botsRef.current = bots
  /** 会话 env 已从 meta / HTTP 落到 Host；未就绪前不挂载依赖 env 的插件页。 */
  const [envReadyBySession, setEnvReadyBySession] = useState<Record<string, boolean>>({})
  const envFetchInflightRef = useRef(new Set<string>())
  const [authChecked, setAuthChecked] = useState(false)
  const [pluginMaximized, setPluginMaximized] = useState(false)
  /** 收起缩略窗后回到小电脑图标；页签仍保留，再点图标即展开。 */
  const [pluginCollapsedToIcon, setPluginCollapsedToIcon] = useState(false)
  const [wakeOpen, setWakeOpen] = useState(false)
  const [cancellingWake, setCancellingWake] = useState(false)
  const [deletingCronId, setDeletingCronId] = useState<string | null>(null)
  const shellRef = useRef<HTMLDivElement | null>(null)
  const viewRowRef = useRef<HTMLDivElement | null>(null)
  /** 收起态缩略：源宽高（真实面板尺寸）与等比例 scale，写入 CSS 变量。 */
  const [thumbScaleVars, setThumbScaleVars] = useState<Record<string, string>>({
    '--thumb-src-w': `${DEFAULT_PLUGIN_PANEL_WIDTH}px`,
    '--thumb-src-h': '600px',
    '--thumb-scale': '0.25',
  })
  const authUser = useSyncExternalStore(
    subscribeCurrentAuthUser,
    getCurrentAuthUserOrNull,
  )
  const localLoginEnabled = useSyncExternalStore(
    subscribeCurrentAuthUser,
    getLocalLoginEnabled,
  )
  const loggedIn = !!authUser

  useEffect(() => {
    window.autoaiAuthSettled = () => setAuthChecked(true)
    window.autoaiApplyContributions = (body) => {
      applyPluginContributionsBody(body)
    }
    return () => {
      window.autoaiAuthSettled = undefined
      window.autoaiApplyContributions = undefined
    }
  }, [])

  useEffect(() => {
    if (!loggedIn) return
    void refreshPluginContributions(true)
  }, [loggedIn])

  useEffect(() => {
    if (!authUser) return
    const ident = authIdentity(authUser)
    setChat((prev) => {
      if (
        prev.loggedIn &&
        prev.user === ident.id &&
        prev.userName === ident.name
      ) {
        return prev
      }
      return {
        ...prev,
        loggedIn: true,
        restoring: false,
        hasToken: true,
        authMessage: '',
        user: ident.id,
        userName: ident.name,
      }
    })
  }, [authUser])

  useEffect(() => {
    if (!authChecked || authUser) return
    if (isNativeHost()) return
    redirectToLogin()
  }, [authChecked, authUser])

  const views = useMemo(
    () => [...contrib.views].sort((a, b) => (a.order || 0) - (b.order || 0)),
    [contrib.views],
  )
  const catalog = useMemo(
    () => catalogFromViews(views.filter((row) => row.hostEntry !== 'settings')),
    [views],
  )
  const catalogRef = useRef(catalog)
  catalogRef.current = catalog
  // catalog 已是纯插件类型；页签栏图标查找另含宿主内置页签。
  const pluginTabTypes = useMemo(() => [...catalog, ...BUILTIN_PLUGIN_TAB_TYPES], [catalog])
  const viewsRef = useRef(views)
  viewsRef.current = views
  // 中间聊天列会话：只读 layout.mainSessionId
  const mainSid = useMemo(() => mainChatSessionId(layout), [layout])
  const currentSessionId = mainSid
  mainSidRef.current = mainSid
  const mainView = useChatSession(mainSid)
  // 插件装在各终端的工作空间里：贡献（页签、会话字段、设置）跟随主会话绑定的终端。
  const mainTerminal = String((mainSid && buckets[mainSid]?.env?.WS_WORKSPACE_DEVICE) || '').trim()
  const { ownedWorkspaceIds, hasUsableWorkspace } = useWorkspaceGate()

  const sessionDevice = selectedWorkspaceId(mainTerminal)
  const workspaceId = mainSid ? sessionDevice : ''
  const workspaceReady = !!mainSid && !!workspaceId && ownedWorkspaceIds.includes(workspaceId)
  useEffect(() => {
    if (!loggedIn) return
    const id = String(layout.activeBotId || '').trim()
    if (id) setContributionsBot(id)
    if (workspaceId) setContributionsTerminal(workspaceId)
  }, [loggedIn, workspaceId, layout.activeBotId])
  // 插件页签按当前助手分架；页签条只展示该 bot 的架子。
  const pluginTabs = layout.tabs
  const pluginPanelOpen = layout.pluginPanelOpen
  /** 收起且无页签，或用户从缩略窗关闭后：右上角小电脑图标。 */
  const showPluginIcon =
    !pluginPanelOpen && pluginCollapsedChrome(pluginTabs.length, pluginCollapsedToIcon) === 'icon'
  /** 当前激活的插件页签 key（展开与收起缩略窗共用）。 */
  const focusedPluginTabKey = String(layout.activePluginKey || '').trim()
  useEffect(() => {
    if (pluginPanelOpen) setPluginCollapsedToIcon(false)
  }, [pluginPanelOpen])
  // 收起态：源视口固定 16:9（与缩略窗同比例），页签有完整渲染区域，再等比例 scale。
  useEffect(() => {
    if (pluginPanelOpen) return
    const THUMB_W = 320
    const srcW = Math.max(MIN_PLUGIN_PANEL_WIDTH, layout.pluginPanelWidth || DEFAULT_PLUGIN_PANEL_WIDTH)
    const srcH = Math.round((srcW * 9) / 16)
    const scale = THUMB_W / srcW
    setThumbScaleVars({
      '--thumb-src-w': `${srcW}px`,
      '--thumb-src-h': `${srcH}px`,
      '--thumb-scale': String(scale),
    })
  }, [pluginPanelOpen, layout.pluginPanelWidth])
  /** 本次页面生命周期里显示过的插件页签；显示过才挂载 iframe，之后跨 bot 常驻以保留页内状态。 */
  const [visitedPluginTabKeys, setVisitedPluginTabKeys] = useState<ReadonlySet<string>>(
    () => new Set(),
  )
  useEffect(() => {
    if (!focusedPluginTabKey) return
    setVisitedPluginTabKeys((prev) =>
      prev.has(focusedPluginTabKey) ? prev : new Set(prev).add(focusedPluginTabKey),
    )
  }, [focusedPluginTabKey])
  /** 需要挂载的插件页签：当前架子 + 其它架子里已访问过的（切回不重挂）。 */
  const mountedPluginTabs = useMemo(
    () =>
      tabsForMount(layout, visitedPluginTabKeys).filter(
        (tab) => tab.key === focusedPluginTabKey || visitedPluginTabKeys.has(tab.key),
      ),
    [layout, focusedPluginTabKey, visitedPluginTabKeys],
  )
  /** 当前助手架子里的页签 key；不在其中的已挂载页签属于其它助手，渲染入参冻结在离开时的状态。 */
  const shelfTabKeys = useMemo(
    () => new Set(layout.tabs.map((tab) => tab.key)),
    [layout.tabs],
  )
  /** 各插件页签最近一次随所属助手渲染的 view / ctx；切到其它助手后沿用，切回时 iframe 原样续用。 */
  const pluginPaneSnapRef = useRef(
    new Map<
      string,
      { view: PluginViewContribution; ctx: ContentContext; chatSid: string; deviceReady: boolean }
    >(),
  )

  const persistLayout = useCallback((next: HostTabLayout) => {
    const snap = chatRef.current
    const user = String(snap.user || '').trim()
    if (user) saveLayout(user, next)
  }, [])

  const commitLayout = useCallback(
    (next: HostTabLayout) => {
      const synced = syncActiveShelf(next)
      setLayout(synced)
      persistLayout(synced)
    },
    [persistLayout],
  )

  const bindMainWithBot = useCallback((layoutIn: HostTabLayout, sessionId: string) => {
    const sid = String(sessionId || '').trim()
    const botId = botIdForSession(botsRef.current, sid)
    return bindMainChatSession(layoutIn, sid, botId || undefined)
  }, [])

  useEffect(() => {
    window.autoaiPermissionRequest = (req) => {
      const next: HostPermissionRequest = {
        requestId: String(req.requestId || '').trim(),
        sessionId: String(req.sessionId || '').trim(),
        toolName: String(req.toolName || req.title || '').trim(),
        title: String(req.title || '').trim() || undefined,
        description: String(req.description || ''),
        input: req.input,
        acpRequestId: req.acpRequestId,
      }
      if (!next.requestId) return
      const sid = next.sessionId
      if (sid) {
        pendingPermBySessionRef.current[sid] = next
      }
      // 仅当前主会话弹窗；后台会话先入队，切回时由 mainSid effect 呈现。
      const focused = mainSidRef.current.trim()
      if (sid && focused && sid !== focused) {
        return
      }
      postNative({ type: 'permissionBlocking', blocking: true })
      setPerm(next)
    }
    return () => {
      window.autoaiPermissionRequest = undefined
    }
  }, [toast])

  const patchBucket = useCallback((sid: string, patch: Partial<SessionBucket>) => {
    const id = String(sid || '').trim()
    if (!id) return
    setBuckets((prev) => {
      const cur = prev[id] || emptyBucket()
      return { ...prev, [id]: { ...cur, ...patch } }
    })
  }, [])

  useEffect(() => {
    document.getElementById('host-boot-login')?.remove()
    window.autoaiNeedLogin = (opened) => {
      clearCurrentAuthUser()
      window.autoaiAuthSettled?.()
      if (!isNativeHost()) {
        redirectToLogin()
        return
      }
      setChat((prev) => ({
        ...prev,
        browserLogin: !!opened,
        loggedIn: false,
        restoring: false,
        hasToken: false,
      }))
    }
    window.autoaiOffline = (message) => {
      window.autoaiAuthSettled?.()
      setChat((prev) => ({
        ...prev,
        loggedIn: false,
        restoring: false,
        authMessage: String(message || '').trim(),
      }))
    }
    window.autoaiLoggedOut = () => {
      clearCurrentAuthUser()
      window.autoaiAuthSettled?.()
      setChat((prev) => ({
        ...prev,
        loggedIn: false,
        restoring: false,
        hasToken: false,
        user: '',
        userName: '',
      }))
    }
    // 桌面：Rust on_ready 已确认身份，立刻写入并结束「进入工作台」；再异步拉 /api/auth/me 补全显示名。
    window.autoaiReady = (user) => {
      const uid = String(user || '').trim()
      if (isNativeHost() && uid) {
        setCurrentAuthUser({ id: uid, user: uid, name: uid })
        window.autoaiAuthSettled?.()
        setChat((prev) => ({
          ...prev,
          loggedIn: true,
          restoring: false,
          browserLogin: false,
          hasToken: true,
          authMessage: '',
          user: uid,
          userName: uid,
        }))
        void hydrateAuthUser().then((me) => {
          if (!me) return
          const ident = authIdentity(me)
          setChat((prev) => ({
            ...prev,
            user: ident.id,
            userName: ident.name || prev.userName,
          }))
        })
        return
      }
      void hydrateAuthUser()
        .then((me) => {
          window.autoaiAuthSettled?.()
          if (!me) {
            redirectToLogin()
            return
          }
          const ident = authIdentity(me)
          setChat((prev) => ({
            ...prev,
            loggedIn: true,
            restoring: false,
            browserLogin: false,
            hasToken: true,
            authMessage: '',
            user: ident.id,
            userName: ident.name || prev.userName,
          }))
        })
        .catch(() => {
          window.autoaiAuthSettled?.()
          redirectToLogin()
        })
    }
    window.autoaiChatState = (incoming) => {
      const incomingSid = String(incoming?.sessionId || '').trim()
      setChat((prev) => {
        const next = { ...prev, ...(incoming || {}) }
        if (incoming && Object.prototype.hasOwnProperty.call(incoming, 'loggedIn') && !incoming.loggedIn) {
          clearCurrentAuthUser()
        }
        next.loggedIn = !!getCurrentAuthUserOrNull()
        const incomingAuth = String(incoming?.authMessage || '').trim()
        if (!incomingAuth && !next.loggedIn && prev.authMessage) {
          next.authMessage = prev.authMessage
        }
        next.bindTabKey = undefined
        return next
      })
      if (incomingSid) {
        // 主会话 sid：落到 mainSessionId，并按所属助手换架。
        setLayout((prev) => {
          const next = syncActiveShelf(bindMainWithBot(prev, incomingSid))
          if (next === prev) return prev
          persistLayout(next)
          return next
        })
      }
    }
    window.autoaiChatError = (msg, sessionId) => {
      const text = String(msg || '出错了')
      const sid = String(sessionId || '').trim()
      if (sid) {
        chatSessions.get(sid)?.fail(text)
        return
      }
      setChat((prev) =>
        getCurrentAuthUserOrNull() ? prev : { ...prev, authMessage: text },
      )
    }
    window.autoaiChatEnvelope = (data) => {
      applyHostEnvelope(data)
    }
    window.autoaiChatDetached = () => {
      chatSessions.detachAll()
    }
    window.autoaiRefreshHost = () => {
      void refreshPluginContributions(true)
    }
    postNative({ type: 'chatReady' })
    return () => {
      window.autoaiNeedLogin = undefined
      window.autoaiReady = undefined
      window.autoaiLoggedOut = undefined
      window.autoaiOffline = undefined
      window.autoaiChatState = undefined
      window.autoaiChatError = undefined
      window.autoaiChatEnvelope = undefined
      window.autoaiChatDetached = undefined
      window.autoaiRefreshHost = undefined
    }
  }, [bindMainWithBot, persistLayout])

  // layout 按 user 恢复，只在 user 变化时首次恢复。
  // 主会话：URL hash `#s/<id>` 优先，否则用上次落盘的 mainSessionId（刷新留在当前会话）。
  const userRestoredRef = useRef('')
  useEffect(() => {
    if (!loggedIn) return
    const user = String(chat.user || '').trim()
    if (!user) return
    if (user === userRestoredRef.current) return
    userRestoredRef.current = user
    const fromUrl = readWorkSessionIdFromHash()
    const saved = loadLayout(user)
    const mainSessionId = fromUrl || String(saved?.mainSessionId || '').trim()
    if (saved) {
      setLayout({ ...saved, mainSessionId })
    } else {
      const next = { ...EMPTY_LAYOUT, mainSessionId }
      setLayout(next)
      persistLayout(next)
    }
    syncWorkSessionHash(mainSessionId)
  }, [loggedIn, chat.user, persistLayout])

  // 主会话变化时同步 URL；hash 变更（前进/后退）时切回对应会话或草稿。
  useEffect(() => {
    syncWorkSessionHash(mainSid)
  }, [mainSid])

  useEffect(() => {
    const onHash = () => {
      const fromUrl = readWorkSessionIdFromHash()
      const cur = mainChatSessionId(layoutRef.current)
      if (fromUrl === cur) return
      if (!fromUrl) {
        commitLayout(unbindMainChatSession(layoutRef.current))
        setCurrentSessionId('')
        return
      }
      commitLayout(bindMainWithBot(layoutRef.current, fromUrl))
      setCurrentSessionId(fromUrl)
      postNative({ type: 'switchSession', sessionId: fromUrl })
    }
    window.addEventListener('hashchange', onHash)
    return () => window.removeEventListener('hashchange', onHash)
  }, [bindMainWithBot, commitLayout])

  useEffect(() => {
    if (!pluginContributionsHydrated()) return
    const available = new Set(
      views.filter((row) => row.hostEntry !== 'settings').map((row) => row.plugin + ':' + row.id),
    )
    available.add(HELP_TAB_TYPE_ID)
    available.add(SESSION_DETAIL_TAB_TYPE_ID)
    available.add(SESSION_CHANGES_TAB_TYPE.id)
    available.add(VOICE_CALL_TAB_TYPE_ID)
    for (const row of COMPOSER_META_TAB_TYPES) available.add(row.id)
    setLayout((prev) => {
      const collect = (tabs: typeof prev.tabs) => {
        for (const tab of tabs) {
          if (
            isSessionDetailTabType(tab.typeId) ||
            isSessionChangesTabType(tab.typeId) ||
            isVoiceCallTabType(tab.typeId) ||
            isComposerMetaTabType(tab.typeId)
          ) {
            available.add(tab.typeId)
          }
        }
      }
      collect(prev.tabs)
      for (const shelf of Object.values(prev.tabsByBot || {})) {
        collect(shelf.tabs || [])
      }
      const next = syncActiveShelf(pruneUnavailableTypes(prev, available))
      if (next === prev) return prev
      persistLayout(next)
      return next
    })
  }, [views, persistLayout])

  // 主会话：有 sid 就 listen（工作区未就绪也订，否则状态/IM 收不到 WS）。
  useEffect(() => {
    if (mainSid) openHostChatSession(mainSid)
    setCurrentSessionId(mainSid)
    releaseIdleHostChatSessions(mainSid)
    setWakeOpen(false)
    // 切回主会话：呈现该会话挂起的权限；其它会话的弹窗先收起不 deny。
    const queued = mainSid ? pendingPermBySessionRef.current[mainSid] : undefined
    if (queued) {
      postNative({ type: 'permissionBlocking', blocking: true })
      setPerm(queued)
      return
    }
    setPerm((prev) => {
      if (!prev) return null
      const prevSid = String(prev.sessionId || '').trim()
      if (!prevSid || prevSid === mainSid) return prev
      return null
    })
  }, [mainSid])

  useEffect(
    () => chatSessions.subscribeRunning(() => releaseIdleHostChatSessions(mainSidRef.current)),
    [],
  )

  // 撤回的消息回到该会话输入框：放在已有草稿前面，并把焦点交给输入框。
  useEffect(
    () =>
      chatSessions.subscribeRecalled((sid, text) => {
        setBuckets((prev) => {
          const cur = prev[sid] || emptyBucket()
          const draft = cur.draft.trim() ? text + '\n' + cur.draft : text
          return { ...prev, [sid]: { ...cur, draft } }
        })
        if (sid === mainSidRef.current) inputRef.current?.focus()
      }),
    [],
  )

  useEffect(() => {
    window.autoaiSessionMetaAttach = ({ sessionId, env }) => {
      const sid = String(sessionId || '').trim()
      if (!sid) return
      setBuckets((prevBuckets) => {
        const cur = prevBuckets[sid] || emptyBucket()
        return {
          ...prevBuckets,
          [sid]: { ...cur, env: mergeFetchedSessionEnv(cur.env, env) },
        }
      })
      setEnvReadyBySession((prev) => (prev[sid] ? prev : { ...prev, [sid]: true }))
    }
    return () => {
      window.autoaiSessionMetaAttach = undefined
    }
  }, [])

  // 服务端写会话环境（插件动作、turn.started、其它窗口）后广播变更，bucket 跟随。
  useEffect(
    () =>
      subscribeAllSessionEnv((sid, patch) => {
        setBuckets((prev) => {
          const cur = prev[sid]
          if (!cur) return prev
          return { ...prev, [sid]: { ...cur, env: { ...cur.env, ...patch } } }
        })
      }),
    [],
  )

  // 有会话但 env 尚未就绪：HTTP 拉 overrides，避免只等 WS session.snapshot。
  useEffect(() => {
    const sid = String(mainSid || '').trim()
    if (!sid) return
    if (envReadyBySession[sid] || envFetchInflightRef.current.has(sid)) return
    envFetchInflightRef.current.add(sid)
    void fetchSessionOverrideEnv(sid)
      .then((env) => {
        setBuckets((prevBuckets) => {
          const cur = prevBuckets[sid] || emptyBucket()
          return {
            ...prevBuckets,
            [sid]: { ...cur, env: mergeFetchedSessionEnv(cur.env, env) },
          }
        })
        setEnvReadyBySession((prev) => (prev[sid] ? prev : { ...prev, [sid]: true }))
      })
      .catch((error) => {
        toast.error('加载会话环境失败：' + errorText(error))
      })
      .finally(() => {
        envFetchInflightRef.current.delete(sid)
      })
  }, [mainSid, envReadyBySession, toast])

  /** 把一条用户消息投给指定会话（WS prompt 走 native 契约，web/桌面一致）。
   * 运行中为 Codex 式纠正（steer）：服务端注入当前回合；本地 echoPending 立刻出用户气泡。 */
  const dispatchHostPrompt = useCallback(
    (sessionId: string, text: string) => {
      const sid = String(sessionId || '').trim()
      const trimmed = text.trim()
      if (!sid || !trimmed) return
      patchBucket(sid, { draft: '' })
      const session = chatSessions.ensure(sid)
      if (!session.isRunning()) {
        session.beginTurn(trimmed)
      } else {
        session.echoPending(trimmed)
      }
      postNative({ type: 'task', text: trimmed, sessionId: sid })
    },
    [patchBucket],
  )

  const handleSend = useCallback(
    (text: string) => {
      const trimmed = text.trim()
      if (!trimmed) return
      const sid = mainChatSessionId(layoutRef.current)
      if (!sid) {
        toast.error('请先选择或创建助手')
        return
      }
      if (!workspaceReady) {
        toast.error('请先为助手配置可用的工作环境')
        return
      }
      dispatchHostPrompt(sid, trimmed)
    },
    [dispatchHostPrompt, toast, workspaceReady],
  )

  const handleActivate = useCallback(
    (key: string) => {
      const id = String(key || '').trim()
      commitLayout(activateTab(layoutRef.current, id))
    },
    [commitLayout],
  )

  const handleClose = useCallback(
    (key: string) => {
      const id = String(key || '').trim()
      const tab = layoutRef.current.tabs.find((row) => row.key === id)
      if (tab?.typeId === BOT_SETTINGS_TAB_TYPE_ID) {
        botEditRef.current?.closeSettings()
      }
      commitLayout(closeTab(layoutRef.current, id))
    },
    [commitLayout],
  )

  /** 助手设置已改为弹窗；顺带收掉布局里残留的旧页签。 */
  const pruneBotSettingsTab = useCallback(() => {
    const hit = layoutRef.current.tabs.find((row) => row.typeId === BOT_SETTINGS_TAB_TYPE_ID)
    if (!hit) return
    commitLayout(closeTab(layoutRef.current, hit.key))
  }, [commitLayout])

  const openBotSettingsTab = useCallback(
    (_info: HostBotSettingsOpen) => {
      pruneBotSettingsTab()
    },
    [pruneBotSettingsTab],
  )

  const closeBotSettingsTab = pruneBotSettingsTab

  /**
   * 助手删除 / 会话归档：丢掉本地转录 / bucket / 挂起权限 / listen。
   * 所属助手的页签架子一并清掉。若归档的是当前主会话：清空 mainSessionId。
   */
  const handleSessionArchived = useCallback(
    (sessionId: string) => {
      const sid = String(sessionId || '').trim()
      if (!sid) return
      const wasMain = mainChatSessionId(layoutRef.current) === sid
      let next = layoutRef.current
      const archivedBotId =
        botIdForSession(botsRef.current, sid) ||
        (wasMain ? String(next.activeBotId || '').trim() : '')
      if (wasMain) {
        next = { ...next, mainSessionId: '' }
      }
      if (archivedBotId) {
        next = dropBotShelf(next, archivedBotId)
      }
      commitLayout(next)
      closeHostChatSession(sid)
      // 关闭当前活跃会话窗口：清空 sessionId，避免左栏仍高亮已归档项。
      if (wasMain) {
        window.autoaiChatState?.({ sessionId: '' })
      }
      delete pendingPermBySessionRef.current[sid]
      setBuckets((prev) => {
        if (!Object.prototype.hasOwnProperty.call(prev, sid)) return prev
        const { [sid]: _removed, ...rest } = prev
        return rest
      })
      setPerm((prev) => {
        if (!prev) return null
        return String(prev.sessionId || '').trim() === sid ? null : prev
      })
    },
    [commitLayout],
  )

  const handleTogglePluginPanel = useCallback(() => {
    setPluginCollapsedToIcon(false)
    commitLayout(togglePluginPanel(layoutRef.current))
  }, [commitLayout])

  /** 缩略窗关闭：回到右上角小电脑图标，页签保留。 */
  const handleCollapsePluginToIcon = useCallback(() => {
    setPluginMaximized(false)
    setPluginCollapsedToIcon(true)
    if (layoutRef.current.pluginPanelOpen) {
      commitLayout(togglePluginPanel(layoutRef.current))
    }
  }, [commitLayout])

  const handlePluginPanelWidthChange = useCallback(
    (width: number) => {
      commitLayout(setPluginPanelWidth(layoutRef.current, width))
    },
    [commitLayout],
  )

  /** 插件列动态上限：宿主行宽减去会话列最小宽与分隔条。 */
  const getPluginMaxWidth = useCallback((rowWidth: number) => {
    return Math.max(
      MIN_PLUGIN_PANEL_WIDTH,
      Math.floor(rowWidth) - MIN_CHAT_COLUMN_WIDTH - HOST_COLUMN_RESIZER_WIDTH,
    )
  }, [])

  /**
   * 窗口缩放 / 视口变化时夹紧左右列，避免窄窗下聊天列被挤没。
   * 拖拽中（shell 带 is-column-resizing）跳过，以免覆盖指针实时宽度。
   */
  useEffect(() => {
    const shell = shellRef.current
    if (!shell) return

    const applyClamp = () => {
      if (shell.classList.contains('is-column-resizing')) return
      const shellWidth = shell.getBoundingClientRect().width
      const row = viewRowRef.current
      const rowWidth = row ? row.getBoundingClientRect().width : shellWidth
      const current = layoutRef.current
      const occupiedForSidebar =
        current.pluginPanelOpen && !pluginMaximized
          ? MIN_PLUGIN_PANEL_WIDTH + HOST_COLUMN_RESIZER_WIDTH
          : 0
      const next = clampLayoutColumns(
        current,
        shellWidth,
        rowWidth,
        occupiedForSidebar,
      )
      if (next !== current) commitLayout(next)
    }

    const ro = new ResizeObserver(() => applyClamp())
    ro.observe(shell)
    const row = viewRowRef.current
    if (row) ro.observe(row)
    window.visualViewport?.addEventListener('resize', applyClamp)
    window.addEventListener('resize', applyClamp)
    applyClamp()
    return () => {
      ro.disconnect()
      window.visualViewport?.removeEventListener('resize', applyClamp)
      window.removeEventListener('resize', applyClamp)
    }
  }, [
    commitLayout,
    pluginMaximized,
    layout.pluginPanelOpen,
    chat.user,
    botsLoading,
  ])

  const handleAdd = useCallback(
    (typeId: string) => {
      const type = findTabType(catalog, typeId)
      if (!type) return
      commitLayout(openOrFocusTab(layoutRef.current, type).layout)
    },
    [catalog, commitLayout],
  )

  /** 本窗口手势：打开或聚焦 plugin:view 页签（不经 plugin.call）。 */
  const bringPluginViewFront = useCallback(
    (plugin: string, view: string) => {
      const type = findTabType(catalogRef.current, viewTypeId(plugin, view))
      if (!type) return
      commitLayout(openOrFocusTab(layoutRef.current, type).layout)
    },
    [commitLayout],
  )

  useEffect(() => {
    setOpenPluginViewHandler(bringPluginViewFront)
    return () => setOpenPluginViewHandler(null)
  }, [bringPluginViewFront])

  /**
   * 打开当前会话所属助手的设置。focusPlugin 时滚到该插件配置。
   */
  const openPluginManager = useCallback((focusPlugin?: string) => {
    const focus = String(focusPlugin || '').trim() || consumePluginSettingsFocus()
    if (focus) requestPluginSettingsFocus(focus)
    let next = layoutRef.current
    for (const tab of next.tabs) {
      if (tab.typeId === 'plugin:manager' || tab.typeId.endsWith(':manager')) {
        const view = viewsRef.current.find((row) => row.plugin + ':' + row.id === tab.typeId)
        if (view?.hostEntry === 'settings' || tab.typeId === 'plugin:manager') {
          next = closeTab(next, tab.key)
        }
      }
    }
    if (next !== layoutRef.current) commitLayout(next)
    botEditRef.current?.openSettings(focus)
  }, [commitLayout])

  /** 打开宿主内置帮助页签（文档 + 反馈）。 */
  const openHelp = useCallback(() => {
    commitLayout(openOrFocusTab(layoutRef.current, HELP_TAB_TYPE).layout)
  }, [commitLayout])

  /**
   * 打开或聚焦内置插件页签；已是当前活跃页签且面板展开时再点一次则关闭。
   */
  const openOrToggleBuiltinTab = useCallback(
    (type: HostTabType, title?: string) => {
      const cur = layoutRef.current
      const hit = cur.tabs.find((tab) => tab.typeId === type.id)
      if (hit && cur.pluginPanelOpen && cur.activePluginKey === hit.key) {
        commitLayout(closeTab(cur, hit.key))
        return
      }
      const label = String(title || type.title || '').trim() || type.title
      commitLayout(openOrFocusTab(cur, type, label).layout)
    },
    [commitLayout],
  )

  /** 当前活跃插件页签是否为给定 typeId。 */
  const isBuiltinTabActive = useCallback(
    (typeId: string) =>
      layout.pluginPanelOpen &&
      pluginTabs.some(
        (tab) => tab.typeId === typeId && tab.key === layout.activePluginKey,
      ),
    [layout.activePluginKey, layout.pluginPanelOpen, pluginTabs],
  )

  /**
   * 打开或聚焦某会话的「执行」页签（状态 / 点开长任务同一套）。
   * 已是当前活跃执行页签且面板展开时再点一次则关闭。
   */
  const openSessionDetail = useCallback(
    (sessionId: string, title?: string, opts?: { toggle?: boolean }) => {
      const sid = String(sessionId || '').trim()
      if (!sid) return
      const type = sessionDetailTabType(sid, title)
      if (opts?.toggle) {
        openOrToggleBuiltinTab(type, type.title)
        return
      }
      commitLayout(openOrFocusTab(layoutRef.current, type, type.title).layout)
    },
    [commitLayout, openOrToggleBuiltinTab],
  )

  /** 打开或聚焦某会话的「变更」页签（文件变更列表）。 */
  const openSessionChanges = useCallback(
    (sessionId: string, title?: string) => {
      const sid = String(sessionId || '').trim()
      if (!sid) return
      const type = sessionChangesTabType(sid, title)
      commitLayout(openOrFocusTab(layoutRef.current, type, type.title).layout)
    },
    [commitLayout],
  )

  /** 打开通话页签；未接通时自动接通。通话中再点可收起页签。 */
  const openVoiceCall = useCallback(
    (sessionId: string, opts?: { toggle?: boolean }) => {
      const sid = String(sessionId || '').trim()
      if (!sid) return
      const type = voiceCallTabType(sid)
      const snap = getVoiceCallSnapshot(sid)
      const busy = snap.status === 'live' || snap.status === 'connecting'
      if (!busy) void startVoiceCallFor(sid)
      if (opts?.toggle && busy) {
        openOrToggleBuiltinTab(type, type.title)
        return
      }
      commitLayout(openOrFocusTab(layoutRef.current, type, type.title).layout)
    },
    [commitLayout, openOrToggleBuiltinTab],
  )

  useEffect(() => {
    window.autoaiOpenPluginManager = () => {
      void openPluginManager()
    }
    window.autoaiOpenCreateBot = () => {
      botEditRef.current?.openCreate()
    }
    return () => {
      window.autoaiOpenPluginManager = undefined
      window.autoaiOpenCreateBot = undefined
    }
  }, [openPluginManager])

  /** 为指定终端新开远控页签（页签级覆盖设备；当前架子内复用 type+device）。 */
  const openRemoteFromTerminal = useCallback(
    (terminalId: string, displayName: string) => {
      try {
        const device = String(terminalId || '').trim()
        if (!device) throw new Error('工作环境 id 为空')
        const entry = hostEntryView(views, 'remote')
        const type = findTabType(catalogFromViews([entry]), viewTypeId(entry.plugin, entry.id))
        if (!type) throw new Error('远控页签未就绪')
        const label = String(displayName || '').trim() || device
        commitLayout(
          openOrFocusTab(layoutRef.current, type, '远控 · ' + label, {
            workspaceDevice: device,
            workspaceDeviceLabel: label,
          }).layout,
        )
      } catch (err) {
        toast.error('打开远控失败：' + errorText(err))
      }
    },
    [commitLayout, toast, views],
  )

  useEffect(() => {
    return registerWorkspaceHostBridge({
      openRemote: openRemoteFromTerminal,
    })
  }, [openRemoteFromTerminal])

  const onBotsChange = useCallback((state: {
    count: number
    loading: boolean
    sessionIds: string[]
    bots: BotListItem[]
    migratingBotId: string
  }) => {
    setBotsLoading(state.loading)
    setAssistantSessionIds(state.sessionIds)
    setBots(state.bots)
    setMigratingBotId(String(state.migratingBotId || '').trim())
    botsRef.current = state.bots

    // 已删助手清架子；列表就绪后把旧全局页签 / 当前主会话对齐到所属 bot。
    setLayout((prev) => {
      let next = prev
      if (!state.loading) {
        const alive = new Set(
          state.bots.map((row) => botIdOf(row)).filter(Boolean),
        )
        for (const id of Object.keys(next.tabsByBot || {})) {
          if (!alive.has(id)) next = dropBotShelf(next, id)
        }
      }
      const sid = mainChatSessionId(next)
      const botId = botIdForSession(state.bots, sid)
      if (botId) {
        if (!String(next.activeBotId || '').trim()) {
          next = adoptBotShelf(next, botId)
        } else if (String(next.activeBotId || '').trim() !== botId) {
          next = bindMainChatSession(next, sid || String(next.mainSessionId || ''), botId)
        }
      }
      if (next === prev) return prev
      persistLayout(next)
      return next
    })
  }, [persistLayout])

  const onBotUpdated = useCallback((fresh: BotListItem) => {
    const id = botIdOf(fresh)
    if (!id) return
    setBots((prev) => {
      const i = prev.findIndex((row) => botIdOf(row) === id)
      if (i < 0) return prev
      const next = prev.slice()
      next[i] = fresh
      return next
    })
  }, [])

  const onCancelWake = useCallback(
    (bot: BotListItem | null) => {
      if (!bot || cancellingWake) return
      const id = botIdOf(bot)
      if (!id) return
      setCancellingWake(true)
      void updateBot(id, { nextWakeAt: '' })
        .then((fresh) => {
          onBotUpdated(fresh)
          setWakeOpen(false)
        })
        .catch((error) => {
          toast.error('删除唤醒失败：' + (error instanceof Error ? error.message : String(error)))
        })
        .finally(() => setCancellingWake(false))
    },
    [cancellingWake, onBotUpdated, toast],
  )

  const onDeleteWakeCron = useCallback(
    (bot: BotListItem | null, cronId: string) => {
      if (!bot || deletingCronId) return
      const id = botIdOf(bot)
      const target = String(cronId || '').trim()
      if (!id || !target) return
      const nextCron = (bot.wakeCron || []).filter((row) => String(row.id || '').trim() !== target)
      setDeletingCronId(target)
      void updateBot(id, { wakeCron: nextCron })
        .then((fresh) => {
          onBotUpdated(fresh)
        })
        .catch((error) => {
          toast.error('删除周期失败：' + (error instanceof Error ? error.message : String(error)))
        })
        .finally(() => setDeletingCronId(null))
    },
    [deletingCronId, onBotUpdated, toast],
  )

  /** 展开「下次醒来」时拉最新助手，面板读到的是当前块表。 */
  const onToggleWake = useCallback(
    (bot: BotListItem | null) => {
      const opening = !wakeOpen
      setWakeOpen(opening)
      if (!opening || !bot) return
      const id = botIdOf(bot)
      if (!id) return
      void fetchBot(id)
        .then(onBotUpdated)
        .catch(() => undefined)
    },
    [onBotUpdated, wakeOpen],
  )

  const handleActivateBot = useCallback(
    (sessionId: string) => {
      commitLayout(bindMainWithBot(layoutRef.current, sessionId))
    },
    [bindMainWithBot, commitLayout],
  )

  const finishHostPermission = useCallback(
    (behavior: 'allow' | 'deny', updatedInput?: Record<string, unknown>) => {
      const current = perm
      if (!current) return
      setPerm(null)
      const sid = String(current.sessionId || '').trim()
      if (sid) delete pendingPermBySessionRef.current[sid]
      try {
        sendPermissionResponse(current, behavior, updatedInput)
      } catch (err) {
        toast.error('回传权限应答失败：' + errorText(err))
      }
    },
    [perm, toast],
  )

  const hasUser = !!chat.user
  const showWorkspace = hasUser && !botsLoading
  const nativeHost = isNativeHost()

  if (!loggedIn) {
    if (!authChecked || !nativeHost) {
      return (
        <div className="host-login-page" aria-busy="true">
          {nativeHost ? (
            <header className="host-login-head" data-window-drag>
              <DesktopWindowControls />
            </header>
          ) : null}
          <div className="host-login-panel">
            <p className="host-login-hint">正在进入工作台…</p>
          </div>
        </div>
      )
    }
    return <HostLoginPage state={chat} />
  }

  const ctxBase = {
    userId: chat.user,
  }
  const mainBucket = mainSid ? buckets[mainSid] || emptyBucket() : emptyBucket()
  const composerEnv = mainBucket.env
  const openBotDesktop = (botId: string) => {
    botEditRef.current?.openBot(botId, 'desktop')
  }
  const openModelSettings = () => setModelSettingsOpen(true)
  const pickWorkspacePage = (
    <HostHome
      title="先给助手选工作环境"
      bots={bots}
      onOpenSettings={openBotDesktop}
      onCreate={() => botEditRef.current?.openCreate()}
      onOpenModelSettings={openModelSettings}
      onboardingDismissed={onboardingDismissed}
      onDismissOnboarding={dismissOnboarding}
    />
  )
  const pickBotPage = !hasUsableWorkspace ? (
    pickWorkspacePage
  ) : (
    <HostHome
      title="选一个助手"
      bots={bots}
      onOpen={handleActivateBot}
      onCreate={() => botEditRef.current?.openCreate()}
      onOpenModelSettings={openModelSettings}
      onboardingDismissed={onboardingDismissed}
      onDismissOnboarding={dismissOnboarding}
    />
  )

  return (
    <div className="autoai-host-shell" ref={shellRef}>
      <div
        className="autoai-host-left-slot"
        style={{
          width: SIDEBAR_COLLAPSED_WIDTH,
          flex: `0 0 ${SIDEBAR_COLLAPSED_WIDTH}px`,
        }}
      >
      <aside
        className="autoai-host-left host-sidebar-menu is-rail-collapsed"
        style={{ width: SIDEBAR_COLLAPSED_WIDTH }}
      >
        <div className="host-sidebar-head" data-window-drag>
          <div className="host-sidebar-brand-row">
            {nativeHost ? (
              <span className="host-sidebar-rail-mark" aria-hidden>
                <AutoaiDockMark className="host-sidebar-rail-logo" size={36} />
              </span>
            ) : (
              <a className="host-sidebar-rail-mark" href="/" title="工作台">
                <AutoaiDockMark className="host-sidebar-rail-logo" size={36} />
              </a>
            )}
          </div>
        </div>
        <div className="host-sidebar-main">
          <HostSidebarDrawers
            chat={chat}
            ctx={{
              ...ctxBase,
              sessionId: currentSessionId,
              env: {
                ...(buckets[currentSessionId]?.env || {}),
              },
            }}
            onActivateBot={handleActivateBot}
            onBotsChange={onBotsChange}
            botEditRef={botEditRef}
            onSessionArchived={handleSessionArchived}
            onOpenBotSettingsTab={openBotSettingsTab}
            onCloseBotSettingsTab={closeBotSettingsTab}
          />
        </div>
        <div className="host-sidebar-foot">
          <div className="host-sidebar-foot-actions">
            <IconButton
              className="host-sidebar-foot-btn"
              label="模型设置"
              title="模型设置"
              tooltipPlacement="right"
              onClick={openModelSettings}
            >
              <Codicon name="settings-gear" size={DS_ICON_MD} />
            </IconButton>
            <IconButton
              className="host-sidebar-foot-btn"
              label="帮助"
              title="帮助"
              tooltipPlacement="right"
              onClick={openHelp}
            >
              <Codicon name="question" size={DS_ICON_MD} />
            </IconButton>
            <IconButton
              className="host-sidebar-foot-btn"
              label="退出登录"
              title="退出登录"
              tooltipPlacement="right"
              onClick={() => postNative({ type: 'logout' })}
            >
              <Codicon name="sign-out" size={DS_ICON_MD} />
            </IconButton>
          </div>
        </div>
      </aside>
      </div>
      <main className="autoai-host-main">
        <LocalLoginNotice
          enabled={localLoginEnabled && !localLoginNoticeDismissed}
          onDismiss={dismissLocalLoginNotice}
        />
        {!showWorkspace ? (
          <>
            {nativeHost ? (
              <header className="host-chat-head" data-window-drag>
                <DesktopWindowControls />
              </header>
            ) : null}
            <div className="host-main-empty is-home">
              {botsLoading || hasUser ? null : <p>正在初始化会话…</p>}
            </div>
          </>
        ) : (
          <>
            <div className="host-view-row" ref={viewRowRef}>
              {/* 中间聊天列：单一 chat pane + composer，绑 mainSessionId */}
              <section
                className={
                  'host-chat-column'
                }
              >
                {nativeHost ? (
                  <header className="host-chat-head" data-window-drag>
                    {layout.pluginPanelOpen ? null : <DesktopWindowControls />}
                  </header>
                ) : null}
                <div className="host-chat-body">
                  {(() => {
                    const sid = mainSid
                    const bucket = mainBucket
                    const env = composerEnv
                    const composerCtx = { ...ctxBase, sessionId: sid, env }
                    return (
                      <div className="host-view-pane host-view-pane-chat is-active">
                        {!sid ? (
                          <div className="host-main-empty is-home">{pickBotPage}</div>
                        ) : (
                          <div className="host-chat-stack">
                            {!workspaceReady ? (
                              <div className="host-main-empty is-home">{pickWorkspacePage}</div>
                            ) : (
                              <HostChatWorkspace
                                sessionId={sid}
                                assistantSessionIds={assistantSessionIds}
                                bots={bots}
                                onBotUpdated={onBotUpdated}
                                contentCtx={composerCtx}
                              />
                            )}
                          </div>
                        )}
                        {sid && workspaceReady ? (
                            <div className="composer-wrap">
                              {(() => {
                                const ownerBot =
                                  bots.find((row) => {
                                    if (botSessionIdOf(row) === sid) return true
                                    return botTasksOf(row).some((task) => task.sessionId === sid)
                                  }) || null
                                const activeBot = assistantSessionIds.includes(sid)
                                  ? bots.find((row) => botSessionIdOf(row) === sid) || null
                                  : null
                                const ownerTasks = botTasksOf(ownerBot)
                                const wakeParts = formatBotWakeParts(activeBot)
                                const migratingLocked = !!(
                                  migratingBotId &&
                                  bots.some(
                                    (row) =>
                                      botIdOf(row) === migratingBotId &&
                                      (botSessionIdOf(row) === sid ||
                                        botTasksOf(row).some((task) => task.sessionId === sid)),
                                  )
                                )
                                return (
                                  <>
                                    <HostFormSlot
                                      leading={
                                        wakeOpen && activeBot && !migratingLocked ? (
                                          <HostWakePanel
                                            parts={
                                              wakeParts || {
                                                when: '',
                                                text: '',
                                                blocks: [],
                                                cron: [],
                                              }
                                            }
                                            cancelling={cancellingWake}
                                            deletingCronId={deletingCronId}
                                            onCancel={
                                              wakeParts
                                                ? () => onCancelWake(activeBot)
                                                : undefined
                                            }
                                            onDeleteCron={
                                              wakeParts?.cron?.length
                                                ? (cronId) => onDeleteWakeCron(activeBot, cronId)
                                                : undefined
                                            }
                                            onClose={() => setWakeOpen(false)}
                                          />
                                        ) : null
                                      }
                                    />
                                    <div className="host-composer-card">
                                      <div className="composer-meta">
                                        <div className="composer-meta-left">
                                            {assistantSessionIds.includes(sid) &&
                                            !migratingLocked ? (
                                              <HostWakeRingButton
                                                bot={
                                                  bots.find(
                                                    (row) => botSessionIdOf(row) === sid,
                                                  ) || null
                                                }
                                                active={wakeOpen}
                                                onClick={() =>
                                                  onToggleWake(
                                                    bots.find(
                                                      (row) => botSessionIdOf(row) === sid,
                                                    ) || null,
                                                  )
                                                }
                                              />
                                            ) : null}
                                            <HostContextRingButton
                                              sessionId={sid}
                                              usage={mainView.contextUsage}
                                              active={isBuiltinTabActive(CONTEXT_USAGE_TAB_TYPE_ID)}
                                              onClick={() => {
                                                setWakeOpen(false)
                                                openOrToggleBuiltinTab(
                                                  CONTEXT_USAGE_TAB_TYPE,
                                                  CONTEXT_USAGE_TAB_TYPE.title,
                                                )
                                              }}
                                            />
                                            {assistantSessionIds.includes(sid) &&
                                            !migratingLocked ? (
                                              <HostVoiceCallButton
                                                sessionId={sid}
                                                active={isBuiltinTabActive(voiceCallTypeId(sid))}
                                                onClick={() => {
                                                  setWakeOpen(false)
                                                  openVoiceCall(sid, { toggle: true })
                                                }}
                                              />
                                            ) : null}
                                            {ownerBot ? (
                                              <HostLongTasksButton
                                                tasks={ownerTasks}
                                                active={isBuiltinTabActive(LONG_TASKS_TAB_TYPE_ID)}
                                                onClick={() => {
                                                  setWakeOpen(false)
                                                  const id = botIdOf(ownerBot)
                                                  if (id) {
                                                    void botEditRef.current?.refreshBot(id)
                                                  }
                                                  openOrToggleBuiltinTab(
                                                    LONG_TASKS_TAB_TYPE,
                                                    LONG_TASKS_TAB_TYPE.title,
                                                  )
                                                }}
                                              />
                                            ) : null}
                                            <HostBotEventDetailButton
                                              snapshot={{
                                                turn: mainView.turn,
                                                stage: mainView.stage,
                                                notice: mainView.notice,
                                              }}
                                              active={isBuiltinTabActive(sessionDetailTypeId(sid))}
                                              onClick={() => {
                                                setWakeOpen(false)
                                                openSessionDetail(sid, '执行', { toggle: true })
                                              }}
                                            />
                                        </div>
                                      </div>
                                      <HostComposer
                                        sessionId={sid}
                                        draft={bucket.draft}
                                        onDraftChange={(text) => {
                                          patchBucket(sid, { draft: text })
                                        }}
                                        onSend={handleSend}
                                        inputRef={inputRef}
                                        lockedReason={
                                          migratingLocked
                                            ? '工作环境迁移中，完成后可继续对话'
                                            : undefined
                                        }
                                      />
                                    </div>
                                  </>
                                )
                              })()}
                            </div>
                        ) : null}
                      </div>
                    )
                  })()}
                </div>
              </section>

              {/* 右侧插件列：设置 / 页签。 */}
              {layout.pluginPanelOpen && !pluginMaximized ? (
                <HostColumnResizer
                  target="next"
                  minWidth={MIN_PLUGIN_PANEL_WIDTH}
                  maxWidth={2400}
                  defaultWidth={DEFAULT_PLUGIN_PANEL_WIDTH}
                  getMaxWidth={getPluginMaxWidth}
                  onWidthChange={handlePluginPanelWidthChange}
                  ariaLabel="调整插件页签宽度"
                />
              ) : null}

              {/* 右侧插件列：展开为页签栏；收起有页签为缩略窗（可关回图标），无页签或已关闭为右上角电脑图标。 */}
              <section
                className={
                  'host-plugin-column' +
                  (layout.pluginPanelOpen ? '' : ' is-collapsed') +
                  (showPluginIcon ? ' is-icon' : '') +
                  (pluginMaximized ? ' is-maximized' : '')
                }
                style={
                  layout.pluginPanelOpen
                    ? { width: layout.pluginPanelWidth }
                    : showPluginIcon
                      ? undefined
                      : thumbScaleVars
                }
              >
                {layout.pluginPanelOpen ? (
                  <header className="host-plugin-header" data-window-drag>
                    <HostContentTabBar
                      tabs={pluginTabs}
                      activeKey={layout.activePluginKey}
                      types={pluginTabTypes}
                      addTypes={catalog}
                      onActivate={handleActivate}
                      onClose={handleClose}
                      onAdd={handleAdd}
                    />
                    <div className="host-plugin-header-actions">
                      <IconButton
                        className="host-plugin-max-btn"
                        label={pluginMaximized ? '还原插件面板' : '放大插件面板'}
                        title={pluginMaximized ? '还原插件面板' : '放大插件面板'}
                        onClick={() => setPluginMaximized((v) => !v)}
                      >
                        <Codicon
                          name={pluginMaximized ? 'screen-normal' : 'screen-full'}
                          size={DS_ICON_MD}
                        />
                      </IconButton>
                      <IconButton
                        className="host-plugin-collapse-btn"
                        label="收起插件页签"
                        title="收起插件页签"
                        onClick={handleTogglePluginPanel}
                      >
                        <Codicon name="layout-sidebar-right-off" size={DS_ICON_MD} />
                      </IconButton>
                      <IconButton
                        className="host-plugin-close-btn"
                        label="关闭插件页签"
                        title="回到电脑图标"
                        onClick={handleCollapsePluginToIcon}
                      >
                        <Codicon name="close" size={DS_ICON_MD} />
                      </IconButton>
                    </div>
                    <DesktopWindowControls />
                  </header>
                ) : null}
                <div className="host-plugin-body">
                  {!pluginTabs.length ? (
                    <EmptyState variant="panel" className="host-main-empty">
                      点击 + 新增插件页签
                    </EmptyState>
                  ) : null}
                  <div className="host-plugin-thumb-stage" aria-hidden={!layout.pluginPanelOpen}>
                    {mountedPluginTabs.map((tab) => {
                      const chatSid = mainSid
                      const bucket =
                        chatSid ? buckets[chatSid] || emptyBucket() : emptyBucket()
                      const tabDevice = String(tab.workspaceDevice || '').trim()
                      const tabDeviceLabel = String(tab.workspaceDeviceLabel || '').trim()
                      let baseEnv: Record<string, string> = { ...bucket.env }
                      if (tabDevice) {
                        baseEnv = {
                          ...baseEnv,
                          WS_WORKSPACE_DEVICE: tabDevice,
                          ...(tabDeviceLabel
                            ? { WS_WORKSPACE_DEVICE_LABEL: tabDeviceLabel }
                            : {}),
                        }
                      }
                      const ctx: ContentContext = {
                        ...ctxBase,
                        sessionId: chatSid,
                        env: baseEnv,
                      }
                      const focused = tab.key === layout.activePluginKey
                      if (tab.typeId === HELP_TAB_TYPE_ID) {
                        return (
                          <div
                            key={tab.key}
                            className={
                              'host-view-pane host-view-pane-plugin' +
                              (focused ? ' is-active' : '')
                            }
                          >
                            <HostHelpPanel active={focused} />
                          </div>
                        )
                      }
                      if (tab.typeId === LONG_TASKS_TAB_TYPE_ID) {
                        const ownerBot =
                          bots.find((row) => {
                            if (!chatSid) return false
                            if (botSessionIdOf(row) === chatSid) return true
                            return botTasksOf(row).some((task) => task.sessionId === chatSid)
                          }) || null
                        return (
                          <div
                            key={tab.key}
                            className={
                              'host-view-pane host-view-pane-plugin' +
                              (focused ? ' is-active' : '')
                            }
                          >
                            <HostLongTasksPanel
                              tasks={botTasksOf(ownerBot)}
                              onOpenDetail={(task) => {
                                openSessionDetail(task.sessionId, task.title || '长任务')
                              }}
                              onOpenChanges={(task) => {
                                openSessionChanges(task.sessionId, task.title || '长任务')
                              }}
                            />
                          </div>
                        )
                      }
                      if (tab.typeId === CONTEXT_USAGE_TAB_TYPE_ID) {
                        return (
                          <div
                            key={tab.key}
                            className={
                              'host-view-pane host-view-pane-plugin' +
                              (focused ? ' is-active' : '')
                            }
                          >
                            <HostContextPanel
                              sessionId={chatSid || ''}
                              usage={mainView.contextUsage}
                            />
                          </div>
                        )
                      }
                      const voiceCallSid = sessionIdFromVoiceCallType(tab.typeId)
                      if (voiceCallSid) {
                        const callMigrating = bots.some(
                          (row) =>
                            botIdOf(row) === migratingBotId &&
                            (botSessionIdOf(row) === voiceCallSid ||
                              botTasksOf(row).some((task) => task.sessionId === voiceCallSid)),
                        )
                        return (
                          <div
                            key={tab.key}
                            className={
                              'host-view-pane host-view-pane-plugin' +
                              (focused ? ' is-active' : '')
                            }
                          >
                            <HostVoiceCallPanel
                              sessionId={voiceCallSid}
                              migrating={callMigrating}
                            />
                          </div>
                        )
                      }
                      const detailSid = sessionIdFromDetailType(tab.typeId)
                      if (detailSid) {
                        const detailMigrating = bots.some(
                          (row) =>
                            botIdOf(row) === migratingBotId &&
                            (botSessionIdOf(row) === detailSid ||
                              botTasksOf(row).some((task) => task.sessionId === detailSid)),
                        )
                        return (
                          <div
                            key={tab.key}
                            className={
                              'host-view-pane host-view-pane-plugin' +
                              (focused ? ' is-active' : '')
                            }
                          >
                            <HostSessionDetailPanel
                              sessionId={detailSid}
                              migrating={detailMigrating}
                              showComposer={detailSid !== chatSid}
                              title={tab.title}
                            />
                          </div>
                        )
                      }
                      const changesSid = sessionIdFromChangesType(tab.typeId)
                      if (changesSid) {
                        return (
                          <div
                            key={tab.key}
                            className={
                              'host-view-pane host-view-pane-plugin' +
                              (focused ? ' is-active' : '')
                            }
                          >
                            <HostSessionChangesPanel
                              sessionId={changesSid}
                              title={tab.title}
                            />
                          </div>
                        )
                      }
                      // 按 bot 分架：已访问页签跨 bot 常驻。当前助手的页签随会话刷新 ctx；
                      // 其它助手的页签沿用离开时的 view / ctx，iframe 与页内状态原样保留。
                      const snaps = pluginPaneSnapRef.current
                      const liveView = shelfTabKeys.has(tab.key)
                        ? views.find((row) => row.plugin + ':' + row.id === tab.typeId)
                        : undefined
                      if (liveView) {
                        snaps.set(tab.key, {
                          view: liveView,
                          ctx,
                          chatSid,
                          deviceReady: !!selectedWorkspaceId(baseEnv.WS_WORKSPACE_DEVICE),
                        })
                      }
                      const pane = snaps.get(tab.key)
                      if (!pane) return null
                      const { view, deviceReady } = pane
                      return (
                        <div
                          key={tab.key}
                          className={
                            'host-view-pane host-view-pane-plugin' +
                            (focused ? ' is-active' : '') +
                            ''
                          }
                        >
                          {!deviceReady ? pickWorkspacePage : (
                            <PluginEmbedHost
                              tabKey={tab.key}
                              view={view}
                              ctx={pane.ctx}
                              active={focused}
                              callView={view.id}
                              onEnvPatch={async (patch, caller) => {
                                const next: Record<string, string> = {}
                                for (const [key, raw] of Object.entries(patch || {})) {
                                  next[key] = String(raw || '').trim()
                                }
                                if (!Object.keys(next).length) return
                                const paneSid = pane.chatSid
                                if (!paneSid) {
                                  toast.error('当前不在聊天会话，无法写入会话环境')
                                  throw new Error('no session for env.set')
                                }
                                try {
                                  await patchSessionEnv(paneSid, next, caller)
                                } catch (error) {
                                  toast.error(`插件 ${caller} 写会话环境失败：${errorText(error)}`)
                                  throw error
                                }
                                setBuckets((prev) => {
                                  const cur = prev[paneSid] || emptyBucket()
                                  return {
                                    ...prev,
                                    [paneSid]: { ...cur, env: { ...cur.env, ...next } },
                                  }
                                })
                              }}
                            />
                          )}
                        </div>
                      )
                    })}
                  </div>
                  {!layout.pluginPanelOpen ? (
                    <button
                      type="button"
                      className="host-plugin-thumb-hit"
                      aria-label="展开插件页签"
                      title="展开插件页签"
                      onClick={handleTogglePluginPanel}
                    >
                      {showPluginIcon ? (
                        <Codicon name="device-desktop" size={DS_ICON_MD} />
                      ) : null}
                    </button>
                  ) : null}
                  {!layout.pluginPanelOpen && pluginTabs.length > 0 && !showPluginIcon ? (
                    <IconButton
                      className="host-plugin-thumb-close"
                      label="关闭插件缩略窗"
                      title="回到电脑图标"
                      hideTooltip
                      onClick={(event) => {
                        event.preventDefault()
                        event.stopPropagation()
                        handleCollapsePluginToIcon()
                      }}
                    >
                      <Codicon name="close" size={DS_ICON_SM} />
                    </IconButton>
                  ) : null}
                </div>
              </section>
            </div>
          </>
        )}
      </main>
      {perm ? (
        <HostPermissionDialog
          perm={perm}
          onDeny={() => finishHostPermission('deny')}
          onAllow={(updatedInput) => finishHostPermission('allow', updatedInput)}
        />
      ) : null}
      <ModelSettingsDialog open={modelSettingsOpen} onClose={closeModelSettings} />
    </div>
  )
}
