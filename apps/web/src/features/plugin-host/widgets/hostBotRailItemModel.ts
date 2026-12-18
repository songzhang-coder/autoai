import {
  botPaused,
  botWorkspaceDeviceLabelOf,
  botWorkspaceDeviceOf,
  type BotListItem,
} from '../botListApi'
import type { HostTerminalRow } from '../hostTerminalsApi'

/** 名牌与视口边缘之间保留的间距（像素）。 */
export const RAIL_CARD_PAD = 8

export type RailRect = {
  top: number
  left: number
  right: number
  bottom: number
  width: number
  height: number
}

export type RailCardPlace = {
  top: number
  left: number
  bridge: { top: number; left: number; width: number; height: number }
}

export function clamp(n: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, n))
}

/**
 * 计算名牌位置：垂直方向以头像中心对齐并夹在视口内，水平方向贴着头像右侧。
 * 同时给出盖住栏与名牌之间缝隙的「通道」矩形，指针滑过去不会收起。
 * 任一矩形缺失或尺寸为 0 时返回 null（调用方保持上一次位置）。
 */
export function railCardPlacement(
  trigger: RailRect | null,
  card: RailRect | null,
  viewport: { width: number; height: number },
): RailCardPlace | null {
  if (!trigger || !card || !card.width || !card.height) return null
  const vh = viewport.height
  const vw = viewport.width
  const top = clamp(
    trigger.top + trigger.height / 2 - card.height / 2,
    RAIL_CARD_PAD,
    Math.max(RAIL_CARD_PAD, vh - card.height - RAIL_CARD_PAD),
  )
  const left = clamp(
    trigger.right,
    RAIL_CARD_PAD,
    Math.max(RAIL_CARD_PAD, vw - card.width - RAIL_CARD_PAD),
  )
  const bridgeTop = Math.min(trigger.top, top)
  const bridgeBottom = Math.max(trigger.bottom, top + card.height)
  const bridgeLeft = trigger.right - 2
  return {
    top,
    left,
    bridge: {
      top: bridgeTop,
      left: bridgeLeft,
      width: Math.max(8, left + 1 - bridgeLeft),
      height: Math.max(trigger.height, bridgeBottom - bridgeTop),
    },
  }
}

/** 岗位职责首行摘要；空职责返回空串。 */
export function railItemDutyBrief(duty: string | undefined): string {
  return (duty ?? '')
    .split(/\r?\n/)
    .map((row) => row.trim())
    .find(Boolean) || ''
}

/** 名牌上的状态文案：迁移中 / 已暂停 / 空。 */
export function railItemStatusLabel(item: BotListItem): string {
  return item.migrating ? '迁移中' : botPaused(item) ? '已暂停' : ''
}

/** 名牌上的工作环境名：助手绑定标签 → 终端展示名/标签 → 设备 id。 */
export function railItemWorkspaceLabel(
  item: BotListItem,
  terminal?: HostTerminalRow,
): string {
  return (
    botWorkspaceDeviceLabelOf(item) ||
    terminal?.displayName ||
    terminal?.label ||
    botWorkspaceDeviceOf(item)
  )
}
