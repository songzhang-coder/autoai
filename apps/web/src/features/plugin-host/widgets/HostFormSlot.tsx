/**
 * 输入框上方同槽面板（唤醒 / Context 等）。
 * 提问表单正路径走 channel.reply → IM / 通道卡片，不再挂 plugin.call overlay。
 */
import type { ReactNode } from 'react'

type HostFormSlotProps = {
  /** 排在输入框上方同槽。 */
  leading?: ReactNode
}

export function HostFormSlot({ leading }: HostFormSlotProps) {
  if (!leading) return null
  return (
    <div className="host-form-slot" role="region" aria-label="输入框上方面板">
      {leading}
    </div>
  )
}
