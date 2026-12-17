import { memo } from 'react'
import { parseMcpToolName } from './parseToolPayload'
import { ToolJsonDetail } from './ToolJsonDetail'
import { ToolRowFrame } from './ToolRowFrame'
import type { ToolRendererProps } from './types'

/** MCP 工具：列表画 listTitle；展开 JSON。 */
export const McpToolRenderer = memo(function McpToolRenderer({
  tool,
  onOpen,
}: ToolRendererProps) {
  const display = parseMcpToolName(tool.name)
  const output = tool.liveOutput || tool.result || ''
  const isError = tool.statusClass === 'is-err'
  const pending = tool.statusClass === 'is-running' && !output
  const waitingDetail = !!(tool.historySummary && !output)
  const hasDetail = !!(tool.input || output || pending || waitingDetail)

  return (
    <ToolRowFrame
      toolUseId={tool.toolUseId}
      name={tool.name}
      displayName={display.shortName}
      nameTitle={display.fullName}
      title={tool.listTitle || tool.summary || tool.name}
      statusLabel={tool.statusLabel}
      statusClass={tool.statusClass}
      startedAt={tool.startedAt}
      defaultOpen={tool.defaultOpen}
      modifierClass="chat-tool-row--mcp"
      onOpen={onOpen}
    >
      {waitingDetail ? (
        <div className="chat-tool-json-pending">加载详情…</div>
      ) : hasDetail ? (
        <ToolJsonDetail
          input={tool.input}
          output={output}
          pending={pending}
          isError={isError}
          full={tool.fullPre}
        />
      ) : null}
    </ToolRowFrame>
  )
})
