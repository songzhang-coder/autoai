import { describe, expect, it } from 'bun:test'
import {
  formatTurnStageElapsed,
  formatTurnStageLine,
  parseTurnStageStartedAt,
  resolveTurnStageToolName,
  shouldAcceptQueuedPhase,
  shouldRecordTurnPhase,
} from './turnStage'

describe('parseTurnStageStartedAt', () => {
  it('parses RFC3339 and epoch ms', () => {
    expect(parseTurnStageStartedAt('2026-11-20T09:00:00.000Z')).toBe(
      Date.parse('2026-11-20T09:00:00.000Z'),
    )
    expect(parseTurnStageStartedAt(1_700_000_000_000)).toBe(1_700_000_000_000)
    expect(parseTurnStageStartedAt(1_700_000_000)).toBe(1_700_000_000_000)
    expect(parseTurnStageStartedAt('')).toBe(0)
  })
})

describe('shouldRecordTurnPhase', () => {
  it('skips idle placeholders', () => {
    expect(shouldRecordTurnPhase('')).toBe(false)
    expect(shouldRecordTurnPhase('idle')).toBe(false)
    expect(shouldRecordTurnPhase('running')).toBe(false)
  })

  it('keeps real phases', () => {
    expect(shouldRecordTurnPhase('thinking')).toBe(true)
    expect(shouldRecordTurnPhase('executing_tools')).toBe(true)
    expect(shouldRecordTurnPhase('queued')).toBe(true)
  })
})

describe('shouldAcceptQueuedPhase', () => {
  it('allows queued at send start and while still loading', () => {
    expect(shouldAcceptQueuedPhase('')).toBe(true)
    expect(shouldAcceptQueuedPhase('queued')).toBe(true)
    expect(shouldAcceptQueuedPhase('loading_context')).toBe(true)
    expect(shouldAcceptQueuedPhase('waiting_background')).toBe(true)
  })

  it('rejects queued after the turn has left the queue', () => {
    expect(shouldAcceptQueuedPhase('calling_model')).toBe(false)
    expect(shouldAcceptQueuedPhase('thinking')).toBe(false)
    expect(shouldAcceptQueuedPhase('streaming')).toBe(false)
    expect(shouldAcceptQueuedPhase('executing_tools')).toBe(false)
  })
})

describe('resolveTurnStageToolName', () => {
  it('keeps the current tool name while executing tools', () => {
    expect(resolveTurnStageToolName('executing_tools', '', 'Bash')).toBe('Bash')
    expect(resolveTurnStageToolName('executing_tools', 'Grep', 'Bash')).toBe('Grep')
  })

  it('drops the tool name when leaving a tool-call phase', () => {
    expect(resolveTurnStageToolName('thinking', '', 'Bash')).toBe('')
  })
})

describe('formatTurnStageElapsed', () => {
  it('formats elapsed seconds as m:ss', () => {
    expect(formatTurnStageElapsed(1_000, 13_000)).toBe('0:12')
    expect(formatTurnStageElapsed(1_000, 66_000)).toBe('1:05')
    expect(formatTurnStageElapsed(1_000, 3_661_000)).toBe('1:01:00')
  })
})

describe('formatTurnStageLine', () => {
  it('shows raw tool name', () => {
    const line = formatTurnStageLine({
      startedAt: 1_000,
      phase: 'executing_tools',
      toolName: 'Bash',
    })
    expect(line).toBe('Bash')
    expect(line).not.toContain('工具')
  })

  it('shows Chinese phase when there is no tool detail', () => {
    const line = formatTurnStageLine({
      startedAt: 1_000,
      phase: 'thinking',
      toolName: '',
    })
    expect(line).toBe('思考中')
  })

  it('prefers loading detail over phase label', () => {
    const line = formatTurnStageLine({
      startedAt: 1_000,
      phase: 'loading_context',
      toolName: '安装插件 desktop',
    })
    expect(line).toBe('安装插件 desktop')
  })

  it('compacts mcp and plugin tool names for the status chip', () => {
    expect(
      formatTurnStageLine({
        startedAt: 1_000,
        phase: 'executing_tools',
        toolName: 'mcp__filesystem__list_directory',
      }),
    ).toBe('list_directory')
    expect(
      formatTurnStageLine({
        startedAt: 1_000,
        phase: 'executing_tools',
        toolName: 'im-bot__send_very_long_card_message_name',
      }),
    ).toBe('send_very_long_ca…')
  })
})
