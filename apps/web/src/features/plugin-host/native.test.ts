import { describe, expect, it } from 'bun:test'
import { nativeBridgeMessage } from './native'

describe('nativeBridgeMessage', () => {
  it('keeps the native bridge type when payload already has a WS event type', () => {
    expect(
      nativeBridgeMessage('permissionResponse', {
        type: 'permission.response',
        sessionId: 's1',
        requestId: 'r1',
      }),
    ).toEqual({
      type: 'permissionResponse',
      sessionId: 's1',
      requestId: 'r1',
    })
  })

  it('keeps permissionResponse over permission.response', () => {
    expect(
      nativeBridgeMessage('permissionResponse', {
        type: 'permission.response',
        requestId: 'p1',
      }).type,
    ).toBe('permissionResponse')
  })
})
