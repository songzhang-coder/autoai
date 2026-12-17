import { memo } from 'react'
import { GrepResultLines } from './GrepResultLines'
import { registerToolRenderer } from './registry'
import { ToolJsonDetail } from './ToolJsonDetail'
import { ToolRowFrame } from './ToolRowFrame'
import type { ToolRendererProps } from './types'

const FILE_TOOL_NAMES = [
  'Read',
  'Write',
  'Edit',
  'Grep',
  'Glob',
] as const

/** 文件类工具：列表画 listTitle；展开 JSON。 */
const FileToolRenderer = memo(function FileToolRenderer({
  tool,
  onOpen,
}: ToolRendererProps) {
  const output = tool.liveOutput || tool.result || ''
  const isError = tool.statusClass === 'is-err'
  const pending = tool.statusClass === 'is-running' && !output
  const waitingDetail = !!(tool.historySummary && !output)
  const hasDetail = !!(tool.input || output || pending || waitingDetail)
  const preClass =
    'chat-tool-pre' + (tool.fullPre ? ' chat-tool-pre--full' : '')

  return (
    <ToolRowFrame
      toolUseId={tool.toolUseId}
      name={tool.name}
      title={tool.listTitle || tool.summary || tool.name}
      statusLabel={tool.statusLabel}
      statusClass={tool.statusClass}
      startedAt={tool.startedAt}
      defaultOpen={tool.defaultOpen}
      modifierClass="chat-tool-row--file"
      onOpen={onOpen}
    >
      {waitingDetail ? (
        <div className="chat-tool-json-pending">加载详情…</div>
      ) : hasDetail ? (
        <ToolJsonDetail
          input={tool.input}
          output={tool.name === 'Grep' ? '' : output}
          outputSlot={
            tool.name === 'Grep' && output ? (
              <GrepResultLines output={output} preClass={preClass} />
            ) : undefined
          }
          pending={pending}
          isError={isError}
          full={tool.fullPre}
        />
      ) : null}
    </ToolRowFrame>
  )
})

for (const name of FILE_TOOL_NAMES) {
  registerToolRenderer(name, FileToolRenderer)
}
