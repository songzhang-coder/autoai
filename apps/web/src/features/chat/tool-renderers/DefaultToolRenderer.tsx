import { memo } from 'react'
import { ToolJsonDetail } from './ToolJsonDetail'
import { ToolRowFrame } from './ToolRowFrame'
import type { ToolRendererProps } from './types'

/** 通用工具行：列表画 listTitle；展开 JSON。 */
export const DefaultToolRenderer = memo(function DefaultToolRenderer({
  tool,
  onOpen,
}: ToolRendererProps) {
  const output = tool.liveOutput || tool.result || ''
  const isError = tool.statusClass === 'is-err'
  const pending = tool.statusClass === 'is-running' && !output
  const waitingDetail = !!(tool.historySummary && !output)
  const hasDetail = !!(
    tool.input ||
    output ||
    pending ||
    tool.images?.length ||
    waitingDetail
  )

  return (
    <ToolRowFrame
      toolUseId={tool.toolUseId}
      name={tool.name}
      title={tool.listTitle || tool.summary || tool.name}
      statusLabel={tool.statusLabel}
      statusClass={tool.statusClass}
      startedAt={tool.startedAt}
      defaultOpen={tool.defaultOpen}
      onOpen={onOpen}
    >
      {hasDetail ? (
        waitingDetail ? (
          <div className="chat-tool-json-pending">加载详情…</div>
        ) : (
          <ToolJsonDetail
            input={tool.input}
            output={output}
            pending={pending}
            isError={isError}
            images={tool.images}
            full={tool.fullPre}
          />
        )
      ) : null}
    </ToolRowFrame>
  )
})
