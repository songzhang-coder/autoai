/**
 * composer meta：长任务入口；列表在插件页签展示，「详细」看会话、「变更」看文件。
 */

import { useEffect, useMemo, useState } from 'react'
import { formatTokenCount } from '@/features/chat/contextUsage'
import { Codicon, DS_ICON_SM } from '@/shared/ui'
import {
  formatDurationMs,
  formatWakeAt,
  orderLongTasks,
  type BotTask,
} from '../botListApi'
import { HostMetaTabShell } from './HostMetaTabs'

/** 插件页签列表首屏条数。 */
const LONG_TASK_PAGE_SIZE = 30

type HostLongTasksButtonProps = {
  tasks: BotTask[]
  active?: boolean
  onClick: () => void
}

/** composer meta：当前助手名下长任务入口。 */
export function HostLongTasksButton({
  tasks,
  active = false,
  onClick,
}: HostLongTasksButtonProps) {
  const empty = tasks.length === 0
  return (
    <button
      type="button"
      className={
        'host-operated-files-btn' +
        (active ? ' is-active' : '') +
        (empty ? ' is-empty' : '')
      }
      aria-label="长任务"
      aria-pressed={active}
      title="长任务"
      onClick={onClick}
    >
      <Codicon name="tasklist" size={DS_ICON_SM} />
    </button>
  )
}

type HostLongTasksPanelProps = {
  tasks: BotTask[]
  onOpenDetail: (task: BotTask) => void
  onOpenChanges: (task: BotTask) => void
}

type TaskTone = 'running' | 'done' | 'failed'

/** 行状态色与徽标文案。 */
function taskTone(task: BotTask): TaskTone {
  if (task.running) return 'running'
  if (String(task.status || '').trim() === 'failed') return 'failed'
  return 'done'
}

/** 时间线：开始 / 结束（进行中写「至今」）。 */
function formatTaskTimeRange(task: BotTask): string {
  const start = formatWakeAt(String(task.startedAt || task.createdAt || '').trim())
  if (!start) return ''
  if (task.running) return `${start} → 至今`
  const end = formatWakeAt(String(task.endedAt || task.updatedAt || '').trim())
  return end ? `${start} → ${end}` : start
}

function taskFacts(task: BotTask): { duration: string; tokens: string } {
  return {
    duration: formatDurationMs(Number(task.durationMs || 0)) || '0s',
    tokens: `${formatTokenCount(Number(task.totalTokens || 0))} tokens`,
  }
}

/** 插件页签：当前助手名下长任务列表。 */
export function HostLongTasksPanel({
  tasks,
  onOpenDetail,
  onOpenChanges,
}: HostLongTasksPanelProps) {
  const [visibleCount, setVisibleCount] = useState(LONG_TASK_PAGE_SIZE)

  useEffect(() => {
    setVisibleCount(LONG_TASK_PAGE_SIZE)
  }, [tasks])

  const orderedTasks = useMemo(() => orderLongTasks(tasks), [tasks])
  const visibleLimit = Math.min(Math.max(LONG_TASK_PAGE_SIZE, visibleCount), orderedTasks.length)
  const visibleTasks = useMemo(
    () => orderedTasks.slice(0, visibleLimit),
    [orderedTasks, visibleLimit],
  )
  const remaining = orderedTasks.length - visibleLimit

  return (
    <HostMetaTabShell title="长任务" icon="tasklist" toolbar={false} bodyClassName="is-long-tasks">
      {tasks.length ? (
        <div className="host-long-task-panel">
          <ul className="host-long-task-list">
            {visibleTasks.map((task) => {
              const tone = taskTone(task)
              const title = task.title || '长任务'
              const timeRange = formatTaskTimeRange(task)
              const facts = taskFacts(task)
              const additions = Number(task.additions || 0)
              const deletions = Number(task.deletions || 0)
              const changedFiles = Number(task.changedFiles || 0)
              const hasLines = additions > 0 || deletions > 0
              const hasFiles = changedFiles > 0
              const tip = [title, timeRange, facts.duration, facts.tokens].filter(Boolean).join('\n')
              return (
                <li
                  key={task.sessionId}
                  className={'host-long-task-row is-' + tone}
                  title={tip}
                >
                  <div className="host-long-task-copy">
                    <div className="host-long-task-head">
                      <span className="host-long-task-title">{title}</span>
                      {tone === 'running' ? (
                        <span className="host-long-task-state">进行中</span>
                      ) : null}
                      {tone === 'failed' ? (
                        <span className="host-long-task-state is-failed">失败</span>
                      ) : null}
                    </div>
                    {timeRange ? <div className="host-long-task-time">{timeRange}</div> : null}
                    <div className="host-long-task-facts">
                      <span>{facts.duration}</span>
                      <span>{facts.tokens}</span>
                      {hasLines || hasFiles ? (
                        <span className="host-long-task-diff" aria-label="文件变更">
                          {hasLines ? (
                            <>
                              <span className="host-long-task-changes-add">+{additions}</span>
                              <span className="host-long-task-changes-del">-{deletions}</span>
                            </>
                          ) : (
                            <span>{changedFiles} 个文件</span>
                          )}
                        </span>
                      ) : null}
                    </div>
                  </div>
                  <div className="host-long-task-actions">
                    <button
                      type="button"
                      className="host-long-task-action"
                      onClick={() => onOpenDetail(task)}
                    >
                      详细
                    </button>
                    <button
                      type="button"
                      className="host-long-task-action"
                      onClick={() => onOpenChanges(task)}
                    >
                      变更
                    </button>
                  </div>
                </li>
              )
            })}
          </ul>
          {remaining > 0 ? (
            <button
              type="button"
              className="host-long-task-more"
              onClick={() => setVisibleCount((prev) => prev + LONG_TASK_PAGE_SIZE)}
            >
              加载更多
            </button>
          ) : null}
        </div>
      ) : (
        <div className="host-long-task-empty">
          <p className="host-long-task-empty-title">还没有长任务</p>
          <p className="host-long-task-empty-desc">助手拆出的后台执行会出现在这里</p>
        </div>
      )}
    </HostMetaTabShell>
  )
}
