import { describe, expect, it } from 'bun:test'
import {
  formatToolDetailPre,
  formatToolDurationMs,
  formatToolResultContent,
  toolResultImages,
  toolRowLineSummary,
  toolStatusText,
  type ToolStatusText,
} from './ChatTranscriptToolFormat'
import type { ContentBlock } from './ChatTranscriptParse'
import type { ChatTranscriptSnapshotRuntime } from './ChatTranscriptSnapshot'

const runtime = (overrides?: Partial<ChatTranscriptSnapshotRuntime>): ChatTranscriptSnapshotRuntime => ({
  isSessionTurnActive: () => true,
  getToolProgress: () => null,
  clearToolProgress: () => undefined,
  ...overrides,
})

describe('ChatTranscriptToolFormat', () => {
  it('formats tool durations', () => {
    expect(formatToolDurationMs(0)).toBe('0s')
    expect(formatToolDurationMs(1200)).toBe('1.2s')
    expect(formatToolDurationMs(2000)).toBe('2s')
    expect(formatToolDurationMs(12000)).toBe('12s')
    expect(formatToolDurationMs(65000)).toBe('1:05')
    expect(formatToolDurationMs(605000)).toBe('10:05')
  })

  it('summarizes tool row titles and detail pre', () => {
    const withTitle = { type: 'tool_use', title: ' 读取文件 ', input: { a: 1 } } as ContentBlock
    expect(toolRowLineSummary(withTitle)).toBe('读取文件')
    const withInput = { type: 'tool_use', input: { file_path: '/tmp/a' } } as ContentBlock
    expect(toolRowLineSummary(withInput)).toBe('/tmp/a')
    expect(toolRowLineSummary(null)).toBe('')
    expect(formatToolDetailPre('raw')).toBe('raw')
    expect(formatToolDetailPre({ a: 1 })).toBe('{\n  "a": 1\n}')
  })

  it('flattens tool result content', () => {
    expect(formatToolResultContent('plain text')).toBe('plain text')
    const textBlocks = [{ type: 'text', text: 'line one' }]
    expect(formatToolResultContent(JSON.stringify(textBlocks))).toBe('line one')
    expect(formatToolResultContent(textBlocks)).toBe('line one')
    expect(formatToolResultContent({ ok: true })).toContain('"ok": true')
    expect(formatToolResultContent('{not json')).toBe('{not json')
  })

  it('builds tool result image data urls', () => {
    expect(toolResultImages(null)).toBeUndefined()
    expect(toolResultImages({ type: 'tool_result', images: [] } as ContentBlock)).toBeUndefined()
    expect(
      toolResultImages({
        type: 'tool_result',
        images: [{ base64: 'AAAA' }, { base64: ' ', mime: 'image/png' }, { base64: 'BBBB', mime: 'image/png' }],
      } as ContentBlock),
    ).toEqual([
      { mime: 'image/jpeg', dataUrl: 'data:image/jpeg;base64,AAAA' },
      { mime: 'image/png', dataUrl: 'data:image/png;base64,BBBB' },
    ])
  })

  it('derives tool status text for all branches', () => {
    const ok = toolStatusText(
      { type: 'tool_result', durationMs: 1200 } as ContentBlock,
      null,
      'id-1',
      runtime(),
    ) as ToolStatusText
    expect(ok).toEqual({ label: '成功 · 1.2s', className: 'is-ok' })

    const failed = toolStatusText(
      { type: 'tool_result', durationMs: '900', is_error: true } as ContentBlock,
      null,
      'id-1',
      runtime(),
    ) as ToolStatusText
    expect(failed).toEqual({ label: '失败 · 0.9s', className: 'is-err' })

    const ended = toolStatusText(null, null, 'id-1', runtime({ isSessionTurnActive: () => false }))
    expect(ended).toEqual({ label: '已结束', className: 'is-ended' })

    const withTail = toolStatusText(
      null,
      null,
      'id-1',
      runtime({ getToolProgress: () => ({ elapsedTimeSeconds: 5, outputTail: 'out' }) }),
    ) as ToolStatusText
    expect(withTail.label).toBe('进行中 · 已跑 5s')
    expect(withTail.outputTail).toBe('out')

    const quiet = toolStatusText(
      null,
      null,
      'id-1',
      runtime({ getToolProgress: () => ({ elapsedTimeSeconds: 3 }) }),
    ) as ToolStatusText
    expect(quiet.label).toBe('进行中 · 已跑 3s · 暂无新输出')

    const plain = toolStatusText(null, null, 'id-1', runtime({ getToolProgress: () => null }))
    expect(plain).toEqual({ label: '进行中', className: 'is-running' })

    const noId = toolStatusText(
      null,
      null,
      '',
      runtime({ getToolProgress: () => ({ elapsedTimeSeconds: 9 }) }),
    ) as ToolStatusText
    expect(noId.label).toBe('进行中')
  })
})
