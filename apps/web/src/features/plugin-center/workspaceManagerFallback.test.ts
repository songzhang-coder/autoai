import { describe, expect, test } from 'bun:test'
import { hasWorkspaceManagerSection } from './workspaceManagerFallback'

describe('hasWorkspaceManagerSection', () => {
  test('false when no plugin contributes the workspaces widget', () => {
    expect(hasWorkspaceManagerSection([])).toBe(false)
    expect(hasWorkspaceManagerSection([{ scalars: [{ widget: 'textarea' }] }])).toBe(false)
  })
  test('true when a plugin already contributes the workspaces widget', () => {
    expect(
      hasWorkspaceManagerSection([{ scalars: [] }, { scalars: [{ widget: 'workspaces' }] }]),
    ).toBe(true)
  })
})
