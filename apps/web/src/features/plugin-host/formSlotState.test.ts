import { describe, expect, it } from 'bun:test'
import {
  formSlotAddFetched,
  formSlotAddLive,
  formSlotDrop,
  formSlotKey,
  formSlotReset,
} from './formSlotState'

const key = formSlotKey('host', 'form')

describe('formSlotState', () => {
  it('初拉快照晚于 result 到达时不再复活待答表单', () => {
    let state = formSlotReset('s1', 1)
    // result 先到：这条调用已作答，悬浮窗收起。
    state = formSlotDrop(state, 's1', 'c1')
    // 初拉快照在 result 之前发出，回来时仍带着 c1。
    state = formSlotAddFetched(state, 's1', 1, key, ['c1'])
    expect(state.ids[key] || []).toEqual([])
  })

  it('切会话后旧会话的初拉快照不落到新会话', () => {
    let state = formSlotReset('s1', 1)
    // 切到 s2：新的拉取代号。
    state = formSlotReset('s2', 2)
    state = formSlotAddFetched(state, 's1', 1, key, ['c1'])
    expect(state.sid).toBe('s2')
    expect(state.ids[key] || []).toEqual([])
    // 代号对不上的重拉快照同样丢弃。
    state = formSlotAddFetched(state, 's2', 1, key, ['c2'])
    expect(state.ids[key] || []).toEqual([])
  })

  it('实时 start 加入、result 收口，同一调用只留一条', () => {
    let state = formSlotReset('s1', 1)
    state = formSlotAddLive(state, 's1', key, 'c1')
    state = formSlotAddLive(state, 's1', key, 'c1')
    expect(state.ids[key]).toEqual(['c1'])
    state = formSlotAddLive(state, 's1', key, 'c2')
    expect(state.ids[key]).toEqual(['c1', 'c2'])
    state = formSlotDrop(state, 's1', 'c1')
    expect(state.ids[key]).toEqual(['c2'])
    // 收口后实时重复 start 也不再回来。
    state = formSlotAddLive(state, 's1', key, 'c1')
    expect(state.ids[key]).toEqual(['c2'])
  })

  it('忽略其它会话的实时 start 与 result', () => {
    const state = formSlotReset('s1', 1)
    expect(formSlotAddLive(state, 's2', key, 'c1')).toBe(state)
    expect(formSlotDrop(state, 's2', 'c1')).toBe(state)
  })
})
