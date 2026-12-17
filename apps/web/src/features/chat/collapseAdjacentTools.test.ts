import { describe, expect, it } from 'bun:test'
import { collapseAdjacentToolUnits } from './collapseAdjacentTools'
import type { ChatTimelineTool, ChatTimelineUnit } from './timelineTypes'

function tool(name: string, id: string): ChatTimelineTool {
  return {
    kind: 'tool',
    toolUseId: id,
    name,
    listTitle: name,
    summary: name,
    statusLabel: '成功',
    statusClass: 'is-ok',
    input: '',
    liveOutput: '',
    result: '',
    scheduled: false,
  }
}

describe('collapseAdjacentToolUnits', () => {
  it('leaves consecutive tools flat', () => {
    const units: ChatTimelineUnit[] = [
      tool('Bash', '1'),
      tool('Grep', '2'),
      tool('Read', '3'),
    ]
    expect(collapseAdjacentToolUnits(units)).toEqual(units)
  })
})
