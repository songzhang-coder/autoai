import { memo } from 'react'
import { registerToolRenderer } from './registry'
import { ToolRowFrame } from './ToolRowFrame'
import type { ToolRendererProps } from './types'

/** Skill：列表画 listTitle；失败时展开结果。 */
const SkillToolRenderer = memo(function SkillToolRenderer({
  tool,
  onOpen,
}: ToolRendererProps) {
  const failed = tool.statusClass === 'is-err' || tool.statusClass === 'is-error'
  return (
    <ToolRowFrame
      toolUseId={tool.toolUseId}
      name={tool.name}
      displayName="skill"
      title={tool.listTitle || tool.summary || tool.name}
      statusLabel={tool.statusLabel}
      statusClass={tool.statusClass}
      startedAt={tool.startedAt}
      defaultOpen={failed}
      modifierClass="chat-tool-row--skill"
      onOpen={onOpen}
    >
      {failed && tool.result ? (
        <pre
          className={
            'chat-tool-pre' + (tool.fullPre ? ' chat-tool-pre--full' : '')
          }
        >
          {tool.result}
        </pre>
      ) : null}
    </ToolRowFrame>
  )
})

registerToolRenderer('Skill', SkillToolRenderer)
