import type { ChatTurnStage } from './turnStage'
import { formatTurnStageLine } from './turnStage'

/** 消息列表末尾一行状态：当前在干什么。 */
export function ChatTurnStages({ stage }: { stage: ChatTurnStage | null }) {
  if (!stage) return null
  const stageKey = stage.phase + '\0' + stage.toolName
  return (
    <div className="chat-msg-status" aria-live="polite">
      <span key={stageKey} className="chat-msg-status-label">
        {formatTurnStageLine(stage)}
      </span>
    </div>
  )
}
