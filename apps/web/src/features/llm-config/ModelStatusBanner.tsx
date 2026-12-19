import { useEffect, useState } from 'react'
import { getLLMStatus, type LLMStatus } from './api'
import { modelStatusBannerText } from './modelStatusBannerText'

type ModelStatusBannerProps = {
  onOpenModelSettings: () => void
}

/**
 * 聊天输入区上方的模型状态提示。每 8 秒只读刷新，并在窗口 focus 时立即刷新；
 * 配置好默认模型后自动消失，不需要刷新页面。请求失败时保持静默（不阻断聊天）。
 */
export function ModelStatusBanner({ onOpenModelSettings }: ModelStatusBannerProps) {
  const [status, setStatus] = useState<LLMStatus | null>(null)

  useEffect(() => {
    let cancelled = false
    const load = () => {
      getLLMStatus()
        .then((next) => {
          if (!cancelled) setStatus(next)
        })
        .catch(() => undefined)
    }
    void load()
    const timer = window.setInterval(load, 8000)
    const onFocus = () => void load()
    window.addEventListener('focus', onFocus)
    return () => {
      cancelled = true
      window.clearInterval(timer)
      window.removeEventListener('focus', onFocus)
    }
  }, [])

  const text = modelStatusBannerText(status)
  if (!text) return null

  return (
    <div className="model-status-banner" role="status">
      <span className="model-status-banner-text">{text}</span>
      <button type="button" className="pc-btn is-sm" onClick={onOpenModelSettings}>
        去配置
      </button>
    </div>
  )
}
