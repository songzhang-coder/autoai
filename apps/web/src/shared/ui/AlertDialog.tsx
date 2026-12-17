import { useEffect, useState } from 'react'
import { Button } from './Button'
import { Modal } from './Modal'
import { setAlertListener, type AlertOptions, type AlertTone } from './alertBus'

type ActiveAlert = AlertOptions & {
  resolve: () => void
}

const TONE_TITLE: Record<AlertTone, string> = {
  info: '提示',
  error: '出错了',
  success: '完成',
}

/**
 * 挂在应用根：承接 requestAlert，渲染统一提示弹窗。
 */
export function AlertHost() {
  const [active, setActive] = useState<ActiveAlert | null>(null)

  useEffect(() => {
    setAlertListener((request) => setActive(request))
    return () => setAlertListener(null)
  }, [])

  function finish() {
    active?.resolve()
  }

  if (!active) return null

  const tone = active.tone || 'info'
  const title = active.title || TONE_TITLE[tone]

  return (
    <Modal
      open
      size="sm"
      title={title}
      onClose={finish}
      closeOnBackdrop
      closeOnEscape
      className={'ds-alert-modal ds-alert-modal--' + tone}
      footer={
        <Button variant="primary" onClick={finish} autoFocus>
          {active.confirmLabel || '知道了'}
        </Button>
      }
    >
      <p className="ds-confirm-message">{active.message}</p>
    </Modal>
  )
}
