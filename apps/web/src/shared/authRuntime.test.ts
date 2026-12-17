import { describe, expect, it } from 'bun:test'
import {
  clearCurrentAuthUser,
  getCurrentAuthUser,
  getCurrentAuthUserId,
  getCurrentAuthUserOrNull,
  setCurrentAuthUser,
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
})
