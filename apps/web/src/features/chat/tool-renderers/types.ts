import type { ComponentType } from 'react'
import type { ChatTimelineTool } from '../timelineTypes'

/** 工具行渲染器统一入参：工具快照 + 是否处于详情视图。 */
export type ToolRendererProps = {
  tool: ChatTimelineTool
  detailView?: boolean
  /** 用户展开工具行时回调（历史摘要拉详情）。 */
  onOpen?: () => void
}

/** 按工具名分发的渲染器组件类型（支持 memo 包装）。 */
export type ToolRenderer = ComponentType<ToolRendererProps>
