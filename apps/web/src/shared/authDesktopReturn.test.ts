import { describe, expect, it } from 'bun:test'
import { DESKTOP_APP_RETURN_URL } from './auth'

describe('desktop app return', () => {
  it('uses the registered autoai URL scheme', () => {
    expect(DESKTOP_APP_RETURN_URL).toBe('autoai://auth/complete')
  })
})
