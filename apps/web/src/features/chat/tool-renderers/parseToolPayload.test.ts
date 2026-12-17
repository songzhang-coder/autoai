import { describe, expect, it } from 'bun:test'
import {
  extractToolReason,
  formatToolInputBody,
  toolListTitle,
  truncatePath,
  truncateSummary,
  truncateTail,
} from './parseToolPayload'

describe('toolListTitle', () => {
  it('prefers reason over command/path', () => {
    const input = JSON.stringify({
      reason: '找级联服务代码',
      command: 'cd ~/project && grep -rln Cascade . | head -20',
    })
    expect(extractToolReason(input)).toBe('找级联服务代码')
    expect(toolListTitle(input, 'fallback')).toBe('找级联服务代码')
  })

  it('falls back to input one-liner when reason is absent', () => {
    const input = JSON.stringify({ command: 'ls -la' })
    expect(toolListTitle(input, 'Bash')).toBe('ls -la')
  })
})

describe('formatToolInputBody', () => {
  it('pretty-prints JSON objects for the expand panel', () => {
    expect(formatToolInputBody('{"path":"a.ts","limit":10}')).toBe(
      '{\n  "path": "a.ts",\n  "limit": 10\n}',
    )
  })

  it('keeps non-JSON input as-is', () => {
    expect(formatToolInputBody('echo hello')).toBe('echo hello')
  })
})

describe('truncatePath', () => {
  it('keeps the worktree tail instead of the agent-runtime prefix', () => {
    const path =
      '/home/alice/agent_a/.ws-agents/agent-runtime/agent-workspace/projects/-6/users/alice/workspace/repos/634f3c6b-0aac-4fe6-847a-758778356bf5/sessions/1d10a06b-6cf2-4c30-abeb-c3a0fcbdab35/internal/settings/license.go'
    const shown = truncatePath(path, 120)
    expect(shown.startsWith('…/')).toBe(true)
    expect(shown.includes('internal/settings/license.go')).toBe(true)
    expect(shown.includes('agent-workspace/project')).toBe(false)
    expect(shown.length).toBeLessThanOrEqual(120)
  })

  it('returns short paths unchanged', () => {
    expect(truncatePath('internal/settings/license.go')).toBe(
      'internal/settings/license.go',
    )
  })
})

describe('truncateTail', () => {
  it('keeps the command filename instead of the cwd prefix', () => {
    const cmd =
      'wc -l /home/alice/agent_a/.ws-agents/agent-runtime/agent-workspace/projects/-6/users/alice/workspace/repos/634f3c6b/sessions/1d10a06b/internal/settings/license.go'
    const shown = truncateTail(cmd, 80)
    expect(shown.startsWith('…')).toBe(true)
    expect(shown.includes('license.go')).toBe(true)
    expect(truncateSummary(cmd, 80).includes('license.go')).toBe(false)
  })
})
