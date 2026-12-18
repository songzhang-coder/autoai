import { describe, expect, test } from 'bun:test'
import {
  RAIL_CARD_PAD,
  clamp,
  railCardPlacement,
  railItemDutyBrief,
  railItemStatusLabel,
  railItemWorkspaceLabel,
  type RailRect,
} from './hostBotRailItemModel'
import type { BotListItem } from '../botListApi'

function rect(partial: Partial<RailRect>): RailRect {
  const width = partial.width ?? 40
  const height = partial.height ?? 40
  const top = partial.top ?? 0
  const left = partial.left ?? 0
  return {
    top,
    left,
    width,
    height,
    right: partial.right ?? left + width,
    bottom: partial.bottom ?? top + height,
  }
}

describe('clamp', () => {
  test('夹在上下界之间', () => {
    expect(clamp(5, 10, 20)).toBe(10)
    expect(clamp(25, 10, 20)).toBe(20)
    expect(clamp(15, 10, 20)).toBe(15)
  })
})

describe('railCardPlacement', () => {
  test('缺少矩形或卡片尺寸为 0 时返回 null', () => {
    expect(railCardPlacement(null, rect({}), { width: 800, height: 600 })).toBeNull()
    expect(railCardPlacement(rect({}), null, { width: 800, height: 600 })).toBeNull()
    expect(
      railCardPlacement(rect({}), rect({ width: 0, height: 0 }), {
        width: 800,
        height: 600,
      }),
    ).toBeNull()
  })

  test('居中头像并贴着右边缘，通道覆盖缝隙', () => {
    const place = railCardPlacement(
      rect({ top: 100, left: 0, width: 40, height: 40 }),
      rect({ width: 200, height: 80 }),
      { width: 800, height: 600 },
    )
    expect(place).not.toBeNull()
    expect(place!.top).toBe(80)
    expect(place!.left).toBe(40)
    expect(place!.bridge.top).toBe(80)
    expect(place!.bridge.left).toBe(38)
    expect(place!.bridge.width).toBeGreaterThanOrEqual(8)
    expect(place!.bridge.height).toBe(80)
  })

  test('靠近视口底部时上移，留出 PAD 边距', () => {
    const place = railCardPlacement(
      rect({ top: 560, left: 0, width: 40, height: 40 }),
      rect({ width: 200, height: 120 }),
      { width: 800, height: 600 },
    )
    expect(place!.top).toBe(600 - 120 - RAIL_CARD_PAD)
    expect(place!.top + 120).toBeLessThanOrEqual(600 - RAIL_CARD_PAD)
  })

  test('靠近视口右边缘时左移，留出 PAD 边距', () => {
    const place = railCardPlacement(
      rect({ top: 100, left: 760, width: 40, height: 40 }),
      rect({ width: 200, height: 80 }),
      { width: 800, height: 600 },
    )
    expect(place!.left).toBe(800 - 200 - RAIL_CARD_PAD)
    expect(place!.left).toBeGreaterThanOrEqual(RAIL_CARD_PAD)
  })
})

describe('railItemDutyBrief', () => {
  test('取首行非空内容', () => {
    expect(railItemDutyBrief('\n  第一行  \n第二行')).toBe('第一行')
    expect(railItemDutyBrief('单行职责')).toBe('单行职责')
    expect(railItemDutyBrief(undefined)).toBe('')
    expect(railItemDutyBrief('   \n  ')).toBe('')
  })
})

describe('railItemStatusLabel', () => {
  const base = { id: 'b1', title: '助手' } as BotListItem

  test('迁移中优先于暂停', () => {
    expect(railItemStatusLabel({ ...base, migrating: true, status: 'paused' })).toBe('迁移中')
  })

  test('暂停显示已暂停，其他为空', () => {
    expect(railItemStatusLabel({ ...base, status: 'paused' })).toBe('已暂停')
    expect(railItemStatusLabel({ ...base, status: 'running' })).toBe('')
  })
})

describe('railItemWorkspaceLabel', () => {
  const base = { id: 'b1', title: '助手' } as BotListItem
  const terminal = {
    id: 'rt-1',
    kind: 'local',
    displayName: '云桌面',
    label: 'desk',
    online: true,
    workspaceOk: true,
    provisionedBy: 'user',
  }

  test('优先用助手绑定标签，其次终端，最后设备 id', () => {
    expect(
      railItemWorkspaceLabel({ ...base, workspaceDeviceLabel: '绑定标签' }, terminal),
    ).toBe('绑定标签')
    expect(railItemWorkspaceLabel(base, terminal)).toBe('云桌面')
    expect(railItemWorkspaceLabel({ ...base, workspaceDevice: 'rt-9' }, undefined)).toBe('rt-9')
    expect(railItemWorkspaceLabel(base, undefined)).toBe('')
  })
})
