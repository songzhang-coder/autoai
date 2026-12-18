import { useEffect, useState } from 'react'
import { getLLMStatus, type LLMStatus } from './api'
import './model-settings.css'

type OnboardingCardProps = {
  onOpenModelSettings: () => void
  onCreateAssistant: () => void
  onDismiss: () => void
}

/** 无助手空工作台的三步引导：不阻塞，可关闭；模型设置与新建助手直达。 */
export function OnboardingCard({ onOpenModelSettings, onCreateAssistant, onDismiss }: OnboardingCardProps) {
  const [status, setStatus] = useState<LLMStatus | null>(null)
  useEffect(() => {
    let cancelled = false
    getLLMStatus()
      .then((next) => {
        if (!cancelled) setStatus(next)
      })
      .catch(() => undefined)
    return () => {
      cancelled = true
    }
  }, [])

  const modelReady = Boolean(status?.configured)
  const modelLabel = !status
    ? '正在读取模型状态…'
    : modelReady
      ? `已配置（${status.source === 'db' ? '设置页' : '环境变量'}），可跳过`
      : '尚未配置默认模型'

  return (
    <section className="llm-onboarding" aria-label="首次使用引导">
      <div className="llm-onboarding-head">
        <div>
          <h2 className="llm-onboarding-title">三步开始使用 autobot</h2>
          <p className="llm-onboarding-desc">按顺序完成即可发出第一条消息；已有默认模型可跳过第 1 步。</p>
        </div>
        <button type="button" className="pc-btn is-ghost is-sm" onClick={onDismiss} aria-label="关闭首次使用引导">
          关闭
        </button>
      </div>
      <ol className="llm-onboarding-steps">
        <li className="llm-onboarding-step">
          <span className="llm-step-no" aria-hidden>
            1
          </span>
          <div className="llm-step-body">
            <strong>配置模型</strong>
            <span className="llm-step-note">{modelLabel}</span>
          </div>
          <button type="button" className="pc-btn is-sm" onClick={onOpenModelSettings}>
            {modelReady ? '查看模型设置' : '配置模型'}
          </button>
        </li>
        <li className="llm-onboarding-step">
          <span className="llm-step-no" aria-hidden>
            2
          </span>
          <div className="llm-step-body">
            <strong>添加工作环境并新建助手</strong>
            <span className="llm-step-note">本机/SSH 用「添加本机」；有 Docker 也可新建云桌面</span>
          </div>
          <button type="button" className="pc-btn is-sm" onClick={onCreateAssistant}>
            新建助手
          </button>
        </li>
        <li className="llm-onboarding-step">
          <span className="llm-step-no" aria-hidden>
            3
          </span>
          <div className="llm-step-body">
            <strong>发第一条消息</strong>
            <span className="llm-step-note">打开助手会话，输入消息并发送即可</span>
          </div>
        </li>
      </ol>
    </section>
  )
}
