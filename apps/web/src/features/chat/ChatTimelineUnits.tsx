import { memo, useCallback, useEffect, useState, type KeyboardEvent } from 'react'
import type {
  ChatTimelineTool,
  ChatTimelineToolGroup,
  ChatTimelineUnit,
} from './timelineTypes'
import { getToolRenderer } from './tool-renderers'
import { TimelineMessage } from './ChatTimelineMessage'
import { chatSessions } from './session/chatSessions'
import {
  isToolGroupExpanded,
  setToolGroupExpanded,
  toolGroupHasOpenRow,
  toolGroupStableKey,
} from './timelineUiState'

export { TimelineMessage } from './ChatTimelineMessage'

export function timelineUnitKey(unit: ChatTimelineUnit, index: number): string {
  if (unit.kind === 'toolGroup') {
    // 用组内最早一次调用作键：流式追加新工具时 last 会变，键不变才不会 remount 丢掉展开态。
    return 'toolGroup:' + (toolGroupStableKey(unit) || String(index))
  }
  if (unit.kind === 'tool') {
    return 'tool:' + (unit.toolUseId || String(index))
  }
  return 'msg:' + String(index)
}

/**
 * 工具行分发器：按工具名从注册表取渲染器。
 * 新增工具定制样式时只需 registerToolRenderer，无需改本组件。
 */
const TimelineTool = memo(function TimelineTool({
  tool,
  detailView,
}: {
  tool: ChatTimelineTool
  detailView?: boolean
}) {
  const Renderer = getToolRenderer(tool.name, tool.input)
  const onOpen = useCallback(() => {
    if (!tool.historySummary || !tool.historyCursor || !tool.sessionId) return
    void chatSessions.ensure(tool.sessionId).hydrateHistoryDetail(tool.historyCursor)
  }, [tool.historySummary, tool.historyCursor, tool.sessionId])
  return <Renderer tool={tool} detailView={detailView} onOpen={onOpen} />
})

/** 相邻工具折叠组：堆叠时点整行展开列表，再点某一项看工具详情。 */
const TimelineToolGroup = memo(function TimelineToolGroup({
  group,
}: {
  group: ChatTimelineToolGroup
}) {
  const groupKey = toolGroupStableKey(group)
  const [expanded, setExpanded] = useState(
    () => isToolGroupExpanded(groupKey) || toolGroupHasOpenRow(group),
  )
  // 流式追加把「已展开的单行」收进组、或组键记忆为展开时，抬起组展开态。
  useEffect(() => {
    if (expanded) return
    if (!isToolGroupExpanded(groupKey) && !toolGroupHasOpenRow(group)) return
    setExpanded(true)
    if (groupKey) setToolGroupExpanded(groupKey, true)
  }, [expanded, groupKey, group.hidden, group.last])
  const layers = group.hidden.length > 1 ? 2 : 1
  const items = [...group.hidden, group.last]
  const expand = () => {
    if (groupKey) setToolGroupExpanded(groupKey, true)
    setExpanded(true)
  }
  const collapse = () => {
    if (groupKey) setToolGroupExpanded(groupKey, false)
    setExpanded(false)
  }
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== 'Enter' && event.key !== ' ') return
    event.preventDefault()
    expand()
  }

  if (!expanded) {
    return (
      <div
        className="chat-tool-group is-collapsed"
        data-stack={layers}
        role="button"
        tabIndex={0}
        aria-label="展开工具调用列表"
        onClick={expand}
        onKeyDown={onKeyDown}
      >
        <div className="chat-tool-group-last" inert>
          <TimelineTool tool={group.last} />
        </div>
      </div>
    )
  }

  return (
    <div className="chat-tool-group is-expanded">
      <button
        type="button"
        className="chat-tool-group-collapse"
        aria-label="收起工具调用列表"
        onClick={collapse}
      />
      {items.map((item, index) => (
        <TimelineTool
          key={`item:${item.toolUseId || index}`}
          tool={item}
        />
      ))}
    </div>
  )
})

/** 时间线单元入口：消息 / 单行工具 / 可展开工具组。 */
export const TimelineUnit = memo(function TimelineUnit({
  unit,
  detailView,
}: {
  unit: ChatTimelineUnit
  detailView?: boolean
}) {
  if (unit.kind === 'toolGroup') {
    if (detailView) {
      return (
        <>
          {unit.hidden.map((item, index) => (
            <TimelineTool
              key={`hidden:${item.toolUseId || index}`}
              tool={item}
              detailView
            />
          ))}
          <TimelineTool tool={unit.last} detailView />
        </>
      )
    }
    return <TimelineToolGroup group={unit} />
  }
  if (unit.kind === 'tool') {
    return <TimelineTool tool={unit} detailView={detailView} />
  }
  return <TimelineMessage message={unit} detailView={detailView} />
})
