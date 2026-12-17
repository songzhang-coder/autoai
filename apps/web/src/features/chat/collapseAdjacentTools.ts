import type { ChatTimelineUnit } from './timelineTypes'

/**
 * 保留导出供旧调用方；相邻工具不再折叠，原样返回。
 */
export function collapseAdjacentToolUnits(
  units: ChatTimelineUnit[],
): ChatTimelineUnit[] {
  return units
}
