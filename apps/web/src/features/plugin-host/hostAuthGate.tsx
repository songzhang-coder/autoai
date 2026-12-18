import { DesktopWindowControls } from '@/features/desktop-chrome/DesktopWindowControls'
import { HostLoginPage } from './widgets/HostLoginPage'
import type { HostChatState } from './widgets/HostChat'

/** 登录门禁的三种呈现：已登录可进工作台 / 等待鉴权结果 / 显示登录页。 */
export type HostAuthGateKind = 'ready' | 'login' | 'pending'

export function hostAuthGateKind(
  loggedIn: boolean,
  authChecked: boolean,
  nativeHost: boolean,
): HostAuthGateKind {
  if (loggedIn) return 'ready'
  if (!authChecked || !nativeHost) return 'pending'
  return 'login'
}

/** 等待鉴权结果时的占位（原生宿主带窗口拖拽头）。 */
export function HostAuthPending({ nativeHost }: { nativeHost: boolean }) {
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

/** 未登录时的整页呈现；已登录返回 null（由调用方继续渲染工作台）。 */
export function HostAuthGate({
  loggedIn,
  authChecked,
  nativeHost,
  chat,
}: {
  loggedIn: boolean
  authChecked: boolean
  nativeHost: boolean
  chat: HostChatState
}) {
  const kind = hostAuthGateKind(loggedIn, authChecked, nativeHost)
  if (kind === 'ready') return null
  if (kind === 'pending') return <HostAuthPending nativeHost={nativeHost} />
  return <HostLoginPage state={chat} />
}
