import { memo, useCallback, type MouseEvent } from 'react'
import { Button } from '@/shared/ui'
import { chatRepoFacade } from '@/features/workbench/ChatRepoFacade'
import { parseToolInputObject } from './parseToolPayload'
import { registerToolRenderer } from './registry'
import { ToolRowFrame } from './ToolRowFrame'
import type { ToolRendererProps } from './types'

const CREATE_PLAN_TOOL_ALIASES = ['CreatePlan', 'Create Plan'] as const

/** CreatePlan：列表画 listTitle；展开计划正文。 */
const CreatePlanToolRenderer = memo(function CreatePlanToolRenderer({
  tool,
  onOpen,
}: ToolRendererProps) {
  const input = parseToolInputObject(tool.input)
  const overview = String(input?.overview || '').trim()
  const planFilePath = String(input?.planFilePath || '').trim()
  const plan = String(input?.plan || '').trim()
  const openPlan = useCallback(
    (event: MouseEvent<HTMLButtonElement>) => {
      event.preventDefault()
      event.stopPropagation()
      if (!planFilePath) return
      void chatRepoFacade.openFileAt(planFilePath)
    },
    [planFilePath],
  )
  return (
    <ToolRowFrame
      toolUseId={tool.toolUseId}
      name={tool.name}
      displayName="plan"
      title={tool.listTitle || tool.summary || tool.name}
      statusLabel={tool.statusLabel}
      statusClass={tool.statusClass}
      startedAt={tool.startedAt}
      defaultOpen={tool.statusClass === 'is-running' || !!plan}
      modifierClass="chat-tool-row--plan"
      onOpen={onOpen}
    >
      {overview ? (
        <div className="chat-tool-pre-label">{overview}</div>
      ) : null}
      {plan ? (
        <pre
          className={
            'chat-tool-pre' + (tool.fullPre ? ' chat-tool-pre--full' : '')
          }
        >
          {plan}
        </pre>
      ) : null}
      {planFilePath ? (
        <div className="chat-tool-plan-actions">
          <Button variant="default" size="sm" onClick={openPlan}>
            打开计划文件
          </Button>
        </div>
      ) : null}
    </ToolRowFrame>
  )
})

for (const name of CREATE_PLAN_TOOL_ALIASES) {
  registerToolRenderer(name, CreatePlanToolRenderer)
}
