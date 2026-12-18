import { describe, expect, it } from 'bun:test'
import {
  clearCurrentAuthUser,
  getCurrentAuthUser,
  getCurrentAuthUserId,
  getCurrentAuthUserOrNull,
  getLocalLoginEnabled,
  setCurrentAuthUser,
  setLocalLoginEnabled,
  subscribeCurrentAuthUser,
} from './authRuntime'

describe('authRuntime', () => {
  it('stores one user and notifies subscribers', () => {
    clearCurrentAuthUser()
    let ticks = 0
    const stop = subscribeCurrentAuthUser(() => {
      ticks += 1
    })
    setCurrentAuthUser({ id: 'alice', name: 'Alice' })
    expect(getCurrentAuthUserOrNull()?.id).toBe('alice')
    expect(getCurrentAuthUserId()).toBe('alice')
    expect(getCurrentAuthUser().name).toBe('Alice')
    expect(ticks).toBe(1)
    clearCurrentAuthUser()
    expect(getCurrentAuthUserOrNull()).toBeNull()
    expect(ticks).toBe(2)
    stop()
  })

  it('tracks the local-login runtime flag and resets it on sign-out', () => {
    clearCurrentAuthUser()
    expect(getLocalLoginEnabled()).toBe(false)
    let ticks = 0
    const stop = subscribeCurrentAuthUser(() => {
      ticks += 1
    })
    setLocalLoginEnabled(true)
    expect(getLocalLoginEnabled()).toBe(true)
    expect(ticks).toBe(1)
    // No-op when unchanged.
    setLocalLoginEnabled(true)
    expect(ticks).toBe(1)
    setLocalLoginEnabled(false)
    expect(getLocalLoginEnabled()).toBe(false)
    expect(ticks).toBe(2)

    setCurrentAuthUser({ id: 'local', name: 'local' })
    setLocalLoginEnabled(true)
    clearCurrentAuthUser()
    expect(getLocalLoginEnabled()).toBe(false)
    stop()
  })
})
