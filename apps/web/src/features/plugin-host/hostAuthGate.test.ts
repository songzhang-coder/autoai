import { describe, expect, it } from 'bun:test'
import { hostAuthGateKind } from './hostAuthGate'

describe('hostAuthGateKind', () => {
  it('已登录直接进入工作台', () => {
    expect(hostAuthGateKind(true, true, false)).toBe('ready')
    expect(hostAuthGateKind(true, false, false)).toBe('ready')
    expect(hostAuthGateKind(true, true, true)).toBe('ready')
  })

  it('未登录且未鉴权完成 / 非原生宿主显示等待占位', () => {
    expect(hostAuthGateKind(false, false, false)).toBe('pending')
    expect(hostAuthGateKind(false, false, true)).toBe('pending')
    expect(hostAuthGateKind(false, true, false)).toBe('pending')
  })

  it('未登录但已鉴权且为原生宿主显示登录页', () => {
    expect(hostAuthGateKind(false, true, true)).toBe('login')
  })
})
