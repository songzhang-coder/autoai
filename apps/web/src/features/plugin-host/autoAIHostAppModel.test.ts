import { describe, expect, it } from 'bun:test'
import type { PluginViewContribution } from '@/features/plugins/contributionHost'
import {
  authIdentity,
  dutyBrief,
  emptyBucket,
  errorText,
  hostEntryView,
  selectedWorkspaceId,
} from './autoAIHostAppModel'

describe('dutyBrief', () => {
  it('优先级：迁移中 > 已暂停 > 岗位职责首行', () => {
    expect(dutyBrief({ id: 'b', title: 'B', migrating: true, duty: '第 1 行\n第 2 行' })).toBe('迁移中')
    expect(dutyBrief({ id: 'b', title: 'B', status: 'paused', duty: '第 1 行' })).toBe('已暂停')
    expect(dutyBrief({ id: 'b', title: 'B', duty: '\n\n  第一行  \n第二行' })).toBe('第一行')
    expect(dutyBrief({ id: 'b', title: 'B' })).toBe('')
  })
})

describe('selectedWorkspaceId', () => {
  it('跳过空值与历史 docker 占位，取第一个真实设备', () => {
    expect(selectedWorkspaceId(undefined, '', 'docker', '  rt-1  ', 'rt-2')).toBe('rt-1')
    expect(selectedWorkspaceId('DOCKER', 'rt-9')).toBe('rt-9')
    expect(selectedWorkspaceId(undefined, 'docker')).toBe('')
  })
})

describe('authIdentity', () => {
  it('id/name 互相兜底', () => {
    expect(authIdentity({ id: 'u1', name: '张三' })).toEqual({ id: 'u1', name: '张三' })
    expect(authIdentity({ user: 'local' })).toEqual({ id: 'local', name: 'local' })
    expect(authIdentity({ name: '仅名字' })).toEqual({ id: '仅名字', name: '仅名字' })
    expect(authIdentity({})).toEqual({ id: '', name: '' })
  })
})

describe('hostEntryView', () => {
  it('唯一入口返回该视图', () => {
    const views = [
      { plugin: 'p', id: 'v1', hostEntry: 'settings' },
      { plugin: 'p', id: 'v2' },
    ] as unknown as PluginViewContribution[]
    expect(hostEntryView(views, 'settings').id).toBe('v1')
  })

  it('缺失或多于一个时抛出可读错误', () => {
    const none = [{ plugin: 'p', id: 'v2' }] as unknown as PluginViewContribution[]
    expect(() => hostEntryView(none, 'settings')).toThrow('没有已安装插件声明宿主入口')
    const two = [
      { plugin: 'p', id: 'v1', hostEntry: 'settings' },
      { plugin: 'q', id: 'v2', hostEntry: 'settings' },
    ] as unknown as PluginViewContribution[]
    expect(() => hostEntryView(two, 'settings')).toThrow('p:v1、q:v2')
  })
})

describe('emptyBucket / errorText', () => {
  it('每次返回独立对象', () => {
    const a = emptyBucket()
    const b = emptyBucket()
    a.draft = 'x'
    expect(b.draft).toBe('')
    expect(a.env).not.toBe(b.env)
  })

  it('错误转字符串', () => {
    expect(errorText(new Error('boom'))).toBe('boom')
    expect(errorText('plain')).toBe('plain')
    expect(errorText(42)).toBe('42')
  })
})
