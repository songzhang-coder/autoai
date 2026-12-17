import { memo } from 'react'
import { extractCommand, parseToolInputObject } from './parseToolPayload'
import { registerToolRenderer } from './registry'
import { ToolRowFrame } from './ToolRowFrame'
import { ToolShellDetail } from './ToolShellDetail'
import type { ToolRendererProps } from './types'

const BASH_TOOL_NAME = 'Bash'
const SHELL_TOOL_NAME = 'Shell'
const POWERSHELL_TOOL_NAME = 'PowerShell'
const DEPLOY_EXEC_TOOL_NAME = 'mcp__deploy__deploy_exec'

/** Bash / Shell：列表画 listTitle；展开画真实 command。 */
const BashToolRenderer = memo(function BashToolRenderer({
  tool,
  onOpen,
}: ToolRendererProps) {
  const command = extractCommand(parseToolInputObject(tool.input))
  const output = tool.liveOutput || tool.result || ''
  const isError = tool.statusClass === 'is-err'
  const pending = tool.statusClass === 'is-running' && !output
  const waitingDetail = !!(tool.historySummary && !output)
  const hasDetail = waitingDetail || !!command || !!output || pending
  const shellLabel =
    tool.name === POWERSHELL_TOOL_NAME
      ? 'ps'
      : tool.name === DEPLOY_EXEC_TOOL_NAME ||
          tool.name.endsWith('__deploy_exec')
        ? 'bash@test'
        : 'bash'

  return (
    <ToolRowFrame
      toolUseId={tool.toolUseId}
      name={tool.name}
      displayName={shellLabel}
      title={tool.listTitle || tool.summary || tool.name}
      statusLabel={tool.statusLabel}
      statusClass={tool.statusClass}
      startedAt={tool.startedAt}
      defaultOpen={tool.defaultOpen}
      modifierClass="chat-tool-row--bash"
      onOpen={onOpen}
    >
      {waitingDetail ? (
        <div className="chat-tool-json-pending">加载详情…</div>
      ) : hasDetail ? (
        <ToolShellDetail
          command={command}
          output={output}
          pending={pending}
          isError={isError}
          full={tool.fullPre}
        />
      ) : null}
    </ToolRowFrame>
  )
})

registerToolRenderer(BASH_TOOL_NAME, BashToolRenderer)
registerToolRenderer(SHELL_TOOL_NAME, BashToolRenderer)
registerToolRenderer(POWERSHELL_TOOL_NAME, BashToolRenderer)
registerToolRenderer(DEPLOY_EXEC_TOOL_NAME, BashToolRenderer)
