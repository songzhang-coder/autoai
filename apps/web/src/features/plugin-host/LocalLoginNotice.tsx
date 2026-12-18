import './local-login-notice.css'

export const LOCAL_LOGIN_NOTICE_TEXT =
  '本机免登模式已开启（WS_LOCAL_LOGIN=1），仅限本机体验，请勿暴露公网或用于生产'

export const LOCAL_LOGIN_NOTICE_DISMISS_KEY = 'autobot.localLoginNotice.dismissed'

type LocalLoginNoticeProps = {
  enabled: boolean
  onDismiss?: () => void
}

/** 工作台顶部黄色安全提示条：本机免登模式开启时提醒用户不要暴露公网或用于生产，可关闭。 */
export function LocalLoginNotice({ enabled, onDismiss }: LocalLoginNoticeProps) {
  if (!enabled) return null
  return (
    <div className="local-login-notice" role="status" aria-label="本机免登提示">
      <span className="local-login-notice-text">{LOCAL_LOGIN_NOTICE_TEXT}</span>
      <button
        type="button"
        className="local-login-notice-close"
        aria-label="关闭本机免登提示"
        onClick={onDismiss}
      >
        关闭
      </button>
    </div>
  )
}
