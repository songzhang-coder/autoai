import { describe, expect, it } from 'bun:test'
import type { ChatTimelineMessage, ChatTimelineSnapshot, ChatTimelineTool } from '@/features/chat/timelineTypes'
import {
  detailBeforeCursor,
  finalizeBotRailEntries,
  liveBotTipEntries,
  mergeBotRailByTime,
  mergeLiveBotTip,
  mergeSilentRailPage,
  projectBotEntries,
  railDisplayText,
  taskRailLead,
  type BotTimelineEntry,
} from './projectBotEntries'

function bubble(
  partial: Partial<BotTimelineEntry> & Pick<BotTimelineEntry, 'id' | 'kind' | 'lead'>,
): BotTimelineEntry {
  return {
    title: '',
    outcome: '',
    toolCount: 0,
    recallable: false,
    pending: false,
    live: false,
    at: '',
    units: [],
    ...partial,
  }
}

function msg(
  type: ChatTimelineMessage['type'],
  text: string,
  extra: Partial<ChatTimelineMessage> = {},
): ChatTimelineMessage {
  return {
    kind: 'message',
    type,
    label: extra.label || '',
    text,
    html: extra.html || '',
    renderAsMarkdown: extra.renderAsMarkdown || false,
    scheduled: extra.scheduled || false,
    pending: extra.pending || false,
    channelInbound: false,
    recallable: extra.recallable,
    at: extra.at,
  }
}

function tool(name: string, summary: string): ChatTimelineTool {
  return {
    kind: 'tool',
    toolUseId: name,
    name,
    listTitle: summary,
    summary,
    statusLabel: '完成',
    statusClass: 'done',
    input: '',
    liveOutput: '',
    result: 'ok',
    scheduled: false,
  }
}

function snap(
  units: ChatTimelineSnapshot['blocks'][0]['units'],
  pendingEcho: ChatTimelineMessage | null = null,
): ChatTimelineSnapshot {
  return {
    mode: 'content',
    blocks: [
      {
        key: 'main:1',
        runId: 'main',
        summary: '',
        preview: '',
        main: true,
        scheduled: false,
        units,
      },
    ],
    pendingEcho,
    streams: [],
    scrollToBottom: true,
    revision: 1,
  }
}

describe('railDisplayText', () => {
  it('strips markdown image noise and shortens uuid leads', () => {
    expect(railDisplayText('![](/tmp/a.png) 先看结果')).toBe('先看结果')
    expect(railDisplayText('db0d6c32-b243-4cd8-8716-bd633f3e6856')).toBe('db0d6c32…')
  })

  it('uses a readable label when task title is a session id', () => {
    expect(
      taskRailLead({
        title: 'db0d6c32-b243-4cd8-8716-bd633f3e6856',
        sessionId: 'db0d6c32-b243-4cd8-8716-bd633f3e6856',
      }),
    ).toBe('未命名长任务')
    expect(taskRailLead({ title: '处理工单', sessionId: 'abc' })).toBe('处理工单')
  })
})

describe('projectBotEntries', () => {
  it('emits empty resume as Resume notice like 开工', () => {
    const entries = projectBotEntries(
      snap([
        msg('assistant', '做到一半。'),
        msg('beat', '', { label: 'Resume', scheduled: true }),
        msg('assistant', '接着做。'),
      ]),
    )
    expect(
      entries.map((e) => ({ kind: e.kind, title: e.title, lead: e.lead })),
    ).toEqual([
      { kind: 'bot', title: '', lead: '做到一半。' },
      { kind: 'notice', title: 'Resume', lead: '' },
      { kind: 'bot', title: '', lead: '接着做。' },
    ])
  })

  it('emits notice + bot + user bubbles without packing outcome into user', () => {
    const entries = projectBotEntries(
      snap([
        msg('beat', '向用户介绍你自己，并立刻按岗位职责开始工作。', { label: '开工', scheduled: true }),
        msg('assistant', '我是值班同事，接下来按岗位职责开工。'),
        msg('beat', '继续岗位职责\n本轮焦点：示例甲：IM你好', { label: 'Wake', scheduled: true }),
        tool('Bash', 'git status'),
        msg('assistant', '仓库是干净的。'),
        msg('user', '你好', { recallable: true }),
        msg('assistant', '在，继续盯着。'),
        msg('beat', '继续岗位职责', { label: 'Wake', scheduled: true }),
      ]),
    )
    expect(
      entries.map((e) => ({
        kind: e.kind,
        title: e.title,
        lead: e.lead,
        toolCount: e.toolCount,
        recallable: e.recallable,
      })),
    ).toEqual([
      { kind: 'notice', title: '开工', lead: '', toolCount: 0, recallable: false },
      {
        kind: 'bot',
        title: '',
        lead: '我是值班同事，接下来按岗位职责开工。',
        toolCount: 0,
        recallable: false,
      },
      { kind: 'notice', title: 'Wake', lead: '示例甲：IM你好', toolCount: 0, recallable: false },
      { kind: 'bot', title: '', lead: '仓库是干净的。', toolCount: 1, recallable: false },
      { kind: 'user', title: '你', lead: '你好', toolCount: 0, recallable: true },
      { kind: 'bot', title: '', lead: '在，继续盯着。', toolCount: 0, recallable: false },
      { kind: 'notice', title: 'Wake', lead: '继续岗位职责', toolCount: 0, recallable: false },
    ])
  })

  it('marks the last bot live while a turn is running', () => {
    const entries = projectBotEntries(
      snap([msg('beat', '巡检', { label: 'Wake' }), msg('assistant', '开始。')]),
      true,
    )
    expect(entries.map((e) => e.kind)).toEqual(['notice', 'bot'])
    expect(entries[1].live).toBe(true)
  })

  it('promotes wake-shaped user text to notice when beat is missing', () => {
    const entries = projectBotEntries(
      snap([
        msg('user', '继续岗位职责\n本轮焦点：示例甲：IM你好'),
        msg('user', '继续岗位职责'),
      ]),
    )
    expect(
      entries.map((e) => ({ kind: e.kind, title: e.title, lead: e.lead })),
    ).toEqual([
      { kind: 'notice', title: 'Wake', lead: '示例甲：IM你好' },
      { kind: 'notice', title: 'Wake', lead: '继续岗位职责' },
    ])
  })

  it('appends pending spoken user as its own bubble', () => {
    const entries = projectBotEntries(
      snap([msg('beat', '开工', { label: '开工' })], msg('user', '改一下标题', { pending: true, recallable: true })),
    )
    expect(entries[1]).toMatchObject({ kind: 'user', lead: '改一下标题', pending: true, recallable: true })
  })

  it('keeps wall-clock at on each bubble opener', () => {
    const entries = projectBotEntries(
      snap([
        msg('beat', '早班', { label: 'Wake', at: '2026-11-03T01:40:00Z' }),
        msg('assistant', '早班结束'),
        msg('user', 'saas的runner可以接jenkins吗', { at: '2026-11-03T01:45:00Z' }),
        msg('assistant', '可以。'),
      ]),
    )
    expect(entries.map((e) => ({ kind: e.kind, title: e.title || e.lead.slice(0, 8), at: e.at }))).toEqual([
      { kind: 'notice', title: 'Wake', at: '2026-11-03T01:40:00Z' },
      { kind: 'bot', title: '早班结束', at: '' },
      { kind: 'user', title: '你', at: '2026-11-03T01:45:00Z' },
      { kind: 'bot', title: '可以。', at: '' },
    ])
  })

  it('page-head orphan tools become bot not work', () => {
    const entries = projectBotEntries(
      snap([
        tool('Bash', 'git status'),
        tool('Grep', 'foo'),
        msg('user', '你好', { at: '2026-10-23T08:00:00Z' }),
        msg('assistant', '在。'),
      ]),
    )
    expect(entries.map((e) => e.kind)).toEqual(['bot', 'user', 'bot'])
    expect(entries[0]?.toolCount).toBe(2)
    expect(entries[0]?.title).toBe('')
  })

  it('emits one bot bubble per assistant body', () => {
    const entries = projectBotEntries(
      snap([
        msg('beat', '巡检', { label: 'Wake' }),
        msg('assistant', '先看群里。'),
        tool('Bash', 'scan'),
        msg('assistant', '张长星还没回。'),
        msg('assistant', '十分钟后再扫。'),
      ]),
    )
    expect(
      entries.map((e) => ({ kind: e.kind, lead: e.lead, toolCount: e.toolCount })),
    ).toEqual([
      { kind: 'notice', lead: '巡检', toolCount: 0 },
      { kind: 'bot', lead: '先看群里。', toolCount: 1 },
      { kind: 'bot', lead: '张长星还没回。', toolCount: 0 },
      { kind: 'bot', lead: '十分钟后再扫。', toolCount: 0 },
    ])
  })
})

describe('liveBotTipEntries', () => {
  it('adds a live bot placeholder after a new user opening', () => {
    const all = projectBotEntries(
      snap([msg('assistant', '旧结论')], msg('user', 'jenkins好了吗', { pending: true })),
      true,
    )
    const tip = liveBotTipEntries(all, true)
    expect(tip.map((e) => ({ kind: e.kind, lead: e.lead, pending: e.pending, live: e.live }))).toEqual([
      { kind: 'user', lead: 'jenkins好了吗', pending: true, live: false },
      { kind: 'bot', lead: '', pending: false, live: true },
    ])
  })

  it('keeps live bot only when it follows the latest user', () => {
    const all = projectBotEntries(
      snap([msg('user', '看一下'), msg('assistant', '好的，开始。')]),
      true,
    )
    const tip = liveBotTipEntries(all, true)
    expect(tip.map((e) => ({ kind: e.kind, lead: e.lead, live: e.live }))).toEqual([
      { kind: 'user', lead: '看一下', live: false },
      { kind: 'bot', lead: '好的，开始。', live: true },
    ])
  })

  it('starts the tip at wake notice, not the previous bot', () => {
    const all = projectBotEntries(
      snap([
        msg('assistant', '长篇巡检报告'),
        msg('beat', '继续岗位职责\n本轮焦点：pull 上交所张启亚', { label: 'Wake', scheduled: true }),
        msg('assistant', '本轮开始盯 pull。'),
      ]),
      true,
    )
    const tip = liveBotTipEntries(all, true)
    expect(tip.map((e) => ({ kind: e.kind, title: e.title, lead: e.lead, live: e.live }))).toEqual([
      { kind: 'notice', title: 'Wake', lead: 'pull 上交所张启亚', live: false },
      { kind: 'bot', title: '', lead: '本轮开始盯 pull。', live: true },
    ])
  })

  it('adds a live bot placeholder after wake before the assistant speaks', () => {
    const all = projectBotEntries(
      snap([
        msg('assistant', '长篇巡检报告'),
        msg('beat', '继续岗位职责\n本轮焦点：pull 上交所张启亚', { label: 'Wake', scheduled: true }),
      ]),
      true,
    )
    const tip = liveBotTipEntries(all, true)
    expect(tip.map((e) => ({ kind: e.kind, title: e.title, lead: e.lead, live: e.live }))).toEqual([
      { kind: 'notice', title: 'Wake', lead: 'pull 上交所张启亚', live: false },
      { kind: 'bot', title: '', lead: '', live: true },
    ])
  })
})

describe('mergeLiveBotTip', () => {
  it('appends pending user and a live bot after history without rewriting the previous bot', () => {
    const rail: BotTimelineEntry[] = [
      {
        id: 'bot-0',
        kind: 'bot',
        title: '',
        lead: '旧结论',
        outcome: '',
        toolCount: 2,
        recallable: false,
        pending: false,
        live: false,
        at: '2026-11-10T01:00:00Z',
        units: [],
        from: 'c1',
        before: '',
      },
    ]
    const tip = liveBotTipEntries(
      projectBotEntries(
        snap([msg('assistant', '旧结论')], msg('user', 'jenkins好了吗', { pending: true })),
        true,
      ),
      true,
    )
    const merged = mergeLiveBotTip(rail, tip, true)
    expect(
      merged.map((e) => ({ kind: e.kind, lead: e.lead, pending: e.pending, live: e.live })),
    ).toEqual([
      { kind: 'bot', lead: '旧结论', pending: false, live: false },
      { kind: 'user', lead: 'jenkins好了吗', pending: true, live: false },
      { kind: 'bot', lead: '', pending: false, live: true },
    ])
  })

  it('appends wake and bot body after history even when an older wake shares the same lead', () => {
    const rail = [
      bubble({
        id: 'old-wake',
        kind: 'notice',
        title: 'Wake',
        lead: '等张长星升级地址、扫推送',
        from: 'c-wake-1',
      }),
      bubble({
        id: 'old-bot',
        kind: 'bot',
        lead: 'AIDR讨论组两条协议：open 不改。',
        toolCount: 3,
        from: 'c-bot-1',
      }),
    ]
    const tip = [
      bubble({
        id: 'new-wake',
        kind: 'notice',
        title: 'Wake',
        lead: '等张长星升级地址、扫推送',
      }),
      bubble({
        id: 'new-bot',
        kind: 'bot',
        lead: '王天宇：邮储edr兜底方案。',
        toolCount: 17,
        live: true,
      }),
    ]
    const merged = mergeLiveBotTip(rail, tip, true)
    expect(
      merged.map((e) => ({ kind: e.kind, lead: e.lead, live: e.live, from: e.from })),
    ).toEqual([
      {
        kind: 'notice',
        lead: '等张长星升级地址、扫推送',
        live: false,
        from: 'c-wake-1',
      },
      {
        kind: 'bot',
        lead: 'AIDR讨论组两条协议：open 不改。',
        live: false,
        from: 'c-bot-1',
      },
      {
        kind: 'notice',
        lead: '等张长星升级地址、扫推送',
        live: false,
        from: undefined,
      },
      {
        kind: 'bot',
        lead: '王天宇：邮储edr兜底方案。',
        live: true,
        from: undefined,
      },
    ])
  })

  it('skips tip rows whose from is already on the rail', () => {
    const rail = [
      bubble({ id: 'wake', kind: 'notice', title: 'Wake', lead: 'pull', from: 'c2' }),
      bubble({ id: 'bot', kind: 'bot', lead: '本轮结论', from: 'c3' }),
    ]
    const tip = [
      bubble({ id: 'wake2', kind: 'notice', title: 'Wake', lead: 'pull', from: 'c2' }),
      bubble({ id: 'bot2', kind: 'bot', lead: '本轮结论', from: 'c3' }),
    ]
    expect(mergeLiveBotTip(rail, tip, false).map((e) => e.from)).toEqual(['c2', 'c3'])
  })
})

describe('mergeSilentRailPage', () => {
  it('replaces overlapping tail and keeps older prepended bubbles', () => {
    const prev = [
      bubble({ id: 'old', kind: 'user', lead: '更早', from: 'c0' }),
      bubble({ id: 'a', kind: 'bot', lead: '旧尾', from: 'c1' }),
      bubble({ id: 'live', kind: 'notice', lead: 'Wake', title: 'Wake' }),
    ]
    const fresh = [
      bubble({ id: 'a2', kind: 'bot', lead: '旧尾定稿', from: 'c1', before: 'c2' }),
      bubble({ id: 'b', kind: 'notice', lead: 'pull', title: 'Wake', from: 'c2', before: 'c3' }),
      bubble({ id: 'c', kind: 'bot', lead: '本轮结论', from: 'c3' }),
    ]
    expect(mergeSilentRailPage(prev, fresh).map((e) => e.from)).toEqual(['c0', 'c1', 'c2', 'c3'])
    expect(mergeSilentRailPage(prev, fresh).map((e) => e.lead)).toEqual([
      '更早',
      '旧尾定稿',
      'pull',
      '本轮结论',
    ])
  })

  it('drops tip-only bubbles without from when server page has no overlap', () => {
    const prev = [
      bubble({ id: 'a', kind: 'bot', lead: '旧', from: 'c1' }),
      bubble({ id: 'tip', kind: 'notice', lead: 'Wake', title: 'Wake' }),
      bubble({ id: 'bot', kind: 'bot', lead: '进行中', live: true }),
    ]
    const fresh = [
      bubble({ id: 'a', kind: 'bot', lead: '旧', from: 'c1', before: 'c2' }),
      bubble({ id: 'n', kind: 'notice', lead: 'Wake', title: 'Wake', from: 'c2', before: 'c3' }),
      bubble({ id: 'b', kind: 'bot', lead: '定稿', from: 'c3' }),
    ]
    expect(finalizeBotRailEntries(mergeSilentRailPage(prev, fresh)).every((e) => !e.live)).toBe(true)
    expect(mergeSilentRailPage(prev, fresh).map((e) => ({ from: e.from, lead: e.lead }))).toEqual([
      { from: 'c1', lead: '旧' },
      { from: 'c2', lead: 'Wake' },
      { from: 'c3', lead: '定稿' },
    ])
  })
})

describe('detailBeforeCursor', () => {
  it('clamps empty before to the next bubble from', () => {
    const entries: BotTimelineEntry[] = [
      {
        id: 'bot-1',
        kind: 'bot',
        title: '',
        lead: '进行中',
        outcome: '',
        toolCount: 1,
        recallable: false,
        pending: false,
        live: true,
        at: '',
        units: [],
        from: 'c1',
        before: '',
      },
      {
        id: 'user-2',
        kind: 'user',
        title: '你',
        lead: '纠正一句',
        outcome: '',
        toolCount: 0,
        recallable: true,
        pending: false,
        live: false,
        at: '',
        units: [],
        from: 'c2',
        before: '',
      },
    ]
    expect(detailBeforeCursor(entries, 'bot-1')).toBe('c2')
  })
})

function titlesOf(rail: ReturnType<typeof mergeBotRailByTime>): string[] {
  return rail.map((item) =>
    item.kind === 'round' ? item.entry.title || item.entry.lead || item.entry.kind : item.task.title,
  )
}

describe('mergeBotRailByTime', () => {
  it('orders bubbles by wall-clock at', () => {
    const entries = projectBotEntries(
      snap([
        msg('user', '后说的', { at: '2026-11-03T03:00:00Z' }),
        msg('assistant', '答后', { at: '2026-11-03T03:01:00Z' }),
        msg('beat', '早醒', { label: 'Wake', at: '2026-11-03T01:00:00Z' }),
        msg('assistant', '答早', { at: '2026-11-03T01:01:00Z' }),
      ]),
    )
    expect(titlesOf(mergeBotRailByTime(entries, []))).toEqual(['Wake', '答早', '你', '答后'])
  })

  it('sorts bubbles and tasks by created time', () => {
    const entries = projectBotEntries(
      snap([
        msg('beat', '向用户介绍你自己。', { label: '开工', at: '2026-10-23T08:00:00Z' }),
        msg('assistant', '本轮开工：工单交给会话 52f125cd。', {
          at: '2026-10-23T08:05:00Z',
        }),
        msg('beat', '长任务结束，ViewSession 52f125cd。', { label: 'Wake', at: '2026-10-23T09:00:00Z' }),
        msg('assistant', '看过了。', { at: '2026-10-23T09:05:00Z' }),
      ]),
    )
    const rail = mergeBotRailByTime(entries, [
      {
        sessionId: '52f125cd-bb9a-4358-9fc0-7f70fe7406e2',
        title: '处理工单',
        createdAt: '2026-10-23T08:10:00Z',
      },
    ])
    expect(titlesOf(rail)).toEqual([
      '开工',
      '本轮开工：工单交给会话 52f125cd。',
      '处理工单',
      'Wake',
      '看过了。',
    ])
  })

  it('clips long tasks older than the loaded floor', () => {
    const entries = projectBotEntries(
      snap([
        msg('beat', '今早', { label: 'Wake', at: '2026-11-03T02:00:00Z' }),
        msg('assistant', '在。', { at: '2026-11-03T02:05:00Z' }),
        msg('user', '继续', { at: '2026-11-03T02:30:00Z' }),
        msg('assistant', '好。', { at: '2026-11-03T02:35:00Z' }),
      ]),
    )
    const rail = mergeBotRailByTime(entries, [
      { sessionId: 'old', title: '上周的', createdAt: '2026-10-20T08:00:00Z' },
      { sessionId: 'in', title: '今早开的', createdAt: '2026-11-03T02:10:00Z' },
      { sessionId: 'later', title: '更晚的', createdAt: '2026-11-03T04:00:00Z' },
    ])
    expect(titlesOf(rail)).toEqual(['Wake', '在。', '今早开的', '你', '好。', '更晚的'])
  })
})
